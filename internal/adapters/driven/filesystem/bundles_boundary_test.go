//go:build boundary

package filesystem_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
)

func TestBundleFiles_AtomicWriteAndRead(t *testing.T) {
	// Given
	dir := t.TempDir()
	dst := filepath.Join(dir, "test.npb")
	fs := filesystem.BundleFiles{}
	payload := []byte{0xD9, 0xD9, 0xF7, 0x01, 0x02}

	// When
	if err := fs.WriteFileAtomic(dst, payload); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	got, err := fs.ReadFile(dst)
	// Then
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if diff := cmp.Diff(payload, got); diff != "" {
		t.Fatalf("payload mismatch (-want +got):\n%s", diff)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected no leftover temp files, got entries=%v err=%v", entries, err)
	}
}
