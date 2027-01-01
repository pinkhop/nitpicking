package ui_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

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

func TestRunCommentAddForm_Submitted_ReturnsTheBody(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		accessible bool
		draft      string
		keys       []string
		want       string
	}{
		{name: "full screen", draft: "looks good", keys: []string{"\t", "\r"}, want: "looks good"},
		{name: "accessible", accessible: true, keys: []string{"looks good\n", "y\n"}, want: "looks good"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given: a user who presses one key, or enters one line, after another
			input, keyboard := io.Pipe()
			t.Cleanup(func() { _ = input.Close() })
			go func() {
				for _, key := range tc.keys {
					// The form can close before it has read every key.
					_, _ = io.WriteString(keyboard, key)
				}
			}()
			streams := shared.IOStreams{Stdin: input, Stderr: io.Discard, StdinIsTTY: true, StderrIsTTY: true}
			body := tc.draft

			// When
			formErr := ui.RunCommentAddForm(t.Context(), streams, ui.DisplayConfig{Accessible: tc.accessible}, "APP-aaaaaa", &body)

			// Then
			if formErr != nil {
				t.Fatalf("RunCommentAddForm: %v", formErr)
			}
			if body != tc.want {
				t.Errorf("body = %q, want %q", body, tc.want)
			}
		})
	}
}

// interruptingInput cancels the command when it is read, as Ctrl-C does at a prompt.
type interruptingInput struct{ cancel context.CancelFunc }

func (r interruptingInput) Read([]byte) (int, error) {
	r.cancel()
	return 0, io.EOF
}

func TestRunTicketCreateForm_AccessibleAndInterrupted_ShowsNoFurtherPrompt(t *testing.T) {
	t.Parallel()

	// Given
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var output strings.Builder
	streams := shared.IOStreams{Stdin: interruptingInput{cancel}, Stderr: &output, StdinIsTTY: true, StderrIsTTY: true}

	// When
	formErr := ui.RunTicketCreateForm(ctx, streams, ui.DisplayConfig{Accessible: true}, &core.TicketCreateRequest{}, nil)

	// Then
	if formErr == nil {
		t.Error("expected the interrupted form to fail")
	}
	if !strings.Contains(output.String(), "Title") {
		t.Errorf("expected the first prompt, got %q", output.String())
	}
	if strings.Contains(output.String(), "Priority") {
		t.Errorf("expected no prompt after the interruption, got %q", output.String())
	}
}

// interruptedInput never delivers anything, and cancels the command when it is read.
type interruptedInput struct {
	cancel context.CancelFunc
	io.Reader
}

func (r interruptedInput) Read(p []byte) (int, error) {
	r.cancel()
	return r.Reader.Read(p)
}

// interruptingOutput cancels the command as soon as the form writes to the terminal.
type interruptingOutput struct{ cancel context.CancelFunc }

func (w interruptingOutput) Write(p []byte) (int, error) {
	w.cancel()
	return len(p), nil
}

func TestRunCommentAddForm_CommandCanceledWhileOpen_ClosesWithoutSubmitting(t *testing.T) {
	t.Parallel()

	// Given: an open form with a draft, and a cancellation that reaches the form only through its
	// context, without a signal
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	input, keyboard := io.Pipe()
	t.Cleanup(func() { _ = keyboard.Close() })
	streams := shared.IOStreams{Stdin: input, Stderr: interruptingOutput{cancel}, StdinIsTTY: true, StderrIsTTY: true}
	body := "draft"

	// When
	var formErr error
	requireToFinish(t, func() {
		formErr = ui.RunCommentAddForm(ctx, streams, ui.DisplayConfig{}, "APP-aaaaaa", &body)
	})

	// Then
	if formErr == nil {
		t.Error("expected the canceled form to fail")
	}
}

func TestRunCommentAddForm_AccessibleAndCanceledAtAPrompt_StopsWaiting(t *testing.T) {
	t.Parallel()

	// Given: a user who presses Ctrl-C instead of answering
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	input, keyboard := io.Pipe()
	t.Cleanup(func() { _ = keyboard.Close() })
	streams := shared.IOStreams{Stdin: interruptedInput{cancel, input}, Stderr: io.Discard, StdinIsTTY: true, StderrIsTTY: true}
	body := ""

	// When
	var formErr error
	requireToFinish(t, func() {
		formErr = ui.RunCommentAddForm(ctx, streams, ui.DisplayConfig{Accessible: true}, "APP-aaaaaa", &body)
	})

	// Then
	if formErr == nil {
		t.Error("expected the canceled form to fail")
	}
}
