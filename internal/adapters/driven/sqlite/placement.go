package sqlite

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/pinkhop/nitpicking/internal/core"
)

// placement moves the complete file from to the path to, in the same file system, and fails with an
// error that matches os.ErrExist if there is a file at to. An error that matches
// errors.ErrUnsupported means that the file system needs a different placement.
type placement func(from, to string) error

// defaultPlacements lists the placements in order of preference. Only the last one can replace a
// file that another process creates at the same moment.
func defaultPlacements() []placement {
	return []placement{placeByLinking, placeByExclusiveRename, placeByCheckingAndRenaming}
}

func placeByLinking(from, to string) error {
	err := os.Link(from, to)
	if err == nil || errors.Is(err, os.ErrExist) {
		return err
	}
	// File systems without hard links report that in many ways, such as a lack of permission. The
	// other placements fail as well if the cause is something else.
	return fmt.Errorf("%w: %w", errors.ErrUnsupported, err)
}

func placeByExclusiveRename(from, to string) error {
	err := repeatWhileInterrupted(func() error { return renameExclusively(from, to) })
	if err != nil {
		return &os.LinkError{Op: "rename without replacing", Old: from, New: to, Err: err}
	}
	return nil
}

// repeatWhileInterrupted calls operation until it returns something other than EINTR. Some file
// systems, such as network ones, return EINTR if a signal arrives during a call. The functions of
// package os repeat such calls themselves, but those of golang.org/x/sys do not.
func repeatWhileInterrupted(operation func() error) error {
	for {
		if err := operation(); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func placeByCheckingAndRenaming(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrExist}
	}
	return os.Rename(from, to)
}

// renameToFreeName renames the directory from to to with renameExclusively, and fails if anything
// is at to.
func renameToFreeName(from, to string, renameExclusively placement) error {
	err := renameExclusively(from, to)
	if !errors.Is(err, errors.ErrUnsupported) || runtime.GOOS == "windows" {
		return err
	}
	// Elsewhere, os.Rename does not move a directory over a file, and Go refuses to replace a
	// directory. On Windows, os.Rename replaces files, and could replace one with a directory.
	return os.Rename(from, to)
}

// activateStagedWorkspace makes the workspace in stageDir the workspace at npPath. The caller must
// remove whatever is left of stageDir afterward. If npPath already holds a database, it returns an
// already_exists error.
//
// If npPath does not exist, it becomes stageDir. Otherwise, only the database moves into npPath, and
// neither the directory nor any other file in it changes.
func (s *Store) activateStagedWorkspace(stageDir, npPath string, npExists bool) error {
	var failures []error
	if !npExists {
		// This fails if another process has created npPath in the meantime.
		err := renameToFreeName(stageDir, npPath, placeByExclusiveRename)
		if err == nil {
			return nil
		}
		failures = append(failures, err)
	}
	if err := checkForOrphanedLog(npPath); err != nil {
		return err
	}
	for _, place := range s.placements {
		err := place(filepath.Join(stageDir, dbFilename), filepath.Join(npPath, dbFilename))
		if err == nil {
			return nil
		}
		if errors.Is(err, os.ErrExist) {
			return core.NewWorkspaceAlreadyExistsError(npPath)
		}
		failures = append(failures, err)
		if !errors.Is(err, errors.ErrUnsupported) {
			break
		}
	}
	return activationFailedError(npPath, errors.Join(failures...))
}

func activationFailedError(npPath string, cause error) *core.Error {
	err := core.NewError(core.CategoryStorageError, core.StorageIOError.Reason(), "Workspace could not be created",
		fmt.Sprintf("could not put the new database into %s: %v", npPath, cause))
	err.StorageKind = core.StorageIOError
	err.Cause = cause
	err.Hint = "No workspace was created. Make sure that you can create and rename files in .np/ and in the directory that contains it, then run workspace init again."
	return err
}

// checkForOrphanedLog returns an error if npPath holds a SQLite log but no database. SQLite would
// apply such a log to a new database of the same name, which corrupts the database and deletes the
// log. The log can hold the only copy of the last changes to the missing database.
func checkForOrphanedLog(npPath string) error {
	dbPath := filepath.Join(npPath, dbFilename)
	for _, suffix := range []string{"-wal", "-journal"} {
		log, err := os.Stat(dbPath + suffix)
		if err != nil || log.Size() == 0 {
			continue
		}
		// This check comes second because the log of a database that another process has just
		// created appears after that database.
		if _, err := os.Stat(dbPath); err == nil {
			return nil
		}
		corrupt := core.NewError(core.CategoryStorageError, core.StorageWorkspaceCorrupt.Reason(), "Workspace database is missing",
			fmt.Sprintf("%s has no %s, but still has its log %s", npPath, dbFilename, dbFilename+suffix))
		corrupt.StorageKind = core.StorageWorkspaceCorrupt
		corrupt.Hint = fmt.Sprintf("If you still have %s, put it back beside %s. Otherwise, move .np/ out of the project, and run workspace init again. "+
			"Keep the old .np/ if you may need it, because the log can hold the last changes to the old workspace.", dbFilename, dbFilename+suffix)
		return corrupt
	}
	return nil
}
