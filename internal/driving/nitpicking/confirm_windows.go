//go:build windows

package nitpicking

import (
	"errors"
	"io"
	"os"

	"golang.org/x/term"
)

// openControllingTerminal opens the Windows console directly via CONIN$ and
// CONOUT$ so redirected stdin/stdout cannot bypass confirmation, and verifies
// both handles refer to a real console via term.IsTerminal (GetConsoleMode).
//
// Known limitation: Git Bash, MSYS2, and Cygwin (mintty) emulate terminals over
// named pipes, so GetConsoleMode returns false there and confirmation is
// rejected. Native Windows Terminal, PowerShell, cmd.exe, and ConPTY terminals
// succeed.
func openControllingTerminal() (io.Reader, io.Writer, func() error, error) {
	inFile, err := os.OpenFile("CONIN$", os.O_RDWR, 0o600) // #nosec G304 -- fixed Windows console device
	if err != nil {
		return nil, nil, nil, noControllingTerminalError("cannot open CONIN$: " + err.Error())
	}
	outFile, err := os.OpenFile("CONOUT$", os.O_RDWR, 0o600) // #nosec G304 -- fixed Windows console device
	if err != nil {
		// Best-effort close on setup failure; returning the primary error below.
		_ = inFile.Close()
		return nil, nil, nil, noControllingTerminalError("cannot open CONOUT$: " + err.Error())
	}
	if !term.IsTerminal(int(inFile.Fd())) || !term.IsTerminal(int(outFile.Fd())) { // #nosec G115 -- valid console handle
		// Best-effort close when handles are not real consoles; returning primary error below.
		_ = inFile.Close()
		_ = outFile.Close()
		return nil, nil, nil, noControllingTerminalError("CONIN$/CONOUT$ is not attached to a real console")
	}
	closeFn := func() error {
		return errors.Join(inFile.Close(), outFile.Close())
	}
	return inFile, outFile, closeFn, nil
}
