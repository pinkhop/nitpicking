package np

import (
	"context"
	"fmt"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildWorkspaceGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"workspace",
		"Inspect workspace identity, run diagnostics, and apply allowlisted fixes",
		buildWorkspaceInfoCommand(state),
		buildWorkspaceDoctorCommand(state),
		buildWorkspaceFixCommand(state),
	)
}

func buildWorkspaceInfoCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"info",
		"Print resolved .np path, permanent prefix, and replica ID",
		false,
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "workspace info"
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

			info, err := ws.WorkspaceInfo(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, workspaceInfoResponse{
				WorkspacePath: info.Path,
				Prefix:        info.Prefix,
				ReplicaID:     info.ReplicaID,
			})
		},
	)
}

func buildWorkspaceDoctorCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"doctor",
		"Run read-only workspace health diagnostics",
		false,
		[]cli.Flag{
			&cli.IntFlag{
				Name:  "stale-deferred-days",
				Value: nitpicking.DefaultStaleDeferredDays,
				Usage: "Positive integer inactivity threshold in days for stale_deferred",
			},
			&cli.StringFlag{
				Name:  "reference-time",
				Usage: "RFC 3339 reference timestamp with Z or ±HH:MM offset",
			},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "workspace doctor"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}

			var opts nitpicking.DiagnoseOptions
			if cmd.IsSet("stale-deferred-days") {
				days := cmd.Int("stale-deferred-days")
				if days < 1 {
					return validationErr("--stale-deferred-days must be a positive integer >= 1", "stale_deferred_days", "--stale-deferred-days", command)
				}
				opts.StaleDeferredDays = &days
			}
			if cmd.IsSet("reference-time") {
				ts, err := nitpicking.ParseRFC3339Timestamp(cmd.String("reference-time"), "reference_time")
				if err != nil {
					return toCLIError(err, command)
				}
				opts.ReferenceTime = new(time.Time(ts))
			}

			report, err := runDoctor(ctx, st.rt, sf, opts, command)
			if err != nil {
				return err
			}
			return writeStdout(st.rt, command, report)
		},
	)
}

func buildWorkspaceFixCommand(state *runState) *cli.Command {
	flags := pairedBoolFlags("dry-run", "Preview structural repairs without modifying workspace", "Apply structural repairs (default)")

	return newPositionalLeafCommand(
		state,
		"fix",
		"Apply one allowlisted, idempotent structural fix (dangling_parent, parent_cycle, or depth_exceeded)",
		positionalArg{usage: "<check_id>", field: "check_id", required: true},
		true,
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "workspace fix"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			dryRun, err := resolvePairedBool(cmd, "dry-run", false, command)
			if err != nil {
				return err
			}
			checkID := nitpicking.DiagnosticCheckID(cmd.Args().First())
			if !isAllowlistedFixCheck(checkID) {
				return validationErr(
					fmt.Sprintf("check %q is not allowlisted; must be dangling_parent, parent_cycle, or depth_exceeded", checkID),
					"check_id",
					"",
					command,
				)
			}

			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			res, err := ws.ApplyFix(ctx, checkID, sf.Author, dryRun)
			if err != nil {
				return toCLIError(err, command)
			}
			mods := make([]modifiedTicketDTO, len(res.ModifiedTickets))
			for i, m := range res.ModifiedTickets {
				mods[i] = modifiedTicketDTO{
					TicketID:        m.TicketID,
					ClearedParentID: m.ClearedParentID,
				}
			}
			return writeStdout(st.rt, command, fixResultResponse{
				AppliedCount:    res.AppliedCount,
				ModifiedTickets: mods,
			})
		},
	)
}
