package nitpicking

import (
	"context"
	"fmt"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildWorkspaceGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"workspace",
		"Initialize, inspect, diagnose, fix, and reset workspaces",
		buildWorkspaceInitCommand(state),
		buildWorkspaceInfoCommand(state),
		buildWorkspaceDoctorCommand(state),
		buildWorkspaceFixCommand(state),
		buildWorkspaceResetCommand(state),
	)
}

func buildWorkspaceInitCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"init",
		"Initialize a new .np/ workspace with a permanent project prefix",
		positionalArg{usage: "[<prefix>]", field: "prefix", required: false},
		sharedFlagRequirements{prefix: true},
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "workspace init"
			wsFlag, hasWS, err := resolveWorkspaceFlag(cmd, st.rt, command)
			if err != nil {
				return err
			}

			var prefix string
			switch {
			case cmd.Args().Len() == 1:
				prefix = cmd.Args().First()
				if err := domain.ValidatePrefix(prefix, "prefix"); err != nil {
					return toCLIError(err, command)
				}
			case cmd.IsSet("prefix"):
				prefix = cmd.String("prefix")
				if err := domain.ValidatePrefix(prefix, "prefix"); err != nil {
					return toCLIError(err, command)
				}
			case st.rt.env("NP_PREFIX") != "":
				envPrefix := st.rt.env("NP_PREFIX")
				if !utf8.ValidString(envPrefix) {
					return validationErr("NP_PREFIX must be valid UTF-8", "prefix", "", command)
				}
				if err := domain.ValidatePrefix(envPrefix, "prefix"); err != nil {
					return toCLIError(err, command)
				}
				prefix = envPrefix
			default:
				return validationErr("<prefix>, --prefix, or NP_PREFIX is required", "prefix", "--prefix", command)
			}

			cwd, err := currentWorkingDir(st.rt, command)
			if err != nil {
				return err
			}
			rootDir := normalizeInitRootDir(cwd, wsFlag, hasWS)

			if err := st.rt.App.Init(ctx, rootDir, prefix); err != nil {
				return toCLIError(err, command)
			}

			wsPath := filepath.Join(rootDir, ".np")
			ws, err := st.rt.App.Open(ctx, wsPath, domain.OpenOptions{})
			if err != nil {
				return toCLIError(err, command)
			}
			defer func() {
				// Best-effort close after inspecting newly initialized workspace.
				_ = ws.Close()
			}()

			info, err := ws.WorkspaceInfo(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderWorkspaceInit(st.rt.Stdout, st.rt.displayConfig(), info), command)
		},
	)
}

func buildWorkspaceInfoCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"info",
		"Display resolved .np path, permanent prefix, and replica ID",
		sharedFlagRequirements{},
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
			return renderResult(render.RenderWorkspaceInfo(st.rt.Stdout, st.rt.displayConfig(), info), command)
		},
	)
}

func buildWorkspaceDoctorCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"doctor",
		"Run read-only workspace health diagnostics",
		sharedFlagRequirements{},
		[]cli.Flag{
			&cli.IntFlag{
				Name:  "stale-deferred-days",
				Value: domain.DefaultStaleDeferredDays,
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

			var opts domain.DiagnoseOptions
			if cmd.IsSet("stale-deferred-days") {
				days := cmd.Int("stale-deferred-days")
				if days < 1 {
					return validationErr("--stale-deferred-days must be a positive integer >= 1", "stale_deferred_days", "--stale-deferred-days", command)
				}
				opts.StaleDeferredDays = &days
			}
			if cmd.IsSet("reference-time") {
				ts, err := domain.ParseRFC3339Timestamp(cmd.String("reference-time"), "reference_time")
				if err != nil {
					return toCLIError(err, command)
				}
				opts.ReferenceTime = new(time.Time(ts))
			}

			outcome, err := runDoctor(ctx, st.rt, sf, opts, command)
			if err != nil {
				return err
			}
			return renderResult(render.RenderDoctor(st.rt.Stdout, st.rt.displayConfig(), outcome.WorkspacePath, outcome.Report), command)
		},
	)
}

func buildWorkspaceFixCommand(state *runState) *cli.Command {
	flags := pairedBoolFlags("dry-run", "Preview structural repairs without modifying workspace", "Apply structural repairs (default)")

	return newPositionalLeafCommand(
		state,
		"fix",
		"Preview or apply one allowlisted, idempotent structural fix (dangling_parent, parent_cycle, or depth_exceeded)",
		positionalArg{usage: "<check_id>", field: "check_id", required: true},
		sharedFlagRequirements{author: true},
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
			checkID := domain.DiagnosticCheckID(cmd.Args().First())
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

			rows := make([]render.ActionDeltaRow, len(res.ModifiedTickets))
			verb := "cleared parent"
			if dryRun {
				verb = "would clear parent"
			}
			for i, m := range res.ModifiedTickets {
				detail := verb
				if m.ClearedParentID != "" {
					detail = fmt.Sprintf("%s %s", verb, m.ClearedParentID)
				}
				rows[i] = render.ActionDeltaRow{
					TicketID: m.TicketID,
					Outcome:  detail,
				}
			}

			summary := fmt.Sprintf("Applied %d %s repairs", res.AppliedCount, checkID)
			if dryRun {
				summary = fmt.Sprintf("Would apply %d %s repairs", res.AppliedCount, checkID)
			}
			return renderResult(render.RenderActionDelta(st.rt.Stdout, st.rt.displayConfig(), rows, render.ActionDeltaOptions{
				EmptyMessage: fmt.Sprintf("No %s anomalies found (0 repairs).", checkID),
				Summary:      summary,
				DryRun:       dryRun,
			}), command)
		},
	)
}

func buildWorkspaceResetCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"reset",
		"Atomically clear all tickets, operations, tombstones, and claims while preserving prefix",
		sharedFlagRequirements{},
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "workspace reset"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after reset.
				_ = ws.Close()
			}()

			if err := ws.Reset(ctx); err != nil {
				return toCLIError(err, command)
			}
			info, err := ws.WorkspaceInfo(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderWorkspaceReset(st.rt.Stdout, st.rt.displayConfig(), info), command)
		},
	)
}
