//go:build boundary

package sqlite_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
)

// selfCancelingContext cancels itself the first time that the code under test consults it while
// condition holds. A test can thereby cancel an operation at a known point without timing.
type selfCancelingContext struct {
	context.Context
	cancel    context.CancelFunc
	condition func() bool
}

func newSelfCancelingContext(t *testing.T, condition func() bool) *selfCancelingContext {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	return &selfCancelingContext{Context: ctx, cancel: cancel, condition: condition}
}

func (c *selfCancelingContext) Done() <-chan struct{} {
	if c.condition() {
		c.cancel()
	}
	return c.Context.Done()
}

func (c *selfCancelingContext) Err() error {
	if c.condition() {
		c.cancel()
	}
	return c.Context.Err()
}

// holdExclusiveLock keeps readers and writers out of the workspace in dir until the test ends.
func holdExclusiveLock(t *testing.T, dir string) {
	t.Helper()
	holder, err := zsqlite.OpenConn(filepath.Join(dir, ".np", "replica.npdb"), zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open lock holder: %v", err)
	}
	t.Cleanup(func() {
		// Closing also releases the lock.
		_ = holder.Close()
	})
	for _, statement := range []string{`PRAGMA locking_mode = EXCLUSIVE;`, `BEGIN IMMEDIATE;`} {
		if err := sqlitex.ExecuteTransient(holder, statement, nil); err != nil {
			t.Fatalf("given %s: %v", statement, err)
		}
	}
}

func TestStore_CanceledWhileWaitingForLock_StopsWaiting(t *testing.T) {
	salt := make([]byte, 32)
	operations := map[string]func(context.Context, *sqlite.Store, core.DiscoveryOptions) error{
		"OpenRead": func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			return store.OpenRead(ctx, opts, func(core.ReadSession) error { return nil })
		},
		"OpenWrite": func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			return store.OpenWrite(ctx, opts, func(core.WriteSession) error { return nil })
		},
		"Reset": func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.Reset(ctx, opts, "rep-new", salt)
			return err
		},
		"PlanWorkspaceUpgrade": func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.PlanWorkspaceUpgrade(ctx, opts)
			return err
		},
		"Upgrade": func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.Upgrade(ctx, opts, "rep-new", salt, 0)
			return err
		},
		"RepairSearchIndex": func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.RepairSearchIndex(ctx, opts, false)
			return err
		},
		"RepairClaims": func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.RepairClaims(ctx, opts, false)
			return err
		},
		"InspectWorkspace": func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			return store.InspectWorkspace(ctx, opts, func(core.IntegrityReport, core.ReadSession) error { return nil })
		},
	}
	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			// Given: a locked workspace, and a lock timeout much longer than the test allows
			const lockTimeout = 30 * time.Second
			dir := t.TempDir()
			store := sqlite.NewStoreWithTimeout(lockTimeout)
			if _, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", salt); err != nil {
				t.Fatalf("given workspace: %v", err)
			}
			holdExclusiveLock(t, dir)
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()

			// When
			started := time.Now()
			gotErr := operation(ctx, store, core.DiscoveryOptions{CWD: dir})
			elapsed := time.Since(started)

			// Then
			if !errors.Is(gotErr, context.DeadlineExceeded) {
				t.Errorf("expected the context's error, got %v", gotErr)
			}
			if elapsed < 100*time.Millisecond {
				t.Errorf("returned after %v, before the context was canceled", elapsed)
			}
			if limit := lockTimeout / 3; elapsed > limit {
				t.Errorf("returned after %v, want less than %v", elapsed, limit)
			}
		})
	}
}

func TestStore_ReadBlockedByLock_TimesOut(t *testing.T) {
	// Given
	dir := t.TempDir()
	store := sqlite.NewStoreWithTimeout(150 * time.Millisecond)
	if _, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32)); err != nil {
		t.Fatalf("given workspace: %v", err)
	}
	holdExclusiveLock(t, dir)

	// When
	started := time.Now()
	gotErr := store.OpenRead(t.Context(), core.DiscoveryOptions{CWD: dir}, func(core.ReadSession) error { return nil })
	elapsed := time.Since(started)

	// Then
	storageErr, ok := errors.AsType[*core.StorageError](gotErr)
	if !ok || storageErr.Kind != core.StorageLockTimeout {
		t.Errorf("expected a lock timeout, got %v", gotErr)
	}
	if elapsed < 150*time.Millisecond {
		t.Errorf("gave up after %v, before the lock timeout", elapsed)
	}
}

func TestStore_LockTimeoutExpiresBetweenStatements_IsReportedAsLockTimeout(t *testing.T) {
	// Given: an unlocked workspace, and a lock timeout that is over before the first statement runs
	dir := t.TempDir()
	if _, err := sqlite.NewStore().InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32)); err != nil {
		t.Fatalf("given workspace: %v", err)
	}
	store := sqlite.NewStoreWithTimeout(time.Nanosecond)

	// When
	gotErr := store.OpenRead(t.Context(), core.DiscoveryOptions{CWD: dir}, func(core.ReadSession) error { return nil })

	// Then
	storageErr, ok := errors.AsType[*core.StorageError](gotErr)
	if !ok || storageErr.Kind != core.StorageLockTimeout {
		t.Errorf("expected a lock timeout, got %v", gotErr)
	}
}

func TestStore_OpenWrite_CanceledBeforeCommit_ChangesNothing(t *testing.T) {
	// Given
	dir := t.TempDir()
	store := sqlite.NewStore()
	if _, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32)); err != nil {
		t.Fatalf("given workspace: %v", err)
	}
	opts := core.DiscoveryOptions{CWD: dir}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// When
	writeErr := store.OpenWrite(ctx, opts, func(w core.WriteSession) error {
		err := w.PutClaim(core.ClaimRecord{TicketID: "APP-000001", ClaimAuthor: "alice", ClaimedAtMS: 1})
		cancel()
		return err
	})

	// Then
	if !errors.Is(writeErr, context.Canceled) {
		t.Errorf("expected the context's error, got %v", writeErr)
	}
	conn, err := zsqlite.OpenConn(filepath.Join(dir, ".np", "replica.npdb"), zsqlite.OpenReadOnly)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = conn.Close() }()
	claims, err := sqlitex.ResultInt64(conn.Prep(`SELECT count(*) FROM local_claims;`))
	if err != nil {
		t.Fatalf("count claims: %v", err)
	}
	if claims != 0 {
		t.Errorf("claims stored = %d, want 0", claims)
	}
}

func TestStore_OpenRead_CanceledDuringSession_FailsTheNextQuery(t *testing.T) {
	// Given
	dir := t.TempDir()
	store := sqlite.NewStore()
	if _, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32)); err != nil {
		t.Fatalf("given workspace: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// When
	readErr := store.OpenRead(ctx, core.DiscoveryOptions{CWD: dir}, func(r core.ReadSession) error {
		cancel()
		_, err := r.AllOperations()
		return err
	})

	// Then
	if !errors.Is(readErr, context.Canceled) {
		t.Errorf("expected the context's error, got %v", readErr)
	}
}

func TestStore_InspectWorkspace_Canceled_DoesNotReportDamage(t *testing.T) {
	// Given: a healthy workspace and a canceled context
	dir := t.TempDir()
	store := sqlite.NewStore()
	if _, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32)); err != nil {
		t.Fatalf("given workspace: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	// When
	var reports []core.IntegrityReport
	inspectErr := store.InspectWorkspace(ctx, core.DiscoveryOptions{CWD: dir}, func(report core.IntegrityReport, _ core.ReadSession) error {
		reports = append(reports, report)
		return nil
	})

	// Then
	if !errors.Is(inspectErr, context.Canceled) {
		t.Errorf("expected the context's error, got %v", inspectErr)
	}
	if len(reports) != 0 {
		t.Errorf("expected no report, got %+v", reports)
	}
}

func TestStore_InspectWorkspace_CanceledDuringCallback_Fails(t *testing.T) {
	// Given: a callback that is canceled while it reads, and that treats the failed read as a result
	dir := t.TempDir()
	store := sqlite.NewStore()
	if _, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32)); err != nil {
		t.Fatalf("given workspace: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var readErr error

	// When
	inspectErr := store.InspectWorkspace(ctx, core.DiscoveryOptions{CWD: dir}, func(_ core.IntegrityReport, r core.ReadSession) error {
		cancel()
		_, readErr = r.AllOperations()
		return nil
	})

	// Then
	if readErr == nil {
		t.Error("expected the read after the cancellation to fail")
	}
	if !errors.Is(inspectErr, context.Canceled) {
		t.Errorf("expected the context's error, got %v", inspectErr)
	}
}

// stagedDatabasePath returns the path of the database that an initialization of projectDir is
// building, or an empty string if there is none.
func stagedDatabasePath(projectDir string) string {
	for _, pattern := range []string{".np-init-*", filepath.Join(".np", ".np-init-*")} {
		matches, err := filepath.Glob(filepath.Join(projectDir, pattern, "replica.npdb"))
		if err == nil && len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

// stagedDatabaseIsFinished reports whether the next step of an initialization of projectDir is to
// activate the workspace that it built.
func stagedDatabaseIsFinished(projectDir string) bool {
	path := stagedDatabasePath(projectDir)
	if path == "" {
		return false
	}
	info, statErr := os.Stat(path)
	_, walErr := os.Stat(path + "-wal")
	return statErr == nil && info.Size() > 0 && errors.Is(walErr, os.ErrNotExist)
}

func TestStore_InitWorkspace_Canceled_LeavesTheProjectAsItWas(t *testing.T) {
	moments := map[string]func(projectDir string) bool{
		"while the database is being created":                 func(projectDir string) bool { return stagedDatabasePath(projectDir) != "" },
		"when the finished database is about to be activated": stagedDatabaseIsFinished,
	}
	for placement, store := range sqlite.StoresByPlacement() {
		for moment, hasCome := range moments {
			for state, create := range existingDirectories() {
				t.Run(placement+", "+moment+", "+state, func(t *testing.T) {
					// Given
					projectDir := t.TempDir()
					create(t, filepath.Join(projectDir, ".np"))
					before := listTree(t, projectDir)
					ctx := newSelfCancelingContext(t, func() bool { return hasCome(projectDir) })

					// When
					_, initErr := store.InitWorkspace(ctx, projectDir, "APP", "rep-1", make([]byte, 32))

					// Then
					if !errors.Is(initErr, context.Canceled) {
						t.Errorf("expected the context's error, got %v", initErr)
					}
					if diff := cmp.Diff(before, listTree(t, projectDir)); diff != "" {
						t.Errorf("project content (-before +after):\n%s", diff)
					}
				})
			}
		}
	}
}

// doneCancelingContext cancels itself when the code under test asks for its Done channel while
// condition holds. Code that only asks for the error never sees it canceled.
type doneCancelingContext struct{ *selfCancelingContext }

func (c doneCancelingContext) Err() error { return c.Context.Err() }

func TestStore_InitWorkspace_CanceledWhileCreatingTheDatabase_InterruptsTheQueries(t *testing.T) {
	// Given
	projectDir := t.TempDir()
	ctx := doneCancelingContext{newSelfCancelingContext(t, func() bool { return stagedDatabasePath(projectDir) != "" })}

	// When
	_, initErr := sqlite.NewStore().InitWorkspace(ctx, projectDir, "APP", "rep-1", make([]byte, 32))

	// Then
	if !errors.Is(initErr, context.Canceled) {
		t.Errorf("expected the queries to be tied to the context, got %v", initErr)
	}
}

// lateCancelingContext cancels itself just after it has reported, once armed, that it is not done.
type lateCancelingContext struct {
	context.Context
	cancel context.CancelFunc
	armed  bool
}

func (c *lateCancelingContext) Err() error {
	err := c.Context.Err()
	if c.armed {
		c.cancel()
	}
	return err
}

func TestStore_OpenWrite_CanceledAfterTheLastCheck_StillCommits(t *testing.T) {
	// Given: a context that is canceled between the check before COMMIT and COMMIT itself
	dir := t.TempDir()
	store := sqlite.NewStore()
	if _, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32)); err != nil {
		t.Fatalf("given workspace: %v", err)
	}
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := &lateCancelingContext{Context: parent, cancel: cancel}

	// When
	writeErr := store.OpenWrite(ctx, core.DiscoveryOptions{CWD: dir}, func(w core.WriteSession) error {
		ctx.armed = true
		return w.PutClaim(core.ClaimRecord{TicketID: "APP-000001", ClaimAuthor: "alice", ClaimedAtMS: 1})
	})
	canceledErr := parent.Err()
	var claims []core.ClaimRecord
	readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{CWD: dir}, func(r core.ReadSession) (err error) {
		claims, err = r.ListClaims()
		return err
	})

	// Then
	if canceledErr == nil {
		t.Fatal("expected the context to be canceled before the commit")
	}
	if writeErr != nil || readErr != nil || len(claims) != 1 {
		t.Errorf("write: %v, read: %v, claims: %d; want one committed claim", writeErr, readErr, len(claims))
	}
}

func TestStore_InitWorkspace_LosesRace_ReportsAlreadyExistsAndKeepsTheWinner(t *testing.T) {
	for placement, store := range sqlite.StoresByPlacement() {
		for state, create := range existingDirectories() {
			t.Run(placement+", "+state, func(t *testing.T) {
				// Given: another initialization that completes just before this one activates its
				// workspace, and a command that then writes to the new workspace and keeps it open, so
				// that the database has a log
				projectDir := t.TempDir()
				workspaceDir := filepath.Join(projectDir, ".np")
				create(t, workspaceDir)
				raced := false
				ctx := newSelfCancelingContext(t, func() bool {
					if raced || !stagedDatabaseIsFinished(projectDir) {
						return false
					}
					raced = true
					if _, err := store.InitWorkspace(t.Context(), projectDir, "WIN", "rep-winner", make([]byte, 32)); err != nil {
						t.Fatalf("given the other initialization: %v", err)
					}
					conn, err := zsqlite.OpenConn(filepath.Join(workspaceDir, "replica.npdb"), zsqlite.OpenReadWrite)
					if err != nil {
						t.Fatalf("given other command: %v", err)
					}
					t.Cleanup(func() { _ = conn.Close() })
					if err := sqlitex.ExecuteTransient(conn, `CREATE TABLE written_by_other_command(id);`, nil); err != nil {
						t.Fatalf("given write by other command: %v", err)
					}
					if log, err := os.Stat(filepath.Join(workspaceDir, "replica.npdb-wal")); err != nil || log.Size() == 0 {
						t.Fatalf("given log of the other command: %v, %v", log, err)
					}
					return false
				})

				// When
				_, loserErr := store.InitWorkspace(ctx, projectDir, "APP", "rep-loser", make([]byte, 32))
				var winner core.WorkspaceInfo
				readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{CWD: projectDir}, func(r core.ReadSession) error {
					winner = r.Metadata()
					return nil
				})

				// Then
				if !raced {
					t.Fatal("expected the other initialization to run")
				}
				coreErr, ok := errors.AsType[*core.Error](loserErr)
				if !ok || coreErr.Category != core.CategoryAlreadyExists {
					t.Errorf("expected already_exists, got %v", loserErr)
				}
				if readErr != nil || winner.ReplicaID != "rep-winner" {
					t.Errorf("workspace = %+v, %v; want the winner's", winner, readErr)
				}
				for _, path := range listTree(t, projectDir) {
					if strings.Contains(path, ".np-init-") {
						t.Errorf("staging directory remains: %s", path)
					}
				}
			})
		}
	}
}

func TestStore_InitWorkspace_ManyAtOnce_ExactlyOneSucceeds(t *testing.T) {
	// The last placement is left out, because it lets more than one succeed.
	for _, placement := range []string{"hard link", "exclusive rename"} {
		for state, create := range existingDirectories() {
			t.Run(placement+", "+state, func(t *testing.T) {
				for round := range 5 {
					// Given
					store := sqlite.StoresByPlacement()[placement]
					projectDir := t.TempDir()
					create(t, filepath.Join(projectDir, ".np"))
					errs := make([]error, 6)
					start := make(chan struct{})
					var group sync.WaitGroup
					for i := range errs {
						group.Go(func() {
							<-start
							_, errs[i] = store.InitWorkspace(t.Context(), projectDir, "APP", "rep-1", make([]byte, 32))
						})
					}

					// When
					close(start)
					group.Wait()

					// Then
					successes := 0
					for _, err := range errs {
						if err == nil {
							successes++
							continue
						}
						if coreErr, ok := errors.AsType[*core.Error](err); !ok || coreErr.Category != core.CategoryAlreadyExists {
							t.Errorf("round %d: %v, want already_exists", round, err)
						}
					}
					if successes != 1 {
						t.Errorf("round %d: %d initializations succeeded, want 1", round, successes)
					}
				}
			})
		}
	}
}

func TestStore_InitWorkspace_DirectoryAppearsBeforeActivation_InitializesInsideIt(t *testing.T) {
	for placement, store := range sqlite.StoresByPlacement() {
		t.Run(placement, func(t *testing.T) {
			// Given: another process that creates .np/ with a file just before activation
			projectDir := t.TempDir()
			workspaceDir := filepath.Join(projectDir, ".np")
			created := false
			ctx := newSelfCancelingContext(t, func() bool {
				if !created && stagedDatabaseIsFinished(projectDir) {
					created = true
					existingDirectories()[".np with another file"](t, workspaceDir)
				}
				return false
			})

			// When
			_, initErr := store.InitWorkspace(ctx, projectDir, "APP", "rep-1", make([]byte, 32))

			// Then
			if initErr != nil {
				t.Fatalf("InitWorkspace: %v", initErr)
			}
			if diff := cmp.Diff([]string{".np", ".np/notes.txt", ".np/replica.npdb"}, listTree(t, projectDir)); diff != "" {
				t.Errorf("project content (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStore_InitWorkspace_FileAppearsBeforeActivation_IsNotReplaced(t *testing.T) {
	// Given: another process that creates a file named .np just before activation
	projectDir := t.TempDir()
	npPath := filepath.Join(projectDir, ".np")
	created := false
	ctx := newSelfCancelingContext(t, func() bool {
		if !created && stagedDatabaseIsFinished(projectDir) {
			created = true
			if err := os.WriteFile(npPath, []byte("keep me"), 0o600); err != nil {
				t.Errorf("create file: %v", err)
			}
		}
		return false
	})

	// When
	_, initErr := sqlite.NewStore().InitWorkspace(ctx, projectDir, "APP", "rep-1", make([]byte, 32))

	// Then
	coreErr, ok := errors.AsType[*core.Error](initErr)
	if !ok || coreErr.Category != core.CategoryStorageError {
		t.Errorf("expected storage_error, got %v", initErr)
	}
	content, err := os.ReadFile(npPath) // #nosec G304 -- file in the test's own directory
	if err != nil || string(content) != "keep me" {
		t.Errorf("file = %q, %v; want %q", content, err, "keep me")
	}
	if diff := cmp.Diff([]string{".np"}, listTree(t, projectDir)); diff != "" {
		t.Errorf("project content (-want +got):\n%s", diff)
	}
}
