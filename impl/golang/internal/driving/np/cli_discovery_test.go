package np_test

import (
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestCLI_BareOrientation(t *testing.T) {
	t.Parallel()

	// Given: no workspace and invalid NP_* env vars
	app := newMemApp(t, nil)
	env := map[string]string{
		"NP_WORKSPACE": "/nonexistent",
		"NP_PREFIX":    "bad!",
		"NP_AUTHOR":    "   ",
	}

	// When: bare np is invoked
	code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", env, "")

	// Then: plain-Markdown orientation on stdout, empty stderr, exit 0
	if code != 0 {
		t.Fatalf("got exit=%d, want 0 (stderr=%s)", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("expected empty stderr, got %q", stderr)
	}
	for _, want := range []string{
		"<<'EOF'",
		"< payload.json",
		"NP_WORKSPACE",
		"NP_PREFIX",
		"NP_AUTHOR",
		"claim next",
		"`6`",
		"ready",
		"ticket",
		"state",
		"claim",
		"query",
		"rel",
		"label",
		"comment",
		"workspace",
		"author",
		"version",
		"GFM",
		"description",
		"acceptance_criteria",
		"closing_reason",
		"body",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("bare orientation missing %q", want)
		}
	}
}

func TestCLI_BareOrientation_IncludesConciseQuickStart(t *testing.T) {
	t.Parallel()

	// Given: no workspace and invalid NP_* env vars
	app := newMemApp(t, nil)
	env := map[string]string{
		"NP_WORKSPACE": "/nonexistent",
		"NP_PREFIX":    "bad!",
		"NP_AUTHOR":    "   ",
	}

	// When: bare np is invoked
	code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", env, "")

	// Then: stdout includes a concise Quick Start section covering the six starter workflows without ANSI escapes or stderr
	if code != 0 {
		t.Fatalf("got exit=%d, want 0 (stderr=%s)", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("expected empty stderr, got %q", stderr)
	}
	if strings.Contains(stdout, "\x1b[") {
		t.Fatalf("bare orientation must not contain ANSI escapes, got %q", stdout)
	}

	const header = "## Quick Start\n"
	_, after, ok := strings.Cut(stdout, header)
	if !ok {
		t.Fatalf("bare orientation missing %q section:\n%s", "## Quick Start", stdout)
	}
	quickStartSection, _, _ := strings.Cut(after, "\n## ")
	quickStartSection = strings.TrimSpace(quickStartSection)
	if quickStartSection == "" {
		t.Fatal("Quick Start section is empty")
	}

	for _, want := range []string{
		"np query list",
		"np ready",
		"np ticket show <ticket_id>",
		"np ticket create",
		"np comment add --ticket <ticket_id>",
		"np state close <ticket_id>",
		"np state defer <ticket_id>",
		"np state undefer <ticket_id>",
	} {
		if !strings.Contains(quickStartSection, want) {
			t.Fatalf("Quick Start section missing %q:\n%s", want, quickStartSection)
		}
	}

	bulletCount := 0
	for line := range strings.SplitSeq(quickStartSection, "\n") {
		if strings.HasPrefix(line, "- ") {
			bulletCount++
		}
	}
	if bulletCount != 6 {
		t.Fatalf("got %d Quick Start bullets, want 6:\n%s", bulletCount, quickStartSection)
	}

	for _, nonStarter := range []string{
		"ticket update",
		"ticket history",
		"ticket progress",
		"query search",
		"query blocked",
		"query closable",
		"query tally",
		"claim acquire",
		"claim next",
		"claim release",
		"rel add",
		"label set",
		"workspace info",
		"workspace doctor",
		"workspace fix",
	} {
		if strings.Contains(quickStartSection, nonStarter) {
			t.Fatalf("Quick Start section should stay minimal, but contains %q:\n%s", nonStarter, quickStartSection)
		}
	}

	for _, heading := range []string{
		"## Model & Safety Rules",
		"## Invocation & JSON Conventions",
		"## Shared Flags & Environment Variables",
		"## Top-Level Commands",
	} {
		if !strings.Contains(stdout, heading) {
			t.Fatalf("bare orientation missing existing heading %q", heading)
		}
	}
}

func TestCLI_HelpAndGroupHelp(t *testing.T) {
	t.Parallel()

	app := newMemApp(t, nil)
	env := map[string]string{
		"NP_WORKSPACE": "/broken",
		"NP_PREFIX":    "bad!",
		"NP_AUTHOR":    "   ",
	}

	t.Run("root_help_shows_help_subcommand", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", env, "", "--help")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		if !strings.Contains(stdout, "help, h") {
			t.Fatalf("root --help should list built-in help subcommand, got:\n%s", stdout)
		}
	})

	t.Run("help_subcommand_works", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", env, "", "help", "ticket")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		if !strings.Contains(stdout, "create") {
			t.Fatalf("np help ticket missing subcommands, got:\n%s", stdout)
		}
	})

	t.Run("leaf_help_lists_shared_and_inverse_flags", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", env, "", "state", "close", "--help")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		for _, want := range []string{
			"<ticket_id>", "--claim-token", "--retain-claim", "--no-retain-claim",
			"--cascade", "--no-cascade", "--on-claimed", "--workspace", "--prefix", "--author",
		} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("leaf --help missing %q in:\n%s", want, stdout)
			}
		}
		if strings.Contains(stdout, "--ticket") {
			t.Fatalf("state close --help should not list removed --ticket flag:\n%s", stdout)
		}
	})

	t.Run("bare_group_shows_subcommands", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", env, "", "rel")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		for _, sub := range []string{"add", "remove", "summary", "graph", "tree"} {
			if !strings.Contains(stdout, sub) {
				t.Fatalf("bare group help missing %q", sub)
			}
		}
	})
}

func TestCLI_GrammarRejections(t *testing.T) {
	t.Parallel()

	app := newMemApp(t, nil)
	if err := app.Init(t.Context(), "/", "APP"); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	cases := []struct {
		name string
		args []string
	}{
		{name: "shared_flag_at_root", args: []string{"--workspace", "/work/repo"}},
		{name: "shared_flag_at_group", args: []string{"ticket", "--workspace", "/work/repo"}},
		{name: "unknown_command", args: []string{"bundle"}},
		{name: "unknown_subcommand", args: []string{"ticket", "delete"}},
		{name: "positional_arg_on_all_flags_leaf", args: []string{"ready", "APP-a1b2c"}},
		{name: "excess_positional_arg_on_positional_leaf", args: []string{"ticket", "show", "APP-a1b2c", "APP-b2c3d"}},
		{name: "missing_required_positional_arg", args: []string{"ticket", "show"}},
		{name: "removed_ticket_flag_on_show", args: []string{"ticket", "show", "--ticket", "APP-a1b2c"}},
		{name: "removed_label_flag_on_label_set", args: []string{"label", "set", "--ticket", "APP-a1b2c", "--label", "a:b"}},
		{name: "removed_key_flag_on_label_remove", args: []string{"label", "remove", "--ticket", "APP-a1b2c", "--key", "a"}},
		{name: "removed_key_flag_on_label_propagate", args: []string{"label", "propagate", "--ticket", "APP-a1b2c", "--key", "a"}},
		{name: "removed_comment_flag_on_comment_show", args: []string{"comment", "show", "--comment", "APP-a1b2c-c000001"}},
		{name: "removed_query_flag_on_query_search", args: []string{"query", "search", "--query", "foo"}},
		{name: "removed_query_flag_on_comment_search", args: []string{"comment", "search", "--query", "foo"}},
		{name: "removed_check_flag_on_workspace_fix", args: []string{"workspace", "fix", "--check", "dangling_parent"}},
		{name: "unknown_flag_claim_token_on_update", args: []string{"ticket", "update", "APP-a1b2c", "--claim-token", "secret123"}},
		{name: "conflicting_paired_bool", args: []string{"state", "close", "APP-a1b2c", "--cascade", "--no-cascade"}},
		{name: "empty_workspace_cli_flag", args: []string{"workspace", "info", "--workspace", ""}},
		{name: "help_unknown_topic", args: []string{"help", "nonexistent"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given/When:
			code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "", tc.args...)
			// Then:
			if code != 2 {
				t.Fatalf("got exit=%d, want 2 (stdout=%q stderr=%q)", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout, got %q", stdout)
			}
			errObj := decodeJSONObject(t, stderr)
			if errObj["category"] != "validation_error" || errObj["exit_code"] != float64(2) {
				t.Fatalf("unexpected stderr JSON: %v", errObj)
			}
			if strings.Contains(stderr, "secret123") {
				t.Fatalf("stderr leaked secret token: %s", stderr)
			}
		})
	}
}

func TestCLI_PrefixAwareDiscoveryAndSharedFlags(t *testing.T) {
	t.Parallel()

	// Given: nested real directories OTH (root), APP (root/sub), and TGT (root/target)
	root := t.TempDir()
	subDir := root + "/sub"
	targetDir := root + "/target"
	if err := mkDirAll(subDir, targetDir); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	app := newBBoltApp(t, nil)
	if err := app.Init(t.Context(), root, "OTH"); err != nil {
		t.Fatalf("Init OTH: %v", err)
	}
	if err := app.Init(t.Context(), subDir, "APP"); err != nil {
		t.Fatalf("Init APP: %v", err)
	}
	if err := app.Init(t.Context(), targetDir, "TGT"); err != nil {
		t.Fatalf("Init TGT: %v", err)
	}

	t.Run("flag_overrides_env_and_empty_env_is_unset", func(t *testing.T) {
		t.Parallel()
		// Given:
		env := map[string]string{
			"NP_WORKSPACE": root,
			"NP_PREFIX":    "",
			"NP_AUTHOR":    "",
		}
		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, subDir, env, "", "workspace", "info", "--workspace=../target")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		got := decodeJSONObject(t, stdout)
		assertExactKeys(t, got, "workspace_path", "prefix", "replica_id")
		if got["prefix"] != "TGT" || !strings.HasSuffix(mustString(t, got, "workspace_path"), "/target/.np") {
			t.Fatalf("unexpected workspace info: %v", got)
		}
	})

	t.Run("prefix_aware_upward_skip", func(t *testing.T) {
		t.Parallel()
		// Given: cwd inside subDir (APP), looking for OTH
		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, subDir, nil, "", "workspace", "info", "--prefix", "OTH")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		got := decodeJSONObject(t, stdout)
		if got["prefix"] != "OTH" {
			t.Fatalf("unexpected workspace info: %v", got)
		}
	})

	t.Run("explicit_workspace_prefix_mismatch_polarity", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, root, nil, "", "workspace", "info", "--workspace", subDir, "--prefix", "OTH")
		// Then:
		if code != 5 || stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		errObj := decodeJSONObject(t, stderr)
		ctx := mustMap(t, errObj, "context")
		if ctx["expected_prefix"] != "OTH" || ctx["actual_prefix"] != "APP" {
			t.Fatalf("wrong prefix mismatch polarity: %v", ctx)
		}
	})

	t.Run("cross_id_mismatch_omits_expected_actual", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, _, stderr := runCLI(t, memAppBridge{app: app}, subDir, map[string]string{"NP_AUTHOR": "agent-1"}, "",
			"rel", "add", "--source", "APP-a1b2c", "--type", "blocks", "--target", "OTH-d3e4f")
		// Then:
		if code != 5 {
			t.Fatalf("got code=%d, want 5 (stderr=%s)", code, stderr)
		}
		errObj := decodeJSONObject(t, stderr)
		if errObj["category"] != "prefix_mismatch" {
			t.Fatalf("unexpected category: %v", errObj)
		}
	})

	t.Run("author_ignored_on_read", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, subDir, map[string]string{"NP_AUTHOR": "   "}, "", "ready")
		// Then:
		if code != 0 || stderr != "" || stdout != "[]\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("dash_leading_flag_value_and_no_comma_split", func(t *testing.T) {
		t.Parallel()
		// Given: isolated workspace with comma in label value and dash-leading title
		localApp := newMemApp(t, nil)
		if err := localApp.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}
		ws, err := localApp.Open(t.Context(), "/", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer func() { _ = ws.Close() }()
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Fix -flaky test",
			Author: "alice",
			Labels: []nitpicking.Label{{Key: "env", Value: "a,b"}},
		}); err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}

		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: localApp}, "/", nil, "",
			"query", "search", "--label", "env:a,b", "--", "-flaky")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		items := decodeJSONArray(t, stdout)
		if len(items) != 1 {
			t.Fatalf("got %d items, want 1", len(items))
		}

		// Also verify --flag=-value on query list --created-by=-bot.
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Bot ticket",
			Author: "-bot",
		}); err != nil {
			t.Fatalf("CreateTicket bot: %v", err)
		}
		code, stdout, stderr = runCLI(t, memAppBridge{app: localApp}, "/", nil, "",
			"query", "list", "--created-by=-bot")
		if code != 0 || stderr != "" {
			t.Fatalf("query list --created-by=-bot: code=%d stderr=%q", code, stderr)
		}
		botItems := decodeJSONArray(t, stdout)
		if len(botItems) != 1 {
			t.Fatalf("got %d bot items, want 1", len(botItems))
		}
	})
}

func TestCLI_ProseHelpDocumentsGFM(t *testing.T) {
	t.Parallel()

	app := newMemApp(t, nil)
	commands := [][]string{
		{"ticket", "create", "--help"},
		{"ticket", "update", "--help"},
		{"ticket", "show", "--help"},
		{"state", "close", "--help"},
		{"comment", "add", "--help"},
		{"comment", "show", "--help"},
	}

	for _, args := range commands {
		t.Run(strings.Join(args[:2], "_"), func(t *testing.T) {
			t.Parallel()
			// Given/When:
			code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", nil, "", args...)
			// Then:
			if code != 0 || stderr != "" {
				t.Fatalf("code=%d stderr=%q", code, stderr)
			}
			if !strings.Contains(stdout, "GFM") {
				t.Errorf("%v --help should document GFM treatment:\n%s", args[:2], stdout)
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
		{path: "ready", optional: []string{"--label", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "author", optional: []string{"--seed", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "version", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// ticket
		{path: "ticket create", required: []string{"--author"}, optional: []string{"--claim", "--no-claim", "--workspace", "--prefix", "--help, -h"}},
		{path: "ticket show", optional: []string{"--include-comments", "--no-include-comments", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "ticket update", required: []string{"--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "ticket history", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "ticket progress", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// state
		{path: "state close", required: []string{"--author"}, optional: []string{"--claim-token", "--retain-claim", "--cascade", "--on-claimed", "--workspace", "--prefix", "--help, -h"}},
		{path: "state defer", required: []string{"--author"}, optional: []string{"--claim-token", "--retain-claim", "--cascade", "--on-claimed", "--workspace", "--prefix", "--help, -h"}},
		{path: "state undefer", required: []string{"--author"}, optional: []string{"--label", "--claim-token", "--retain-claim", "--cascade", "--on-claimed", "--workspace", "--prefix", "--help, -h"}},

		// claim
		{path: "claim acquire", required: []string{"--author"}, optional: []string{"--label", "--workspace", "--prefix", "--help, -h"}},
		{path: "claim next", required: []string{"--author"}, optional: []string{"--label", "--workspace", "--prefix", "--help, -h"}},
		{path: "claim release", required: []string{"--claim-token"}, optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// query
		{path: "query list", optional: []string{"--state", "--label", "--priority", "--parent", "--root", "--claimed", "--unclaimed", "--ready", "--not-ready", "--created-by", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "query blocked", optional: []string{"--label", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "query closable", optional: []string{"--label", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "query search", optional: []string{"--state", "--label", "--include-comments", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "query tally", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// rel
		{path: "rel add", required: []string{"--source", "--type", "--target", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "rel remove", required: []string{"--source", "--type", "--target", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "rel summary", optional: []string{"--include-closed", "--no-include-closed", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "rel graph", optional: []string{"--include-closed", "--no-include-closed", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "rel tree", required: []string{"--ticket"}, optional: []string{"--expand", "--workspace", "--prefix", "--author", "--help, -h"}},

		// label
		{path: "label set", required: []string{"--ticket", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "label remove", required: []string{"--ticket", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "label propagate", required: []string{"--ticket", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "label list", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},

		// comment
		{path: "comment add", required: []string{"--ticket", "--author"}, optional: []string{"--workspace", "--prefix", "--help, -h"}},
		{path: "comment show", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "comment search", optional: []string{"--ticket", "--comment-author", "--label", "--parent", "--tree", "--related-to", "--workspace", "--prefix", "--author", "--help, -h"}},

		// workspace
		{path: "workspace info", optional: []string{"--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "workspace doctor", optional: []string{"--stale-deferred-days", "--reference-time", "--workspace", "--prefix", "--author", "--help, -h"}},
		{path: "workspace fix", required: []string{"--author"}, optional: []string{"--dry-run", "--no-dry-run", "--workspace", "--prefix", "--help, -h"}},
	}

	// Verify 100% coverage of all leaf commands discovered from np --help / np <group> --help.
	parseCommandNames := func(helpOut string) []string {
		var names []string
		inCommands := false
		for line := range strings.SplitSeq(helpOut, "\n") {
			if strings.TrimSpace(line) == "COMMANDS:" {
				inCommands = true
				continue
			}
			if !inCommands {
				continue
			}
			if strings.TrimSpace(line) == "" {
				continue
			}
			if !strings.HasPrefix(line, "   ") {
				break
			}
			fields := strings.Fields(line)
			if len(fields) > 0 && fields[0] != "help," {
				names = append(names, fields[0])
			}
		}
		return names
	}
	_, rootHelp, _ := runCLI(t, memAppBridge{app: app}, "/empty", nil, "", "--help")
	var discoveredLeaves []string
	for _, top := range parseCommandNames(rootHelp) {
		_, subHelp, _ := runCLI(t, memAppBridge{app: app}, "/empty", nil, "", top, "--help")
		subs := parseCommandNames(subHelp)
		if len(subs) == 0 {
			discoveredLeaves = append(discoveredLeaves, top)
			continue
		}
		for _, sub := range subs {
			discoveredLeaves = append(discoveredLeaves, top+" "+sub)
		}
	}
	if len(cases) != len(discoveredLeaves) {
		t.Fatalf("test cases cover %d leaf commands, discovered %d (%v)", len(cases), len(discoveredLeaves), discoveredLeaves)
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
			code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", nil, "", args...)
			// Then:
			if code != 0 || stderr != "" {
				t.Fatalf("code=%d stderr=%q", code, stderr)
			}
			assertHelpGrouping(t, stdout, tc.required, tc.optional)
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
				name:     "short_h_required",
				args:     []string{"comment", "add", "-h"},
				required: []string{"--ticket", "--author"},
				optional: []string{"--workspace", "--prefix", "--help, -h"},
			},
			{
				name:     "help_subcommand_optional_only",
				args:     []string{"help", "ready"},
				optional: []string{"--label", "--workspace", "--prefix", "--author", "--help, -h"},
			},
			{
				name:     "group_help_subcommand_required",
				args:     []string{"comment", "help", "add"},
				required: []string{"--ticket", "--author"},
				optional: []string{"--workspace", "--prefix", "--help, -h"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				// Given: tc.args
				// When:
				code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", nil, "", tc.args...)
				// Then:
				if code != 0 || stderr != "" {
					t.Fatalf("code=%d stderr=%q", code, stderr)
				}
				assertHelpGrouping(t, stdout, tc.required, tc.optional)
			})
		}
	})
}
