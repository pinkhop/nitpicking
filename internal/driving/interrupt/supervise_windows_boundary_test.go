//go:build boundary && windows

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
	if behavior == "block" {
		select {}
	}
	<-ctx.Done()
	if err := os.Remove("temporary-file"); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	return 1
}

// startChild starts the supervised process in dir and in its own process group, which is what a
// console event is sent to. It returns when the command is running.
func startChild(t *testing.T, dir, behavior string) *exec.Cmd {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("given: find test binary: %v", err)
	}
	child := exec.CommandContext(t.Context(), executable) // #nosec G204 -- runs this test binary
	child.Dir = dir
	child.Env = append(os.Environ(), childBehaviorVariable+"="+behavior)
	child.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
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

// sendControlBreak sends Ctrl-Break, because Windows cannot send Ctrl-C to a single process group.
func sendControlBreak(t *testing.T, child *exec.Cmd) {
	t.Helper()
	generateEvent := syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
	succeeded, _, err := generateEvent.Call(syscall.CTRL_BREAK_EVENT, uintptr(child.Process.Pid)) // #nosec G115 -- a process ID is not negative
	if succeeded == 0 {
		t.Fatalf("send Ctrl-Break: %v", err)
	}
}

func requireControlCExit(t *testing.T, waitErr error) {
	t.Helper()
	exitErr, ok := errors.AsType[*exec.ExitError](waitErr)
	if !ok || uint32(exitErr.ExitCode()) != statusControlCExit { // #nosec G115 -- a Windows exit code has 32 bits
		t.Fatalf("child ended with %v, want exit code %#x", waitErr, statusControlCExit)
	}
}

func TestSupervise_ControlBreak_CleansUpAndExitsWithTheControlCStatus(t *testing.T) {
	// Given
	dir := t.TempDir()
	temporaryFile := filepath.Join(dir, "temporary-file")
	if err := os.WriteFile(temporaryFile, nil, 0o600); err != nil {
		t.Fatalf("given: create temporary file: %v", err)
	}
	child := startChild(t, dir, "clean up")

	// When
	sendControlBreak(t, child)
	waitErr := child.Wait()

	// Then
	requireControlCExit(t, waitErr)
	if _, err := os.Stat(temporaryFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected the temporary file to be gone, got %v", err)
	}
}

func TestSupervise_ControlBreakWhileBlocked_EndsAfterTheGracePeriod(t *testing.T) {
	// Given
	child := startChild(t, t.TempDir(), "block")

	// When
	started := time.Now()
	sendControlBreak(t, child)
	waitErr := child.Wait()
	elapsed := time.Since(started)

	// Then
	requireControlCExit(t, waitErr)
	if elapsed < 1900*time.Millisecond || elapsed > 10*time.Second {
		t.Errorf("child ended after %v, want about 2s", elapsed)
	}
}
