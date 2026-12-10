package nitpicking

import (
	"strings"
	"testing"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestTicketCreateUpdateAndDelete(t *testing.T) {
	t.Parallel()

	t.Run("ticket create with multiline prose and atomic claim", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "create", "--author", "alice",
			"--title", "Multi-line feature",
			"--description", "Line 1\nLine 2",
			"--acceptance-criteria", "- [x] Done",
			"--priority", "P1",
			"--label", "area:auth",
			"--claim",
		)

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "APP-") || !strings.Contains(res.Stdout, "Claim token") {
			t.Errorf("expected ticket ID and one-time claim token in:\n%s", res.Stdout)
		}
	})

	t.Run("ticket create rejects duplicate case-insensitive label keys and closed state", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")

		// When:
		dupRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "create", "--author", "alice", "--title", "T", "--label", "Area:a", "--label", "area:b")
		closedRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "create", "--author", "alice", "--title", "T", "--state", "closed")

		// Then:
		if dupRes.Code != ExitValidation || dupRes.Stdout != "" {
			t.Errorf("dup label: code=%d stdout=%q stderr=%q", dupRes.Code, dupRes.Stdout, dupRes.Stderr)
		}
		if closedRes.Code != ExitValidation || closedRes.Stdout != "" {
			t.Errorf("closed state: code=%d stdout=%q stderr=%q", closedRes.Code, closedRes.Stdout, closedRes.Stderr)
		}
	})

	t.Run("ticket update succeeds on claimed ticket without token and supports --clear-parent", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		parent, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket parent: %v", err)
		}
		child, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Child",
			Parent: &parent.Ticket.ID,
			Claim:  true,
			Author: "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket child: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "update", "--author", "bob", child.Ticket.ID, "--priority", "P0", "--clear-parent")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		got, err := ws.GetTicket(t.Context(), child.Ticket.ID)
		if err != nil {
			t.Fatalf("GetTicket: %v", err)
		}
		if got.Priority != domain.PriorityP0 || got.Parent != nil {
			t.Errorf("expected P0 and nil parent; got %s, %v", got.Priority, got.Parent)
		}
	})

	t.Run("ticket delete enforces --children and handles detach and claimed-descendant rollback", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		parent, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket parent: %v", err)
		}
		child, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Claimed child",
			Parent: &parent.Ticket.ID,
			Claim:  true,
			Author: "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket child: %v", err)
		}

		// When:
		missingChildren := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "delete", "--author", "alice", parent.Ticket.ID)
		conflictDelete := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "delete", "--author", "alice", parent.Ticket.ID, "--children", "delete")
		detachDelete := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"ticket", "delete", "--author", "alice", parent.Ticket.ID, "--children", "detach")

		// Then:
		if missingChildren.Code != ExitValidation || !strings.Contains(missingChildren.Stderr, "--children") {
			t.Errorf("missing --children: code=%d stderr=%q", missingChildren.Code, missingChildren.Stderr)
		}
		if conflictDelete.Code != ExitClaimConflict || !strings.Contains(conflictDelete.Stderr, child.Ticket.ID) {
			t.Errorf("delete claimed child: code=%d stderr=%q", conflictDelete.Code, conflictDelete.Stderr)
		}
		if strings.Contains(conflictDelete.Stderr, child.ClaimToken) {
			t.Errorf("claim_token leaked in stderr")
		}
		if detachDelete.Code != ExitSuccess || !strings.Contains(detachDelete.Stdout, child.Ticket.ID) || !strings.Contains(detachDelete.Stdout, "detached") {
			t.Errorf("detach delete: code=%d stdout=%q stderr=%q", detachDelete.Code, detachDelete.Stdout, detachDelete.Stderr)
		}
	})
}

func TestStateTransitionsAndCloseCompleted(t *testing.T) {
	t.Parallel()

	t.Run("state close-completed dry-run and execution", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		parent, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket parent: %v", err)
		}
		child, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Child", Parent: &parent.Ticket.ID, Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket child: %v", err)
		}
		if _, err := ws.TransitionState(t.Context(), child.Ticket.ID, domain.StateClosed, "alice", domain.TransitionOptions{ClosingReason: "done"}); err != nil {
			t.Fatalf("TransitionState: %v", err)
		}

		// When:
		dryRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: true},
			"state", "close-completed", "--author", "alice", "--reason", "All children done", "--dry-run")
		execRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: true},
			"state", "close-completed", "--author", "alice", "--reason", "All children done")

		// Then:
		if dryRes.Code != ExitSuccess || !strings.Contains(dryRes.Stdout, "[DRY RUN]") || !strings.Contains(dryRes.Stdout, parent.Ticket.ID) {
			t.Errorf("dry-run: code=%d out=%q err=%q", dryRes.Code, dryRes.Stdout, dryRes.Stderr)
		}
		if execRes.Code != ExitSuccess || !strings.Contains(execRes.Stdout, parent.Ticket.ID) {
			t.Errorf("exec: code=%d out=%q err=%q", execRes.Code, execRes.Stdout, execRes.Stderr)
		}
	})

	t.Run("state close cascade skip and state undefer label batch rejects --claim-token", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		parent, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Parent",
			Labels: []domain.Label{{Key: "area", Value: "auth"}},
			Author: "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket parent: %v", err)
		}
		claimedChild, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Claimed child",
			Parent: &parent.Ticket.ID,
			Claim:  true,
			Author: "bob",
		})
		if err != nil {
			t.Fatalf("CreateTicket child: %v", err)
		}

		// When:
		closeRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"state", "close", "--author", "alice", parent.Ticket.ID, "--reason", "Closing parent", "--cascade", "--on-claimed", "skip")
		badUndefer := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"state", "undefer", "--author", "alice", "--label", "area:auth", "--claim-token", "tok")

		// Then:
		if closeRes.Code != ExitSuccess || !strings.Contains(closeRes.Stdout, parent.Ticket.ID) || !strings.Contains(closeRes.Stdout, claimedChild.Ticket.ID) {
			t.Errorf("close cascade skip: code=%d out=%q err=%q", closeRes.Code, closeRes.Stdout, closeRes.Stderr)
		}
		if badUndefer.Code != ExitValidation || badUndefer.Stdout != "" {
			t.Errorf("undefer batch with token: code=%d out=%q err=%q", badUndefer.Code, badUndefer.Stdout, badUndefer.Stderr)
		}
	})
}

func TestClaimRelLabelAndCommentMutations(t *testing.T) {
	t.Parallel()

	// Given:
	app := newMemApp(t, nil)
	wsPath := initMemWorkspace(t, app, "/", "APP")
	ws := openMemWorkspace(t, app, wsPath)
	p, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Parent", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket p: %v", err)
	}
	c, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Child", Parent: &p.Ticket.ID, Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket c: %v", err)
	}

	// When:
	nextRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
		"claim", "next", "--author", "worker-1")
	emptyNext := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
		"claim", "next", "--author", "worker-1")
	breakRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
		"claim", "break", c.Ticket.ID)
	lblSet := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
		"label", "set", "area:core", "--author", "alice", "--ticket", p.Ticket.ID)
	lblProp := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
		"label", "propagate", "area", "--author", "alice", "--ticket", p.Ticket.ID)
	relAdd := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
		"rel", "add", "--author", "alice", "--source", c.Ticket.ID, "--type", "related_to", "--target", p.Ticket.ID)
	cmtAdd := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
		"comment", "add", "--author", "alice", "--ticket", p.Ticket.ID, "--body", "Noted.")

	// Then:
	if nextRes.Code != ExitSuccess || !strings.Contains(nextRes.Stdout, c.Ticket.ID) || !strings.Contains(nextRes.Stdout, "Claim token") {
		t.Errorf("claim next: code=%d out=%q err=%q", nextRes.Code, nextRes.Stdout, nextRes.Stderr)
	}
	if emptyNext.Code != ExitNoReadyTicket || emptyNext.Stdout != "" {
		t.Errorf("empty claim next: code=%d out=%q err=%q", emptyNext.Code, emptyNext.Stdout, emptyNext.Stderr)
	}
	if breakRes.Code != ExitSuccess || !strings.Contains(breakRes.Stdout, "worker-1") {
		t.Errorf("claim break: code=%d out=%q err=%q", breakRes.Code, breakRes.Stdout, breakRes.Stderr)
	}
	for _, r := range []cliRunResult{lblSet, lblProp, relAdd, cmtAdd} {
		if r.Code != ExitSuccess || r.Stderr != "" {
			t.Errorf("mutation failed: code=%d err=%q", r.Code, r.Stderr)
		}
	}
}
