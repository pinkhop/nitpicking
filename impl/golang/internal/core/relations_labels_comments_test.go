package core_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestRelationships_BlocksInversionSymmetricRelatedAndHistoryProjection(t *testing.T) {
	t.Parallel()

	t.Run("blocks inverts to blocked_by and records history on both tickets", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		a, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "A", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket(A) failed: %v", err)
		}
		b, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "B", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket(B) failed: %v", err)
		}

		// When
		errBlocks := ws.AddRelationship(t.Context(), a.Ticket.ID, nitpicking.RelBlocks, b.Ticket.ID, "alice")
		gotA, errGetA := ws.GetTicket(t.Context(), a.Ticket.ID)
		gotB, errGetB := ws.GetTicket(t.Context(), b.Ticket.ID)
		histA, errHistA := ws.GetHistory(t.Context(), a.Ticket.ID)
		histB, errHistB := ws.GetHistory(t.Context(), b.Ticket.ID)

		// Then
		if errBlocks != nil || errGetA != nil || errGetB != nil || errHistA != nil || errHistB != nil {
			t.Fatalf("unexpected errors: blocks=%v getA=%v getB=%v histA=%v histB=%v",
				errBlocks, errGetA, errGetB, errHistA, errHistB)
		}
		if diff := cmp.Diff([]string{b.Ticket.ID}, gotA.Blocks); diff != "" {
			t.Fatalf("A.Blocks mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]string{a.Ticket.ID}, gotB.BlockedBy); diff != "" {
			t.Fatalf("B.BlockedBy mismatch (-want +got):\n%s", diff)
		}
		// create + blocks = 2 history entries on both A and B.
		if len(histA) != 2 || len(histB) != 2 {
			t.Fatalf("expected 2 history entries on A and B, got %d and %d", len(histA), len(histB))
		}
	})

	t.Run("related_to is symmetric and duplicate reverse add is a no-op", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		a, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "A", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket(A) failed: %v", err)
		}
		b, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "B", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket(B) failed: %v", err)
		}
		if err := ws.AddRelationship(t.Context(), a.Ticket.ID, nitpicking.RelRelatedTo, b.Ticket.ID, "alice"); err != nil {
			t.Fatalf("initial AddRelationship(related_to) failed: %v", err)
		}

		// When
		errDup := ws.AddRelationship(t.Context(), b.Ticket.ID, nitpicking.RelRelatedTo, a.Ticket.ID, "bob")
		gotA, errGetA := ws.GetTicket(t.Context(), a.Ticket.ID)
		gotB, errGetB := ws.GetTicket(t.Context(), b.Ticket.ID)
		histA, errHistA := ws.GetHistory(t.Context(), a.Ticket.ID)
		histB, errHistB := ws.GetHistory(t.Context(), b.Ticket.ID)

		// Then
		if errDup != nil || errGetA != nil || errGetB != nil || errHistA != nil || errHistB != nil {
			t.Fatalf("unexpected errors: dup=%v getA=%v getB=%v histA=%v histB=%v",
				errDup, errGetA, errGetB, errHistA, errHistB)
		}
		if diff := cmp.Diff([]string{b.Ticket.ID}, gotA.RelatedTo); diff != "" {
			t.Fatalf("A.RelatedTo mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]string{a.Ticket.ID}, gotB.RelatedTo); diff != "" {
			t.Fatalf("B.RelatedTo mismatch (-want +got):\n%s", diff)
		}
		// Duplicate symmetric related_to is a no-op, so create + initial related_to = 2 entries.
		if len(histA) != 2 || len(histB) != 2 {
			t.Fatalf("expected 2 history entries on A and B, got %d and %d", len(histA), len(histB))
		}
	})
}

func TestLabels_CaseInsensitiveReplacementAndPropagateLabel(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Parent",
		Author: "alice",
		Labels: []nitpicking.Label{{Key: "Env", Value: "prod"}},
	})
	if err != nil {
		t.Fatalf("CreateTicket(parent) failed: %v", err)
	}
	childMatch, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Child Match",
		Author: "alice",
		Parent: &parent.Ticket.ID,
		Labels: []nitpicking.Label{{Key: "env", Value: "prod"}},
	})
	if err != nil {
		t.Fatalf("CreateTicket(childMatch) failed: %v", err)
	}
	childUpdate, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Child Update",
		Author: "alice",
		Parent: &parent.Ticket.ID,
		Labels: []nitpicking.Label{{Key: "env", Value: "dev"}},
	})
	if err != nil {
		t.Fatalf("CreateTicket(childUpdate) failed: %v", err)
	}

	// When
	res, propErr := ws.PropagateLabel(t.Context(), parent.Ticket.ID, "ENV", "alice")
	gotUpdated, err := ws.GetTicket(t.Context(), childUpdate.Ticket.ID)
	if err != nil {
		t.Fatalf("GetTicket(childUpdate) failed: %v", err)
	}

	// Then
	if propErr != nil {
		t.Fatalf("PropagateLabel() unexpected error: %v", propErr)
	}
	if diff := cmp.Diff([]string{childUpdate.Ticket.ID}, res.UpdatedIDs); diff != "" {
		t.Fatalf("UpdatedIDs mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{childMatch.Ticket.ID}, res.SkippedIDs); diff != "" {
		t.Fatalf("SkippedIDs mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]nitpicking.Label{{Key: "Env", Value: "prod"}}, gotUpdated.Labels); diff != "" {
		t.Fatalf("updated labels mismatch (-want +got):\n%s", diff)
	}
}

func TestAddComment_AllowedOnClosedTicketAndExcludedClaimEventsFromHistory(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Closeable",
		Author: "alice",
		Claim:  true,
	})
	if err != nil {
		t.Fatalf("CreateTicket failed: %v", err)
	}
	if _, err = ws.TransitionState(t.Context(), created.Ticket.ID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{
		ClosingReason: "done",
		ClaimToken:    &created.ClaimToken,
	}); err != nil {
		t.Fatalf("TransitionState failed: %v", err)
	}

	// When
	cmt, err := ws.AddComment(t.Context(), created.Ticket.ID, "Post-close note", "bob")
	hist, histErr := ws.GetHistory(t.Context(), created.Ticket.ID)

	// Then
	if err != nil || histErr != nil {
		t.Fatalf("unexpected errors: add=%v hist=%v", err, histErr)
	}
	if cmt.Body != "Post-close note" {
		t.Fatalf("unexpected comment body: %q", cmt.Body)
	}
	// History should have: ticket_create, state_set(closed), comment_add(done), comment_add(Post-close note) = 4, zero claim events.
	if len(hist) != 4 {
		t.Fatalf("expected 4 history entries (no claim events), got %d", len(hist))
	}
	if !nitpicking.IsCanonicalCommentID(cmt.ID, created.Ticket.ID) {
		t.Fatalf("expected canonical comment_id for %s, got %q", created.Ticket.ID, cmt.ID)
	}
}

func TestAddComment_RetriesOnCommentSuffixCollision(t *testing.T) {
	t.Parallel()

	// Given:
	ids := &collidingSuffixIDGen{
		commentSuffixes: []string{"111111", "111111", "222222"},
	}
	app, store, _ := newTestHarness(t, nil, ids)
	ws := initAndOpen(t, app, store, "/repo", "APP", nitpicking.OpenOptions{})
	created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Comment collision test",
		Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket failed: %v", err)
	}

	// When:
	c1, err := ws.AddComment(t.Context(), created.Ticket.ID, "First", "alice")
	if err != nil {
		t.Fatalf("first AddComment failed: %v", err)
	}
	c2, err := ws.AddComment(t.Context(), created.Ticket.ID, "Second", "alice")
	if err != nil {
		t.Fatalf("second AddComment failed: %v", err)
	}

	// Then:
	if c1.ID != created.Ticket.ID+"-c111111" {
		t.Fatalf("c1.ID = %q, want %s-c111111", c1.ID, created.Ticket.ID)
	}
	if c2.ID != created.Ticket.ID+"-c222222" {
		t.Fatalf("c2.ID = %q, want %s-c222222", c2.ID, created.Ticket.ID)
	}
}
