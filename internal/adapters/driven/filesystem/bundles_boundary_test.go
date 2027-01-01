//go:build boundary

package filesystem_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/storecontract"
	"github.com/pinkhop/nitpicking/internal/core"
)

func TestBundleFiles_Contract(t *testing.T) {
	storecontract.RunBundleFiles(t, func(t *testing.T) storecontract.BundleFilesHarness {
		t.Helper()
		root := t.TempDir()
		return storecontract.BundleFilesHarness{
			Files: filesystem.BundleFiles{},
			Dir:   root,
			MakeDir: func(rel string) string {
				dir := filepath.Join(root, rel)
				if err := os.Mkdir(dir, 0o750); err != nil {
					t.Fatalf("mkdir %q: %v", dir, err)
				}
				return dir
			},
		}
	})
}

func TestBundleFiles_AtomicWriteAndRead(t *testing.T) {
	// Given
	dir := t.TempDir()
	dst := filepath.Join(dir, "test.npb")
	fs := filesystem.BundleFiles{}
	payload := []byte{0xD9, 0xD9, 0xF7, 0x01, 0x02}

	// When
	writeErr := fs.WriteFileAtomic(t.Context(), dst, payload)
	var got []byte
	var readErr error
	if writeErr == nil {
		got, readErr = fs.ReadFile(dst)
	}
	entries, dirErr := os.ReadDir(dir)

	// Then
	if writeErr != nil {
		t.Fatalf("WriteFileAtomic: %v", writeErr)
	}
	if readErr != nil {
		t.Fatalf("ReadFile: %v", readErr)
	}
	if diff := cmp.Diff(payload, got); diff != "" {
		t.Fatalf("payload mismatch (-want +got):\n%s", diff)
	}
	if dirErr != nil || len(entries) != 1 || entries[0].Name() != "test.npb" {
		t.Fatalf("expected only test.npb with no leftover temp files, got entries=%v err=%v", entries, dirErr)
	}
}

func TestBundleFiles_WriteFileAtomic_OverwritesExistingFile(t *testing.T) {
	// Given
	dir := t.TempDir()
	dst := filepath.Join(dir, "bundle.npb")
	fs := filesystem.BundleFiles{}
	if err := fs.WriteFileAtomic(t.Context(), dst, []byte("initial-payload-longer")); err != nil {
		t.Fatalf("given initial write: %v", err)
	}
	updated := []byte("short")

	// When
	writeErr := fs.WriteFileAtomic(t.Context(), dst, updated)
	got, readErr := fs.ReadFile(dst)
	entries, dirErr := os.ReadDir(dir)

	// Then
	if writeErr != nil {
		t.Fatalf("overwrite WriteFileAtomic: %v", writeErr)
	}
	if readErr != nil {
		t.Fatalf("ReadFile after overwrite: %v", readErr)
	}
	if diff := cmp.Diff(updated, got); diff != "" {
		t.Fatalf("overwritten payload mismatch (-want +got):\n%s", diff)
	}
	if dirErr != nil || len(entries) != 1 || entries[0].Name() != "bundle.npb" {
		t.Fatalf("expected only bundle.npb after overwrite, got entries=%v err=%v", entries, dirErr)
	}
}

func TestBundleFiles_WriteFileAtomic_UnwritableDirectoryReturnsStorageIOError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses POSIX directory write permissions")
	}

	// Given
	dir := t.TempDir()
	lockedDir := filepath.Join(dir, "locked")
	if err := os.Mkdir(lockedDir, 0o750); err != nil {
		t.Fatalf("given mkdir locked: %v", err)
	}
	if err := os.Chmod(lockedDir, 0o500); err != nil {
		t.Fatalf("given chmod 0500: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(lockedDir, 0o750)
	})
	fs := filesystem.BundleFiles{}

	// When
	err := fs.WriteFileAtomic(t.Context(), filepath.Join(lockedDir, "bundle.npb"), []byte("data"))

	// Then
	se, ok := errors.AsType[*core.StorageError](err)
	if !ok || se.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError for unwritable directory, got %v", err)
	}
}

func TestBundleFiles_WriteFileAtomic_TargetIsDirectoryCleansUpTempFile(t *testing.T) {
	// Given: destination path is an existing directory, so atomic rename must fail
	dir := t.TempDir()
	targetDir := filepath.Join(dir, "existing-dir")
	if err := os.Mkdir(targetDir, 0o750); err != nil {
		t.Fatalf("given mkdir target: %v", err)
	}
	fs := filesystem.BundleFiles{}

	// When
	writeErr := fs.WriteFileAtomic(t.Context(), targetDir, []byte("data"))
	entries, dirErr := os.ReadDir(dir)

	// Then
	se, ok := errors.AsType[*core.StorageError](writeErr)
	if !ok || se.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError when renaming over directory, got %v", writeErr)
	}
	if dirErr != nil || len(entries) != 1 || entries[0].Name() != "existing-dir" {
		t.Fatalf("expected temp file cleaned up leaving only existing-dir, got entries=%v err=%v", entries, dirErr)
	}
}

// selfCancelingContext cancels itself the first time that the code under test asks for its error
// while condition holds. A test can thereby cancel an operation at a known point without timing.
type selfCancelingContext struct {
	context.Context
	cancel    context.CancelFunc
	condition func() bool
}

func (c selfCancelingContext) Err() error {
	if c.condition() {
		c.cancel()
	}
	return c.Context.Err()
}

func TestBundleFiles_WriteFileAtomic_CanceledAfterWritingTempFile_KeepsTheOldFileOnly(t *testing.T) {
	// Given: an existing bundle, and a context that is canceled once the temporary file is complete
	dir := t.TempDir()
	dst := filepath.Join(dir, "bundle.npb")
	if err := os.WriteFile(dst, []byte("old"), 0o600); err != nil {
		t.Fatalf("given existing bundle: %v", err)
	}
	tempFileIsComplete := func() bool {
		matches, err := filepath.Glob(filepath.Join(dir, ".npb-tmp-*"))
		if err != nil || len(matches) != 1 {
			return false
		}
		info, err := os.Stat(matches[0])
		return err == nil && info.Size() == int64(len("replacement"))
	}
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := selfCancelingContext{Context: parent, cancel: cancel, condition: tempFileIsComplete}

	// When
	writeErr := filesystem.BundleFiles{}.WriteFileAtomic(ctx, dst, []byte("replacement"))

	// Then
	if !errors.Is(writeErr, context.Canceled) {
		t.Errorf("expected the context's error, got %v", writeErr)
	}
	content, err := os.ReadFile(dst) // #nosec G304 -- file in the test's own directory
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	if got, want := string(content), "old"; got != want {
		t.Errorf("bundle content = %q, want %q", got, want)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("list directory: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("expected only the bundle in its directory, got %v", entries)
	}
}
