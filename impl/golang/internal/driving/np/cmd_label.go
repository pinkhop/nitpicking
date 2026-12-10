package np

import (
	"context"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildLabelGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"label",
		"Attach, remove, propagate, and list ticket labels",
		buildLabelSetCommand(state),
		buildLabelRemoveCommand(state),
		buildLabelPropagateCommand(state),
		buildLabelListCommand(state),
	)
}

func buildLabelSetCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"set",
		"Attach or replace a key:value label on a ticket",
		positionalArg{usage: "<label>", field: "label", required: true},
		true,
		[]cli.Flag{
			&cli.StringFlag{Name: "ticket", Required: true, Usage: "Target ticket ID"},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "label set"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			lbl, err := nitpicking.ParseLabelPair(cmd.Args().First(), "label")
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
			return writeStdout(st.rt, command, emptyObject{})
		},
	)
}

func buildLabelRemoveCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"remove",
		"Remove a label key from a ticket (ASCII case-insensitive)",
		positionalArg{usage: "<key>", field: "key", required: true},
		true,
		[]cli.Flag{
			&cli.StringFlag{Name: "ticket", Required: true, Usage: "Target ticket ID"},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "label remove"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			key := cmd.Args().First()
			if err := nitpicking.ValidateLabelKey(key, "key"); err != nil {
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
			return writeStdout(st.rt, command, emptyObject{})
		},
	)
}

func buildLabelPropagateCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"propagate",
		"Propagate a parent ticket's label down to descendants",
		positionalArg{usage: "<key>", field: "key", required: true},
		true,
		[]cli.Flag{
			&cli.StringFlag{Name: "ticket", Required: true, Usage: "Parent ticket ID"},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "label propagate"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			key := cmd.Args().First()
			if err := nitpicking.ValidateLabelKey(key, "key"); err != nil {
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
			return writeStdout(st.rt, command, propagateLabelResponse{
				UpdatedIDs: nonNilStrings(res.UpdatedIDs),
				SkippedIDs: nonNilStrings(res.SkippedIDs),
			})
		},
	)
}

func buildLabelListCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"list",
		"Discover all in-use lowercase label keys and value usage counts by state",
		false,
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

			summaries, err := ws.ListLabels(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			out := make([]labelSummaryDTO, len(summaries))
			for i, s := range summaries {
				vals := make([]labelValueCountDTO, len(s.Values))
				for j, v := range s.Values {
					vals[j] = labelValueCountDTO{
						Value:    v.Value,
						Total:    v.Open + v.Deferred + v.Closed,
						Open:     v.Open,
						Deferred: v.Deferred,
						Closed:   v.Closed,
					}
				}
				out[i] = labelSummaryDTO{Key: s.Key, Values: vals}
			}
			return writeStdout(st.rt, command, out)
		},
	)
}
