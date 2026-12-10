package nitpicking

import (
	"context"
	"strings"
	"testing"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

type stubPrompter struct {
	createFn  func(context.Context, PromptCreateInput) (domain.CreateTicketInput, error)
	updateFn  func(context.Context, PromptUpdateInput) (domain.UpdateTicketPatch, error)
	commentFn func(context.Context, string, string) (string, error)
	closeFn   func(context.Context, string, string) (string, error)
}

func (s stubPrompter) PromptCreate(ctx context.Context, in PromptCreateInput) (domain.CreateTicketInput, error) {
	return s.createFn(ctx, in)
}

func (s stubPrompter) PromptUpdate(ctx context.Context, in PromptUpdateInput) (domain.UpdateTicketPatch, error) {
	return s.updateFn(ctx, in)
}

func (s stubPrompter) PromptCommentAdd(ctx context.Context, ticketID, initialBody string) (string, error) {
	return s.commentFn(ctx, ticketID, initialBody)
}

func (s stubPrompter) PromptStateClose(ctx context.Context, ticketID, initialReason string) (string, error) {
	return s.closeFn(ctx, ticketID, initialReason)
}

func TestInteractiveMode_NonTTYGuardAndStubbedFlows(t *testing.T) {
	t.Parallel()

	t.Run("--interactive fails with exit 2 when stdin or stderr is not a TTY", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")

		// When:
		noStdinTTY := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdinIsTTY: false, StderrIsTTY: true},
			"ticket", "create", "--author", "alice", "--interactive")
		noStderrTTY := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdinIsTTY: true, StderrIsTTY: false},
			"comment", "add", "--author", "alice", "--ticket", "APP-a1b2c", "--interactive")

		// Then:
		if noStdinTTY.Code != ExitValidation || noStdinTTY.Stdout != "" {
			t.Errorf("no stdin TTY: code=%d stdout=%q stderr=%q", noStdinTTY.Code, noStdinTTY.Stdout, noStdinTTY.Stderr)
		}
		if noStderrTTY.Code != ExitValidation || noStderrTTY.Stdout != "" {
			t.Errorf("no stderr TTY: code=%d stdout=%q stderr=%q", noStderrTTY.Code, noStderrTTY.Stdout, noStderrTTY.Stderr)
		}
	})

	t.Run("interactive ticket create pre-fills flags and keeps stdout clean for result", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		var captured PromptCreateInput
		prompter := stubPrompter{
			createFn: func(_ context.Context, in PromptCreateInput) (domain.CreateTicketInput, error) {
				captured = in
				return domain.CreateTicketInput{
					Title:        in.Title,
					Description:  "Interactive prose",
					Priority:     domain.PriorityP1,
					InitialState: domain.StateOpen,
				}, nil
			},
		}

		// When:
		res := runCLI(t, runOpts{
			App:         memAppBridge{app: app},
			CWD:         "/",
			StdinIsTTY:  true,
			StderrIsTTY: true,
			Prompter:    prompter,
		}, "ticket", "create", "--author", "alice", "--title", "Pre-filled", "--interactive")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if captured.Title != "Pre-filled" {
			t.Errorf("expected pre-filled title; got %q", captured.Title)
		}
		tickets, err := ws.ListTickets(t.Context(), domain.ListTicketsFilter{})
		if err != nil || len(tickets) != 1 || tickets[0].Description != "Interactive prose" {
			t.Errorf("unexpected persisted tickets: %+v err=%v", tickets, err)
		}
	})

	t.Run("interactive abort exits 2 without mutating workspace", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		tk, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Open", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		prompter := stubPrompter{
			closeFn: func(context.Context, string, string) (string, error) {
				return "", domain.NewValidationError("", "cancelled")
			},
		}

		// When:
		res := runCLI(t, runOpts{
			App:         memAppBridge{app: app},
			CWD:         "/",
			StdinIsTTY:  true,
			StderrIsTTY: true,
			Prompter:    prompter,
		}, "state", "close", "--author", "alice", tk.Ticket.ID, "--interactive")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
		after, err := ws.GetTicket(t.Context(), tk.Ticket.ID)
		if err != nil || after.State != domain.StateOpen {
			t.Errorf("expected ticket to remain open; got %v err=%v", after.State, err)
		}
	})

	t.Run("interactive ticket update and comment add succeed", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		tk, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:       "Original",
			Description: "Drop me",
			Author:      "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		prompter := stubPrompter{
			updateFn: func(_ context.Context, in PromptUpdateInput) (domain.UpdateTicketPatch, error) {
				return domain.UpdateTicketPatch{
					Description: domain.ClearField[string](),
				}, nil
			},
			commentFn: func(_ context.Context, _ string, _ string) (string, error) {
				return "Interactive comment", nil
			},
		}

		// When:
		uRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdinIsTTY: true, StderrIsTTY: true, Prompter: prompter},
			"ticket", "update", "--author", "alice", tk.Ticket.ID, "--interactive")
		cRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdinIsTTY: true, StderrIsTTY: true, Prompter: prompter},
			"comment", "add", "--author", "alice", "--ticket", tk.Ticket.ID, "--interactive")

		// Then:
		if uRes.Code != ExitSuccess || cRes.Code != ExitSuccess {
			t.Fatalf("uCode=%d (%s) cCode=%d (%s)", uRes.Code, uRes.Stderr, cRes.Code, cRes.Stderr)
		}
		after, err := ws.GetTicket(t.Context(), tk.Ticket.ID)
		if err != nil {
			t.Fatalf("GetTicket: %v", err)
		}
		if after.Description != "" || len(after.Comments) != 1 || after.Comments[0].Body != "Interactive comment" {
			t.Errorf("unexpected updated ticket: %+v", after)
		}
		if !strings.Contains(cRes.Stdout, after.Comments[0].ID) {
			t.Errorf("expected comment ID in stdout: %q", cRes.Stdout)
		}
	})
}
