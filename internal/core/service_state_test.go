package core_test

import (
	"slices"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestService_StateClose_RecordsTheStateChangeThenTheReason(t *testing.T) {
	t.Parallel()

	// Given: the latest state write is the deferral, not the create.
	const ticket = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: crdt.StateDeferred})
	before := takeSnapshot(t, store)

	// When
	result, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: ticket, ClosingReason: "Shipped"})
	// Then
	if err != nil {
		t.Fatalf("StateClose: %v", err)
	}
	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(ticket, opID("state", ticket), crdt.OpStateSet, crdt.Payload{State: crdt.StateClosed}),
		byAlice(ticket, opID("create", ticket), crdt.OpCommentAdd, crdt.Payload{
			CommentID: "new-comment", CommentBody: "Shipped", ObservedSlotOps: []string{"new-1"},
		}),
	}, before, after)
	commentID := after.Operations[len(after.Operations)-1].Payload.CommentID
	requireSame(t, "result", core.StateTransitionResult{
		TransitionedIDs:   []string{ticket},
		SkippedClaimedIDs: []string{},
		Items:             []core.StateTransitionItem{{TicketID: ticket, OldState: crdt.StateDeferred, CommentID: commentID}},
	}, result)
}

func TestService_StateClose_WithoutCascade_OpenOrDeferredDescendant_ChangesNothing(t *testing.T) {
	t.Parallel()

	for _, state := range []crdt.State{crdt.StateOpen, crdt.StateDeferred} {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()

			// Given: the descendant sits below a closed child.
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"},
				seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed},
				seedTicket{ID: "APP-cccccc", Parent: "APP-bbbbbb", State: state},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{
				Shared: human(), TicketID: "APP-aaaaaa", ClosingReason: "Done", Token: tokenOf("token-a"),
			})

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_StateClose_WithoutCascade_NonClosedDescendantBeforeClaimConflict(t *testing.T) {
	t.Parallel()

	tokens := map[string]core.OptionalToken{
		"missing token": {},
		"wrong token":   tokenOf("token-wrong"),
	}
	for _, state := range []crdt.State{crdt.StateOpen, crdt.StateDeferred} {
		for tokenName, token := range tokens {
			t.Run(string(state)+"/"+tokenName, func(t *testing.T) {
				t.Parallel()

				// Given: a claimed parent with a non-closed descendant.
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"},
					seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed},
					seedTicket{ID: "APP-cccccc", Parent: "APP-bbbbbb", State: state},
				)
				before := takeSnapshot(t, store)

				// When
				_, err := svc.StateClose(t.Context(), core.StateCloseRequest{
					Shared: human(), TicketID: "APP-aaaaaa", ClosingReason: "Done", Token: token,
				})

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
				requireSame(t, "reason", "non_closed_descendants", asRefusal(t, err).Reason)
			})
		}
	}
}

func TestService_StateClose_WithoutCascade_AllDescendantsClosed_RequiresClaimToken(t *testing.T) {
	t.Parallel()

	tokens := map[string]core.OptionalToken{
		"missing token": {},
		"wrong token":   tokenOf("token-wrong"),
	}
	for tokenName, token := range tokens {
		t.Run(tokenName, func(t *testing.T) {
			t.Parallel()

			// Given: a claimed parent whose descendants are all closed.
			const target = "APP-aaaaaa"
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: target, ClaimToken: "token-a"},
				seedTicket{ID: "APP-bbbbbb", Parent: target, State: crdt.StateClosed},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{
				Shared: human(), TicketID: target, ClosingReason: "Done", Token: token,
			})

			// Then
			requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
			refusal := asRefusal(t, err)
			if refusal.Context == nil {
				t.Fatalf("expected refusal context naming %s, got nil", target)
			}
			requireSame(t, "named target", target, refusal.Context.TicketID)
		})
	}
}

func TestService_StateClose_Cascade_TargetClaimCheckedBeforeDescendantClaims(t *testing.T) {
	t.Parallel()

	tokens := map[string]core.OptionalToken{
		"missing token": {},
		"wrong token":   tokenOf("token-wrong"),
	}
	for tokenName, token := range tokens {
		t.Run(tokenName, func(t *testing.T) {
			t.Parallel()

			// Given: both the target and an open descendant are claimed.
			const target = "APP-aaaaaa"
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: target, ClaimToken: "token-a"},
				seedTicket{ID: "APP-bbbbbb", Parent: target, State: crdt.StateOpen, ClaimToken: "token-b"},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{
				Shared: human(), TicketID: target, ClosingReason: "Done", Cascade: true, Token: token,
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

func TestService_StateClose_WithoutCascade_AllDescendantsClosed_ClosesOnlyTheTarget(t *testing.T) {
	t.Parallel()

	// Given: the deleted open child does not count.
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-aaaaaa"},
		seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed},
		seedTicket{ID: "APP-cccccc", Parent: "APP-aaaaaa", Deleted: true},
	)

	// When
	result, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: "APP-aaaaaa", ClosingReason: "Done"})
	// Then
	if err != nil {
		t.Fatalf("StateClose: %v", err)
	}
	requireSame(t, "transitioned tickets", []string{"APP-aaaaaa"}, result.TransitionedIDs)
	requireSame(t, "state", crdt.StateClosed, takeSnapshot(t, store).states()["APP-aaaaaa"])
}

func TestService_StateClose_Cascade_ClosesEveryOpenAndDeferredDescendant(t *testing.T) {
	t.Parallel()

	// Given: the subtree continues below deferred and closed tickets. A claim on
	// an already closed descendant does not block. IDs sort differently from
	// tree order.
	const (
		target        = "APP-mmmmmm"
		deferredChild = "APP-zzzzzz"
		belowDeferred = "APP-bbbbbb"
		closedChild   = "APP-cccccc"
		belowClosed   = "APP-aaaaaa"
		outsider      = "APP-dddddd"
	)
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: target},
		seedTicket{ID: deferredChild, Parent: target, State: crdt.StateDeferred},
		seedTicket{ID: belowDeferred, Parent: deferredChild},
		seedTicket{ID: closedChild, Parent: target, State: crdt.StateClosed, ClaimToken: "token-c"},
		seedTicket{ID: belowClosed, Parent: closedChild},
		seedTicket{ID: outsider},
	)
	before := takeSnapshot(t, store)

	// When
	result, err := svc.StateClose(t.Context(), core.StateCloseRequest{
		Shared: human(), TicketID: target, ClosingReason: "Cancelled", Cascade: true,
	})
	// Then
	if err != nil {
		t.Fatalf("StateClose: %v", err)
	}
	closed := []string{belowClosed, belowDeferred, target, deferredChild}
	requireSame(t, "transitioned tickets", closed, result.TransitionedIDs)
	requireSame(t, "skipped tickets", []string{}, result.SkippedClaimedIDs)
	after := takeSnapshot(t, store)
	requireValidHistory(t, after)
	requireSame(t, "states", map[string]crdt.State{
		target:        crdt.StateClosed,
		deferredChild: crdt.StateClosed,
		belowDeferred: crdt.StateClosed,
		closedChild:   crdt.StateClosed,
		belowClosed:   crdt.StateClosed,
		outsider:      crdt.StateOpen,
	}, after.states())
	requireSame(t, "claims", []string{closedChild}, after.claimedIDs())

	var reasons []string
	for _, op := range after.operationsSince(before) {
		if op.OpType == crdt.OpCommentAdd {
			reasons = append(reasons, op.TicketID+": "+op.Payload.CommentBody)
		}
	}
	requireSame(t, "closing comments", []string{
		belowClosed + ": Cancelled",
		belowDeferred + ": Cancelled",
		target + ": Cancelled",
		deferredChild + ": Cancelled",
	}, reasons)
}

func TestService_StateClose_Cascade_ClaimedDescendants_BlockTheWholeClose(t *testing.T) {
	t.Parallel()

	// Given: claims sit beneath a claimed child and beneath a closed child. The
	// claim on the closed child itself is not a reason to refuse.
	const (
		target       = "APP-mmmmmm"
		claimedChild = "APP-zzzzzz"
		belowClaimed = "APP-bbbbbb"
		closedChild  = "APP-cccccc"
		belowClosed  = "APP-aaaaaa"
		unclaimed    = "APP-dddddd"
	)
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: target, ClaimToken: "token-m"},
		seedTicket{ID: claimedChild, Parent: target, ClaimToken: "token-z"},
		seedTicket{ID: belowClaimed, Parent: claimedChild, State: crdt.StateDeferred, ClaimToken: "token-b"},
		seedTicket{ID: closedChild, Parent: target, State: crdt.StateClosed, ClaimToken: "token-c"},
		seedTicket{ID: belowClosed, Parent: closedChild, ClaimToken: "token-a"},
		seedTicket{ID: unclaimed, Parent: target},
	)
	before := takeSnapshot(t, store)

	// When
	_, err := svc.StateClose(t.Context(), core.StateCloseRequest{
		Shared: human(), TicketID: target, ClosingReason: "Done", Cascade: true, Token: tokenOf("token-m"),
	})

	// Then
	requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
	requireBlockedBy(t, err, belowClosed, belowClaimed, claimedChild)
}

func TestService_StateClose_InvalidReason_ChangesNothing(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
	before := takeSnapshot(t, store)

	// When
	_, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: "APP-aaaaaa", Token: tokenOf("token-a")})

	// Then
	requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
}

// transitionOptions are the options shared by close, defer, and undefer.
type transitionOptions struct {
	Token       core.OptionalToken
	RetainClaim bool
	Cascade     bool
}

// transitions are the three single-ticket state commands.
var transitions = []struct {
	name     string
	from     crdt.State
	to       crdt.State
	rejected []crdt.State
	run      func(t *testing.T, svc *core.Service, ticketID string, options transitionOptions) error
}{
	{
		"close", crdt.StateOpen, crdt.StateClosed,
		[]crdt.State{crdt.StateClosed},
		func(t *testing.T, svc *core.Service, ticketID string, options transitionOptions) error {
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{
				Shared: human(), TicketID: ticketID, ClosingReason: "Done",
				Token: options.Token, RetainClaim: options.RetainClaim, Cascade: options.Cascade,
			})
			return err
		},
	},
	{
		"defer", crdt.StateOpen, crdt.StateDeferred,
		[]crdt.State{crdt.StateDeferred, crdt.StateClosed},
		func(t *testing.T, svc *core.Service, ticketID string, options transitionOptions) error {
			_, err := svc.StateDefer(t.Context(), core.StateDeferRequest{
				Shared: human(), TicketID: ticketID,
				Token: options.Token, RetainClaim: options.RetainClaim, Cascade: options.Cascade,
			})
			return err
		},
	},
	{
		"undefer", crdt.StateDeferred, crdt.StateOpen,
		[]crdt.State{crdt.StateOpen, crdt.StateClosed},
		func(t *testing.T, svc *core.Service, ticketID string, options transitionOptions) error {
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{
				Shared: human(), TicketID: ticketID,
				Token: options.Token, RetainClaim: options.RetainClaim, RetainClaimSet: options.RetainClaim, Cascade: options.Cascade,
			})
			return err
		},
	},
}

// cascadeNames labels subtests that run with and without --cascade.
var cascadeNames = map[bool]string{false: "without cascade", true: "with cascade"}

func TestService_StateTransition_RetainClaim_KeepsTheClaim(t *testing.T) {
	t.Parallel()

	for _, transition := range transitions {
		for cascade, name := range cascadeNames {
			t.Run(transition.name+"/"+name, func(t *testing.T) {
				t.Parallel()

				// Given
				const ticket = "APP-aaaaaa"
				svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: transition.from, ClaimToken: "token-a"})
				before := takeSnapshot(t, store)

				// When
				err := transition.run(t, svc, ticket, transitionOptions{Token: tokenOf("token-a"), RetainClaim: true, Cascade: cascade})
				// Then
				if err != nil {
					t.Fatalf("expected the transition to succeed, got %v", err)
				}
				after := takeSnapshot(t, store)
				requireSame(t, "states", map[string]crdt.State{ticket: transition.to}, after.states())
				requireSame(t, "claims", before.Claims, after.Claims)
			})
		}
	}
}

func TestService_StateTransition_RetainClaimOnAnUnclaimedTicket_ChangesNothing(t *testing.T) {
	t.Parallel()

	// A validation error is reported even when an unexpected token is also given.
	tokens := map[string]core.OptionalToken{"no token": {}, "unexpected token": tokenOf("token-a")}
	for _, transition := range transitions {
		for tokenName, token := range tokens {
			for cascade, name := range cascadeNames {
				t.Run(transition.name+"/"+tokenName+"/"+name, func(t *testing.T) {
					t.Parallel()

					// Given
					const ticket = "APP-aaaaaa"
					svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: transition.from}, seedTicket{ID: "APP-bbbbbb", ClaimToken: "token-b"})
					before := takeSnapshot(t, store)

					// When
					err := transition.run(t, svc, ticket, transitionOptions{Token: token, RetainClaim: true, Cascade: cascade})

					// Then
					requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
				})
			}
		}
	}
}

func TestService_StateTransition_FromAStateItDoesNotAccept_ChangesNothing(t *testing.T) {
	t.Parallel()

	for _, transition := range transitions {
		for _, state := range transition.rejected {
			t.Run(transition.name+"/from "+string(state), func(t *testing.T) {
				t.Parallel()

				// Given
				const ticket = "APP-aaaaaa"
				svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: state, ClaimToken: "token-a"})
				before := takeSnapshot(t, store)

				// When
				err := transition.run(t, svc, ticket, transitionOptions{Token: tokenOf("token-a")})

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}
	}
}

func TestService_OperationWritingCommand_WithoutAValidAuthor_ChangesNothing(t *testing.T) {
	t.Parallel()

	commands := map[string]func(t *testing.T, svc *core.Service, shared core.SharedOptions) error{
		"ticket delete": func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: shared, TicketID: "APP-cccccc"})
			return err
		},
		"state close": func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: shared, TicketID: "APP-aaaaaa", ClosingReason: "Done"})
			return err
		},
		"state close-completed": func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: shared, ClosingReason: "Done"})
			return err
		},
		"state close-completed dry run": func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: shared, ClosingReason: "Done", DryRun: true})
			return err
		},
		"state defer": func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: shared, TicketID: "APP-aaaaaa"})
			return err
		},
		"state undefer": func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: shared, TicketID: "APP-cccccc"})
			return err
		},
		"state undefer by label": func(t *testing.T, svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: shared, Labels: []string{"batch:one"}})
			return err
		},
	}
	authors := map[string]string{"missing": "", "invalid": "two\nlines"}
	for name, run := range commands {
		for kind, author := range authors {
			t.Run(name+"/"+kind, func(t *testing.T) {
				t.Parallel()

				// Given: the command would otherwise succeed and write operations.
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa"},
					seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed},
					seedTicket{ID: "APP-cccccc", State: crdt.StateDeferred, Labels: map[string]string{"batch": "one"}},
					seedTicket{ID: "APP-dddddd", ClaimToken: "token-d"},
				)
				before := takeSnapshot(t, store)
				shared := human()
				shared.Author = author

				// When
				err := run(t, svc, shared)

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}
	}
}

// cascades are the two commands that move a ticket and the matching part of its
// subtree from one state to another.
var cascades = []struct {
	name  string
	from  crdt.State
	to    crdt.State
	other crdt.State // The non-closed state that stops the descent.
	run   func(t *testing.T, svc *core.Service, ticketID string, token core.OptionalToken, onClaimed core.OnClaimedMode) (core.StateTransitionResult, error)
}{
	{
		"defer", crdt.StateOpen, crdt.StateDeferred, crdt.StateDeferred,
		func(t *testing.T, svc *core.Service, ticketID string, token core.OptionalToken, onClaimed core.OnClaimedMode) (core.StateTransitionResult, error) {
			return svc.StateDefer(t.Context(), core.StateDeferRequest{
				Shared: human(), TicketID: ticketID, Token: token, Cascade: true, OnClaimed: onClaimed, OnClaimedSet: onClaimed != "",
			})
		},
	},
	{
		"undefer", crdt.StateDeferred, crdt.StateOpen, crdt.StateOpen,
		func(t *testing.T, svc *core.Service, ticketID string, token core.OptionalToken, onClaimed core.OnClaimedMode) (core.StateTransitionResult, error) {
			return svc.StateUndefer(t.Context(), core.StateUndeferRequest{
				Shared: human(), TicketID: ticketID, Token: token, Cascade: true, OnClaimed: onClaimed, OnClaimedSet: onClaimed != "",
			})
		},
	},
}

func TestService_Cascade_StopsBelowAChildInADifferentState(t *testing.T) {
	t.Parallel()

	for _, cascade := range cascades {
		t.Run(cascade.name, func(t *testing.T) {
			t.Parallel()

			// Given: tickets below the two stopping points match the source state,
			// and one is claimed. They must be neither moved nor reported. IDs sort
			// differently from tree order.
			const (
				target      = "APP-mmmmmm"
				child       = "APP-zzzzzz"
				grandchild  = "APP-bbbbbb"
				otherState  = "APP-cccccc"
				belowOther  = "APP-aaaaaa"
				closedChild = "APP-dddddd"
				belowClosed = "APP-eeeeee"
			)
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: target, State: cascade.from, ClaimToken: "token-m"},
				seedTicket{ID: child, Parent: target, State: cascade.from},
				seedTicket{ID: grandchild, Parent: child, State: cascade.from},
				seedTicket{ID: otherState, Parent: target, State: cascade.other},
				seedTicket{ID: belowOther, Parent: otherState, State: cascade.from, ClaimToken: "token-a"},
				seedTicket{ID: closedChild, Parent: target, State: crdt.StateClosed},
				seedTicket{ID: belowClosed, Parent: closedChild, State: cascade.from},
			)

			// When
			result, err := cascade.run(t, svc, target, tokenOf("token-m"), "")
			// Then
			if err != nil {
				t.Fatalf("expected the cascade to succeed, got %v", err)
			}
			requireSame(t, "result", core.StateTransitionResult{
				TransitionedIDs:   []string{grandchild, target, child},
				SkippedClaimedIDs: []string{},
			}, result)
			after := takeSnapshot(t, store)
			requireValidHistory(t, after)
			requireSame(t, "states", map[string]crdt.State{
				target:      cascade.to,
				child:       cascade.to,
				grandchild:  cascade.to,
				otherState:  cascade.other,
				belowOther:  cascade.from,
				closedChild: crdt.StateClosed,
				belowClosed: cascade.from,
			}, after.states())
			requireSame(t, "claims", []string{belowOther}, after.claimedIDs())
		})
	}
}

func TestService_Cascade_OnClaimedFail_ReportsEveryClaimedDescendantAndChangesNothing(t *testing.T) {
	t.Parallel()

	for _, cascade := range cascades {
		for _, mode := range []core.OnClaimedMode{"", core.OnClaimedFail} {
			t.Run(cascade.name+"/mode "+string(mode), func(t *testing.T) {
				t.Parallel()

				// Given: one claim sits beneath another, and one sits beneath a
				// ticket in a different state, where the cascade does not reach.
				const (
					target       = "APP-mmmmmm"
					claimedChild = "APP-zzzzzz"
					belowClaimed = "APP-bbbbbb"
					unclaimed    = "APP-cccccc"
					otherState   = "APP-dddddd"
					belowOther   = "APP-aaaaaa"
				)
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: target, State: cascade.from, ClaimToken: "token-m"},
					seedTicket{ID: claimedChild, Parent: target, State: cascade.from, ClaimToken: "token-z"},
					seedTicket{ID: belowClaimed, Parent: claimedChild, State: cascade.from, ClaimToken: "token-b"},
					seedTicket{ID: unclaimed, Parent: target, State: cascade.from},
					seedTicket{ID: otherState, Parent: target, State: cascade.other},
					seedTicket{ID: belowOther, Parent: otherState, State: cascade.from, ClaimToken: "token-a"},
				)
				before := takeSnapshot(t, store)

				// When
				_, err := cascade.run(t, svc, target, tokenOf("token-m"), mode)

				// Then
				requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
				requireBlockedBy(t, err, belowClaimed, claimedChild)
			})
		}
	}
}

func TestService_Cascade_OnClaimedSkip_LeavesClaimedDescendantsAndEverythingBelowThem(t *testing.T) {
	t.Parallel()

	for _, cascade := range cascades {
		t.Run(cascade.name, func(t *testing.T) {
			t.Parallel()

			// Given: both tickets below the claimed child stay put, and the claim
			// on one of them is not reported because the cascade never reaches it.
			const (
				target         = "APP-mmmmmm"
				claimedChild   = "APP-zzzzzz"
				belowUnclaimed = "APP-bbbbbb"
				belowClaimed   = "APP-aaaaaa"
				otherChild     = "APP-yyyyyy"
				deepClaimed    = "APP-cccccc"
			)
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: target, State: cascade.from},
				seedTicket{ID: claimedChild, Parent: target, State: cascade.from, ClaimToken: "token-z"},
				seedTicket{ID: belowUnclaimed, Parent: claimedChild, State: cascade.from},
				seedTicket{ID: belowClaimed, Parent: claimedChild, State: cascade.from, ClaimToken: "token-a"},
				seedTicket{ID: otherChild, Parent: target, State: cascade.from},
				seedTicket{ID: deepClaimed, Parent: otherChild, State: cascade.from, ClaimToken: "token-c"},
			)

			// When
			result, err := cascade.run(t, svc, target, core.OptionalToken{}, core.OnClaimedSkip)
			// Then
			if err != nil {
				t.Fatalf("expected the cascade to succeed, got %v", err)
			}
			requireSame(t, "result", core.StateTransitionResult{
				TransitionedIDs:   []string{target, otherChild},
				SkippedClaimedIDs: []string{deepClaimed, claimedChild},
			}, result)
			after := takeSnapshot(t, store)
			requireSame(t, "states", map[string]crdt.State{
				target:         cascade.to,
				claimedChild:   cascade.from,
				belowUnclaimed: cascade.from,
				belowClaimed:   cascade.from,
				otherChild:     cascade.to,
				deepClaimed:    cascade.from,
			}, after.states())
			requireSame(t, "claims", []string{belowClaimed, deepClaimed, claimedChild}, after.claimedIDs())
		})
	}
}

func TestService_Cascade_OnClaimedSkip_StillNeedsTheTargetsOwnToken(t *testing.T) {
	t.Parallel()

	for _, cascade := range cascades {
		t.Run(cascade.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa", State: cascade.from, ClaimToken: "token-a"},
				seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: cascade.from},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := cascade.run(t, svc, "APP-aaaaaa", core.OptionalToken{}, core.OnClaimedSkip)

			// Then
			requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
		})
	}
}

func TestService_Cascade_UnknownOnClaimedMode_ChangesNothing(t *testing.T) {
	t.Parallel()

	for _, cascade := range cascades {
		t.Run(cascade.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", State: cascade.from, ClaimToken: "token-a"})
			before := takeSnapshot(t, store)

			// When
			_, err := cascade.run(t, svc, "APP-aaaaaa", tokenOf("token-a"), "ignore")

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_DeferAndUndefer_WithoutCascade_MoveOnlyTheTarget(t *testing.T) {
	t.Parallel()

	for _, transition := range transitions {
		if transition.to == crdt.StateClosed {
			continue // Closing has its own descendant rules.
		}
		t.Run(transition.name, func(t *testing.T) {
			t.Parallel()

			// Given
			const target, child = "APP-aaaaaa", "APP-bbbbbb"
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: target, State: transition.from},
				seedTicket{ID: child, Parent: target, State: transition.from, ClaimToken: "token-b"},
			)

			// When
			err := transition.run(t, svc, target, transitionOptions{})
			// Then
			if err != nil {
				t.Fatalf("expected the transition to succeed, got %v", err)
			}
			want := map[string]crdt.State{target: transition.to, child: transition.from}
			requireSame(t, "states", want, takeSnapshot(t, store).states())
		})
	}
}

func TestService_StateDefer_AttachesToTheLatestStateWrite(t *testing.T) {
	t.Parallel()

	// Given: the ticket was deferred and then reopened.
	const ticket = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: crdt.StateDeferred})
	reopen := remoteStateSet(ticket, crdt.StateOpen, 10)
	reopen.CausalParent = new(opID("state", ticket))
	appendToWorkspace(t, store, reopen)
	before := takeSnapshot(t, store)

	// When
	_, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: human(), TicketID: ticket})
	// Then
	if err != nil {
		t.Fatalf("StateDefer: %v", err)
	}
	requireEmitted(t, []crdt.Operation{
		byAlice(ticket, reopen.OpID, crdt.OpStateSet, crdt.Payload{State: crdt.StateDeferred}),
	}, before, takeSnapshot(t, store))
}

func TestService_StateUndefer_AttachesToTheLatestStateWrite(t *testing.T) {
	t.Parallel()

	const ticket = "APP-aaaaaa"
	selections := map[string]core.StateUndeferRequest{
		"by ID":    {Shared: human(), TicketID: ticket},
		"by label": {Shared: human(), Labels: []string{"batch:one"}},
	}
	for name, request := range selections {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: crdt.StateDeferred, Labels: map[string]string{"batch": "one"}})
			before := takeSnapshot(t, store)

			// When
			_, err := svc.StateUndefer(t.Context(), request)
			// Then
			if err != nil {
				t.Fatalf("StateUndefer: %v", err)
			}
			requireEmitted(t, []crdt.Operation{
				byAlice(ticket, opID("state", ticket), crdt.OpStateSet, crdt.Payload{State: crdt.StateOpen}),
			}, before, takeSnapshot(t, store))
		})
	}
}

func TestService_StateUndefer_ByLabel_MovesOnlyDeferredTicketsMatchingEveryFilter(t *testing.T) {
	t.Parallel()

	// Given
	const (
		match         = "APP-zzzzzz"
		otherMatch    = "APP-aaaaaa"
		unlabeled     = "APP-bbbbbb" // A deferred child of a match.
		otherValue    = "APP-cccccc"
		missingLabel  = "APP-dddddd"
		alreadyOpen   = "APP-eeeeee"
		alreadyClosed = "APP-ffffff"
	)
	both := map[string]string{"batch": "one", "area": "core"}
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: match, State: crdt.StateDeferred, Labels: both},
		seedTicket{ID: otherMatch, State: crdt.StateDeferred, Labels: map[string]string{"batch": "one", "area": "docs"}},
		seedTicket{ID: unlabeled, Parent: match, State: crdt.StateDeferred, ClaimToken: "token-b"},
		seedTicket{ID: otherValue, State: crdt.StateDeferred, Labels: map[string]string{"batch": "two", "area": "core"}},
		seedTicket{ID: missingLabel, State: crdt.StateDeferred, Labels: map[string]string{"batch": "one"}},
		seedTicket{ID: alreadyOpen, Labels: both},
		seedTicket{ID: alreadyClosed, State: crdt.StateClosed, Labels: both},
	)

	// When
	result, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), Labels: []string{"batch:one", "area:*"}})
	// Then
	if err != nil {
		t.Fatalf("StateUndefer: %v", err)
	}
	requireSame(t, "result", core.StateTransitionResult{
		TransitionedIDs:   []string{otherMatch, match},
		SkippedClaimedIDs: []string{},
	}, result)
	after := takeSnapshot(t, store)
	requireSame(t, "states", map[string]crdt.State{
		match:         crdt.StateOpen,
		otherMatch:    crdt.StateOpen,
		unlabeled:     crdt.StateDeferred,
		otherValue:    crdt.StateDeferred,
		missingLabel:  crdt.StateDeferred,
		alreadyOpen:   crdt.StateOpen,
		alreadyClosed: crdt.StateClosed,
	}, after.states())
	requireSame(t, "claims", []string{unlabeled}, after.claimedIDs())
}

func TestService_StateUndefer_ByLabel_NoMatch_ChangesNothing(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", State: crdt.StateDeferred, ClaimToken: "token-a"})
	before := takeSnapshot(t, store)

	// When
	result, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), Labels: []string{"batch:one"}})
	// Then
	if err != nil {
		t.Fatalf("StateUndefer: %v", err)
	}
	requireSame(t, "result", core.StateTransitionResult{TransitionedIDs: []string{}, SkippedClaimedIDs: []string{}}, result)
	requireSame(t, "workspace", before, takeSnapshot(t, store))
}

func TestService_StateUndefer_ByLabelWithCascade_MovesUnlabeledDescendants(t *testing.T) {
	t.Parallel()

	// Given
	const (
		match      = "APP-mmmmmm"
		child      = "APP-zzzzzz"
		grandchild = "APP-aaaaaa"
		openChild  = "APP-bbbbbb"
		belowOpen  = "APP-cccccc"
	)
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: match, State: crdt.StateDeferred, Labels: map[string]string{"batch": "one"}},
		seedTicket{ID: child, Parent: match, State: crdt.StateDeferred},
		seedTicket{ID: grandchild, Parent: child, State: crdt.StateDeferred},
		seedTicket{ID: openChild, Parent: match},
		seedTicket{ID: belowOpen, Parent: openChild, State: crdt.StateDeferred, ClaimToken: "token-c"},
	)

	// When
	result, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), Labels: []string{"batch:one"}, Cascade: true})
	// Then
	if err != nil {
		t.Fatalf("StateUndefer: %v", err)
	}
	requireSame(t, "result", core.StateTransitionResult{
		TransitionedIDs:   []string{grandchild, match, child},
		SkippedClaimedIDs: []string{},
	}, result)
	requireSame(t, "states", map[string]crdt.State{
		match:      crdt.StateOpen,
		child:      crdt.StateOpen,
		grandchild: crdt.StateOpen,
		openChild:  crdt.StateOpen,
		belowOpen:  crdt.StateDeferred,
	}, takeSnapshot(t, store).states())
}

func TestService_StateUndefer_ByLabel_OnClaimedFail_ReportsEveryClaimedTargetAndChangesNothing(t *testing.T) {
	t.Parallel()

	const (
		claimedMatch   = "APP-mmmmmm"
		belowClaimed   = "APP-zzzzzz" // Unlabeled and claimed.
		unclaimedMatch = "APP-bbbbbb"
		belowUnclaimed = "APP-aaaaaa" // Unlabeled and claimed.
	)
	cases := []struct {
		name    string
		cascade bool
		want    []string
	}{
		{"without cascade", false, []string{claimedMatch}},
		{"with cascade", true, []string{belowUnclaimed, claimedMatch, belowClaimed}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			batch := map[string]string{"batch": "one"}
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: claimedMatch, State: crdt.StateDeferred, Labels: batch, ClaimToken: "token-m"},
				seedTicket{ID: belowClaimed, Parent: claimedMatch, State: crdt.StateDeferred, ClaimToken: "token-z"},
				seedTicket{ID: unclaimedMatch, State: crdt.StateDeferred, Labels: batch},
				seedTicket{ID: belowUnclaimed, Parent: unclaimedMatch, State: crdt.StateDeferred, ClaimToken: "token-a"},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{
				Shared: human(), Labels: []string{"batch:one"}, Cascade: tc.cascade,
			})

			// Then
			requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
			requireBlockedBy(t, err, tc.want...)
		})
	}
}

func TestService_StateUndefer_ByLabel_OnClaimedSkip_StillMovesMatchesBelowASkippedTicket(t *testing.T) {
	t.Parallel()

	const (
		claimedMatch   = "APP-mmmmmm"
		matchBelow     = "APP-zzzzzz" // Labeled, below the claimed match.
		unlabeledBelow = "APP-bbbbbb" // Below the claimed match only.
		belowMatch     = "APP-aaaaaa" // Unlabeled, below the labeled child.
		claimedBelow   = "APP-cccccc" // Unlabeled and claimed, below the labeled child.
	)
	cases := []struct {
		name    string
		cascade bool
		moved   []string
		skipped []string
	}{
		{"without cascade", false, []string{matchBelow}, []string{claimedMatch}},
		{"with cascade", true, []string{belowMatch, matchBelow}, []string{claimedBelow, claimedMatch}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			batch := map[string]string{"batch": "one"}
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: claimedMatch, State: crdt.StateDeferred, Labels: batch, ClaimToken: "token-m"},
				seedTicket{ID: matchBelow, Parent: claimedMatch, State: crdt.StateDeferred, Labels: batch},
				seedTicket{ID: unlabeledBelow, Parent: claimedMatch, State: crdt.StateDeferred},
				seedTicket{ID: belowMatch, Parent: matchBelow, State: crdt.StateDeferred},
				seedTicket{ID: claimedBelow, Parent: matchBelow, State: crdt.StateDeferred, ClaimToken: "token-c"},
			)
			before := takeSnapshot(t, store)

			// When
			result, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{
				Shared: human(), Labels: []string{"batch:one"}, Cascade: tc.cascade, OnClaimed: core.OnClaimedSkip, OnClaimedSet: true,
			})
			// Then
			if err != nil {
				t.Fatalf("StateUndefer: %v", err)
			}
			requireSame(t, "result", core.StateTransitionResult{TransitionedIDs: tc.moved, SkippedClaimedIDs: tc.skipped}, result)
			after := takeSnapshot(t, store)
			want := before.states()
			for _, ticketID := range tc.moved {
				want[ticketID] = crdt.StateOpen
			}
			requireSame(t, "states", want, after.states())
			requireSame(t, "claims", before.Claims, after.Claims)
		})
	}
}

func TestService_StateUndefer_InvalidSelection_ChangesNothing(t *testing.T) {
	t.Parallel()

	batch := []string{"batch:one"}
	cases := map[string]core.StateUndeferRequest{
		"neither ID nor label":     {},
		"both ID and label":        {TicketID: "APP-bbbbbb", Labels: batch},
		"label with a token":       {Labels: batch, Token: tokenOf("token-a")},
		"label with retain":        {Labels: batch, RetainClaim: true, RetainClaimSet: true},
		"label with no-retain":     {Labels: batch, RetainClaimSet: true},
		"malformed label":          {Labels: []string{"batch"}},
		"unknown on-claimed value": {Labels: batch, OnClaimed: "ignore", OnClaimedSet: true},
	}
	for name, invalid := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: an unclaimed match, so only the invalid input can cause a refusal.
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa", State: crdt.StateDeferred, ClaimToken: "token-a"},
				seedTicket{ID: "APP-bbbbbb", State: crdt.StateDeferred, Labels: map[string]string{"batch": "one"}},
			)
			before := takeSnapshot(t, store)
			request := invalid
			request.Shared = human()

			// When
			_, err := svc.StateUndefer(t.Context(), request)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_StateCloseCompleted_ClosesParentsWhoseDescendantsWereAllClosed(t *testing.T) {
	t.Parallel()

	// Given: closing the inner parent makes the outer parent closable, but only
	// for the next run. A candidate may itself sit under a deferred parent.
	const (
		outer          = "APP-aaaaaa"
		inner          = "APP-zzzzzz"
		innerChild     = "APP-bbbbbb"
		deferredParent = "APP-cccccc"
		deferredsChild = "APP-dddddd"
		belowDeferred  = "APP-eeeeee"
		mixedParent    = "APP-ffffff"
		mixedClosed    = "APP-gggggg"
		mixedOpen      = "APP-hhhhhh"
		openLeaf       = "APP-jjjjjj"
		emptiedParent  = "APP-kkkkkk"
		deletedChild   = "APP-mmmmmm"
	)
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: outer},
		seedTicket{ID: inner, Parent: outer},
		seedTicket{ID: innerChild, Parent: inner, State: crdt.StateClosed},
		seedTicket{ID: deferredParent, State: crdt.StateDeferred},
		seedTicket{ID: deferredsChild, Parent: deferredParent},
		seedTicket{ID: belowDeferred, Parent: deferredsChild, State: crdt.StateClosed},
		seedTicket{ID: mixedParent},
		seedTicket{ID: mixedClosed, Parent: mixedParent, State: crdt.StateClosed},
		seedTicket{ID: mixedOpen, Parent: mixedParent},
		seedTicket{ID: openLeaf},
		seedTicket{ID: emptiedParent},
		seedTicket{ID: deletedChild, Parent: emptiedParent, Deleted: true},
	)
	before := takeSnapshot(t, store)

	// When
	result, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: human(), ClosingReason: "All done"})
	// Then
	if err != nil {
		t.Fatalf("StateCloseCompleted: %v", err)
	}
	requireSame(t, "result", core.StateCloseCompletedResult{
		ClosedIDs: []string{deferredsChild, inner},
		Entries: []core.CloseCompletedEntry{
			{TicketID: deferredsChild, Outcome: "closed"},
			{TicketID: inner, Outcome: "closed"},
		},
	}, result)
	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(deferredsChild, opID("create", deferredsChild), crdt.OpStateSet, crdt.Payload{State: crdt.StateClosed}),
		byAlice(deferredsChild, opID("create", deferredsChild), crdt.OpCommentAdd, crdt.Payload{
			CommentID: "new-comment", CommentBody: "All done", ObservedSlotOps: []string{"new-1"},
		}),
		byAlice(inner, opID("create", inner), crdt.OpStateSet, crdt.Payload{State: crdt.StateClosed}),
		byAlice(inner, opID("create", inner), crdt.OpCommentAdd, crdt.Payload{
			CommentID: "new-comment", CommentBody: "All done", ObservedSlotOps: []string{"new-3"},
		}),
	}, before, after)
}

func TestService_StateCloseCompleted_LabelFilters_MustAllMatch(t *testing.T) {
	t.Parallel()

	const match, otherValue, missingLabel = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc"
	for _, dryRun := range []bool{false, true} {
		name := "committed"
		if dryRun {
			name = "dry run"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: every parent is closable. A claimed parent that the filters
			// exclude does not block.
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: match, Labels: map[string]string{"batch": "one", "area": "core"}},
				seedTicket{ID: "APP-dddddd", Parent: match, State: crdt.StateClosed},
				seedTicket{ID: otherValue, Labels: map[string]string{"batch": "two", "area": "core"}, ClaimToken: "token-b"},
				seedTicket{ID: "APP-eeeeee", Parent: otherValue, State: crdt.StateClosed},
				seedTicket{ID: missingLabel, Labels: map[string]string{"batch": "one"}},
				seedTicket{ID: "APP-ffffff", Parent: missingLabel, State: crdt.StateClosed},
			)

			// When
			result, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{
				Shared: human(), ClosingReason: "Done", Labels: []string{"batch:one", "area:*"}, DryRun: dryRun,
			})
			// Then
			if err != nil {
				t.Fatalf("StateCloseCompleted: %v", err)
			}
			requireSame(t, "closed tickets", []string{match}, result.ClosedIDs)
			requireSame(t, "skipped tickets", []string(nil), result.SkippedClaimedIDs)
			wantState := crdt.StateClosed
			if dryRun {
				wantState = crdt.StateOpen
			}
			states := takeSnapshot(t, store).states()
			requireSame(t, "matching ticket", wantState, states[match])
			requireSame(t, "ticket with another value", crdt.StateOpen, states[otherValue])
			requireSame(t, "ticket without the label", crdt.StateOpen, states[missingLabel])
		})
	}
}

func TestService_StateCloseCompleted_OnClaimedFail_NamesEveryClaimedCandidateAndChangesNothing(t *testing.T) {
	t.Parallel()

	for _, mode := range []core.OnClaimedMode{"", core.OnClaimedFail} {
		t.Run("mode "+string(mode), func(t *testing.T) {
			t.Parallel()

			// Given: the claim on the open leaf is irrelevant, because it is not a candidate.
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-zzzzzz", ClaimToken: "token-z"},
				seedTicket{ID: "APP-dddddd", Parent: "APP-zzzzzz", State: crdt.StateClosed},
				seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"},
				seedTicket{ID: "APP-eeeeee", Parent: "APP-aaaaaa", State: crdt.StateClosed},
				seedTicket{ID: "APP-bbbbbb"},
				seedTicket{ID: "APP-ffffff", Parent: "APP-bbbbbb", State: crdt.StateClosed},
				seedTicket{ID: "APP-cccccc", ClaimToken: "token-c"},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{
				Shared: human(), ClosingReason: "Done", OnClaimed: mode,
			})

			// Then
			requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
			requireBlockedBy(t, err, "APP-aaaaaa", "APP-zzzzzz")
		})
	}
}

func TestService_StateCloseCompleted_OnClaimedSkip_ClosesOnlyUnclaimedCandidates(t *testing.T) {
	t.Parallel()

	// Given
	const claimed, unclaimed = "APP-aaaaaa", "APP-bbbbbb"
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: claimed, ClaimToken: "token-a"},
		seedTicket{ID: "APP-cccccc", Parent: claimed, State: crdt.StateClosed},
		seedTicket{ID: unclaimed},
		seedTicket{ID: "APP-dddddd", Parent: unclaimed, State: crdt.StateClosed},
	)
	before := takeSnapshot(t, store)

	// When
	result, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{
		Shared: human(), ClosingReason: "Done", OnClaimed: core.OnClaimedSkip,
	})
	// Then
	if err != nil {
		t.Fatalf("StateCloseCompleted: %v", err)
	}
	requireSame(t, "result", core.StateCloseCompletedResult{
		ClosedIDs:         []string{unclaimed},
		SkippedClaimedIDs: []string{claimed},
		Entries: []core.CloseCompletedEntry{
			{TicketID: claimed, Outcome: "skipped_claimed", Claimed: true},
			{TicketID: unclaimed, Outcome: "closed"},
		},
	}, result)
	after := takeSnapshot(t, store)
	states := after.states()
	requireSame(t, "claimed parent", crdt.StateOpen, states[claimed])
	requireSame(t, "unclaimed parent", crdt.StateClosed, states[unclaimed])
	requireSame(t, "claims", before.Claims, after.Claims)
}

func TestService_StateCloseCompleted_DryRun_PreviewsClaimedCandidatesAndChangesNothing(t *testing.T) {
	t.Parallel()

	const claimed, unclaimed = "APP-aaaaaa", "APP-bbbbbb"
	claimedOutcomes := map[core.OnClaimedMode]string{
		"":                 "would_fail_claimed",
		core.OnClaimedFail: "would_fail_claimed",
		core.OnClaimedSkip: "would_skip_claimed",
	}
	for mode, claimedOutcome := range claimedOutcomes {
		t.Run("mode "+string(mode), func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: claimed, ClaimToken: "token-a"},
				seedTicket{ID: "APP-cccccc", Parent: claimed, State: crdt.StateClosed},
				seedTicket{ID: unclaimed},
				seedTicket{ID: "APP-dddddd", Parent: unclaimed, State: crdt.StateClosed},
			)
			before := takeSnapshot(t, store)

			// When
			result, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{
				Shared: human(), ClosingReason: "Done", OnClaimed: mode, DryRun: true,
			})
			// Then
			if err != nil {
				t.Fatalf("a dry run must not fail on claimed candidates, got %v", err)
			}
			requireSame(t, "result", core.StateCloseCompletedResult{
				DryRun:            true,
				ClosedIDs:         []string{unclaimed},
				SkippedClaimedIDs: []string{claimed},
				Entries: []core.CloseCompletedEntry{
					{TicketID: claimed, Outcome: claimedOutcome, Claimed: true},
					{TicketID: unclaimed, Outcome: "would_close"},
				},
			}, result)
			requireSame(t, "workspace", before, takeSnapshot(t, store))
		})
	}
}

func TestService_StateCloseCompleted_InvalidInput_ChangesNothing(t *testing.T) {
	t.Parallel()

	cases := map[string]core.StateCloseCompletedRequest{
		"empty reason":             {},
		"malformed label":          {ClosingReason: "Done", Labels: []string{"batch"}},
		"unknown on-claimed value": {ClosingReason: "Done", OnClaimed: "ignore"},
	}
	for name, invalid := range cases {
		for _, dryRun := range []bool{false, true} {
			if dryRun {
				name += " in a dry run"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa"},
					seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", State: crdt.StateClosed},
					seedTicket{ID: "APP-cccccc", ClaimToken: "token-c"},
				)
				before := takeSnapshot(t, store)
				request := invalid
				request.Shared = human()
				request.DryRun = dryRun

				// When
				_, err := svc.StateCloseCompleted(t.Context(), request)

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}
	}
}

func TestService_StateCloseCompleted_AttachesToTheLatestStateWrite(t *testing.T) {
	t.Parallel()

	// Given: the parent was deferred and then reopened.
	const parent = "APP-aaaaaa"
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: parent, State: crdt.StateDeferred},
		seedTicket{ID: "APP-bbbbbb", Parent: parent, State: crdt.StateClosed},
	)
	reopen := remoteStateSet(parent, crdt.StateOpen, 10)
	reopen.CausalParent = new(opID("state", parent))
	appendToWorkspace(t, store, reopen)
	before := takeSnapshot(t, store)

	// When
	_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: human(), ClosingReason: "Done"})
	// Then
	if err != nil {
		t.Fatalf("StateCloseCompleted: %v", err)
	}
	requireEmitted(t, []crdt.Operation{
		byAlice(parent, reopen.OpID, crdt.OpStateSet, crdt.Payload{State: crdt.StateClosed}),
		byAlice(parent, opID("create", parent), crdt.OpCommentAdd, crdt.Payload{
			CommentID: "new-comment", CommentBody: "Done", ObservedSlotOps: []string{"new-1"},
		}),
	}, before, takeSnapshot(t, store))
}

func TestService_OnClaimedWithoutCascade_IsRejected(t *testing.T) {
	t.Parallel()

	const open, deferred = "APP-aaaaaa", "APP-bbbbbb"
	commands := map[string]func(t *testing.T, svc *core.Service) error{
		"defer": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateDefer(t.Context(), core.StateDeferRequest{
				Shared: human(), TicketID: open, OnClaimed: core.OnClaimedSkip, OnClaimedSet: true,
			})
			return err
		},
		"undefer": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{
				Shared: human(), TicketID: deferred, OnClaimed: core.OnClaimedSkip, OnClaimedSet: true,
			})
			return err
		},
	}
	for name, run := range commands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: open},
				seedTicket{ID: deferred, State: crdt.StateDeferred},
				seedTicket{ID: "APP-cccccc", ClaimToken: "token-c"},
			)
			before := takeSnapshot(t, store)

			// When
			err := run(t, svc)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_OperationWritingCommand_WorkspaceAheadOfTheWallClock_StampsLaterOperations(t *testing.T) {
	t.Parallel()

	const (
		openParent   = "APP-aaaaaa"
		openChild    = "APP-bbbbbb"
		closedParent = "APP-cccccc" // Open, with only a closed child.
		closedChild  = "APP-dddddd"
		deferred     = "APP-eeeeee"
	)
	commands := map[string]func(t *testing.T, svc *core.Service) error{
		"delete leaf": func(t *testing.T, svc *core.Service) error {
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: openChild})
			return err
		},
		"delete with children": func(t *testing.T, svc *core.Service) error {
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: openParent, Children: core.ChildrenDelete})
			return err
		},
		"delete and detach children": func(t *testing.T, svc *core.Service) error {
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: openParent, Children: core.ChildrenDetach})
			return err
		},
		"close": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: openParent, ClosingReason: "Done", Cascade: true})
			return err
		},
		"close-completed": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: human(), ClosingReason: "Done"})
			return err
		},
		"defer": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: human(), TicketID: openParent, Cascade: true})
			return err
		},
		"undefer": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), TicketID: deferred})
			return err
		},
		"undefer by label": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), Labels: []string{"batch:one"}})
			return err
		},
	}
	for name, run := range commands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: a merged operation is 30 seconds ahead of the wall clock.
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: openParent},
				seedTicket{ID: openChild, Parent: openParent},
				seedTicket{ID: closedParent},
				seedTicket{ID: closedChild, Parent: closedParent, State: crdt.StateClosed},
				seedTicket{ID: deferred, State: crdt.StateDeferred, Labels: map[string]string{"batch": "one"}},
			)
			ahead := seedOperations(seedTicket{ID: "APP-ffffff"})
			ahead[0].HLC = crdt.HLC{PhysicalMS: nowMS + 30_000, LogicalCounter: 7}
			appendToWorkspace(t, store, ahead...)
			before := takeSnapshot(t, store)

			// When
			err := run(t, svc)
			// Then
			if err != nil {
				t.Fatalf("expected the command to succeed, got %v", err)
			}
			requireClockAdvanced(t, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClosingComment_RecordsTheTicketsCurrentValues(t *testing.T) {
	t.Parallel()

	const (
		ticket      = "APP-aaaaaa"
		child       = "APP-bbbbbb"
		peer        = "APP-cccccc"
		deletedPeer = "APP-dddddd"
	)
	commands := map[string]func(t *testing.T, svc *core.Service) error{
		"close": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: ticket, ClosingReason: "Done"})
			return err
		},
		"close-completed": func(t *testing.T, svc *core.Service) error {
			_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: human(), ClosingReason: "Done"})
			return err
		},
	}
	for name, run := range commands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: the ticket has one current value of each kind. An older title,
			// an existing comment, and a relationship with a deleted ticket do not count.
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: ticket, Labels: map[string]string{"area": "core"}},
				seedTicket{ID: child, Parent: ticket, State: crdt.StateClosed},
				seedTicket{ID: peer},
				seedTicket{ID: deletedPeer, Deleted: true},
			)
			pairWrite := func(id, other string, offsetMS uint64, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
				op := remoteOperation("", id, offsetMS, opType, payload)
				op.CausalParent = nil
				op.Endpoints = [2]string{ticket, other}
				return op
			}
			newerTitle := remoteOperation(ticket, "title-new", 21, crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Final")})
			newerTitle.CausalParent = new("title-old")
			appendToWorkspace(
				t, store,
				remoteOperation(ticket, "title-old", 20, crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Draft")}),
				newerTitle,
				remoteOperation(ticket, "comment", 22, crdt.OpCommentAdd, crdt.Payload{CommentID: ticket + "-caaaaaa", CommentBody: "Note"}),
				pairWrite("blocking", peer, 23, crdt.OpBlockingSet, crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA}),
				pairWrite("related", peer, 24, crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedPresent}),
				pairWrite("deleted-blocking", deletedPeer, 25, crdt.OpBlockingSet, crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA}),
				pairWrite("deleted-related", deletedPeer, 26, crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedPresent}),
			)
			before := takeSnapshot(t, store)

			// When
			err := run(t, svc)
			// Then
			if err != nil {
				t.Fatalf("expected the ticket to close, got %v", err)
			}
			requireEmitted(t, []crdt.Operation{
				byAlice(ticket, opID("create", ticket), crdt.OpStateSet, crdt.Payload{State: crdt.StateClosed}),
				byAlice(ticket, opID("create", ticket), crdt.OpCommentAdd, crdt.Payload{
					CommentID: "new-comment", CommentBody: "Done",
					ObservedSlotOps: []string{"blocking", "new-1", "related", opID("label-area", ticket), "title-new"},
				}),
			}, before, takeSnapshot(t, store))
		})
	}
}

func TestService_SubtreeCommand_ParentCycle_VisitsEachTicketOnce(t *testing.T) {
	t.Parallel()

	const first, second = "APP-aaaaaa", "APP-bbbbbb"
	commands := []struct {
		name string
		from crdt.State
		want map[string]crdt.State
		run  func(t *testing.T, svc *core.Service) ([]string, error)
	}{
		{
			"close --cascade", crdt.StateOpen,
			map[string]crdt.State{first: crdt.StateClosed, second: crdt.StateClosed},
			func(t *testing.T, svc *core.Service) ([]string, error) {
				result, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: human(), TicketID: first, ClosingReason: "Done", Cascade: true})
				return result.TransitionedIDs, err
			},
		},
		{
			"defer --cascade", crdt.StateOpen,
			map[string]crdt.State{first: crdt.StateDeferred, second: crdt.StateDeferred},
			func(t *testing.T, svc *core.Service) ([]string, error) {
				result, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: human(), TicketID: first, Cascade: true})
				return result.TransitionedIDs, err
			},
		},
		{
			"undefer --cascade", crdt.StateDeferred,
			map[string]crdt.State{first: crdt.StateOpen, second: crdt.StateOpen},
			func(t *testing.T, svc *core.Service) ([]string, error) {
				result, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), TicketID: first, Cascade: true})
				return result.TransitionedIDs, err
			},
		},
		{
			"delete --children delete", crdt.StateOpen,
			map[string]crdt.State{},
			func(t *testing.T, svc *core.Service) ([]string, error) {
				result, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: human(), TicketID: first, Children: core.ChildrenDelete})
				var deleted []string
				for _, outcome := range result.TicketOutcomes {
					deleted = append(deleted, outcome.TicketID)
				}
				slices.Sort(deleted)
				return deleted, err
			},
		},
	}
	for _, command := range commands {
		t.Run(command.name, func(t *testing.T) {
			t.Parallel()

			// Given: two replicas each moved one ticket under the other.
			svc, store := newSeededWorkspace(t, seedTicket{ID: first, State: command.from}, seedTicket{ID: second, State: command.from})
			appendToWorkspace(
				t, store,
				remoteOperation(first, "first-under-second", 20, crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldParent, FieldValue: new(second)}),
				remoteOperation(second, "second-under-first", 21, crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldParent, FieldValue: new(first)}),
			)

			// When
			affected, err := command.run(t, svc)
			// Then
			if err != nil {
				t.Fatalf("expected the command to succeed, got %v", err)
			}
			requireSame(t, "affected tickets", []string{first, second}, affected)
			requireSame(t, "states", command.want, takeSnapshot(t, store).states())
		})
	}
}

func TestService_StateUndefer_NoRetainClaimOnAnUnclaimedTicket_Succeeds(t *testing.T) {
	t.Parallel()

	// Given
	const ticket = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: crdt.StateDeferred})

	// When
	_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: human(), TicketID: ticket, RetainClaim: false, RetainClaimSet: true})
	// Then
	if err != nil {
		t.Fatalf("StateUndefer: %v", err)
	}
	requireSame(t, "states", map[string]crdt.State{ticket: crdt.StateOpen}, takeSnapshot(t, store).states())
}
