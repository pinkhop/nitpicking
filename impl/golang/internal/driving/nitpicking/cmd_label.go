package nitpicking

import (
	"context"
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildLabelGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"label",
		"Set, remove, propagate, and list workspace labels",
		buildLabelSetCommand(state),
		buildLabelRemoveCommand(state),
		buildLabelPropagateCommand(state),
		buildLabelListCommand(state),
	)
}

func buildLabelSetCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "ticket", Required: true, Usage: "Target ticket ID"},
	}

	return newPositionalLeafCommand(
		state,
		"set",
		"Attach or replace a workspace-owned key:value label on a ticket",
		positionalArg{usage: "<label>", field: "label", required: true},
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "label set"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			lbl, err := domain.ParseLabelPair(cmd.Args().First(), "label")
			if err != nil {
				return toCLIError(err, command)
			}
			ticketID := cmd.String("ticket")
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			if err := ws.SetLabel(ctx, ticketID, lbl.Key, lbl.Value, sf.Author); err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderLabelMutation(st.rt.Stdout, st.rt.displayConfig(), "Set", ticketID, lbl.Key+":"+lbl.Value), command)
		},
	)
}

func buildLabelRemoveCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "ticket", Required: true, Usage: "Target ticket ID"},
	}

	return newPositionalLeafCommand(
		state,
		"remove",
		"Remove a label key from a ticket ASCII case-insensitively",
		positionalArg{usage: "<key>", field: "key", required: true},
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "label remove"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			key := cmd.Args().First()
			if err := domain.ValidateLabelKey(key, "key"); err != nil {
				return toCLIError(err, command)
			}
			ticketID := cmd.String("ticket")
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			if err := ws.RemoveLabel(ctx, ticketID, key, sf.Author); err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderLabelMutation(st.rt.Stdout, st.rt.displayConfig(), "Removed", ticketID, key), command)
		},
	)
}

func buildLabelPropagateCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "ticket", Required: true, Usage: "Parent ticket ID"},
	}

	return newPositionalLeafCommand(
		state,
		"propagate",
		"Propagate a parent ticket's label down to descendants",
		positionalArg{usage: "<key>", field: "key", required: true},
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "label propagate"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			key := cmd.Args().First()
			if err := domain.ValidateLabelKey(key, "key"); err != nil {
				return toCLIError(err, command)
			}
			ticketID := cmd.String("ticket")
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			res, err := ws.PropagateLabel(ctx, ticketID, key, sf.Author)
			if err != nil {
				return toCLIError(err, command)
			}

			updated := slices.Clone(res.UpdatedIDs)
			slices.Sort(updated)
			skipped := slices.Clone(res.SkippedIDs)
			slices.Sort(skipped)

			rows := make([]render.ActionDeltaRow, 0, len(updated)+len(skipped))
			for _, id := range updated {
				rows = append(rows, render.ActionDeltaRow{TicketID: id, Outcome: "updated " + key})
			}
			for _, id := range skipped {
				rows = append(rows, render.ActionDeltaRow{TicketID: id, Outcome: "skipped (already matching)"})
			}
			return renderResult(render.RenderActionDelta(st.rt.Stdout, st.rt.displayConfig(), rows, render.ActionDeltaOptions{
				EmptyMessage: fmt.Sprintf("No descendants affected for label %q on %s.", key, ticketID),
				Summary:      fmt.Sprintf("Updated %d descendants, skipped %d", len(updated), len(skipped)),
			}), command)
		},
	)
}

func buildLabelListCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"list",
		"Discover all in-use lowercase label keys and value usage counts",
		sharedFlagRequirements{},
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "label list"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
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

			labels, err := ws.ListLabels(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderLabelList(st.rt.Stdout, st.rt.displayConfig(), labels), command)
		},
	)
}
