package interrupt

import (
	"context"
	"os"
	"slices"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// terminationExitCode is what the terminate stub in these tests returns.
const terminationExitCode = 99

// terminationSpy stands in for ending the process by a signal.
type terminationSpy struct {
	signals []os.Signal
}

func (s *terminationSpy) terminate(sig os.Signal) int {
	s.signals = append(s.signals, sig)
	return terminationExitCode
}

func (s *terminationSpy) requireSignals(t *testing.T, want ...os.Signal) {
	t.Helper()
	if len(s.signals) != len(want) {
		t.Fatalf("terminated by %v, want %v", s.signals, want)
	}
	for i := range want {
		if s.signals[i] != want[i] {
			t.Fatalf("terminated by %v, want %v", s.signals, want)
		}
	}
}

func TestSupervise_NoSignal_ReturnsTheCommandsExitCode(t *testing.T) {
	t.Parallel()

	// Given
	spy := &terminationSpy{}

	// When
	code := supervise(func(context.Context) int { return 4 }, make(chan os.Signal, 2), spy.terminate)

	// Then
	if code != 4 {
		t.Errorf("exit code = %d, want 4", code)
	}
	spy.requireSignals(t)
}

func TestSupervise_Signal_CancelsTheCommandAndThenEndsByThatSignal(t *testing.T) {
	t.Parallel()
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()

			// Given: a command that cleans up once it is canceled
			spy := &terminationSpy{}
			received := make(chan os.Signal, 2)
			cleanedUp := false
			command := func(ctx context.Context) int {
				received <- sig
				<-ctx.Done()
				cleanedUp = true
				return 1
			}

			// When
			code := supervise(command, received, spy.terminate)

			// Then
			if !cleanedUp {
				t.Error("the process ended before the command cleaned up")
			}
			if code != terminationExitCode {
				t.Errorf("exit code = %d, want %d", code, terminationExitCode)
			}
			spy.requireSignals(t, sig)
		})
	}
}

func TestSupervise_CommandSucceedsDespiteSignal_KeepsExitCodeZero(t *testing.T) {
	t.Parallel()

	// Given: a command whose work is already committed when the signal arrives
	spy := &terminationSpy{}
	received := make(chan os.Signal, 2)
	command := func(ctx context.Context) int {
		received <- os.Interrupt
		<-ctx.Done()
		return 0
	}

	// When
	code := supervise(command, received, spy.terminate)

	// Then
	if code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	spy.requireSignals(t)
}

func TestSupervise_BlockedCommand_EndsAfterTheGracePeriod(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Given: a command that ignores its cancellation
		spy := &terminationSpy{}
		received := make(chan os.Signal, 2)
		unblock := make(chan struct{})
		defer close(unblock)
		command := func(context.Context) int {
			received <- syscall.SIGTERM
			<-unblock
			return 1
		}

		// When
		started := time.Now()
		code := supervise(command, received, spy.terminate)
		elapsed := time.Since(started)

		// Then
		if elapsed != 2*time.Second {
			t.Errorf("ended after %v, want 2s", elapsed)
		}
		if code != terminationExitCode {
			t.Errorf("exit code = %d, want %d", code, terminationExitCode)
		}
		spy.requireSignals(t, syscall.SIGTERM)
	})
}

func TestSupervise_SecondSignal_EndsABlockedCommandAtOnceByTheFirst(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Given: a command that ignores its cancellation
		spy := &terminationSpy{}
		received := make(chan os.Signal, 2)
		unblock := make(chan struct{})
		defer close(unblock)
		command := func(ctx context.Context) int {
			received <- os.Interrupt
			<-ctx.Done()
			received <- syscall.SIGTERM
			<-unblock
			return 1
		}

		// When
		started := time.Now()
		code := supervise(command, received, spy.terminate)
		elapsed := time.Since(started)

		// Then
		if elapsed != 0 {
			t.Errorf("ended after %v, want at once", elapsed)
		}
		if code != terminationExitCode {
			t.Errorf("exit code = %d, want %d", code, terminationExitCode)
		}
		spy.requireSignals(t, os.Interrupt)
	})
}

func TestHoldKeyboardInterrupts_Interrupt_IsIgnoredUntilReleased(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Given
		spy := &terminationSpy{}
		received := make(chan os.Signal, 2)
		var whileHeld, afterRelease error
		command := func(ctx context.Context) int {
			release := HoldKeyboardInterrupts(ctx)
			received <- os.Interrupt
			time.Sleep(time.Second)
			whileHeld = ctx.Err()
			release()
			received <- os.Interrupt
			time.Sleep(time.Second)
			afterRelease = ctx.Err()
			return 1
		}

		// When
		_ = supervise(command, received, spy.terminate)

		// Then
		if whileHeld != nil {
			t.Errorf("context error while interrupts were held = %v, want nil", whileHeld)
		}
		if afterRelease == nil {
			t.Error("expected an interrupt after the release to cancel the command")
		}
		spy.requireSignals(t, os.Interrupt)
	})
}

func TestHoldKeyboardInterrupts_TerminationSignal_StillCancels(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Given
		spy := &terminationSpy{}
		received := make(chan os.Signal, 2)
		canceled := false
		command := func(ctx context.Context) int {
			defer HoldKeyboardInterrupts(ctx)()
			received <- syscall.SIGTERM
			select {
			case <-ctx.Done():
				canceled = true
			case <-time.After(time.Minute):
			}
			return 1
		}

		// When
		_ = supervise(command, received, spy.terminate)

		// Then
		if !canceled {
			t.Fatal("SIGTERM did not cancel the command")
		}
		spy.requireSignals(t, syscall.SIGTERM)
	})
}

func TestHoldKeyboardInterrupts_UnsupervisedContext_DoesNothing(t *testing.T) {
	t.Parallel()

	// Given
	ctx := t.Context()

	// When
	release := HoldKeyboardInterrupts(ctx)
	release()

	// Then
	if err := ctx.Err(); err != nil {
		t.Errorf("context error = %v, want nil", err)
	}
}

func TestOnForcedEnd_CommandDoesNotFinish_RunsBeforeTheProcessEnds(t *testing.T) {
	t.Parallel()
	for name, signals := range map[string][]os.Signal{
		"second signal": {os.Interrupt, syscall.SIGTERM},
		"grace period":  {syscall.SIGTERM},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				// Given: a command that has registered a cleanup and ignores its cancellation
				var events []string
				received := make(chan os.Signal, 2)
				unblock := make(chan struct{})
				defer close(unblock)
				command := func(ctx context.Context) int {
					OnForcedEnd(ctx, func() { events = append(events, "cleanup") })
					for _, sig := range signals {
						received <- sig
					}
					<-unblock
					return 1
				}
				terminate := func(os.Signal) int {
					events = append(events, "terminate")
					return terminationExitCode
				}

				// When
				_ = supervise(command, received, terminate)

				// Then
				if want := []string{"cleanup", "terminate"}; !slices.Equal(events, want) {
					t.Errorf("events = %v, want %v", events, want)
				}
			})
		})
	}
}

func TestOnForcedEnd_CommandFinishesOrUnregisters_DoesNotRun(t *testing.T) {
	t.Parallel()
	for name, finishes := range map[string]bool{"finishes": true, "unregisters": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				// Given
				spy := &terminationSpy{}
				ran := false
				received := make(chan os.Signal, 2)
				unblock := make(chan struct{})
				defer close(unblock)
				command := func(ctx context.Context) int {
					unregister := OnForcedEnd(ctx, func() { ran = true })
					if !finishes {
						unregister()
					}
					received <- os.Interrupt
					<-ctx.Done()
					if !finishes {
						<-unblock
					}
					return 1
				}

				// When
				_ = supervise(command, received, spy.terminate)

				// Then
				if ran {
					t.Error("expected the cleanup not to run")
				}
				spy.requireSignals(t, os.Interrupt)
			})
		})
	}
}

func TestOnForcedEnd_CleanupBlocks_ProcessStillEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Given: a cleanup that blocks, as a write to a stalled terminal does
		spy := &terminationSpy{}
		received := make(chan os.Signal, 2)
		unblock := make(chan struct{})
		defer close(unblock)
		command := func(ctx context.Context) int {
			OnForcedEnd(ctx, func() { <-unblock })
			received <- os.Interrupt
			received <- os.Interrupt
			<-unblock
			return 1
		}

		// When
		started := time.Now()
		_ = supervise(command, received, spy.terminate)
		elapsed := time.Since(started)

		// Then
		if elapsed > 200*time.Millisecond {
			t.Errorf("ended after %v, want at most 200ms", elapsed)
		}
		spy.requireSignals(t, os.Interrupt)
	})
}
