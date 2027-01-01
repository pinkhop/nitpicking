package storecontract

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
)

// BundleFilesHarness provides one bundle-file adapter for one contract test instance.
type BundleFilesHarness struct {
	Files core.ForAccessingBundleFiles
	// Dir is an existing, empty directory that the test may write to.
	Dir string
	// MakeDir creates the directory rel inside Dir and returns its path.
	MakeDir  func(rel string) string
	Parallel bool
}

// RunBundleFiles executes contract tests for ForAccessingBundleFiles against the
// adapter produced by newHarness. It leaves out paths that platforms resolve
// differently, because the in-memory adapter does not imitate a platform; the tests
// of the filesystem adapter cover them.
func RunBundleFiles(t *testing.T, newHarness func(t *testing.T) BundleFilesHarness) {
	t.Helper()

	run := func(name string, fn func(t *testing.T, h BundleFilesHarness)) {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			if h.Parallel {
				t.Parallel()
			}
			fn(t, h)
		})
	}

	run("ReadFile_Directory_ReturnsStorageIOError", testBundleReadDirectory)
	run("ReadFile_MissingPath_ReturnsNotFound", testBundleReadMissing)
	run("Stat_DistinguishesFileDirectoryAndMissingPath", testBundleStat)
	run("WriteFileAtomic_NewPath_StoresTheContent", testBundleWriteNew)
	run("WriteFileAtomic_ExistingFile_ReplacesTheContent", testBundleWriteExisting)
	run("Content_ChangedByTheCaller_StaysUnchangedInTheFile", testBundleContentIsolatedFromCaller)
	run("WriteFileAtomic_Directory_ReturnsStorageIOErrorAndKeepsTheDirectory", testBundleWriteDirectory)
	run("WriteFileAtomic_MissingParentDirectory_ReturnsStorageIOErrorAndCreatesNothing", testBundleWriteMissingParent)
	run("PathUpFromADirectory_ReachesTheFile", testBundlePathUpFromDirectory)
	run("WriteFileAtomic_Canceled_ReportsItAndKeepsTheOldFile", testBundleWriteCanceled)
	run("WriteFileAtomic_CanceledAndImpossible_ReportsTheCancellation", testBundleWriteCanceledAndImpossible)
}

func testBundleReadDirectory(t *testing.T, h BundleFilesHarness) {
	// Given
	dir := h.MakeDir("bundles")

	// When
	_, err := h.Files.ReadFile(dir)

	// Then
	requireStorageFailureKind(t, err, core.StorageIOError)
}

func testBundleReadMissing(t *testing.T, h BundleFilesHarness) {
	for name, path := range map[string]string{
		"existing parent": filepath.Join(h.Dir, "absent.npb"),
		"missing parent":  filepath.Join(h.Dir, "absent-dir", "absent.npb"),
	} {
		// When
		_, err := h.Files.ReadFile(path)

		// Then
		got, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Errorf("%s: expected a core error, got %v", name, err)
			continue
		}
		if diff := cmp.Diff(core.NewBundleFileNotFoundError(path), got); diff != "" {
			t.Errorf("%s: error mismatch (-want +got):\n%s", name, diff)
		}
	}
}

func testBundleStat(t *testing.T, h BundleFilesHarness) {
	// Given
	file := filepath.Join(h.Dir, "app.npb")
	if err := h.Files.WriteFileAtomic(t.Context(), file, []byte("bundle")); err != nil {
		t.Fatalf("given bundle file: %v", err)
	}
	dir := h.MakeDir("bundles")

	for name, tc := range map[string]struct {
		path string
		want core.FileStat
	}{
		"file":      {path: file, want: core.FileStat{Exists: true}},
		"directory": {path: dir, want: core.FileStat{Exists: true, IsDir: true}},
		"missing":   {path: filepath.Join(h.Dir, "absent.npb"), want: core.FileStat{}},
	} {
		// When
		got, err := h.Files.Stat(tc.path)

		// Then
		if err != nil || got != tc.want {
			t.Errorf("%s: expected %+v, got %+v, err=%v", name, tc.want, got, err)
		}
	}
}

func testBundleWriteNew(t *testing.T, h BundleFilesHarness) {
	// Given
	path := filepath.Join(h.Dir, "app.npb")
	want := []byte{0xD9, 0xD9, 0xF7, 0x01}

	// When
	writeErr := h.Files.WriteFileAtomic(t.Context(), path, want)
	got, readErr := h.Files.ReadFile(path)

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: write=%v read=%v", writeErr, readErr)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("content mismatch (-want +got):\n%s", diff)
	}
}

func testBundleWriteExisting(t *testing.T, h BundleFilesHarness) {
	// Given: the existing content is longer, so a partial overwrite would leave a tail.
	path := filepath.Join(h.Dir, "app.npb")
	if err := h.Files.WriteFileAtomic(t.Context(), path, []byte("a longer first bundle")); err != nil {
		t.Fatalf("given existing bundle: %v", err)
	}
	want := []byte("second")

	// When
	writeErr := h.Files.WriteFileAtomic(t.Context(), path, want)
	got, readErr := h.Files.ReadFile(path)

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: write=%v read=%v", writeErr, readErr)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("content mismatch (-want +got):\n%s", diff)
	}
}

func testBundleContentIsolatedFromCaller(t *testing.T, h BundleFilesHarness) {
	// Given
	path := filepath.Join(h.Dir, "app.npb")
	written := []byte("bundle")

	// When: the caller overwrites what it wrote and what it read
	writeErr := h.Files.WriteFileAtomic(t.Context(), path, written)
	written[0] = 'X'
	first, firstErr := h.Files.ReadFile(path)
	firstContent := string(first)
	clear(first)
	second, secondErr := h.Files.ReadFile(path)

	// Then
	if writeErr != nil || firstErr != nil || secondErr != nil {
		t.Fatalf("unexpected errors: write=%v first=%v second=%v", writeErr, firstErr, secondErr)
	}
	if firstContent != "bundle" || string(second) != "bundle" {
		t.Fatalf("expected %q from both reads, got %q and %q", "bundle", firstContent, second)
	}
}

func testBundleWriteDirectory(t *testing.T, h BundleFilesHarness) {
	// Given
	dir := h.MakeDir("bundles")

	// When
	writeErr := h.Files.WriteFileAtomic(t.Context(), dir, []byte("bundle"))
	gotStat, statErr := h.Files.Stat(dir)

	// Then
	requireStorageFailureKind(t, writeErr, core.StorageIOError)
	if statErr != nil || gotStat != (core.FileStat{Exists: true, IsDir: true}) {
		t.Fatalf("expected the path to stay a directory, got %+v, err=%v", gotStat, statErr)
	}
}

func testBundleWriteMissingParent(t *testing.T, h BundleFilesHarness) {
	// Given
	path := filepath.Join(h.Dir, "absent-dir", "app.npb")

	// When
	writeErr := h.Files.WriteFileAtomic(t.Context(), path, []byte("bundle"))
	gotStat, statErr := h.Files.Stat(path)

	// Then
	requireStorageFailureKind(t, writeErr, core.StorageIOError)
	if statErr != nil || gotStat != (core.FileStat{}) {
		t.Fatalf("expected no file, got %+v, err=%v", gotStat, statErr)
	}
}

func testBundlePathUpFromDirectory(t *testing.T, h BundleFilesHarness) {
	// Given
	dir := h.MakeDir("bundles")
	const sep = string(filepath.Separator)
	path := dir + sep + ".." + sep + "." + sep + sep + "app.npb"

	// When
	writeErr := h.Files.WriteFileAtomic(t.Context(), path, []byte("bundle"))
	throughPath, throughErr := h.Files.ReadFile(path)
	direct, directErr := h.Files.ReadFile(filepath.Join(h.Dir, "app.npb"))
	dirStat, statErr := h.Files.Stat(dir + sep)

	// Then
	if err := errors.Join(writeErr, throughErr, directErr, statErr); err != nil {
		t.Fatalf("unexpected errors: %v", err)
	}
	if string(throughPath) != "bundle" || string(direct) != "bundle" {
		t.Errorf("expected %q from both paths, got %q and %q", "bundle", throughPath, direct)
	}
	if dirStat != (core.FileStat{Exists: true, IsDir: true}) {
		t.Errorf("expected a directory with a trailing separator to be found, got %+v", dirStat)
	}
}
