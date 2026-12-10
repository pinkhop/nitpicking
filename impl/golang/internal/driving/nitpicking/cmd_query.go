package nitpicking

import (
	"context"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildQueryGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"query",
		"List, search, and tally workspace tickets",
		buildQueryListCommand(state),
		buildQueryBlockedCommand(state),
		buildQueryClosableCommand(state),
		buildQuerySearchCommand(state),
		buildQueryTallyCommand(state),
	)
}

func parseStates(raws []string, command string) ([]domain.State, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	states := make([]domain.State, len(raws))
	for i, raw := range raws {
		s := domain.State(raw)
		if err := domain.ValidateState(s, "state"); err != nil {
			return nil, toCLIError(err, command)
		}
		states[i] = s
	}
	return states, nil
}

func parsePriorities(raws []string, command string) ([]domain.Priority, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	priorities := make([]domain.Priority, len(raws))
	for i, raw := range raws {
		p, err := domain.ParsePriority(raw)
		if err != nil {
			return nil, toCLIError(err, command)
		}
		priorities[i] = p
	}
	return priorities, nil
}

func buildQueryListCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "state", Usage: "Filter by state: open, deferred, or closed (repeatable, OR semantics)"},
		&cli.StringSliceFlag{Name: "label", Usage: "Filter by label key:value or key:* (repeatable, AND semantics)"},
		&cli.StringSliceFlag{Name: "priority", Usage: "Filter by priority P0..P4 (repeatable, OR semantics)"},
		&cli.StringFlag{Name: "parent", Usage: "Filter by direct non-deleted children of parent ticket ID"},
		&cli.BoolFlag{Name: "root", Usage: "Filter to tickets with no parent"},
		&cli.BoolFlag{Name: "claimed", Usage: "Filter to actively claimed tickets"},
		&cli.BoolFlag{Name: "unclaimed", Usage: "Filter to unclaimed tickets"},
		&cli.BoolFlag{Name: "ready", Usage: "Filter to ready leaf tickets"},
		&cli.BoolFlag{Name: "not-ready", Usage: "Filter to non-ready tickets"},
		&cli.StringFlag{Name: "created-by", Usage: "Filter by creating author"},
	}
	flags = append(flags, pairedBoolFlags("trunc", "Truncate long titles to fit terminal width (default on TTY)", "Show full untruncated titles")...)

	return newLeafCommand(
		state,
		"list",
		"List non-deleted tickets matching composable filters in default order",
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "query list"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			trunc, err := resolvePairedBool(cmd, "trunc", true, command)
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

			hasParent := cmd.IsSet("parent")
			rootOnly := cmd.Bool("root")
			if hasParent && rootOnly {
				return validationErr("--parent and --root are mutually exclusive", "", "--parent", command)
			}
			claimed := cmd.Bool("claimed")
			unclaimed := cmd.Bool("unclaimed")
			if claimed && unclaimed {
				return validationErr("--claimed and --unclaimed are mutually exclusive", "", "--claimed", command)
			}
			ready := cmd.Bool("ready")
			notReady := cmd.Bool("not-ready")
			if ready && notReady {
				return validationErr("--ready and --not-ready are mutually exclusive", "", "--ready", command)
			}

			var createdBy string
			if cmd.IsSet("created-by") {
				createdBy = cmd.String("created-by")
				if err := domain.ValidateAuthor(createdBy); err != nil {
					return toCLIError(err, command)
				}
			}

			var ids []idRef
			var parentPtr *string
			if hasParent {
				p := cmd.String("parent")
				parentPtr = &p
				ids = append(ids, idRef{Raw: p, Field: "parent"})
			}

			var claimedPtr *bool
			if claimed {
				claimedPtr = new(true)
			} else if unclaimed {
				claimedPtr = new(false)
			}

			var readyPtr *bool
			if ready {
				readyPtr = new(true)
			} else if notReady {
				readyPtr = new(false)
			}

			ws, err := openWorkspace(ctx, st.rt, sf, ids, command)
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
				Parent:     parentPtr,
				RootOnly:   rootOnly,
				Claimed:    claimedPtr,
				Ready:      readyPtr,
				Author:     createdBy,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderTicketList(
				st.rt.Stdout,
				st.rt.displayConfig(),
				tickets,
				trunc,
				"No tickets matched.",
				"Run nitpicking query list without filters to view all tickets.",
			), command)
		},
	)
}

func buildQueryBlockedCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "label", Usage: "Filter by label (key:value or key:*; repeatable with AND semantics)"},
	}
	flags = append(flags, pairedBoolFlags("trunc", "Truncate long titles to fit terminal width (default on TTY)", "Show full untruncated titles")...)

	return newLeafCommand(
		state,
		"blocked",
		"Display open blocked tickets with direct and inherited unresolved blocker IDs",
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "query blocked"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			trunc, err := resolvePairedBool(cmd, "trunc", true, command)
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

			blocked, err := ws.ListBlocked(ctx, labels)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderBlocked(st.rt.Stdout, st.rt.displayConfig(), blocked, trunc), command)
		},
	)
}

func buildQueryClosableCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "label", Usage: "Filter by label (key:value or key:*; repeatable with AND semantics)"},
	}
	flags = append(flags, pairedBoolFlags("trunc", "Truncate long titles to fit terminal width (default on TTY)", "Show full untruncated titles")...)

	return newLeafCommand(
		state,
		"closable",
		"Display open non-leaf tickets whose descendants are all closed",
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "query closable"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			trunc, err := resolvePairedBool(cmd, "trunc", true, command)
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

			openTickets, err := ws.ListTickets(ctx, domain.ListTicketsFilter{
				States: []domain.State{domain.StateOpen},
				Labels: labels,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			closable := make([]domain.Ticket, 0, len(openTickets))
			for _, t := range openTickets {
				if slices.Contains(t.ReasonsNotReady, domain.ReasonDescendantsClosed) {
					closable = append(closable, t)
				}
			}
			return renderResult(render.RenderTicketList(
				st.rt.Stdout,
				st.rt.displayConfig(),
				closable,
				trunc,
				"No closable parent tickets matched.",
				"",
			), command)
		},
	)
}

func buildQuerySearchCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "state", Usage: "Filter by state: open, deferred, or closed (repeatable, OR semantics)"},
		&cli.StringSliceFlag{Name: "label", Usage: "Filter by label (key:value or key:*; repeatable with AND semantics)"},
	}
	flags = append(flags, pairedBoolFlags("include-comments", "Also search comment bodies", "Search ticket fields only (default)")...)
	flags = append(flags, pairedBoolFlags("trunc", "Truncate long titles to fit terminal width (default on TTY)", "Show full untruncated titles")...)

	return newPositionalLeafCommand(
		state,
		"search",
		"Search tickets across text fields and optional comments",
		positionalArg{usage: "<query>", field: "query", required: true},
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "query search"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			includeComments, err := resolvePairedBool(cmd, "include-comments", false, command)
			if err != nil {
				return err
			}
			trunc, err := resolvePairedBool(cmd, "trunc", true, command)
			if err != nil {
				return err
			}
			query := cmd.Args().First()
			if err := domain.ValidateNonWhitespaceText(query, "query"); err != nil {
				return toCLIError(err, command)
			}
			states, err := parseStates(cmd.StringSlice("state"), command)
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

			tickets, err := ws.SearchTickets(ctx, query, domain.SearchTicketsOptions{
				States:          states,
				Labels:          labels,
				IncludeComments: includeComments,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderSearchTickets(st.rt.Stdout, st.rt.displayConfig(), tickets, trunc), command)
		},
	)
}

func buildQueryTallyCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"tally",
		"Display workspace-wide ticket counts by state, readiness, claims, and reasons_not_ready",
		sharedFlagRequirements{},
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "query tally"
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

			tally, err := ws.GetTally(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderTally(st.rt.Stdout, st.rt.displayConfig(), tally), command)
		},
	)
}
