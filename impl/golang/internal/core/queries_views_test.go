package core_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestWorkspace_SearchTicketsAndComments_AutoRebuild(t *testing.T) {
	t.Parallel()

	t.Run("SearchTickets excludes comments when IncludeComments is false", func(t *testing.T) {
		t.Parallel()

		// Given
		clk := newSteppingClock(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
		app, store, search := newTestHarness(t, clk, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		t1, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "OAuth login",
			Author: "alice",
			Labels: []nitpicking.Label{{Key: "area", Value: "auth"}},
		})
		if err != nil {
			t.Fatalf("CreateTicket #1 failed: %v", err)
		}
		t2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Unrelated",
			Author: "alice",
			Labels: []nitpicking.Label{{Key: "area", Value: "auth"}},
		})
		if err != nil {
			t.Fatalf("CreateTicket #2 failed: %v", err)
		}
		if _, err := ws.AddComment(t.Context(), t2.Ticket.ID, "Needs oauth review", "Cafe\u0301"); err != nil {
			t.Fatalf("AddComment failed: %v", err)
		}
		// Simulate search index drift/loss before query to verify CORE-CONC-001 / generation recovery.
		if err := search.RebuildIndex(t.Context(), "/proj/.np", -1, nil); err != nil {
			t.Fatalf("RebuildIndex failed: %v", err)
		}

		// When
		noComments, err := ws.SearchTickets(t.Context(), "oauth", nitpicking.SearchTicketsOptions{IncludeComments: false})
		// Then
		if err != nil {
			t.Fatalf("SearchTickets() error = %v", err)
		}
		if len(noComments) != 1 || noComments[0].ID != t1.Ticket.ID {
			t.Fatalf("expected only %s without comments, got %+v", t1.Ticket.ID, noComments)
		}
	})

	t.Run("SearchTickets includes comments when IncludeComments is true", func(t *testing.T) {
		t.Parallel()

		// Given
		clk := newSteppingClock(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
		app, store, search := newTestHarness(t, clk, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "OAuth login",
			Author: "alice",
			Labels: []nitpicking.Label{{Key: "area", Value: "auth"}},
		}); err != nil {
			t.Fatalf("CreateTicket #1 failed: %v", err)
		}
		t2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Unrelated",
			Author: "alice",
			Labels: []nitpicking.Label{{Key: "area", Value: "auth"}},
		})
		if err != nil {
			t.Fatalf("CreateTicket #2 failed: %v", err)
		}
		if _, err := ws.AddComment(t.Context(), t2.Ticket.ID, "Needs oauth review", "Cafe\u0301"); err != nil {
			t.Fatalf("AddComment failed: %v", err)
		}
		if err := search.RebuildIndex(t.Context(), "/proj/.np", -1, nil); err != nil {
			t.Fatalf("RebuildIndex failed: %v", err)
		}

		// When
		withComments, err := ws.SearchTickets(t.Context(), "oauth", nitpicking.SearchTicketsOptions{IncludeComments: true})
		// Then
		if err != nil {
			t.Fatalf("SearchTickets() error = %v", err)
		}
		if len(withComments) != 2 {
			t.Fatalf("expected 2 tickets with comments, got %d", len(withComments))
		}
	})

	t.Run("SearchComments matches Unicode-normalized author filter", func(t *testing.T) {
		t.Parallel()

		// Given
		clk := newSteppingClock(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
		app, store, search := newTestHarness(t, clk, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		t2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Unrelated",
			Author: "alice",
			Labels: []nitpicking.Label{{Key: "area", Value: "auth"}},
		})
		if err != nil {
			t.Fatalf("CreateTicket failed: %v", err)
		}
		if _, err := ws.AddComment(t.Context(), t2.Ticket.ID, "Needs oauth review", "Cafe\u0301"); err != nil {
			t.Fatalf("AddComment failed: %v", err)
		}
		if err := search.RebuildIndex(t.Context(), "/proj/.np", -1, nil); err != nil {
			t.Fatalf("RebuildIndex failed: %v", err)
		}

		// When
		commentHits, err := ws.SearchComments(t.Context(), "oauth", nitpicking.SearchCommentsScope{Author: "CAFÉ"})
		// Then
		if err != nil {
			t.Fatalf("SearchComments() error = %v", err)
		}
		if len(commentHits) != 1 || commentHits[0].TicketID != t2.Ticket.ID {
			t.Fatalf("expected 1 comment hit on %s, got %+v", t2.Ticket.ID, commentHits)
		}
	})
}

func TestWorkspace_ListLabels_GroupsUnicodeEquivalentValues(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "First",
		Author: "alice",
		Labels: []nitpicking.Label{{Key: "env", Value: "Cafe\u0301"}},
	}); err != nil {
		t.Fatalf("CreateTicket #1 failed: %v", err)
	}
	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:        "Second",
		Author:       "alice",
		InitialState: nitpicking.StateDeferred,
		Labels:       []nitpicking.Label{{Key: "Env", Value: "Café"}},
	}); err != nil {
		t.Fatalf("CreateTicket #2 failed: %v", err)
	}

	// When
	labels, err := ws.ListLabels(t.Context())
	// Then
	if err != nil {
		t.Fatalf("ListLabels() error = %v", err)
	}
	want := []nitpicking.LabelSummary{
		{
			Key: "env",
			Values: []nitpicking.LabelValueCount{
				{Value: "Cafe\u0301", Open: 1, Deferred: 1, Closed: 0},
			},
		},
	}
	if diff := cmp.Diff(want, labels); diff != "" {
		t.Fatalf("ListLabels() mismatch (-want +got):\n%s", diff)
	}
}

func TestWorkspace_ListLabels_PartitionsCountsByStateAndOrdersResults(t *testing.T) {
	t.Parallel()

	t.Run("empty workspace returns empty slice", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})

		// When
		labels, err := ws.ListLabels(t.Context())
		// Then
		if err != nil {
			t.Fatalf("ListLabels() error = %v", err)
		}
		if diff := cmp.Diff([]nitpicking.LabelSummary{}, labels); diff != "" {
			t.Fatalf("ListLabels() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("partitions per-state counts excludes deleted tickets and sorts keys and values", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Open ticket",
			Author: "alice",
			Labels: []nitpicking.Label{
				{Key: "Env", Value: "prod"},
				{Key: "Area", Value: "api"},
				{Key: "_Meta", Value: "v1"},
			},
		}); err != nil {
			t.Fatalf("CreateTicket #1 failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:        "Deferred ticket",
			Author:       "alice",
			InitialState: nitpicking.StateDeferred,
			Labels: []nitpicking.Label{
				{Key: "env", Value: "prod"},
				{Key: "area", Value: "web"},
			},
		}); err != nil {
			t.Fatalf("CreateTicket #2 failed: %v", err)
		}
		closedRes, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Closed ticket",
			Author: "alice",
			Labels: []nitpicking.Label{
				{Key: "ENV", Value: "Beta"},
				{Key: "AREA", Value: "api"},
			},
		})
		if err != nil {
			t.Fatalf("CreateTicket #3 failed: %v", err)
		}
		if _, err := ws.TransitionState(t.Context(), closedRes.Ticket.ID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{
			ClosingReason: "done",
		}); err != nil {
			t.Fatalf("TransitionState(closed) failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Tie-break ticket",
			Author: "alice",
			Labels: []nitpicking.Label{{Key: "env", Value: "alpha"}},
		}); err != nil {
			t.Fatalf("CreateTicket #4 failed: %v", err)
		}
		deletedRes, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Deleted ticket",
			Author: "alice",
			Labels: []nitpicking.Label{
				{Key: "env", Value: "dev"},
				{Key: "legacy", Value: "old"},
			},
		})
		if err != nil {
			t.Fatalf("CreateTicket #5 failed: %v", err)
		}
		if _, err := ws.DeleteTicket(t.Context(), deletedRes.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{
			ChildMode: nitpicking.ChildModeDelete,
		}); err != nil {
			t.Fatalf("DeleteTicket failed: %v", err)
		}

		// When
		labels, err := ws.ListLabels(t.Context())
		// Then
		if err != nil {
			t.Fatalf("ListLabels() error = %v", err)
		}
		want := []nitpicking.LabelSummary{
			{
				Key: "_meta",
				Values: []nitpicking.LabelValueCount{
					{Value: "v1", Open: 1, Deferred: 0, Closed: 0},
				},
			},
			{
				Key: "area",
				Values: []nitpicking.LabelValueCount{
					{Value: "api", Open: 1, Deferred: 0, Closed: 1},
					{Value: "web", Open: 0, Deferred: 1, Closed: 0},
				},
			},
			{
				Key: "env",
				Values: []nitpicking.LabelValueCount{
					{Value: "prod", Open: 1, Deferred: 1, Closed: 0},
					{Value: "Beta", Open: 0, Deferred: 0, Closed: 1},
					{Value: "alpha", Open: 1, Deferred: 0, Closed: 0},
				},
			},
		}
		if diff := cmp.Diff(want, labels); diff != "" {
			t.Fatalf("ListLabels() mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestWorkspace_GetTally_ReportsReadyAndBlockedCounts(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	blocker, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Blocker", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket(blocker) failed: %v", err)
	}
	blocked, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Blocked", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket(blocked) failed: %v", err)
	}
	if err := ws.AddRelationship(t.Context(), blocked.Ticket.ID, nitpicking.RelBlockedBy, blocker.Ticket.ID, "alice"); err != nil {
		t.Fatalf("AddRelationship failed: %v", err)
	}

	// When
	tally, err := ws.GetTally(t.Context())
	// Then
	if err != nil {
		t.Fatalf("GetTally() error = %v", err)
	}
	if tally.Total != 2 || tally.Ready != 1 || tally.ReasonsNotReady[nitpicking.ReasonBlocked] != 1 {
		t.Fatalf("unexpected GetTally result: %+v", tally)
	}
}

func TestWorkspace_ListBlocked_ReturnsDirectBlockers(t *testing.T) {
	t.Parallel()

	// Given
	app, store, _ := newTestHarness(t, nil, nil)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
	blocker, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Blocker", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket(blocker) failed: %v", err)
	}
	blocked, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Blocked", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket(blocked) failed: %v", err)
	}
	if err := ws.AddRelationship(t.Context(), blocked.Ticket.ID, nitpicking.RelBlockedBy, blocker.Ticket.ID, "alice"); err != nil {
		t.Fatalf("AddRelationship failed: %v", err)
	}

	// When
	blockedList, err := ws.ListBlocked(t.Context(), nil)
	// Then
	if err != nil {
		t.Fatalf("ListBlocked() error = %v", err)
	}
	if len(blockedList) != 1 || blockedList[0].Ticket.ID != blocked.Ticket.ID {
		t.Fatalf("unexpected ListBlocked result: %+v", blockedList)
	}
	if diff := cmp.Diff([]string{blocker.Ticket.ID}, blockedList[0].DirectBlockerIDs); diff != "" {
		t.Fatalf("DirectBlockerIDs mismatch (-want +got):\n%s", diff)
	}
}

func TestWorkspace_GraphAndHierarchyViews(t *testing.T) {
	t.Parallel()

	t.Run("GetGraph returns nodes and parent edges", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		root, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Root", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket(root) failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "C1", Author: "alice", Parent: &root.Ticket.ID}); err != nil {
			t.Fatalf("CreateTicket(C1) failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "C2", Author: "alice", Parent: &root.Ticket.ID}); err != nil {
			t.Fatalf("CreateTicket(C2) failed: %v", err)
		}

		// When
		graph, err := ws.GetGraph(t.Context())
		// Then
		if err != nil {
			t.Fatalf("GetGraph() error = %v", err)
		}
		if len(graph.Nodes) != 3 || len(graph.Edges) != 2 {
			t.Fatalf("unexpected graph: nodes=%d edges=%d", len(graph.Nodes), len(graph.Edges))
		}
	})

	t.Run("GetRelationshipSummary groups hierarchy members", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		root, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Root", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket(root) failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "C1", Author: "alice", Parent: &root.Ticket.ID}); err != nil {
			t.Fatalf("CreateTicket(C1) failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "C2", Author: "alice", Parent: &root.Ticket.ID}); err != nil {
			t.Fatalf("CreateTicket(C2) failed: %v", err)
		}

		// When
		summary, err := ws.GetRelationshipSummary(t.Context())
		// Then
		if err != nil {
			t.Fatalf("GetRelationshipSummary() error = %v", err)
		}
		if len(summary.Hierarchies) != 1 || len(summary.Hierarchies[0].MemberIDs) != 3 {
			t.Fatalf("unexpected summary hierarchies: %+v", summary.Hierarchies)
		}
	})

	t.Run("GetDescendantProgress tallies open and closed descendants", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		root, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Root", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket(root) failed: %v", err)
		}
		c1, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "C1", Author: "alice", Parent: &root.Ticket.ID})
		if err != nil {
			t.Fatalf("CreateTicket(C1) failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "C2", Author: "alice", Parent: &root.Ticket.ID}); err != nil {
			t.Fatalf("CreateTicket(C2) failed: %v", err)
		}
		if _, err := ws.TransitionState(t.Context(), c1.Ticket.ID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{ClosingReason: "done"}); err != nil {
			t.Fatalf("TransitionState failed: %v", err)
		}

		// When
		prog, err := ws.GetDescendantProgress(t.Context(), root.Ticket.ID)
		// Then
		if err != nil {
			t.Fatalf("GetDescendantProgress() error = %v", err)
		}
		if prog.Total != 2 || prog.Closed != 1 || prog.Open != 1 || prog.DescendantsClosed {
			t.Fatalf("unexpected descendant progress: %+v", prog)
		}
	})

	t.Run("GetTicketTree returns ancestry path from root to target", func(t *testing.T) {
		t.Parallel()

		// Given
		app, store, _ := newTestHarness(t, nil, nil)
		ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})
		root, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Root", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket(root) failed: %v", err)
		}
		c2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "C2", Author: "alice", Parent: &root.Ticket.ID})
		if err != nil {
			t.Fatalf("CreateTicket(C2) failed: %v", err)
		}

		// When
		tree, err := ws.GetTicketTree(t.Context(), c2.Ticket.ID, false)
		// Then
		if err != nil {
			t.Fatalf("GetTicketTree() error = %v", err)
		}
		if diff := cmp.Diff([]string{root.Ticket.ID, c2.Ticket.ID}, tree.AncestryPathIDs); diff != "" {
			t.Fatalf("AncestryPathIDs mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestGetComment_NormalizesAndEnforcesVisibility(t *testing.T) {
	t.Parallel()

	// Given:
	ids := &collidingSuffixIDGen{
		suffixes:        []string{"11010", "22020"},
		commentSuffixes: []string{"00112k", "999999"},
	}
	app, store, _ := newTestHarness(t, nil, ids)
	ws := initAndOpen(t, app, store, "/repo", "APP", nitpicking.OpenOptions{})
	t1, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Active", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket t1 failed: %v", err)
	}
	cmt, err := ws.AddComment(t.Context(), t1.Ticket.ID, "Crockford lookup body", "bob")
	if err != nil {
		t.Fatalf("AddComment t1 failed: %v", err)
	}

	t2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "To delete", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket t2 failed: %v", err)
	}
	delCmt, err := ws.AddComment(t.Context(), t2.Ticket.ID, "Deleted ticket comment", "bob")
	if err != nil {
		t.Fatalf("AddComment t2 failed: %v", err)
	}
	if _, err := ws.DeleteTicket(t.Context(), t2.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{}); err != nil {
		t.Fatalf("DeleteTicket t2 failed: %v", err)
	}

	t.Run("retrieves comment with Crockford normalization", func(t *testing.T) {
		rec, err := ws.GetComment(t.Context(), "APP-iLo10-C0O1l2k")
		if err != nil {
			t.Fatalf("GetComment failed: %v", err)
		}
		if rec.TicketID != t1.Ticket.ID || rec.Comment.ID != cmt.ID || rec.Comment.Body != "Crockford lookup body" {
			t.Fatalf("unexpected record: %+v", rec)
		}
	})

	t.Run("fails with not_found for deleted owning ticket", func(t *testing.T) {
		_, err := ws.GetComment(t.Context(), delCmt.ID)
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryNotFound) {
			t.Fatalf("got err=%v, want not_found", err)
		}
	})

	t.Run("fails with not_found for unknown comment suffix", func(t *testing.T) {
		_, err := ws.GetComment(t.Context(), t1.Ticket.ID+"-c888888")
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryNotFound) {
			t.Fatalf("got err=%v, want not_found", err)
		}
	})

	t.Run("fails with validation_error for malformed comment ID", func(t *testing.T) {
		_, err := ws.GetComment(t.Context(), "OTH-11010-c00112u")
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
			t.Fatalf("got err=%v, want validation_error", err)
		}
	})

	t.Run("fails with prefix_mismatch for other prefix", func(t *testing.T) {
		_, err := ws.GetComment(t.Context(), "OTH-11010-c00112k")
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryPrefixMismatch) {
			t.Fatalf("got err=%v, want prefix_mismatch", err)
		}
	})

	t.Run("fails with storage_error on closed handle", func(t *testing.T) {
		wsClosed, err := app.Open(t.Context(), "/repo/.np", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		_ = wsClosed.Close()
		_, err = wsClosed.GetComment(t.Context(), cmt.ID)
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryStorage) {
			t.Fatalf("got err=%v, want storage_error", err)
		}
	})
}

func TestWorkspace_DefaultTicketOrder_IgnoresCreatedAt(t *testing.T) {
	t.Parallel()

	// Given: tickets with opposing created_at vs canonical ticket_id order (CORE-QUERY-002/003/004/009)
	clk := newSteppingClock(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	ids := &collidingSuffixIDGen{suffixes: []string{
		"r0001", // root (P2)
		"s9001", // sibling P1 older
		"s1001", // sibling P1 newer (focus)
		"c9001", // child P1 older
		"c1001", // child P1 newer
		"b0001", // deferred blocker
		"k9001", // blocked P1 older
		"k1001", // blocked P1 newer
		"p0001", // ready P0 newest
	}}
	app, store, _ := newTestHarness(t, clk, ids)
	ws := initAndOpen(t, app, store, "/proj", "APP", nitpicking.OpenOptions{})

	root, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Root", Priority: nitpicking.PriorityP2, Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket root: %v", err)
	}
	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Older sibling", Priority: nitpicking.PriorityP1, Parent: &root.Ticket.ID, Author: "alice",
	}); err != nil {
		t.Fatalf("CreateTicket s9001: %v", err)
	}
	focus, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Newer sibling focus", Priority: nitpicking.PriorityP1, Parent: &root.Ticket.ID, Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket s1001: %v", err)
	}
	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Older child", Priority: nitpicking.PriorityP1, Parent: &focus.Ticket.ID, Author: "alice",
	}); err != nil {
		t.Fatalf("CreateTicket c9001: %v", err)
	}
	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Newer child", Priority: nitpicking.PriorityP1, Parent: &focus.Ticket.ID, Author: "alice",
	}); err != nil {
		t.Fatalf("CreateTicket c1001: %v", err)
	}
	blocker, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Blocker", Priority: nitpicking.PriorityP3, InitialState: nitpicking.StateDeferred, Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket b0001: %v", err)
	}
	k9, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Older blocked", Priority: nitpicking.PriorityP1, Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket k9001: %v", err)
	}
	k1, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Newer blocked", Priority: nitpicking.PriorityP1, Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket k1001: %v", err)
	}
	if err := ws.AddRelationship(t.Context(), k9.Ticket.ID, nitpicking.RelBlockedBy, blocker.Ticket.ID, "alice"); err != nil {
		t.Fatalf("AddRelationship k9001: %v", err)
	}
	if err := ws.AddRelationship(t.Context(), k1.Ticket.ID, nitpicking.RelBlockedBy, blocker.Ticket.ID, "alice"); err != nil {
		t.Fatalf("AddRelationship k1001: %v", err)
	}
	if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Newest P0", Priority: nitpicking.PriorityP0, Author: "alice",
	}); err != nil {
		t.Fatalf("CreateTicket p0001: %v", err)
	}

	// When
	listed, err := ws.ListTickets(t.Context(), nitpicking.ListTicketsFilter{Priorities: []nitpicking.Priority{nitpicking.PriorityP0, nitpicking.PriorityP1}})
	if err != nil {
		t.Fatalf("ListTickets: %v", err)
	}
	ready, err := ws.ListReady(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListReady: %v", err)
	}
	blocked, err := ws.ListBlocked(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListBlocked: %v", err)
	}
	tree, err := ws.GetTicketTree(t.Context(), focus.Ticket.ID, true)
	if err != nil {
		t.Fatalf("GetTicketTree: %v", err)
	}

	// Then
	listIDs := make([]string, len(listed))
	for i, tk := range listed {
		listIDs[i] = tk.ID
	}
	wantListIDs := []string{"APP-p0001", "APP-c1001", "APP-c9001", "APP-k1001", "APP-k9001", "APP-s1001", "APP-s9001"}
	if diff := cmp.Diff(wantListIDs, listIDs); diff != "" {
		t.Fatalf("ListTickets order mismatch (-want +got):\n%s", diff)
	}

	readyIDs := make([]string, len(ready))
	for i, tk := range ready {
		readyIDs[i] = tk.ID
	}
	wantReadyIDs := []string{"APP-p0001", "APP-c1001", "APP-c9001", "APP-s9001"}
	if diff := cmp.Diff(wantReadyIDs, readyIDs); diff != "" {
		t.Fatalf("ListReady order mismatch (-want +got):\n%s", diff)
	}

	blockedIDs := make([]string, len(blocked))
	for i, b := range blocked {
		blockedIDs[i] = b.Ticket.ID
	}
	wantBlockedIDs := []string{"APP-k1001", "APP-k9001"}
	if diff := cmp.Diff(wantBlockedIDs, blockedIDs); diff != "" {
		t.Fatalf("ListBlocked order mismatch (-want +got):\n%s", diff)
	}

	rootChildren := []string{tree.Root.Children[0].Ticket.ID, tree.Root.Children[1].Ticket.ID}
	if diff := cmp.Diff([]string{"APP-s1001", "APP-s9001"}, rootChildren); diff != "" {
		t.Fatalf("GetTicketTree sibling order mismatch (-want +got):\n%s", diff)
	}
	focusChildren := []string{tree.Root.Children[0].Children[0].Ticket.ID, tree.Root.Children[0].Children[1].Ticket.ID}
	if diff := cmp.Diff([]string{"APP-c1001", "APP-c9001"}, focusChildren); diff != "" {
		t.Fatalf("GetTicketTree child order mismatch (-want +got):\n%s", diff)
	}
}
