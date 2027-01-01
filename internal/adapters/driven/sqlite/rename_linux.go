package sqlite

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// renameExclusively renames from to to, and fails if to exists.
func renameExclusively(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EINVAL) {
		// This is how a file system reports that it does not know the flag.
		return fmt.Errorf("%w: %w", errors.ErrUnsupported, err)
	}
	return err
}
