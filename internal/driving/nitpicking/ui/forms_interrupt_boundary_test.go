//go:build boundary && unix

package ui_test

import (
	"context"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/driving/interrupt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

func TestRunCommentAddForm_TerminatedBeforeSubmission_DoesNotReturnTheDraft(t *testing.T) {
	// Given: a form that shows a draft, and SIGTERM before the user submits it. The signal is
	// repeated because the form starts to listen for it at an unknown moment. This test listens as
	// well, so that no signal can end the test process.
	received := make(chan os.Signal, 1)
	signal.Notify(received, syscall.SIGTERM)
	t.Cleanup(func() { signal.Stop(received) })
	input, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	streams := shared.IOStreams{Stdin: input, Stderr: io.Discard, StdinIsTTY: true, StderrIsTTY: true}
	body := "half-typed"
	formClosed := make(chan struct{})
	var sender sync.WaitGroup
	sender.Go(func() {
		for {
			select {
			case <-formClosed:
				return
			case <-time.After(20 * time.Millisecond):
				if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
					t.Errorf("send SIGTERM: %v", err)
					return
				}
			}
		}
	})

	// When
	var formErr error
	requireToFinish(t, func() {
		formErr = ui.RunCommentAddForm(t.Context(), streams, ui.DisplayConfig{}, "APP-aaaaaa", &body)
	})
	close(formClosed)
	sender.Wait()

	// Then
	if formErr == nil {
		t.Error("expected the unsubmitted form to fail")
	}
}

func TestRunCommentAddForm_KeyboardInterruptWhileOpen_IsLeftToTheForm(t *testing.T) {
	// Given: a supervised command that opens a form, and SIGINT while the form is open
	received := make(chan os.Signal, 1)
	signal.Notify(received, syscall.SIGINT)
	t.Cleanup(func() { signal.Reset(syscall.SIGINT, syscall.SIGTERM) })
	input, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	streams := shared.IOStreams{Stdin: input, Stderr: io.Discard, StdinIsTTY: true, StderrIsTTY: true}
	body := "half-typed"
	var formErr, contextErr error
	command := func(ctx context.Context) int {
		formClosed := make(chan struct{})
		var sender sync.WaitGroup
		sender.Go(func() {
			for {
				select {
				case <-formClosed:
					return
				case <-time.After(20 * time.Millisecond):
					// One signal at a time, so that none is still on its way after the form closes.
					if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
						t.Errorf("send SIGINT: %v", err)
						return
					}
					<-received
				}
			}
		})
		formErr = ui.RunCommentAddForm(ctx, streams, ui.DisplayConfig{}, "APP-aaaaaa", &body)
		contextErr = ctx.Err()
		close(formClosed)
		sender.Wait()
		return 0 // Supervise never ends the process for a command that succeeds.
	}

	// When
	requireToFinish(t, func() { _ = interrupt.Supervise(command) })

	// Then
	if formErr == nil {
		t.Error("expected the form to be aborted")
	}
	if contextErr != nil {
		t.Errorf("expected the form to handle SIGINT itself, but the command was canceled: %v", contextErr)
	}
}
