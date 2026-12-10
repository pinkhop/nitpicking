package np

import (
	"context"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildTicketGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"ticket",
		"Create, inspect, update, and view history or progress of tickets",
		buildTicketCreateCommand(state),
		buildTicketShowCommand(state),
		buildTicketUpdateCommand(state),
		buildTicketHistoryCommand(state),
		buildTicketProgressCommand(state),
	)
}

func buildTicketCreateCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"create",
		"Create an open or deferred ticket from stdin JSON (description and acceptance_criteria are GFM)",
		true,
		pairedBoolFlags("claim", "Atomically claim the created ticket", "Do not claim the created ticket"),
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket create"
			claim, err := resolvePairedBool(cmd, "claim", false, command)
			if err != nil {
				return err
			}
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			input, err := decodeCreateTicketPayload(st.rt, command)
			if err != nil {
				return err
			}
			input.Claim = claim
			input.Author = sf.Author

			var ids []idRef
			if input.Parent != nil {
				ids = append(ids, idRef{Raw: *input.Parent, Field: "parent"})
			}

			ws, err := openWorkspace(ctx, st.rt, sf, ids, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			res, err := ws.CreateTicket(ctx, input)
			if err != nil {
				return toCLIError(err, command)
			}

			if claim {
				var claimedAt string
				if res.Ticket.ClaimedAt != nil {
					claimedAt = formatTimestamp(*res.Ticket.ClaimedAt)
				}
				return writeStdout(st.rt, command, createClaimReceipt{
					TicketID:   res.Ticket.ID,
					CreatedAt:  formatTimestamp(res.Ticket.CreatedAt),
					ClaimToken: res.ClaimToken,
					ClaimedAt:  claimedAt,
				})
			}
			return writeStdout(st.rt, command, createReceipt{
				TicketID:  res.Ticket.ID,
				CreatedAt: formatTimestamp(res.Ticket.CreatedAt),
			})
		},
	)
}

func buildTicketShowCommand(state *runState) *cli.Command {
	flags := pairedBoolFlags("include-comments", "Include full comment bodies", "Return comment summaries without bodies (default)")

	return newPositionalLeafCommand(
		state,
		"show",
		"Show complete detail for a ticket (description, acceptance_criteria, and comment body are verbatim GFM)",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		false,
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket show"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			includeComments, err := resolvePairedBool(cmd, "include-comments", false, command)
			if err != nil {
				return err
			}
			ticketID := cmd.Args().First()
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			t, err := ws.GetTicket(ctx, ticketID)
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, toTicketDTO(t, includeComments))
		},
	)
}

func buildTicketUpdateCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"update",
		"Partially update ticket fields or parent from stdin JSON (description and acceptance_criteria are GFM)",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		true,
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket update"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			ticketID := cmd.Args().First()
			patch, parentID, err := decodeUpdateTicketPayload(st.rt, command)
			if err != nil {
				return err
			}
			ids := []idRef{{Raw: ticketID, Field: "ticket_id"}}
			if parentID != nil {
				ids = append(ids, idRef{Raw: *parentID, Field: "parent"})
			}

			ws, err := openWorkspace(ctx, st.rt, sf, ids, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			if _, err := ws.UpdateTicket(ctx, ticketID, patch, sf.Author); err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, emptyObject{})
		},
	)
}

func buildTicketHistoryCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"history",
		"Show durable operation-stamp audit history for a ticket",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		false,
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket history"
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
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			entries, err := ws.GetHistory(ctx, ticketID)
			if err != nil {
				return toCLIError(err, command)
			}
			out := make([]historyEntryDTO, len(entries))
			for i, e := range entries {
				out[i] = toHistoryEntryDTO(e)
			}
			return writeStdout(st.rt, command, out)
		},
	)
}

func buildTicketProgressCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"progress",
		"Show non-deleted descendant counts by state for a ticket",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		false,
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket progress"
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
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			canonID, err := nitpicking.ParseTicketID(ticketID, "", "ticket_id")
			if err != nil {
				return toCLIError(err, command)
			}
			prog, err := ws.GetDescendantProgress(ctx, ticketID)
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, progressResponse{
				TicketID:          canonID,
				Open:              prog.Open,
				Deferred:          prog.Deferred,
				Closed:            prog.Closed,
				Total:             prog.Total,
				DescendantsClosed: prog.DescendantsClosed,
			})
		},
	)
}
