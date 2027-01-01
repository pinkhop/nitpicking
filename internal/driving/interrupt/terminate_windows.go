//go:build windows

package interrupt

import "os"

// statusControlCExit is the exit code of a process that Windows ends because of a console event:
// Ctrl-C, Ctrl-Break, closing the console, logging off, or shutting down (STATUS_CONTROL_C_EXIT).
const statusControlCExit uint32 = 0xC000013A

// terminateBy returns the exit code that Windows itself uses. Windows has no way to end the current
// process by a signal.
func terminateBy(os.Signal) int {
	code := statusControlCExit // A variable, because the constant overflows a 32-bit int.
	return int(code)
}
