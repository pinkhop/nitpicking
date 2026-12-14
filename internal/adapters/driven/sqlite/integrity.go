package sqlite

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha3"
	"encoding/binary"
	"fmt"
	"hash"
	"slices"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
)

func newSHA3Hash() hash.Hash {
	return sha3.New256()
}

const bucketCount = 1024

// appSecret is the compiled-in application secret for workspace tamper detection (docs/DESIGN.md).
var appSecret = []byte("nitpicking-local-workspace-integrity-v1-secret")

type colTag byte

const (
	tagNull colTag = 0x00
	tagInt  colTag = 0x01
	tagText colTag = 0x02
	tagBlob colTag = 0x03
)

type colVal struct {
	tag  colTag
	i64  int64
	text string
	blob []byte
}

func nullCol() colVal         { return colVal{tag: tagNull} }
func intCol(v int64) colVal   { return colVal{tag: tagInt, i64: v} }
func textCol(v string) colVal { return colVal{tag: tagText, text: v} }
func blobCol(v []byte) colVal { return colVal{tag: tagBlob, blob: v} }

func nullableTextCol(s *string) colVal {
	if s == nil {
		return nullCol()
	}
	return textCol(*s)
}

func deriveIntegrityKey(salt []byte) ([]byte, error) {
	return hkdf.Key(sha3.New256, appSecret, salt, "nitpicking-integrity-v1", 32)
}

func bucketOf(pk string) int {
	sum := sha3.Sum256([]byte(pk))
	return int(binary.BigEndian.Uint64(sum[:8]) % bucketCount) // #nosec G115 -- modulo 1024
}

func computeRowMAC(key []byte, tableName string, cols []colVal) []byte {
	mac := hmac.New(newSHA3Hash, key)
	writeLenPrefixed(mac, []byte(tableName))
	var b4 [4]byte
	var b8 [8]byte
	for _, c := range cols {
		_, _ = mac.Write([]byte{byte(c.tag)})
		switch c.tag {
		case tagNull:
		case tagInt:
			binary.BigEndian.PutUint64(b8[:], uint64(c.i64)) // #nosec G115 -- bit-preserving encoding
			_, _ = mac.Write(b8[:])
		case tagText:
			binary.BigEndian.PutUint32(b4[:], uint32(len(c.text))) // #nosec G115 -- bounded column length
			_, _ = mac.Write(b4[:])
			_, _ = mac.Write([]byte(c.text))
		case tagBlob:
			binary.BigEndian.PutUint32(b4[:], uint32(len(c.blob))) // #nosec G115 -- bounded column length
			_, _ = mac.Write(b4[:])
			_, _ = mac.Write(c.blob)
		}
	}
	return mac.Sum(nil)
}

func computeBucketMAC(key []byte, tableName string, bucketID int, rowMACs [][]byte) []byte {
	mac := hmac.New(newSHA3Hash, key)
	writeLenPrefixed(mac, []byte(tableName))
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], uint32(bucketID)) // #nosec G115 -- 0 <= bucketID < 1024
	_, _ = mac.Write(b4[:])
	binary.BigEndian.PutUint32(b4[:], uint32(len(rowMACs))) // #nosec G115 -- bounded row count
	_, _ = mac.Write(b4[:])
	for _, rm := range rowMACs {
		writeLenPrefixed(mac, rm)
	}
	return mac.Sum(nil)
}

func computeTableMAC(key []byte, tableName string, storedBuckets map[int][]byte) []byte {
	mac := hmac.New(newSHA3Hash, key)
	writeLenPrefixed(mac, []byte(tableName))
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], bucketCount)
	_, _ = mac.Write(b4[:])
	for b := range bucketCount {
		bmac, ok := storedBuckets[b]
		if !ok {
			bmac = computeBucketMAC(key, tableName, b, nil)
		}
		writeLenPrefixed(mac, bmac)
	}
	return mac.Sum(nil)
}

func writeLenPrefixed(mac interface{ Write([]byte) (int, error) }, data []byte) {
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], uint32(len(data))) // #nosec G115 -- bounded field
	_, _ = mac.Write(b4[:])
	_, _ = mac.Write(data)
}

type rowRecord struct {
	pk     string
	rowMAC []byte
}

func loadTableRows(conn *sqlite.Conn, tableName string) ([]rowRecord, error) {
	var query string
	switch tableName {
	case "workspace_meta":
		query = "SELECT key, val_text, val_int, val_blob, row_mac FROM workspace_meta ORDER BY key;"
	case "operations":
		query = "SELECT op_id, seq, op_blob, row_mac FROM operations ORDER BY op_id;"
	case "tickets":
		query = "SELECT ticket_id, title, description, acceptance_criteria, priority, state, author, parent, created_at_ms, row_mac FROM tickets ORDER BY ticket_id;"
	case "ticket_labels":
		query = "SELECT pk, ticket_id, key, value, row_mac FROM ticket_labels ORDER BY pk;"
	case "ticket_relationships":
		query = "SELECT pk, kind, a_id, b_id, value, row_mac FROM ticket_relationships ORDER BY pk;"
	case "ticket_comments":
		query = "SELECT comment_id, ticket_id, author, body, created_at_ms, row_mac FROM ticket_comments ORDER BY comment_id;"
	case "local_claims":
		query = "SELECT ticket_id, token_digest, claim_author, claimed_at_ms, row_mac FROM local_claims ORDER BY ticket_id;"
	default:
		return nil, fmt.Errorf("unknown protected table %q", tableName)
	}

	var rows []rowRecord
	err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			pk := stmt.ColumnText(0)
			macIdx := stmt.ColumnCount() - 1
			rm := make([]byte, stmt.ColumnLen(macIdx))
			stmt.ColumnBytes(macIdx, rm)
			rows = append(rows, rowRecord{pk: pk, rowMAC: rm})
			return nil
		},
	})
	return rows, err
}

func verifyRowAndComputeMAC(key []byte, tableName string, stmt *sqlite.Stmt) (pk string, gotMAC, wantMAC []byte) {
	pk = stmt.ColumnText(0)
	cols := make([]colVal, stmt.ColumnCount()-1)
	for i := range len(cols) {
		switch stmt.ColumnType(i) {
		case sqlite.TypeNull:
			cols[i] = nullCol()
		case sqlite.TypeInteger:
			cols[i] = intCol(stmt.ColumnInt64(i))
		case sqlite.TypeText:
			cols[i] = textCol(stmt.ColumnText(i))
		case sqlite.TypeBlob:
			b := make([]byte, stmt.ColumnLen(i))
			stmt.ColumnBytes(i, b)
			cols[i] = blobCol(b)
		default:
			cols[i] = textCol(stmt.ColumnText(i))
		}
	}
	macIdx := stmt.ColumnCount() - 1
	gotMAC = make([]byte, stmt.ColumnLen(macIdx))
	stmt.ColumnBytes(macIdx, gotMAC)
	wantMAC = computeRowMAC(key, tableName, cols)
	return pk, gotMAC, wantMAC
}

func selectAllQueryForTable(tableName string) string {
	switch tableName {
	case "workspace_meta":
		return "SELECT key, val_text, val_int, val_blob, row_mac FROM workspace_meta ORDER BY key;"
	case "operations":
		return "SELECT op_id, seq, op_blob, row_mac FROM operations ORDER BY op_id;"
	case "tickets":
		return "SELECT ticket_id, title, description, acceptance_criteria, priority, state, author, parent, created_at_ms, row_mac FROM tickets ORDER BY ticket_id;"
	case "ticket_labels":
		return "SELECT pk, ticket_id, key, value, row_mac FROM ticket_labels ORDER BY pk;"
	case "ticket_relationships":
		return "SELECT pk, kind, a_id, b_id, value, row_mac FROM ticket_relationships ORDER BY pk;"
	case "ticket_comments":
		return "SELECT comment_id, ticket_id, author, body, created_at_ms, row_mac FROM ticket_comments ORDER BY comment_id;"
	case "local_claims":
		return "SELECT ticket_id, token_digest, claim_author, claimed_at_ms, row_mac FROM local_claims ORDER BY ticket_id;"
	default:
		return ""
	}
}

// verifyTableIntegrity verifies every row MAC, every bucket MAC (0..1023), and the table MAC
// for tableName, returning (failingRows, failingBuckets, error).
func verifyTableIntegrity(conn *sqlite.Conn, key []byte, tableName string) (int, int, error) {
	bucketRows := make(map[int][][]byte)
	failRows := 0

	query := selectAllQueryForTable(tableName)
	if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			pk, got, want := verifyRowAndComputeMAC(key, tableName, stmt)
			if !hmac.Equal(got, want) {
				failRows++
			}
			b := bucketOf(pk)
			bucketRows[b] = append(bucketRows[b], got)
			return nil
		},
	}); err != nil {
		return 0, 0, err
	}

	storedBuckets := make(map[int][]byte)
	if err := sqlitex.ExecuteTransient(conn, `SELECT bucket_id, bucket_mac FROM integrity_buckets WHERE table_name = ?;`, &sqlitex.ExecOptions{
		Args: []any{tableName},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			bid := stmt.ColumnInt(0)
			bm := make([]byte, stmt.ColumnLen(1))
			stmt.ColumnBytes(1, bm)
			storedBuckets[bid] = bm
			return nil
		},
	}); err != nil {
		return 0, 0, err
	}

	failBuckets := 0
	for b := range bucketCount {
		wantB := computeBucketMAC(key, tableName, b, bucketRows[b])
		gotB, exists := storedBuckets[b]
		if len(bucketRows[b]) == 0 {
			if exists && !hmac.Equal(gotB, wantB) {
				failBuckets++
			}
		} else {
			if !exists || !hmac.Equal(gotB, wantB) {
				failBuckets++
			}
		}
	}

	var gotTableMAC []byte
	foundTableMAC := false
	if err := sqlitex.ExecuteTransient(conn, `SELECT table_mac FROM integrity_tables WHERE table_name = ?;`, &sqlitex.ExecOptions{
		Args: []any{tableName},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			foundTableMAC = true
			gotTableMAC = make([]byte, stmt.ColumnLen(0))
			stmt.ColumnBytes(0, gotTableMAC)
			return nil
		},
	}); err != nil {
		return 0, 0, err
	}

	wantTableMAC := computeTableMAC(key, tableName, storedBuckets)
	if !foundTableMAC || !hmac.Equal(gotTableMAC, wantTableMAC) {
		if failBuckets == 0 && failRows == 0 {
			failBuckets = 1 // Table MAC mismatch with intact rows/buckets.
		}
	}
	return failRows, failBuckets, nil
}

// verifyBucketAndTable verifies specific buckets (including absent-row buckets) and the table MAC.
func verifyBucketsAndTable(conn *sqlite.Conn, key []byte, tableName string, buckets map[int]bool) error {
	// Load stored buckets for this table once.
	storedBuckets := make(map[int][]byte)
	if err := sqlitex.ExecuteTransient(conn, `SELECT bucket_id, bucket_mac FROM integrity_buckets WHERE table_name = ?;`, &sqlitex.ExecOptions{
		Args: []any{tableName},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			bid := stmt.ColumnInt(0)
			bm := make([]byte, stmt.ColumnLen(1))
			stmt.ColumnBytes(1, bm)
			storedBuckets[bid] = bm
			return nil
		},
	}); err != nil {
		return err
	}

	var gotTableMAC []byte
	foundTableMAC := false
	if err := sqlitex.ExecuteTransient(conn, `SELECT table_mac FROM integrity_tables WHERE table_name = ?;`, &sqlitex.ExecOptions{
		Args: []any{tableName},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			foundTableMAC = true
			gotTableMAC = make([]byte, stmt.ColumnLen(0))
			stmt.ColumnBytes(0, gotTableMAC)
			return nil
		},
	}); err != nil {
		return err
	}
	wantTableMAC := computeTableMAC(key, tableName, storedBuckets)
	if !foundTableMAC || !hmac.Equal(gotTableMAC, wantTableMAC) {
		return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("table %s MAC verification failed", tableName)}
	}

	if len(buckets) == 0 {
		return nil
	}

	bucketRows := make(map[int][][]byte)
	if err := sqlitex.ExecuteTransient(conn, selectAllQueryForTable(tableName), &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			pk := stmt.ColumnText(0)
			b := bucketOf(pk)
			if !buckets[b] {
				return nil
			}
			_, got, want := verifyRowAndComputeMAC(key, tableName, stmt)
			if !hmac.Equal(got, want) {
				return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("row MAC verification failed in %s (%s)", tableName, pk)}
			}
			bucketRows[b] = append(bucketRows[b], got)
			return nil
		},
	}); err != nil {
		return err
	}

	for b := range buckets {
		wantB := computeBucketMAC(key, tableName, b, bucketRows[b])
		gotB, exists := storedBuckets[b]
		if len(bucketRows[b]) == 0 {
			if exists && !hmac.Equal(gotB, wantB) {
				return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("empty bucket %d MAC mismatch in %s", b, tableName)}
			}
		} else if !exists || !hmac.Equal(gotB, wantB) {
			return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("bucket %d MAC verification failed in %s", b, tableName)}
		}
	}
	return nil
}

// recomputeTableIntegrity updates changed buckets and the table MAC for tableName.
func recomputeTableIntegrity(conn *sqlite.Conn, key []byte, tableName string, changedBuckets map[int]bool) error {
	rows, err := loadTableRows(conn, tableName)
	if err != nil {
		return err
	}
	bucketRows := make(map[int][][]byte)
	for _, r := range rows {
		b := bucketOf(r.pk)
		if changedBuckets == nil || changedBuckets[b] {
			bucketRows[b] = append(bucketRows[b], r.rowMAC)
		}
	}

	if changedBuckets == nil {
		if err := sqlitex.ExecuteTransient(conn, `DELETE FROM integrity_buckets WHERE table_name = ?;`, &sqlitex.ExecOptions{
			Args: []any{tableName},
		}); err != nil {
			return err
		}
		for b := range bucketCount {
			if len(bucketRows[b]) == 0 {
				continue
			}
			bmac := computeBucketMAC(key, tableName, b, bucketRows[b])
			if err := sqlitex.ExecuteTransient(conn, `INSERT INTO integrity_buckets(table_name, bucket_id, bucket_mac) VALUES (?, ?, ?);`, &sqlitex.ExecOptions{
				Args: []any{tableName, b, bmac},
			}); err != nil {
				return err
			}
		}
	} else {
		var sortedBuckets []int
		for b := range changedBuckets {
			sortedBuckets = append(sortedBuckets, b)
		}
		slices.Sort(sortedBuckets)
		for _, b := range sortedBuckets {
			if len(bucketRows[b]) == 0 {
				if err := sqlitex.ExecuteTransient(conn, `DELETE FROM integrity_buckets WHERE table_name = ? AND bucket_id = ?;`, &sqlitex.ExecOptions{
					Args: []any{tableName, b},
				}); err != nil {
					return err
				}
				continue
			}
			bmac := computeBucketMAC(key, tableName, b, bucketRows[b])
			if err := sqlitex.ExecuteTransient(conn, `INSERT INTO integrity_buckets(table_name, bucket_id, bucket_mac) VALUES (?, ?, ?) ON CONFLICT(table_name, bucket_id) DO UPDATE SET bucket_mac = excluded.bucket_mac;`, &sqlitex.ExecOptions{
				Args: []any{tableName, b, bmac},
			}); err != nil {
				return err
			}
		}
	}

	storedBuckets := make(map[int][]byte)
	if err := sqlitex.ExecuteTransient(conn, `SELECT bucket_id, bucket_mac FROM integrity_buckets WHERE table_name = ?;`, &sqlitex.ExecOptions{
		Args: []any{tableName},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			bid := stmt.ColumnInt(0)
			bm := make([]byte, stmt.ColumnLen(1))
			stmt.ColumnBytes(1, bm)
			storedBuckets[bid] = bm
			return nil
		},
	}); err != nil {
		return err
	}
	tmac := computeTableMAC(key, tableName, storedBuckets)
	return sqlitex.ExecuteTransient(conn, `INSERT INTO integrity_tables(table_name, table_mac) VALUES (?, ?) ON CONFLICT(table_name) DO UPDATE SET table_mac = excluded.table_mac;`, &sqlitex.ExecOptions{
		Args: []any{tableName, tmac},
	})
}
