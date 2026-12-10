package nitpicking

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/codecs/bundlev1"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestConformance_01_CLIGrammarFlagsAndExclusions(t *testing.T) {
	t.Parallel()

	t.Run("cli-group-bare-invocation-bundle and cli-leaf-help-workspace-init-short-flag", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		grp := runCLI(t, runOpts{App: memAppBridge{app: app}, Env: map[string]string{"NP_PREFIX": "bad"}}, "bundle")
		leaf := runCLI(t, runOpts{App: memAppBridge{app: app}, Env: map[string]string{"NP_WORKSPACE": "/missing"}}, "workspace", "init", "-h")

		// Then:
		if grp.Code != ExitSuccess || grp.Stderr != "" {
			t.Fatalf("bundle group: code=%d stderr=%q", grp.Code, grp.Stderr)
		}
		for _, sub := range []string{"create", "restore", "merge", "combine"} {
			if !strings.Contains(grp.Stdout, sub) {
				t.Errorf("bundle group help missing %q", sub)
			}
		}
		if leaf.Code != ExitSuccess || leaf.Stderr != "" || !strings.Contains(leaf.Stdout, "--workspace") {
			t.Fatalf("workspace init -h: code=%d out=%q err=%q", leaf.Code, leaf.Stdout, leaf.Stderr)
		}
	})

	t.Run("cli-empty-workspace-cli-flag-rejected-before-discovery and cli-explicit-prefix-conflicts-with-ticket-before-discovery", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		emptyWS := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/missing"},
			"ready", "--workspace", "")
		pfxConflict := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/missing"},
			"ticket", "show", "--prefix", "APP", "OTH-a1b2c")

		// Then:
		if emptyWS.Code != ExitValidation || emptyWS.Stdout != "" {
			t.Errorf("empty --workspace: code=%d stdout=%q stderr=%q", emptyWS.Code, emptyWS.Stdout, emptyWS.Stderr)
		}
		if pfxConflict.Code != ExitPrefixMismatch || pfxConflict.Stdout != "" ||
			!strings.Contains(pfxConflict.Stderr, "APP") || !strings.Contains(pfxConflict.Stderr, "OTH") {
			t.Errorf("prefix conflict: code=%d stdout=%q stderr=%q", pfxConflict.Code, pfxConflict.Stdout, pfxConflict.Stderr)
		}
	})

	t.Run("cli-claim-token-rejected-on-close-completed and cli-claim-token-never-read-from-env", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		tk, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Claimed", Claim: true, Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}

		// When:
		ccRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"state", "close-completed", "--author", "alice", "--reason", "done", "--claim-token", "tok")
		envRes := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
			Env: map[string]string{"NP_CLAIM_TOKEN": tk.ClaimToken, "CLAIM_TOKEN": tk.ClaimToken},
		}, "state", "close", "--author", "alice", tk.Ticket.ID, "--reason", "done")

		// Then:
		if ccRes.Code != ExitValidation || ccRes.Stdout != "" {
			t.Errorf("close-completed --claim-token: code=%d out=%q err=%q", ccRes.Code, ccRes.Stdout, ccRes.Stderr)
		}
		if envRes.Code != ExitClaimConflict || envRes.Stdout != "" {
			t.Errorf("env claim token should be ignored: code=%d out=%q err=%q", envRes.Code, envRes.Stdout, envRes.Stderr)
		}
	})

	t.Run("cli-boolean-flag-conflict-rejected and cli-presence-only-flag-no-form-rejected", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")

		// When:
		boolConflict := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "show", "APP-a1b2c", "--include-comments", "--no-include-comments")
		presenceNo := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"query", "list", "--no-ready")

		// Then:
		if boolConflict.Code != ExitValidation || boolConflict.Stdout != "" {
			t.Errorf("bool conflict: code=%d out=%q err=%q", boolConflict.Code, boolConflict.Stdout, boolConflict.Stderr)
		}
		if presenceNo.Code != ExitValidation || presenceNo.Stdout != "" {
			t.Errorf("--no-ready: code=%d out=%q err=%q", presenceNo.Code, presenceNo.Stdout, presenceNo.Stderr)
		}
	})

	t.Run("cli-repeatable-flag-no-splitting-and-dash-leading-value and cli-excluded-workspace-commands-rejected", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")

		// When:
		commaCreate := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "create", "--author", "-bot", "--title", "-dash-title", "--label", "tags:a,b")
		mergeExcluded := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"workspace", "merge")

		// Then:
		if commaCreate.Code != ExitSuccess || commaCreate.Stderr != "" {
			t.Errorf("dash-leading / comma label: code=%d out=%q err=%q", commaCreate.Code, commaCreate.Stdout, commaCreate.Stderr)
		}
		if mergeExcluded.Code != ExitValidation || mergeExcluded.Stdout != "" {
			t.Errorf("workspace merge: code=%d out=%q err=%q", mergeExcluded.Code, mergeExcluded.Stdout, mergeExcluded.Stderr)
		}
	})
}

func TestConformance_02_IOStreamsErrorsPrecedenceAndSafety(t *testing.T) {
	t.Parallel()

	t.Run("io-invalid-utf8-env-rejected-before-discovery", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/missing",
			Env: map[string]string{"NP_AUTHOR": "bad\xffutf8"},
		}, "ticket", "create", "--title", "Hi")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})

	t.Run("io-unicode-emitted-verbatim-without-normalization", func(t *testing.T) {
		t.Parallel()
		// Given: NFD decomposed "Cafe\u0301"
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		nfdTitle := "Cafe\u0301"
		tk, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: nfdTitle, Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "ticket", "show", tk.Ticket.ID)

		// Then:
		if res.Code != ExitSuccess || !strings.Contains(res.Stdout, nfdTitle) {
			t.Errorf("expected verbatim NFD %q in:\n%s", nfdTitle, res.Stdout)
		}
	})

	t.Run("io-reference-time-leap-second-rejected and pre-1970-rejected", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		leap := runCLI(t, runOpts{App: memAppBridge{app: app}}, "workspace", "doctor", "--reference-time", "2026-12-31T23:59:60Z")
		pre70 := runCLI(t, runOpts{App: memAppBridge{app: app}}, "workspace", "doctor", "--reference-time", "1969-12-31T23:59:59Z")

		// Then:
		if leap.Code != ExitValidation || leap.Stdout != "" {
			t.Errorf("leap second: code=%d out=%q err=%q", leap.Code, leap.Stdout, leap.Stderr)
		}
		if pre70.Code != ExitValidation || pre70.Stdout != "" {
			t.Errorf("pre-1970: code=%d out=%q err=%q", pre70.Code, pre70.Stdout, pre70.Stderr)
		}
	})

	t.Run("ops-post-commit-stdout-write-failure-exits-one", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		var stderr strings.Builder
		rt := Runtime{
			App:    memAppBridge{app: app},
			Stdout: failingWriter{},
			Stderr: &stderr,
			Getenv: func(string) string { return "" },
			Getwd:  func() (string, error) { return "/", nil },
		}

		// When:
		code := Run(t.Context(), rt, []string{"nitpicking", "ticket", "create", "--author", "alice", "--title", "Committed despite broken stdout"})

		// Then:
		if code != ExitStorage {
			t.Fatalf("code=%d; want %d (stderr=%s)", code, ExitStorage, stderr.String())
		}
		tickets, err := ws.ListTickets(t.Context(), domain.ListTicketsFilter{})
		if err != nil || len(tickets) != 1 || tickets[0].Title != "Committed despite broken stdout" {
			t.Errorf("expected mutation to remain committed; got %+v err=%v", tickets, err)
		}
	})
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}

func TestConformance_04_And_07_TreeAndBundleEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("rel-tree-expand-target-siblings-all-and-top-ancestor-sibling-rule", func(t *testing.T) {
		t.Parallel()
		// Given:
		now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		app := newMemApp(t, func() time.Time { return now })
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		top, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Top", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket top: %v", err)
		}
		sib, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Sibling", Parent: &top.Ticket.ID, Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket sib: %v", err)
		}
		sibChild, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "SiblingChild", Parent: &sib.Ticket.ID, Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket sibChild: %v", err)
		}
		focus, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Focus", Parent: &top.Ticket.ID, Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket focus: %v", err)
		}

		// When:
		targetRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: true},
			"rel", "tree", "--ticket", focus.Ticket.ID, "--expand", "target")
		sibRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: true},
			"rel", "tree", "--ticket", focus.Ticket.ID, "--expand", "siblings")

		// Then:
		if targetRes.Code != ExitSuccess || strings.Contains(targetRes.Stdout, sibChild.Ticket.ID) || !strings.Contains(targetRes.Stdout, "(+1 children)") {
			t.Errorf("expand target unexpected:\n%s", targetRes.Stdout)
		}
		if sibRes.Code != ExitSuccess || !strings.Contains(sibRes.Stdout, sibChild.Ticket.ID) {
			t.Errorf("expand siblings missing sibling child %s:\n%s", sibChild.Ticket.ID, sibRes.Stdout)
		}
	})

	t.Run("bundle-restore-prefix-mismatch-nearest-workspace-no-header-jump", func(t *testing.T) {
		t.Parallel()
		// Given: outer OTHER workspace, inner APP workspace, and an OTHER bundle
		srcApp := newMemApp(t, nil)
		srcWS := openMemWorkspace(t, srcApp, initMemWorkspace(t, srcApp, "/", "OTHER"))
		if _, err := srcWS.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Other", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		b, err := srcWS.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle: %v", err)
		}
		encoded, _ := bundlev1.Encode(b)
		dir := canonicalDirOrClean(t.TempDir())
		bundleFile := filepath.Join(dir, "other.npb")
		if err := os.WriteFile(bundleFile, encoded, 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		boltApp := newBBoltApp(t, nil)
		outerDir := filepath.Join(dir, "outer")
		innerDir := filepath.Join(outerDir, "inner")
		if err := os.MkdirAll(innerDir, 0o750); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := boltApp.Init(t.Context(), outerDir, "OTHER"); err != nil {
			t.Fatalf("Init outer: %v", err)
		}
		if err := boltApp.Init(t.Context(), innerDir, "APP"); err != nil {
			t.Fatalf("Init inner: %v", err)
		}

		// When: restore inside innerDir with OTHER bundle -> must NOT jump to outerDir
		res := runCLI(t, runOpts{App: memAppBridge{app: boltApp}, CWD: innerDir},
			"bundle", "restore", bundleFile)

		// Then:
		if res.Code != ExitPrefixMismatch || res.Stdout != "" {
			t.Fatalf("expected prefix_mismatch exit 5; got code=%d out=%q err=%q", res.Code, res.Stdout, res.Stderr)
		}
	})
}
