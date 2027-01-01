//go:build boundary && unix

package sqlite_test

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
)

// The tests in this file change the process umask, which every goroutine
// shares, so they must not call t.Parallel.

func TestStore_InitWorkspace_NewWorkspace_DatabaseIsOwnerOnlyAndDirectoryHonorsUmask(t *testing.T) {
	cases := []struct {
		umask        int
		wantDirMode  os.FileMode
		wantFileMode os.FileMode
	}{
		{umask: 0o022, wantDirMode: 0o750, wantFileMode: 0o600},
		{umask: 0o077, wantDirMode: 0o700, wantFileMode: 0o600},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("umask_%03o", tc.umask), func(t *testing.T) {
			// Given: a project directory with no workspace, and a process umask
			projectDir := t.TempDir()
			store := sqlite.NewStore()
			previousUmask := syscall.Umask(tc.umask)
			t.Cleanup(func() { syscall.Umask(previousUmask) })

			// When
			_, initErr := store.InitWorkspace(t.Context(), projectDir, "APP", "rep-1", make([]byte, 32))

			// Then
			if initErr != nil {
				t.Fatalf("InitWorkspace: %v", initErr)
			}
			dirInfo, err := os.Stat(filepath.Join(projectDir, ".np"))
			if err != nil {
				t.Fatalf("stat workspace directory: %v", err)
			}
			if got := dirInfo.Mode().Perm(); got != tc.wantDirMode {
				t.Errorf("workspace directory mode = %04o, want %04o", got, tc.wantDirMode)
			}
			fileInfo, err := os.Stat(filepath.Join(projectDir, ".np", "replica.npdb"))
			if err != nil {
				t.Fatalf("stat database file: %v", err)
			}
			if got := fileInfo.Mode().Perm(); got != tc.wantFileMode {
				t.Errorf("database file mode = %04o, want %04o", got, tc.wantFileMode)
			}
		})
	}
}

func TestStore_InitWorkspace_ExistingEmptyDirectory_DatabaseIsOwnerOnlyAndDirectoryKeepsItsMode(t *testing.T) {
	// Given: an empty .np/ that the user created with mode 0755, and the
	// default umask
	projectDir := t.TempDir()
	workspaceDir := filepath.Join(projectDir, ".np")
	if err := os.Mkdir(workspaceDir, 0o700); err != nil {
		t.Fatalf("given: create workspace directory: %v", err)
	}
	// #nosec G302 -- the test needs a directory that group and others can read
	if err := os.Chmod(workspaceDir, 0o755); err != nil {
		t.Fatalf("given: set workspace directory mode: %v", err)
	}
	store := sqlite.NewStore()
	previousUmask := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(previousUmask) })

	// When
	_, initErr := store.InitWorkspace(t.Context(), projectDir, "APP", "rep-1", make([]byte, 32))

	// Then
	if initErr != nil {
		t.Fatalf("InitWorkspace: %v", initErr)
	}
	dirInfo, err := os.Stat(workspaceDir)
	if err != nil {
		t.Fatalf("stat workspace directory: %v", err)
	}
	if got, want := dirInfo.Mode().Perm(), os.FileMode(0o755); got != want {
		t.Errorf("workspace directory mode = %04o, want %04o", got, want)
	}
	fileInfo, err := os.Stat(filepath.Join(workspaceDir, "replica.npdb"))
	if err != nil {
		t.Fatalf("stat database file: %v", err)
	}
	if got, want := fileInfo.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Errorf("database file mode = %04o, want %04o", got, want)
	}
}
