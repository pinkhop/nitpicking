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

	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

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

	err = store.Write(t.Context(), info.Path, func(w core.WorkspaceWriter) error {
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
	if err := store.Read(t.Context(), info.Path, func(r core.WorkspaceReader) error {
		var sErr error
		hits, sErr = r.SearchTickets("Seed", false)
		return sErr
	}); err != nil {
		t.Fatalf("SearchTickets: %v", err)
	}
	if len(hits) != 1 || hits[0] != "APP-000001" {
		t.Fatalf("expected FTS5 hit APP-000001, got %v", hits)
	}

	// When: tamper with local_claims out-of-band (delete claim row)
	dbPath := filepath.Join(info.Path, "replica.npdb")
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite|zsqlite.OpenURI)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if err := sqlitex.ExecuteTransient(conn, `DELETE FROM local_claims;`, nil); err != nil {
		t.Fatalf("raw delete: %v", err)
	}
	_ = conn.Close()

	// Then: Read detects tampering and InspectIntegrity reports local_claims failure
	readErr := store.Read(t.Context(), info.Path, func(r core.WorkspaceReader) error {
		_, lErr := r.ListClaims()
		return lErr
	})
	var se *core.StorageError
	if !errors.As(readErr, &se) || se.Kind != core.StorageWorkspaceTampered {
		t.Fatalf("expected StorageWorkspaceTampered, got %v", readErr)
	}
	rep, err := store.InspectIntegrity(t.Context(), info.Path)
	if err != nil {
		t.Fatalf("InspectIntegrity: %v", err)
	}
	if len(rep.TableFailures) != 1 || rep.TableFailures[0].TableName != "local_claims" {
		t.Fatalf("expected local_claims failure, got %+v", rep)
	}

	// When: ResetWorkspace rotates salt and clears tables
	newInfo, err := store.ResetWorkspace(t.Context(), info.Path, "rep-2", randBytes(t, 32))
	if err != nil {
		t.Fatalf("ResetWorkspace: %v", err)
	}
	if newInfo.ReplicaID != "rep-2" || newInfo.Prefix != "APP" {
		t.Fatalf("unexpected reset info: %+v", newInfo)
	}
	repAfter, err := store.InspectIntegrity(t.Context(), info.Path)
	if err != nil || len(repAfter.TableFailures) != 0 || repAfter.MetadataFailed {
		t.Fatalf("expected clean integrity after reset, got err=%v rep=%+v", err, repAfter)
	}

	// When: bump PRAGMA user_version > 1
	conn2, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite|zsqlite.OpenURI)
	if err != nil {
		t.Fatalf("raw open 2: %v", err)
	}
	if err := sqlitex.ExecuteTransient(conn2, `PRAGMA user_version = 99;`, nil); err != nil {
		t.Fatalf("bump user_version: %v", err)
	}
	_ = conn2.Close()

	// Then: Read returns StorageWorkspaceIncompatible before MAC check
	verErr := store.Read(t.Context(), info.Path, func(r core.WorkspaceReader) error { return nil })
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
	holder, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite|zsqlite.OpenURI)
	if err != nil {
		t.Fatalf("holder open: %v", err)
	}
	defer func() { _ = holder.Close() }()
	if err := sqlitex.ExecuteTransient(holder, `BEGIN EXCLUSIVE;`, nil); err != nil {
		t.Fatalf("holder begin exclusive: %v", err)
	}

	// When
	writeErr := store.Write(t.Context(), info.Path, func(w core.WorkspaceWriter) error { return nil })

	// Then
	var se *core.StorageError
	if !errors.As(writeErr, &se) || se.Kind != core.StorageLockTimeout {
		t.Fatalf("expected StorageLockTimeout, got %v", writeErr)
	}
	_ = os.RemoveAll(dir)
}
