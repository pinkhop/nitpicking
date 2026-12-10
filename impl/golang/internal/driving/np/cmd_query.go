package np

import (
	"context"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildQueryGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"query",
		"List, search, and summarize workspace tickets",
		buildQueryListCommand(state),
		buildQueryBlockedCommand(state),
		buildQueryClosableCommand(state),
		buildQuerySearchCommand(state),
		buildQueryTallyCommand(state),
	)
}

func parseStatesFlag(raws []string, command string) ([]nitpicking.State, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	states := make([]nitpicking.State, len(raws))
	for i, raw := range raws {
		s := nitpicking.State(raw)
		if err := nitpicking.ValidateState(s, "state"); err != nil {
			return nil, toCLIError(err, command)
		}
		states[i] = s
	}
	return states, nil
}

func parsePrioritiesFlag(raws []string, command string) ([]nitpicking.Priority, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	priorities := make([]nitpicking.Priority, len(raws))
	for i, raw := range raws {
		p, err := nitpicking.ParsePriority(raw)
		if err != nil {
			return nil, toCLIError(err, command)
		}
		priorities[i] = p
	}
	return priorities, nil
}

func buildQueryListCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"list",
		"List non-deleted tickets matching composable filters",
		false,
		[]cli.Flag{
			&cli.StringSliceFlag{Name: "state", Usage: "Filter by state (open, deferred, closed); repeatable"},
			&cli.StringSliceFlag{Name: "label", Usage: "Filter by label (key:value or key:*); repeatable"},
			&cli.StringSliceFlag{Name: "priority", Usage: "Filter by priority (P0..P4); repeatable"},
			&cli.StringFlag{Name: "parent", Usage: "Filter to direct children of ticket ID"},
			&cli.BoolFlag{Name: "root", Usage: "Filter to root tickets (parent is null)"},
			&cli.BoolFlag{Name: "claimed", Usage: "Filter to claimed tickets"},
			&cli.BoolFlag{Name: "unclaimed", Usage: "Filter to unclaimed tickets"},
			&cli.BoolFlag{Name: "ready", Usage: "Filter to ready tickets"},
			&cli.BoolFlag{Name: "not-ready", Usage: "Filter to non-ready tickets"},
			&cli.StringFlag{Name: "created-by", Usage: "Filter by creating author"},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "query list"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}

			hasParent := cmd.IsSet("parent")
			hasRoot := cmd.Bool("root")
			if hasParent && hasRoot {
				return validationErr("--parent and --root are mutually exclusive", "", "--root", command)
			}
			isClaimed := cmd.Bool("claimed")
			isUnclaimed := cmd.Bool("unclaimed")
			if isClaimed && isUnclaimed {
				return validationErr("--claimed and --unclaimed are mutually exclusive", "", "--unclaimed", command)
			}
			isReady := cmd.Bool("ready")
			isNotReady := cmd.Bool("not-ready")
			if isReady && isNotReady {
				return validationErr("--ready and --not-ready are mutually exclusive", "", "--not-ready", command)
			}

			states, err := parseStatesFlag(cmd.StringSlice("state"), command)
			if err != nil {
				return err
			}
			labels, err := parseLabelFilters(cmd.StringSlice("label"), command)
			if err != nil {
				return err
			}
			priorities, err := parsePrioritiesFlag(cmd.StringSlice("priority"), command)
			if err != nil {
				return err
			}

			var createdBy string
			if cmd.IsSet("created-by") {
				createdBy = cmd.String("created-by")
				if err := nitpicking.ValidateAuthor(createdBy); err != nil {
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
			if isClaimed {
				claimedPtr = new(true)
			} else if isUnclaimed {
				claimedPtr = new(false)
			}

			var readyPtr *bool
			if isReady {
				readyPtr = new(true)
			} else if isNotReady {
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

			tickets, err := ws.ListTickets(ctx, nitpicking.ListTicketsFilter{
				States:     states,
				Labels:     labels,
				Priorities: priorities,
				Parent:     parentPtr,
				RootOnly:   hasRoot,
				Claimed:    claimedPtr,
				Ready:      readyPtr,
				Author:     createdBy,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, toTicketSummarySlice(tickets))
		},
	)
}

func buildQueryBlockedCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"blocked",
		"List open blocked tickets with direct and inherited unresolved blockers",
		false,
		[]cli.Flag{
			&cli.StringSliceFlag{Name: "label", Usage: "Filter by label (key:value or key:*); repeatable"},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "query blocked"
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

			blocked, err := ws.ListBlocked(ctx, labels)
			if err != nil {
				return toCLIError(err, command)
			}
			out := make([]blockedTicketDTO, len(blocked))
			for i, b := range blocked {
				out[i] = blockedTicketDTO{
					TicketID:            b.Ticket.ID,
					Title:               b.Ticket.Title,
					Priority:            b.Ticket.Priority,
					Claimed:             b.Ticket.Claimed,
					DirectBlockerIDs:    nonNilStrings(b.DirectBlockerIDs),
					InheritedBlockerIDs: nonNilStrings(b.InheritedBlockerIDs),
				}
			}
			return writeStdout(st.rt, command, out)
		},
	)
}

func buildQueryClosableCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"closable",
		"List open parent tickets whose descendants are all closed",
		false,
		[]cli.Flag{
			&cli.StringSliceFlag{Name: "label", Usage: "Filter by label (key:value or key:*); repeatable"},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "query closable"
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

			tickets, err := ws.ListTickets(ctx, nitpicking.ListTicketsFilter{
				States: []nitpicking.State{nitpicking.StateOpen},
				Labels: labels,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			closable := make([]nitpicking.Ticket, 0)
			for _, t := range tickets {
				if slices.Contains(t.ReasonsNotReady, nitpicking.ReasonDescendantsClosed) {
					closable = append(closable, t)
				}
			}
			return writeStdout(st.rt, command, toTicketSummarySlice(closable))
		},
	)
}

func buildQuerySearchCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "state", Usage: "Filter by state (open, deferred, closed); repeatable"},
		&cli.StringSliceFlag{Name: "label", Usage: "Filter by label (key:value or key:*); repeatable"},
	}
	flags = append(flags, pairedBoolFlags("include-comments", "Include ticket comments in search scope", "Exclude ticket comments from search scope (default)")...)

	return newPositionalLeafCommand(
		state,
		"search",
		"Search tickets across text fields",
		positionalArg{usage: "<query>", field: "query", required: true},
		false,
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
			query := cmd.Args().First()
			if err := nitpicking.ValidateNonWhitespaceText(query, "query"); err != nil {
				return toCLIError(err, command)
			}
			states, err := parseStatesFlag(cmd.StringSlice("state"), command)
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

			tickets, err := ws.SearchTickets(ctx, query, nitpicking.SearchTicketsOptions{
				States:          states,
				Labels:          labels,
				IncludeComments: includeComments,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, toTicketSummarySlice(tickets))
		},
	)
}

func buildQueryTallyCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"tally",
		"Show workspace-wide ticket counts across states, readiness, and claims",
		false,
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
			return writeStdout(st.rt, command, tallyResponse{
				Total: tally.Total,
				ByState: tallyByStateDTO{
					Open:     tally.Open,
					Deferred: tally.Deferred,
					Closed:   tally.Closed,
				},
				Ready:   tally.Ready,
				Claimed: tally.Claimed,
				ReasonsNotReady: tallyReasonsDTO{
					Claimed:             tally.ReasonsNotReady[nitpicking.ReasonClaimed],
					Blocked:             tally.ReasonsNotReady[nitpicking.ReasonBlocked],
					AncestorBlocked:     tally.ReasonsNotReady[nitpicking.ReasonAncestorBlocked],
					AncestorClosed:      tally.ReasonsNotReady[nitpicking.ReasonAncestorClosed],
					AncestorDeferred:    tally.ReasonsNotReady[nitpicking.ReasonAncestorDeferred],
					AncestorMissing:     tally.ReasonsNotReady[nitpicking.ReasonAncestorMissing],
					AncestorCycle:       tally.ReasonsNotReady[nitpicking.ReasonAncestorCycle],
					DescendantsOpen:     tally.ReasonsNotReady[nitpicking.ReasonDescendantsOpen],
					DescendantsDeferred: tally.ReasonsNotReady[nitpicking.ReasonDescendantsDeferred],
					DescendantsClosed:   tally.ReasonsNotReady[nitpicking.ReasonDescendantsClosed],
					Deferred:            tally.ReasonsNotReady[nitpicking.ReasonDeferred],
					Closed:              tally.ReasonsNotReady[nitpicking.ReasonClosed],
				},
			})
		},
	)
}
