//go:build boundary

package filesystem_test

import (
	"errors"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
	"github.com/pinkhop/nitpicking/internal/core"
)

// bundlePathOutcome is what the adapter does with one path to a bundle.
type bundlePathOutcome struct {
	lookup   bundleLookup
	writesTo string // The file that a write stores; empty when the write fails.
}

// bundleLookup is what ReadFile and Stat report about a path.
type bundleLookup int

const (
	lookupFails   bundleLookup = iota // Both return a storage I/O error.
	lookupMissing                     // ReadFile reports a missing file, and Stat a missing path.
	lookupFinds                       // Both find app.npb.
)

// TestBundleFiles_UnusualPath_ResolvesAsTheHostPlatformDoes covers paths that
// filepath.Clean would change, and paths that use a file as a directory. Platforms
// differ on them:
//
//   - POSIX systems follow a path one component at a time, so every component
//     before the last must be an existing directory.
//   - Windows removes "." and ".." from the text of a path before it opens
//     anything, so what those components follow does not matter. It keeps a
//     trailing separator, which is an error after a file. It reports a file that
//     is used as a directory as a missing path.
//
// On every platform, WriteFileAtomic also needs filepath.Dir(path) to be a
// directory, because it creates its temporary file there. That is why Windows can
// read "app.npb\." but not write to it.
func TestBundleFiles_UnusualPath_ResolvesAsTheHostPlatformDoes(t *testing.T) {
	// The paths are joined by hand because filepath.Join cleans its result.
	const sep = string(filepath.Separator)
	fails := bundlePathOutcome{lookup: lookupFails}
	missing := bundlePathOutcome{lookup: lookupMissing}

	for name, tc := range map[string]struct {
		path    string // Relative to a directory that holds only app.npb.
		posix   bundlePathOutcome
		windows bundlePathOutcome
	}{
		"below a file":                   {path: "app.npb" + sep + "x.npb", posix: fails, windows: missing},
		"two levels below a file":        {path: "app.npb" + sep + "x" + sep + "y.npb", posix: fails, windows: missing},
		"file with a trailing separator": {path: "app.npb" + sep, posix: fails, windows: fails},
		"file followed by a dot": {
			path: "app.npb" + sep + ".", posix: fails,
			windows: bundlePathOutcome{lookup: lookupFinds},
		},
		"up from a file to a new file": {
			path: "app.npb" + sep + ".." + sep + "new.npb", posix: fails,
			windows: bundlePathOutcome{lookup: lookupMissing, writesTo: "new.npb"},
		},
		"up from a file to itself": {
			path: "app.npb" + sep + ".." + sep + "app.npb", posix: fails,
			windows: bundlePathOutcome{lookup: lookupFinds, writesTo: "app.npb"},
		},
		"missing path with a trailing separator": {path: "absent" + sep, posix: missing, windows: missing},
		"up from a missing directory": {
			path: "absent" + sep + ".." + sep + "app.npb", posix: missing,
			windows: bundlePathOutcome{lookup: lookupFinds, writesTo: "app.npb"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Given
			want := tc.posix
			if runtime.GOOS == "windows" {
				want = tc.windows
			}
			fs := filesystem.BundleFiles{}
			dir := t.TempDir()
			if err := fs.WriteFileAtomic(t.Context(), filepath.Join(dir, "app.npb"), []byte("before")); err != nil {
				t.Fatalf("given bundle file: %v", err)
			}
			path := dir + sep + tc.path

			// When
			content, readErr := fs.ReadFile(path)
			stat, statErr := fs.Stat(path)
			writeErr := fs.WriteFileAtomic(t.Context(), path, []byte("after"))
			stored := map[string]string{}
			for _, file := range []string{"app.npb", "new.npb", "absent"} {
				if data, err := fs.ReadFile(filepath.Join(dir, file)); err == nil {
					stored[file] = string(data)
				}
			}

			// Then
			switch want.lookup {
			case lookupFails:
				requireStorageIOError(t, readErr)
				requireStorageIOError(t, statErr)
			case lookupMissing:
				got, ok := errors.AsType[*core.Error](readErr)
				if !ok {
					t.Fatalf("expected a core error from ReadFile, got %v", readErr)
				}
				if diff := cmp.Diff(core.NewBundleFileNotFoundError(path), got); diff != "" {
					t.Errorf("ReadFile error mismatch (-want +got):\n%s", diff)
				}
				if statErr != nil || stat != (core.FileStat{}) {
					t.Errorf("expected Stat to report a missing path, got %+v, err=%v", stat, statErr)
				}
			case lookupFinds:
				if readErr != nil || string(content) != "before" {
					t.Errorf("expected ReadFile to return %q, got %q, err=%v", "before", content, readErr)
				}
				if statErr != nil || stat != (core.FileStat{Exists: true}) {
					t.Errorf("expected Stat to report a file, got %+v, err=%v", stat, statErr)
				}
			}
			wantStored := map[string]string{"app.npb": "before"}
			if want.writesTo == "" {
				requireStorageIOError(t, writeErr)
			} else {
				if writeErr != nil {
					t.Errorf("WriteFileAtomic: %v", writeErr)
				}
				wantStored[want.writesTo] = "after"
			}
			if diff := cmp.Diff(wantStored, stored); diff != "" {
				t.Errorf("stored files mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestBundleFiles_EmptyPath_IsMissingAndCannotBeWritten checks that an empty path
// does not mean the current directory, although filepath.Clean turns it into ".".
func TestBundleFiles_EmptyPath_IsMissingAndCannotBeWritten(t *testing.T) {
	// Given
	fs := filesystem.BundleFiles{}

	// When
	_, readErr := fs.ReadFile("")
	stat, statErr := fs.Stat("")
	writeErr := fs.WriteFileAtomic(t.Context(), "", []byte("bundle"))

	// Then
	got, ok := errors.AsType[*core.Error](readErr)
	if !ok {
		t.Fatalf("expected a core error from ReadFile, got %v", readErr)
	}
	if diff := cmp.Diff(core.NewBundleFileNotFoundError(""), got); diff != "" {
		t.Errorf("ReadFile error mismatch (-want +got):\n%s", diff)
	}
	if statErr != nil || stat != (core.FileStat{}) {
		t.Errorf("expected Stat to report a missing path, got %+v, err=%v", stat, statErr)
	}
	requireStorageIOError(t, writeErr)
}

func requireStorageIOError(t *testing.T, err error) {
	t.Helper()
	if se, ok := errors.AsType[*core.StorageError](err); !ok || se.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError, got %v", err)
	}
}
