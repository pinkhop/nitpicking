package nitpicking

import (
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func TestWorkspacePort_ExcludesMergeWorkspaceAtCompileTime(t *testing.T) {
	t.Parallel()

	// Given:
	wsType := reflect.TypeFor[Workspace]()

	// When:
	_, hasMergeWorkspace := wsType.MethodByName("MergeWorkspace")

	// Then:
	if hasMergeWorkspace {
		t.Fatalf("Workspace driving port must omit MergeWorkspace per NTPK-CLI-010")
	}
}

func TestBareOrientation_IgnoresEnvAndPrintsAll12Commands(t *testing.T) {
	t.Parallel()

	// Given:
	app := newMemApp(t, nil)

	// When:
	res := runCLI(t, runOpts{
		App: memAppBridge{app: app},
		Env: map[string]string{
			"NP_WORKSPACE": "/nonexistent/nowhere",
			"NP_PREFIX":    "invalid-prefix",
			"NP_AUTHOR":    "bad\x00author",
		},
	})

	// Then:
	if res.Code != ExitSuccess {
		t.Fatalf("exit=%d; want 0 (stderr=%s)", res.Code, res.Stderr)
	}
	if res.Stderr != "" {
		t.Fatalf("expected empty stderr; got %q", res.Stderr)
	}
	for _, want := range []string{
		"ready", "ticket", "state", "claim", "query", "rel",
		"label", "comment", "workspace", "bundle", "author", "version",
		"--workspace", "NP_WORKSPACE", "--prefix", "NP_PREFIX", "--author", "NP_AUTHOR", "--help",
	} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("orientation missing %q", want)
		}
	}
}

func TestHelpAndGrammarErrors(t *testing.T) {
	t.Parallel()

	t.Run("help ignores invalid NP env vars", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			Env: map[string]string{"NP_PREFIX": "bad"},
		}, "--help")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "nitpicking") {
			t.Errorf("expected help output; got %q", res.Stdout)
		}
	})

	t.Run("unknown command exits 2 with empty stdout", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}}, "bogus")

		// Then:
		if res.Code != ExitValidation {
			t.Fatalf("code=%d; want %d (stderr=%s)", res.Code, ExitValidation, res.Stderr)
		}
		if res.Stdout != "" {
			t.Errorf("expected empty stdout; got %q", res.Stdout)
		}
		if !strings.Contains(res.Stderr, "error[validation_error]:") {
			t.Errorf("expected validation_error on stderr; got %q", res.Stderr)
		}
	})

	t.Run("positional argument on all-flags leaf command exits 2", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}}, "author", "extra-pos")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})

	t.Run("missing, excess, and removed flag rejections exit 2", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		cases := []struct {
			name string
			args []string
		}{
			{name: "missing_ticket_on_show", args: []string{"ticket", "show"}},
			{name: "excess_positional_on_show", args: []string{"ticket", "show", "APP-a1b2c", "APP-b2c3d"}},
			{name: "removed_ticket_flag_on_delete", args: []string{"ticket", "delete", "--ticket", "APP-a1b2c"}},
			{name: "removed_ticket_flag_on_claim_break", args: []string{"claim", "break", "--ticket", "APP-a1b2c"}},
			{name: "removed_output_flag_on_bundle_create", args: []string{"bundle", "create", "--output", "out.npb"}},
			{name: "removed_input_flag_on_bundle_restore", args: []string{"bundle", "restore", "--input", "in.npb"}},
			{name: "removed_input_flag_on_bundle_merge", args: []string{"bundle", "merge", "--input", "in.npb"}},
		}
		for _, tc := range cases {
			res := runCLI(t, runOpts{App: memAppBridge{app: app}}, tc.args...)
			if res.Code != ExitValidation || res.Stdout != "" {
				t.Fatalf("%s: code=%d stdout=%q stderr=%q", tc.name, res.Code, res.Stdout, res.Stderr)
			}
		}
	})

	t.Run("positional help displays arg usage and omits removed flag", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		res := runCLI(t, runOpts{App: memAppBridge{app: app}}, "ticket", "delete", "--help")
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "<ticket_id>") || strings.Contains(res.Stdout, "--ticket") {
			t.Fatalf("unexpected help output:\n%s", res.Stdout)
		}
	})

	t.Run("bundle create help documents optional output path and <prefix>.npb default", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}}, "bundle", "create", "--help")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		for _, want := range []string{"[<output_path>]", "<prefix>.npb", "current", "optional"} {
			if !strings.Contains(res.Stdout, want) {
				t.Errorf("bundle create --help missing %q in:\n%s", want, res.Stdout)
			}
		}
		if strings.Contains(res.Stdout, "--output") {
			t.Errorf("bundle create --help must not offer --output:\n%s", res.Stdout)
		}
	})

	t.Run("root shared flag without subcommand exits 2", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}}, "--workspace", "/tmp/ws")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})

	t.Run("invalid UTF-8 CLI argument exits 2", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}}, "author", "--seed", "bad\xffutf8")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})
}

func TestAuthor_WorkspaceFreeAndDeterministicSeed(t *testing.T) {
	t.Parallel()

	// Given:
	app := newMemApp(t, nil)
	opts := runOpts{
		App: memAppBridge{app: app},
		Env: map[string]string{
			"NP_WORKSPACE": "/does/not/exist",
			"NP_PREFIX":    "invalid",
			"NP_AUTHOR":    "bad\x00",
		},
	}

	// When:
	r1 := runCLI(t, opts, "author", "--seed", "sprint-1", "--workspace", "")
	r2 := runCLI(t, opts, "author", "--seed=sprint-1")

	// Then:
	if r1.Code != ExitSuccess || r2.Code != ExitSuccess {
		t.Fatalf("codes: r1=%d (%s) r2=%d (%s)", r1.Code, r1.Stderr, r2.Code, r2.Stderr)
	}
	if r1.Stdout != r2.Stdout {
		t.Errorf("seeded authors differ: %q vs %q", r1.Stdout, r2.Stdout)
	}
	author := strings.TrimSpace(r1.Stdout)
	if err := domain.ValidateAuthor(author); err != nil {
		t.Errorf("generated invalid author %q: %v", author, err)
	}
}

func TestVersion_WorkspaceFreeAndIncludesBuildProvenance(t *testing.T) {
	t.Parallel()

	// Given:
	app := newMemApp(t, nil)

	// When:
	res := runCLI(t, runOpts{
		App: memAppBridge{app: app},
		Env: map[string]string{"NP_WORKSPACE": "/missing"},
		BuildInfo: func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				GoVersion: "go1.27.4",
				Main:      debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "1234567890abcdef"},
					{Key: "vcs.time", Value: "2026-12-07T00:00:00Z"},
					{Key: "vcs.modified", Value: "false"},
				},
			}, true
		},
	}, "version", "--workspace", "")

	// Then:
	if res.Code != ExitSuccess || res.Stderr != "" {
		t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
	}
	for _, want := range []string{
		CLIVersion,
		domain.ContractVersion,
		runtime.GOOS + "/" + runtime.GOARCH,
		"1234567890ab",
	} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("version output missing %q in:\n%s", want, res.Stdout)
		}
	}
}

func TestProseHelpDocumentsGFM(t *testing.T) {
	t.Parallel()

	app := newMemApp(t, nil)
	commands := [][]string{
		{"ticket", "create", "--help"},
		{"ticket", "update", "--help"},
		{"ticket", "show", "--help"},
		{"ticket", "history", "--help"},
		{"state", "close", "--help"},
		{"comment", "add", "--help"},
		{"comment", "show", "--help"},
		{"comment", "search", "--help"},
	}

	for _, args := range commands {
		t.Run(strings.Join(args[:2], "_"), func(t *testing.T) {
			t.Parallel()
			// Given/When:
			res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/empty"}, args...)
			// Then:
			if res.Code != ExitSuccess || res.Stderr != "" {
				t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
			}
			if !strings.Contains(res.Stdout, "GFM") {
				t.Errorf("%v --help should document GFM treatment:\n%s", args[:2], res.Stdout)
			}
		})
	}
}

func TestHelp_LeafFlagGrouping(t *testing.T) {
	t.Parallel()

	app := newMemApp(t, nil)
	cases := []struct {
		path     string
		required []string
		optional []string
	}{
		// Top-level leaf commands
		{path: "ready", optional: []string{"--label", "--trunc", "--no-trunc", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "author", optional: []string{"--seed", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "version", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// ticket
		{path: "ticket create", required: []string{"--title", "--author"}, optional: []string{"--description", "--acceptance-criteria", "--priority", "--state", "--parent", "--label", "--interactive", "--claim", "--no-claim", "--workspace", "--prefix", "--help, -h"}},
		{path: "ticket show", optional: []string{"--include-comments", "--no-include-comments", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "ticket update", required: []string{"--author"}, optional: []string{"--title", "--description", "--clear-description", "--acceptance-criteria", "--clear-acceptance-criteria", "--priority", "--parent", "--clear-parent", "--interactive", "--workspace", "--prefix", "--help, -h"}},
		{path: "ticket delete", required: []string{"--author"}, optional: []string{"--children", "--claim-token", "--workspace", "--prefix", "--help, -h"}},
		{path: "ticket history", optional: []string{"--oneline", "--no-oneline", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "ticket progress", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// state
		{path: "state close", required: []string{"--reason", "--author"}, optional: []string{"--interactive", "--claim-token", "--on-claimed", "--retain-claim", "--cascade", "--workspace", "--prefix", "--help, -h"}},
		{path: "state close-completed", required: []string{"--reason", "--author"}, optional: []string{"--label", "--on-claimed", "--dry-run", "--no-dry-run", "--workspace", "--prefix", "--help, -h"}},
		{path: "state defer", required: []string{"--author"}, optional: []string{"--claim-token", "--on-claimed", "--retain-claim", "--cascade", "--workspace", "--prefix", "--help, -h"}},
		{path: "state undefer", required: []string{"--author"}, optional: []string{"--label", "--claim-token", "--on-claimed", "--retain-claim", "--cascade", "--workspace", "--prefix", "--help, -h"}},

		// claim
		{path: "claim list", optional: []string{"--state", "--label", "--priority", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "claim acquire", required: []string{"--author"}, optional: []string{"--label", "--workspace", "--prefix", "--help, -h"}},
		{path: "claim next", required: []string{"--author"}, optional: []string{"--label", "--workspace", "--prefix", "--help, -h"}},
		{path: "claim release", required: []string{"--claim-token"}, optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "claim break", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// query
		{path: "query list", optional: []string{"--state", "--label", "--priority", "--parent", "--root", "--claimed", "--unclaimed", "--ready", "--not-ready", "--created-by", "--trunc", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "query blocked", optional: []string{"--label", "--trunc", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "query closable", optional: []string{"--label", "--trunc", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "query search", optional: []string{"--state", "--label", "--include-comments", "--trunc", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "query tally", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// rel
		{path: "rel add", required: []string{"--source", "--type", "--target", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "rel remove", required: []string{"--source", "--type", "--target", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "rel summary", optional: []string{"--include-closed", "--no-include-closed", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "rel graph", optional: []string{"--include-closed", "--no-include-closed", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "rel tree", required: []string{"--ticket"}, optional: []string{"--expand", "--trunc", "--workspace", "--prefix", "--author", "--help, -h"}},

		// label
		{path: "label set", required: []string{"--ticket", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "label remove", required: []string{"--ticket", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "label propagate", required: []string{"--ticket", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "label list", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// comment
		{path: "comment add", required: []string{"--ticket", "--body", "--author"}, optional: []string{"--interactive", "--workspace", "--prefix", "--help, -h"}},
		{path: "comment show", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "comment search", optional: []string{"--ticket", "--comment-author", "--label", "--parent", "--tree", "--related-to", "--workspace", "--prefix", "--author", "--help, -h"}},

		// workspace
		{path: "workspace init", required: []string{"--prefix"}, optional: []string{"--workspace", "--author", "--help, -h"}},
		{path: "workspace info", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "workspace doctor", optional: []string{"--stale-deferred-days", "--reference-time", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "workspace fix", required: []string{"--author"}, optional: []string{"--dry-run", "--no-dry-run", "--workspace", "--prefix", "--help, -h"}},
		{path: "workspace reset", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// bundle
		{path: "bundle create", optional: []string{"--overwrite", "--no-overwrite", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "bundle restore", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "bundle merge", optional: []string{"--dry-run", "--no-dry-run", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "bundle combine", required: []string{"--input", "--output"}, optional: []string{"--overwrite", "--no-overwrite", "--workspace", "--prefix", "--author", "--help, -h"}},
	}

	// Verify 100% coverage of all leaf commands in buildRootCommand.
	root := buildRootCommand(&runState{})
	var actualLeaves []string
	var walk func(prefix string, cmds []*cli.Command)
	walk = func(prefix string, cmds []*cli.Command) {
		for _, c := range cmds {
			p := c.Name
			if prefix != "" {
				p = prefix + " " + c.Name
			}
			if len(c.Commands) == 0 {
				actualLeaves = append(actualLeaves, p)
			} else {
				walk(p, c.Commands)
			}
		}
	}
	walk("", root.Commands)
	if len(cases) != len(actualLeaves) {
		t.Fatalf("test cases cover %d leaf commands, actual root has %d", len(cases), len(actualLeaves))
	}

	hasFlagInSection := func(sec, flag string) bool {
		for line := range strings.SplitSeq(sec, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == flag || strings.HasPrefix(trimmed, flag+" ") || strings.HasPrefix(trimmed, flag+",") {
				return true
			}
		}
		return false
	}

	assertHelpGrouping := func(t *testing.T, stdout string, required, optional []string) {
		t.Helper()
		reqIdx := strings.Index(stdout, "REQUIRED FLAGS:")
		optIdx := strings.Index(stdout, "OPTIONAL FLAGS:")
		if optIdx == -1 {
			t.Fatalf("missing OPTIONAL FLAGS: section in:\n%s", stdout)
		}
		if len(required) > 0 {
			if reqIdx == -1 {
				t.Fatalf("missing REQUIRED FLAGS: section in:\n%s", stdout)
			}
			if reqIdx > optIdx {
				t.Fatalf("REQUIRED FLAGS: must appear before OPTIONAL FLAGS: in:\n%s", stdout)
			}
			reqSec := stdout[reqIdx:optIdx]
			optSec := stdout[optIdx:]
			for _, f := range required {
				if !hasFlagInSection(reqSec, f) {
					t.Errorf("REQUIRED FLAGS: missing %q in:\n%s", f, reqSec)
				}
				if hasFlagInSection(optSec, f) {
					t.Errorf("OPTIONAL FLAGS: should not contain required flag %q in:\n%s", f, optSec)
				}
			}
			for _, f := range optional {
				if hasFlagInSection(reqSec, f) {
					t.Errorf("REQUIRED FLAGS: should not contain optional flag %q in:\n%s", f, reqSec)
				}
				if !hasFlagInSection(optSec, f) {
					t.Errorf("OPTIONAL FLAGS: missing %q in:\n%s", f, optSec)
				}
			}
		} else {
			if reqIdx != -1 {
				t.Fatalf("unexpected REQUIRED FLAGS: section when no flags are required:\n%s", stdout)
			}
			optSec := stdout[optIdx:]
			for _, f := range optional {
				if !hasFlagInSection(optSec, f) {
					t.Errorf("OPTIONAL FLAGS: missing %q in:\n%s", f, optSec)
				}
			}
		}
	}

	for _, tc := range cases {
		t.Run(strings.ReplaceAll(tc.path, " ", "_"), func(t *testing.T) {
			t.Parallel()
			// Given:
			args := append(strings.Split(tc.path, " "), "--help")
			// When:
			res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/empty"}, args...)
			// Then:
			if res.Code != ExitSuccess || res.Stderr != "" {
				t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
			}
			assertHelpGrouping(t, res.Stdout, tc.required, tc.optional)
		})
	}

	t.Run("short_flag_and_help_subcommand", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name     string
			args     []string
			required []string
			optional []string
		}{
			{
				name:     "short_h_workspace_init",
				args:     []string{"workspace", "init", "-h"},
				required: []string{"--prefix"},
				optional: []string{"--workspace", "--author", "--help, -h"},
			},
			{
				name:     "help_subcommand_optional_only",
				args:     []string{"help", "ready"},
				optional: []string{"--label", "--workspace", "--prefix", "--author", "--help, -h"},
			},
			{
				name:     "group_help_subcommand_required",
				args:     []string{"workspace", "help", "init"},
				required: []string{"--prefix"},
				optional: []string{"--workspace", "--author", "--help, -h"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				// Given: tc.args
				// When:
				res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/empty"}, tc.args...)
				// Then:
				if res.Code != ExitSuccess || res.Stderr != "" {
					t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
				}
				assertHelpGrouping(t, res.Stdout, tc.required, tc.optional)
			})
		}
	})
}

// TestRootHelp_IncludesTerseCommonCommandsHint verifies cli-root-help-common-commands-hint
// (NTPK-CLI-002, NTPK-CLI-004, NTPK-CLI-005).
func TestRootHelp_IncludesTerseCommonCommandsHint(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
	}{
		{name: "long_help_flag", args: []string{"--help"}},
		{name: "short_help_flag", args: []string{"-h"}},
		{name: "help_subcommand", args: []string{"help"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given:
			app := newMemApp(t, nil)

			// When:
			res := runCLI(t, runOpts{
				App: memAppBridge{app: app},
				CWD: "/empty",
				Env: map[string]string{
					"NP_WORKSPACE": "/nonexistent/broken",
					"NP_PREFIX":    "bad!",
					"NP_AUTHOR":    "   ",
				},
			}, tc.args...)

			// Then:
			if res.Code != ExitSuccess || res.Stderr != "" {
				t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
			}

			for _, want := range []string{
				"NAME:", "USAGE:", "COMMANDS:", "GLOBAL OPTIONS:", "--help, -h",
				"ready", "ticket", "state", "claim", "query", "rel",
				"label", "comment", "workspace", "bundle", "author", "version",
			} {
				if !strings.Contains(res.Stdout, want) {
					t.Errorf("root help missing existing content %q in:\n%s", want, res.Stdout)
				}
			}

			const header = "COMMON COMMANDS:"
			idx := strings.Index(res.Stdout, header)
			if idx == -1 {
				t.Fatalf("root help missing %q section in:\n%s", header, res.Stdout)
			}
			hintSection := res.Stdout[idx:]
			for _, wantCmd := range []string{
				"workspace init <your-project-prefix>",
				"query list",
				"ready",
				"ticket show",
				"ticket create",
				"comment add",
				"state close",
				"state defer",
				"state undefer",
			} {
				if !strings.Contains(hintSection, wantCmd) {
					t.Errorf("COMMON COMMANDS section missing %q in:\n%s", wantCmd, hintSection)
				}
			}

			nonEmptyLines := 0
			for line := range strings.Lines(hintSection) {
				trimmed := strings.TrimRight(line, "\r\n")
				if strings.TrimSpace(trimmed) == "" {
					continue
				}
				nonEmptyLines++
				if len(trimmed) > 80 {
					t.Errorf("COMMON COMMANDS line exceeds 80 columns (%d): %q", len(trimmed), trimmed)
				}
			}
			if nonEmptyLines > 3 {
				t.Errorf("COMMON COMMANDS section too verbose (%d non-empty lines, want <= 3):\n%s", nonEmptyLines, hintSection)
			}
		})
	}
}

func TestGroupAndLeafHelp_OmitRootCommonCommandsHint(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
	}{
		{name: "group_help_flag", args: []string{"ticket", "--help"}},
		{name: "group_bare", args: []string{"bundle"}},
		{name: "leaf_ready", args: []string{"ready", "--help"}},
		{name: "leaf_workspace_init", args: []string{"workspace", "init", "--help"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given:
			app := newMemApp(t, nil)

			// When:
			res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/empty"}, tc.args...)

			// Then:
			if res.Code != ExitSuccess || res.Stderr != "" {
				t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
			}
			if strings.Contains(res.Stdout, "COMMON COMMANDS:") {
				t.Errorf("non-root help unexpectedly contains COMMON COMMANDS:\n%s", res.Stdout)
			}
		})
	}
}
