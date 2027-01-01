package core_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// claimGatedCommands need the token of a claimed target. startState is a state
// the command accepts. withChild marks the forms that also act on children, so
// their target gets an unclaimed child in the same state.
var claimGatedCommands = []struct {
	name       string
	startState crdt.State
	withChild  bool
	run        func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error
}{
	{
		"ticket delete", crdt.StateOpen, false,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: shared, TicketID: ticketID, Token: token})
			return err
		},
	},
	{
		"ticket delete --children delete", crdt.StateOpen, true,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: shared, TicketID: ticketID, Token: token, Children: core.ChildrenDelete})
			return err
		},
	},
	{
		"ticket delete --children detach", crdt.StateOpen, true,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: shared, TicketID: ticketID, Token: token, Children: core.ChildrenDetach})
			return err
		},
	},
	{
		"state close", crdt.StateOpen, false,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: shared, TicketID: ticketID, Token: token, ClosingReason: "Done"})
			return err
		},
	},
	{
		"state close --cascade", crdt.StateOpen, true,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: shared, TicketID: ticketID, Token: token, ClosingReason: "Done", Cascade: true})
			return err
		},
	},
	{
		"state defer", crdt.StateOpen, false,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: shared, TicketID: ticketID, Token: token})
			return err
		},
	},
	{
		"state defer --cascade", crdt.StateOpen, true,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: shared, TicketID: ticketID, Token: token, Cascade: true})
			return err
		},
	},
	{
		"state undefer", crdt.StateDeferred, false,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: shared, TicketID: ticketID, Token: token})
			return err
		},
	},
	{
		"state undefer --cascade", crdt.StateDeferred, true,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: shared, TicketID: ticketID, Token: token, Cascade: true})
			return err
		},
	},
	{
		"claim release", crdt.StateOpen, false,
		func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error {
			_, err := svc.ClaimRelease(t.Context(), shared, ticketID, token)
			return err
		},
	},
}

func TestService_ClaimGatedCommand_WithTheWrongToken_ChangesNothing(t *testing.T) {
	t.Parallel()

	const claimed, otherClaimed, unclaimed = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc"
	cases := []struct {
		name   string
		target string
		token  core.OptionalToken
	}{
		{"wrong token", claimed, tokenOf("token-wrong")},
		{"token of another ticket", claimed, tokenOf("token-b")},
		{"empty token", claimed, tokenOf("")},
		{"unclaimed ticket with a token", unclaimed, tokenOf("token-a")},
		{"unclaimed ticket with an empty token", unclaimed, tokenOf("")},
	}
	for _, command := range claimGatedCommands {
		for _, tc := range cases {
			t.Run(command.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				tickets := []seedTicket{
					{ID: claimed, State: command.startState, ClaimToken: "token-a"},
					{ID: otherClaimed, ClaimToken: "token-b"},
					{ID: unclaimed, State: command.startState},
				}
				if command.withChild {
					tickets = append(tickets, seedTicket{ID: "APP-dddddd", Parent: tc.target, State: command.startState})
				}
				svc, store := newSeededWorkspace(t, tickets...)
				before := takeSnapshot(t, store)

				// When
				err := command.run(t, svc, human(), tc.target, tc.token)

				// Then
				requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
				refusal := asRefusal(t, err)
				message := refusal.Title + refusal.Detail + refusal.Hint
				if tc.token.Value != "" && strings.Contains(message, tc.token.Value) {
					t.Fatalf("the refusal reveals the supplied token: %q", message)
				}
			})
		}
	}
}

func TestService_ClaimGatedCommand_WithoutTheRequiredToken_ChangesNothing(t *testing.T) {
	t.Parallel()

	for _, command := range claimGatedCommands {
		t.Run(command.name, func(t *testing.T) {
			t.Parallel()

			// Given: for claim release, leaving out the token is a usage error.
			const ticket = "APP-aaaaaa"
			want := core.CategoryClaimConflict
			if command.name == "claim release" {
				want = core.CategoryValidationError
			}
			tickets := []seedTicket{{ID: ticket, State: command.startState, ClaimToken: "token-a"}}
			if command.withChild {
				tickets = append(tickets, seedTicket{ID: "APP-dddddd", Parent: ticket, State: command.startState})
			}
			svc, store := newSeededWorkspace(t, tickets...)
			before := takeSnapshot(t, store)

			// When
			err := command.run(t, svc, human(), ticket, core.OptionalToken{})

			// Then
			requireRefused(t, err, want, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClaimGatedCommand_WithTheMatchingToken_EndsOnlyThatClaim(t *testing.T) {
	t.Parallel()

	for _, command := range claimGatedCommands {
		t.Run(command.name, func(t *testing.T) {
			t.Parallel()

			// Given: the caller is not the claim's author.
			const ticket, other = "APP-aaaaaa", "APP-bbbbbb"
			tickets := []seedTicket{
				{ID: ticket, State: command.startState, ClaimToken: "token-a"},
				{ID: other, ClaimToken: "token-b"},
			}
			if command.withChild {
				tickets = append(tickets, seedTicket{ID: "APP-dddddd", Parent: ticket, State: command.startState})
			}
			svc, store := newSeededWorkspace(t, tickets...)

			// When
			err := command.run(t, svc, human(), ticket, tokenOf("token-a"))
			// Then
			if err != nil {
				t.Fatalf("expected the matching token to be accepted, got %v", err)
			}
			requireSame(t, "claims", []string{other}, takeSnapshot(t, store).claimedIDs())
		})
	}
}

func TestService_SingleTicketCommand_InvalidTarget_ChangesNothing(t *testing.T) {
	t.Parallel()

	type runFunc = func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, token core.OptionalToken) error
	commands := map[string]runFunc{
		"claim break": func(t *testing.T, svc *core.Service, shared core.SharedOptions, ticketID string, _ core.OptionalToken) error {
			_, err := svc.ClaimBreak(t.Context(), shared, ticketID)
			return err
		},
	}
	for _, command := range claimGatedCommands {
		commands[command.name] = command.run
	}
	cases := []struct {
		name   string
		target string
		want   core.Category
	}{
		{"unknown ticket", "APP-zzzzzz", core.CategoryNotFound},
		{"deleted ticket", "APP-bbbbbb", core.CategoryNotFound},
		{"malformed ID", "APP-nope", core.CategoryValidationError},
		{"ticket of another project", "OTHER-aaaaaa", core.CategoryPrefixMismatch},
	}
	for name, run := range commands {
		for _, tc := range cases {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"},
					seedTicket{ID: "APP-bbbbbb", Deleted: true},
				)
				before := takeSnapshot(t, store)
				shared := human()
				shared.ExplicitWorkspace = projectDir

				// When
				err := run(t, svc, shared, tc.target, tokenOf("token-a"))

				// Then
				requireRefused(t, err, tc.want, before, takeSnapshot(t, store))
			})
		}
	}
}

func TestService_ClaimRelease_WithoutAnAuthor_ChangesOnlyTheClaim(t *testing.T) {
	t.Parallel()

	// Given
	const ticket, other = "APP-aaaaaa", "APP-bbbbbb"
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: ticket, ClaimToken: "token-a"},
		seedTicket{ID: other, ClaimToken: "token-b"},
	)
	before := takeSnapshot(t, store)
	shared := human()
	shared.Author = ""

	// When
	released, err := svc.ClaimRelease(t.Context(), shared, "APP-AAAAAA", tokenOf("token-a"))
	// Then
	if err != nil {
		t.Fatalf("ClaimRelease: %v", err)
	}
	requireSame(t, "released ticket", ticket, released)
	want := before
	want.Claims = before.Claims[1:]
	requireSame(t, "workspace", want, takeSnapshot(t, store))
}

func TestService_ClaimBreak_WithoutATokenOrAuthor_ChangesOnlyTheClaim(t *testing.T) {
	t.Parallel()

	// Given
	const ticket, other = "APP-aaaaaa", "APP-bbbbbb"
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: ticket, ClaimToken: "token-a"},
		seedTicket{ID: other, ClaimToken: "token-b"},
	)
	before := takeSnapshot(t, store)
	shared := human()
	shared.Author = ""

	// When
	result, err := svc.ClaimBreak(t.Context(), shared, ticket)
	// Then
	if err != nil {
		t.Fatalf("ClaimBreak: %v", err)
	}
	requireSame(t, "result", core.ClaimBreakResult{
		TicketID:    ticket,
		WasClaimed:  true,
		ClaimAuthor: "claimant",
		ClaimedAtMS: 1_700_000_000_000,
	}, result)
	want := before
	want.Claims = before.Claims[1:]
	requireSame(t, "workspace", want, takeSnapshot(t, store))
}

func TestService_ClaimBreak_UnclaimedTicket_SucceedsWithoutChanges(t *testing.T) {
	t.Parallel()

	// Given
	const ticket, other = "APP-aaaaaa", "APP-bbbbbb"
	svc, store := newSeededWorkspace(t, seedTicket{ID: ticket}, seedTicket{ID: other, ClaimToken: "token-b"})
	before := takeSnapshot(t, store)

	// When
	result, err := svc.ClaimBreak(t.Context(), human(), ticket)
	// Then
	if err != nil {
		t.Fatalf("ClaimBreak: %v", err)
	}
	requireSame(t, "result", core.ClaimBreakResult{TicketID: ticket}, result)
	requireSame(t, "workspace", before, takeSnapshot(t, store))
}

func TestService_ClaimGatedCommand_ClaimedChild_ReportsTheTargetsOwnClaimFirst(t *testing.T) {
	t.Parallel()

	tokens := map[string]core.OptionalToken{
		"no token":          {},
		"the child's token": tokenOf("token-b"),
	}
	for _, command := range claimGatedCommands {
		if !command.withChild {
			continue
		}
		for name, token := range tokens {
			t.Run(command.name+"/"+name, func(t *testing.T) {
				t.Parallel()

				// Given: the child is claimed too, which blocks the cascades and
				// "--children delete" even with the target's token.
				const target, child = "APP-aaaaaa", "APP-bbbbbb"
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: target, State: command.startState, ClaimToken: "token-a"},
					seedTicket{ID: child, Parent: target, State: command.startState, ClaimToken: "token-b"},
				)
				before := takeSnapshot(t, store)

				// When
				err := command.run(t, svc, human(), target, token)

				// Then
				requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
				refusal := asRefusal(t, err)
				if refusal.Context == nil {
					t.Fatal("expected the refusal to name the target, got no context")
				}
				requireSame(t, "ticket named by the refusal", target, refusal.Context.TicketID)
				requireSame(t, "other tickets named by the refusal", []string(nil), refusal.Context.TicketIDs)
			})
		}
	}
}

func TestService_EndClaim_TicketInAnyState_ChangesOnlyTheClaim(t *testing.T) {
	t.Parallel()

	commands := map[string]func(t *testing.T, svc *core.Service, ticketID string) error{
		"release": func(t *testing.T, svc *core.Service, ticketID string) error {
			_, err := svc.ClaimRelease(t.Context(), human(), ticketID, tokenOf("token-a"))
			return err
		},
		"break": func(t *testing.T, svc *core.Service, ticketID string) error {
			_, err := svc.ClaimBreak(t.Context(), human(), ticketID)
			return err
		},
	}
	for name, run := range commands {
		for _, state := range []crdt.State{crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed} {
			t.Run(name+"/"+string(state), func(t *testing.T) {
				t.Parallel()

				// Given
				const ticket = "APP-aaaaaa"
				svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: state, ClaimToken: "token-a"})
				before := takeSnapshot(t, store)

				// When
				err := run(t, svc, ticket)
				// Then
				if err != nil {
					t.Fatalf("expected the claim to end, got %v", err)
				}
				after := takeSnapshot(t, store)
				requireSame(t, "claims", []string{}, after.claimedIDs())
				requireSame(t, "operations", before.Operations, after.Operations)
			})
		}
	}
}

func TestService_ClaimAcquire_TicketInAnyState_RecordsClaimWithoutCRDTOperations(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		state    crdt.State
		inputID  string
		targetID string
	}{
		{"open", crdt.StateOpen, "APP-aaaaaa", "APP-aaaaaa"},
		{"deferred", crdt.StateDeferred, "APP-aaaaaa", "APP-aaaaaa"},
		{"closed", crdt.StateClosed, "APP-aaaaaa", "APP-aaaaaa"},
		{"uppercase suffix canonicalizes", crdt.StateOpen, "APP-AAAAAA", "APP-aaaaaa"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			const other = "APP-bbbbbb"
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: tc.targetID, State: tc.state},
				seedTicket{ID: other, State: crdt.StateOpen},
			)
			before := takeSnapshot(t, store)

			// When
			receipt, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
				Shared:   human(),
				TicketID: tc.inputID,
			})
			// Then
			if err != nil {
				t.Fatalf("ClaimAcquire: %v", err)
			}
			if !strings.HasPrefix(receipt.ClaimToken, "npt_") || len(receipt.ClaimToken) <= len("npt_") {
				t.Fatalf("expected non-empty npt_ claim token, got %q", receipt.ClaimToken)
			}
			requireSame(t, "receipt", core.ClaimReceipt{
				TicketID:    tc.targetID,
				ClaimToken:  receipt.ClaimToken,
				ClaimAuthor: "alice",
				ClaimedAtMS: int64(nowMS),
			}, receipt)

			after := takeSnapshot(t, store)
			requireSame(t, "operations", before.Operations, after.Operations)
			requireSame(t, "claims", []core.ClaimRecord{{
				TicketID:    tc.targetID,
				TokenDigest: core.HashClaimToken(tc.targetID, receipt.ClaimToken),
				ClaimAuthor: "alice",
				ClaimedAtMS: int64(nowMS),
			}}, after.Claims)
		})
	}
}

func TestService_ClaimAcquire_OpenTicket_RemovesReadinessAndOmitsTokenFromReads(t *testing.T) {
	t.Parallel()

	// Given
	const ticket = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, State: crdt.StateOpen})

	// When
	receipt, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
		Shared:   human(),
		TicketID: ticket,
	})
	// Then
	if err != nil {
		t.Fatalf("ClaimAcquire: %v", err)
	}
	after := takeSnapshot(t, store)
	rm := core.BuildReadModel(crdt.Reduce(after.Operations), claimsByTicketID(after.Claims))
	tv := rm.Tickets[ticket]
	if tv == nil {
		t.Fatalf("expected %s in read model", ticket)
	}
	requireSame(t, "ready", false, tv.Ready)
	requireSame(t, "reasons_not_ready", []string{"claimed"}, tv.ReasonsNotReady)
	requireSame(t, "claimed", true, tv.Claimed)
	requireSame(t, "claim_author", new("alice"), tv.ClaimAuthor)
	requireSame(t, "claimed_at", new(int64(nowMS)), tv.ClaimedAtMS)

	// Independent read via TicketShow also omits the secret token.
	shown, err := svc.TicketShow(t.Context(), human(), ticket)
	if err != nil {
		t.Fatalf("TicketShow: %v", err)
	}
	requireSame(t, "shown claimed", true, shown.Claimed)
	requireSame(t, "shown claim_author", new("alice"), shown.ClaimAuthor)
	requireSame(t, "shown claimed_at", new(int64(nowMS)), shown.ClaimedAtMS)
	if strings.Contains(shown.Title+shown.Description+shown.AcceptanceCriteria, receipt.ClaimToken) {
		t.Fatal("TicketShow leaked claim_token")
	}
}

func TestService_ClaimAcquire_AlreadyClaimed_RefusesWithoutAlteringExistingClaim(t *testing.T) {
	t.Parallel()

	// Given
	const ticket = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: ticket, ClaimToken: "token-existing"})
	before := takeSnapshot(t, store)

	// When
	_, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
		Shared:   human(),
		TicketID: ticket,
	})

	// Then
	requireRefused(t, err, core.CategoryClaimConflict, before, takeSnapshot(t, store))
	refusal := asRefusal(t, err)
	if refusal.Context == nil {
		t.Fatal("expected refusal context with existing claim metadata")
	}
	requireSame(t, "context.ticket_id", ticket, refusal.Context.TicketID)
	requireSame(t, "context.claim_author", "claimant", refusal.Context.ClaimAuthor)
	requireSame(t, "context.claimed_at", new(int64(1_700_000_000_000)), refusal.Context.ClaimedAtMS)
	if strings.Contains(refusal.Title+refusal.Detail+refusal.Hint, "token-existing") {
		t.Fatal("refusal leaked existing claim token")
	}
}

func TestService_ClaimAcquire_InvalidTarget_ChangesNothing(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		target string
		want   core.Category
	}{
		{"unknown ticket", "APP-zzzzzz", core.CategoryNotFound},
		{"deleted ticket", "APP-bbbbbb", core.CategoryNotFound},
		{"malformed ID", "APP-nope", core.CategoryValidationError},
		{"ticket of another project", "OTHER-aaaaaa", core.CategoryPrefixMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa"},
				seedTicket{ID: "APP-bbbbbb", Deleted: true},
			)
			before := takeSnapshot(t, store)
			shared := human()
			shared.ExplicitWorkspace = projectDir

			// When
			_, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
				Shared:   shared,
				TicketID: tc.target,
			})

			// Then
			requireRefused(t, err, tc.want, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClaimAcquire_WithLabelGuardrailAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("matching label guardrail succeeds", func(t *testing.T) {
		t.Parallel()

		// Given
		const ticket = "APP-aaaaaa"
		svc, store := newSeededWorkspace(t, seedTicket{
			ID:     ticket,
			Labels: map[string]string{"area": "core", "worker": "agent"},
		})

		// When
		receipt, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
			Shared:   human(),
			TicketID: ticket,
			Labels:   []string{"area:core", "worker:*"},
		})
		// Then
		if err != nil {
			t.Fatalf("ClaimAcquire: %v", err)
		}
		requireSame(t, "ticket_id", ticket, receipt.TicketID)
		requireSame(t, "claims", []string{ticket}, takeSnapshot(t, store).claimedIDs())
	})

	refusals := []struct {
		name   string
		author string
		labels []string
	}{
		{"label guardrail mismatch", "alice", []string{"area:ui"}},
		{"missing author", "", nil},
		{"invalid label filter", "alice", []string{"not-a-filter"}},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			const ticket = "APP-aaaaaa"
			svc, store := newSeededWorkspace(t, seedTicket{
				ID:     ticket,
				Labels: map[string]string{"area": "core"},
			})
			before := takeSnapshot(t, store)
			shared := human()
			shared.Author = tc.author

			// When
			_, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
				Shared:   shared,
				TicketID: ticket,
				Labels:   tc.labels,
			})

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClaimNext_SelectsHighestPriorityThenCanonicalID(t *testing.T) {
	t.Parallel()

	// Given: P0 tickets tie-break by canonical ticket_id ascending (APP-aaaaaa < APP-bbbbbb).
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-cccccc", Priority: crdt.PriorityP1},
		seedTicket{ID: "APP-bbbbbb", Priority: crdt.PriorityP0},
		seedTicket{ID: "APP-aaaaaa", Priority: crdt.PriorityP0},
	)
	before := takeSnapshot(t, store)

	// When
	receipt, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{Shared: human()})
	// Then
	if err != nil {
		t.Fatalf("ClaimNext: %v", err)
	}
	if !strings.HasPrefix(receipt.ClaimToken, "npt_") {
		t.Fatalf("expected npt_ claim token, got %q", receipt.ClaimToken)
	}
	requireSame(t, "selected ticket", "APP-aaaaaa", receipt.TicketID)
	requireSame(t, "claim_author", "alice", receipt.ClaimAuthor)
	requireSame(t, "claimed_at", int64(nowMS), receipt.ClaimedAtMS)

	after := takeSnapshot(t, store)
	requireSame(t, "operations", before.Operations, after.Operations)
	requireSame(t, "claimed IDs", []string{"APP-aaaaaa"}, after.claimedIDs())
	rm := core.BuildReadModel(crdt.Reduce(after.Operations), claimsByTicketID(after.Claims))
	requireSame(t, "claimed ticket ready", false, rm.Tickets["APP-aaaaaa"].Ready)
}

func TestService_ClaimNext_SkipsIneligibleTickets(t *testing.T) {
	t.Parallel()

	// Given: only APP-ffffff (P3) is an eligible ready leaf.
	// APP-jjjjjj is deferred so it blocks APP-hhhhhh and ancestor APP-kkkkkk without itself being ready.
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-aaaaaa", Priority: crdt.PriorityP0, ClaimToken: "token-a"},
		seedTicket{ID: "APP-bbbbbb", Priority: crdt.PriorityP0, State: crdt.StateDeferred},
		seedTicket{ID: "APP-cccccc", Priority: crdt.PriorityP0, State: crdt.StateClosed},
		seedTicket{ID: "APP-dddddd", Priority: crdt.PriorityP0, Deleted: true},
		seedTicket{ID: "APP-eeeeee", Priority: crdt.PriorityP0},
		seedTicket{ID: "APP-gggggg", Priority: crdt.PriorityP4, Parent: "APP-eeeeee", State: crdt.StateDeferred},
		seedTicket{ID: "APP-jjjjjj", Priority: crdt.PriorityP1, State: crdt.StateDeferred},
		seedTicket{ID: "APP-hhhhhh", Priority: crdt.PriorityP0},
		seedTicket{ID: "APP-kkkkkk", Priority: crdt.PriorityP1},
		seedTicket{ID: "APP-mmmmmm", Priority: crdt.PriorityP1, Parent: "APP-kkkkkk"},
		seedTicket{ID: "APP-ffffff", Priority: crdt.PriorityP3},
	)
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
		Shared: human(),
		Source: "APP-hhhhhh",
		Type:   core.RelBlockedBy,
		Target: "APP-jjjjjj",
	}); err != nil {
		t.Fatalf("precondition failed: RelAdd direct blocker: %v", err)
	}
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
		Shared: human(),
		Source: "APP-kkkkkk",
		Type:   core.RelBlockedBy,
		Target: "APP-jjjjjj",
	}); err != nil {
		t.Fatalf("precondition failed: RelAdd ancestor blocker: %v", err)
	}

	// When
	receipt, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{Shared: human()})
	// Then
	if err != nil {
		t.Fatalf("ClaimNext: %v", err)
	}
	requireSame(t, "selected ticket", "APP-ffffff", receipt.TicketID)
	requireSame(t, "claimed IDs", []string{"APP-aaaaaa", "APP-ffffff"}, takeSnapshot(t, store).claimedIDs())
}

func TestService_ClaimNext_LabelFiltersUseANDSemantics(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		labels []string
		wantID string
	}{
		{"exact key:value AND", []string{"area:core", "worker:agent"}, "APP-cccccc"},
		{"wildcard key:* AND", []string{"area:core", "worker:*"}, "APP-aaaaaa"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa", Priority: crdt.PriorityP0, Labels: map[string]string{"area": "core", "worker": "human"}},
				seedTicket{ID: "APP-bbbbbb", Priority: crdt.PriorityP1, Labels: map[string]string{"area": "core"}},
				seedTicket{ID: "APP-cccccc", Priority: crdt.PriorityP2, Labels: map[string]string{"area": "core", "worker": "agent"}},
			)

			// When
			receipt, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{
				Shared: human(),
				Labels: tc.labels,
			})
			// Then
			if err != nil {
				t.Fatalf("ClaimNext: %v", err)
			}
			requireSame(t, "selected ticket", tc.wantID, receipt.TicketID)
		})
	}
}

func TestService_ClaimNext_NoMatchingReadyTicket_ReturnsNoReadyTicket(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		tickets []seedTicket
		labels  []string
	}{
		{"empty workspace", nil, nil},
		{
			"all tickets non-ready",
			[]seedTicket{
				{ID: "APP-aaaaaa", ClaimToken: "token-a"},
				{ID: "APP-bbbbbb", State: crdt.StateDeferred},
				{ID: "APP-cccccc", State: crdt.StateClosed},
				{ID: "APP-dddddd", Deleted: true},
			},
			nil,
		},
		{
			"ready tickets do not match label filter",
			[]seedTicket{
				{ID: "APP-aaaaaa", Labels: map[string]string{"area": "core"}},
			},
			[]string{"area:ui"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, tc.tickets...)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{
				Shared: human(),
				Labels: tc.labels,
			})

			// Then
			requireRefused(t, err, core.CategoryNoReadyTicket, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClaimNext_InvalidRequest_ChangesNothing(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		author string
		labels []string
	}{
		{"missing author", "", nil},
		{"invalid label filter", "alice", []string{"badfilter"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			before := takeSnapshot(t, store)
			shared := human()
			shared.Author = tc.author

			// When
			_, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{
				Shared: shared,
				Labels: tc.labels,
			})

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClaimList_FilteringAndMetadata(t *testing.T) {
	t.Parallel()

	// Given: claimed tickets across states, priorities, and labels, plus unclaimed and deleted tickets.
	seed := []seedTicket{
		{ID: "APP-dddddd", Priority: crdt.PriorityP2, State: crdt.StateOpen, Labels: map[string]string{"area": "core", "worker": "agent"}, ClaimToken: "token-d"},
		{ID: "APP-aaaaaa", Priority: crdt.PriorityP0, State: crdt.StateOpen, Labels: map[string]string{"area": "core", "worker": "human"}, ClaimToken: "token-a"},
		{ID: "APP-bbbbbb", Priority: crdt.PriorityP1, State: crdt.StateDeferred, Labels: map[string]string{"area": "ui", "worker": "agent"}, ClaimToken: "token-b"},
		{ID: "APP-cccccc", Priority: crdt.PriorityP2, State: crdt.StateClosed, Labels: map[string]string{"area": "core", "worker": "agent"}, ClaimToken: "token-c"},
		{ID: "APP-eeeeee", Priority: crdt.PriorityP0, State: crdt.StateOpen, Labels: map[string]string{"area": "core"}},
		{ID: "APP-ffffff", Priority: crdt.PriorityP0, State: crdt.StateOpen, Deleted: true, ClaimToken: "token-f"},
	}

	cases := []struct {
		name    string
		req     core.ClaimListRequest
		wantIDs []string
	}{
		{
			name:    "no filters returns all non-deleted claims in default order",
			req:     core.ClaimListRequest{Shared: human()},
			wantIDs: []string{"APP-aaaaaa", "APP-bbbbbb", "APP-cccccc", "APP-dddddd"},
		},
		{
			name:    "repeatable state uses OR",
			req:     core.ClaimListRequest{Shared: human(), States: []string{"open", "closed"}},
			wantIDs: []string{"APP-aaaaaa", "APP-cccccc", "APP-dddddd"},
		},
		{
			name:    "repeatable priority uses OR",
			req:     core.ClaimListRequest{Shared: human(), Priorities: []string{"P0", "P2"}},
			wantIDs: []string{"APP-aaaaaa", "APP-cccccc", "APP-dddddd"},
		},
		{
			name:    "repeatable label uses AND",
			req:     core.ClaimListRequest{Shared: human(), Labels: []string{"area:core", "worker:*"}},
			wantIDs: []string{"APP-aaaaaa", "APP-cccccc", "APP-dddddd"},
		},
		{
			name: "combined state priority and label use AND across dimensions",
			req: core.ClaimListRequest{
				Shared:     human(),
				States:     []string{"open", "deferred"},
				Priorities: []string{"P1", "P2"},
				Labels:     []string{"area:core", "worker:agent"},
			},
			wantIDs: []string{"APP-dddddd"},
		},
		{
			name:    "no matching claims returns empty slice",
			req:     core.ClaimListRequest{Shared: human(), States: []string{"deferred"}, Labels: []string{"area:core"}},
			wantIDs: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newSeededWorkspace(t, seed...)

			// When
			got, err := svc.ClaimList(t.Context(), tc.req)
			// Then
			if err != nil {
				t.Fatalf("ClaimList: %v", err)
			}
			var gotIDs []string
			for _, tv := range got {
				gotIDs = append(gotIDs, tv.TicketID)
				requireSame(t, "claimed", true, tv.Claimed)
				requireSame(t, "claim_author", new("claimant"), tv.ClaimAuthor)
				requireSame(t, "claimed_at", new(int64(1_700_000_000_000)), tv.ClaimedAtMS)
			}
			requireSame(t, "listed ticket IDs", tc.wantIDs, gotIDs)
			for field := range reflect.TypeFor[core.TicketView]().Fields() {
				if strings.Contains(strings.ToLower(field.Name), "token") {
					t.Fatalf("TicketView must not expose token field %q", field.Name)
				}
			}
		})
	}
}

func TestService_ClaimList_CustomOrderBy(t *testing.T) {
	t.Parallel()

	// Given: claims with distinct authors and timestamps.
	svc, store := newSeededWorkspace(
		t,
		seedTicket{ID: "APP-aaaaaa", Priority: crdt.PriorityP2},
		seedTicket{ID: "APP-bbbbbb", Priority: crdt.PriorityP0},
		seedTicket{ID: "APP-cccccc", Priority: crdt.PriorityP1},
	)
	err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: workspacePath}, func(w core.WriteSession) error {
		claims := []core.ClaimRecord{
			{TicketID: "APP-aaaaaa", TokenDigest: core.HashClaimToken("APP-aaaaaa", "tok-a"), ClaimAuthor: "zoe", ClaimedAtMS: 1_700_000_000_003},
			{TicketID: "APP-bbbbbb", TokenDigest: core.HashClaimToken("APP-bbbbbb", "tok-b"), ClaimAuthor: "bob", ClaimedAtMS: 1_700_000_000_001},
			{TicketID: "APP-cccccc", TokenDigest: core.HashClaimToken("APP-cccccc", "tok-c"), ClaimAuthor: "bob", ClaimedAtMS: 1_700_000_000_002},
		}
		for _, cl := range claims {
			if err := w.PutClaim(cl); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("precondition failed: seed claims: %v", err)
	}

	// When
	got, err := svc.ClaimList(t.Context(), core.ClaimListRequest{
		Shared:  human(),
		OrderBy: []string{"claim_author:asc", "claimed_at:desc"},
	})
	// Then
	if err != nil {
		t.Fatalf("ClaimList: %v", err)
	}
	type listedClaim struct {
		TicketID    string
		ClaimAuthor string
		ClaimedAtMS int64
	}
	gotClaims := make([]listedClaim, 0, len(got))
	for _, tv := range got {
		if tv.ClaimAuthor == nil || tv.ClaimedAtMS == nil {
			t.Fatalf("expected claim metadata on %s, got author=%v at=%v", tv.TicketID, tv.ClaimAuthor, tv.ClaimedAtMS)
		}
		gotClaims = append(gotClaims, listedClaim{
			TicketID:    tv.TicketID,
			ClaimAuthor: *tv.ClaimAuthor,
			ClaimedAtMS: *tv.ClaimedAtMS,
		})
	}
	requireSame(t, "ordered claims", []listedClaim{
		{TicketID: "APP-cccccc", ClaimAuthor: "bob", ClaimedAtMS: 1_700_000_000_002},
		{TicketID: "APP-bbbbbb", ClaimAuthor: "bob", ClaimedAtMS: 1_700_000_000_001},
		{TicketID: "APP-aaaaaa", ClaimAuthor: "zoe", ClaimedAtMS: 1_700_000_000_003},
	}, gotClaims)
}

func TestService_ClaimList_InvalidFilters_ReturnsValidationError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		req  core.ClaimListRequest
	}{
		{"invalid state", core.ClaimListRequest{Shared: human(), States: []string{"bogus"}}},
		{"invalid priority", core.ClaimListRequest{Shared: human(), Priorities: []string{"P9"}}},
		{"invalid label", core.ClaimListRequest{Shared: human(), Labels: []string{"missingcolon"}}},
		{"invalid order-by", core.ClaimListRequest{Shared: human(), OrderBy: []string{"unknown:asc"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "token-a"})
			before := takeSnapshot(t, store)

			// When
			_, err := svc.ClaimList(t.Context(), tc.req)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClaimList_FilterParity(t *testing.T) {
	t.Parallel()

	// Given: hierarchy with root, children, grandchild, deleted parent, dangling-parent child, and cycle.
	seed := []seedTicket{
		{ID: "APP-r00t00", Priority: crdt.PriorityP1, Author: "Alice", ClaimToken: "tok-root"},
		{ID: "APP-ch11d1", Priority: crdt.PriorityP2, Parent: "APP-r00t00", Author: "Alice", Labels: map[string]string{"team": "core"}, ClaimToken: "tok-c1"},
		{ID: "APP-ch11d2", Priority: crdt.PriorityP1, Parent: "APP-r00t00", Author: "Bob", Labels: map[string]string{"team": "ui"}, ClaimToken: "tok-c2"},
		{ID: "APP-grand1", Priority: crdt.PriorityP0, Parent: "APP-ch11d1", Author: "Alice", ClaimToken: "tok-g1"},
		{ID: "APP-de1ete", Deleted: true},
		{ID: "APP-dang1e", Priority: crdt.PriorityP3, Parent: "APP-de1ete", Author: "Alice", ClaimToken: "tok-d1"},
		{ID: "APP-dch11d", Priority: crdt.PriorityP3, Parent: "APP-dang1e", Author: "Alice", ClaimToken: "tok-dc"},
		{ID: "APP-cyc00a", Priority: crdt.PriorityP4, Parent: "APP-cyc00b", Author: "Bob", ClaimToken: "tok-ca"},
		{ID: "APP-cyc00b", Priority: crdt.PriorityP4, Parent: "APP-cyc00a", Author: "Bob", ClaimToken: "tok-cb"},
		{ID: "APP-cch11d", Priority: crdt.PriorityP4, Parent: "APP-cyc00a", Author: "Alice", ClaimToken: "tok-cc"},
	}

	cases := []struct {
		name    string
		req     core.ClaimListRequest
		wantIDs []string
	}{
		{
			name:    "parent matches direct non-deleted children only",
			req:     core.ClaimListRequest{Shared: human(), Parent: "APP-r00t00", ParentSet: true},
			wantIDs: []string{"APP-ch11d2", "APP-ch11d1"},
		},
		{
			name:    "parent plus ancestors=some accepted as redundant",
			req:     core.ClaimListRequest{Shared: human(), Parent: "APP-r00t00", ParentSet: true, Ancestors: []string{"some"}},
			wantIDs: []string{"APP-ch11d2", "APP-ch11d1"},
		},
		{
			name:    "parent matches direct child even when parent has dangling parent",
			req:     core.ClaimListRequest{Shared: human(), Parent: "APP-dang1e", ParentSet: true},
			wantIDs: []string{"APP-dch11d"},
		},
		{
			name:    "parent matches direct child even when parent is in parent_cycle",
			req:     core.ClaimListRequest{Shared: human(), Parent: "APP-cyc00a", ParentSet: true},
			wantIDs: []string{"APP-cch11d", "APP-cyc00b"},
		},
		{
			name:    "ancestors=none excludes dangling-parent and cycle tickets per NP-e76xdq",
			req:     core.ClaimListRequest{Shared: human(), Ancestors: []string{"none"}},
			wantIDs: []string{"APP-r00t00"},
		},
		{
			name:    "ancestors=some excludes dangling-parent ticket itself and includes cycle and children",
			req:     core.ClaimListRequest{Shared: human(), Ancestors: []string{"some"}},
			wantIDs: []string{"APP-grand1", "APP-ch11d2", "APP-ch11d1", "APP-dch11d", "APP-cch11d", "APP-cyc00a", "APP-cyc00b"},
		},
		{
			name:    "descendants=none selects leaf claims including leaf under dangling/cycle",
			req:     core.ClaimListRequest{Shared: human(), Descendants: []string{"none"}},
			wantIDs: []string{"APP-grand1", "APP-ch11d2", "APP-dch11d", "APP-cch11d"},
		},
		{
			name:    "descendants=some selects parents including dangling parent with child and cycle members",
			req:     core.ClaimListRequest{Shared: human(), Descendants: []string{"some"}},
			wantIDs: []string{"APP-r00t00", "APP-ch11d1", "APP-dang1e", "APP-cyc00a", "APP-cyc00b"},
		},
		{
			name:    "ready returns empty because claimed tickets are never ready",
			req:     core.ClaimListRequest{Shared: human(), Ready: true},
			wantIDs: nil,
		},
		{
			name:    "not-ready with created-by matches case-insensitively",
			req:     core.ClaimListRequest{Shared: human(), NotReady: true, CreatedBy: "bOb", CreatedBySet: true},
			wantIDs: []string{"APP-ch11d2", "APP-cyc00a", "APP-cyc00b"},
		},
		{
			name: "combined AND across parent, descendants, priority, label, created-by, not-ready",
			req: core.ClaimListRequest{
				Shared:       human(),
				Parent:       "APP-r00t00",
				ParentSet:    true,
				Descendants:  []string{"some"},
				Priorities:   []string{"P1", "P2"},
				Labels:       []string{"team:core"},
				CreatedBy:    "alice",
				CreatedBySet: true,
				NotReady:     true,
			},
			wantIDs: []string{"APP-ch11d1"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newSeededWorkspace(t, seed...)

			// When
			got, err := svc.ClaimList(t.Context(), tc.req)
			// Then
			if err != nil {
				t.Fatalf("ClaimList: %v", err)
			}
			var gotIDs []string
			for _, tv := range got {
				gotIDs = append(gotIDs, tv.TicketID)
			}
			requireSame(t, "listed ticket IDs", tc.wantIDs, gotIDs)
		})
	}

	errCases := []struct {
		name string
		req  core.ClaimListRequest
		want core.Category
	}{
		{"parent + ancestors=none conflicts", core.ClaimListRequest{Shared: human(), Parent: "APP-r00t00", ParentSet: true, Ancestors: []string{"none"}}, core.CategoryValidationError},
		{"ready + not-ready conflicts", core.ClaimListRequest{Shared: human(), Ready: true, NotReady: true}, core.CategoryValidationError},
		{"explicit empty parent", core.ClaimListRequest{Shared: human(), Parent: "", ParentSet: true}, core.CategoryValidationError},
		{"explicit empty created-by", core.ClaimListRequest{Shared: human(), CreatedBy: "", CreatedBySet: true}, core.CategoryValidationError},
		{"invalid parent syntax", core.ClaimListRequest{Shared: human(), Parent: "bad-id", ParentSet: true}, core.CategoryValidationError},
		{"invalid ancestors value", core.ClaimListRequest{Shared: human(), Ancestors: []string{"all"}}, core.CategoryValidationError},
		{"duplicate descendants value", core.ClaimListRequest{Shared: human(), Descendants: []string{"none", "some"}}, core.CategoryValidationError},
		{"missing parent returns not_found", core.ClaimListRequest{Shared: human(), Parent: "APP-zzzzzz", ParentSet: true}, core.CategoryNotFound},
		{"deleted parent returns not_found", core.ClaimListRequest{Shared: human(), Parent: "APP-de1ete", ParentSet: true}, core.CategoryNotFound},
		{"missing parent with --ready still returns not_found", core.ClaimListRequest{Shared: human(), Parent: "APP-zzzzzz", ParentSet: true, Ready: true}, core.CategoryNotFound},
		{"parent prefix mismatch against explicit workspace", core.ClaimListRequest{Shared: core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir, ExplicitWorkspace: projectDir}, Parent: "OTHER-aaaaaa", ParentSet: true}, core.CategoryPrefixMismatch},
		{"parent prefix mismatch against explicit prefix", core.ClaimListRequest{Shared: core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir, ExplicitPrefix: "APP"}, Parent: "OTHER-aaaaaa", ParentSet: true}, core.CategoryPrefixMismatch},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seed...)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.ClaimList(t.Context(), tc.req)

			// Then
			requireRefused(t, err, tc.want, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClaimAcquire_GuardrailParity(t *testing.T) {
	t.Parallel()

	seed := func() []seedTicket {
		return []seedTicket{
			{ID: "APP-r00t00", Priority: crdt.PriorityP1, State: crdt.StateOpen, Author: "Alice"},
			{ID: "APP-target", Priority: crdt.PriorityP2, State: crdt.StateOpen, Parent: "APP-r00t00", Author: "Alice", Labels: map[string]string{"team": "core", "worker": "agent"}},
			{ID: "APP-parent", Priority: crdt.PriorityP1, State: crdt.StateOpen, Author: "Bob"},
			{ID: "APP-s0b001", Priority: crdt.PriorityP3, State: crdt.StateDeferred, Parent: "APP-parent", Author: "Bob"},
			{ID: "APP-c1a1md", Priority: crdt.PriorityP2, State: crdt.StateOpen, Parent: "APP-r00t00", Author: "Alice", Labels: map[string]string{"team": "core"}, ClaimToken: "tok-existing"},
			{ID: "APP-de1ete", Deleted: true},
			{ID: "APP-dang1e", Priority: crdt.PriorityP3, Parent: "APP-de1ete", Author: "Alice"},
			{ID: "APP-dch11d", Priority: crdt.PriorityP3, Parent: "APP-dang1e", Author: "Alice"},
			{ID: "APP-cyc00a", Priority: crdt.PriorityP4, Parent: "APP-cyc00b", Author: "Bob"},
			{ID: "APP-cyc00b", Priority: crdt.PriorityP4, Parent: "APP-cyc00a", Author: "Bob"},
		}
	}

	t.Run("passing all combined guardrails acquires claim", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(t, seed()...)

		// When
		rec, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
			Shared:       human(),
			TicketID:     "APP-target",
			Labels:       []string{"team:core", "worker:*"},
			Parent:       "APP-r00t00",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Descendants:  []string{"none"},
			States:       []string{"deferred", "open"},
			Priorities:   []string{"P1", "P2"},
			Ready:        true,
			CreatedBy:    "aLiCe",
			CreatedBySet: true,
		})
		// Then
		if err != nil {
			t.Fatalf("ClaimAcquire: %v", err)
		}
		requireSame(t, "ticket_id", "APP-target", rec.TicketID)
		if !slices.Contains(takeSnapshot(t, store).claimedIDs(), "APP-target") {
			t.Fatal("expected APP-target to be claimed")
		}
	})

	t.Run("passing not-ready and descendants=some and ancestors=none on parent ticket", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seed()...)

		// When
		rec, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
			Shared:       human(),
			TicketID:     "APP-parent",
			Ancestors:    []string{"none"},
			Descendants:  []string{"some"},
			NotReady:     true,
			CreatedBy:    "bob",
			CreatedBySet: true,
		})
		// Then
		if err != nil {
			t.Fatalf("ClaimAcquire: %v", err)
		}
		requireSame(t, "ticket_id", "APP-parent", rec.TicketID)
	})

	t.Run("parent guardrail matches direct child of dangling parent and cycle member", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, _ := newSeededWorkspace(t, seed()...)

		// When
		rec1, err1 := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
			Shared:      human(),
			TicketID:    "APP-dch11d",
			Parent:      "APP-dang1e",
			ParentSet:   true,
			Ancestors:   []string{"some"},
			Descendants: []string{"none"},
			NotReady:    true,
		})
		rec2, err2 := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{
			Shared:      human(),
			TicketID:    "APP-cyc00b",
			Parent:      "APP-cyc00a",
			ParentSet:   true,
			Ancestors:   []string{"some"},
			Descendants: []string{"some"},
			NotReady:    true,
		})
		// Then
		if err1 != nil || err2 != nil {
			t.Fatalf("expected dangling/cycle direct-child claims to succeed, got err1=%v err2=%v", err1, err2)
		}
		requireSame(t, "dangling child", "APP-dch11d", rec1.TicketID)
		requireSame(t, "cycle child", "APP-cyc00b", rec2.TicketID)
	})

	guardrailFailures := []struct {
		name string
		req  core.ClaimAcquireRequest
	}{
		{"label mismatch", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Labels: []string{"team:ui"}}},
		{"parent mismatch", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Parent: "APP-parent", ParentSet: true}},
		{"ancestors=none mismatch on child", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Ancestors: []string{"none"}}},
		{"ancestors=some mismatch on root", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-r00t00", Ancestors: []string{"some"}}},
		{"ancestors=none mismatch on dangling-parent ticket", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-dang1e", Ancestors: []string{"none"}}},
		{"ancestors=some mismatch on dangling-parent ticket", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-dang1e", Ancestors: []string{"some"}}},
		{"descendants=some mismatch on leaf", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Descendants: []string{"some"}}},
		{"descendants=none mismatch on parent", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-parent", Descendants: []string{"none"}}},
		{"state mismatch", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", States: []string{"deferred", "closed"}}},
		{"priority mismatch", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Priorities: []string{"P0", "P1"}}},
		{"ready mismatch on parent ticket", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-parent", Ready: true}},
		{"not-ready mismatch on ready leaf", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", NotReady: true}},
		{"created-by mismatch", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", CreatedBy: "bob", CreatedBySet: true}},
		{"guardrail failure takes precedence over claim_conflict (--ready)", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-c1a1md", Ready: true}},
		{"guardrail failure takes precedence over claim_conflict (--priority)", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-c1a1md", Priorities: []string{"P0"}}},
	}

	for _, tc := range guardrailFailures {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seed()...)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.ClaimAcquire(t.Context(), tc.req)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}

	precedenceCases := []struct {
		name string
		req  core.ClaimAcquireRequest
		want core.Category
	}{
		{"passing guardrails on already claimed ticket returns claim_conflict", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-c1a1md", NotReady: true, States: []string{"open"}}, core.CategoryClaimConflict},
		{"missing target returns not_found even with failing guardrail", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-zzzzzz", States: []string{"closed"}}, core.CategoryNotFound},
		{"deleted target returns not_found", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-de1ete", States: []string{"open"}}, core.CategoryNotFound},
		{"missing parent returns not_found before guardrail or claim_conflict", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-c1a1md", Parent: "APP-zzzzzz", ParentSet: true}, core.CategoryNotFound},
		{"deleted parent returns not_found", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Parent: "APP-de1ete", ParentSet: true}, core.CategoryNotFound},
		{"parent prefix mismatch against ticket_id", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Parent: "OTHER-aaaaaa", ParentSet: true}, core.CategoryPrefixMismatch},
		{"ticket_id prefix mismatch against parent", core.ClaimAcquireRequest{Shared: human(), TicketID: "OTHER-target", Parent: "APP-r00t00", ParentSet: true}, core.CategoryPrefixMismatch},
		{"parent + ancestors=none conflicts", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Parent: "APP-r00t00", ParentSet: true, Ancestors: []string{"none"}}, core.CategoryValidationError},
		{"ready + not-ready conflicts", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Ready: true, NotReady: true}, core.CategoryValidationError},
		{"explicit empty parent", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Parent: "", ParentSet: true}, core.CategoryValidationError},
		{"explicit empty created-by", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", CreatedBy: "", CreatedBySet: true}, core.CategoryValidationError},
		{"invalid parent syntax", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Parent: "nope", ParentSet: true}, core.CategoryValidationError},
		{"duplicate ancestors", core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-target", Ancestors: []string{"none", "some"}}, core.CategoryValidationError},
	}

	for _, tc := range precedenceCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seed()...)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.ClaimAcquire(t.Context(), tc.req)

			// Then
			requireRefused(t, err, tc.want, before, takeSnapshot(t, store))
		})
	}
}

func TestService_ClaimNext_FilterParity(t *testing.T) {
	t.Parallel()

	seed := func() []seedTicket {
		return []seedTicket{
			{ID: "APP-r00t00", Priority: crdt.PriorityP0, Author: "Alice"},
			{ID: "APP-ch11d1", Priority: crdt.PriorityP2, Parent: "APP-r00t00", Author: "Alice", Labels: map[string]string{"team": "core", "worker": "agent"}},
			{ID: "APP-ch11d2", Priority: crdt.PriorityP1, Parent: "APP-r00t00", Author: "Bob", Labels: map[string]string{"team": "core", "worker": "agent"}},
			{ID: "APP-r01eaf", Priority: crdt.PriorityP0, Author: "Bob", Labels: map[string]string{"team": "ui"}},
			{ID: "APP-de1ete", Deleted: true},
			{ID: "APP-dang1e", Priority: crdt.PriorityP1, Parent: "APP-de1ete", Author: "Alice"},
			{ID: "APP-dch11d", Priority: crdt.PriorityP1, Parent: "APP-dang1e", Author: "Alice"},
		}
	}

	cases := []struct {
		name   string
		req    core.ClaimNextRequest
		wantID string
	}{
		{
			name:   "ancestors=none selects root leaf",
			req:    core.ClaimNextRequest{Shared: human(), Ancestors: []string{"none"}},
			wantID: "APP-r01eaf",
		},
		{
			name:   "parent selects highest-priority ready direct child",
			req:    core.ClaimNextRequest{Shared: human(), Parent: "APP-r00t00", ParentSet: true},
			wantID: "APP-ch11d2",
		},
		{
			name:   "parent plus ancestors=some accepted as redundant",
			req:    core.ClaimNextRequest{Shared: human(), Parent: "APP-r00t00", ParentSet: true, Ancestors: []string{"some"}},
			wantID: "APP-ch11d2",
		},
		{
			name: "combined parent, priority OR, label AND, created-by case-insensitive",
			req: core.ClaimNextRequest{
				Shared:       human(),
				Parent:       "APP-r00t00",
				ParentSet:    true,
				Priorities:   []string{"P2", "P3"},
				Labels:       []string{"team:core", "worker:*"},
				CreatedBy:    "aLiCe",
				CreatedBySet: true,
			},
			wantID: "APP-ch11d1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newSeededWorkspace(t, seed()...)

			// When
			rec, err := svc.ClaimNext(t.Context(), tc.req)
			// Then
			if err != nil {
				t.Fatalf("ClaimNext: %v", err)
			}
			requireSame(t, "selected ticket", tc.wantID, rec.TicketID)
		})
	}

	errCases := []struct {
		name string
		req  core.ClaimNextRequest
		want core.Category
	}{
		{"no matching priority returns no_ready_ticket", core.ClaimNextRequest{Shared: human(), Priorities: []string{"P4"}}, core.CategoryNoReadyTicket},
		{"no matching created-by returns no_ready_ticket", core.ClaimNextRequest{Shared: human(), CreatedBy: "charlie", CreatedBySet: true}, core.CategoryNoReadyTicket},
		{"existing parent with no ready children (dangling ancestor) returns no_ready_ticket", core.ClaimNextRequest{Shared: human(), Parent: "APP-dang1e", ParentSet: true}, core.CategoryNoReadyTicket},
		{"missing parent returns not_found rather than no_ready_ticket", core.ClaimNextRequest{Shared: human(), Parent: "APP-zzzzzz", ParentSet: true}, core.CategoryNotFound},
		{"deleted parent returns not_found", core.ClaimNextRequest{Shared: human(), Parent: "APP-de1ete", ParentSet: true}, core.CategoryNotFound},
		{"parent prefix mismatch against explicit workspace", core.ClaimNextRequest{Shared: core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir, ExplicitWorkspace: projectDir}, Parent: "OTHER-aaaaaa", ParentSet: true}, core.CategoryPrefixMismatch},
		{"parent prefix mismatch against explicit prefix", core.ClaimNextRequest{Shared: core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir, ExplicitPrefix: "APP"}, Parent: "OTHER-aaaaaa", ParentSet: true}, core.CategoryPrefixMismatch},
		{"parent + ancestors=none conflicts", core.ClaimNextRequest{Shared: human(), Parent: "APP-r00t00", ParentSet: true, Ancestors: []string{"none"}}, core.CategoryValidationError},
		{"explicit empty parent", core.ClaimNextRequest{Shared: human(), Parent: "", ParentSet: true}, core.CategoryValidationError},
		{"explicit empty created-by", core.ClaimNextRequest{Shared: human(), CreatedBy: "", CreatedBySet: true}, core.CategoryValidationError},
		{"invalid parent syntax", core.ClaimNextRequest{Shared: human(), Parent: "bad-id", ParentSet: true}, core.CategoryValidationError},
		{"invalid priority", core.ClaimNextRequest{Shared: human(), Priorities: []string{"P9"}}, core.CategoryValidationError},
		{"invalid ancestors", core.ClaimNextRequest{Shared: human(), Ancestors: []string{"bogus"}}, core.CategoryValidationError},
		{"duplicate ancestors", core.ClaimNextRequest{Shared: human(), Ancestors: []string{"none", "some"}}, core.CategoryValidationError},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seed()...)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.ClaimNext(t.Context(), tc.req)

			// Then
			requireRefused(t, err, tc.want, before, takeSnapshot(t, store))
		})
	}
}

func claimsByTicketID(claims []core.ClaimRecord) map[string]core.ClaimRecord {
	out := make(map[string]core.ClaimRecord, len(claims))
	for _, cl := range claims {
		out[cl.TicketID] = cl
	}
	return out
}

func TestService_Claim_ClockOutsideTheSupportedRange_IsRefused(t *testing.T) {
	t.Parallel()

	claims := []struct {
		name string
		run  func(ctx context.Context, svc *core.Service) (core.ClaimReceipt, error)
	}{
		{"claim acquire", func(ctx context.Context, svc *core.Service) (core.ClaimReceipt, error) {
			return svc.ClaimAcquire(ctx, core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-aaaaaa"})
		}},
		{"claim next", func(ctx context.Context, svc *core.Service) (core.ClaimReceipt, error) {
			return svc.ClaimNext(ctx, core.ClaimNextRequest{Shared: human()})
		}},
	}
	clocks := []struct {
		name        string
		nowMS       int64
		wantRefusal bool
	}{
		{"one millisecond before the epoch", -1, true},
		{"the epoch", 0, false},
		{"the last supported millisecond", core.MaxSupportedTimestampMS, false},
		{"one millisecond past the ceiling", core.MaxSupportedTimestampMS + 1, true},
	}

	for _, claim := range claims {
		for _, clock := range clocks {
			t.Run(claim.name+"/"+clock.name, func(t *testing.T) {
				t.Parallel()

				// Given
				_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
				svc := core.NewService(store, store, store, store, store, fixedClock{t: time.UnixMilli(clock.nowMS)}, cryptoRNG{})
				before := takeSnapshot(t, store)

				// When
				receipt, err := claim.run(t.Context(), svc)

				// Then
				after := takeSnapshot(t, store)
				if clock.wantRefusal {
					requireRefused(t, err, core.CategoryStorageError, before, after)
					if refusal := asRefusal(t, err); refusal.Reason != "io_error" {
						t.Fatalf("expected reason io_error, got %v", refusal)
					}
					requireSame(t, "receipt of a refused claim", core.ClaimReceipt{}, receipt)
					return
				}
				if err != nil {
					t.Fatalf("expected the claim to succeed: %v", err)
				}
				if len(after.Claims) != 1 || after.Claims[0].ClaimedAtMS != clock.nowMS || receipt.ClaimedAtMS != clock.nowMS {
					t.Fatalf("expected claimed_at %d, got receipt=%+v claims=%+v", clock.nowMS, receipt, after.Claims)
				}
			})
		}
	}
}
