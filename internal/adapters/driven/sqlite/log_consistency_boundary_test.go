//go:build boundary

package sqlite_test

import (
	"errors"
	"fmt"
	mathrand "math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// seededRandomness generates identifiers that are the same on every run.
type seededRandomness struct{ source *mathrand.ChaCha8 }

func (r seededRandomness) Read(p []byte) error {
	_, err := r.source.Read(p)
	return err
}

func newSQLiteService(store *sqlite.Store, seed byte) *core.Service {
	return core.NewService(store, store, store, store, filesystem.BundleFiles{},
		fixedServiceClock{t: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}, seededRandomness{mathrand.NewChaCha8([32]byte{seed})})
}

// seedOperations creates a workspace holding ops, stamping them in order, and returns its
// project directory.
func seedOperations(t *testing.T, store *sqlite.Store, ops []crdt.Operation) string {
	t.Helper()
	dir := t.TempDir()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	for i := range ops {
		ops[i].ReplicaID = "rep-1"
		ops[i].HLC = crdt.HLC{PhysicalMS: uint64(1000 + i)}
		ops[i].WallTimeMS = uint64(1000 + i)
		ops[i].Author = "alice"
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, crdt.HLC{PhysicalMS: 2000})
	}); err != nil {
		t.Fatalf("given seed: %v", err)
	}
	return dir
}

// copyWorkspace copies a closed workspace and returns the copy's project directory and database path.
func copyWorkspace(t *testing.T, dir string) (copied, dbPath string) {
	t.Helper()
	copied = t.TempDir()
	if err := os.CopyFS(copied, os.DirFS(dir)); err != nil {
		t.Fatalf("given copy of the workspace: %v", err)
	}
	return copied, filepath.Join(copied, ".np", "replica.npdb")
}

// TestService_SQLite_DeletedOperation_WritesToItsTicketFailAsTampered deletes each
// operation of a ticket in turn and then runs every kind of write to that ticket.
func TestService_SQLite_DeletedOperation_WritesToItsTicketFailAsTampered(t *testing.T) {
	const (
		peerID     = "APP-000001"
		ticketID   = "APP-000002"
		otherID    = "APP-000003"
		closedID   = "APP-000004"
		mergedID   = "APP-000005"
		reopenedID = "APP-000006"
		newestID   = "APP-000007"
	)
	store := sqlite.NewStore()
	seedDir := seedOperations(t, store, []crdt.Operation{
		{OpID: "op-peer", TicketID: peerID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Peer", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
		{OpID: "op-other", TicketID: otherID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Other", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
		{OpID: "op-create", TicketID: ticketID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Original", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
		{OpID: "op-title-1", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpFieldUpdate, Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Superseded")}},
		{OpID: "op-title-2", CausalParent: new("op-title-1"), TicketID: ticketID, OpType: crdt.OpFieldUpdate, Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Current")}},
		{OpID: "op-defer", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateDeferred}},
		{OpID: "op-undefer", CausalParent: new("op-defer"), TicketID: ticketID, OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateOpen}},
		{OpID: "op-label", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpLabelSet, Payload: crdt.Payload{LabelKey: "area", LabelValue: "storage"}},
		{OpID: "op-blocked", Endpoints: [2]string{peerID, ticketID}, OpType: crdt.OpBlockingSet, Payload: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA}},
		{OpID: "op-related", Endpoints: [2]string{peerID, ticketID}, OpType: crdt.OpRelatedSet, Payload: crdt.Payload{RelatedState: crdt.RelatedPresent}},
		{OpID: "op-comment", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpCommentAdd, Payload: crdt.Payload{
			CommentID: ticketID + "-c000001", CommentBody: "Note",
			ObservedSlotOps: []string{"op-blocked", "op-label", "op-related", "op-title-2", "op-undefer"},
		}},
		{OpID: "op-closed-create", TicketID: closedID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Closed", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
		{OpID: "op-closed", CausalParent: new("op-closed-create"), TicketID: closedID, OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateClosed}},
		// A merge can leave operations that do not affect the stored rows: losing branches and dismissals.
		{OpID: "op-merged-create", TicketID: mergedID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Merged", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
		{OpID: "op-losing-state", CausalParent: new("op-merged-create"), TicketID: mergedID, OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateDeferred}},
		{OpID: "op-winning-state", CausalParent: new("op-merged-create"), TicketID: mergedID, OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateOpen}},
		{OpID: "op-superseded-title", CausalParent: new("op-merged-create"), TicketID: mergedID, OpType: crdt.OpFieldUpdate, Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Superseded")}},
		{OpID: "op-current-title", CausalParent: new("op-superseded-title"), TicketID: mergedID, OpType: crdt.OpFieldUpdate, Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Current")}},
		{OpID: "op-dismissal", CausalParent: new("op-losing-state"), OpType: crdt.OpBranchDismiss},
		{OpID: "op-reopened-create", TicketID: reopenedID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Reopened", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
		{OpID: "op-first-state", CausalParent: new("op-reopened-create"), TicketID: reopenedID, OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateDeferred}},
		{OpID: "op-second-state", CausalParent: new("op-first-state"), TicketID: reopenedID, OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateOpen}},
		// No gap in the sequence reveals the deletion of the newest operation.
		{OpID: "op-newest", TicketID: newestID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Newest", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
	})

	type write struct {
		name string
		run  func(*core.Service, core.SharedOptions) error
	}
	comment := func(id string) write {
		return write{"comment add", func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.CommentAdd(t.Context(), shared, id, "New note")
			return err
		}}
	}
	retitle := func(id, title string) write {
		return write{"ticket update to " + title, func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{Shared: shared, TicketID: id, Title: &title})
			return err
		}}
	}
	setLabel := func(id string) write {
		return write{"label set", func(svc *core.Service, shared core.SharedOptions) error {
			_, _, _, err := svc.LabelSet(t.Context(), shared, "team:core", id)
			return err
		}}
	}
	removeRelationship := func(relType core.RelType) write {
		return write{"rel remove " + string(relType), func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.RelRemove(t.Context(), core.RelMutateRequest{Shared: shared, Source: ticketID, Type: relType, Target: peerID})
			return err
		}}
	}
	ticketWrites := []write{
		comment(ticketID),
		retitle(ticketID, "Changed"),
		retitle(ticketID, "Original"),
		setLabel(ticketID),
		{"label remove", func(svc *core.Service, shared core.SharedOptions) error {
			_, _, err := svc.LabelRemove(t.Context(), shared, "area", ticketID)
			return err
		}},
		{"label propagate", func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.LabelPropagate(t.Context(), shared, "area", ticketID)
			return err
		}},
		removeRelationship(core.RelBlockedBy),
		removeRelationship(core.RelRelatedTo),
		{"rel add", func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.RelAdd(t.Context(), core.RelMutateRequest{Shared: shared, Source: ticketID, Type: core.RelRelatedTo, Target: otherID})
			return err
		}},
		{"state close", func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: shared, TicketID: ticketID, ClosingReason: "Done"})
			return err
		}},
		{"state defer", func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: shared, TicketID: ticketID})
			return err
		}},
		{"ticket delete", func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: shared, TicketID: ticketID})
			return err
		}},
	}
	closedWrites := []write{comment(closedID), retitle(closedID, "Changed"), setLabel(closedID)}

	cases := []struct {
		deleted string
		writes  []write
	}{
		{"op-create", ticketWrites},
		{"op-title-1", ticketWrites},
		{"op-title-2", ticketWrites},
		{"op-defer", ticketWrites},
		{"op-undefer", ticketWrites},
		{"op-label", ticketWrites},
		{"op-blocked", ticketWrites},
		{"op-related", ticketWrites},
		{"op-comment", ticketWrites},
		{"op-closed-create", closedWrites},
		{"op-closed", closedWrites},
		{"op-other", []write{comment(otherID)}},
		{"op-losing-state", []write{comment(mergedID), retitle(mergedID, "Changed")}},
		{"op-superseded-title", []write{comment(mergedID), retitle(mergedID, "Changed")}},
		{"op-dismissal", []write{comment(mergedID), retitle(mergedID, "Changed")}},
		{"op-first-state", []write{comment(reopenedID), retitle(reopenedID, "Changed")}},
		{"op-newest", []write{comment(newestID), retitle(newestID, "Changed")}},
	}
	for _, tc := range cases {
		for _, w := range tc.writes {
			t.Run(tc.deleted+"/"+w.name, func(t *testing.T) {
				// Given: the write succeeds on an untampered copy, and another copy lacks one operation.
				intactDir, _ := copyWorkspace(t, seedDir)
				svc := newSQLiteService(store, 0)
				if err := w.run(svc, core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: intactDir}); err != nil {
					t.Fatalf("given an untampered workspace, expected the write to succeed: %v", err)
				}
				dir, dbPath := copyWorkspace(t, seedDir)
				execRawSQL(t, dbPath, `DELETE FROM operations WHERE op_id = ?;`, tc.deleted)
				before := dumpProtectedAndSearchTables(t, dbPath)

				// When
				gotErr := w.run(svc, core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: dir})

				// Then
				if ce, ok := errors.AsType[*core.Error](gotErr); !ok || ce.Reason != "workspace_tampered" {
					t.Errorf("expected workspace_tampered, got %v", gotErr)
				}
				if diff := cmp.Diff(before, dumpProtectedAndSearchTables(t, dbPath)); diff != "" {
					t.Errorf("expected an unchanged database (-before +after):\n%s", diff)
				}
			})
		}
	}
}

// TestService_SQLite_DeletedBlockingRow_RelRemoveFailsAsTampered deletes the stored row of a
// blocking relationship and then removes that relationship. The row's key starts with the
// blocked ticket, but an operation lists its tickets in ascending order.
func TestService_SQLite_DeletedBlockingRow_RelRemoveFailsAsTampered(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		blockedID, blockerID string
		direction            crdt.BlockingDirection
	}{
		{"blocked ticket sorts first", "APP-000001", "APP-000002", crdt.BlockingABlockedByB},
		{"blocked ticket sorts second", "APP-000002", "APP-000001", crdt.BlockingBBlockedByA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Given: the removal succeeds on an untampered copy, and another copy lacks the row.
			store := sqlite.NewStore()
			seedDir := seedOperations(t, store, []crdt.Operation{
				{OpID: "op-1", TicketID: "APP-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "First", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-2", TicketID: "APP-000002", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Second", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-block", Endpoints: [2]string{"APP-000001", "APP-000002"}, OpType: crdt.OpBlockingSet, Payload: crdt.Payload{BlockingDirection: tc.direction}},
			})
			svc := newSQLiteService(store, 0)
			remove := func(dir string) error {
				_, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
					Shared: core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: dir},
					Source: tc.blockedID, Type: core.RelBlockedBy, Target: tc.blockerID,
				})
				return err
			}
			intactDir, _ := copyWorkspace(t, seedDir)
			if err := remove(intactDir); err != nil {
				t.Fatalf("given an untampered workspace, expected the removal to succeed: %v", err)
			}
			dir, dbPath := copyWorkspace(t, seedDir)
			storedRow := `FROM ticket_relationships WHERE kind = 'blocked_by' AND a_id = '` + tc.blockedID + `' AND b_id = '` + tc.blockerID + `';`
			if rows := dumpTableRows(t, dbPath, `SELECT pk `+storedRow); len(rows) != 1 {
				t.Fatalf("given a blocking relationship, expected 1 stored row, got %v", rows)
			}
			execRawSQL(t, dbPath, `DELETE `+storedRow)
			before := dumpProtectedAndSearchTables(t, dbPath)

			// When
			gotErr := remove(dir)

			// Then
			if ce, ok := errors.AsType[*core.Error](gotErr); !ok || ce.Reason != "workspace_tampered" {
				t.Errorf("expected workspace_tampered, got %v", gotErr)
			}
			if diff := cmp.Diff(before, dumpProtectedAndSearchTables(t, dbPath)); diff != "" {
				t.Errorf("expected an unchanged database (-before +after):\n%s", diff)
			}
		})
	}
}

// TestService_SQLite_ForgedRowAtRemovedBlockingKey_WriteFailsAsTampered forges a row that holds
// the key of a removed blocking relationship but names other tickets. A write to the blocked
// ticket loads rows by the tickets they name, so only the bucket of that key reveals the row.
func TestService_SQLite_ForgedRowAtRemovedBlockingKey_WriteFailsAsTampered(t *testing.T) {
	for _, tc := range []struct {
		name      string
		blockedID string
		direction crdt.BlockingDirection
		pk        string
	}{
		{"blocked ticket sorts first", "APP-000001", crdt.BlockingABlockedByB, "blk\x00APP-000001\x00APP-000002"},
		{"blocked ticket sorts second", "APP-000002", crdt.BlockingBBlockedByA, "blk\x00APP-000002\x00APP-000001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Given: a write succeeds after the relationship is removed, and another copy has the forged row.
			store := sqlite.NewStore()
			pair := [2]string{"APP-000001", "APP-000002"}
			seedDir := seedOperations(t, store, []crdt.Operation{
				{OpID: "op-1", TicketID: "APP-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "First", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-2", TicketID: "APP-000002", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Second", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-block", Endpoints: pair, OpType: crdt.OpBlockingSet, Payload: crdt.Payload{BlockingDirection: tc.direction}},
				{OpID: "op-unblock", CausalParent: new("op-block"), Endpoints: pair, OpType: crdt.OpBlockingSet, Payload: crdt.Payload{BlockingDirection: crdt.BlockingNone}},
			})
			svc := newSQLiteService(store, 0)
			comment := func(dir string) error {
				_, err := svc.CommentAdd(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: dir}, tc.blockedID, "New note")
				return err
			}
			intactDir, _ := copyWorkspace(t, seedDir)
			if err := comment(intactDir); err != nil {
				t.Fatalf("given an untampered workspace, expected the comment to succeed: %v", err)
			}
			dir, dbPath := copyWorkspace(t, seedDir)
			execRawSQL(t, dbPath, `INSERT INTO ticket_relationships(pk, bucket_id, kind, a_id, b_id, value, row_mac) VALUES (?, ?, 'blocked_by', 'APP-000008', 'APP-000009', 'active', X'00');`,
				tc.pk, testBucketOf(tc.pk))
			before := dumpProtectedAndSearchTables(t, dbPath)

			// When
			gotErr := comment(dir)

			// Then
			if ce, ok := errors.AsType[*core.Error](gotErr); !ok || ce.Reason != "workspace_tampered" {
				t.Errorf("expected workspace_tampered, got %v", gotErr)
			}
			if diff := cmp.Diff(before, dumpProtectedAndSearchTables(t, dbPath)); diff != "" {
				t.Errorf("expected an unchanged database (-before +after):\n%s", diff)
			}
		})
	}
}

// TestStore_GapInTheLog_EachUseOfOperationsFailsAsTampered deletes an operation that does
// not affect any stored row, so only the log's sequence reveals it.
func TestStore_GapInTheLog_EachUseOfOperationsFailsAsTampered(t *testing.T) {
	for _, u := range []sessionUse{
		{"OperationsForTickets", func(w core.WriteSession) error {
			_, err := w.OperationsForTickets([]string{"APP-000001"})
			return err
		}},
		{"AppendOperations", commentOn("APP-000001", "op-create")},
	} {
		t.Run(u.name, func(t *testing.T) {
			// Given
			store := sqlite.NewStore()
			dir := seedOperations(t, store, []crdt.Operation{
				{OpID: "op-create", TicketID: "APP-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-losing", CausalParent: new("op-create"), TicketID: "APP-000001", OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateDeferred}},
				{OpID: "op-winning", CausalParent: new("op-create"), TicketID: "APP-000001", OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateOpen}},
			})
			opts := core.DiscoveryOptions{ExplicitWorkspace: dir}
			dbPath := filepath.Join(dir, ".np", "replica.npdb")
			requireUseSucceeds(t, store, opts, u)
			execRawSQL(t, dbPath, `DELETE FROM operations WHERE op_id = 'op-losing';`)
			before := dumpProtectedAndSearchTables(t, dbPath)

			// When
			gotErr := store.OpenWrite(t.Context(), opts, u.run)

			// Then
			requireTamperedAndUnchanged(t, gotErr, before, dumpProtectedAndSearchTables(t, dbPath))
		})
	}
}

// rollBackTable replaces table, with its bucket MACs and table MAC, by the content it had
// before change ran. Every MAC still verifies afterward.
func rollBackTable(t *testing.T, dbPath, table string, change func()) {
	t.Helper()
	oldRows, oldBuckets, oldTable := table+"_old_rows", table+"_old_buckets", table+"_old_table"
	execRawSQL(t, dbPath, fmt.Sprintf(`CREATE TABLE %s AS SELECT * FROM %s;`, oldRows, table))
	execRawSQL(t, dbPath, fmt.Sprintf(`CREATE TABLE %s AS SELECT * FROM integrity_buckets WHERE table_name = ?;`, oldBuckets), table)
	execRawSQL(t, dbPath, fmt.Sprintf(`CREATE TABLE %s AS SELECT * FROM integrity_tables WHERE table_name = ?;`, oldTable), table)
	change()
	execRawSQL(t, dbPath, fmt.Sprintf(`DELETE FROM %s;`, table))
	execRawSQL(t, dbPath, fmt.Sprintf(`INSERT INTO %s SELECT * FROM %s;`, table, oldRows))
	execRawSQL(t, dbPath, `DELETE FROM integrity_buckets WHERE table_name = ?;`, table)
	execRawSQL(t, dbPath, fmt.Sprintf(`INSERT INTO integrity_buckets SELECT * FROM %s;`, oldBuckets))
	execRawSQL(t, dbPath, `DELETE FROM integrity_tables WHERE table_name = ?;`, table)
	execRawSQL(t, dbPath, fmt.Sprintf(`INSERT INTO integrity_tables SELECT * FROM %s;`, oldTable))
	for _, scratch := range []string{oldRows, oldBuckets, oldTable} {
		execRawSQL(t, dbPath, fmt.Sprintf(`DROP TABLE %s;`, scratch))
	}
}

// TestStore_RolledBackTable_DisagreementIsReportedAndBlocksWrites makes one table disagree
// with the others while every MAC verifies.
func TestStore_RolledBackTable_DisagreementIsReportedAndBlocksWrites(t *testing.T) {
	const (
		ticketID    = "APP-000001"
		peerID      = "APP-000002"
		unrelatedID = "APP-000003"
		commentID   = ticketID + "-c000001"
	)
	appendAll := func(ops ...crdt.Operation) func(core.WriteSession) error {
		return func(w core.WriteSession) error {
			for i := range ops {
				ops[i].ReplicaID = "rep-1"
				ops[i].HLC = crdt.HLC{PhysicalMS: uint64(3000 + i)}
				ops[i].WallTimeMS = uint64(3000 + i)
				ops[i].Author = "alice"
			}
			return w.AppendOperations(ops, crdt.HLC{PhysicalMS: 4000})
		}
	}
	retitle := crdt.Operation{OpID: "op-retitle", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpFieldUpdate, Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Changed")}}
	closeTicket := crdt.Operation{OpID: "op-close", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateClosed}}
	deleteTicket := crdt.Operation{OpID: "op-delete", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpTicketDelete, Payload: crdt.Payload{ObservedLeafOps: []string{"op-comment", "op-label", "op-related"}}}

	cases := []struct {
		name   string
		table  string
		change func(core.WriteSession) error
		want   []core.MaterializedTableDrift
		// Set when the rolled-back rows are ones that the tallies count.
		wantTallies []core.StateTallyDrift
	}{
		{
			"ticket row changed", "tickets", appendAll(closeTicket),
			[]core.MaterializedTableDrift{{TableName: "tickets", ChangedRows: 1, TicketIDs: []string{ticketID}}},
			[]core.StateTallyDrift{
				{State: "open", Stored: &core.StateTally{Tickets: 2, Comments: 0}, Actual: &core.StateTally{Tickets: 3, Comments: 1}},
				{State: "closed", Stored: &core.StateTally{Tickets: 1, Comments: 1}, Actual: &core.StateTally{Tickets: 0, Comments: 0}},
			},
		},
		{
			"ticket row extra", "tickets", appendAll(deleteTicket),
			[]core.MaterializedTableDrift{{TableName: "tickets", ExtraRows: 1, TicketIDs: []string{ticketID}}},
			[]core.StateTallyDrift{
				{State: "open", Stored: &core.StateTally{Tickets: 2, Comments: 0}, Actual: &core.StateTally{Tickets: 3, Comments: 0}},
			},
		},
		{
			"ticket row missing", "tickets",
			appendAll(crdt.Operation{OpID: "op-new", TicketID: "APP-000004", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "New", Priority: crdt.PriorityP2, State: crdt.StateOpen}}),
			[]core.MaterializedTableDrift{{TableName: "tickets", MissingRows: 1, TicketIDs: []string{"APP-000004"}}},
			[]core.StateTallyDrift{
				{State: "open", Stored: &core.StateTally{Tickets: 4, Comments: 1}, Actual: &core.StateTally{Tickets: 3, Comments: 1}},
			},
		},
		{
			"label row changed", "ticket_labels",
			appendAll(crdt.Operation{OpID: "op-relabel", CausalParent: new("op-label"), TicketID: ticketID, OpType: crdt.OpLabelSet, Payload: crdt.Payload{LabelKey: "area", LabelValue: "cli"}}),
			[]core.MaterializedTableDrift{{TableName: "ticket_labels", ChangedRows: 1, TicketIDs: []string{ticketID}}},
			nil,
		},
		{
			"label row extra", "ticket_labels",
			appendAll(crdt.Operation{OpID: "op-unlabel", CausalParent: new("op-label"), TicketID: ticketID, OpType: crdt.OpLabelRemove, Payload: crdt.Payload{LabelKey: "area"}}),
			[]core.MaterializedTableDrift{{TableName: "ticket_labels", ExtraRows: 1, TicketIDs: []string{ticketID}}},
			nil,
		},
		{
			"label row missing", "ticket_labels",
			appendAll(crdt.Operation{OpID: "op-label-2", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpLabelSet, Payload: crdt.Payload{LabelKey: "team", LabelValue: "core"}}),
			[]core.MaterializedTableDrift{{TableName: "ticket_labels", MissingRows: 1, TicketIDs: []string{ticketID}}},
			nil,
		},
		{
			"comment row missing", "ticket_comments",
			appendAll(crdt.Operation{OpID: "op-comment-2", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpCommentAdd, Payload: crdt.Payload{CommentID: ticketID + "-c000002", CommentBody: "Second", ObservedSlotOps: []string{"op-label", "op-related"}}}),
			[]core.MaterializedTableDrift{{TableName: "ticket_comments", MissingRows: 1, TicketIDs: []string{ticketID}}},
			[]core.StateTallyDrift{
				{State: "open", Stored: &core.StateTally{Tickets: 3, Comments: 2}, Actual: &core.StateTally{Tickets: 3, Comments: 1}},
			},
		},
		{
			"comment row extra", "ticket_comments", appendAll(deleteTicket),
			[]core.MaterializedTableDrift{{TableName: "ticket_comments", ExtraRows: 1, TicketIDs: []string{ticketID}}},
			nil,
		},
		{
			"relationship row extra", "ticket_relationships",
			appendAll(crdt.Operation{OpID: "op-unrelate", CausalParent: new("op-related"), Endpoints: [2]string{ticketID, peerID}, OpType: crdt.OpRelatedSet, Payload: crdt.Payload{RelatedState: crdt.RelatedAbsent}}),
			[]core.MaterializedTableDrift{{TableName: "ticket_relationships", ExtraRows: 1, TicketIDs: []string{ticketID, peerID}}},
			nil,
		},
		{
			"relationship row missing", "ticket_relationships",
			appendAll(crdt.Operation{OpID: "op-block", Endpoints: [2]string{ticketID, peerID}, OpType: crdt.OpBlockingSet, Payload: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA}}),
			[]core.MaterializedTableDrift{{TableName: "ticket_relationships", MissingRows: 1, TicketIDs: []string{ticketID, peerID}}},
			nil,
		},
		{
			"operation missing", "operations", appendAll(retitle),
			[]core.MaterializedTableDrift{{TableName: "tickets", ChangedRows: 1, TicketIDs: []string{ticketID}}},
			nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			store := sqlite.NewStore()
			dir := seedOperations(t, store, []crdt.Operation{
				{OpID: "op-create", TicketID: ticketID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-peer", TicketID: peerID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Peer", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-unrelated", TicketID: unrelatedID, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Unrelated", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-label", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpLabelSet, Payload: crdt.Payload{LabelKey: "area", LabelValue: "storage"}},
				{OpID: "op-related", Endpoints: [2]string{ticketID, peerID}, OpType: crdt.OpRelatedSet, Payload: crdt.Payload{RelatedState: crdt.RelatedPresent}},
				{OpID: "op-comment", CausalParent: new("op-create"), TicketID: ticketID, OpType: crdt.OpCommentAdd, Payload: crdt.Payload{CommentID: commentID, CommentBody: "First", ObservedSlotOps: []string{"op-label", "op-related"}}},
			})
			dbPath := filepath.Join(dir, ".np", "replica.npdb")
			opts := core.DiscoveryOptions{ExplicitWorkspace: dir}
			rollBackTable(t, dbPath, tc.table, func() {
				if err := store.OpenWrite(t.Context(), opts, tc.change); err != nil {
					t.Fatalf("given change: %v", err)
				}
			})
			before := dumpProtectedAndSearchTables(t, dbPath)

			// When
			report, inspectErr := inspectPath(t, store, dir)
			affectedCreateOp := map[string]string{ticketID: "op-create", "APP-000004": "op-new"}[tc.want[0].TicketIDs[0]]
			affectedErr := store.OpenWrite(t.Context(), opts, commentOn(tc.want[0].TicketIDs[0], affectedCreateOp))
			afterAffected := dumpProtectedAndSearchTables(t, dbPath)
			unrelatedErr := store.OpenWrite(t.Context(), opts, setTitle(unrelatedID, "op-unrelated"))

			// Then
			if inspectErr != nil {
				t.Fatalf("InspectWorkspace: %v", inspectErr)
			}
			if diff := cmp.Diff(tc.want, report.MaterializedDrift); diff != "" {
				t.Errorf("materialized drift (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantTallies, report.TallyDrift); diff != "" {
				t.Errorf("tally drift (-want +got):\n%s", diff)
			}
			if len(report.TableFailures) != 0 {
				t.Errorf("given valid MACs, expected no table failure, got %+v", report.TableFailures)
			}
			requireTamperedAndUnchanged(t, affectedErr, before, afterAffected)
			if unrelatedErr != nil {
				t.Errorf("expected a write to an unrelated ticket to succeed, got %v", unrelatedErr)
			}
		})
	}
}

// TestStore_InspectWorkspace_ComparesTablesThatVerify checks that a failed table hides
// neither the comparison of the other tables nor its own failure.
func TestStore_InspectWorkspace_ComparesTablesThatVerify(t *testing.T) {
	cases := []struct {
		name         string
		tamper       string
		wantFailures []string
		wantDrift    []core.MaterializedTableDrift
	}{
		{
			"another materialized table fails", `UPDATE ticket_labels SET value = 'forged';`,
			[]string{"ticket_labels"},
			[]core.MaterializedTableDrift{{TableName: "tickets", ChangedRows: 1, TicketIDs: []string{"APP-000001"}}},
		},
		{
			"the drifted table fails", `UPDATE tickets SET title = 'forged';`,
			[]string{"tickets"},
			nil,
		},
		{
			"the operations fail", `UPDATE operations SET seq = seq + 10 WHERE op_id = 'op-label';`,
			[]string{"operations"},
			nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given: a tickets table that disagrees with the log, and then a table that fails verification.
			store := sqlite.NewStore()
			dir := seedOperations(t, store, []crdt.Operation{
				{OpID: "op-create", TicketID: "APP-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "op-label", CausalParent: new("op-create"), TicketID: "APP-000001", OpType: crdt.OpLabelSet, Payload: crdt.Payload{LabelKey: "area", LabelValue: "storage"}},
			})
			dbPath := filepath.Join(dir, ".np", "replica.npdb")
			rollBackTable(t, dbPath, "tickets", func() {
				if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, setTitle("APP-000001", "op-create")); err != nil {
					t.Fatalf("given change: %v", err)
				}
			})
			execRawSQL(t, dbPath, tc.tamper)

			// When
			report, err := inspectPath(t, store, dir)
			// Then
			if err != nil {
				t.Fatalf("InspectWorkspace: %v", err)
			}
			var failures []string
			for _, tf := range report.TableFailures {
				failures = append(failures, tf.TableName)
			}
			if diff := cmp.Diff(tc.wantFailures, failures); diff != "" {
				t.Errorf("table failures (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantDrift, report.MaterializedDrift); diff != "" {
				t.Errorf("materialized drift (-want +got):\n%s", diff)
			}
		})
	}
}

// TestStore_InspectWorkspace_ComparesTalliesWhenTheirTablesVerify checks that only a failure
// of the three tables that the comparison reads can prevent it.
func TestStore_InspectWorkspace_ComparesTalliesWhenTheirTablesVerify(t *testing.T) {
	drift := []core.StateTallyDrift{{State: "open", Stored: &core.StateTally{Tickets: 1}, Actual: &core.StateTally{Tickets: 2}}}
	cases := []struct {
		failingTable string
		want         []core.StateTallyDrift
	}{
		{"operations", drift},
		{"tickets", nil},
		{"ticket_labels", drift},
		{"ticket_relationships", drift},
		{"ticket_comments", nil},
		{"local_claims", drift},
		{"workspace_tallies", nil},
	}
	for _, tc := range cases {
		t.Run(tc.failingTable, func(t *testing.T) {
			// Given: tallies from before the second ticket existed, and then a table that fails verification.
			store := sqlite.NewStore()
			dir := seedOperations(t, store, []crdt.Operation{
				{OpID: "op-one", TicketID: "APP-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
			})
			dbPath := filepath.Join(dir, ".np", "replica.npdb")
			rollBackTable(t, dbPath, "workspace_tallies", func() {
				if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, func(w core.WriteSession) error {
					hlc := crdt.HLC{PhysicalMS: 3000}
					return w.AppendOperations([]crdt.Operation{{
						OpID: "op-two", TicketID: "APP-000002", OpType: crdt.OpTicketCreate, ReplicaID: "rep-1", HLC: hlc, WallTimeMS: 3000, Author: "alice",
						Payload: crdt.Payload{Title: "Two", Priority: crdt.PriorityP2, State: crdt.StateOpen},
					}}, hlc)
				}); err != nil {
					t.Fatalf("given second ticket: %v", err)
				}
			})
			execRawSQL(t, dbPath, `UPDATE integrity_tables SET table_mac = zeroblob(32) WHERE table_name = ?;`, tc.failingTable)

			// When
			report, err := inspectPath(t, store, dir)
			// Then
			if err != nil {
				t.Fatalf("InspectWorkspace: %v", err)
			}
			if len(report.TableFailures) != 1 || report.TableFailures[0].TableName != tc.failingTable {
				t.Errorf("expected only %s to fail verification, got %+v", tc.failingTable, report.TableFailures)
			}
			if diff := cmp.Diff(tc.want, report.TallyDrift); diff != "" {
				t.Errorf("tally drift (-want +got):\n%s", diff)
			}
		})
	}
}

// TestService_SQLite_DoctorWithTallyDrift_StillReportsOtherProblems checks that wrong counts
// in tables that verify hide neither a damaged search index nor a problem in the tickets.
func TestService_SQLite_DoctorWithTallyDrift_StillReportsOtherProblems(t *testing.T) {
	// Given: tallies from before a ticket with a missing parent existed, and a missing search table.
	store := sqlite.NewStore()
	dir := seedOperations(t, store, []crdt.Operation{
		{OpID: "op-one", TicketID: "APP-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
	})
	dbPath := filepath.Join(dir, ".np", "replica.npdb")
	rollBackTable(t, dbPath, "workspace_tallies", func() {
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, func(w core.WriteSession) error {
			hlc := crdt.HLC{PhysicalMS: 3000}
			return w.AppendOperations([]crdt.Operation{{
				OpID: "op-orphan", TicketID: "APP-000002", OpType: crdt.OpTicketCreate, ReplicaID: "rep-1", HLC: hlc, WallTimeMS: 3000, Author: "alice",
				Payload: crdt.Payload{Title: "Orphan", Priority: crdt.PriorityP2, State: crdt.StateOpen, Parent: new("APP-000009")},
			}}, hlc)
		}); err != nil {
			t.Fatalf("given orphan: %v", err)
		}
	})
	execRawSQL(t, dbPath, `DROP TABLE comments_fts;`)

	// When
	report, err := newSQLiteService(store, 1).WorkspaceDoctor(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, CWD: dir})
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	var checks []string
	for _, f := range report.Findings {
		checks = append(checks, f.CheckID)
	}
	if diff := cmp.Diff([]string{"dangling_parent", "search_index", "workspace_integrity"}, checks); diff != "" {
		t.Errorf("checks (-want +got):\n%s", diff)
	}
}

// TestService_SQLite_RandomWritesAndMerges_NeverDisagreeWithTheLog guards against false
// alarms: whatever mix of commands and merges ran, no command may report tampering, and
// doctor must find the tables equal to a reduction of the whole log.
func TestService_SQLite_RandomWritesAndMerges_NeverDisagreeWithTheLog(t *testing.T) {
	const stepsPerSeed = 150
	applied := make(map[string]int)
	for seed := range uint64(6) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			// Given: two replicas of one workspace.
			rng := mathrand.New(mathrand.NewPCG(seed, 0))
			store := sqlite.NewStore()
			svc := newSQLiteService(store, byte(seed))
			const ticketCount = 6
			var tickets []string
			var ops []crdt.Operation
			for i := range ticketCount {
				id := fmt.Sprintf("APP-00000%d", i)
				tickets = append(tickets, id)
				ops = append(ops, crdt.Operation{OpID: "op-" + id, TicketID: id, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: id, Priority: crdt.PriorityP2, State: crdt.StateOpen}})
			}
			first := seedOperations(t, store, ops)
			second := t.TempDir()
			if _, err := store.InitWorkspace(t.Context(), second, "APP", "rep-2", randBytes(t, 32)); err != nil {
				t.Fatalf("given InitWorkspace: %v", err)
			}
			replicas := []core.SharedOptions{
				{Mode: core.ModeNitpicking, Author: "alice", CWD: first},
				{Mode: core.ModeNitpicking, Author: "bob", CWD: second},
			}
			mergeInto := func(target, source core.SharedOptions) error {
				path := filepath.Join(source.CWD, "replica.npb")
				if _, err := svc.BundleCreate(t.Context(), source, path, true, true); err != nil {
					return err
				}
				_, err := svc.BundleMerge(t.Context(), target, path, false, 1<<20)
				return err
			}
			if err := mergeInto(replicas[1], replicas[0]); err != nil {
				t.Fatalf("given the first merge: %v", err)
			}

			// When
			var unexpected []string
			for step := range stepsPerSeed {
				shared := replicas[rng.IntN(2)]
				other := replicas[0]
				if shared.CWD == first {
					other = replicas[1]
				}
				id, peer := tickets[rng.IntN(ticketCount)], tickets[rng.IntN(ticketCount)]
				label := fmt.Sprintf("%s:v%d", []string{"area", "Area", "team"}[rng.IntN(3)], rng.IntN(3))
				relType := []core.RelType{core.RelBlockedBy, core.RelBlocks, core.RelRelatedTo}[rng.IntN(3)]
				var name string
				var err error
				switch roll := rng.IntN(100); {
				case roll < 15:
					name = "comment add"
					_, err = svc.CommentAdd(t.Context(), shared, id, fmt.Sprintf("Note %d", step))
				case roll < 25:
					name = "ticket update"
					_, err = svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{Shared: shared, TicketID: id, Title: new(fmt.Sprintf("Title %d", step)), ParentSet: roll%2 == 0, Parent: &peer})
				case roll < 35:
					name = "label set"
					_, _, _, err = svc.LabelSet(t.Context(), shared, label, id)
				case roll < 42:
					name = "label remove"
					_, _, err = svc.LabelRemove(t.Context(), shared, "area", id)
				case roll < 58:
					name = "rel add"
					_, err = svc.RelAdd(t.Context(), core.RelMutateRequest{Shared: shared, Source: id, Type: relType, Target: peer})
				case roll < 66:
					name = "rel remove"
					_, err = svc.RelRemove(t.Context(), core.RelMutateRequest{Shared: shared, Source: id, Type: relType, Target: peer})
				case roll < 71:
					name = "state defer"
					_, err = svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: shared, TicketID: id})
				case roll < 76:
					name = "state undefer"
					_, err = svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: shared, TicketID: id, TicketIDSet: true})
				case roll < 78:
					name = "state close"
					_, err = svc.StateClose(t.Context(), core.StateCloseRequest{Shared: shared, TicketID: id, ClosingReason: "Done"})
				case roll < 80:
					name = "ticket delete"
					_, err = svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: shared, TicketID: id, Children: core.ChildrenDetach})
				case roll < 88:
					name = "dismiss"
					err = dismissRandomOperation(t, store, shared.CWD, rng, step)
				default:
					name = "merge"
					err = mergeInto(shared, other)
				}
				if err == nil {
					applied[name]++
				} else if ce, ok := errors.AsType[*core.Error](err); !ok || ce.Category == core.CategoryStorageError {
					unexpected = append(unexpected, fmt.Sprintf("step %d, %s: %v", step, name, err))
				}
			}
			var reports []core.IntegrityReport
			for _, shared := range replicas {
				report, err := inspectPath(t, store, shared.CWD)
				if err != nil {
					t.Fatalf("InspectWorkspace: %v", err)
				}
				reports = append(reports, report)
			}

			// Then
			if len(unexpected) > 0 {
				t.Errorf("expected only ordinary refusals, got:\n%s", strings.Join(unexpected, "\n"))
			}
			for i, report := range reports {
				if want := (core.IntegrityReport{WorkspacePath: report.WorkspacePath}); !cmp.Equal(want, report) {
					t.Errorf("replica %d: expected a clean report, got %+v", i, report)
				}
			}
		})
	}
	for _, name := range []string{
		"comment add", "ticket update", "label set", "label remove", "rel add", "rel remove",
		"state defer", "state undefer", "state close", "ticket delete", "dismiss", "merge",
	} {
		if applied[name] == 0 {
			t.Errorf("expected at least one successful %s across all seeds, got %v", name, applied)
		}
	}
}

// dismissRandomOperation dismisses a comment or a losing branch, as a merged bundle can.
// It does nothing when the workspace has neither.
func dismissRandomOperation(t *testing.T, store *sqlite.Store, dir string, rng *mathrand.Rand, step int) error {
	t.Helper()
	return store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, func(w core.WriteSession) error {
		ops, err := w.AllOperations()
		if err != nil {
			return err
		}
		reduced := crdt.Reduce(ops)
		var targets []string
		addAlternatives := func(slot crdt.SlotOutcome) {
			for _, op := range slot.Alternatives {
				targets = append(targets, op.OpID)
			}
		}
		for _, ticket := range reduced.Tickets {
			for _, slot := range ticket.FieldSlots {
				addAlternatives(slot)
			}
			for _, slot := range ticket.LabelSlots {
				addAlternatives(slot)
			}
			addAlternatives(ticket.StateSlot)
			for _, comment := range ticket.Comments {
				if !reduced.DismissedOpIDs[comment.OpID] {
					targets = append(targets, comment.OpID)
				}
			}
		}
		for _, slots := range []map[[2]string]crdt.SlotOutcome{reduced.BlockingSlots, reduced.RelatedSlots} {
			for _, slot := range slots {
				addAlternatives(slot)
			}
		}
		if len(targets) == 0 {
			return nil
		}
		slices.Sort(targets)
		hlc := w.Metadata().HLC
		hlc.LogicalCounter++
		return w.AppendOperations([]crdt.Operation{{
			OpID: fmt.Sprintf("op-dismiss-%s-%d", w.Metadata().ReplicaID, step), CausalParent: &targets[rng.IntN(len(targets))],
			ReplicaID: w.Metadata().ReplicaID, HLC: hlc, WallTimeMS: hlc.PhysicalMS, Author: "alice", OpType: crdt.OpBranchDismiss,
		}}, hlc)
	})
}
