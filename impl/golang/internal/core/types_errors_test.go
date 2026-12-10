package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestErrorPrecedence_ValidationBeforePrefixMismatchBeforeNotFound(t *testing.T) {
	t.Parallel()

	t.Run("malformed ticket_id fails with validation_error rather than prefix_mismatch", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})

		// When
		_, err := ws.GetTicket(t.Context(), "OTHER-abcdu")

		// Then
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
			t.Fatalf("got error %v, want validation_error", err)
		}
	})

	t.Run("valid foreign-prefix ticket_id fails with prefix_mismatch rather than not_found", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})

		// When
		_, err := ws.GetTicket(t.Context(), "OTH-00001")

		// Then
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryPrefixMismatch) {
			t.Fatalf("got error %v, want prefix_mismatch", err)
		}
	})
}

func TestOpen_Pre1970ClockValidation(t *testing.T) {
	t.Parallel()

	t.Run("fixed pre-1970 clock fails immediately on Open", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		store.MkdirAll("/proj")
		if err := app.Init(t.Context(), "/proj", "APP"); err != nil {
			t.Fatalf("Init failed: %v", err)
		}
		preEpoch := time.Date(1969, 12, 31, 23, 59, 59, 999000000, time.UTC)

		// When
		_, err := app.Open(t.Context(), "/proj", nitpicking.OpenOptions{FixedTime: &preEpoch})

		// Then
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
			t.Fatalf("Open() error = %v, want validation_error", err)
		}
	})

	t.Run("dynamic clock returning pre-1970 fails on operational read without sampling on Open", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		store.MkdirAll("/proj")
		if err := app.Init(t.Context(), "/proj", "APP"); err != nil {
			t.Fatalf("Init failed: %v", err)
		}
		called := false
		ws, openErr := app.Open(t.Context(), "/proj", nitpicking.OpenOptions{
			Clock: func() time.Time {
				called = true
				return time.Date(1969, 1, 1, 0, 0, 0, 0, time.UTC)
			},
		})
		if openErr != nil {
			t.Fatalf("Open() should not sample dynamic clock, got: %v", openErr)
		}
		if called {
			t.Fatalf("Open() sampled dynamic clock unexpectedly")
		}

		// When
		_, createErr := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Fail",
			Author: "alice",
		})

		// Then
		if !nitpicking.HasCategory(createErr, nitpicking.ErrCategoryValidation) {
			t.Fatalf("CreateTicket() error = %v, want validation_error", createErr)
		}
	})
}

func TestSecretTokenRedaction_ErrorsAndReadOnlyViewsNeverExposeTokens(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Claimed work",
		Author: "alice",
		Claim:  true,
	})
	if err != nil {
		t.Fatalf("CreateTicket failed: %v", err)
	}
	wrongToken := "wrong-secret-token-value"

	// When
	_, transErr := ws.TransitionState(t.Context(), created.Ticket.ID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{
		ClosingReason: "done",
		ClaimToken:    &wrongToken,
	})
	fetched, getErr := ws.GetTicket(t.Context(), created.Ticket.ID)

	// Then
	if !nitpicking.HasCategory(transErr, nitpicking.ErrCategoryClaimConflict) {
		t.Fatalf("TransitionState() error = %v, want claim_conflict", transErr)
	}
	if strings.Contains(transErr.Error(), wrongToken) || strings.Contains(transErr.Error(), created.ClaimToken) {
		t.Fatalf("error leaked secret token: %q", transErr.Error())
	}
	if getErr != nil {
		t.Fatalf("GetTicket() error = %v", getErr)
	}
	if !fetched.Claimed || fetched.ClaimAuthor != "alice" || fetched.ClaimedAt == nil {
		t.Fatalf("expected non-secret claim metadata on GetTicket, got %+v", fetched)
	}
}
