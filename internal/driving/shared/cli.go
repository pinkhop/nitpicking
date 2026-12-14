package shared

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/urfave/cli/v3"

	"github.com/pinkhop/nitpicking/internal/core"
)

// IOStreams holds the standard streams and TTY metadata for a CLI invocation.
type IOStreams struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	StdinIsTTY  bool
	StdoutIsTTY bool
	StderrIsTTY bool
	StdinFD     uintptr
	StdoutFD    uintptr
	StderrFD    uintptr
}

// EnvLookup resolves an environment variable by name.
type EnvLookup func(string) string

// SharedFlags returns the three shared flags accepted by every command (NP-FLAGS-001).
func SharedFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{
			Name:  "workspace",
			Usage: "Path to .np/ directory or its project parent directory (env: NP_WORKSPACE)",
		},
		&cli.StringFlag{
			Name:  "prefix",
			Usage: "Project prefix (1-10 uppercase ASCII letters; env: NP_PREFIX)",
		},
		&cli.StringFlag{
			Name:  "author",
			Usage: "Acting caller identity (env: NP_AUTHOR)",
		},
	}
}

// BoolWithInverse creates a two-state boolean flag supporting --<name>, --no-<name>,
// and --<name>=true|false while rejecting both together (NP-FLAGS-009).
func BoolWithInverse(name, usage string, def bool) *cli.BoolWithInverseFlag {
	return &cli.BoolWithInverseFlag{
		Name:  name,
		Usage: usage,
		Value: def,
	}
}

// ResolveSharedOptions resolves --workspace/--prefix/--author with CLI-over-env precedence (NP-FLAGS-001).
func ResolveSharedOptions(cmd *cli.Command, mode core.ClientMode, env EnvLookup, cwd string) (core.SharedOptions, error) {
	ws := ""
	wsSet := cmd.IsSet("workspace")
	if wsSet {
		ws = cmd.String("workspace")
	} else if env != nil {
		ws = env("NP_WORKSPACE")
	}

	prefix := ""
	if cmd.IsSet("prefix") {
		prefix = cmd.String("prefix")
	} else if env != nil {
		prefix = env("NP_PREFIX")
	}
	if !utf8.ValidString(prefix) {
		return core.SharedOptions{}, core.NewError(core.CategoryValidationError, "invalid_utf8", "Invalid UTF-8",
			"prefix contains invalid UTF-8 bytes")
	}

	author := ""
	if cmd.IsSet("author") {
		author = cmd.String("author")
	} else if env != nil {
		author = env("NP_AUTHOR")
	}
	if !utf8.ValidString(author) {
		return core.SharedOptions{}, core.NewError(core.CategoryValidationError, "invalid_utf8", "Invalid UTF-8",
			"author contains invalid UTF-8 bytes")
	}

	return core.SharedOptions{
		Mode:              mode,
		ExplicitWorkspace: ws,
		WorkspaceSet:      wsSet,
		ExplicitPrefix:    prefix,
		Author:            author,
		CWD:               cwd,
	}, nil
}

// OptionalClaimToken extracts --claim-token as a core.OptionalToken (NP-FLAGS-007).
func OptionalClaimToken(cmd *cli.Command) (core.OptionalToken, error) {
	if !cmd.IsSet("claim-token") {
		return core.OptionalToken{}, nil
	}
	val := cmd.String("claim-token")
	if !utf8.ValidString(val) {
		return core.OptionalToken{}, core.NewError(core.CategoryValidationError, "invalid_utf8", "Invalid UTF-8",
			"--claim-token must be valid UTF-8")
	}
	return core.OptionalToken{Present: true, Value: val}, nil
}

// CheckExactArgs verifies that exactly want positional arguments were provided.
func CheckExactArgs(cmd *cli.Command, want int) error {
	got := cmd.Args().Len()
	if got < want {
		return core.NewError(core.CategoryValidationError, "missing_argument", "Missing argument",
			fmt.Sprintf("expected %d positional argument(s), got %d", want, got))
	}
	if got > want {
		return core.NewError(core.CategoryValidationError, "extra_argument", "Unexpected argument",
			fmt.Sprintf("expected %d positional argument(s), got %d (%q)", want, got, cmd.Args().Get(want)))
	}
	return nil
}

// CheckMaxArgs verifies that at most max positional arguments were provided.
func CheckMaxArgs(cmd *cli.Command, max int) error {
	got := cmd.Args().Len()
	if got > max {
		return core.NewError(core.CategoryValidationError, "extra_argument", "Unexpected argument",
			fmt.Sprintf("expected at most %d positional argument(s), got %d (%q)", max, got, cmd.Args().Get(max)))
	}
	return nil
}

// ValidateArgsUTF8 checks that non-path CLI arguments are valid UTF-8 (NP-TYPES-009).
func ValidateArgsUTF8(args []string) error {
	skipNext := false
	isBundleCmd := len(args) > 1 && args[1] == "bundle"
	for i, arg := range args {
		if i == 0 {
			continue
		}
		if skipNext {
			skipNext = false
			continue
		}
		if arg == "--workspace" || arg == "--input" || arg == "--output" || arg == "--to-bundle" {
			skipNext = true
			continue
		}
		if strings.HasPrefix(arg, "--workspace=") ||
			strings.HasPrefix(arg, "--input=") ||
			strings.HasPrefix(arg, "--output=") ||
			strings.HasPrefix(arg, "--to-bundle=") {
			continue
		}
		if isBundleCmd && !strings.HasPrefix(arg, "-") {
			continue
		}
		if !utf8.ValidString(arg) {
			return core.NewError(core.CategoryValidationError, "invalid_utf8", "Invalid UTF-8 argument",
				fmt.Sprintf("argument at position %d is not valid UTF-8", i))
		}
	}
	return nil
}

// ConfigureAndRun configures urfave/cli/v3 to suppress built-in error printing,
// validates non-path UTF-8, runs root, and returns any mapped *core.Error.
func ConfigureAndRun(
	ctx context.Context,
	root *cli.Command,
	args []string,
	streams IOStreams,
) error {
	var capturedErr error

	root.Writer = streams.Stdout
	root.ErrWriter = io.Discard
	root.HideVersion = true
	root.ExitErrHandler = func(_ context.Context, _ *cli.Command, _ error) {}
	root.OnUsageError = func(_ context.Context, _ *cli.Command, err error, _ bool) error {
		return err
	}
	root.CommandNotFound = func(_ context.Context, cmd *cli.Command, name string) {
		capturedErr = core.NewError(core.CategoryValidationError, "unknown_command", "Unknown command",
			fmt.Sprintf("unknown command %q for %s", name, cmd.Name))
	}

	attachUsageHooks(root, &capturedErr)

	if err := ValidateArgsUTF8(args); err != nil {
		return err
	}

	err := root.Run(ctx, args)
	if capturedErr != nil {
		return capturedErr
	}
	if err == nil {
		return nil
	}
	if ce, ok := errors.AsType[*core.Error](err); ok {
		return ce
	}
	if se, ok := errors.AsType[*core.StorageError](err); ok {
		mode := core.ModeNit
		if root.Name == "nitpicking" {
			mode = core.ModeNitpicking
		}
		return core.TranslateStorageErrorForMode(se, mode)
	}
	return core.NewError(core.CategoryValidationError, "invalid_cli_syntax", "Invalid command syntax", err.Error())
}

func attachUsageHooks(cmd *cli.Command, capturedErr *error) {
	cmd.OnUsageError = func(_ context.Context, _ *cli.Command, err error, _ bool) error {
		return err
	}
	cmd.CommandNotFound = func(_ context.Context, c *cli.Command, name string) {
		*capturedErr = core.NewError(core.CategoryValidationError, "unknown_command", "Unknown command",
			fmt.Sprintf("unknown command %q for %s", name, c.Name))
	}
	for _, sub := range cmd.Commands {
		attachUsageHooks(sub, capturedErr)
	}
}

// GroupHelpAction returns a standard Action for command groups that prints group help
// to stdout on bare invocation and rejects unknown subcommands with validation_error (NP-HELP-001).
func GroupHelpAction(cmd *cli.Command) func(context.Context, *cli.Command) error {
	return func(ctx context.Context, c *cli.Command) error {
		if c.Args().Len() > 0 {
			return core.NewError(core.CategoryValidationError, "unknown_command", "Unknown subcommand",
				fmt.Sprintf("unknown subcommand %q for %s", c.Args().First(), c.Name))
		}
		return cli.ShowSubcommandHelp(c)
	}
}

// WriteStdoutOrReport writes data to stdout; if that fails after a committed mutation,
// it reports storage_error (exit 1) to stderr with committedTicketID (never claim_token).
func WriteStdoutOrReport(
	stdout, stderr io.Writer,
	data []byte,
	committedTicketID string,
	formatErr func(*core.Error) []byte,
) int {
	if _, err := stdout.Write(data); err != nil {
		sErr := core.NewError(core.CategoryStorageError, "stdout_write_failed", "Failed writing stdout",
			fmt.Sprintf("failed to write command output to stdout: %v", err))
		if committedTicketID != "" {
			sErr.Context = &core.ErrorContext{TicketID: committedTicketID}
		}
		if stderr != nil {
			// Best-effort diagnostic write to stderr after stdout failure; next step exits 1.
			_, _ = stderr.Write(formatErr(sErr))
		}
		return 1
	}
	return 0
}
