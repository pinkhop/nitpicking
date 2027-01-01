//go:build boundary

package sqlite_test

import (
	"bytes"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha3"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func seedRichV2Workspace(t *testing.T, store *sqlite.Store, dir string, salt []byte) (core.WorkspaceInfo, []crdt.Operation) {
	t.Helper()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", salt)
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	create1 := "op-create-1"
	create2 := "op-create-2"
	titleLose := "op-title-lose"
	vLose := "OldTitle"
	vWin := "NewTitle"
	ops := []crdt.Operation{
		{
			OpID:       create1,
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Seed One", Description: "Desc one", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID:       create2,
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1001, LogicalCounter: 0},
			WallTimeMS: 1001,
			Author:     "bob",
			TicketID:   "APP-000002",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Seed Two", Description: "Desc two", Priority: crdt.PriorityP1, State: crdt.StateDeferred},
		},
		{
			OpID:         titleLose,
			CausalParent: &create1,
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1002, LogicalCounter: 0},
			WallTimeMS:   1002,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpFieldUpdate,
			Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vLose},
		},
		{
			OpID:         "op-title-win",
			CausalParent: &create1,
			ReplicaID:    "rep-2",
			HLC:          crdt.HLC{PhysicalMS: 1003, LogicalCounter: 0},
			WallTimeMS:   1003,
			Author:       "bob",
			TicketID:     "APP-000001",
			OpType:       crdt.OpFieldUpdate,
			Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vWin},
		},
		{
			OpID:         "op-dismiss-title",
			CausalParent: &titleLose,
			ReplicaID:    "rep-2",
			HLC:          crdt.HLC{PhysicalMS: 1004, LogicalCounter: 0},
			WallTimeMS:   1004,
			Author:       "bob",
			OpType:       crdt.OpBranchDismiss,
		},
		{
			OpID:         "op-lbl-1",
			CausalParent: &create1,
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1005, LogicalCounter: 0},
			WallTimeMS:   1005,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpLabelSet,
			Payload:      crdt.Payload{LabelKey: "Area", LabelValue: "storage"},
		},
		{
			OpID:       "op-blk-1-2",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1006, LogicalCounter: 0},
			WallTimeMS: 1006,
			Author:     "alice",
			Endpoints:  [2]string{"APP-000001", "APP-000002"},
			OpType:     crdt.OpBlockingSet,
			Payload:    crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
		},
		{
			OpID:         "op-cmt-1",
			CausalParent: &create1,
			ReplicaID:    "rep-1",
			HLC:          crdt.HLC{PhysicalMS: 1007, LogicalCounter: 0},
			WallTimeMS:   1007,
			Author:       "alice",
			TicketID:     "APP-000001",
			OpType:       crdt.OpCommentAdd,
			Payload: crdt.Payload{
				CommentID:       "APP-000001-c000001",
				CommentBody:     "HiddenNeedle comment body",
				ObservedSlotOps: []string{titleLose},
			},
		},
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		if err := w.AppendOperations(ops, ops[len(ops)-1].HLC); err != nil {
			return err
		}
		return w.PutClaim(core.ClaimRecord{
			TicketID:    "APP-000001",
			TokenDigest: core.HashClaimToken("APP-000001", "secret-token-1"),
			ClaimAuthor: "alice",
			ClaimedAtMS: 1008,
		})
	}); err != nil {
		t.Fatalf("given Write: %v", err)
	}
	return info, ops
}

func execRawSQL(t *testing.T, dbPath string, query string, args ...any) {
	t.Helper()
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("raw open %s: %v", dbPath, err)
	}
	defer func() { _ = conn.Close() }()
	if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{Args: args}); err != nil {
		t.Fatalf("raw exec %q: %v", query, err)
	}
}

func TestStore_SchemaV2_EightTableTamperMatrix(t *testing.T) {
	type tamperCase struct {
		name           string
		table          string
		sql            string
		emptyBucket    bool
		expectMetaFail bool
	}

	cases := []tamperCase{
		// workspace_meta
		{name: "workspace_meta_update", table: "workspace_meta", sql: `UPDATE workspace_meta SET val_text = 'EVIL' WHERE key = 'prefix';`, expectMetaFail: true},
		{name: "workspace_meta_insert", table: "workspace_meta", sql: `INSERT INTO workspace_meta(key, bucket_id, val_text, val_int, val_blob, row_mac) VALUES ('forged', 0, 'x', NULL, NULL, X'00');`, expectMetaFail: true},
		{name: "workspace_meta_delete", table: "workspace_meta", sql: `DELETE FROM workspace_meta WHERE key = 'replica_id';`, expectMetaFail: true},
		{name: "workspace_meta_empty_bucket", table: "workspace_meta", emptyBucket: true, expectMetaFail: true},

		// operations
		{name: "operations_update", table: "operations", sql: `UPDATE operations SET ticket_a = 'APP-999999' WHERE op_id = 'op-create-1';`},
		{name: "operations_insert", table: "operations", sql: `INSERT INTO operations(op_id, bucket_id, seq, ticket_a, ticket_b, op_blob, row_mac) VALUES ('op-forged', 1, 999, 'APP-000001', NULL, X'7b7d', X'00');`},
		{name: "operations_delete", table: "operations", sql: `DELETE FROM operations WHERE op_id = 'op-lbl-1';`},
		{name: "operations_empty_bucket", table: "operations", emptyBucket: true},

		// tickets
		{name: "tickets_update", table: "tickets", sql: `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000001';`},
		{name: "tickets_bucket_id_tamper", table: "tickets", sql: `UPDATE tickets SET bucket_id = (bucket_id + 1) % 1024 WHERE ticket_id = 'APP-000001';`},
		{name: "tickets_insert", table: "tickets", sql: `INSERT INTO tickets(ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, parent, created_at_ms, row_mac) VALUES ('APP-999999', 0, 'X', '', '', 'P2', 'open', 'a', 'a', NULL, 1, X'00');`},
		{name: "tickets_delete", table: "tickets", sql: `DELETE FROM tickets WHERE ticket_id = 'APP-000002';`},
		{name: "tickets_empty_bucket", table: "tickets", emptyBucket: true},

		// ticket_labels
		{name: "ticket_labels_update", table: "ticket_labels", sql: `UPDATE ticket_labels SET value = 'forged' WHERE ticket_id = 'APP-000001';`},
		{name: "ticket_labels_insert", table: "ticket_labels", sql: `INSERT INTO ticket_labels(pk, bucket_id, ticket_id, key_lower, key, value, row_mac) VALUES ('APP-000001'||char(0)||'k', 0, 'APP-000001', 'k', 'k', 'v', X'00');`},
		{name: "ticket_labels_delete", table: "ticket_labels", sql: `DELETE FROM ticket_labels WHERE ticket_id = 'APP-000001';`},
		{name: "ticket_labels_empty_bucket", table: "ticket_labels", emptyBucket: true},

		// ticket_relationships
		{name: "ticket_relationships_update", table: "ticket_relationships", sql: `UPDATE ticket_relationships SET value = 'forged' WHERE a_id = 'APP-000001';`},
		{name: "ticket_relationships_insert", table: "ticket_relationships", sql: `INSERT INTO ticket_relationships(pk, bucket_id, kind, a_id, b_id, value, row_mac) VALUES ('rel'||char(0)||'APP-000001'||char(0)||'APP-000002', 0, 'related_to', 'APP-000001', 'APP-000002', 'present', X'00');`},
		{name: "ticket_relationships_delete", table: "ticket_relationships", sql: `DELETE FROM ticket_relationships WHERE a_id = 'APP-000001';`},
		{name: "ticket_relationships_empty_bucket", table: "ticket_relationships", emptyBucket: true},

		// ticket_comments
		{name: "ticket_comments_update", table: "ticket_comments", sql: `UPDATE ticket_comments SET possibly_diverged_slots_json = '[]' WHERE comment_id = 'APP-000001-c000001';`},
		{name: "ticket_comments_insert", table: "ticket_comments", sql: `INSERT INTO ticket_comments(comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac) VALUES ('APP-000001-c999999', 0, 'APP-000001', 1, 'a', 'a', 'b', 1, '[]', X'00');`},
		{name: "ticket_comments_delete", table: "ticket_comments", sql: `DELETE FROM ticket_comments WHERE comment_id = 'APP-000001-c000001';`},
		{name: "ticket_comments_empty_bucket", table: "ticket_comments", emptyBucket: true},

		// local_claims
		{name: "local_claims_update", table: "local_claims", sql: `UPDATE local_claims SET claim_author = 'forged' WHERE ticket_id = 'APP-000001';`},
		{name: "local_claims_insert", table: "local_claims", sql: `INSERT INTO local_claims(ticket_id, bucket_id, token_digest, claim_author, claimed_at_ms, row_mac) VALUES ('APP-000002', 0, zeroblob(32), 'a', 1, X'00');`},
		{name: "local_claims_delete", table: "local_claims", sql: `DELETE FROM local_claims WHERE ticket_id = 'APP-000001';`},
		{name: "local_claims_empty_bucket", table: "local_claims", emptyBucket: true},

		// workspace_tallies
		{name: "workspace_tallies_update", table: "workspace_tallies", sql: `UPDATE workspace_tallies SET ticket_count = 99 WHERE state = 'open';`},
		{name: "workspace_tallies_insert", table: "workspace_tallies", sql: `INSERT INTO workspace_tallies(state, bucket_id, ticket_count, comment_count, row_mac) VALUES ('bogus', 0, 1, 0, X'00');`},
		{name: "workspace_tallies_delete", table: "workspace_tallies", sql: `DELETE FROM workspace_tallies WHERE state = 'closed';`},
		{name: "workspace_tallies_empty_bucket", table: "workspace_tallies", emptyBucket: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			dir := t.TempDir()
			store := sqlite.NewStore()
			info, _ := seedRichV2Workspace(t, store, dir, randBytes(t, 32))
			dbPath := filepath.Join(info.Path, "replica.npdb")
			if tc.emptyBucket {
				used := make(map[int]bool)
				conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadOnly)
				if err != nil {
					t.Fatalf("given open db: %v", err)
				}
				if err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`SELECT DISTINCT bucket_id FROM %s;`, tc.table), &sqlitex.ExecOptions{
					ResultFunc: func(stmt *zsqlite.Stmt) error {
						used[stmt.ColumnInt(0)] = true
						return nil
					},
				}); err != nil {
					t.Fatalf("given query used buckets: %v", err)
				}
				_ = conn.Close()
				emptyBid := -1
				for b := range 1024 {
					if !used[b] {
						emptyBid = b
						break
					}
				}
				if emptyBid < 0 {
					t.Fatalf("no empty bucket found for %s", tc.table)
				}
				execRawSQL(t, dbPath, `INSERT INTO integrity_buckets(table_name, bucket_id, bucket_mac) VALUES (?, ?, X'deadbeef');`, tc.table, emptyBid)
			} else {
				execRawSQL(t, dbPath, tc.sql)
			}

			// When
			rep, err := inspectPath(t, store, info.Path)
			// Then
			if err != nil {
				t.Fatalf("InspectIntegrity returned error: %v", err)
			}
			if tc.expectMetaFail {
				if !rep.MetadataFailed {
					t.Fatalf("expected MetadataFailed=true, got %+v", rep)
				}
				return
			}
			found := false
			for _, tf := range rep.TableFailures {
				if tf.TableName == tc.table {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected table failure for %q, got %+v", tc.table, rep)
			}
		})
	}
}

func TestStore_SchemaV2_SameLengthSaltFlipPostResetReplayAndVersionPrecedence(t *testing.T) {
	t.Run("SameLengthSaltFlip_FailsAsTampered", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		salt := randBytes(t, 32)
		info, _ := seedRichV2Workspace(t, store, dir, salt)
		flipped := bytes.Clone(salt)
		flipped[0] ^= 0xFF
		execRawSQL(t, filepath.Join(info.Path, "replica.npdb"), `UPDATE workspace_meta SET val_blob = ? WHERE key = 'salt';`, flipped)

		// When
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.ReadSession) error { return nil })
		rep, inspectErr := inspectPath(t, store, info.Path)

		// Then
		se, ok := errors.AsType[*core.StorageError](readErr)
		if !ok || se.Kind != core.StorageWorkspaceTampered {
			t.Fatalf("expected StorageWorkspaceTampered on flipped salt, got %v", readErr)
		}
		if inspectErr != nil || !rep.MetadataFailed {
			t.Fatalf("expected MetadataFailed=true on flipped salt, got rep=%+v err=%v", rep, inspectErr)
		}
	})

	t.Run("PostResetRowReplay_FailsAsTampered", func(t *testing.T) {
		// Given: capture a valid tickets row + integrity_buckets + integrity_tables before reset
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, _ := seedRichV2Workspace(t, store, dir, randBytes(t, 32))
		dbPath := filepath.Join(info.Path, "replica.npdb")

		type savedTicket struct {
			id, title, desc, ac, pri, state, author, authorLower string
			bid                                                  int
			parent                                               any
			createdAt                                            int64
			mac                                                  []byte
		}
		var savedTickets []savedTicket
		var savedBuckets []struct {
			bid int
			mac []byte
		}
		var savedTableMAC []byte

		conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadOnly)
		if err != nil {
			t.Fatalf("given open pre-reset db: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `SELECT ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, parent, created_at_ms, row_mac FROM tickets ORDER BY ticket_id;`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *zsqlite.Stmt) error {
				var st savedTicket
				st.id = stmt.ColumnText(0)
				st.bid = stmt.ColumnInt(1)
				st.title = stmt.ColumnText(2)
				st.desc = stmt.ColumnText(3)
				st.ac = stmt.ColumnText(4)
				st.pri = stmt.ColumnText(5)
				st.state = stmt.ColumnText(6)
				st.author = stmt.ColumnText(7)
				st.authorLower = stmt.ColumnText(8)
				if stmt.ColumnType(9) != zsqlite.TypeNull {
					st.parent = stmt.ColumnText(9)
				}
				st.createdAt = stmt.ColumnInt64(10)
				st.mac = make([]byte, stmt.ColumnLen(11))
				stmt.ColumnBytes(11, st.mac)
				savedTickets = append(savedTickets, st)
				return nil
			},
		}); err != nil {
			t.Fatalf("given read pre-reset tickets: %v", err)
		}
		if len(savedTickets) != 2 {
			t.Fatalf("expected 2 pre-reset tickets, got %d", len(savedTickets))
		}
		if err := sqlitex.ExecuteTransient(conn, `SELECT bucket_id, bucket_mac FROM integrity_buckets WHERE table_name = 'tickets';`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *zsqlite.Stmt) error {
				bm := make([]byte, stmt.ColumnLen(1))
				stmt.ColumnBytes(1, bm)
				savedBuckets = append(savedBuckets, struct {
					bid int
					mac []byte
				}{bid: stmt.ColumnInt(0), mac: bm})
				return nil
			},
		}); err != nil {
			t.Fatalf("given read pre-reset buckets: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `SELECT table_mac FROM integrity_tables WHERE table_name = 'tickets';`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *zsqlite.Stmt) error {
				savedTableMAC = make([]byte, stmt.ColumnLen(0))
				stmt.ColumnBytes(0, savedTableMAC)
				return nil
			},
		}); err != nil {
			t.Fatalf("given read pre-reset table_mac: %v", err)
		}
		_ = conn.Close()

		// Reset workspace (rotates salt), then replay the full pre-reset tickets snapshot
		if _, err := store.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, "rep-reset", randBytes(t, 32)); err != nil {
			t.Fatalf("given ResetWorkspace: %v", err)
		}
		for _, st := range savedTickets {
			execRawSQL(t, dbPath, `INSERT INTO tickets(ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, parent, created_at_ms, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
				st.id, st.bid, st.title, st.desc, st.ac, st.pri, st.state, st.author, st.authorLower, st.parent, st.createdAt, st.mac)
		}
		for _, sb := range savedBuckets {
			execRawSQL(t, dbPath, `INSERT OR REPLACE INTO integrity_buckets(table_name, bucket_id, bucket_mac) VALUES ('tickets', ?, ?);`, sb.bid, sb.mac)
		}
		execRawSQL(t, dbPath, `UPDATE integrity_tables SET table_mac = ? WHERE table_name = 'tickets';`, savedTableMAC)

		// When
		rep, err := inspectPath(t, store, info.Path)
		// Then
		if err != nil {
			t.Fatalf("InspectIntegrity: %v", err)
		}
		if len(rep.TableFailures) != 1 || rep.TableFailures[0].TableName != "tickets" || rep.TableFailures[0].FailingRows != len(savedTickets) {
			t.Fatalf("expected tickets failure with FailingRows=%d after post-reset replay, got %+v", len(savedTickets), rep)
		}
	})

	t.Run("UserVersionMismatchTakesPrecedenceOverBrokenMAC", func(t *testing.T) {
		versionCases := []struct {
			name     string
			ver      int
			wantKind core.StorageFailureKind
		}{
			{name: "version_zero_corrupt", ver: 0, wantKind: core.StorageWorkspaceCorrupt},
			{name: "version_negative_corrupt", ver: -5, wantKind: core.StorageWorkspaceCorrupt},
			{name: "version_one_upgrade_required", ver: 1, wantKind: core.StorageWorkspaceUpgradeRequired},
			{name: "version_three_incompatible", ver: 3, wantKind: core.StorageWorkspaceIncompatible},
		}
		for _, vc := range versionCases {
			t.Run(vc.name, func(t *testing.T) {
				// Given: valid v2 DB with broken workspace_meta MAC AND altered PRAGMA user_version
				dir := t.TempDir()
				store := sqlite.NewStore()
				info, _ := seedRichV2Workspace(t, store, dir, randBytes(t, 32))
				dbPath := filepath.Join(info.Path, "replica.npdb")
				execRawSQL(t, dbPath, `UPDATE workspace_meta SET val_text = 'TAMPERED' WHERE key = 'prefix';`)
				execRawSQL(t, dbPath, fmt.Sprintf(`PRAGMA user_version = %d;`, vc.ver))

				// When
				readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(core.ReadSession) error { return nil })

				// Then
				se, ok := errors.AsType[*core.StorageError](readErr)
				if !ok || se.Kind != vc.wantKind {
					t.Fatalf("user_version=%d: expected %v before MAC check, got %v", vc.ver, vc.wantKind, readErr)
				}
			})
		}
	})
}

func TestStore_SchemaV2_NullFTSDriftAndCommentBucketSearchVerification(t *testing.T) {
	t.Run("NullFTSColumns_DetectedByExcept", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, _ := seedRichV2Workspace(t, store, dir, randBytes(t, 32))
		dbPath := filepath.Join(info.Path, "replica.npdb")
		execRawSQL(t, dbPath, `UPDATE tickets_fts SET description = NULL WHERE ticket_id = 'APP-000001';`)

		// When
		rep1, err1 := inspectPath(t, store, info.Path)
		if err1 != nil {
			t.Fatalf("InspectIntegrity 1: %v", err1)
		}
		if err := repairSearchIndexPath(t, store, info.Path); err != nil {
			t.Fatalf("RebuildSearchIndex: %v", err)
		}
		repClean, errClean := inspectPath(t, store, info.Path)
		if errClean != nil || repClean.SearchIndexDrifted {
			t.Fatalf("expected clean FTS after RebuildSearchIndex before comment NULL test, got rep=%+v err=%v", repClean, errClean)
		}
		execRawSQL(t, dbPath, `UPDATE comments_fts SET body = NULL WHERE comment_id = 'APP-000001-c000001';`)
		rep2, err2 := inspectPath(t, store, info.Path)

		// Then
		if !rep1.SearchIndexDrifted {
			t.Fatalf("expected SearchIndexDrifted=true for NULL tickets_fts column, got %+v", rep1)
		}
		if err2 != nil || !rep2.SearchIndexDrifted {
			t.Fatalf("expected SearchIndexDrifted=true for NULL comments_fts column, got rep=%+v err=%v", rep2, err2)
		}
	})

	t.Run("SearchTicketsIncludeComments_VerifiesCommentBuckets", func(t *testing.T) {
		// Given: tickets table intact; comment body tampered in ticket_comments
		dir := t.TempDir()
		store := sqlite.NewStore()
		info, _ := seedRichV2Workspace(t, store, dir, randBytes(t, 32))
		execRawSQL(t, filepath.Join(info.Path, "replica.npdb"), `UPDATE ticket_comments SET body = 'Tampered body' WHERE comment_id = 'APP-000001-c000001';`)

		// When
		err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(r core.ReadSession) error {
			_, sErr := searchTicketIDs(r, "HiddenNeedle", true)
			return sErr
		})

		// Then
		se, ok := errors.AsType[*core.StorageError](err)
		if !ok || se.Kind != core.StorageWorkspaceTampered {
			t.Fatalf("expected StorageWorkspaceTampered when comment bucket tampered, got %v", err)
		}
	})
}

func TestStore_SchemaV2_InitWorkspaceAtomicityConcurrencyAndSaltValidation(t *testing.T) {
	t.Run("InvalidSaltLength_RejectedWithoutStrandedNPDir", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		store := sqlite.NewStore()

		// When
		_, initErr := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", []byte("short"))

		// Then
		se, ok := errors.AsType[*core.StorageError](initErr)
		if !ok || se.Kind != core.StorageIOError {
			t.Fatalf("expected StorageIOError for short salt, got %v", initErr)
		}
		if _, statErr := os.Stat(filepath.Join(dir, ".np")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("expected no stranded .np directory, statErr=%v", statErr)
		}

		// Also verify ResetWorkspace and UpgradeWorkspace reject invalid salt length
		validInfo, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", randBytes(t, 32))
		if err != nil {
			t.Fatalf("valid InitWorkspace: %v", err)
		}
		_, resetErr := store.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: validInfo.Path}, "rep-2", []byte("short"))
		seR, okR := errors.AsType[*core.StorageError](resetErr)
		if !okR || seR.Kind != core.StorageIOError {
			t.Fatalf("expected StorageIOError from ResetWorkspace for short salt, got %v", resetErr)
		}
		_, upgErr := store.Upgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: validInfo.Path}, "rep-2", []byte("short"), 0)
		seU, okU := errors.AsType[*core.StorageError](upgErr)
		if !okU || seU.Kind != core.StorageIOError {
			t.Fatalf("expected StorageIOError from UpgradeWorkspace for short salt, got %v", upgErr)
		}
	})

	t.Run("ConcurrentInitWorkspace_ExactlyOneSucceedsOthersAlreadyExists", func(t *testing.T) {
		for _, precreateEmptyNP := range []bool{false, true} {
			name := "fresh_dir"
			if precreateEmptyNP {
				name = "existing_empty_np"
			}
			t.Run(name, func(t *testing.T) {
				// Given
				dir := t.TempDir()
				if precreateEmptyNP {
					if err := os.MkdirAll(filepath.Join(dir, ".np"), 0o750); err != nil {
						t.Fatalf("given mkdir .np: %v", err)
					}
				}
				store := sqlite.NewStore()
				const workers = 6
				errs := make([]error, workers)
				var wg sync.WaitGroup
				start := make(chan struct{})

				// When
				for i := range workers {
					wg.Go(func() {
						<-start
						_, errs[i] = store.InitWorkspace(t.Context(), dir, "APP", fmt.Sprintf("rep-%d", i), randBytes(t, 32))
					})
				}
				close(start)
				wg.Wait()

				// Then
				successes := 0
				alreadyExists := 0
				for i, err := range errs {
					if err == nil {
						successes++
						continue
					}
					ce, ok := errors.AsType[*core.Error](err)
					if ok && ce.Category == core.CategoryAlreadyExists {
						alreadyExists++
						continue
					}
					t.Fatalf("worker %d returned unexpected error: %v", i, err)
				}
				if successes != 1 || alreadyExists != workers-1 {
					t.Fatalf("expected 1 success and %d already_exists, got %d / %d", workers-1, successes, alreadyExists)
				}
				rep, iErr := inspectPath(t, store, filepath.Join(dir, ".np"))
				if iErr != nil || !cmp.Equal(core.IntegrityReport{WorkspacePath: rep.WorkspacePath}, rep) {
					t.Fatalf("expected clean integrity after concurrent init, got rep=%+v err=%v", rep, iErr)
				}
			})
		}
	})
}

// --- Frozen Schema v1 fixture builder (independent of sqlite.Store.InitWorkspace) ---

func buildFrozenV1Workspace(t *testing.T, rootDir, prefix, replicaID string, salt []byte, metaHLC crdt.HLC, ops []crdt.Operation, claims []core.ClaimRecord) string {
	t.Helper()
	npDir := filepath.Join(rootDir, ".np")
	if err := os.MkdirAll(npDir, 0o750); err != nil {
		t.Fatalf("mkdir v1 .np: %v", err)
	}
	dbPath := filepath.Join(npDir, "replica.npdb")
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite|zsqlite.OpenCreate)
	if err != nil {
		t.Fatalf("open v1 db: %v", err)
	}
	defer func() { _ = conn.Close() }()

	v1DDL := []string{
		`PRAGMA journal_mode=wal;`,
		`PRAGMA user_version = 1;`,
		`CREATE TABLE workspace_meta (key TEXT PRIMARY KEY, val_text TEXT, val_int INTEGER, val_blob BLOB, row_mac BLOB NOT NULL);`,
		`CREATE TABLE operations (op_id TEXT PRIMARY KEY, seq INTEGER NOT NULL, op_blob BLOB NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE INDEX idx_operations_seq ON operations(seq);`,
		`CREATE TABLE tickets (ticket_id TEXT PRIMARY KEY, title TEXT NOT NULL, description TEXT NOT NULL, acceptance_criteria TEXT NOT NULL, priority TEXT NOT NULL, state TEXT NOT NULL, author TEXT NOT NULL, parent TEXT, created_at_ms INTEGER NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE ticket_labels (pk TEXT PRIMARY KEY, ticket_id TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE ticket_relationships (pk TEXT PRIMARY KEY, kind TEXT NOT NULL, a_id TEXT NOT NULL, b_id TEXT NOT NULL, value TEXT NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE ticket_comments (comment_id TEXT PRIMARY KEY, ticket_id TEXT NOT NULL, author TEXT NOT NULL, body TEXT NOT NULL, created_at_ms INTEGER NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE local_claims (ticket_id TEXT PRIMARY KEY, token_digest BLOB NOT NULL, claim_author TEXT NOT NULL, claimed_at_ms INTEGER NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE integrity_buckets (table_name TEXT NOT NULL, bucket_id INTEGER NOT NULL, bucket_mac BLOB NOT NULL, PRIMARY KEY (table_name, bucket_id));`,
		`CREATE TABLE integrity_tables (table_name TEXT PRIMARY KEY, table_mac BLOB NOT NULL);`,
		`CREATE VIRTUAL TABLE tickets_fts USING fts5(ticket_id UNINDEXED, title, description, acceptance_criteria, author);`,
		`CREATE VIRTUAL TABLE comments_fts USING fts5(comment_id UNINDEXED, ticket_id UNINDEXED, author, body);`,
	}
	for _, stmt := range v1DDL {
		if err := sqlitex.ExecuteTransient(conn, stmt, nil); err != nil {
			t.Fatalf("v1 ddl %q: %v", stmt, err)
		}
	}

	key, err := hkdf.Key(sha3.New256, []byte("nitpicking-local-workspace-integrity-v1-secret"), salt, "nitpicking-integrity-v1", 32)
	if err != nil {
		t.Fatalf("hkdf v1: %v", err)
	}
	v1Hash := func() hash.Hash { return sha3.New256() }
	writeLP := func(m hash.Hash, d []byte) {
		var b4 [4]byte
		binary.BigEndian.PutUint32(b4[:], uint32(len(d)))
		_, _ = m.Write(b4[:])
		_, _ = m.Write(d)
	}
	rowMAC := func(tbl string, vals []any) []byte {
		m := hmac.New(v1Hash, key)
		writeLP(m, []byte(tbl))
		var b4 [4]byte
		var b8 [8]byte
		for _, v := range vals {
			switch x := v.(type) {
			case nil:
				_, _ = m.Write([]byte{0x00})
			case int64:
				_, _ = m.Write([]byte{0x01})
				binary.BigEndian.PutUint64(b8[:], uint64(x))
				_, _ = m.Write(b8[:])
			case string:
				_, _ = m.Write([]byte{0x02})
				binary.BigEndian.PutUint32(b4[:], uint32(len(x)))
				_, _ = m.Write(b4[:])
				_, _ = m.Write([]byte(x))
			case []byte:
				_, _ = m.Write([]byte{0x03})
				binary.BigEndian.PutUint32(b4[:], uint32(len(x)))
				_, _ = m.Write(b4[:])
				_, _ = m.Write(x)
			default:
				t.Fatalf("unsupported v1 col type %T", v)
			}
		}
		return m.Sum(nil)
	}
	bucketOf := func(pk string) int {
		sum := sha3.Sum256([]byte(pk))
		return int(binary.BigEndian.Uint64(sum[:8]) % 1024)
	}
	bucketMAC := func(tbl string, bid int, rms [][]byte) []byte {
		m := hmac.New(v1Hash, key)
		writeLP(m, []byte(tbl))
		var b4 [4]byte
		binary.BigEndian.PutUint32(b4[:], uint32(bid))
		_, _ = m.Write(b4[:])
		binary.BigEndian.PutUint32(b4[:], uint32(len(rms)))
		_, _ = m.Write(b4[:])
		for _, rm := range rms {
			writeLP(m, rm)
		}
		return m.Sum(nil)
	}
	recomputeV1 := func(tbl, pkCol string) {
		bucketRows := make(map[int][][]byte)
		if err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`SELECT %s, row_mac FROM %s ORDER BY %s;`, pkCol, tbl, pkCol), &sqlitex.ExecOptions{
			ResultFunc: func(stmt *zsqlite.Stmt) error {
				pk := stmt.ColumnText(0)
				rm := make([]byte, stmt.ColumnLen(1))
				stmt.ColumnBytes(1, rm)
				b := bucketOf(pk)
				bucketRows[b] = append(bucketRows[b], rm)
				return nil
			},
		}); err != nil {
			t.Fatalf("v1 load %s: %v", tbl, err)
		}
		stored := make(map[int][]byte)
		for b := range 1024 {
			if len(bucketRows[b]) == 0 {
				continue
			}
			bm := bucketMAC(tbl, b, bucketRows[b])
			stored[b] = bm
			if err := sqlitex.ExecuteTransient(conn, `INSERT INTO integrity_buckets(table_name, bucket_id, bucket_mac) VALUES (?, ?, ?);`, &sqlitex.ExecOptions{
				Args: []any{tbl, b, bm},
			}); err != nil {
				t.Fatalf("v1 insert bucket %s/%d: %v", tbl, b, err)
			}
		}
		tm := hmac.New(v1Hash, key)
		writeLP(tm, []byte(tbl))
		var b4 [4]byte
		binary.BigEndian.PutUint32(b4[:], 1024)
		_, _ = tm.Write(b4[:])
		for b := range 1024 {
			bm, ok := stored[b]
			if !ok {
				bm = bucketMAC(tbl, b, nil)
			}
			writeLP(tm, bm)
		}
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO integrity_tables(table_name, table_mac) VALUES (?, ?);`, &sqlitex.ExecOptions{
			Args: []any{tbl, tm.Sum(nil)},
		}); err != nil {
			t.Fatalf("v1 insert table_mac %s: %v", tbl, err)
		}
	}

	// Insert workspace_meta
	metaRows := [][]any{
		{"salt", nil, nil, salt},
		{"prefix", prefix, nil, nil},
		{"replica_id", replicaID, nil, nil},
		{"hlc_physical_ms", nil, int64(metaHLC.PhysicalMS), nil},
		{"hlc_logical_counter", nil, int64(metaHLC.LogicalCounter), nil},
	}
	for _, r := range metaRows {
		mac := rowMAC("workspace_meta", r)
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO workspace_meta(key, val_text, val_int, val_blob, row_mac) VALUES (?, ?, ?, ?, ?);`, &sqlitex.ExecOptions{
			Args: append(r, mac),
		}); err != nil {
			t.Fatalf("v1 insert meta: %v", err)
		}
	}

	// Insert operations
	for i, op := range ops {
		blob, err := json.Marshal(op)
		if err != nil {
			t.Fatalf("marshal op: %v", err)
		}
		mac := rowMAC("operations", []any{op.OpID, int64(i), blob})
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO operations(op_id, seq, op_blob, row_mac) VALUES (?, ?, ?, ?);`, &sqlitex.ExecOptions{
			Args: []any{op.OpID, int64(i), blob, mac},
		}); err != nil {
			t.Fatalf("v1 insert op: %v", err)
		}
	}

	// Insert materialized tables
	reduced := crdt.Reduce(ops)
	for tid, mt := range reduced.Tickets {
		var parentArg any
		if mt.Parent != nil {
			parentArg = *mt.Parent
		}
		mac := rowMAC("tickets", []any{tid, mt.Title, mt.Description, mt.AcceptanceCriteria, string(mt.Priority), string(mt.State), mt.Author, parentArg, int64(mt.CreatedAtMS)})
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO tickets(ticket_id, title, description, acceptance_criteria, priority, state, author, parent, created_at_ms, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`, &sqlitex.ExecOptions{
			Args: []any{tid, mt.Title, mt.Description, mt.AcceptanceCriteria, string(mt.Priority), string(mt.State), mt.Author, parentArg, int64(mt.CreatedAtMS), mac},
		}); err != nil {
			t.Fatalf("v1 insert ticket: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO tickets_fts(ticket_id, title, description, acceptance_criteria, author) VALUES (?, ?, ?, ?, ?);`, &sqlitex.ExecOptions{
			Args: []any{tid, mt.Title, mt.Description, mt.AcceptanceCriteria, mt.Author},
		}); err != nil {
			t.Fatalf("v1 insert tickets_fts: %v", err)
		}
		for k, v := range mt.Labels {
			pk := tid + "\x00" + crdt.ASCIILower(k)
			lmac := rowMAC("ticket_labels", []any{pk, tid, k, v})
			if err := sqlitex.ExecuteTransient(conn, `INSERT INTO ticket_labels(pk, ticket_id, key, value, row_mac) VALUES (?, ?, ?, ?, ?);`, &sqlitex.ExecOptions{
				Args: []any{pk, tid, k, v, lmac},
			}); err != nil {
				t.Fatalf("v1 insert label: %v", err)
			}
		}
		for _, c := range mt.Comments {
			cmac := rowMAC("ticket_comments", []any{c.CommentID, tid, c.Author, c.Body, int64(c.CreatedAtMS)})
			if err := sqlitex.ExecuteTransient(conn, `INSERT INTO ticket_comments(comment_id, ticket_id, author, body, created_at_ms, row_mac) VALUES (?, ?, ?, ?, ?, ?);`, &sqlitex.ExecOptions{
				Args: []any{c.CommentID, tid, c.Author, c.Body, int64(c.CreatedAtMS), cmac},
			}); err != nil {
				t.Fatalf("v1 insert comment: %v", err)
			}
			if err := sqlitex.ExecuteTransient(conn, `INSERT INTO comments_fts(comment_id, ticket_id, author, body) VALUES (?, ?, ?, ?);`, &sqlitex.ExecOptions{
				Args: []any{c.CommentID, tid, c.Author, c.Body},
			}); err != nil {
				t.Fatalf("v1 insert comments_fts: %v", err)
			}
		}
	}
	for _, e := range reduced.ActiveBlockedBy {
		pk := "blk\x00" + e[0] + "\x00" + e[1]
		rmac := rowMAC("ticket_relationships", []any{pk, "blocked_by", e[0], e[1], "active"})
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO ticket_relationships(pk, kind, a_id, b_id, value, row_mac) VALUES (?, ?, ?, ?, ?, ?);`, &sqlitex.ExecOptions{
			Args: []any{pk, "blocked_by", e[0], e[1], "active", rmac},
		}); err != nil {
			t.Fatalf("v1 insert blocked_by: %v", err)
		}
	}
	for _, p := range reduced.ActiveRelated {
		pk := "rel\x00" + p[0] + "\x00" + p[1]
		rmac := rowMAC("ticket_relationships", []any{pk, "related_to", p[0], p[1], "present"})
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO ticket_relationships(pk, kind, a_id, b_id, value, row_mac) VALUES (?, ?, ?, ?, ?, ?);`, &sqlitex.ExecOptions{
			Args: []any{pk, "related_to", p[0], p[1], "present", rmac},
		}); err != nil {
			t.Fatalf("v1 insert related_to: %v", err)
		}
	}
	for _, cl := range claims {
		cmac := rowMAC("local_claims", []any{cl.TicketID, cl.TokenDigest[:], cl.ClaimAuthor, cl.ClaimedAtMS})
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO local_claims(ticket_id, token_digest, claim_author, claimed_at_ms, row_mac) VALUES (?, ?, ?, ?, ?);`, &sqlitex.ExecOptions{
			Args: []any{cl.TicketID, cl.TokenDigest[:], cl.ClaimAuthor, cl.ClaimedAtMS, cmac},
		}); err != nil {
			t.Fatalf("v1 insert claim: %v", err)
		}
	}

	recomputeV1("workspace_meta", "key")
	recomputeV1("operations", "op_id")
	recomputeV1("tickets", "ticket_id")
	recomputeV1("ticket_labels", "pk")
	recomputeV1("ticket_relationships", "pk")
	recomputeV1("ticket_comments", "comment_id")
	recomputeV1("local_claims", "ticket_id")
	return npDir
}

func sampleLegacyV1OpsAndClaims() ([]crdt.Operation, []core.ClaimRecord) {
	c1 := "op-leg-1"
	ops := []crdt.Operation{
		{
			OpID:       c1,
			ReplicaID:  "rep-v1",
			HLC:        crdt.HLC{PhysicalMS: 5000, LogicalCounter: 0},
			WallTimeMS: 5000,
			Author:     "alice",
			TicketID:   "LEG-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Legacy One", Description: "From v1", Priority: crdt.PriorityP1, State: crdt.StateOpen},
		},
		{
			OpID:       "op-leg-2",
			ReplicaID:  "rep-v1",
			HLC:        crdt.HLC{PhysicalMS: 5001, LogicalCounter: 0},
			WallTimeMS: 5001,
			Author:     "bob",
			TicketID:   "LEG-000002",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Legacy Two", Priority: crdt.PriorityP2, State: crdt.StateClosed},
		},
		{
			OpID:         "op-leg-3",
			CausalParent: &c1,
			ReplicaID:    "rep-v1",
			HLC:          crdt.HLC{PhysicalMS: 5002, LogicalCounter: 0},
			WallTimeMS:   5002,
			Author:       "alice",
			TicketID:     "LEG-000001",
			OpType:       crdt.OpCommentAdd,
			Payload:      crdt.Payload{CommentID: "LEG-000001-c000001", CommentBody: "Legacy comment"},
		},
	}
	claims := []core.ClaimRecord{
		{
			TicketID:    "LEG-000001",
			TokenDigest: core.HashClaimToken("LEG-000001", "v1-tok-1"),
			ClaimAuthor: "alice",
			ClaimedAtMS: 5100,
		},
		{
			TicketID:    "LEG-000002",
			TokenDigest: core.HashClaimToken("LEG-000002", "v1-tok-2"),
			ClaimAuthor: "bob",
			ClaimedAtMS: 5200,
		},
	}
	return ops, claims
}

func TestStore_LegacyV1_UpgradeRejectionAndReset(t *testing.T) {
	t.Run("OrdinaryCommandsRejectV1WithoutAutoUpgrade", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		ops, claims := sampleLegacyV1OpsAndClaims()
		npDir := buildFrozenV1Workspace(t, dir, "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 6000, LogicalCounter: 1}, ops, claims)
		store := sqlite.NewStore()

		// When
		discErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir, CWD: dir}, func(core.ReadSession) error { return nil })
		readErr := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, func(core.ReadSession) error { return nil })
		writeErr := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, func(core.WriteSession) error { return nil })
		rebuildErr := repairSearchIndexPath(t, store, npDir)
		rep, inspectErr := inspectPath(t, store, npDir)

		// Then
		for name, got := range map[string]error{
			"DiscoverWorkspace":  discErr,
			"Read":               readErr,
			"Write":              writeErr,
			"RebuildSearchIndex": rebuildErr,
		} {
			se, ok := errors.AsType[*core.StorageError](got)
			if !ok || se.Kind != core.StorageWorkspaceUpgradeRequired {
				t.Fatalf("%s: expected StorageWorkspaceUpgradeRequired, got %v", name, got)
			}
		}
		if inspectErr != nil || rep.OpenError == nil || rep.OpenError.Kind != core.StorageWorkspaceUpgradeRequired {
			t.Fatalf("expected InspectIntegrity StorageWorkspaceUpgradeRequired, got rep=%+v err=%v", rep, inspectErr)
		}
	})

	t.Run("TamperedV1Table_RejectedByPlanAndUpgrade", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		ops, claims := sampleLegacyV1OpsAndClaims()
		npDir := buildFrozenV1Workspace(t, dir, "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 6000, LogicalCounter: 0}, ops, claims)
		execRawSQL(t, filepath.Join(npDir, "replica.npdb"), `UPDATE tickets SET title = 'Tampered v1' WHERE ticket_id = 'LEG-000001';`)
		store := sqlite.NewStore()

		// When
		_, planErr := store.PlanWorkspaceUpgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir})
		_, upgErr := store.Upgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, "rep-v2", randBytes(t, 32), 0)

		// Then
		for name, got := range map[string]error{"PlanUpgrade": planErr, "UpgradeWorkspace": upgErr} {
			se, ok := errors.AsType[*core.StorageError](got)
			if !ok || se.Kind != core.StorageWorkspaceTampered {
				t.Fatalf("%s: expected StorageWorkspaceTampered, got %v", name, got)
			}
		}
	})

	t.Run("AtomicV1ToV2UpgradeAndIdempotentReRun", func(t *testing.T) {
		// Given: v1 workspace with higher meta HLC than ops and 2 active claims
		dir := t.TempDir()
		oldSalt := randBytes(t, 32)
		newSalt := randBytes(t, 32)
		ops, claims := sampleLegacyV1OpsAndClaims()
		wantHLC := crdt.HLC{PhysicalMS: 9000, LogicalCounter: 7}
		npDir := buildFrozenV1Workspace(t, dir, "LEG", "rep-v1", oldSalt, wantHLC, ops, claims)
		store := sqlite.NewStore()

		// When: plan, upgrade, then verify and re-run idempotently with a new claim
		plan, err := store.PlanWorkspaceUpgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir})
		if err != nil {
			t.Fatalf("PlanUpgrade failed: %v", err)
		}
		res, err := store.Upgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, "rep-v2", newSalt, 0)
		if err != nil {
			t.Fatalf("UpgradeWorkspace failed: %v", err)
		}

		// Then: plan and upgrade metadata match
		if plan.AlreadyCurrent || plan.FromVersion != 1 || plan.ToVersion != sqlite.CurrentVersion || plan.Prefix != "LEG" || plan.OperationCount != len(ops) || plan.ActiveClaims != 2 {
			t.Fatalf("unexpected v1 plan: %+v", plan)
		}
		if res.AlreadyCurrent || res.FromVersion != 1 || res.ToVersion != sqlite.CurrentVersion || res.OperationCount != len(ops) || res.BrokenClaims != 2 {
			t.Fatalf("unexpected upgrade result: %+v", res)
		}
		if res.Info.Prefix != "LEG" || res.Info.ReplicaID != "rep-v2" || res.Info.HLC != wantHLC {
			t.Fatalf("unexpected upgraded workspace info: %+v", res.Info)
		}

		// Verify integrity, operations, cleared claims, and rotated salt
		rep, err := inspectPath(t, store, npDir)
		if err != nil || !cmp.Equal(core.IntegrityReport{WorkspacePath: rep.WorkspacePath}, rep) {
			t.Fatalf("expected clean integrity after upgrade, got rep=%+v err=%v", rep, err)
		}
		var gotSalt []byte
		connSalt, err := zsqlite.OpenConn(filepath.Join(npDir, "replica.npdb"), zsqlite.OpenReadOnly)
		if err != nil {
			t.Fatalf("open upgraded db for salt check: %v", err)
		}
		if err := sqlitex.ExecuteTransient(connSalt, `SELECT val_blob FROM workspace_meta WHERE key = 'salt';`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *zsqlite.Stmt) error {
				gotSalt = make([]byte, stmt.ColumnLen(0))
				stmt.ColumnBytes(0, gotSalt)
				return nil
			},
		}); err != nil {
			t.Fatalf("read upgraded salt: %v", err)
		}
		_ = connSalt.Close()
		if !bytes.Equal(gotSalt, newSalt) || bytes.Equal(gotSalt, oldSalt) {
			t.Fatalf("expected rotated salt in workspace_meta after upgrade")
		}
		var gotOps []crdt.Operation
		var gotClaims []core.ClaimRecord
		if err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, func(r core.ReadSession) error {
			var rErr error
			gotOps, rErr = r.AllOperations()
			if rErr != nil {
				return rErr
			}
			gotClaims, rErr = r.ListClaims()
			return rErr
		}); err != nil {
			t.Fatalf("Read after upgrade: %v", err)
		}
		if diff := cmp.Diff(ops, gotOps, cmpopts.EquateEmpty()); diff != "" {
			t.Fatalf("upgraded operations mismatch (-want +got):\n%s", diff)
		}
		if len(gotClaims) != 0 {
			t.Fatalf("expected all claims cleared after upgrade, got %d", len(gotClaims))
		}

		// Add a claim on v2, then verify PlanUpgrade & UpgradeWorkspace are idempotent and preserve it
		if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, func(w core.WriteSession) error {
			return w.PutClaim(core.ClaimRecord{
				TicketID:    "LEG-000001",
				TokenDigest: core.HashClaimToken("LEG-000001", "v2-tok"),
				ClaimAuthor: "carol",
				ClaimedAtMS: 9500,
			})
		}); err != nil {
			t.Fatalf("PutClaim on v2: %v", err)
		}
		plan2, err := store.PlanWorkspaceUpgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir})
		if err != nil || !plan2.AlreadyCurrent || plan2.FromVersion != sqlite.CurrentVersion {
			t.Fatalf("expected idempotent v2 plan, got plan=%+v err=%v", plan2, err)
		}
		res2, err := store.Upgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, "rep-unused", randBytes(t, 32), 0)
		if err != nil || !res2.AlreadyCurrent || res2.Info.ReplicaID != "rep-v2" || res2.BrokenClaims != 0 {
			t.Fatalf("expected idempotent v2 upgrade preserving replica_id, got res=%+v err=%v", res2, err)
		}
		if err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, func(r core.ReadSession) error {
			var rErr error
			gotClaims, rErr = r.ListClaims()
			return rErr
		}); err != nil {
			t.Fatalf("Read after idempotent upgrade: %v", err)
		}
		if len(gotClaims) != 1 || gotClaims[0].TicketID != "LEG-000001" {
			t.Fatalf("expected v2 claim preserved by idempotent upgrade, got %+v", gotClaims)
		}
	})

	t.Run("UpgradeWorkspace_PreservesOpHLCCeilingWhenOpsExceedMetaHLC", func(t *testing.T) {
		// Given: v1 workspace whose meta HLC (1000) is lower than max op HLC (5002)
		dir := t.TempDir()
		ops, claims := sampleLegacyV1OpsAndClaims()
		npDir := buildFrozenV1Workspace(t, dir, "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0}, ops, claims)
		store := sqlite.NewStore()

		// When
		res, err := store.Upgrade(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir}, "rep-v2", randBytes(t, 32), 0)
		// Then
		if err != nil {
			t.Fatalf("UpgradeWorkspace failed: %v", err)
		}
		wantCeiling := crdt.HLC{PhysicalMS: 5002, LogicalCounter: 0}
		if res.Info.HLC != wantCeiling {
			t.Fatalf("expected monotonic HLC ceiling %+v from operations, got %+v", wantCeiling, res.Info.HLC)
		}
	})

	t.Run("ResetWorkspace_RecoversTamperedTableV1AndRejectsTamperedMetaV1", func(t *testing.T) {
		// Given: v1 workspace with tampered tickets table (but intact workspace_meta)
		dir1 := t.TempDir()
		ops, claims := sampleLegacyV1OpsAndClaims()
		npDir1 := buildFrozenV1Workspace(t, dir1, "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 5500}, ops, claims)
		execRawSQL(t, filepath.Join(npDir1, "replica.npdb"), `UPDATE tickets SET title = 'Corrupt' WHERE ticket_id = 'LEG-000001';`)

		// Given: second v1 workspace with tampered workspace_meta
		dir2 := t.TempDir()
		npDir2 := buildFrozenV1Workspace(t, dir2, "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 5500}, ops, claims)
		execRawSQL(t, filepath.Join(npDir2, "replica.npdb"), `UPDATE workspace_meta SET val_text = 'EVIL' WHERE key = 'prefix';`)

		store := sqlite.NewStore()

		// When
		resetInfo, resetErr := store.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir1}, "rep-reset", randBytes(t, 32))
		_, metaErr := store.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: npDir2}, "rep-reset-2", randBytes(t, 32))

		// Then
		if resetErr != nil {
			t.Fatalf("ResetWorkspace on tampered-table v1 failed: %v", resetErr)
		}
		if resetInfo.Prefix != "LEG" || resetInfo.ReplicaID != "rep-reset" {
			t.Fatalf("unexpected reset info: %+v", resetInfo)
		}
		rep, err := inspectPath(t, store, npDir1)
		if err != nil || !cmp.Equal(core.IntegrityReport{WorkspacePath: rep.WorkspacePath}, rep) {
			t.Fatalf("expected clean v2 integrity after v1 reset, got rep=%+v err=%v", rep, err)
		}
		se, ok := errors.AsType[*core.StorageError](metaErr)
		if !ok || se.Kind != core.StorageWorkspaceTampered {
			t.Fatalf("expected StorageWorkspaceTampered on tampered-meta v1 reset, got %v", metaErr)
		}
	})
}
