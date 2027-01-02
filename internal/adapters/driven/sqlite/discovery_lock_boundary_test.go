//go:build boundary

package sqlite_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// holdWriteLock keeps a write transaction open on the workspace in dir until the test ends.
func holdWriteLock(t *testing.T, dir string) {
	t.Helper()
	holder, err := zsqlite.OpenConn(filepath.Join(dir, ".np", "replica.npdb"), zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open lock holder: %v", err)
	}
	t.Cleanup(func() {
		// Closing also rolls back the holder's empty transaction.
		_ = holder.Close()
	})
	if err := sqlitex.ExecuteTransient(holder, `BEGIN IMMEDIATE;`, nil); err != nil {
		t.Fatalf("given write lock: %v", err)
	}
}

// writingPortMethods lists every port method that takes a workspace's write lock.
func writingPortMethods(t *testing.T) map[string]func(*sqlite.Store, core.DiscoveryOptions) error {
	t.Helper()
	return map[string]func(*sqlite.Store, core.DiscoveryOptions) error{
		"OpenWrite": func(store *sqlite.Store, opts core.DiscoveryOptions) error {
			return store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
				return w.PutClaim(core.ClaimRecord{TicketID: "OUTER-000001", ClaimAuthor: "alice", ClaimedAtMS: 1})
			})
		},
		"Reset": func(store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.Reset(t.Context(), opts, "rep-new", randBytes(t, 32))
			return err
		},
		"Upgrade": func(store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.Upgrade(t.Context(), opts, "rep-new", randBytes(t, 32), 0)
			return err
		},
		"RepairSearchIndex": func(store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.RepairSearchIndex(t.Context(), opts, false)
			return err
		},
		"RepairClaims": func(store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.RepairClaims(t.Context(), opts, false)
			return err
		},
	}
}

func TestStore_WriteFromInsideLockedUnrelatedWorkspace_ReachesTheOuterWorkspace(t *testing.T) {
	for name, write := range writingPortMethods(t) {
		t.Run(name, func(t *testing.T) {
			// Given: the current directory is in workspace INNER, which another process has locked
			outer := t.TempDir()
			inner := filepath.Join(outer, "inner")
			if err := os.Mkdir(inner, 0o750); err != nil {
				t.Fatalf("given mkdir: %v", err)
			}
			store := sqlite.NewStoreWithTimeout(50 * time.Millisecond)
			if _, err := store.InitWorkspace(t.Context(), outer, "OUTER", "rep-outer", randBytes(t, 32)); err != nil {
				t.Fatalf("given outer workspace: %v", err)
			}
			if _, err := store.InitWorkspace(t.Context(), inner, "INNER", "rep-inner", randBytes(t, 32)); err != nil {
				t.Fatalf("given inner workspace: %v", err)
			}
			holdWriteLock(t, inner)

			// When
			gotErr := write(store, core.DiscoveryOptions{CWD: inner, IDPrefixes: []string{"OUTER"}})

			// Then
			if gotErr != nil {
				t.Errorf("expected the write to skip the locked workspace, got %v", gotErr)
			}
		})
	}
}

func TestStore_WriteToLockedMatchingWorkspace_StillTimesOut(t *testing.T) {
	for name, write := range writingPortMethods(t) {
		t.Run(name, func(t *testing.T) {
			// Given
			dir := t.TempDir()
			store := sqlite.NewStoreWithTimeout(50 * time.Millisecond)
			if _, err := store.InitWorkspace(t.Context(), dir, "OUTER", "rep-outer", randBytes(t, 32)); err != nil {
				t.Fatalf("given workspace: %v", err)
			}
			holdWriteLock(t, dir)

			// When
			gotErr := write(store, core.DiscoveryOptions{CWD: dir, IDPrefixes: []string{"OUTER"}})

			// Then
			storageErr, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || storageErr.Kind != core.StorageLockTimeout {
				t.Errorf("expected a lock timeout on the matching workspace, got %v", gotErr)
			}
		})
	}
}

func TestStore_WriteToExplicitLockedWorkspaceWithWrongPrefix_ReportsTheMismatch(t *testing.T) {
	cases := []struct {
		name           string
		explicitPrefix string
		idPrefixes     []string
	}{
		{name: "explicit prefix", explicitPrefix: "OTHER"},
		{name: "ID prefix", idPrefixes: []string{"OTHER"}},
		{name: "second ID prefix", idPrefixes: []string{"INNER", "OTHER"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			dir := t.TempDir()
			store := sqlite.NewStoreWithTimeout(50 * time.Millisecond)
			if _, err := store.InitWorkspace(t.Context(), dir, "INNER", "rep-inner", randBytes(t, 32)); err != nil {
				t.Fatalf("given workspace: %v", err)
			}
			holdWriteLock(t, dir)
			opts := core.DiscoveryOptions{
				ExplicitWorkspace: dir,
				ExplicitPrefix:    tc.explicitPrefix,
				IDPrefixes:        tc.idPrefixes,
			}

			// When
			gotErr := store.OpenWrite(t.Context(), opts, func(core.WriteSession) error { return nil })

			// Then
			domainErr, ok := errors.AsType[*core.Error](gotErr)
			if !ok || domainErr.Category != core.CategoryPrefixMismatch {
				t.Errorf("expected a prefix mismatch, got %v", gotErr)
			}
		})
	}
}

func TestStore_ResetOrUpgradeOfV1WorkspaceByPrefix_Succeeds(t *testing.T) {
	methods := writingPortMethods(t)
	for _, name := range []string{"Reset", "Upgrade"} {
		t.Run(name, func(t *testing.T) {
			// Given
			dir := t.TempDir()
			buildFrozenV1Workspace(t, dir, "OUTER", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 1}, nil, nil)
			store := sqlite.NewStore()
			opts := core.DiscoveryOptions{CWD: dir, ExplicitPrefix: "OUTER"}

			// When
			gotErr := methods[name](store, opts)

			// Then
			if gotErr != nil {
				t.Errorf("expected the version 1 workspace to be accepted, got %v", gotErr)
			}
		})
	}
}
