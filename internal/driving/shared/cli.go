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

// HierarchyPresenceFlags returns the single-occurrence --ancestors and --descendants
// closed-enum filter flags (NP-CMD-QUERY-001, NP-CMD-LABEL-004).
// OnlyOnce enforces single-occurrence semantics at parse time without rendering
// repeatable-flag syntax in --help or splitting comma-containing values.
func HierarchyPresenceFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "ancestors", OnlyOnce: true, Usage: "Filter by ancestor presence (none|some)"},
		&cli.StringFlag{Name: "descendants", OnlyOnce: true, Usage: "Filter by descendant presence (none|some)"},
	}
}

// TicketFilterFlagOptions selects which finalized ticket-level filter flags a command registers
// according to the CLI specification parity matrix (NP-CMD-QUERY-001).
type TicketFilterFlagOptions struct {
	IncludeState       bool
	IncludeLabel       bool
	IncludePriority    bool
	IncludeParent      bool
	IncludeAncestors   bool
	IncludeDescendants bool
	IncludeRoot        bool // hidden deprecated alias for --ancestors=none on query list only
	IncludeClaimed     bool
	IncludeUnclaimed   bool
	IncludeReady       bool
	IncludeCreatedBy   bool
}

// TicketFilterFlags returns the requested subset of canonical ticket filter flags.
func TicketFilterFlags(opts TicketFilterFlagOptions) []cli.Flag {
	var flags []cli.Flag
	if opts.IncludeState {
		flags = append(flags, &cli.StringSliceFlag{Name: "state", Usage: "Repeatable state filter (open|deferred|closed)"})
	}
	if opts.IncludeLabel {
		flags = append(flags, &cli.StringSliceFlag{Name: "label", Usage: "Repeatable label filter (key:value or key:*)"})
	}
	if opts.IncludePriority {
		flags = append(flags, &cli.StringSliceFlag{Name: "priority", Usage: "Repeatable priority filter (P0..P4)"})
	}
	if opts.IncludeParent {
		flags = append(flags, &cli.StringFlag{Name: "parent", Usage: "Direct children of parent ticket ID"})
	}
	if opts.IncludeAncestors {
		flags = append(flags, &cli.StringFlag{Name: "ancestors", OnlyOnce: true, Usage: "Filter by ancestor presence (none|some)"})
	}
	if opts.IncludeRoot {
		flags = append(flags, &cli.BoolFlag{Name: "root", Hidden: true, Usage: "Deprecated alias for --ancestors=none"})
	}
	if opts.IncludeDescendants {
		flags = append(flags, &cli.StringFlag{Name: "descendants", OnlyOnce: true, Usage: "Filter by descendant presence (none|some)"})
	}
	if opts.IncludeClaimed {
		flags = append(flags, &cli.BoolFlag{Name: "claimed", Usage: "Only claimed tickets"})
	}
	if opts.IncludeUnclaimed {
		flags = append(flags, &cli.BoolFlag{Name: "unclaimed", Usage: "Only unclaimed tickets"})
	}
	if opts.IncludeReady {
		flags = append(flags,
			&cli.BoolFlag{Name: "ready", Usage: "Only ready tickets"},
			&cli.BoolFlag{Name: "not-ready", Usage: "Only non-ready tickets"},
		)
	}
	if opts.IncludeCreatedBy {
		flags = append(flags, &cli.StringFlag{Name: "created-by", Usage: "Filter by creating author"})
	}
	return flags
}

// OrderByFlag returns the canonical repeatable --order-by flag shared across
// ready, query list, query blocked, query closable, and claim list
// (NP-TYPES-013, NP-ORDERING-002).
func OrderByFlag() *cli.StringSliceFlag {
	fields := core.ValidSortFields()
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = string(field)
	}
	return &cli.StringSliceFlag{
		Name: "order-by",
		Usage: fmt.Sprintf(
			"Repeatable sort criterion <field>[:asc|desc] (default direction: asc; fields: %s)",
			strings.Join(names, ", "),
		),
	}
}

// SingleStringFlagSlice returns a 1-element slice containing the raw flag value
// when name was explicitly passed on the command line, or nil when omitted.
// This preserves empty-string values such as --ancestors="" for domain validation.
func SingleStringFlagSlice(cmd *cli.Command, name string) []string {
	if !cmd.IsSet(name) {
		return nil
	}
	return []string{cmd.String(name)}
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

// ResolvePositionalOrDeprecatedTicketID resolves a single target ticket ID supplied
// either as positional <ticket_id> or via the deprecated --ticket flag
// (NP-CMD-REL-005, NP-CMD-COMMENT-001). It returns (ticketID, usedDeprecatedFlag, err).
func ResolvePositionalOrDeprecatedTicketID(cmd *cli.Command) (string, bool, error) {
	got := cmd.Args().Len()
	if got > 1 {
		return "", false, core.NewError(core.CategoryValidationError, "extra_argument", "Unexpected argument",
			fmt.Sprintf("expected at most 1 positional argument (<ticket_id>), got %d (%q)", got, cmd.Args().Get(1)))
	}
	hasPositional := got == 1
	hasFlag := cmd.IsSet("ticket")
	if hasPositional && hasFlag {
		return "", false, core.NewError(core.CategoryValidationError, "conflicting_arguments", "Conflicting ticket ID arguments",
			"cannot specify both positional <ticket_id> and deprecated --ticket; pass <ticket_id> as a positional argument only")
	}
	if !hasPositional && !hasFlag {
		return "", false, core.NewError(core.CategoryValidationError, "missing_argument", "Missing ticket ID",
			"expected positional <ticket_id>")
	}
	if hasPositional {
		return cmd.Args().Get(0), false, nil
	}
	return cmd.String("ticket"), true, nil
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
