package core_test

import (
	"encoding/hex"
	"slices"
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
