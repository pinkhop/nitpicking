package sqlite

import "golang.org/x/sys/windows"

// renameExclusively renames from to to, and fails if to exists.
func renameExclusively(from, to string) error {
	fromPointer, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	toPointer, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(fromPointer, toPointer, 0)
}
