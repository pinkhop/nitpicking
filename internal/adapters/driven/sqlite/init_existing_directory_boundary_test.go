//go:build boundary

package sqlite_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
)

// entryNames lists the names of the entries in dir.
func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("list %s: %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// existingDirectories names the states of .np/ in which workspace init accepts a project, with a
// function that creates each.
func existingDirectories() map[string]func(t *testing.T, workspaceDir string) {
	createEmpty := func(t *testing.T, workspaceDir string) {
		t.Helper()
		if err := os.Mkdir(workspaceDir, 0o750); err != nil {
			t.Fatalf("given: create workspace directory: %v", err)
		}
	}
	return map[string]func(*testing.T, string){
		"no .np":    func(*testing.T, string) {},
		"empty .np": createEmpty,
		"empty .np that cannot be removed": func(t *testing.T, workspaceDir string) {
			t.Helper()
			createEmpty(t, workspaceDir)
			forbidRemoval(t, workspaceDir)
		},
		".np with another version's temporary database": func(t *testing.T, workspaceDir string) {
			t.Helper()
			createEmpty(t, workspaceDir)
			if err := os.WriteFile(filepath.Join(workspaceDir, ".replica-init-1.npdb"), []byte("in use"), 0o600); err != nil {
				t.Fatalf("given: create temporary database: %v", err)
			}
		},
		".np with another file": func(t *testing.T, workspaceDir string) {
			t.Helper()
			createEmpty(t, workspaceDir)
			if err := os.WriteFile(filepath.Join(workspaceDir, "notes.txt"), []byte("keep me"), 0o600); err != nil {
				t.Fatalf("given: create other file: %v", err)
			}
		},
	}
}

// listTree lists the paths of everything in dir.
func listTree(t *testing.T, dir string) []string {
	t.Helper()
	paths := []string{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err == nil && path != dir {
			paths = append(paths, strings.TrimPrefix(filepath.ToSlash(path), filepath.ToSlash(dir)+"/"))
		}
		return err
	})
	if err != nil {
		t.Fatalf("list %s: %v", dir, err)
	}
	return paths
}

// forbidRemoval makes the system refuse to remove or replace dir until the test ends, as it does for
// a mount point. Files can still be created inside dir.
func forbidRemoval(t *testing.T, dir string) {
	t.Helper()
	parent := filepath.Dir(dir)
	// #nosec G302 -- a directory must be searchable
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatalf("given: make parent directory read-only: %v", err)
	}
	t.Cleanup(func() {
		// #nosec G302 -- restores the mode, so that the test's directory can be deleted
		if err := os.Chmod(parent, 0o700); err != nil {
			t.Errorf("restore mode of %s: %v", parent, err)
		}
	})
	probe := filepath.Join(parent, "probe")
	if err := os.Mkdir(probe, 0o700); err == nil {
		_ = os.Remove(probe)
		t.Skip("this system or user can write to a read-only directory")
	}
}

func TestStore_InitWorkspace_ExistingDirectory_AddsOnlyTheDatabase(t *testing.T) {
	// linkTo makes .np a symbolic link to target.
	linkTo := func(t *testing.T, target, workspaceDir string) {
		t.Helper()
		if err := os.Symlink(target, workspaceDir); err != nil {
			t.Skipf("symbolic links are not available: %v", err)
		}
	}
	states := existingDirectories()
	delete(states, "no .np")
	states[".np with a leftover staging directory"] = func(t *testing.T, workspaceDir string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(workspaceDir, ".np-init-KILLED"), 0o750); err != nil {
			t.Fatalf("given: create directories: %v", err)
		}
	}
	states["link to an empty directory"] = func(t *testing.T, workspaceDir string) {
		t.Helper()
		linkTo(t, t.TempDir(), workspaceDir)
	}
	states["link to a directory with another file"] = func(t *testing.T, workspaceDir string) {
		t.Helper()
		target := t.TempDir()
		if err := os.WriteFile(filepath.Join(target, "notes.txt"), []byte("keep me"), 0o600); err != nil {
			t.Fatalf("given: create other file: %v", err)
		}
		linkTo(t, target, workspaceDir)
	}
	states["empty .np with setgid"] = func(t *testing.T, workspaceDir string) {
		t.Helper()
		if err := os.Mkdir(workspaceDir, 0o700); err != nil {
			t.Fatalf("given: create workspace directory: %v", err)
		}
		// #nosec G302 -- the test needs a directory that a group shares
		if err := os.Chmod(workspaceDir, os.ModeSetgid|0o770); err != nil {
			t.Fatalf("given: set workspace directory mode: %v", err)
		}
		if info, err := os.Stat(workspaceDir); err != nil || info.Mode()&os.ModeSetgid == 0 {
			t.Skip("this system or user cannot set the setgid bit")
		}
	}
	for placement, store := range sqlite.StoresByPlacement() {
		for state, create := range states {
			t.Run(placement+", "+state, func(t *testing.T) {
				// Given
				projectDir := t.TempDir()
				workspaceDir := filepath.Join(projectDir, ".np")
				create(t, workspaceDir)
				linkBefore, linkErr := os.Lstat(workspaceDir)
				before, statErr := os.Stat(workspaceDir)
				if linkErr != nil || statErr != nil {
					t.Fatalf("given: examine workspace directory: %v, %v", linkErr, statErr)
				}
				wantEntries := append(entryNames(t, workspaceDir), "replica.npdb")
				slices.Sort(wantEntries)

				// When
				info, initErr := store.InitWorkspace(t.Context(), projectDir, "APP", "rep-1", make([]byte, 32))

				// Then
				if initErr != nil {
					t.Fatalf("InitWorkspace: %v", initErr)
				}
				want := core.WorkspaceInfo{Path: workspaceDir, Prefix: "APP", ReplicaID: "rep-1"}
				if diff := cmp.Diff(want, info); diff != "" {
					t.Errorf("workspace info (-want +got):\n%s", diff)
				}
				linkAfter, linkErr := os.Lstat(workspaceDir)
				after, statErr := os.Stat(workspaceDir)
				if linkErr != nil || statErr != nil {
					t.Fatalf("examine workspace directory: %v, %v", linkErr, statErr)
				}
				if !os.SameFile(linkBefore, linkAfter) || !os.SameFile(before, after) {
					t.Error("expected the original directory, and the link to it, to remain")
				}
				if before.Mode() != after.Mode() {
					t.Errorf("directory mode = %v, want %v", after.Mode(), before.Mode())
				}
				if diff := cmp.Diff([]string{".np"}, entryNames(t, projectDir)); diff != "" {
					t.Errorf("project directory entries (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff(wantEntries, entryNames(t, workspaceDir)); diff != "" {
					t.Errorf("workspace directory entries (-want +got):\n%s", diff)
				}
				if slices.Contains(wantEntries, "notes.txt") {
					content, err := os.ReadFile(filepath.Join(workspaceDir, "notes.txt")) // #nosec G304 -- file in the test's own directory
					if err != nil || string(content) != "keep me" {
						t.Errorf("other file = %q, %v; want %q", content, err, "keep me")
					}
				}
			})
		}
	}
}

func TestStore_InitWorkspace_LogOfAMissingDatabase_IsRefusedAndKept(t *testing.T) {
	for _, suffix := range []string{"-wal", "-journal"} {
		t.Run("replica.npdb"+suffix, func(t *testing.T) {
			// Given: a .np/ whose database was deleted, but not the log with its last changes
			projectDir := t.TempDir()
			workspaceDir := filepath.Join(projectDir, ".np")
			if err := os.Mkdir(workspaceDir, 0o750); err != nil {
				t.Fatalf("given: create workspace directory: %v", err)
			}
			logPath := filepath.Join(workspaceDir, "replica.npdb"+suffix)
			if err := os.WriteFile(logPath, []byte("last changes"), 0o600); err != nil {
				t.Fatalf("given: create log: %v", err)
			}
			if err := os.WriteFile(filepath.Join(workspaceDir, ".replica-init-1.npdb"), []byte("in use"), 0o600); err != nil {
				t.Fatalf("given: create temporary database of another version: %v", err)
			}

			// When
			_, initErr := sqlite.NewStore().InitWorkspace(t.Context(), projectDir, "APP", "rep-1", make([]byte, 32))

			// Then
			coreErr, ok := errors.AsType[*core.Error](initErr)
			if !ok || coreErr.Category != core.CategoryStorageError || coreErr.Reason != "workspace_corrupt" {
				t.Fatalf("expected storage_error workspace_corrupt, got %v", initErr)
			}
			if !strings.Contains(coreErr.Hint, "replica.npdb"+suffix) || !strings.Contains(coreErr.Hint, "move .np/") {
				t.Errorf("hint = %q, want it to say what to do with the log", coreErr.Hint)
			}
			content, err := os.ReadFile(logPath) // #nosec G304 -- file in the test's own directory
			if err != nil || string(content) != "last changes" {
				t.Errorf("log = %q, %v; want %q", content, err, "last changes")
			}
			if diff := cmp.Diff([]string{".replica-init-1.npdb", "replica.npdb" + suffix}, entryNames(t, workspaceDir)); diff != "" {
				t.Errorf("workspace directory entries (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStore_InitWorkspace_PathIsNotADirectory_IsRefusedAndKept(t *testing.T) {
	cases := []struct {
		name   string
		create func(t *testing.T, npPath string)
	}{
		{name: "regular file", create: func(t *testing.T, npPath string) {
			t.Helper()
			if err := os.WriteFile(npPath, []byte("keep me"), 0o600); err != nil {
				t.Fatalf("given: create file: %v", err)
			}
		}},
		{name: "link to a file", create: func(t *testing.T, npPath string) {
			t.Helper()
			target := filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(target, []byte("keep me"), 0o600); err != nil {
				t.Fatalf("given: create file: %v", err)
			}
			if err := os.Symlink(target, npPath); err != nil {
				t.Skipf("symbolic links are not available: %v", err)
			}
		}},
		{name: "link to nothing", create: func(t *testing.T, npPath string) {
			t.Helper()
			if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), npPath); err != nil {
				t.Skipf("symbolic links are not available: %v", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			projectDir := t.TempDir()
			npPath := filepath.Join(projectDir, ".np")
			tc.create(t, npPath)
			before, err := os.Lstat(npPath)
			if err != nil {
				t.Fatalf("given: examine .np: %v", err)
			}
			staged := false
			ctx := newSelfCancelingContext(t, func() bool {
				staged = staged || stagedDatabasePath(projectDir) != ""
				return false
			})

			// When
			_, initErr := sqlite.NewStore().InitWorkspace(ctx, projectDir, "APP", "rep-1", make([]byte, 32))

			// Then
			storageErr, ok := errors.AsType[*core.StorageError](initErr)
			if !ok || storageErr.Kind != core.StorageIOError {
				t.Errorf("expected an I/O storage error, got %v", initErr)
			}
			if staged {
				t.Error("expected the refusal to come before any workspace is built")
			}
			after, err := os.Lstat(npPath)
			if err != nil || !os.SameFile(before, after) {
				t.Errorf("expected .np to be unchanged, got %v, %v", after, err)
			}
			if diff := cmp.Diff([]string{".np"}, entryNames(t, projectDir)); diff != "" {
				t.Errorf("project directory entries (-want +got):\n%s", diff)
			}
		})
	}
}
