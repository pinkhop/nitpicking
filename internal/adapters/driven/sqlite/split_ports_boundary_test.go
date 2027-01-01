//go:build boundary

package sqlite_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/storecontract"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func newSQLiteSplitHarness(t *testing.T) storecontract.SplitHarness {
	t.Helper()
	root := t.TempDir()
	store := sqlite.NewStore()
	return storecontract.SplitHarness{
		Manager:   store,
		Inspector: store,
		Reader:    store,
		Writer:    store,
		RootDir:   root,
		MakeDir: func(rel string) string {
			dir := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(dir, 0o750); err != nil {
				t.Fatalf("mkdir %q: %v", dir, err)
			}
			return dir
		},
		HoldWriteLock: func(rootDir string) { holdWriteLock(t, rootDir) },
		Parallel:      false,
	}
}

func newMemorySplitHarness(t *testing.T) storecontract.SplitHarness {
	t.Helper()
	store := memory.NewStore()
	root := "/oracle-root"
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
		Parallel: false,
	}
}

func TestStore_SplitPorts_Contract(t *testing.T) {
	storecontract.RunSplitPorts(t, newSQLiteSplitHarness)
}

func TestStore_SplitPorts_DifferentialAgainstMemoryOracle(t *testing.T) {
	storecontract.RunDifferential(t, newSQLiteSplitHarness, newMemorySplitHarness)
}

func TestStore_SplitPorts_SelectiveAndAbsentRowTamperDetection(t *testing.T) {
	// Given: a workspace with two tickets in distinct buckets, a comment, and a claim.
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	opts := core.DiscoveryOptions{ExplicitWorkspace: dir, CWD: dir}

	hotID := "APP-000001"
	coldID := "APP-000002"
	if testBucketOf(hotID) == testBucketOf(coldID) {
		coldID = "APP-000003"
	}

	if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		ops := []crdt.Operation{
			{
				OpID: "op-hot", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
				Author: "alice", TicketID: hotID, OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Hot Ticket", Priority: crdt.PriorityP1, State: crdt.StateOpen},
			},
			{
				OpID: "op-cold", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1001}, WallTimeMS: 1001,
				Author: "bob", TicketID: coldID, OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Cold Ticket", Priority: crdt.PriorityP2, State: crdt.StateClosed},
			},
			{
				OpID: "op-cmt-cold", CausalParent: new("op-cold"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1002}, WallTimeMS: 1002,
				Author: "bob", TicketID: coldID, OpType: crdt.OpCommentAdd,
				Payload: crdt.Payload{CommentID: coldID + "-c000001", CommentBody: "Cold comment body"},
			},
		}
		if err := w.AppendOperations(ops, ops[len(ops)-1].HLC); err != nil {
			return err
		}
		return w.PutClaim(core.ClaimRecord{
			TicketID:    coldID,
			TokenDigest: core.HashClaimToken(coldID, "tok-cold"),
			ClaimAuthor: "bob",
			ClaimedAtMS: 1005,
		})
	}); err != nil {
		t.Fatalf("given OpenWrite: %v", err)
	}

	dbPath := filepath.Join(info.Path, "replica.npdb")
	// Out-of-band deletions on coldID in tickets, ticket_comments, and local_claims, plus corrupt cold op_blob.
	execRawSQL(t, dbPath, `DELETE FROM tickets WHERE ticket_id = ?;`, coldID)
	execRawSQL(t, dbPath, `DELETE FROM ticket_comments WHERE comment_id = ?;`, coldID+"-c000001")
	execRawSQL(t, dbPath, `DELETE FROM local_claims WHERE ticket_id = ?;`, coldID)
	execRawSQL(t, dbPath, `UPDATE operations SET op_blob = X'deadbeef' WHERE op_id = 'op-cold';`)

	// When: point reads target unrelated hotID vs tampered/deleted coldID.
	var hotTicket core.StoredTicket
	hotErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		got, err := r.GetTickets([]string{hotID})
		if err != nil {
			return err
		}
		hotTicket = got[hotID]
		if _, _, err := r.GetClaim(hotID); err != nil {
			return err
		}
		if _, err := r.OperationsForTickets([]string{hotID}); err != nil {
			return err
		}
		return nil
	})
	coldTicketErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		_, err := r.GetTickets([]string{coldID})
		return err
	})
	coldCommentErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		_, _, err := r.GetComment(coldID + "-c000001")
		return err
	})
	coldClaimErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		_, _, err := r.GetClaim(coldID)
		return err
	})
	coldOpsErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		_, err := r.OperationsForTickets([]string{coldID})
		return err
	})

	// Then: hotID point reads succeed without scanning coldID's buckets; every coldID read returns StorageWorkspaceTampered.
	if hotErr != nil || hotTicket.TicketID != hotID {
		t.Fatalf("expected hotID selective reads to succeed, got ticket=%+v err=%v", hotTicket, hotErr)
	}
	for name, err := range map[string]error{
		"GetTickets(absent)":       coldTicketErr,
		"GetComment(absent)":       coldCommentErr,
		"GetClaim(absent)":         coldClaimErr,
		"OperationsForTickets(op)": coldOpsErr,
	} {
		se, ok := errors.AsType[*core.StorageError](err)
		if !ok || se.Kind != core.StorageWorkspaceTampered {
			t.Fatalf("expected StorageWorkspaceTampered for %s, got %v", name, err)
		}
	}
}

func TestStore_SplitPorts_SearchCommentsTamperedJSONReturnsTampered(t *testing.T) {
	// Given: a workspace with a comment whose possibly_diverged_slots_json is tampered to invalid JSON.
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	opts := core.DiscoveryOptions{ExplicitWorkspace: dir, CWD: dir}
	if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{
			{
				OpID: "op-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
				Author: "alice", TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Seed", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID: "op-c1", CausalParent: new("op-1"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1001}, WallTimeMS: 1001,
				Author: "alice", TicketID: "APP-000001", OpType: crdt.OpCommentAdd,
				Payload: crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Beacon comment"},
			},
		}, crdt.HLC{PhysicalMS: 1001})
	}); err != nil {
		t.Fatalf("given OpenWrite: %v", err)
	}

	dbPath := filepath.Join(info.Path, "replica.npdb")
	execRawSQL(t, dbPath, `UPDATE ticket_comments SET possibly_diverged_slots_json = '{not-json' WHERE comment_id = 'APP-000001-c000001';`)

	// When: SearchComments matches that comment.
	err = store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		_, sErr := r.SearchComments(core.CommentQuery{SearchQuery: "Beacon"})
		return sErr
	})

	// Then: fails with StorageWorkspaceTampered (not StorageWorkspaceCorrupt).
	se, ok := errors.AsType[*core.StorageError](err)
	if !ok || se.Kind != core.StorageWorkspaceTampered {
		t.Fatalf("expected StorageWorkspaceTampered, got %v", err)
	}
}

func TestStore_SplitPorts_RepairSearchIndexDryRunReadOnlyAndTamperAware(t *testing.T) {
	// Given: a workspace with a drifted FTS5 table.
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	opts := core.DiscoveryOptions{ExplicitWorkspace: dir, CWD: dir}
	if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{{
			OpID: "op-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
			Author: "alice", TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Phoenix", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}}, crdt.HLC{PhysicalMS: 1000})
	}); err != nil {
		t.Fatalf("given OpenWrite: %v", err)
	}

	dbPath := filepath.Join(info.Path, "replica.npdb")
	execRawSQL(t, dbPath, `DELETE FROM tickets_fts;`)

	// When: RepairSearchIndex runs with dryRun=true, then dryRun=false, then dryRun=true on tampered tickets.
	_, dryErr := store.RepairSearchIndex(t.Context(), opts, true)
	var driftedAfterDry bool
	if err := store.InspectWorkspace(t.Context(), opts, func(rep core.IntegrityReport, _ core.ReadSession) error {
		driftedAfterDry = rep.SearchIndexDrifted
		return nil
	}); err != nil {
		t.Fatalf("InspectWorkspace after dryRun failed: %v", err)
	}
	_, fixErr := store.RepairSearchIndex(t.Context(), opts, false)
	var driftedAfterFix bool
	if err := store.InspectWorkspace(t.Context(), opts, func(rep core.IntegrityReport, _ core.ReadSession) error {
		driftedAfterFix = rep.SearchIndexDrifted
		return nil
	}); err != nil {
		t.Fatalf("InspectWorkspace after fix failed: %v", err)
	}
	execRawSQL(t, dbPath, `UPDATE tickets SET title = 'Tampered' WHERE ticket_id = 'APP-000001';`)
	_, dryTamperErr := store.RepairSearchIndex(t.Context(), opts, true)
	_, fixTamperErr := store.RepairSearchIndex(t.Context(), opts, false)

	// Then: dryRun=true leaves FTS drifted, dryRun=false repairs FTS cleanly, and both catch tampered tickets.
	if dryErr != nil || !driftedAfterDry {
		t.Fatalf("expected dryRun=true to succeed without modifying FTS drift, got dryErr=%v drifted=%v", dryErr, driftedAfterDry)
	}
	if fixErr != nil || driftedAfterFix {
		t.Fatalf("expected dryRun=false to repair FTS drift, got fixErr=%v drifted=%v", fixErr, driftedAfterFix)
	}
	for name, err := range map[string]error{"dryRun=true": dryTamperErr, "dryRun=false": fixTamperErr} {
		se, ok := errors.AsType[*core.StorageError](err)
		if !ok || se.Kind != core.StorageWorkspaceTampered {
			t.Fatalf("expected StorageWorkspaceTampered on RepairSearchIndex(%s), got %v", name, err)
		}
	}
}

func TestStore_SplitPorts_UpgradeAndInspectFromSchemaV1ViaParentWalk(t *testing.T) {
	// Given: a Schema v1 workspace with one ticket, one active claim, and a nested CWD subdir.
	rootDir := t.TempDir()
	subDir := filepath.Join(rootDir, "pkg", "sub")
	if err := os.MkdirAll(subDir, 0o750); err != nil {
		t.Fatalf("given mkdir subdir: %v", err)
	}
	v1Ops := []crdt.Operation{{
		OpID: "op-v1-1", ReplicaID: "rep-v1", HLC: crdt.HLC{PhysicalMS: 5000, LogicalCounter: 2}, WallTimeMS: 5000,
		Author: "alice", TicketID: "LEG-000001", OpType: crdt.OpTicketCreate,
		Payload: crdt.Payload{Title: "Legacy Ticket", Priority: crdt.PriorityP1, State: crdt.StateOpen},
	}}
	v1Claim := core.ClaimRecord{
		TicketID: "LEG-000001", TokenDigest: core.HashClaimToken("LEG-000001", "tok-v1"),
		ClaimAuthor: "alice", ClaimedAtMS: 5005,
	}
	npPath := buildFrozenV1Workspace(t, rootDir, "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 5000, LogicalCounter: 2}, v1Ops, []core.ClaimRecord{v1Claim})

	store := sqlite.NewStore()
	walkOpts := core.DiscoveryOptions{CWD: subDir}

	// When: OpenRead fails with UpgradeRequired; InspectWorkspace reports UpgradeRequired;
	// PlanWorkspaceUpgrade inspects read-only; Upgrade migrates with minHLCPhysicalMS=9000.
	openReadErr := store.OpenRead(t.Context(), walkOpts, func(core.ReadSession) error { return nil })
	var docRep core.IntegrityReport
	docErr := store.InspectWorkspace(t.Context(), walkOpts, func(rep core.IntegrityReport, _ core.ReadSession) error {
		docRep = rep
		return nil
	})
	plan, planErr := store.PlanWorkspaceUpgrade(t.Context(), walkOpts)
	upg, upgErr := store.Upgrade(t.Context(), walkOpts, "rep-v2", randBytes(t, 32), 9000)

	// Then: all four behaviors match Schema v1 -> v2 upgrade contract.
	se, ok := errors.AsType[*core.StorageError](openReadErr)
	if !ok || se.Kind != core.StorageWorkspaceUpgradeRequired {
		t.Fatalf("expected StorageWorkspaceUpgradeRequired on OpenRead, got %v", openReadErr)
	}
	if docErr != nil || docRep.WorkspacePath != npPath || docRep.OpenError == nil || docRep.OpenError.Kind != core.StorageWorkspaceUpgradeRequired {
		t.Fatalf("expected UpgradeRequired in InspectWorkspace report, got rep=%+v err=%v", docRep, docErr)
	}
	wantPlan := core.WorkspaceUpgradePlan{
		WorkspacePath:  npPath,
		Prefix:         "LEG",
		FromVersion:    1,
		ToVersion:      sqlite.CurrentVersion,
		OperationCount: 1,
		ActiveClaims:   1,
		AlreadyCurrent: false,
	}
	if planErr != nil {
		t.Fatalf("PlanWorkspaceUpgrade failed: %v", planErr)
	}
	if diff := cmp.Diff(wantPlan, plan); diff != "" {
		t.Fatalf("PlanWorkspaceUpgrade mismatch (-want +got):\n%s", diff)
	}
	if upgErr != nil {
		t.Fatalf("Upgrade failed: %v", upgErr)
	}
	if upg.AlreadyCurrent || upg.FromVersion != 1 || upg.ToVersion != sqlite.CurrentVersion || upg.BrokenClaims != 1 || upg.Info.HLC.PhysicalMS != 9000 {
		t.Fatalf("unexpected Upgrade result: %+v", upg)
	}
}

func TestStore_SplitPorts_ReviewRegressions(t *testing.T) {
	t.Run("LabelFilterTamperKeyLowerReturnsTampered", func(t *testing.T) {
		// Given: a ticket with label env=storage whose key_lower is tampered out-of-band to 'area'.
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		opts := core.DiscoveryOptions{ExplicitWorkspace: dir, CWD: dir}
		if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
			return w.AppendOperations([]crdt.Operation{
				{
					OpID: "op-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
					Author: "alice", TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
					Payload: crdt.Payload{Title: "Seed", Priority: crdt.PriorityP2, State: crdt.StateOpen},
				},
				{
					OpID: "op-l1", CausalParent: new("op-1"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1001}, WallTimeMS: 1001,
					Author: "alice", TicketID: "APP-000001", OpType: crdt.OpLabelSet,
					Payload: crdt.Payload{LabelKey: "env", LabelValue: "storage"},
				},
			}, crdt.HLC{PhysicalMS: 1001})
		}); err != nil {
			t.Fatalf("given OpenWrite: %v", err)
		}

		dbPath := filepath.Join(info.Path, "replica.npdb")
		execRawSQL(t, dbPath, `UPDATE ticket_labels SET key_lower = 'area' WHERE ticket_id = 'APP-000001';`)

		// When: QueryTickets filters by area=storage.
		var got []core.StoredTicket
		qErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
			var err error
			got, err = r.QueryTickets(core.TicketQuery{
				Labels: []core.LabelPredicate{{KeyLower: "area", Value: new("storage")}},
			})
			return err
		})

		// Then: the tampered env row does not falsely match area=storage.
		if qErr != nil {
			t.Fatalf("unexpected error: %v", qErr)
		}
		if len(got) != 0 {
			t.Fatalf("expected 0 matches for tampered key_lower label bypass, got %+v", got)
		}
	})

	t.Run("DeletedFTSCandidateAndOwningTicketReturnTampered", func(t *testing.T) {
		// Given: a ticket with a comment, then the ticket row is deleted out-of-band while FTS rows remain.
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		opts := core.DiscoveryOptions{ExplicitWorkspace: dir, CWD: dir}
		if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
			return w.AppendOperations([]crdt.Operation{
				{
					OpID: "op-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
					Author: "alice", TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
					Payload: crdt.Payload{Title: "Quartz Target", Priority: crdt.PriorityP2, State: crdt.StateOpen},
				},
				{
					OpID: "op-c1", CausalParent: new("op-1"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1001}, WallTimeMS: 1001,
					Author: "alice", TicketID: "APP-000001", OpType: crdt.OpCommentAdd,
					Payload: crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Sapphire body"},
				},
			}, crdt.HLC{PhysicalMS: 1001})
		}); err != nil {
			t.Fatalf("given OpenWrite: %v", err)
		}

		dbPath := filepath.Join(info.Path, "replica.npdb")
		execRawSQL(t, dbPath, `DELETE FROM tickets WHERE ticket_id = 'APP-000001';`)

		// When: QueryTickets and SearchComments query matching FTS terms.
		qtErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
			_, err := r.QueryTickets(core.TicketQuery{SearchQuery: new("Quartz")})
			return err
		})
		scErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
			_, err := r.SearchComments(core.CommentQuery{SearchQuery: "Sapphire"})
			return err
		})

		// Then: both catch the deleted ticket row with StorageWorkspaceTampered.
		for name, err := range map[string]error{"QueryTickets": qtErr, "SearchComments": scErr} {
			se, ok := errors.AsType[*core.StorageError](err)
			if !ok || se.Kind != core.StorageWorkspaceTampered {
				t.Fatalf("expected StorageWorkspaceTampered for %s on deleted FTS candidate, got %v", name, err)
			}
		}
	})

	t.Run("TamperedClaimDigestLengthReturnsTampered", func(t *testing.T) {
		// Given: a claimed ticket whose local_claims.token_digest is truncated out-of-band.
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		opts := core.DiscoveryOptions{ExplicitWorkspace: dir, CWD: dir}
		if err := store.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
			return w.PutClaim(core.ClaimRecord{
				TicketID: "APP-000001", TokenDigest: core.HashClaimToken("APP-000001", "tok"),
				ClaimAuthor: "alice", ClaimedAtMS: 1000,
			})
		}); err != nil {
			t.Fatalf("given OpenWrite: %v", err)
		}
		dbPath := filepath.Join(info.Path, "replica.npdb")
		execRawSQL(t, dbPath, `UPDATE local_claims SET token_digest = X'deadbeef' WHERE ticket_id = 'APP-000001';`)

		// When: GetClaim and LoadClaims read that claim.
		getErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
			_, _, err := r.GetClaim("APP-000001")
			return err
		})
		loadErr := store.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
			_, err := r.LoadClaims([]string{"APP-000001"})
			return err
		})

		// Then: both return StorageWorkspaceTampered (not StorageWorkspaceCorrupt).
		for name, err := range map[string]error{"GetClaim": getErr, "LoadClaims": loadErr} {
			se, ok := errors.AsType[*core.StorageError](err)
			if !ok || se.Kind != core.StorageWorkspaceTampered {
				t.Fatalf("expected StorageWorkspaceTampered for %s, got %v", name, err)
			}
		}
	})

	t.Run("InspectWorkspace_TamperedV1MetaWithExplicitPrefixReportsMetadataFailed", func(t *testing.T) {
		// Given: a Schema v1 workspace whose workspace_meta was tampered out-of-band.
		dir := t.TempDir()
		npPath := buildFrozenV1Workspace(t, dir, "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 1000}, nil, nil)
		dbPath := filepath.Join(npPath, "replica.npdb")
		execRawSQL(t, dbPath, `UPDATE workspace_meta SET val_text = 'HACK' WHERE key = 'prefix';`)

		store := sqlite.NewStore()

		// When: InspectWorkspace runs with ExplicitPrefix against the tampered v1 workspace.
		var gotRep core.IntegrityReport
		err := store.InspectWorkspace(t.Context(), core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			ExplicitPrefix:    "LEG",
			CWD:               dir,
		}, func(rep core.IntegrityReport, _ core.ReadSession) error {
			gotRep = rep
			return nil
		})
		// Then: reports MetadataFailed (not UpgradeRequired).
		if err != nil {
			t.Fatalf("InspectWorkspace returned unexpected error: %v", err)
		}
		if !gotRep.MetadataFailed {
			t.Fatalf("expected MetadataFailed=true for tampered v1 workspace_meta, got %+v", gotRep)
		}
	})
}
