package memory_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/storecontract"
	"github.com/pinkhop/nitpicking/internal/core"
)

func TestStore_Contract(t *testing.T) {
	t.Parallel()

	storecontract.Run(t, func(t *testing.T) storecontract.Harness {
		t.Helper()
		store := memory.NewStore()
		root := "/contract-root"
		store.SeedDir(root)
		return storecontract.Harness{
			Store:   store,
			RootDir: root,
			MakeDir: func(rel string) string {
				cur := root
				for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
					if part == "" || part == "." {
						continue
					}
					cur = filepath.Join(cur, part)
					store.SeedDir(cur)
				}
				return cur
			},
			Parallel: true,
		}
	})
}

func TestStore_BundleFiles(t *testing.T) {
	t.Parallel()

	t.Run("WriteOverwriteReadAndStat", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/bundles")
		dst := "/bundles/app.npb"

		// When
		writeErr1 := store.WriteFileAtomic(dst, []byte("first"))
		writeErr2 := store.WriteFileAtomic(dst, []byte("second"))
		got, readErr := store.ReadFile(dst)
		fileStat, fileStatErr := store.Stat(dst)
		dirStat, dirStatErr := store.Stat("/bundles")
		missingStat, missingStatErr := store.Stat("/bundles/missing.npb")

		// Then
		if writeErr1 != nil || writeErr2 != nil || readErr != nil {
			t.Fatalf("unexpected errors: w1=%v w2=%v r=%v", writeErr1, writeErr2, readErr)
		}
		if diff := cmp.Diff([]byte("second"), got); diff != "" {
			t.Fatalf("bundle payload mismatch (-want +got):\n%s", diff)
		}
		if fileStatErr != nil || dirStatErr != nil || missingStatErr != nil {
			t.Fatalf("unexpected Stat errors: file=%v dir=%v missing=%v", fileStatErr, dirStatErr, missingStatErr)
		}
		if fileStat != (core.FileStat{Exists: true, IsDir: false}) {
			t.Fatalf("expected file stat, got %+v", fileStat)
		}
		if dirStat != (core.FileStat{Exists: true, IsDir: true}) {
			t.Fatalf("expected dir stat, got %+v", dirStat)
		}
		if missingStat != (core.FileStat{Exists: false, IsDir: false}) {
			t.Fatalf("expected missing stat, got %+v", missingStat)
		}
	})

	t.Run("ReadMissingFile_ReturnsNotFound", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()

		// When
		_, err := store.ReadFile("/missing.npb")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryNotFound {
			t.Fatalf("expected CategoryNotFound, got %v", err)
		}
	})

	t.Run("WriteMissingParentDir_ReturnsStorageIOError", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()

		// When
		err := store.WriteFileAtomic("/no-such-dir/app.npb", []byte("x"))

		// Then
		se, ok := errors.AsType[*core.StorageError](err)
		if !ok || se.Kind != core.StorageIOError {
			t.Fatalf("expected StorageIOError, got %v", err)
		}
	})

	t.Run("AccessInsideAWorkspaceRead_DoesNotBlock", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/project")
		info, err := store.InitWorkspace(t.Context(), "/project", "APP", "replica", []byte("salt"))
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}

		// When
		var got []byte
		err = store.Read(t.Context(), info.Path, func(core.WorkspaceReader) error {
			if err := store.WriteFileAtomic("/project/app.npb", []byte("bundle")); err != nil {
				return err
			}
			var readErr error
			got, readErr = store.ReadFile("/project/app.npb")
			return readErr
		})
		// Then
		if err != nil {
			t.Fatalf("expected file access inside a read to succeed, got %v", err)
		}
		if diff := cmp.Diff([]byte("bundle"), got); diff != "" {
			t.Fatalf("content mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestStore_FaultInjectionHooks(t *testing.T) {
	t.Parallel()

	t.Run("MarkCorrupt_BlocksDiscoveryReadWriteResetRebuildAndReportsInDoctor", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/repo")
		info, err := store.InitWorkspace(t.Context(), "/repo", "APP", "rep-1", make([]byte, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		injected := &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "injected corruption"}
		store.MarkCorrupt(info.Path, injected)

		// When
		_, discExplicitErr := store.DiscoverWorkspace(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: "/repo", CWD: "/repo"})
		_, discWalkErr := store.DiscoverWorkspace(t.Context(), core.DiscoveryOptions{CWD: "/repo"})
		docExpPath, docExpUnreadable, docExpErr := store.DiscoverForDoctor(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: "/repo", CWD: "/repo"})
		docWalkPath, docWalkUnreadable, docWalkErr := store.DiscoverForDoctor(t.Context(), core.DiscoveryOptions{CWD: "/repo"})
		readErr := store.Read(t.Context(), info.Path, func(core.WorkspaceReader) error { return nil })
		writeErr := store.Write(t.Context(), info.Path, func(core.WorkspaceWriter) error { return nil })
		_, resetErr := store.ResetWorkspace(t.Context(), info.Path, "rep-2", make([]byte, 32))
		rebuildErr := store.RebuildSearchIndex(t.Context(), info.Path)
		report, inspectErr := store.InspectIntegrity(t.Context(), info.Path)

		// Then
		for name, gotErr := range map[string]error{
			"DiscoverExplicit":   discExplicitErr,
			"DiscoverWalk":       discWalkErr,
			"Read":               readErr,
			"Write":              writeErr,
			"ResetWorkspace":     resetErr,
			"RebuildSearchIndex": rebuildErr,
		} {
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageWorkspaceCorrupt {
				t.Fatalf("%s: expected StorageWorkspaceCorrupt, got %v", name, gotErr)
			}
		}
		if docExpErr != nil || docExpPath != info.Path || docExpUnreadable != injected {
			t.Fatalf("unexpected DiscoverForDoctor explicit: path=%q unreadable=%v err=%v", docExpPath, docExpUnreadable, docExpErr)
		}
		if docWalkErr != nil || docWalkPath != info.Path || docWalkUnreadable != injected {
			t.Fatalf("unexpected DiscoverForDoctor walk: path=%q unreadable=%v err=%v", docWalkPath, docWalkUnreadable, docWalkErr)
		}
		if inspectErr != nil || report.OpenError != injected {
			t.Fatalf("unexpected InspectIntegrity: report=%+v err=%v", report, inspectErr)
		}
	})

	t.Run("SetFTSDrifted_ReportedByInspectIntegrityAndClearedByRebuild", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/repo")
		info, err := store.InitWorkspace(t.Context(), "/repo", "APP", "rep-1", make([]byte, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		store.SetFTSDrifted(info.Path, true)

		// When
		before, beforeErr := store.InspectIntegrity(t.Context(), info.Path)
		rebuildErr := store.RebuildSearchIndex(t.Context(), info.Path)
		after, afterErr := store.InspectIntegrity(t.Context(), info.Path)

		// Then
		if beforeErr != nil || !before.FTSDrifted {
			t.Fatalf("expected FTSDrifted=true before rebuild, got report=%+v err=%v", before, beforeErr)
		}
		if rebuildErr != nil {
			t.Fatalf("RebuildSearchIndex failed: %v", rebuildErr)
		}
		if afterErr != nil || after.FTSDrifted {
			t.Fatalf("expected FTSDrifted=false after rebuild, got report=%+v err=%v", after, afterErr)
		}
	})

	t.Run("ForceBusy_ReturnsStorageLockTimeout", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/repo")
		info, err := store.InitWorkspace(t.Context(), "/repo", "APP", "rep-1", make([]byte, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		store.ForceBusy = true

		// When
		_, discErr := store.DiscoverWorkspace(t.Context(), core.DiscoveryOptions{CWD: "/repo"})
		_, docUnreadable, docErr := store.DiscoverForDoctor(t.Context(), core.DiscoveryOptions{CWD: "/repo"})
		readErr := store.Read(t.Context(), info.Path, func(core.WorkspaceReader) error { return nil })
		writeErr := store.Write(t.Context(), info.Path, func(core.WorkspaceWriter) error { return nil })
		_, resetErr := store.ResetWorkspace(t.Context(), info.Path, "rep-2", make([]byte, 32))
		rebuildErr := store.RebuildSearchIndex(t.Context(), info.Path)
		report, inspectErr := store.InspectIntegrity(t.Context(), info.Path)

		// Then
		for name, gotErr := range map[string]error{
			"DiscoverWorkspace":  discErr,
			"Read":               readErr,
			"Write":              writeErr,
			"ResetWorkspace":     resetErr,
			"RebuildSearchIndex": rebuildErr,
		} {
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageLockTimeout {
				t.Fatalf("%s: expected StorageLockTimeout, got %v", name, gotErr)
			}
		}
		if docErr != nil || docUnreadable == nil || docUnreadable.Kind != core.StorageLockTimeout {
			t.Fatalf("expected DiscoverForDoctor StorageLockTimeout, got unreadable=%v err=%v", docUnreadable, docErr)
		}
		if inspectErr != nil || report.OpenError == nil || report.OpenError.Kind != core.StorageLockTimeout {
			t.Fatalf("expected InspectIntegrity StorageLockTimeout, got report=%+v err=%v", report, inspectErr)
		}
	})
}
