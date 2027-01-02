package core_test

import (
	"slices"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestService_QueryList_FiltersAndOrdering(t *testing.T) {
	t.Parallel()

	t.Run("combines state, priority, labels, created-by, parent, unclaimed, and ready while excluding deleted", func(t *testing.T) {
		t.Parallel()

		// Given
		const (
			parentID  = "APP-aaaaaa"
			wrongPrio = "APP-eeeeee"
			claimedID = "APP-ffffff"
			otherRoot = "APP-gggggg"
		)
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: parentID, Priority: crdt.PriorityP1},
			seedTicket{ID: wrongPrio, Parent: parentID, Priority: crdt.PriorityP3, Labels: map[string]string{"env": "prod", "team": "core"}},
			seedTicket{ID: claimedID, Parent: parentID, Priority: crdt.PriorityP1, Labels: map[string]string{"env": "prod", "team": "core"}, ClaimToken: "tok-1"},
			seedTicket{ID: otherRoot, Priority: crdt.PriorityP1, Labels: map[string]string{"env": "prod", "team": "core"}},
		)
		bob := core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: projectDir}
		aliceUpper := core.SharedOptions{Mode: core.ModeNitpicking, Author: "Alice", CWD: projectDir}
		created, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   aliceUpper,
			Title:    "Created by Alice",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "env", Value: "prod"}, {Key: "team", Value: "core"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: create alice ticket: %v", err)
		}
		deletedAlice, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   aliceUpper,
			Title:    "Deleted by Alice",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "env", Value: "prod"}, {Key: "team", Value: "core"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: create deleted alice ticket: %v", err)
		}
		if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
			Shared:   aliceUpper,
			TicketID: deletedAlice.TicketID,
		}); err != nil {
			t.Fatalf("precondition failed: delete alice ticket: %v", err)
		}
		if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:   bob,
			Title:    "Created by Bob",
			Priority: crdt.PriorityP1,
			Parent:   new(parentID),
			Labels:   []core.LabelPair{{Key: "env", Value: "prod"}, {Key: "team", Value: "core"}},
		}); err != nil {
			t.Fatalf("precondition failed: create bob ticket: %v", err)
		}

		// When
		got, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:     human(),
			States:     []string{"open"},
			Priorities: []string{"P1"},
			Labels:     []string{"ENV:prod", "TEAM:*"},
			Parent:     parentID,
			Unclaimed:  true,
			Ready:      true,
			CreatedBy:  "ALICE",
		})
		// Then
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}
		requireSame(t, "matched IDs", []string{created.TicketID}, ticketIDsOf(got))
	})

	t.Run("label key is case-insensitive while label value is case-sensitive", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa", Labels: map[string]string{"Env": "Prod"}},
			seedTicket{ID: "APP-bbbbbb", Labels: map[string]string{"env": "prod"}},
		)

		// When
		got, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared: human(),
			Labels: []string{"ENV:Prod"},
		})
		// Then
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}
		requireSame(t, "matched IDs", []string{"APP-aaaaaa"}, ticketIDsOf(got))
	})

	t.Run("root excludes children and dangling-parent tickets", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa"},
			seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"},
			seedTicket{ID: "APP-cccccc", Parent: "APP-zzzzzz"}, // dangling parent
		)

		// When
		got, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared: human(),
			Root:   true,
		})
		// Then
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}
		requireSame(t, "root IDs", []string{"APP-aaaaaa"}, ticketIDsOf(got))
	})

	t.Run("repeated state and priority match any listed value while repeated labels AND together", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa", State: crdt.StateOpen, Priority: crdt.PriorityP0, Labels: map[string]string{"a": "1", "b": "2"}},
			seedTicket{ID: "APP-bbbbbb", State: crdt.StateDeferred, Priority: crdt.PriorityP2, Labels: map[string]string{"a": "1", "b": "2"}},
			seedTicket{ID: "APP-cccccc", State: crdt.StateClosed, Priority: crdt.PriorityP0, Labels: map[string]string{"a": "1", "b": "2"}},
			seedTicket{ID: "APP-dddddd", State: crdt.StateOpen, Priority: crdt.PriorityP0, Labels: map[string]string{"a": "1"}},
		)

		// When
		got, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:     human(),
			States:     []string{"open", "deferred"},
			Priorities: []string{"P0", "P2"},
			Labels:     []string{"a:1", "b:*"},
			OrderBy:    []string{"priority:desc", "ticket_id:asc"},
		})
		// Then
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}
		requireSame(t, "ordered IDs", []string{"APP-bbbbbb", "APP-aaaaaa"}, ticketIDsOf(got))
	})

	t.Run("claimed and not-ready filters", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"},
			seedTicket{ID: "APP-bbbbbb", State: crdt.StateDeferred, ClaimToken: "tok-b"},
			seedTicket{ID: "APP-cccccc"},
		)

		// When
		got, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared:   human(),
			Claimed:  true,
			NotReady: true,
			OrderBy:  []string{"ticket_id:desc"},
		})
		// Then
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}
		requireSame(t, "claimed not-ready IDs", []string{"APP-bbbbbb", "APP-aaaaaa"}, ticketIDsOf(got))
	})

	t.Run("returns empty slice when no tickets match", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", State: crdt.StateOpen})

		// When
		got, err := svc.QueryList(t.Context(), core.QueryListRequest{
			Shared: human(),
			States: []string{"closed"},
		})
		// Then
		if err != nil {
			t.Fatalf("QueryList failed: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("expected 0 results, got %v", ticketIDsOf(got))
		}
	})
}

func TestService_QueryList_HierarchyPresenceFilters(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		ancestors   []string
		descendants []string
		root        bool
		parent      string
		states      []string
		wantIDs     []string
	}{
		{
			name:      "ancestors none selects only absent parent (excludes dangling and cycle)",
			ancestors: []string{"none"},
			wantIDs:   []string{"APP-aaaaaa", "APP-bbbbbb", "APP-gggggg"},
		},
		{
			name:    "root alias matches ancestors none identically",
			root:    true,
			wantIDs: []string{"APP-aaaaaa", "APP-bbbbbb", "APP-gggggg"},
		},
		{
			name:      "ancestors some selects existing non-deleted parent and cycle (excludes dangling)",
			ancestors: []string{"some"},
			wantIDs:   []string{"APP-cccccc", "APP-dddddd", "APP-jjjjjj", "APP-kkkkkk"},
		},
		{
			name:        "descendants none selects tickets with zero non-deleted descendants",
			descendants: []string{"none"},
			wantIDs:     []string{"APP-aaaaaa", "APP-dddddd", "APP-ffffff", "APP-gggggg", "APP-hhhhhh"},
		},
		{
			name:        "descendants some selects tickets with non-deleted descendants including cycle",
			descendants: []string{"some"},
			wantIDs:     []string{"APP-bbbbbb", "APP-cccccc", "APP-jjjjjj", "APP-kkkkkk"},
		},
		{
			name:        "standalone (ancestors none and descendants none)",
			ancestors:   []string{"none"},
			descendants: []string{"none"},
			wantIDs:     []string{"APP-aaaaaa", "APP-gggggg"},
		},
		{
			name:        "top-level container (ancestors none and descendants some)",
			ancestors:   []string{"none"},
			descendants: []string{"some"},
			wantIDs:     []string{"APP-bbbbbb"},
		},
		{
			name:        "nested childless (ancestors some and descendants none)",
			ancestors:   []string{"some"},
			descendants: []string{"none"},
			wantIDs:     []string{"APP-dddddd"},
		},
		{
			name:        "interior container and cycle (ancestors some and descendants some)",
			ancestors:   []string{"some"},
			descendants: []string{"some"},
			wantIDs:     []string{"APP-cccccc", "APP-jjjjjj", "APP-kkkkkk"},
		},
		{
			name:        "parent combined with redundant ancestors some and descendants none",
			parent:      "APP-cccccc",
			ancestors:   []string{"some"},
			descendants: []string{"none"},
			wantIDs:     []string{"APP-dddddd"},
		},
		{
			name:        "composes under AND with state filter",
			ancestors:   []string{"none"},
			descendants: []string{"none"},
			states:      []string{"deferred"},
			wantIDs:     []string{"APP-gggggg"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given:
			// APP-aaaaaa: standalone (open, no parent, no children)
			// APP-bbbbbb: top-level container (no parent, child APP-cccccc)
			// APP-cccccc: interior container (parent APP-bbbbbb, child APP-dddddd)
			// APP-dddddd: nested childless (parent APP-cccccc, no children)
			// APP-eeeeee: deleted ticket (parent of dangling APP-ffffff)
			// APP-ffffff: dangling parent (deleted parent APP-eeeeee, no children)
			// APP-gggggg: standalone deferred whose only former child APP-mmmmmm is deleted
			// APP-hhhhhh: dangling parent (missing parent APP-zzzzzz, no children)
			// APP-mmmmmm: deleted child of APP-gggggg
			// APP-jjjjjj <-> APP-kkkkkk: 2-node parent_cycle
			svc, _ := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa", State: crdt.StateOpen},
				seedTicket{ID: "APP-bbbbbb", State: crdt.StateOpen},
				seedTicket{ID: "APP-cccccc", Parent: "APP-bbbbbb", State: crdt.StateOpen},
				seedTicket{ID: "APP-dddddd", Parent: "APP-cccccc", State: crdt.StateOpen},
				seedTicket{ID: "APP-eeeeee", Deleted: true},
				seedTicket{ID: "APP-ffffff", Parent: "APP-eeeeee", State: crdt.StateOpen},
				seedTicket{ID: "APP-gggggg", State: crdt.StateDeferred},
				seedTicket{ID: "APP-hhhhhh", Parent: "APP-zzzzzz", State: crdt.StateOpen},
				seedTicket{ID: "APP-mmmmmm", Parent: "APP-gggggg", Deleted: true},
				seedTicket{ID: "APP-jjjjjj", Parent: "APP-kkkkkk", State: crdt.StateOpen},
				seedTicket{ID: "APP-kkkkkk", Parent: "APP-jjjjjj", State: crdt.StateOpen},
			)

			// When
			got, err := svc.QueryList(t.Context(), core.QueryListRequest{
				Shared:      human(),
				Ancestors:   tc.ancestors,
				Descendants: tc.descendants,
				Root:        tc.root,
				Parent:      tc.parent,
				States:      tc.states,
				OrderBy:     []string{"ticket_id:asc"},
			})
			// Then
			if err != nil {
				t.Fatalf("QueryList failed: %v", err)
			}
			requireSame(t, "matched IDs", tc.wantIDs, ticketIDsOf(got))
		})
	}
}

func TestService_QueryList_ValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		req  core.QueryListRequest
	}{
		{"parent and root", core.QueryListRequest{Parent: "APP-aaaaaa", Root: true}},
		{"parent and ancestors none", core.QueryListRequest{Parent: "APP-aaaaaa", Ancestors: []string{"none"}}},
		{"root and ancestors none", core.QueryListRequest{Root: true, Ancestors: []string{"none"}}},
		{"root and ancestors some", core.QueryListRequest{Root: true, Ancestors: []string{"some"}}},
		{"invalid ancestors value", core.QueryListRequest{Ancestors: []string{"any"}}},
		{"uppercase ancestors value", core.QueryListRequest{Ancestors: []string{"NONE"}}},
		{"empty ancestors value", core.QueryListRequest{Ancestors: []string{""}}},
		{"duplicate ancestors", core.QueryListRequest{Ancestors: []string{"none", "some"}}},
		{"duplicate identical ancestors", core.QueryListRequest{Ancestors: []string{"none", "none"}}},
		{"invalid descendants value", core.QueryListRequest{Descendants: []string{"all"}}},
		{"uppercase descendants value", core.QueryListRequest{Descendants: []string{"Some"}}},
		{"empty descendants value", core.QueryListRequest{Descendants: []string{""}}},
		{"duplicate descendants", core.QueryListRequest{Descendants: []string{"none", "some"}}},
		{"duplicate identical descendants", core.QueryListRequest{Descendants: []string{"some", "some"}}},
		{"claimed and unclaimed", core.QueryListRequest{Claimed: true, Unclaimed: true}},
		{"ready and not-ready", core.QueryListRequest{Ready: true, NotReady: true}},
		{"invalid state", core.QueryListRequest{States: []string{"bogus"}}},
		{"invalid label", core.QueryListRequest{Labels: []string{"no-colon"}}},
		{"invalid priority", core.QueryListRequest{Priorities: []string{"P9"}}},
		{"invalid order-by", core.QueryListRequest{OrderBy: []string{"unknown:asc"}}},
		{"invalid created-by", core.QueryListRequest{CreatedBy: "bad author with spaces"}},
		{"invalid parent ID", core.QueryListRequest{Parent: "not-an-id"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			before := takeSnapshot(t, store)
			req := tc.req
			req.Shared = human()

			// When
			_, err := svc.QueryList(t.Context(), req)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_QueryBlocked_DirectInheritedAndExclusions(t *testing.T) {
	t.Parallel()

	t.Run("reports direct and ancestor-inherited blockers while excluding resolved and deleted", func(t *testing.T) {
		t.Parallel()

		// Given
		const (
			openBlocker     = "APP-aaaaaa"
			deferredBlocker = "APP-bbbbbb"
			closedBlocker   = "APP-cccccc"
			deletedBlocker  = "APP-dddddd"
			openParent      = "APP-eeeeee"
			childBlocked    = "APP-ffffff"
			deferredTarget  = "APP-gggggg"
			deletedTarget   = "APP-hhhhhh"
			unblockedChild  = "APP-jjjjjj"
		)
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: openBlocker, Priority: crdt.PriorityP0},
			seedTicket{ID: deferredBlocker, State: crdt.StateDeferred},
			seedTicket{ID: closedBlocker, State: crdt.StateClosed},
			seedTicket{ID: deletedBlocker},
			seedTicket{ID: openParent, Priority: crdt.PriorityP1, Labels: map[string]string{"scope": "hit"}},
			seedTicket{ID: childBlocked, Parent: openParent, Priority: crdt.PriorityP2, Labels: map[string]string{"scope": "hit"}},
			seedTicket{ID: deferredTarget, State: crdt.StateDeferred, Labels: map[string]string{"scope": "hit"}},
			seedTicket{ID: deletedTarget, Labels: map[string]string{"scope": "hit"}},
			seedTicket{ID: unblockedChild, Parent: openParent, Labels: map[string]string{"scope": "hit"}},
		)
		// openParent is blocked by openBlocker, ancestorBlocker, closedBlocker, and deletedBlocker.
		// childBlocked is directly blocked by openBlocker and deferredBlocker, and inherits
		// openBlocker and ancestorBlocker from openParent; openBlocker must appear only in DirectBlockerIDs.
		// unblockedChild has no blockers of its own, so only openParent's can put it in the list.
		ancestorBlocker, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: human(),
			Title:  "Ancestor blocker",
		})
		if err != nil {
			t.Fatalf("precondition failed: create ancestor blocker: %v", err)
		}
		for _, rel := range []struct{ src, tgt string }{
			{openParent, openBlocker},
			{openParent, ancestorBlocker.TicketID},
			{openParent, closedBlocker},
			{openParent, deletedBlocker},
			{childBlocked, openBlocker},
			{childBlocked, deferredBlocker},
			{deferredTarget, openBlocker},
			{deletedTarget, openBlocker},
		} {
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(),
				Source: rel.src,
				Type:   core.RelBlockedBy,
				Target: rel.tgt,
			}); err != nil {
				t.Fatalf("precondition failed: rel add %s -> %s: %v", rel.src, rel.tgt, err)
			}
		}
		for _, delID := range []string{deletedBlocker, deletedTarget} {
			if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
				Shared:   human(),
				TicketID: delID,
			}); err != nil {
				t.Fatalf("precondition failed: delete %s: %v", delID, err)
			}
		}

		// When
		got, err := svc.QueryBlocked(t.Context(), core.QueryBlockedRequest{
			Shared:  human(),
			Labels:  []string{"scope:hit"},
			OrderBy: []string{"ticket_id:asc"},
		})
		// Then
		if err != nil {
			t.Fatalf("QueryBlocked failed: %v", err)
		}
		requireSame(t, "blocked ticket IDs", []string{openParent, childBlocked, unblockedChild}, ticketIDsOf(got))

		wantParentDirect := []string{openBlocker, ancestorBlocker.TicketID}
		slices.Sort(wantParentDirect)
		requireSame(t, "parent direct blockers", wantParentDirect, got[0].DirectBlockerIDs)
		requireSame(t, "parent inherited blockers", []string(nil), got[0].InheritedBlockerIDs)

		wantChildDirect := []string{openBlocker, deferredBlocker}
		slices.Sort(wantChildDirect)
		requireSame(t, "child direct blockers", wantChildDirect, got[1].DirectBlockerIDs)
		requireSame(t, "child inherited blockers", []string{ancestorBlocker.TicketID}, got[1].InheritedBlockerIDs)

		requireSame(t, "unblocked child direct blockers", []string(nil), got[2].DirectBlockerIDs)
		requireSame(t, "unblocked child inherited blockers", wantParentDirect, got[2].InheritedBlockerIDs)
	})

	t.Run("returns empty slice when no open tickets are blocked", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa"},
			seedTicket{ID: "APP-bbbbbb", State: crdt.StateClosed},
		)
		if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
			Shared: human(),
			Source: "APP-aaaaaa",
			Type:   core.RelBlockedBy,
			Target: "APP-bbbbbb",
		}); err != nil {
			t.Fatalf("precondition failed: rel add: %v", err)
		}

		// When
		got, err := svc.QueryBlocked(t.Context(), core.QueryBlockedRequest{Shared: human()})
		// Then
		if err != nil {
			t.Fatalf("QueryBlocked failed: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("expected 0 blocked tickets, got %v", ticketIDsOf(got))
		}
	})

	t.Run("rejects invalid label or order-by", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
		before := takeSnapshot(t, store)

		// When
		_, err := svc.QueryBlocked(t.Context(), core.QueryBlockedRequest{Shared: human(), Labels: []string{"bad"}})

		// Then
		requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
	})
}

func TestService_QueryClosable_EligibilityAndExclusions(t *testing.T) {
	t.Parallel()

	t.Run("includes multi-level open parents whose non-deleted descendants are closed and excludes others", func(t *testing.T) {
		t.Parallel()

		// Given
		const (
			closableRoot      = "APP-aaaaaa"
			closableMid       = "APP-bbbbbb"
			closedLeaf        = "APP-cccccc"
			deletedOpenChild  = "APP-dddddd"
			claimedClosable   = "APP-eeeeee"
			claimedClosedLeaf = "APP-ffffff"
			openWithDeferred  = "APP-gggggg"
			deferredChild     = "APP-hhhhhh"
			openWithOpen      = "APP-jjjjjj"
			openChild         = "APP-kkkkkk"
			standaloneLeaf    = "APP-mmmmmm"
			deferredParent    = "APP-nnnnnn"
			closedOfDeferred  = "APP-pppppp"
		)
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: closableRoot, Priority: crdt.PriorityP2, Labels: map[string]string{"area": "ui"}},
			seedTicket{ID: closableMid, Parent: closableRoot, State: crdt.StateClosed},
			seedTicket{ID: closedLeaf, Parent: closableMid, State: crdt.StateClosed},
			seedTicket{ID: deletedOpenChild, Parent: closableRoot, State: crdt.StateOpen, Deleted: true},
			seedTicket{ID: claimedClosable, Priority: crdt.PriorityP0, ClaimToken: "tok-c", Labels: map[string]string{"area": "ui"}},
			seedTicket{ID: claimedClosedLeaf, Parent: claimedClosable, State: crdt.StateClosed},
			seedTicket{ID: openWithDeferred, Labels: map[string]string{"area": "ui"}},
			seedTicket{ID: deferredChild, Parent: openWithDeferred, State: crdt.StateDeferred},
			seedTicket{ID: openWithOpen, Labels: map[string]string{"area": "ui"}},
			seedTicket{ID: openChild, Parent: openWithOpen, State: crdt.StateOpen},
			seedTicket{ID: standaloneLeaf, Labels: map[string]string{"area": "ui"}},
			seedTicket{ID: deferredParent, State: crdt.StateDeferred, Labels: map[string]string{"area": "ui"}},
			seedTicket{ID: closedOfDeferred, Parent: deferredParent, State: crdt.StateClosed},
		)

		// When
		got, err := svc.QueryClosable(t.Context(), core.QueryClosableRequest{
			Shared:  human(),
			Labels:  []string{"area:ui"},
			OrderBy: []string{"priority:asc", "ticket_id:asc"},
		})
		// Then
		if err != nil {
			t.Fatalf("QueryClosable failed: %v", err)
		}
		requireSame(t, "closable parent IDs", []string{claimedClosable, closableRoot}, ticketIDsOf(got))
	})

	t.Run("returns empty slice when no parents are closable", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa"},
			seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateOpen},
		)

		// When
		got, err := svc.QueryClosable(t.Context(), core.QueryClosableRequest{Shared: human()})
		// Then
		if err != nil {
			t.Fatalf("QueryClosable failed: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("expected 0 closable tickets, got %v", ticketIDsOf(got))
		}
	})

	t.Run("rejects invalid order-by", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
		before := takeSnapshot(t, store)

		// When
		_, err := svc.QueryClosable(t.Context(), core.QueryClosableRequest{Shared: human(), OrderBy: []string{"badfield"}})

		// Then
		requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
	})
}

func TestService_QuerySearch_ValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		req  core.QuerySearchRequest
	}{
		{"empty query", core.QuerySearchRequest{Query: ""}},
		{"whitespace-only query", core.QuerySearchRequest{Query: " \t\n "}},
		{"invalid UTF-8", core.QuerySearchRequest{Query: "\xff\xfe"}},
		{"RFC 9839 noncharacter", core.QuerySearchRequest{Query: "\ufdd0"}},
		{"invalid state filter", core.QuerySearchRequest{Query: "needle", States: []string{"invalid"}}},
		{"invalid label filter", core.QuerySearchRequest{Query: "needle", Labels: []string{"badlabel"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			before := takeSnapshot(t, store)
			req := tc.req
			req.Shared = human()

			// When
			_, err := svc.QuerySearch(t.Context(), req)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_QuerySearch_MatchesFallbackAndFilters(t *testing.T) {
	t.Parallel()

	t.Run("unicode61 whole-token and hyphen-delimited matching across title, description, acceptance criteria, and author while excluding deleted and partial substrings", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t)
		byTitle, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: human(),
			Title:  "Fix fragil-token handling",
		})
		if err != nil {
			t.Fatalf("precondition failed: create title ticket: %v", err)
		}
		byDesc, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:      human(),
			Title:       "Other",
			Description: "Contains (fragil) token",
		})
		if err != nil {
			t.Fatalf("precondition failed: create desc ticket: %v", err)
		}
		byAC, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared:             human(),
			Title:              "Other",
			AcceptanceCriteria: "Must pass fragil.check",
		})
		if err != nil {
			t.Fatalf("precondition failed: create ac ticket: %v", err)
		}
		byAuthor, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: core.SharedOptions{Mode: core.ModeNitpicking, Author: "Fragil-Author", CWD: projectDir},
			Title:  "Unrelated",
		})
		if err != nil {
			t.Fatalf("precondition failed: create author ticket: %v", err)
		}
		if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: human(),
			Title:  "Supercalifragilistic",
		}); err != nil {
			t.Fatalf("precondition failed: create partial-word ticket: %v", err)
		}
		deleted, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: human(),
			Title:  "Deleted fragil",
		})
		if err != nil {
			t.Fatalf("precondition failed: create deleted ticket: %v", err)
		}
		if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
			Shared:   human(),
			TicketID: deleted.TicketID,
		}); err != nil {
			t.Fatalf("precondition failed: delete ticket: %v", err)
		}

		// When
		hits, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared: human(),
			Query:  "FRAGIL",
		})
		punctHits, punctErr := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared: human(),
			Query:  "---",
		})

		// Then
		if err != nil {
			t.Fatalf("QuerySearch failed: %v", err)
		}
		if punctErr != nil || len(punctHits) != 0 {
			t.Fatalf("expected empty slice without error for punctuation-only query, got hits=%v err=%v", punctHits, punctErr)
		}
		wantIDs := []string{byTitle.TicketID, byDesc.TicketID, byAC.TicketID, byAuthor.TicketID}
		slices.Sort(wantIDs)
		gotIDs := make([]string, len(hits))
		matchedAuthorByID := make(map[string]bool, len(hits))
		for i, h := range hits {
			gotIDs[i] = h.Ticket.TicketID
			matchedAuthorByID[h.Ticket.TicketID] = h.MatchedAuthor
		}
		slices.Sort(gotIDs)
		requireSame(t, "matched IDs", wantIDs, gotIDs)
		if !matchedAuthorByID[byAuthor.TicketID] {
			t.Fatalf("expected MatchedAuthor=true for %s", byAuthor.TicketID)
		}
		if matchedAuthorByID[byTitle.TicketID] {
			t.Fatalf("expected MatchedAuthor=false for %s", byTitle.TicketID)
		}
	})

	t.Run("include-comments controls comment body and comment author matching", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
		if _, err := svc.CommentAdd(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, Author: "sapphire-author", CWD: projectDir}, "APP-aaaaaa", "Hidden quartz note"); err != nil {
			t.Fatalf("precondition failed: add comment: %v", err)
		}

		// When
		withoutComments, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared:          human(),
			Query:           "quartz",
			IncludeComments: false,
		})
		// Then
		if err != nil {
			t.Fatalf("QuerySearch without comments failed: %v", err)
		}
		if len(withoutComments) != 0 {
			t.Fatalf("expected 0 hits when IncludeComments=false, got %d", len(withoutComments))
		}
	})

	t.Run("include-comments true matches comment body and comment author via unicode61 tokens and hydrates comments", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb"})
		if _, err := svc.CommentAdd(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: projectDir}, "APP-aaaaaa", "Contains quartz-note"); err != nil {
			t.Fatalf("precondition failed: add body comment: %v", err)
		}
		if _, err := svc.CommentAdd(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, Author: "quartz-writer", CWD: projectDir}, "APP-bbbbbb", "Plain note"); err != nil {
			t.Fatalf("precondition failed: add author comment: %v", err)
		}

		// When
		hits, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared:          human(),
			Query:           "quartz",
			IncludeComments: true,
		})
		// Then
		if err != nil {
			t.Fatalf("QuerySearch with comments failed: %v", err)
		}
		requireSame(t, "matched IDs", []string{"APP-aaaaaa", "APP-bbbbbb"}, searchHitIDs(hits))
		for _, h := range hits {
			if len(h.Ticket.Comments) != 1 {
				t.Fatalf("expected hydrated comment on hit %s for excerpt rendering, got %d", h.Ticket.TicketID, len(h.Ticket.Comments))
			}
		}
	})

	t.Run("filters search results by state and label under AND semantics", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t)
		match, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: human(),
			Title:  "Beacon alpha",
			State:  crdt.StateOpen,
			Labels: []core.LabelPair{{Key: "env", Value: "prod"}},
		})
		if err != nil {
			t.Fatalf("precondition failed: create match: %v", err)
		}
		if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: human(),
			Title:  "Beacon beta",
			State:  crdt.StateDeferred,
			Labels: []core.LabelPair{{Key: "env", Value: "prod"}},
		}); err != nil {
			t.Fatalf("precondition failed: create deferred: %v", err)
		}
		if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: human(),
			Title:  "Beacon gamma",
			State:  crdt.StateOpen,
			Labels: []core.LabelPair{{Key: "env", Value: "dev"}},
		}); err != nil {
			t.Fatalf("precondition failed: create wrong label: %v", err)
		}

		// When
		hits, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared: human(),
			Query:  "Beacon",
			States: []string{"open"},
			Labels: []string{"env:prod"},
		})
		// Then
		if err != nil {
			t.Fatalf("QuerySearch failed: %v", err)
		}
		requireSame(t, "filtered search IDs", []string{match.TicketID}, searchHitIDs(hits))
	})

	t.Run("multi-word cross-column query sets MatchedAuthor and hyphenated phrase matches", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t)
		hit, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice-dev", CWD: projectDir},
			Title:  "Fix cache-timeout bug",
		})
		if err != nil {
			t.Fatalf("precondition failed: create ticket: %v", err)
		}

		// When
		crossHits, crossErr := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared: human(),
			Query:  "alice timeout",
		})
		hyphenHits, hyphenErr := svc.QuerySearch(t.Context(), core.QuerySearchRequest{
			Shared: human(),
			Query:  "cache-timeout",
		})

		// Then
		if crossErr != nil || len(crossHits) != 1 || crossHits[0].Ticket.TicketID != hit.TicketID || !crossHits[0].MatchedAuthor {
			t.Fatalf("expected cross-column hit with MatchedAuthor=true, got hits=%+v err=%v", crossHits, crossErr)
		}
		if hyphenErr != nil || len(hyphenHits) != 1 || hyphenHits[0].Ticket.TicketID != hit.TicketID || hyphenHits[0].MatchedAuthor {
			t.Fatalf("expected hyphenated phrase hit with MatchedAuthor=false, got hits=%+v err=%v", hyphenHits, hyphenErr)
		}
	})

	t.Run("impossible ready combinations return empty and preserve NP-ERRORS-004 missing parent precedence", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t,
			seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"},
			seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"},
			seedTicket{ID: "APP-cccccc", State: crdt.StateClosed},
		)

		// When: impossible ready combinations on QueryList and QuerySearch.
		closedReady, err1 := svc.QueryList(t.Context(), core.QueryListRequest{Shared: human(), States: []string{"closed"}, Ready: true})
		claimedReady, err2 := svc.QueryList(t.Context(), core.QueryListRequest{Shared: human(), Claimed: true, Ready: true})
		descReady, err3 := svc.QueryList(t.Context(), core.QueryListRequest{Shared: human(), Descendants: []string{"some"}, Ready: true})
		searchImpossible, err4 := svc.QuerySearch(t.Context(), core.QuerySearchRequest{Shared: human(), Query: "Ticket", States: []string{"closed"}, Ready: true})

		// When: missing --parent combined with impossible ready combination or punctuation-only query.
		_, missListErr := svc.QueryList(t.Context(), core.QueryListRequest{Shared: human(), Parent: "APP-zzzzzz", States: []string{"closed"}, Ready: true})
		_, missSearchErr := svc.QuerySearch(t.Context(), core.QuerySearchRequest{Shared: human(), Query: "---", Parent: "APP-zzzzzz"})

		// Then
		if err1 != nil || len(closedReady) != 0 {
			t.Fatalf("expected empty closed+ready, got %v err=%v", ticketIDsOf(closedReady), err1)
		}
		if err2 != nil || len(claimedReady) != 0 {
			t.Fatalf("expected empty claimed+ready, got %v err=%v", ticketIDsOf(claimedReady), err2)
		}
		if err3 != nil || len(descReady) != 0 {
			t.Fatalf("expected empty descendants=some+ready, got %v err=%v", ticketIDsOf(descReady), err3)
		}
		if err4 != nil || len(searchImpossible) != 0 {
			t.Fatalf("expected empty search closed+ready, got %v err=%v", searchHitIDs(searchImpossible), err4)
		}
		if ref := asRefusal(t, missListErr); ref.Category != core.CategoryNotFound {
			t.Fatalf("expected not_found for missing --parent on impossible ready list, got %v", ref)
		}
		if ref := asRefusal(t, missSearchErr); ref.Category != core.CategoryNotFound {
			t.Fatalf("expected not_found for missing --parent on punctuation-only search, got %v", ref)
		}
	})
}

// TestService_SummaryCommands_CountChildren covers every service method whose views show whether
// a ticket has children, because loading child counts is optional in the code they share.
func TestService_SummaryCommands_CountChildren(t *testing.T) {
	t.Parallel()

	const (
		leaf             = "APP-aaaaaa"
		openParent       = "APP-bbbbbb"
		openChild        = "APP-cccccc"
		mixedParent      = "APP-dddddd"
		mixedOpen        = "APP-eeeeee"
		mixedDeferred    = "APP-ffffff"
		mixedClosed      = "APP-gggggg"
		closableParent   = "APP-hhhhhh"
		closableClosed1  = "APP-jjjjjj"
		closableClosed2  = "APP-kkkkkk"
		deferredParent   = "APP-mmmmmm"
		deferredsClosed  = "APP-nnnnnn"
		closedParent     = "APP-pppppp"
		closedsClosed    = "APP-qqqqqq"
		formerParent     = "APP-rrrrrr"
		deletedChild     = "APP-ssssss"
		grandparent      = "APP-tttttt"
		middle           = "APP-vvvvvv"
		grandchild       = "APP-wwwwww"
		secondGrandchild = "APP-xxxxxx"
	)
	everyTicket := map[string]int{
		leaf: 0, openParent: 1, openChild: 0,
		mixedParent: 3, mixedOpen: 0, mixedDeferred: 0, mixedClosed: 0,
		closableParent: 2, closableClosed1: 0, closableClosed2: 0,
		deferredParent: 1, deferredsClosed: 0,
		closedParent: 1, closedsClosed: 0,
		formerParent: 0,
		grandparent:  1, middle: 2, grandchild: 0, secondGrandchild: 0,
	}
	countViews := func(views []*core.TicketView) map[string]int {
		counts := make(map[string]int, len(views))
		for _, tv := range views {
			counts[tv.TicketID] = tv.ChildCount
		}
		return counts
	}

	cases := []struct {
		name string
		run  func(t *testing.T, svc *core.Service) ([]*core.TicketView, error)
		want map[string]int
	}{
		{
			name: "query list",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				return svc.QueryList(t.Context(), core.QueryListRequest{Shared: human()})
			},
			want: everyTicket,
		},
		{
			name: "query search",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				hits, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{Shared: human(), Query: "Ticket"})
				views := make([]*core.TicketView, len(hits))
				for i, hit := range hits {
					views[i] = hit.Ticket
				}
				return views, err
			},
			want: everyTicket,
		},
		// The next cases match parents but none of their children, whose rows must then be loaded
		// just to be counted. Without an open match, a different load does that.
		{
			name: "query list without the children, open and non-open parents",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				return svc.QueryList(t.Context(), core.QueryListRequest{Shared: human(), CreatedBy: "planner", CreatedBySet: true})
			},
			want: map[string]int{closableParent: 2, deferredParent: 1, closedParent: 1},
		},
		{
			name: "query list without the children, non-open parent only",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				return svc.QueryList(t.Context(), core.QueryListRequest{
					Shared: human(), CreatedBy: "planner", CreatedBySet: true, States: []string{"deferred"},
				})
			},
			want: map[string]int{deferredParent: 1},
		},
		{
			name: "query search without the children, open and non-open parents",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				hits, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{Shared: human(), Query: "planner"})
				views := make([]*core.TicketView, len(hits))
				for i, hit := range hits {
					views[i] = hit.Ticket
				}
				return views, err
			},
			want: map[string]int{closableParent: 2, deferredParent: 1, closedParent: 1},
		},
		{
			name: "query closable",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				return svc.QueryClosable(t.Context(), core.QueryClosableRequest{Shared: human()})
			},
			want: map[string]int{closableParent: 2},
		},
		{
			name: "ready",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				return svc.Ready(t.Context(), core.ReadyRequest{Shared: human()})
			},
			want: map[string]int{leaf: 0, openChild: 0, mixedOpen: 0, formerParent: 0, grandchild: 0, secondGrandchild: 0},
		},
		{
			name: "rel graph with closed tickets",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				graph, err := svc.RelGraph(t.Context(), human(), true)
				return graph.Nodes, err
			},
			want: everyTicket,
		},
		{
			name: "rel graph without closed tickets",
			run: func(t *testing.T, svc *core.Service) ([]*core.TicketView, error) {
				t.Helper()
				graph, err := svc.RelGraph(t.Context(), human(), false)
				return graph.Nodes, err
			},
			want: map[string]int{
				leaf: 0, openParent: 1, openChild: 0, mixedParent: 3, mixedOpen: 0, mixedDeferred: 0,
				closableParent: 2, deferredParent: 1, formerParent: 0,
				grandparent: 1, middle: 2, grandchild: 0, secondGrandchild: 0,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newSeededWorkspace(
				t,
				seedTicket{ID: leaf},
				seedTicket{ID: openParent},
				seedTicket{ID: openChild, Parent: openParent},
				seedTicket{ID: mixedParent},
				seedTicket{ID: mixedOpen, Parent: mixedParent},
				seedTicket{ID: mixedDeferred, Parent: mixedParent, State: crdt.StateDeferred},
				seedTicket{ID: mixedClosed, Parent: mixedParent, State: crdt.StateClosed},
				seedTicket{ID: closableParent, Author: "planner"},
				seedTicket{ID: closableClosed1, Parent: closableParent, State: crdt.StateClosed},
				seedTicket{ID: closableClosed2, Parent: closableParent, State: crdt.StateClosed},
				seedTicket{ID: deferredParent, Author: "planner", State: crdt.StateDeferred},
				seedTicket{ID: deferredsClosed, Parent: deferredParent, State: crdt.StateClosed},
				seedTicket{ID: closedParent, Author: "planner", State: crdt.StateClosed},
				seedTicket{ID: closedsClosed, Parent: closedParent, State: crdt.StateClosed},
				seedTicket{ID: formerParent},
				seedTicket{ID: deletedChild, Parent: formerParent, Deleted: true},
				seedTicket{ID: grandparent},
				seedTicket{ID: middle, Parent: grandparent},
				seedTicket{ID: grandchild, Parent: middle},
				seedTicket{ID: secondGrandchild, Parent: middle},
			)

			// When
			views, err := tc.run(t, svc)
			// Then
			if err != nil {
				t.Fatalf("%s failed: %v", tc.name, err)
			}
			requireSame(t, "child counts", tc.want, countViews(views))
		})
	}
}

func TestService_QueryTally_CountsAndEmptyWorkspace(t *testing.T) {
	t.Parallel()

	t.Run("empty workspace returns zero counts and all 12 reason keys", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t)

		// When
		got, err := svc.QueryTally(t.Context(), human())
		// Then
		if err != nil {
			t.Fatalf("QueryTally failed: %v", err)
		}
		want := core.TallyResult{
			ReasonsNotReady: map[string]int{
				"claimed":              0,
				"blocked":              0,
				"ancestor_blocked":     0,
				"ancestor_closed":      0,
				"ancestor_deferred":    0,
				"ancestor_missing":     0,
				"ancestor_cycle":       0,
				"descendants_open":     0,
				"descendants_deferred": 0,
				"descendants_closed":   0,
				"deferred":             0,
				"closed":               0,
			},
		}
		requireSame(t, "empty tally", want, got)
	})

	t.Run("aggregates states, readiness, claims across states, and reasons_not_ready while excluding deleted", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa"}, // open, ready
			seedTicket{ID: "APP-bbbbbb", ClaimToken: "tok-open"},                           // open, claimed
			seedTicket{ID: "APP-cccccc", State: crdt.StateDeferred, ClaimToken: "tok-def"}, // deferred, claimed
			seedTicket{ID: "APP-dddddd", State: crdt.StateClosed, ClaimToken: "tok-cls"},   // closed, claimed
			seedTicket{ID: "APP-eeeeee"},                                                   // open parent of open child -> descendants_open
			seedTicket{ID: "APP-ffffff", Parent: "APP-eeeeee"},                             // open, ready
			seedTicket{ID: "APP-gggggg", Parent: "APP-zzzzzz"},                             // open, ancestor_missing
			seedTicket{ID: "APP-hhhhhh", Deleted: true, ClaimToken: "tok-del"},             // deleted -> excluded
		)
		// Add a blocking relationship: APP-aaaaaa is blocked by APP-cccccc (deferred -> unresolved).
		if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
			Shared: human(),
			Source: "APP-aaaaaa",
			Type:   core.RelBlockedBy,
			Target: "APP-cccccc",
		}); err != nil {
			t.Fatalf("precondition failed: rel add: %v", err)
		}

		// When
		got, err := svc.QueryTally(t.Context(), human())
		// Then
		if err != nil {
			t.Fatalf("QueryTally failed: %v", err)
		}
		want := core.TallyResult{
			Total:    7,
			Open:     5,
			Deferred: 1,
			Closed:   1,
			Ready:    1, // APP-ffffff only
			Claimed:  3, // open + deferred + closed (deleted excluded)
			ReasonsNotReady: map[string]int{
				"claimed":              1, // open claimed only (APP-bbbbbb)
				"blocked":              1, // APP-aaaaaa
				"ancestor_blocked":     0,
				"ancestor_closed":      0,
				"ancestor_deferred":    0,
				"ancestor_missing":     1, // APP-gggggg
				"ancestor_cycle":       0,
				"descendants_open":     1, // APP-eeeeee
				"descendants_deferred": 0,
				"descendants_closed":   0,
				"deferred":             1, // APP-cccccc
				"closed":               1, // APP-dddddd
			},
		}
		requireSame(t, "populated tally", want, got)
	})

	t.Run("aggregates comments by owning ticket state and excludes deleted tickets", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa", State: crdt.StateOpen},
			seedTicket{ID: "APP-bbbbbb", State: crdt.StateDeferred},
			seedTicket{ID: "APP-cccccc", State: crdt.StateClosed},
			seedTicket{ID: "APP-dddddd", State: crdt.StateOpen}, // no comments
			seedTicket{ID: "APP-eeeeee", State: crdt.StateOpen}, // will be deleted
		)
		addComment := func(tid, body string) {
			t.Helper()
			if _, err := svc.CommentAdd(t.Context(), human(), tid, body); err != nil {
				t.Fatalf("precondition failed: comment add on %s: %v", tid, err)
			}
		}
		addComment("APP-aaaaaa", "open 1")
		addComment("APP-aaaaaa", "open 2")
		addComment("APP-bbbbbb", "deferred 1")
		addComment("APP-cccccc", "closed 1")
		addComment("APP-eeeeee", "deleted 1")
		if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
			Shared:   human(),
			TicketID: "APP-eeeeee",
		}); err != nil {
			t.Fatalf("precondition failed: delete APP-eeeeee: %v", err)
		}

		// When
		got, err := svc.QueryTally(t.Context(), human())
		// Then
		if err != nil {
			t.Fatalf("QueryTally failed: %v", err)
		}
		wantComments := core.TallyComments{
			Total:    4,
			Open:     2,
			Deferred: 1,
			Closed:   1,
		}
		requireSame(t, "comment tally", wantComments, got.Comments)
	})

	t.Run("state transitions move comment counts to the new state", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa", State: crdt.StateOpen},
		)
		for _, body := range []string{"note 1", "note 2"} {
			if _, err := svc.CommentAdd(t.Context(), human(), "APP-aaaaaa", body); err != nil {
				t.Fatalf("precondition failed: comment add: %v", err)
			}
		}

		// When: defer
		if _, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: human(), TicketID: "APP-aaaaaa"}); err != nil {
			t.Fatalf("precondition failed: state defer: %v", err)
		}
		afterDefer, err := svc.QueryTally(t.Context(), human())
		// Then
		if err != nil {
			t.Fatalf("QueryTally after defer failed: %v", err)
		}
		requireSame(t, "comments after defer", core.TallyComments{Total: 2, Open: 0, Deferred: 2, Closed: 0}, afterDefer.Comments)

		// When: undefer
		if _, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), TicketID: "APP-aaaaaa"}); err != nil {
			t.Fatalf("precondition failed: state undefer: %v", err)
		}
		afterUndefer, err := svc.QueryTally(t.Context(), human())
		// Then
		if err != nil {
			t.Fatalf("QueryTally after undefer failed: %v", err)
		}
		requireSame(t, "comments after undefer", core.TallyComments{Total: 2, Open: 2, Deferred: 0, Closed: 0}, afterUndefer.Comments)

		// When: close (appends closing_reason as a comment on the closed ticket)
		if _, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: "APP-aaaaaa", ClosingReason: "Done"}); err != nil {
			t.Fatalf("precondition failed: state close: %v", err)
		}
		afterClose, err := svc.QueryTally(t.Context(), human())
		// Then
		if err != nil {
			t.Fatalf("QueryTally after close failed: %v", err)
		}
		requireSame(t, "comments after close", core.TallyComments{Total: 3, Open: 0, Deferred: 0, Closed: 3}, afterClose.Comments)
	})
}

func ticketIDsOf(views []*core.TicketView) []string {
	ids := make([]string, len(views))
	for i, v := range views {
		ids[i] = v.TicketID
	}
	return ids
}

func searchHitIDs(hits []core.QuerySearchHit) []string {
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.Ticket.TicketID
	}
	return ids
}
