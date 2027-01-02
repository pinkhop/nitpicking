//go:build boundary

package sqlite

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

type forgedTextClock struct{}

func (forgedTextClock) NowUTC() time.Time { return time.UnixMilli(2000).UTC() }

type forgedTextRNG struct{}

func (forgedTextRNG) Read(p []byte) error {
	clear(p)
	return nil
}

// newWorkspaceWithForgedRow returns a service for a workspace with one ticket, APP-000001, whose
// operations are intact. forge then changes a row of table, whose primary key is pk, and the
// bucket and table MACs are made valid again. forge must store a valid row MAC.
func newWorkspaceWithForgedRow(t *testing.T, table, pk string, forge func(conn *sqlite.Conn, key []byte, bucketID int) error) (*core.Service, core.SharedOptions) {
	t.Helper()
	dir := t.TempDir()
	salt := make([]byte, saltByteLength)
	store := NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", salt)
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		op := crdt.Operation{
			OpID:       "op-1",
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: 1000},
			WallTimeMS: 1000,
			Author:     "alice",
			TicketID:   "APP-000001",
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Original", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		return w.AppendOperations([]crdt.Operation{op}, op.HLC)
	}); err != nil {
		t.Fatalf("given AppendOperations: %v", err)
	}

	key, err := deriveIntegrityKey(salt)
	if err != nil {
		t.Fatalf("given deriveIntegrityKey: %v", err)
	}
	conn, err := sqlite.OpenConn(filepath.Join(info.Path, dbFilename), sqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open db: %v", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Errorf("given close db: %v", err)
		}
	}()
	bucketID := bucketOf(pk)
	if err := forge(conn, key, bucketID); err != nil {
		t.Fatalf("given forge row: %v", err)
	}
	if err := recomputeTableIntegrity(conn, key, table, map[int]bool{bucketID: true}); err != nil {
		t.Fatalf("given sign %s: %v", table, err)
	}

	svc := core.NewService(store, store, store, store, filesystem.BundleFiles{}, forgedTextClock{}, forgedTextRNG{})
	return svc, core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: dir}
}

// newWorkspaceWithForgedTitleRow is newWorkspaceWithForgedRow for the title of APP-000001.
func newWorkspaceWithForgedTitleRow(t *testing.T, forgedTitle string) (*core.Service, core.SharedOptions) {
	t.Helper()
	return newWorkspaceWithForgedRow(t, "tickets", "APP-000001", func(conn *sqlite.Conn, key []byte, bucketID int) error {
		mac := computeRowMAC(key, "tickets", []colVal{
			textCol("APP-000001"), intCol(int64(bucketID)), textCol(forgedTitle), textCol(""), textCol(""),
			textCol("P2"), textCol("open"), textCol("alice"), textCol("alice"), nullCol(), intCol(1000),
		})
		return sqlitex.ExecuteTransient(conn, `UPDATE tickets SET title = ?, row_mac = ? WHERE ticket_id = 'APP-000001';`,
			&sqlitex.ExecOptions{Args: []any{forgedTitle, mac}})
	})
}

func TestStore_ForgedRowWithValidMAC_LegalTitle_IsReadable(t *testing.T) {
	// Given: a forged row whose title is legal, which proves that the forged MACs are valid.
	svc, shared := newWorkspaceWithForgedTitleRow(t, "Forged")

	// When
	view, err := svc.TicketShow(t.Context(), shared, "APP-000001")

	// Then
	if err != nil || view.Title != "Forged" {
		t.Fatalf("expected the forged title, got view=%+v err=%v", view, err)
	}
}

func TestStore_ForgedRowWithValidMAC_IllegalTitle_ReadFails(t *testing.T) {
	// Given
	svc, shared := newWorkspaceWithForgedTitleRow(t, "a\x1b[2Jb")

	// When
	_, err := svc.TicketShow(t.Context(), shared, "APP-000001")

	// Then
	refusal, ok := errors.AsType[*core.Error](err)
	if !ok || refusal.Category != core.CategoryStorageError || refusal.Reason != "workspace_corrupt" {
		t.Fatalf("expected storage_error (workspace_corrupt), got %v", err)
	}
	if !strings.Contains(refusal.Detail, "APP-000001 title") || strings.Contains(refusal.Detail, "\x1b") {
		t.Errorf("expected the detail to name the title without showing it, got %q", refusal.Detail)
	}
}

func TestStore_ForgedRowWithValidMAC_IllegalTitle_DoctorNamesTicketAndField(t *testing.T) {
	// Given: only the tickets table has the forged title, not the operations.
	svc, shared := newWorkspaceWithForgedTitleRow(t, "a\x1b[2Jb")

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), shared)
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	namesField := slices.ContainsFunc(report.Findings, func(finding core.DoctorFinding) bool {
		return finding.CheckID == "workspace_integrity" && finding.Severity == "error" &&
			strings.Contains(finding.Message, "APP-000001 title")
	})
	if report.Healthy || !namesField {
		t.Errorf("expected an unhealthy report that names the title, got %+v", report)
	}
}

func TestStore_ForgedCommentRowOfMissingTicket_IllegalBody_DoctorNamesCommentAndField(t *testing.T) {
	// Given: a comment whose ticket does not exist, so no ticket row leads to it.
	const (
		commentID = "APP-zzzzzz-c111111"
		ticketID  = "APP-zzzzzz"
		body      = "a\x1b[2Jb"
	)
	svc, shared := newWorkspaceWithForgedRow(t, "ticket_comments", commentID, func(conn *sqlite.Conn, key []byte, bucketID int) error {
		mac := computeRowMAC(key, "ticket_comments", []colVal{
			textCol(commentID), intCol(int64(bucketID)), textCol(ticketID), intCol(1), textCol("alice"),
			textCol("alice"), textCol(body), intCol(1000), textCol("[]"),
		})
		return sqlitex.ExecuteTransient(conn, `INSERT INTO ticket_comments(comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac)
			VALUES (?, ?, ?, 1, 'alice', 'alice', ?, 1000, '[]', ?);`,
			&sqlitex.ExecOptions{Args: []any{commentID, bucketID, ticketID, body, mac}})
	})

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), shared)
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	namesField := slices.ContainsFunc(report.Findings, func(finding core.DoctorFinding) bool {
		return strings.Contains(finding.Message, "APP-zzzzzz-c111111 body")
	})
	if report.Healthy || !namesField {
		t.Errorf("expected an unhealthy report that names the comment body, got %+v", report)
	}
}

func TestStore_ForgedClaimWithValidMACs_RepairRemovesWhatCommandsReject(t *testing.T) {
	validDigest := make([]byte, 32)
	cases := []struct {
		name   string
		digest []byte
		author string
		want   core.ClaimDamage
	}{
		// The first case proves that the forged MACs are valid.
		{name: "nothing wrong", digest: validDigest, author: "mallory"},
		{name: "digest too short", digest: validDigest[:31], author: "mallory", want: core.ClaimDamage{TicketIDs: []string{"APP-000001"}}},
		{name: "illegal author", digest: validDigest, author: "mal\x1blory", want: core.ClaimDamage{TicketIDs: []string{"APP-000001"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			svc, shared := newWorkspaceWithForgedRow(t, "local_claims", "APP-000001", func(conn *sqlite.Conn, key []byte, bucketID int) error {
				mac := computeRowMAC(key, "local_claims", []colVal{
					textCol("APP-000001"), intCol(int64(bucketID)), blobCol(tc.digest), textCol(tc.author), intCol(1000),
				})
				return sqlitex.ExecuteTransient(conn, `INSERT INTO local_claims VALUES ('APP-000001', ?, ?, ?, 1000, ?);`,
					&sqlitex.ExecOptions{Args: []any{bucketID, tc.digest, tc.author, mac}})
			})

			// When
			result, fixErr := svc.WorkspaceFix(t.Context(), shared, "local_claims", false)
			_, listErr := svc.QueryList(t.Context(), core.QueryListRequest{Shared: shared})

			// Then
			if fixErr != nil || listErr != nil {
				t.Fatalf("fix: %v; query list: %v", fixErr, listErr)
			}
			if diff := cmp.Diff(tc.want, result.ClaimDamage); diff != "" {
				t.Errorf("repaired damage (-want +got):\n%s", diff)
			}
		})
	}
}
