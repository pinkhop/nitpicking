package core_test

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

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

func TestService_BundleAheadOfLocalClock_HintNamesToleranceFlag(t *testing.T) {
	t.Parallel()

	for _, reader := range bundleReaders {
		t.Run(reader.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			future := seedOperations(seedTicket{ID: "APP-bbbbbb"})
			future[0].HLC.PhysicalMS = nowMS + 2*60*60*1000
			path := writeBundle(t, store, future...)

			// When
			err := reader.run(t, svc, human(), path, 60)

			// Then
			refusal := asRefusal(t, err)
			if refusal.Reason != "clock_skew_exceeded" {
				t.Fatalf("expected reason clock_skew_exceeded, got %q", refusal.Reason)
			}
			if !strings.Contains(refusal.Hint, "--tolerance-seconds") {
				t.Errorf("hint: got %q, want it to name --tolerance-seconds", refusal.Hint)
			}
		})
	}
}

func TestService_BundleAheadByDifferentAmounts_ReportsTheFurthestOperation(t *testing.T) {
	t.Parallel()

	for _, reader := range bundleReaders {
		t.Run(reader.name, func(t *testing.T) {
			t.Parallel()

			// Given: the furthest operation is not a whole number of seconds ahead.
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
			incoming := seedOperations(seedTicket{ID: "APP-bbbbbb"}, seedTicket{ID: "APP-cccccc"}, seedTicket{ID: "APP-dddddd"})
			incoming[0].HLC.PhysicalMS = nowMS + 120_000
			incoming[1].HLC.PhysicalMS = nowMS + 600_000
			incoming[2].HLC.PhysicalMS = nowMS + 7_200_001
			path := writeBundle(t, store, incoming...)
			before := takeSnapshot(t, store)

			// When
			err := reader.run(t, svc, human(), path, 60)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			requireClockSkew(t, err, incoming[2].OpID, 7201, 60)
			if err := reader.run(t, svc, human(), path, 7200); err == nil {
				t.Error("expected a tolerance one second below the reported number to be refused")
			}
			if err := reader.run(t, svc, human(), path, 7201); err != nil {
				t.Errorf("expected the reported number to be accepted as the tolerance, got %v", err)
			}
		})
	}
}

func TestService_BundleMerge_FurthestOperationAlreadyPresent_IsReported(t *testing.T) {
	t.Parallel()

	for _, dryRun := range []bool{false, true} {
		name := "committed"
		if dryRun {
			name = "dry run"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: the bundle's new operation is also past the tolerance, but
			// less far ahead than the one the workspace already holds.
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
			incoming := seedOperations(seedTicket{ID: "APP-bbbbbb"}, seedTicket{ID: "APP-cccccc"})
			incoming[0].HLC.PhysicalMS = nowMS + 120_000
			incoming[1].HLC.PhysicalMS = nowMS + 7_200_000
			appendToWorkspace(t, store, incoming[1])
			path := writeBundle(t, store, incoming...)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.BundleMerge(t.Context(), human(), path, dryRun, 60)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			requireClockSkew(t, err, incoming[1].OpID, 7200, 60)
			if _, err := svc.BundleMerge(t.Context(), human(), path, dryRun, 7200); err != nil {
				t.Errorf("expected the reported number to be accepted as the tolerance, got %v", err)
			}
		})
	}
}

// requireClockSkew fails the test unless the refusal is for clock skew and names
// the given operation, its distance ahead, and the tolerance.
func requireClockSkew(t *testing.T, err error, wantOpID string, wantAhead, wantTolerance int64) {
	t.Helper()
	refusal := asRefusal(t, err)
	if refusal.Reason != "clock_skew_exceeded" {
		t.Fatalf("expected reason clock_skew_exceeded, got %q", refusal.Reason)
	}
	want := &core.ErrorContext{OpID: wantOpID, AheadSeconds: &wantAhead, ToleranceSeconds: &wantTolerance}
	requireSame(t, "clock skew named by the refusal", want, refusal.Context)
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
			discoverErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: "/empty"}, func(core.ReadSession) error { return nil })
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
	if _, err := store.InitWorkspace(t.Context(), "/outer", "OTHER", "rep-outer", make([]byte, 32)); err != nil {
		t.Fatalf("precondition failed: init outer: %v", err)
	}
	if _, err := store.InitWorkspace(t.Context(), "/outer/inner", "APP", "rep-inner", make([]byte, 32)); err != nil {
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

func (s *integrityStubStore) InspectWorkspace(ctx context.Context, opts core.DiscoveryOptions, fn func(core.IntegrityReport, core.ReadSession) error) error {
	if s.inspectIntegrity != nil {
		rep, err := s.inspectIntegrity(ctx, workspacePath)
		if err != nil {
			return err
		}
		if rep.WorkspacePath == "" {
			rep.WorkspacePath = workspacePath
		}
		return fn(rep, nil)
	}
	return s.Store.InspectWorkspace(ctx, opts, fn)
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
			wantHumanTerms: []string{"bundle create", "move /", "workspace init", "bundle restore", "--workspace /", "will be lost"},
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
				return core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})
			},
			wantHumanTerms: []string{"bundle create", "move /", "workspace init", "bundle restore", "--workspace /", "will be lost"},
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
				return core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})
			},
			wantHumanTerms: []string{"bundle create", "move /", "workspace init", "bundle restore", "--workspace /", "will be lost"},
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

func TestService_WorkspaceReset_DamagedWorkspace_HintNamesRecoverySteps(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	store.MarkCorrupt(workspacePath, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "corrupt replica"})

	// When
	_, err := svc.WorkspaceReset(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir})

	// Then
	coreErr, ok := errors.AsType[*core.Error](err)
	if !ok || coreErr.Reason != "workspace_corrupt" {
		t.Fatalf("expected workspace_corrupt, got %v", err)
	}
	wantHint := "nitpicking bundle restore <bundle> --workspace " + projectDir
	if !strings.Contains(coreErr.Hint, wantHint) {
		t.Errorf("hint: got %q, want it to contain %q", coreErr.Hint, wantHint)
	}
}

func TestService_WorkspaceDoctor_PathWithShellCharacters_IsQuotedInAdvice(t *testing.T) {
	t.Parallel()

	// Given
	_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	stub := &integrityStubStore{
		Store: store,
		inspectIntegrity: func(context.Context, string) (core.IntegrityReport, error) {
			return core.IntegrityReport{WorkspacePath: "/it's $HOME/.np", MetadataFailed: true}, nil
		},
	}
	svc := core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), human())
	// Then
	if err != nil || len(report.Findings) != 1 {
		t.Fatalf("expected one finding, got %+v err=%v", report, err)
	}
	for _, want := range []string{`Move '/it'\''s $HOME/.np' out`, `--workspace '/it'\''s $HOME' `} {
		if !strings.Contains(report.Findings[0].Remediation, want) {
			t.Errorf("remediation %q does not contain %q", report.Findings[0].Remediation, want)
		}
	}
}

func TestService_WorkspaceDoctor_MaterializedDrift_OneFindingPerTable(t *testing.T) {
	t.Parallel()

	for _, mode := range []core.ClientMode{core.ModeNit, core.ModeNitpicking} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			t.Parallel()

			// Given: two verified tables that disagree with the operations, beside a table that fails verification.
			_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			stub := &integrityStubStore{
				Store: store,
				inspectIntegrity: func(context.Context, string) (core.IntegrityReport, error) {
					return core.IntegrityReport{
						TableFailures: []core.IntegrityTableFailure{{TableName: "local_claims", FailingRows: 1, FailingBuckets: 1}},
						MaterializedDrift: []core.MaterializedTableDrift{
							{TableName: "ticket_labels", MissingRows: 2, TicketIDs: []string{"APP-aaaaaa"}},
							{TableName: "tickets", ExtraRows: 1, ChangedRows: 6, TicketIDs: []string{
								"APP-aaaaaa", "APP-aaaaab", "APP-aaaaac", "APP-aaaaad", "APP-aaaaae", "APP-aaaaaf", "APP-aaaaag",
							}},
						},
					}, nil
				},
			}
			svc := core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})

			// When
			rep, err := svc.WorkspaceDoctor(t.Context(), core.SharedOptions{Mode: mode, CWD: projectDir})
			// Then
			if err != nil {
				t.Fatalf("WorkspaceDoctor: %v", err)
			}
			if rep.Healthy {
				t.Errorf("expected an unhealthy report")
			}
			var messages []string
			for _, f := range rep.Findings {
				messages = append(messages, f.Message)
				if f.CheckID != "workspace_integrity" || f.Category != "integrity" || f.Severity != "error" || f.Fixable || len(f.TicketIDs) != 0 {
					t.Errorf("unexpected finding metadata: %+v", f)
				}
				if f.WhyItMatters == "" || f.Remediation == "" {
					t.Errorf("expected an impact and a remediation: %+v", f)
				}
				if text := f.Message + f.WhyItMatters + f.Remediation; mode == core.ModeNit && strings.Contains(strings.ToLower(text), "nitpicking") {
					t.Errorf("nit finding names nitpicking: %+v", f)
				}
			}
			want := []string{
				"table local_claims failed integrity verification (1 failing row(s), 1 failing bucket(s))",
				"table ticket_labels disagrees with the operations log (2 missing row(s), 0 extra row(s), 0 changed row(s)) for APP-aaaaaa",
				"table tickets disagrees with the operations log (0 missing row(s), 1 extra row(s), 6 changed row(s)) for APP-aaaaaa, APP-aaaaab, APP-aaaaac, APP-aaaaad, APP-aaaaae, and 2 more ticket(s)",
			}
			if diff := cmp.Diff(want, messages); diff != "" {
				t.Errorf("messages (-want +got):\n%s", diff)
			}
		})
	}
}

func TestService_WorkspaceDoctor_TallyDrift_OneFindingWithStoredAndActualCounts(t *testing.T) {
	t.Parallel()

	for _, mode := range []core.ClientMode{core.ModeNit, core.ModeNitpicking} {
		t.Run(fmt.Sprintf("mode %d", mode), func(t *testing.T) {
			t.Parallel()

			// Given: tallies that differ for three states and name two unknown ones, beside a table that fails verification.
			_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			stub := &integrityStubStore{
				Store: store,
				inspectIntegrity: func(context.Context, string) (core.IntegrityReport, error) {
					return core.IntegrityReport{
						TableFailures: []core.IntegrityTableFailure{{TableName: "local_claims", FailingRows: 1, FailingBuckets: 1}},
						TallyDrift: []core.StateTallyDrift{
							{State: "open", Stored: &core.StateTally{Tickets: 99, Comments: 4}, Actual: &core.StateTally{Tickets: 1, Comments: 4}},
							{State: "deferred", Stored: &core.StateTally{Tickets: 2, Comments: 3}, Actual: &core.StateTally{Tickets: 2, Comments: 5}},
							{State: "closed", Actual: &core.StateTally{}},
							{State: "bogus", Stored: &core.StateTally{Tickets: 6, Comments: 7}},
							{State: "\x1b[2J", Stored: &core.StateTally{}},
						},
					}, nil
				},
			}
			svc := core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})

			// When
			rep, err := svc.WorkspaceDoctor(t.Context(), core.SharedOptions{Mode: mode, CWD: projectDir})
			// Then
			if err != nil {
				t.Fatalf("WorkspaceDoctor: %v", err)
			}
			if rep.Healthy {
				t.Errorf("expected an unhealthy report")
			}
			var messages []string
			for _, f := range rep.Findings {
				messages = append(messages, f.Message)
				if f.CheckID != "workspace_integrity" || f.Category != "integrity" || f.Severity != "error" || f.Fixable || f.TicketIDs == nil || len(f.TicketIDs) != 0 {
					t.Errorf("unexpected finding metadata: %+v", f)
				}
				if f.WhyItMatters == "" || f.Remediation == "" {
					t.Errorf("expected an impact and a remediation: %+v", f)
				}
				if text := f.Message + f.WhyItMatters + f.Remediation; mode == core.ModeNit && strings.Contains(strings.ToLower(text), "nitpicking") {
					t.Errorf("nit finding names nitpicking: %+v", f)
				}
			}
			want := []string{
				"table local_claims failed integrity verification (1 failing row(s), 1 failing bucket(s))",
				"table workspace_tallies disagrees with the tickets and ticket_comments tables: " +
					"open (stored: 99 ticket(s), 4 comment(s); actual: 1 ticket(s), 4 comment(s)), " +
					"deferred (stored: 2 ticket(s), 3 comment(s); actual: 2 ticket(s), 5 comment(s)), " +
					"closed (stored: no row; actual: 0 ticket(s), 0 comment(s)), " +
					"2 row(s) for unknown states",
			}
			if diff := cmp.Diff(want, messages); diff != "" {
				t.Errorf("messages (-want +got):\n%s", diff)
			}
		})
	}
}

type noAllOpsReadSession struct {
	core.ReadSession
	onAllOps          func()
	onLoadActiveGraph func()
	onQueryTickets    func(core.TicketQuery)
}

func (s *noAllOpsReadSession) LoadActiveGraph() (core.ActiveGraph, error) {
	if s.onLoadActiveGraph != nil {
		s.onLoadActiveGraph()
	}
	return s.ReadSession.LoadActiveGraph()
}

func (s *noAllOpsReadSession) AllOperations() ([]crdt.Operation, error) {
	if s.onAllOps != nil {
		s.onAllOps()
	}
	return s.ReadSession.AllOperations()
}

func (s *noAllOpsReadSession) QueryTickets(q core.TicketQuery) ([]core.StoredTicket, error) {
	if s.onQueryTickets != nil {
		s.onQueryTickets(q)
	}
	return s.ReadSession.QueryTickets(q)
}

type noAllOpsWriteSession struct {
	core.WriteSession
	onAllOps func()
}

func (s *noAllOpsWriteSession) AllOperations() ([]crdt.Operation, error) {
	if s.onAllOps != nil {
		s.onAllOps()
	}
	return s.WriteSession.AllOperations()
}

type spySplitStore struct {
	*memory.Store
	allOpsCalls      int
	activeGraphCalls int
	openReadCalls    int
	writeCalls       int
	queryTicketsReqs []core.TicketQuery
	repairDry        []bool
	allOpsErr        error
	listClaimsErr    error
}

func (s *spySplitStore) OpenRead(ctx context.Context, opts core.DiscoveryOptions, fn func(core.ReadSession) error) error {
	s.openReadCalls++
	return s.Store.OpenRead(ctx, opts, func(r core.ReadSession) error {
		return fn(&noAllOpsReadSession{
			ReadSession:       r,
			onAllOps:          func() { s.allOpsCalls++ },
			onLoadActiveGraph: func() { s.activeGraphCalls++ },
			onQueryTickets: func(q core.TicketQuery) {
				s.queryTicketsReqs = append(s.queryTicketsReqs, q)
			},
		})
	})
}

func (s *spySplitStore) OpenWrite(ctx context.Context, opts core.DiscoveryOptions, fn func(core.WriteSession) error) error {
	s.writeCalls++
	return s.Store.OpenWrite(ctx, opts, func(w core.WriteSession) error {
		return fn(&noAllOpsWriteSession{WriteSession: w, onAllOps: func() { s.allOpsCalls++ }})
	})
}

func (s *spySplitStore) RepairSearchIndex(ctx context.Context, opts core.DiscoveryOptions, dryRun bool) (core.WorkspaceInfo, error) {
	s.repairDry = append(s.repairDry, dryRun)
	return s.Store.RepairSearchIndex(ctx, opts, dryRun)
}

func (s *spySplitStore) InspectWorkspace(ctx context.Context, opts core.DiscoveryOptions, fn func(core.IntegrityReport, core.ReadSession) error) error {
	return s.Store.InspectWorkspace(ctx, opts, func(rep core.IntegrityReport, r core.ReadSession) error {
		if (s.allOpsErr != nil || s.listClaimsErr != nil) && r != nil {
			return fn(rep, &errDoctorReadSession{ReadSession: r, allOpsErr: s.allOpsErr, listClaimsErr: s.listClaimsErr})
		}
		return fn(rep, r)
	})
}

type errDoctorReadSession struct {
	core.ReadSession
	allOpsErr     error
	listClaimsErr error
}

func (s *errDoctorReadSession) AllOperations() ([]crdt.Operation, error) {
	if s.allOpsErr != nil {
		return nil, s.allOpsErr
	}
	return s.ReadSession.AllOperations()
}

func (s *errDoctorReadSession) ListClaims() ([]core.ClaimRecord, error) {
	if s.listClaimsErr != nil {
		return nil, s.listClaimsErr
	}
	return s.ReadSession.ListClaims()
}

func TestService_WorkspaceUpgrade_LifecycleAndDoctorIsolation(t *testing.T) {
	t.Parallel()

	// Given: a Schema v1 workspace with 2 active claims and no --author supplied.
	_, store := newSeededWorkspace(t,
		seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"},
		seedTicket{ID: "APP-bbbbbb", ClaimToken: "tok-b"},
	)
	store.SetSchemaVersion(workspacePath, 1)
	svc := newTestService(store)

	noAuthorHuman := core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir}
	noAuthorNit := core.SharedOptions{Mode: core.ModeNit, CWD: projectDir}

	// When: inspect doctor in both modes, plan upgrade, execute upgrade, then re-plan & re-upgrade.
	nitDoc, nitDocErr := svc.WorkspaceDoctor(t.Context(), noAuthorNit)
	humanDoc, humanDocErr := svc.WorkspaceDoctor(t.Context(), noAuthorHuman)
	nitPlanErr := func() error { _, err := svc.PlanWorkspaceUpgrade(t.Context(), noAuthorNit); return err }()
	plan1, plan1Err := svc.PlanWorkspaceUpgrade(t.Context(), noAuthorHuman)
	upg1, upg1Err := svc.WorkspaceUpgrade(t.Context(), noAuthorHuman)
	plan2, plan2Err := svc.PlanWorkspaceUpgrade(t.Context(), noAuthorHuman)
	upg2, upg2Err := svc.WorkspaceUpgrade(t.Context(), noAuthorHuman)

	// Then: doctor emits mode-appropriate upgrade remediation (NP-NIT-011 in nit); upgrade succeeds without --author and is idempotent.
	if nitDocErr != nil || nitDoc.Healthy || len(nitDoc.Findings) != 1 || nitDoc.Findings[0].CheckID != "workspace_integrity" || nitDoc.Findings[0].Fixable {
		t.Fatalf("unexpected nit v1 doctor: rep=%+v err=%v", nitDoc, nitDocErr)
	}
	nitRem := strings.ToLower(nitDoc.Findings[0].Remediation)
	if strings.Contains(nitRem, "nitpicking") || strings.Contains(nitRem, "workspace upgrade") {
		t.Fatalf("nit v1 doctor remediation leaked forbidden terms: %q", nitDoc.Findings[0].Remediation)
	}
	if humanDocErr != nil || humanDoc.Healthy || len(humanDoc.Findings) != 1 || !strings.Contains(humanDoc.Findings[0].Remediation, "nitpicking workspace upgrade") {
		t.Fatalf("unexpected nitpicking v1 doctor: rep=%+v err=%v", humanDoc, humanDocErr)
	}
	if refusal := asRefusal(t, nitPlanErr); refusal.Category != core.CategoryValidationError {
		t.Fatalf("expected nit PlanWorkspaceUpgrade refused with validation_error, got %v", nitPlanErr)
	}
	if plan1Err != nil || plan1.AlreadyCurrent || plan1.FromVersion != 1 || plan1.ActiveClaims != 2 {
		t.Fatalf("unexpected plan1=%+v err=%v", plan1, plan1Err)
	}
	if upg1Err != nil || upg1.AlreadyCurrent || upg1.BrokenClaims != 2 || upg1.Info.ReplicaID == "replica-before" {
		t.Fatalf("unexpected upg1=%+v err=%v", upg1, upg1Err)
	}
	if plan2Err != nil || !plan2.AlreadyCurrent {
		t.Fatalf("expected idempotent plan2 AlreadyCurrent=true, got %+v err=%v", plan2, plan2Err)
	}
	if upg2Err != nil || !upg2.AlreadyCurrent || upg2.Info.ReplicaID != upg1.Info.ReplicaID {
		t.Fatalf("expected idempotent upg2 without replica rotation, got %+v err=%v", upg2, upg2Err)
	}
}

func TestService_WorkspaceUpgrade_ModeOtherThanNitpicking_IsRefused(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		mode core.ClientMode
	}{
		{"unspecified", core.ModeUnspecified},
		{"nit", core.ModeNit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"})
			before := takeSnapshot(t, store)
			store.SetSchemaVersion(workspacePath, 1)
			shared := core.SharedOptions{Mode: tc.mode, CWD: projectDir}

			// When
			_, planErr := svc.PlanWorkspaceUpgrade(t.Context(), shared)
			_, upgradeErr := svc.WorkspaceUpgrade(t.Context(), shared)

			// Then: with the version restored, a snapshot shows whether the upgrade ran.
			store.SetSchemaVersion(workspacePath, 2)
			after := takeSnapshot(t, store)
			for _, err := range []error{planErr, upgradeErr} {
				requireRefused(t, err, core.CategoryValidationError, before, after)
				if refusal := asRefusal(t, err); refusal.Reason != "unsupported_command" {
					t.Fatalf("expected reason unsupported_command, got %v", refusal)
				}
			}
		})
	}
}

func TestService_WorkspaceUpgrade_ClockBounds(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		nowMS       int64
		wantRefusal bool
	}{
		{"one millisecond before the epoch", -1, true},
		{"the epoch", 0, false},
		{"the last supported millisecond", core.MaxSupportedTimestampMS, false},
		{"one millisecond past the ceiling", core.MaxSupportedTimestampMS + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"})
			before := takeSnapshot(t, store)
			store.SetSchemaVersion(workspacePath, 1)
			svc := core.NewService(store, store, store, store, store, fixedClock{t: time.UnixMilli(tc.nowMS)}, cryptoRNG{})

			// When
			_, err := svc.WorkspaceUpgrade(t.Context(), human())

			// Then: with the version restored, a snapshot shows whether the upgrade ran.
			store.SetSchemaVersion(workspacePath, 2)
			after := takeSnapshot(t, store)
			if tc.wantRefusal {
				requireRefused(t, err, core.CategoryStorageError, before, after)
				if refusal := asRefusal(t, err); refusal.Reason != "io_error" {
					t.Fatalf("expected reason io_error, got %v", refusal)
				}
				return
			}
			if err != nil {
				t.Fatalf("WorkspaceUpgrade: %v", err)
			}
			want := max(before.Info.HLC.PhysicalMS, uint64(tc.nowMS))
			if got := after.Info.HLC.PhysicalMS; got != want {
				t.Fatalf("expected HLC physical_ms %d, got %d", want, got)
			}
		})
	}
}

func TestService_WorkspaceDoctor_PostOpenStorageErrorBecomesIntegrityFinding(t *testing.T) {
	t.Parallel()

	// Given: a workspace whose ReadSession.AllOperations fails with a non-lock_timeout StorageError.
	_, mem := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	corruptSpy := &spySplitStore{
		Store:     mem,
		allOpsErr: &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "corrupt op blob"},
	}
	corruptSvc := core.NewService(corruptSpy, corruptSpy, corruptSpy, corruptSpy, mem, fixedClock{}, cryptoRNG{})

	busySpy := &spySplitStore{
		Store:     mem,
		allOpsErr: &core.StorageError{Kind: core.StorageLockTimeout, Message: "db locked"},
	}
	busySvc := core.NewService(busySpy, busySpy, busySpy, busySpy, mem, fixedClock{}, cryptoRNG{})

	claimsErrSpy := &spySplitStore{
		Store:         mem,
		listClaimsErr: &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "claims tampered"},
	}
	claimsErrSvc := core.NewService(claimsErrSpy, claimsErrSpy, claimsErrSpy, claimsErrSpy, mem, fixedClock{}, cryptoRNG{})

	// When: WorkspaceDoctor runs against all three.
	rep, repErr := corruptSvc.WorkspaceDoctor(t.Context(), human())
	_, busyErr := busySvc.WorkspaceDoctor(t.Context(), human())
	claimsRep, claimsRepErr := claimsErrSvc.WorkspaceDoctor(t.Context(), human())

	// Then: non-lock_timeout becomes an exit-0 workspace_integrity finding; lock_timeout fails with storage_error.
	if repErr != nil || rep.Healthy || len(rep.Findings) != 1 || rep.Findings[0].CheckID != "workspace_integrity" {
		t.Fatalf("expected workspace_integrity finding for post-open corrupt error, got rep=%+v err=%v", rep, repErr)
	}
	if refusal := asRefusal(t, busyErr); refusal.Category != core.CategoryStorageError || refusal.Reason != "lock_timeout" {
		t.Fatalf("expected lock_timeout storage_error, got %v", busyErr)
	}
	if claimsRepErr != nil || claimsRep.Healthy || len(claimsRep.Findings) != 1 || claimsRep.Findings[0].CheckID != "workspace_integrity" {
		t.Fatalf("expected workspace_integrity finding for post-open ListClaims error, got rep=%+v err=%v", claimsRep, claimsRepErr)
	}
}

func TestService_WorkspaceFix_DryRunUsesReadSessionOnly(t *testing.T) {
	t.Parallel()

	// Given: a workspace with a dangling parent wrapped in spySplitStore.
	_, mem := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", Parent: "APP-zzzzzz"})
	spy := &spySplitStore{Store: mem}
	svc := core.NewService(spy, spy, spy, spy, mem, fixedClock{}, cryptoRNG{})

	// When: WorkspaceFix runs with dryRun=true for dangling_parent and search_index.
	fixRes, fixErr := svc.WorkspaceFix(t.Context(), human(), "dangling_parent", true)
	idxRes, idxErr := svc.WorkspaceFix(t.Context(), human(), "search_index", true)

	// Then: zero write transactions opened; RepairSearchIndex called with dryRun=true.
	if fixErr != nil || !fixRes.DryRun || len(fixRes.ModifiedTickets) != 1 {
		t.Fatalf("unexpected dangling_parent dry-run: res=%+v err=%v", fixRes, fixErr)
	}
	if idxErr != nil || !idxRes.DryRun || !idxRes.IndexRebuilt {
		t.Fatalf("unexpected search_index dry-run: res=%+v err=%v", idxRes, idxErr)
	}
	if spy.writeCalls != 0 {
		t.Fatalf("expected 0 OpenWrite calls on dry-run fixes, got %d", spy.writeCalls)
	}
	if len(spy.repairDry) != 1 || !spy.repairDry[0] {
		t.Fatalf("expected RepairSearchIndex called once with dryRun=true, got %v", spy.repairDry)
	}
}

func TestService_ScopedCommands_NeverCallAllOperations(t *testing.T) {
	t.Parallel()

	// Given: a workspace with parent/child tickets, a comment, and claims wrapped in spySplitStore.
	baseSvc, mem := newSeededWorkspace(t,
		seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"},
		seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", ClaimToken: "tok-b"},
	)
	cmt, err := baseSvc.CommentAdd(t.Context(), human(), "APP-aaaaaa", "scoped comment")
	if err != nil {
		t.Fatalf("given CommentAdd: %v", err)
	}
	spy := &spySplitStore{Store: mem}
	svc := core.NewService(spy, spy, spy, spy, mem, fixedClock{}, cryptoRNG{})

	// When: invoke all 9 migrated scoped commands.
	if _, err := svc.WorkspaceInfo(t.Context(), human()); err != nil {
		t.Fatalf("WorkspaceInfo: %v", err)
	}
	if _, err := svc.ClaimList(t.Context(), core.ClaimListRequest{Shared: human()}); err != nil {
		t.Fatalf("ClaimList: %v", err)
	}
	if _, err := svc.TicketShow(t.Context(), human(), "APP-aaaaaa"); err != nil {
		t.Fatalf("TicketShow: %v", err)
	}
	if _, err := svc.TicketProgress(t.Context(), human(), "APP-aaaaaa"); err != nil {
		t.Fatalf("TicketProgress: %v", err)
	}
	if _, err := svc.TicketHistory(t.Context(), human(), "APP-aaaaaa"); err != nil {
		t.Fatalf("TicketHistory: %v", err)
	}
	if _, err := svc.CommentShow(t.Context(), human(), cmt.CommentID); err != nil {
		t.Fatalf("CommentShow: %v", err)
	}
	for _, exp := range []core.ExpandMode{core.ExpandTarget, core.ExpandSiblings, core.ExpandAll} {
		if _, err := svc.RelTree(t.Context(), human(), "APP-bbbbbb", exp); err != nil {
			t.Fatalf("RelTree(%s): %v", exp, err)
		}
	}
	if _, err := svc.ClaimRelease(t.Context(), human(), "APP-aaaaaa", tokenOf("tok-a")); err != nil {
		t.Fatalf("ClaimRelease: %v", err)
	}
	if _, err := svc.ClaimBreak(t.Context(), human(), "APP-bbbbbb"); err != nil {
		t.Fatalf("ClaimBreak: %v", err)
	}

	// Then: AllOperations was never called by any of the 9 scoped commands.
	if spy.allOpsCalls != 0 {
		t.Fatalf("expected 0 AllOperations() calls across scoped commands, got %d", spy.allOpsCalls)
	}
}

func TestService_QuerySearchTallyLabelsAndGraph_NeverLoadWholeWorkspace(t *testing.T) {
	t.Parallel()

	// Given: a workspace with open, deferred, closed, claimed, labeled, related, and commented tickets.
	baseSvc, mem := newSeededWorkspace(t,
		seedTicket{ID: "APP-aaaaaa", Labels: map[string]string{"env": "prod"}, ClaimToken: "tok-a"},
		seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed, Labels: map[string]string{"env": "prod"}},
		seedTicket{ID: "APP-cccccc", State: crdt.StateOpen, Labels: map[string]string{"env": "dev"}},
		seedTicket{ID: "APP-dddddd", State: crdt.StateDeferred},
	)
	if _, err := baseSvc.CommentAdd(t.Context(), human(), "APP-cccccc", "needle token comment"); err != nil {
		t.Fatalf("given CommentAdd: %v", err)
	}
	if _, err := baseSvc.RelAdd(t.Context(), core.RelMutateRequest{
		Shared: human(), Source: "APP-cccccc", Type: core.RelBlockedBy, Target: "APP-dddddd",
	}); err != nil {
		t.Fatalf("given RelAdd blocked_by: %v", err)
	}
	if _, err := baseSvc.RelAdd(t.Context(), core.RelMutateRequest{
		Shared: human(), Source: "APP-aaaaaa", Type: core.RelRelatedTo, Target: "APP-cccccc",
	}); err != nil {
		t.Fatalf("given RelAdd related_to: %v", err)
	}

	spy := &spySplitStore{Store: mem}
	svc := core.NewService(spy, spy, spy, spy, mem, fixedClock{}, cryptoRNG{})

	// When: invoke all 10 query, search, tally, label, and graph commands.
	if _, err := svc.Ready(t.Context(), core.ReadyRequest{Shared: human()}); err != nil {
		t.Fatalf("Ready: %v", err)
	}
	if _, err := svc.QueryList(t.Context(), core.QueryListRequest{Shared: human()}); err != nil {
		t.Fatalf("QueryList: %v", err)
	}
	if _, err := svc.QueryBlocked(t.Context(), core.QueryBlockedRequest{Shared: human()}); err != nil {
		t.Fatalf("QueryBlocked: %v", err)
	}
	if _, err := svc.QueryClosable(t.Context(), core.QueryClosableRequest{Shared: human()}); err != nil {
		t.Fatalf("QueryClosable: %v", err)
	}
	if _, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{Shared: human(), Query: "needle", IncludeComments: true}); err != nil {
		t.Fatalf("QuerySearch: %v", err)
	}
	if _, err := svc.CommentSearch(t.Context(), core.CommentSearchRequest{Shared: human(), Query: "needle", Ready: true}); err != nil {
		t.Fatalf("CommentSearch: %v", err)
	}
	if _, err := svc.QueryTally(t.Context(), human()); err != nil {
		t.Fatalf("QueryTally: %v", err)
	}
	if _, err := svc.LabelList(t.Context(), core.LabelListRequest{Shared: human()}); err != nil {
		t.Fatalf("LabelList: %v", err)
	}
	if _, err := svc.RelSummary(t.Context(), human(), false); err != nil {
		t.Fatalf("RelSummary: %v", err)
	}
	if _, err := svc.RelGraph(t.Context(), human(), false); err != nil {
		t.Fatalf("RelGraph: %v", err)
	}

	// Then: all 10 commands used OpenRead, and none loaded every operation or every ticket.
	if spy.openReadCalls != 10 {
		t.Fatalf("expected 10 OpenRead calls across the 10 commands, got %d", spy.openReadCalls)
	}
	if spy.allOpsCalls != 0 {
		t.Fatalf("expected 0 AllOperations() calls across all 10 query/search/tally/label/graph commands, got %d", spy.allOpsCalls)
	}
	if spy.activeGraphCalls != 0 {
		t.Errorf("expected 0 LoadActiveGraph() calls across all 10 query/search/tally/label/graph commands, got %d", spy.activeGraphCalls)
	}
}

func TestService_RelSummaryAndGraph_IncludeClosed_NeverCallAllOperations(t *testing.T) {
	t.Parallel()

	// Given
	_, mem := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", State: crdt.StateClosed})
	spy := &spySplitStore{Store: mem}
	svc := core.NewService(spy, spy, spy, spy, mem, fixedClock{}, cryptoRNG{})

	// When
	_, summaryErr := svc.RelSummary(t.Context(), human(), true)
	_, graphErr := svc.RelGraph(t.Context(), human(), true)

	// Then
	if summaryErr != nil || graphErr != nil {
		t.Fatalf("expected success, got RelSummary: %v; RelGraph: %v", summaryErr, graphErr)
	}
	if spy.allOpsCalls != 0 {
		t.Errorf("expected 0 AllOperations() calls, got %d", spy.allOpsCalls)
	}
}

func TestService_RelSummaryAndGraph_QueryTicketsOnlyByUnclosedState(t *testing.T) {
	t.Parallel()

	commands := map[string]func(*core.Service) error{
		"rel summary": func(svc *core.Service) error {
			_, err := svc.RelSummary(t.Context(), human(), false)
			return err
		},
		"rel graph": func(svc *core.Service) error {
			_, err := svc.RelGraph(t.Context(), human(), false)
			return err
		},
	}
	for name, run := range commands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given
			_, mem := newSeededWorkspace(t,
				seedTicket{ID: "APP-aaaaaa"},
				seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed},
			)
			spy := &spySplitStore{Store: mem}

			// When
			err := run(core.NewService(spy, spy, spy, spy, mem, fixedClock{}, cryptoRNG{}))
			// Then
			if err != nil {
				t.Fatalf("expected success, got %v", err)
			}
			want := []core.TicketQuery{{States: []crdt.State{crdt.StateOpen, crdt.StateDeferred}}}
			if diff := cmp.Diff(want, spy.queryTicketsReqs); diff != "" {
				t.Errorf("ticket queries (-want +got):\n%s", diff)
			}
		})
	}
}

func TestService_QueryTally_OpenOnlyInvariantAndZeroOpenClaims(t *testing.T) {
	t.Parallel()

	// Given: a workspace with only closed and deferred tickets (one claimed) and zero open tickets.
	baseSvc, mem := newSeededWorkspace(t,
		seedTicket{ID: "APP-aaaaaa", State: crdt.StateClosed, ClaimToken: "tok-c"},
		seedTicket{ID: "APP-bbbbbb", State: crdt.StateDeferred},
	)
	spy := &spySplitStore{Store: mem}
	svc := core.NewService(spy, spy, spy, spy, mem, fixedClock{}, cryptoRNG{})

	// When: QueryTally runs with zero open tickets.
	tally, err := svc.QueryTally(t.Context(), human())
	// Then: zero QueryTickets calls made, live claim on closed ticket still counted.
	if err != nil {
		t.Fatalf("QueryTally(zero open): %v", err)
	}
	if tally.Total != 2 || tally.Open != 0 || tally.Closed != 1 || tally.Deferred != 1 || tally.Claimed != 1 {
		t.Fatalf("unexpected tally with zero open tickets: %+v", tally)
	}
	if len(spy.queryTicketsReqs) != 0 || spy.allOpsCalls != 0 {
		t.Fatalf("expected 0 QueryTickets and 0 AllOperations when Open==0, got qt=%d allOps=%d", len(spy.queryTicketsReqs), spy.allOpsCalls)
	}

	// Given: now add an open ticket and run QueryTally again.
	if _, err := baseSvc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: human(), Title: "Open item"}); err != nil {
		t.Fatalf("TicketCreate: %v", err)
	}
	spy.queryTicketsReqs = nil
	tally2, err2 := svc.QueryTally(t.Context(), human())
	if err2 != nil {
		t.Fatalf("QueryTally(with open): %v", err2)
	}
	if tally2.Open != 1 || tally2.Ready != 1 || tally2.Claimed != 1 {
		t.Fatalf("unexpected tally with open ticket: %+v", tally2)
	}
	if len(spy.queryTicketsReqs) != 1 || len(spy.queryTicketsReqs[0].States) != 1 || spy.queryTicketsReqs[0].States[0] != crdt.StateOpen {
		t.Fatalf("expected QueryTally to query strictly States=[open], got %+v", spy.queryTicketsReqs)
	}
}

func TestService_QueryTally_ExcludesOrphanedPostMergeClaim(t *testing.T) {
	t.Parallel()

	// Given: a locally claimed open ticket that is deleted via BundleMerge, leaving an orphaned claim record.
	base := []seedTicket{
		{ID: "APP-aaaaaa", ClaimToken: "tok-a"},
		{ID: "APP-bbbbbb"},
	}
	svc, store := newSeededWorkspace(t, base...)
	delOp := remoteOperation("APP-aaaaaa", "op-del-a", 10, crdt.OpTicketDelete, crdt.Payload{
		ObservedLeafOps: []string{opID("create", "APP-aaaaaa")},
	})
	delOp.CausalParent = new(opID("create", "APP-aaaaaa"))
	bundlePath := writeBundle(t, store, append(seedOperations(base...), delOp)...)
	if _, err := svc.BundleMerge(t.Context(), human(), bundlePath, false, 60); err != nil {
		t.Fatalf("BundleMerge: %v", err)
	}

	// When: QueryTally runs.
	tally, err := svc.QueryTally(t.Context(), human())
	// Then: orphaned claim on the deleted ticket is not counted in Claimed.
	if err != nil {
		t.Fatalf("QueryTally: %v", err)
	}
	if tally.Total != 1 || tally.Open != 1 || tally.Ready != 1 || tally.Claimed != 0 {
		t.Fatalf("unexpected tally after orphaned claim: %+v", tally)
	}
}

func TestService_ScopedWriteCommands_NeverCallAllOperations(t *testing.T) {
	t.Parallel()

	// Given: an initialized workspace wrapped in spySplitStore.
	_, mem := newSeededWorkspace(t)
	spy := &spySplitStore{Store: mem}
	svc := core.NewService(spy, spy, spy, spy, mem, fixedClock{t: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}, cryptoRNG{})

	// When: exercise all 15 local mutating commands (+ StateCloseCompleted dry-run).
	parent, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: human(), Title: "Parent"})
	if err != nil {
		t.Fatalf("TicketCreate(parent): %v", err)
	}
	child, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: human(), Title: "Child", Parent: new(parent.TicketID)})
	if err != nil {
		t.Fatalf("TicketCreate(child): %v", err)
	}
	peer, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: human(), Title: "Peer"})
	if err != nil {
		t.Fatalf("TicketCreate(peer): %v", err)
	}
	extra, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: human(), Title: "Extra"})
	if err != nil {
		t.Fatalf("TicketCreate(extra): %v", err)
	}

	if _, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{Shared: human(), TicketID: child.TicketID, Title: new("Child Updated")}); err != nil {
		t.Fatalf("TicketUpdate: %v", err)
	}
	if _, _, _, err := svc.LabelSet(t.Context(), human(), "env:prod", parent.TicketID); err != nil {
		t.Fatalf("LabelSet: %v", err)
	}
	if _, err := svc.LabelPropagate(t.Context(), human(), "env", parent.TicketID); err != nil {
		t.Fatalf("LabelPropagate: %v", err)
	}
	if _, _, err := svc.LabelRemove(t.Context(), human(), "env", child.TicketID); err != nil {
		t.Fatalf("LabelRemove: %v", err)
	}
	if _, err := svc.CommentAdd(t.Context(), human(), child.TicketID, "scoped write comment"); err != nil {
		t.Fatalf("CommentAdd: %v", err)
	}
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{Shared: human(), Source: child.TicketID, Type: core.RelBlockedBy, Target: peer.TicketID}); err != nil {
		t.Fatalf("RelAdd: %v", err)
	}
	if _, err := svc.RelRemove(t.Context(), core.RelMutateRequest{Shared: human(), Source: child.TicketID, Type: core.RelBlockedBy, Target: peer.TicketID}); err != nil {
		t.Fatalf("RelRemove: %v", err)
	}

	acq, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{Shared: human(), TicketID: child.TicketID, Ready: true})
	if err != nil {
		t.Fatalf("ClaimAcquire: %v", err)
	}
	nextCl, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{Shared: human()})
	if err != nil {
		t.Fatalf("ClaimNext: %v", err)
	}

	if _, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: human(), TicketID: child.TicketID, Token: tokenOf(acq.ClaimToken)}); err != nil {
		t.Fatalf("StateDefer: %v", err)
	}
	if _, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), TicketID: child.TicketID, TicketIDSet: true}); err != nil {
		t.Fatalf("StateUndefer(single): %v", err)
	}
	if _, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: human(), TicketID: child.TicketID}); err != nil {
		t.Fatalf("StateDefer(second): %v", err)
	}
	if _, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), Parent: parent.TicketID, ParentSet: true}); err != nil {
		t.Fatalf("StateUndefer(batch): %v", err)
	}

	if _, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: child.TicketID, ClosingReason: "done"}); err != nil {
		t.Fatalf("StateClose: %v", err)
	}
	if _, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: human(), DryRun: true}); err != nil {
		t.Fatalf("StateCloseCompleted(dry-run): %v", err)
	}
	if _, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: human()}); err != nil {
		t.Fatalf("StateCloseCompleted(live): %v", err)
	}

	// Delete the claimed ticket from ClaimNext with its token, plus the extra ticket.
	if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: nextCl.TicketID, Token: tokenOf(nextCl.ClaimToken)}); err != nil {
		t.Fatalf("TicketDelete(claimed): %v", err)
	}
	delTarget := extra.TicketID
	if nextCl.TicketID == extra.TicketID {
		delTarget = peer.TicketID
	}
	if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: delTarget}); err != nil {
		t.Fatalf("TicketDelete(unclaimed): %v", err)
	}

	// Then: zero AllOperations() calls occurred across all 15 write commands.
	if spy.allOpsCalls != 0 {
		t.Fatalf("expected 0 AllOperations() calls across all 15 write commands, got %d", spy.allOpsCalls)
	}
}

func TestService_CommentAndClose_WithDeletedRelationshipPeer_ExcludesDeletedPeerSlotFromObservedOps(t *testing.T) {
	t.Parallel()

	// Given: ticket A related to live peer B and deleted peer C.
	svc, store := newSeededWorkspace(t,
		seedTicket{ID: "APP-aaaaaa"},
		seedTicket{ID: "APP-bbbbbb"},
		seedTicket{ID: "APP-cccccc"},
	)
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{Shared: human(), Source: "APP-aaaaaa", Type: core.RelRelatedTo, Target: "APP-bbbbbb"}); err != nil {
		t.Fatalf("given RelAdd B: %v", err)
	}
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{Shared: human(), Source: "APP-aaaaaa", Type: core.RelBlockedBy, Target: "APP-cccccc"}); err != nil {
		t.Fatalf("given RelAdd C: %v", err)
	}
	if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: "APP-cccccc"}); err != nil {
		t.Fatalf("given TicketDelete C: %v", err)
	}

	// Identify the winning op IDs for (A, B) and (A, C) from the operation log.
	before := takeSnapshot(t, store)
	var opAB, opAC string
	for _, op := range before.Operations {
		if op.OpType == crdt.OpRelatedSet && op.Endpoints == [2]string{"APP-aaaaaa", "APP-bbbbbb"} {
			opAB = op.OpID
		}
		if op.OpType == crdt.OpBlockingSet && op.Endpoints == [2]string{"APP-aaaaaa", "APP-cccccc"} {
			opAC = op.OpID
		}
	}
	if opAB == "" || opAC == "" {
		t.Fatalf("expected relationship op IDs, got opAB=%q opAC=%q", opAB, opAC)
	}

	// When: add a comment and close ticket A.
	if _, err := svc.CommentAdd(t.Context(), human(), "APP-aaaaaa", "after peer C deleted"); err != nil {
		t.Fatalf("CommentAdd: %v", err)
	}
	if _, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: "APP-aaaaaa", ClosingReason: "closed"}); err != nil {
		t.Fatalf("StateClose: %v", err)
	}

	// Then: both emitted OpCommentAdd operations include live peer opAB and exclude deleted peer opAC.
	after := takeSnapshot(t, store)
	requireValidHistory(t, after)
	var commentOps []crdt.Operation
	for _, op := range after.operationsSince(before) {
		if op.OpType == crdt.OpCommentAdd {
			commentOps = append(commentOps, op)
		}
	}
	if len(commentOps) != 2 {
		t.Fatalf("expected 2 comment_add ops, got %d", len(commentOps))
	}
	for _, op := range commentOps {
		if !slices.Contains(op.Payload.ObservedSlotOps, opAB) {
			t.Fatalf("expected %s to include live peer op %s in ObservedSlotOps=%v", op.OpID, opAB, op.Payload.ObservedSlotOps)
		}
		if slices.Contains(op.Payload.ObservedSlotOps, opAC) {
			t.Fatalf("expected %s to exclude deleted peer op %s from ObservedSlotOps=%v", op.OpID, opAC, op.Payload.ObservedSlotOps)
		}
	}
}
