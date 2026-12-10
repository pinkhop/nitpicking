package core_test

import (
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestDiagnose_WorkspaceIntegrityOnCorruptedAndMissingWorkspace(t *testing.T) {
	t.Parallel()

	t.Run("corrupted workspace surfaces unfixable workspace_integrity", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		if err := ws.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
		store.CorruptWorkspace("/proj")

		// When
		report, err := app.Diagnose(t.Context(), "/proj", nitpicking.DiagnoseOptions{})
		// Then
		if err != nil {
			t.Fatalf("Diagnose() unexpected error: %v", err)
		}
		if len(report.Findings) != 1 || report.Findings[0].CheckID != nitpicking.CheckWorkspaceIntegrity || report.Findings[0].Fixable {
			t.Fatalf("unexpected corrupt report: %+v", report)
		}
	})

	t.Run("missing workspace surfaces workspace_integrity", func(t *testing.T) {
		t.Parallel()

		// Given
		app, _, _ := newTestHarness(t, nil, nil)

		// When
		report, err := app.Diagnose(t.Context(), "/does-not-exist", nitpicking.DiagnoseOptions{})
		// Then
		if err != nil {
			t.Fatalf("Diagnose() unexpected error: %v", err)
		}
		if len(report.Findings) != 1 || report.Findings[0].CheckID != nitpicking.CheckWorkspaceIntegrity {
			t.Fatalf("unexpected missing report: %+v", report)
		}
	})
}

func TestApplyFix_ParentCycleIdempotentAndDryRun(t *testing.T) {
	t.Parallel()

	t.Run("dry-run previews cycle break without modifying state", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		bundle := nitpicking.Bundle{
			Version: 1,
			Prefix:  "APP",
			Operations: []nitpicking.Operation{
				{
					OpID: "op-1", ReplicaID: "rep-a", HLC: nitpicking.HLC{PhysicalMS: t0.UnixMilli(), LogicalCounter: 0},
					WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
					Payload: nitpicking.TicketCreatePayload{Title: "One", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen, Parent: new("APP-00002")},
				},
				{
					OpID: "op-2", ReplicaID: "rep-b", HLC: nitpicking.HLC{PhysicalMS: t0.UnixMilli(), LogicalCounter: 0},
					WallTime: t0, Author: "bob", TicketID: "APP-00002", OpType: nitpicking.OpTicketCreate,
					Payload: nitpicking.TicketCreatePayload{Title: "Two", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen, Parent: new("APP-00001")},
				},
			},
		}
		if _, err := ws.MergeBundle(t.Context(), bundle, nitpicking.MergeOptions{}); err != nil {
			t.Fatalf("MergeBundle failed: %v", err)
		}

		// When
		dryRes, errDry := ws.ApplyFix(t.Context(), nitpicking.CheckParentCycle, "alice", true)
		gotTicket, errGet := ws.GetTicket(t.Context(), "APP-00002")

		// Then
		if errDry != nil || errGet != nil {
			t.Fatalf("unexpected errors: dry=%v get=%v", errDry, errGet)
		}
		if dryRes.AppliedCount != 0 || len(dryRes.ModifiedTickets) != 1 || dryRes.ModifiedTickets[0].TicketID != "APP-00002" {
			t.Fatalf("unexpected dryRun result: %+v", dryRes)
		}
		if gotTicket.Parent == nil || *gotTicket.Parent != "APP-00001" {
			t.Fatalf("dry-run must not clear parent, got %v", gotTicket.Parent)
		}
	})

	t.Run("apply clears parent and emits audit comment", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		bundle := nitpicking.Bundle{
			Version: 1,
			Prefix:  "APP",
			Operations: []nitpicking.Operation{
				{
					OpID: "op-1", ReplicaID: "rep-a", HLC: nitpicking.HLC{PhysicalMS: t0.UnixMilli(), LogicalCounter: 0},
					WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
					Payload: nitpicking.TicketCreatePayload{Title: "One", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen, Parent: new("APP-00002")},
				},
				{
					OpID: "op-2", ReplicaID: "rep-b", HLC: nitpicking.HLC{PhysicalMS: t0.UnixMilli(), LogicalCounter: 0},
					WallTime: t0, Author: "bob", TicketID: "APP-00002", OpType: nitpicking.OpTicketCreate,
					Payload: nitpicking.TicketCreatePayload{Title: "Two", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen, Parent: new("APP-00001")},
				},
			},
		}
		if _, err := ws.MergeBundle(t.Context(), bundle, nitpicking.MergeOptions{}); err != nil {
			t.Fatalf("MergeBundle failed: %v", err)
		}

		// When
		applyRes, errApply := ws.ApplyFix(t.Context(), nitpicking.CheckParentCycle, "alice", false)
		gotBroken, errGet := ws.GetTicket(t.Context(), "APP-00002")

		// Then
		if errApply != nil || errGet != nil {
			t.Fatalf("unexpected errors: apply=%v get=%v", errApply, errGet)
		}
		if applyRes.AppliedCount != 1 || len(applyRes.ModifiedTickets) != 1 || applyRes.ModifiedTickets[0].ClearedParentID != "APP-00001" {
			t.Fatalf("unexpected apply result: %+v", applyRes)
		}
		if gotBroken.Parent != nil || len(gotBroken.Comments) != 1 {
			t.Fatalf("expected cleared parent and 1 audit comment, got parent=%v comments=%d", gotBroken.Parent, len(gotBroken.Comments))
		}
	})

	t.Run("re-applying after fix is idempotent with zero modifications", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		bundle := nitpicking.Bundle{
			Version: 1,
			Prefix:  "APP",
			Operations: []nitpicking.Operation{
				{
					OpID: "op-1", ReplicaID: "rep-a", HLC: nitpicking.HLC{PhysicalMS: t0.UnixMilli(), LogicalCounter: 0},
					WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
					Payload: nitpicking.TicketCreatePayload{Title: "One", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen, Parent: new("APP-00002")},
				},
				{
					OpID: "op-2", ReplicaID: "rep-b", HLC: nitpicking.HLC{PhysicalMS: t0.UnixMilli(), LogicalCounter: 0},
					WallTime: t0, Author: "bob", TicketID: "APP-00002", OpType: nitpicking.OpTicketCreate,
					Payload: nitpicking.TicketCreatePayload{Title: "Two", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen, Parent: new("APP-00001")},
				},
			},
		}
		if _, err := ws.MergeBundle(t.Context(), bundle, nitpicking.MergeOptions{}); err != nil {
			t.Fatalf("MergeBundle failed: %v", err)
		}
		if _, err := ws.ApplyFix(t.Context(), nitpicking.CheckParentCycle, "alice", false); err != nil {
			t.Fatalf("initial ApplyFix failed: %v", err)
		}

		// When
		repeatRes, err := ws.ApplyFix(t.Context(), nitpicking.CheckParentCycle, "alice", false)
		// Then
		if err != nil {
			t.Fatalf("repeat ApplyFix() error = %v", err)
		}
		if repeatRes.AppliedCount != 0 || len(repeatRes.ModifiedTickets) != 0 {
			t.Fatalf("expected idempotent 0 modifications on repeat, got %+v", repeatRes)
		}
	})
}
