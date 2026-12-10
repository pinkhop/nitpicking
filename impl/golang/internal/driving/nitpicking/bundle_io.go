package nitpicking

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/codecs/bundlev1"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func resolveFilePath(cwd, raw string) string {
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	return filepath.Clean(filepath.Join(cwd, raw))
}

func checkOutputDestination(outPath string, overwrite bool, command string) error {
	parent := filepath.Dir(outPath)
	pInfo, err := os.Stat(parent)
	if err != nil {
		return storageErr(fmt.Sprintf("output parent directory %q is not accessible: %v", parent, err), command)
	}
	if !pInfo.IsDir() {
		return storageErr(fmt.Sprintf("output parent %q is not a directory", parent), command)
	}

	info, err := os.Stat(outPath)
	if err == nil {
		if info.IsDir() {
			return storageErr(fmt.Sprintf("output path %q is a directory", outPath), command)
		}
		if !overwrite {
			return alreadyExistsErr(
				fmt.Sprintf("output file %q already exists", outPath),
				"Pass --overwrite to replace the existing file atomically.",
				command,
			)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return storageErr(fmt.Sprintf("failed to inspect output path %q: %v", outPath, err), command)
	}
	return nil
}

func writeFileAtomic(outPath string, data []byte, command string) error {
	dir := filepath.Dir(outPath)
	tmp, err := os.CreateTemp(dir, ".npb-*.tmp")
	if err != nil {
		return storageErr(fmt.Sprintf("failed to create temporary bundle file in %q: %v", dir, err), command)
	}
	tmpPath := tmp.Name()
	cleanedUp := false
	cleanup := func() {
		if !cleanedUp {
			cleanedUp = true
			// Best-effort cleanup of abandoned temp file.
			_ = os.Remove(tmpPath)
		}
	}
	defer cleanup()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return storageErr(fmt.Sprintf("failed to write bundle bytes: %v", err), command)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return storageErr(fmt.Sprintf("failed to sync temporary bundle file: %v", err), command)
	}
	if err := tmp.Close(); err != nil {
		return storageErr(fmt.Sprintf("failed to close temporary bundle file: %v", err), command)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return storageErr(fmt.Sprintf("failed to replace output file %q: %v", outPath, err), command)
	}
	cleanedUp = true
	return nil
}

func readAndDecodeBundle(inPath string, command string) (domain.Bundle, error) {
	info, err := os.Stat(inPath)
	if err != nil {
		if os.IsNotExist(err) {
			return domain.Bundle{}, notFoundErr(fmt.Sprintf("bundle file %q does not exist", inPath), command)
		}
		return domain.Bundle{}, storageErr(fmt.Sprintf("failed to stat bundle file %q: %v", inPath, err), command)
	}
	if info.IsDir() {
		return domain.Bundle{}, storageErr(fmt.Sprintf("bundle input path %q is a directory", inPath), command)
	}

	// #nosec G304 -- inPath is an explicit local file path supplied via CLI --input.
	raw, err := os.ReadFile(inPath)
	if err != nil {
		return domain.Bundle{}, storageErr(fmt.Sprintf("failed to read bundle file %q: %v", inPath, err), command)
	}

	b, err := bundlev1.Decode(raw)
	if err != nil {
		return domain.Bundle{}, toCLIError(err, command)
	}
	return b, nil
}
