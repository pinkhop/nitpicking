package sqlite

import (
	"context"
	"crypto/rand"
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
	saltByteLength     = 32

	// workspaceDirMode and databaseFileMode are the modes InitWorkspace asks
	// for when it creates .np/ and the database. The process umask can narrow
	// either, and nothing widens them afterward.
	workspaceDirMode = 0o750
	databaseFileMode = 0o600
)

// Store implements the four split workspace ports (ForManagingWorkspaces,
// ForInspectingWorkspaces, ForReadingWorkspaces, ForWritingWorkspaces) using
// pure-Go SQLite (WAL) with Schema v2, three-level HMAC-SHA3-256 tamper
// detection, and FTS5 search indexes.
type Store struct {
	lockTimeout time.Duration
	placements  []placement
}

// NewStore constructs a SQLite Store with the default 5-second lock timeout.
func NewStore() *Store {
	return NewStoreWithTimeout(defaultLockTimeout)
}

// NewStoreWithTimeout constructs a SQLite Store with a custom lock timeout.
func NewStoreWithTimeout(timeout time.Duration) *Store {
	if timeout <= 0 {
		timeout = defaultLockTimeout
	}
	return &Store{lockTimeout: timeout, placements: defaultPlacements()}
}

func (s *Store) openConn(dbPath string, readOnly bool) (*sqlite.Conn, error) {
	conn, err := sqlite.OpenConn(dbPath, sqlite.OpenReadWrite)
	if err != nil && readOnly {
		code := sqlite.ErrCode(err).ToPrimary()
		if code == sqlite.ResultPerm || code == sqlite.ResultReadOnly || code == sqlite.ResultCantOpen {
			conn, err = sqlite.OpenConn(dbPath, sqlite.OpenReadOnly)
		}
	}
	if err != nil {
		return nil, classifySQLiteErr(err, fmt.Sprintf("open %s", dbPath))
	}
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

func readSchemaVersion(conn *sqlite.Conn) (int64, error) {
	var ver int64
	if err := sqlitex.ExecuteTransient(conn, `PRAGMA user_version;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			ver = stmt.ColumnInt64(0)
			return nil
		},
	}); err != nil {
		return 0, classifySQLiteErr(err, "read schema version")
	}
	return ver, nil
}

func validateSaltLength(salt []byte) error {
	if len(salt) != saltByteLength {
		return &core.StorageError{
			Kind:    core.StorageIOError,
			Message: fmt.Sprintf("invalid workspace salt length %d (expected %d bytes)", len(salt), saltByteLength),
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
	if len(salt) != saltByteLength {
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

// InitWorkspace atomically initializes a new .np/ workspace via a staging
// directory (NP-CMD-WORKSPACE-001, NP-CONCURRENCY-003).
func (s *Store) InitWorkspace(ctx context.Context, rootDir, prefix, replicaID string, salt []byte) (_ core.WorkspaceInfo, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := validateSaltLength(salt); err != nil {
		return core.WorkspaceInfo{}, err
	}

	absRoot, err := filepath.Abs(filepath.Clean(rootDir))
	if err != nil {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: "resolve target directory", Cause: err}
	}
	st, err := os.Stat(absRoot)
	if err != nil || !st.IsDir() {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("target directory %s does not exist or is not a directory", absRoot), Cause: err}
	}

	npPath := filepath.Join(absRoot, ".np")
	npExists, err := workspaceDirectoryExists(npPath)
	if err != nil {
		return core.WorkspaceInfo{}, err
	}
	stageParent := absRoot
	if npExists {
		// The database will move into the existing directory, which can be a mount point or a
		// link to another volume.
		stageParent = npPath
		if _, err := os.Stat(filepath.Join(npPath, dbFilename)); err == nil {
			return core.WorkspaceInfo{}, core.NewWorkspaceAlreadyExistsError(npPath)
		}
	}

	stageDir, err := createStagingDir(stageParent)
	if err != nil {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: "create staging workspace directory", Cause: err}
	}
	defer func() {
		// Best-effort cleanup of staging directory after activation or failure. It does not exist
		// if it has become the workspace directory.
		_ = os.RemoveAll(stageDir)
	}()

	stageDB := filepath.Join(stageDir, dbFilename)
	if err := createEmptyDatabaseFile(stageDB); err != nil {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: "create staging database", Cause: err}
	}
	// The file exists, so the connection is opened without OpenCreate: SQLite
	// must never be the one to create the database, or it would choose the mode.
	conn, err := sqlite.OpenConn(stageDB, sqlite.OpenReadWrite)
	if err != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(err, "open staging database")
	}
	conn.SetBusyTimeout(s.lockTimeout)
	conn.SetInterrupt(ctx.Done())

	initErr := func() error {
		if err := sqlitex.ExecuteTransient(conn, `PRAGMA journal_mode=wal;`, nil); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(conn, `BEGIN IMMEDIATE;`, nil); err != nil {
			return err
		}
		if err := initializeAndPopulateSchemaV2(conn, prefix, replicaID, crdt.HLC{}, salt, nil); err != nil {
			// Best-effort rollback on failed staging initialization.
			_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
			return err
		}
		if err := sqlitex.ExecuteTransient(conn, `COMMIT;`, nil); err != nil {
			return err
		}
		var busy int
		if err := sqlitex.ExecuteTransient(conn, `PRAGMA wal_checkpoint(TRUNCATE);`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *sqlite.Stmt) error {
				busy = stmt.ColumnInt(0)
				return nil
			},
		}); err != nil {
			return err
		}
		if busy != 0 {
			return &core.StorageError{Kind: core.StorageLockTimeout, Message: "wal_checkpoint(TRUNCATE) reported busy during initialization"}
		}
		return nil
	}()

	closeErr := conn.Close()
	if err := core.CanceledError(ctx); err != nil {
		return core.WorkspaceInfo{}, err
	}
	if initErr != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(initErr, "initialize workspace schema")
	}
	if closeErr != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(closeErr, "close staging database")
	}

	// Best-effort removal of empty WAL sidecars after TRUNCATE checkpoint and close.
	_ = os.Remove(stageDB + "-wal")
	_ = os.Remove(stageDB + "-shm")

	if err := s.activateStagedWorkspace(stageDir, npPath, npExists); err != nil {
		return core.WorkspaceInfo{}, err
	}
	return core.WorkspaceInfo{
		Path:      npPath,
		Prefix:    prefix,
		ReplicaID: replicaID,
	}, nil
}

// workspaceDirectoryExists reports whether npPath is a directory or a link to one. It fails if
// something else has that name, including a link to nothing, because init must not replace it.
//
// It does not infer the answer from an attempt to read the directory. On Windows, the error for a
// path that is not a directory also matches os.ErrNotExist.
func workspaceDirectoryExists(npPath string) (bool, error) {
	if _, err := os.Lstat(npPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("stat %s", npPath), Cause: err}
	}
	target, err := os.Stat(npPath)
	if err != nil {
		return false, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("%s exists and cannot be examined", npPath), Cause: err}
	}
	if !target.IsDir() {
		return false, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("%s exists and is not a directory", npPath)}
	}
	return true, nil
}

// createStagingDir creates an empty, uniquely named directory in parent for
// InitWorkspace to build a workspace in and then rename to .np/.
//
// It calls os.Mkdir, not os.MkdirTemp, because the directory becomes the
// workspace directory and so needs that directory's mode. os.MkdirTemp always
// creates mode 0700, and widening that with os.Chmod would bypass the umask.
// The random part of the name has 128 bits, so a name is never reused and no
// retry is needed.
func createStagingDir(parent string) (string, error) {
	stageDir := filepath.Join(parent, ".np-init-"+rand.Text())
	if err := os.Mkdir(stageDir, workspaceDirMode); err != nil {
		return "", err
	}
	return stageDir, nil
}

// createEmptyDatabaseFile creates a zero-length file at path, which SQLite
// opens as an empty database, and fails if a file is already there.
//
// Creating the file here, before SQLite opens it, is what makes the database
// owner-only: SQLite creates a missing database with mode 0644. SQLite gives
// the WAL and shared-memory files the database's mode, so they are owner-only
// as well.
func createEmptyDatabaseFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, databaseFileMode) // #nosec G304 -- path is inside the staging directory that InitWorkspace just created
	if err != nil {
		return err
	}
	return file.Close()
}

// initializeAndPopulateSchemaV2 creates all Schema v2 tables, sets PRAGMA user_version,
// populates metadata, operations, materialized tables, FTS5 indexes, and workspace_tallies,
// and computes all integrity MACs inside the caller's active write transaction.
func initializeAndPopulateSchemaV2(conn *sqlite.Conn, prefix, replicaID string, hlc crdt.HLC, salt []byte, ops []crdt.Operation) error {
	if err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`PRAGMA user_version = %d;`, schemaVersion), nil); err != nil {
		return err
	}
	for _, ddl := range schemaDDL {
		if err := sqlitex.ExecuteTransient(conn, ddl, nil); err != nil {
			return err
		}
	}
	if err := createSearchIndexes(conn); err != nil {
		return err
	}
	return populateSchemaV2InPlace(conn, prefix, replicaID, hlc, salt, ops)
}

func populateSchemaV2InPlace(conn *sqlite.Conn, prefix, replicaID string, hlc crdt.HLC, salt []byte, ops []crdt.Operation) error {
	key, err := deriveIntegrityKey(salt)
	if err != nil {
		return &core.StorageError{Kind: core.StorageIOError, Message: "derive integrity key", Cause: err}
	}
	if err := insertMetaRows(conn, key, prefix, replicaID, hlc, salt); err != nil {
		return err
	}
	if err := insertOperationsBulk(conn, key, ops); err != nil {
		return err
	}
	if err := populateMaterializedTablesV2(conn, key, ops); err != nil {
		return err
	}
	for _, tbl := range protectedTables {
		if err := recomputeTableIntegrity(conn, key, tbl, nil); err != nil {
			return err
		}
	}
	return nil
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
		bid := bucketOf(r.k)
		cols := []colVal{textCol(r.k), intCol(int64(bid)), nullableTextCol(r.valText), nullCol(), nullCol()}
		if r.valInt != nil {
			cols[3] = intCol(*r.valInt)
		}
		if r.valBlob != nil {
			cols[4] = blobCol(r.valBlob)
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
			`INSERT INTO workspace_meta(key, bucket_id, val_text, val_int, val_blob, row_mac) VALUES (?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{r.k, bid, textArg, intArg, blobArg, mac}}); err != nil {
			return err
		}
	}
	return nil
}

func opTargetTickets(op crdt.Operation, opsByID map[string]crdt.Operation) (string, *string) {
	switch op.OpType {
	case crdt.OpBlockingSet, crdt.OpRelatedSet:
		return op.Endpoints[0], new(op.Endpoints[1])
	case crdt.OpBranchDismiss:
		if op.CausalParent != nil {
			if target, ok := opsByID[*op.CausalParent]; ok && target.OpType != crdt.OpBranchDismiss {
				return opTargetTickets(target, opsByID)
			}
		}
		return op.OpID, nil
	default:
		return op.TicketID, nil
	}
}

func insertOperationsBulk(conn *sqlite.Conn, key []byte, ops []crdt.Operation) error {
	if len(ops) == 0 {
		return nil
	}
	opsByID := make(map[string]crdt.Operation, len(ops))
	for _, op := range ops {
		opsByID[op.OpID] = op
	}
	for i, op := range ops {
		blob, err := json.Marshal(op)
		if err != nil {
			return err
		}
		seq := int64(i)
		bid := bucketOf(op.OpID)
		ticketA, ticketB := opTargetTickets(op, opsByID)
		cols := []colVal{
			textCol(op.OpID),
			intCol(int64(bid)),
			intCol(seq),
			textCol(ticketA),
			nullableTextCol(ticketB),
			blobCol(blob),
		}
		mac := computeRowMAC(key, "operations", cols)
		var ticketBArg any
		if ticketB != nil {
			ticketBArg = *ticketB
		}
		if err := sqlitex.ExecuteTransient(conn,
			`INSERT INTO operations(op_id, bucket_id, seq, ticket_a, ticket_b, op_blob, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{op.OpID, bid, seq, ticketA, ticketBArg, blob, mac}}); err != nil {
			return err
		}
	}
	return nil
}

func encodePossiblyDivergedSlots(slots []string) (string, error) {
	if len(slots) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(slots)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func populateMaterializedTablesV2(conn *sqlite.Conn, key []byte, ops []crdt.Operation) error {
	reduced := crdt.Reduce(ops)

	var openTickets, deferredTickets, closedTickets int64
	var openComments, deferredComments, closedComments int64

	ticketIDs := make([]string, 0, len(reduced.Tickets))
	for tid := range reduced.Tickets {
		ticketIDs = append(ticketIDs, tid)
	}
	slices.Sort(ticketIDs)

	for _, tid := range ticketIDs {
		mt := reduced.Tickets[tid]
		switch mt.State {
		case crdt.StateOpen:
			openTickets++
			openComments += int64(len(mt.Comments))
		case crdt.StateDeferred:
			deferredTickets++
			deferredComments += int64(len(mt.Comments))
		case crdt.StateClosed:
			closedTickets++
			closedComments += int64(len(mt.Comments))
		}

		cMS := int64(mt.CreatedAtMS) // #nosec G115 -- bounded by MaxSafeUint
		tBid := bucketOf(tid)
		authorLower := crdt.ASCIILower(mt.Author)
		cols := []colVal{
			textCol(tid),
			intCol(int64(tBid)),
			textCol(mt.Title),
			textCol(mt.Description),
			textCol(mt.AcceptanceCriteria),
			textCol(string(mt.Priority)),
			textCol(string(mt.State)),
			textCol(mt.Author),
			textCol(authorLower),
			nullableTextCol(mt.Parent),
			intCol(cMS),
		}
		mac := computeRowMAC(key, "tickets", cols)
		var parentArg any
		if mt.Parent != nil {
			parentArg = *mt.Parent
		}
		if err := sqlitex.ExecuteTransient(conn,
			`INSERT INTO tickets(ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, parent, created_at_ms, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{tid, tBid, mt.Title, mt.Description, mt.AcceptanceCriteria, string(mt.Priority), string(mt.State), mt.Author, authorLower, parentArg, cMS, mac}}); err != nil {
			return err
		}
		ticketRowID := conn.LastInsertRowID()
		if err := sqlitex.ExecuteTransient(conn,
			`INSERT INTO tickets_fts(rowid, ticket_id, title, description, acceptance_criteria, author) VALUES (?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{ticketRowID, tid, mt.Title, mt.Description, mt.AcceptanceCriteria, mt.Author}}); err != nil {
			return err
		}

		for k, v := range mt.Labels {
			kl := crdt.ASCIILower(k)
			pk := tid + "\x00" + kl
			lBid := bucketOf(pk)
			lCols := []colVal{textCol(pk), intCol(int64(lBid)), textCol(tid), textCol(kl), textCol(k), textCol(v)}
			lMAC := computeRowMAC(key, "ticket_labels", lCols)
			if err := sqlitex.ExecuteTransient(conn,
				`INSERT INTO ticket_labels(pk, bucket_id, ticket_id, key_lower, key, value, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?);`,
				&sqlitex.ExecOptions{Args: []any{pk, lBid, tid, kl, k, v, lMAC}}); err != nil {
				return err
			}
		}

		for ord, c := range mt.Comments {
			ccMS := int64(c.CreatedAtMS) // #nosec G115 -- bounded by MaxSafeUint
			cBid := bucketOf(c.CommentID)
			cAuthorLower := crdt.ASCIILower(c.Author)
			divJSON, err := encodePossiblyDivergedSlots(c.PossiblyDivergedSlots)
			if err != nil {
				return err
			}
			cCols := []colVal{
				textCol(c.CommentID),
				intCol(int64(cBid)),
				textCol(tid),
				intCol(int64(ord)),
				textCol(c.Author),
				textCol(cAuthorLower),
				textCol(c.Body),
				intCol(ccMS),
				textCol(divJSON),
			}
			cMAC := computeRowMAC(key, "ticket_comments", cCols)
			if err := sqlitex.ExecuteTransient(conn,
				`INSERT INTO ticket_comments(comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
				&sqlitex.ExecOptions{Args: []any{c.CommentID, cBid, tid, ord, c.Author, cAuthorLower, c.Body, ccMS, divJSON, cMAC}}); err != nil {
				return err
			}
			commentRowID := conn.LastInsertRowID()
			if err := sqlitex.ExecuteTransient(conn,
				`INSERT INTO comments_fts(rowid, comment_id, ticket_id, author, body) VALUES (?, ?, ?, ?, ?);`,
				&sqlitex.ExecOptions{Args: []any{commentRowID, c.CommentID, tid, c.Author, c.Body}}); err != nil {
				return err
			}
		}
	}

	for _, e := range reduced.ActiveBlockedBy {
		pk := blockedByRowKey(e[0], e[1])
		rBid := bucketOf(pk)
		rCols := []colVal{textCol(pk), intCol(int64(rBid)), textCol("blocked_by"), textCol(e[0]), textCol(e[1]), textCol("active")}
		rMAC := computeRowMAC(key, "ticket_relationships", rCols)
		if err := sqlitex.ExecuteTransient(conn,
			`INSERT INTO ticket_relationships(pk, bucket_id, kind, a_id, b_id, value, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{pk, rBid, "blocked_by", e[0], e[1], "active", rMAC}}); err != nil {
			return err
		}
	}
	for _, pair := range reduced.ActiveRelated {
		pk := relatedRowKey(pair[0], pair[1])
		rBid := bucketOf(pk)
		rCols := []colVal{textCol(pk), intCol(int64(rBid)), textCol("related_to"), textCol(pair[0]), textCol(pair[1]), textCol("present")}
		rMAC := computeRowMAC(key, "ticket_relationships", rCols)
		if err := sqlitex.ExecuteTransient(conn,
			`INSERT INTO ticket_relationships(pk, bucket_id, kind, a_id, b_id, value, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{pk, rBid, "related_to", pair[0], pair[1], "present", rMAC}}); err != nil {
			return err
		}
	}

	return insertTallyRows(conn, key, [3]tallyRow{
		{state: string(crdt.StateOpen), ticketCount: openTickets, commentCount: openComments},
		{state: string(crdt.StateDeferred), ticketCount: deferredTickets, commentCount: deferredComments},
		{state: string(crdt.StateClosed), ticketCount: closedTickets, commentCount: closedComments},
	})
}

type tallyRow struct {
	state        string
	ticketCount  int64
	commentCount int64
}

func insertTallyRows(conn *sqlite.Conn, key []byte, rows [3]tallyRow) error {
	for _, r := range rows {
		bid := bucketOf(r.state)
		cols := []colVal{textCol(r.state), intCol(int64(bid)), intCol(r.ticketCount), intCol(r.commentCount)}
		mac := computeRowMAC(key, "workspace_tallies", cols)
		if err := sqlitex.ExecuteTransient(conn,
			`INSERT INTO workspace_tallies(state, bucket_id, ticket_count, comment_count, row_mac) VALUES (?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{r.state, bid, r.ticketCount, r.commentCount, mac}}); err != nil {
			return err
		}
	}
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

// findTallyDrift compares the stored tallies with the tickets and comments they count. The
// caller must have verified workspace_tallies, tickets, and ticket_comments.
func findTallyDrift(conn *sqlite.Conn) ([]core.StateTallyDrift, error) {
	ticketStates := []string{string(crdt.StateOpen), string(crdt.StateDeferred), string(crdt.StateClosed)}
	actual := make(map[string]*core.StateTally, len(ticketStates))
	for _, state := range ticketStates {
		actual[state] = &core.StateTally{}
	}
	if err := sqlitex.ExecuteTransient(conn, `SELECT state, count(*) FROM tickets GROUP BY state;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			if tally, ok := actual[stmt.ColumnText(0)]; ok {
				tally.Tickets = int(stmt.ColumnInt64(1))
			}
			return nil
		},
	}); err != nil {
		return nil, err
	}
	if err := sqlitex.ExecuteTransient(conn, `SELECT t.state, count(*) FROM ticket_comments c JOIN tickets t ON t.ticket_id = c.ticket_id GROUP BY t.state;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			if tally, ok := actual[stmt.ColumnText(0)]; ok {
				tally.Comments = int(stmt.ColumnInt64(1))
			}
			return nil
		},
	}); err != nil {
		return nil, err
	}

	stored := make(map[string]*core.StateTally, len(ticketStates))
	var unknownStates []string
	if err := sqlitex.ExecuteTransient(conn, `SELECT state, ticket_count, comment_count FROM workspace_tallies ORDER BY state;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			state := stmt.ColumnText(0)
			stored[state] = &core.StateTally{
				Tickets:  int(stmt.ColumnInt64(1)),
				Comments: int(stmt.ColumnInt64(2)),
			}
			if _, ok := actual[state]; !ok {
				unknownStates = append(unknownStates, state)
			}
			return nil
		},
	}); err != nil {
		return nil, err
	}

	var drift []core.StateTallyDrift
	for _, state := range ticketStates {
		if stored[state] == nil || *stored[state] != *actual[state] {
			drift = append(drift, core.StateTallyDrift{State: state, Stored: stored[state], Actual: actual[state]})
		}
	}
	for _, state := range unknownStates {
		drift = append(drift, core.StateTallyDrift{State: state, Stored: stored[state]})
	}
	return drift, nil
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

	return loadAllOperations(tx.conn)
}

// loadAllOperations reads the whole operations log. The caller must have verified it.
func loadAllOperations(conn *sqlite.Conn) ([]crdt.Operation, error) {
	var ops []crdt.Operation
	err := sqlitex.ExecuteTransient(conn, `SELECT op_blob FROM operations ORDER BY seq ASC;`, &sqlitex.ExecOptions{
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
	if err != nil {
		if _, ok := errors.AsType[*core.StorageError](err); !ok {
			return nil, classifySQLiteErr(err, "read operations")
		}
		return nil, err
	}
	return ops, nil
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
	if err != nil {
		if _, ok := errors.AsType[*core.StorageError](err); !ok {
			return nil, classifySQLiteErr(err, "read local_claims")
		}
		return nil, err
	}
	return claims, nil
}

func escapeFTSQuery(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		if !hasUnicode61Token(f) {
			continue
		}
		parts = append(parts, `"`+strings.ReplaceAll(f, `"`, `""`)+`"`)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " ")
}

func (tx *sqliteTx) ReplaceAllOperations(ops []crdt.Operation, newReplicaID string, newHLC crdt.HLC) error {
	for _, tbl := range []string{"operations", "tickets", "ticket_labels", "ticket_relationships", "ticket_comments", "workspace_tallies"} {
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
	if err := insertOperationsBulk(tx.conn, tx.key, ops); err != nil {
		return err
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
	repBid := bucketOf("replica_id")
	physBid := bucketOf("hlc_physical_ms")
	logBid := bucketOf("hlc_logical_counter")
	buckets := map[int]bool{
		repBid:  true,
		physBid: true,
		logBid:  true,
	}
	if err := verifyBucketsAndTable(tx.conn, tx.key, "workspace_meta", buckets); err != nil {
		return err
	}

	repMAC := computeRowMAC(tx.key, "workspace_meta", []colVal{textCol("replica_id"), intCol(int64(repBid)), textCol(replicaID), nullCol(), nullCol()})
	if err := sqlitex.ExecuteTransient(tx.conn,
		`UPDATE workspace_meta SET val_text = ?, row_mac = ? WHERE key = 'replica_id';`,
		&sqlitex.ExecOptions{Args: []any{replicaID, repMAC}}); err != nil {
		return err
	}

	physI64 := int64(hlc.PhysicalMS) // #nosec G115 -- bounded by MaxSafeUint
	physMAC := computeRowMAC(tx.key, "workspace_meta", []colVal{textCol("hlc_physical_ms"), intCol(int64(physBid)), nullCol(), intCol(physI64), nullCol()})
	if err := sqlitex.ExecuteTransient(tx.conn,
		`UPDATE workspace_meta SET val_int = ?, row_mac = ? WHERE key = 'hlc_physical_ms';`,
		&sqlitex.ExecOptions{Args: []any{physI64, physMAC}}); err != nil {
		return err
	}

	logI64 := int64(hlc.LogicalCounter) // #nosec G115 -- bounded by MaxSafeUint
	logMAC := computeRowMAC(tx.key, "workspace_meta", []colVal{textCol("hlc_logical_counter"), intCol(int64(logBid)), nullCol(), intCol(logI64), nullCol()})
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
	for _, tbl := range []string{"tickets", "ticket_labels", "ticket_relationships", "ticket_comments", "workspace_tallies"} {
		if err := sqlitex.ExecuteTransient(tx.conn, fmt.Sprintf(`DELETE FROM %s;`, tbl), nil); err != nil {
			return err
		}
	}
	if err := recreateSearchIndexes(tx.conn); err != nil {
		return err
	}
	if err := populateMaterializedTablesV2(tx.conn, tx.key, ops); err != nil {
		return err
	}
	for _, tbl := range []string{"tickets", "ticket_labels", "ticket_relationships", "ticket_comments", "workspace_tallies"} {
		if err := recomputeTableIntegrity(tx.conn, tx.key, tbl, nil); err != nil {
			return err
		}
	}
	return nil
}

func (tx *sqliteTx) PutClaim(claim core.ClaimRecord) error {
	buckets := make(map[int]bool)
	if err := tx.readRowsByKey("local_claims", []string{claim.TicketID}, buckets, nil); err != nil {
		return err
	}
	if err := verifyBucketsAndTable(tx.conn, tx.key, "local_claims", buckets); err != nil {
		return err
	}
	bid := bucketOf(claim.TicketID)
	cols := []colVal{textCol(claim.TicketID), intCol(int64(bid)), blobCol(claim.TokenDigest[:]), textCol(claim.ClaimAuthor), intCol(claim.ClaimedAtMS)}
	mac := computeRowMAC(tx.key, "local_claims", cols)
	if err := sqlitex.ExecuteTransient(tx.conn,
		`INSERT INTO local_claims(ticket_id, bucket_id, token_digest, claim_author, claimed_at_ms, row_mac) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(ticket_id) DO UPDATE SET bucket_id=excluded.bucket_id, token_digest=excluded.token_digest, claim_author=excluded.claim_author, claimed_at_ms=excluded.claimed_at_ms, row_mac=excluded.row_mac;`,
		&sqlitex.ExecOptions{Args: []any{claim.TicketID, bid, claim.TokenDigest[:], claim.ClaimAuthor, claim.ClaimedAtMS, mac}}); err != nil {
		return err
	}
	return recomputeTableIntegrity(tx.conn, tx.key, "local_claims", buckets)
}

func (tx *sqliteTx) DeleteClaim(ticketID string) error {
	buckets := make(map[int]bool)
	if err := tx.readRowsByKey("local_claims", []string{ticketID}, buckets, nil); err != nil {
		return err
	}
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
