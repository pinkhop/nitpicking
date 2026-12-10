package core_test

import (
	"sync"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestInitAndDiscoverWorkspace_PrefixAwareUpwardTraversal(t *testing.T) {
	t.Parallel()

	t.Run("default discovery resolves nearest workspace", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		store.MkdirAll("/outer/inner/deep")
		if err := app.Init(t.Context(), "/outer", "OUT"); err != nil {
			t.Fatalf("Init(/outer) failed: %v", err)
		}
		if err := app.Init(t.Context(), "/outer/inner", "INN"); err != nil {
			t.Fatalf("Init(/outer/inner) failed: %v", err)
		}

		// When
		found, err := app.DiscoverWorkspace(t.Context(), "/outer/inner/deep", nitpicking.DiscoverOptions{})

		// Then
		if err != nil || found != "/outer/inner/.np" {
			t.Fatalf("DiscoverWorkspace() = (%q, %v), want /outer/inner/.np", found, err)
		}
	})

	t.Run("prefix-aware traversal resolves matching outer workspace", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		store.MkdirAll("/outer/inner/deep")
		if err := app.Init(t.Context(), "/outer", "OUT"); err != nil {
			t.Fatalf("Init(/outer) failed: %v", err)
		}
		if err := app.Init(t.Context(), "/outer/inner", "INN"); err != nil {
			t.Fatalf("Init(/outer/inner) failed: %v", err)
		}

		// When
		found, err := app.DiscoverWorkspace(t.Context(), "/outer/inner/deep", nitpicking.DiscoverOptions{Prefix: "OUT"})

		// Then
		if err != nil || found != "/outer/.np" {
			t.Fatalf("DiscoverWorkspace(OUT) = (%q, %v), want /outer/.np", found, err)
		}
	})

	t.Run("override path with mismatched prefix fails with prefix_mismatch", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		store.MkdirAll("/outer/inner/deep")
		if err := app.Init(t.Context(), "/outer/inner", "INN"); err != nil {
			t.Fatalf("Init(/outer/inner) failed: %v", err)
		}

		// When
		_, err := app.DiscoverWorkspace(t.Context(), "/outer/inner/deep", nitpicking.DiscoverOptions{
			OverridePath: "/outer/inner",
			Prefix:       "OUT",
		})

		// Then
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryPrefixMismatch) {
			t.Fatalf("override mismatch error = %v, want prefix_mismatch", err)
		}
	})
}

func TestReset_ClearsStateResetsHLCAndIsVisibleAcrossHandles(t *testing.T) {
	t.Parallel()

	t.Run("clears tickets, tombstones, comments, relationships, claims, and search index while rotating replica ID and preserving prefix", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		infoBefore, err := ws.WorkspaceInfo(t.Context())
		if err != nil {
			t.Fatalf("WorkspaceInfo failed: %v", err)
		}
		t1, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Claimed ticket with comment and link",
			Author: "agent-alpha",
			Labels: []nitpicking.Label{{Key: "area", Value: "core"}},
			Claim:  true,
		})
		if err != nil {
			t.Fatalf("CreateTicket t1 failed: %v", err)
		}
		if _, err := ws.AddComment(t.Context(), t1.Ticket.ID, "Progress note", "agent-alpha"); err != nil {
			t.Fatalf("AddComment failed: %v", err)
		}
		t2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Related ticket",
			Author: "agent-alpha",
		})
		if err != nil {
			t.Fatalf("CreateTicket t2 failed: %v", err)
		}
		if err := ws.AddRelationship(t.Context(), t1.Ticket.ID, nitpicking.RelRelatedTo, t2.Ticket.ID, "agent-alpha"); err != nil {
			t.Fatalf("AddRelationship failed: %v", err)
		}
		t3, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Tombstoned ticket",
			Author: "agent-alpha",
		})
		if err != nil {
			t.Fatalf("CreateTicket t3 failed: %v", err)
		}
		if _, err := ws.DeleteTicket(t.Context(), t3.Ticket.ID, "agent-alpha", nitpicking.DeleteTicketOptions{}); err != nil {
			t.Fatalf("DeleteTicket t3 failed: %v", err)
		}

		// When
		errReset := ws.Reset(t.Context())
		infoAfter, errInfo := ws.WorkspaceInfo(t.Context())
		ticketsAfter, errList := ws.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
		_, errGet1 := ws.GetTicket(t.Context(), t1.Ticket.ID)
		_, errGet2 := ws.GetTicket(t.Context(), t2.Ticket.ID)
		_, errGet3 := ws.GetTicket(t.Context(), t3.Ticket.ID)
		tallyAfter, errTally := ws.GetTally(t.Context())
		bundleAfter, errBundle := ws.CreateBundle(t.Context())
		searchAfter, errSearch := ws.SearchTickets(t.Context(), "Claimed", nitpicking.SearchTicketsOptions{})

		// Then
		if errReset != nil {
			t.Fatalf("Reset() unexpected error: %v", errReset)
		}
		if errInfo != nil || infoAfter.Prefix != "APP" || infoAfter.ReplicaID == "" || infoAfter.ReplicaID == infoBefore.ReplicaID {
			t.Fatalf("WorkspaceInfo after reset = (%+v, %v), want new ReplicaID and prefix APP", infoAfter, errInfo)
		}
		if errList != nil || len(ticketsAfter) != 0 {
			t.Fatalf("ListTickets after reset = (%v, %v), want empty", ticketsAfter, errList)
		}
		if !nitpicking.HasCategory(errGet1, nitpicking.ErrCategoryNotFound) ||
			!nitpicking.HasCategory(errGet2, nitpicking.ErrCategoryNotFound) ||
			!nitpicking.HasCategory(errGet3, nitpicking.ErrCategoryNotFound) {
			t.Fatalf("GetTicket errors after reset = (%v, %v, %v), want all not_found", errGet1, errGet2, errGet3)
		}
		if errTally != nil || tallyAfter.Total != 0 || tallyAfter.Claimed != 0 {
			t.Fatalf("GetTally after reset = (%+v, %v), want zero counts", tallyAfter, errTally)
		}
		if errBundle != nil || bundleAfter.Prefix != "APP" || len(bundleAfter.Operations) != 0 {
			t.Fatalf("CreateBundle after reset = (%+v, %v), want empty APP bundle", bundleAfter, errBundle)
		}
		if errSearch != nil || len(searchAfter) != 0 {
			t.Fatalf("SearchTickets after reset = (%v, %v), want empty", searchAfter, errSearch)
		}
	})

	t.Run("resets HLC to zero so subsequent write uses earlier wall clock", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		curNow := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{
			Clock: func() time.Time { return curNow },
		})
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Higher timestamp ticket",
			Author: "agent-alpha",
		}); err != nil {
			t.Fatalf("CreateTicket before reset failed: %v", err)
		}

		// When
		errReset := ws.Reset(t.Context())
		earlierNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		curNow = earlierNow
		created, errCreate := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "First ticket after reset",
			Author: "agent-alpha",
		})
		bundleAfter, errBundle := ws.CreateBundle(t.Context())

		// Then
		if errReset != nil {
			t.Fatalf("Reset() unexpected error: %v", errReset)
		}
		if errCreate != nil {
			t.Fatalf("CreateTicket after reset failed: %v", errCreate)
		}
		if !created.Ticket.CreatedAt.Equal(earlierNow) {
			t.Fatalf("CreatedAt = %v, want %v", created.Ticket.CreatedAt, earlierNow)
		}
		if errBundle != nil || len(bundleAfter.Operations) != 1 {
			t.Fatalf("CreateBundle after reset = (%+v, %v), want 1 operation", bundleAfter, errBundle)
		}
		wantHLC := nitpicking.HLC{PhysicalMS: earlierNow.UnixMilli(), LogicalCounter: 0}
		if bundleAfter.Operations[0].HLC != wantHLC {
			t.Fatalf("post-reset op HLC = %+v, want %+v", bundleAfter.Operations[0].HLC, wantHLC)
		}
	})

	t.Run("is immediately visible on another already-open handle", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws1 := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		ws2, err := app.Open(t.Context(), "/proj", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open ws2 failed: %v", err)
		}
		defer func() {
			// Best-effort close of secondary test workspace handle.
			_ = ws2.Close()
		}()
		created, err := ws2.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Ticket visible before peer reset",
			Author: "agent-alpha",
			Claim:  true,
		})
		if err != nil {
			t.Fatalf("CreateTicket failed: %v", err)
		}
		infoBefore, err := ws1.WorkspaceInfo(t.Context())
		if err != nil {
			t.Fatalf("ws1.WorkspaceInfo failed: %v", err)
		}
		if _, err := ws1.GetTicket(t.Context(), created.Ticket.ID); err != nil {
			t.Fatalf("ws1.GetTicket before reset failed: %v", err)
		}

		// When
		errReset := ws2.Reset(t.Context())
		info1After, errInfo1 := ws1.WorkspaceInfo(t.Context())
		info2After, errInfo2 := ws2.WorkspaceInfo(t.Context())
		tickets1After, errList1 := ws1.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
		_, errGet1 := ws1.GetTicket(t.Context(), created.Ticket.ID)
		bundle1After, errBundle1 := ws1.CreateBundle(t.Context())

		// Then
		if errReset != nil {
			t.Fatalf("ws2.Reset() unexpected error: %v", errReset)
		}
		if errInfo1 != nil || errInfo2 != nil || info1After.ReplicaID == infoBefore.ReplicaID || info1After.ReplicaID != info2After.ReplicaID {
			t.Fatalf("ReplicaID across handles = (h1=%+v/%v, h2=%+v/%v), before=%q", info1After, errInfo1, info2After, errInfo2, infoBefore.ReplicaID)
		}
		if errList1 != nil || len(tickets1After) != 0 {
			t.Fatalf("ws1.ListTickets after reset = (%v, %v), want empty", tickets1After, errList1)
		}
		if !nitpicking.HasCategory(errGet1, nitpicking.ErrCategoryNotFound) {
			t.Fatalf("ws1.GetTicket after reset = %v, want not_found", errGet1)
		}
		if errBundle1 != nil || len(bundle1After.Operations) != 0 {
			t.Fatalf("ws1.CreateBundle after reset = (%+v, %v), want empty", bundle1After, errBundle1)
		}
	})

	t.Run("rejects closed handle with storage_error", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		if err := ws.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}

		// When
		errReset := ws.Reset(t.Context())

		// Then
		if !nitpicking.HasCategory(errReset, nitpicking.ErrCategoryStorage) {
			t.Fatalf("Reset on closed handle = %v, want storage_error", errReset)
		}
	})
}

func TestClose_IdempotentAndRejectsSubsequentCalls(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	store.MkdirAll("/proj")
	if err := app.Init(t.Context(), "/proj", "APP"); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	ws, err := app.Open(t.Context(), "/proj", nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// When
	err1 := ws.Close()
	err2 := ws.Close()
	_, errAfter := ws.WorkspaceInfo(t.Context())

	// Then
	if err1 != nil || err2 != nil {
		t.Fatalf("Close() not idempotent: err1=%v err2=%v", err1, err2)
	}
	if !nitpicking.HasCategory(errAfter, nitpicking.ErrCategoryStorage) {
		t.Fatalf("operation on closed handle = %v, want storage_error", errAfter)
	}
}

func TestOpen_LockContentionTimeoutAndMultiHandleVisibility(t *testing.T) {
	t.Parallel()

	t.Run("lock timeout fails with storage_error", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		timeout := 20 * time.Millisecond
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{LockTimeout: &timeout})
		release := store.AcquireWriteLockForTest("/proj")
		defer release()

		// When
		_, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Blocked", Author: "alice"})

		// Then
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryStorage) {
			t.Fatalf("expected storage_error on lock timeout, got %v", err)
		}
	})

	t.Run("multi-handle writes are immediately visible across handles", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws1 := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		ws2, err := app.Open(t.Context(), "/proj", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open ws2 failed: %v", err)
		}
		defer func() {
			// Best-effort close of secondary test workspace handle.
			_ = ws2.Close()
		}()

		// When
		var wg sync.WaitGroup
		var createdID string
		var createErr error
		wg.Go(func() {
			res, err := ws1.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Cross handle", Author: "alice"})
			createdID = res.Ticket.ID
			createErr = err
		})
		wg.Wait()
		if createErr != nil {
			t.Fatalf("CreateTicket failed: %v", createErr)
		}
		got, getErr := ws2.GetTicket(t.Context(), createdID)

		// Then
		if getErr != nil || got.Title != "Cross handle" {
			t.Fatalf("ws2.GetTicket() = (%+v, %v), want title Cross handle", got, getErr)
		}
	})
}
