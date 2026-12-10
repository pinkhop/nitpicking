package nitpicking

import (
	"context"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	"github.com/urfave/cli/v3"
)

func buildReadyCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{
			Name:  "label",
			Usage: "Filter by label (key:value or key:*; repeatable with AND semantics)",
		},
	}
	flags = append(flags, pairedBoolFlags("trunc", "Truncate long titles to fit terminal width (default on TTY)", "Show full untruncated titles")...)

	return newLeafCommand(
		state,
		"ready",
		"Display ready leaf tickets in default ticket order",
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ready"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			trunc, err := resolvePairedBool(cmd, "trunc", true, command)
			if err != nil {
				return err
			}
			filters, err := parseLabelFilters(cmd.StringSlice("label"), command)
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

			tickets, err := ws.ListReady(ctx, filters)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderReady(st.rt.Stdout, st.rt.displayConfig(), tickets, trunc), command)
		},
	)
}
