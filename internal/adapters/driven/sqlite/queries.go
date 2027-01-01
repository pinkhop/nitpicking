package sqlite

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

type sqliteSession struct {
	tx sqliteTx
}

var _ core.WriteSession = (*sqliteSession)(nil)

func (s *sqliteSession) Metadata() core.WorkspaceInfo {
	return s.tx.Metadata()
}

func (s *sqliteSession) AllOperations() ([]crdt.Operation, error) {
	return s.tx.AllOperations()
}

func (s *sqliteSession) ListClaims() ([]core.ClaimRecord, error) {
	return s.tx.ListClaims()
}

func (s *sqliteSession) AppendOperations(ops []crdt.Operation, newHLC crdt.HLC) error {
	return s.tx.AppendOperations(ops, newHLC)
}

func (s *sqliteSession) ReplaceAllOperations(ops []crdt.Operation, newReplicaID string, newHLC crdt.HLC) error {
	return s.tx.ReplaceAllOperations(ops, newReplicaID, newHLC)
}

func (s *sqliteSession) PutClaim(claim core.ClaimRecord) error {
	return s.tx.PutClaim(claim)
}

func (s *sqliteSession) DeleteClaim(ticketID string) error {
	return s.tx.DeleteClaim(ticketID)
}

func (s *sqliteSession) ClearAllClaims() error {
	return s.tx.ClearAllClaims()
}

// scanStoredTicket reads the columns of the tickets layout (see layoutForTable).
func scanStoredTicket(stmt *sqlite.Stmt) core.StoredTicket {
	var parent *string
	if stmt.ColumnType(9) != sqlite.TypeNull {
		parent = new(stmt.ColumnText(9))
	}
	return core.StoredTicket{
		TicketID:           stmt.ColumnText(0),
		Title:              stmt.ColumnText(2),
		Description:        stmt.ColumnText(3),
		AcceptanceCriteria: stmt.ColumnText(4),
		Priority:           crdt.Priority(stmt.ColumnText(5)),
		State:              crdt.State(stmt.ColumnText(6)),
		Author:             stmt.ColumnText(7),
		Parent:             parent,
		CreatedAtMS:        uint64(stmt.ColumnInt64(10)), // #nosec G115 -- non-negative timestamp
	}
}

// scanStoredComment reads the columns of the ticket_comments layout (see layoutForTable).
func scanStoredComment(stmt *sqlite.Stmt) (core.StoredComment, error) {
	c := core.StoredComment{
		CommentID:   stmt.ColumnText(0),
		TicketID:    stmt.ColumnText(2),
		Ord:         stmt.ColumnInt(3),
		Author:      stmt.ColumnText(4),
		Body:        stmt.ColumnText(6),
		CreatedAtMS: uint64(stmt.ColumnInt64(7)), // #nosec G115 -- non-negative timestamp
	}
	if divJSON := stmt.ColumnText(8); divJSON != "" && divJSON != "[]" {
		var slots []string
		if err := json.Unmarshal([]byte(divJSON), &slots); err != nil {
			return core.StoredComment{}, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "decode comment possibly_diverged_slots", Cause: err}
		}
		if len(slots) > 0 {
			c.PossiblyDivergedSlots = slots
		}
	}
	return c, nil
}

func (s *sqliteSession) GetTickets(ticketIDs []string) (map[string]core.StoredTicket, error) {
	out := make(map[string]core.StoredTicket, len(ticketIDs))
	if len(ticketIDs) == 0 {
		return out, nil
	}
	buckets := make(map[int]bool, len(ticketIDs))
	if err := s.tx.readRowsByKey("tickets", deduplicateSorted(ticketIDs), buckets, func(row authenticatedRow) error {
		out[row.pk] = scanStoredTicket(row.Stmt)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "tickets", buckets); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *sqliteSession) HasTicketIDInHistory(ticketID string) (bool, error) {
	ticketBuckets := make(map[int]bool)
	foundTicket := false
	if err := s.tx.readRowsByKey("tickets", []string{ticketID}, ticketBuckets, func(authenticatedRow) error {
		foundTicket = true
		return nil
	}); err != nil {
		return false, err
	}
	if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "tickets", ticketBuckets); err != nil {
		return false, err
	}
	if foundTicket {
		return true, nil
	}

	opBuckets := make(map[int]bool)
	foundOp := false
	if err := s.tx.readRows(rowQuery{
		table:   "operations",
		clauses: `WHERE o.ticket_a = ? LIMIT 1`,
		args:    []any{ticketID},
	}, opBuckets, func(authenticatedRow) error {
		foundOp = true
		return nil
	}); err != nil {
		return false, err
	}
	if !foundOp {
		return false, nil
	}
	if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "operations", opBuckets); err != nil {
		return false, err
	}
	return true, nil
}

// buildTicketFilterSQL returns the conditions on tickets t that select q's tickets, except
// for its text search. The optional candidateClause limits the result to known tickets, or to
// the tickets of known rows in a joined table, and comes last.
func buildTicketFilterSQL(q core.TicketQuery, candidateClause string, candidateArgs []any) (clauses []string, args []any) {
	claimedOnly := q.Claimed != nil && *q.Claimed
	column := "t."
	if candidateClause != "" || claimedOnly {
		// A unary plus keeps SQLite from using an index on the column. Without it, SQLite
		// can choose the index on priority, for example, and visit every closed ticket
		// with that priority instead of looking up the known tickets.
		column = "+t."
	}
	if len(q.States) > 0 {
		clauses = append(clauses, fmt.Sprintf(column+`state IN (%s)`, placeholders(len(q.States))))
		for _, st := range q.States {
			args = append(args, string(st))
		}
	}
	if len(q.Priorities) > 0 {
		clauses = append(clauses, fmt.Sprintf(column+`priority IN (%s)`, placeholders(len(q.Priorities))))
		for _, p := range q.Priorities {
			args = append(args, string(p))
		}
	}
	if q.ParentID != nil {
		clauses = append(clauses, column+`parent = ?`)
		args = append(args, *q.ParentID)
	}
	if q.CreatedByLower != nil {
		clauses = append(clauses, column+`author_lower = ?`)
		args = append(args, *q.CreatedByLower)
	}
	switch q.Ancestors {
	case core.PresenceAny:
	case core.PresenceNone:
		clauses = append(clauses, column+`parent IS NULL`)
	case core.PresenceSome:
		clauses = append(clauses, column+`parent IS NOT NULL AND EXISTS (SELECT 1 FROM tickets p WHERE p.ticket_id = t.parent)`)
	}
	switch q.Descendants {
	case core.PresenceAny:
	case core.PresenceNone:
		clauses = append(clauses, `NOT EXISTS (SELECT 1 FROM tickets c WHERE c.parent = t.ticket_id)`)
	case core.PresenceSome:
		clauses = append(clauses, `EXISTS (SELECT 1 FROM tickets c WHERE c.parent = t.ticket_id)`)
	}
	if claimedOnly {
		clauses = append(clauses, `t.ticket_id IN (SELECT ticket_id FROM local_claims)`)
	} else if q.Claimed != nil {
		clauses = append(clauses, `NOT EXISTS (SELECT 1 FROM local_claims lc WHERE lc.ticket_id = t.ticket_id)`)
	}
	for _, lp := range q.Labels {
		if lp.Value == nil {
			clauses = append(clauses, `EXISTS (SELECT 1 FROM ticket_labels tl WHERE tl.pk = (t.ticket_id || char(0) || ?) AND tl.ticket_id = t.ticket_id AND tl.key_lower = ?)`)
			args = append(args, lp.KeyLower, lp.KeyLower)
		} else {
			clauses = append(clauses, `EXISTS (SELECT 1 FROM ticket_labels tl WHERE tl.pk = (t.ticket_id || char(0) || ?) AND tl.ticket_id = t.ticket_id AND tl.key_lower = ? AND tl.value = ?)`)
			args = append(args, lp.KeyLower, lp.KeyLower, *lp.Value)
		}
	}
	if candidateClause != "" {
		clauses = append(clauses, candidateClause)
		args = append(args, candidateArgs...)
	}
	return clauses, args
}

// readFilterRows authenticates the parent, child, and label rows that decide q's ancestor,
// descendant, and label filters. It adds their buckets to ticketBuckets and labelBuckets,
// which the caller must verify.
//
// It reads them for every candidate, meaning every ticket that passes q's remaining filters
// and the optional candidateClause, whether or not the ticket passes the filters being
// decided. Checking only the tickets that a query returns would miss a forged row that
// excludes one. Parents and labels are read by primary key, so their buckets are added even
// when the row is missing. A missing child leaves nothing to look up.
func (s *sqliteSession) readFilterRows(q core.TicketQuery, candidateClause string, candidateArgs []any, ticketBuckets, labelBuckets map[int]bool) error {
	needsParents := q.Ancestors == core.PresenceSome
	needsChildren := q.Descendants != core.PresenceAny
	if !needsParents && !needsChildren && len(q.Labels) == 0 {
		return nil
	}

	candidateQuery := q
	candidateQuery.Descendants = core.PresenceAny
	candidateQuery.Labels = nil
	if needsParents {
		candidateQuery.Ancestors = core.PresenceAny
	}
	clauses, args := buildTicketFilterSQL(candidateQuery, candidateClause, candidateArgs)
	query := `SELECT t.ticket_id, t.parent FROM tickets t`
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, ` AND `)
	}

	// Candidate rows are not authenticated here. The caller authenticates the ones it returns;
	// one that was edited so that it fails a filter goes unnoticed, as for any other predicate.
	var candidateIDs []string
	parentIDs := make(map[string]bool)
	if err := sqlitex.ExecuteTransient(s.tx.conn, query, &sqlitex.ExecOptions{
		Args: args,
		ResultFunc: func(stmt *sqlite.Stmt) error {
			candidateIDs = append(candidateIDs, stmt.ColumnText(0))
			if needsParents && stmt.ColumnType(1) != sqlite.TypeNull {
				parentIDs[stmt.ColumnText(1)] = true
			}
			return nil
		},
	}); err != nil {
		return classifySQLiteErr(err, "select filter candidates")
	}

	if err := s.tx.readRowsByKey("tickets", sortedSetKeys(parentIDs), ticketBuckets, nil); err != nil {
		return err
	}
	if needsChildren {
		for chunk := range slices.Chunk(candidateIDs, bucketQueryChunkLen) {
			if err := s.tx.readRows(rowQuery{
				table:   "tickets",
				clauses: fmt.Sprintf(`WHERE t.parent IN (%s)`, placeholders(len(chunk))),
				args:    stringSliceArgs(chunk),
			}, ticketBuckets, nil); err != nil {
				return err
			}
		}
	}
	labelPKs := make([]string, 0, len(candidateIDs)*len(q.Labels))
	for _, label := range q.Labels {
		for _, id := range candidateIDs {
			labelPKs = append(labelPKs, id+"\x00"+label.KeyLower)
		}
	}
	return s.tx.readRowsByKey("ticket_labels", labelPKs, labelBuckets, nil)
}

func (s *sqliteSession) QueryTickets(q core.TicketQuery) ([]core.StoredTicket, error) {
	ticketBuckets := make(map[int]bool)
	labelBuckets := make(map[int]bool)

	var matches textMatches
	if q.SearchQuery != nil {
		var err error
		matches, err = s.matchTicketText(*q.SearchQuery, q.IncludeComments, ticketBuckets)
		if err != nil {
			return nil, err
		}
	}
	if q.Claimed != nil {
		if err := s.verifyAllClaims(); err != nil {
			return nil, err
		}
	}
	if q.Claimed != nil && *q.Claimed {
		// A claimed ticket without a row passes no filter, so check for a deleted one here.
		if err := sqlitex.ExecuteTransient(s.tx.conn, `SELECT lc.ticket_id FROM local_claims lc WHERE NOT EXISTS (SELECT 1 FROM tickets t WHERE t.ticket_id = lc.ticket_id);`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *sqlite.Stmt) error {
				ticketBuckets[bucketOf(stmt.ColumnText(0))] = true
				return nil
			},
		}); err != nil {
			return nil, classifySQLiteErr(err, "select claims without a ticket")
		}
	}

	var out []core.StoredTicket
	readCandidates := func(candidateClause string, candidateArgs []any) error {
		if err := s.readFilterRows(q, candidateClause, candidateArgs, ticketBuckets, labelBuckets); err != nil {
			return err
		}
		clauses, args := buildTicketFilterSQL(q, candidateClause, candidateArgs)
		var where string
		if len(clauses) > 0 {
			where = `WHERE ` + strings.Join(clauses, ` AND `)
		}
		return s.tx.readRows(rowQuery{
			table:   "tickets",
			clauses: where + ` ORDER BY t.ticket_id ASC`,
			args:    args,
		}, ticketBuckets, func(row authenticatedRow) error {
			out = append(out, scanStoredTicket(row.Stmt))
			return nil
		})
	}

	if q.SearchQuery == nil {
		if err := readCandidates("", nil); err != nil {
			return nil, err
		}
	} else {
		// The matched IDs are sorted, so the results of successive chunks are too.
		for chunk := range slices.Chunk(matches.ticketIDs, ticketQueryChunkLen) {
			candidateClause := fmt.Sprintf(`t.ticket_id IN (%s)`, placeholders(len(chunk)))
			if err := readCandidates(candidateClause, stringSliceArgs(chunk)); err != nil {
				return nil, err
			}
		}
		if err := s.verifyMatchedComments(matches, out); err != nil {
			return nil, err
		}
	}

	if err := s.verifyTicketAndLabelBuckets(ticketBuckets, labelBuckets); err != nil {
		return nil, err
	}
	return out, nil
}

// textMatches holds what the search indexes, which are not authenticated, found for a query.
type textMatches struct {
	ticketIDs        []string            // Sorted. Tickets that match directly or through a comment.
	commentsByTicket map[string][]string // Matching comments of each of those tickets.
}

// matchTicketText finds the tickets whose text, or optionally whose comments, match
// searchQuery. It adds the bucket of each match that has no row in tickets to ticketBuckets,
// so that verifying ticketBuckets detects a deleted ticket. The caller must authenticate the
// other matches that it uses.
func (s *sqliteSession) matchTicketText(searchQuery string, includeComments bool, ticketBuckets map[int]bool) (textMatches, error) {
	ftsQuery := escapeFTSQuery(searchQuery)
	if ftsQuery == "" {
		return textMatches{}, nil
	}
	matchedIDs := make(map[string]bool)
	addMatch := func(ticketID string, ticketExists bool) {
		matchedIDs[ticketID] = true
		if !ticketExists {
			ticketBuckets[bucketOf(ticketID)] = true
		}
	}

	if err := sqlitex.ExecuteTransient(s.tx.conn, `SELECT ticket_id, EXISTS (SELECT 1 FROM tickets t WHERE t.ticket_id = tickets_fts.ticket_id) FROM tickets_fts WHERE tickets_fts MATCH ?;`, &sqlitex.ExecOptions{
		Args: []any{ftsQuery},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			addMatch(stmt.ColumnText(0), stmt.ColumnBool(1))
			return nil
		},
	}); err != nil {
		return textMatches{}, classifySQLiteErr(err, "search tickets_fts")
	}

	commentsByTicket := make(map[string][]string)
	if includeComments {
		if err := sqlitex.ExecuteTransient(s.tx.conn, `SELECT ticket_id, EXISTS (SELECT 1 FROM tickets t WHERE t.ticket_id = comments_fts.ticket_id), comment_id FROM comments_fts WHERE comments_fts MATCH ?;`, &sqlitex.ExecOptions{
			Args: []any{ftsQuery},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				ticketID := stmt.ColumnText(0)
				addMatch(ticketID, stmt.ColumnBool(1))
				commentsByTicket[ticketID] = append(commentsByTicket[ticketID], stmt.ColumnText(2))
				return nil
			},
		}); err != nil {
			return textMatches{}, classifySQLiteErr(err, "search comments_fts")
		}
	}
	return textMatches{ticketIDs: sortedSetKeys(matchedIDs), commentsByTicket: commentsByTicket}, nil
}

// verifyMatchedComments verifies the matching comments of the tickets that a search returns.
func (s *sqliteSession) verifyMatchedComments(matches textMatches, returned []core.StoredTicket) error {
	var commentIDs []string
	for _, ticket := range returned {
		commentIDs = append(commentIDs, matches.commentsByTicket[ticket.TicketID]...)
	}
	if len(commentIDs) == 0 {
		return nil
	}
	commentBuckets := make(map[int]bool, len(commentIDs))
	if err := s.tx.readRowsByKey("ticket_comments", deduplicateSorted(commentIDs), commentBuckets, nil); err != nil {
		return err
	}
	return verifyBucketsAndTable(s.tx.conn, s.tx.key, "ticket_comments", commentBuckets)
}

// verifyAllClaims verifies local_claims as a whole, as a filter on claims requires.
func (s *sqliteSession) verifyAllClaims() error {
	failingRows, failingBuckets, err := verifyTableIntegrity(s.tx.conn, s.tx.key, "local_claims")
	if err != nil {
		return classifySQLiteErr(err, "verify local_claims")
	}
	if failingRows > 0 || failingBuckets > 0 {
		return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "local_claims table failed integrity verification"}
	}
	return nil
}

func (s *sqliteSession) verifyTicketAndLabelBuckets(ticketBuckets, labelBuckets map[int]bool) error {
	if len(ticketBuckets) > 0 {
		if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "tickets", ticketBuckets); err != nil {
			return err
		}
	}
	if len(labelBuckets) > 0 {
		return verifyBucketsAndTable(s.tx.conn, s.tx.key, "ticket_labels", labelBuckets)
	}
	return nil
}

func (s *sqliteSession) LoadAncestors(ticketIDs []string) (map[string]core.StoredTicket, error) {
	out := make(map[string]core.StoredTicket)
	if len(ticketIDs) == 0 {
		return out, nil
	}
	visited := make(map[string]bool, len(ticketIDs))
	buckets := make(map[int]bool, len(ticketIDs))
	frontier := deduplicateSorted(ticketIDs)

	for len(frontier) > 0 {
		var unseen []string
		for _, id := range frontier {
			if !visited[id] {
				visited[id] = true
				unseen = append(unseen, id)
			}
		}
		if len(unseen) == 0 {
			break
		}
		var nextFrontier []string
		if err := s.tx.readRowsByKey("tickets", unseen, buckets, func(row authenticatedRow) error {
			t := scanStoredTicket(row.Stmt)
			out[t.TicketID] = t
			if t.Parent != nil && !visited[*t.Parent] {
				nextFrontier = append(nextFrontier, *t.Parent)
			}
			return nil
		}); err != nil {
			return nil, err
		}
		frontier = deduplicateSorted(nextFrontier)
	}
	if len(buckets) > 0 {
		if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "tickets", buckets); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *sqliteSession) LoadSubtrees(rootIDs []string, maxDepth int) (map[string]core.StoredTicket, error) {
	out := make(map[string]core.StoredTicket)
	if len(rootIDs) == 0 {
		return out, nil
	}
	roots := deduplicateSorted(rootIDs)
	visited := make(map[string]bool, len(roots))
	buckets := make(map[int]bool, len(roots))
	var frontier []string

	for _, id := range roots {
		visited[id] = true
	}
	if err := s.tx.readRowsByKey("tickets", roots, buckets, func(row authenticatedRow) error {
		out[row.pk] = scanStoredTicket(row.Stmt)
		frontier = append(frontier, row.pk)
		return nil
	}); err != nil {
		return nil, err
	}

	depth := 0
	for len(frontier) > 0 {
		if maxDepth > 0 && depth >= maxDepth {
			break
		}
		var next []string
		for start := 0; start < len(frontier); start += bucketQueryChunkLen {
			end := min(start+bucketQueryChunkLen, len(frontier))
			chunk := frontier[start:end]
			if err := s.tx.readRows(rowQuery{
				table:   "tickets",
				clauses: fmt.Sprintf(`WHERE t.parent IN (%s)`, placeholders(len(chunk))),
				args:    stringSliceArgs(chunk),
			}, buckets, func(row authenticatedRow) error {
				if !visited[row.pk] {
					visited[row.pk] = true
					out[row.pk] = scanStoredTicket(row.Stmt)
					next = append(next, row.pk)
				}
				return nil
			}); err != nil {
				return nil, err
			}
		}
		frontier = next
		depth++
	}

	if len(buckets) > 0 {
		if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "tickets", buckets); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *sqliteSession) LoadRelationships(ticketIDs []string) (map[string]core.TicketRelationships, error) {
	out := make(map[string]core.TicketRelationships)
	if len(ticketIDs) == 0 {
		return out, nil
	}
	uniq := deduplicateSorted(ticketIDs)
	wanted := make(map[string]bool, len(uniq))
	for _, id := range uniq {
		wanted[id] = true
	}

	seenPK := make(map[string]bool)
	buckets := make(map[int]bool)

	for start := 0; start < len(uniq); start += ticketQueryChunkLen {
		end := min(start+ticketQueryChunkLen, len(uniq))
		chunk := uniq[start:end]
		ph := placeholders(len(chunk))
		args := make([]any, 0, len(chunk)*2)
		for _, id := range chunk {
			args = append(args, id)
		}
		for _, id := range chunk {
			args = append(args, id)
		}
		if err := s.tx.readRows(rowQuery{
			table:   "ticket_relationships",
			clauses: fmt.Sprintf(`WHERE r.a_id IN (%s) OR r.b_id IN (%s)`, ph, ph),
			args:    args,
		}, buckets, func(row authenticatedRow) error {
			if seenPK[row.pk] {
				return nil
			}
			seenPK[row.pk] = true
			kind := row.ColumnText(2)
			aID := row.ColumnText(3)
			bID := row.ColumnText(4)
			switch kind {
			case "blocked_by":
				if wanted[aID] {
					r := out[aID]
					r.BlockedBy = append(r.BlockedBy, bID)
					out[aID] = r
				}
				if wanted[bID] {
					r := out[bID]
					r.Blocks = append(r.Blocks, aID)
					out[bID] = r
				}
			case "related_to":
				if wanted[aID] {
					r := out[aID]
					r.RelatedTo = append(r.RelatedTo, bID)
					out[aID] = r
				}
				if wanted[bID] {
					r := out[bID]
					r.RelatedTo = append(r.RelatedTo, aID)
					out[bID] = r
				}
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}

	if len(buckets) > 0 {
		if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "ticket_relationships", buckets); err != nil {
			return nil, err
		}
	}
	for id, r := range out {
		slices.Sort(r.BlockedBy)
		slices.Sort(r.Blocks)
		slices.Sort(r.RelatedTo)
		out[id] = r
	}
	return out, nil
}

func (s *sqliteSession) LoadActiveGraph() (core.ActiveGraph, error) {
	for _, tbl := range []string{"tickets", "ticket_relationships"} {
		fr, fb, err := verifyTableIntegrity(s.tx.conn, s.tx.key, tbl)
		if err != nil {
			return core.ActiveGraph{}, classifySQLiteErr(err, "verify "+tbl)
		}
		if fr > 0 || fb > 0 {
			return core.ActiveGraph{}, &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("%s table failed integrity verification", tbl)}
		}
	}

	layout, err := layoutForTable("tickets")
	if err != nil {
		return core.ActiveGraph{}, err
	}
	tickets := make(map[string]core.StoredTicket)
	if err := sqlitex.ExecuteTransient(s.tx.conn, fmt.Sprintf(`SELECT %s FROM tickets;`, layout.columns), &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			t := scanStoredTicket(stmt)
			tickets[t.TicketID] = t
			return nil
		},
	}); err != nil {
		return core.ActiveGraph{}, err
	}

	var blockedBy [][2]string
	var related [][2]string
	if err := sqlitex.ExecuteTransient(s.tx.conn, `SELECT kind, a_id, b_id FROM ticket_relationships;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			switch stmt.ColumnText(0) {
			case "blocked_by":
				blockedBy = append(blockedBy, [2]string{stmt.ColumnText(1), stmt.ColumnText(2)})
			case "related_to":
				related = append(related, [2]string{stmt.ColumnText(1), stmt.ColumnText(2)})
			}
			return nil
		},
	}); err != nil {
		return core.ActiveGraph{}, err
	}

	sortEdgePairs(blockedBy)
	sortEdgePairs(related)
	return core.ActiveGraph{
		Tickets:   tickets,
		BlockedBy: blockedBy,
		Related:   related,
	}, nil
}

func sortEdgePairs(edges [][2]string) {
	slices.SortFunc(edges, func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
}

func (s *sqliteSession) LoadLabels(ticketIDs []string) (map[string]map[string]string, error) {
	out := make(map[string]map[string]string)
	if len(ticketIDs) == 0 {
		return out, nil
	}
	uniq := deduplicateSorted(ticketIDs)
	buckets := make(map[int]bool)

	for start := 0; start < len(uniq); start += bucketQueryChunkLen {
		end := min(start+bucketQueryChunkLen, len(uniq))
		chunk := uniq[start:end]
		if err := s.tx.readRows(rowQuery{
			table:   "ticket_labels",
			clauses: fmt.Sprintf(`WHERE l.ticket_id IN (%s)`, placeholders(len(chunk))),
			args:    stringSliceArgs(chunk),
		}, buckets, func(row authenticatedRow) error {
			tid := row.ColumnText(2)
			m := out[tid]
			if m == nil {
				m = make(map[string]string)
				out[tid] = m
			}
			m[row.ColumnText(4)] = row.ColumnText(5)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if len(buckets) > 0 {
		if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "ticket_labels", buckets); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ListLabels verifies the labels it counts, the tickets that own them, and the rows that
// decide the filters. It reads the labels of closed tickets too, because it counts them.
func (s *sqliteSession) ListLabels(ancestors, descendants core.PresenceFilter) ([]core.StoredLabelCount, error) {
	owners := core.TicketQuery{Ancestors: ancestors, Descendants: descendants}
	ticketBuckets := make(map[int]bool)
	labelBuckets := make(map[int]bool)
	if ancestors == core.PresenceAny && descendants == core.PresenceAny {
		// Every label counts, so verify every bucket. That also detects a deleted label.
		for bucket := range bucketCount {
			labelBuckets[bucket] = true
		}
	}
	if err := s.readFilterRows(owners, `t.ticket_id IN (SELECT ticket_id FROM ticket_labels)`, nil, ticketBuckets, labelBuckets); err != nil {
		return nil, err
	}

	// A label without an owner passes no filter, so check for a deleted owner or altered label.
	if err := sqlitex.ExecuteTransient(s.tx.conn, `SELECT l.pk, l.ticket_id FROM ticket_labels l WHERE NOT EXISTS (SELECT 1 FROM tickets t WHERE t.ticket_id = l.ticket_id);`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			labelBuckets[bucketOf(stmt.ColumnText(0))] = true
			ticketBuckets[bucketOf(stmt.ColumnText(1))] = true
			return nil
		},
	}); err != nil {
		return nil, classifySQLiteErr(err, "select labels without a ticket")
	}

	// This only selects the labels to count. The rows are authenticated below.
	clauses, args := buildTicketFilterSQL(owners, "", nil)
	labelQuery := `SELECT l.pk FROM ticket_labels l JOIN tickets t ON t.ticket_id = l.ticket_id`
	if len(clauses) > 0 {
		labelQuery += ` WHERE ` + strings.Join(clauses, ` AND `)
	}
	unreadLabels := make(map[string]bool)
	if err := sqlitex.ExecuteTransient(s.tx.conn, labelQuery, &sqlitex.ExecOptions{
		Args: args,
		ResultFunc: func(stmt *sqlite.Stmt) error {
			pk := stmt.ColumnText(0)
			unreadLabels[pk] = true
			labelBuckets[bucketOf(pk)] = true
			return nil
		},
	}); err != nil {
		return nil, classifySQLiteErr(err, "select labels to count")
	}

	type keyValue struct {
		keyLower string
		value    string
	}
	labelsByOwner := make(map[string][]keyValue)
	if err := verifyBucketsAndReadRows(s.tx.conn, s.tx.key, "ticket_labels", labelBuckets, func(row authenticatedRow) error {
		if !unreadLabels[row.pk] {
			return nil
		}
		delete(unreadLabels, row.pk)
		ownerID := row.ColumnText(2)
		labelsByOwner[ownerID] = append(labelsByOwner[ownerID], keyValue{keyLower: row.ColumnText(3), value: row.ColumnText(5)})
		ticketBuckets[bucketOf(ownerID)] = true
		return nil
	}); err != nil {
		return nil, err
	}
	for pk := range unreadLabels {
		return nil, rowTamperedError("ticket_labels", pk) // Stored under the wrong bucket_id.
	}

	// An owner that is missing or stored under the wrong bucket_id fails its bucket's check.
	counts := make(map[keyValue]*core.StoredLabelCount)
	if err := verifyBucketsAndReadRows(s.tx.conn, s.tx.key, "tickets", ticketBuckets, func(row authenticatedRow) error {
		labels, ownsLabels := labelsByOwner[row.pk]
		if !ownsLabels {
			return nil
		}
		state := scanStoredTicket(row.Stmt).State
		for _, label := range labels {
			count := counts[label]
			if count == nil {
				count = &core.StoredLabelCount{KeyLower: label.keyLower, Value: label.value}
				counts[label] = count
			}
			count.Total++
			switch state {
			case crdt.StateOpen:
				count.Open++
			case crdt.StateDeferred:
				count.Deferred++
			case crdt.StateClosed:
				count.Closed++
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	var out []core.StoredLabelCount
	for _, count := range counts {
		out = append(out, *count)
	}
	slices.SortFunc(out, func(a, b core.StoredLabelCount) int {
		return cmp.Or(strings.Compare(a.KeyLower, b.KeyLower), strings.Compare(a.Value, b.Value))
	})
	return out, nil
}

func (s *sqliteSession) GetComment(commentID string) (core.StoredComment, bool, error) {
	commentBuckets := make(map[int]bool)
	var got core.StoredComment
	found := false
	if err := s.tx.readRowsByKey("ticket_comments", []string{commentID}, commentBuckets, func(row authenticatedRow) error {
		found = true
		var err error
		got, err = scanStoredComment(row.Stmt)
		return err
	}); err != nil {
		return core.StoredComment{}, false, err
	}
	if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "ticket_comments", commentBuckets); err != nil {
		return core.StoredComment{}, false, err
	}
	if !found {
		return core.StoredComment{}, false, nil
	}
	// Also verify the owning ticket so orphaned/tampered parent rows are caught.
	ticketBuckets := make(map[int]bool)
	if err := s.tx.readRowsByKey("tickets", []string{got.TicketID}, ticketBuckets, nil); err != nil {
		return core.StoredComment{}, false, err
	}
	if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "tickets", ticketBuckets); err != nil {
		return core.StoredComment{}, false, err
	}
	return got, true, nil
}

func (s *sqliteSession) LoadComments(ticketIDs []string) (map[string][]core.StoredComment, error) {
	out := make(map[string][]core.StoredComment)
	if len(ticketIDs) == 0 {
		return out, nil
	}
	uniq := deduplicateSorted(ticketIDs)
	buckets := make(map[int]bool)

	for start := 0; start < len(uniq); start += bucketQueryChunkLen {
		end := min(start+bucketQueryChunkLen, len(uniq))
		chunk := uniq[start:end]
		if err := s.tx.readRows(rowQuery{
			table:   "ticket_comments",
			clauses: fmt.Sprintf(`WHERE c.ticket_id IN (%s) ORDER BY c.ticket_id ASC, c.ord ASC`, placeholders(len(chunk))),
			args:    stringSliceArgs(chunk),
		}, buckets, func(row authenticatedRow) error {
			c, err := scanStoredComment(row.Stmt)
			if err != nil {
				return err
			}
			out[c.TicketID] = append(out[c.TicketID], c)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if len(buckets) > 0 {
		if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "ticket_comments", buckets); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *sqliteSession) SearchComments(q core.CommentQuery) ([]core.StoredComment, error) {
	if q.TicketIDs != nil && len(q.TicketIDs) == 0 {
		return nil, nil
	}
	ftsQuery := escapeFTSQuery(q.SearchQuery)
	if ftsQuery == "" {
		return nil, nil
	}

	var allowedTickets map[string]bool
	if q.TicketIDs != nil {
		allowedTickets = make(map[string]bool, len(q.TicketIDs))
		for _, id := range q.TicketIDs {
			allowedTickets[id] = true
		}
	}

	candidateSet := make(map[string]bool)
	ticketBuckets := make(map[int]bool)
	commentBuckets := make(map[int]bool)
	if err := sqlitex.ExecuteTransient(s.tx.conn, `SELECT comment_id, ticket_id, EXISTS (SELECT 1 FROM ticket_comments c JOIN tickets t ON t.ticket_id = c.ticket_id WHERE c.comment_id = comments_fts.comment_id AND c.ticket_id = comments_fts.ticket_id) FROM comments_fts WHERE comments_fts MATCH ?;`, &sqlitex.ExecOptions{
		Args: []any{ftsQuery},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			cid := stmt.ColumnText(0)
			tid := stmt.ColumnText(1)
			if allowedTickets != nil && !allowedTickets[tid] {
				return nil
			}
			candidateSet[cid] = true
			if hasRowsAsIndexed := stmt.ColumnBool(2); !hasRowsAsIndexed {
				// The query below may skip this match, so check here for rows that were
				// deleted, or a comment that was moved to another ticket.
				commentBuckets[bucketOf(cid)] = true
				ticketBuckets[bucketOf(tid)] = true
			}
			return nil
		},
	}); err != nil {
		return nil, classifySQLiteErr(err, "search comments_fts")
	}
	if len(candidateSet) == 0 {
		return nil, nil
	}
	candidateCIDs := sortedSetKeys(candidateSet)

	if q.TicketFilter.Claimed != nil {
		if err := s.verifyAllClaims(); err != nil {
			return nil, err
		}
	}

	labelBuckets := make(map[int]bool)
	ownerIDs := make(map[string]bool)
	out := make([]core.StoredComment, 0, len(candidateCIDs))

	for start := 0; start < len(candidateCIDs); start += ticketQueryChunkLen {
		end := min(start+ticketQueryChunkLen, len(candidateCIDs))
		chunk := candidateCIDs[start:end]
		chunkClause := fmt.Sprintf(`c.comment_id IN (%s)`, placeholders(len(chunk)))
		chunkArgs := stringSliceArgs(chunk)
		// Candidates come from ticket_comments, because the search index is not authenticated.
		ownerCommentClause, ownerCommentArgs := chunkClause, chunkArgs
		if q.CommentAuthorLower != nil {
			ownerCommentClause += ` AND c.author_lower = ?`
			ownerCommentArgs = append(slices.Clone(chunkArgs), *q.CommentAuthorLower)
		}
		ownerClause := `t.ticket_id IN (SELECT c.ticket_id FROM ticket_comments c WHERE ` + ownerCommentClause + `)`
		if err := s.readFilterRows(q.TicketFilter, ownerClause, ownerCommentArgs, ticketBuckets, labelBuckets); err != nil {
			return nil, err
		}
		clauses, args := buildTicketFilterSQL(q.TicketFilter, chunkClause, chunkArgs)
		if err := s.tx.readRows(rowQuery{
			table:   "ticket_comments",
			clauses: `JOIN tickets t ON t.ticket_id = c.ticket_id WHERE ` + strings.Join(clauses, ` AND `),
			args:    args,
		}, commentBuckets, func(row authenticatedRow) error {
			// The author is compared here, after the row check, because a comment whose
			// author was altered would otherwise be left out unnoticed.
			if q.CommentAuthorLower != nil && row.ColumnText(5) != *q.CommentAuthorLower {
				return nil
			}
			c, err := scanStoredComment(row.Stmt)
			if err != nil {
				return err
			}
			ownerIDs[c.TicketID] = true
			out = append(out, c)
			return nil
		}); err != nil {
			return nil, err
		}
	}

	if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "ticket_comments", commentBuckets); err != nil {
		return nil, err
	}
	if err := s.tx.readRowsByKey("tickets", sortedSetKeys(ownerIDs), ticketBuckets, nil); err != nil {
		return nil, err
	}
	if err := s.verifyTicketAndLabelBuckets(ticketBuckets, labelBuckets); err != nil {
		return nil, err
	}

	slices.SortFunc(out, func(a, b core.StoredComment) int {
		if c := cmp.Compare(a.CreatedAtMS, b.CreatedAtMS); c != 0 {
			return c
		}
		if c := strings.Compare(a.TicketID, b.TicketID); c != 0 {
			return c
		}
		return strings.Compare(a.CommentID, b.CommentID)
	})
	return out, nil
}

// scanClaim reads the columns of the local_claims layout (see layoutForTable).
func scanClaim(stmt *sqlite.Stmt) (core.ClaimRecord, error) {
	claim := core.ClaimRecord{
		TicketID:    stmt.ColumnText(0),
		ClaimAuthor: stmt.ColumnText(3),
		ClaimedAtMS: stmt.ColumnInt64(4),
	}
	if stmt.ColumnLen(2) != len(claim.TokenDigest) {
		return core.ClaimRecord{}, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "invalid claim token digest length"}
	}
	stmt.ColumnBytes(2, claim.TokenDigest[:])
	return claim, nil
}

func (s *sqliteSession) GetClaim(ticketID string) (core.ClaimRecord, bool, error) {
	claims, err := s.LoadClaims([]string{ticketID})
	if err != nil {
		return core.ClaimRecord{}, false, err
	}
	claim, found := claims[ticketID]
	return claim, found, nil
}

func (s *sqliteSession) LoadClaims(ticketIDs []string) (map[string]core.ClaimRecord, error) {
	out := make(map[string]core.ClaimRecord)
	if len(ticketIDs) == 0 {
		return out, nil
	}
	buckets := make(map[int]bool, len(ticketIDs))
	if err := s.tx.readRowsByKey("local_claims", deduplicateSorted(ticketIDs), buckets, func(row authenticatedRow) error {
		claim, err := scanClaim(row.Stmt)
		if err != nil {
			return err
		}
		out[claim.TicketID] = claim
		return nil
	}); err != nil {
		return nil, err
	}
	if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "local_claims", buckets); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *sqliteSession) ReadTallies() (core.WorkspaceTallies, error) {
	fr, fb, err := verifyTableIntegrity(s.tx.conn, s.tx.key, "workspace_tallies")
	if err != nil {
		return core.WorkspaceTallies{}, classifySQLiteErr(err, "verify workspace_tallies")
	}
	if fr > 0 || fb > 0 {
		return core.WorkspaceTallies{}, &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "workspace_tallies table failed integrity verification"}
	}

	byState := map[crdt.State]core.StateTally{
		crdt.StateOpen:     {},
		crdt.StateDeferred: {},
		crdt.StateClosed:   {},
	}
	if err := sqlitex.ExecuteTransient(s.tx.conn, `SELECT state, ticket_count, comment_count FROM workspace_tallies;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			st := crdt.State(stmt.ColumnText(0))
			byState[st] = core.StateTally{
				Tickets:  int(stmt.ColumnInt64(1)),
				Comments: int(stmt.ColumnInt64(2)),
			}
			return nil
		},
	}); err != nil {
		return core.WorkspaceTallies{}, err
	}
	return core.WorkspaceTallies{ByState: byState}, nil
}

// OperationsForTickets returns the operations that touch ticketIDs in log order. It fails
// with StorageWorkspaceTampered if an operation is missing from the log's sequence, or if
// they do not reduce to the tickets' stored rows, so callers never decide from
// operations that contradict those rows.
func (s *sqliteSession) OperationsForTickets(ticketIDs []string) ([]crdt.Operation, error) {
	if len(ticketIDs) == 0 {
		return nil, nil
	}
	uniq := deduplicateSorted(ticketIDs)
	loaded := make(map[string]sequencedOp)
	buckets := make(map[int]bool)
	if err := s.tx.loadNeighborhoodOps(uniq, loaded, buckets); err != nil {
		return nil, err
	}
	if _, err := s.tx.nextOperationSeq(buckets); err != nil {
		return nil, err
	}
	if len(buckets) > 0 {
		if err := verifyBucketsAndTable(s.tx.conn, s.tx.key, "operations", buckets); err != nil {
			return nil, err
		}
	}
	seqOps := make([]sequencedOp, 0, len(loaded))
	for _, so := range loaded {
		seqOps = append(seqOps, so)
	}
	slices.SortFunc(seqOps, func(a, b sequencedOp) int {
		return cmp.Compare(a.seq, b.seq)
	})
	out := make([]crdt.Operation, len(seqOps))
	for i, so := range seqOps {
		out[i] = so.op
	}
	if err := s.tx.verifyTicketsMatchOperations(uniq, out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func deduplicateSorted(ss []string) []string {
	if len(ss) == 0 {
		return nil
	}
	cp := slices.Clone(ss)
	slices.Sort(cp)
	return slices.Compact(cp)
}

func hasUnicode61Token(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}
