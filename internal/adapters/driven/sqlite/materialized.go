package sqlite

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

type existingTicketRow struct {
	rowID  int64
	state  string
	rowMAC []byte
}

type desiredTicketRow struct {
	ticketID           string
	bucketID           int
	title              string
	description        string
	acceptanceCriteria string
	priority           string
	state              string
	author             string
	authorLower        string
	parent             *string
	createdAtMS        int64
	rowMAC             []byte
}

type desiredLabelRow struct {
	pk       string
	bucketID int
	ticketID string
	keyLower string
	key      string
	value    string
	rowMAC   []byte
}

type existingCommentRow struct {
	rowID    int64
	ticketID string
	rowMAC   []byte
}

type desiredCommentRow struct {
	commentID string
	bucketID  int
	ticketID  string
	ord       int
	author    string
	authorLow string
	body      string
	createdMS int64
	divJSON   string
	rowMAC    []byte
}

type desiredRelRow struct {
	pk       string
	bucketID int
	kind     string
	aID      string
	bID      string
	value    string
	rowMAC   []byte
}

// materializedRows holds the rows that a reduction requires, keyed by primary key.
type materializedRows struct {
	tickets       map[string]desiredTicketRow
	labels        map[string]desiredLabelRow
	comments      map[string]desiredCommentRow
	relationships map[string]desiredRelRow
}

// storedRows holds what a write needs to know about rows already in the materialized
// tables, keyed by primary key. For labels and relationships that is only the row MAC.
type storedRows struct {
	tickets       map[string]existingTicketRow
	labels        map[string][]byte
	comments      map[string]existingCommentRow
	relationships map[string][]byte
}

// rowMACsByTable maps a materialized table's name to its row MACs, keyed by primary key.
// A row MAC covers every column, so two rows with equal MACs are equal.
type rowMACsByTable map[string]map[string][]byte

// buildMaterializedRows computes the rows that reduced requires for the tickets that
// includes selects, and for every active relationship that touches one of them.
func buildMaterializedRows(key []byte, reduced crdt.ReducedState, includes func(ticketID string) bool) (materializedRows, error) {
	rows := materializedRows{
		tickets:       make(map[string]desiredTicketRow),
		labels:        make(map[string]desiredLabelRow),
		comments:      make(map[string]desiredCommentRow),
		relationships: make(map[string]desiredRelRow),
	}

	for tid, mt := range reduced.Tickets {
		if !includes(tid) {
			continue
		}
		cMS := int64(mt.CreatedAtMS) // #nosec G115 -- bounded by MaxSafeUint
		tBid := bucketOf(tid)
		authorLower := crdt.ASCIILower(mt.Author)
		tMAC := computeRowMAC(key, "tickets", []colVal{
			textCol(tid),
			intCol(int64(tBid)),
			textCol(mt.Title),
			textCol(mt.Description),
			textCol(mt.AcceptanceCriteria),
			textCol(string(mt.Priority)),
			textCol(string(mt.State)),
			textCol(mt.Author),
			textCol(authorLower),
			nullableTextCol(mt.Parent),
			intCol(cMS),
		})
		rows.tickets[tid] = desiredTicketRow{
			ticketID:           tid,
			bucketID:           tBid,
			title:              mt.Title,
			description:        mt.Description,
			acceptanceCriteria: mt.AcceptanceCriteria,
			priority:           string(mt.Priority),
			state:              string(mt.State),
			author:             mt.Author,
			authorLower:        authorLower,
			parent:             mt.Parent,
			createdAtMS:        cMS,
			rowMAC:             tMAC,
		}

		for k, v := range mt.Labels {
			kl := crdt.ASCIILower(k)
			pk := tid + "\x00" + kl
			lBid := bucketOf(pk)
			lMAC := computeRowMAC(key, "ticket_labels", []colVal{
				textCol(pk), intCol(int64(lBid)), textCol(tid), textCol(kl), textCol(k), textCol(v),
			})
			rows.labels[pk] = desiredLabelRow{
				pk:       pk,
				bucketID: lBid,
				ticketID: tid,
				keyLower: kl,
				key:      k,
				value:    v,
				rowMAC:   lMAC,
			}
		}

		for ord, c := range mt.Comments {
			ccMS := int64(c.CreatedAtMS) // #nosec G115 -- bounded by MaxSafeUint
			cBid := bucketOf(c.CommentID)
			cAuthorLow := crdt.ASCIILower(c.Author)
			divJSON, err := encodePossiblyDivergedSlots(c.PossiblyDivergedSlots)
			if err != nil {
				return materializedRows{}, err
			}
			cMAC := computeRowMAC(key, "ticket_comments", []colVal{
				textCol(c.CommentID),
				intCol(int64(cBid)),
				textCol(tid),
				intCol(int64(ord)),
				textCol(c.Author),
				textCol(cAuthorLow),
				textCol(c.Body),
				intCol(ccMS),
				textCol(divJSON),
			})
			rows.comments[c.CommentID] = desiredCommentRow{
				commentID: c.CommentID,
				bucketID:  cBid,
				ticketID:  tid,
				ord:       ord,
				author:    c.Author,
				authorLow: cAuthorLow,
				body:      c.Body,
				createdMS: ccMS,
				divJSON:   divJSON,
				rowMAC:    cMAC,
			}
		}
	}

	for _, e := range reduced.ActiveBlockedBy {
		if !includes(e[0]) && !includes(e[1]) {
			continue
		}
		pk := blockedByRowKey(e[0], e[1])
		rBid := bucketOf(pk)
		rMAC := computeRowMAC(key, "ticket_relationships", []colVal{
			textCol(pk), intCol(int64(rBid)), textCol("blocked_by"), textCol(e[0]), textCol(e[1]), textCol("active"),
		})
		rows.relationships[pk] = desiredRelRow{
			pk: pk, bucketID: rBid, kind: "blocked_by", aID: e[0], bID: e[1], value: "active", rowMAC: rMAC,
		}
	}
	for _, pair := range reduced.ActiveRelated {
		if !includes(pair[0]) && !includes(pair[1]) {
			continue
		}
		pk := relatedRowKey(pair[0], pair[1])
		rBid := bucketOf(pk)
		rMAC := computeRowMAC(key, "ticket_relationships", []colVal{
			textCol(pk), intCol(int64(rBid)), textCol("related_to"), textCol(pair[0]), textCol(pair[1]), textCol("present"),
		})
		rows.relationships[pk] = desiredRelRow{
			pk: pk, bucketID: rBid, kind: "related_to", aID: pair[0], bID: pair[1], value: "present", rowMAC: rMAC,
		}
	}
	return rows, nil
}

// blockedByRowKey returns the primary key of the ticket_relationships row for a blocking
// relationship. The blocked ticket comes first, whichever ID sorts first.
func blockedByRowKey(blockedID, blockerID string) string {
	return "blk\x00" + blockedID + "\x00" + blockerID
}

// relatedRowKey returns the primary key of the ticket_relationships row for a related pair,
// given in ascending order.
func relatedRowKey(firstID, secondID string) string {
	return "rel\x00" + firstID + "\x00" + secondID
}

// relationshipRowKey returns the primary key of the ticket_relationships row that op requires
// while it is in effect. It returns false if op requires none, because it clears a
// relationship or is not a relationship operation.
func relationshipRowKey(op crdt.Operation) (string, bool) {
	first, second := op.Endpoints[0], op.Endpoints[1]
	switch {
	case op.OpType == crdt.OpBlockingSet && op.Payload.BlockingDirection == crdt.BlockingABlockedByB:
		return blockedByRowKey(first, second), true
	case op.OpType == crdt.OpBlockingSet && op.Payload.BlockingDirection == crdt.BlockingBBlockedByA:
		return blockedByRowKey(second, first), true
	case op.OpType == crdt.OpRelatedSet && op.Payload.RelatedState == crdt.RelatedPresent:
		return relatedRowKey(first, second), true
	default:
		return "", false
	}
}

func (r materializedRows) rowMACs() rowMACsByTable {
	return rowMACsByTable{
		"tickets":              collectRowMACs(r.tickets, func(row desiredTicketRow) []byte { return row.rowMAC }),
		"ticket_labels":        collectRowMACs(r.labels, func(row desiredLabelRow) []byte { return row.rowMAC }),
		"ticket_comments":      collectRowMACs(r.comments, func(row desiredCommentRow) []byte { return row.rowMAC }),
		"ticket_relationships": collectRowMACs(r.relationships, func(row desiredRelRow) []byte { return row.rowMAC }),
	}
}

func (r storedRows) rowMACs() rowMACsByTable {
	return rowMACsByTable{
		"tickets":              collectRowMACs(r.tickets, func(row existingTicketRow) []byte { return row.rowMAC }),
		"ticket_labels":        r.labels,
		"ticket_comments":      collectRowMACs(r.comments, func(row existingCommentRow) []byte { return row.rowMAC }),
		"ticket_relationships": r.relationships,
	}
}

func collectRowMACs[Row any](rows map[string]Row, rowMAC func(Row) []byte) map[string][]byte {
	macs := make(map[string][]byte, len(rows))
	for pk, row := range rows {
		macs[pk] = rowMAC(row)
	}
	return macs
}

// compareWithOperations compares the stored rows of each table in stored with the rows
// that the operations require, and describes every table that differs.
func compareWithOperations(stored, required rowMACsByTable) []core.MaterializedTableDrift {
	var drifts []core.MaterializedTableDrift
	for _, table := range slices.Sorted(maps.Keys(stored)) {
		drift := core.MaterializedTableDrift{TableName: table}
		ticketIDs := make(map[string]bool)
		noteTickets := func(pk string) {
			for _, ticketID := range ticketsInPrimaryKey(table, pk) {
				ticketIDs[ticketID] = true
			}
		}
		for pk, requiredMAC := range required[table] {
			storedMAC, isStored := stored[table][pk]
			switch {
			case !isStored:
				drift.MissingRows++
				noteTickets(pk)
			case !bytes.Equal(storedMAC, requiredMAC):
				drift.ChangedRows++
				noteTickets(pk)
			}
		}
		for pk := range stored[table] {
			if _, isRequired := required[table][pk]; !isRequired {
				drift.ExtraRows++
				noteTickets(pk)
			}
		}
		if len(ticketIDs) > 0 {
			drift.TicketIDs = sortedSetKeys(ticketIDs)
			drifts = append(drifts, drift)
		}
	}
	return drifts
}

// ticketsInPrimaryKey returns the tickets that a materialized row belongs to.
func ticketsInPrimaryKey(table, pk string) []string {
	parts := strings.Split(pk, "\x00")
	switch table {
	case "ticket_labels":
		return parts[:1]
	case "ticket_relationships":
		return parts[1:]
	case "ticket_comments":
		// A comment ID is its ticket's ID followed by "-c" and a suffix.
		return []string{pk[:max(strings.LastIndex(pk, "-"), 0)]}
	default:
		return []string{pk}
	}
}

// requireRowsMatchOperations fails with StorageWorkspaceTampered unless stored, the rows
// of ticketIDs, is exactly what ops reduces to for those tickets. The caller must already
// have verified the buckets of both.
func requireRowsMatchOperations(key []byte, stored storedRows, ops []crdt.Operation, ticketIDs map[string]bool) error {
	required, err := buildMaterializedRows(key, crdt.Reduce(ops), func(ticketID string) bool { return ticketIDs[ticketID] })
	if err != nil {
		return err
	}
	if drifts := compareWithOperations(stored.rowMACs(), required.rowMACs()); len(drifts) > 0 {
		return &core.StorageError{
			Kind:    core.StorageWorkspaceTampered,
			Message: fmt.Sprintf("table %s disagrees with the operations log (%s)", drifts[0].TableName, strings.Join(drifts[0].TicketIDs, ", ")),
		}
	}
	return nil
}

// verifyTicketsMatchOperations checks the stored rows of ticketIDs against ops, which must
// be every stored operation that touches them, with their buckets already verified.
func (tx *sqliteTx) verifyTicketsMatchOperations(ticketIDs []string, ops []crdt.Operation) error {
	buckets := map[string]map[int]bool{
		"tickets":              make(map[int]bool),
		"ticket_labels":        make(map[int]bool),
		"ticket_comments":      make(map[int]bool),
		"ticket_relationships": make(map[int]bool),
	}
	included := make(map[string]bool, len(ticketIDs))
	for _, ticketID := range ticketIDs {
		included[ticketID] = true
		buckets["tickets"][bucketOf(ticketID)] = true
	}
	peerStubs, err := tx.externalPeerStubs(ops, included, buckets["tickets"])
	if err != nil {
		return err
	}

	var stored storedRows
	if stored.tickets, err = tx.loadExistingTickets(ticketIDs, buckets["tickets"]); err != nil {
		return err
	}
	if stored.labels, err = tx.loadExistingLabels(ticketIDs, buckets["ticket_labels"]); err != nil {
		return err
	}
	if stored.comments, err = tx.loadExistingComments(ticketIDs, buckets["ticket_comments"]); err != nil {
		return err
	}
	if stored.relationships, err = tx.loadExistingRelationships(ticketIDs, buckets["ticket_relationships"]); err != nil {
		return err
	}
	for _, table := range slices.Sorted(maps.Keys(buckets)) {
		if len(buckets[table]) == 0 {
			continue
		}
		if err := verifyBucketsAndTable(tx.conn, tx.key, table, buckets[table]); err != nil {
			return err
		}
	}
	return requireRowsMatchOperations(tx.key, stored, slices.Concat(ops, peerStubs), included)
}

// externalPeerStubs returns operations that stand in for the relationship peers in ops
// that are outside included. Reducing ops with them gives the included tickets the same
// rows as reducing the whole log, without loading the peers' own operations: only whether
// a peer is deleted matters, and the tickets table answers that. It adds each peer's
// bucket to ticketBuckets, which the caller must verify.
func (tx *sqliteTx) externalPeerStubs(ops []crdt.Operation, included map[string]bool, ticketBuckets map[int]bool) ([]crdt.Operation, error) {
	peerSet := make(map[string]bool)
	for _, op := range ops {
		if op.OpType != crdt.OpBlockingSet && op.OpType != crdt.OpRelatedSet {
			continue
		}
		for _, endpoint := range op.Endpoints {
			if !included[endpoint] {
				peerSet[endpoint] = true
			}
		}
	}
	peers := sortedSetKeys(peerSet)
	alive := make(map[string]bool, len(peers))
	if err := tx.readRowsByKey("tickets", peers, ticketBuckets, func(row authenticatedRow) error {
		alive[row.pk] = true
		return nil
	}); err != nil {
		return nil, err
	}

	stubs := make([]crdt.Operation, 0, len(peers)*2)
	for _, peerID := range peers {
		createID := "\x00stub-create-" + peerID
		stubs = append(stubs, crdt.Operation{
			OpID:       createID,
			ReplicaID:  "\x00stub",
			HLC:        crdt.HLC{PhysicalMS: 1},
			WallTimeMS: 1,
			Author:     "stub",
			TicketID:   peerID,
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: peerID, Priority: crdt.PriorityP2, State: crdt.StateOpen},
		})
		if !alive[peerID] {
			stubs = append(stubs, crdt.Operation{
				OpID:         "\x00stub-delete-" + peerID,
				CausalParent: &createID,
				ReplicaID:    "\x00stub",
				HLC:          crdt.HLC{PhysicalMS: 2},
				WallTimeMS:   2,
				Author:       "stub",
				TicketID:     peerID,
				OpType:       crdt.OpTicketDelete,
				Payload:      crdt.Payload{ObservedLeafOps: []string{createID}},
			})
		}
	}
	return stubs, nil
}

// findMaterializedDrift compares the materialized tables, except those in unverified, with
// a reduction of the whole operations log. The caller must have verified the log and every
// table that is compared.
func findMaterializedDrift(conn *sqlite.Conn, key []byte, unverified map[string]bool) ([]core.MaterializedTableDrift, error) {
	ops, err := loadAllOperations(conn)
	if err != nil {
		return nil, err
	}
	required, err := buildMaterializedRows(key, crdt.Reduce(ops), func(string) bool { return true })
	if err != nil {
		return nil, err
	}
	requiredMACs := required.rowMACs()

	stored := make(rowMACsByTable, len(requiredMACs))
	for table := range requiredMACs {
		if unverified[table] {
			continue
		}
		layout, err := layoutForTable(table)
		if err != nil {
			return nil, err
		}
		rowMACs := make(map[string][]byte)
		if err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`SELECT %s, row_mac FROM %s;`, layout.pkCol, table), &sqlitex.ExecOptions{
			ResultFunc: func(stmt *sqlite.Stmt) error {
				mac := make([]byte, stmt.ColumnLen(1))
				stmt.ColumnBytes(1, mac)
				rowMACs[stmt.ColumnText(0)] = mac
				return nil
			},
		}); err != nil {
			return nil, err
		}
		stored[table] = rowMACs
	}
	return compareWithOperations(stored, requiredMACs), nil
}
