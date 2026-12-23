package core_test

import (
	"context"
	"encoding/hex"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// nowMS is the time that newTestService fixes, an hour after the seeded operations.
var nowMS = seedStartMS + 60*60*1000

func TestService_WorkspaceReset_ClearsEverythingExceptThePrefix(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"},
		seedTicket{ID: "APP-bbbbbb", State: crdt.StateClosed, ClaimToken: "token-b"},
		seedTicket{ID: "APP-cccccc", Deleted: true},
	)
	shared := human()
	shared.Author = "" // Reset does not require an author.

	// When
	info, err := svc.WorkspaceReset(t.Context(), shared)
	// Then
	if err != nil {
		t.Fatalf("WorkspaceReset: %v", err)
	}
	after := takeSnapshot(t, store)
	if after.Info.ReplicaID == "replica-before" || after.Info.ReplicaID == "" {
		t.Fatalf("expected a fresh replica ID, got %q", after.Info.ReplicaID)
	}
	want := core.WorkspaceInfo{Path: workspacePath, Prefix: "APP", ReplicaID: after.Info.ReplicaID}
	requireSame(t, "workspace metadata", want, after.Info)
	requireSame(t, "returned metadata", want, info)
	if len(after.Operations) != 0 {
		t.Fatalf("expected no operations, got %d", len(after.Operations))
	}
	requireSame(t, "claims", []string{}, after.claimedIDs())
}

func TestService_WorkspaceReset_Refusals_ChangeNothing(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		options func(*core.SharedOptions)
		want    core.Category
	}{
		{"other prefix", func(o *core.SharedOptions) { o.ExplicitWorkspace, o.ExplicitPrefix = projectDir, "OTHER" }, core.CategoryPrefixMismatch},
		{"invalid prefix", func(o *core.SharedOptions) { o.ExplicitPrefix = "lower" }, core.CategoryValidationError},
		{"empty workspace path", func(o *core.SharedOptions) { o.WorkspaceSet = true }, core.CategoryValidationError},
		{"no workspace at the path", func(o *core.SharedOptions) { o.ExplicitWorkspace = "/elsewhere" }, core.CategoryNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
			before := takeSnapshot(t, store)
			shared := human()
			tc.options(&shared)

			// When
			_, err := svc.WorkspaceReset(t.Context(), shared)

			// Then
			requireRefused(t, err, tc.want, before, takeSnapshot(t, store))
		})
	}
}

func TestService_WorkspaceReset_WhileTheWorkspaceIsLocked_ChangesNothing(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
	before := takeSnapshot(t, store)
	store.ForceBusy = true

	// When
	_, err := svc.WorkspaceReset(t.Context(), human())

	// Then
	store.ForceBusy = false
	requireRefused(t, err, core.CategoryStorageError, before, takeSnapshot(t, store))
}

func TestService_BundleRestore_ReplacesOperationsAndClearsEveryClaim(t *testing.T) {
	t.Parallel()

	// Given: the bundle keeps the claimed ticket A, drops the claimed ticket B,
	// and adds C. The workspace clock is ahead of the bundle and the wall clock.
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"},
		seedTicket{ID: "APP-bbbbbb", ClaimToken: "token-b"},
	)
	ahead := seedOperations(seedTicket{ID: "APP-dddddd"})
	ahead[0].HLC.PhysicalMS = nowMS + 5_000
	appendToWorkspace(t, store, ahead...)
	restored := seedOperations(seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-cccccc", State: crdt.StateDeferred})
	path := writeBundle(t, store, restored...)
	shared := human()
	shared.Author = "" // Restore does not require an author.

	// When
	result, err := svc.BundleRestore(t.Context(), shared, path, 60)
	// Then
	if err != nil {
		t.Fatalf("BundleRestore: %v", err)
	}
	requireSame(t, "result", core.BundleRestoreResult{WorkspacePath: workspacePath, Prefix: "APP", OperationCount: 3}, result)
	after := takeSnapshot(t, store)
	requireSame(t, "operations", restored, after.Operations)
	requireSame(t, "claims", []string{}, after.claimedIDs())
	if after.Info.ReplicaID == "replica-before" || after.Info.ReplicaID == "" {
		t.Fatalf("expected a fresh replica ID, got %q", after.Info.ReplicaID)
	}
	requireSame(t, "HLC restarted from zero", crdt.HLC{PhysicalMS: nowMS}, after.Info.HLC)
}

func TestService_BundleRestore_EmptyBundle_EmptiesTheWorkspace(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
	before := takeSnapshot(t, store)
	if before.Info.HLC == (crdt.HLC{}) {
		t.Fatalf("precondition failed: expected non-zero starting HLC, got %+v", before.Info.HLC)
	}
	path := writeBundle(t, store)

	// When
	_, err := svc.BundleRestore(t.Context(), human(), path, 60)
	// Then
	if err != nil {
		t.Fatalf("BundleRestore: %v", err)
	}
	after := takeSnapshot(t, store)
	if len(after.Operations) != 0 {
		t.Fatalf("expected no operations, got %d", len(after.Operations))
	}
	requireSame(t, "claims", []string{}, after.claimedIDs())
	requireSame(t, "HLC reset to zero", crdt.HLC{}, after.Info.HLC)
}

func TestService_BundleMerge_RemovesClaimsOnlyForTicketsTheMergeDeletes(t *testing.T) {
	t.Parallel()

	// Given: every ticket is claimed. The bundle deletes the parent and one
	// other ticket, closes a third, and does not mention the last.
	const (
		deletedParent = "APP-aaaaaa"
		orphanedChild = "APP-bbbbbb"
		deletedLeaf   = "APP-cccccc"
		closedByMerge = "APP-dddddd"
		localOnly     = "APP-eeeeee"
	)
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: deletedParent, ClaimToken: "token-a"},
		seedTicket{ID: orphanedChild, Parent: deletedParent, ClaimToken: "token-b"},
		seedTicket{ID: deletedLeaf, ClaimToken: "token-c"},
		seedTicket{ID: closedByMerge, ClaimToken: "token-d"},
		seedTicket{ID: localOnly, ClaimToken: "token-e"},
	)
	before := takeSnapshot(t, store)
	shared := before.Operations[:4] // The four creates other than localOnly's.
	incoming := []crdt.Operation{
		remoteDelete(deletedParent, 10),
		remoteDelete(deletedLeaf, 11),
		remoteStateSet(closedByMerge, crdt.StateClosed, 12),
	}
	path := writeBundle(t, store, slices.Concat(shared, incoming)...)

	// When
	result, err := svc.BundleMerge(t.Context(), human(), path, false, 60)
	// Then
	if err != nil {
		t.Fatalf("BundleMerge: %v", err)
	}
	after := takeSnapshot(t, store)
	survivingClaims := []core.ClaimRecord{before.Claims[1], before.Claims[3], before.Claims[4]}
	requireSame(t, "claims", survivingClaims, after.Claims)
	requireSame(t, "added operations", incoming, after.operationsSince(before))
	requireSame(t, "states", map[string]crdt.State{
		orphanedChild: crdt.StateOpen,
		closedByMerge: crdt.StateClosed,
		localOnly:     crdt.StateOpen,
	}, after.states())
	requireSame(t, "HLC", crdt.HLC{PhysicalMS: nowMS}, after.Info.HLC)
	requireSame(t, "replica ID", before.Info.ReplicaID, after.Info.ReplicaID)
	if result.DryRun || result.Report.AddedCount != 3 {
		t.Fatalf("expected a committed merge of 3 operations, got dry run %v with %d", result.DryRun, result.Report.AddedCount)
	}
}

func TestService_BundleMerge_DryRun_ReportsTheMergeButChangesNothing(t *testing.T) {
	t.Parallel()

	// Given: merging would delete a claimed ticket.
	const ticket = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, ClaimToken: "token-a"})
	before := takeSnapshot(t, store)
	path := writeBundle(t, store, before.Operations[0], remoteDelete(ticket, 10))

	// When
	result, err := svc.BundleMerge(t.Context(), human(), path, true, 60)
	// Then
	if err != nil {
		t.Fatalf("BundleMerge: %v", err)
	}
	requireSame(t, "workspace after a dry run", before, takeSnapshot(t, store))
	if !result.DryRun || result.Report.AddedCount != 1 {
		t.Fatalf("expected a dry run that would add 1 operation, got dry run %v with %d", result.DryRun, result.Report.AddedCount)
	}
}

func TestService_BundleMerge_NothingNew_ChangesNothing(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
	before := takeSnapshot(t, store)
	path := writeBundle(t, store, before.Operations...)

	// When
	_, err := svc.BundleMerge(t.Context(), human(), path, false, 60)
	// Then
	if err != nil {
		t.Fatalf("BundleMerge: %v", err)
	}
	requireSame(t, "workspace after merging its own operations", before, takeSnapshot(t, store))
}

func TestService_BundleMerge_ClockMovesToTheLatestOperationOnEitherSide(t *testing.T) {
	t.Parallel()

	// The workspace and the bundle each hold an operation ahead of the wall clock.
	cases := []struct {
		name            string
		local, incoming crdt.HLC
		want            crdt.HLC
	}{
		{
			name:     "workspace is further ahead",
			local:    crdt.HLC{PhysicalMS: nowMS + 30_000, LogicalCounter: 7},
			incoming: crdt.HLC{PhysicalMS: nowMS + 10_000, LogicalCounter: 9},
			want:     crdt.HLC{PhysicalMS: nowMS + 30_000, LogicalCounter: 7},
		},
		{
			name:     "bundle is further ahead",
			local:    crdt.HLC{PhysicalMS: nowMS + 10_000, LogicalCounter: 9},
			incoming: crdt.HLC{PhysicalMS: nowMS + 30_000, LogicalCounter: 7},
			want:     crdt.HLC{PhysicalMS: nowMS + 30_000, LogicalCounter: 7},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t)
			local := seedOperations(seedTicket{ID: "APP-aaaaaa"})
			local[0].HLC = tc.local
			appendToWorkspace(t, store, local...)
			incoming := seedOperations(seedTicket{ID: "APP-bbbbbb"})
			incoming[0].HLC = tc.incoming
			path := writeBundle(t, store, incoming...)

			// When
			_, err := svc.BundleMerge(t.Context(), human(), path, false, 60)
			// Then
			if err != nil {
				t.Fatalf("BundleMerge: %v", err)
			}
			requireSame(t, "workspace HLC", tc.want, takeSnapshot(t, store).Info.HLC)
		})
	}
}

// bundleReaders are the operations that read a bundle into a workspace.
var bundleReaders = []struct {
	name string
	run  func(t *testing.T, svc *core.Service, shared core.SharedOptions, path string, toleranceSeconds int64) error
}{
	{"restore", func(t *testing.T, svc *core.Service, shared core.SharedOptions, path string, toleranceSeconds int64) error {
		_, err := svc.BundleRestore(t.Context(), shared, path, toleranceSeconds)
		return err
	}},
	{"merge", func(t *testing.T, svc *core.Service, shared core.SharedOptions, path string, toleranceSeconds int64) error {
		_, err := svc.BundleMerge(t.Context(), shared, path, false, toleranceSeconds)
		return err
	}},
	{"merge dry run", func(t *testing.T, svc *core.Service, shared core.SharedOptions, path string, toleranceSeconds int64) error {
		_, err := svc.BundleMerge(t.Context(), shared, path, true, toleranceSeconds)
		return err
	}},
}

func TestService_RejectedBundle_LeavesOperationsAndClaimsUnchanged(t *testing.T) {
	t.Parallel()

	const ticket = "APP-aaaaaa"
	valid := func(t *testing.T, store *memory.Store) string {
		return writeBundle(t, store, seedOperations(seedTicket{ID: "APP-bbbbbb"})...)
	}
	cases := []struct {
		name      string
		path      func(t *testing.T, store *memory.Store) string
		options   func(*core.SharedOptions)
		tolerance int64
		want      core.Category
	}{
		{
			name: "empty path",
			path: func(*testing.T, *memory.Store) string { return "" },
			want: core.CategoryValidationError,
		},
		{
			name: "missing file",
			path: func(*testing.T, *memory.Store) string { return "/repo/missing.npb" },
			want: core.CategoryNotFound,
		},
		{
			name:      "negative tolerance",
			path:      valid,
			tolerance: -1,
			want:      core.CategoryValidationError,
		},
		{
			name:    "expected prefix differs from the workspace",
			path:    valid,
			options: func(o *core.SharedOptions) { o.ExplicitWorkspace, o.ExplicitPrefix = projectDir, "OTHER" },
			want:    core.CategoryPrefixMismatch,
		},
		{
			name: "not a bundle",
			path: func(t *testing.T, store *memory.Store) string {
				return writeFile(t, store, []byte("not a bundle"))
			},
			want: core.CategoryValidationError,
		},
		{
			name: "unsupported bundle version",
			path: func(t *testing.T, store *memory.Store) string {
				raw, err := hex.DecodeString("d9d9f7a200444e5042000102")
				if err != nil {
					t.Fatalf("precondition failed: %v", err)
				}
				return writeFile(t, store, raw)
			},
			want: core.CategoryStorageError,
		},
		{
			name: "bundle from another project",
			path: func(t *testing.T, store *memory.Store) string {
				return writeBundleWithPrefix(t, store, "OTHER", seedOperations(seedTicket{ID: "OTHER-aaaaaa"})...)
			},
			want: core.CategoryPrefixMismatch,
		},
		{
			name: "operation without its causal parent",
			path: func(t *testing.T, store *memory.Store) string {
				return writeBundle(t, store, remoteDelete(ticket, 10))
			},
			want: core.CategoryValidationError,
		},
		{
			name: "operation further ahead than the tolerance",
			path: func(t *testing.T, store *memory.Store) string {
				ops := seedOperations(seedTicket{ID: "APP-bbbbbb"})
				ops[0].HLC.PhysicalMS = nowMS + 1
				return writeBundle(t, store, ops...)
			},
			want: core.CategoryValidationError,
		},
		{
			name: "wall time past the supported ceiling",
			path: func(t *testing.T, store *memory.Store) string {
				ops := seedOperations(seedTicket{ID: "APP-bbbbbb"})
				ops[0].WallTimeMS = uint64(core.MaxSupportedTimestampMS) + 1
				return writeBundle(t, store, ops...)
			},
			want: core.CategoryValidationError,
		},
	}
	for _, reader := range bundleReaders {
		for _, tc := range cases {
			t.Run(reader.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, ClaimToken: "token-a"})
				path := tc.path(t, store)
				before := takeSnapshot(t, store)
				shared := human()
				if tc.options != nil {
					tc.options(&shared)
				}

				// When
				err := reader.run(t, svc, shared, path, tc.tolerance)

				// Then
				requireRefused(t, err, tc.want, before, takeSnapshot(t, store))
			})
		}
	}
}

func TestService_FutureOperation_WithinALargerTolerance_IsAccepted(t *testing.T) {
	t.Parallel()

	for _, reader := range bundleReaders {
		t.Run(reader.name, func(t *testing.T) {
			t.Parallel()

			// Given: the operation is 100 seconds ahead of the local clock.
			svc, store := newSeededWorkspace(t)
			ops := seedOperations(seedTicket{ID: "APP-bbbbbb"})
			ops[0].HLC.PhysicalMS = nowMS + 100_000
			path := writeBundle(t, store, ops...)

			// When
			err := reader.run(t, svc, human(), path, 100)
			// Then
			if err != nil {
				t.Fatalf("expected a tolerance of 100 seconds to accept the bundle, got %v", err)
			}
		})
	}
}

func TestService_FutureOperation_WithVeryLargeTolerance_IsAccepted(t *testing.T) {
	t.Parallel()

	tolerances := []struct {
		name      string
		tolerance int64
	}{
		{"18446744073709552", 18446744073709552},
		{"9223372036854775807", math.MaxInt64},
	}
	for _, reader := range bundleReaders {
		for _, tc := range tolerances {
			t.Run(reader.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()

				// Given: the operation is 5 seconds ahead of the local clock.
				svc, store := newSeededWorkspace(t)
				ops := seedOperations(seedTicket{ID: "APP-bbbbbb"})
				ops[0].HLC.PhysicalMS = nowMS + 5_000
				path := writeBundle(t, store, ops...)

				// When
				err := reader.run(t, svc, human(), path, tc.tolerance)
				// Then
				if err != nil {
					t.Fatalf("expected tolerance %d to accept the bundle, got %v", tc.tolerance, err)
				}
			})
		}
	}
}

func TestService_OperationPastCeiling_WithVeryLargeTolerance_IsRejected(t *testing.T) {
	t.Parallel()

	tolerances := []struct {
		name      string
		tolerance int64
	}{
		{"18446744073709552", 18446744073709552},
		{"9223372036854775807", math.MaxInt64},
	}
	pastCeiling := []struct {
		name   string
		mutate func(op *crdt.Operation)
	}{
		{"wall_time_ms", func(op *crdt.Operation) { op.WallTimeMS = uint64(core.MaxSupportedTimestampMS) + 1 }},
		{"hlc_physical_ms", func(op *crdt.Operation) { op.HLC.PhysicalMS = uint64(core.MaxSupportedTimestampMS) + 1 }},
	}
	for _, reader := range bundleReaders {
		for _, tol := range tolerances {
			for _, field := range pastCeiling {
				t.Run(reader.name+"/"+tol.name+"/"+field.name, func(t *testing.T) {
					t.Parallel()

					// Given
					svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
					ops := seedOperations(seedTicket{ID: "APP-bbbbbb"})
					field.mutate(&ops[0])
					path := writeBundle(t, store, ops...)
					before := takeSnapshot(t, store)

					// When
					err := reader.run(t, svc, human(), path, tol.tolerance)

					// Then
					requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
					if refusal := asRefusal(t, err); refusal.Reason != "timestamp_out_of_range" {
						t.Fatalf("expected reason timestamp_out_of_range, got %q", refusal.Reason)
					}
				})
			}
		}
	}
}

func TestService_BundleMerge_FutureOperationAlreadyPresent_IsStillRefused(t *testing.T) {
	t.Parallel()

	for _, dryRun := range []bool{false, true} {
		name := "committed"
		if dryRun {
			name = "dry run"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: the workspace already holds an operation from two hours
			// ahead, accepted earlier under a larger tolerance.
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
			future := seedOperations(seedTicket{ID: "APP-bbbbbb"})
			future[0].HLC.PhysicalMS = nowMS + 2*60*60*1000
			appendToWorkspace(t, store, future...)
			path := writeBundle(t, store, future...)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.BundleMerge(t.Context(), human(), path, dryRun, 60)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			refusal := asRefusal(t, err)
			if refusal.Context == nil || refusal.Context.OpID != future[0].OpID {
				t.Fatalf("expected the refusal to name %s, got %+v", future[0].OpID, refusal.Context)
			}
		})
	}
}

func TestService_BundleMerge_ConflictWithTheWorkspace_NamesTheConflictAndChangesNothing(t *testing.T) {
	t.Parallel()

	const ticket = "APP-aaaaaa"
	cases := []struct {
		name   string
		change func(create *crdt.Operation)
		want   core.ErrorContext
	}{
		{
			name:   "same op_id with different content",
			change: func(create *crdt.Operation) { create.Payload.Title = "Something else" },
			want:   core.ErrorContext{OpID: opID("create", ticket)},
		},
		{
			name:   "same ticket ID created twice",
			change: func(create *crdt.Operation) { create.OpID = "remote-create" },
			want:   core.ErrorContext{TicketIDs: []string{ticket}},
		},
	}
	for _, tc := range cases {
		for dryRun, mode := range map[bool]string{false: "committed", true: "dry run"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				t.Parallel()

				// Given: the bundle is valid on its own.
				svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, ClaimToken: "token-a"})
				incoming := seedOperations(seedTicket{ID: ticket})
				tc.change(&incoming[0])
				path := writeBundle(t, store, incoming...)
				before := takeSnapshot(t, store)

				// When
				_, err := svc.BundleMerge(t.Context(), human(), path, dryRun, 60)

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
				requireSame(t, "error context", &tc.want, asRefusal(t, err).Context)
			})
		}
	}
}

// remoteDelete deletes a ticket that holds only its create operation, and
// remoteStateSet changes its state. Both come from another replica, offsetMS
// after the first seeded operation.
func remoteDelete(ticketID string, offsetMS uint64) crdt.Operation {
	return remoteOperation(ticketID, "remote-delete-"+ticketID, offsetMS, crdt.OpTicketDelete,
		crdt.Payload{ObservedLeafOps: []string{opID("create", ticketID)}})
}

func remoteStateSet(ticketID string, state crdt.State, offsetMS uint64) crdt.Operation {
	return remoteOperation(ticketID, "remote-state-"+ticketID, offsetMS, crdt.OpStateSet, crdt.Payload{State: state})
}

func remoteOperation(ticketID, id string, offsetMS uint64, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
	return crdt.Operation{
		OpID:         id,
		CausalParent: new(opID("create", ticketID)),
		ReplicaID:    "remote-replica",
		HLC:          crdt.HLC{PhysicalMS: seedStartMS + offsetMS},
		WallTimeMS:   seedStartMS + offsetMS,
		Author:       "bob",
		TicketID:     ticketID,
		OpType:       opType,
		Payload:      payload,
	}
}

// privilegedOperations are the operations that nit never offers. Each call is
// valid, so the client mode is the only reason to refuse it.
var privilegedOperations = []struct {
	name string
	run  func(t *testing.T, svc *core.Service, shared core.SharedOptions) error
}{
	{"workspace init", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		shared.CWD = "/empty"
		_, err := svc.WorkspaceInit(t.Context(), shared, "NEW")
		return err
	}},
	{"workspace reset", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.WorkspaceReset(t.Context(), shared)
		return err
	}},
	{"workspace fix search_index", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.WorkspaceFix(t.Context(), shared, "search_index", false)
		return err
	}},
	{"ticket delete", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: shared, TicketID: "APP-bbbbbb"})
		return err
	}},
	{"claim break", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.ClaimBreak(t.Context(), shared, "APP-cccccc")
		return err
	}},
	{"state close-completed", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: shared, ClosingReason: "Done"})
		return err
	}},
	{"state close-completed dry run", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: shared, ClosingReason: "Done", DryRun: true})
		return err
	}},
	{"bundle create", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.BundleCreate(t.Context(), shared, "out.npb", true, false)
		return err
	}},
	{"bundle restore", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.BundleRestore(t.Context(), shared, "incoming.npb", 60)
		return err
	}},
	{"bundle merge", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.BundleMerge(t.Context(), shared, "incoming.npb", false, 60)
		return err
	}},
	{"bundle merge dry run", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.BundleMerge(t.Context(), shared, "incoming.npb", true, 60)
		return err
	}},
	{"bundle combine", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.BundleCombine(t.Context(), shared, []string{"incoming.npb"}, "out.npb", false)
		return err
	}},
	{"bundle compare", func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
		_, err := svc.BundleCompare(t.Context(), shared, "incoming.npb", "", false)
		return err
	}},
}

func newPrivilegedWorkspace(t *testing.T) (*core.Service, *memory.Store) {
	t.Helper()
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-aaaaaa"},
		seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed},
		seedTicket{ID: "APP-cccccc", ClaimToken: "token-c"},
	)
	store.SeedDir("/empty")
	writeBundle(t, store, seedOperations(seedTicket{ID: "APP-dddddd"})...)
	return svc, store
}

func TestService_PrivilegedOperation_FromNit_IsRefused(t *testing.T) {
	t.Parallel()

	for _, op := range privilegedOperations {
		t.Run(op.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newPrivilegedWorkspace(t)
			before := takeSnapshot(t, store)
			shared := human()
			shared.Mode = core.ModeNit

			// When
			err := op.run(t, svc, shared)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			output, statErr := store.Stat("/repo/out.npb")
			if statErr != nil || output.Exists {
				t.Fatalf("expected no output file, got %+v (error %v)", output, statErr)
			}
			_, discoverErr := store.DiscoverWorkspace(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: "/empty"})
			if discoverErr == nil {
				t.Fatal("expected no new workspace in /empty")
			}
		})
	}
}

func TestService_PrivilegedOperation_FromNitpicking_Succeeds(t *testing.T) {
	t.Parallel()

	for _, op := range privilegedOperations {
		t.Run(op.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newPrivilegedWorkspace(t)

			// When
			err := op.run(t, svc, human())
			// Then
			if err != nil {
				t.Fatalf("expected success in nitpicking mode, got %v", err)
			}
		})
	}
}

func TestService_BundleCompare_WorkspaceVsBundle_ComparesWithoutModifyingWorkspace(t *testing.T) {
	t.Parallel()

	// Given: workspace has claimed ticket A (common), ticket B (workspace-only).
	// Bundle has A's create (common), remoteDelete of A (bundle-only, ahead of
	// workspace HLC), and ticket C (bundle-only).
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"},
		seedTicket{ID: "APP-bbbbbb"},
	)
	before := takeSnapshot(t, store)

	commonCreateA := before.Operations[0]
	delA := remoteDelete("APP-aaaaaa", 10)
	delA.HLC.PhysicalMS = nowMS + 10_000
	delA.WallTimeMS = seedStartMS + 200
	createC := seedOperations(seedTicket{ID: "APP-cccccc"})[0]
	createC.HLC.PhysicalMS = seedStartMS + 50
	createC.WallTimeMS = seedStartMS + 500
	writeBundleAt(t, store, "/repo/incoming.npb", "APP", commonCreateA, delA, createC)

	shared := human()
	shared.Author = "invalid\nauthor" // NP-CMD-BUNDLE-007 skips author validation.

	// When
	result, err := svc.BundleCompare(t.Context(), shared, "incoming.npb", "", false)
	// Then
	if err != nil {
		t.Fatalf("BundleCompare: %v", err)
	}
	want := core.BundleCompareResult{
		FirstLabel:  workspacePath,
		FirstIsWS:   true,
		SecondLabel: "/repo/incoming.npb",
		Result: core.CompareResult{
			Prefix:          "APP",
			CommonCount:     1,
			CommonLatestMS:  new(int64(commonCreateA.WallTimeMS)),
			FirstOnlyCount:  1,
			FirstLatestMS:   new(int64(before.Operations[1].WallTimeMS)),
			SecondOnlyCount: 2,
			SecondLatestMS:  new(int64(createC.WallTimeMS)),
		},
	}
	requireSame(t, "BundleCompareResult", want, result)
	requireSame(t, "workspace after compare", before, takeSnapshot(t, store))
}

func TestService_BundleCompare_WorkspaceVsBundle_DoesNotInferPrefixFromBundle(t *testing.T) {
	t.Parallel()

	// Given: an outer OTHER workspace and an inner APP workspace, with CWD in inner.
	store := memory.NewStore()
	store.SeedDir("/outer")
	store.SeedDir("/outer/inner")
	if _, err := store.InitWorkspace(t.Context(), "/outer", "OTHER", "rep-outer", []byte("salt-o")); err != nil {
		t.Fatalf("precondition failed: init outer: %v", err)
	}
	if _, err := store.InitWorkspace(t.Context(), "/outer/inner", "APP", "rep-inner", []byte("salt-i")); err != nil {
		t.Fatalf("precondition failed: init inner: %v", err)
	}
	writeBundleAt(t, store, "/outer/inner/other.npb", "OTHER", seedOperations(seedTicket{ID: "OTHER-aaaaaa"})...)
	svc := newTestService(store)
	shared := core.SharedOptions{Mode: core.ModeNitpicking, CWD: "/outer/inner"}

	// When
	_, err := svc.BundleCompare(t.Context(), shared, "other.npb", "", false)

	// Then: discovery opened the inner APP workspace rather than inferring OTHER from the bundle.
	refusal := asRefusal(t, err)
	if refusal.Category != core.CategoryPrefixMismatch {
		t.Fatalf("expected prefix_mismatch, got %v", refusal)
	}
	requireSame(t, "error context", &core.ErrorContext{ExpectedPrefix: "APP", ActualPrefix: "OTHER"}, refusal.Context)
}

func TestService_BundleCompare_BundleVsBundle_WorksWithoutWorkspaceAndWithInvalidSharedOptions(t *testing.T) {
	t.Parallel()

	// Given: no workspace initialized, ForceBusy set, and invalid shared options.
	store := memory.NewStore()
	store.SeedDir("/scratch")
	store.ForceBusy = true
	svc := newTestService(store)

	common1 := seedOperations(seedTicket{ID: "APP-aaaaaa"})[0]
	common1.WallTimeMS = 1_100
	common2 := seedOperations(seedTicket{ID: "APP-bbbbbb"})[0]
	common2.WallTimeMS = 1_200

	firstOnly := seedOperations(seedTicket{ID: "APP-cccccc"})[0]
	firstOnly.WallTimeMS = 2_100

	// In second-only, secondA has higher HLC but lower WallTimeMS than secondB.
	secondA := seedOperations(seedTicket{ID: "APP-dddddd"})[0]
	secondA.HLC.PhysicalMS = seedStartMS + 9_000
	secondA.WallTimeMS = 1_500
	secondB := seedOperations(seedTicket{ID: "APP-eeeeee"})[0]
	secondB.HLC.PhysicalMS = seedStartMS + 2_000
	secondB.WallTimeMS = 3_500

	writeBundleAt(t, store, "/scratch/first.npb", "APP", common1, common2, firstOnly)
	writeBundleAt(t, store, "/scratch/second.npb", "APP", common1, common2, secondA, secondB)

	shared := core.SharedOptions{
		Mode:              core.ModeNitpicking,
		CWD:               "/scratch",
		WorkspaceSet:      true,
		ExplicitWorkspace: "",
		ExplicitPrefix:    "not-a-valid-prefix",
		Author:            "invalid\nauthor",
	}

	// When
	result, err := svc.BundleCompare(t.Context(), shared, "first.npb", "second.npb", true)
	// Then
	if err != nil {
		t.Fatalf("BundleCompare: %v", err)
	}
	want := core.BundleCompareResult{
		FirstLabel:  "/scratch/first.npb",
		FirstIsWS:   false,
		SecondLabel: "/scratch/second.npb",
		Result: core.CompareResult{
			Prefix:          "APP",
			CommonCount:     2,
			CommonLatestMS:  new(int64(1_200)),
			FirstOnlyCount:  1,
			FirstLatestMS:   new(int64(2_100)),
			SecondOnlyCount: 2,
			SecondLatestMS:  new(int64(3_500)),
		},
	}
	requireSame(t, "BundleCompareResult", want, result)
}

func TestService_BundleCompare_WorkspaceVsBundle_Refusals_LeaveWorkspaceUnchanged(t *testing.T) {
	t.Parallel()

	const ticket = "APP-aaaaaa"

	cases := []struct {
		name     string
		path     func(t *testing.T, store *memory.Store) string
		wantCat  core.Category
		wantCtx  *core.ErrorContext
		checkCtx bool
	}{
		{
			name:    "empty input path",
			path:    func(*testing.T, *memory.Store) string { return "" },
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "missing file",
			path:    func(*testing.T, *memory.Store) string { return "/repo/missing.npb" },
			wantCat: core.CategoryNotFound,
		},
		{
			name: "differing prefixes",
			path: func(t *testing.T, store *memory.Store) string {
				return writeBundleAt(t, store, "/repo/other.npb", "OTHER", seedOperations(seedTicket{ID: "OTHER-aaaaaa"})...)
			},
			wantCat:  core.CategoryPrefixMismatch,
			wantCtx:  &core.ErrorContext{ExpectedPrefix: "APP", ActualPrefix: "OTHER"},
			checkCtx: true,
		},
		{
			name: "conflicting duplicate op_id across workspace and bundle",
			path: func(t *testing.T, store *memory.Store) string {
				ops := seedOperations(seedTicket{ID: ticket})
				ops[0].Payload.Title = "Conflicting title"
				return writeBundleAt(t, store, "/repo/conflict-op.npb", "APP", ops...)
			},
			wantCat:  core.CategoryValidationError,
			wantCtx:  &core.ErrorContext{OpID: opID("create", ticket)},
			checkCtx: true,
		},
		{
			name: "ticket ID collision across workspace and bundle",
			path: func(t *testing.T, store *memory.Store) string {
				ops := seedOperations(seedTicket{ID: ticket})
				ops[0].OpID = "remote-create-collision"
				return writeBundleAt(t, store, "/repo/collision.npb", "APP", ops...)
			},
			wantCat:  core.CategoryValidationError,
			wantCtx:  &core.ErrorContext{TicketIDs: []string{ticket}},
			checkCtx: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, ClaimToken: "token-a"})
			path := tc.path(t, store)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.BundleCompare(t.Context(), human(), path, "", false)

			// Then
			requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
			if tc.checkCtx {
				requireSame(t, "error context", tc.wantCtx, asRefusal(t, err).Context)
			}
		})
	}
}

func TestService_BundleCompare_BundleVsBundle_Refusals(t *testing.T) {
	t.Parallel()

	const ticket = "APP-aaaaaa"

	cases := []struct {
		name     string
		setup    func(t *testing.T, store *memory.Store) (inPath, toPath string)
		wantCat  core.Category
		wantCtx  *core.ErrorContext
		checkCtx bool
	}{
		{
			name: "empty input path",
			setup: func(t *testing.T, store *memory.Store) (string, string) {
				b := writeBundleAt(t, store, "/scratch/second.npb", "APP", seedOperations(seedTicket{ID: ticket})...)
				return "", b
			},
			wantCat: core.CategoryValidationError,
		},
		{
			name: "empty to-bundle path",
			setup: func(t *testing.T, store *memory.Store) (string, string) {
				a := writeBundleAt(t, store, "/scratch/first.npb", "APP", seedOperations(seedTicket{ID: ticket})...)
				return a, ""
			},
			wantCat: core.CategoryValidationError,
		},
		{
			name: "missing input file",
			setup: func(t *testing.T, store *memory.Store) (string, string) {
				b := writeBundleAt(t, store, "/scratch/second.npb", "APP", seedOperations(seedTicket{ID: ticket})...)
				return "/scratch/missing.npb", b
			},
			wantCat: core.CategoryNotFound,
		},
		{
			name: "missing to-bundle file",
			setup: func(t *testing.T, store *memory.Store) (string, string) {
				a := writeBundleAt(t, store, "/scratch/first.npb", "APP", seedOperations(seedTicket{ID: ticket})...)
				return a, "/scratch/missing.npb"
			},
			wantCat: core.CategoryNotFound,
		},
		{
			name: "differing prefixes",
			setup: func(t *testing.T, store *memory.Store) (string, string) {
				a := writeBundleAt(t, store, "/scratch/first.npb", "APP", seedOperations(seedTicket{ID: ticket})...)
				b := writeBundleAt(t, store, "/scratch/second.npb", "OTHER", seedOperations(seedTicket{ID: "OTHER-aaaaaa"})...)
				return a, b
			},
			wantCat:  core.CategoryPrefixMismatch,
			wantCtx:  &core.ErrorContext{ExpectedPrefix: "APP", ActualPrefix: "OTHER"},
			checkCtx: true,
		},
		{
			name: "conflicting duplicate op_id across bundles",
			setup: func(t *testing.T, store *memory.Store) (string, string) {
				ops1 := seedOperations(seedTicket{ID: ticket})
				ops2 := seedOperations(seedTicket{ID: ticket})
				ops2[0].Payload.Title = "Different title"
				a := writeBundleAt(t, store, "/scratch/first.npb", "APP", ops1...)
				b := writeBundleAt(t, store, "/scratch/second.npb", "APP", ops2...)
				return a, b
			},
			wantCat:  core.CategoryValidationError,
			wantCtx:  &core.ErrorContext{OpID: opID("create", ticket)},
			checkCtx: true,
		},
		{
			name: "ticket ID collision across bundles",
			setup: func(t *testing.T, store *memory.Store) (string, string) {
				ops1 := seedOperations(seedTicket{ID: ticket})
				ops2 := seedOperations(seedTicket{ID: ticket})
				ops2[0].OpID = "second-create-collision"
				a := writeBundleAt(t, store, "/scratch/first.npb", "APP", ops1...)
				b := writeBundleAt(t, store, "/scratch/second.npb", "APP", ops2...)
				return a, b
			},
			wantCat:  core.CategoryValidationError,
			wantCtx:  &core.ErrorContext{TicketIDs: []string{ticket}},
			checkCtx: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			store := memory.NewStore()
			store.SeedDir("/scratch")
			svc := newTestService(store)
			inPath, toPath := tc.setup(t, store)
			shared := core.SharedOptions{Mode: core.ModeNitpicking, CWD: "/scratch"}

			// When
			_, err := svc.BundleCompare(t.Context(), shared, inPath, toPath, true)

			// Then
			refusal := asRefusal(t, err)
			if refusal.Category != tc.wantCat {
				t.Fatalf("expected category %s, got %v", tc.wantCat, refusal)
			}
			if tc.checkCtx {
				requireSame(t, "error context", tc.wantCtx, refusal.Context)
			}
		})
	}
}

func TestService_BundleCompare_ModeNit_IsRefused(t *testing.T) {
	t.Parallel()

	t.Run("workspace vs bundle", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
		path := writeBundleAt(t, store, "/repo/incoming.npb", "APP", seedOperations(seedTicket{ID: "APP-bbbbbb"})...)
		before := takeSnapshot(t, store)
		shared := human()
		shared.Mode = core.ModeNit

		// When
		_, err := svc.BundleCompare(t.Context(), shared, path, "", false)

		// Then
		requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
	})

	t.Run("bundle vs bundle", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/scratch")
		svc := newTestService(store)
		a := writeBundleAt(t, store, "/scratch/first.npb", "APP", seedOperations(seedTicket{ID: "APP-aaaaaa"})...)
		b := writeBundleAt(t, store, "/scratch/second.npb", "APP", seedOperations(seedTicket{ID: "APP-bbbbbb"})...)
		shared := core.SharedOptions{Mode: core.ModeNit, CWD: "/scratch"}

		// When
		_, err := svc.BundleCompare(t.Context(), shared, a, b, true)

		// Then
		if refusal := asRefusal(t, err); refusal.Category != core.CategoryValidationError {
			t.Fatalf("expected validation_error, got %v", refusal)
		}
	})
}

type integrityStubStore struct {
	*memory.Store
	inspectIntegrity func(context.Context, string) (core.IntegrityReport, error)
}

func (s *integrityStubStore) InspectIntegrity(ctx context.Context, wsPath string) (core.IntegrityReport, error) {
	if s.inspectIntegrity != nil {
		return s.inspectIntegrity(ctx, wsPath)
	}
	return s.Store.InspectIntegrity(ctx, wsPath)
}

func TestService_WorkspaceDoctor_IntegrityFindings_ModeSpecificRemediation(t *testing.T) {
	t.Parallel()

	nitForbidden := []string{
		"nitpicking",
		"bundle",
		"restore",
		"re-initialize",
		"initialize",
		"workspace init",
		"workspace reset",
	}

	paths := []struct {
		name           string
		setup          func(t *testing.T) *core.Service
		wantHumanTerms []string
	}{
		{
			name: "discover unreadable error",
			setup: func(t *testing.T) *core.Service {
				t.Helper()
				_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
				store.MarkCorrupt(workspacePath, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "corrupt replica"})
				return newTestService(store)
			},
			wantHumanTerms: []string{"bundle"},
		},
		{
			name: "inspect open error",
			setup: func(t *testing.T) *core.Service {
				t.Helper()
				_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
				stub := &integrityStubStore{
					Store: store,
					inspectIntegrity: func(context.Context, string) (core.IntegrityReport, error) {
						return core.IntegrityReport{
							OpenError: &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "open failed"},
						}, nil
					},
				}
				return core.NewService(stub, store, fixedClock{}, cryptoRNG{})
			},
			wantHumanTerms: []string{"bundle", "re-initialize"},
		},
		{
			name: "inspect table failures",
			setup: func(t *testing.T) *core.Service {
				t.Helper()
				_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
				stub := &integrityStubStore{
					Store: store,
					inspectIntegrity: func(context.Context, string) (core.IntegrityReport, error) {
						return core.IntegrityReport{
							TableFailures: []core.IntegrityTableFailure{{
								TableName:      "operations",
								FailingRows:    1,
								FailingBuckets: 1,
							}},
						}, nil
					},
				}
				return core.NewService(stub, store, fixedClock{}, cryptoRNG{})
			},
			wantHumanTerms: []string{"bundle"},
		},
	}

	for _, p := range paths {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()

			for _, mode := range []core.ClientMode{core.ModeNit, core.ModeUnspecified} {
				modeName := "nit"
				if mode == core.ModeUnspecified {
					modeName = "unspecified"
				}
				t.Run(modeName, func(t *testing.T) {
					t.Parallel()

					// Given
					svc := p.setup(t)
					shared := core.SharedOptions{Mode: mode, CWD: projectDir}

					// When
					rep, err := svc.WorkspaceDoctor(t.Context(), shared)
					// Then
					if err != nil {
						t.Fatalf("WorkspaceDoctor: %v", err)
					}
					if rep.Healthy {
						t.Fatalf("expected unhealthy report, got %+v", rep)
					}
					if len(rep.Findings) != 1 {
						t.Fatalf("expected 1 finding, got %+v", rep.Findings)
					}
					f := rep.Findings[0]
					if f.CheckID != "workspace_integrity" || f.Severity != "error" || f.Fixable {
						t.Fatalf("unexpected finding metadata: %+v", f)
					}
					lower := strings.ToLower(f.Remediation)
					for _, tok := range nitForbidden {
						if strings.Contains(lower, tok) {
							t.Fatalf("mode %v remediation leaked %q: %q", mode, tok, f.Remediation)
						}
					}
					if !strings.Contains(lower, "human operator") {
						t.Fatalf("expected mode %v remediation to escalate to human operator, got %q", mode, f.Remediation)
					}
				})
			}

			t.Run("nitpicking", func(t *testing.T) {
				t.Parallel()

				// Given
				svc := p.setup(t)

				// When
				rep, err := svc.WorkspaceDoctor(t.Context(), human())
				// Then
				if err != nil {
					t.Fatalf("WorkspaceDoctor: %v", err)
				}
				if rep.Healthy {
					t.Fatalf("expected unhealthy report, got %+v", rep)
				}
				if len(rep.Findings) != 1 {
					t.Fatalf("expected 1 finding, got %+v", rep.Findings)
				}
				f := rep.Findings[0]
				if f.CheckID != "workspace_integrity" || f.Severity != "error" || f.Fixable {
					t.Fatalf("unexpected finding metadata: %+v", f)
				}
				lower := strings.ToLower(f.Remediation)
				for _, want := range p.wantHumanTerms {
					if !strings.Contains(lower, want) {
						t.Fatalf("expected ModeNitpicking remediation to contain %q, got %q", want, f.Remediation)
					}
				}
			})
		})
	}
}
