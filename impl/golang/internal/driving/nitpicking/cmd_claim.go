package nitpicking

import (
	"context"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildClaimGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"claim",
		"List, acquire, release, and force-break local claims",
		buildClaimListCommand(state),
		buildClaimAcquireCommand(state),
		buildClaimNextCommand(state),
		buildClaimReleaseCommand(state),
		buildClaimBreakCommand(state),
	)
}

func buildClaimListCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "state", Usage: "Filter by state: open, deferred, or closed (repeatable, OR semantics)"},
		&cli.StringSliceFlag{Name: "label", Usage: "Filter by label (key:value or key:*; repeatable with AND semantics)"},
		&cli.StringSliceFlag{Name: "priority", Usage: "Filter by priority P0..P4 (repeatable, OR semantics)"},
	}

	return newLeafCommand(
		state,
		"list",
		"List tickets holding active local claims (claim tokens omitted)",
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "claim list"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			states, err := parseStates(cmd.StringSlice("state"), command)
			if err != nil {
				return err
			}
			labels, err := parseLabelFilters(cmd.StringSlice("label"), command)
			if err != nil {
				return err
			}
			priorities, err := parsePriorities(cmd.StringSlice("priority"), command)
			if err != nil {
				return err
			}

			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			tickets, err := ws.ListTickets(ctx, domain.ListTicketsFilter{
				States:     states,
				Labels:     labels,
				Priorities: priorities,
				Claimed:    new(true),
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderClaimList(st.rt.Stdout, st.rt.displayConfig(), tickets), command)
		},
	)
}

func buildClaimAcquireCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "label", Usage: "Optional label guardrail (repeatable, AND semantics)"},
	}

	return newPositionalLeafCommand(
		state,
		"acquire",
		"Acquire an exclusive local claim on a specific ticket",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "claim acquire"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			labels, err := parseLabelFilters(cmd.StringSlice("label"), command)
			if err != nil {
				return err
			}
			ticketID := cmd.Args().First()
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			res, err := ws.ClaimByID(ctx, ticketID, sf.Author, labels)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderClaimTokenBlock(
				st.rt.Stdout, st.rt.displayConfig(), "Claimed", res.Ticket.ID, render.FormatUTC(res.ClaimedAt), res.ClaimToken,
			), command)
		},
	)
}

func buildClaimNextCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "label", Usage: "Optional label filter (repeatable, AND semantics)"},
	}

	return newLeafCommand(
		state,
		"next",
		"Atomically claim the first ready ticket in default ticket order",
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "claim next"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			labels, err := parseLabelFilters(cmd.StringSlice("label"), command)
			if err != nil {
				return err
			}
			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			res, err := ws.ClaimNextReady(ctx, sf.Author, labels)
			if err != nil {
				return mapClaimNextError(err, command)
			}
			return renderResult(render.RenderClaimTokenBlock(
				st.rt.Stdout, st.rt.displayConfig(), "Claimed", res.Ticket.ID, render.FormatUTC(res.ClaimedAt), res.ClaimToken,
			), command)
		},
	)
}

func buildClaimReleaseCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "claim-token", Required: true, Usage: "Secret claim token"},
	}

	return newPositionalLeafCommand(
		state,
		"release",
		"Explicitly release an active local claim using its claim token",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "claim release"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			ticketID := cmd.Args().First()
			claimToken := cmd.String("claim-token")
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			if err := ws.ReleaseClaim(ctx, ticketID, claimToken); err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderClaimReleased(st.rt.Stdout, st.rt.displayConfig(), ticketID), command)
		},
	)
}

func buildClaimBreakCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"break",
		"Force-release any active local claim on a ticket without its claim token",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{},
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "claim break"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			ticketID := cmd.Args().First()
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			res, err := ws.BreakClaim(ctx, ticketID)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderClaimBroken(st.rt.Stdout, st.rt.displayConfig(), ticketID, res), command)
		},
	)
}
