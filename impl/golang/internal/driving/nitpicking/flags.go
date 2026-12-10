package nitpicking

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

type runState struct {
	rt          Runtime
	lastCommand string
	parseErr    error
}

type sharedFlags struct {
	Workspace    string
	HasWorkspace bool
	Prefix       string
	HasPrefix    bool
	Author       string
	HasAuthor    bool
}

const rootCommonCommandsHelpHint = `
COMMON COMMANDS:
   workspace init <your-project-prefix>, query list, ready, ticket show,
   ticket create, comment add, state close, state defer, state undefer
`

func buildRootCommand(state *runState) *cli.Command {
	root := &cli.Command{
		Name:                          "nitpicking",
		Usage:                         "Human-oriented CLI for local Nitpicking (.np/) ticket workspaces",
		HideVersion:                   true,
		DisableSliceFlagSeparator:     true,
		CustomRootCommandHelpTemplate: cli.RootCommandHelpTemplate + rootCommonCommandsHelpHint,
		Writer:                        state.rt.Stdout,
		ErrWriter:                     io.Discard,
		ExitErrHandler:                func(context.Context, *cli.Command, error) {},
		Action: func(_ context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() > 0 {
				return validationErr(fmt.Sprintf("unknown command %q", cmd.Args().First()), "", "", "")
			}
			if err := render.RenderOrientation(state.rt.Stdout); err != nil {
				return storageErr(fmt.Sprintf("failed to write orientation: %v", err), "")
			}
			return nil
		},
		Commands: []*cli.Command{
			buildReadyCommand(state),
			buildTicketGroup(state),
			buildStateGroup(state),
			buildClaimGroup(state),
			buildQueryGroup(state),
			buildRelGroup(state),
			buildLabelGroup(state),
			buildCommentGroup(state),
			buildWorkspaceGroup(state),
			buildBundleGroup(state),
			buildAuthorCommand(state),
			buildVersionCommand(state),
		},
	}
	configureCLIHandlers(root, state)
	return root
}

const flagCategoryRequired = "required"

const leafCommandHelpTemplate = `NAME:
   {{template "helpNameTemplate" .}}

USAGE:
   {{template "usageTemplate" .}}{{if .Category}}

CATEGORY:
   {{.Category}}{{end}}{{if .Description}}

DESCRIPTION:
   {{template "descriptionTemplate" .}}{{end}}{{$hasRequired := false}}{{range .VisibleFlags}}{{if eq .GetCategory "required"}}{{$hasRequired = true}}{{end}}{{end}}{{if $hasRequired}}

REQUIRED FLAGS:{{range .VisibleFlags}}{{if eq .GetCategory "required"}}
   {{wrap .String 6}}{{end}}{{end}}{{end}}{{$hasOptional := false}}{{range .VisibleFlags}}{{if ne .GetCategory "required"}}{{$hasOptional = true}}{{end}}{{end}}{{if $hasOptional}}

OPTIONAL FLAGS:{{range .VisibleFlags}}{{if ne .GetCategory "required"}}
   {{wrap .String 6}}{{end}}{{end}}{{end}}{{if .VisiblePersistentFlags}}

GLOBAL OPTIONS:{{template "visiblePersistentFlagTemplate" .}}{{end}}
`

func configureCLIHandlers(cmd *cli.Command, state *runState) {
	cmd.DisableSliceFlagSeparator = true
	cmd.OnUsageError = func(_ context.Context, c *cli.Command, err error, _ bool) error {
		state.lastCommand = commandPath(c)
		return sanitizeUsageError(err, state.lastCommand)
	}
	cmd.CommandNotFound = func(_ context.Context, c *cli.Command, name string) {
		state.lastCommand = commandPath(c)
		state.parseErr = validationErr(fmt.Sprintf("unknown command %q", name), "", "", state.lastCommand)
	}
	if len(cmd.Commands) == 0 {
		cmd.CustomHelpTemplate = leafCommandHelpTemplate
		for _, fl := range cmd.Flags {
			if rf, ok := fl.(cli.RequiredFlag); ok && rf.IsRequired() {
				if cf, ok := fl.(cli.CategorizableFlag); ok {
					cf.SetCategory(flagCategoryRequired)
				}
			}
		}
	}
	for _, sub := range cmd.Commands {
		configureCLIHandlers(sub, state)
	}
}

func sanitizeUsageError(err error, command string) *cliError {
	msg := err.Error()
	// Strip flag values so secret tokens (such as --claim-token) are never echoed on stderr (NTPK-IO-008).
	if strings.Contains(msg, "claim-token") {
		return validationErr("invalid or malformed --claim-token flag usage", "", "--claim-token", command)
	}
	return validationErr(msg, "", "", command)
}

func commandPath(cmd *cli.Command) string {
	if cmd == nil {
		return ""
	}
	var parts []string
	for _, c := range cmd.Lineage() {
		if c.Name != "" && c.Name != "nitpicking" {
			parts = append(parts, c.Name)
		}
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, " ")
}

func newGroupCommand(name, usage string, subcommands ...*cli.Command) *cli.Command {
	return &cli.Command{
		Name:     name,
		Usage:    usage,
		Commands: subcommands,
		Action: func(_ context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() > 0 {
				return validationErr(
					fmt.Sprintf("unknown subcommand %q for %q", cmd.Args().First(), cmd.Name),
					"",
					"",
					commandPath(cmd),
				)
			}
			return cli.ShowSubcommandHelp(cmd)
		},
	}
}

type positionalArg struct {
	usage    string
	field    string
	required bool
}

type sharedFlagRequirements struct {
	prefix bool
	author bool
}

func newLeafCommand(
	state *runState,
	name string,
	usage string,
	req sharedFlagRequirements,
	flags []cli.Flag,
	fn func(context.Context, *cli.Command, *runState) error,
) *cli.Command {
	allFlags := slices.Concat(flags, sharedLeafFlags(req))
	return &cli.Command{
		Name:  name,
		Usage: usage,
		Flags: allFlags,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			cmdName := commandPath(cmd)
			state.lastCommand = cmdName
			if cmd.Args().Len() > 0 {
				return validationErr(
					fmt.Sprintf("unexpected positional argument %q", cmd.Args().First()),
					"",
					"",
					cmdName,
				)
			}
			return fn(ctx, cmd, state)
		},
	}
}

func newPositionalLeafCommand(
	state *runState,
	name string,
	usage string,
	arg positionalArg,
	req sharedFlagRequirements,
	flags []cli.Flag,
	fn func(context.Context, *cli.Command, *runState) error,
) *cli.Command {
	allFlags := slices.Concat(flags, sharedLeafFlags(req))
	return &cli.Command{
		Name:      name,
		Usage:     usage,
		ArgsUsage: arg.usage,
		Flags:     allFlags,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			cmdName := commandPath(cmd)
			state.lastCommand = cmdName
			if arg.required && cmd.Args().Len() == 0 {
				return validationErr(
					fmt.Sprintf("missing required argument %s", arg.usage),
					arg.field,
					"",
					cmdName,
				)
			}
			if cmd.Args().Len() > 1 {
				return validationErr(
					fmt.Sprintf("unexpected positional argument %q; expected at most one argument (%s)", cmd.Args().Get(1), arg.usage),
					"",
					"",
					cmdName,
				)
			}
			return fn(ctx, cmd, state)
		},
	}
}

func sharedLeafFlags(req sharedFlagRequirements) []cli.Flag {
	prefixCategory := ""
	if req.prefix {
		prefixCategory = flagCategoryRequired
	}
	authorCategory := ""
	if req.author {
		authorCategory = flagCategoryRequired
	}
	return []cli.Flag{
		&cli.StringFlag{
			Name:  "workspace",
			Usage: "Path to .np/ workspace directory or its project root (env: NP_WORKSPACE)",
		},
		&cli.StringFlag{
			Name:     "prefix",
			Category: prefixCategory,
			Usage:    "Project prefix of 1-10 uppercase ASCII letters (env: NP_PREFIX)",
		},
		&cli.StringFlag{
			Name:     "author",
			Category: authorCategory,
			Usage:    "Acting caller identity for mutations and claims (env: NP_AUTHOR)",
		},
	}
}

func pairedBoolFlags(name, posUsage, negUsage string) []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{
			Name:  name,
			Usage: posUsage,
		},
		&cli.BoolFlag{
			Name:  "no-" + name,
			Usage: negUsage,
		},
	}
}

func resolvePairedBool(cmd *cli.Command, name string, defaultVal bool, command string) (bool, error) {
	pos := cmd.IsSet(name)
	neg := cmd.IsSet("no-" + name)
	if pos && neg {
		return false, validationErr(
			fmt.Sprintf("--%s and --no-%s cannot both be set", name, name),
			"",
			"--"+name,
			command,
		)
	}
	if pos {
		return cmd.Bool(name), nil
	}
	if neg {
		return false, nil
	}
	return defaultVal, nil
}

func resolveWorkspaceFlag(cmd *cli.Command, rt Runtime, command string) (string, bool, error) {
	if cmd.IsSet("workspace") {
		ws := cmd.String("workspace")
		if ws == "" {
			return "", false, validationErr("--workspace must not be empty", "workspace", "--workspace", command)
		}
		return ws, true, nil
	}
	if envWS := rt.env("NP_WORKSPACE"); envWS != "" {
		if !utf8.ValidString(envWS) {
			return "", false, validationErr("NP_WORKSPACE must be valid UTF-8", "workspace", "", command)
		}
		return envWS, true, nil
	}
	return "", false, nil
}

func resolveSharedFlags(cmd *cli.Command, rt Runtime, requireAuthor bool, command string) (sharedFlags, error) {
	var sf sharedFlags

	ws, hasWS, err := resolveWorkspaceFlag(cmd, rt, command)
	if err != nil {
		return sharedFlags{}, err
	}
	sf.Workspace = ws
	sf.HasWorkspace = hasWS

	if cmd.IsSet("prefix") {
		p := cmd.String("prefix")
		if err := domain.ValidatePrefix(p, "prefix"); err != nil {
			return sharedFlags{}, toCLIError(err, command)
		}
		sf.Prefix = p
		sf.HasPrefix = true
	} else if envPrefix := rt.env("NP_PREFIX"); envPrefix != "" {
		if !utf8.ValidString(envPrefix) {
			return sharedFlags{}, validationErr("NP_PREFIX must be valid UTF-8", "prefix", "", command)
		}
		if err := domain.ValidatePrefix(envPrefix, "prefix"); err != nil {
			return sharedFlags{}, toCLIError(err, command)
		}
		sf.Prefix = envPrefix
		sf.HasPrefix = true
	}

	if requireAuthor {
		if cmd.IsSet("author") {
			a := cmd.String("author")
			if err := domain.ValidateAuthor(a); err != nil {
				return sharedFlags{}, toCLIError(err, command)
			}
			sf.Author = a
			sf.HasAuthor = true
		} else if envAuthor := rt.env("NP_AUTHOR"); envAuthor != "" {
			if !utf8.ValidString(envAuthor) {
				return sharedFlags{}, validationErr("NP_AUTHOR must be valid UTF-8", "author", "", command)
			}
			if err := domain.ValidateAuthor(envAuthor); err != nil {
				return sharedFlags{}, toCLIError(err, command)
			}
			sf.Author = envAuthor
			sf.HasAuthor = true
		} else {
			return sharedFlags{}, validationErr("--author or NP_AUTHOR is required", "author", "--author", command)
		}
	}

	return sf, nil
}

func parseLabelFilters(raws []string, command string) ([]domain.LabelFilter, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	filters := make([]domain.LabelFilter, len(raws))
	for i, raw := range raws {
		f, err := domain.ParseLabelFilter(raw, "label")
		if err != nil {
			return nil, toCLIError(err, command)
		}
		filters[i] = f
	}
	return filters, nil
}

func renderResult(err error, command string) error {
	if err != nil {
		return storageErr(fmt.Sprintf("failed to write output: %v", err), command)
	}
	return nil
}
