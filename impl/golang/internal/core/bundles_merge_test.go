package core_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestMergeBundle_CommutativityAndClaimPreservation(t *testing.T) {
	t.Parallel()

	// Given
	clk := newSteppingClock(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	app, store, _ := newTestHarness(t, clk, nil)
	wsA := initAndOpen(t, app, store, "/wsA", "APP", nitpicking.OpenOptions{})
	wsB := initAndOpen(t, app, store, "/wsB", "APP", nitpicking.OpenOptions{})
	wsFirstThenSecond := initAndOpen(t, app, store, "/wsFirstThenSecond", "APP", nitpicking.OpenOptions{})
	wsSecondThenFirst := initAndOpen(t, app, store, "/wsSecondThenFirst", "APP", nitpicking.OpenOptions{})

	tA, err := wsA.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "From A", Author: "alice", Claim: true})
	if err != nil {
		t.Fatalf("CreateTicket(A) failed: %v", err)
	}
	if _, err := wsB.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "From B", Author: "bob"}); err != nil {
		t.Fatalf("CreateTicket(B) failed: %v", err)
	}
	bundleA, err := wsA.CreateBundle(t.Context())
	if err != nil {
		t.Fatalf("CreateBundle(A) failed: %v", err)
	}
	bundleB, err := wsB.CreateBundle(t.Context())
	if err != nil {
		t.Fatalf("CreateBundle(B) failed: %v", err)
	}

	// When
	if _, err := wsFirstThenSecond.MergeBundle(t.Context(), bundleA, nitpicking.MergeOptions{}); err != nil {
		t.Fatalf("wsFirstThenSecond.MergeBundle(A) failed: %v", err)
	}
	if _, err := wsFirstThenSecond.MergeBundle(t.Context(), bundleB, nitpicking.MergeOptions{}); err != nil {
		t.Fatalf("wsFirstThenSecond.MergeBundle(B) failed: %v", err)
	}
	if _, err := wsSecondThenFirst.MergeBundle(t.Context(), bundleB, nitpicking.MergeOptions{}); err != nil {
		t.Fatalf("wsSecondThenFirst.MergeBundle(B) failed: %v", err)
	}
	if _, err := wsSecondThenFirst.MergeBundle(t.Context(), bundleA, nitpicking.MergeOptions{}); err != nil {
		t.Fatalf("wsSecondThenFirst.MergeBundle(A) failed: %v", err)
	}
	if _, err := wsA.MergeBundle(t.Context(), bundleB, nitpicking.MergeOptions{}); err != nil {
		t.Fatalf("wsA.MergeBundle(B) failed: %v", err)
	}
	listFirstThenSecond, err := wsFirstThenSecond.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
	if err != nil {
		t.Fatalf("ListTickets(FirstThenSecond) failed: %v", err)
	}
	listSecondThenFirst, err := wsSecondThenFirst.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
	if err != nil {
		t.Fatalf("ListTickets(SecondThenFirst) failed: %v", err)
	}
	survivingClaim, err := wsA.GetTicket(t.Context(), tA.Ticket.ID)
	if err != nil {
		t.Fatalf("GetTicket(A) failed: %v", err)
	}

	// Then
	if diff := cmp.Diff(listFirstThenSecond, listSecondThenFirst); diff != "" {
		t.Fatalf("A+B vs B+A materialized state mismatch (-want +got):\n%s", diff)
	}
	if !survivingClaim.Claimed {
		t.Fatalf("expected existing local claim on %s to survive MergeBundle", tA.Ticket.ID)
	}
}

func TestMergeWorkspace_OneWayAndSelfMergeIdempotent(t *testing.T) {
	t.Parallel()

	t.Run("one-way merge excludes source claims and preserves target claims", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		wsTarget := initAndOpen(t, app, store, "/target", "APP", nitpicking.OpenOptions{})
		wsSource := initAndOpen(t, app, store, "/source", "APP", nitpicking.OpenOptions{})
		tTarget, err := wsTarget.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Target", Author: "alice", Claim: true})
		if err != nil {
			t.Fatalf("CreateTicket(target) failed: %v", err)
		}
		tSource, err := wsSource.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Source", Author: "bob", Claim: true})
		if err != nil {
			t.Fatalf("CreateTicket(source) failed: %v", err)
		}

		// When
		report, errMerge := wsTarget.MergeWorkspace(t.Context(), wsSource, nitpicking.MergeOptions{})
		mergedSourceTicket, errSrc := wsTarget.GetTicket(t.Context(), tSource.Ticket.ID)
		stillTarget, errDst := wsTarget.GetTicket(t.Context(), tTarget.Ticket.ID)

		// Then
		if errMerge != nil || errSrc != nil || errDst != nil {
			t.Fatalf("unexpected errors: merge=%v src=%v dst=%v", errMerge, errSrc, errDst)
		}
		if report.OperationsAdded != 1 || report.OperationsAlreadyPresent != 0 || report.OperationsLocalOnly != 1 {
			t.Fatalf("expected added=1 present=0 localOnly=1, got %+v", report)
		}
		if mergedSourceTicket.Claimed || !stillTarget.Claimed {
			t.Fatalf("expected source claim excluded and target claim preserved, got sourceClaimed=%v targetClaimed=%v",
				mergedSourceTicket.Claimed, stillTarget.Claimed)
		}
	})

	t.Run("self-merge is idempotent with zero operations added", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/target", "APP", nitpicking.OpenOptions{})
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Target", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket failed: %v", err)
		}

		// When
		selfReport, err := ws.MergeWorkspace(t.Context(), ws, nitpicking.MergeOptions{})
		// Then
		if err != nil {
			t.Fatalf("MergeWorkspace(self) error = %v", err)
		}
		if selfReport.OperationsAdded != 0 || selfReport.OperationsAlreadyPresent != 1 || selfReport.OperationsLocalOnly != 0 {
			t.Fatalf("unexpected self-merge report: %+v", selfReport)
		}
	})
}

func TestRestoreBundle_ClearsClaimsAndRejectsConflictingOpID(t *testing.T) {
	t.Parallel()

	t.Run("valid restore clears all local claims", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Original", Author: "alice", Claim: true})
		if err != nil {
			t.Fatalf("CreateTicket failed: %v", err)
		}
		bundle, err := ws.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle failed: %v", err)
		}

		// When
		errRestore := ws.RestoreBundle(t.Context(), bundle)
		afterRestore, errGet := ws.GetTicket(t.Context(), created.Ticket.ID)

		// Then
		if errRestore != nil {
			t.Fatalf("RestoreBundle failed: %v", errRestore)
		}
		if errGet != nil {
			t.Fatalf("GetTicket failed: %v", errGet)
		}
		if afterRestore.Claimed {
			t.Fatalf("RestoreBundle must clear all local claims")
		}
	})

	t.Run("conflicting duplicate op_id fails with storage_error", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Original", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket failed: %v", err)
		}
		bundle, err := ws.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle failed: %v", err)
		}
		badBundle := bundle
		badBundle.Operations = append(badBundle.Operations, badBundle.Operations[0])
		badBundle.Operations[1].Author = "mallory"

		// When
		errConflict := ws.RestoreBundle(t.Context(), badBundle)

		// Then
		if !nitpicking.HasCategory(errConflict, nitpicking.ErrCategoryStorage) {
			t.Fatalf("conflicting duplicate op_id error = %v, want storage_error", errConflict)
		}
	})
}

func TestMergeBundle_ReportsConflictWinnerAcrossDivergedWorkspaces(t *testing.T) {
	t.Parallel()

	// Given: two workspaces start from a shared ticket, then make concurrent title updates and close vs defer.
	clkA := newSteppingClock(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	app, store, _ := newTestHarness(t, clkA, nil)
	wsA := initAndOpen(t, app, store, "/wsA", "APP", nitpicking.OpenOptions{})
	wsB := initAndOpen(t, app, store, "/wsB", "APP", nitpicking.OpenOptions{})

	created, err := wsA.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Shared",
		Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket(A) failed: %v", err)
	}
	baseBundle, err := wsA.CreateBundle(t.Context())
	if err != nil {
		t.Fatalf("CreateBundle(base) failed: %v", err)
	}
	if err := wsB.RestoreBundle(t.Context(), baseBundle); err != nil {
		t.Fatalf("RestoreBundle(B) failed: %v", err)
	}

	// wsA updates title earlier (lower HLC) and closes the ticket.
	if _, err := wsA.UpdateTicket(t.Context(), created.Ticket.ID, nitpicking.UpdateTicketPatch{
		Title: nitpicking.SetField("Title A"),
	}, "alice"); err != nil {
		t.Fatalf("UpdateTicket(A) failed: %v", err)
	}
	if _, err := wsA.TransitionState(t.Context(), created.Ticket.ID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{
		ClosingReason: "done",
	}); err != nil {
		t.Fatalf("TransitionState(A closed) failed: %v", err)
	}

	// wsB updates title later (higher HLC via advancing clkA) and defers the ticket.
	if _, err := wsB.UpdateTicket(t.Context(), created.Ticket.ID, nitpicking.UpdateTicketPatch{
		Title: nitpicking.SetField("Title B"),
	}, "bob"); err != nil {
		t.Fatalf("UpdateTicket(B) failed: %v", err)
	}
	if _, err := wsB.TransitionState(t.Context(), created.Ticket.ID, nitpicking.StateDeferred, "bob", nitpicking.TransitionOptions{}); err != nil {
		t.Fatalf("TransitionState(B deferred) failed: %v", err)
	}

	bundleA, err := wsA.CreateBundle(t.Context())
	if err != nil {
		t.Fatalf("CreateBundle(A) failed: %v", err)
	}
	bundleB, err := wsB.CreateBundle(t.Context())
	if err != nil {
		t.Fatalf("CreateBundle(B) failed: %v", err)
	}

	// When: merge B into A (dry-run and real) and combine [B, A].
	dryReport, err := wsA.MergeBundle(t.Context(), bundleB, nitpicking.MergeOptions{DryRun: true})
	if err != nil {
		t.Fatalf("MergeBundle(dry_run) failed: %v", err)
	}
	reportA, err := wsA.MergeBundle(t.Context(), bundleB, nitpicking.MergeOptions{})
	if err != nil {
		t.Fatalf("MergeBundle(A <- B) failed: %v", err)
	}
	combined, err := app.CombineBundles([]nitpicking.Bundle{bundleB, bundleA})
	if err != nil {
		t.Fatalf("CombineBundles(B, A) failed: %v", err)
	}

	// Then: dry-run matches real report; into A, incoming title wins and local close wins.
	if diff := cmp.Diff(reportA, dryReport); diff != "" {
		t.Fatalf("dry_run MergeReport mismatch (-want +got):\n%s", diff)
	}
	if len(reportA.Conflicts) != 2 {
		t.Fatalf("expected 2 conflicts merging B into A, got %+v", reportA.Conflicts)
	}
	if reportA.Conflicts[0].Category != nitpicking.ConflictConcurrentFieldWrite ||
		reportA.Conflicts[0].Winner != nitpicking.ConflictWinnerIncoming {
		t.Fatalf("conflict[0] = %+v, want concurrent_field_write with winner=incoming", reportA.Conflicts[0])
	}
	if reportA.Conflicts[1].Category != nitpicking.ConflictSupersededByClose ||
		reportA.Conflicts[1].Winner != nitpicking.ConflictWinnerLocal {
		t.Fatalf("conflict[1] = %+v, want superseded_by_close with winner=local", reportA.Conflicts[1])
	}

	// And in reverse order (CombineBundles([B, A])), local title wins and incoming close wins.
	if len(combined.Report.Conflicts) != 2 {
		t.Fatalf("expected 2 conflicts combining [B, A], got %+v", combined.Report.Conflicts)
	}
	if combined.Report.Conflicts[0].Category != nitpicking.ConflictConcurrentFieldWrite ||
		combined.Report.Conflicts[0].Winner != nitpicking.ConflictWinnerLocal {
		t.Fatalf("combined conflict[0] = %+v, want concurrent_field_write with winner=local", combined.Report.Conflicts[0])
	}
	if combined.Report.Conflicts[1].Category != nitpicking.ConflictSupersededByClose ||
		combined.Report.Conflicts[1].Winner != nitpicking.ConflictWinnerIncoming {
		t.Fatalf("combined conflict[1] = %+v, want superseded_by_close with winner=incoming", combined.Report.Conflicts[1])
	}
}

func TestRestoreBundle_RejectsMismatchedCommentIDTicket(t *testing.T) {
	t.Parallel()

	// Given:
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/repo", "APP", nitpicking.OpenOptions{})
	badBundle := nitpicking.Bundle{
		Version: 1,
		Prefix:  "APP",
		Operations: []nitpicking.Operation{
			{
				OpID:      "op-create-1",
				ReplicaID: "rep-a",
				HLC:       nitpicking.HLC{PhysicalMS: 1796126400000, LogicalCounter: 0},
				WallTime:  time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
				Author:    "alice",
				TicketID:  "APP-00001",
				OpType:    nitpicking.OpTicketCreate,
				Payload: nitpicking.TicketCreatePayload{
					Title:    "Target",
					Priority: nitpicking.PriorityP2,
					State:    nitpicking.StateOpen,
				},
			},
			{
				OpID:         "op-cmt-bad",
				CausalParent: new("op-create-1"),
				ReplicaID:    "rep-a",
				HLC:          nitpicking.HLC{PhysicalMS: 1796126401000, LogicalCounter: 0},
				WallTime:     time.Date(2026, 12, 1, 12, 0, 1, 0, time.UTC),
				Author:       "alice",
				TicketID:     "APP-00001",
				OpType:       nitpicking.OpCommentAdd,
				Payload: nitpicking.CommentAddPayload{
					CommentID: "APP-00002-c111111",
					Body:      "Mismatched ticket ID",
				},
			},
		},
	}

	// When:
	err := ws.RestoreBundle(t.Context(), badBundle)

	// Then:
	if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
		t.Fatalf("got err=%v, want validation_error", err)
	}
}

func TestMergeBundle_StaleBackupReportsLocalOnly(t *testing.T) {
	t.Parallel()

	t.Run("dry_run against stale backup reports zero added and positive local_only without mutating", func(t *testing.T) {
		t.Parallel()

		// Given
		clk := newSteppingClock(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
		app, store, _ := newTestHarness(t, clk, nil)
		ws := initAndOpen(t, app, store, "/ws", "APP", nitpicking.OpenOptions{})
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "First", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket(1) failed: %v", err)
		}
		staleBackup, err := ws.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Second", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket(2) failed: %v", err)
		}

		// When
		dryReport, err := ws.MergeBundle(t.Context(), staleBackup, nitpicking.MergeOptions{DryRun: true})
		ticketsAfter, errList := ws.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
		// Then
		if err != nil || errList != nil {
			t.Fatalf("MergeBundle/ListTickets failed: merge=%v list=%v", err, errList)
		}
		if dryReport.OperationsAdded != 0 || dryReport.OperationsAlreadyPresent != 1 || dryReport.OperationsLocalOnly != 1 {
			t.Fatalf("got %+v, want added=0 present=1 localOnly=1", dryReport)
		}
		if len(ticketsAfter) != 2 {
			t.Fatalf("expected 2 intact tickets after dry_run, got %d", len(ticketsAfter))
		}
	})

	t.Run("committed merge against stale backup matches dry_run and preserves local state", func(t *testing.T) {
		t.Parallel()

		// Given
		clk := newSteppingClock(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
		app, store, _ := newTestHarness(t, clk, nil)
		ws := initAndOpen(t, app, store, "/ws", "APP", nitpicking.OpenOptions{})
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "First", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket(1) failed: %v", err)
		}
		staleBackup, err := ws.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Second", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket(2) failed: %v", err)
		}

		// When
		report, err := ws.MergeBundle(t.Context(), staleBackup, nitpicking.MergeOptions{DryRun: false})
		ticketsAfter, errList := ws.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
		// Then
		if err != nil || errList != nil {
			t.Fatalf("MergeBundle/ListTickets failed: merge=%v list=%v", err, errList)
		}
		if report.OperationsAdded != 0 || report.OperationsAlreadyPresent != 1 || report.OperationsLocalOnly != 1 {
			t.Fatalf("got %+v, want added=0 present=1 localOnly=1", report)
		}
		if len(ticketsAfter) != 2 {
			t.Fatalf("expected 2 intact tickets after committed stale merge, got %d", len(ticketsAfter))
		}
	})
}
