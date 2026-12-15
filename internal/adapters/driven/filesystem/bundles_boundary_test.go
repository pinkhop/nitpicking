//go:build boundary

package filesystem_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
	"github.com/pinkhop/nitpicking/internal/core"
)

func TestBundleFiles_AtomicWriteAndRead(t *testing.T) {
	// Given
	dir := t.TempDir()
	dst := filepath.Join(dir, "test.npb")
	fs := filesystem.BundleFiles{}
	payload := []byte{0xD9, 0xD9, 0xF7, 0x01, 0x02}

	// When
	writeErr := fs.WriteFileAtomic(dst, payload)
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
	if err := fs.WriteFileAtomic(dst, []byte("initial-payload-longer")); err != nil {
		t.Fatalf("given initial write: %v", err)
	}
	updated := []byte("short")

	// When
	writeErr := fs.WriteFileAtomic(dst, updated)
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

func TestBundleFiles_ReadFile_MissingFileReturnsNotFound(t *testing.T) {
	// Given
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.npb")
	fs := filesystem.BundleFiles{}

	// When
	_, err := fs.ReadFile(missing)

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound, got %v", err)
	}
}

func TestBundleFiles_ReadFile_DirectoryReturnsStorageIOError(t *testing.T) {
	// Given
	dir := t.TempDir()
	fs := filesystem.BundleFiles{}

	// When
	_, err := fs.ReadFile(dir)

	// Then
	se, ok := errors.AsType[*core.StorageError](err)
	if !ok || se.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError when reading directory, got %v", err)
	}
}

func TestBundleFiles_Stat_DistinguishesFileDirAndMissing(t *testing.T) {
	// Given
	dir := t.TempDir()
	filePath := filepath.Join(dir, "bundle.npb")
	if err := os.WriteFile(filePath, []byte("data"), 0o600); err != nil {
		t.Fatalf("given write file: %v", err)
	}
	subDir := filepath.Join(dir, "sub")
	if err := os.Mkdir(subDir, 0o750); err != nil {
		t.Fatalf("given mkdir: %v", err)
	}
	missingPath := filepath.Join(dir, "missing.npb")
	fs := filesystem.BundleFiles{}

	// When
	fileStat, fileErr := fs.Stat(filePath)
	dirStat, dirErr := fs.Stat(subDir)
	missingStat, missingErr := fs.Stat(missingPath)

	// Then
	if fileErr != nil || dirErr != nil || missingErr != nil {
		t.Fatalf("unexpected Stat errors: file=%v dir=%v missing=%v", fileErr, dirErr, missingErr)
	}
	if fileStat != (core.FileStat{Exists: true, IsDir: false}) {
		t.Fatalf("expected file stat {Exists:true, IsDir:false}, got %+v", fileStat)
	}
	if dirStat != (core.FileStat{Exists: true, IsDir: true}) {
		t.Fatalf("expected dir stat {Exists:true, IsDir:true}, got %+v", dirStat)
	}
	if missingStat != (core.FileStat{Exists: false, IsDir: false}) {
		t.Fatalf("expected missing stat {Exists:false, IsDir:false}, got %+v", missingStat)
	}
}

func TestBundleFiles_WriteFileAtomic_MissingDirectoryReturnsStorageIOError(t *testing.T) {
	// Given
	dir := t.TempDir()
	dst := filepath.Join(dir, "nonexistent-dir", "bundle.npb")
	fs := filesystem.BundleFiles{}

	// When
	err := fs.WriteFileAtomic(dst, []byte("data"))

	// Then
	se, ok := errors.AsType[*core.StorageError](err)
	if !ok || se.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError for missing directory, got %v", err)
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
	err := fs.WriteFileAtomic(filepath.Join(lockedDir, "bundle.npb"), []byte("data"))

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
	writeErr := fs.WriteFileAtomic(targetDir, []byte("data"))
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
