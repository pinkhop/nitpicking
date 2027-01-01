package storecontract

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// SplitHarness bundles the four split workspace ports for one contract test instance.
type SplitHarness struct {
	Manager   core.ForManagingWorkspaces
	Inspector core.ForInspectingWorkspaces
	Reader    core.ForReadingWorkspaces
	Writer    core.ForWritingWorkspaces
	RootDir   string
	MakeDir   func(rel string) string
	// HoldWriteLock makes the workspace in rootDir look locked by another process
	// until the test ends. Only Run needs it.
	HoldWriteLock func(rootDir string)
	Parallel      bool
}

// RunSplitPorts executes contract tests for ForManagingWorkspaces, ForInspectingWorkspaces,
// ForReadingWorkspaces, and ForWritingWorkspaces against the store produced by newHarness.
func RunSplitPorts(t *testing.T, newHarness func(t *testing.T) SplitHarness) {
	t.Helper()

	run := func(name string, fn func(t *testing.T, h SplitHarness)) {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			if h.Parallel {
				t.Parallel()
			}
			fn(t, h)
		})
	}

	run("Discovery_ExplicitMissingPrecedesIDPrefixMismatch", testSplitDiscoveryExplicitMissingPrecedesIDMismatch)
	run("Discovery_ExplicitWorkspaceChecksExplicitAndIDPrefixes", testSplitDiscoveryExplicitPrefixChecks)
	run("Discovery_ParentWalkSkipsOtherPrefixAndChecksMixedIDs", testSplitDiscoveryParentWalkAndMixedIDs)
	run("InspectWorkspace_CleanMissingAndPrefixMismatch", testSplitInspectWorkspace)
	run("Management_ResetUpgradeIdempotentAndRepairDryRun", testSplitManagementOps)
	run("Canceled_BeforeInit_CreatesNothing", testCanceledBeforeInit)
	run("Canceled_BeforeOperation_ReportsItAndChangesNothing", testCanceledBeforeOperation)
	run("Canceled_DuringWrite_ReportsItAndCommitsNothing", testCanceledDuringWrite)
	run("Canceled_DuringInspection_ReportsIt", testCanceledDuringInspection)
}

func testSplitDiscoveryExplicitMissingPrecedesIDMismatch(t *testing.T, h SplitHarness) {
	// Given: an explicit path with no .np workspace and a mismatched ID prefix.
	missingDir := h.MakeDir("missing")

	// When: OpenRead runs with ExplicitWorkspace pointing to missingDir and mismatched IDPrefixes.
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{
		ExplicitWorkspace: missingDir,
		ExplicitPrefix:    "APP",
		IDPrefixes:        []string{"OTHER"},
		CWD:               h.RootDir,
	}, func(core.ReadSession) error { return nil })

	// Then: reports CategoryNotFound before prefix validation per NP-ERRORS-004.
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound for missing explicit workspace, got %v", err)
	}
}

func testSplitDiscoveryExplicitPrefixChecks(t *testing.T, h SplitHarness) {
	// Given: initialized APP workspace at proj/.np.
	projDir := h.MakeDir("proj")
	if _, err := h.Manager.InitWorkspace(t.Context(), projDir, "APP", "rep-1", randomSalt(t)); err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}

	// When: OpenRead supplies mismatched ExplicitPrefix or mismatched IDPrefixes.
	expErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{
		ExplicitWorkspace: projDir,
		ExplicitPrefix:    "WRONG",
		CWD:               h.RootDir,
	}, func(core.ReadSession) error { return nil })
	idErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{
		ExplicitWorkspace: projDir,
		IDPrefixes:        []string{"APP", "OTHER"},
		CWD:               h.RootDir,
	}, func(core.ReadSession) error { return nil })

	// Then: both return CategoryPrefixMismatch with expected/actual context.
	ce1, ok1 := errors.AsType[*core.Error](expErr)
	if !ok1 || ce1.Category != core.CategoryPrefixMismatch {
		t.Fatalf("expected CategoryPrefixMismatch for ExplicitPrefix, got %v", expErr)
	}
	ce2, ok2 := errors.AsType[*core.Error](idErr)
	if !ok2 || ce2.Category != core.CategoryPrefixMismatch {
		t.Fatalf("expected CategoryPrefixMismatch for IDPrefixes, got %v", idErr)
	}
}

func testSplitDiscoveryParentWalkAndMixedIDs(t *testing.T, h SplitHarness) {
	// Given: nested workspaces OUT (outer) and INN (inner) and a deep child directory.
	outerDir := h.MakeDir("outer")
	innerDir := h.MakeDir("outer/inner")
	deepDir := h.MakeDir("outer/inner/deep")
	outerInfo, err := h.Manager.InitWorkspace(t.Context(), outerDir, "OUT", "rep-out", randomSalt(t))
	if err != nil {
		t.Fatalf("given InitWorkspace outer: %v", err)
	}
	if _, err := h.Manager.InitWorkspace(t.Context(), innerDir, "INN", "rep-inn", randomSalt(t)); err != nil {
		t.Fatalf("given InitWorkspace inner: %v", err)
	}

	// When: OpenRead walks upward with IDPrefixes=["OUT"] and also checks mixed IDPrefixes=["OUT","INN"].
	var resolved core.WorkspaceInfo
	okErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{
		IDPrefixes: []string{"OUT"},
		CWD:        deepDir,
	}, func(r core.ReadSession) error {
		resolved = r.Metadata()
		return nil
	})
	mixedErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{
		IDPrefixes: []string{"OUT", "INN"},
		CWD:        deepDir,
	}, func(core.ReadSession) error { return nil })

	// Then: upward walk selects OUT in one open, and mixed IDs fail immediately with CategoryPrefixMismatch.
	if okErr != nil {
		t.Fatalf("OpenRead upward walk failed: %v", okErr)
	}
	if resolved.Path != outerInfo.Path || resolved.Prefix != "OUT" {
		t.Fatalf("expected outer workspace %+v, got %+v", outerInfo, resolved)
	}
	ce, ok := errors.AsType[*core.Error](mixedErr)
	if !ok || ce.Category != core.CategoryPrefixMismatch {
		t.Fatalf("expected CategoryPrefixMismatch for mixed IDPrefixes, got %v", mixedErr)
	}
}

func testSplitInspectWorkspace(t *testing.T, h SplitHarness) {
	// Given: an initialized workspace with one ticket.
	projDir := h.MakeDir("proj")
	emptyDir := h.MakeDir("empty")
	info, err := h.Manager.InitWorkspace(t.Context(), projDir, "APP", "rep-1", randomSalt(t))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: projDir, CWD: h.RootDir}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Seed", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}}, crdt.HLC{PhysicalMS: 1000})
	}); err != nil {
		t.Fatalf("given OpenWrite: %v", err)
	}

	// When: InspectWorkspace inspects clean workspace, missing explicit workspace, and prefix-mismatched explicit workspace.
	var cleanRep core.IntegrityReport
	var opCount int
	cleanErr := h.Inspector.InspectWorkspace(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: projDir, CWD: h.RootDir}, func(rep core.IntegrityReport, r core.ReadSession) error {
		cleanRep = rep
		if r != nil {
			ops, rErr := r.AllOperations()
			if rErr != nil {
				return rErr
			}
			opCount = len(ops)
		}
		return nil
	})
	var missingRep core.IntegrityReport
	var missingSess core.ReadSession
	missingErr := h.Inspector.InspectWorkspace(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: emptyDir, CWD: h.RootDir}, func(rep core.IntegrityReport, r core.ReadSession) error {
		missingRep = rep
		missingSess = r
		return nil
	})
	mismatchErr := h.Inspector.InspectWorkspace(t.Context(), core.DiscoveryOptions{
		ExplicitWorkspace: projDir,
		ExplicitPrefix:    "OTHER",
		CWD:               h.RootDir,
	}, func(core.IntegrityReport, core.ReadSession) error { return nil })

	// Then: clean workspace returns non-nil session and 1 op; missing populates OpenError with nil session; mismatch returns CategoryPrefixMismatch.
	if cleanErr != nil {
		t.Fatalf("clean InspectWorkspace failed: %v", cleanErr)
	}
	if !cmp.Equal(core.IntegrityReport{WorkspacePath: info.Path}, cleanRep) {
		t.Fatalf("unexpected clean report: %+v", cleanRep)
	}
	if opCount != 1 {
		t.Fatalf("expected 1 op from doctor ReadSession, got %d", opCount)
	}
	if missingErr != nil || missingSess != nil || missingRep.OpenError == nil || !missingRep.WorkspaceMissing || missingRep.OpenError.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError, WorkspaceMissing, and nil session in missing report, got rep=%+v sess=%v err=%v", missingRep, missingSess, missingErr)
	}
	ce, ok := errors.AsType[*core.Error](mismatchErr)
	if !ok || ce.Category != core.CategoryPrefixMismatch {
		t.Fatalf("expected CategoryPrefixMismatch, got %v", mismatchErr)
	}
}

func testSplitManagementOps(t *testing.T, h SplitHarness) {
	// Given: an initialized current-schema workspace with one ticket and one claim.
	projDir := h.MakeDir("proj")
	info, err := h.Manager.InitWorkspace(t.Context(), projDir, "APP", "rep-1", randomSalt(t))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	opts := core.DiscoveryOptions{ExplicitWorkspace: projDir, CWD: h.RootDir}
	if err := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		if err := w.AppendOperations([]crdt.Operation{{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Seed", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}}, crdt.HLC{PhysicalMS: 1000}); err != nil {
			return err
		}
		return w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000001",
			TokenDigest: core.HashClaimToken("APP-000001", "tok"),
			ClaimAuthor: "alice",
			ClaimedAtMS: 1000,
		})
	}); err != nil {
		t.Fatalf("given OpenWrite: %v", err)
	}

	// When: PlanWorkspaceUpgrade, Upgrade (idempotent), RepairSearchIndex(dryRun=true/false), and Reset run.
	plan, planErr := h.Manager.PlanWorkspaceUpgrade(t.Context(), opts)
	upg, upgErr := h.Manager.Upgrade(t.Context(), opts, "rep-unused", randomSalt(t), 2000)
	dryInfo, dryErr := h.Manager.RepairSearchIndex(t.Context(), opts, true)
	repInfo, repErr := h.Manager.RepairSearchIndex(t.Context(), opts, false)
	resetInfo, resetErr := h.Manager.Reset(t.Context(), opts, "rep-reset", randomSalt(t))

	var talliesAfterReset core.WorkspaceTallies
	var claimsAfterReset []core.ClaimRecord
	readErr := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		var rErr error
		talliesAfterReset, rErr = r.ReadTallies()
		if rErr != nil {
			return rErr
		}
		claimsAfterReset, rErr = r.ListClaims()
		return rErr
	})

	// Then: plan/upgrade report AlreadyCurrent without rotating replica_id; repair succeeds; reset clears data & rotates replica_id.
	if planErr != nil || !plan.AlreadyCurrent || plan.Prefix != "APP" || plan.WorkspacePath != info.Path {
		t.Fatalf("unexpected plan=%+v err=%v", plan, planErr)
	}
	if upgErr != nil || !upg.AlreadyCurrent || upg.Info.ReplicaID != "rep-1" {
		t.Fatalf("unexpected idempotent upgrade res=%+v err=%v", upg, upgErr)
	}
	if dryErr != nil || dryInfo.Path != info.Path || repErr != nil || repInfo.Path != info.Path {
		t.Fatalf("unexpected RepairSearchIndex dry=(%+v,%v) real=(%+v,%v)", dryInfo, dryErr, repInfo, repErr)
	}
	if resetErr != nil || resetInfo.ReplicaID != "rep-reset" || resetInfo.Prefix != "APP" {
		t.Fatalf("unexpected Reset res=%+v err=%v", resetInfo, resetErr)
	}
	if readErr != nil {
		t.Fatalf("OpenRead after Reset failed: %v", readErr)
	}
	if len(claimsAfterReset) != 0 || talliesAfterReset.ByState[crdt.StateOpen].Tickets != 0 {
		t.Fatalf("expected empty workspace after Reset, got claims=%+v tallies=%+v", claimsAfterReset, talliesAfterReset)
	}
}

// RunDifferential executes a rich identical workload against both subject (e.g. *sqlite.Store)
// and oracle (e.g. *memory.Store) and asserts exact behavioral parity across every ReadSession
// and WriteSession method, filter dimension, neighborhood loader, tally counter, and search query.
func RunDifferential(t *testing.T, newSubject, newOracle func(t *testing.T) SplitHarness) {
	t.Helper()

	// Given: both stores initialized identically and populated with a rich graph covering
	// hierarchies, dangling parents, a 2-node parent_cycle, labels (including np-* and mixed-case keys),
	// comments (including equal-timestamp Ord tie-breaks and possibly_diverged_slots),
	// relationships (blocked_by and related_to), branch_dismiss, ticket_delete, and local claims.
	subj := newSubject(t)
	orac := newOracle(t)

	subjDir := subj.MakeDir("diff")
	oracDir := orac.MakeDir("diff")
	salt := randomSalt(t)

	if _, err := subj.Manager.InitWorkspace(t.Context(), subjDir, "APP", "rep-1", salt); err != nil {
		t.Fatalf("given subject InitWorkspace: %v", err)
	}
	if _, err := orac.Manager.InitWorkspace(t.Context(), oracDir, "APP", "rep-1", salt); err != nil {
		t.Fatalf("given oracle InitWorkspace: %v", err)
	}

	parentRoot := "APP-000001"
	parentChild := "APP-000002"
	parentDangling := "APP-999999"
	parentCycA := "APP-000006"
	parentCycB := "APP-000005"

	create1 := "op-c1"
	create2 := "op-c2"
	create3 := "op-c3"
	create4 := "op-c4"
	create5 := "op-c5"
	create6 := "op-c6"
	create7 := "op-c7"
	title1A := "op-t1-a"
	title1B := "op-t1-b"
	blk21 := "op-blk-21"
	rel13 := "op-rel-13"

	t1A := "Alpha-Beta Root One"
	t1B := "Alpha-Beta Root Winning"

	seedOps := []crdt.Operation{
		{
			OpID: create1, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
			Author: "Alice", TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Root Ticket", Description: "Top level description", AcceptanceCriteria: "Quartz criteria", Priority: crdt.PriorityP1, State: crdt.StateOpen},
		},
		{
			OpID: create2, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1001}, WallTimeMS: 1001,
			Author: "ALICE", TicketID: "APP-000002", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Child Ticket", Description: "Obsidian detail", Priority: crdt.PriorityP0, State: crdt.StateOpen, Parent: &parentRoot},
		},
		{
			OpID: create3, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1002}, WallTimeMS: 1002,
			Author: "Bob", TicketID: "APP-000003", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Grandchild Leaf", Description: "Deferred leaf", Priority: crdt.PriorityP3, State: crdt.StateDeferred, Parent: &parentChild},
		},
		{
			OpID: create4, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1003}, WallTimeMS: 1003,
			Author: "Carol", TicketID: "APP-000004", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Dangling Parent Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen, Parent: &parentDangling},
		},
		{
			OpID: create5, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1004}, WallTimeMS: 1004,
			Author: "Dave", TicketID: "APP-000005", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Cycle Node A", Priority: crdt.PriorityP2, State: crdt.StateOpen, Parent: &parentCycA},
		},
		{
			OpID: create6, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1005}, WallTimeMS: 1005,
			Author: "Dave", TicketID: "APP-000006", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Cycle Node B", Priority: crdt.PriorityP4, State: crdt.StateClosed, Parent: &parentCycB},
		},
		{
			OpID: create7, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1006}, WallTimeMS: 1006,
			Author: "Eve", TicketID: "APP-000007", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Deleted Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		// Concurrent title edits on APP-000001 + labels (including mixed case & np-*)
		{
			OpID: title1A, CausalParent: &create1, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1010}, WallTimeMS: 1010,
			Author: "Alice", TicketID: "APP-000001", OpType: crdt.OpFieldUpdate,
			Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: &t1A},
		},
		{
			OpID: title1B, CausalParent: &create1, ReplicaID: "rep-2", HLC: crdt.HLC{PhysicalMS: 1011}, WallTimeMS: 1011,
			Author: "Bob", TicketID: "APP-000001", OpType: crdt.OpFieldUpdate,
			Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: &t1B},
		},
		{
			OpID: "op-l1", CausalParent: &create1, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1012}, WallTimeMS: 1012,
			Author: "Alice", TicketID: "APP-000001", OpType: crdt.OpLabelSet,
			Payload: crdt.Payload{LabelKey: "Area", LabelValue: "storage"},
		},
		{
			OpID: "op-l1-np", CausalParent: &create1, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1013}, WallTimeMS: 1013,
			Author: "Alice", TicketID: "APP-000001", OpType: crdt.OpLabelSet,
			Payload: crdt.Payload{LabelKey: "np-system", LabelValue: "auto"},
		},
		{
			OpID: "op-l2", CausalParent: &create2, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1014}, WallTimeMS: 1014,
			Author: "ALICE", TicketID: "APP-000002", OpType: crdt.OpLabelSet,
			Payload: crdt.Payload{LabelKey: "area", LabelValue: "cli"},
		},
		{
			OpID: "op-l3", CausalParent: &create3, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1015}, WallTimeMS: 1015,
			Author: "Bob", TicketID: "APP-000003", OpType: crdt.OpLabelSet,
			Payload: crdt.Payload{LabelKey: "AREA", LabelValue: "storage"},
		},
		{
			OpID: "op-l5", CausalParent: &create5, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1016}, WallTimeMS: 1016,
			Author: "Dave", TicketID: "APP-000005", OpType: crdt.OpLabelSet,
			Payload: crdt.Payload{LabelKey: "area", LabelValue: "cycle"},
		},
		// Relationships
		{
			OpID: blk21, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1020}, WallTimeMS: 1020,
			Author: "Alice", Endpoints: [2]string{"APP-000001", "APP-000002"}, OpType: crdt.OpBlockingSet,
			Payload: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
		},
		{
			OpID: rel13, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1021}, WallTimeMS: 1021,
			Author: "Alice", Endpoints: [2]string{"APP-000001", "APP-000003"}, OpType: crdt.OpRelatedSet,
			Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
		},
		// Comments (including equal-timestamp Ord tie-break and observed diverging title1A)
		{
			OpID: "op-cmt-1a", CausalParent: &create1, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1030, LogicalCounter: 0}, WallTimeMS: 1030,
			Author: "Alice", TicketID: "APP-000001", OpType: crdt.OpCommentAdd,
			Payload: crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Sapphire alpha-beta comment one", ObservedSlotOps: []string{title1A}},
		},
		{
			OpID: "op-cmt-1b", CausalParent: &create1, ReplicaID: "rep-2", HLC: crdt.HLC{PhysicalMS: 1030, LogicalCounter: 1}, WallTimeMS: 1030,
			Author: "Bob", TicketID: "APP-000001", OpType: crdt.OpCommentAdd,
			Payload: crdt.Payload{CommentID: "APP-000001-c000002", CommentBody: "Second equal-timestamp comment by Bob"},
		},
		{
			OpID: "op-cmt-3", CausalParent: &create3, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1031}, WallTimeMS: 1031,
			Author: "Carol", TicketID: "APP-000003", OpType: crdt.OpCommentAdd,
			Payload: crdt.Payload{CommentID: "APP-000003-c000001", CommentBody: "Sapphire comment on deferred leaf"},
		},
		{
			OpID: "op-cmt-7", CausalParent: &create7, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1032}, WallTimeMS: 1032,
			Author: "Eve", TicketID: "APP-000007", OpType: crdt.OpCommentAdd,
			Payload: crdt.Payload{CommentID: "APP-000007-c000001", CommentBody: "Sapphire comment on deleted ticket"},
		},
		// Branch dismiss on title1A and relationship blk21, and delete APP-000007
		{
			OpID: "op-dismiss-1a", CausalParent: &title1A, ReplicaID: "rep-2", HLC: crdt.HLC{PhysicalMS: 1040}, WallTimeMS: 1040,
			Author: "Bob", OpType: crdt.OpBranchDismiss,
		},
		{
			OpID: "op-dismiss-blk21", CausalParent: &blk21, ReplicaID: "rep-2", HLC: crdt.HLC{PhysicalMS: 1041}, WallTimeMS: 1041,
			Author: "Bob", OpType: crdt.OpBranchDismiss,
		},
		{
			OpID: "op-del-7", CausalParent: &create7, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1050}, WallTimeMS: 1050,
			Author: "Eve", TicketID: "APP-000007", OpType: crdt.OpTicketDelete,
			Payload: crdt.Payload{ObservedLeafOps: []string{"op-cmt-7"}},
		},
	}

	claim2 := core.ClaimRecord{
		TicketID:    "APP-000002",
		TokenDigest: core.HashClaimToken("APP-000002", "secret-2"),
		ClaimAuthor: "alice",
		ClaimedAtMS: 1060,
	}

	subjOpts := core.DiscoveryOptions{ExplicitWorkspace: subjDir, CWD: subj.RootDir}
	oracOpts := core.DiscoveryOptions{ExplicitWorkspace: oracDir, CWD: orac.RootDir}

	for name, pair := range map[string]struct {
		h    SplitHarness
		opts core.DiscoveryOptions
	}{"subject": {subj, subjOpts}, "oracle": {orac, oracOpts}} {
		if err := pair.h.Writer.OpenWrite(t.Context(), pair.opts, func(w core.WriteSession) error {
			if err := w.AppendOperations(seedOps, seedOps[len(seedOps)-1].HLC); err != nil {
				return err
			}
			return w.PutClaim(claim2)
		}); err != nil {
			t.Fatalf("given seed %s: %v", name, err)
		}
	}

	type snapshot struct {
		TicketsByID               map[string]core.StoredTicket
		HistoryActive             bool
		HistoryDeleted            bool
		HistoryMissing            bool
		QueryResults              map[string][]core.StoredTicket
		AncestorsChain            map[string]core.StoredTicket
		AncestorsDangle           map[string]core.StoredTicket
		AncestorsCycle            map[string]core.StoredTicket
		SubtreesDepth1            map[string]core.StoredTicket
		SubtreesDepth2Overlap     map[string]core.StoredTicket
		SubtreesAll               map[string]core.StoredTicket
		SubtreesCycle             map[string]core.StoredTicket
		Relationships             map[string]core.TicketRelationships
		ActiveGraph               core.ActiveGraph
		Labels                    map[string]map[string]string
		ListLabelsAll             []core.StoredLabelCount
		ListLabelsRoots           []core.StoredLabelCount
		ListLabelsWithAncestors   []core.StoredLabelCount
		ListLabelsLeaves          []core.StoredLabelCount
		ListLabelsWithDescendants []core.StoredLabelCount
		CommentFound              core.StoredComment
		CommentFoundOK            bool
		CommentDeletedOK          bool
		CommentMissingOK          bool
		LoadedComments            map[string][]core.StoredComment
		SearchComments            map[string][]core.StoredComment
		ClaimFound                core.ClaimRecord
		ClaimFoundOK              bool
		ClaimMissingOK            bool
		LoadedClaims              map[string]core.ClaimRecord
		AllClaims                 []core.ClaimRecord
		Tallies                   core.WorkspaceTallies
		OpsTicket1                []crdt.Operation
		OpsTicket2And3            []crdt.Operation
		OpsUnrelated              []crdt.Operation
	}

	capture := func(h SplitHarness, opts core.DiscoveryOptions) snapshot {
		var s snapshot
		err := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
			var rErr error
			if s.TicketsByID, rErr = r.GetTickets([]string{"APP-000001", "APP-000007", "APP-999999"}); rErr != nil {
				return rErr
			}
			if s.HistoryActive, rErr = r.HasTicketIDInHistory("APP-000001"); rErr != nil {
				return rErr
			}
			if s.HistoryDeleted, rErr = r.HasTicketIDInHistory("APP-000007"); rErr != nil {
				return rErr
			}
			if s.HistoryMissing, rErr = r.HasTicketIDInHistory("APP-999999"); rErr != nil {
				return rErr
			}

			queries := map[string]core.TicketQuery{
				"all":                  {},
				"state_open_deferred":  {States: []crdt.State{crdt.StateOpen, crdt.StateDeferred}},
				"priority_p0_p1":       {Priorities: []crdt.Priority{crdt.PriorityP0, crdt.PriorityP1}},
				"label_area_storage":   {Labels: []core.LabelPredicate{{KeyLower: "area", Value: new("storage")}}},
				"label_area_any":       {Labels: []core.LabelPredicate{{KeyLower: "area"}}},
				"label_np_and_area":    {Labels: []core.LabelPredicate{{KeyLower: "np-system", Value: new("auto")}, {KeyLower: "area", Value: new("storage")}}},
				"parent_root":          {ParentID: new("APP-000001")},
				"ancestors_none":       {Ancestors: core.PresenceNone},
				"ancestors_some":       {Ancestors: core.PresenceSome},
				"descendants_none":     {Descendants: core.PresenceNone},
				"descendants_some":     {Descendants: core.PresenceSome},
				"claimed_true":         {Claimed: new(true)},
				"claimed_false":        {Claimed: new(false)},
				"created_by_alice":     {CreatedByLower: new("alice")},
				"search_no_comments":   {SearchQuery: new("Sapphire"), IncludeComments: false},
				"search_with_comments": {SearchQuery: new("Sapphire"), IncludeComments: true},
				"search_hyphen_phrase": {SearchQuery: new("alpha-beta"), IncludeComments: false},
				"search_mixed_punct":   {SearchQuery: new("Quartz --- !!!"), IncludeComments: false},
				"search_punct_only":    {SearchQuery: new("--- !!!"), IncludeComments: true},
				"search_combined":      {States: []crdt.State{crdt.StateOpen}, SearchQuery: new("Obsidian"), Claimed: new(true)},
			}
			s.QueryResults = make(map[string][]core.StoredTicket, len(queries))
			for k, q := range queries {
				res, qErr := r.QueryTickets(q)
				if qErr != nil {
					return qErr
				}
				s.QueryResults[k] = res
			}

			if s.AncestorsChain, rErr = r.LoadAncestors([]string{"APP-000003"}); rErr != nil {
				return rErr
			}
			if s.AncestorsDangle, rErr = r.LoadAncestors([]string{"APP-000004"}); rErr != nil {
				return rErr
			}
			if s.AncestorsCycle, rErr = r.LoadAncestors([]string{"APP-000005"}); rErr != nil {
				return rErr
			}
			if s.SubtreesDepth1, rErr = r.LoadSubtrees([]string{"APP-000001"}, 1); rErr != nil {
				return rErr
			}
			if s.SubtreesDepth2Overlap, rErr = r.LoadSubtrees([]string{"APP-000001", "APP-000002"}, 2); rErr != nil {
				return rErr
			}
			if s.SubtreesAll, rErr = r.LoadSubtrees([]string{"APP-000001"}, 0); rErr != nil {
				return rErr
			}
			if s.SubtreesCycle, rErr = r.LoadSubtrees([]string{"APP-000005"}, 0); rErr != nil {
				return rErr
			}
			if s.Relationships, rErr = r.LoadRelationships([]string{"APP-000001", "APP-000002", "APP-000004"}); rErr != nil {
				return rErr
			}
			if s.ActiveGraph, rErr = r.LoadActiveGraph(); rErr != nil {
				return rErr
			}
			if s.Labels, rErr = r.LoadLabels([]string{"APP-000001", "APP-000002", "APP-000004"}); rErr != nil {
				return rErr
			}
			if s.ListLabelsAll, rErr = r.ListLabels(core.PresenceAny, core.PresenceAny); rErr != nil {
				return rErr
			}
			if s.ListLabelsRoots, rErr = r.ListLabels(core.PresenceNone, core.PresenceAny); rErr != nil {
				return rErr
			}
			if s.ListLabelsWithAncestors, rErr = r.ListLabels(core.PresenceSome, core.PresenceAny); rErr != nil {
				return rErr
			}
			if s.ListLabelsLeaves, rErr = r.ListLabels(core.PresenceAny, core.PresenceNone); rErr != nil {
				return rErr
			}
			if s.ListLabelsWithDescendants, rErr = r.ListLabels(core.PresenceAny, core.PresenceSome); rErr != nil {
				return rErr
			}
			if s.CommentFound, s.CommentFoundOK, rErr = r.GetComment("APP-000001-c000001"); rErr != nil {
				return rErr
			}
			if _, s.CommentDeletedOK, rErr = r.GetComment("APP-000007-c000001"); rErr != nil {
				return rErr
			}
			if _, s.CommentMissingOK, rErr = r.GetComment("APP-000001-c999999"); rErr != nil {
				return rErr
			}
			if s.LoadedComments, rErr = r.LoadComments([]string{"APP-000001", "APP-000002", "APP-000003"}); rErr != nil {
				return rErr
			}

			cmtQueries := map[string]core.CommentQuery{
				"all_sapphire":      {SearchQuery: "Sapphire"},
				"author_carol":      {SearchQuery: "Sapphire", CommentAuthorLower: new("carol")},
				"ticket_allow_1":    {SearchQuery: "Sapphire", TicketIDs: []string{"APP-000001"}},
				"ticket_allow_none": {SearchQuery: "Sapphire", TicketIDs: []string{}},
				"state_deferred":    {SearchQuery: "Sapphire", TicketFilter: core.TicketQuery{States: []crdt.State{crdt.StateDeferred}}},
				"label_np_system":   {SearchQuery: "Sapphire", TicketFilter: core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: "np-system"}}}},
				"punct_only":        {SearchQuery: "---"},
			}
			s.SearchComments = make(map[string][]core.StoredComment, len(cmtQueries))
			for k, cq := range cmtQueries {
				res, cErr := r.SearchComments(cq)
				if cErr != nil {
					return cErr
				}
				s.SearchComments[k] = res
			}

			if s.ClaimFound, s.ClaimFoundOK, rErr = r.GetClaim("APP-000002"); rErr != nil {
				return rErr
			}
			if _, s.ClaimMissingOK, rErr = r.GetClaim("APP-000001"); rErr != nil {
				return rErr
			}
			if s.LoadedClaims, rErr = r.LoadClaims([]string{"APP-000001", "APP-000002"}); rErr != nil {
				return rErr
			}
			if s.AllClaims, rErr = r.ListClaims(); rErr != nil {
				return rErr
			}
			if s.Tallies, rErr = r.ReadTallies(); rErr != nil {
				return rErr
			}
			if s.OpsTicket1, rErr = r.OperationsForTickets([]string{"APP-000001"}); rErr != nil {
				return rErr
			}
			if s.OpsTicket2And3, rErr = r.OperationsForTickets([]string{"APP-000002", "APP-000003"}); rErr != nil {
				return rErr
			}
			if s.OpsUnrelated, rErr = r.OperationsForTickets([]string{"APP-999999"}); rErr != nil {
				return rErr
			}
			return nil
		})
		if err != nil {
			t.Fatalf("capture OpenRead failed: %v", err)
		}
		return s
	}

	// When: capture the complete read-session snapshot from both subject and oracle.
	got := capture(subj, subjOpts)
	want := capture(orac, oracOpts)

	// Then: subject matches oracle identically on every single field, plus explicit sanity checks on
	// dangling-parent and parent_cycle semantics (NP-CMD-QUERY-001 item 4).
	if diff := cmp.Diff(want, got, cmpopts.EquateEmpty()); diff != "" {
		t.Fatalf("differential mismatch (-oracle +subject):\n%s", diff)
	}

	if !got.HistoryActive || !got.HistoryDeleted || got.HistoryMissing {
		t.Fatalf("unexpected HasTicketIDInHistory: active=%v deleted=%v missing=%v", got.HistoryActive, got.HistoryDeleted, got.HistoryMissing)
	}
	// Verify dangling parent APP-000004 is excluded from BOTH ancestors_none and ancestors_some.
	for _, key := range []string{"ancestors_none", "ancestors_some"} {
		for _, tk := range got.QueryResults[key] {
			if tk.TicketID == "APP-000004" {
				t.Fatalf("dangling-parent ticket APP-000004 must be excluded from %s", key)
			}
		}
	}
	// Verify parent_cycle members APP-000005 and APP-000006 appear in BOTH ancestors_some and descendants_some.
	for _, key := range []string{"ancestors_some", "descendants_some"} {
		var ids []string
		for _, tk := range got.QueryResults[key] {
			ids = append(ids, tk.TicketID)
		}
		found5, found6 := false, false
		for _, id := range ids {
			if id == "APP-000005" {
				found5 = true
			}
			if id == "APP-000006" {
				found6 = true
			}
		}
		if !found5 || !found6 {
			t.Fatalf("expected parent_cycle members APP-000005 and APP-000006 in %s, got %v", key, ids)
		}
	}
	if len(got.QueryResults["search_punct_only"]) != 0 || len(got.SearchComments["punct_only"]) != 0 {
		t.Fatalf("expected punctuation-only search queries to return empty results")
	}
	if got.Tallies.ByState[crdt.StateOpen] != (core.StateTally{Tickets: 4, Comments: 2}) ||
		got.Tallies.ByState[crdt.StateDeferred] != (core.StateTally{Tickets: 1, Comments: 1}) ||
		got.Tallies.ByState[crdt.StateClosed] != (core.StateTally{Tickets: 1, Comments: 0}) {
		t.Fatalf("unexpected tallies: %+v", got.Tallies)
	}
}
