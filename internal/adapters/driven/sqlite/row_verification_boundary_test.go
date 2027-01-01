//go:build boundary

package sqlite_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

var protectedTableNames = []string{
	"workspace_meta",
	"operations",
	"tickets",
	"ticket_labels",
	"ticket_relationships",
	"ticket_comments",
	"local_claims",
	"workspace_tallies",
}

// removeStrictTyping rewrites the stored schema so protected tables accept values of
// any type, as someone editing the database file could.
func removeStrictTyping(t *testing.T, dbPath string) {
	t.Helper()
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open %s: %v", dbPath, err)
	}
	defer func() { _ = conn.Close() }()
	for _, query := range []string{
		`PRAGMA writable_schema = ON;`,
		`UPDATE sqlite_schema SET sql = replace(sql, ') STRICT', ')') WHERE type = 'table';`,
	} {
		if err := sqlitex.ExecuteTransient(conn, query, nil); err != nil {
			t.Fatalf("given exec %q: %v", query, err)
		}
	}
}

func dumpProtectedAndSearchTables(t *testing.T, dbPath string) map[string][][]string {
	t.Helper()
	dump := make(map[string][][]string)
	tables := append([]string{"integrity_buckets", "integrity_tables", "tickets_fts", "comments_fts"}, protectedTableNames...)
	for _, table := range tables {
		dump[table] = dumpTableRows(t, dbPath, fmt.Sprintf(`SELECT * FROM %s ORDER BY 1, 2;`, table))
	}
	return dump
}

func encodeOperation(t *testing.T, op crdt.Operation) []byte {
	t.Helper()
	blob, err := json.Marshal(op)
	if err != nil {
		t.Fatalf("given encode operation: %v", err)
	}
	return blob
}

// The seeded workspace holds a claimed, labeled, commented open ticket, and a commented
// deferred ticket whose parent and related ticket is absent. The comment precedes the
// relationship, so an absent peer cannot affect the comment's possibly diverged slots.
const (
	openID     = "APP-000001"
	deferredID = "APP-000002"
	freshID    = "APP-000003"
	absentID   = "APP-999999"
	commentID  = "APP-000001-c000001"
	forgedCID  = "APP-000001-c999999"
)

func seedVerificationWorkspace(t *testing.T) (store *sqlite.Store, opts core.DiscoveryOptions, dbPath string, seed []crdt.Operation) {
	t.Helper()
	store = sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), t.TempDir(), "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	opts = core.DiscoveryOptions{ExplicitWorkspace: info.Path}
	seed = []crdt.Operation{
		{OpID: "op-create-1", TicketID: openID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Open", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
		{OpID: "op-create-2", TicketID: deferredID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Deferred", Priority: crdt.PriorityP2, State: crdt.StateDeferred, Parent: new(absentID)}},
		{OpID: "op-comment-2", CausalParent: new("op-create-2"), TicketID: deferredID, OpType: crdt.OpCommentAdd, Payload: crdt.Payload{CommentID: deferredID + "-c000001", CommentBody: "Second needle"}},
		{OpID: "op-related", Endpoints: [2]string{deferredID, absentID}, OpType: crdt.OpRelatedSet, Payload: crdt.Payload{RelatedState: crdt.RelatedPresent}},
		{OpID: "op-label-1", CausalParent: new("op-create-1"), TicketID: openID, OpType: crdt.OpLabelSet, Payload: crdt.Payload{LabelKey: "area", LabelValue: "storage"}},
		{OpID: "op-comment-1", CausalParent: new("op-create-1"), TicketID: openID, OpType: crdt.OpCommentAdd, Payload: crdt.Payload{CommentID: commentID, CommentBody: "First needle"}},
	}
	for i := range seed {
		seed[i].ReplicaID = "rep-1"
		seed[i].HLC = crdt.HLC{PhysicalMS: uint64(1000 + i)}
		seed[i].WallTimeMS = uint64(1000 + i)
		seed[i].Author = "alice"
		if seed[i].TicketID == deferredID {
			seed[i].Author = "bob"
		}
	}
	if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		if err := w.AppendOperations(seed, crdt.HLC{PhysicalMS: 2000}); err != nil {
			return err
		}
		return w.PutClaim(core.ClaimRecord{TicketID: openID, ClaimAuthor: "alice", ClaimedAtMS: 1})
	}); err != nil {
		t.Fatalf("given seed: %v", err)
	}
	return store, opts, filepath.Join(info.Path, "replica.npdb"), seed
}

// sessionUse is one session call that uses a particular protected row.
type sessionUse struct {
	name string
	run  func(core.WriteSession) error
}

// requireUseSucceeds rehearses u and rolls it back, so that a later failure can only come
// from the tampering.
func requireUseSucceeds(t *testing.T, store *sqlite.Store, opts core.DiscoveryOptions, u sessionUse) {
	t.Helper()
	errRollback := errors.New("roll back the rehearsal")
	if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		if err := u.run(w); err != nil {
			return err
		}
		return errRollback
	}); !errors.Is(err, errRollback) {
		t.Fatalf("given an untampered workspace, expected the same use to succeed: %v", err)
	}
}

func requireTamperedAndUnchanged(t *testing.T, gotErr error, before, after map[string][][]string) {
	t.Helper()
	se, ok := errors.AsType[*core.StorageError](gotErr)
	if !ok || se.Kind != core.StorageWorkspaceTampered {
		t.Errorf("expected StorageWorkspaceTampered, got %v", gotErr)
	}
	if diff := cmp.Diff(before, after); diff != "" {
		t.Errorf("expected an unchanged database (-before +after):\n%s", diff)
	}
}

func appendOp(op crdt.Operation) func(core.WriteSession) error {
	return appendOpAt(op, 9000)
}

func appendOpAt(op crdt.Operation, physicalMS uint64) func(core.WriteSession) error {
	return func(w core.WriteSession) error {
		op.ReplicaID = "rep-1"
		op.HLC = crdt.HLC{PhysicalMS: physicalMS}
		op.WallTimeMS = physicalMS
		op.Author = "alice"
		return w.AppendOperations([]crdt.Operation{op}, crdt.HLC{PhysicalMS: 9000})
	}
}

func commentOn(ticketID, parentOp string) func(core.WriteSession) error {
	return appendOp(crdt.Operation{
		OpID: "op-new-comment", CausalParent: &parentOp, TicketID: ticketID, OpType: crdt.OpCommentAdd,
		Payload: crdt.Payload{CommentID: ticketID + "-c000009", CommentBody: "New comment"},
	})
}

func createTicket(ticketID string) func(core.WriteSession) error {
	return appendOp(crdt.Operation{
		OpID: "op-create-" + ticketID, TicketID: ticketID, OpType: crdt.OpTicketCreate,
		Payload: crdt.Payload{Title: "Created", Priority: crdt.PriorityP2, State: crdt.StateDeferred, Parent: new(openID)},
	})
}

func setTitle(ticketID, parentOp string) func(core.WriteSession) error {
	return appendOp(crdt.Operation{
		OpID: "op-new-title", CausalParent: &parentOp, TicketID: ticketID, OpType: crdt.OpFieldUpdate,
		Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Changed")},
	})
}

func setLabel(opID, key, value string) func(core.WriteSession) error {
	return appendOp(crdt.Operation{
		OpID: opID, CausalParent: new("op-create-1"), TicketID: openID, OpType: crdt.OpLabelSet,
		Payload: crdt.Payload{LabelKey: key, LabelValue: value},
	})
}

func relate(opID string, parentOp *string, state crdt.RelatedState) func(core.WriteSession) error {
	return appendOp(crdt.Operation{
		OpID: opID, CausalParent: parentOp, Endpoints: [2]string{openID, deferredID}, OpType: crdt.OpRelatedSet,
		Payload: crdt.Payload{RelatedState: state},
	})
}

func queryTickets(q core.TicketQuery) func(core.WriteSession) error {
	return func(w core.WriteSession) error {
		_, err := w.QueryTickets(q)
		return err
	}
}

func searchComments(filter core.TicketQuery) func(core.WriteSession) error {
	return func(w core.WriteSession) error {
		_, err := w.SearchComments(core.CommentQuery{SearchQuery: "needle", TicketFilter: filter})
		return err
	}
}

// descendantsFilterUses runs both --descendants values over open tickets only, so the
// deferred child row that decides them is never returned itself.
func descendantsFilterUses() []sessionUse {
	some := core.TicketQuery{States: []crdt.State{crdt.StateOpen}, Descendants: core.PresenceSome}
	none := core.TicketQuery{States: []crdt.State{crdt.StateOpen}, Descendants: core.PresenceNone}
	return []sessionUse{
		{"QueryTickets for its parent by descendants some", queryTickets(some)},
		{"QueryTickets for its parent by descendants none", queryTickets(none)},
		{"SearchComments for its parent by descendants some", searchComments(some)},
		{"SearchComments for its parent by descendants none", searchComments(none)},
	}
}

func labelFilter(key, value string) core.TicketQuery {
	return core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: key, Value: &value}}}
}

func getTickets(ids ...string) func(core.WriteSession) error {
	return func(w core.WriteSession) error {
		_, err := w.GetTickets(ids)
		return err
	}
}

func readMetadataOnly(core.WriteSession) error { return nil }

// TestStore_ForgedBucketID_EveryUseOfTheRowFailsAsTampered stores a row whose bucket_id
// is text, fractional, or the wrong integer in each protected table, and then runs every
// session method that uses that row.
func TestStore_ForgedBucketID_EveryUseOfTheRowFailsAsTampered(t *testing.T) {
	forgedTitleOp := encodeOperation(t, crdt.Operation{
		OpID: "op-forged", CausalParent: new("op-create-1"), ReplicaID: "rep-9", HLC: crdt.HLC{PhysicalMS: 5000}, WallTimeMS: 5000,
		Author: "mallory", TicketID: openID, OpType: crdt.OpFieldUpdate,
		Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("FORGED TITLE")},
	})

	cases := []struct {
		name  string
		table string
		pk    string
		// forge stores the row. Its first parameter is the forged bucket_id.
		forge     string
		forgeArgs []any
		uses      []sessionUse
	}{
		{
			name: "inserted metadata", table: "workspace_meta", pk: "forged",
			forge: `INSERT INTO workspace_meta(key, bucket_id, val_text, row_mac) VALUES ('forged', ?, 'x', X'00');`,
			uses:  []sessionUse{{"open", readMetadataOnly}},
		},
		{
			name: "changed metadata", table: "workspace_meta", pk: "prefix",
			forge: `UPDATE workspace_meta SET bucket_id = ? WHERE key = 'prefix';`,
			uses:  []sessionUse{{"open", readMetadataOnly}},
		},
		{
			name: "inserted newest operation", table: "operations", pk: "op-forged",
			forge:     `INSERT INTO operations(op_id, bucket_id, seq, ticket_a, op_blob, row_mac) VALUES ('op-forged', ?, 999, 'APP-000001', ?, X'00');`,
			forgeArgs: []any{forgedTitleOp},
			uses: []sessionUse{
				{"AppendOperations to its ticket", commentOn(openID, "op-create-1")},
				{"AppendOperations to another ticket", commentOn(deferredID, "op-create-2")},
				{"OperationsForTickets", func(w core.WriteSession) error {
					_, err := w.OperationsForTickets([]string{openID})
					return err
				}},
				{"AllOperations", func(w core.WriteSession) error {
					_, err := w.AllOperations()
					return err
				}},
				{"ReplaceAllOperations", func(w core.WriteSession) error {
					return w.ReplaceAllOperations(nil, "rep-2", crdt.HLC{PhysicalMS: 9000})
				}},
			},
		},
		{
			name: "inserted oldest operation", table: "operations", pk: "op-forged",
			forge:     `INSERT INTO operations(op_id, bucket_id, seq, ticket_a, op_blob, row_mac) VALUES ('op-forged', ?, -1, 'APP-999999', ?, X'00');`,
			forgeArgs: []any{forgedTitleOp},
			uses: []sessionUse{
				{"HasTicketIDInHistory", func(w core.WriteSession) error {
					_, err := w.HasTicketIDInHistory(absentID)
					return err
				}},
				{"AppendOperations dismissing it", appendOp(crdt.Operation{
					OpID: "op-dismiss", CausalParent: new("op-forged"), OpType: crdt.OpBranchDismiss,
				})},
			},
		},
		{
			name: "changed operation", table: "operations", pk: "op-create-1",
			forge: `UPDATE operations SET bucket_id = ? WHERE op_id = 'op-create-1';`,
			uses:  []sessionUse{{"AppendOperations to its ticket", commentOn(openID, "op-label-1")}},
		},
		{
			name: "inserted ticket", table: "tickets", pk: absentID,
			forge: `INSERT INTO tickets(ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, parent, created_at_ms, row_mac) VALUES ('APP-999999', ?, 'Forged', '', '', 'P2', 'deferred', 'mallory', 'mallory', 'APP-000001', 1, X'00');`,
			uses: append(descendantsFilterUses(), []sessionUse{
				{"GetTickets", getTickets(absentID)},
				{"HasTicketIDInHistory", func(w core.WriteSession) error {
					_, err := w.HasTicketIDInHistory(absentID)
					return err
				}},
				{"QueryTickets", queryTickets(core.TicketQuery{States: []crdt.State{crdt.StateDeferred}})},
				{"QueryTickets filtered by its child", queryTickets(core.TicketQuery{Ancestors: core.PresenceSome, CreatedByLower: new("bob")})},
				{"SearchComments filtered by its child", searchComments(core.TicketQuery{Ancestors: core.PresenceSome, CreatedByLower: new("bob")})},
				{"LoadAncestors", func(w core.WriteSession) error {
					_, err := w.LoadAncestors([]string{deferredID})
					return err
				}},
				{"LoadSubtrees", func(w core.WriteSession) error {
					_, err := w.LoadSubtrees([]string{openID}, 0)
					return err
				}},
				{"LoadActiveGraph", func(w core.WriteSession) error {
					_, err := w.LoadActiveGraph()
					return err
				}},
				{"AppendOperations to it", commentOn(absentID, "op-create-1")},
				{"AppendOperations to a related ticket", commentOn(deferredID, "op-create-2")},
			}...),
		},
		{
			name: "changed ticket", table: "tickets", pk: openID,
			forge: `UPDATE tickets SET bucket_id = ? WHERE ticket_id = 'APP-000001';`,
			uses: []sessionUse{
				{"GetTickets", getTickets(openID)},
				{"GetComment", func(w core.WriteSession) error {
					_, _, err := w.GetComment(commentID)
					return err
				}},
				{"SearchComments", searchComments(core.TicketQuery{})},
				{"ListLabels", func(w core.WriteSession) error {
					_, err := w.ListLabels(core.PresenceAny, core.PresenceAny)
					return err
				}},
				{"AppendOperations", commentOn(openID, "op-create-1")},
			},
		},
		{
			name: "inserted label", table: "ticket_labels", pk: openID + "\x00severity",
			forge: `INSERT INTO ticket_labels(pk, bucket_id, ticket_id, key_lower, key, value, row_mac) VALUES ('APP-000001' || char(0) || 'severity', ?, 'APP-000001', 'severity', 'severity', 'high', X'00');`,
			uses: []sessionUse{
				{"LoadLabels", func(w core.WriteSession) error {
					_, err := w.LoadLabels([]string{openID})
					return err
				}},
				{"ListLabels", func(w core.WriteSession) error {
					_, err := w.ListLabels(core.PresenceAny, core.PresenceAny)
					return err
				}},
				{"QueryTickets by key", queryTickets(core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: "severity"}}})},
				{"QueryTickets by value", queryTickets(core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: "severity", Value: new("high")}}})},
				{"QueryTickets by a value it does not have", queryTickets(labelFilter("severity", "low"))},
				{"SearchComments", searchComments(core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: "severity"}}})},
				{"SearchComments by a value it does not have", searchComments(labelFilter("severity", "low"))},
				{"AppendOperations", commentOn(openID, "op-create-1")},
			},
		},
		{
			name: "inserted label naming another ticket", table: "ticket_labels", pk: openID + "\x00severity",
			forge: `INSERT INTO ticket_labels(pk, bucket_id, ticket_id, key_lower, key, value, row_mac) VALUES ('APP-000001' || char(0) || 'severity', ?, 'APP-000002', 'severity', 'severity', 'high', X'00');`,
			uses:  []sessionUse{{"AppendOperations setting that label", setLabel("op-new-label", "severity", "low")}},
		},
		{
			name: "inserted relationship naming other tickets", table: "ticket_relationships", pk: "rel\x00" + openID + "\x00" + deferredID,
			forge: `INSERT INTO ticket_relationships(pk, bucket_id, kind, a_id, b_id, value, row_mac) VALUES ('rel' || char(0) || 'APP-000001' || char(0) || 'APP-000002', ?, 'related_to', 'APP-000008', 'APP-000009', 'present', X'00');`,
			uses:  []sessionUse{{"AppendOperations adding that relationship", relate("op-new-related", nil, crdt.RelatedPresent)}},
		},
		{
			name: "inserted comment naming another ticket", table: "ticket_comments", pk: openID + "-c000009",
			forge: `INSERT INTO ticket_comments(comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac) VALUES ('APP-000001-c000009', ?, 'APP-000002', 7, 'mallory', 'mallory', 'forged', 1, '[]', X'00');`,
			uses:  []sessionUse{{"AppendOperations adding that comment", commentOn(openID, "op-create-1")}},
		},
		{
			name: "inserted operation naming another ticket", table: "operations", pk: "op-new-comment",
			forge: `INSERT INTO operations(op_id, bucket_id, seq, ticket_a, op_blob, row_mac) VALUES ('op-new-comment', ?, -1, 'APP-000009', X'7b7d', X'00');`,
			uses:  []sessionUse{{"AppendOperations adding that operation", commentOn(openID, "op-create-1")}},
		},
		{
			name: "inserted relationship", table: "ticket_relationships", pk: "rel\x00" + openID + "\x00" + deferredID,
			forge: `INSERT INTO ticket_relationships(pk, bucket_id, kind, a_id, b_id, value, row_mac) VALUES ('rel' || char(0) || 'APP-000001' || char(0) || 'APP-000002', ?, 'related_to', 'APP-000001', 'APP-000002', 'present', X'00');`,
			uses: []sessionUse{
				{"LoadRelationships", func(w core.WriteSession) error {
					_, err := w.LoadRelationships([]string{openID})
					return err
				}},
				{"LoadActiveGraph", func(w core.WriteSession) error {
					_, err := w.LoadActiveGraph()
					return err
				}},
				{"AppendOperations", commentOn(openID, "op-create-1")},
			},
		},
		{
			name: "inserted comment", table: "ticket_comments", pk: forgedCID,
			forge: `INSERT INTO ticket_comments(comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac) VALUES ('APP-000001-c999999', ?, 'APP-000001', 7, 'mallory', 'mallory', 'forgedword needle', 1, '[]', X'00');`,
			uses: []sessionUse{
				{"GetComment", func(w core.WriteSession) error {
					_, _, err := w.GetComment(forgedCID)
					return err
				}},
				{"LoadComments", func(w core.WriteSession) error {
					_, err := w.LoadComments([]string{openID})
					return err
				}},
				{"SearchComments", searchComments(core.TicketQuery{})},
				{"QueryTickets", queryTickets(core.TicketQuery{SearchQuery: new("forgedword"), IncludeComments: true})},
				{"AppendOperations", commentOn(openID, "op-create-1")},
			},
		},
		{
			name: "inserted claim", table: "local_claims", pk: deferredID,
			forge: `INSERT INTO local_claims(ticket_id, bucket_id, token_digest, claim_author, claimed_at_ms, row_mac) VALUES ('APP-000002', ?, zeroblob(32), 'mallory', 1, X'00');`,
			uses: []sessionUse{
				{"GetClaim", func(w core.WriteSession) error {
					_, _, err := w.GetClaim(deferredID)
					return err
				}},
				{"LoadClaims", func(w core.WriteSession) error {
					_, err := w.LoadClaims([]string{openID, deferredID})
					return err
				}},
				{"ListClaims", func(w core.WriteSession) error {
					_, err := w.ListClaims()
					return err
				}},
				{"QueryTickets", queryTickets(core.TicketQuery{Claimed: new(true)})},
				{"PutClaim", func(w core.WriteSession) error {
					return w.PutClaim(core.ClaimRecord{TicketID: deferredID, ClaimAuthor: "alice", ClaimedAtMS: 2})
				}},
				{"DeleteClaim", func(w core.WriteSession) error { return w.DeleteClaim(deferredID) }},
				{"ClearAllClaims", func(w core.WriteSession) error { return w.ClearAllClaims() }},
			},
		},
		{
			name: "inserted tally", table: "workspace_tallies", pk: "bogus",
			forge: `INSERT INTO workspace_tallies(state, bucket_id, ticket_count, comment_count, row_mac) VALUES ('bogus', ?, 5, 5, X'00');`,
			uses: []sessionUse{{"ReadTallies", func(w core.WriteSession) error {
				_, err := w.ReadTallies()
				return err
			}}},
		},
		{
			name: "changed tally", table: "workspace_tallies", pk: "deferred",
			forge: `UPDATE workspace_tallies SET bucket_id = ? WHERE state = 'deferred';`,
			uses: []sessionUse{
				{"ReadTallies", func(w core.WriteSession) error {
					_, err := w.ReadTallies()
					return err
				}},
				{"AppendOperations", createTicket(freshID)},
			},
		},
	}

	covered := make(map[string]bool)
	for _, tc := range cases {
		covered[tc.table] = true
		forgedBuckets := []struct {
			name  string
			value any
		}{
			{"text", "x"},
			{"fractional", float64(testBucketOf(tc.pk)) + 0.5},
			{"wrong integer", (testBucketOf(tc.pk) + 1) % 1024},
		}
		for _, bucket := range forgedBuckets {
			for _, u := range tc.uses {
				t.Run(tc.name+"/"+bucket.name+"/"+u.name, func(t *testing.T) {
					// Given
					store, opts, dbPath, _ := seedVerificationWorkspace(t)
					requireUseSucceeds(t, store, opts, u)
					removeStrictTyping(t, dbPath)
					execRawSQL(t, dbPath, tc.forge, append([]any{bucket.value}, tc.forgeArgs...)...)
					if tc.table == "ticket_comments" {
						execRawSQL(t, dbPath, `INSERT INTO comments_fts(rowid, comment_id, ticket_id, author, body) SELECT rowid, comment_id, ticket_id, author, body FROM ticket_comments WHERE comment_id = ?;`, tc.pk)
					}
					before := dumpProtectedAndSearchTables(t, dbPath)

					// When
					gotErr := store.OpenWrite(t.Context(), opts, u.run)

					// Then
					requireTamperedAndUnchanged(t, gotErr, before, dumpProtectedAndSearchTables(t, dbPath))
				})
			}
		}
	}
	for _, table := range protectedTableNames {
		if !covered[table] {
			t.Errorf("no forged bucket_id case covers %s", table)
		}
	}
}

// TestStore_ReplayedRow_EveryUseOfTheRowFailsAsTampered restores an older copy of a row that
// a later command changed or removed. Its row MAC and bucket_id are both valid, so only the
// bucket MAC can reject it.
func TestStore_ReplayedRow_EveryUseOfTheRowFailsAsTampered(t *testing.T) {
	getClaim := func(w core.WriteSession) error {
		_, _, err := w.GetClaim(openID)
		return err
	}
	loadRelationships := func(w core.WriteSession) error {
		_, err := w.LoadRelationships([]string{openID})
		return err
	}

	cases := []struct {
		name  string
		table string
		pkCol string
		pk    string
		// prepare optionally runs before the row is copied, and change after.
		prepare func(core.WriteSession) error
		change  func(w core.WriteSession, seed []crdt.Operation) error
		uses    []sessionUse
	}{
		{
			name: "metadata", table: "workspace_meta", pkCol: "key", pk: "hlc_physical_ms",
			change: func(w core.WriteSession, _ []crdt.Operation) error { return commentOn(openID, "op-create-1")(w) },
			uses:   []sessionUse{{"open", readMetadataOnly}},
		},
		{
			name: "newest operation", table: "operations", pkCol: "op_id", pk: "op-new-title",
			prepare: setTitle(openID, "op-create-1"),
			change: func(w core.WriteSession, seed []crdt.Operation) error {
				return w.ReplaceAllOperations(seed, "rep-1", crdt.HLC{PhysicalMS: 9000})
			},
			uses: []sessionUse{
				{"OperationsForTickets", func(w core.WriteSession) error {
					_, err := w.OperationsForTickets([]string{openID})
					return err
				}},
				{"AllOperations", func(w core.WriteSession) error {
					_, err := w.AllOperations()
					return err
				}},
				{"AppendOperations to its ticket", commentOn(openID, "op-create-1")},
				{"AppendOperations to another ticket", commentOn(deferredID, "op-create-2")},
			},
		},
		{
			name: "only operation of a ticket", table: "operations", pkCol: "op_id", pk: "op-create-" + absentID,
			prepare: createTicket(absentID),
			change: func(w core.WriteSession, seed []crdt.Operation) error {
				return w.ReplaceAllOperations(seed, "rep-1", crdt.HLC{PhysicalMS: 9000})
			},
			uses: []sessionUse{{"HasTicketIDInHistory", func(w core.WriteSession) error {
				_, err := w.HasTicketIDInHistory(absentID)
				return err
			}}},
		},
		{
			name: "ticket", table: "tickets", pkCol: "ticket_id", pk: absentID,
			prepare: createTicket(absentID),
			change: func(w core.WriteSession, _ []crdt.Operation) error {
				return setTitle(absentID, "op-create-"+absentID)(w)
			},
			uses: append(descendantsFilterUses(), []sessionUse{
				{"GetTickets", getTickets(absentID)},
				{"HasTicketIDInHistory", func(w core.WriteSession) error {
					_, err := w.HasTicketIDInHistory(absentID)
					return err
				}},
				{"QueryTickets", queryTickets(core.TicketQuery{ParentID: new(openID)})},
				{"QueryTickets filtered by its child", queryTickets(core.TicketQuery{Ancestors: core.PresenceSome, CreatedByLower: new("bob")})},
				{"SearchComments filtered by its child", searchComments(core.TicketQuery{Ancestors: core.PresenceSome, CreatedByLower: new("bob")})},
				{"LoadAncestors", func(w core.WriteSession) error {
					_, err := w.LoadAncestors([]string{deferredID})
					return err
				}},
				{"LoadSubtrees", func(w core.WriteSession) error {
					_, err := w.LoadSubtrees([]string{openID}, 0)
					return err
				}},
				{"LoadActiveGraph", func(w core.WriteSession) error {
					_, err := w.LoadActiveGraph()
					return err
				}},
				{"AppendOperations to it", commentOn(absentID, "op-create-"+absentID)},
				{"AppendOperations to a related ticket", commentOn(deferredID, "op-create-2")},
			}...),
		},
		{
			name: "ticket with comments", table: "tickets", pkCol: "ticket_id", pk: openID,
			change: func(w core.WriteSession, _ []crdt.Operation) error { return setTitle(openID, "op-create-1")(w) },
			uses: []sessionUse{
				{"GetComment", func(w core.WriteSession) error {
					_, _, err := w.GetComment(commentID)
					return err
				}},
				{"SearchComments", searchComments(core.TicketQuery{})},
			},
		},
		{
			name: "label", table: "ticket_labels", pkCol: "pk", pk: openID + "\x00area",
			change: func(w core.WriteSession, _ []crdt.Operation) error {
				return appendOp(crdt.Operation{
					OpID: "op-label-changed", CausalParent: new("op-label-1"), TicketID: openID, OpType: crdt.OpLabelSet,
					Payload: crdt.Payload{LabelKey: "area", LabelValue: "changed"},
				})(w)
			},
			uses: []sessionUse{
				{"LoadLabels", func(w core.WriteSession) error {
					_, err := w.LoadLabels([]string{openID})
					return err
				}},
				{"ListLabels", func(w core.WriteSession) error {
					_, err := w.ListLabels(core.PresenceAny, core.PresenceAny)
					return err
				}},
				{"QueryTickets", queryTickets(core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: "area"}}})},
				{"QueryTickets by its current value", queryTickets(labelFilter("area", "changed"))},
				{"SearchComments", searchComments(core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: "area"}}})},
				{"SearchComments by its current value", searchComments(labelFilter("area", "changed"))},
				{"AppendOperations", commentOn(openID, "op-create-1")},
			},
		},
		{
			name: "removed relationship", table: "ticket_relationships", pkCol: "pk", pk: "rel\x00" + openID + "\x00" + deferredID,
			prepare: relate("op-related-added", nil, crdt.RelatedPresent),
			change: func(w core.WriteSession, _ []crdt.Operation) error {
				return relate("op-related-removed", new("op-related-added"), crdt.RelatedAbsent)(w)
			},
			uses: []sessionUse{
				{"LoadRelationships", loadRelationships},
				{"AppendOperations", commentOn(openID, "op-create-1")},
			},
		},
		{
			name: "comment", table: "ticket_comments", pkCol: "comment_id", pk: commentID,
			// An older comment moves the seeded one from first to second place.
			change: func(w core.WriteSession, _ []crdt.Operation) error {
				return appendOpAt(crdt.Operation{
					OpID: "op-older-comment", TicketID: openID, OpType: crdt.OpCommentAdd,
					Payload: crdt.Payload{CommentID: openID + "-c000008", CommentBody: "Older"},
				}, 1)(w)
			},
			uses: []sessionUse{
				{"GetComment", func(w core.WriteSession) error {
					_, _, err := w.GetComment(commentID)
					return err
				}},
				{"LoadComments", func(w core.WriteSession) error {
					_, err := w.LoadComments([]string{openID})
					return err
				}},
				{"SearchComments", searchComments(core.TicketQuery{})},
				{"QueryTickets", queryTickets(core.TicketQuery{SearchQuery: new("needle"), IncludeComments: true})},
				{"AppendOperations", commentOn(openID, "op-create-1")},
			},
		},
		{
			name: "claim", table: "local_claims", pkCol: "ticket_id", pk: openID,
			change: func(w core.WriteSession, _ []crdt.Operation) error {
				return w.PutClaim(core.ClaimRecord{TicketID: openID, ClaimAuthor: "bob", ClaimedAtMS: 2})
			},
			uses: []sessionUse{
				{"GetClaim", getClaim},
				{"ListClaims", func(w core.WriteSession) error {
					_, err := w.ListClaims()
					return err
				}},
				{"PutClaim", func(w core.WriteSession) error {
					return w.PutClaim(core.ClaimRecord{TicketID: openID, ClaimAuthor: "carol", ClaimedAtMS: 3})
				}},
				{"DeleteClaim", func(w core.WriteSession) error { return w.DeleteClaim(openID) }},
			},
		},
		{
			name: "tally", table: "workspace_tallies", pkCol: "state", pk: "deferred",
			change: func(w core.WriteSession, _ []crdt.Operation) error { return createTicket(absentID)(w) },
			uses: []sessionUse{
				{"ReadTallies", func(w core.WriteSession) error {
					_, err := w.ReadTallies()
					return err
				}},
				{"AppendOperations", createTicket(freshID)},
			},
		},
	}

	covered := make(map[string]bool)
	for _, tc := range cases {
		covered[tc.table] = true
		for _, u := range tc.uses {
			t.Run(tc.name+"/"+u.name, func(t *testing.T) {
				// Given: a copy of the row, a later command that changed it, and the copy restored
				store, opts, dbPath, seed := seedVerificationWorkspace(t)
				if tc.prepare != nil {
					if err := store.OpenWrite(t.Context(), opts, tc.prepare); err != nil {
						t.Fatalf("given prepare: %v", err)
					}
				}
				where := fmt.Sprintf(`%s = ?`, tc.pkCol)
				execRawSQL(t, dbPath, fmt.Sprintf(`CREATE TABLE copied_row AS SELECT * FROM %s WHERE %s;`, tc.table, where), tc.pk)
				if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error { return tc.change(w, seed) }); err != nil {
					t.Fatalf("given change: %v", err)
				}
				requireUseSucceeds(t, store, opts, u)
				current := dumpTableRows(t, dbPath, fmt.Sprintf(`SELECT * FROM %s ORDER BY 1;`, tc.table))
				execRawSQL(t, dbPath, fmt.Sprintf(`DELETE FROM %s WHERE %s;`, tc.table, where), tc.pk)
				execRawSQL(t, dbPath, fmt.Sprintf(`INSERT INTO %s SELECT * FROM copied_row;`, tc.table))
				if cmp.Equal(current, dumpTableRows(t, dbPath, fmt.Sprintf(`SELECT * FROM %s ORDER BY 1;`, tc.table))) {
					t.Fatalf("given a replayed row, expected %s to differ from its current content", tc.table)
				}
				before := dumpProtectedAndSearchTables(t, dbPath)

				// When
				gotErr := store.OpenWrite(t.Context(), opts, u.run)

				// Then
				requireTamperedAndUnchanged(t, gotErr, before, dumpProtectedAndSearchTables(t, dbPath))
			})
		}
	}
	for _, table := range protectedTableNames {
		if !covered[table] {
			t.Errorf("no replayed row case covers %s", table)
		}
	}
}

func TestStore_ProtectedTables_AreStrict(t *testing.T) {
	strictTables := func(t *testing.T, npPath string) map[string]bool {
		t.Helper()
		strict := make(map[string]bool)
		for _, row := range dumpTableRows(t, filepath.Join(npPath, "replica.npdb"), `SELECT name FROM pragma_table_list WHERE schema = 'main' AND strict = 1;`) {
			strict[row[0]] = true
		}
		return strict
	}
	want := make(map[string]bool)
	for _, table := range protectedTableNames {
		want["t:"+table] = true
	}

	t.Run("after init", func(t *testing.T) {
		// Given
		store := sqlite.NewStore()

		// When
		info, err := store.InitWorkspace(t.Context(), t.TempDir(), "APP", "rep-1", randBytes(t, 32))
		// Then
		if err != nil {
			t.Fatalf("InitWorkspace: %v", err)
		}
		if diff := cmp.Diff(want, strictTables(t, info.Path)); diff != "" {
			t.Fatalf("strict tables (-want +got):\n%s", diff)
		}
	})

	t.Run("after upgrade", func(t *testing.T) {
		// Given
		store := sqlite.NewStore()
		ops, claims := sampleLegacyV1OpsAndClaims()
		npDir := buildFrozenV1Workspace(t, t.TempDir(), "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 6000}, ops, claims)

		// When
		_, err := store.Upgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, "rep-v2", randBytes(t, 32), 0)
		// Then
		if err != nil {
			t.Fatalf("Upgrade: %v", err)
		}
		if diff := cmp.Diff(want, strictTables(t, npDir)); diff != "" {
			t.Fatalf("strict tables (-want +got):\n%s", diff)
		}
	})
}

func TestStore_ProtectedTables_RejectNullPrimaryKey(t *testing.T) {
	// Each insert is valid except for its key, so only the key can make it fail.
	inserts := map[string]string{
		"workspace_meta":       `INSERT INTO workspace_meta (key, bucket_id, row_mac) VALUES (NULL, 0, x'00');`,
		"operations":           `INSERT INTO operations (op_id, bucket_id, seq, ticket_a, op_blob, row_mac) VALUES (NULL, 0, 0, 'APP-000001', x'00', x'00');`,
		"tickets":              `INSERT INTO tickets (ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, created_at_ms, row_mac) VALUES (NULL, 0, 'T', '', '', 'P2', 'open', 'alice', 'alice', 1, x'00');`,
		"ticket_labels":        `INSERT INTO ticket_labels (pk, bucket_id, ticket_id, key_lower, key, value, row_mac) VALUES (NULL, 0, 'APP-000001', 'k', 'k', 'v', x'00');`,
		"ticket_relationships": `INSERT INTO ticket_relationships (pk, bucket_id, kind, a_id, b_id, value, row_mac) VALUES (NULL, 0, 'rel', 'APP-000001', 'APP-000002', 'related', x'00');`,
		"ticket_comments":      `INSERT INTO ticket_comments (comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac) VALUES (NULL, 0, 'APP-000001', 0, 'alice', 'alice', 'B', 1, '[]', x'00');`,
		"local_claims":         `INSERT INTO local_claims (ticket_id, bucket_id, token_digest, claim_author, claimed_at_ms, row_mac) VALUES (NULL, 0, x'00', 'alice', 1, x'00');`,
		"workspace_tallies":    `INSERT INTO workspace_tallies (state, bucket_id, ticket_count, comment_count, row_mac) VALUES (NULL, 0, 0, 0, x'00');`,
	}
	workspaces := map[string]func(t *testing.T) string{
		"after init": func(t *testing.T) string {
			info, err := sqlite.NewStore().InitWorkspace(t.Context(), t.TempDir(), "APP", "rep-1", randBytes(t, 32))
			if err != nil {
				t.Fatalf("given InitWorkspace: %v", err)
			}
			return info.Path
		},
		"after upgrade": func(t *testing.T) string {
			ops, claims := sampleLegacyV1OpsAndClaims()
			npDir := buildFrozenV1Workspace(t, t.TempDir(), "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 6000}, ops, claims)
			if _, err := sqlite.NewStore().Upgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, "rep-v2", randBytes(t, 32), 0); err != nil {
				t.Fatalf("given Upgrade: %v", err)
			}
			return npDir
		},
	}

	for name, newWorkspace := range workspaces {
		for _, table := range protectedTableNames {
			t.Run(name+"/"+table, func(t *testing.T) {
				// Given
				insert, ok := inserts[table]
				if !ok {
					t.Fatalf("given: no insert for protected table %s", table)
				}
				conn, err := zsqlite.OpenConn(filepath.Join(newWorkspace(t), "replica.npdb"), zsqlite.OpenReadWrite)
				if err != nil {
					t.Fatalf("given open database: %v", err)
				}
				defer func() { _ = conn.Close() }()

				// When
				insertErr := sqlitex.ExecuteTransient(conn, insert, nil)

				// Then
				if code := zsqlite.ErrCode(insertErr); code != zsqlite.ResultConstraintNotNull {
					t.Fatalf("insert with NULL key: got %v (%v), want %v", code, insertErr, zsqlite.ResultConstraintNotNull)
				}
			})
		}
	}
}
