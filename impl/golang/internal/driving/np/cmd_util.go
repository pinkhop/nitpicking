package np

import (
	"context"
	"runtime"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildAuthorCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"author",
		"Generate a valid session author name (workspace-free)",
		false,
		[]cli.Flag{
			&cli.StringFlag{
				Name:  "seed",
				Usage: "Optional seed string for deterministic author generation",
			},
		},
		func(_ context.Context, cmd *cli.Command, st *runState) error {
			const command = "author"
			var seedPtr *string
			if cmd.IsSet("seed") {
				s := cmd.String("seed")
				if err := nitpicking.ValidateAssignables(s, "seed"); err != nil {
					return toCLIError(err, command)
				}
				seedPtr = &s
			}
			author, err := st.rt.App.GenerateSessionAuthor(seedPtr)
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, authorResponse{Author: author})
		},
	)
}

func buildVersionCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"version",
		"Print CLI, core contract, bundle, and platform version metadata (workspace-free)",
		false,
		nil,
		func(_ context.Context, _ *cli.Command, st *runState) error {
			const command = "version"
			resp := versionResponse{
				Version:             CLIVersion,
				CoreContractVersion: nitpicking.ContractVersion,
				BundleVersion:       nitpicking.BundleVersion,
				OS:                  runtime.GOOS,
				Arch:                runtime.GOARCH,
			}

			if info, ok := st.rt.readBuildInfo(); ok && info != nil {
				if isValidSemver(info.Main.Version) {
					resp.Version = info.Main.Version
				}
				if info.GoVersion != "" {
					resp.GoVersion = info.GoVersion
				}
				for _, s := range info.Settings {
					switch s.Key {
					case "vcs.revision":
						if s.Value != "" {
							resp.VCSRevision = s.Value
						}
					case "vcs.time":
						if s.Value != "" {
							resp.VCSTime = s.Value
						}
					case "vcs.modified":
						switch s.Value {
						case "true":
							resp.VCSModified = new(true)
						case "false":
							resp.VCSModified = new(false)
						}
					}
				}
			}

			return writeStdout(st.rt, command, resp)
		},
	)
}
