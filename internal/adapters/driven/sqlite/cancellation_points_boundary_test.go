//go:build boundary

package sqlite_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// cancellationPoints is how many moments, spread over one run of an operation, are tried.
const cancellationPoints = 40

// shortestDuration returns how long the fastest of several runs takes. A single run can be slow by
// chance, and most cancellations would then come after the later runs have finished.
func shortestDuration(run func()) time.Duration {
	shortest := time.Duration(math.MaxInt64)
	for range 5 {
		started := time.Now()
		run()
		shortest = min(shortest, time.Since(started))
	}
	return shortest
}

// cancelAt returns a context that is canceled after the given share of duration.
func cancelAt(t *testing.T, duration time.Duration, point int) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	if delay := duration * time.Duration(point) / cancellationPoints; delay > 0 {
		timer := time.AfterFunc(delay, cancel)
		t.Cleanup(func() { timer.Stop() })
	} else {
		cancel()
	}
	return ctx
}

// seedTickets creates a workspace with enough tickets for its operations to take some time.
func seedTickets(t *testing.T) (svc *core.Service, store *sqlite.Store, dir string) {
	t.Helper()
	dir = t.TempDir()
	store = sqlite.NewStore()
	if _, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32)); err != nil {
		t.Fatalf("given workspace: %v", err)
	}
	svc = core.NewService(store, store, store, store, filesystem.BundleFiles{}, fixedServiceClock{time.Now()}, &nonCollidingRNG{prefix: "APP"})
	for i := range 60 {
		addTicket(t, svc, dir, fmt.Sprintf("Ticket %d", i))
	}
	return svc, store, dir
}

func TestService_WorkspaceDoctor_CanceledAtAnyPoint_NeverReportsDamage(t *testing.T) {
	// Given: a healthy workspace, and the time that a complete run takes
	svc, _, dir := seedTickets(t)
	shared := core.SharedOptions{Mode: core.ModeNit, CWD: dir}
	duration := shortestDuration(func() {
		if report, err := svc.WorkspaceDoctor(t.Context(), shared); err != nil || !report.Healthy {
			t.Fatalf("given healthy workspace: %+v, %v", report, err)
		}
	})

	canceled := 0
	for point := range cancellationPoints {
		// When
		report, err := svc.WorkspaceDoctor(cancelAt(t, duration, point), shared)

		// Then
		switch {
		case err != nil:
			canceled++
			if !errors.Is(err, context.Canceled) {
				t.Errorf("point %d: error = %v, want %v", point, err, context.Canceled)
			}
		case !report.Healthy:
			t.Errorf("point %d: reported damage: %+v", point, report.Findings)
		}
	}
	if canceled < 2 {
		t.Errorf("only %d of %d runs were canceled", canceled, cancellationPoints)
	}
}

func TestStore_CanceledAtAnyPoint_ReportsItAndChangesNothing(t *testing.T) {
	salt := make([]byte, 32)
	operations := []struct {
		name string
		v1   bool
		run  func(context.Context, *sqlite.Store, core.DiscoveryOptions) error
	}{
		{name: "OpenRead", run: func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			return store.OpenRead(ctx, opts, func(r core.ReadSession) error {
				_, err := r.AllOperations()
				return err
			})
		}},
		{name: "OpenWrite", run: func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			return store.OpenWrite(ctx, opts, func(w core.WriteSession) error {
				ops, err := w.AllOperations()
				if err != nil {
					return err
				}
				return w.ReplaceAllOperations(ops[:len(ops)/2], "rep-2", crdt.HLC{PhysicalMS: 1})
			})
		}},
		{name: "Reset", run: func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.Reset(ctx, opts, "rep-2", salt)
			return err
		}},
		{name: "RepairSearchIndex", run: func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.RepairSearchIndex(ctx, opts, false)
			return err
		}},
		{name: "PlanWorkspaceUpgrade", v1: true, run: func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.PlanWorkspaceUpgrade(ctx, opts)
			return err
		}},
		{name: "Upgrade", v1: true, run: func(ctx context.Context, store *sqlite.Store, opts core.DiscoveryOptions) error {
			_, err := store.Upgrade(ctx, opts, "rep-2", salt, 0)
			return err
		}},
	}
	_, store, seededDir := seedTickets(t)
	var ops []crdt.Operation
	err := store.OpenRead(t.Context(), core.DiscoveryOptions{CWD: seededDir}, func(r core.ReadSession) (err error) {
		ops, err = r.AllOperations()
		return err
	})
	if err != nil {
		t.Fatalf("given operations: %v", err)
	}
	v1Dir := t.TempDir()
	buildFrozenV1Workspace(t, v1Dir, "APP", "rep-1", salt, ops[len(ops)-1].HLC, ops, nil)

	// content describes the workspace. Its replica ID is different after every kind of write.
	content := func(t *testing.T, dir string) string {
		t.Helper()
		plan, err := store.PlanWorkspaceUpgrade(t.Context(), core.DiscoveryOptions{CWD: dir})
		if err != nil {
			t.Fatalf("inspect workspace: %v", err)
		}
		if !plan.AlreadyCurrent {
			return fmt.Sprintf("version %d with %d operations", plan.FromVersion, plan.OperationCount)
		}
		described := ""
		err = store.OpenRead(t.Context(), core.DiscoveryOptions{CWD: dir}, func(r core.ReadSession) error {
			ops, err := r.AllOperations()
			described = fmt.Sprintf("%s with %d operations", r.Metadata().ReplicaID, len(ops))
			return err
		})
		if err != nil {
			t.Fatalf("read workspace: %v", err)
		}
		return described
	}

	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			// Given
			source := seededDir
			if operation.v1 {
				source = v1Dir
			}
			before := content(t, source)
			var copies []string
			for range 5 {
				dir, _ := copyWorkspace(t, source)
				copies = append(copies, dir)
			}
			duration := shortestDuration(func() {
				dir := copies[0]
				copies = copies[1:]
				if err := operation.run(t.Context(), store, core.DiscoveryOptions{CWD: dir}); err != nil {
					t.Fatalf("given a complete run: %v", err)
				}
			})

			canceled := 0
			for point := range cancellationPoints {
				dir, _ := copyWorkspace(t, source)

				// When
				err := operation.run(cancelAt(t, duration, point), store, core.DiscoveryOptions{CWD: dir})

				// Then
				if err == nil {
					continue
				}
				canceled++
				storageErr, ok := errors.AsType[*core.StorageError](err)
				if !errors.Is(err, context.Canceled) || !ok || storageErr.Kind != core.StorageIOError {
					t.Errorf("point %d: error = %v, want an I/O storage error for %v", point, err, context.Canceled)
				}
				if diff := cmp.Diff(before, content(t, dir)); diff != "" {
					t.Errorf("point %d: canceled operation changed the workspace (-before +after):\n%s", point, diff)
				}
			}
			if canceled < 2 {
				t.Errorf("only %d of %d runs were canceled", canceled, cancellationPoints)
			}
		})
	}
}
