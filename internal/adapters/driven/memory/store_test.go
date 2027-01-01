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

	storecontract.Run(t, func(t *testing.T) storecontract.SplitHarness {
		t.Helper()
		store := memory.NewStore()
		root := "/contract-root"
		store.SeedDir(root)
		return storecontract.SplitHarness{
			Manager:   store,
			Inspector: store,
			Reader:    store,
			Writer:    store,
			RootDir:   root,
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
			HoldWriteLock: func(string) { store.ForceBusy = true },
			Parallel:      true,
		}
	})
}

func TestStore_SplitPorts_Contract(t *testing.T) {
	t.Parallel()

	storecontract.RunSplitPorts(t, func(t *testing.T) storecontract.SplitHarness {
		t.Helper()
		store := memory.NewStore()
		root := "/split-contract-root"
		store.SeedDir(root)
		return storecontract.SplitHarness{
			Manager:   store,
			Inspector: store,
			Reader:    store,
			Writer:    store,
			RootDir:   root,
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

func TestStore_SplitPorts_SchemaVersionUpgradeAndReset(t *testing.T) {
	t.Parallel()

	// Given: an in-memory workspace downgraded to schema v1 with one claim.
	store := memory.NewStore()
	store.SeedDir("/proj")
	info, err := store.InitWorkspace(t.Context(), "/proj", "APP", "rep-1", make([]byte, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	opts := core.DiscoveryOptions{ExplicitWorkspace: "/proj", CWD: "/proj"}
	if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000001",
			TokenDigest: core.HashClaimToken("APP-000001", "tok"),
			ClaimAuthor: "alice",
			ClaimedAtMS: 1000,
		})
	}); err != nil {
		t.Fatalf("given OpenWrite: %v", err)
	}
	store.SetSchemaVersion(info.Path, 1)

	// When: OpenRead runs on v1, PlanWorkspaceUpgrade runs, Upgrade runs, then a second v1 workspace is Reset,
	// and a v3 workspace is inspected with mismatched ExplicitPrefix.
	readErr := store.OpenRead(t.Context(), opts, func(core.ReadSession) error { return nil })
	plan, planErr := store.PlanWorkspaceUpgrade(t.Context(), opts)
	upg, upgErr := store.Upgrade(t.Context(), opts, "rep-2", make([]byte, 32), 5000)

	store.SetSchemaVersion(info.Path, 1)
	resetInfo, resetErr := store.Reset(t.Context(), opts, "rep-reset", make([]byte, 32))

	store.SetSchemaVersion(info.Path, 3)
	var v3Rep core.IntegrityReport
	v3Err := store.InspectWorkspace(t.Context(), core.DiscoveryOptions{
		ExplicitWorkspace: "/proj",
		ExplicitPrefix:    "OTHER",
		CWD:               "/proj",
	}, func(rep core.IntegrityReport, _ core.ReadSession) error {
		v3Rep = rep
		return nil
	})

	// Then: OpenRead fails with UpgradeRequired; plan/upgrade/reset succeed; v3 reports Incompatible before prefix mismatch.
	se, ok := errors.AsType[*core.StorageError](readErr)
	if !ok || se.Kind != core.StorageWorkspaceUpgradeRequired {
		t.Fatalf("expected StorageWorkspaceUpgradeRequired, got %v", readErr)
	}
	if planErr != nil || plan.AlreadyCurrent || plan.FromVersion != 1 || plan.ActiveClaims != 1 {
		t.Fatalf("unexpected plan=%+v err=%v", plan, planErr)
	}
	if upgErr != nil || upg.AlreadyCurrent || upg.BrokenClaims != 1 || upg.Info.ReplicaID != "rep-2" || upg.Info.HLC.PhysicalMS != 5000 {
		t.Fatalf("unexpected upgrade=%+v err=%v", upg, upgErr)
	}
	if resetErr != nil || resetInfo.ReplicaID != "rep-reset" || resetInfo.Prefix != "APP" {
		t.Fatalf("unexpected v1 Reset=%+v err=%v", resetInfo, resetErr)
	}
	if v3Err != nil || v3Rep.OpenError == nil || v3Rep.OpenError.Kind != core.StorageWorkspaceIncompatible {
		t.Fatalf("expected StorageWorkspaceIncompatible before prefix mismatch on v3, got rep=%+v err=%v", v3Rep, v3Err)
	}
}

func TestStore_BundleFiles_Contract(t *testing.T) {
	t.Parallel()

	storecontract.RunBundleFiles(t, func(t *testing.T) storecontract.BundleFilesHarness {
		t.Helper()
		store := memory.NewStore()
		root := "/bundle-contract-root"
		store.SeedDir(root)
		return storecontract.BundleFilesHarness{
			Files: store,
			Dir:   root,
			MakeDir: func(rel string) string {
				dir := filepath.Join(root, rel)
				store.SeedDir(dir)
				return dir
			},
			Parallel: true,
		}
	})
}

func TestStore_BundleFiles(t *testing.T) {
	t.Parallel()

	t.Run("AccessInsideAWorkspaceRead_DoesNotBlock", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/project")
		info, err := store.InitWorkspace(t.Context(), "/project", "APP", "replica", make([]byte, 32))
		if err != nil {
			t.Fatalf("precondition failed: %v", err)
		}

		// When
		var got []byte
		err = store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.ReadSession) error {
			if err := store.WriteFileAtomic(t.Context(), "/project/app.npb", []byte("bundle")); err != nil {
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
		expOpts := core.DiscoveryOptions{ExplicitWorkspace: "/repo", CWD: "/repo"}
		walkOpts := core.DiscoveryOptions{CWD: "/repo"}
		readExpErr := store.OpenRead(t.Context(), expOpts, func(core.ReadSession) error { return nil })
		readWalkErr := store.OpenRead(t.Context(), walkOpts, func(core.ReadSession) error { return nil })
		writeErr := store.OpenWrite(t.Context(), expOpts, func(core.WriteSession) error { return nil })
		_, resetErr := store.Reset(t.Context(), expOpts, "rep-2", make([]byte, 32))
		_, repairErr := store.RepairSearchIndex(t.Context(), expOpts, false)
		var docExpRep, docWalkRep core.IntegrityReport
		docExpErr := store.InspectWorkspace(t.Context(), expOpts, func(rep core.IntegrityReport, _ core.ReadSession) error {
			docExpRep = rep
			return nil
		})
		docWalkErr := store.InspectWorkspace(t.Context(), walkOpts, func(rep core.IntegrityReport, _ core.ReadSession) error {
			docWalkRep = rep
			return nil
		})

		// Then
		for name, gotErr := range map[string]error{
			"OpenReadExplicit":  readExpErr,
			"OpenReadWalk":      readWalkErr,
			"OpenWrite":         writeErr,
			"Reset":             resetErr,
			"RepairSearchIndex": repairErr,
		} {
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageWorkspaceCorrupt {
				t.Fatalf("%s: expected StorageWorkspaceCorrupt, got %v", name, gotErr)
			}
		}
		if docExpErr != nil || docExpRep.WorkspacePath != info.Path || docExpRep.OpenError != injected {
			t.Fatalf("unexpected InspectWorkspace explicit: rep=%+v err=%v", docExpRep, docExpErr)
		}
		if docWalkErr != nil || docWalkRep.WorkspacePath != info.Path || docWalkRep.OpenError != injected {
			t.Fatalf("unexpected InspectWorkspace walk: rep=%+v err=%v", docWalkRep, docWalkErr)
		}
	})

	t.Run("MarkCorrupt_LockTimeout_InspectWorkspaceReturnsItInsteadOfReportingDamage", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		lockTimeout := &core.StorageError{Kind: core.StorageLockTimeout, Message: "injected lock timeout"}
		store.MarkCorrupt("/repo/.np", lockTimeout)

		// When
		isReported := false
		err := store.InspectWorkspace(t.Context(), core.DiscoveryOptions{CWD: "/repo"}, func(core.IntegrityReport, core.ReadSession) error {
			isReported = true
			return nil
		})

		// Then
		if !errors.Is(err, lockTimeout) || isReported {
			t.Fatalf("expected only the error %v, got %v, reported=%v", lockTimeout, err, isReported)
		}
	})

	t.Run("SetFTSDrifted_ReportedByInspectWorkspaceAndClearedByRepair", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/repo")
		info, err := store.InitWorkspace(t.Context(), "/repo", "APP", "rep-1", make([]byte, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		store.SetFTSDrifted(info.Path, true)
		opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}

		// When
		var before, after core.IntegrityReport
		beforeErr := store.InspectWorkspace(t.Context(), opts, func(rep core.IntegrityReport, _ core.ReadSession) error {
			before = rep
			return nil
		})
		_, repairErr := store.RepairSearchIndex(t.Context(), opts, false)
		afterErr := store.InspectWorkspace(t.Context(), opts, func(rep core.IntegrityReport, _ core.ReadSession) error {
			after = rep
			return nil
		})

		// Then
		if beforeErr != nil || !before.SearchIndexDrifted {
			t.Fatalf("expected SearchIndexDrifted=true before repair, got report=%+v err=%v", before, beforeErr)
		}
		if repairErr != nil {
			t.Fatalf("RepairSearchIndex failed: %v", repairErr)
		}
		if afterErr != nil || after.SearchIndexDrifted {
			t.Fatalf("expected SearchIndexDrifted=false after repair, got report=%+v err=%v", after, afterErr)
		}
	})

	t.Run("SetFTSDrifted_DryRunRepair_KeepsTheDrift", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/repo")
		info, err := store.InitWorkspace(t.Context(), "/repo", "APP", "rep-1", make([]byte, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		store.SetFTSDrifted(info.Path, true)
		opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}

		// When
		_, repairErr := store.RepairSearchIndex(t.Context(), opts, true)
		var after core.IntegrityReport
		afterErr := store.InspectWorkspace(t.Context(), opts, func(rep core.IntegrityReport, _ core.ReadSession) error {
			after = rep
			return nil
		})

		// Then
		if repairErr != nil || afterErr != nil {
			t.Fatalf("unexpected errors: repair=%v inspect=%v", repairErr, afterErr)
		}
		if !after.SearchIndexDrifted {
			t.Fatal("expected a dry run to leave the search index drifted")
		}
	})

	t.Run("ForceBusy_ReturnsStorageLockTimeout", func(t *testing.T) {
		t.Parallel()

		// Given
		store := memory.NewStore()
		store.SeedDir("/repo")
		store.SeedDir("/fresh")
		info, err := store.InitWorkspace(t.Context(), "/repo", "APP", "rep-1", make([]byte, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		store.ForceBusy = true
		opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path, CWD: "/repo"}

		// When
		readWalkErr := store.OpenRead(t.Context(), core.DiscoveryOptions{CWD: "/repo"}, func(core.ReadSession) error { return nil })
		readErr := store.OpenRead(t.Context(), opts, func(core.ReadSession) error { return nil })
		writeErr := store.OpenWrite(t.Context(), opts, func(core.WriteSession) error { return nil })
		_, resetErr := store.Reset(t.Context(), opts, "rep-2", make([]byte, 32))
		_, repairErr := store.RepairSearchIndex(t.Context(), opts, false)
		inspectErr := store.InspectWorkspace(t.Context(), opts, func(core.IntegrityReport, core.ReadSession) error { return nil })
		_, initErr := store.InitWorkspace(t.Context(), "/fresh", "APP", "rep-3", make([]byte, 32))

		// Then
		for name, gotErr := range map[string]error{
			"OpenReadWalk":      readWalkErr,
			"OpenRead":          readErr,
			"OpenWrite":         writeErr,
			"Reset":             resetErr,
			"RepairSearchIndex": repairErr,
			"InspectWorkspace":  inspectErr,
			"InitWorkspace":     initErr,
		} {
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageLockTimeout {
				t.Fatalf("%s: expected StorageLockTimeout, got %v", name, gotErr)
			}
		}
	})
}
