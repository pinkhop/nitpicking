package nitpicking

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestWorkspaceInit_SuccessAndPathNormalization(t *testing.T) {
	t.Parallel()

	t.Run("initializes in CWD and displays path prefix and replica_id", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
			Env: map[string]string{"NP_AUTHOR": "invalid\x00ignored"},
		}, "workspace", "init", "--prefix", "AUTH")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		for _, want := range []string{"/.np", "AUTH", "Replica ID:"} {
			if !strings.Contains(res.Stdout, want) {
				t.Errorf("stdout missing %q in:\n%s", want, res.Stdout)
			}
		}
	})

	t.Run("normalizes trailing .np segment on --workspace", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newBBoltApp(t, nil)
		base := canonicalDirOrClean(t.TempDir())
		proj := filepath.Join(base, "proj")
		if err := os.MkdirAll(proj, 0o750); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: base,
		}, "workspace", "init", "--workspace", "proj/.np", "--prefix", "PROJ")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, filepath.Join(proj, ".np")) || strings.Contains(res.Stdout, ".np/.np") {
			t.Errorf("unexpected workspace path in:\n%s", res.Stdout)
		}
	})

	t.Run("already initialized workspace exits 7 already_exists", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
		}, "workspace", "init", "--prefix", "APP")

		// Then:
		if res.Code != ExitAlreadyExists || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
		if !strings.Contains(res.Stderr, "error[already_exists]:") {
			t.Errorf("expected already_exists on stderr; got %q", res.Stderr)
		}
	})

	t.Run("positional prefix overrides --prefix and NP_PREFIX", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
			Env: map[string]string{"NP_PREFIX": "bad!"},
		}, "workspace", "init", "POS", "--prefix", "CLI")
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "POS") {
			t.Errorf("expected POS in stdout; got:\n%s", res.Stdout)
		}
	})

	t.Run("empty positional prefix fails exit 2 even when --prefix is set", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
			Env: map[string]string{"NP_PREFIX": "ENV"},
		}, "workspace", "init", "", "--prefix", "CLI")
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})

	t.Run("excess positional prefix on workspace init exits 2", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
		}, "workspace", "init", "POS", "EXTRA")
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})

	t.Run("missing prefix exits 2", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}}, "workspace", "init")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})
}

func TestWorkspaceInfo_DisplaysIdentity(t *testing.T) {
	t.Parallel()

	// Given:
	app := newMemApp(t, nil)
	wsPath := initMemWorkspace(t, app, "/", "APP")
	ws := openMemWorkspace(t, app, wsPath)
	info, err := ws.WorkspaceInfo(t.Context())
	if err != nil {
		t.Fatalf("WorkspaceInfo: %v", err)
	}

	// When:
	res := runCLI(t, runOpts{
		App: memAppBridge{app: app},
		CWD: "/",
	}, "workspace", "info")

	// Then:
	if res.Code != ExitSuccess || res.Stderr != "" {
		t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
	}
	for _, want := range []string{wsPath, "APP", info.ReplicaID} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("stdout missing %q in:\n%s", want, res.Stdout)
		}
	}
}

func TestWorkspaceDoctor_HealthyFindingsAndRootFallback(t *testing.T) {
	t.Parallel()

	t.Run("healthy workspace reports HEALTHY and 0 findings", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
		}, "workspace", "doctor")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "[HEALTHY]") || !strings.Contains(res.Stdout, wsPath) {
			t.Errorf("unexpected doctor output:\n%s", res.Stdout)
		}
	})

	t.Run("findings preserve fixable boolean and deterministic ordering", func(t *testing.T) {
		t.Parallel()
		// Given:
		now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		app := newMemApp(t, func() time.Time { return now })
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		parent, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Parent to delete",
			Author: "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket parent: %v", err)
		}
		child, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Orphaned child",
			Parent: &parent.Ticket.ID,
			Author: "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket child: %v", err)
		}
		if _, err := ws.DeleteTicket(t.Context(), parent.Ticket.ID, "alice", domain.DeleteTicketOptions{
			ChildMode: domain.ChildModeDangling,
		}); err != nil {
			t.Fatalf("DeleteTicket: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
		}, "workspace", "doctor", "--reference-time", "2026-12-01T10:00:00.999Z")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		for _, want := range []string{"[UNHEALTHY]", "dangling_parent", child.Ticket.ID, "fixable: true"} {
			if !strings.Contains(res.Stdout, want) {
				t.Errorf("doctor output missing %q in:\n%s", want, res.Stdout)
			}
		}
	})

	t.Run("upward traversal reaching root without match emits workspace_integrity", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/work/empty",
		}, "workspace", "doctor")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		for _, want := range []string{"/work/empty", "workspace_integrity", "fixable: false"} {
			if !strings.Contains(res.Stdout, want) {
				t.Errorf("doctor fallback missing %q in:\n%s", want, res.Stdout)
			}
		}
	})

	t.Run("explicit --workspace with wrong prefix exits 5", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/other",
		}, "workspace", "doctor", "--workspace", "/", "--prefix", "OTHER")

		// Then:
		if res.Code != ExitPrefixMismatch || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
		if !strings.Contains(res.Stderr, "Expected prefix:") || !strings.Contains(res.Stderr, "Actual prefix:") {
			t.Errorf("expected prefix details on stderr:\n%s", res.Stderr)
		}
	})

	t.Run("corrupted .np during upward walk passes directly to Diagnose", func(t *testing.T) {
		t.Parallel()
		// Given:
		fake := &corruptDoctorApp{
			badPath: filepath.Clean("/work/broken/.np"),
		}

		// When:
		res := runCLI(t, runOpts{
			App: fake,
			CWD: "/work/broken/sub",
		}, "workspace", "doctor")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "workspace_integrity") || !strings.Contains(res.Stdout, "/work/broken/.np") {
			t.Errorf("expected corrupted .np diagnosis:\n%s", res.Stdout)
		}
	})
}

type corruptDoctorApp struct {
	badPath string
}

func (f *corruptDoctorApp) Init(context.Context, string, string) error { return nil }
func (f *corruptDoctorApp) DiscoverWorkspace(_ context.Context, _ string, opts domain.DiscoverOptions) (string, error) {
	if opts.OverridePath == f.badPath {
		return "", &domain.Error{Category: domain.ErrCategoryStorage, Message: "corrupted storage header"}
	}
	return "", &domain.Error{Category: domain.ErrCategoryNotFound, Message: "not found"}
}

func (f *corruptDoctorApp) Open(context.Context, string, domain.OpenOptions) (Workspace, error) {
	return nil, nil
}

func (f *corruptDoctorApp) Diagnose(_ context.Context, wsPath string, _ domain.DiagnoseOptions) (domain.DiagnosticReport, error) {
	return domain.DiagnosticReport{
		Findings: []domain.DiagnosticFinding{
			{
				CheckID:      domain.CheckWorkspaceIntegrity,
				Category:     domain.DiagCategoryIntegrity,
				Severity:     domain.DiagSeverityError,
				Message:      "Corrupted workspace at " + wsPath,
				WhyItMatters: "Storage cannot be opened.",
				Remediation:  "Restore from a bundle.",
				Fixable:      false,
			},
		},
	}, nil
}

func (f *corruptDoctorApp) CombineBundles([]domain.Bundle) (domain.CombineBundlesResult, error) {
	return domain.CombineBundlesResult{}, nil
}
func (f *corruptDoctorApp) GenerateSessionAuthor(*string) (string, error) { return "alice", nil }

func TestWorkspaceFix_DryRunAndExecution(t *testing.T) {
	t.Parallel()

	t.Run("dry-run previews dangling_parent repair without mutating", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		parent, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "P", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket parent: %v", err)
		}
		child, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "C", Parent: &parent.Ticket.ID, Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket child: %v", err)
		}
		if _, err := ws.DeleteTicket(t.Context(), parent.Ticket.ID, "alice", domain.DeleteTicketOptions{ChildMode: domain.ChildModeDangling}); err != nil {
			t.Fatalf("DeleteTicket: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/",
		}, "workspace", "fix", "dangling_parent", "--dry-run", "--author", "alice")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, child.Ticket.ID) || !strings.Contains(res.Stdout, parent.Ticket.ID) {
			t.Errorf("expected child and cleared parent IDs in:\n%s", res.Stdout)
		}
		after, err := ws.GetTicket(t.Context(), child.Ticket.ID)
		if err != nil {
			t.Fatalf("GetTicket: %v", err)
		}
		if after.Parent == nil || *after.Parent != parent.Ticket.ID {
			t.Errorf("dry-run mutated parent: %v", after.Parent)
		}
	})

	t.Run("non-allowlisted check exits 2 before discovery", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: "/work/missing",
		}, "workspace", "fix", "blocker_cycle", "--author", "alice")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})
}

func TestWorkspaceReset_ClearsDataAndRotatesReplicaID(t *testing.T) {
	t.Parallel()

	// Given:
	app := newMemApp(t, nil)
	wsPath := initMemWorkspace(t, app, "/", "APP")
	ws := openMemWorkspace(t, app, wsPath)
	beforeInfo, err := ws.WorkspaceInfo(t.Context())
	if err != nil {
		t.Fatalf("WorkspaceInfo: %v", err)
	}
	created, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:  "To be wiped",
		Claim:  true,
		Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket: %v", err)
	}

	// When:
	res := runCLI(t, runOpts{
		App: memAppBridge{app: app},
		CWD: "/",
	}, "workspace", "reset", "--author", "ignored\x00value")

	// Then:
	if res.Code != ExitSuccess || res.Stderr != "" {
		t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
	}
	afterInfo, err := ws.WorkspaceInfo(t.Context())
	if err != nil {
		t.Fatalf("WorkspaceInfo after: %v", err)
	}
	if afterInfo.Prefix != "APP" {
		t.Errorf("prefix changed: %q", afterInfo.Prefix)
	}
	if afterInfo.ReplicaID == beforeInfo.ReplicaID {
		t.Errorf("replica_id did not rotate: %q", afterInfo.ReplicaID)
	}
	if !strings.Contains(res.Stdout, afterInfo.ReplicaID) || !strings.Contains(res.Stdout, "cleared") {
		t.Errorf("unexpected reset output:\n%s", res.Stdout)
	}
	tickets, err := ws.ListTickets(t.Context(), domain.ListTicketsFilter{})
	if err != nil {
		t.Fatalf("ListTickets: %v", err)
	}
	if len(tickets) != 0 {
		t.Errorf("expected 0 tickets after reset; got %d (%s)", len(tickets), created.Ticket.ID)
	}
}
