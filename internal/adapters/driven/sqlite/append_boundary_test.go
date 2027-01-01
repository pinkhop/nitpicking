//go:build boundary

package sqlite_test

import (
	"crypto/sha3"
	"encoding/binary"
	"encoding/hex"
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

func testBucketOf(pk string) int {
	sum := sha3.Sum256([]byte(pk))
	return int(binary.BigEndian.Uint64(sum[:8]) % 1024)
}

func dumpTableRows(t *testing.T, dbPath, query string) [][]string {
	t.Helper()
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadOnly)
	if err != nil {
		t.Fatalf("open %s: %v", dbPath, err)
	}
	defer func() { _ = conn.Close() }()

	var rows [][]string
	if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *zsqlite.Stmt) error {
			cols := make([]string, stmt.ColumnCount())
			for i := range stmt.ColumnCount() {
				switch stmt.ColumnType(i) {
				case zsqlite.TypeNull:
					cols[i] = "<NULL>"
				case zsqlite.TypeInteger:
					cols[i] = fmt.Sprintf("i:%d", stmt.ColumnInt64(i))
				case zsqlite.TypeText:
					cols[i] = "t:" + stmt.ColumnText(i)
				case zsqlite.TypeBlob:
					b := make([]byte, stmt.ColumnLen(i))
					stmt.ColumnBytes(i, b)
					cols[i] = "b:" + hex.EncodeToString(b)
				default:
					cols[i] = "o:" + stmt.ColumnText(i)
				}
			}
			rows = append(rows, cols)
			return nil
		},
	}); err != nil {
		t.Fatalf("dump query %q: %v", query, err)
	}
	return rows
}

func TestStore_AppendOperations_MatchesReplaceAllOperationsByteForByte(t *testing.T) {
	// Given: two workspaces initialized with identical salt, prefix, and replica_id.
	// One receives a multi-step sequence of all 10 OpTypes via incremental AppendOperations;
	// the oracle receives the full operation log via a single ReplaceAllOperations.
	salt := randBytes(t, 32)
	store := sqlite.NewStore()

	incDir := t.TempDir()
	incInfo, err := store.InitWorkspace(t.Context(), incDir, "APP", "rep-1", salt)
	if err != nil {
		t.Fatalf("given InitWorkspace inc: %v", err)
	}

	oracleDir := t.TempDir()
	oracleInfo, err := store.InitWorkspace(t.Context(), oracleDir, "APP", "rep-1", salt)
	if err != nil {
		t.Fatalf("given InitWorkspace oracle: %v", err)
	}

	createA := "op-create-a"
	createB := "op-create-b"
	createC := "op-create-c"
	createD := "op-create-d"
	titleA1 := "op-title-a1"
	titleA2 := "op-title-a2"
	lblA1 := "op-lbl-a1"
	blkAB1 := "op-blk-ab-1"
	blkAB2 := "op-blk-ab-2"
	relAC1 := "op-rel-ac-1"
	relAD1 := "op-rel-ad-1"
	stateB1 := "op-state-b1"
	vA1 := "Alpha One"
	vA2 := "Alpha Two"
	vDescA := "Updated description for Alpha"
	parentB := "APP-000001"

	batches := [][]crdt.Operation{
		// Step 1: create four tickets (A, B, C, D)
		{
			{
				OpID:       createA,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTimeMS: 1000,
				Author:     "alice",
				TicketID:   "APP-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Ticket A", Description: "Initial A", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:       createB,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1001, LogicalCounter: 0},
				WallTimeMS: 1001,
				Author:     "bob",
				TicketID:   "APP-000002",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Ticket B", Description: "Initial B", Priority: crdt.PriorityP1, State: crdt.StateOpen, Parent: &parentB},
			},
			{
				OpID:       createC,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1002, LogicalCounter: 0},
				WallTimeMS: 1002,
				Author:     "carol",
				TicketID:   "APP-000003",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Ticket C", Priority: crdt.PriorityP3, State: crdt.StateDeferred},
			},
			{
				OpID:       createD,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1003, LogicalCounter: 0},
				WallTimeMS: 1003,
				Author:     "dave",
				TicketID:   "APP-000004",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Ticket D", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
		},
		// Step 2: concurrent field_updates, labels, blocking_set, related_set
		{
			{
				OpID:         titleA1,
				CausalParent: &createA,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1010, LogicalCounter: 0},
				WallTimeMS:   1010,
				Author:       "alice",
				TicketID:     "APP-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vA1},
			},
			{
				OpID:         titleA2,
				CausalParent: &createA,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 1011, LogicalCounter: 0},
				WallTimeMS:   1011,
				Author:       "bob",
				TicketID:     "APP-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vA2},
			},
			{
				OpID:         "op-desc-a",
				CausalParent: &createA,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1012, LogicalCounter: 0},
				WallTimeMS:   1012,
				Author:       "alice",
				TicketID:     "APP-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldDescription, FieldValue: &vDescA},
			},
			{
				OpID:         lblA1,
				CausalParent: &createA,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1013, LogicalCounter: 0},
				WallTimeMS:   1013,
				Author:       "alice",
				TicketID:     "APP-000001",
				OpType:       crdt.OpLabelSet,
				Payload:      crdt.Payload{LabelKey: "Area", LabelValue: "storage"},
			},
			{
				OpID:         "op-lbl-a2",
				CausalParent: &createA,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1014, LogicalCounter: 0},
				WallTimeMS:   1014,
				Author:       "alice",
				TicketID:     "APP-000001",
				OpType:       crdt.OpLabelSet,
				Payload:      crdt.Payload{LabelKey: "temp", LabelValue: "remove-me"},
			},
			{
				OpID:       blkAB1,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1015, LogicalCounter: 0},
				WallTimeMS: 1015,
				Author:     "alice",
				Endpoints:  [2]string{"APP-000001", "APP-000002"},
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			{
				OpID:       blkAB2,
				ReplicaID:  "rep-2",
				HLC:        crdt.HLC{PhysicalMS: 1016, LogicalCounter: 0},
				WallTimeMS: 1016,
				Author:     "bob",
				Endpoints:  [2]string{"APP-000001", "APP-000002"},
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
			},
			{
				OpID:       relAC1,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1017, LogicalCounter: 0},
				WallTimeMS: 1017,
				Author:     "alice",
				Endpoints:  [2]string{"APP-000001", "APP-000003"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				OpID:       relAD1,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1018, LogicalCounter: 0},
				WallTimeMS: 1018,
				Author:     "alice",
				Endpoints:  [2]string{"APP-000001", "APP-000004"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
		},
		// Step 3: comments on A and C (observing slots that will later diverge/be deleted) + state_set on B + label_remove on A
		{
			{
				OpID:         "op-cmt-a1",
				CausalParent: &createA,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1020, LogicalCounter: 0},
				WallTimeMS:   1020,
				Author:       "alice",
				TicketID:     "APP-000001",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:       "APP-000001-c000001",
					CommentBody:     "Observing titleA1, blkAB1, relAC1, and relAD1",
					ObservedSlotOps: []string{blkAB1, relAC1, relAD1, titleA1},
				},
			},
			{
				OpID:         "op-cmt-a2",
				CausalParent: &createA,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 1020, LogicalCounter: 1},
				WallTimeMS:   1020,
				Author:       "bob",
				TicketID:     "APP-000001",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:   "APP-000001-c000002",
					CommentBody: "Same timestamp comment to verify ord tie-break",
				},
			},
			{
				OpID:         "op-cmt-c1",
				CausalParent: &createC,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1021, LogicalCounter: 0},
				WallTimeMS:   1021,
				Author:       "carol",
				TicketID:     "APP-000003",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:       "APP-000003-c000001",
					CommentBody:     "Observing relAC1 on peer C",
					ObservedSlotOps: []string{relAC1},
				},
			},
			{
				OpID:         stateB1,
				CausalParent: &createB,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1022, LogicalCounter: 0},
				WallTimeMS:   1022,
				Author:       "bob",
				TicketID:     "APP-000002",
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: crdt.StateClosed},
			},
			{
				OpID:         "op-lbl-a2-rem",
				CausalParent: new("op-lbl-a2"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1023, LogicalCounter: 0},
				WallTimeMS:   1023,
				Author:       "alice",
				TicketID:     "APP-000001",
				OpType:       crdt.OpLabelRemove,
				Payload:      crdt.Payload{LabelKey: "temp"},
			},
		},
		// Step 4: branch_dismiss on a ticket op (titleA1) and a relationship op (blkAB1) and a comment (op-cmt-a2)
		{
			{
				OpID:         "op-dismiss-title",
				CausalParent: &titleA1,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 1030, LogicalCounter: 0},
				WallTimeMS:   1030,
				Author:       "bob",
				OpType:       crdt.OpBranchDismiss,
			},
			{
				OpID:         "op-dismiss-blk",
				CausalParent: &blkAB1,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 1031, LogicalCounter: 0},
				WallTimeMS:   1031,
				Author:       "bob",
				OpType:       crdt.OpBranchDismiss,
			},
			{
				OpID:         "op-dismiss-cmt",
				CausalParent: new("op-cmt-a2"),
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 1032, LogicalCounter: 0},
				WallTimeMS:   1032,
				Author:       "bob",
				OpType:       crdt.OpBranchDismiss,
			},
		},
		// Step 5: add comment on D, then delete D (must remove D, suppress [A, D], update A's comment possibly_diverged_slots, decrement open tallies, and clear D's local claim!)
		{
			{
				OpID:         "op-cmt-d1",
				CausalParent: &createD,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1040, LogicalCounter: 0},
				WallTimeMS:   1040,
				Author:       "dave",
				TicketID:     "APP-000004",
				OpType:       crdt.OpCommentAdd,
				Payload:      crdt.Payload{CommentID: "APP-000004-c000001", CommentBody: "Will be deleted with D"},
			},
		},
		{
			{
				OpID:         "op-del-d",
				CausalParent: &createD,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1050, LogicalCounter: 0},
				WallTimeMS:   1050,
				Author:       "dave",
				TicketID:     "APP-000004",
				OpType:       crdt.OpTicketDelete,
				Payload:      crdt.Payload{ObservedLeafOps: []string{"op-cmt-d1"}},
			},
		},
		// Step 6: remove relationship [A, C] and update state on A (open -> deferred) to verify tally transfer of A + its comments
		{
			{
				OpID:         "op-rel-ac-rem",
				CausalParent: &relAC1,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1060, LogicalCounter: 0},
				WallTimeMS:   1060,
				Author:       "alice",
				Endpoints:    [2]string{"APP-000001", "APP-000003"},
				OpType:       crdt.OpRelatedSet,
				Payload:      crdt.Payload{RelatedState: crdt.RelatedAbsent},
			},
			{
				OpID:         "op-state-a-def",
				CausalParent: &createA,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1061, LogicalCounter: 0},
				WallTimeMS:   1061,
				Author:       "alice",
				TicketID:     "APP-000001",
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: crdt.StateDeferred},
			},
		},
	}

	// Apply each batch sequentially via incremental AppendOperations.
	var allOps []crdt.Operation
	for idx, batch := range batches {
		allOps = append(allOps, batch...)
		lastHLC := batch[len(batch)-1].HLC
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: incInfo.Path}, func(w core.WriteSession) error {
			return w.AppendOperations(batch, lastHLC)
		}); err != nil {
			t.Fatalf("incremental batch %d failed: %v", idx, err)
		}
	}

	// When: build oracle via single ReplaceAllOperations of the exact same full operation log
	finalHLC := allOps[len(allOps)-1].HLC
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: oracleInfo.Path}, func(w core.WriteSession) error {
		return w.ReplaceAllOperations(allOps, "rep-1", finalHLC)
	}); err != nil {
		t.Fatalf("oracle ReplaceAllOperations failed: %v", err)
	}

	// Then: InspectIntegrity passes cleanly on incremental workspace and every table matches byte-for-byte
	rep, err := inspectPath(t, store, incInfo.Path)
	if err != nil || !cmp.Equal(core.IntegrityReport{WorkspacePath: rep.WorkspacePath}, rep) {
		t.Fatalf("expected clean integrity on incremental workspace, got rep=%+v err=%v", rep, err)
	}

	incDB := filepath.Join(incInfo.Path, "replica.npdb")
	oracleDB := filepath.Join(oracleInfo.Path, "replica.npdb")

	tableQueries := []struct {
		name  string
		query string
	}{
		{"workspace_meta", `SELECT key, bucket_id, val_text, val_int, val_blob, row_mac FROM workspace_meta ORDER BY key;`},
		{"operations", `SELECT op_id, bucket_id, seq, ticket_a, ticket_b, op_blob, row_mac FROM operations ORDER BY seq;`},
		{"tickets", `SELECT ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, parent, created_at_ms, row_mac FROM tickets ORDER BY ticket_id;`},
		{"ticket_labels", `SELECT pk, bucket_id, ticket_id, key_lower, key, value, row_mac FROM ticket_labels ORDER BY pk;`},
		{"ticket_relationships", `SELECT pk, bucket_id, kind, a_id, b_id, value, row_mac FROM ticket_relationships ORDER BY pk;`},
		{"ticket_comments", `SELECT comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac FROM ticket_comments ORDER BY ticket_id, ord;`},
		{"local_claims", `SELECT ticket_id, bucket_id, token_digest, claim_author, claimed_at_ms, row_mac FROM local_claims ORDER BY ticket_id;`},
		{"workspace_tallies", `SELECT state, bucket_id, ticket_count, comment_count, row_mac FROM workspace_tallies ORDER BY state;`},
		{"tickets_fts", `SELECT ticket_id, title, description, acceptance_criteria, author FROM tickets_fts ORDER BY ticket_id;`},
		{"comments_fts", `SELECT comment_id, ticket_id, author, body FROM comments_fts ORDER BY comment_id;`},
		{"integrity_buckets", `SELECT table_name, bucket_id, bucket_mac FROM integrity_buckets ORDER BY table_name, bucket_id;`},
		{"integrity_tables", `SELECT table_name, table_mac FROM integrity_tables ORDER BY table_name;`},
	}

	for _, tq := range tableQueries {
		got := dumpTableRows(t, incDB, tq.query)
		want := dumpTableRows(t, oracleDB, tq.query)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("table %s mismatch (-oracle +incremental):\n%s", tq.name, diff)
		}
	}

	// Verify FTS5 rowids stay aligned with materialized table rowids in the incremental workspace.
	if rows := dumpTableRows(t, incDB, `SELECT t.ticket_id FROM tickets t LEFT JOIN tickets_fts f ON f.rowid = t.rowid AND f.ticket_id = t.ticket_id WHERE f.rowid IS NULL;`); len(rows) != 0 {
		t.Fatalf("expected all tickets to align with tickets_fts rowid, misaligned=%v", rows)
	}
	if rows := dumpTableRows(t, incDB, `SELECT c.comment_id FROM ticket_comments c LEFT JOIN comments_fts f ON f.rowid = c.rowid AND f.comment_id = c.comment_id WHERE f.rowid IS NULL;`); len(rows) != 0 {
		t.Fatalf("expected all comments to align with comments_fts rowid, misaligned=%v", rows)
	}

	// Verify SearchTickets (with and without comments) and SearchComments match the oracle.
	searchChecks := []struct {
		query           string
		includeComments bool
	}{
		{"Alpha", false},
		{"Observing", false},
		{"Observing", true},
		{"Deleted", true},
	}
	for _, sc := range searchChecks {
		var gotIDs, wantIDs []string
		if err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: incInfo.Path}, func(r core.ReadSession) error {
			var rErr error
			gotIDs, rErr = searchTicketIDs(r, sc.query, sc.includeComments)
			return rErr
		}); err != nil {
			t.Fatalf("inc SearchTickets(%q, %v): %v", sc.query, sc.includeComments, err)
		}
		if err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: oracleInfo.Path}, func(r core.ReadSession) error {
			var rErr error
			wantIDs, rErr = searchTicketIDs(r, sc.query, sc.includeComments)
			return rErr
		}); err != nil {
			t.Fatalf("oracle SearchTickets(%q, %v): %v", sc.query, sc.includeComments, err)
		}
		if diff := cmp.Diff(wantIDs, gotIDs); diff != "" {
			t.Fatalf("SearchTickets(%q, %v) mismatch (-oracle +incremental):\n%s", sc.query, sc.includeComments, diff)
		}
	}
	var gotCmtIDs, wantCmtIDs []string
	if err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: incInfo.Path}, func(r core.ReadSession) error {
		var rErr error
		gotCmtIDs, rErr = searchCommentIDs(r, "Observing")
		return rErr
	}); err != nil {
		t.Fatalf("inc SearchComments: %v", err)
	}
	if err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: oracleInfo.Path}, func(r core.ReadSession) error {
		var rErr error
		wantCmtIDs, rErr = searchCommentIDs(r, "Observing")
		return rErr
	}); err != nil {
		t.Fatalf("oracle SearchComments: %v", err)
	}
	if diff := cmp.Diff(wantCmtIDs, gotCmtIDs); diff != "" {
		t.Fatalf("SearchComments mismatch (-oracle +incremental):\n%s", diff)
	}
}

func TestStore_AppendOperations_SelectiveBucketVerification(t *testing.T) {
	// Given: two unrelated tickets in distinct tickets & operations MAC buckets
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}

	coldID := "APP-000001"
	hotID := "APP-000002"
	if testBucketOf(coldID) == testBucketOf(hotID) {
		hotID = "APP-000003"
	}

	seedOps := []crdt.Operation{
		{
			OpID:       "op-cold-create",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   coldID,
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Cold", Priority: crdt.PriorityP2, State: crdt.StateClosed},
		},
		{
			OpID:       "op-hot-create",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1001},
			WallTimeMS: 1001,
			Author:     "alice",
			TicketID:   hotID,
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Hot", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(seedOps, seedOps[len(seedOps)-1].HLC)
	}); err != nil {
		t.Fatalf("given seed Write: %v", err)
	}

	// Tamper ONLY coldID's row in tickets (distinct bucket from hotID)
	dbPath := filepath.Join(info.Path, "replica.npdb")
	execRawSQL(t, dbPath, `UPDATE tickets SET title = 'ColdTampered' WHERE ticket_id = ?;`, coldID)

	// When: append a field_update on hotID (untouched bucket)
	newTitle := "Hot Updated"
	hotUpdate := crdt.Operation{
		OpID:         "op-hot-update",
		CausalParent: new("op-hot-create"),
		ReplicaID:    "rep-1",
		HLC:          crdt.HLC{PhysicalMS: 1010},
		WallTimeMS:   1010,
		Author:       "alice",
		TicketID:     hotID,
		OpType:       crdt.OpFieldUpdate,
		Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &newTitle},
	}
	hotErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{hotUpdate}, hotUpdate.HLC)
	})

	// Then: mutation on hotID succeeds without scanning coldID's tampered bucket
	if hotErr != nil {
		t.Fatalf("expected AppendOperations on unrelated hot ticket to succeed, got %v", hotErr)
	}

	// When: append a field_update on coldID (touched tampered bucket)
	coldTitle := "Cold Updated"
	coldUpdate := crdt.Operation{
		OpID:         "op-cold-update",
		CausalParent: new("op-cold-create"),
		ReplicaID:    "rep-1",
		HLC:          crdt.HLC{PhysicalMS: 1020},
		WallTimeMS:   1020,
		Author:       "alice",
		TicketID:     coldID,
		OpType:       crdt.OpFieldUpdate,
		Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &coldTitle},
	}
	coldErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{coldUpdate}, coldUpdate.HLC)
	})

	// Then: mutation touching coldID's tampered bucket fails immediately with StorageWorkspaceTampered
	// and rolls back without persisting the operation or advancing HLC.
	se, ok := errors.AsType[*core.StorageError](coldErr)
	if !ok || se.Kind != core.StorageWorkspaceTampered {
		t.Fatalf("expected StorageWorkspaceTampered when touching tampered cold ticket bucket, got %v", coldErr)
	}
	opCountRows := dumpTableRows(t, dbPath, `SELECT count(*) FROM operations;`)
	if diff := cmp.Diff([][]string{{"i:3"}}, opCountRows); diff != "" {
		t.Fatalf("expected rollback leaving 3 operations (-want +got):\n%s", diff)
	}
	hlcRows := dumpTableRows(t, dbPath, `SELECT val_int FROM workspace_meta WHERE key = 'hlc_physical_ms';`)
	if diff := cmp.Diff([][]string{{"i:1010"}}, hlcRows); diff != "" {
		t.Fatalf("expected rollback leaving HLC at 1010 (-want +got):\n%s", diff)
	}
}

func TestStore_AppendOperations_OutOfBandDeletedCommentBeforeDeleteReturnsTampered(t *testing.T) {
	// Given: an open ticket with one comment, then the comment row is deleted out-of-band.
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}

	seedOps := []crdt.Operation{
		{
			OpID:       "op-create-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Target", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-cmt-1",
			CausalParent: new("op-create-1"),
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1001},
			WallTimeMS:   1001,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Hello"},
		},
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(seedOps, seedOps[len(seedOps)-1].HLC)
	}); err != nil {
		t.Fatalf("given seed Write: %v", err)
	}

	dbPath := filepath.Join(info.Path, "replica.npdb")
	execRawSQL(t, dbPath, `DELETE FROM ticket_comments WHERE comment_id = ?;`, "APP-000001-c000001")

	// When: append OpTicketDelete for APP-000001
	delOp := crdt.Operation{
		OpID:         "op-del-1",
		CausalParent: new("op-create-1"),
		ReplicaID:    "rep-1",
		HLC:          crdt.HLC{PhysicalMS: 1010},
		WallTimeMS:   1010,
		Author:       "alice",
		TicketID:     "APP-000001",
		OpType:       crdt.OpTicketDelete,
		Payload:      crdt.Payload{ObservedLeafOps: []string{"op-cmt-1"}},
	}
	delErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{delOp}, delOp.HLC)
	})

	// Then: fails with StorageWorkspaceTampered and leaves workspace_tallies and operations unchanged.
	se, ok := errors.AsType[*core.StorageError](delErr)
	if !ok || se.Kind != core.StorageWorkspaceTampered {
		t.Fatalf("expected StorageWorkspaceTampered when comment deleted out-of-band before delete, got %v", delErr)
	}
	tallyRows := dumpTableRows(t, dbPath, `SELECT state, ticket_count, comment_count FROM workspace_tallies WHERE state = 'open';`)
	if diff := cmp.Diff([][]string{{"t:open", "i:1", "i:1"}}, tallyRows); diff != "" {
		t.Fatalf("expected open tally preserved on rollback (-want +got):\n%s", diff)
	}
	opCountRows := dumpTableRows(t, dbPath, `SELECT count(*) FROM operations;`)
	if diff := cmp.Diff([][]string{{"i:2"}}, opCountRows); diff != "" {
		t.Fatalf("expected rollback leaving 2 operations (-want +got):\n%s", diff)
	}
}

func TestStore_AppendOperations_TamperedNonJSONOpBlobReturnsTampered(t *testing.T) {
	// Given: a seeded ticket whose create operation blob is overwritten out-of-band with non-JSON bytes.
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}

	seedOp := crdt.Operation{
		OpID:       "op-create-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Target", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{seedOp}, seedOp.HLC)
	}); err != nil {
		t.Fatalf("given seed Write: %v", err)
	}

	dbPath := filepath.Join(info.Path, "replica.npdb")
	execRawSQL(t, dbPath, `UPDATE operations SET op_blob = X'deadbeef' WHERE op_id = ?;`, "op-create-1")

	// When: append a field_update targeting APP-000001
	newTitle := "Updated"
	updOp := crdt.Operation{
		OpID:         "op-upd-1",
		CausalParent: new("op-create-1"),
		ReplicaID:    "rep-1",
		HLC:          crdt.HLC{PhysicalMS: 1010},
		WallTimeMS:   1010,
		Author:       "alice",
		TicketID:     "APP-000001",
		OpType:       crdt.OpFieldUpdate,
		Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &newTitle},
	}
	updErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{updOp}, updOp.HLC)
	})

	// Then: fails with StorageWorkspaceTampered (not StorageIOError) and rolls back cleanly.
	se, ok := errors.AsType[*core.StorageError](updErr)
	if !ok || se.Kind != core.StorageWorkspaceTampered {
		t.Fatalf("expected StorageWorkspaceTampered for tampered non-JSON op_blob, got %v", updErr)
	}
	opCountRows := dumpTableRows(t, dbPath, `SELECT count(*) FROM operations;`)
	if diff := cmp.Diff([][]string{{"i:1"}}, opCountRows); diff != "" {
		t.Fatalf("expected rollback leaving 1 operation (-want +got):\n%s", diff)
	}
}

func TestStore_AppendOperations_DoesNotMutateLocalClaims(t *testing.T) {
	// Given: a claimed open ticket.
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	createOp := crdt.Operation{
		OpID:       "op-create-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Claimed", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.AppendOperations([]crdt.Operation{createOp}, createOp.HLC); err != nil {
			return err
		}
		return w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000001",
			TokenDigest: core.HashClaimToken("APP-000001", "tok-1"),
			ClaimAuthor: "alice",
			ClaimedAtMS: 1005,
		})
	}); err != nil {
		t.Fatalf("given seed Write: %v", err)
	}

	// When: AppendOperations appends OpTicketDelete without calling DeleteClaim
	delOp := crdt.Operation{
		OpID:         "op-del-1",
		CausalParent: new("op-create-1"),
		ReplicaID:    "rep-1",
		HLC:          crdt.HLC{PhysicalMS: 1010},
		WallTimeMS:   1010,
		Author:       "alice",
		TicketID:     "APP-000001",
		OpType:       crdt.OpTicketDelete,
		Payload:      crdt.Payload{ObservedLeafOps: []string{"op-create-1"}},
	}
	var claimsAfter []core.ClaimRecord
	writeErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.AppendOperations([]crdt.Operation{delOp}, delOp.HLC); err != nil {
			return err
		}
		var rErr error
		claimsAfter, rErr = w.ListClaims()
		return rErr
	})

	// Then: local_claims remains untouched by AppendOperations (claim lifecycle belongs to core.Service).
	if writeErr != nil {
		t.Fatalf("AppendOperations failed: %v", writeErr)
	}
	if len(claimsAfter) != 1 || claimsAfter[0].TicketID != "APP-000001" {
		t.Fatalf("expected AppendOperations to leave local_claims untouched, got %+v", claimsAfter)
	}
}

func TestStore_AppendOperations_SelectiveTamperLabelsRelationshipsAndTallies(t *testing.T) {
	// Given: two unrelated tickets with labels and a relationship on a cold pair, plus a hot ticket.
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}

	seedOps := []crdt.Operation{
		{
			OpID:       "op-c1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Cold 1", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-c2",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1001},
			WallTimeMS: 1001,
			Author:     "alice",
			TicketID:   "APP-000002",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Cold 2", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-h1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1002},
			WallTimeMS: 1002,
			Author:     "alice",
			TicketID:   "APP-000003",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Hot 1", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-lbl-c1",
			CausalParent: new("op-c1"),
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1003},
			WallTimeMS:   1003,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpLabelSet,
			Payload:      crdt.Payload{LabelKey: "env", LabelValue: "prod"},
		},
		{
			OpID:       "op-rel-c12",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1004},
			WallTimeMS: 1004,
			Author:     "alice",
			Endpoints:  [2]string{"APP-000001", "APP-000002"},
			OpType:     crdt.OpRelatedSet,
			Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
		},
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(seedOps, seedOps[len(seedOps)-1].HLC)
	}); err != nil {
		t.Fatalf("given seed Write: %v", err)
	}

	dbPath := filepath.Join(info.Path, "replica.npdb")
	// Tamper cold label, cold relationship, and closed tally bucket (all untouched by a title edit on Hot 1).
	execRawSQL(t, dbPath, `UPDATE ticket_labels SET value = 'tampered' WHERE ticket_id = ?;`, "APP-000001")
	execRawSQL(t, dbPath, `UPDATE ticket_relationships SET value = 'tampered' WHERE a_id = ?;`, "APP-000001")
	execRawSQL(t, dbPath, `UPDATE workspace_tallies SET ticket_count = 99 WHERE state = 'closed';`)

	// When: update only Hot 1's title (no label, relationship, or tally change)
	hotTitle := "Hot 1 Renamed"
	hotErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{{
			OpID:         "op-h1-title",
			CausalParent: new("op-h1"),
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1010},
			WallTimeMS:   1010,
			Author:       "alice",
			TicketID:     "APP-000003",
			OpType:       crdt.OpFieldUpdate,
			Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &hotTitle},
		}}, crdt.HLC{PhysicalMS: 1010})
	})

	// And when: touch each tampered table (cold label remove, cold rel remove, hot state close touching closed tally)
	lblErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{{
			OpID:         "op-lbl-c1-rem",
			CausalParent: new("op-lbl-c1"),
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1011},
			WallTimeMS:   1011,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpLabelRemove,
			Payload:      crdt.Payload{LabelKey: "env"},
		}}, crdt.HLC{PhysicalMS: 1011})
	})
	relErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{{
			OpID:         "op-rel-c12-rem",
			CausalParent: new("op-rel-c12"),
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1012},
			WallTimeMS:   1012,
			Author:       "alice",
			Endpoints:    [2]string{"APP-000001", "APP-000002"},
			OpType:       crdt.OpRelatedSet,
			Payload:      crdt.Payload{RelatedState: crdt.RelatedAbsent},
		}}, crdt.HLC{PhysicalMS: 1012})
	})
	tallyErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{{
			OpID:         "op-h1-close",
			CausalParent: new("op-h1"),
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1013},
			WallTimeMS:   1013,
			Author:       "alice",
			TicketID:     "APP-000003",
			OpType:       crdt.OpStateSet,
			Payload:      crdt.Payload{State: crdt.StateClosed},
		}}, crdt.HLC{PhysicalMS: 1013})
	})

	// Then: hot title update succeeds, while touching each tampered table fails with StorageWorkspaceTampered.
	if hotErr != nil {
		t.Fatalf("expected hot title update to succeed without scanning tampered buckets, got %v", hotErr)
	}
	for name, err := range map[string]error{"label": lblErr, "relationship": relErr, "tally": tallyErr} {
		se, ok := errors.AsType[*core.StorageError](err)
		if !ok || se.Kind != core.StorageWorkspaceTampered {
			t.Fatalf("expected StorageWorkspaceTampered for tampered %s bucket, got %v", name, err)
		}
	}
}
