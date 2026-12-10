package core_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestCreateTicket_CollisionRetryAgainstTombstoneAndAtomicClaim(t *testing.T) {
	t.Parallel()

	// Given: ID generator emits "aaaaa" first (already deleted), then "bbbbb"
	ids := &collidingSuffixIDGen{suffixes: []string{"aaaaa", "aaaaa", "bbbbb"}}
	app, store, _ := newTestHarness(t, nil, ids)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	first, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "First", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket #1 failed: %v", err)
	}
	if _, err := ws.DeleteTicket(t.Context(), first.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{}); err != nil {
		t.Fatalf("DeleteTicket failed: %v", err)
	}

	// When
	second, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Second",
		Author: "alice",
		Claim:  true,
	})
	// Then
	if err != nil {
		t.Fatalf("CreateTicket #2 failed: %v", err)
	}
	if second.Ticket.ID != "APP-bbbbb" {
		t.Fatalf("expected collision retry to APP-bbbbb, got %q", second.Ticket.ID)
	}
	if !second.Ticket.Claimed || second.ClaimToken == "" {
		t.Fatalf("expected atomic claim on create, got claimed=%v token=%q", second.Ticket.Claimed, second.ClaimToken)
	}
}

func TestUpdateTicket_NoOpDoesNotAdvanceHLCOrAddHistory(t *testing.T) {
	t.Parallel()

	// Given
	clk := newSteppingClock(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	app, store, _ := newTestHarness(t, clk, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Exact title",
		Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket failed: %v", err)
	}
	histBefore, err := ws.GetHistory(t.Context(), created.Ticket.ID)
	if err != nil {
		t.Fatalf("GetHistory before failed: %v", err)
	}

	// When
	updated, err := ws.UpdateTicket(t.Context(), created.Ticket.ID, nitpicking.UpdateTicketPatch{
		Title:       nitpicking.SetField("Exact title"),
		Description: nitpicking.ClearField[string](),
		Parent:      nitpicking.ClearField[string](),
	}, "alice")
	histAfter, errHist := ws.GetHistory(t.Context(), created.Ticket.ID)

	// Then
	if err != nil || errHist != nil {
		t.Fatalf("unexpected errors: update=%v hist=%v", err, errHist)
	}
	if updated.Title != "Exact title" {
		t.Fatalf("unexpected title: %q", updated.Title)
	}
	if len(histAfter) != len(histBefore) {
		t.Fatalf("no-op UpdateTicket added history entries: before=%d after=%d", len(histBefore), len(histAfter))
	}
}

func TestTransitionState_CascadeSkipClaimedAndAtomicCloseComment(t *testing.T) {
	t.Parallel()

	// Given: root (open) -> childA (open, unclaimed), childB (open, claimed) -> grandB (open, unclaimed)
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	root, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Root", Author: "alice"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	childA, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Child A", Author: "alice", Parent: &root.Ticket.ID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	childB, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Child B", Author: "alice", Parent: &root.Ticket.ID, Claim: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	grandB, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Grand B", Author: "alice", Parent: &childB.Ticket.ID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// When
	res, transErr := ws.TransitionState(t.Context(), root.Ticket.ID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{
		ClosingReason: "Done",
		Cascade:       true,
		ClaimMode:     nitpicking.ClaimModeSkipClaimed,
	})
	gotChildB, err := ws.GetTicket(t.Context(), childB.Ticket.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	gotGrandB, err := ws.GetTicket(t.Context(), grandB.Ticket.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	gotChildA, err := ws.GetTicket(t.Context(), childA.Ticket.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Then
	if transErr != nil {
		t.Fatalf("TransitionState() unexpected error: %v", transErr)
	}
	if len(res.TransitionedIDs) != 2 || len(res.SkippedClaimedIDs) != 1 || res.SkippedClaimedIDs[0] != childB.Ticket.ID {
		t.Fatalf("unexpected transition result: %+v", res)
	}
	if gotChildB.State != nitpicking.StateOpen || gotGrandB.State != nitpicking.StateOpen {
		t.Fatalf("skip_claimed must stop descending beneath claimed childB: childB=%s grandB=%s", gotChildB.State, gotGrandB.State)
	}
	if gotChildA.State != nitpicking.StateClosed || len(gotChildA.Comments) != 1 || gotChildA.Comments[0].Body != "Done" {
		t.Fatalf("expected closed childA with closing comment, got %+v", gotChildA)
	}
}

func TestBatchUndefer_SkipClaimedStillUndefersDirectChildWhenAncestorSkipped(t *testing.T) {
	t.Parallel()

	// Given: parent (deferred, claimed) -> child (deferred, unclaimed), both matching label env:prod
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:        "Parent",
		Author:       "alice",
		InitialState: nitpicking.StateDeferred,
		Labels:       []nitpicking.Label{{Key: "env", Value: "prod"}},
		Claim:        true,
	})
	if err != nil {
		t.Fatalf("CreateTicket(parent) failed: %v", err)
	}
	child, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:        "Child",
		Author:       "alice",
		InitialState: nitpicking.StateDeferred,
		Parent:       &parent.Ticket.ID,
		Labels:       []nitpicking.Label{{Key: "env", Value: "prod"}},
	})
	if err != nil {
		t.Fatalf("CreateTicket(child) failed: %v", err)
	}

	// When
	res, err := ws.BatchUndefer(t.Context(), nitpicking.BatchUndeferInput{
		Author:       "alice",
		LabelFilters: []nitpicking.LabelFilter{nitpicking.ExactLabelFilter("env", "prod")},
		Cascade:      true,
		ClaimMode:    nitpicking.ClaimModeSkipClaimed,
	})
	// Then
	if err != nil {
		t.Fatalf("BatchUndefer() unexpected error: %v", err)
	}
	if diff := cmp.Diff([]string{child.Ticket.ID}, res.UndeferredIDs); diff != "" {
		t.Fatalf("UndeferredIDs mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{parent.Ticket.ID}, res.SkippedClaimedIDs); diff != "" {
		t.Fatalf("SkippedClaimedIDs mismatch (-want +got):\n%s", diff)
	}
}

func TestDeleteTicket_ChildModesAndClaimedDescendantRollback(t *testing.T) {
	t.Parallel()

	t.Run("delete mode rolls back atomically when descendant is claimed", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Child", Author: "alice", Parent: &parent.Ticket.ID, Claim: true}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// When
		_, delErr := ws.DeleteTicket(t.Context(), parent.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{ChildMode: nitpicking.ChildModeDelete})
		gotParent, err := ws.GetTicket(t.Context(), parent.Ticket.ID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Then
		if !nitpicking.HasCategory(delErr, nitpicking.ErrCategoryClaimConflict) {
			t.Fatalf("DeleteTicket() error = %v, want claim_conflict", delErr)
		}
		if gotParent.ID != parent.Ticket.ID {
			t.Fatalf("expected parent to remain intact after rollback, got %q", gotParent.ID)
		}
	})

	t.Run("detach mode converts claimed child to root", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		child, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Child", Author: "alice", Parent: &parent.Ticket.ID, Claim: true})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// When
		res, err := ws.DeleteTicket(t.Context(), parent.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{ChildMode: nitpicking.ChildModeDetach})
		gotChild, childErr := ws.GetTicket(t.Context(), child.Ticket.ID)

		// Then
		if err != nil {
			t.Fatalf("DeleteTicket(detach) unexpected error: %v", err)
		}
		if childErr != nil || gotChild.Parent != nil {
			t.Fatalf("expected detached child with nil Parent, got (%+v, %v)", gotChild.Parent, childErr)
		}
		wantRes := nitpicking.DeleteTicketResult{
			TicketID:         parent.Ticket.ID,
			DeletedIDs:       []string{parent.Ticket.ID},
			DetachedIDs:      []string{child.Ticket.ID},
			AppliedChildMode: nitpicking.ChildModeDetach,
		}
		if diff := cmp.Diff(wantRes, res); diff != "" {
			t.Fatalf("DeleteTicketResult mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("leaf ignores supplied valid child_mode and leaves AppliedChildMode empty", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		leaf, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Leaf", Author: "alice"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// When
		res, err := ws.DeleteTicket(t.Context(), leaf.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{ChildMode: nitpicking.ChildModeDetach})
		// Then
		if err != nil {
			t.Fatalf("DeleteTicket(leaf) unexpected error: %v", err)
		}
		wantRes := nitpicking.DeleteTicketResult{
			TicketID:   leaf.Ticket.ID,
			DeletedIDs: []string{leaf.Ticket.ID},
		}
		if diff := cmp.Diff(wantRes, res); diff != "" {
			t.Fatalf("DeleteTicketResult mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("delete mode returns sorted deleted subtree IDs", func(t *testing.T) {
		t.Parallel()

		// Given
		ids := &collidingSuffixIDGen{suffixes: []string{"p0001", "c0002", "g0003"}}
		app, store, _ := newTestHarness(t, nil, ids)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		child, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Child", Author: "alice", Parent: &parent.Ticket.ID})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		grand, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Grandchild", Author: "alice", Parent: &child.Ticket.ID})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// When
		res, err := ws.DeleteTicket(t.Context(), parent.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{ChildMode: nitpicking.ChildModeDelete})
		// Then
		if err != nil {
			t.Fatalf("DeleteTicket(delete) unexpected error: %v", err)
		}
		wantRes := nitpicking.DeleteTicketResult{
			TicketID:         parent.Ticket.ID,
			DeletedIDs:       []string{child.Ticket.ID, grand.Ticket.ID, parent.Ticket.ID},
			AppliedChildMode: nitpicking.ChildModeDelete,
		}
		if diff := cmp.Diff(wantRes, res); diff != "" {
			t.Fatalf("DeleteTicketResult mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("dangling mode returns sorted direct child IDs", func(t *testing.T) {
		t.Parallel()

		// Given
		ids := &collidingSuffixIDGen{suffixes: []string{"p0001", "c0002", "c0001", "g0003"}}
		app, store, _ := newTestHarness(t, nil, ids)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		childB, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Child B", Author: "alice", Parent: &parent.Ticket.ID})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		childA, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Child A", Author: "alice", Parent: &parent.Ticket.ID})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Grandchild", Author: "alice", Parent: &childA.Ticket.ID}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// When
		res, err := ws.DeleteTicket(t.Context(), parent.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{ChildMode: nitpicking.ChildModeDangling})
		// Then
		if err != nil {
			t.Fatalf("DeleteTicket(dangling) unexpected error: %v", err)
		}
		wantRes := nitpicking.DeleteTicketResult{
			TicketID:         parent.Ticket.ID,
			DeletedIDs:       []string{parent.Ticket.ID},
			DanglingIDs:      []string{childA.Ticket.ID, childB.Ticket.ID},
			AppliedChildMode: nitpicking.ChildModeDangling,
		}
		if diff := cmp.Diff(wantRes, res); diff != "" {
			t.Fatalf("DeleteTicketResult mismatch (-want +got):\n%s", diff)
		}
	})
}
