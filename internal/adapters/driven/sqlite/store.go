package sqlite

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

const (
	dbFilename         = "replica.npdb"
	defaultLockTimeout = 5 * time.Second
)

// Store implements core.ForStoringWorkspace using pure-Go SQLite (WAL) with
// three-level HMAC-SHA3-256 tamper detection and FTS5 search indexes.
type Store struct {
	lockTimeout time.Duration
}

// NewStore constructs a SQLite Store with the default 5-second lock timeout.
func NewStore() *Store {
	return &Store{lockTimeout: defaultLockTimeout}
}

// NewStoreWithTimeout constructs a SQLite Store with a custom lock timeout.
func NewStoreWithTimeout(timeout time.Duration) *Store {
	if timeout <= 0 {
		timeout = defaultLockTimeout
	}
	return &Store{lockTimeout: timeout}
}

func (s *Store) openConn(dbPath string, readOnly bool) (*sqlite.Conn, error) {
	conn, err := sqlite.OpenConn(dbPath, sqlite.OpenReadWrite|sqlite.OpenURI)
	if err != nil && readOnly {
		code := sqlite.ErrCode(err).ToPrimary()
		if code == sqlite.ResultPerm || code == sqlite.ResultReadOnly || code == sqlite.ResultCantOpen {
			conn, err = sqlite.OpenConn(dbPath, sqlite.OpenReadOnly|sqlite.OpenURI)
		}
	}
	if err != nil {
		return nil, classifySQLiteErr(err, fmt.Sprintf("open %s", dbPath))
	}
	conn.SetBusyTimeout(s.lockTimeout)
	return conn, nil
}

func classifySQLiteErr(err error, msg string) *core.StorageError {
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

func checkSchemaVersion(conn *sqlite.Conn) error {
	var ver int64
	if err := sqlitex.ExecuteTransient(conn, `PRAGMA user_version;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			ver = stmt.ColumnInt64(0)
			return nil
		},
	}); err != nil {
		return classifySQLiteErr(err, "read schema version")
	}
	if ver > schemaVersion {
		return &core.StorageError{
			Kind:    core.StorageWorkspaceIncompatible,
			Message: fmt.Sprintf("workspace schema version %d exceeds supported version %d", ver, schemaVersion),
		}
	}
	if ver < schemaVersion {
		return &core.StorageError{
			Kind:    core.StorageWorkspaceCorrupt,
			Message: fmt.Sprintf("invalid workspace schema version %d", ver),
		}
	}
	return nil
}

func bootstrapAndLoadMeta(conn *sqlite.Conn, wsPath string) (key []byte, info core.WorkspaceInfo, err error) {
	var salt []byte
	err = sqlitex.ExecuteTransient(conn, `SELECT val_blob FROM workspace_meta WHERE key = 'salt';`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			salt = make([]byte, stmt.ColumnLen(0))
			stmt.ColumnBytes(0, salt)
			return nil
		},
	})
	if err != nil {
		return nil, core.WorkspaceInfo{}, classifySQLiteErr(err, "read workspace salt")
	}
	if len(salt) != 32 {
		return nil, core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "missing or invalid workspace salt"}
	}

	key, err = deriveIntegrityKey(salt)
	if err != nil {
		return nil, core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: "derive integrity key", Cause: err}
	}

	failRows, failBuckets, err := verifyTableIntegrity(conn, key, "workspace_meta")
	if err != nil {
		return nil, core.WorkspaceInfo{}, classifySQLiteErr(err, "verify workspace_meta")
	}
	if failRows > 0 || failBuckets > 0 {
		return nil, core.WorkspaceInfo{}, &core.StorageError{
			Kind:    core.StorageWorkspaceTampered,
			Message: "workspace_meta integrity verification failed",
		}
	}

	info = core.WorkspaceInfo{Path: wsPath}
	err = sqlitex.ExecuteTransient(conn, `SELECT key, val_text, val_int FROM workspace_meta;`, &sqlitex.ExecOptions{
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
	})
	if err != nil {
		return nil, core.WorkspaceInfo{}, classifySQLiteErr(err, "read workspace metadata")
	}
	if info.Prefix == "" || info.ReplicaID == "" {
		return nil, core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "incomplete workspace metadata"}
	}
	return key, info, nil
}

func (s *Store) probeWorkspace(npPath string) (core.WorkspaceLocation, *core.StorageError) {
	st, err := os.Stat(npPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.WorkspaceLocation{}, nil
		}
		return core.WorkspaceLocation{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("stat %s", npPath), Cause: err}
	}
	if !st.IsDir() {
		return core.WorkspaceLocation{}, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: fmt.Sprintf("%s is not a directory", npPath)}
	}
	dbPath := filepath.Join(npPath, dbFilename)
	dbSt, err := os.Stat(dbPath)
	if err != nil || dbSt.IsDir() {
		return core.WorkspaceLocation{}, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: fmt.Sprintf("uninitialized or corrupt workspace at %s", npPath)}
	}

	conn, sErr := s.openConn(dbPath, true)
	if sErr != nil {
		return core.WorkspaceLocation{}, classifySQLiteErr(sErr, fmt.Sprintf("open %s", dbPath))
	}
	defer func() {
		// Best-effort close on read-only probe connection.
		_ = conn.Close()
	}()

	if err := sqlitex.ExecuteTransient(conn, `BEGIN DEFERRED;`, nil); err != nil {
		return core.WorkspaceLocation{}, classifySQLiteErr(err, "begin probe transaction")
	}
	defer func() {
		// Best-effort rollback on read-only probe transaction.
		_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
	}()

	if err := checkSchemaVersion(conn); err != nil {
		return core.WorkspaceLocation{}, classifySQLiteErr(err, "check schema version")
	}
	_, info, err := bootstrapAndLoadMeta(conn, npPath)
	if err != nil {
		return core.WorkspaceLocation{}, classifySQLiteErr(err, "verify workspace metadata")
	}
	return core.WorkspaceLocation{Path: npPath, Prefix: info.Prefix}, nil
}

func resolveExplicitNPPath(explicit, cwd string) string {
	p := explicit
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	p = filepath.Clean(p)
	if filepath.Base(p) == ".np" {
		return p
	}
	return filepath.Join(p, ".np")
}

// DiscoverWorkspace implements core.ForStoringWorkspace (NP-FLAGS-003..006).
func (s *Store) DiscoverWorkspace(_ context.Context, opts core.DiscoveryOptions) (core.WorkspaceLocation, error) {
	if opts.ExplicitWorkspace != "" {
		npPath := resolveExplicitNPPath(opts.ExplicitWorkspace, opts.CWD)
		if abs, err := filepath.Abs(npPath); err == nil {
			npPath = abs
		}
		if _, err := os.Stat(npPath); errors.Is(err, os.ErrNotExist) {
			return core.WorkspaceLocation{}, core.NewError(core.CategoryNotFound, "workspace_not_found", "Workspace not found",
				fmt.Sprintf("no .np workspace found at %s", npPath))
		}
		loc, sErr := s.probeWorkspace(npPath)
		if sErr != nil {
			return core.WorkspaceLocation{}, sErr
		}
		if opts.ExplicitPrefix != "" && loc.Prefix != opts.ExplicitPrefix {
			err := core.NewError(core.CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("workspace prefix %q does not match expected prefix %q", loc.Prefix, opts.ExplicitPrefix))
			err.Context = errorContextWithPrefixes(opts.ExplicitPrefix, loc.Prefix)
			return core.WorkspaceLocation{}, err
		}
		return loc, nil
	}

	targetPrefix := opts.ExplicitPrefix
	if targetPrefix == "" {
		targetPrefix = opts.InferredPrefix
	}

	dir := filepath.Clean(opts.CWD)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	for {
		npPath := filepath.Join(dir, ".np")
		loc, sErr := s.probeWorkspace(npPath)
		if sErr != nil {
			return core.WorkspaceLocation{}, sErr
		}
		if loc.Path != "" {
			if targetPrefix == "" || loc.Prefix == targetPrefix {
				return loc, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return core.WorkspaceLocation{}, core.NewError(core.CategoryNotFound, "workspace_not_found", "Workspace not found",
		"no matching .np workspace found")
}

func errorContextWithPrefixes(expected, actual string) *core.ErrorContext {
	return &core.ErrorContext{ExpectedPrefix: expected, ActualPrefix: actual}
}

// DiscoverForDoctor implements core.ForStoringWorkspace (NP-CMD-WORKSPACE-003).
func (s *Store) DiscoverForDoctor(_ context.Context, opts core.DiscoveryOptions) (string, *core.StorageError, error) {
	if opts.ExplicitWorkspace != "" {
		npPath := resolveExplicitNPPath(opts.ExplicitWorkspace, opts.CWD)
		if abs, err := filepath.Abs(npPath); err == nil {
			npPath = abs
		}
		if _, err := os.Stat(npPath); errors.Is(err, os.ErrNotExist) {
			return npPath, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("no .np workspace at %s", npPath)}, nil
		}
		loc, sErr := s.probeWorkspace(npPath)
		if sErr != nil {
			return npPath, sErr, nil
		}
		if opts.ExplicitPrefix != "" && loc.Prefix != opts.ExplicitPrefix {
			err := core.NewError(core.CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("workspace prefix %q does not match expected prefix %q", loc.Prefix, opts.ExplicitPrefix))
			err.Context = errorContextWithPrefixes(opts.ExplicitPrefix, loc.Prefix)
			return "", nil, err
		}
		return npPath, nil, nil
	}

	dir := filepath.Clean(opts.CWD)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	for {
		npPath := filepath.Join(dir, ".np")
		loc, sErr := s.probeWorkspace(npPath)
		if sErr != nil {
			return npPath, sErr, nil
		}
		if loc.Path != "" {
			if opts.ExplicitPrefix == "" || loc.Prefix == opts.ExplicitPrefix {
				return npPath, nil, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return opts.CWD, &core.StorageError{Kind: core.StorageIOError, Message: "no matching .np workspace found"}, nil
}

// InitWorkspace atomically initializes a new .np/ workspace (NP-CMD-WORKSPACE-001).
func (s *Store) InitWorkspace(_ context.Context, rootDir, prefix, replicaID string, salt []byte) (core.WorkspaceInfo, error) {
	absRoot, err := filepath.Abs(filepath.Clean(rootDir))
	if err != nil {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: "resolve target directory", Cause: err}
	}
	st, err := os.Stat(absRoot)
	if err != nil || !st.IsDir() {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("target directory %s does not exist or is not a directory", absRoot), Cause: err}
	}

	npPath := filepath.Join(absRoot, ".np")
	if npSt, statErr := os.Stat(npPath); statErr == nil {
		if !npSt.IsDir() {
			return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("%s exists and is not a directory", npPath)}
		}
		dbPath := filepath.Join(npPath, dbFilename)
		if _, dbErr := os.Stat(dbPath); dbErr == nil {
			return core.WorkspaceInfo{}, core.NewError(core.CategoryAlreadyExists, "workspace_already_exists", "Workspace already exists",
				fmt.Sprintf("workspace already initialized at %s", npPath))
		}
	} else if errors.Is(statErr, os.ErrNotExist) {
		if mkErr := os.Mkdir(npPath, 0o750); mkErr != nil {
			return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("create %s", npPath), Cause: mkErr}
		}
	} else {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("stat %s", npPath), Cause: statErr}
	}

	tmp, err := os.CreateTemp(npPath, ".replica-init-*.npdb")
	if err != nil {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: "create temp database", Cause: err}
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	cleanup := true
	defer func() {
		if cleanup {
			// Best-effort cleanup of abandoned temp files on init failure.
			_ = os.Remove(tmpPath)
			_ = os.Remove(tmpPath + "-wal")
			_ = os.Remove(tmpPath + "-shm")
		}
	}()

	conn, err := sqlite.OpenConn(tmpPath, sqlite.OpenReadWrite|sqlite.OpenCreate|sqlite.OpenURI)
	if err != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(err, "open temp database")
	}
	conn.SetBusyTimeout(s.lockTimeout)

	initErr := func() error {
		if err := sqlitex.ExecuteTransient(conn, `PRAGMA journal_mode=wal;`, nil); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`PRAGMA user_version = %d;`, schemaVersion), nil); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(conn, `BEGIN IMMEDIATE;`, nil); err != nil {
			return err
		}
		for _, ddl := range schemaDDL {
			if err := sqlitex.ExecuteTransient(conn, ddl, nil); err != nil {
				_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
				return err
			}
		}

		key, err := deriveIntegrityKey(salt)
		if err != nil {
			_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
			return err
		}
		if err := insertMetaRows(conn, key, prefix, replicaID, crdt.HLC{}, salt); err != nil {
			_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
			return err
		}
		for _, tbl := range protectedTables {
			if err := recomputeTableIntegrity(conn, key, tbl, nil); err != nil {
				_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
				return err
			}
		}
		return sqlitex.ExecuteTransient(conn, `COMMIT;`, nil)
	}()

	_ = conn.Close()
	if initErr != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(initErr, "initialize workspace schema")
	}

	dbPath := filepath.Join(npPath, dbFilename)
	if err := os.Rename(tmpPath, dbPath); err != nil {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: "activate initialized database", Cause: err}
	}
	cleanup = false
	return core.WorkspaceInfo{
		Path:      npPath,
		Prefix:    prefix,
		ReplicaID: replicaID,
	}, nil
}

func insertMetaRows(conn *sqlite.Conn, key []byte, prefix, replicaID string, hlc crdt.HLC, salt []byte) error {
	type metaRow struct {
		k       string
		valText *string
		valInt  *int64
		valBlob []byte
	}
	rows := []metaRow{
		{k: "salt", valBlob: salt},
		{k: "prefix", valText: &prefix},
		{k: "replica_id", valText: &replicaID},
		{k: "hlc_physical_ms", valInt: new(int64(hlc.PhysicalMS))},         // #nosec G115 -- bounded by MaxSafeUint
		{k: "hlc_logical_counter", valInt: new(int64(hlc.LogicalCounter))}, // #nosec G115 -- bounded by MaxSafeUint
	}
	for _, r := range rows {
		cols := []colVal{textCol(r.k), nullableTextCol(r.valText), nullCol(), nullCol()}
		if r.valInt != nil {
			cols[2] = intCol(*r.valInt)
		}
		if r.valBlob != nil {
			cols[3] = blobCol(r.valBlob)
		}
		mac := computeRowMAC(key, "workspace_meta", cols)
		var textArg, intArg, blobArg any
		if r.valText != nil {
			textArg = *r.valText
		}
		if r.valInt != nil {
			intArg = *r.valInt
		}
		if r.valBlob != nil {
			blobArg = r.valBlob
		}
		if err := sqlitex.ExecuteTransient(conn,
			`INSERT INTO workspace_meta(key, val_text, val_int, val_blob, row_mac) VALUES (?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{r.k, textArg, intArg, blobArg, mac}}); err != nil {
			return err
		}
	}
	return nil
}

// Read executes fn inside a deferred read transaction with integrity verification.
func (s *Store) Read(_ context.Context, wsPath string, fn func(core.WorkspaceReader) error) error {
	dbPath := filepath.Join(wsPath, dbFilename)
	conn, err := s.openConn(dbPath, true)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close on read connection.
		_ = conn.Close()
	}()

	if err := sqlitex.ExecuteTransient(conn, `BEGIN DEFERRED;`, nil); err != nil {
		return classifySQLiteErr(err, "begin read transaction")
	}
	defer func() {
		// Best-effort rollback on read transaction.
		_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
	}()

	if err := checkSchemaVersion(conn); err != nil {
		return err
	}
	key, info, err := bootstrapAndLoadMeta(conn, wsPath)
	if err != nil {
		return err
	}
	tx := &sqliteTx{conn: conn, key: key, info: info}
	if err := fn(tx); err != nil {
		return classifyIfDriverErr(err)
	}
	return nil
}

// Write executes fn inside a BEGIN IMMEDIATE transaction with integrity verification and maintenance.
func (s *Store) Write(_ context.Context, wsPath string, fn func(core.WorkspaceWriter) error) error {
	dbPath := filepath.Join(wsPath, dbFilename)
	conn, err := s.openConn(dbPath, false)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close on write connection.
		_ = conn.Close()
	}()

	if err := sqlitex.ExecuteTransient(conn, `BEGIN IMMEDIATE;`, nil); err != nil {
		return classifySQLiteErr(err, "begin write transaction")
	}
	committed := false
	defer func() {
		if !committed {
			// Best-effort rollback on aborted write transaction.
			_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
		}
	}()

	if err := checkSchemaVersion(conn); err != nil {
		return err
	}
	key, info, err := bootstrapAndLoadMeta(conn, wsPath)
	if err != nil {
		return err
	}
	tx := &sqliteTx{conn: conn, key: key, info: info}
	if err := fn(tx); err != nil {
		return classifyIfDriverErr(err)
	}
	if err := sqlitex.ExecuteTransient(conn, `COMMIT;`, nil); err != nil {
		return classifySQLiteErr(err, "commit write transaction")
	}
	committed = true
	return nil
}

func classifyIfDriverErr(err error) error {
	if _, ok := errors.AsType[*core.Error](err); ok {
		return err
	}
	if _, ok := errors.AsType[*core.StorageError](err); ok {
		return err
	}
	return classifySQLiteErr(err, "sqlite operation")
}

// ResetWorkspace atomically clears all ticket/claim data, rotates salt & replica_id, and resets HLC (docs/DESIGN.md).
func (s *Store) ResetWorkspace(_ context.Context, wsPath, newReplicaID string, newSalt []byte) (core.WorkspaceInfo, error) {
	dbPath := filepath.Join(wsPath, dbFilename)
	conn, err := s.openConn(dbPath, false)
	if err != nil {
		return core.WorkspaceInfo{}, err
	}
	defer func() {
		_ = conn.Close()
	}()

	if err := sqlitex.ExecuteTransient(conn, `BEGIN IMMEDIATE;`, nil); err != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(err, "begin reset transaction")
	}
	committed := false
	defer func() {
		if !committed {
			_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
		}
	}()

	if err := checkSchemaVersion(conn); err != nil {
		return core.WorkspaceInfo{}, err
	}
	// Verify workspace_meta under old key before modifying anything (docs/DESIGN.md).
	_, oldInfo, err := bootstrapAndLoadMeta(conn, wsPath)
	if err != nil {
		return core.WorkspaceInfo{}, err
	}

	for _, tbl := range []string{"operations", "tickets", "ticket_labels", "ticket_relationships", "ticket_comments", "local_claims"} {
		if err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`DELETE FROM %s;`, tbl), nil); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "clear table "+tbl)
		}
	}
	for _, fts := range []string{"tickets_fts", "comments_fts"} {
		if err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`DELETE FROM %s;`, fts), nil); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "clear FTS "+fts)
		}
	}
	if err := sqlitex.ExecuteTransient(conn, `DELETE FROM workspace_meta;`, nil); err != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(err, "clear workspace_meta")
	}
	if err := sqlitex.ExecuteTransient(conn, `DELETE FROM integrity_buckets;`, nil); err != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(err, "clear integrity_buckets")
	}

	newKey, err := deriveIntegrityKey(newSalt)
	if err != nil {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: "derive new integrity key", Cause: err}
	}
	if err := insertMetaRows(conn, newKey, oldInfo.Prefix, newReplicaID, crdt.HLC{}, newSalt); err != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(err, "write new metadata")
	}
	for _, tbl := range protectedTables {
		if err := recomputeTableIntegrity(conn, newKey, tbl, nil); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "recompute integrity for "+tbl)
		}
	}

	if err := sqlitex.ExecuteTransient(conn, `COMMIT;`, nil); err != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(err, "commit reset transaction")
	}
	committed = true
	return core.WorkspaceInfo{
		Path:      wsPath,
		Prefix:    oldInfo.Prefix,
		ReplicaID: newReplicaID,
	}, nil
}

// InspectIntegrity verifies every row, bucket, and table MAC and checks FTS5 consistency.
func (s *Store) InspectIntegrity(_ context.Context, wsPath string) (core.IntegrityReport, error) {
	dbPath := filepath.Join(wsPath, dbFilename)
	conn, err := s.openConn(dbPath, true)
	if err != nil {
		return core.IntegrityReport{OpenError: classifySQLiteErr(err, "open database")}, nil
	}
	defer func() {
		_ = conn.Close()
	}()

	if err := sqlitex.ExecuteTransient(conn, `BEGIN DEFERRED;`, nil); err != nil {
		return core.IntegrityReport{OpenError: classifySQLiteErr(err, "begin integrity scan")}, nil
	}
	defer func() {
		_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
	}()

	if err := checkSchemaVersion(conn); err != nil {
		return core.IntegrityReport{OpenError: classifySQLiteErr(err, "check schema version")}, nil
	}

	var salt []byte
	if err := sqlitex.ExecuteTransient(conn, `SELECT val_blob FROM workspace_meta WHERE key = 'salt';`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			salt = make([]byte, stmt.ColumnLen(0))
			stmt.ColumnBytes(0, salt)
			return nil
		},
	}); err != nil {
		return core.IntegrityReport{OpenError: classifySQLiteErr(err, "read workspace salt")}, nil
	}
	if len(salt) != 32 {
		return core.IntegrityReport{MetadataFailed: true}, nil
	}
	key, err := deriveIntegrityKey(salt)
	if err != nil {
		return core.IntegrityReport{OpenError: &core.StorageError{Kind: core.StorageIOError, Message: "derive key", Cause: err}}, nil
	}

	metaFailRows, metaFailBuckets, err := verifyTableIntegrity(conn, key, "workspace_meta")
	if err != nil {
		return core.IntegrityReport{OpenError: classifySQLiteErr(err, "verify workspace_meta")}, nil
	}
	if metaFailRows > 0 || metaFailBuckets > 0 {
		return core.IntegrityReport{MetadataFailed: true}, nil
	}

	var report core.IntegrityReport
	for _, tbl := range protectedTables[1:] {
		fr, fb, err := verifyTableIntegrity(conn, key, tbl)
		if err != nil {
			return core.IntegrityReport{OpenError: classifySQLiteErr(err, "verify "+tbl)}, nil
		}
		if fr > 0 || fb > 0 {
			report.TableFailures = append(report.TableFailures, core.IntegrityTableFailure{
				TableName:      tbl,
				FailingRows:    fr,
				FailingBuckets: fb,
			})
		}
	}

	if len(report.TableFailures) == 0 {
		drifted, fErr := checkFTSDrift(conn)
		if fErr != nil {
			return core.IntegrityReport{OpenError: classifySQLiteErr(fErr, "check FTS5 consistency")}, nil
		}
		report.FTSDrifted = drifted
	}
	return report, nil
}

func checkFTSDrift(conn *sqlite.Conn) (bool, error) {
	var ticketCount, ticketFTSCount int64
	if err := sqlitex.ExecuteTransient(conn, `SELECT count(*) FROM tickets;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error { ticketCount = stmt.ColumnInt64(0); return nil },
	}); err != nil {
		return false, err
	}
	if err := sqlitex.ExecuteTransient(conn, `SELECT count(*) FROM tickets_fts;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error { ticketFTSCount = stmt.ColumnInt64(0); return nil },
	}); err != nil {
		return false, err
	}
	if ticketCount != ticketFTSCount {
		return true, nil
	}

	var mismatch int64
	if err := sqlitex.ExecuteTransient(conn, `
		SELECT count(*) FROM tickets t
		LEFT JOIN tickets_fts f ON t.ticket_id = f.ticket_id
		WHERE f.ticket_id IS NULL
		   OR t.title != f.title
		   OR t.description != f.description
		   OR t.acceptance_criteria != f.acceptance_criteria
		   OR t.author != f.author;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error { mismatch = stmt.ColumnInt64(0); return nil },
	}); err != nil {
		return false, err
	}
	if mismatch > 0 {
		return true, nil
	}

	var cmtCount, cmtFTSCount int64
	if err := sqlitex.ExecuteTransient(conn, `SELECT count(*) FROM ticket_comments;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error { cmtCount = stmt.ColumnInt64(0); return nil },
	}); err != nil {
		return false, err
	}
	if err := sqlitex.ExecuteTransient(conn, `SELECT count(*) FROM comments_fts;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error { cmtFTSCount = stmt.ColumnInt64(0); return nil },
	}); err != nil {
		return false, err
	}
	if cmtCount != cmtFTSCount {
		return true, nil
	}

	if err := sqlitex.ExecuteTransient(conn, `
		SELECT count(*) FROM ticket_comments c
		LEFT JOIN comments_fts f ON c.comment_id = f.comment_id
		WHERE f.comment_id IS NULL
		   OR c.ticket_id != f.ticket_id
		   OR c.author != f.author
		   OR c.body != f.body;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error { mismatch = stmt.ColumnInt64(0); return nil },
	}); err != nil {
		return false, err
	}
	return mismatch > 0, nil
}

// RebuildSearchIndex atomically rebuilds FTS5 tables from MAC-verified materialized tables.
func (s *Store) RebuildSearchIndex(_ context.Context, wsPath string) error {
	dbPath := filepath.Join(wsPath, dbFilename)
	conn, err := s.openConn(dbPath, false)
	if err != nil {
		return err
	}
	defer func() {
		_ = conn.Close()
	}()

	if err := sqlitex.ExecuteTransient(conn, `BEGIN IMMEDIATE;`, nil); err != nil {
		return classifySQLiteErr(err, "begin rebuild search index")
	}
	committed := false
	defer func() {
		if !committed {
			_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
		}
	}()

	if err := checkSchemaVersion(conn); err != nil {
		return err
	}
	key, _, err := bootstrapAndLoadMeta(conn, wsPath)
	if err != nil {
		return err
	}

	for _, tbl := range []string{"tickets", "ticket_comments"} {
		fr, fb, vErr := verifyTableIntegrity(conn, key, tbl)
		if vErr != nil {
			return classifySQLiteErr(vErr, "verify "+tbl)
		}
		if fr > 0 || fb > 0 {
			return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("table %s failed integrity verification", tbl)}
		}
	}

	if err := sqlitex.ExecuteTransient(conn, `DELETE FROM tickets_fts;`, nil); err != nil {
		return classifySQLiteErr(err, "clear tickets_fts")
	}
	if err := sqlitex.ExecuteTransient(conn, `INSERT INTO tickets_fts(ticket_id, title, description, acceptance_criteria, author) SELECT ticket_id, title, description, acceptance_criteria, author FROM tickets;`, nil); err != nil {
		return classifySQLiteErr(err, "populate tickets_fts")
	}
	if err := sqlitex.ExecuteTransient(conn, `DELETE FROM comments_fts;`, nil); err != nil {
		return classifySQLiteErr(err, "clear comments_fts")
	}
	if err := sqlitex.ExecuteTransient(conn, `INSERT INTO comments_fts(comment_id, ticket_id, author, body) SELECT comment_id, ticket_id, author, body FROM ticket_comments;`, nil); err != nil {
		return classifySQLiteErr(err, "populate comments_fts")
	}

	if err := sqlitex.ExecuteTransient(conn, `COMMIT;`, nil); err != nil {
		return classifySQLiteErr(err, "commit rebuild search index")
	}
	committed = true
	return nil
}

type sqliteTx struct {
	conn *sqlite.Conn
	key  []byte
	info core.WorkspaceInfo
}

func (tx *sqliteTx) Metadata() core.WorkspaceInfo {
	return tx.info
}

func (tx *sqliteTx) AllOperations() ([]crdt.Operation, error) {
	fr, fb, err := verifyTableIntegrity(tx.conn, tx.key, "operations")
	if err != nil {
		return nil, classifySQLiteErr(err, "verify operations")
	}
	if fr > 0 || fb > 0 {
		return nil, &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "operations table failed integrity verification"}
	}

	var ops []crdt.Operation
	err = sqlitex.ExecuteTransient(tx.conn, `SELECT op_blob FROM operations ORDER BY seq ASC;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			blob := make([]byte, stmt.ColumnLen(0))
			stmt.ColumnBytes(0, blob)
			var op crdt.Operation
			if uErr := json.Unmarshal(blob, &op); uErr != nil {
				return &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "decode operation blob", Cause: uErr}
			}
			ops = append(ops, op)
			return nil
		},
	})
	return ops, err
}

func (tx *sqliteTx) ListClaims() ([]core.ClaimRecord, error) {
	fr, fb, err := verifyTableIntegrity(tx.conn, tx.key, "local_claims")
	if err != nil {
		return nil, classifySQLiteErr(err, "verify local_claims")
	}
	if fr > 0 || fb > 0 {
		return nil, &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "local_claims table failed integrity verification"}
	}

	var claims []core.ClaimRecord
	err = sqlitex.ExecuteTransient(tx.conn, `SELECT ticket_id, token_digest, claim_author, claimed_at_ms FROM local_claims ORDER BY ticket_id;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			var dig [32]byte
			if stmt.ColumnLen(1) != 32 {
				return &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "invalid claim token digest length"}
			}
			stmt.ColumnBytes(1, dig[:])
			claims = append(claims, core.ClaimRecord{
				TicketID:    stmt.ColumnText(0),
				TokenDigest: dig,
				ClaimAuthor: stmt.ColumnText(2),
				ClaimedAtMS: stmt.ColumnInt64(3),
			})
			return nil
		},
	})
	return claims, err
}

func (tx *sqliteTx) SearchTickets(query string, includeComments bool) ([]string, error) {
	ftsQuery := escapeFTSQuery(query)
	matched := make(map[string]bool)

	if ftsQuery != "" {
		if err := sqlitex.ExecuteTransient(tx.conn, `SELECT ticket_id FROM tickets_fts WHERE tickets_fts MATCH ?;`, &sqlitex.ExecOptions{
			Args: []any{ftsQuery},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				matched[stmt.ColumnText(0)] = true
				return nil
			},
		}); err != nil {
			return nil, classifySQLiteErr(err, "search tickets_fts")
		}
		if includeComments {
			if err := sqlitex.ExecuteTransient(tx.conn, `SELECT ticket_id FROM comments_fts WHERE comments_fts MATCH ?;`, &sqlitex.ExecOptions{
				Args: []any{ftsQuery},
				ResultFunc: func(stmt *sqlite.Stmt) error {
					matched[stmt.ColumnText(0)] = true
					return nil
				},
			}); err != nil {
				return nil, classifySQLiteErr(err, "search comments_fts")
			}
		}
	}

	// Verify MAC of every matched ticket row and its bucket + table MAC.
	if len(matched) > 0 {
		buckets := make(map[int]bool, len(matched))
		for tid := range matched {
			buckets[bucketOf(tid)] = true
		}
		if err := verifyBucketsAndTable(tx.conn, tx.key, "tickets", buckets); err != nil {
			return nil, err
		}
	}

	out := make([]string, 0, len(matched))
	for tid := range matched {
		out = append(out, tid)
	}
	slices.Sort(out)
	return out, nil
}

func (tx *sqliteTx) SearchComments(query string) ([]string, error) {
	ftsQuery := escapeFTSQuery(query)
	matched := make(map[string]bool)

	if ftsQuery != "" {
		if err := sqlitex.ExecuteTransient(tx.conn, `SELECT comment_id FROM comments_fts WHERE comments_fts MATCH ?;`, &sqlitex.ExecOptions{
			Args: []any{ftsQuery},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				matched[stmt.ColumnText(0)] = true
				return nil
			},
		}); err != nil {
			return nil, classifySQLiteErr(err, "search comments_fts")
		}
	}

	if len(matched) > 0 {
		buckets := make(map[int]bool, len(matched))
		for cid := range matched {
			buckets[bucketOf(cid)] = true
		}
		if err := verifyBucketsAndTable(tx.conn, tx.key, "ticket_comments", buckets); err != nil {
			return nil, err
		}
	}

	out := make([]string, 0, len(matched))
	for cid := range matched {
		out = append(out, cid)
	}
	slices.Sort(out)
	return out, nil
}

func escapeFTSQuery(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, len(fields))
	for i, f := range fields {
		parts[i] = `"` + strings.ReplaceAll(f, `"`, `""`) + `"`
	}
	return strings.Join(parts, " ")
}

func (tx *sqliteTx) AppendOperations(ops []crdt.Operation, newHLC crdt.HLC) error {
	if len(ops) == 0 {
		return nil
	}
	existingOps, err := tx.AllOperations()
	if err != nil {
		return err
	}

	// Verify touched buckets in operations before inserting.
	opBuckets := make(map[int]bool, len(ops))
	for _, op := range ops {
		opBuckets[bucketOf(op.OpID)] = true
	}
	if err := verifyBucketsAndTable(tx.conn, tx.key, "operations", opBuckets); err != nil {
		return err
	}

	seq := int64(len(existingOps))
	for _, op := range ops {
		blob, err := json.Marshal(op)
		if err != nil {
			return err
		}
		cols := []colVal{textCol(op.OpID), intCol(seq), blobCol(blob)}
		mac := computeRowMAC(tx.key, "operations", cols)
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO operations(op_id, seq, op_blob, row_mac) VALUES (?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{op.OpID, seq, blob, mac}}); err != nil {
			return err
		}
		seq++
	}
	if err := recomputeTableIntegrity(tx.conn, tx.key, "operations", opBuckets); err != nil {
		return err
	}

	allOps := append(existingOps, ops...)
	for _, tbl := range []string{"tickets", "ticket_labels", "ticket_relationships", "ticket_comments"} {
		fr, fb, vErr := verifyTableIntegrity(tx.conn, tx.key, tbl)
		if vErr != nil {
			return vErr
		}
		if fr > 0 || fb > 0 {
			return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("table %s failed integrity verification", tbl)}
		}
	}
	if err := tx.syncMaterializedTables(allOps); err != nil {
		return err
	}
	return tx.updateMetaHLCAndReplica(tx.info.ReplicaID, newHLC)
}

func (tx *sqliteTx) ReplaceAllOperations(ops []crdt.Operation, newReplicaID string, newHLC crdt.HLC) error {
	for _, tbl := range []string{"operations", "tickets", "ticket_labels", "ticket_relationships", "ticket_comments"} {
		fr, fb, vErr := verifyTableIntegrity(tx.conn, tx.key, tbl)
		if vErr != nil {
			return vErr
		}
		if fr > 0 || fb > 0 {
			return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("table %s failed integrity verification", tbl)}
		}
	}
	if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM operations;`, nil); err != nil {
		return err
	}
	for i, op := range ops {
		blob, err := json.Marshal(op)
		if err != nil {
			return err
		}
		seq := int64(i)
		cols := []colVal{textCol(op.OpID), intCol(seq), blobCol(blob)}
		mac := computeRowMAC(tx.key, "operations", cols)
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO operations(op_id, seq, op_blob, row_mac) VALUES (?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{op.OpID, seq, blob, mac}}); err != nil {
			return err
		}
	}
	if err := recomputeTableIntegrity(tx.conn, tx.key, "operations", nil); err != nil {
		return err
	}
	if err := tx.syncMaterializedTables(ops); err != nil {
		return err
	}
	return tx.updateMetaHLCAndReplica(newReplicaID, newHLC)
}

func (tx *sqliteTx) updateMetaHLCAndReplica(replicaID string, hlc crdt.HLC) error {
	buckets := map[int]bool{
		bucketOf("replica_id"):          true,
		bucketOf("hlc_physical_ms"):     true,
		bucketOf("hlc_logical_counter"): true,
	}
	if err := verifyBucketsAndTable(tx.conn, tx.key, "workspace_meta", buckets); err != nil {
		return err
	}

	repMAC := computeRowMAC(tx.key, "workspace_meta", []colVal{textCol("replica_id"), textCol(replicaID), nullCol(), nullCol()})
	if err := sqlitex.ExecuteTransient(tx.conn,
		`UPDATE workspace_meta SET val_text = ?, row_mac = ? WHERE key = 'replica_id';`,
		&sqlitex.ExecOptions{Args: []any{replicaID, repMAC}}); err != nil {
		return err
	}

	physI64 := int64(hlc.PhysicalMS) // #nosec G115 -- bounded by MaxSafeUint
	physMAC := computeRowMAC(tx.key, "workspace_meta", []colVal{textCol("hlc_physical_ms"), nullCol(), intCol(physI64), nullCol()})
	if err := sqlitex.ExecuteTransient(tx.conn,
		`UPDATE workspace_meta SET val_int = ?, row_mac = ? WHERE key = 'hlc_physical_ms';`,
		&sqlitex.ExecOptions{Args: []any{physI64, physMAC}}); err != nil {
		return err
	}

	logI64 := int64(hlc.LogicalCounter) // #nosec G115 -- bounded by MaxSafeUint
	logMAC := computeRowMAC(tx.key, "workspace_meta", []colVal{textCol("hlc_logical_counter"), nullCol(), intCol(logI64), nullCol()})
	if err := sqlitex.ExecuteTransient(tx.conn,
		`UPDATE workspace_meta SET val_int = ?, row_mac = ? WHERE key = 'hlc_logical_counter';`,
		&sqlitex.ExecOptions{Args: []any{logI64, logMAC}}); err != nil {
		return err
	}

	tx.info.ReplicaID = replicaID
	tx.info.HLC = hlc
	return recomputeTableIntegrity(tx.conn, tx.key, "workspace_meta", buckets)
}

func (tx *sqliteTx) syncMaterializedTables(ops []crdt.Operation) error {
	reduced := crdt.Reduce(ops)

	for _, tbl := range []string{"tickets", "ticket_labels", "ticket_relationships", "ticket_comments"} {
		if err := sqlitex.ExecuteTransient(tx.conn, fmt.Sprintf(`DELETE FROM %s;`, tbl), nil); err != nil {
			return err
		}
	}
	for _, fts := range []string{"tickets_fts", "comments_fts"} {
		if err := sqlitex.ExecuteTransient(tx.conn, fmt.Sprintf(`DELETE FROM %s;`, fts), nil); err != nil {
			return err
		}
	}

	for tid, mt := range reduced.Tickets {
		cMS := int64(mt.CreatedAtMS) // #nosec G115 -- bounded by MaxSafeUint
		cols := []colVal{
			textCol(tid),
			textCol(mt.Title),
			textCol(mt.Description),
			textCol(mt.AcceptanceCriteria),
			textCol(string(mt.Priority)),
			textCol(string(mt.State)),
			textCol(mt.Author),
			nullableTextCol(mt.Parent),
			intCol(cMS),
		}
		mac := computeRowMAC(tx.key, "tickets", cols)
		var parentArg any
		if mt.Parent != nil {
			parentArg = *mt.Parent
		}
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO tickets(ticket_id, title, description, acceptance_criteria, priority, state, author, parent, created_at_ms, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{tid, mt.Title, mt.Description, mt.AcceptanceCriteria, string(mt.Priority), string(mt.State), mt.Author, parentArg, cMS, mac}}); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO tickets_fts(ticket_id, title, description, acceptance_criteria, author) VALUES (?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{tid, mt.Title, mt.Description, mt.AcceptanceCriteria, mt.Author}}); err != nil {
			return err
		}

		for k, v := range mt.Labels {
			pk := tid + "\x00" + crdt.ASCIILower(k)
			lCols := []colVal{textCol(pk), textCol(tid), textCol(k), textCol(v)}
			lMAC := computeRowMAC(tx.key, "ticket_labels", lCols)
			if err := sqlitex.ExecuteTransient(tx.conn,
				`INSERT INTO ticket_labels(pk, ticket_id, key, value, row_mac) VALUES (?, ?, ?, ?, ?);`,
				&sqlitex.ExecOptions{Args: []any{pk, tid, k, v, lMAC}}); err != nil {
				return err
			}
		}

		for _, c := range mt.Comments {
			ccMS := int64(c.CreatedAtMS) // #nosec G115 -- bounded by MaxSafeUint
			cCols := []colVal{textCol(c.CommentID), textCol(tid), textCol(c.Author), textCol(c.Body), intCol(ccMS)}
			cMAC := computeRowMAC(tx.key, "ticket_comments", cCols)
			if err := sqlitex.ExecuteTransient(tx.conn,
				`INSERT INTO ticket_comments(comment_id, ticket_id, author, body, created_at_ms, row_mac) VALUES (?, ?, ?, ?, ?, ?);`,
				&sqlitex.ExecOptions{Args: []any{c.CommentID, tid, c.Author, c.Body, ccMS, cMAC}}); err != nil {
				return err
			}
			if err := sqlitex.ExecuteTransient(tx.conn,
				`INSERT INTO comments_fts(comment_id, ticket_id, author, body) VALUES (?, ?, ?, ?);`,
				&sqlitex.ExecOptions{Args: []any{c.CommentID, tid, c.Author, c.Body}}); err != nil {
				return err
			}
		}
	}

	for _, e := range reduced.ActiveBlockedBy {
		pk := "blk\x00" + e[0] + "\x00" + e[1]
		rCols := []colVal{textCol(pk), textCol("blocked_by"), textCol(e[0]), textCol(e[1]), textCol("active")}
		rMAC := computeRowMAC(tx.key, "ticket_relationships", rCols)
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO ticket_relationships(pk, kind, a_id, b_id, value, row_mac) VALUES (?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{pk, "blocked_by", e[0], e[1], "active", rMAC}}); err != nil {
			return err
		}
	}
	for _, pair := range reduced.ActiveRelated {
		pk := "rel\x00" + pair[0] + "\x00" + pair[1]
		rCols := []colVal{textCol(pk), textCol("related_to"), textCol(pair[0]), textCol(pair[1]), textCol("present")}
		rMAC := computeRowMAC(tx.key, "ticket_relationships", rCols)
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO ticket_relationships(pk, kind, a_id, b_id, value, row_mac) VALUES (?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{pk, "related_to", pair[0], pair[1], "present", rMAC}}); err != nil {
			return err
		}
	}

	for _, tbl := range []string{"tickets", "ticket_labels", "ticket_relationships", "ticket_comments"} {
		if err := recomputeTableIntegrity(tx.conn, tx.key, tbl, nil); err != nil {
			return err
		}
	}
	return nil
}

func (tx *sqliteTx) PutClaim(claim core.ClaimRecord) error {
	buckets := map[int]bool{bucketOf(claim.TicketID): true}
	if err := verifyBucketsAndTable(tx.conn, tx.key, "local_claims", buckets); err != nil {
		return err
	}
	cols := []colVal{textCol(claim.TicketID), blobCol(claim.TokenDigest[:]), textCol(claim.ClaimAuthor), intCol(claim.ClaimedAtMS)}
	mac := computeRowMAC(tx.key, "local_claims", cols)
	if err := sqlitex.ExecuteTransient(tx.conn,
		`INSERT INTO local_claims(ticket_id, token_digest, claim_author, claimed_at_ms, row_mac) VALUES (?, ?, ?, ?, ?) ON CONFLICT(ticket_id) DO UPDATE SET token_digest=excluded.token_digest, claim_author=excluded.claim_author, claimed_at_ms=excluded.claimed_at_ms, row_mac=excluded.row_mac;`,
		&sqlitex.ExecOptions{Args: []any{claim.TicketID, claim.TokenDigest[:], claim.ClaimAuthor, claim.ClaimedAtMS, mac}}); err != nil {
		return err
	}
	return recomputeTableIntegrity(tx.conn, tx.key, "local_claims", buckets)
}

func (tx *sqliteTx) DeleteClaim(ticketID string) error {
	buckets := map[int]bool{bucketOf(ticketID): true}
	if err := verifyBucketsAndTable(tx.conn, tx.key, "local_claims", buckets); err != nil {
		return err
	}
	if err := sqlitex.ExecuteTransient(tx.conn,
		`DELETE FROM local_claims WHERE ticket_id = ?;`,
		&sqlitex.ExecOptions{Args: []any{ticketID}}); err != nil {
		return err
	}
	return recomputeTableIntegrity(tx.conn, tx.key, "local_claims", buckets)
}

func (tx *sqliteTx) ClearAllClaims() error {
	fr, fb, err := verifyTableIntegrity(tx.conn, tx.key, "local_claims")
	if err != nil {
		return err
	}
	if fr > 0 || fb > 0 {
		return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "local_claims table failed integrity verification"}
	}
	if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM local_claims;`, nil); err != nil {
		return err
	}
	return recomputeTableIntegrity(tx.conn, tx.key, "local_claims", nil)
}

// VerifyIntegrityRowPresence checks a single claim row by PK (useful in tests / targeted reads).
func VerifyEmptyRowAbsence(conn *sqlite.Conn, key []byte, tableName, pk string) error {
	return verifyBucketsAndTable(conn, key, tableName, map[int]bool{bucketOf(pk): true})
}
