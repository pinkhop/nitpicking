package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// interruptedReadStore cancels the command during a doctor's read of a healthy workspace. The read
// then fails as a query does when the storage layer interrupts it.
type interruptedReadStore struct {
	*memory.Store
	cancel              context.CancelFunc
	interruptStoredRows bool
}

type interruptedReadSession struct {
	core.ReadSession
	store *interruptedReadStore
}

var errInterruptedRead = &core.StorageError{Kind: core.StorageIOError, Message: "read rows", Cause: errors.New("interrupted")}

// InspectWorkspace hides the cancellation from the embedded store, which would otherwise report it
// itself. The service must not depend on that.
func (s *interruptedReadStore) InspectWorkspace(ctx context.Context, opts core.DiscoveryOptions, fn func(core.IntegrityReport, core.ReadSession) error) error {
	return s.Store.InspectWorkspace(context.WithoutCancel(ctx), opts, func(report core.IntegrityReport, r core.ReadSession) error {
		return fn(report, interruptedReadSession{ReadSession: r, store: s})
	})
}

func (r interruptedReadSession) AllOperations() ([]crdt.Operation, error) {
	if r.store.interruptStoredRows {
		return r.ReadSession.AllOperations()
	}
	r.store.cancel()
	return nil, errInterruptedRead
}

func (r interruptedReadSession) LoadActiveGraph() (core.ActiveGraph, error) {
	r.store.cancel()
	return core.ActiveGraph{}, errInterruptedRead
}

func TestService_WorkspaceDoctor_CanceledDuringRead_FailsInsteadOfReportingDamage(t *testing.T) {
	t.Parallel()
	for name, interruptStoredRows := range map[string]bool{"operations": false, "stored rows": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			interrupted := &interruptedReadStore{Store: store, cancel: cancel, interruptStoredRows: interruptStoredRows}
			svc := core.NewService(interrupted, interrupted, interrupted, interrupted, store, fixedClock{}, cryptoRNG{})

			// When
			report, err := svc.WorkspaceDoctor(ctx, core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir})

			// Then
			if err == nil {
				t.Errorf("expected an error, got report %+v", report)
			}
		})
	}
}

// damagedStore reports damage from an inspection during which the command is canceled, and does not
// report the cancellation itself.
type damagedStore struct {
	*memory.Store
	cancel context.CancelFunc
	report core.IntegrityReport
}

func (s *damagedStore) InspectWorkspace(ctx context.Context, opts core.DiscoveryOptions, fn func(core.IntegrityReport, core.ReadSession) error) error {
	return s.Store.InspectWorkspace(context.WithoutCancel(ctx), opts, func(_ core.IntegrityReport, r core.ReadSession) error {
		s.cancel()
		return fn(s.report, r)
	})
}

func TestService_WorkspaceDoctor_CanceledDuringInspection_FailsInsteadOfReportingDamage(t *testing.T) {
	t.Parallel()
	for name, integrity := range map[string]core.IntegrityReport{
		"no damage":          {},
		"open error":         {OpenError: &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "damaged"}},
		"metadata":           {MetadataFailed: true},
		"table failures":     {TableFailures: []core.IntegrityTableFailure{{TableName: "operations", FailingRows: 1}}},
		"claim damage":       {ClaimDamage: core.ClaimDamage{ClaimsMayBeMissing: true}},
		"materialized drift": {MaterializedDrift: []core.MaterializedTableDrift{{}}},
		"tally drift":        {TallyDrift: []core.StateTallyDrift{{}}},
		"search index":       {SearchIndexDrifted: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			damaged := &damagedStore{Store: store, cancel: cancel, report: integrity}
			svc := core.NewService(damaged, damaged, damaged, damaged, store, fixedClock{}, cryptoRNG{})

			// When
			report, err := svc.WorkspaceDoctor(ctx, core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir})

			// Then
			if !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want %v; report %+v", err, context.Canceled, report)
			}
		})
	}
}
