package nitpicking

import (
	"context"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/codecs/bundlev1"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildBundleGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"bundle",
		"Create, restore, merge, and combine CRDT v1 bundles",
		buildBundleCreateCommand(state),
		buildBundleRestoreCommand(state),
		buildBundleMergeCommand(state),
		buildBundleCombineCommand(state),
	)
}

func buildBundleCreateCommand(state *runState) *cli.Command {
	flags := pairedBoolFlags("overwrite", "Overwrite existing output file atomically", "Fail with exit 7 if output file exists (default)")

	cmd := newPositionalLeafCommand(
		state,
		"create",
		"Serialize workspace durable CRDT operations (excluding local claims) to a v1 bundle",
		positionalArg{usage: "[<output_path>]", field: "output", required: false},
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "bundle create"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			overwrite, err := resolvePairedBool(cmd, "overwrite", false, command)
			if err != nil {
				return err
			}
			var rawOut string
			if cmd.Args().Len() == 1 {
				rawOut = cmd.Args().First()
				if rawOut == "" {
					return validationErr("<output_path> must not be empty", "output", "", command)
				}
			}
			cwd, err := currentWorkingDir(st.rt, command)
			if err != nil {
				return err
			}

			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after bundle creation.
				_ = ws.Close()
			}()

			if rawOut == "" {
				info, err := ws.WorkspaceInfo(ctx)
				if err != nil {
					return toCLIError(err, command)
				}
				rawOut = info.Prefix + ".npb"
			}
			outPath := resolveFilePath(cwd, rawOut)

			if err := checkOutputDestination(outPath, overwrite, command); err != nil {
				return err
			}

			bundle, err := ws.CreateBundle(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			encoded, err := bundlev1.Encode(bundle)
			if err != nil {
				return toCLIError(err, command)
			}
			if err := writeFileAtomic(outPath, encoded, command); err != nil {
				return err
			}
			return renderResult(render.RenderBundleCreated(
				st.rt.Stdout, st.rt.displayConfig(), rawOut, bundle.Prefix, int(bundle.Version), len(bundle.Operations),
			), command)
		},
	)
	cmd.Description = "Writes a canonical version 1 CRDT bundle file. The <output_path> argument is optional; when omitted, defaults to <prefix>.npb in the current working directory using the workspace's permanent prefix."
	return cmd
}

func buildBundleRestoreCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"restore",
		"Atomically replace workspace durable state from a v1 bundle and clear local claims",
		positionalArg{usage: "<input_path>", field: "input", required: true},
		sharedFlagRequirements{},
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "bundle restore"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			rawIn := cmd.Args().First()
			if rawIn == "" {
				return validationErr("<input_path> must not be empty", "input", "", command)
			}
			cwd, err := currentWorkingDir(st.rt, command)
			if err != nil {
				return err
			}
			inPath := resolveFilePath(cwd, rawIn)

			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after restore.
				_ = ws.Close()
			}()

			bundle, err := readAndDecodeBundle(inPath, command)
			if err != nil {
				return err
			}
			if err := ws.RestoreBundle(ctx, bundle); err != nil {
				return toCLIError(err, command)
			}
			info, err := ws.WorkspaceInfo(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderBundleRestored(
				st.rt.Stdout, st.rt.displayConfig(), info.Path, info.Prefix, len(bundle.Operations),
			), command)
		},
	)
}

func buildBundleMergeCommand(state *runState) *cli.Command {
	flags := pairedBoolFlags("dry-run", "Preview merge report without modifying workspace", "Commit merge atomically (default)")

	return newPositionalLeafCommand(
		state,
		"merge",
		"Preview or merge a same-prefix v1 bundle into the workspace",
		positionalArg{usage: "<input_path>", field: "input", required: true},
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "bundle merge"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			dryRun, err := resolvePairedBool(cmd, "dry-run", false, command)
			if err != nil {
				return err
			}
			rawIn := cmd.Args().First()
			if rawIn == "" {
				return validationErr("<input_path> must not be empty", "input", "", command)
			}
			cwd, err := currentWorkingDir(st.rt, command)
			if err != nil {
				return err
			}
			inPath := resolveFilePath(cwd, rawIn)

			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after merge.
				_ = ws.Close()
			}()

			bundle, err := readAndDecodeBundle(inPath, command)
			if err != nil {
				return err
			}
			report, err := ws.MergeBundle(ctx, bundle, domain.MergeOptions{DryRun: dryRun})
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderBundleMerge(
				st.rt.Stdout, st.rt.displayConfig(), rawIn, dryRun, report,
			), command)
		},
	)
}

func buildBundleCombineCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringSliceFlag{Name: "input", Required: true, Usage: "Input v1 bundle file path (repeatable)"},
		&cli.StringFlag{Name: "output", Required: true, Usage: "Destination combined bundle file path"},
	}
	flags = append(flags, pairedBoolFlags("overwrite", "Overwrite existing output file atomically", "Fail with exit 7 if output file exists (default)")...)

	return newLeafCommand(
		state,
		"combine",
		"Combine one or more same-prefix v1 bundles purely in memory (workspace-free)",
		sharedFlagRequirements{},
		flags,
		func(_ context.Context, cmd *cli.Command, st *runState) error {
			const command = "bundle combine"
			overwrite, err := resolvePairedBool(cmd, "overwrite", false, command)
			if err != nil {
				return err
			}
			rawInputs := cmd.StringSlice("input")
			if len(rawInputs) == 0 {
				return validationErr("at least one --input path is required", "input", "--input", command)
			}
			if slices.Contains(rawInputs, "") {
				return validationErr("--input must not be empty", "input", "--input", command)
			}
			rawOut := cmd.String("output")
			if rawOut == "" {
				return validationErr("--output must not be empty", "output", "--output", command)
			}

			cwd, err := currentWorkingDir(st.rt, command)
			if err != nil {
				return err
			}
			outPath := resolveFilePath(cwd, rawOut)
			if err := checkOutputDestination(outPath, overwrite, command); err != nil {
				return err
			}

			bundles := make([]domain.Bundle, len(rawInputs))
			for i, rawIn := range rawInputs {
				b, err := readAndDecodeBundle(resolveFilePath(cwd, rawIn), command)
				if err != nil {
					return err
				}
				bundles[i] = b
			}

			combined, err := st.rt.App.CombineBundles(bundles)
			if err != nil {
				return toCLIError(err, command)
			}
			encoded, err := bundlev1.Encode(combined.Bundle)
			if err != nil {
				return toCLIError(err, command)
			}
			if err := writeFileAtomic(outPath, encoded, command); err != nil {
				return err
			}
			return renderResult(render.RenderBundleCombine(
				st.rt.Stdout,
				st.rt.displayConfig(),
				rawOut,
				combined.Bundle.Prefix,
				int(combined.Bundle.Version),
				len(combined.Bundle.Operations),
				rawInputs[0],
				combined.Report,
			), command)
		},
	)
}
