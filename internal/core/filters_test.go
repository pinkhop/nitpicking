package core_test

import (
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestService_QueryList_ParentExistenceAndEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("missing parent fails with not_found", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

		// When
		_, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:    human(),
			Parent:    "APP-999999",
			ParentSet: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryNotFound {
			t.Fatalf("got category %q, want %q", got, core.CategoryNotFound)
		}
	})

	t.Run("deleted parent fails with not_found", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa", Deleted: true},
			seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"},
		)

		// When
		_, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:    human(),
			Parent:    "APP-aaaaaa",
			ParentSet: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryNotFound {
			t.Fatalf("got category %q, want %q", got, core.CategoryNotFound)
		}
	})

	t.Run("explicitly empty parent fails with validation_error", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

		// When
		_, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:    human(),
			Parent:    "",
			ParentSet: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryValidationError {
			t.Fatalf("got category %q, want %q", got, core.CategoryValidationError)
		}
	})

	t.Run("explicitly empty created-by fails with validation_error", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

		// When
		_, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:       human(),
			CreatedBy:    "",
			CreatedBySet: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryValidationError {
			t.Fatalf("got category %q, want %q", got, core.CategoryValidationError)
		}
	})

	t.Run("parent matches direct non-deleted children strictly even when parent has dangling parent", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-gh0st0", Deleted: true},
			seedTicket{ID: "APP-parent", Parent: "APP-gh0st0"},
			seedTicket{ID: "APP-ch11d0", Parent: "APP-parent"},
			seedTicket{ID: "APP-grand0", Parent: "APP-ch11d0"},
		)

		// When
		got, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:    human(),
			Parent:    "APP-parent",
			ParentSet: true,
		})
		// Then
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}
		requireSame(t, "matched IDs", []string{"APP-ch11d0"}, ticketIDsOf(got))
	})

	t.Run("parent matches direct non-deleted children strictly even when parent is in a parent_cycle", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-cyc00a", Parent: "APP-cyc00b"},
			seedTicket{ID: "APP-cyc00b", Parent: "APP-cyc00a"},
			seedTicket{ID: "APP-ch11d0", Parent: "APP-cyc00a"},
		)

		// When
		got, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:    human(),
			Parent:    "APP-cyc00a",
			ParentSet: true,
		})
		// Then
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}
		requireSame(t, "matched IDs", []string{"APP-ch11d0", "APP-cyc00b"}, ticketIDsOf(got))
	})

	t.Run("parent prefix mismatch fails with prefix_mismatch", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
		sh := human()
		sh.ExplicitPrefix = "APP"

		// When
		_, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:    sh,
			Parent:    "OTH-aaaaaa",
			ParentSet: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryPrefixMismatch {
			t.Fatalf("got category %q, want %q", got, core.CategoryPrefixMismatch)
		}
	})
}

func TestService_Ready_FilterParity(t *testing.T) {
	t.Parallel()

	t.Run("composes parent, ancestors, repeated priorities, labels, and created-by under AND semantics", func(t *testing.T) {
		t.Parallel()

		// Given
		const (
			parentID  = "APP-parent"
			otherRoot = "APP-r00t01"
		)
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: parentID, Priority: crdt.PriorityP1},
			seedTicket{ID: otherRoot, Priority: crdt.PriorityP1, Labels: map[string]string{"team": "core"}},
		)
		alice := core.SharedOptions{Mode: core.ModeNit, Author: "Alice", CWD: projectDir}
		bob := core.SharedOptions{Mode: core.ModeNit, Author: "bob", CWD: projectDir}

		hitP1, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   alice,
			Title:    "Hit P1",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "team", Value: "core"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		hitP2, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   alice,
			Title:    "Hit P2",
			Priority: crdt.PriorityP2,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "team", Value: "core"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   alice,
			Title:    "Wrong priority",
			Priority: crdt.PriorityP4,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "team", Value: "core"}},
		}); err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   bob,
			Title:    "Wrong author",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "team", Value: "core"}},
		}); err != nil {
			t.Fatalf("precondition failed: %v", err)
		}

		req := core.ReadyRequest{
			Shared:       human(),
			Parent:       parentID,
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Priorities:   []string{"p1", "2"},
			Labels:       []string{"team:core"},
			CreatedBy:    "alice",
			CreatedBySet: true,
			OrderBy:      []string{"priority:asc", "ticket_id:asc"},
		}

		// When
		readyList, err := svc.Ready(t.Context(), req)
		if err != nil {
			t.Fatalf("Ready failed: %v", err)
		}
		queryList, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:       req.Shared,
			Parent:       req.Parent,
			ParentSet:    req.ParentSet,
			Ancestors:    req.Ancestors,
			Priorities:   req.Priorities,
			Labels:       req.Labels,
			CreatedBy:    req.CreatedBy,
			CreatedBySet: req.CreatedBySet,
			Ready:        true,
			OrderBy:      req.OrderBy,
		})
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}

		// Then
		requireSame(t, "ready IDs", []string{hitP1.TicketID, hitP2.TicketID}, ticketIDsOf(readyList))
		requireSame(t, "ready matches query list --ready", ticketIDsOf(queryList), ticketIDsOf(readyList))
	})

	t.Run("parent combined with ancestors=none fails with validation_error", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-parent"})

		// When
		_, err := svc.Ready(t.Context(), core.ReadyRequest{
			Shared:    human(),
			Parent:    "APP-parent",
			ParentSet: true,
			Ancestors: []string{"none"},
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryValidationError {
			t.Fatalf("got category %q, want %q", got, core.CategoryValidationError)
		}
	})

	t.Run("missing parent fails with not_found", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

		// When
		_, err := svc.Ready(t.Context(), core.ReadyRequest{
			Shared:    human(),
			Parent:    "APP-999999",
			ParentSet: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryNotFound {
			t.Fatalf("got category %q, want %q", got, core.CategoryNotFound)
		}
	})
}

func TestService_QueryBlocked_FilterParity(t *testing.T) {
	t.Parallel()

	t.Run("filters blocked tickets by parent, ancestors, descendants, priority, claimed, and created-by", func(t *testing.T) {
		t.Parallel()

		// Given
		const (
			blockerID = "APP-b10ck0"
			parentID  = "APP-parent"
		)
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: blockerID},
			seedTicket{ID: parentID},
		)
		alice := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir}
		bob := core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: projectDir}

		target, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   alice,
			Title:    "Blocked parent target",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "area", Value: "api"}},
			Claim:    true,
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: alice,
			Title:  "Grandchild",
			Parent: new(target.TicketID),
		}); err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		other, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   bob,
			Title:    "Blocked unclaimed leaf",
			Priority: crdt.PriorityP3,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "area", Value: "api"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		for _, blockedID := range []string{target.TicketID, other.TicketID} {
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: alice,
				Source: blockerID,
				Type:   "blocks",
				Target: blockedID,
			}); err != nil {
				t.Fatalf("precondition failed: add blocker: %v", err)
			}
		}

		// When
		got, err := svc.QueryBlocked(t.Context(), core.QueryBlockedRequest{
			Shared:       human(),
			Parent:       parentID,
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Descendants:  []string{"some"},
			Priorities:   []string{"P1"},
			Claimed:      true,
			CreatedBy:    "ALICE",
			CreatedBySet: true,
			Labels:       []string{"area:api"},
		})
		// Then
		if err != nil {
			t.Fatalf("QueryBlocked failed: %v", err)
		}
		requireSame(t, "blocked IDs", []string{target.TicketID}, ticketIDsOf(got))
	})

	t.Run("mutually exclusive claimed and unclaimed fails with validation_error", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

		// When
		_, err := svc.QueryBlocked(t.Context(), core.QueryBlockedRequest{
			Shared:    human(),
			Claimed:   true,
			Unclaimed: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryValidationError {
			t.Fatalf("got category %q, want %q", got, core.CategoryValidationError)
		}
	})
}

func TestService_QueryClosable_FilterParity(t *testing.T) {
	t.Parallel()

	t.Run("filters closable parents by parent, ancestors, priority, unclaimed, and created-by", func(t *testing.T) {
		t.Parallel()

		// Given
		const rootID = "APP-r00t00"
		svc, _ := newSeededWorkspace(t, seedTicket{ID: rootID})
		alice := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir}

		closableHit, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   alice,
			Title:    "Closable hit",
			Priority: crdt.PriorityP1,
			Parent:   new(rootID),
			Labels:   []core.LabelPair{{Key: "team", Value: "core"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		childHit, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: alice,
			Title:  "Closed child",
			Parent: new(closableHit.TicketID),
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		if _, err := svc.StateClose(t.Context(), core.StateCloseRequest{
			Shared:        alice,
			TicketID:      childHit.TicketID,
			ClosingReason: "done",
		}); err != nil {
			t.Fatalf("precondition failed: %v", err)
		}

		closableClaimed, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   alice,
			Title:    "Closable claimed",
			Priority: crdt.PriorityP1,
			Parent:   new(rootID),
			Labels:   []core.LabelPair{{Key: "team", Value: "core"}},
			Claim:    true,
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		childClaimed, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: alice,
			Title:  "Closed child 2",
			Parent: new(closableClaimed.TicketID),
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		if _, err := svc.StateClose(t.Context(), core.StateCloseRequest{
			Shared:        alice,
			TicketID:      childClaimed.TicketID,
			ClosingReason: "done",
		}); err != nil {
			t.Fatalf("precondition failed: %v", err)
		}

		// When
		got, err := svc.QueryClosable(t.Context(), core.QueryClosableRequest{
			Shared:       human(),
			Parent:       rootID,
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Priorities:   []string{"P1"},
			Unclaimed:    true,
			CreatedBy:    "alice",
			CreatedBySet: true,
			Labels:       []string{"team:core"},
		})
		// Then
		if err != nil {
			t.Fatalf("QueryClosable failed: %v", err)
		}
		requireSame(t, "closable IDs", []string{closableHit.TicketID}, ticketIDsOf(got))
	})
}

func TestService_QuerySearch_FilterParity(t *testing.T) {
	t.Parallel()

	t.Run("filters search results across all ticket filter dimensions", func(t *testing.T) {
		t.Parallel()

		// Given
		const parentID = "APP-parent"
		svc, _ := newSeededWorkspace(t, seedTicket{ID: parentID})
		alice := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir}
		bob := core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: projectDir}

		hit, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   alice,
			Title:    "Needle alpha",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "env", Value: "prod"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   bob,
			Title:    "Needle beta",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "env", Value: "prod"}},
		}); err != nil {
			t.Fatalf("precondition failed: %v", err)
		}

		// When
		hits, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared:       human(),
			Query:        "Needle",
			States:       []string{"open"},
			Priorities:   []string{"P1"},
			Labels:       []string{"env:prod"},
			Parent:       parentID,
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Descendants:  []string{"none"},
			Unclaimed:    true,
			Ready:        true,
			CreatedBy:    "alice",
			CreatedBySet: true,
		})
		// Then
		if err != nil {
			t.Fatalf("QuerySearch failed: %v", err)
		}
		gotIDs := make([]string, len(hits))
		for i, h := range hits {
			gotIDs[i] = h.Ticket.TicketID
		}
		requireSame(t, "search hit IDs", []string{hit.TicketID}, gotIDs)
	})

	t.Run("missing parent fails with not_found", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

		// When
		_, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared:    human(),
			Query:     "Ticket",
			Parent:    "APP-999999",
			ParentSet: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryNotFound {
			t.Fatalf("got category %q, want %q", got, core.CategoryNotFound)
		}
	})
}

func TestService_CommentSearch_FilterParity(t *testing.T) {
	t.Parallel()

	t.Run("filters comments by owning ticket state, priority, hierarchy, claim, readiness, and created-by alongside comment flags", func(t *testing.T) {
		t.Parallel()

		// Given
		const parentID = "APP-parent"
		svc, _ := newSeededWorkspace(t, seedTicket{ID: parentID})
		alice := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir}
		bob := core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: projectDir}

		hitTicket, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   alice,
			Title:    "Owning ticket",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "team", Value: "core"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		otherTicket, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   bob,
			Title:    "Other ticket",
			Priority: crdt.PriorityP3,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "team", Value: "core"}},
			Claim:    true,
		})
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		hitComment, err := svc.CommentAdd(t.Context(), bob, hitTicket.TicketID, "Shared needle text")
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}
		if _, err := svc.CommentAdd(t.Context(), bob, otherTicket.TicketID, "Shared needle text"); err != nil {
			t.Fatalf("precondition failed: %v", err)
		}

		// When
		matches, err := svc.CommentSearch(t.Context(), core.CommentSearchRequest{
			Shared:        human(),
			Query:         "needle",
			CommentAuthor: "BOB",
			Labels:        []string{"team:core"},
			Parent:        parentID,
			ParentSet:     true,
			Ancestors:     []string{"some"},
			Descendants:   []string{"none"},
			States:        []string{"open"},
			Priorities:    []string{"P1"},
			Unclaimed:     true,
			Ready:         true,
			CreatedBy:     "alice",
			CreatedBySet:  true,
		})
		// Then
		if err != nil {
			t.Fatalf("CommentSearch failed: %v", err)
		}
		if len(matches) != 1 || matches[0].Comment.CommentID != hitComment.CommentID {
			t.Fatalf("expected only %s, got %+v", hitComment.CommentID, matches)
		}
	})

	t.Run("mixed prefixes across ticket and parent fail with prefix_mismatch", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

		// When
		_, err := svc.CommentSearch(t.Context(), core.CommentSearchRequest{
			Shared:    human(),
			Query:     "needle",
			TicketID:  "APP-aaaaaa",
			Parent:    "OTH-bbbbbb",
			ParentSet: true,
		})

		// Then
		if got := asRefusal(t, err).Category; got != core.CategoryPrefixMismatch {
			t.Fatalf("got category %q, want %q", got, core.CategoryPrefixMismatch)
		}
	})
}

func TestService_CommentSearch_EmptyScopeFlagsRejected(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		req  core.CommentSearchRequest
	}{
		{name: "empty ticket", req: core.CommentSearchRequest{Shared: human(), Query: "q", TicketIDSet: true}},
		{name: "empty comment-author", req: core.CommentSearchRequest{Shared: human(), Query: "q", CommentAuthorSet: true}},
		{name: "empty tree", req: core.CommentSearchRequest{Shared: human(), Query: "q", TreeSet: true}},
		{name: "empty related-to", req: core.CommentSearchRequest{Shared: human(), Query: "q", RelatedToSet: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

			// When
			_, err := svc.CommentSearch(t.Context(), tc.req)

			// Then
			if got := asRefusal(t, err).Category; got != core.CategoryValidationError {
				t.Fatalf("got category %q, want %q", got, core.CategoryValidationError)
			}
		})
	}
}

func TestCompileTicketFilter_ValidationRules(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		filter core.TicketFilter
	}{
		{
			name:   "parent combined with ancestors=none",
			filter: core.TicketFilter{Parent: "APP-aaaaaa", ParentSet: true, Ancestors: []string{"none"}},
		},
		{
			name:   "parent combined with root",
			filter: core.TicketFilter{Parent: "APP-aaaaaa", ParentSet: true, Root: true},
		},
		{
			name:   "root combined with ancestors=some",
			filter: core.TicketFilter{Root: true, Ancestors: []string{"some"}},
		},
		{
			name:   "claimed combined with unclaimed",
			filter: core.TicketFilter{Claimed: true, Unclaimed: true},
		},
		{
			name:   "ready combined with not-ready",
			filter: core.TicketFilter{Ready: true, NotReady: true},
		},
		{
			name:   "invalid ancestors value",
			filter: core.TicketFilter{Ancestors: []string{"all"}},
		},
		{
			name:   "duplicate ancestors value",
			filter: core.TicketFilter{Ancestors: []string{"none", "some"}},
		},
		{
			name:   "invalid descendants value",
			filter: core.TicketFilter{Descendants: []string{"yes"}},
		},
		{
			name:   "duplicate descendants value",
			filter: core.TicketFilter{Descendants: []string{"none", "some"}},
		},
		{
			name:   "invalid parent syntax",
			filter: core.TicketFilter{Parent: "not-a-ticket-id", ParentSet: true},
		},
		{
			name:   "explicitly empty parent",
			filter: core.TicketFilter{Parent: "", ParentSet: true},
		},
		{
			name:   "explicitly empty created-by",
			filter: core.TicketFilter{CreatedBy: "", CreatedBySet: true},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, err := core.CompileTicketFilter(tc.filter)

			// Then
			if got := asRefusal(t, err).Category; got != core.CategoryValidationError {
				t.Fatalf("got category %q, want %q", got, core.CategoryValidationError)
			}
		})
	}

	t.Run("parent combined with ancestors=some is accepted as redundant", func(t *testing.T) {
		t.Parallel()

		// When
		compiled, err := core.CompileTicketFilter(core.TicketFilter{
			Parent:    "APP-aaaaaa",
			ParentSet: true,
			Ancestors: []string{"some"},
		})
		// Then
		if err != nil {
			t.Fatalf("expected redundant parent+ancestors=some to succeed, got %v", err)
		}
		requireSame(t, "prefixes", []string{"APP"}, compiled.IDPrefixes())
	})
}

func TestService_DanglingAndCycle_AcrossSearch(t *testing.T) {
	t.Parallel()

	t.Run("query search classifies dangling parent and parent_cycle per NP-e76xdq rules", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-gh0st0", Deleted: true},
			seedTicket{ID: "APP-dang1e", Parent: "APP-gh0st0"},
			seedTicket{ID: "APP-cyc00a", Parent: "APP-cyc00b"},
			seedTicket{ID: "APP-cyc00b", Parent: "APP-cyc00a"},
		)

		// When
		ancestorsNone, err1 := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared:    human(),
			Query:     "Ticket",
			Ancestors: []string{"none"},
		})
		ancestorsSome, err2 := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared:    human(),
			Query:     "Ticket",
			Ancestors: []string{"some"},
		})
		descNone, err3 := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared:      human(),
			Query:       "Ticket",
			Descendants: []string{"none"},
		})
		descSome, err4 := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared:      human(),
			Query:       "Ticket",
			Descendants: []string{"some"},
		})

		// Then
		for _, err := range []error{err1, err2, err3, err4} {
			if err != nil {
				t.Fatalf("QuerySearch failed: %v", err)
			}
		}
		idsOf := func(hits []core.QuerySearchHit) []string {
			out := make([]string, len(hits))
			for i, h := range hits {
				out[i] = h.Ticket.TicketID
			}
			return out
		}
		requireSame(t, "ancestors=none", []string{}, idsOf(ancestorsNone))
		requireSame(t, "ancestors=some", []string{"APP-cyc00a", "APP-cyc00b"}, idsOf(ancestorsSome))
		requireSame(t, "descendants=none", []string{"APP-dang1e"}, idsOf(descNone))
		requireSame(t, "descendants=some", []string{"APP-cyc00a", "APP-cyc00b"}, idsOf(descSome))
	})
}
