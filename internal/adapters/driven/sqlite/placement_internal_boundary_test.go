//go:build boundary

package sqlite

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
)

// StoresByPlacement returns a store for each placement, which behaves as on a file system that
// supports that placement but none of the preferred ones.
func StoresByPlacement() map[string]*Store {
	stores := make(map[string]*Store)
	for i, name := range []string{"hard link", "exclusive rename", "check and rename"} {
		store := NewStore()
		store.placements = append(slices.Repeat([]placement{unsupportedPlacement}, i), store.placements[i:]...)
		stores[name] = store
	}
	return stores
}

func unsupportedPlacement(_, _ string) error { return errors.ErrUnsupported }

func TestDefaultPlacements_FreeName_MoveTheFileAndOccupiedName_KeepBoth(t *testing.T) {
	for i, place := range defaultPlacements() {
		// Given
		dir := t.TempDir()
		from, free, occupied := filepath.Join(dir, "from"), filepath.Join(dir, "free"), filepath.Join(dir, "occupied")
		for path, content := range map[string]string{from: "new", occupied: "old"} {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("given %s: %v", path, err)
			}
		}

		// When
		occupiedErr := place(from, occupied)
		freeErr := place(from, free)

		// Then
		if !errors.Is(occupiedErr, os.ErrExist) {
			t.Errorf("placement %d onto an existing file: %v, want %v", i, occupiedErr, os.ErrExist)
		}
		if freeErr != nil {
			t.Errorf("placement %d: %v", i, freeErr)
		}
		for path, want := range map[string]string{occupied: "old", free: "new"} {
			got, err := os.ReadFile(path) // #nosec G304 -- file in the test's own directory
			if err != nil || string(got) != want {
				t.Errorf("placement %d: %s = %q, %v; want %q", i, filepath.Base(path), got, err, want)
			}
		}
	}
}

func TestPlaceByLinking_LinkFails_LeavesItToTheNextPlacement(t *testing.T) {
	// Given: a link that fails for a reason other than an occupied name
	dir := t.TempDir()

	// When
	err := placeByLinking(filepath.Join(dir, "missing"), filepath.Join(dir, "to"))

	// Then
	if !errors.Is(err, errors.ErrUnsupported) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("error = %v, want one that matches %v and keeps its cause", err, errors.ErrUnsupported)
	}
}

func TestStore_ActivateStagedWorkspace_PlacementFails_TriesTheNextOnlyIfUnsupported(t *testing.T) {
	errRefused := errors.New("refused")
	cases := []struct {
		name      string
		firstErr  error
		wantTried int
		wantErr   error
	}{
		{name: "unsupported", firstErr: errors.ErrUnsupported, wantTried: 2},
		{name: "another failure", firstErr: errRefused, wantTried: 1, wantErr: errRefused},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			tried := 0
			store := &Store{placements: []placement{
				func(_, _ string) error { tried++; return tc.firstErr },
				func(_, _ string) error { tried++; return nil },
			}}

			// When
			err := store.activateStagedWorkspace(t.TempDir(), t.TempDir(), true)

			// Then
			if tried != tc.wantTried {
				t.Errorf("placements tried = %d, want %d", tried, tc.wantTried)
			}
			if tc.wantErr == nil {
				if err != nil {
					t.Errorf("activate: %v", err)
				}
				return
			}
			coreErr, ok := errors.AsType[*core.Error](err)
			if !ok || coreErr.StorageKind != core.StorageIOError || coreErr.Hint == "" || !errors.Is(err, tc.wantErr) {
				t.Errorf("error = %+v, want an I/O error with a hint that wraps %v", err, tc.wantErr)
			}
		})
	}
}

func TestRenameToFreeName_MovesOnlyToAFreeName(t *testing.T) {
	for name, renameExclusively := range map[string]placement{
		"exclusive rename":    placeByExclusiveRename,
		"no exclusive rename": unsupportedPlacement,
	} {
		t.Run(name, func(t *testing.T) {
			// Given: a directory to move, a file, and a directory with a file in it
			dir := t.TempDir()
			from, free := filepath.Join(dir, "from"), filepath.Join(dir, "free")
			file, directory := filepath.Join(dir, "file"), filepath.Join(dir, "directory")
			for _, path := range []string{from, directory} {
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatalf("given: %v", err)
				}
			}
			for _, path := range []string{file, filepath.Join(directory, "notes")} {
				if err := os.WriteFile(path, []byte("keep me"), 0o600); err != nil {
					t.Fatalf("given: %v", err)
				}
			}

			// When
			ontoFileErr := renameToFreeName(from, file, renameExclusively)
			ontoDirectoryErr := renameToFreeName(from, directory, renameExclusively)
			freeErr := renameToFreeName(from, free, renameExclusively)

			// Then
			if ontoFileErr == nil || ontoDirectoryErr == nil {
				t.Errorf("renames onto a file and a directory: %v, %v; want errors", ontoFileErr, ontoDirectoryErr)
			}
			for _, path := range []string{file, filepath.Join(directory, "notes")} {
				if content, err := os.ReadFile(path); err != nil || string(content) != "keep me" { // #nosec G304 -- file in the test's own directory
					t.Errorf("%s = %q, %v; want %q", filepath.Base(path), content, err, "keep me")
				}
			}
			// Windows has an exclusive rename on every file system, so it has no fallback.
			wantMoved := name == "exclusive rename" || runtime.GOOS != "windows"
			if moved := freeErr == nil; moved != wantMoved {
				t.Errorf("rename to a free name: %v, want success = %v", freeErr, wantMoved)
			}
		})
	}
}

func TestRepeatWhileInterrupted_ReturnsTheFirstOtherResult(t *testing.T) {
	for name, want := range map[string]error{"success": nil, "failure": os.ErrExist} {
		t.Run(name, func(t *testing.T) {
			// Given: an operation that signals interrupt twice
			results := []error{syscall.EINTR, syscall.EINTR, want}
			calls := 0

			// When
			err := repeatWhileInterrupted(func() error {
				result := results[calls]
				calls++
				return result
			})

			// Then
			if !errors.Is(err, want) {
				t.Errorf("error = %v, want %v", err, want)
			}
			if calls != len(results) {
				t.Errorf("calls = %d, want %d", calls, len(results))
			}
		})
	}
}
