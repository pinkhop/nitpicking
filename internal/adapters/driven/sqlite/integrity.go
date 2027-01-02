package sqlite

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha3"
	"encoding/binary"
	"fmt"
	"hash"
	"slices"
	"strings"
	"sync"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
)

func newSHA3Hash() hash.Hash {
	return sha3.New256()
}

const (
	bucketCount         = 1024
	bucketQueryChunkLen = 500
	maxEmptyCacheKeys   = 64
)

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

type emptyBucketCacheKey struct {
	key       [32]byte
	tableName string
}

var (
	emptyBucketsMu    sync.RWMutex
	emptyBucketsCache = make(map[emptyBucketCacheKey]*[bucketCount][32]byte)
)

func emptyBucketMACs(key []byte, tableName string) *[bucketCount][32]byte {
	var k [32]byte
	copy(k[:], key)
	ck := emptyBucketCacheKey{key: k, tableName: tableName}

	emptyBucketsMu.RLock()
	cached := emptyBucketsCache[ck]
	emptyBucketsMu.RUnlock()
	if cached != nil {
		return cached
	}

	var computed [bucketCount][32]byte
	for b := range bucketCount {
		bmac := computeBucketMAC(key, tableName, b, nil)
		copy(computed[b][:], bmac)
	}

	emptyBucketsMu.Lock()
	if len(emptyBucketsCache) >= maxEmptyCacheKeys {
		clear(emptyBucketsCache)
	}
	emptyBucketsCache[ck] = &computed
	emptyBucketsMu.Unlock()
	return &computed
}

func computeRowMAC(key []byte, tableName string, cols []colVal) []byte {
	mac := hmac.New(newSHA3Hash, key)
	writeLenPrefixed(mac, []byte(tableName))
	var b4 [4]byte
	var b8 [8]byte
	for _, c := range cols {
		// hash.Hash.Write never returns an error.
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
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write(b4[:])
	binary.BigEndian.PutUint32(b4[:], uint32(len(rowMACs))) // #nosec G115 -- bounded row count
	_, _ = mac.Write(b4[:])
	for _, rm := range rowMACs {
		writeLenPrefixed(mac, rm)
	}
	return mac.Sum(nil)
}

func computeTableMAC(key []byte, tableName string, storedBuckets map[int][]byte) []byte {
	empties := emptyBucketMACs(key, tableName)
	mac := hmac.New(newSHA3Hash, key)
	writeLenPrefixed(mac, []byte(tableName))
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], bucketCount)
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write(b4[:])
	for b := range bucketCount {
		bmac, ok := storedBuckets[b]
		if !ok {
			bmac = empties[b][:]
		}
		writeLenPrefixed(mac, bmac)
	}
	return mac.Sum(nil)
}

func writeLenPrefixed(mac interface{ Write([]byte) (int, error) }, data []byte) {
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], uint32(len(data))) // #nosec G115 -- bounded field
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write(b4[:])
	_, _ = mac.Write(data)
}

type tableLayout struct {
	name    string
	alias   string
	pkCol   string
	columns string // Must start with "<pkCol>, bucket_id, ..." and end with "row_mac".
}

func layoutForTable(tableName string) (tableLayout, error) {
	switch tableName {
	case "workspace_meta":
		return tableLayout{
			name:    "workspace_meta",
			alias:   "m",
			pkCol:   "key",
			columns: "key, bucket_id, val_text, val_int, val_blob, row_mac",
		}, nil
	case "operations":
		return tableLayout{
			name:    "operations",
			alias:   "o",
			pkCol:   "op_id",
			columns: "op_id, bucket_id, seq, ticket_a, ticket_b, op_blob, row_mac",
		}, nil
	case "tickets":
		return tableLayout{
			name:    "tickets",
			alias:   "t",
			pkCol:   "ticket_id",
			columns: "ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, parent, created_at_ms, row_mac",
		}, nil
	case "ticket_labels":
		return tableLayout{
			name:    "ticket_labels",
			alias:   "l",
			pkCol:   "pk",
			columns: "pk, bucket_id, ticket_id, key_lower, key, value, row_mac",
		}, nil
	case "ticket_relationships":
		return tableLayout{
			name:    "ticket_relationships",
			alias:   "r",
			pkCol:   "pk",
			columns: "pk, bucket_id, kind, a_id, b_id, value, row_mac",
		}, nil
	case "ticket_comments":
		return tableLayout{
			name:    "ticket_comments",
			alias:   "c",
			pkCol:   "comment_id",
			columns: "comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac",
		}, nil
	case "local_claims":
		return tableLayout{
			name:    "local_claims",
			alias:   "lc",
			pkCol:   "ticket_id",
			columns: "ticket_id, bucket_id, token_digest, claim_author, claimed_at_ms, row_mac",
		}, nil
	case "workspace_tallies":
		return tableLayout{
			name:    "workspace_tallies",
			alias:   "w",
			pkCol:   "state",
			columns: "state, bucket_id, ticket_count, comment_count, row_mac",
		}, nil
	default:
		return tableLayout{}, fmt.Errorf("unknown protected table %q", tableName)
	}
}

// storedRow is the outcome of checking one row of a protected table.
type storedRow struct {
	pk        string
	bucketID  int // Computed from pk, never taken from the stored column.
	mac       []byte
	authentic bool
}

// checkStoredRow checks the row whose layout columns start at stmt's first column. An
// authentic row has a text primary key, a stored bucket_id that is an integer equal to the
// one computed from that key, and a valid row MAC. The bucket_id check guarantees that a
// later selection by bucket finds the row: SQLite can store text or a fraction in an
// INTEGER column, and such a value matches no bucket.
func checkStoredRow(key []byte, layout tableLayout, stmt *sqlite.Stmt) storedRow {
	macIdx := layout.columnCount() - 1
	cols := make([]colVal, macIdx)
	for i := range cols {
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
	storedMAC := make([]byte, stmt.ColumnLen(macIdx))
	stmt.ColumnBytes(macIdx, storedMAC)

	pkCol, bucketCol := cols[0], cols[1]
	bucketID := bucketOf(pkCol.text)
	bucketMatches := bucketCol.tag == tagInt && bucketCol.i64 == int64(bucketID)
	return storedRow{
		pk:        pkCol.text,
		bucketID:  bucketID,
		mac:       storedMAC,
		authentic: pkCol.tag == tagText && bucketMatches && hmac.Equal(storedMAC, computeRowMAC(key, layout.name, cols)),
	}
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}

// tableVerification is the outcome of verifying all three levels of MACs of a protected table.
// Each level is verified on its own, because one that verifies says nothing about the one above it:
// a row copied back from an older database has a valid row MAC, and its bucket MAC is valid too if
// that was copied with it.
type tableVerification struct {
	failingRows       int
	failingBuckets    map[int]bool // Buckets whose stored MAC does not match their rows.
	outOfRangeBuckets int          // Stored MACs for buckets that do not exist, which include any bucket_id that is not an integer.
	isTableMACValid   bool
}

// areBucketsAndTableValid reports whether every MAC above the rows verifies.
func (v tableVerification) areBucketsAndTableValid() bool {
	return len(v.failingBuckets) == 0 && v.outOfRangeBuckets == 0 && v.isTableMACValid
}

// verifyTableIntegrity verifies every row MAC, every bucket MAC (0..1023), and the table MAC
// for tableName, returning (failingRows, failingBuckets, error). It counts a failing table MAC as
// one failing bucket, and only if nothing else fails.
func verifyTableIntegrity(conn *sqlite.Conn, key []byte, tableName string) (int, int, error) {
	verification, err := verifyTable(conn, key, tableName, nil)
	if err != nil {
		return 0, 0, err
	}
	failingBuckets := len(verification.failingBuckets) + verification.outOfRangeBuckets
	if verification.failingRows == 0 && failingBuckets == 0 && !verification.isTableMACValid {
		failingBuckets = 1
	}
	return verification.failingRows, failingBuckets, nil
}

// verifyTable verifies every level of MACs of tableName. It passes each row, authentic or not, to
// onRow, which may be nil. The statement holds the table's layout columns, followed by the rowid. A
// table without rowids can therefore be verified, but not with onRow.
func verifyTable(conn *sqlite.Conn, key []byte, tableName string, onRow func(*sqlite.Stmt, storedRow) error) (tableVerification, error) {
	layout, err := layoutForTable(tableName)
	if err != nil {
		return tableVerification{}, err
	}

	bucketRows := make(map[int][][]byte)
	failingRows := 0

	selected := layout.columns
	if onRow != nil {
		selected += ", rowid"
	}
	query := fmt.Sprintf("SELECT %s FROM %s ORDER BY %s ASC;", selected, layout.name, layout.pkCol)
	if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			row := checkStoredRow(key, layout, stmt)
			if !row.authentic {
				failingRows++
			}
			bucketRows[row.bucketID] = append(bucketRows[row.bucketID], row.mac)
			if onRow == nil {
				return nil
			}
			return onRow(stmt, row)
		},
	}); err != nil {
		return tableVerification{}, err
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
		return tableVerification{}, err
	}

	storedBuckets, outOfRangeBuckets, err := loadTableBucketMACs(conn, tableName)
	if err != nil {
		return tableVerification{}, err
	}

	empties := emptyBucketMACs(key, tableName)
	failingBuckets := make(map[int]bool)
	for b := range bucketCount {
		gotB, exists := storedBuckets[b]
		if len(bucketRows[b]) == 0 {
			if exists && !hmac.Equal(gotB, empties[b][:]) {
				failingBuckets[b] = true
			}
		} else {
			wantB := computeBucketMAC(key, tableName, b, bucketRows[b])
			if !exists || !hmac.Equal(gotB, wantB) {
				failingBuckets[b] = true
			}
		}
	}

	wantTableMAC := computeTableMAC(key, tableName, storedBuckets)
	return tableVerification{
		failingRows:       failingRows,
		failingBuckets:    failingBuckets,
		outOfRangeBuckets: outOfRangeBuckets,
		isTableMACValid:   foundTableMAC && hmac.Equal(gotTableMAC, wantTableMAC),
	}, nil
}

// scanBucketMAC reads the bucket MAC whose bucket_id and bucket_mac are stmt's first two columns.
// isBucketReal is false if the bucket_id is not stored as an integer, or no bucket has that number.
//
// SQLite can store text or a fraction in an INTEGER column, and converts it when it is read as an
// integer. A MAC stored under 5.5 would then pass for that of bucket 5, until a write to bucket 5
// stored a second one beside it.
func scanBucketMAC(stmt *sqlite.Stmt) (bucketID int, mac []byte, isBucketReal bool) {
	if stmt.ColumnType(0) != sqlite.TypeInteger {
		return 0, nil, false
	}
	storedID := stmt.ColumnInt64(0)
	if storedID < 0 || storedID >= bucketCount {
		return 0, nil, false
	}
	mac = make([]byte, stmt.ColumnLen(1))
	stmt.ColumnBytes(1, mac)
	return int(storedID), mac, true
}

// readBucketMACs reads the stored bucket MACs of tableName, and fails on one that belongs to no
// bucket. The error does not show the stored bucket_id, because an edit can put any text there.
func readBucketMACs(conn *sqlite.Conn, tableName string) (map[int][]byte, error) {
	storedBuckets := make(map[int][]byte)
	if err := sqlitex.ExecuteTransient(conn, `SELECT bucket_id, bucket_mac FROM integrity_buckets WHERE table_name = ?;`, &sqlitex.ExecOptions{
		Args: []any{tableName},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			bucketID, mac, isBucketReal := scanBucketMAC(stmt)
			if !isBucketReal {
				return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("bucket MAC for a bucket that does not exist in %s", tableName)}
			}
			storedBuckets[bucketID] = mac
			return nil
		},
	}); err != nil {
		return nil, err
	}
	return storedBuckets, nil
}

// loadTableBucketMACs reads the stored bucket MACs of tableName, and counts those that belong to
// no bucket instead of failing on them, so that verification can report every level.
func loadTableBucketMACs(conn *sqlite.Conn, tableName string) (storedBuckets map[int][]byte, outOfRangeBuckets int, err error) {
	storedBuckets = make(map[int][]byte)
	err = sqlitex.ExecuteTransient(conn, `SELECT bucket_id, bucket_mac FROM integrity_buckets WHERE table_name = ?;`, &sqlitex.ExecOptions{
		Args: []any{tableName},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			bucketID, mac, isBucketReal := scanBucketMAC(stmt)
			if !isBucketReal {
				outOfRangeBuckets++
				return nil
			}
			storedBuckets[bucketID] = mac
			return nil
		},
	})
	if err != nil {
		return nil, 0, err
	}
	return storedBuckets, outOfRangeBuckets, nil
}

// verifyBucketsAndTable verifies specific buckets (including absent-row buckets) via
// indexed (bucket_id, <pk>) queries and verifies the table MAC. It sees only rows whose
// stored bucket_id is one of buckets, so callers must read the rows they use through
// readRows or readRowsByKey, which reject a row stored under any other bucket_id.
func verifyBucketsAndTable(conn *sqlite.Conn, key []byte, tableName string, buckets map[int]bool) error {
	return verifyBucketsAndReadRows(conn, key, tableName, buckets, nil)
}

// verifyBucketsAndReadRows does the same as verifyBucketsAndTable, and passes every row of
// buckets to onRow, which may be nil. It suits a command that uses most of the rows in the
// buckets it verifies, because reading them first with readRows would compute each row MAC
// twice. The caller must discard what onRow collected if this fails, and must treat a row
// that it expected but did not get as tampered.
func verifyBucketsAndReadRows(conn *sqlite.Conn, key []byte, tableName string, buckets map[int]bool, onRow func(authenticatedRow) error) error {
	layout, err := layoutForTable(tableName)
	if err != nil {
		return err
	}

	storedBuckets, err := readBucketMACs(conn, tableName)
	if err != nil {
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

	sortedBuckets := make([]int, 0, len(buckets))
	for b := range buckets {
		sortedBuckets = append(sortedBuckets, b)
	}
	slices.Sort(sortedBuckets)

	bucketRows := make(map[int][][]byte, len(sortedBuckets))
	for start := 0; start < len(sortedBuckets); start += bucketQueryChunkLen {
		end := min(start+bucketQueryChunkLen, len(sortedBuckets))
		chunk := sortedBuckets[start:end]
		args := make([]any, len(chunk))
		for i, b := range chunk {
			args[i] = b
		}
		query := fmt.Sprintf("SELECT %s FROM %s WHERE bucket_id IN (%s) ORDER BY bucket_id ASC, %s ASC;",
			layout.columns, layout.name, placeholders(len(chunk)), layout.pkCol)
		if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
			Args: args,
			ResultFunc: func(stmt *sqlite.Stmt) error {
				row := checkStoredRow(key, layout, stmt)
				if !row.authentic {
					return rowTamperedError(tableName, row.pk)
				}
				bucketRows[row.bucketID] = append(bucketRows[row.bucketID], row.mac)
				if onRow == nil {
					return nil
				}
				return onRow(authenticatedRow{Stmt: stmt, pk: row.pk, mac: row.mac, firstExtraCol: layout.columnCount()})
			},
		}); err != nil {
			return err
		}
	}

	empties := emptyBucketMACs(key, tableName)
	for _, b := range sortedBuckets {
		gotB, exists := storedBuckets[b]
		if len(bucketRows[b]) == 0 {
			if exists && !hmac.Equal(gotB, empties[b][:]) {
				return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("empty bucket %d MAC mismatch in %s", b, tableName)}
			}
		} else {
			wantB := computeBucketMAC(key, tableName, b, bucketRows[b])
			if !exists || !hmac.Equal(gotB, wantB) {
				return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("bucket %d MAC verification failed in %s", b, tableName)}
			}
		}
	}
	return nil
}

// recomputeTableIntegrity updates changed buckets (or all buckets when changedBuckets == nil)
// and the table MAC for tableName, querying only changed bucket_ids via the (bucket_id, <pk>) index.
func recomputeTableIntegrity(conn *sqlite.Conn, key []byte, tableName string, changedBuckets map[int]bool) error {
	layout, err := layoutForTable(tableName)
	if err != nil {
		return err
	}

	bucketRows := make(map[int][][]byte)
	if changedBuckets == nil {
		query := fmt.Sprintf("SELECT %s, bucket_id, row_mac FROM %s ORDER BY bucket_id ASC, %s ASC;",
			layout.pkCol, layout.name, layout.pkCol)
		if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *sqlite.Stmt) error {
				b := stmt.ColumnInt(1)
				rm := make([]byte, stmt.ColumnLen(2))
				stmt.ColumnBytes(2, rm)
				bucketRows[b] = append(bucketRows[b], rm)
				return nil
			},
		}); err != nil {
			return err
		}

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
	} else if len(changedBuckets) > 0 {
		sortedBuckets := make([]int, 0, len(changedBuckets))
		for b := range changedBuckets {
			sortedBuckets = append(sortedBuckets, b)
		}
		slices.Sort(sortedBuckets)

		for start := 0; start < len(sortedBuckets); start += bucketQueryChunkLen {
			end := min(start+bucketQueryChunkLen, len(sortedBuckets))
			chunk := sortedBuckets[start:end]
			args := make([]any, len(chunk))
			for i, b := range chunk {
				args[i] = b
			}
			query := fmt.Sprintf("SELECT %s, bucket_id, row_mac FROM %s WHERE bucket_id IN (%s) ORDER BY bucket_id ASC, %s ASC;",
				layout.pkCol, layout.name, placeholders(len(chunk)), layout.pkCol)
			if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
				Args: args,
				ResultFunc: func(stmt *sqlite.Stmt) error {
					b := stmt.ColumnInt(1)
					rm := make([]byte, stmt.ColumnLen(2))
					stmt.ColumnBytes(2, rm)
					bucketRows[b] = append(bucketRows[b], rm)
					return nil
				},
			}); err != nil {
				return err
			}
		}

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

	storedBuckets, err := readBucketMACs(conn, tableName)
	if err != nil {
		return err
	}
	tmac := computeTableMAC(key, tableName, storedBuckets)
	return sqlitex.ExecuteTransient(conn, `INSERT INTO integrity_tables(table_name, table_mac) VALUES (?, ?) ON CONFLICT(table_name) DO UPDATE SET table_mac = excluded.table_mac;`, &sqlitex.ExecOptions{
		Args: []any{tableName, tmac},
	})
}
