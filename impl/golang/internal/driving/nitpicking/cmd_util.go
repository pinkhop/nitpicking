package nitpicking

import (
	"context"
	"runtime"
	"strings"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildAuthorCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"author",
		"Generate a valid session author name (workspace-free)",
		sharedFlagRequirements{},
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
				if err := domain.ValidateAssignables(s, "seed"); err != nil {
					return toCLIError(err, command)
				}
				seedPtr = &s
			}
			author, err := st.rt.App.GenerateSessionAuthor(seedPtr)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderAuthor(st.rt.Stdout, author), command)
		},
	)
}

func buildVersionCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"version",
		"Print CLI, core contract, bundle, and platform version metadata (workspace-free)",
		sharedFlagRequirements{},
		nil,
		func(_ context.Context, _ *cli.Command, st *runState) error {
			const command = "version"
			info := render.VersionInfo{
				Version:             CLIVersion,
				CoreContractVersion: domain.ContractVersion,
				BundleVersion:       domain.BundleVersion,
				OS:                  runtime.GOOS,
				Arch:                runtime.GOARCH,
			}

			if bi, ok := st.rt.readBuildInfo(); ok && bi != nil {
				if isValidSemver(bi.Main.Version) {
					info.Version = bi.Main.Version
				}
				if bi.GoVersion != "" {
					info.GoVersion = bi.GoVersion
				}
				for _, s := range bi.Settings {
					switch s.Key {
					case "vcs.revision":
						if s.Value != "" {
							info.VCSRevision = s.Value
						}
					case "vcs.time":
						if s.Value != "" {
							info.VCSTime = s.Value
						}
					case "vcs.modified":
						switch s.Value {
						case "true":
							info.VCSModified = new(true)
						case "false":
							info.VCSModified = new(false)
						}
					}
				}
			}

			return renderResult(render.RenderVersion(st.rt.Stdout, st.rt.displayConfig(), info), command)
		},
	)
}

func isValidSemver(raw string) bool {
	v := strings.TrimPrefix(raw, "v")
	if v == "" || strings.Contains(v, "devel") {
		return false
	}
	corePart, _, _ := strings.Cut(v, "+")
	corePart, _, _ = strings.Cut(corePart, "-")
	parts := strings.Split(corePart, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for i := range len(p) {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
		if len(p) > 1 && p[0] == '0' {
			return false
		}
	}
	return true
}
