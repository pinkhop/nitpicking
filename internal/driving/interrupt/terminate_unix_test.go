//go:build !windows

package interrupt

import (
	"syscall"
	"testing"
)

func TestTerminateBy_SignalDoesNotEndTheProcess_ReturnsTheShellsExitCode(t *testing.T) {
	t.Parallel()

	// Given: a signal that ends no process by default. SIGINT and SIGTERM have no effect either in
	// the first process of a container.
	const harmless = syscall.SIGWINCH

	// When
	code := terminateBy(harmless)

	// Then
	if want := 128 + int(harmless); code != want {
		t.Errorf("exit code = %d, want %d", code, want)
	}
}
