package shared

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/urfave/cli/v3"

	"github.com/pinkhop/nitpicking/internal/core"
)

type failingWriter struct {
	err error
}

func (f failingWriter) Write([]byte) (int, error) {
	return 0, f.err
}

func runSharedCmd(t *testing.T, flags []cli.Flag, args []string, action func(context.Context, *cli.Command) error) error {
	t.Helper()
	root := &cli.Command{
		Name:   "nit",
		Flags:  flags,
		Action: action,
	}
	return ConfigureAndRun(t.Context(), root, append([]string{"nit"}, args...), IOStreams{
		Stdin:  strings.NewReader(""),
		Stdout: io.Discard,
		Stderr: io.Discard,
	})
}

func TestResolveSharedOptions_PrecedenceAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("CLI flags override environment variables", func(t *testing.T) {
		t.Parallel()

		// Given
		env := func(k string) string {
			switch k {
			case "NP_WORKSPACE":
				return "/env/ws"
			case "NP_PREFIX":
				return "ENV"
			case "NP_AUTHOR":
				return "env-author"
			default:
				return ""
			}
		}
		var got core.SharedOptions

		// When
		err := runSharedCmd(t, SharedFlags(), []string{"--workspace", "/cli/ws", "--prefix", "CLI", "--author", "cli-author"}, func(_ context.Context, cmd *cli.Command) error {
			var rErr error
			got, rErr = ResolveSharedOptions(cmd, core.ModeNit, env, "/cwd")
			return rErr
		})
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := core.SharedOptions{
			Mode:              core.ModeNit,
			ExplicitWorkspace: "/cli/ws",
			WorkspaceSet:      true,
			ExplicitPrefix:    "CLI",
			Author:            "cli-author",
			CWD:               "/cwd",
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("SharedOptions mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("falls back to environment variables when flags are omitted", func(t *testing.T) {
		t.Parallel()

		// Given
		env := func(k string) string {
			switch k {
			case "NP_WORKSPACE":
				return "/env/ws"
			case "NP_PREFIX":
				return "ENV"
			case "NP_AUTHOR":
				return "env-author"
			default:
				return ""
			}
		}
		var got core.SharedOptions

		// When
		err := runSharedCmd(t, SharedFlags(), nil, func(_ context.Context, cmd *cli.Command) error {
			var rErr error
			got, rErr = ResolveSharedOptions(cmd, core.ModeNitpicking, env, "/cwd")
			return rErr
		})
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := core.SharedOptions{
			Mode:              core.ModeNitpicking,
			ExplicitWorkspace: "/env/ws",
			WorkspaceSet:      false,
			ExplicitPrefix:    "ENV",
			Author:            "env-author",
			CWD:               "/cwd",
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("SharedOptions mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("explicit empty workspace sets WorkspaceSet true", func(t *testing.T) {
		t.Parallel()

		// Given
		env := func(k string) string {
			if k == "NP_WORKSPACE" {
				return "/env/ws"
			}
			return ""
		}
		var got core.SharedOptions

		// When
		err := runSharedCmd(t, SharedFlags(), []string{"--workspace", ""}, func(_ context.Context, cmd *cli.Command) error {
			var rErr error
			got, rErr = ResolveSharedOptions(cmd, core.ModeNit, env, "/cwd")
			return rErr
		})
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got.WorkspaceSet || got.ExplicitWorkspace != "" {
			t.Fatalf("expected WorkspaceSet=true and empty ExplicitWorkspace, got %+v", got)
		}
	})

	t.Run("rejects invalid UTF-8 in prefix or author from env", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			env  EnvLookup
		}{
			{
				name: "prefix",
				env:  func(k string) string { return map[string]string{"NP_PREFIX": "A\xffB"}[k] },
			},
			{
				name: "author",
				env:  func(k string) string { return map[string]string{"NP_AUTHOR": "alice\xff"}[k] },
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// When
				err := runSharedCmd(t, SharedFlags(), nil, func(_ context.Context, cmd *cli.Command) error {
					_, rErr := ResolveSharedOptions(cmd, core.ModeNit, tc.env, "/cwd")
					return rErr
				})

				// Then
				ce, ok := errors.AsType[*core.Error](err)
				if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "invalid_utf8" {
					t.Fatalf("expected invalid_utf8 validation_error, got %v", err)
				}
			})
		}
	})
}

func TestOptionalClaimToken_OpaqueAndUTF8(t *testing.T) {
	t.Parallel()

	t.Run("absent flag returns Present false", func(t *testing.T) {
		t.Parallel()

		// Given
		flags := []cli.Flag{&cli.StringFlag{Name: "claim-token"}}
		var got core.OptionalToken

		// When
		err := runSharedCmd(t, flags, nil, func(_ context.Context, cmd *cli.Command) error {
			var tErr error
			got, tErr = OptionalClaimToken(cmd)
			return tErr
		})
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Present || got.Value != "" {
			t.Fatalf("expected absent token, got %+v", got)
		}
	})

	t.Run("accepts opaque empty, whitespace, and control bytes when valid UTF-8", func(t *testing.T) {
		t.Parallel()

		for _, val := range []string{"", "  \t ", "tok\x7f"} {
			// Given
			flags := []cli.Flag{&cli.StringFlag{Name: "claim-token"}}
			var got core.OptionalToken

			// When
			err := runSharedCmd(t, flags, []string{"--claim-token", val}, func(_ context.Context, cmd *cli.Command) error {
				var tErr error
				got, tErr = OptionalClaimToken(cmd)
				return tErr
			})
			// Then
			if err != nil {
				t.Fatalf("val %q: unexpected error: %v", val, err)
			}
			if !got.Present || got.Value != val {
				t.Fatalf("val %q: got %+v", val, got)
			}
		}
	})

	t.Run("rejects invalid UTF-8 in claim token", func(t *testing.T) {
		t.Parallel()

		// Given
		root := &cli.Command{
			Name:  "nit",
			Flags: []cli.Flag{&cli.StringFlag{Name: "claim-token"}},
			Action: func(_ context.Context, cmd *cli.Command) error {
				_, err := OptionalClaimToken(cmd)
				return err
			},
		}

		// When
		err := root.Run(t.Context(), []string{"nit", "--claim-token", "bad\xff"})

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "invalid_utf8" {
			t.Fatalf("expected invalid_utf8 validation_error, got %v", err)
		}
	})
}

func TestCheckArgs_ExactAndMax(t *testing.T) {
	t.Parallel()

	t.Run("CheckExactArgs", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name       string
			args       []string
			wantReason string
		}{
			{name: "missing", args: nil, wantReason: "missing_argument"},
			{name: "exact", args: []string{"one"}, wantReason: ""},
			{name: "extra", args: []string{"one", "two"}, wantReason: "extra_argument"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// When
				err := runSharedCmd(t, nil, tc.args, func(_ context.Context, cmd *cli.Command) error {
					return CheckExactArgs(cmd, 1)
				})

				// Then
				if tc.wantReason == "" {
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				ce, ok := errors.AsType[*core.Error](err)
				if !ok || ce.Category != core.CategoryValidationError || ce.Reason != tc.wantReason {
					t.Fatalf("expected reason %q, got %v", tc.wantReason, err)
				}
			})
		}
	})

	t.Run("CheckMaxArgs", func(t *testing.T) {
		t.Parallel()

		// When
		errOK := runSharedCmd(t, nil, []string{"one"}, func(_ context.Context, cmd *cli.Command) error {
			return CheckMaxArgs(cmd, 1)
		})
		errExtra := runSharedCmd(t, nil, []string{"one", "two"}, func(_ context.Context, cmd *cli.Command) error {
			return CheckMaxArgs(cmd, 1)
		})

		// Then
		if errOK != nil {
			t.Fatalf("expected nil for 1 arg, got %v", errOK)
		}
		ce, ok := errors.AsType[*core.Error](errExtra)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "extra_argument" {
			t.Fatalf("expected extra_argument, got %v", errExtra)
		}
	})
}

func TestValidateArgsUTF8_PathExceptionsAndRejections(t *testing.T) {
	t.Parallel()

	// Given
	badBytes := "dir/\xff/file"
	allowed := [][]string{
		{"nit", "ready", "--workspace", badBytes},
		{"nit", "ready", "--workspace=" + badBytes},
		{"nitpicking", "bundle", "create", "--output", badBytes},
		{"nitpicking", "bundle", "create", "--output=" + badBytes},
		{"nitpicking", "bundle", "combine", "--input", badBytes, "--output=" + badBytes},
		{"nitpicking", "bundle", "combine", "--input=" + badBytes},
		{"nitpicking", "bundle", "compare", badBytes, "--to-bundle", badBytes},
		{"nitpicking", "bundle", "compare", badBytes, "--to-bundle=" + badBytes},
	}
	rejected := [][]string{
		{"nit", "ticket", "show", "APP-\xff"},
		{"nit", "ready", "--label", "k:\xff"},
		{"nitpicking", "bundle", "create", "--author=alice\xff"},
	}

	// When / Then
	for _, argv := range allowed {
		if err := ValidateArgsUTF8(argv); err != nil {
			t.Fatalf("expected path arg to be allowed for %v, got %v", argv, err)
		}
	}
	for _, argv := range rejected {
		err := ValidateArgsUTF8(argv)
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "invalid_utf8" {
			t.Fatalf("expected invalid_utf8 for %v, got %v", argv, err)
		}
	}
}

func TestConfigureAndRun_MapsErrorsAndGroupHelp(t *testing.T) {
	t.Parallel()

	t.Run("translates StorageError using root mode without leaking nitpicking to nit", func(t *testing.T) {
		t.Parallel()

		// Given
		makeRoot := func(name string) *cli.Command {
			return &cli.Command{
				Name: name,
				Action: func(_ context.Context, _ *cli.Command) error {
					return &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "corrupt db"}
				},
			}
		}

		// When
		nitErr := ConfigureAndRun(t.Context(), makeRoot("nit"), []string{"nit"}, IOStreams{Stdout: io.Discard, Stderr: io.Discard})
		npErr := ConfigureAndRun(t.Context(), makeRoot("nitpicking"), []string{"nitpicking"}, IOStreams{Stdout: io.Discard, Stderr: io.Discard})

		// Then
		nitCE, ok := errors.AsType[*core.Error](nitErr)
		if !ok || nitCE.Category != core.CategoryStorageError || strings.Contains(strings.ToLower(nitCE.Hint), "nitpicking") {
			t.Fatalf("unexpected nit storage error: %+v", nitCE)
		}
		npCE, ok := errors.AsType[*core.Error](npErr)
		if !ok || npCE.Category != core.CategoryStorageError || !strings.Contains(npCE.Hint, "nitpicking") {
			t.Fatalf("unexpected nitpicking storage error: %+v", npCE)
		}
	})

	t.Run("unknown command and unknown flag map to validation_error", func(t *testing.T) {
		t.Parallel()

		// Given
		root := &cli.Command{
			Name: "nit",
			Commands: []*cli.Command{
				{
					Name:   "ticket",
					Action: GroupHelpAction(nil),
					Commands: []*cli.Command{
						{Name: "show", Action: func(context.Context, *cli.Command) error { return nil }},
					},
				},
			},
		}

		// When
		errCmd := ConfigureAndRun(t.Context(), root, []string{"nit", "ticket", "bogus"}, IOStreams{Stdout: io.Discard, Stderr: io.Discard})
		errFlag := ConfigureAndRun(t.Context(), root, []string{"nit", "--bogus-flag"}, IOStreams{Stdout: io.Discard, Stderr: io.Discard})

		// Then
		ce1, ok := errors.AsType[*core.Error](errCmd)
		if !ok || ce1.Category != core.CategoryValidationError || ce1.Reason != "unknown_command" {
			t.Fatalf("expected unknown_command, got %v", errCmd)
		}
		ce2, ok := errors.AsType[*core.Error](errFlag)
		if !ok || ce2.Category != core.CategoryValidationError || ce2.Reason != "invalid_cli_syntax" {
			t.Fatalf("expected invalid_cli_syntax, got %v", errFlag)
		}
	})

	t.Run("GroupHelpAction prints help on bare group invocation", func(t *testing.T) {
		t.Parallel()

		// Given
		var outBuf bytes.Buffer
		root := &cli.Command{
			Name: "nit",
			Commands: []*cli.Command{
				{
					Name:   "ticket",
					Usage:  "Ticket commands",
					Action: GroupHelpAction(nil),
					Commands: []*cli.Command{
						{Name: "show", Usage: "Show a ticket"},
					},
				},
			},
		}

		// When
		err := ConfigureAndRun(t.Context(), root, []string{"nit", "ticket"}, IOStreams{Stdout: &outBuf, Stderr: io.Discard})
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(outBuf.String(), "show") {
			t.Fatalf("expected subcommand help on stdout, got %q", outBuf.String())
		}
	})
}

func TestWriteStdoutOrReport_SuccessAndPostCommitFailure(t *testing.T) {
	t.Parallel()

	t.Run("writes data and returns 0 on success", func(t *testing.T) {
		t.Parallel()

		// Given
		var outBuf, errBuf bytes.Buffer

		// When
		code := WriteStdoutOrReport(&outBuf, &errBuf, []byte("ok\n"), "", func(ce *core.Error) []byte { return []byte(ce.Reason) })

		// Then
		if code != 0 || outBuf.String() != "ok\n" || errBuf.Len() != 0 {
			t.Fatalf("unexpected result: code=%d out=%q err=%q", code, outBuf.String(), errBuf.String())
		}
	})

	t.Run("reports storage_error with committedTicketID on stdout failure", func(t *testing.T) {
		t.Parallel()

		// Given
		var errBuf bytes.Buffer
		var captured *core.Error

		// When
		code := WriteStdoutOrReport(failingWriter{err: errors.New("broken pipe")}, &errBuf, []byte("payload"), "APP-000001", func(ce *core.Error) []byte {
			captured = ce
			return []byte(ce.Reason + ":" + ce.Context.TicketID)
		})

		// Then
		if code != 1 {
			t.Fatalf("expected exit 1, got %d", code)
		}
		if captured == nil || captured.Category != core.CategoryStorageError || captured.Reason != "stdout_write_failed" {
			t.Fatalf("unexpected captured error: %+v", captured)
		}
		if captured.Context == nil || captured.Context.TicketID != "APP-000001" {
			t.Fatalf("expected TicketID in context, got %+v", captured.Context)
		}
		if errBuf.String() != "stdout_write_failed:APP-000001" {
			t.Fatalf("unexpected stderr: %q", errBuf.String())
		}
	})
}

func TestOrderByFlag_HelpOutputDocumentsSyntaxAndAllFields(t *testing.T) {
	t.Parallel()

	// Given
	var outBuf, errBuf bytes.Buffer
	root := &cli.Command{
		Name:  "nit",
		Flags: []cli.Flag{OrderByFlag()},
	}

	// When
	err := ConfigureAndRun(t.Context(), root, []string{"nit", "--help"}, IOStreams{
		Stdin:  strings.NewReader(""),
		Stdout: &outBuf,
		Stderr: &errBuf,
	})
	// Then
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("expected empty stderr, got %q", errBuf.String())
	}

	helpOut := outBuf.String()
	var orderByLine string
	for line := range strings.Lines(helpOut) {
		if strings.HasPrefix(strings.TrimSpace(line), "--order-by ") {
			orderByLine = line
			break
		}
	}
	if orderByLine == "" {
		t.Fatalf("expected --order-by option in help output:\n%s", helpOut)
	}
	if !strings.Contains(orderByLine, "[ --order-by ") {
		t.Errorf("expected repeatable --order-by syntax in %q", orderByLine)
	}
	for _, want := range []string{
		"<field>[:asc|desc]",
		"default direction: asc",
	} {
		if !strings.Contains(orderByLine, want) {
			t.Errorf("expected %q in --order-by help line %q", want, orderByLine)
		}
	}
	if strings.Contains(strings.ToLower(orderByLine), "nitpicking") {
		t.Errorf("--order-by help line must not mention nitpicking: %q", orderByLine)
	}

	wantFields := []string{
		"author",
		"child_count",
		"claim_author",
		"claimed",
		"claimed_at",
		"created_at",
		"priority",
		"ready",
		"state",
		"ticket_id",
		"title",
	}

	_, afterFields, ok := strings.Cut(orderByLine, "fields:")
	if !ok {
		t.Fatalf("--order-by help line missing 'fields:' list:\n%s", orderByLine)
	}
	listPart, _, _ := strings.Cut(afterFields, ")")
	var gotFields []string
	for item := range strings.SplitSeq(listPart, ",") {
		gotFields = append(gotFields, strings.TrimSpace(item))
	}
	if !slices.Equal(gotFields, wantFields) {
		t.Errorf("--order-by help line listed fields %v, want %v:\n%s", gotFields, wantFields, orderByLine)
	}
	for _, field := range core.ValidSortFields() {
		if !slices.Contains(gotFields, string(field)) {
			t.Errorf("--order-by help line omits accepted sort field %q:\n%s", field, orderByLine)
		}
	}
}
