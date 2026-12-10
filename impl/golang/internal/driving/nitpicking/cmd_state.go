package nitpicking

import (
	"context"
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildStateGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"state",
		"Close, defer, undefer, and batch-close tickets",
		buildStateCloseCommand(state),
		buildStateCloseCompletedCommand(state),
		buildStateDeferCommand(state),
		buildStateUndeferCommand(state),
	)
}

func parseOnClaimed(raw string, command string) (domain.ClaimMode, error) {
	switch raw {
	case "fail":
		return domain.ClaimModeFailOnClaimed, nil
	case "skip":
		return domain.ClaimModeSkipClaimed, nil
	default:
		return "", validationErr(
			fmt.Sprintf("invalid --on-claimed %q; must be fail or skip", raw),
			"claim_mode",
			"--on-claimed",
			command,
		)
	}
}

func stateTransitionFlags() []cli.Flag {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "claim-token", Usage: "Secret claim token if target ticket is claimed"},
		&cli.StringFlag{Name: "on-claimed", Usage: "Handling for claimed descendants: fail (default) or skip"},
	}
	flags = append(flags, pairedBoolFlags("retain-claim", "Keep active claim on target ticket after transition", "Release active claim after transition (default)")...)
	flags = append(flags, pairedBoolFlags("cascade", "Also transition same-state descendants", "Transition target ticket only (default)")...)
	return flags
}

func buildStateCloseCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "reason", Category: flagCategoryRequired, Usage: "GFM closing_reason recorded as an atomic comment (required unless --interactive)"},
		&cli.BoolFlag{Name: "interactive", Usage: "Prompt for closing reason on stderr"},
	}
	flags = append(flags, stateTransitionFlags()...)

	return newPositionalLeafCommand(
		state,
		"close",
		"Close an open or deferred ticket with a closing reason",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "state close"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			interactive := cmd.Bool("interactive")
			if interactive {
				if err := requireInteractiveTTY(st.rt, command, "Pass --reason \"...\" for non-interactive closing."); err != nil {
					return err
				}
			}

			retainClaim, err := resolvePairedBool(cmd, "retain-claim", false, command)
			if err != nil {
				return err
			}
			cascade, err := resolvePairedBool(cmd, "cascade", false, command)
			if err != nil {
				return err
			}
			if cmd.IsSet("on-claimed") && !cascade {
				return validationErr("--on-claimed requires --cascade", "claim_mode", "--on-claimed", command)
			}
			claimMode := domain.ClaimModeFailOnClaimed
			if cmd.IsSet("on-claimed") {
				claimMode, err = parseOnClaimed(cmd.String("on-claimed"), command)
				if err != nil {
					return err
				}
			}

			var reason string
			if cmd.IsSet("reason") {
				reason = cmd.String("reason")
				if err := domain.ValidateNonWhitespaceText(reason, "closing_reason"); err != nil {
					return toCLIError(err, command)
				}
			} else if !interactive {
				return validationErrWithHint("--reason is required", "Pass --reason \"...\" or use --interactive on a TTY.", command)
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

			if interactive {
				reason, err = st.rt.Prompter.PromptStateClose(ctx, ticketID, reason)
				if err != nil {
					return toCLIError(err, command)
				}
			}

			res, err := ws.TransitionState(ctx, ticketID, domain.StateClosed, sf.Author, domain.TransitionOptions{
				ClosingReason: reason,
				ClaimToken:    claimToken,
				RetainClaim:   retainClaim,
				Cascade:       cascade,
				ClaimMode:     claimMode,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return renderTransitionOutput(st.rt, res, domain.StateClosed, false, command)
		},
	)
}

func buildStateCloseCompletedCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "reason", Required: true, Usage: "Closing reason recorded on each closed parent"},
		&cli.StringSliceFlag{Name: "label", Usage: "Filter candidates by label (repeatable, AND semantics)"},
		&cli.StringFlag{Name: "on-claimed", Usage: "Handling for claimed candidates: fail (default) or skip"},
	}
	flags = append(flags, pairedBoolFlags("dry-run", "Preview candidates without modifying state", "Execute batch closure (default)")...)

	return newLeafCommand(
		state,
		"close-completed",
		"Preview or batch-close open parent tickets whose descendants are all closed",
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "state close-completed"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			dryRun, err := resolvePairedBool(cmd, "dry-run", false, command)
			if err != nil {
				return err
			}
			reason := cmd.String("reason")
			if err := domain.ValidateNonWhitespaceText(reason, "closing_reason"); err != nil {
				return toCLIError(err, command)
			}
			labels, err := parseLabelFilters(cmd.StringSlice("label"), command)
			if err != nil {
				return err
			}
			claimMode := domain.ClaimModeFailOnClaimed
			if cmd.IsSet("on-claimed") {
				claimMode, err = parseOnClaimed(cmd.String("on-claimed"), command)
				if err != nil {
					return err
				}
			}

			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			res, err := ws.CloseCompleted(ctx, sf.Author, domain.CloseCompletedOptions{
				ClosingReason: reason,
				LabelFilters:  labels,
				ClaimMode:     claimMode,
				DryRun:        dryRun,
			})
			if err != nil {
				return toCLIError(err, command)
			}

			var rows []render.ActionDeltaRow
			if dryRun {
				claimedSet := make(map[string]struct{}, len(res.ClaimedIDs))
				for _, id := range res.ClaimedIDs {
					claimedSet[id] = struct{}{}
				}
				for _, id := range res.CandidateIDs {
					outcome := "→ would close"
					if _, isClaimed := claimedSet[id]; isClaimed {
						if claimMode == domain.ClaimModeSkipClaimed {
							outcome = "would skip (claimed)"
						} else {
							outcome = "would fail ● claimed"
						}
					}
					rows = append(rows, render.ActionDeltaRow{TicketID: id, Outcome: outcome})
				}
				return renderResult(render.RenderActionDelta(st.rt.Stdout, st.rt.displayConfig(), rows, render.ActionDeltaOptions{
					EmptyMessage: "No closable parent tickets matched.",
					Summary:      fmt.Sprintf("Would close %d completed parent tickets (%d claimed)", len(res.CandidateIDs), len(res.ClaimedIDs)),
					DryRun:       true,
				}), command)
			}

			for _, id := range res.ClosedIDs {
				rows = append(rows, render.ActionDeltaRow{TicketID: id, Outcome: "→ closed"})
			}
			for _, id := range res.SkippedClaimedIDs {
				rows = append(rows, render.ActionDeltaRow{TicketID: id, Outcome: "skipped (claimed)"})
			}
			return renderResult(render.RenderActionDelta(st.rt.Stdout, st.rt.displayConfig(), rows, render.ActionDeltaOptions{
				EmptyMessage: "No closable parent tickets matched (0 closed).",
				Summary:      fmt.Sprintf("Closed %d tickets, skipped %d claimed", len(res.ClosedIDs), len(res.SkippedClaimedIDs)),
			}), command)
		},
	)
}

func buildStateDeferCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"defer",
		"Transition an open ticket to deferred",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		sharedFlagRequirements{author: true},
		stateTransitionFlags(),
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "state defer"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			retainClaim, err := resolvePairedBool(cmd, "retain-claim", false, command)
			if err != nil {
				return err
			}
			cascade, err := resolvePairedBool(cmd, "cascade", false, command)
			if err != nil {
				return err
			}
			if cmd.IsSet("on-claimed") && !cascade {
				return validationErr("--on-claimed requires --cascade", "claim_mode", "--on-claimed", command)
			}
			claimMode := domain.ClaimModeFailOnClaimed
			if cmd.IsSet("on-claimed") {
				claimMode, err = parseOnClaimed(cmd.String("on-claimed"), command)
				if err != nil {
					return err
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

			res, err := ws.TransitionState(ctx, ticketID, domain.StateDeferred, sf.Author, domain.TransitionOptions{
				ClaimToken:  claimToken,
				RetainClaim: retainClaim,
				Cascade:     cascade,
				ClaimMode:   claimMode,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return renderTransitionOutput(st.rt, res, domain.StateDeferred, false, command)
		},
	)
}

func buildStateUndeferCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "label", Usage: "Batch-undefer deferred tickets matching labels (mutually exclusive with <ticket_id>)"},
	}
	flags = append(flags, stateTransitionFlags()...)

	return newPositionalLeafCommand(
		state,
		"undefer",
		"Transition a deferred ticket or label-matched batch to open",
		positionalArg{usage: "[<ticket_id>]", field: "ticket_id", required: false},
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "state undefer"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			hasTicket := cmd.Args().Len() == 1
			rawLabels := cmd.StringSlice("label")
			hasLabels := len(rawLabels) > 0
			if hasTicket == hasLabels {
				return validationErr("exactly one of <ticket_id> or --label must be provided", "", "", command)
			}

			retainSet := cmd.IsSet("retain-claim") || cmd.IsSet("no-retain-claim")
			retainClaim, err := resolvePairedBool(cmd, "retain-claim", false, command)
			if err != nil {
				return err
			}
			cascade, err := resolvePairedBool(cmd, "cascade", false, command)
			if err != nil {
				return err
			}

			if hasLabels {
				if cmd.IsSet("claim-token") {
					return validationErr("--claim-token cannot be used in --label batch mode", "claim_token", "--claim-token", command)
				}
				if retainSet {
					return validationErr("--retain-claim and --no-retain-claim cannot be used in --label batch mode", "", "--retain-claim", command)
				}
				labels, err := parseLabelFilters(rawLabels, command)
				if err != nil {
					return err
				}
				claimMode := domain.ClaimModeFailOnClaimed
				if cmd.IsSet("on-claimed") {
					claimMode, err = parseOnClaimed(cmd.String("on-claimed"), command)
					if err != nil {
						return err
					}
				}

				ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
				if err != nil {
					return err
				}
				defer func() {
					// Best-effort close after command completion.
					_ = ws.Close()
				}()

				res, err := ws.BatchUndefer(ctx, domain.BatchUndeferInput{
					Author:       sf.Author,
					LabelFilters: labels,
					Cascade:      cascade,
					ClaimMode:    claimMode,
				})
				if err != nil {
					return toCLIError(err, command)
				}
				return renderTransitionOutput(st.rt, domain.TransitionResult{
					TransitionedIDs:   res.UndeferredIDs,
					SkippedClaimedIDs: res.SkippedClaimedIDs,
				}, domain.StateOpen, true, command)
			}

			if cmd.IsSet("on-claimed") && !cascade {
				return validationErr("--on-claimed requires --cascade", "claim_mode", "--on-claimed", command)
			}
			claimMode := domain.ClaimModeFailOnClaimed
			if cmd.IsSet("on-claimed") {
				claimMode, err = parseOnClaimed(cmd.String("on-claimed"), command)
				if err != nil {
					return err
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

			res, err := ws.TransitionState(ctx, ticketID, domain.StateOpen, sf.Author, domain.TransitionOptions{
				ClaimToken:  claimToken,
				RetainClaim: retainClaim,
				Cascade:     cascade,
				ClaimMode:   claimMode,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return renderTransitionOutput(st.rt, res, domain.StateOpen, false, command)
		},
	)
}

func renderTransitionOutput(rt Runtime, res domain.TransitionResult, targetState domain.State, batch bool, command string) error {
	transitioned := slices.Clone(res.TransitionedIDs)
	slices.Sort(transitioned)
	skipped := slices.Clone(res.SkippedClaimedIDs)
	slices.Sort(skipped)

	if !batch && len(transitioned) == 1 && len(skipped) == 0 {
		return renderResult(render.RenderSingleTransition(rt.Stdout, rt.displayConfig(), transitioned[0], targetState, ""), command)
	}

	rows := make([]render.ActionDeltaRow, 0, len(transitioned)+len(skipped))
	for _, id := range transitioned {
		rows = append(rows, render.ActionDeltaRow{TicketID: id, Outcome: "→ " + string(targetState)})
	}
	for _, id := range skipped {
		rows = append(rows, render.ActionDeltaRow{TicketID: id, Outcome: "skipped (claimed)"})
	}
	return renderResult(render.RenderActionDelta(rt.Stdout, rt.displayConfig(), rows, render.ActionDeltaOptions{
		EmptyMessage: fmt.Sprintf("No deferred tickets matched (0 transitioned to %s).", targetState),
		Summary:      fmt.Sprintf("Transitioned %d tickets to %s, skipped %d claimed", len(transitioned), targetState, len(skipped)),
	}), command)
}
