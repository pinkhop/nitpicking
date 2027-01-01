package core_test

import (
	"fmt"
	"strings"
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

func TestService_TicketDelete_WithoutChildrenMode_ChildRequirementBeforeClaimConflict(t *testing.T) {
	t.Parallel()

	tokens := map[string]core.OptionalToken{
		"missing token": {},
		"wrong token":   tokenOf("token-wrong"),
	}
	for _, childState := range []crdt.State{crdt.StateOpen, crdt.StateClosed} {
		for tokenName, token := range tokens {
			t.Run(string(childState)+"/"+tokenName, func(t *testing.T) {
				t.Parallel()

				// Given: a claimed parent with a child and no --children mode.
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"},
					seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: childState},
				)
				before := takeSnapshot(t, store)

				// When
				_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
					Shared: human(), TicketID: "APP-aaaaaa", Token: token,
				})

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
				requireSame(t, "reason", "children_mode_required", asRefusal(t, err).Reason)
			})
		}
	}
}

func TestService_TicketDelete_WithChildrenMode_TargetClaimCheckedBeforeDescendantClaims(t *testing.T) {
	t.Parallel()

	modes := []core.ChildrenDeleteMode{core.ChildrenDelete, core.ChildrenDetach}
	tokens := map[string]core.OptionalToken{
		"missing token": {},
		"wrong token":   tokenOf("token-wrong"),
	}
	for _, mode := range modes {
		for tokenName, token := range tokens {
			t.Run(string(mode)+"/"+tokenName, func(t *testing.T) {
				t.Parallel()

				// Given: both the target and its child are claimed.
				const target = "APP-aaaaaa"
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: target, ClaimToken: "token-a"},
					seedTicket{ID: "APP-bbbbbb", Parent: target, ClaimToken: "token-b"},
				)
				before := takeSnapshot(t, store)

				// When
				_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
					Shared: human(), TicketID: target, Children: mode, Token: token,
				})

				// Then
				requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
				refusal := asRefusal(t, err)
				if refusal.Context == nil {
					t.Fatalf("expected refusal context naming %s, got nil", target)
				}
				requireSame(t, "named target", target, refusal.Context.TicketID)
				requireSame(t, "descendant ids", []string(nil), refusal.Context.TicketIDs)
			})
		}
	}
}

func TestService_TicketHistory_RecordsDurableMutationsInOrderAndExcludesClaims(t *testing.T) {
	t.Parallel()

	// Given: a ticket with durable mutations across creation, field updates,
	// labels, relationships, comments, and state transitions, plus local claim activity.
	const target, peer = "APP-aaaaaa", "APP-bbbbbb"
	svc, _ := newSeededWorkspace(t, seedTicket{ID: target}, seedTicket{ID: peer})

	if _, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:      human(),
		TicketID:    target,
		Title:       new("Updated title"),
		Description: new("Detailed body"),
	}); err != nil {
		t.Fatalf("precondition failed: TicketUpdate: %v", err)
	}
	if _, _, _, err := svc.LabelSet(t.Context(), human(), "area:core", target); err != nil {
		t.Fatalf("precondition failed: LabelSet: %v", err)
	}
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
		Shared: human(),
		Source: target,
		Type:   core.RelBlockedBy,
		Target: peer,
	}); err != nil {
		t.Fatalf("precondition failed: RelAdd: %v", err)
	}
	if _, err := svc.CommentAdd(t.Context(), human(), target, "First note"); err != nil {
		t.Fatalf("precondition failed: CommentAdd: %v", err)
	}
	firstClaim, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
		Shared:   human(),
		TicketID: target,
	})
	if err != nil {
		t.Fatalf("precondition failed: first ClaimAcquire: %v", err)
	}
	if _, err := svc.ClaimRelease(t.Context(), human(), target, tokenOf(firstClaim.ClaimToken)); err != nil {
		t.Fatalf("precondition failed: ClaimRelease: %v", err)
	}
	secondClaim, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
		Shared:   human(),
		TicketID: target,
	})
	if err != nil {
		t.Fatalf("precondition failed: second ClaimAcquire: %v", err)
	}
	if _, err := svc.ClaimBreak(t.Context(), human(), target); err != nil {
		t.Fatalf("precondition failed: ClaimBreak: %v", err)
	}
	claimRes, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
		Shared:   human(),
		TicketID: target,
	})
	if err != nil {
		t.Fatalf("precondition failed: third ClaimAcquire: %v", err)
	}
	if _, err := svc.StateDefer(t.Context(), core.StateDeferRequest{
		Shared:   human(),
		TicketID: target,
		Token:    tokenOf(claimRes.ClaimToken),
	}); err != nil {
		t.Fatalf("precondition failed: StateDefer: %v", err)
	}

	// When
	history, err := svc.TicketHistory(t.Context(), human(), target)
	// Then
	if err != nil {
		t.Fatalf("TicketHistory: %v", err)
	}
	wantOps := []crdt.OpType{
		crdt.OpTicketCreate,
		crdt.OpFieldUpdate,
		crdt.OpFieldUpdate,
		crdt.OpLabelSet,
		crdt.OpBlockingSet,
		crdt.OpCommentAdd,
		crdt.OpStateSet,
	}
	if len(history) != len(wantOps) {
		t.Fatalf("expected %d history entries, got %d: %+v", len(wantOps), len(history), history)
	}
	for i, wantOp := range wantOps {
		if history[i].OpType != wantOp {
			t.Fatalf("entry %d: expected op_type %s, got %s", i, wantOp, history[i].OpType)
		}
		if history[i].OpID == "" || history[i].Author == "" {
			t.Fatalf("entry %d: expected non-empty op_id and author, got %+v", i, history[i])
		}
	}
	requireSame(t, "create payload", crdt.HistoryPayload{
		Title:     "Ticket " + target,
		Priority:  crdt.PriorityP2,
		State:     crdt.StateOpen,
		HasParent: true,
	}, history[0].Payload)
	for _, tok := range []string{firstClaim.ClaimToken, secondClaim.ClaimToken, claimRes.ClaimToken} {
		if strings.Contains(fmt.Sprintf("%+v", history), tok) {
			t.Fatalf("history must not leak claim_token %q", tok)
		}
	}
	requireSame(t, "title update payload", crdt.HistoryPayload{
		Field:      crdt.FieldTitle,
		FieldValue: new("Updated title"),
	}, history[1].Payload)
	requireSame(t, "description update payload", crdt.HistoryPayload{
		Field:      crdt.FieldDescription,
		FieldValue: new("Detailed body"),
	}, history[2].Payload)
	requireSame(t, "label_set payload", crdt.HistoryPayload{
		LabelKey:   "area",
		LabelValue: "core",
	}, history[3].Payload)
	requireSame(t, "blocking_set payload", crdt.HistoryPayload{
		TargetID:  peer,
		Direction: "blocked_by",
	}, history[4].Payload)
	if history[5].Payload.CommentID == "" || history[5].Payload.CommentBody != "First note" {
		t.Fatalf("unexpected comment_add payload: %+v", history[5].Payload)
	}
	requireSame(t, "state_set payload", crdt.HistoryPayload{
		State: crdt.StateDeferred,
	}, history[6].Payload)
}

func TestService_TicketHistory_MissingOrDeletedTicket_ReturnsNotFound(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		ticketID string
	}{
		{"missing ticket", "APP-zzzzzz"},
		{"deleted ticket", "APP-dddddd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-dddddd", Deleted: true})
			before := takeSnapshot(t, store)

			// When
			_, err := svc.TicketHistory(t.Context(), human(), tc.ticketID)

			// Then
			requireRefused(t, err, core.CategoryNotFound, before, takeSnapshot(t, store))
		})
	}
}

func TestService_TicketProgress_LeafTicket_ReturnsZeroCounts(t *testing.T) {
	t.Parallel()

	for _, state := range []crdt.State{crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed} {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()

			// Given
			const target = "APP-aaaaaa"
			svc, _ := newSeededWorkspace(t, seedTicket{ID: target, State: state})

			// When
			got, err := svc.TicketProgress(t.Context(), human(), target)
			// Then
			if err != nil {
				t.Fatalf("TicketProgress: %v", err)
			}
			requireSame(t, "leaf progress", core.TicketProgressResult{
				TicketID:          target,
				Open:              0,
				Deferred:          0,
				Closed:            0,
				Total:             0,
				DescendantsClosed: false,
			}, got)
		})
	}
}

func TestService_TicketProgress_MultiLevelHierarchyWithMixedStatesAndDeletedDescendants(t *testing.T) {
	t.Parallel()

	// Given: a 5-level hierarchy with mixed states, deleted descendants, and an unrelated root.
	const (
		root         = "APP-aaaaaa"
		openChild    = "APP-bbbbbb"
		closedChild  = "APP-cccccc"
		deletedChild = "APP-dddddd"
		deletedGrand = "APP-eeeeee"
		defGrand     = "APP-ffffff"
		closedGrand  = "APP-gggggg"
		openGreat    = "APP-hhhhhh"
		closedGreat2 = "APP-jjjjjj"
		unrelated    = "APP-kkkkkk"
	)
	svc, _ := newSeededWorkspace(
		t,
		seedTicket{ID: root},
		seedTicket{ID: openChild, Parent: root, State: crdt.StateOpen},
		seedTicket{ID: closedChild, Parent: root, State: crdt.StateClosed},
		seedTicket{ID: deletedChild, Parent: root, State: crdt.StateOpen, Deleted: true},
		seedTicket{ID: deletedGrand, Parent: deletedChild, State: crdt.StateDeferred, Deleted: true},
		seedTicket{ID: defGrand, Parent: openChild, State: crdt.StateDeferred},
		seedTicket{ID: closedGrand, Parent: closedChild, State: crdt.StateClosed},
		seedTicket{ID: openGreat, Parent: defGrand, State: crdt.StateOpen},
		seedTicket{ID: closedGreat2, Parent: openGreat, State: crdt.StateClosed},
		seedTicket{ID: unrelated, State: crdt.StateOpen},
	)

	// When
	got, err := svc.TicketProgress(t.Context(), human(), root)
	// Then
	if err != nil {
		t.Fatalf("TicketProgress: %v", err)
	}
	requireSame(t, "multi-level progress", core.TicketProgressResult{
		TicketID:          root,
		Open:              2,
		Deferred:          1,
		Closed:            3,
		Total:             6,
		DescendantsClosed: false,
	}, got)
}

func TestService_TicketProgress_AllDescendantsClosed_SetsDescendantsClosedTrue(t *testing.T) {
	t.Parallel()

	// Given: an open parent whose non-deleted descendants are all closed, plus a deleted open child.
	const (
		root         = "APP-aaaaaa"
		closedChild  = "APP-bbbbbb"
		closedGrand  = "APP-cccccc"
		deletedChild = "APP-dddddd"
	)
	svc, _ := newSeededWorkspace(
		t,
		seedTicket{ID: root, State: crdt.StateOpen},
		seedTicket{ID: closedChild, Parent: root, State: crdt.StateClosed},
		seedTicket{ID: closedGrand, Parent: closedChild, State: crdt.StateClosed},
		seedTicket{ID: deletedChild, Parent: root, State: crdt.StateOpen, Deleted: true},
	)

	// When
	got, err := svc.TicketProgress(t.Context(), human(), root)
	// Then
	if err != nil {
		t.Fatalf("TicketProgress: %v", err)
	}
	requireSame(t, "all-closed progress", core.TicketProgressResult{
		TicketID:          root,
		Open:              0,
		Deferred:          0,
		Closed:            2,
		Total:             2,
		DescendantsClosed: true,
	}, got)
}

func TestService_TicketProgress_MissingOrDeletedTicket_ReturnsNotFound(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		ticketID string
	}{
		{"missing ticket", "APP-zzzzzz"},
		{"deleted ticket", "APP-dddddd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-dddddd", Deleted: true})
			before := takeSnapshot(t, store)

			// When
			_, err := svc.TicketProgress(t.Context(), human(), tc.ticketID)

			// Then
			requireRefused(t, err, core.CategoryNotFound, before, takeSnapshot(t, store))
		})
	}
}

func TestService_TicketUpdate_PartialUpdateAndClearsOptionalFields(t *testing.T) {
	t.Parallel()

	// Given: a ticket with populated optional fields and a parent.
	const parent, target = "APP-pppppp", "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: parent}, seedTicket{ID: target, Parent: parent})
	if _, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:             human(),
		TicketID:           target,
		Description:        new("Old description"),
		AcceptanceCriteria: new("Old criteria"),
	}); err != nil {
		t.Fatalf("precondition failed: seed optional fields: %v", err)
	}
	before := takeSnapshot(t, store)

	// When
	res, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:             human(),
		TicketID:           target,
		Title:              new("New title"),
		Description:        new(""),
		AcceptanceCriteria: new(""),
		Priority:           new(crdt.PriorityP0),
		ParentSet:          true,
		Parent:             nil,
	})
	// Then
	if err != nil {
		t.Fatalf("TicketUpdate: %v", err)
	}
	requireSame(t, "changes", core.TicketUpdateResult{
		TicketID: target,
		Changes: []core.FieldChange{
			{Field: crdt.FieldTitle, Value: "New title"},
			{Field: crdt.FieldDescription, Value: "", IsNil: true},
			{Field: crdt.FieldAcceptanceCriteria, Value: "", IsNil: true},
			{Field: crdt.FieldPriority, Value: "P0"},
			{Field: crdt.FieldParent, Value: "cleared", IsNil: true},
		},
	}, res)

	after := takeSnapshot(t, store)
	requireValidHistory(t, after)
	requireClockAdvanced(t, before, after)
	emitted := after.operationsSince(before)
	if len(emitted) != 5 {
		t.Fatalf("expected 5 field_update operations, got %d", len(emitted))
	}
	reduced := crdt.Reduce(after.Operations).Tickets[target]
	if reduced.Title != "New title" || reduced.Description != "" || reduced.AcceptanceCriteria != "" || reduced.Priority != crdt.PriorityP0 || reduced.Parent != nil {
		t.Fatalf("unexpected reduced ticket after update: %+v", reduced)
	}
}

func TestService_TicketUpdate_PartialUpdate_PreservesOmittedPopulatedFields(t *testing.T) {
	t.Parallel()

	// Given: a ticket with non-empty optional fields, non-default priority, and a parent.
	const parent, target = "APP-pppppp", "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: parent}, seedTicket{ID: target, Parent: parent, Priority: crdt.PriorityP1})
	if _, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:             human(),
		TicketID:           target,
		Description:        new("Keep description"),
		AcceptanceCriteria: new("Keep criteria"),
	}); err != nil {
		t.Fatalf("precondition failed: seed optional fields: %v", err)
	}
	before := takeSnapshot(t, store)

	// When
	res, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:   human(),
		TicketID: target,
		Title:    new("Only title changed"),
	})
	// Then
	if err != nil {
		t.Fatalf("TicketUpdate: %v", err)
	}
	requireSame(t, "changes", core.TicketUpdateResult{
		TicketID: target,
		Changes:  []core.FieldChange{{Field: crdt.FieldTitle, Value: "Only title changed"}},
	}, res)

	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(target, opID("create", target), crdt.OpFieldUpdate, crdt.Payload{
			Field: crdt.FieldTitle, FieldValue: new("Only title changed"),
		}),
	}, before, after)
	reduced := crdt.Reduce(after.Operations).Tickets[target]
	if reduced.Title != "Only title changed" ||
		reduced.Description != "Keep description" ||
		reduced.AcceptanceCriteria != "Keep criteria" ||
		reduced.Priority != crdt.PriorityP1 ||
		reduced.Parent == nil || *reduced.Parent != parent {
		t.Fatalf("omitted fields were not preserved: %+v", reduced)
	}
}

func TestService_TicketUpdate_NoOp_EmitsNothingAndDoesNotAdvanceClock(t *testing.T) {
	t.Parallel()

	// Given: a ticket with known field values.
	const parent, target = "APP-pppppp", "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: parent}, seedTicket{ID: target, Parent: parent, Priority: crdt.PriorityP1})
	if _, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:             human(),
		TicketID:           target,
		Description:        new("Keep desc"),
		AcceptanceCriteria: new("Keep ac"),
	}); err != nil {
		t.Fatalf("precondition failed: seed optional fields: %v", err)
	}
	before := takeSnapshot(t, store)

	// When
	res, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:             human(),
		TicketID:           target,
		Title:              new("Ticket " + target),
		Description:        new("Keep desc"),
		AcceptanceCriteria: new("Keep ac"),
		Priority:           new(crdt.PriorityP1),
		ParentSet:          true,
		Parent:             new(parent),
	})
	// Then
	if err != nil {
		t.Fatalf("TicketUpdate: %v", err)
	}
	requireSame(t, "no-op result", core.TicketUpdateResult{TicketID: target}, res)
	requireSame(t, "workspace after no-op", before, takeSnapshot(t, store))
}

func TestService_TicketUpdate_ClaimedTicketWithoutToken_Succeeds(t *testing.T) {
	t.Parallel()

	// Given: an actively claimed ticket.
	const target = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: target, ClaimToken: "secret-token"})
	before := takeSnapshot(t, store)

	// When
	res, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:   human(),
		TicketID: target,
		Title:    new("Edited while claimed"),
	})
	// Then
	if err != nil {
		t.Fatalf("TicketUpdate on claimed ticket: %v", err)
	}
	requireSame(t, "changes", core.TicketUpdateResult{
		TicketID: target,
		Changes:  []core.FieldChange{{Field: crdt.FieldTitle, Value: "Edited while claimed"}},
	}, res)
	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(target, opID("create", target), crdt.OpFieldUpdate, crdt.Payload{
			Field: crdt.FieldTitle, FieldValue: new("Edited while claimed"),
		}),
	}, before, after)
	requireSame(t, "claims preserved", []string{target}, after.claimedIDs())
}

func TestService_TicketUpdate_InvalidInputs_AreRejectedWithoutMutation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		req     core.TicketUpdateRequest
		wantCat core.Category
	}{
		{
			name:    "empty patch",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-aaaaaa"},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "empty title",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-aaaaaa", Title: new("")},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "punctuation-only title",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-aaaaaa", Title: new("---")},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "invalid description control character",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-aaaaaa", Description: new("bad\x00")},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "invalid acceptance criteria control character",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-aaaaaa", AcceptanceCriteria: new("bad\x7f")},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "invalid priority",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-aaaaaa", Priority: new(crdt.Priority("P9"))},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "empty string parent",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-aaaaaa", ParentSet: true, Parent: new("")},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "malformed ticket id",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "not-a-ticket-id", Title: new("Valid")},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "malformed parent id",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-aaaaaa", ParentSet: true, Parent: new("not-a-ticket-id")},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "missing author",
			req:     core.TicketUpdateRequest{Shared: core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir}, TicketID: "APP-aaaaaa", Title: new("Valid")},
			wantCat: core.CategoryValidationError,
		},
		{
			name:    "missing ticket",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-zzzzzz", Title: new("Valid")},
			wantCat: core.CategoryNotFound,
		},
		{
			name:    "deleted ticket",
			req:     core.TicketUpdateRequest{Shared: human(), TicketID: "APP-dddddd", Title: new("Valid")},
			wantCat: core.CategoryNotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa"},
				seedTicket{ID: "APP-dddddd", Deleted: true},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.TicketUpdate(t.Context(), tc.req)

			// Then
			requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
		})
	}
}

func TestService_TicketUpdate_EmptyParent_ModeSpecificDetail(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		mode core.ClientMode
	}{
		{name: "nit mode", mode: core.ModeNit},
		{name: "unspecified mode", mode: core.ModeUnspecified},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			before := takeSnapshot(t, store)
			shared := core.SharedOptions{Mode: tc.mode, Author: "alice", CWD: projectDir}

			// When
			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared:    shared,
				TicketID:  "APP-aaaaaa",
				ParentSet: true,
				Parent:    new(""),
			})

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			refusal := asRefusal(t, err)
			combined := strings.ToLower(refusal.Title + " " + refusal.Detail + " " + refusal.Hint)
			if strings.Contains(combined, "--clear-parent") || strings.Contains(combined, "nitpicking") {
				t.Fatalf("mode %v leaked companion-CLI text: %q", tc.mode, combined)
			}
			if !strings.Contains(strings.ToLower(refusal.Detail), "null") {
				t.Fatalf("expected mode %v detail to mention null, got %q", tc.mode, refusal.Detail)
			}
		})
	}

	t.Run("nitpicking mode", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
		before := takeSnapshot(t, store)

		// When
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared:    human(),
			TicketID:  "APP-aaaaaa",
			ParentSet: true,
			Parent:    new(""),
		})

		// Then
		requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		refusal := asRefusal(t, err)
		if !strings.Contains(refusal.Detail, "--clear-parent") {
			t.Fatalf("expected ModeNitpicking detail to mention --clear-parent, got %q", refusal.Detail)
		}
	})
}

func TestService_TicketHistory_IncludesBranchDismissAndDeletedPeerRelationships(t *testing.T) {
	t.Parallel()

	// Given: a ticket with a ticket-scoped branch_dismiss, a pair-scoped branch_dismiss, and
	// blocking_set/related_set operations referencing a peer that is later deleted.
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-aaaaaa"},
		seedTicket{ID: "APP-bbbbbb"},
	)
	baseOps := seedOperations(
		seedTicket{ID: "APP-aaaaaa"},
		seedTicket{ID: "APP-bbbbbb"},
	)
	opTitle := remoteOperation("APP-aaaaaa", "op-title-1", 10, crdt.OpFieldUpdate, crdt.Payload{
		Field: crdt.FieldTitle, FieldValue: new("Updated"),
	})
	opTitle.CausalParent = new(opID("create", "APP-aaaaaa"))
	opDismissTicket := remoteOperation("APP-aaaaaa", "op-dismiss-t", 11, crdt.OpBranchDismiss, crdt.Payload{})
	opDismissTicket.CausalParent = new(opTitle.OpID)

	opBlock := crdt.Operation{
		OpID: "op-blk-ab", ReplicaID: "remote-replica", HLC: crdt.HLC{PhysicalMS: seedStartMS + 12}, WallTimeMS: seedStartMS + 12,
		Author: "bob", Endpoints: [2]string{"APP-aaaaaa", "APP-bbbbbb"}, OpType: crdt.OpBlockingSet,
		Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
	}
	opDismissPair := crdt.Operation{
		OpID: "op-dismiss-p", CausalParent: new(opBlock.OpID), ReplicaID: "remote-replica",
		HLC: crdt.HLC{PhysicalMS: seedStartMS + 13}, WallTimeMS: seedStartMS + 13,
		Author: "bob", OpType: crdt.OpBranchDismiss, Payload: crdt.Payload{},
	}
	opRel := crdt.Operation{
		OpID: "op-rel-ab", ReplicaID: "remote-replica", HLC: crdt.HLC{PhysicalMS: seedStartMS + 14}, WallTimeMS: seedStartMS + 14,
		Author: "bob", Endpoints: [2]string{"APP-aaaaaa", "APP-bbbbbb"}, OpType: crdt.OpRelatedSet,
		Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
	}
	opDelPeer := remoteOperation("APP-bbbbbb", "op-del-b", 15, crdt.OpTicketDelete, crdt.Payload{
		ObservedLeafOps: []string{opBlock.OpID, opRel.OpID, opID("create", "APP-bbbbbb")},
	})
	opDelPeer.CausalParent = new(opID("create", "APP-bbbbbb"))

	bundleOps := append(baseOps, opTitle, opDismissTicket, opBlock, opDismissPair, opRel, opDelPeer)
	bundlePath := writeBundle(t, store, bundleOps...)
	if _, err := svc.BundleMerge(t.Context(), human(), bundlePath, false, 60); err != nil {
		t.Fatalf("BundleMerge: %v", err)
	}

	// When: TicketHistory runs on APP-aaaaaa via scoped OperationsForTickets.
	hist, err := svc.TicketHistory(t.Context(), human(), "APP-aaaaaa")
	// Then: it matches full crdt.Reduce(allOps).Tickets["APP-aaaaaa"].AuditHistory identically.
	if err != nil {
		t.Fatalf("TicketHistory: %v", err)
	}
	snap := takeSnapshot(t, store)
	want := crdt.Reduce(snap.Operations).Tickets["APP-aaaaaa"].AuditHistory
	requireSame(t, "scoped TicketHistory matches full reduction", want, hist)
	var seenBlock, seenRel bool
	for _, h := range hist {
		if h.OpID == opBlock.OpID {
			seenBlock = true
		}
		if h.OpID == opRel.OpID {
			seenRel = true
		}
	}
	if !seenBlock || !seenRel {
		t.Fatalf("expected deleted-peer blocking_set and related_set in TicketHistory, got %+v", hist)
	}
}
