//go:build !darwin && !linux && !windows

package sqlite

import "errors"

// renameExclusively is not available on this system.
func renameExclusively(_, _ string) error {
	return errors.ErrUnsupported
}
