package nitpicking_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// interruptedService fails because the command's context is canceled while it works.
type interruptedService struct {
	*stubService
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

func TestNitpicking_InterruptedCommand_FailsWithoutAMessage(t *testing.T) {
	t.Parallel()

	// Given
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	svc := interruptedService{stubService: &stubService{}, cancel: cancel}
	var stdout, stderr bytes.Buffer
	streams := shared.IOStreams{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr}

	// When
	code := nitpicking.RunWithTerminalOpener(ctx, svc, fixedClock{time.Now()}, cryptoRNG{}, streams,
		func(string) string { return "" }, "/work", []string{"nitpicking", "workspace", "info"}, noTTYOpener(t))

	// Then
	if code == 0 {
		t.Error("exit code = 0, want a failure")
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("expected no output, got stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestNitpicking_InterruptedAtConfirmation_StopsWaitingAndClosesTheTerminal(t *testing.T) {
	t.Parallel()

	// Given: a user who presses Ctrl-C at the prompt instead of typing the code
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	input, writer := io.Pipe()
	defer func() { _ = writer.Close() }()
	var terminal bytes.Buffer
	closed := false
	opener := func() (io.Reader, io.Writer, func() error, error) {
		return blockedInput{onRead: cancel, Reader: input}, &terminal, func() error { closed = true; return nil }, nil
	}
	svc := &stubService{}
	var stdout, stderr bytes.Buffer
	streams := shared.IOStreams{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr}

	// When
	var code int
	requireToFinish(t, func() {
		code = nitpicking.RunWithTerminalOpener(ctx, svc, fixedClock{time.Now()}, cryptoRNG{}, streams,
			func(string) string { return "" }, "/work", []string{"nitpicking", "workspace", "reset"}, opener)
	})

	// Then
	if code == 0 {
		t.Error("exit code = 0, want a failure")
	}
	if svc.calledMethod != "" {
		t.Errorf("expected no service call, got %s", svc.calledMethod)
	}
	if !closed {
		t.Error("expected the terminal to be closed")
	}
	if !strings.HasSuffix(terminal.String(), "\n") {
		t.Errorf("expected the shell prompt to start on a new line, got terminal output %q", terminal.String())
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("expected no output, got stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestNitpicking_ConfirmationInputEndsJustBeforeTheSignal_PrintsNoError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Given: a Windows console, where Ctrl-C ends the read before the signal arrives
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		opener := func() (io.Reader, io.Writer, func() error, error) {
			input := blockedInput{onRead: func() { time.AfterFunc(10*time.Millisecond, cancel) }, Reader: strings.NewReader("")}
			return input, io.Discard, func() error { return nil }, nil
		}
		var stdout, stderr bytes.Buffer
		streams := shared.IOStreams{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr}

		// When
		code := nitpicking.RunWithTerminalOpener(ctx, &stubService{}, fixedClock{time.Now()}, cryptoRNG{}, streams,
			func(string) string { return "" }, "/work", []string{"nitpicking", "workspace", "reset"}, opener)

		// Then
		if code == 0 {
			t.Error("exit code = 0, want a failure")
		}
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Errorf("expected no output, got stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
	})
}
