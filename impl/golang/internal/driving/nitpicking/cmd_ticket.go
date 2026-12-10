package nitpicking

import (
	"context"
	"fmt"
	"strings"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildTicketGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"ticket",
		"Create, show, update, delete, and inspect tickets",
		buildTicketCreateCommand(state),
		buildTicketShowCommand(state),
		buildTicketUpdateCommand(state),
		buildTicketDeleteCommand(state),
		buildTicketHistoryCommand(state),
		buildTicketProgressCommand(state),
	)
}

func requireInteractiveTTY(rt Runtime, command, flagHint string) error {
	if !rt.StdinIsTTY || !rt.StderrIsTTY {
		return validationErrWithHint(
			"--interactive requires an interactive terminal (both stdin and stderr must be TTYs)",
			flagHint,
			command,
		)
	}
	if rt.Prompter == nil {
		return storageErr("interactive authoring prompter is not configured", command)
	}
	return nil
}

func buildTicketCreateCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "title", Category: flagCategoryRequired, Usage: "Ticket title (required in non-interactive mode)"},
		&cli.StringFlag{Name: "description", Usage: "Optional ticket description (GFM, supports multi-line)"},
		&cli.StringFlag{Name: "acceptance-criteria", Usage: "Optional acceptance criteria (GFM, supports multi-line)"},
		&cli.StringFlag{Name: "priority", Usage: "Priority P0..P4 (default: P2)"},
		&cli.StringFlag{Name: "state", Usage: "Initial state: open (default) or deferred"},
		&cli.StringFlag{Name: "parent", Usage: "Optional parent ticket ID"},
		&cli.StringSliceFlag{Name: "label", Usage: "Optional label key:value (repeatable)"},
		&cli.BoolFlag{Name: "interactive", Usage: "Launch interactive terminal authoring form on stderr"},
	}
	flags = append(flags, pairedBoolFlags("claim", "Atomically claim the newly created ticket", "Create ticket unclaimed (default)")...)

	return newLeafCommand(
		state,
		"create",
		"Create an open or deferred ticket with optional atomic claim",
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket create"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			interactive := cmd.Bool("interactive")
			if interactive {
				if err := requireInteractiveTTY(st.rt, command, "Pass --title and field flags for non-interactive ticket creation."); err != nil {
					return err
				}
			}
			claim, err := resolvePairedBool(cmd, "claim", false, command)
			if err != nil {
				return err
			}

			var title string
			if cmd.IsSet("title") {
				title = cmd.String("title")
				if err := domain.ValidateTitle(title); err != nil {
					return toCLIError(err, command)
				}
			} else if !interactive {
				return validationErrWithHint(
					"--title is required",
					"Pass --title \"...\" or use --interactive on a TTY.",
					command,
				)
			}

			var desc string
			if cmd.IsSet("description") {
				desc = cmd.String("description")
				if err := domain.ValidateAssignables(desc, "description"); err != nil {
					return toCLIError(err, command)
				}
			}
			var ac string
			if cmd.IsSet("acceptance-criteria") {
				ac = cmd.String("acceptance-criteria")
				if err := domain.ValidateAssignables(ac, "acceptance_criteria"); err != nil {
					return toCLIError(err, command)
				}
			}

			pri := domain.PriorityP2
			if cmd.IsSet("priority") {
				p, err := domain.ParsePriority(cmd.String("priority"))
				if err != nil {
					return toCLIError(err, command)
				}
				pri = p
			}

			initState := domain.StateOpen
			if cmd.IsSet("state") {
				s := domain.State(cmd.String("state"))
				if s != domain.StateOpen && s != domain.StateDeferred {
					return validationErr(
						fmt.Sprintf("invalid initial --state %q; must be open or deferred", s),
						"state",
						"--state",
						command,
					)
				}
				initState = s
			}

			var ids []idRef
			var parentPtr *string
			if cmd.IsSet("parent") {
				p := cmd.String("parent")
				parentPtr = &p
				ids = append(ids, idRef{Raw: p, Field: "parent"})
			}

			rawLabels := cmd.StringSlice("label")
			labels := make([]domain.Label, 0, len(rawLabels))
			seenKeys := make(map[string]struct{}, len(rawLabels))
			for _, raw := range rawLabels {
				lbl, err := domain.ParseLabelPair(raw, "labels")
				if err != nil {
					return toCLIError(err, command)
				}
				folded := domain.LabelKeyFold(lbl.Key)
				if _, dup := seenKeys[folded]; dup {
					return validationErr(fmt.Sprintf("duplicate label key %q", lbl.Key), "labels", "--label", command)
				}
				seenKeys[folded] = struct{}{}
				labels = append(labels, lbl)
			}

			ws, err := openWorkspace(ctx, st.rt, sf, ids, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			input := domain.CreateTicketInput{
				Title:              title,
				Description:        desc,
				AcceptanceCriteria: ac,
				Priority:           pri,
				InitialState:       initState,
				Parent:             parentPtr,
				Labels:             labels,
				Claim:              claim,
				Author:             sf.Author,
			}

			if interactive {
				wsLabels, err := ws.ListLabels(ctx)
				if err != nil {
					return toCLIError(err, command)
				}
				var avail []string
				for _, ls := range wsLabels {
					for _, v := range ls.Values {
						avail = append(avail, ls.Key+":"+v.Value)
					}
				}
				parentStr := ""
				if parentPtr != nil {
					parentStr = *parentPtr
				}
				prompted, err := st.rt.Prompter.PromptCreate(ctx, PromptCreateInput{
					Title:              title,
					Description:        desc,
					AcceptanceCriteria: ac,
					Priority:           pri,
					State:              initState,
					Parent:             parentStr,
					Labels:             labels,
					AvailableLabels:    avail,
				})
				if err != nil {
					return toCLIError(err, command)
				}
				prompted.Claim = claim
				prompted.Author = sf.Author
				input = prompted
			}

			res, err := ws.CreateTicket(ctx, input)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderTicketCreated(st.rt.Stdout, st.rt.displayConfig(), res), command)
		},
	)
}

func buildTicketShowCommand(state *runState) *cli.Command {
	flags := pairedBoolFlags("include-comments", "Include full comment bodies", "Show comment metadata only (default)")

	return newPositionalLeafCommand(
		state,
		"show",
		"Display full ticket detail, readiness, claim info, relationships, and comments (renders GFM prose wrapped on TTY, verbatim when piped)",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{},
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

			ticket, err := ws.GetTicket(ctx, ticketID)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderTicketShow(st.rt.Stdout, st.rt.displayConfig(), ticket, includeComments), command)
		},
	)
}

func buildTicketUpdateCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "title", Usage: "Updated ticket title"},
		&cli.StringFlag{Name: "description", Usage: "Updated description (GFM)"},
		&cli.BoolFlag{Name: "clear-description", Usage: "Clear description to empty string"},
		&cli.StringFlag{Name: "acceptance-criteria", Usage: "Updated acceptance criteria (GFM)"},
		&cli.BoolFlag{Name: "clear-acceptance-criteria", Usage: "Clear acceptance criteria to empty string"},
		&cli.StringFlag{Name: "priority", Usage: "Updated priority P0..P4"},
		&cli.StringFlag{Name: "parent", Usage: "Updated parent ticket ID"},
		&cli.BoolFlag{Name: "clear-parent", Usage: "Clear parent link (make root ticket)"},
		&cli.BoolFlag{Name: "interactive", Usage: "Launch interactive terminal authoring form on stderr"},
	}

	return newPositionalLeafCommand(
		state,
		"update",
		"Partially update ticket fields or parent link without requiring a claim",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket update"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			interactive := cmd.Bool("interactive")
			if interactive {
				if err := requireInteractiveTTY(st.rt, command, "Pass explicit field flags for non-interactive ticket updates."); err != nil {
					return err
				}
			}

			if cmd.IsSet("description") && cmd.Bool("clear-description") {
				return validationErr("--description and --clear-description are mutually exclusive", "description", "--description", command)
			}
			if cmd.IsSet("acceptance-criteria") && cmd.Bool("clear-acceptance-criteria") {
				return validationErr("--acceptance-criteria and --clear-acceptance-criteria are mutually exclusive", "acceptance_criteria", "--acceptance-criteria", command)
			}
			if cmd.IsSet("parent") && cmd.Bool("clear-parent") {
				return validationErr("--parent and --clear-parent are mutually exclusive", "parent", "--parent", command)
			}

			var patch domain.UpdateTicketPatch
			var details []string
			var titleOverride *string
			var priOverride *domain.Priority

			if cmd.IsSet("title") {
				t := cmd.String("title")
				if err := domain.ValidateTitle(t); err != nil {
					return toCLIError(err, command)
				}
				patch.Title = domain.SetField(t)
				titleOverride = &t
				details = append(details, "title")
			}
			if cmd.IsSet("description") {
				d := cmd.String("description")
				if err := domain.ValidateAssignables(d, "description"); err != nil {
					return toCLIError(err, command)
				}
				patch.Description = domain.SetField(d)
				details = append(details, "description")
			} else if cmd.Bool("clear-description") {
				patch.Description = domain.ClearField[string]()
				details = append(details, "description: cleared")
			}
			if cmd.IsSet("acceptance-criteria") {
				ac := cmd.String("acceptance-criteria")
				if err := domain.ValidateAssignables(ac, "acceptance_criteria"); err != nil {
					return toCLIError(err, command)
				}
				patch.AcceptanceCriteria = domain.SetField(ac)
				details = append(details, "acceptance_criteria")
			} else if cmd.Bool("clear-acceptance-criteria") {
				patch.AcceptanceCriteria = domain.ClearField[string]()
				details = append(details, "acceptance_criteria: cleared")
			}
			if cmd.IsSet("priority") {
				p, err := domain.ParsePriority(cmd.String("priority"))
				if err != nil {
					return toCLIError(err, command)
				}
				patch.Priority = domain.SetField(p)
				priOverride = &p
				details = append(details, "priority: "+string(p))
			}

			ticketID := cmd.Args().First()
			ids := []idRef{{Raw: ticketID, Field: "ticket_id"}}
			if cmd.IsSet("parent") {
				p := cmd.String("parent")
				patch.Parent = domain.SetField(p)
				ids = append(ids, idRef{Raw: p, Field: "parent"})
				details = append(details, "parent: "+p)
			} else if cmd.Bool("clear-parent") {
				patch.Parent = domain.ClearField[string]()
				details = append(details, "parent: cleared")
			}

			if !interactive && len(details) == 0 {
				return validationErr("at least one field flag or --clear-* flag is required", "", "", command)
			}

			ws, err := openWorkspace(ctx, st.rt, sf, ids, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			if interactive {
				curr, err := ws.GetTicket(ctx, ticketID)
				if err != nil {
					return toCLIError(err, command)
				}
				prompted, err := st.rt.Prompter.PromptUpdate(ctx, PromptUpdateInput{
					Current:            curr,
					Title:              titleOverride,
					Description:        patch.Description,
					AcceptanceCriteria: patch.AcceptanceCriteria,
					Priority:           priOverride,
					Parent:             patch.Parent,
				})
				if err != nil {
					return toCLIError(err, command)
				}
				patch = prompted
				details = []string{"interactive"}
			}

			updated, err := ws.UpdateTicket(ctx, ticketID, patch, sf.Author)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderTicketUpdated(st.rt.Stdout, st.rt.displayConfig(), updated.ID, details), command)
		},
	)
}

func buildTicketDeleteCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "children", Usage: "Child handling mode for non-leaf tickets: delete, detach, or dangling"},
		&cli.StringFlag{Name: "claim-token", Usage: "Secret claim token if target ticket is claimed"},
	}

	return newPositionalLeafCommand(
		state,
		"delete",
		"Permanently delete a ticket in any state with explicit child handling",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket delete"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}

			var childMode domain.ChildMode
			if cmd.IsSet("children") {
				raw := cmd.String("children")
				switch domain.ChildMode(raw) {
				case domain.ChildModeDelete, domain.ChildModeDetach, domain.ChildModeDangling:
					childMode = domain.ChildMode(raw)
				default:
					return validationErr(
						fmt.Sprintf("invalid --children %q; must be delete, detach, or dangling", raw),
						"child_mode",
						"--children",
						command,
					)
				}
			}

			var claimToken *string
			if cmd.IsSet("claim-token") {
				tok := cmd.String("claim-token")
				claimToken = &tok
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

			resDel, err := ws.DeleteTicket(ctx, ticketID, sf.Author, domain.DeleteTicketOptions{
				ClaimToken: claimToken,
				ChildMode:  childMode,
			})
			if err != nil {
				ce := toCLIError(err, command)
				if ce.Category == catValidation && !cmd.IsSet("children") && strings.Contains(ce.Detail, "child") {
					ce.Hint = "Specify --children delete, --children detach, or --children dangling."
				}
				return ce
			}
			return renderResult(render.RenderTicketDeleted(st.rt.Stdout, st.rt.displayConfig(), resDel), command)
		},
	)
}

func buildTicketHistoryCommand(state *runState) *cli.Command {
	flags := pairedBoolFlags("oneline", "Render compact one-line-per-operation summary", "Render full timeline rail (default)")

	return newPositionalLeafCommand(
		state,
		"history",
		"Display immutable operation-stamp audit history of durable mutations (renders GFM prose wrapped on TTY, verbatim when piped)",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "ticket history"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			oneline, err := resolvePairedBool(cmd, "oneline", false, command)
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
			return renderResult(render.RenderHistory(st.rt.Stdout, st.rt.displayConfig(), ticketID, entries, oneline), command)
		},
	)
}

func buildTicketProgressCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"progress",
		"Display non-deleted descendant counts by state and descendants_closed status",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{},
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

			progress, err := ws.GetDescendantProgress(ctx, ticketID)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderTicketProgress(st.rt.Stdout, st.rt.displayConfig(), ticketID, progress), command)
		},
	)
}
