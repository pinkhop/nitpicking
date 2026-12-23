//go:build !windows

package nitpicking

import (
	"io"
	"os"

	"golang.org/x/term"
)

// openControllingTerminal opens /dev/tty directly so redirected stdin/stdout
// cannot bypass confirmation, and verifies it is a real terminal device via
// term.IsTerminal.
func openControllingTerminal() (io.Reader, io.Writer, func() error, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0) // #nosec G304 -- fixed Unix controlling terminal device
	if err != nil {
		return nil, nil, nil, noControllingTerminalError("cannot open /dev/tty: " + err.Error())
	}
	if !term.IsTerminal(int(tty.Fd())) { // #nosec G115 -- valid terminal fd
		// Best-effort close when /dev/tty is not a real terminal; returning primary error below.
		_ = tty.Close()
		return nil, nil, nil, noControllingTerminalError("/dev/tty is not a terminal")
	}
	return tty, tty, tty.Close, nil
}
