package np

import (
	"context"

	"github.com/urfave/cli/v3"
)

func buildReadyCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"ready",
		"List ready leaf tickets in default ticket order",
		false,
		[]cli.Flag{
			&cli.StringSliceFlag{
				Name:  "label",
				Usage: "Filter by label (key:value or key:*); repeatable",
			},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ready"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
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
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			tickets, err := ws.ListReady(ctx, labels)
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, toTicketSummarySlice(tickets))
		},
	)
}
