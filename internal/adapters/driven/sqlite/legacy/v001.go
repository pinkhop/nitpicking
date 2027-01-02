package legacy

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha3"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash"
	"strings"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

const (
	v1BucketCount = 1024
	v1HKDFInfo    = "nitpicking-integrity-v1"
)

// ExportedWorkspace holds the verified logical bundle and active claim count
// extracted from a retired SQLite workspace schema.
type ExportedWorkspace struct {
	Info         core.WorkspaceInfo
	Operations   []crdt.Operation
	ActiveClaims int
	FromVersion  int
}

// VerifyMeta verifies only the workspace_meta table of a retired schema version
// under its original integrity key so workspace reset can recover a workspace
// whose discarded data tables were tampered with.
func VerifyMeta(conn *sqlite.Conn, version int64, appSecret []byte, wsPath string) (core.WorkspaceInfo, error) {
	switch version {
	case 1:
		_, info, err := verifyMetaV1(conn, appSecret, wsPath)
		return info, err
	default:
		return core.WorkspaceInfo{}, &core.StorageError{
			Kind:    core.StorageWorkspaceCorrupt,
			Message: fmt.Sprintf("unsupported legacy workspace schema version %d", version),
		}
	}
}

// InspectAndExport verifies every protected table of a retired schema version
// and exports its ordered logical operation bundle and active claim count.
func InspectAndExport(conn *sqlite.Conn, version int64, appSecret []byte, wsPath string) (ExportedWorkspace, error) {
	switch version {
	case 1:
		return inspectAndExportV1(conn, appSecret, wsPath)
	default:
		return ExportedWorkspace{}, &core.StorageError{
			Kind:    core.StorageWorkspaceCorrupt,
			Message: fmt.Sprintf("unsupported legacy workspace schema version %d", version),
		}
	}
}

// DropSchema removes all user and FTS5 tables belonging to a retired schema
// version inside the caller's active write transaction.
func DropSchema(conn *sqlite.Conn, version int64) error {
	switch version {
	case 1:
		return dropSchemaV1(conn)
	default:
		return &core.StorageError{
			Kind:    core.StorageWorkspaceCorrupt,
			Message: fmt.Sprintf("unsupported legacy workspace schema version %d", version),
		}
	}
}

var v1ProtectedTables = []string{
	"workspace_meta",
	"operations",
	"tickets",
	"ticket_labels",
	"ticket_relationships",
	"ticket_comments",
	"local_claims",
}

var v1DropOrder = []string{
	"tickets_fts",
	"comments_fts",
	"local_claims",
	"ticket_comments",
	"ticket_relationships",
	"ticket_labels",
	"tickets",
	"operations",
	"integrity_buckets",
	"integrity_tables",
	"workspace_meta",
}

func v1SelectAllQuery(tableName string) string {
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

type v1ColTag byte

const (
	v1TagNull v1ColTag = 0x00
	v1TagInt  v1ColTag = 0x01
	v1TagText v1ColTag = 0x02
	v1TagBlob v1ColTag = 0x03
)

type v1ColVal struct {
	tag  v1ColTag
	i64  int64
	text string
	blob []byte
}

func v1BucketOf(pk string) int {
	sum := sha3.Sum256([]byte(pk))
	return int(binary.BigEndian.Uint64(sum[:8]) % v1BucketCount) // #nosec G115 -- modulo 1024
}

func v1WriteLenPrefixed(mac interface{ Write([]byte) (int, error) }, data []byte) {
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], uint32(len(data))) // #nosec G115 -- bounded field
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write(b4[:])
	_, _ = mac.Write(data)
}

func v1NewSHA3Hash() hash.Hash {
	return sha3.New256()
}

func v1ComputeRowMAC(key []byte, tableName string, cols []v1ColVal) []byte {
	mac := hmac.New(v1NewSHA3Hash, key)
	v1WriteLenPrefixed(mac, []byte(tableName))
	var b4 [4]byte
	var b8 [8]byte
	for _, c := range cols {
		// hash.Hash.Write never returns an error.
		_, _ = mac.Write([]byte{byte(c.tag)})
		switch c.tag {
		case v1TagNull:
		case v1TagInt:
			binary.BigEndian.PutUint64(b8[:], uint64(c.i64)) // #nosec G115 -- bit-preserving encoding
			_, _ = mac.Write(b8[:])
		case v1TagText:
			binary.BigEndian.PutUint32(b4[:], uint32(len(c.text))) // #nosec G115 -- bounded column length
			_, _ = mac.Write(b4[:])
			_, _ = mac.Write([]byte(c.text))
		case v1TagBlob:
			binary.BigEndian.PutUint32(b4[:], uint32(len(c.blob))) // #nosec G115 -- bounded column length
			_, _ = mac.Write(b4[:])
			_, _ = mac.Write(c.blob)
		}
	}
	return mac.Sum(nil)
}

func v1ComputeBucketMAC(key []byte, tableName string, bucketID int, rowMACs [][]byte) []byte {
	mac := hmac.New(v1NewSHA3Hash, key)
	v1WriteLenPrefixed(mac, []byte(tableName))
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], uint32(bucketID)) // #nosec G115 -- 0 <= bucketID < 1024
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write(b4[:])
	binary.BigEndian.PutUint32(b4[:], uint32(len(rowMACs))) // #nosec G115 -- bounded row count
	_, _ = mac.Write(b4[:])
	for _, rm := range rowMACs {
		v1WriteLenPrefixed(mac, rm)
	}
	return mac.Sum(nil)
}

func v1ComputeTableMAC(key []byte, tableName string, storedBuckets map[int][]byte) []byte {
	mac := hmac.New(v1NewSHA3Hash, key)
	v1WriteLenPrefixed(mac, []byte(tableName))
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], v1BucketCount)
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write(b4[:])
	for b := range v1BucketCount {
		bmac, ok := storedBuckets[b]
		if !ok {
			bmac = v1ComputeBucketMAC(key, tableName, b, nil)
		}
		v1WriteLenPrefixed(mac, bmac)
	}
	return mac.Sum(nil)
}

func verifyTableV1(conn *sqlite.Conn, key []byte, tableName string) error {
	bucketRows := make(map[int][][]byte)
	failRows := 0

	query := v1SelectAllQuery(tableName)
	if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			pk := stmt.ColumnText(0)
			cols := make([]v1ColVal, stmt.ColumnCount()-1)
			for i := range len(cols) {
				switch stmt.ColumnType(i) {
				case sqlite.TypeNull:
					cols[i] = v1ColVal{tag: v1TagNull}
				case sqlite.TypeInteger:
					cols[i] = v1ColVal{tag: v1TagInt, i64: stmt.ColumnInt64(i)}
				case sqlite.TypeText:
					cols[i] = v1ColVal{tag: v1TagText, text: stmt.ColumnText(i)}
				case sqlite.TypeBlob:
					b := make([]byte, stmt.ColumnLen(i))
					stmt.ColumnBytes(i, b)
					cols[i] = v1ColVal{tag: v1TagBlob, blob: b}
				default:
					cols[i] = v1ColVal{tag: v1TagText, text: stmt.ColumnText(i)}
				}
			}
			macIdx := stmt.ColumnCount() - 1
			gotMAC := make([]byte, stmt.ColumnLen(macIdx))
			stmt.ColumnBytes(macIdx, gotMAC)
			wantMAC := v1ComputeRowMAC(key, tableName, cols)
			if !hmac.Equal(gotMAC, wantMAC) {
				failRows++
			}
			b := v1BucketOf(pk)
			bucketRows[b] = append(bucketRows[b], gotMAC)
			return nil
		},
	}); err != nil {
		return classifyLegacyErr(err, "verify legacy v1 "+tableName)
	}

	storedBuckets := make(map[int][]byte)
	outOfRangeBuckets := 0
	if err := sqlitex.ExecuteTransient(conn, `SELECT bucket_id, bucket_mac FROM integrity_buckets WHERE table_name = ?;`, &sqlitex.ExecOptions{
		Args: []any{tableName},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			// SQLite converts stored text or a fraction when it is read as an integer. Ask for the
			// type first, because it is undefined after a conversion.
			if stmt.ColumnType(0) != sqlite.TypeInteger {
				outOfRangeBuckets++
				return nil
			}
			bid := stmt.ColumnInt64(0)
			if bid < 0 || bid >= v1BucketCount {
				outOfRangeBuckets++
				return nil
			}
			bm := make([]byte, stmt.ColumnLen(1))
			stmt.ColumnBytes(1, bm)
			storedBuckets[int(bid)] = bm
			return nil
		},
	}); err != nil {
		return classifyLegacyErr(err, "read legacy v1 buckets for "+tableName)
	}

	failBuckets := outOfRangeBuckets
	for b := range v1BucketCount {
		wantB := v1ComputeBucketMAC(key, tableName, b, bucketRows[b])
		gotB, exists := storedBuckets[b]
		if len(bucketRows[b]) == 0 {
			if exists && !hmac.Equal(gotB, wantB) {
				failBuckets++
			}
		} else if !exists || !hmac.Equal(gotB, wantB) {
			failBuckets++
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
		return classifyLegacyErr(err, "read legacy v1 table_mac for "+tableName)
	}

	wantTableMAC := v1ComputeTableMAC(key, tableName, storedBuckets)
	if !foundTableMAC || !hmac.Equal(gotTableMAC, wantTableMAC) {
		failBuckets++
	}

	if failRows > 0 || failBuckets > 0 {
		return &core.StorageError{
			Kind:    core.StorageWorkspaceTampered,
			Message: fmt.Sprintf("legacy v1 table %s failed integrity verification (%d failing row(s), %d failing bucket(s))", tableName, failRows, failBuckets),
		}
	}
	return nil
}

func verifyMetaV1(conn *sqlite.Conn, appSecret []byte, wsPath string) ([]byte, core.WorkspaceInfo, error) {
	var salt []byte
	if err := sqlitex.ExecuteTransient(conn, `SELECT val_blob FROM workspace_meta WHERE key = 'salt';`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			salt = make([]byte, stmt.ColumnLen(0))
			stmt.ColumnBytes(0, salt)
			return nil
		},
	}); err != nil {
		return nil, core.WorkspaceInfo{}, classifyLegacyErr(err, "read legacy v1 salt")
	}
	if len(salt) != 32 {
		return nil, core.WorkspaceInfo{}, &core.StorageError{
			Kind:    core.StorageWorkspaceCorrupt,
			Message: "missing or invalid legacy v1 workspace salt",
		}
	}

	key, err := hkdf.Key(sha3.New256, appSecret, salt, v1HKDFInfo, 32)
	if err != nil {
		return nil, core.WorkspaceInfo{}, &core.StorageError{
			Kind:    core.StorageIOError,
			Message: "derive legacy v1 integrity key",
			Cause:   err,
		}
	}

	if err := verifyTableV1(conn, key, "workspace_meta"); err != nil {
		return nil, core.WorkspaceInfo{}, err
	}

	info := core.WorkspaceInfo{Path: wsPath}
	if err := sqlitex.ExecuteTransient(conn, `SELECT key, val_text, val_int FROM workspace_meta;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			switch stmt.ColumnText(0) {
			case "prefix":
				info.Prefix = stmt.ColumnText(1)
			case "replica_id":
				info.ReplicaID = stmt.ColumnText(1)
			case "hlc_physical_ms":
				info.HLC.PhysicalMS = uint64(stmt.ColumnInt64(2)) // #nosec G115 -- non-negative timestamp
			case "hlc_logical_counter":
				info.HLC.LogicalCounter = uint64(stmt.ColumnInt64(2)) // #nosec G115 -- non-negative counter
			}
			return nil
		},
	}); err != nil {
		return nil, core.WorkspaceInfo{}, classifyLegacyErr(err, "read legacy v1 metadata")
	}
	if info.Prefix == "" || info.ReplicaID == "" {
		return nil, core.WorkspaceInfo{}, &core.StorageError{
			Kind:    core.StorageWorkspaceCorrupt,
			Message: "incomplete legacy v1 workspace metadata",
		}
	}
	return key, info, nil
}

func inspectAndExportV1(conn *sqlite.Conn, appSecret []byte, wsPath string) (ExportedWorkspace, error) {
	key, info, err := verifyMetaV1(conn, appSecret, wsPath)
	if err != nil {
		return ExportedWorkspace{}, err
	}

	for _, tbl := range v1ProtectedTables[1:] {
		if err := verifyTableV1(conn, key, tbl); err != nil {
			return ExportedWorkspace{}, err
		}
	}

	var ops []crdt.Operation
	if err := sqlitex.ExecuteTransient(conn, `SELECT op_blob FROM operations ORDER BY seq ASC;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			blob := make([]byte, stmt.ColumnLen(0))
			stmt.ColumnBytes(0, blob)
			var op crdt.Operation
			if uErr := json.Unmarshal(blob, &op); uErr != nil {
				return &core.StorageError{
					Kind:    core.StorageWorkspaceCorrupt,
					Message: "decode legacy v1 operation blob",
					Cause:   uErr,
				}
			}
			ops = append(ops, op)
			return nil
		},
	}); err != nil {
		return ExportedWorkspace{}, classifyLegacyErr(err, "export legacy v1 operations")
	}

	var activeClaims int
	if err := sqlitex.ExecuteTransient(conn, `SELECT count(*) FROM local_claims;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			activeClaims = stmt.ColumnInt(0)
			return nil
		},
	}); err != nil {
		return ExportedWorkspace{}, classifyLegacyErr(err, "count legacy v1 local claims")
	}

	return ExportedWorkspace{
		Info:         info,
		Operations:   ops,
		ActiveClaims: activeClaims,
		FromVersion:  1,
	}, nil
}

func dropSchemaV1(conn *sqlite.Conn) error {
	for _, tbl := range v1DropOrder {
		if err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`DROP TABLE IF EXISTS %s;`, tbl), nil); err != nil {
			return classifyLegacyErr(err, "drop legacy v1 table "+tbl)
		}
	}
	return nil
}

func classifyLegacyErr(err error, msg string) *core.StorageError {
	if err == nil {
		return nil
	}
	if se, ok := errors.AsType[*core.StorageError](err); ok {
		return se
	}
	code := sqlite.ErrCode(err).ToPrimary()
	switch code {
	case sqlite.ResultBusy, sqlite.ResultLocked:
		return &core.StorageError{Kind: core.StorageLockTimeout, Message: msg, Cause: err}
	case sqlite.ResultCorrupt, sqlite.ResultNotADB:
		return &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: msg, Cause: err}
	default:
		if strings.Contains(err.Error(), "no such table") || strings.Contains(err.Error(), "no such column") {
			return &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: msg, Cause: err}
		}
		return &core.StorageError{Kind: core.StorageIOError, Message: msg, Cause: err}
	}
}
