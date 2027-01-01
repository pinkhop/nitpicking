package sqlite

import "golang.org/x/sys/unix"

// renameExclusively renames from to to, and fails if to exists.
func renameExclusively(from, to string) error {
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}
