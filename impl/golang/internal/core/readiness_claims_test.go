package core_test

import (
	"sync"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestWorkspace_ReleaseClaim_AllowsTokenHandoff(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	ticket, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Handoff", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket failed: %v", err)
	}
	claim, err := ws.ClaimByID(t.Context(), ticket.Ticket.ID, "alice", nil)
	if err != nil {
		t.Fatalf("ClaimByID failed: %v", err)
	}

	// When
	errRelease := ws.ReleaseClaim(t.Context(), ticket.Ticket.ID, claim.ClaimToken)
	got, errGet := ws.GetTicket(t.Context(), ticket.Ticket.ID)

	// Then
	if errRelease != nil {
		t.Fatalf("ReleaseClaim() error = %v", errRelease)
	}
	if errGet != nil {
		t.Fatalf("GetTicket() error = %v", errGet)
	}
	if got.Claimed {
		t.Fatalf("expected ticket unclaimed after ReleaseClaim")
	}
}

func TestWorkspace_BreakClaim_RemovesClaimAndReportsPriorHolder(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	ticket, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Stale claim", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket failed: %v", err)
	}
	if _, err := ws.ClaimByID(t.Context(), ticket.Ticket.ID, "alice", nil); err != nil {
		t.Fatalf("ClaimByID failed: %v", err)
	}

	// When
	breakRes, errBreak := ws.BreakClaim(t.Context(), ticket.Ticket.ID)
	got, errGet := ws.GetTicket(t.Context(), ticket.Ticket.ID)

	// Then
	if errBreak != nil {
		t.Fatalf("BreakClaim() error = %v", errBreak)
	}
	if errGet != nil {
		t.Fatalf("GetTicket() error = %v", errGet)
	}
	if !breakRes.Broken || breakRes.PriorAuthor != "alice" || breakRes.PriorClaimedAt == nil {
		t.Fatalf("unexpected BreakClaimResult: %+v", breakRes)
	}
	if got.Claimed {
		t.Fatalf("expected ticket unclaimed after BreakClaim")
	}
}

func TestClaimNextReady_ConcurrentRaceAtomicity(t *testing.T) {
	t.Parallel()

	// Given: 3 ready tickets and 6 concurrent ClaimNextReady callers
	clk := newSteppingClock(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	app, store, _ := newTestHarness(t, clk, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	for range 3 {
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Work", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket failed: %v", err)
		}
	}

	// When
	const workers = 6
	results := make([]nitpicking.ClaimResult, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			results[i], errs[i] = ws.ClaimNextReady(t.Context(), "worker", nil)
		})
	}
	wg.Wait()

	// Then
	claimedIDs := make(map[string]struct{})
	notFoundCount := 0
	for i := range workers {
		if errs[i] == nil {
			claimedIDs[results[i].Ticket.ID] = struct{}{}
		} else if nitpicking.HasCategory(errs[i], nitpicking.ErrCategoryNotFound) {
			notFoundCount++
		} else {
			t.Fatalf("unexpected error from worker %d: %v", i, errs[i])
		}
	}
	if len(claimedIDs) != 3 || notFoundCount != 3 {
		t.Fatalf("expected 3 unique claims and 3 not_found, got %d unique claims and %d not_found", len(claimedIDs), notFoundCount)
	}
}

func TestWorkspace_ClaimNextReady_OrdersByPriorityThenCanonicalIDIgnoringCreatedAt(t *testing.T) {
	t.Parallel()

	// Given: CORE-CLAIM-004 / claim-next-ready-id-tiebreak-ignores-created-at
	clk := newSteppingClock(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	ids := &collidingSuffixIDGen{suffixes: []string{"z0001", "a0001", "z9999"}}
	app, store, _ := newTestHarness(t, clk, ids)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})

	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Older P1 higher ID", Priority: nitpicking.PriorityP1, Author: "alice",
	}); err != nil {
		t.Fatalf("CreateTicket z0001: %v", err)
	}
	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Newer P1 lower ID", Priority: nitpicking.PriorityP1, Author: "alice",
	}); err != nil {
		t.Fatalf("CreateTicket a0001: %v", err)
	}
	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Newest P0 highest urgency", Priority: nitpicking.PriorityP0, Author: "alice",
	}); err != nil {
		t.Fatalf("CreateTicket z9999: %v", err)
	}

	// When: claiming all three ready tickets sequentially
	first, err := ws.ClaimNextReady(t.Context(), "worker", nil)
	if err != nil {
		t.Fatalf("first ClaimNextReady: %v", err)
	}
	second, err := ws.ClaimNextReady(t.Context(), "worker", nil)
	if err != nil {
		t.Fatalf("second ClaimNextReady: %v", err)
	}
	third, err := ws.ClaimNextReady(t.Context(), "worker", nil)
	if err != nil {
		t.Fatalf("third ClaimNextReady: %v", err)
	}

	// Then: P0 first, then P1 sorted strictly by canonical ticket_id ascending ignoring created_at
	got := []string{first.Ticket.ID, second.Ticket.ID, third.Ticket.ID}
	want := []string{"APP-z9999", "APP-a0001", "APP-z0001"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ClaimNextReady order = %v, want %v", got, want)
		}
	}
}
