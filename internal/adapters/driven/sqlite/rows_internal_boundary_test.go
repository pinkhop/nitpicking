//go:build boundary

package sqlite

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
)

// TestReadRows_ValidMACWithForgedBucketID_ReturnsTampered isolates the bucket_id check: each
// row's MAC covers the forged value, so the MAC alone would accept the row.
func TestReadRows_ValidMACWithForgedBucketID_ReturnsTampered(t *testing.T) {
	const ticketID = "APP-000001"
	correct := int64(bucketOf(ticketID))
	key := bytes.Repeat([]byte{7}, 32)

	cases := []struct {
		name         string
		storedBucket any
		macBucket    colVal
		wantTampered bool
	}{
		{name: "correct integer", storedBucket: correct, macBucket: intCol(correct)},
		{name: "wrong integer", storedBucket: correct + 1, macBucket: intCol(correct + 1), wantTampered: true},
		{name: "integer that truncates to the correct one", storedBucket: correct + 1<<32, macBucket: intCol(correct + 1<<32), wantTampered: true},
		{name: "text", storedBucket: "x", macBucket: textCol("x"), wantTampered: true},
		{name: "fractional", storedBucket: 7.5, macBucket: textCol("7.5"), wantTampered: true},
		{name: "null", storedBucket: nil, macBucket: nullCol(), wantTampered: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given: a claims table without type or null constraints on bucket_id
			conn, err := sqlite.OpenConn(filepath.Join(t.TempDir(), "rows.db"), sqlite.OpenReadWrite|sqlite.OpenCreate)
			if err != nil {
				t.Fatalf("given OpenConn: %v", err)
			}
			defer func() { _ = conn.Close() }()
			if err := sqlitex.ExecuteTransient(conn, `CREATE TABLE local_claims (ticket_id TEXT PRIMARY KEY, bucket_id INTEGER, token_digest BLOB, claim_author TEXT, claimed_at_ms INTEGER, row_mac BLOB);`, nil); err != nil {
				t.Fatalf("given create table: %v", err)
			}
			digest := bytes.Repeat([]byte{1}, 32)
			mac := computeRowMAC(key, "local_claims", []colVal{textCol(ticketID), tc.macBucket, blobCol(digest), textCol("alice"), intCol(1)})
			if err := sqlitex.ExecuteTransient(conn, `INSERT INTO local_claims VALUES (?, ?, ?, 'alice', 1, ?);`, &sqlitex.ExecOptions{
				Args: []any{ticketID, tc.storedBucket, digest, mac},
			}); err != nil {
				t.Fatalf("given insert: %v", err)
			}
			tx := &sqliteTx{conn: conn, key: key}

			// When
			buckets := make(map[int]bool)
			rowsSeen := 0
			gotErr := tx.readRowsByKey("local_claims", []string{ticketID}, buckets, func(authenticatedRow) error {
				rowsSeen++
				return nil
			})

			// Then
			if !tc.wantTampered {
				if gotErr != nil || rowsSeen != 1 || !buckets[int(correct)] {
					t.Fatalf("expected one row in bucket %d, got rows=%d buckets=%v err=%v", correct, rowsSeen, buckets, gotErr)
				}
				return
			}
			se, ok := errors.AsType[*core.StorageError](gotErr)
			if !ok || se.Kind != core.StorageWorkspaceTampered {
				t.Fatalf("expected StorageWorkspaceTampered, got %v", gotErr)
			}
			if rowsSeen != 0 {
				t.Fatalf("expected the caller to see no rows, got %d", rowsSeen)
			}
		})
	}
}
