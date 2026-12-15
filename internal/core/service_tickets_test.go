package core_test

import (
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestService_TicketDelete_LeafInAnyState_IsDeletedWithItsClaim(t *testing.T) {
	t.Parallel()

	for _, state := range []crdt.State{crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed} {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()

			// Given
			const target, other = "APP-aaaaaa", "APP-bbbbbb"
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: target, State: state, ClaimToken: "token-a"},
				seedTicket{ID: other, ClaimToken: "token-b"},
			)

			// When
			result, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
				Shared: human(), TicketID: target, Token: tokenOf("token-a"),
			})
			// Then
			if err != nil {
				t.Fatalf("TicketDelete: %v", err)
			}
			after := takeSnapshot(t, store)
			requireValidHistory(t, after)
			requireSame(t, "surviving tickets", map[string]crdt.State{other: crdt.StateOpen}, after.states())
			requireSame(t, "claims", []string{other}, after.claimedIDs())
			requireSame(t, "result", core.TicketDeleteResult{
				TicketID:       target,
				DeletedCount:   1,
				TicketOutcomes: []core.TicketDeleteOutcome{{TicketID: target, Outcome: "deleted"}},
			}, result)
		})
	}
}

func TestService_TicketDelete_LeafWithChildrenMode_IgnoresTheMode(t *testing.T) {
	t.Parallel()

	for _, mode := range []core.ChildrenDeleteMode{core.ChildrenDelete, core.ChildrenDetach} {
		t.Run(string(mode), func(t *testing.T) {
			t.Parallel()

			// Given: the only child is already deleted, so the target is a leaf.
			const target, deletedChild = "APP-aaaaaa", "APP-bbbbbb"
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: target},
				seedTicket{ID: deletedChild, Parent: target, Deleted: true},
			)
			before := takeSnapshot(t, store)

			// When
			result, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
				Shared: human(), TicketID: target, Children: mode,
			})
			// Then
			if err != nil {
				t.Fatalf("TicketDelete: %v", err)
			}
			if result.HadChildren || result.DeletedCount != 1 || result.DetachedCount != 0 {
				t.Fatalf("expected one deleted leaf, got %+v", result)
			}
			added := takeSnapshot(t, store).operationsSince(before)
			if len(added) != 1 || added[0].OpType != crdt.OpTicketDelete || added[0].TicketID != target {
				t.Fatalf("expected only the target's ticket_delete, got %+v", added)
			}
		})
	}
}

func TestService_TicketDelete_ChildrenDelete_DeletesTheWholeSubtree(t *testing.T) {
	t.Parallel()

	// Given: the subtree continues below a closed child. IDs sort differently
	// from tree order.
	const (
		target     = "APP-mmmmmm"
		child      = "APP-zzzzzz"
		grandchild = "APP-bbbbbb"
		parent     = "APP-aaaaaa"
		sibling    = "APP-cccccc"
	)
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: parent},
		seedTicket{ID: target, Parent: parent, ClaimToken: "token-m"},
		seedTicket{ID: child, Parent: target, State: crdt.StateClosed},
		seedTicket{ID: grandchild, Parent: child, State: crdt.StateDeferred},
		seedTicket{ID: sibling, Parent: parent, ClaimToken: "token-c"},
	)

	// When
	result, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
		Shared: human(), TicketID: target, Children: core.ChildrenDelete, Token: tokenOf("token-m"),
	})
	// Then
	if err != nil {
		t.Fatalf("TicketDelete: %v", err)
	}
	after := takeSnapshot(t, store)
	requireValidHistory(t, after)
	requireSame(t, "surviving tickets", map[string]crdt.State{parent: crdt.StateOpen, sibling: crdt.StateOpen}, after.states())
	requireSame(t, "claims", []string{sibling}, after.claimedIDs())
	requireSame(t, "result", core.TicketDeleteResult{
		TicketID:     target,
		ChildrenMode: core.ChildrenDelete,
		HadChildren:  true,
		DeletedCount: 3,
		TicketOutcomes: []core.TicketDeleteOutcome{
			{TicketID: target, Outcome: "deleted"},
			{TicketID: grandchild, Outcome: "deleted_descendant"},
			{TicketID: child, Outcome: "deleted_descendant"},
		},
	}, result)
}

func TestService_TicketDelete_ChildrenDetach_KeepsTheChildrenAndTheirClaims(t *testing.T) {
	t.Parallel()

	// Given
	const (
		target       = "APP-mmmmmm"
		claimedChild = "APP-aaaaaa"
		closedChild  = "APP-zzzzzz"
		grandchild   = "APP-bbbbbb"
	)
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: target, ClaimToken: "token-m"},
		seedTicket{ID: claimedChild, Parent: target, ClaimToken: "token-a"},
		seedTicket{ID: closedChild, Parent: target, State: crdt.StateClosed},
		seedTicket{ID: grandchild, Parent: claimedChild},
	)
	before := takeSnapshot(t, store)

	// When
	result, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
		Shared: human(), TicketID: target, Children: core.ChildrenDetach, Token: tokenOf("token-m"),
	})
	// Then
	if err != nil {
		t.Fatalf("TicketDelete: %v", err)
	}
	after := takeSnapshot(t, store)
	requireValidHistory(t, after)
	requireSame(t, "claims", []string{claimedChild}, after.claimedIDs())
	parents := make(map[string]string)
	for ticketID, ticket := range crdt.Reduce(after.Operations).Tickets {
		parents[ticketID] = ""
		if ticket.Parent != nil {
			parents[ticketID] = *ticket.Parent
		}
	}
	requireSame(t, "surviving tickets and their parents", map[string]string{
		claimedChild: "",
		closedChild:  "",
		grandchild:   claimedChild,
	}, parents)
	requireSame(t, "result", core.TicketDeleteResult{
		TicketID:      target,
		ChildrenMode:  core.ChildrenDetach,
		HadChildren:   true,
		DeletedCount:  1,
		DetachedCount: 2,
		TicketOutcomes: []core.TicketDeleteOutcome{
			{TicketID: target, Outcome: "deleted"},
			{TicketID: claimedChild, Outcome: "detached"},
			{TicketID: closedChild, Outcome: "detached"},
		},
	}, result)

	added := after.operationsSince(before)
	if last := added[len(added)-1]; last.OpType != crdt.OpTicketDelete {
		t.Fatalf("expected ticket_delete after every detach, got %s last", last.OpType)
	}
}

func TestService_TicketDelete_RecordsEveryLeafItObserved(t *testing.T) {
	t.Parallel()

	// Given: the target has a title edit, a comment, two concurrent blocking
	// writes, and a relationship. The peer has an edit of its own.
	const target, peer = "APP-aaaaaa", "APP-bbbbbb"
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: target, State: crdt.StateDeferred, Labels: map[string]string{"area": "core"}},
		seedTicket{ID: peer, State: crdt.StateDeferred},
	)
	pairWrite := func(id string, offsetMS uint64, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
		op := remoteOperation("", id, offsetMS, opType, payload)
		op.CausalParent = nil
		op.Endpoints = [2]string{target, peer}
		return op
	}
	appendToWorkspace(
		t, store,
		remoteOperation(target, "title", 20, crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Renamed")}),
		remoteOperation(target, "comment", 21, crdt.OpCommentAdd, crdt.Payload{CommentID: target + "-caaaaaa", CommentBody: "Note"}),
		pairWrite("blocking-loser", 22, crdt.OpBlockingSet, crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB}),
		pairWrite("blocking-winner", 23, crdt.OpBlockingSet, crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA}),
		pairWrite("related", 24, crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedPresent}),
	)
	before := takeSnapshot(t, store)

	// When
	_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: target})
	// Then
	if err != nil {
		t.Fatalf("TicketDelete: %v", err)
	}
	after := takeSnapshot(t, store)
	// The peer must not be written to: the delete is the only operation.
	requireEmitted(t, []crdt.Operation{
		byAlice(target, opID("state", target), crdt.OpTicketDelete, crdt.Payload{ObservedLeafOps: []string{
			"blocking-loser",
			"blocking-winner",
			"comment",
			"related",
			opID("label-area", target),
			opID("state", target),
			"title",
		}}),
	}, before, after)
}

func TestService_TicketDelete_ChildrenDelete_RecordsTheHistoryOfEachTicket(t *testing.T) {
	t.Parallel()

	// Given: the latest state write of both tickets is not their create.
	const target, child = "APP-aaaaaa", "APP-bbbbbb"
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: target, State: crdt.StateDeferred, Labels: map[string]string{"area": "core"}},
		seedTicket{ID: child, Parent: target, State: crdt.StateClosed, Labels: map[string]string{"size": "small"}},
	)
	before := takeSnapshot(t, store)

	// When
	_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: target, Children: core.ChildrenDelete})
	// Then
	if err != nil {
		t.Fatalf("TicketDelete: %v", err)
	}
	requireEmitted(t, []crdt.Operation{
		byAlice(child, opID("state", child), crdt.OpTicketDelete, crdt.Payload{
			ObservedLeafOps: []string{opID("label-size", child), opID("state", child)},
		}),
		byAlice(target, opID("state", target), crdt.OpTicketDelete, crdt.Payload{
			ObservedLeafOps: []string{opID("label-area", target), opID("state", target)},
		}),
	}, before, takeSnapshot(t, store))
}

func TestService_TicketDelete_ChildrenDetach_RecordsTheHistoryOfEachTicket(t *testing.T) {
	t.Parallel()

	// Given: the child was moved under the target after it was created.
	const target, child = "APP-aaaaaa", "APP-bbbbbb"
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: target, State: crdt.StateDeferred, Labels: map[string]string{"area": "core"}},
		seedTicket{ID: child},
	)
	appendToWorkspace(t, store, remoteOperation(child, "reparent", 20, crdt.OpFieldUpdate, crdt.Payload{
		Field: crdt.FieldParent, FieldValue: new(target),
	}))
	before := takeSnapshot(t, store)

	// When
	_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: target, Children: core.ChildrenDetach})
	// Then
	if err != nil {
		t.Fatalf("TicketDelete: %v", err)
	}
	requireEmitted(t, []crdt.Operation{
		byAlice(child, "reparent", crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldParent}),
		byAlice(target, opID("state", target), crdt.OpTicketDelete, crdt.Payload{
			ObservedLeafOps: []string{opID("label-area", target), opID("state", target)},
		}),
	}, before, takeSnapshot(t, store))
}

func TestService_TicketDelete_ClaimedDescendants_BlockTheWholeDelete(t *testing.T) {
	t.Parallel()

	// Given: claims sit on a child, beneath that claimed child, and beneath a
	// closed child. IDs sort differently from tree order.
	const (
		target          = "APP-mmmmmm"
		claimedChild    = "APP-zzzzzz"
		belowClaimed    = "APP-bbbbbb"
		closedChild     = "APP-cccccc"
		belowClosed     = "APP-aaaaaa"
		unclaimedChild  = "APP-dddddd"
		claimedOutsider = "APP-eeeeee"
	)
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: target, ClaimToken: "token-m"},
		seedTicket{ID: claimedChild, Parent: target, ClaimToken: "token-z"},
		seedTicket{ID: belowClaimed, Parent: claimedChild, ClaimToken: "token-b"},
		seedTicket{ID: closedChild, Parent: target, State: crdt.StateClosed},
		seedTicket{ID: belowClosed, Parent: closedChild, State: crdt.StateClosed, ClaimToken: "token-a"},
		seedTicket{ID: unclaimedChild, Parent: target},
		seedTicket{ID: claimedOutsider, ClaimToken: "token-e"},
	)
	before := takeSnapshot(t, store)

	// When
	_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
		Shared: human(), TicketID: target, Children: core.ChildrenDelete, Token: tokenOf("token-m"),
	})

	// Then
	requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
	requireBlockedBy(t, err, belowClosed, belowClaimed, claimedChild)
}

func TestService_TicketDelete_InvalidChildHandling_ChangesNothing(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		target   string
		children core.ChildrenDeleteMode
	}{
		{"parent without a mode", "APP-aaaaaa", core.ChildrenUnset},
		{"parent with an unknown mode", "APP-aaaaaa", "dangling"},
		{"leaf with an unknown mode", "APP-bbbbbb", "dangling"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given: a closed child still needs child handling.
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa"},
				seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed},
				seedTicket{ID: "APP-cccccc", ClaimToken: "token-c"},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
				Shared: human(), TicketID: tc.target, Children: tc.children,
			})

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}
