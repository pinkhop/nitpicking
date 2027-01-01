//go:build boundary

package sqlite

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestVerifyBucketsAndTable_UsesBucketIndexAndCatchesTamperAndEmptyBucket(t *testing.T) {
	// Given: a valid v2 workspace with one ticket
	dir := t.TempDir()
	salt := make([]byte, saltByteLength)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		t.Fatalf("given rand: %v", err)
	}
	store := NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", salt)
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		op := crdt.Operation{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		return w.AppendOperations([]crdt.Operation{op}, op.HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	key, err := deriveIntegrityKey(salt)
	if err != nil {
		t.Fatalf("given deriveIntegrityKey: %v", err)
	}
	conn, err := sqlite.OpenConn(filepath.Join(info.Path, dbFilename), sqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open db: %v", err)
	}
	defer func() { _ = conn.Close() }()

	// When: inspect query plan for bucket verification query
	layout, err := layoutForTable("tickets")
	if err != nil {
		t.Fatalf("layoutForTable: %v", err)
	}
	var planLines []string
	planQuery := fmt.Sprintf("EXPLAIN QUERY PLAN SELECT %s FROM %s WHERE bucket_id IN (?) ORDER BY bucket_id ASC, %s ASC;", layout.columns, layout.name, layout.pkCol)
	if err := sqlitex.ExecuteTransient(conn, planQuery, &sqlitex.ExecOptions{
		Args: []any{bucketOf("APP-000001")},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			planLines = append(planLines, stmt.ColumnText(3))
			return nil
		},
	}); err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN: %v", err)
	}

	// Then: SQLite uses idx_tickets_bucket instead of scanning tickets
	joinedPlan := strings.Join(planLines, "\n")
	if !strings.Contains(joinedPlan, "idx_tickets_bucket") {
		t.Fatalf("expected query plan to use idx_tickets_bucket, got:\n%s", joinedPlan)
	}

	// When / Then: absent-row bucket check passes on untouched empty bucket, and tampering bucket_id fails verifyBucketsAndTable
	emptyBid := (bucketOf("APP-000001") + 1) % bucketCount
	if err := verifyBucketsAndTable(conn, key, "tickets", map[int]bool{emptyBid: true}); err != nil {
		t.Fatalf("expected empty bucket check to pass, got %v", err)
	}
	if err := sqlitex.ExecuteTransient(conn, `UPDATE tickets SET bucket_id = ? WHERE ticket_id = 'APP-000001';`, &sqlitex.ExecOptions{
		Args: []any{emptyBid},
	}); err != nil {
		t.Fatalf("tamper bucket_id: %v", err)
	}
	tamperErr := verifyBucketsAndTable(conn, key, "tickets", map[int]bool{emptyBid: true})
	se, ok := errors.AsType[*core.StorageError](tamperErr)
	if !ok || se.Kind != core.StorageWorkspaceTampered {
		t.Fatalf("expected StorageWorkspaceTampered on bucket_id tamper, got %v", tamperErr)
	}
}

// TestInspectWorkspace_TalliesWithValidMACs_ReportsStoredAndActualCounts signs each set of
// tally rows with the workspace's own key, so only the comparison of counts can find a fault.
func TestInspectWorkspace_TalliesWithValidMACs_ReportsStoredAndActualCounts(t *testing.T) {
	cases := []struct {
		name string
		rows []tallyRow
		want []core.StateTallyDrift
	}{
		{
			"correct counts",
			[]tallyRow{{"open", 1, 0}, {"deferred", 0, 0}, {"closed", 1, 1}},
			nil,
		},
		{
			"wrong ticket count",
			[]tallyRow{{"open", 99, 0}, {"deferred", 0, 0}, {"closed", 1, 1}},
			[]core.StateTallyDrift{{State: "open", Stored: &core.StateTally{Tickets: 99}, Actual: &core.StateTally{Tickets: 1}}},
		},
		{
			"wrong comment count",
			[]tallyRow{{"open", 1, 0}, {"deferred", 0, 0}, {"closed", 1, 7}},
			[]core.StateTallyDrift{{State: "closed", Stored: &core.StateTally{Tickets: 1, Comments: 7}, Actual: &core.StateTally{Tickets: 1, Comments: 1}}},
		},
		{
			"missing row for a state without tickets",
			[]tallyRow{{"open", 1, 0}, {"closed", 1, 1}},
			[]core.StateTallyDrift{{State: "deferred", Actual: &core.StateTally{}}},
		},
		{
			"several states, two of them unknown",
			[]tallyRow{{"zzz", 0, 0}, {"bogus", 5, 6}, {"open", 0, 0}, {"deferred", 2, 0}, {"closed", 0, 1}},
			[]core.StateTallyDrift{
				{State: "open", Stored: &core.StateTally{}, Actual: &core.StateTally{Tickets: 1}},
				{State: "deferred", Stored: &core.StateTally{Tickets: 2}, Actual: &core.StateTally{}},
				{State: "closed", Stored: &core.StateTally{Comments: 1}, Actual: &core.StateTally{Tickets: 1, Comments: 1}},
				{State: "bogus", Stored: &core.StateTally{Tickets: 5, Comments: 6}},
				{State: "zzz", Stored: &core.StateTally{}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given: one open ticket, and one closed ticket with a comment.
			salt := make([]byte, saltByteLength)
			if _, err := io.ReadFull(rand.Reader, salt); err != nil {
				t.Fatalf("given rand: %v", err)
			}
			store := NewStore()
			info, err := store.InitWorkspace(t.Context(), t.TempDir(), "APP", "rep-1", salt)
			if err != nil {
				t.Fatalf("given InitWorkspace: %v", err)
			}
			opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}
			ops := []crdt.Operation{
				{OpID: "op-1", TicketID: "APP-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-2", TicketID: "APP-000002", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Two", Priority: crdt.PriorityP2, State: crdt.StateClosed}},
				{OpID: "op-3", CausalParent: new("op-2"), TicketID: "APP-000002", OpType: crdt.OpCommentAdd, Payload: crdt.Payload{CommentID: "APP-000002-c000001", CommentBody: "Done"}},
			}
			for i := range ops {
				ops[i].ReplicaID = "rep-1"
				ops[i].HLC = crdt.HLC{PhysicalMS: uint64(1000 + i)}
				ops[i].WallTimeMS = uint64(1000 + i)
				ops[i].Author = "alice"
			}
			if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
				return w.AppendOperations(ops, crdt.HLC{PhysicalMS: 2000})
			}); err != nil {
				t.Fatalf("given seed: %v", err)
			}
			replaceTallyRows(t, info.Path, salt, tc.rows)

			// When
			var report core.IntegrityReport
			err = store.InspectWorkspace(t.Context(), opts, func(r core.IntegrityReport, _ core.ReadSession) error {
				report = r
				return nil
			})
			// Then
			if err != nil {
				t.Fatalf("InspectWorkspace: %v", err)
			}
			if diff := cmp.Diff(core.IntegrityReport{WorkspacePath: info.Path, TallyDrift: tc.want}, report); diff != "" {
				t.Errorf("report (-want +got):\n%s", diff)
			}
		})
	}
}

// replaceTallyRows replaces every tally row and signs the result with the key made from salt.
func replaceTallyRows(t *testing.T, npPath string, salt []byte, rows []tallyRow) {
	t.Helper()
	key, err := deriveIntegrityKey(salt)
	if err != nil {
		t.Fatalf("given deriveIntegrityKey: %v", err)
	}
	conn, err := sqlite.OpenConn(filepath.Join(npPath, dbFilename), sqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open db: %v", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Errorf("given close db: %v", err)
		}
	}()
	buckets := map[int]bool{bucketOf("open"): true, bucketOf("deferred"): true, bucketOf("closed"): true}
	if err := sqlitex.ExecuteTransient(conn, `DELETE FROM workspace_tallies;`, nil); err != nil {
		t.Fatalf("given delete tallies: %v", err)
	}
	for _, row := range rows {
		bid := bucketOf(row.state)
		buckets[bid] = true
		mac := computeRowMAC(key, "workspace_tallies", []colVal{textCol(row.state), intCol(int64(bid)), intCol(row.ticketCount), intCol(row.commentCount)})
		if err := sqlitex.ExecuteTransient(conn,
			`INSERT INTO workspace_tallies(state, bucket_id, ticket_count, comment_count, row_mac) VALUES (?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{row.state, bid, row.ticketCount, row.commentCount, mac}}); err != nil {
			t.Fatalf("given insert tally: %v", err)
		}
	}
	if err := recomputeTableIntegrity(conn, key, "workspace_tallies", buckets); err != nil {
		t.Fatalf("given recompute tally MACs: %v", err)
	}
}
