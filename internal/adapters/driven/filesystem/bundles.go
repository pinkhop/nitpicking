package filesystem

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pinkhop/nitpicking/internal/core"
)

// BundleFiles implements core.ForAccessingBundleFiles using atomic temp-file + fsync + rename writes.
type BundleFiles struct{}

// ReadFile reads a bundle file from disk, translating missing files to NotFound.
func (BundleFiles) ReadFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- caller-supplied CLI bundle path
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, core.NewError(core.CategoryNotFound, "file_not_found", "Bundle file not found",
				fmt.Sprintf("bundle file %q does not exist", path))
		}
		return nil, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("read bundle %q", path), Cause: err}
	}
	return data, nil
}

// Stat inspects whether path exists and is a directory.
func (BundleFiles) Stat(path string) (core.FileStat, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.FileStat{Exists: false}, nil
		}
		return core.FileStat{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("stat %q", path), Cause: err}
	}
	return core.FileStat{Exists: true, IsDir: info.IsDir()}, nil
}

// WriteFileAtomic writes data to path atomically via a temporary file in the destination directory.
func (BundleFiles) WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".npb-tmp-*")
	if err != nil {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("create temp file in %q", dir), Cause: err}
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			// Best-effort cleanup of abandoned temp file on write/rename failure.
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("write temp file %q", tmpName), Cause: err}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("sync temp file %q", tmpName), Cause: err}
	}
	if err := tmp.Close(); err != nil {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("close temp file %q", tmpName), Cause: err}
	}
	if err := os.Rename(tmpName, path); err != nil {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("rename temp file to %q", path), Cause: err}
	}
	cleanup = false

	// Best-effort directory fsync for durability.
	if d, dErr := os.Open(dir); dErr == nil { // #nosec G304 -- destination directory
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
