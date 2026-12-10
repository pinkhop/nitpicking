package np

import (
	"context"
	"fmt"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildStateGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"state",
		"Transition ticket states (close, defer, undefer)",
		buildStateCloseCommand(state),
		buildStateDeferCommand(state),
		buildStateUndeferCommand(state),
	)
}

func stateTransitionFlags() []cli.Flag {
	flags := []cli.Flag{
		&cli.StringFlag{
			Name:  "claim-token",
			Usage: "Secret claim token when targeting a claimed ticket",
		},
	}
	flags = append(flags, pairedBoolFlags("retain-claim", "Keep active claim on target ticket", "Release active claim on target ticket (default)")...)
	flags = append(flags, pairedBoolFlags("cascade", "Cascade transition to same-state descendants", "Transition only the target ticket (default)")...)
	flags = append(flags, &cli.StringFlag{
		Name:  "on-claimed",
		Usage: "Claim handling for cascaded/batch targets: fail or skip",
	})
	return flags
}

func parseOnClaimed(cmd *cli.Command, command string) (nitpicking.ClaimMode, bool, error) {
	if !cmd.IsSet("on-claimed") {
		return "", false, nil
	}
	raw := cmd.String("on-claimed")
	switch raw {
	case "fail":
		return nitpicking.ClaimModeFailOnClaimed, true, nil
	case "skip":
		return nitpicking.ClaimModeSkipClaimed, true, nil
	default:
		return "", true, validationErr(
			fmt.Sprintf("invalid --on-claimed %q; must be fail or skip", raw),
			"on_claimed",
			"--on-claimed",
			command,
		)
	}
}

func runSingleStateTransition(
	ctx context.Context,
	cmd *cli.Command,
	st *runState,
	ticketID string,
	targetState nitpicking.State,
	closingReason string,
	sf sharedFlags,
	command string,
) error {
	retainClaim, err := resolvePairedBool(cmd, "retain-claim", false, command)
	if err != nil {
		return err
	}
	cascade, err := resolvePairedBool(cmd, "cascade", false, command)
	if err != nil {
		return err
	}
	claimMode, hasOnClaimed, err := parseOnClaimed(cmd, command)
	if err != nil {
		return err
	}
	if hasOnClaimed && !cascade {
		return validationErr("--on-claimed requires --cascade", "on_claimed", "--on-claimed", command)
	}

	var claimToken *string
	if cmd.IsSet("claim-token") {
		claimToken = new(cmd.String("claim-token"))
	}

	ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close after command completion.
		_ = ws.Close()
	}()

	res, err := ws.TransitionState(ctx, ticketID, targetState, sf.Author, nitpicking.TransitionOptions{
		ClosingReason: closingReason,
		ClaimToken:    claimToken,
		RetainClaim:   retainClaim,
		Cascade:       cascade,
		ClaimMode:     claimMode,
	})
	if err != nil {
		return toCLIError(err, command)
	}

	return writeStdout(st.rt, command, stateTransitionResponse{
		TransitionedIDs:   nonNilStrings(res.TransitionedIDs),
		SkippedClaimedIDs: nonNilStrings(res.SkippedClaimedIDs),
	})
}

func buildStateCloseCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"close",
		"Close an open or deferred ticket using GFM closing_reason from stdin JSON",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		true,
		stateTransitionFlags(),
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "state close"
			if _, err := resolvePairedBool(cmd, "retain-claim", false, command); err != nil {
				return err
			}
			cascade, err := resolvePairedBool(cmd, "cascade", false, command)
			if err != nil {
				return err
			}
			if _, hasOnClaimed, err := parseOnClaimed(cmd, command); err != nil {
				return err
			} else if hasOnClaimed && !cascade {
				return validationErr("--on-claimed requires --cascade", "on_claimed", "--on-claimed", command)
			}
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			reason, err := decodeSingleRequiredTextPayload(st.rt, "closing_reason", command)
			if err != nil {
				return err
			}
			return runSingleStateTransition(ctx, cmd, st, cmd.Args().First(), nitpicking.StateClosed, reason, sf, command)
		},
	)
}

func buildStateDeferCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"defer",
		"Transition an open ticket to deferred",
		positionalArg{usage: "<ticket_id>", field: "ticket_id", required: true},
		true,
		stateTransitionFlags(),
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "state defer"
			if _, err := resolvePairedBool(cmd, "retain-claim", false, command); err != nil {
				return err
			}
			cascade, err := resolvePairedBool(cmd, "cascade", false, command)
			if err != nil {
				return err
			}
			if _, hasOnClaimed, err := parseOnClaimed(cmd, command); err != nil {
				return err
			} else if hasOnClaimed && !cascade {
				return validationErr("--on-claimed requires --cascade", "on_claimed", "--on-claimed", command)
			}
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			return runSingleStateTransition(ctx, cmd, st, cmd.Args().First(), nitpicking.StateDeferred, "", sf, command)
		},
	)
}

func buildStateUndeferCommand(state *runState) *cli.Command {
	flags := append(
		stateTransitionFlags(),
		&cli.StringSliceFlag{
			Name:  "label",
			Usage: "Select deferred tickets matching label filter (key:value or key:*); repeatable",
		},
	)
	return newPositionalLeafCommand(
		state,
		"undefer",
		"Transition a deferred ticket or label-matched deferred tickets to open",
		positionalArg{usage: "[<ticket_id>]", field: "ticket_id", required: false},
		true,
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "state undefer"
			hasTicket := cmd.Args().Len() == 1
			hasLabel := cmd.IsSet("label")
			if !hasTicket && !hasLabel {
				return validationErr("either <ticket_id> or --label is required", "", "", command)
			}
			if hasTicket && hasLabel {
				return validationErr("<ticket_id> and --label are mutually exclusive", "", "--label", command)
			}

			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}

			if hasTicket {
				return runSingleStateTransition(ctx, cmd, st, cmd.Args().First(), nitpicking.StateOpen, "", sf, command)
			}

			// Label batch mode (NP-STATE-004 item 2).
			if cmd.IsSet("claim-token") {
				return validationErr("--claim-token is not allowed in --label batch mode", "", "--claim-token", command)
			}
			if cmd.IsSet("retain-claim") || cmd.IsSet("no-retain-claim") {
				return validationErr("--retain-claim and --no-retain-claim are not allowed in --label batch mode", "", "--retain-claim", command)
			}
			cascade, err := resolvePairedBool(cmd, "cascade", false, command)
			if err != nil {
				return err
			}
			claimMode, _, err := parseOnClaimed(cmd, command)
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

			res, err := ws.BatchUndefer(ctx, nitpicking.BatchUndeferInput{
				Author:       sf.Author,
				LabelFilters: labels,
				Cascade:      cascade,
				ClaimMode:    claimMode,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, stateTransitionResponse{
				TransitionedIDs:   nonNilStrings(res.UndeferredIDs),
				SkippedClaimedIDs: nonNilStrings(res.SkippedClaimedIDs),
			})
		},
	)
}
