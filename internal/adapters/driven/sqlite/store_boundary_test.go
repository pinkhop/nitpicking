//go:build boundary

package sqlite_test

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/storecontract"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func inspectPath(t *testing.T, store *sqlite.Store, wsPath string) (core.IntegrityReport, error) {
	t.Helper()
	var report core.IntegrityReport
	err := store.InspectWorkspace(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: wsPath}, func(rep core.IntegrityReport, _ core.ReadSession) error {
		report = rep
		return nil
	})
	return report, err
}

// failingTables names the protected tables that report says failed verification.
func failingTables(report core.IntegrityReport) []string {
	var names []string
	for _, failure := range report.TableFailures {
		names = append(names, failure.TableName)
	}
	if report.ClaimDamage.IsPresent() {
		names = append(names, "local_claims")
	}
	return names
}

func repairSearchIndexPath(t *testing.T, store *sqlite.Store, wsPath string) error {
	t.Helper()
	_, err := store.RepairSearchIndex(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: wsPath}, false)
	return err
}

func discoverRead(t *testing.T, store *sqlite.Store, opts core.DiscoveryOptions) error {
	t.Helper()
	return store.OpenRead(t.Context(), opts, func(core.ReadSession) error { return nil })
}

func discoverDoctor(t *testing.T, store *sqlite.Store, opts core.DiscoveryOptions) (string, *core.StorageError, error) {
	t.Helper()
	var target string
	var unreadable *core.StorageError
	err := store.InspectWorkspace(t.Context(), opts, func(rep core.IntegrityReport, _ core.ReadSession) error {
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

func TestStore_Contract(t *testing.T) {
	storecontract.Run(t, newSQLiteSplitHarness)
}

func randBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return b
}

func TestStore_TamperDetectionAndResetAndSchemaVersion(t *testing.T) {
	// Given: initialized workspace with one ticket and one claim
	dir := t.TempDir()
	store := sqlite.NewStore()
	salt := randBytes(t, 32)
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", salt)
	if err != nil {
		t.Fatalf("InitWorkspace: %v", err)
	}

	err = store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		op := crdt.Operation{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Seed", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		if err := w.AppendOperations([]crdt.Operation{op}, op.HLC); err != nil {
			return err
		}
		return w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000001",
			TokenDigest: core.HashClaimToken("APP-000001", "tok"),
			ClaimAuthor: "alice",
			ClaimedAtMS: 1000,
		})
	})
	if err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Verify FTS5 search works and clean integrity report
	var hits []string
	if err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		var sErr error
		hits, sErr = searchTicketIDs(r, "Seed", false)
		return sErr
	}); err != nil {
		t.Fatalf("SearchTickets: %v", err)
	}
	if len(hits) != 1 || hits[0] != "APP-000001" {
		t.Fatalf("expected FTS5 hit APP-000001, got %v", hits)
	}

	// When: tamper with local_claims out-of-band (delete claim row)
	dbPath := filepath.Join(info.Path, "replica.npdb")
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if err := sqlitex.ExecuteTransient(conn, `DELETE FROM local_claims;`, nil); err != nil {
		t.Fatalf("raw delete: %v", err)
	}
	_ = conn.Close()

	// Then: Read detects tampering and InspectIntegrity reports local_claims failure
	readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
		_, lErr := r.ListClaims()
		return lErr
	})
	var se *core.StorageError
	if !errors.As(readErr, &se) || se.Kind != core.StorageWorkspaceTampered {
		t.Fatalf("expected StorageWorkspaceTampered, got %v", readErr)
	}
	rep, err := inspectPath(t, store, info.Path)
	if err != nil {
		t.Fatalf("InspectIntegrity: %v", err)
	}
	if diff := cmp.Diff([]string{"local_claims"}, failingTables(rep)); diff != "" {
		t.Fatalf("failing tables (-want +got):\n%s", diff)
	}

	// When: ResetWorkspace rotates salt and clears tables
	newInfo, err := store.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, "rep-2", randBytes(t, 32))
	if err != nil {
		t.Fatalf("ResetWorkspace: %v", err)
	}
	if newInfo.ReplicaID != "rep-2" || newInfo.Prefix != "APP" {
		t.Fatalf("unexpected reset info: %+v", newInfo)
	}
	repAfter, err := inspectPath(t, store, info.Path)
	if err != nil || !cmp.Equal(core.IntegrityReport{WorkspacePath: repAfter.WorkspacePath}, repAfter) {
		t.Fatalf("expected clean integrity after reset, got err=%v rep=%+v", err, repAfter)
	}

	// When: bump PRAGMA user_version > 1
	conn2, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("raw open 2: %v", err)
	}
	if err := sqlitex.ExecuteTransient(conn2, `PRAGMA user_version = 99;`, nil); err != nil {
		t.Fatalf("bump user_version: %v", err)
	}
	_ = conn2.Close()

	// Then: Read returns StorageWorkspaceIncompatible before MAC check
	verErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error { return nil })
	if !errors.As(verErr, &se) || se.Kind != core.StorageWorkspaceIncompatible {
		t.Fatalf("expected StorageWorkspaceIncompatible, got %v", verErr)
	}
}

func TestStore_LockTimeout(t *testing.T) {
	// Given
	dir := t.TempDir()
	store := sqlite.NewStoreWithTimeout(50 * time.Millisecond)
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("InitWorkspace: %v", err)
	}

	// Hold an exclusive lock on another connection
	dbPath := filepath.Join(info.Path, "replica.npdb")
	holder, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("holder open: %v", err)
	}
	defer func() { _ = holder.Close() }()
	if err := sqlitex.ExecuteTransient(holder, `BEGIN EXCLUSIVE;`, nil); err != nil {
		t.Fatalf("holder begin exclusive: %v", err)
	}

	// When
	writeErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error { return nil })

	// Then
	se, ok := errors.AsType[*core.StorageError](writeErr)
	if !ok || se.Kind != core.StorageLockTimeout {
		t.Fatalf("expected StorageLockTimeout, got %v", writeErr)
	}
	_ = os.RemoveAll(dir)
}

func TestStore_SearchQuotesAndFTSOperators(t *testing.T) {
	t.Run("Quotes_EscapedWithoutSyntaxError", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		ops := []crdt.Operation{
			{
				OpID:       "op-1",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTimeMS: 1000,
				Author:     "alice",
				TicketID:   "APP-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: `He said "hello" loudly`, Priority: crdt.PriorityP2, State: crdt.StateOpen},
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
				Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: `Quoted "beacon" note`},
			},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations(ops, ops[len(ops)-1].HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}

		// When
		var quotedHits, unmatchedQuoteHits, commentQuoteHits, commentUnmatchedQuoteHits []string
		err = store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			var rErr error
			quotedHits, rErr = searchTicketIDs(r, `"hello"`, false)
			if rErr != nil {
				return rErr
			}
			unmatchedQuoteHits, rErr = searchTicketIDs(r, `said "hello`, false)
			if rErr != nil {
				return rErr
			}
			commentQuoteHits, rErr = searchCommentIDs(r, `"beacon"`)
			if rErr != nil {
				return rErr
			}
			commentUnmatchedQuoteHits, rErr = searchCommentIDs(r, `Quoted "beacon`)
			return rErr
		})
		// Then
		if err != nil {
			t.Fatalf("search with quotes failed: %v", err)
		}
		if len(quotedHits) != 1 || quotedHits[0] != "APP-000001" {
			t.Fatalf("expected quoted hit APP-000001, got %v", quotedHits)
		}
		if len(unmatchedQuoteHits) != 1 || unmatchedQuoteHits[0] != "APP-000001" {
			t.Fatalf("expected unmatched-quote hit APP-000001, got %v", unmatchedQuoteHits)
		}
		if len(commentQuoteHits) != 1 || commentQuoteHits[0] != "APP-000001-c000001" {
			t.Fatalf("expected comment quote hit APP-000001-c000001, got %v", commentQuoteHits)
		}
		if len(commentUnmatchedQuoteHits) != 1 || commentUnmatchedQuoteHits[0] != "APP-000001-c000001" {
			t.Fatalf("expected comment unmatched-quote hit APP-000001-c000001, got %v", commentUnmatchedQuoteHits)
		}
	})

	t.Run("FTSOperators_TreatedAsLiteralText", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		ops := []crdt.Operation{
			{
				OpID:       "op-1",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTimeMS: 1000,
				Author:     "alice",
				TicketID:   "APP-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "alpha only", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:       "op-2",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1},
				WallTimeMS: 1000,
				Author:     "alice",
				TicketID:   "APP-000002",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "alpha OR beta NOT gamma NEAR delta", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:       "op-3",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2},
				WallTimeMS: 1000,
				Author:     "alice",
				TicketID:   "APP-000003",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "lantern", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations(ops, ops[len(ops)-1].HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}

		// When
		var orHits, notHits, nearHits, wildcardHits, colFilterHits, parenHits, caretHits []string
		err = store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			var rErr error
			orHits, rErr = searchTicketIDs(r, "alpha OR missing", false)
			if rErr != nil {
				return rErr
			}
			notHits, rErr = searchTicketIDs(r, "alpha NOT gamma", false)
			if rErr != nil {
				return rErr
			}
			nearHits, rErr = searchTicketIDs(r, "NEAR delta", false)
			if rErr != nil {
				return rErr
			}
			wildcardHits, rErr = searchTicketIDs(r, "lant*", false)
			if rErr != nil {
				return rErr
			}
			colFilterHits, rErr = searchTicketIDs(r, "boguscol:alpha", false)
			if rErr != nil {
				return rErr
			}
			parenHits, rErr = searchTicketIDs(r, "(alpha", false)
			if rErr != nil {
				return rErr
			}
			caretHits, rErr = searchTicketIDs(r, "^only", false)
			return rErr
		})
		// Then
		if err != nil {
			t.Fatalf("search with FTS operators failed: %v", err)
		}
		if len(orHits) != 0 {
			t.Fatalf("expected OR treated literally (0 hits for 'alpha OR missing'), got %v", orHits)
		}
		if len(notHits) != 1 || notHits[0] != "APP-000002" {
			t.Fatalf("expected NOT treated literally (only APP-000002), got %v", notHits)
		}
		if len(nearHits) != 1 || nearHits[0] != "APP-000002" {
			t.Fatalf("expected NEAR treated literally (only APP-000002), got %v", nearHits)
		}
		if len(wildcardHits) != 0 {
			t.Fatalf("expected * not treated as prefix wildcard (0 hits for 'lant*'), got %v", wildcardHits)
		}
		if len(colFilterHits) != 0 {
			t.Fatalf("expected unknown column filter treated literally without error, got %v", colFilterHits)
		}
		if len(parenHits) != 2 || parenHits[0] != "APP-000001" || parenHits[1] != "APP-000002" {
			t.Fatalf("expected unbalanced '(alpha' to match APP-000001 and APP-000002 without syntax error, got %v", parenHits)
		}
		if len(caretHits) != 1 || caretHits[0] != "APP-000001" {
			t.Fatalf("expected ^only to match APP-000001 without FTS initial-token operator, got %v", caretHits)
		}
	})

	t.Run("PunctuationOnlyQueries_ReturnEmptyWithoutError", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		op := crdt.Operation{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Normal ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations([]crdt.Operation{op}, op.HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}

		// When
		queries := []string{`"`, `""`, `"""`, `---`, `()`, `*`, `+ - :`}
		results := make(map[string][]string, len(queries))
		err = store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			for _, q := range queries {
				hits, sErr := searchTicketIDs(r, q, true)
				if sErr != nil {
					return sErr
				}
				results[q] = hits
			}
			return nil
		})
		// Then
		if err != nil {
			t.Fatalf("punctuation-only queries failed: %v", err)
		}
		for _, q := range queries {
			if len(results[q]) != 0 {
				t.Fatalf("expected 0 hits for %q, got %v", q, results[q])
			}
		}
	})
}

func TestStore_CorruptNonDBIncompleteAndIncompatibleWorkspaces(t *testing.T) {
	t.Run("NonDatabaseFile_MapsToStorageWorkspaceCorrupt", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		npDir := filepath.Join(dir, ".np")
		if err := os.MkdirAll(npDir, 0o750); err != nil {
			t.Fatalf("given mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(npDir, "replica.npdb"), []byte("definitely not a sqlite database"), 0o600); err != nil {
			t.Fatalf("given write non-db: %v", err)
		}
		store := sqlite.NewStore()

		// When
		discoverErr := discoverRead(t, store, core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			ExplicitPrefix:    "OTHER",
			CWD:               dir,
		})
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, func(core.ReadSession) error { return nil })
		docPath, docUnreadable, docErr := discoverDoctor(t, store, core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			CWD:               dir,
		})
		report, inspectErr := inspectPath(t, store, npDir)

		// Then: corrupt takes precedence over prefix_mismatch and maps to StorageWorkspaceCorrupt
		seDisc, ok := errors.AsType[*core.StorageError](discoverErr)
		if !ok || seDisc.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected DiscoverWorkspace StorageWorkspaceCorrupt, got %v", discoverErr)
		}
		seRead, ok := errors.AsType[*core.StorageError](readErr)
		if !ok || seRead.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected Read StorageWorkspaceCorrupt, got %v", readErr)
		}
		if docErr != nil || docPath != npDir || docUnreadable == nil || docUnreadable.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected DiscoverForDoctor StorageWorkspaceCorrupt, got path=%q unreadable=%v err=%v", docPath, docUnreadable, docErr)
		}
		if inspectErr != nil || report.OpenError == nil || report.OpenError.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected InspectIntegrity OpenError StorageWorkspaceCorrupt, got report=%+v err=%v", report, inspectErr)
		}
	})

	t.Run("CorruptSQLitePages_MapsToStorageWorkspaceCorrupt", func(t *testing.T) {
		// Given: initialized database with table page overwritten to corrupt B-tree data
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		dbPath := filepath.Join(info.Path, "replica.npdb")
		raw, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("given read db: %v", err)
		}
		if len(raw) <= 4096 {
			t.Fatalf("given db unexpectedly small: %d bytes", len(raw))
		}
		// Keep SQLite header (page 1 bytes 0..99) intact so SQLite recognizes it as a DB,
		// then corrupt the remaining bytes of page 1 and page 2.
		for i := 100; i < len(raw); i++ {
			raw[i] = 0xFF
		}
		if err := os.WriteFile(dbPath, raw, 0o600); err != nil {
			t.Fatalf("given overwrite db: %v", err)
		}

		// When
		discoverErr := discoverRead(t, store, core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			CWD:               dir,
		})
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.ReadSession) error { return nil })

		// Then
		seDisc, ok := errors.AsType[*core.StorageError](discoverErr)
		if !ok || seDisc.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected DiscoverWorkspace StorageWorkspaceCorrupt, got %v", discoverErr)
		}
		seRead, ok := errors.AsType[*core.StorageError](readErr)
		if !ok || seRead.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected Read StorageWorkspaceCorrupt, got %v", readErr)
		}
	})

	t.Run("Incomplete_NPPathIsRegularFile_MapsToStorageWorkspaceCorrupt", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".np"), []byte("file"), 0o600); err != nil {
			t.Fatalf("given write .np file: %v", err)
		}
		store := sqlite.NewStore()

		// When
		explicitErr := discoverRead(t, store, core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			CWD:               dir,
		})
		walkErr := discoverRead(t, store, core.DiscoveryOptions{
			CWD: dir,
		})

		// Then
		seExp, ok := errors.AsType[*core.StorageError](explicitErr)
		if !ok || seExp.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected explicit StorageWorkspaceCorrupt, got %v", explicitErr)
		}
		seWalk, ok := errors.AsType[*core.StorageError](walkErr)
		if !ok || seWalk.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected walk StorageWorkspaceCorrupt, got %v", walkErr)
		}
	})

	t.Run("Incomplete_EmptyNPDirWithoutDB_MapsToStorageWorkspaceCorruptAndStopsWalk", func(t *testing.T) {
		// Given: valid outer workspace, but inner directory has an empty .np/ directory
		outerDir := t.TempDir()
		innerDir := filepath.Join(outerDir, "inner")
		if err := os.MkdirAll(filepath.Join(innerDir, ".np"), 0o750); err != nil {
			t.Fatalf("given mkdir inner .np: %v", err)
		}
		store := sqlite.NewStore()
		if _, err := store.InitWorkspace(t.Context(), outerDir, "OUT", "rep-1", randBytes(t, 32)); err != nil {
			t.Fatalf("given InitWorkspace outer: %v", err)
		}

		// When
		walkErr := discoverRead(t, store, core.DiscoveryOptions{
			CWD: innerDir,
		})
		docPath, docUnreadable, docErr := discoverDoctor(t, store, core.DiscoveryOptions{
			CWD: innerDir,
		})

		// Then: walk must fail immediately on incomplete inner .np/ rather than skipping to outer
		seWalk, ok := errors.AsType[*core.StorageError](walkErr)
		if !ok || seWalk.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected walk StorageWorkspaceCorrupt, got %v", walkErr)
		}
		if docErr != nil || docPath != filepath.Join(innerDir, ".np") || docUnreadable == nil || docUnreadable.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected doctor StorageWorkspaceCorrupt on inner .np, got path=%q unreadable=%v err=%v", docPath, docUnreadable, docErr)
		}
	})

	t.Run("Incomplete_DBPathIsDirectory_MapsToStorageWorkspaceCorrupt", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".np", "replica.npdb"), 0o750); err != nil {
			t.Fatalf("given mkdir replica.npdb: %v", err)
		}
		store := sqlite.NewStore()

		// When
		err := discoverRead(t, store, core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			CWD:               dir,
		})

		// Then
		se, ok := errors.AsType[*core.StorageError](err)
		if !ok || se.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected StorageWorkspaceCorrupt, got %v", err)
		}
	})

	t.Run("Incomplete_EmptyZeroByteDB_MapsToStorageWorkspaceCorrupt", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		npDir := filepath.Join(dir, ".np")
		if err := os.MkdirAll(npDir, 0o750); err != nil {
			t.Fatalf("given mkdir .np: %v", err)
		}
		if err := os.WriteFile(filepath.Join(npDir, "replica.npdb"), nil, 0o600); err != nil {
			t.Fatalf("given write empty db: %v", err)
		}
		store := sqlite.NewStore()

		// When
		discoverErr := discoverRead(t, store, core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			CWD:               dir,
		})
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, func(core.ReadSession) error { return nil })

		// Then
		seDisc, ok := errors.AsType[*core.StorageError](discoverErr)
		if !ok || seDisc.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected DiscoverWorkspace StorageWorkspaceCorrupt, got %v", discoverErr)
		}
		seRead, ok := errors.AsType[*core.StorageError](readErr)
		if !ok || seRead.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected Read StorageWorkspaceCorrupt, got %v", readErr)
		}
	})

	t.Run("Incomplete_MissingWorkspaceMetaTable_MapsToStorageWorkspaceCorrupt", func(t *testing.T) {
		// Given: valid SQLite DB with current user_version = 2 but missing workspace_meta table
		dir := t.TempDir()
		npDir := filepath.Join(dir, ".np")
		if err := os.MkdirAll(npDir, 0o750); err != nil {
			t.Fatalf("given mkdir .np: %v", err)
		}
		dbPath := filepath.Join(npDir, "replica.npdb")
		conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite|zsqlite.OpenCreate)
		if err != nil {
			t.Fatalf("given open db: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `PRAGMA user_version = 2;`, nil); err != nil {
			t.Fatalf("given user_version: %v", err)
		}
		_ = conn.Close()
		store := sqlite.NewStore()

		// When
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, func(core.ReadSession) error { return nil })
		report, inspectErr := inspectPath(t, store, npDir)

		// Then
		seRead, ok := errors.AsType[*core.StorageError](readErr)
		if !ok || seRead.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected Read StorageWorkspaceCorrupt, got %v", readErr)
		}
		if inspectErr != nil || report.OpenError == nil || report.OpenError.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected InspectIntegrity OpenError StorageWorkspaceCorrupt, got report=%+v err=%v", report, inspectErr)
		}
	})

	t.Run("Incomplete_ShortSaltInWorkspaceMeta_MapsToStorageWorkspaceCorruptAndMetadataFailed", func(t *testing.T) {
		// Given: initialized DB with salt truncated to 4 bytes
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `UPDATE workspace_meta SET val_blob = X'01020304' WHERE key = 'salt';`, nil); err != nil {
			t.Fatalf("given update salt: %v", err)
		}
		_ = conn.Close()

		// When
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.ReadSession) error { return nil })
		report, inspectErr := inspectPath(t, store, info.Path)

		// Then
		seRead, ok := errors.AsType[*core.StorageError](readErr)
		if !ok || seRead.Kind != core.StorageWorkspaceCorrupt {
			t.Fatalf("expected Read StorageWorkspaceCorrupt, got %v", readErr)
		}
		if inspectErr != nil || !report.MetadataFailed {
			t.Fatalf("expected InspectIntegrity MetadataFailed=true, got report=%+v err=%v", report, inspectErr)
		}
	})

	t.Run("Incompatible_HigherSchemaVersion_MapsToStorageWorkspaceIncompatible", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `PRAGMA user_version = 3;`, nil); err != nil {
			t.Fatalf("given set user_version: %v", err)
		}
		_ = conn.Close()

		// When
		discoverErr := discoverRead(t, store, core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			CWD:               dir,
		})
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.ReadSession) error { return nil })
		writeErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.WriteSession) error { return nil })
		_, resetErr := store.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, "rep-2", randBytes(t, 32))
		rebuildErr := repairSearchIndexPath(t, store, info.Path)
		report, inspectErr := inspectPath(t, store, info.Path)

		// Then
		for name, gotErr := range map[string]error{
			"DiscoverWorkspace":  discoverErr,
			"Read":               readErr,
			"Write":              writeErr,
			"ResetWorkspace":     resetErr,
			"RebuildSearchIndex": rebuildErr,
		} {
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageWorkspaceIncompatible {
				t.Fatalf("%s: expected StorageWorkspaceIncompatible, got %v", name, gotErr)
			}
		}
		if inspectErr != nil || report.OpenError == nil || report.OpenError.Kind != core.StorageWorkspaceIncompatible {
			t.Fatalf("expected InspectIntegrity StorageWorkspaceIncompatible, got report=%+v err=%v", report, inspectErr)
		}
	})

	t.Run("IOError_InitWorkspaceOnNonDirectoryOrFileNP_MapsToStorageIOError", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		fileRoot := filepath.Join(dir, "not-a-dir")
		if err := os.WriteFile(fileRoot, []byte("x"), 0o600); err != nil {
			t.Fatalf("given write fileRoot: %v", err)
		}
		projWithNPFile := filepath.Join(dir, "proj")
		if err := os.MkdirAll(projWithNPFile, 0o750); err != nil {
			t.Fatalf("given mkdir proj: %v", err)
		}
		if err := os.WriteFile(filepath.Join(projWithNPFile, ".np"), []byte("x"), 0o600); err != nil {
			t.Fatalf("given write .np file: %v", err)
		}
		store := sqlite.NewStore()

		// When
		_, fileRootErr := store.InitWorkspace(t.Context(), fileRoot, "APP", "rep-1", randBytes(t, 32))
		_, npFileErr := store.InitWorkspace(t.Context(), projWithNPFile, "APP", "rep-1", randBytes(t, 32))

		// Then
		se1, ok := errors.AsType[*core.StorageError](fileRootErr)
		if !ok || se1.Kind != core.StorageIOError {
			t.Fatalf("expected StorageIOError for file root, got %v", fileRootErr)
		}
		se2, ok := errors.AsType[*core.StorageError](npFileErr)
		if !ok || se2.Kind != core.StorageIOError {
			t.Fatalf("expected StorageIOError for file .np, got %v", npFileErr)
		}
	})
}

func TestStore_TamperDetectionAndFTSDriftAndRebuild(t *testing.T) {
	t.Run("TamperedWorkspaceMeta_RejectedByReadResetAndDoctor", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `UPDATE workspace_meta SET val_text = 'EVIL' WHERE key = 'prefix';`, nil); err != nil {
			t.Fatalf("given tamper prefix: %v", err)
		}
		_ = conn.Close()

		// When: include mismatched ExplicitPrefix to assert tamper takes precedence over prefix_mismatch (NP-FLAGS-003)
		discoverErr := discoverRead(t, store, core.DiscoveryOptions{
			ExplicitWorkspace: dir,
			ExplicitPrefix:    "OTHER",
			CWD:               dir,
		})
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.ReadSession) error { return nil })
		_, resetErr := store.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, "rep-2", randBytes(t, 32))
		report, inspectErr := inspectPath(t, store, info.Path)

		// Then
		for name, gotErr := range map[string]error{
			"DiscoverWorkspace": discoverErr,
			"Read":              readErr,
			"ResetWorkspace":    resetErr,
		} {
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageWorkspaceTampered {
				t.Fatalf("%s: expected StorageWorkspaceTampered, got %v", name, gotErr)
			}
		}
		if inspectErr != nil || !report.MetadataFailed {
			t.Fatalf("expected InspectIntegrity MetadataFailed=true, got report=%+v err=%v", report, inspectErr)
		}
	})

	t.Run("TamperedTicketsRow_CaughtBySearchAndRebuild", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		op := crdt.Operation{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Beacon title", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations([]crdt.Operation{op}, op.HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `UPDATE tickets SET title = 'Tampered' WHERE ticket_id = 'APP-000001';`, nil); err != nil {
			t.Fatalf("given tamper ticket: %v", err)
		}
		_ = conn.Close()

		// When
		ticketSearchErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			_, sErr := searchTicketIDs(r, "Beacon", false)
			return sErr
		})
		rebuildErr := repairSearchIndexPath(t, store, info.Path)

		// Then
		for name, gotErr := range map[string]error{
			"SearchTickets":      ticketSearchErr,
			"RebuildSearchIndex": rebuildErr,
		} {
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageWorkspaceTampered {
				t.Fatalf("%s: expected StorageWorkspaceTampered, got %v", name, gotErr)
			}
		}
	})

	t.Run("TamperedCommentRow_CaughtBySearchAndRebuild", func(t *testing.T) {
		// Given: tickets table remains intact; only ticket_comments is tampered
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		ops := []crdt.Operation{
			{
				OpID:       "op-1",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTimeMS: 1000,
				Author:     "alice",
				TicketID:   "APP-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Beacon title", Priority: crdt.PriorityP2, State: crdt.StateOpen},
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
				Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Beacon note"},
			},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations(ops, ops[len(ops)-1].HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `UPDATE ticket_comments SET body = 'Tampered' WHERE comment_id = 'APP-000001-c000001';`, nil); err != nil {
			t.Fatalf("given tamper comment: %v", err)
		}
		_ = conn.Close()

		// When
		commentSearchErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			_, sErr := searchCommentIDs(r, "Beacon")
			return sErr
		})
		rebuildErr := repairSearchIndexPath(t, store, info.Path)

		// Then
		for name, gotErr := range map[string]error{
			"SearchComments":     commentSearchErr,
			"RebuildSearchIndex": rebuildErr,
		} {
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageWorkspaceTampered {
				t.Fatalf("%s: expected StorageWorkspaceTampered, got %v", name, gotErr)
			}
		}
	})

	t.Run("TamperedTableMACOnly_ReportedByInspectIntegrity", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `UPDATE integrity_tables SET table_mac = X'0000' WHERE table_name = 'operations';`, nil); err != nil {
			t.Fatalf("given tamper table_mac: %v", err)
		}
		_ = conn.Close()

		// When
		opsErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			_, aErr := r.AllOperations()
			return aErr
		})
		report, inspectErr := inspectPath(t, store, info.Path)

		// Then
		se, ok := errors.AsType[*core.StorageError](opsErr)
		if !ok || se.Kind != core.StorageWorkspaceTampered {
			t.Fatalf("expected StorageWorkspaceTampered, got %v", opsErr)
		}
		if inspectErr != nil || len(report.TableFailures) != 1 || report.TableFailures[0].TableName != "operations" || report.TableFailures[0].FailingBuckets != 1 {
			t.Fatalf("expected operations table MAC failure, got report=%+v err=%v", report, inspectErr)
		}
	})

	t.Run("FTSDriftOnTicketsAndComments_DetectedAndRepairedByRebuild", func(t *testing.T) {
		// Given: workspace with one ticket and one comment, then FTS5 tables cleared out-of-band
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		ops := []crdt.Operation{
			{
				OpID:       "op-1",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTimeMS: 1000,
				Author:     "alice",
				TicketID:   "APP-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Drifted phoenix", Priority: crdt.PriorityP2, State: crdt.StateOpen},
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
				Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Drifted comment"},
			},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations(ops, ops[len(ops)-1].HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `DELETE FROM tickets_fts;`, nil); err != nil {
			t.Fatalf("given clear tickets_fts: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `DELETE FROM comments_fts;`, nil); err != nil {
			t.Fatalf("given clear comments_fts: %v", err)
		}
		_ = conn.Close()

		// When
		beforeReport, beforeErr := inspectPath(t, store, info.Path)
		rebuildErr := repairSearchIndexPath(t, store, info.Path)
		afterReport, afterErr := inspectPath(t, store, info.Path)
		var ticketHits, commentHits []string
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			var rErr error
			ticketHits, rErr = searchTicketIDs(r, "phoenix", false)
			if rErr != nil {
				return rErr
			}
			commentHits, rErr = searchCommentIDs(r, "Drifted")
			return rErr
		})

		// Then
		if beforeErr != nil || !beforeReport.SearchIndexDrifted || len(beforeReport.TableFailures) != 0 {
			t.Fatalf("expected SearchIndexDrifted=true before rebuild, got report=%+v err=%v", beforeReport, beforeErr)
		}
		if rebuildErr != nil {
			t.Fatalf("RebuildSearchIndex failed: %v", rebuildErr)
		}
		if afterErr != nil || !cmp.Equal(core.IntegrityReport{WorkspacePath: afterReport.WorkspacePath}, afterReport) {
			t.Fatalf("expected clean integrity after rebuild, got report=%+v err=%v", afterReport, afterErr)
		}
		if readErr != nil {
			t.Fatalf("Read after rebuild failed: %v", readErr)
		}
		if len(ticketHits) != 1 || ticketHits[0] != "APP-000001" {
			t.Fatalf("expected ticket search restored, got %v", ticketHits)
		}
		if len(commentHits) != 1 || commentHits[0] != "APP-000001-c000001" {
			t.Fatalf("expected comment search restored, got %v", commentHits)
		}
	})

	t.Run("FTSContentMismatchWithMatchingRowCount_DetectedAsDrifted", func(t *testing.T) {
		// Given: tickets_fts has same row count as tickets, but altered title text
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
		op := crdt.Operation{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Original", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations([]crdt.Operation{op}, op.HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `UPDATE tickets_fts SET title = 'Stale' WHERE ticket_id = 'APP-000001';`, nil); err != nil {
			t.Fatalf("given edit tickets_fts: %v", err)
		}
		_ = conn.Close()

		// When
		report, err := inspectPath(t, store, info.Path)
		// Then
		if err != nil {
			t.Fatalf("InspectIntegrity failed: %v", err)
		}
		if !report.SearchIndexDrifted {
			t.Fatalf("expected SearchIndexDrifted=true for content mismatch, got %+v", report)
		}
	})

	t.Run("CommentsFTSContentMismatchWithMatchingRowCount_DetectedAsDrifted", func(t *testing.T) {
		// Given: comments_fts has same row count as ticket_comments, but altered body text
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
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
				Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Original comment"},
			},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations(ops, ops[len(ops)-1].HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `UPDATE comments_fts SET body = 'Stale' WHERE comment_id = 'APP-000001-c000001';`, nil); err != nil {
			t.Fatalf("given edit comments_fts: %v", err)
		}
		_ = conn.Close()

		// When
		report, err := inspectPath(t, store, info.Path)
		// Then
		if err != nil {
			t.Fatalf("InspectIntegrity failed: %v", err)
		}
		if !report.SearchIndexDrifted {
			t.Fatalf("expected SearchIndexDrifted=true for comments_fts content mismatch, got %+v", report)
		}
	})

	t.Run("CommentsFTSRowCountMismatch_DetectedAsDrifted", func(t *testing.T) {
		// Given: tickets_fts intact, comments_fts cleared out-of-band
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("given InitWorkspace: %v", err)
		}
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
				Payload:      crdt.Payload{CommentID: "APP-000001-c000001", CommentBody: "Original comment"},
			},
		}
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
			return w.AppendOperations(ops, ops[len(ops)-1].HLC)
		}); err != nil {
			t.Fatalf("given Write: %v", err)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(info.Path, "replica.npdb"), zsqlite.OpenReadWrite)
		if err != nil {
			t.Fatalf("given raw open: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `DELETE FROM comments_fts;`, nil); err != nil {
			t.Fatalf("given clear comments_fts: %v", err)
		}
		_ = conn.Close()

		// When
		report, err := inspectPath(t, store, info.Path)
		// Then
		if err != nil {
			t.Fatalf("InspectIntegrity failed: %v", err)
		}
		if !report.SearchIndexDrifted {
			t.Fatalf("expected SearchIndexDrifted=true for comments_fts row count mismatch, got %+v", report)
		}
	})
}

func TestStore_InspectWorkspace_UnreadableDirectory_ReportsIOError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses POSIX directory permissions")
	}

	// Given: an initialized workspace whose .np/ directory cannot be searched.
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), t.TempDir(), "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	if err := os.Chmod(info.Path, 0o000); err != nil {
		t.Fatalf("given chmod .np: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(info.Path, 0o750) })

	// When
	report, inspectErr := inspectPath(t, store, info.Path)

	// Then
	if inspectErr != nil {
		t.Fatalf("InspectWorkspace: %v", inspectErr)
	}
	if report.OpenError == nil || report.OpenError.Kind != core.StorageIOError {
		t.Fatalf("OpenError = %+v, want kind %v", report.OpenError, core.StorageIOError)
	}
	if !errors.Is(report.OpenError, os.ErrPermission) {
		t.Fatalf("OpenError = %v, want it to wrap os.ErrPermission", report.OpenError)
	}
}

func TestStore_InspectWorkspace_UnreadableDatabaseFile_ReportsIOError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses POSIX file permissions")
	}

	// Given: an initialized workspace whose database file cannot be read.
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), t.TempDir(), "APP", "rep-1", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	if err := os.Chmod(filepath.Join(info.Path, "replica.npdb"), 0o000); err != nil {
		t.Fatalf("given chmod database: %v", err)
	}

	// When
	report, inspectErr := inspectPath(t, store, info.Path)

	// Then
	if inspectErr != nil {
		t.Fatalf("InspectWorkspace: %v", inspectErr)
	}
	if report.OpenError == nil || report.OpenError.Kind != core.StorageIOError {
		t.Fatalf("OpenError = %+v, want kind %v", report.OpenError, core.StorageIOError)
	}
}

func TestStore_InspectWorkspace_NoDatabaseFile_ReportsCorrupt(t *testing.T) {
	databases := map[string]func(t *testing.T, dbPath string){
		"missing": func(*testing.T, string) {},
		"directory in its place": func(t *testing.T, dbPath string) {
			if err := os.Mkdir(dbPath, 0o750); err != nil {
				t.Fatalf("given mkdir %s: %v", dbPath, err)
			}
		},
	}
	for name, prepare := range databases {
		t.Run(name, func(t *testing.T) {
			// Given
			npPath := filepath.Join(t.TempDir(), ".np")
			if err := os.Mkdir(npPath, 0o750); err != nil {
				t.Fatalf("given mkdir .np: %v", err)
			}
			prepare(t, filepath.Join(npPath, "replica.npdb"))

			// When
			report, inspectErr := inspectPath(t, sqlite.NewStore(), npPath)

			// Then
			if inspectErr != nil {
				t.Fatalf("InspectWorkspace: %v", inspectErr)
			}
			if report.OpenError == nil || report.OpenError.Kind != core.StorageWorkspaceCorrupt {
				t.Fatalf("OpenError = %+v, want kind %v", report.OpenError, core.StorageWorkspaceCorrupt)
			}
		})
	}
}
