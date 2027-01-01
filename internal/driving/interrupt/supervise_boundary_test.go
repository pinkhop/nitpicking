//go:build boundary && unix

package interrupt

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// childBehaviorVariable names the environment variable that turns this test binary into the
// supervised process that a test signals. Its value selects how the command behaves.
const childBehaviorVariable = "INTERRUPT_TEST_CHILD_BEHAVIOR"

func TestMain(m *testing.M) {
	if behavior := os.Getenv(childBehaviorVariable); behavior != "" {
		os.Exit(Supervise(func(ctx context.Context) int { return runChildCommand(ctx, behavior) }))
	}
	os.Exit(m.Run())
}

func runChildCommand(ctx context.Context, behavior string) int {
	fmt.Println("ready")
	switch behavior {
	case "clean up":
		<-ctx.Done()
		if err := os.Remove("temporary-file"); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	case "succeed":
		<-ctx.Done()
		return 0
	case "block":
		// A read that bypasses the runtime's poller, so nothing in Go can end it.
		var fds [2]int
		if err := syscall.Pipe(fds[:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
		_, _ = syscall.Read(fds[0], make([]byte, 1))
		return 1
	default:
		fmt.Fprintln(os.Stderr, "unknown behavior", behavior)
		return 3
	}
}

// startChild starts the supervised process in dir, and returns when its command is running.
func startChild(t *testing.T, dir, behavior string, wrapper ...string) *exec.Cmd {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("given: find test binary: %v", err)
	}
	arguments := append(wrapper, executable)
	child := exec.CommandContext(t.Context(), arguments[0], arguments[1:]...) // #nosec G204 -- runs this test binary
	child.Dir = dir
	child.Env = append(os.Environ(), childBehaviorVariable+"="+behavior)
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatalf("given: open pipe: %v", err)
	}
	if err := child.Start(); err != nil {
		t.Fatalf("given: start child: %v", err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); line != "ready\n" {
		t.Fatalf("given: child said %q, %v", line, err)
	}
	return child
}

func sendSignal(t *testing.T, child *exec.Cmd, sig os.Signal) {
	t.Helper()
	if err := child.Process.Signal(sig); err != nil {
		t.Fatalf("send %v: %v", sig, err)
	}
}

func requireEndedBySignal(t *testing.T, waitErr error, want syscall.Signal) {
	t.Helper()
	exitErr, ok := errors.AsType[*exec.ExitError](waitErr)
	if !ok {
		t.Fatalf("child ended with %v, want an end by %v", waitErr, want)
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != want {
		t.Fatalf("child ended with %v, want an end by %v", exitErr, want)
	}
}

func TestSupervise_RealSignal_CleansUpAndEndsByThatSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			// Given
			dir := t.TempDir()
			temporaryFile := filepath.Join(dir, "temporary-file")
			if err := os.WriteFile(temporaryFile, nil, 0o600); err != nil {
				t.Fatalf("given: create temporary file: %v", err)
			}
			child := startChild(t, dir, "clean up")

			// When
			sendSignal(t, child, sig)
			waitErr := child.Wait()

			// Then
			requireEndedBySignal(t, waitErr, sig)
			if _, err := os.Stat(temporaryFile); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("expected the temporary file to be gone, got %v", err)
			}
		})
	}
}

func TestSupervise_RealSignalAfterWorkIsDone_ExitsZero(t *testing.T) {
	// Given
	child := startChild(t, t.TempDir(), "succeed")

	// When
	sendSignal(t, child, syscall.SIGTERM)
	waitErr := child.Wait()

	// Then
	if waitErr != nil {
		t.Errorf("child ended with %v, want exit code 0", waitErr)
	}
}

func TestSupervise_BlockedInSystemCall_EndsAfterTheGracePeriod(t *testing.T) {
	// Given
	child := startChild(t, t.TempDir(), "block")

	// When
	started := time.Now()
	sendSignal(t, child, syscall.SIGINT)
	waitErr := child.Wait()
	elapsed := time.Since(started)

	// Then
	requireEndedBySignal(t, waitErr, syscall.SIGINT)
	if elapsed < 1900*time.Millisecond || elapsed > 10*time.Second {
		t.Errorf("child ended after %v, want about 2s", elapsed)
	}
}

func TestSupervise_BlockedInSystemCall_SecondSignalEndsItAtOnce(t *testing.T) {
	// Given
	child := startChild(t, t.TempDir(), "block")

	// When: the signals are different, because the system can merge two that are alike. If both are
	// pending at once, the system and Go deliver SIGINT first, because its number is lower.
	started := time.Now()
	sendSignal(t, child, syscall.SIGINT)
	sendSignal(t, child, syscall.SIGTERM)
	waitErr := child.Wait()
	elapsed := time.Since(started)

	// Then
	requireEndedBySignal(t, waitErr, syscall.SIGINT)
	if elapsed > 1900*time.Millisecond {
		t.Errorf("child ended after %v, want less than the grace period", elapsed)
	}
}

func TestSupervise_StartedWithInterruptIgnored_KeepsIgnoringIt(t *testing.T) {
	// Given: a process started as shells start background jobs, with SIGINT ignored
	child := startChild(t, t.TempDir(), "block", "/bin/sh", "-c", `trap '' INT; exec "$0"`)

	// When: SIGINT arrives, and SIGTERM after longer than the grace period
	sendSignal(t, child, syscall.SIGINT)
	time.Sleep(2500 * time.Millisecond)
	started := time.Now()
	sendSignal(t, child, syscall.SIGTERM)
	waitErr := child.Wait()
	elapsed := time.Since(started)

	// Then: SIGINT had no effect, so SIGTERM began its own grace period and gives the status
	requireEndedBySignal(t, waitErr, syscall.SIGTERM)
	if elapsed < 1900*time.Millisecond {
		t.Errorf("child ended %v after SIGTERM, want a full grace period", elapsed)
	}
}
