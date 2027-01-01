package nit_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/nit"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// interruptedService fails because the command's context is canceled while it works.
type interruptedService struct {
	*stubTicketService
	cancel context.CancelFunc
}

func (s interruptedService) WorkspaceInfo(context.Context, core.SharedOptions) (core.WorkspaceInfo, error) {
	s.cancel()
	return core.WorkspaceInfo{}, core.NewError(core.CategoryStorageError, "io_error", "Storage failed", "canceled")
}

// blockedInput calls onRead when it is read, and never delivers anything.
type blockedInput struct {
	onRead func()
	io.Reader
}

func (r blockedInput) Read(p []byte) (int, error) {
	r.onRead()
	return r.Reader.Read(p)
}

// requireToFinish fails the test if operation takes much longer than it ever should. Without this,
// an operation that does not notice an interruption would hang until the whole test run times out.
func requireToFinish(t *testing.T, operation func()) {
	t.Helper()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		operation()
	}()
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		t.Fatal("still waiting 20 seconds after the interruption")
	}
}

func TestNit_InterruptedCommand_FailsWithoutAMessage(t *testing.T) {
	t.Parallel()

	// Given
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	svc := interruptedService{stubTicketService: &stubTicketService{}, cancel: cancel}
	var stdout, stderr bytes.Buffer
	streams := shared.IOStreams{Stdin: &bytes.Buffer{}, Stdout: &stdout, Stderr: &stderr}

	// When
	code := nit.Run(ctx, svc, cryptoRNG{}, streams, func(string) string { return "" }, "/work", []string{"nit", "workspace", "info"})

	// Then
	if code == 0 {
		t.Error("exit code = 0, want a failure")
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("expected no output, got stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestNit_InterruptedWhileWaitingForStdin_StopsWaiting(t *testing.T) {
	t.Parallel()

	// Given: a caller that keeps stdin open without writing to it
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	source, writer := io.Pipe()
	defer func() { _ = writer.Close() }()
	svc := &stubTicketService{}
	var stdout, stderr bytes.Buffer
	streams := shared.IOStreams{Stdin: blockedInput{onRead: cancel, Reader: source}, Stdout: &stdout, Stderr: &stderr}

	// When
	var code int
	requireToFinish(t, func() {
		code = nit.Run(ctx, svc, cryptoRNG{}, streams, func(string) string { return "" }, "/work",
			[]string{"nit", "ticket", "create", "--author", "agent-1"})
	})

	// Then
	if code == 0 {
		t.Error("exit code = 0, want a failure")
	}
	if svc.calledMethod != "" {
		t.Errorf("expected no service call, got %s", svc.calledMethod)
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("expected no output, got stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestNit_StdinIsATerminal_FailsWithoutReadingIt(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"ticket create": {"nit", "ticket", "create", "--author", "agent-1"},
		"ticket update": {"nit", "ticket", "update", "APP-aaaaaa", "--author", "agent-1"},
		"comment add":   {"nit", "comment", "add", "APP-aaaaaa", "--author", "agent-1"},
		"state close":   {"nit", "state", "close", "APP-aaaaaa", "--author", "agent-1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: a user at a terminal. A read would wait for them, and on Windows, Ctrl-C would
			// end it like the end of input.
			readCalled := false
			input := blockedInput{onRead: func() { readCalled = true }, Reader: strings.NewReader("")}
			var stdout, stderr bytes.Buffer
			streams := shared.IOStreams{Stdin: input, StdinIsTTY: true, Stdout: &stdout, Stderr: &stderr}

			// When
			code := nit.Run(t.Context(), &stubTicketService{}, cryptoRNG{}, streams, func(string) string { return "" }, "/work", args)

			// Then
			if want := core.CategoryValidationError.ExitCode(); code != want {
				t.Errorf("exit code = %d, want %d", code, want)
			}
			if !strings.Contains(stderr.String(), `"stdin_required"`) {
				t.Errorf("stderr = %q, want the reason stdin_required", stderr.String())
			}
			if readCalled {
				t.Error("the command read from the terminal")
			}
		})
	}
}
