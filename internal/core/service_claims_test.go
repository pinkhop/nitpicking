package core_test

import (
	"strings"
	"testing"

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
