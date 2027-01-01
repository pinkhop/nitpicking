//go:build !windows

package interrupt

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// terminateBy ends the process by sig, so that its parent sees the same status as if the process
// had not handled the signal. It returns an exit code only if the signal does not end the process.
func terminateBy(sig os.Signal) int {
	number, ok := sig.(syscall.Signal)
	if !ok {
		return 1
	}
	signal.Reset(sig)
	if err := syscall.Kill(syscall.Getpid(), number); err == nil {
		// Another thread can be the one that receives the signal, a moment later.
		time.Sleep(time.Second)
	}
	return 128 + int(number) // The code that shells report for a process ended by a signal.
}
