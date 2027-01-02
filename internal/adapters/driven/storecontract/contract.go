package storecontract

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

type discoveredWorkspace struct {
	Path   string
	Prefix string
}

func discoverViaRead(t *testing.T, h SplitHarness, opts core.DiscoveryOptions) (discoveredWorkspace, error) {
	t.Helper()
	var loc discoveredWorkspace
	err := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		meta := r.Metadata()
		loc = discoveredWorkspace{Path: meta.Path, Prefix: meta.Prefix}
		return nil
	})
	return loc, err
}

func discoverForDoctorViaInspect(t *testing.T, h SplitHarness, opts core.DiscoveryOptions) (string, *core.StorageError, error) {
	t.Helper()
	var target string
	var unreadable *core.StorageError
	err := h.Inspector.InspectWorkspace(t.Context(), opts, func(rep core.IntegrityReport, _ core.ReadSession) error {
		target = rep.WorkspacePath
		unreadable = rep.OpenError
		return nil
	})
	return target, unreadable, err
}

func searchTicketIDs(r core.ReadSession, query string, includeComments bool) ([]string, error) {
	tickets, err := r.QueryTickets(core.TicketQuery{
		SearchQuery:     new(query),
		IncludeComments: includeComments,
	})
	if err != nil {
		return nil, err
	}
	out := make([]string, len(tickets))
	for i, tk := range tickets {
		out[i] = tk.TicketID
	}
	return out, nil
}

func searchCommentIDs(r core.ReadSession, query string) ([]string, error) {
	comments, err := r.SearchComments(core.CommentQuery{SearchQuery: query})
	if err != nil {
		return nil, err
	}
	out := make([]string, len(comments))
	for i, c := range comments {
		out[i] = c.CommentID
	}
	return out, nil
}

// Run executes the shared workspace storage contract suite against the split-port store
// produced by newHarness.
//
// Search contract note: both SQLite (FTS5 unicode61 with quoted whitespace-delimited
// terms) and the in-memory store match whitespace-separated query terms using AND
// semantics at token boundaries across a ticket's indexed fields (title, description,
// acceptance_criteria, author) or across a single comment's (body, author).
// One intentional difference remains outside the ASCII/basic-Unicode contract: SQLite
// FTS5's default unicode61 tokenizer folds diacritics, whereas the in-memory store
// compares lowercased Unicode letter/number tokens verbatim.
func Run(t *testing.T, newHarness func(t *testing.T) SplitHarness) {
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

	// InitWorkspace
	run("InitWorkspace_FreshDirectory_InitializesMetadataAndEmptyState", testInitFresh)
	run("InitWorkspace_ExistingEmptyNPDir_Succeeds", testInitExistingEmptyNPDir)
	run("InitWorkspace_AlreadyInitialized_ReturnsAlreadyExists", testInitDuplicate)
	run("InitWorkspace_MissingRootDir_ReturnsStorageIOError", testInitMissingRoot)
	run("InitWorkspace_WrongSaltLength_ReturnsStorageIOErrorAndCreatesNothing", testInitWrongSaltLength)
	run("InitWorkspace_LockedExistingWorkspace_ReturnsAlreadyExists", testInitLockedExisting)
	run("ResetAndUpgrade_WrongSaltLengthAndMissingWorkspace_ReportTheSaltLength", testResetAndUpgradeWrongSaltLength)

	// DiscoverWorkspace
	run("DiscoverWorkspace_ExplicitAbsoluteProjectDir_FindsWorkspace", testDiscoverExplicitAbsProject)
	run("DiscoverWorkspace_ExplicitAbsoluteNPDir_FindsWorkspace", testDiscoverExplicitAbsNP)
	run("DiscoverWorkspace_ExplicitRelativeProjectDir_ResolvesFromCWD", testDiscoverExplicitRelProject)
	run("DiscoverWorkspace_ExplicitRelativeNPDir_ResolvesFromCWD", testDiscoverExplicitRelNP)
	run("DiscoverWorkspace_ExplicitPrefixMatches_Succeeds", testDiscoverExplicitPrefixMatch)
	run("DiscoverWorkspace_ExplicitPrefixMismatch_ReturnsPrefixMismatch", testDiscoverExplicitPrefixMismatch)
	run("DiscoverWorkspace_ExplicitMissingPath_ReturnsNotFound", testDiscoverExplicitMissing)
	run("DiscoverWorkspace_ExplicitChildDirWithoutNP_DoesNotWalkUpward", testDiscoverExplicitDoesNotWalkUpward)
	run("DiscoverWorkspace_ParentWalkFromNestedDir_FindsAncestorWorkspace", testDiscoverWalkNested)
	run("DiscoverWorkspace_ParentWalkNoPrefix_FindsNearestWorkspace", testDiscoverWalkNearest)
	run("DiscoverWorkspace_ParentWalkWithExplicitPrefix_SkipsOtherPrefix", testDiscoverWalkExplicitPrefix)
	run("DiscoverWorkspace_ParentWalkWithInferredPrefix_SkipsOtherPrefix", testDiscoverWalkInferredPrefix)
	run("DiscoverWorkspace_ParentWalkExplicitPrefixConflictsWithIDPrefix_ReturnsPrefixMismatch", testDiscoverWalkExplicitOverridesInferred)
	run("DiscoverWorkspace_ParentWalkUnmatchedPrefix_ReturnsNotFound", testDiscoverWalkUnmatchedPrefix)
	run("DiscoverWorkspace_ParentWalkNoWorkspace_ReturnsNotFound", testDiscoverWalkMissing)

	// DiscoverForDoctor
	run("DiscoverForDoctor_ExplicitValidWorkspace_ReturnsPath", testDiscoverForDoctorExplicitValid)
	run("DiscoverForDoctor_ExplicitPrefixMismatch_ReturnsPrefixMismatch", testDiscoverForDoctorExplicitPrefixMismatch)
	run("DiscoverForDoctor_ExplicitMissing_ReturnsStorageIOError", testDiscoverForDoctorExplicitMissing)
	run("DiscoverForDoctor_ParentWalkSkipsOtherPrefix_ReturnsMatchingPath", testDiscoverForDoctorWalkPrefix)
	run("DiscoverForDoctor_ParentWalkMissing_ReturnsCWDAndStorageIOError", testDiscoverForDoctorWalkMissing)

	// Read, Write, AppendOperations, ReplaceAllOperations, Rollback
	run("AppendOperations_PersistsOrderHLCAndMaterializedData", testAppendOperations)
	run("AppendOperations_EmptySlice_LeavesStateAndHLCUnchanged", testAppendOperationsEmpty)
	run("AppendOperations_StoredOpID_ReturnsStorageIOErrorAndChangesNothing", testAppendStoredOpID)
	run("AppendOperations_OpIDRepeatedInBatch_ReturnsStorageIOErrorAndChangesNothing", testAppendRepeatedOpID)
	run("Operations_ChangedByTheCaller_StayUnchangedInTheStore", testOperationsIsolatedFromCallers)
	run("OperationsForTickets_ValidLog_SelectsByTheTicketsOfEachOperation", testOperationsForTicketsValidLog)
	run("OperationsForTickets_DismissalWithoutTarget_IsFoundByItsOwnOpID", testOperationsForTicketsUntargetedDismissal)
	run("OpenWrite_ReadsInsideTheCallback_SeeEarlierWrites", testOpenWriteReadsOwnWrites)
	run("ReplaceAllOperations_ReplacesOpsReplicaIDAndHLC", testReplaceAllOperations)
	run("ReplaceAllOperations_EmptySlice_ClearsOpsAndSearchIndex", testReplaceAllOperationsEmpty)
	run("ReplaceAllOperations_RepeatedOpID_ReturnsStorageIOErrorAndChangesNothing", testReplaceAllRepeatedOpID)
	run("Write_CallbackError_RollsBackOpsHLCAndClaims", testWriteRollbackOnError)
	run("OpenRead_MissingWorkspace_ReturnsNotFound", testReadMissingWorkspace)
	run("Read_CallbackCoreError_PropagatesUnchanged", testReadCallbackCoreError)

	// Claims
	run("Claims_PutAndList_ReturnsClaimsSortedByTicketID", testClaimsPutAndListSorted)
	run("Claims_PutExistingTicket_OverwritesClaim", testClaimsUpsert)
	run("Claims_DeleteExisting_RemovesOnlyTargetClaim", testClaimsDeleteExisting)
	run("Claims_DeleteAbsent_IsNoOp", testClaimsDeleteAbsent)
	run("Claims_ClearAll_RemovesEveryClaim", testClaimsClearAll)

	// ResetWorkspace
	run("ResetWorkspace_ClearsOpsClaimsSearchAndRotatesReplicaPreservingPrefix", testResetWorkspace)
	run("Reset_MissingWorkspace_ReturnsNotFound", testResetMissingWorkspace)

	// SearchTickets & SearchComments
	run("SearchTickets_MatchesTitleDescriptionAcceptanceCriteriaAndAuthor", testSearchTicketsAllFields)
	run("SearchTickets_IncludeCommentsFalse_ExcludesCommentOnlyMatches", testSearchTicketsExcludeComments)
	run("SearchTickets_IncludeCommentsTrue_IncludesCommentBodyAndAuthor", testSearchTicketsIncludeComments)
	run("SearchTickets_MultiWordQuery_MatchesNonAdjacentAndCrossFieldWords", testSearchTicketsMultiWord)
	run("SearchTickets_MultiWordQueryMissingTerm_DoesNotMatch", testSearchTicketsMultiWordMissingTerm)
	run("SearchTickets_HyphenatedPhrase_MatchesAdjacentTokensNotSeparated", testSearchTicketsHyphenatedPhrase)
	run("SearchTickets_PartialWordSubstring_DoesNotMatchToken", testSearchTicketsNoPartialWordMatch)
	run("SearchTickets_DeletedTicketAndComments_Excluded", testSearchTicketsDeletedExcluded)
	run("SearchTickets_UpdatedTitle_MatchesNewTextNotOld", testSearchTicketsUpdatedTitle)
	run("SearchTickets_WhitespaceOnlyQuery_ReturnsEmpty", testSearchTicketsWhitespaceOnly)
	run("SearchTickets_MixedWordAndPunctuationTerm_ConsistentAcrossStores", testSearchTicketsMixedPunctuation)
	run("SearchComments_MatchesBodyAndAuthorCaseInsensitively", testSearchCommentsBodyAndAuthor)
	run("SearchComments_MultiWordQuery_MatchesWithinSingleComment", testSearchCommentsMultiWord)
	run("SearchComments_DeletedTicket_ExcludesComments", testSearchCommentsDeletedExcluded)
	run("SearchComments_WhitespaceOnlyQuery_ReturnsEmpty", testSearchCommentsWhitespaceOnly)

	// InspectIntegrity & RebuildSearchIndex
	run("InspectIntegrity_CleanWorkspace_ReportsNoFailures", testInspectIntegrityClean)
	run("RebuildSearchIndex_CleanWorkspace_Succeeds", testRebuildSearchIndexClean)
	run("RepairSearchIndex_MissingWorkspace_ReturnsNotFound", testRebuildSearchIndexMissing)
	run("RepairClaims_IllegalAuthors_RemovesOnlyThoseClaims", testRepairClaimsIllegalAuthors)
	run("RepairClaims_MissingWorkspace_ReturnsNotFound", testRepairClaimsMissing)
}

func randomSalt(t *testing.T) []byte {
	t.Helper()
	b := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		t.Fatalf("generate salt: %v", err)
	}
	return b
}

func requireStorageFailureKind(t *testing.T, err error, want core.StorageFailureKind) {
	t.Helper()
	storageErr, ok := errors.AsType[*core.StorageError](err)
	if !ok || storageErr.Kind != want {
		t.Fatalf("expected a StorageError of kind %v, got %v", want, err)
	}
}

func initTestWorkspace(t *testing.T, h SplitHarness, dir, prefix, replicaID string) core.WorkspaceInfo {
	t.Helper()
	info, err := h.Manager.InitWorkspace(t.Context(), dir, prefix, replicaID, randomSalt(t))
	if err != nil {
		t.Fatalf("given InitWorkspace(%q, %q): %v", dir, prefix, err)
	}
	return info
}

func testInitFresh(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	salt := randomSalt(t)

	// When
	info, err := h.Manager.InitWorkspace(t.Context(), projDir, "APP", "rep-init-1", salt)
	var readMeta core.WorkspaceInfo
	var readOps []crdt.Operation
	var readClaims []core.ClaimRecord
	var readErr error
	if err == nil {
		readErr = h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			readMeta = r.Metadata()
			var rErr error
			readOps, rErr = r.AllOperations()
			if rErr != nil {
				return rErr
			}
			readClaims, rErr = r.ListClaims()
			return rErr
		})
	}

	// Then
	if err != nil {
		t.Fatalf("InitWorkspace failed: %v", err)
	}
	if readErr != nil {
		t.Fatalf("Read after init failed: %v", readErr)
	}
	wantInfo := core.WorkspaceInfo{
		Path:      filepath.Join(projDir, ".np"),
		Prefix:    "APP",
		ReplicaID: "rep-init-1",
		HLC:       crdt.HLC{},
	}
	if diff := cmp.Diff(wantInfo, info); diff != "" {
		t.Fatalf("InitWorkspace info mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantInfo, readMeta); diff != "" {
		t.Fatalf("Read metadata mismatch (-want +got):\n%s", diff)
	}
	if len(readOps) != 0 {
		t.Fatalf("expected 0 operations, got %d", len(readOps))
	}
	if len(readClaims) != 0 {
		t.Fatalf("expected 0 claims, got %d", len(readClaims))
	}
}

func testInitExistingEmptyNPDir(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	_ = h.MakeDir("proj/.np")

	// When
	info, err := h.Manager.InitWorkspace(t.Context(), projDir, "EMPTY", "rep-1", randomSalt(t))
	// Then
	if err != nil {
		t.Fatalf("InitWorkspace into existing empty .np/ failed: %v", err)
	}
	if info.Path != filepath.Join(projDir, ".np") || info.Prefix != "EMPTY" {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func testInitDuplicate(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	_ = initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	_, err := h.Manager.InitWorkspace(t.Context(), projDir, "APP", "rep-2", randomSalt(t))

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryAlreadyExists {
		t.Fatalf("expected CategoryAlreadyExists, got %v", err)
	}
}

func testInitMissingRoot(t *testing.T, h SplitHarness) {
	// Given
	missingDir := filepath.Join(h.RootDir, "does-not-exist")

	// When
	_, err := h.Manager.InitWorkspace(t.Context(), missingDir, "APP", "rep-1", randomSalt(t))

	// Then
	se, ok := errors.AsType[*core.StorageError](err)
	if !ok || se.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError, got %v", err)
	}
}

func testInitWrongSaltLength(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")

	for _, length := range []int{0, 31, 33} {
		// When
		_, initErr := h.Manager.InitWorkspace(t.Context(), projDir, "APP", "rep-1", make([]byte, length))
		_, discoverErr := discoverViaRead(t, h, core.DiscoveryOptions{ExplicitWorkspace: projDir})

		// Then
		requireStorageFailureKind(t, initErr, core.StorageIOError)
		coreErr, ok := errors.AsType[*core.Error](discoverErr)
		if !ok || coreErr.Category != core.CategoryNotFound {
			t.Fatalf("salt length %d: expected no workspace, got %v", length, discoverErr)
		}
	}
}

func testResetAndUpgradeWrongSaltLength(t *testing.T, h SplitHarness) {
	// Given: a path without a workspace, so that a wrong order of the checks reports not_found.
	opts := core.DiscoveryOptions{ExplicitWorkspace: h.MakeDir("missing"), CWD: h.RootDir}
	shortSalt := randomSalt(t)[:31]

	// When
	_, resetErr := h.Manager.Reset(t.Context(), opts, "rep-2", shortSalt)
	_, upgradeErr := h.Manager.Upgrade(t.Context(), opts, "rep-2", shortSalt, 0)

	// Then
	requireStorageFailureKind(t, resetErr, core.StorageIOError)
	requireStorageFailureKind(t, upgradeErr, core.StorageIOError)
}

func testInitLockedExisting(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	initTestWorkspace(t, h, projDir, "APP", "rep-1")
	h.HoldWriteLock(projDir)

	// When
	_, err := h.Manager.InitWorkspace(t.Context(), projDir, "APP", "rep-2", randomSalt(t))

	// Then
	coreErr, ok := errors.AsType[*core.Error](err)
	if !ok || coreErr.Category != core.CategoryAlreadyExists {
		t.Fatalf("expected CategoryAlreadyExists, got %v", err)
	}
}

func testDiscoverExplicitAbsProject(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	otherDir := h.MakeDir("other")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: projDir,
		CWD:               otherDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: info.Path, Prefix: "APP"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverExplicitAbsNP(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	otherDir := h.MakeDir("other")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: info.Path,
		CWD:               otherDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: info.Path, Prefix: "APP"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverExplicitRelProject(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	siblingDir := h.MakeDir("sibling")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: "../proj",
		CWD:               siblingDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: info.Path, Prefix: "APP"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverExplicitRelNP(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	siblingDir := h.MakeDir("sibling")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: "../proj/.np",
		CWD:               siblingDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: info.Path, Prefix: "APP"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverExplicitPrefixMatch(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: projDir,
		ExplicitPrefix:    "APP",
		CWD:               h.RootDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: info.Path, Prefix: "APP"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverExplicitPrefixMismatch(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	_ = initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	_, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: projDir,
		ExplicitPrefix:    "OTHER",
		CWD:               h.RootDir,
	})

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryPrefixMismatch {
		t.Fatalf("expected CategoryPrefixMismatch, got %v", err)
	}
	if ce.Context == nil || ce.Context.ExpectedPrefix != "OTHER" || ce.Context.ActualPrefix != "APP" {
		t.Fatalf("expected prefix mismatch context OTHER vs APP, got %+v", ce.Context)
	}
}

func testDiscoverExplicitMissing(t *testing.T, h SplitHarness) {
	// Given
	missingDir := filepath.Join(h.RootDir, "missing")

	// When
	_, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: missingDir,
		CWD:               h.RootDir,
	})

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound, got %v", err)
	}
}

func testDiscoverExplicitDoesNotWalkUpward(t *testing.T, h SplitHarness) {
	// Given: parent has an initialized workspace, child exists but has no .np/
	parentDir := h.MakeDir("parent")
	childDir := h.MakeDir("parent/child")
	_ = initTestWorkspace(t, h, parentDir, "APP", "rep-1")

	// When
	_, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: childDir,
		CWD:               childDir,
	})

	// Then: explicit --workspace inspects only childDir and does not walk upward (NP-FLAGS-003)
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound without upward walk, got %v", err)
	}
}

func testDiscoverWalkNested(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	nestedDir := h.MakeDir("proj/a/b/c")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		CWD: nestedDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: info.Path, Prefix: "APP"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverWalkNearest(t *testing.T, h SplitHarness) {
	// Given
	outerDir := h.MakeDir("outer")
	innerDir := h.MakeDir("outer/inner")
	deepDir := h.MakeDir("outer/inner/deep")
	_ = initTestWorkspace(t, h, outerDir, "OUT", "rep-out")
	innerInfo := initTestWorkspace(t, h, innerDir, "INN", "rep-inn")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		CWD: deepDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: innerInfo.Path, Prefix: "INN"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverWalkExplicitPrefix(t *testing.T, h SplitHarness) {
	// Given
	outerDir := h.MakeDir("outer")
	innerDir := h.MakeDir("outer/inner")
	deepDir := h.MakeDir("outer/inner/deep")
	outerInfo := initTestWorkspace(t, h, outerDir, "OUT", "rep-out")
	_ = initTestWorkspace(t, h, innerDir, "INN", "rep-inn")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitPrefix: "OUT",
		CWD:            deepDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: outerInfo.Path, Prefix: "OUT"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverWalkInferredPrefix(t *testing.T, h SplitHarness) {
	// Given
	outerDir := h.MakeDir("outer")
	innerDir := h.MakeDir("outer/inner")
	deepDir := h.MakeDir("outer/inner/deep")
	outerInfo := initTestWorkspace(t, h, outerDir, "OUT", "rep-out")
	_ = initTestWorkspace(t, h, innerDir, "INN", "rep-inn")

	// When
	loc, err := discoverViaRead(t, h, core.DiscoveryOptions{
		IDPrefixes: []string{"OUT"},
		CWD:        deepDir,
	})
	// Then
	if err != nil {
		t.Fatalf("DiscoverWorkspace failed: %v", err)
	}
	want := discoveredWorkspace{Path: outerInfo.Path, Prefix: "OUT"}
	if diff := cmp.Diff(want, loc); diff != "" {
		t.Fatalf("location mismatch (-want +got):\n%s", diff)
	}
}

func testDiscoverWalkExplicitOverridesInferred(t *testing.T, h SplitHarness) {
	// Given
	outerDir := h.MakeDir("outer")
	innerDir := h.MakeDir("outer/inner")
	deepDir := h.MakeDir("outer/inner/deep")
	_ = initTestWorkspace(t, h, outerDir, "OUT", "rep-out")
	_ = initTestWorkspace(t, h, innerDir, "INN", "rep-inn")

	// When: ExplicitPrefix conflicts with IDPrefixes during parent walk (NP-FLAGS-004).
	_, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitPrefix: "OUT",
		IDPrefixes:     []string{"INN"},
		CWD:            deepDir,
	})

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryPrefixMismatch {
		t.Fatalf("expected CategoryPrefixMismatch, got %v", err)
	}
}

func testDiscoverWalkUnmatchedPrefix(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	subDir := h.MakeDir("proj/sub")
	_ = initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	_, err := discoverViaRead(t, h, core.DiscoveryOptions{
		ExplicitPrefix: "NOPE",
		CWD:            subDir,
	})

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound, got %v", err)
	}
}

func testDiscoverWalkMissing(t *testing.T, h SplitHarness) {
	// Given
	emptyDir := h.MakeDir("empty/sub")

	// When
	_, err := discoverViaRead(t, h, core.DiscoveryOptions{
		CWD: emptyDir,
	})

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound, got %v", err)
	}
}

func testDiscoverForDoctorExplicitValid(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	target, unreadable, err := discoverForDoctorViaInspect(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: projDir,
		CWD:               h.RootDir,
	})

	// Then
	if err != nil || unreadable != nil {
		t.Fatalf("expected clean DiscoverForDoctor, got unreadable=%v err=%v", unreadable, err)
	}
	if target != info.Path {
		t.Fatalf("expected target %q, got %q", info.Path, target)
	}
}

func testDiscoverForDoctorExplicitPrefixMismatch(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	_ = initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	_, unreadable, err := discoverForDoctorViaInspect(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: projDir,
		ExplicitPrefix:    "OTHER",
		CWD:               h.RootDir,
	})

	// Then
	if unreadable != nil {
		t.Fatalf("expected nil unreadableErr, got %v", unreadable)
	}
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryPrefixMismatch {
		t.Fatalf("expected CategoryPrefixMismatch, got %v", err)
	}
}

func testDiscoverForDoctorExplicitMissing(t *testing.T, h SplitHarness) {
	// Given
	missingDir := filepath.Join(h.RootDir, "missing")

	// When
	target, unreadable, err := discoverForDoctorViaInspect(t, h, core.DiscoveryOptions{
		ExplicitWorkspace: missingDir,
		CWD:               h.RootDir,
	})
	// Then
	if err != nil {
		t.Fatalf("expected nil fatal err, got %v", err)
	}
	if target != filepath.Join(missingDir, ".np") {
		t.Fatalf("expected target %q, got %q", filepath.Join(missingDir, ".np"), target)
	}
	if unreadable == nil || unreadable.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError unreadableErr, got %v", unreadable)
	}
}

func testDiscoverForDoctorWalkPrefix(t *testing.T, h SplitHarness) {
	// Given
	outerDir := h.MakeDir("outer")
	innerDir := h.MakeDir("outer/inner")
	deepDir := h.MakeDir("outer/inner/deep")
	outerInfo := initTestWorkspace(t, h, outerDir, "OUT", "rep-out")
	_ = initTestWorkspace(t, h, innerDir, "INN", "rep-inn")

	// When
	target, unreadable, err := discoverForDoctorViaInspect(t, h, core.DiscoveryOptions{
		ExplicitPrefix: "OUT",
		CWD:            deepDir,
	})

	// Then
	if err != nil || unreadable != nil {
		t.Fatalf("expected clean DiscoverForDoctor, got unreadable=%v err=%v", unreadable, err)
	}
	if target != outerInfo.Path {
		t.Fatalf("expected target %q, got %q", outerInfo.Path, target)
	}
}

func testDiscoverForDoctorWalkMissing(t *testing.T, h SplitHarness) {
	// Given
	emptyDir := h.MakeDir("empty/sub")

	// When
	target, unreadable, err := discoverForDoctorViaInspect(t, h, core.DiscoveryOptions{
		CWD: emptyDir,
	})
	// Then
	if err != nil {
		t.Fatalf("expected nil fatal err, got %v", err)
	}
	if target != emptyDir {
		t.Fatalf("expected target %q, got %q", emptyDir, target)
	}
	if unreadable == nil || unreadable.Kind != core.StorageIOError {
		t.Fatalf("expected StorageIOError unreadableErr, got %v", unreadable)
	}
}

func testAppendOperations(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	op1 := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload: crdt.Payload{
			Title:              "Parent ticket",
			Description:        "Initial description",
			AcceptanceCriteria: "Must pass",
			Priority:           crdt.PriorityP1,
			State:              crdt.StateOpen,
		},
	}
	op2 := crdt.Operation{
		OpID:         "op-2",
		ReplicaID:    "rep-1",
		HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
		WallTimeMS:   1000,
		Author:       "alice",
		TicketID:     "APP-000001",
		OpType:       crdt.OpLabelSet,
		CausalParent: new("op-1"),
		Payload:      crdt.Payload{LabelKey: "area", LabelValue: "storage"},
	}
	op3 := crdt.Operation{
		OpID:       "op-3",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 2000, LogicalCounter: 0},
		WallTimeMS: 2000,
		Author:     "bob",
		TicketID:   "APP-000002",
		OpType:     crdt.OpTicketCreate,
		Payload: crdt.Payload{
			Title:    "Child ticket",
			Priority: crdt.PriorityP2,
			State:    crdt.StateOpen,
			Parent:   new("APP-000001"),
		},
	}
	op4 := crdt.Operation{
		OpID:       "op-4",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 2000, LogicalCounter: 1},
		WallTimeMS: 2000,
		Author:     "bob",
		Endpoints:  [2]string{"APP-000001", "APP-000002"},
		OpType:     crdt.OpBlockingSet,
		Payload:    crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
	}
	op5 := crdt.Operation{
		OpID:       "op-5",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 2000, LogicalCounter: 2},
		WallTimeMS: 2000,
		Author:     "bob",
		Endpoints:  [2]string{"APP-000001", "APP-000002"},
		OpType:     crdt.OpRelatedSet,
		Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
	}
	op6 := crdt.Operation{
		OpID:         "op-6",
		ReplicaID:    "rep-1",
		HLC:          crdt.HLC{PhysicalMS: 2000, LogicalCounter: 3},
		WallTimeMS:   2000,
		Author:       "carol",
		TicketID:     "APP-000002",
		OpType:       crdt.OpCommentAdd,
		CausalParent: new("op-3"),
		Payload:      crdt.Payload{CommentID: "APP-000002-c000001", CommentBody: "Looks solid"},
	}

	// When
	err1 := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{op1, op2}, op2.HLC)
	})
	err2 := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{op3, op4, op5, op6}, op6.HLC)
	})
	var gotMeta core.WorkspaceInfo
	var gotOps []crdt.Operation
	var gotTicketHits, gotCommentHits []string
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		gotMeta = r.Metadata()
		var rErr error
		gotOps, rErr = r.AllOperations()
		if rErr != nil {
			return rErr
		}
		gotTicketHits, rErr = searchTicketIDs(r, "Child", false)
		if rErr != nil {
			return rErr
		}
		gotCommentHits, rErr = searchCommentIDs(r, "solid")
		return rErr
	})
	var integrity core.IntegrityReport
	inspectErr := h.Inspector.InspectWorkspace(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(rep core.IntegrityReport, _ core.ReadSession) error {
		integrity = rep
		return nil
	})

	// Then
	if err1 != nil || err2 != nil || readErr != nil || inspectErr != nil {
		t.Fatalf("unexpected errors: err1=%v err2=%v readErr=%v inspectErr=%v", err1, err2, readErr, inspectErr)
	}
	if diff := cmp.Diff(op6.HLC, gotMeta.HLC); diff != "" {
		t.Fatalf("HLC mismatch (-want +got):\n%s", diff)
	}
	wantOps := []crdt.Operation{op1, op2, op3, op4, op5, op6}
	if diff := cmp.Diff(wantOps, gotOps, cmpopts.EquateEmpty()); diff != "" {
		t.Fatalf("operations mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"APP-000002"}, gotTicketHits); diff != "" {
		t.Fatalf("materialized ticket search mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"APP-000002-c000001"}, gotCommentHits); diff != "" {
		t.Fatalf("materialized comment search mismatch (-want +got):\n%s", diff)
	}
	if !cmp.Equal(core.IntegrityReport{WorkspacePath: integrity.WorkspacePath}, integrity) {
		t.Fatalf("expected clean integrity after materialized writes, got %+v", integrity)
	}
}

func testAppendOperationsEmpty(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	initialHLC := crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2}
	op1 := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        initialHLC,
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Seed", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{op1}, initialHLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(nil, crdt.HLC{PhysicalMS: 9999, LogicalCounter: 9})
	})
	var gotMeta core.WorkspaceInfo
	var gotOps []crdt.Operation
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		gotMeta = r.Metadata()
		var rErr error
		gotOps, rErr = r.AllOperations()
		return rErr
	})

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: writeErr=%v readErr=%v", writeErr, readErr)
	}
	if diff := cmp.Diff(initialHLC, gotMeta.HLC); diff != "" {
		t.Fatalf("expected HLC unchanged on empty append (-want +got):\n%s", diff)
	}
	if len(gotOps) != 1 || gotOps[0].OpID != "op-1" {
		t.Fatalf("expected original op unchanged, got %+v", gotOps)
	}
}

func testAppendStoredOpID(t *testing.T, h SplitHarness) {
	// Given: one stored operation, and a batch that uses its op_id for another ticket
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	stored := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Stored", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}
	if err := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{stored}, stored.HLC)
	}); err != nil {
		t.Fatalf("given stored operation: %v", err)
	}
	duplicate := stored
	duplicate.HLC = crdt.HLC{PhysicalMS: 2000}
	duplicate.TicketID = "APP-000002"

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{duplicate}, duplicate.HLC)
	})
	var gotHLC crdt.HLC
	var gotOps []crdt.Operation
	readErr := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		gotHLC = r.Metadata().HLC
		var err error
		gotOps, err = r.AllOperations()
		return err
	})

	// Then
	requireStorageFailureKind(t, writeErr, core.StorageIOError)
	if readErr != nil {
		t.Fatalf("OpenRead: %v", readErr)
	}
	if gotHLC != stored.HLC {
		t.Errorf("expected HLC %+v, got %+v", stored.HLC, gotHLC)
	}
	if diff := cmp.Diff([]crdt.Operation{stored}, gotOps, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("operations mismatch (-want +got):\n%s", diff)
	}
}

func testAppendRepeatedOpID(t *testing.T, h SplitHarness) {
	// Given: a batch whose two operations have the same op_id
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	first := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "First", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	second := first
	second.HLC = crdt.HLC{PhysicalMS: 2000}
	second.TicketID = "APP-000002"
	opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{first, second}, second.HLC)
	})
	var gotHLC crdt.HLC
	var gotOps []crdt.Operation
	readErr := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		gotHLC = r.Metadata().HLC
		var err error
		gotOps, err = r.AllOperations()
		return err
	})

	// Then
	requireStorageFailureKind(t, writeErr, core.StorageIOError)
	if readErr != nil {
		t.Fatalf("OpenRead: %v", readErr)
	}
	if gotHLC != (crdt.HLC{}) || len(gotOps) != 0 {
		t.Errorf("expected an unchanged empty workspace, got HLC %+v and operations %+v", gotHLC, gotOps)
	}
}

// operationIDsByRequest appends ops to a new workspace and returns the IDs of the
// operations that OperationsForTickets selects for each request.
func operationIDsByRequest(t *testing.T, h SplitHarness, ops []crdt.Operation, requests map[string][]string) map[string][]string {
	t.Helper()
	info := initTestWorkspace(t, h, h.MakeDir("proj"), "APP", "rep-1")
	opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}
	if err := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.AppendOperations(ops, crdt.HLC{PhysicalMS: 2000})
	}); err != nil {
		t.Fatalf("append operations: %v", err)
	}
	got := make(map[string][]string)
	if err := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		for name, ticketIDs := range requests {
			selected, err := r.OperationsForTickets(ticketIDs)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			got[name] = []string{}
			for _, op := range selected {
				got[name] = append(got[name], op.OpID)
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("read operations: %v", err)
	}
	return got
}

func testOperationsForTicketsValidLog(t *testing.T, h SplitHarness) {
	// Given: two related tickets, and a dismissed update of the first
	ops := []crdt.Operation{
		{
			OpID: "create-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
			Author: "alice", TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID: "create-2", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1001}, WallTimeMS: 1001,
			Author: "alice", TicketID: "APP-000002", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Two", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID: "update-1", CausalParent: new("create-1"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1002}, WallTimeMS: 1002,
			Author: "alice", TicketID: "APP-000001", OpType: crdt.OpFieldUpdate,
			Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Changed")},
		},
		{
			OpID: "relate", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1003}, WallTimeMS: 1003,
			Author: "alice", Endpoints: [2]string{"APP-000001", "APP-000002"}, OpType: crdt.OpRelatedSet,
			Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
		},
		{
			OpID: "dismiss", CausalParent: new("update-1"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1004}, WallTimeMS: 1004,
			Author: "alice", OpType: crdt.OpBranchDismiss,
		},
	}

	// When
	got := operationIDsByRequest(t, h, ops, map[string][]string{
		"first ticket":              {"APP-000001"},
		"second ticket":             {"APP-000002"},
		"empty ID":                  {""},
		"empty ID beside a ticket":  {"APP-000001", ""},
		"op ID of a used dismissal": {"dismiss"},
	})

	// Then
	want := map[string][]string{
		"first ticket":              {"create-1", "update-1", "relate", "dismiss"},
		"second ticket":             {"create-2", "relate"},
		"empty ID":                  {},
		"empty ID beside a ticket":  {"create-1", "update-1", "relate", "dismiss"},
		"op ID of a used dismissal": {},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("selected operations mismatch (-want +got):\n%s", diff)
	}
}

func testOperationsForTicketsUntargetedDismissal(t *testing.T, h SplitHarness) {
	// Given: a log that validation rejects, because three dismissals have no operation to dismiss
	ops := []crdt.Operation{
		{
			OpID: "create-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
			Author: "alice", TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID: "dismiss", CausalParent: new("create-1"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1001}, WallTimeMS: 1001,
			Author: "alice", OpType: crdt.OpBranchDismiss,
		},
		{
			OpID: "dismiss-absent", CausalParent: new("absent"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1002}, WallTimeMS: 1002,
			Author: "alice", OpType: crdt.OpBranchDismiss,
		},
		{
			OpID: "dismiss-nothing", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1003}, WallTimeMS: 1003,
			Author: "alice", OpType: crdt.OpBranchDismiss,
		},
		{
			OpID: "dismiss-dismissal", CausalParent: new("dismiss"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1004}, WallTimeMS: 1004,
			Author: "alice", OpType: crdt.OpBranchDismiss,
		},
	}

	// When
	got := operationIDsByRequest(t, h, ops, map[string][]string{
		"ticket":              {"APP-000001"},
		"empty ID":            {""},
		"target is absent":    {"dismiss-absent"},
		"no causal parent":    {"dismiss-nothing"},
		"target is dismissal": {"dismiss-dismissal"},
	})

	// Then
	want := map[string][]string{
		"ticket":              {"create-1", "dismiss"},
		"empty ID":            {},
		"target is absent":    {"dismiss-absent"},
		"no causal parent":    {"dismiss-nothing"},
		"target is dismissal": {"dismiss-dismissal"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("selected operations mismatch (-want +got):\n%s", diff)
	}
}

func testOperationsIsolatedFromCallers(t *testing.T, h SplitHarness) {
	// Given: operations that between them fill every pointer and slice field, and one
	// workspace for each method that stores operations
	newOperations := func() []crdt.Operation {
		return []crdt.Operation{
			{
				OpID: "op-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000, Author: "alice",
				TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Parent", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID: "op-2", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 2000}, WallTimeMS: 2000, Author: "alice",
				TicketID: "APP-000002", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Child", Priority: crdt.PriorityP2, State: crdt.StateOpen, Parent: new("APP-000001")},
			},
			{
				OpID: "op-3", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000, Author: "alice",
				TicketID: "APP-000002", OpType: crdt.OpFieldUpdate, CausalParent: new("op-2"),
				Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Renamed child")},
			},
			{
				OpID: "op-4", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 4000}, WallTimeMS: 4000, Author: "alice",
				TicketID: "APP-000002", OpType: crdt.OpCommentAdd, CausalParent: new("op-2"),
				Payload: crdt.Payload{CommentID: "APP-000002-c000001", CommentBody: "Note", ObservedSlotOps: []string{"op-3"}},
			},
			{
				OpID: "op-5", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 5000}, WallTimeMS: 5000, Author: "alice",
				TicketID: "APP-000001", OpType: crdt.OpTicketDelete, CausalParent: new("op-1"),
				Payload: crdt.Payload{ObservedLeafOps: []string{"op-1"}},
			},
		}
	}
	overwrite := func(ops []crdt.Operation) {
		for _, op := range ops {
			for _, field := range []*string{op.CausalParent, op.Payload.Parent, op.Payload.FieldValue} {
				if field != nil {
					*field = "overwritten"
				}
			}
			for _, ids := range [][]string{op.Payload.ObservedLeafOps, op.Payload.ObservedSlotOps} {
				for i := range ids {
					ids[i] = "overwritten"
				}
			}
		}
	}
	for method, store := range map[string]func(w core.WriteSession, ops []crdt.Operation) error{
		"AppendOperations": func(w core.WriteSession, ops []crdt.Operation) error {
			return w.AppendOperations(ops, ops[len(ops)-1].HLC)
		},
		"ReplaceAllOperations": func(w core.WriteSession, ops []crdt.Operation) error {
			return w.ReplaceAllOperations(ops, "rep-1", ops[len(ops)-1].HLC)
		},
	} {
		info := initTestWorkspace(t, h, h.MakeDir(method), "APP", "rep-1")
		opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}

		// When: the caller overwrites what it stored and what each session returned
		writeErr := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
			stored := newOperations()
			if err := store(w, stored); err != nil {
				return err
			}
			overwrite(stored)
			read, readErr := w.AllOperations()
			overwrite(read)
			selected, selectErr := w.OperationsForTickets([]string{"APP-000001", "APP-000002"})
			overwrite(selected)
			return errors.Join(readErr, selectErr)
		})
		firstReadErr := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
			read, err := r.AllOperations()
			overwrite(read)
			return err
		})
		var got []crdt.Operation
		secondReadErr := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
			var err error
			got, err = r.AllOperations()
			return err
		})

		// Then
		if writeErr != nil || firstReadErr != nil || secondReadErr != nil {
			t.Fatalf("%s: unexpected errors: write=%v firstRead=%v secondRead=%v", method, writeErr, firstReadErr, secondReadErr)
		}
		if diff := cmp.Diff(newOperations(), got, cmpopts.EquateEmpty()); diff != "" {
			t.Fatalf("%s: operations mismatch (-want +got):\n%s", method, diff)
		}
	}
}

func testOpenWriteReadsOwnWrites(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	created := []crdt.Operation{
		{
			OpID: "op-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000, Author: "alice",
			TicketID: "APP-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Draft", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID: "op-2", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 2000}, WallTimeMS: 2000, Author: "alice",
			TicketID: "APP-000002", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Blocked", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID: "op-3", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000, Author: "alice",
			TicketID: "APP-000001", OpType: crdt.OpLabelSet, CausalParent: new("op-1"),
			Payload: crdt.Payload{LabelKey: "area", LabelValue: "storage"},
		},
		{
			OpID: "op-4", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 4000}, WallTimeMS: 4000, Author: "alice",
			Endpoints: [2]string{"APP-000001", "APP-000002"}, OpType: crdt.OpBlockingSet,
			Payload: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
		},
		{
			OpID: "op-5", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 5000}, WallTimeMS: 5000, Author: "alice",
			TicketID: "APP-000001", OpType: crdt.OpCommentAdd, CausalParent: new("op-1"),
			Payload: crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Looks solid"},
		},
	}
	renamed := crdt.Operation{
		OpID: "op-6", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 6000}, WallTimeMS: 6000, Author: "alice",
		TicketID: "APP-000001", OpType: crdt.OpFieldUpdate, CausalParent: new("op-1"),
		Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Final")},
	}
	claim := core.ClaimRecord{
		TicketID:    "APP-000001",
		TokenDigest: core.HashClaimToken("APP-000001", "token"),
		ClaimAuthor: "alice",
		ClaimedAtMS: 7000,
	}

	// observation is what one read of the open session returned.
	type observation struct {
		HLC       crdt.HLC
		OpIDs     []string
		Title     string
		DraftHits []string
		FinalHits []string
		Labels    map[string]string
		Blocks    []string
		Comments  int
		Open      core.StateTally
		Claims    []core.ClaimRecord
	}
	observe := func(r core.ReadSession) (observation, error) {
		got := observation{HLC: r.Metadata().HLC}
		ops, opsErr := r.AllOperations()
		for _, op := range ops {
			got.OpIDs = append(got.OpIDs, op.OpID)
		}
		tickets, ticketsErr := r.GetTickets([]string{"APP-000001"})
		got.Title = tickets["APP-000001"].Title
		var draftErr, finalErr, claimsErr error
		got.DraftHits, draftErr = searchTicketIDs(r, "Draft", false)
		got.FinalHits, finalErr = searchTicketIDs(r, "Final", false)
		labels, labelsErr := r.LoadLabels([]string{"APP-000001"})
		got.Labels = labels["APP-000001"]
		relationships, relationshipsErr := r.LoadRelationships([]string{"APP-000001"})
		got.Blocks = relationships["APP-000001"].Blocks
		comments, commentsErr := r.LoadComments([]string{"APP-000001"})
		got.Comments = len(comments["APP-000001"])
		tallies, talliesErr := r.ReadTallies()
		got.Open = tallies.ByState[crdt.StateOpen]
		got.Claims, claimsErr = r.ListClaims()
		return got, errors.Join(opsErr, ticketsErr, draftErr, finalErr, labelsErr, relationshipsErr, commentsErr, talliesErr, claimsErr)
	}

	// When: one callback reads after creating tickets, and again after a rename and a claim
	var afterCreate, afterRename observation
	err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.AppendOperations(created, created[len(created)-1].HLC); err != nil {
			return err
		}
		var err error
		if afterCreate, err = observe(w); err != nil {
			return err
		}
		if err := w.AppendOperations([]crdt.Operation{renamed}, renamed.HLC); err != nil {
			return err
		}
		if err := w.PutClaim(claim); err != nil {
			return err
		}
		afterRename, err = observe(w)
		return err
	})
	// Then
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	wantAfterCreate := observation{
		HLC:       crdt.HLC{PhysicalMS: 5000},
		OpIDs:     []string{"op-1", "op-2", "op-3", "op-4", "op-5"},
		Title:     "Draft",
		DraftHits: []string{"APP-000001"},
		Labels:    map[string]string{"area": "storage"},
		Blocks:    []string{"APP-000002"},
		Comments:  1,
		Open:      core.StateTally{Tickets: 2, Comments: 1},
	}
	wantAfterRename := observation{
		HLC:       crdt.HLC{PhysicalMS: 6000},
		OpIDs:     []string{"op-1", "op-2", "op-3", "op-4", "op-5", "op-6"},
		Title:     "Final",
		FinalHits: []string{"APP-000001"},
		Labels:    map[string]string{"area": "storage"},
		Blocks:    []string{"APP-000002"},
		Comments:  1,
		Open:      core.StateTally{Tickets: 2, Comments: 1},
		Claims:    []core.ClaimRecord{claim},
	}
	if diff := cmp.Diff(wantAfterCreate, afterCreate, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("first read mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantAfterRename, afterRename, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("second read mismatch (-want +got):\n%s", diff)
	}
}

func testReplaceAllOperations(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-old")
	oldOp := crdt.Operation{
		OpID:       "op-old",
		ReplicaID:  "rep-old",
		HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Legacy alpha", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{oldOp}, oldOp.HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	newOp := crdt.Operation{
		OpID:       "op-new",
		ReplicaID:  "rep-new",
		HLC:        crdt.HLC{PhysicalMS: 5000, LogicalCounter: 3},
		WallTimeMS: 5000,
		Author:     "bob",
		TicketID:   "APP-000002",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Restored omega", Priority: crdt.PriorityP0, State: crdt.StateOpen},
	}

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.ReplaceAllOperations([]crdt.Operation{newOp}, "rep-new", newOp.HLC)
	})
	var gotMeta core.WorkspaceInfo
	var gotOps []crdt.Operation
	var oldHits, newHits []string
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		gotMeta = r.Metadata()
		var rErr error
		gotOps, rErr = r.AllOperations()
		if rErr != nil {
			return rErr
		}
		oldHits, rErr = searchTicketIDs(r, "Legacy", false)
		if rErr != nil {
			return rErr
		}
		newHits, rErr = searchTicketIDs(r, "omega", false)
		return rErr
	})

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: writeErr=%v readErr=%v", writeErr, readErr)
	}
	wantMeta := core.WorkspaceInfo{
		Path:      info.Path,
		Prefix:    "APP",
		ReplicaID: "rep-new",
		HLC:       newOp.HLC,
	}
	if diff := cmp.Diff(wantMeta, gotMeta); diff != "" {
		t.Fatalf("metadata mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]crdt.Operation{newOp}, gotOps, cmpopts.EquateEmpty()); diff != "" {
		t.Fatalf("operations mismatch (-want +got):\n%s", diff)
	}
	if len(oldHits) != 0 {
		t.Fatalf("expected old ticket removed from search, got %v", oldHits)
	}
	if diff := cmp.Diff([]string{"APP-000002"}, newHits); diff != "" {
		t.Fatalf("new search hits mismatch (-want +got):\n%s", diff)
	}
}

func testReplaceAllOperationsEmpty(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	op1 := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Will disappear", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{op1}, op1.HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.ReplaceAllOperations(nil, "rep-empty", crdt.HLC{})
	})
	var gotMeta core.WorkspaceInfo
	var gotOps []crdt.Operation
	var hits []string
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		gotMeta = r.Metadata()
		var rErr error
		gotOps, rErr = r.AllOperations()
		if rErr != nil {
			return rErr
		}
		hits, rErr = searchTicketIDs(r, "disappear", false)
		return rErr
	})

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: writeErr=%v readErr=%v", writeErr, readErr)
	}
	if gotMeta.ReplicaID != "rep-empty" || gotMeta.HLC != (crdt.HLC{}) {
		t.Fatalf("unexpected metadata: %+v", gotMeta)
	}
	if len(gotOps) != 0 || len(hits) != 0 {
		t.Fatalf("expected empty ops and hits, got ops=%v hits=%v", gotOps, hits)
	}
}

func testReplaceAllRepeatedOpID(t *testing.T, h SplitHarness) {
	// Given: one stored operation, and a replacement log whose two operations have the same op_id
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	stored := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Stored", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}
	if err := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{stored}, stored.HLC)
	}); err != nil {
		t.Fatalf("given stored operation: %v", err)
	}
	first := stored
	first.OpID = "op-2"
	first.TicketID = "APP-000002"
	second := first
	second.TicketID = "APP-000003"

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.ReplaceAllOperations([]crdt.Operation{first, second}, "rep-2", crdt.HLC{PhysicalMS: 2000})
	})
	var gotInfo core.WorkspaceInfo
	var gotOps []crdt.Operation
	readErr := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		gotInfo = r.Metadata()
		var err error
		gotOps, err = r.AllOperations()
		return err
	})

	// Then
	requireStorageFailureKind(t, writeErr, core.StorageIOError)
	if readErr != nil {
		t.Fatalf("OpenRead: %v", readErr)
	}
	if gotInfo.ReplicaID != "rep-1" || gotInfo.HLC != stored.HLC {
		t.Errorf("expected replica rep-1 at HLC %+v, got %+v", stored.HLC, gotInfo)
	}
	if diff := cmp.Diff([]crdt.Operation{stored}, gotOps, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("operations mismatch (-want +got):\n%s", diff)
	}
}

func testWriteRollbackOnError(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	initialOp := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Original", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	initialClaim := core.ClaimRecord{
		TicketID:    "APP-000001",
		TokenDigest: core.HashClaimToken("APP-000001", "tok-1"),
		ClaimAuthor: "alice",
		ClaimedAtMS: 1000,
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.AppendOperations([]crdt.Operation{initialOp}, initialOp.HLC); err != nil {
			return err
		}
		return w.PutClaim(initialClaim)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	abortedOp := crdt.Operation{
		OpID:       "op-2",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 2000, LogicalCounter: 0},
		WallTimeMS: 2000,
		Author:     "bob",
		TicketID:   "APP-000002",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Aborted", Priority: crdt.PriorityP1, State: crdt.StateOpen},
	}
	abortErr := core.NewError(core.CategoryClaimConflict, "aborted", "Aborted", "intentional rollback")

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.AppendOperations([]crdt.Operation{abortedOp}, abortedOp.HLC); err != nil {
			return err
		}
		if err := w.DeleteClaim("APP-000001"); err != nil {
			return err
		}
		if err := w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000002",
			TokenDigest: core.HashClaimToken("APP-000002", "tok-2"),
			ClaimAuthor: "bob",
			ClaimedAtMS: 2000,
		}); err != nil {
			return err
		}
		return abortErr
	})
	var gotMeta core.WorkspaceInfo
	var gotOps []crdt.Operation
	var gotClaims []core.ClaimRecord
	var abortedHits []string
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		gotMeta = r.Metadata()
		var rErr error
		gotOps, rErr = r.AllOperations()
		if rErr != nil {
			return rErr
		}
		gotClaims, rErr = r.ListClaims()
		if rErr != nil {
			return rErr
		}
		abortedHits, rErr = searchTicketIDs(r, "Aborted", false)
		return rErr
	})

	// Then
	if !errors.Is(writeErr, abortErr) {
		t.Fatalf("expected abortErr, got %v", writeErr)
	}
	if readErr != nil {
		t.Fatalf("Read after rollback failed: %v", readErr)
	}
	if diff := cmp.Diff(initialOp.HLC, gotMeta.HLC); diff != "" {
		t.Fatalf("expected HLC rolled back (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]crdt.Operation{initialOp}, gotOps, cmpopts.EquateEmpty()); diff != "" {
		t.Fatalf("expected ops rolled back (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]core.ClaimRecord{initialClaim}, gotClaims); diff != "" {
		t.Fatalf("expected claims rolled back (-want +got):\n%s", diff)
	}
	if len(abortedHits) != 0 {
		t.Fatalf("expected aborted ticket absent from search, got %v", abortedHits)
	}
}

func testReadMissingWorkspace(t *testing.T, h SplitHarness) {
	// Given
	missingPath := filepath.Join(h.RootDir, "missing", ".np")

	// When
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: missingPath}, func(core.ReadSession) error { return nil })

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound, got %v", err)
	}
}

func testReadCallbackCoreError(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	wantErr := core.NewError(core.CategoryNotFound, "ticket_not_found", "Not found", "missing")

	// When
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.ReadSession) error {
		return wantErr
	})

	// Then
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected wantErr, got %v", err)
	}
}

func testClaimsPutAndListSorted(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	claimZ := core.ClaimRecord{
		TicketID:    "APP-zzzzzz",
		TokenDigest: core.HashClaimToken("APP-zzzzzz", "tok-z"),
		ClaimAuthor: "zara",
		ClaimedAtMS: 2000,
	}
	claimA := core.ClaimRecord{
		TicketID:    "APP-000001",
		TokenDigest: core.HashClaimToken("APP-000001", "tok-a"),
		ClaimAuthor: "alice",
		ClaimedAtMS: 1000,
	}
	claimM := core.ClaimRecord{
		TicketID:    "APP-mmmmmm",
		TokenDigest: core.HashClaimToken("APP-mmmmmm", "tok-m"),
		ClaimAuthor: "mike",
		ClaimedAtMS: 1500,
	}

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.PutClaim(claimZ); err != nil {
			return err
		}
		if err := w.PutClaim(claimA); err != nil {
			return err
		}
		return w.PutClaim(claimM)
	})
	var got []core.ClaimRecord
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		got, rErr = r.ListClaims()
		return rErr
	})

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: writeErr=%v readErr=%v", writeErr, readErr)
	}
	want := []core.ClaimRecord{claimA, claimM, claimZ}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("claims mismatch (-want +got):\n%s", diff)
	}
}

func testClaimsUpsert(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	first := core.ClaimRecord{
		TicketID:    "APP-000001",
		TokenDigest: core.HashClaimToken("APP-000001", "tok-1"),
		ClaimAuthor: "alice",
		ClaimedAtMS: 1000,
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.PutClaim(first)
	}); err != nil {
		t.Fatalf("given PutClaim: %v", err)
	}
	replacement := core.ClaimRecord{
		TicketID:    "APP-000001",
		TokenDigest: core.HashClaimToken("APP-000001", "tok-2"),
		ClaimAuthor: "bob",
		ClaimedAtMS: 2000,
	}

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.PutClaim(replacement)
	})
	var got []core.ClaimRecord
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		got, rErr = r.ListClaims()
		return rErr
	})

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: writeErr=%v readErr=%v", writeErr, readErr)
	}
	if diff := cmp.Diff([]core.ClaimRecord{replacement}, got); diff != "" {
		t.Fatalf("claims mismatch (-want +got):\n%s", diff)
	}
}

func testClaimsDeleteExisting(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	claim1 := core.ClaimRecord{
		TicketID:    "APP-000001",
		TokenDigest: core.HashClaimToken("APP-000001", "tok-1"),
		ClaimAuthor: "alice",
		ClaimedAtMS: 1000,
	}
	claim2 := core.ClaimRecord{
		TicketID:    "APP-000002",
		TokenDigest: core.HashClaimToken("APP-000002", "tok-2"),
		ClaimAuthor: "bob",
		ClaimedAtMS: 2000,
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.PutClaim(claim1); err != nil {
			return err
		}
		return w.PutClaim(claim2)
	}); err != nil {
		t.Fatalf("given PutClaim: %v", err)
	}

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.DeleteClaim("APP-000001")
	})
	var got []core.ClaimRecord
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		got, rErr = r.ListClaims()
		return rErr
	})

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: writeErr=%v readErr=%v", writeErr, readErr)
	}
	if diff := cmp.Diff([]core.ClaimRecord{claim2}, got); diff != "" {
		t.Fatalf("claims mismatch (-want +got):\n%s", diff)
	}
}

func testClaimsDeleteAbsent(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.DeleteClaim("APP-999999")
	})
	var got []core.ClaimRecord
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		got, rErr = r.ListClaims()
		return rErr
	})

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: writeErr=%v readErr=%v", writeErr, readErr)
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 claims, got %+v", got)
	}
}

func testClaimsClearAll(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000001",
			TokenDigest: core.HashClaimToken("APP-000001", "tok-1"),
			ClaimAuthor: "alice",
			ClaimedAtMS: 1000,
		}); err != nil {
			return err
		}
		return w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000002",
			TokenDigest: core.HashClaimToken("APP-000002", "tok-2"),
			ClaimAuthor: "bob",
			ClaimedAtMS: 2000,
		})
	}); err != nil {
		t.Fatalf("given PutClaim: %v", err)
	}

	// When
	writeErr := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.ClearAllClaims()
	})
	var got []core.ClaimRecord
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		got, rErr = r.ListClaims()
		return rErr
	})

	// Then
	if writeErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: writeErr=%v readErr=%v", writeErr, readErr)
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 claims after ClearAllClaims, got %+v", got)
	}
}

func testResetWorkspace(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-before")
	op := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-before",
		HLC:        crdt.HLC{PhysicalMS: 5000, LogicalCounter: 4},
		WallTimeMS: 5000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Ephemeral needle", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.AppendOperations([]crdt.Operation{op}, op.HLC); err != nil {
			return err
		}
		return w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000001",
			TokenDigest: core.HashClaimToken("APP-000001", "tok"),
			ClaimAuthor: "alice",
			ClaimedAtMS: 5000,
		})
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	resetInfo, resetErr := h.Manager.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, "rep-after", randomSalt(t))
	var gotMeta core.WorkspaceInfo
	var gotOps []crdt.Operation
	var gotClaims []core.ClaimRecord
	var gotHits []string
	var readErr error
	if resetErr == nil {
		readErr = h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			gotMeta = r.Metadata()
			var rErr error
			gotOps, rErr = r.AllOperations()
			if rErr != nil {
				return rErr
			}
			gotClaims, rErr = r.ListClaims()
			if rErr != nil {
				return rErr
			}
			gotHits, rErr = searchTicketIDs(r, "needle", true)
			return rErr
		})
	}

	// Then
	if resetErr != nil || readErr != nil {
		t.Fatalf("unexpected errors: resetErr=%v readErr=%v", resetErr, readErr)
	}
	wantInfo := core.WorkspaceInfo{
		Path:      info.Path,
		Prefix:    "APP",
		ReplicaID: "rep-after",
		HLC:       crdt.HLC{},
	}
	if diff := cmp.Diff(wantInfo, resetInfo); diff != "" {
		t.Fatalf("reset info mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantInfo, gotMeta); diff != "" {
		t.Fatalf("metadata after reset mismatch (-want +got):\n%s", diff)
	}
	if len(gotOps) != 0 || len(gotClaims) != 0 || len(gotHits) != 0 {
		t.Fatalf("expected empty state after reset, got ops=%d claims=%d hits=%v", len(gotOps), len(gotClaims), gotHits)
	}
}

func testResetMissingWorkspace(t *testing.T, h SplitHarness) {
	// Given
	missingPath := filepath.Join(h.RootDir, "missing", ".np")

	// When
	_, err := h.Manager.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: missingPath}, "rep-2", randomSalt(t))

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound, got %v", err)
	}
}

func testSearchTicketsAllFields(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "authorone",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Quartz title", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-2",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS: 1000,
			Author:     "authortwo",
			TicketID:   "APP-000002",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Plain", Description: "Obsidian details", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-3",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2},
			WallTimeMS: 1000,
			Author:     "authorthree",
			TicketID:   "APP-000003",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Plain", AcceptanceCriteria: "Basalt criteria", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-4",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 3},
			WallTimeMS: 1000,
			Author:     "graniteauthor",
			TicketID:   "APP-000004",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Plain", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var byTitle, byDesc, byAC, byAuthor []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		byTitle, rErr = searchTicketIDs(r, "QUARTZ", false)
		if rErr != nil {
			return rErr
		}
		byDesc, rErr = searchTicketIDs(r, "obsidian", false)
		if rErr != nil {
			return rErr
		}
		byAC, rErr = searchTicketIDs(r, "BASALT", false)
		if rErr != nil {
			return rErr
		}
		byAuthor, rErr = searchTicketIDs(r, "GRANITEAUTHOR", false)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if diff := cmp.Diff([]string{"APP-000001"}, byTitle); diff != "" {
		t.Fatalf("title search mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"APP-000002"}, byDesc); diff != "" {
		t.Fatalf("description search mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"APP-000003"}, byAC); diff != "" {
		t.Fatalf("acceptance criteria search mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"APP-000004"}, byAuthor); diff != "" {
		t.Fatalf("author search mismatch (-want +got):\n%s", diff)
	}
}

func testSearchTicketsExcludeComments(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Unrelated title", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-2",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS:   1000,
			Author:       "commenter",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Sapphire comment"},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var hits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		hits, rErr = searchTicketIDs(r, "Sapphire", false)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected 0 hits when includeComments=false, got %v", hits)
	}
}

func testSearchTicketsIncludeComments(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "First", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-2",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS:   1000,
			Author:       "bob",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Sapphire comment"},
		},
		{
			OpID:       "op-3",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000002",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Second", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-4",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 3},
			WallTimeMS:   1000,
			Author:       "emeraldauthor",
			TicketID:     "APP-000002",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-3"),
			Payload:      crdt.Payload{CommentID: "APP-000002-c000001", CommentBody: "Plain body"},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var byBody, byCommentAuthor []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		byBody, rErr = searchTicketIDs(r, "Sapphire", true)
		if rErr != nil {
			return rErr
		}
		byCommentAuthor, rErr = searchTicketIDs(r, "emeraldauthor", true)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if diff := cmp.Diff([]string{"APP-000001"}, byBody); diff != "" {
		t.Fatalf("comment body hit mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"APP-000002"}, byCommentAuthor); diff != "" {
		t.Fatalf("comment author hit mismatch (-want +got):\n%s", diff)
	}
}

func testSearchTicketsMultiWord(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000002",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "alpha middle beta", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-2",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "alpha only", Description: "beta in description", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-3",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000003",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "alpha alone", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var hits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		hits, rErr = searchTicketIDs(r, "alpha beta", false)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if diff := cmp.Diff([]string{"APP-000001", "APP-000002"}, hits); diff != "" {
		t.Fatalf("multi-word search hits mismatch (-want +got):\n%s", diff)
	}
}

func testSearchTicketsMultiWordMissingTerm(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	op := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "alpha beta", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{op}, op.HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var hits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		hits, rErr = searchTicketIDs(r, "alpha gamma", false)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected 0 hits when one term is missing, got %v", hits)
	}
}

func testSearchTicketsHyphenatedPhrase(t *testing.T, h SplitHarness) {
	// Given: multi-token punctuation-joined query "alpha-beta" must match adjacent tokens
	// in the same field (including at the end of the field), not separated or cross-field tokens.
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "prefix alpha-beta", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-2",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000002",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "alpha beta suffix", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-3",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000003",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "alpha middle beta", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-4",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 3},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000004",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "alpha", Description: "beta", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var hits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		hits, rErr = searchTicketIDs(r, "alpha-beta", false)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if diff := cmp.Diff([]string{"APP-000001", "APP-000002"}, hits); diff != "" {
		t.Fatalf("hyphenated phrase hits mismatch (-want +got):\n%s", diff)
	}
}

func testSearchTicketsNoPartialWordMatch(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	op := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "alphabet", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{op}, op.HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var hits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		hits, rErr = searchTicketIDs(r, "phab", false)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected 0 token-level hits for mid-word substring, got %v", hits)
	}
}

func testSearchTicketsDeletedExcluded(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Vanished cobalt", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-2",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS:   1000,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Cobalt note"},
		},
		{
			OpID:         "op-3",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 2000, LogicalCounter: 0},
			WallTimeMS:   2000,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpTicketDelete,
			CausalParent: new("op-1"),
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var hits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		hits, rErr = searchTicketIDs(r, "cobalt", true)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected deleted ticket excluded from search, got %v", hits)
	}
}

func testSearchTicketsUpdatedTitle(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Oldword title", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-2",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 2000, LogicalCounter: 0},
			WallTimeMS:   2000,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpFieldUpdate,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Newword title")},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var oldHits, newHits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		oldHits, rErr = searchTicketIDs(r, "Oldword", false)
		if rErr != nil {
			return rErr
		}
		newHits, rErr = searchTicketIDs(r, "Newword", false)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(oldHits) != 0 {
		t.Fatalf("expected old title not matched, got %v", oldHits)
	}
	if diff := cmp.Diff([]string{"APP-000001"}, newHits); diff != "" {
		t.Fatalf("new title hits mismatch (-want +got):\n%s", diff)
	}
}

func testSearchTicketsWhitespaceOnly(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	op := crdt.Operation{
		OpID:       "op-1",
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTimeMS: 1000,
		Author:     "alice",
		TicketID:   "APP-000001",
		OpType:     crdt.OpTicketCreate,
		Payload:    crdt.Payload{Title: "Has   spaces", Priority: crdt.PriorityP2, State: crdt.StateOpen},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations([]crdt.Operation{op}, op.HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var emptyHits, spaceHits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		emptyHits, rErr = searchTicketIDs(r, "", true)
		if rErr != nil {
			return rErr
		}
		spaceHits, rErr = searchTicketIDs(r, "   ", true)
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(emptyHits) != 0 || len(spaceHits) != 0 {
		t.Fatalf("expected empty results for blank queries, got empty=%v space=%v", emptyHits, spaceHits)
	}
}

func testSearchTicketsMixedPunctuation(t *testing.T, h SplitHarness) {
	// Given: include an unrelated second ticket so a wildcard-all bug cannot pass vacuously.
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "alpha beta", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       "op-2",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000002",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "gamma delta", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var dashHits, quoteHits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		dashHits, rErr = searchTicketIDs(r, "alpha ---", false)
		if rErr != nil {
			return rErr
		}
		quoteHits, rErr = searchTicketIDs(r, `alpha ""`, false)
		return rErr
	})
	// Then: empty-token punctuation terms are ignored alongside real terms, matching FTS5.
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if diff := cmp.Diff([]string{"APP-000001"}, dashHits); diff != "" {
		t.Fatalf("dash mixed-term hits mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"APP-000001"}, quoteHits); diff != "" {
		t.Fatalf("quote mixed-term hits mismatch (-want +got):\n%s", diff)
	}
}

func testSearchCommentsBodyAndAuthor(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-2",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS:   1000,
			Author:       "bob",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000002", CommentBody: "Topaz finding"},
		},
		{
			OpID:         "op-3",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2},
			WallTimeMS:   1000,
			Author:       "topazauthor",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Other body"},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var byBody, byAuthor []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		byBody, rErr = searchCommentIDs(r, "TOPAZ")
		if rErr != nil {
			return rErr
		}
		byAuthor, rErr = searchCommentIDs(r, "TOPAZAUTHOR")
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if diff := cmp.Diff([]string{"APP-000001-c000002"}, byBody); diff != "" {
		t.Fatalf("comment body hits mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"APP-000001-c000001"}, byAuthor); diff != "" {
		t.Fatalf("comment author hits mismatch (-want +got):\n%s", diff)
	}
}

func testSearchCommentsMultiWord(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-2",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS:   1000,
			Author:       "carol",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "alpha separated beta"},
		},
		{
			OpID:         "op-3",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2},
			WallTimeMS:   1000,
			Author:       "alpha",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000002", CommentBody: "beta only"},
		},
		{
			OpID:         "op-4",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 3},
			WallTimeMS:   1000,
			Author:       "dave",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000003", CommentBody: "alpha only"},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var hits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		hits, rErr = searchCommentIDs(r, "alpha beta")
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if diff := cmp.Diff([]string{"APP-000001-c000001", "APP-000001-c000002"}, hits); diff != "" {
		t.Fatalf("multi-word comment hits mismatch (-want +got):\n%s", diff)
	}
}

func testSearchCommentsDeletedExcluded(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Gone", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-2",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS:   1000,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Amber note"},
		},
		{
			OpID:         "op-3",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 2000, LogicalCounter: 0},
			WallTimeMS:   2000,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpTicketDelete,
			CausalParent: new("op-1"),
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var hits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		hits, rErr = searchCommentIDs(r, "Amber")
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected 0 comment hits for deleted ticket, got %v", hits)
	}
}

func testSearchCommentsWhitespaceOnly(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")
	ops := []crdt.Operation{
		{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:         "op-2",
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTimeMS:   1000,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			CausalParent: new("op-1"),
			Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Has   spaces"},
		},
	}
	if err := h.Writer.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}

	// When
	var emptyHits, spaceHits []string
	err := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var rErr error
		emptyHits, rErr = searchCommentIDs(r, "")
		if rErr != nil {
			return rErr
		}
		spaceHits, rErr = searchCommentIDs(r, "   ")
		return rErr
	})
	// Then
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(emptyHits) != 0 || len(spaceHits) != 0 {
		t.Fatalf("expected empty results for blank comment queries, got empty=%v space=%v", emptyHits, spaceHits)
	}
}

func testInspectIntegrityClean(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	var report core.IntegrityReport
	err := h.Inspector.InspectWorkspace(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(rep core.IntegrityReport, _ core.ReadSession) error {
		report = rep
		return nil
	})
	// Then
	if err != nil {
		t.Fatalf("InspectWorkspace failed: %v", err)
	}
	if !cmp.Equal(core.IntegrityReport{WorkspacePath: report.WorkspacePath}, report) {
		t.Fatalf("expected clean integrity report, got %+v", report)
	}
}

func testRebuildSearchIndexClean(t *testing.T, h SplitHarness) {
	// Given
	projDir := h.MakeDir("proj")
	info := initTestWorkspace(t, h, projDir, "APP", "rep-1")

	// When
	_, err := h.Manager.RepairSearchIndex(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, false)
	// Then
	if err != nil {
		t.Fatalf("RepairSearchIndex failed: %v", err)
	}
}

func testRebuildSearchIndexMissing(t *testing.T, h SplitHarness) {
	// Given
	missingPath := filepath.Join(h.RootDir, "missing", ".np")

	// When
	_, err := h.Manager.RepairSearchIndex(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: missingPath}, false)

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound, got %v", err)
	}
}

func testRepairClaimsIllegalAuthors(t *testing.T, h SplitHarness) {
	// Given: a valid claim, and two whose author NPB1-TYPE-001 does not allow, one of them for no existing ticket
	info := initTestWorkspace(t, h, h.MakeDir("proj"), "APP", "rep-1")
	opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}
	validClaim := core.ClaimRecord{TicketID: "APP-000001", ClaimAuthor: "alice", ClaimedAtMS: 1}
	if err := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		for _, id := range []string{"APP-000001", "APP-000002"} {
			op := crdt.Operation{
				OpID: "op-" + id, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000, Author: "alice",
				TicketID: id, OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: id, Priority: crdt.PriorityP2, State: crdt.StateOpen},
			}
			if err := w.AppendOperations([]crdt.Operation{op}, op.HLC); err != nil {
				return err
			}
		}
		return errors.Join(
			w.PutClaim(validClaim),
			w.PutClaim(core.ClaimRecord{TicketID: "APP-000002", ClaimAuthor: "mal\x1blory", ClaimedAtMS: 2}),
			w.PutClaim(core.ClaimRecord{TicketID: "APP-zzzzzz", ClaimAuthor: "mal\x7flory", ClaimedAtMS: 3}),
		)
	}); err != nil {
		t.Fatalf("given claims: %v", err)
	}
	listClaims := func() []core.ClaimRecord {
		var claims []core.ClaimRecord
		if err := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) (err error) {
			claims, err = r.ListClaims()
			return err
		}); err != nil {
			t.Fatalf("ListClaims: %v", err)
		}
		return claims
	}

	// When
	var inspected core.ClaimDamage
	inspectErr := h.Inspector.InspectWorkspace(t.Context(), opts, func(report core.IntegrityReport, _ core.ReadSession) error {
		inspected = report.ClaimDamage
		return nil
	})
	previewed, previewErr := h.Manager.RepairClaims(t.Context(), opts, true)
	claimsAfterPreview := listClaims()
	repaired, repairErr := h.Manager.RepairClaims(t.Context(), opts, false)
	claimsAfterRepair := listClaims()
	repairedAgain, repairAgainErr := h.Manager.RepairClaims(t.Context(), opts, false)

	// Then
	if err := errors.Join(inspectErr, previewErr, repairErr, repairAgainErr); err != nil {
		t.Fatalf("RepairClaims: %v", err)
	}
	want := core.ClaimDamage{TicketIDs: []string{"APP-000002"}, UnidentifiedClaims: 1}
	for step, got := range map[string]core.ClaimDamage{"inspected": inspected, "previewed": previewed, "repaired": repaired} {
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s damage (-want +got):\n%s", step, diff)
		}
	}
	if len(claimsAfterPreview) != 3 {
		t.Errorf("the preview changed the claims: %+v", claimsAfterPreview)
	}
	if diff := cmp.Diff([]core.ClaimRecord{validClaim}, claimsAfterRepair); diff != "" {
		t.Errorf("claims after the repair (-want +got):\n%s", diff)
	}
	if repairedAgain.IsPresent() {
		t.Errorf("a second repair found %+v", repairedAgain)
	}
}

func testRepairClaimsMissing(t *testing.T, h SplitHarness) {
	// Given
	missingPath := filepath.Join(h.RootDir, "missing", ".np")

	// When
	_, err := h.Manager.RepairClaims(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: missingPath}, false)

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryNotFound {
		t.Fatalf("expected CategoryNotFound, got %v", err)
	}
}
