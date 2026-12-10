package np

import (
	"context"

	"github.com/urfave/cli/v3"
)

func buildClaimGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"claim",
		"Acquire or release local work claims",
		buildClaimAcquireCommand(state),
		buildClaimNextCommand(state),
		buildClaimReleaseCommand(state),
	)
}

func buildClaimAcquireCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"acquire",
		"Acquire an exclusive local claim on a specific ticket",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		true,
		[]cli.Flag{
			&cli.StringSliceFlag{
				Name:  "label",
				Usage: "Guardrail label filter (key:value or key:*); repeatable",
			},
		},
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
			return writeStdout(st.rt, command, claimAcquireReceipt{
				ClaimToken: res.ClaimToken,
				ClaimedAt:  formatTimestamp(res.ClaimedAt),
			})
		},
	)
}

func buildClaimNextCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"next",
		"Atomically claim the first ready ticket in default ticket order",
		true,
		[]cli.Flag{
			&cli.StringSliceFlag{
				Name:  "label",
				Usage: "Filter ready tickets by label (key:value or key:*); repeatable",
			},
		},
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
			return writeStdout(st.rt, command, claimNextReceipt{
				TicketID:   res.Ticket.ID,
				ClaimToken: res.ClaimToken,
				ClaimedAt:  formatTimestamp(res.ClaimedAt),
			})
		},
	)
}

func buildClaimReleaseCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"release",
		"Release an active local claim using its claim token",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		false,
		[]cli.Flag{
			&cli.StringFlag{
				Name:     "claim-token",
				Required: true,
				Usage:    "Secret claim token returned when the claim was acquired",
			},
		},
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
			return writeStdout(st.rt, command, emptyObject{})
		},
	)
}
