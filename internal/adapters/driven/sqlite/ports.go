package sqlite

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite/legacy"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// Compile-time assertions that *Store satisfies all four split workspace ports.
var (
	_ core.ForManagingWorkspaces   = (*Store)(nil)
	_ core.ForInspectingWorkspaces = (*Store)(nil)
	_ core.ForReadingWorkspaces    = (*Store)(nil)
	_ core.ForWritingWorkspaces    = (*Store)(nil)
)

type openedWorkspace struct {
	conn          *sqlite.Conn
	npPath        string
	schemaVersion int64
	key           []byte
	info          core.WorkspaceInfo
}

func (ow *openedWorkspace) rollbackAndClose() {
	if ow == nil || ow.conn == nil {
		return
	}
	rollbackTransaction(ow.conn)
	// Best-effort close when discarding an uncommitted connection.
	_ = ow.conn.Close()
	ow.conn = nil
}

// checkDatabaseFile returns nil if a database file exists at dbPath. A workspace without one
// is corrupt; a file that cannot be examined, such as one in an unreadable directory, is an
// I/O failure.
func checkDatabaseFile(npPath, dbPath string) *core.StorageError {
	st, err := os.Stat(dbPath)
	switch {
	case errors.Is(err, os.ErrNotExist), err == nil && st.IsDir():
		return &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: fmt.Sprintf("uninitialized or corrupt workspace at %s", npPath)}
	case err != nil:
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("stat %s", dbPath), Cause: err}
	default:
		return nil
	}
}

// openCandidate opens a single SQLite connection and transaction on npPath.
// Returns (nil, nil) when npPath does not exist on disk.
func (s *Store) openCandidate(ctx context.Context, npPath string, readOnly, allowLegacy bool) (*openedWorkspace, error) {
	dbPath := filepath.Join(npPath, dbFilename)
	st, statErr := os.Stat(npPath)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return nil, nil
		}
		return nil, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("stat %s", npPath), Cause: statErr}
	}
	if !st.IsDir() {
		return nil, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: fmt.Sprintf("%s is not a directory", npPath)}
	}
	if fileErr := checkDatabaseFile(npPath, dbPath); fileErr != nil {
		return nil, fileErr
	}

	conn, err := s.openConn(dbPath, readOnly)
	if err != nil {
		return nil, err
	}
	ow := &openedWorkspace{conn: conn, npPath: npPath}
	ver, err := s.beginTransaction(ctx, conn, readOnly)
	if err != nil {
		ow.rollbackAndClose()
		return nil, err
	}
	ow.schemaVersion = ver

	switch {
	case ver <= 0:
		ow.rollbackAndClose()
		return nil, &core.StorageError{
			Kind:    core.StorageWorkspaceCorrupt,
			Message: fmt.Sprintf("invalid workspace schema version %d", ver),
		}
	case ver > schemaVersion:
		ow.rollbackAndClose()
		return nil, &core.StorageError{
			Kind:    core.StorageWorkspaceIncompatible,
			Message: fmt.Sprintf("workspace schema version %d exceeds supported version %d", ver, schemaVersion),
		}
	case ver < schemaVersion:
		if !allowLegacy {
			ow.rollbackAndClose()
			return nil, &core.StorageError{
				Kind:    core.StorageWorkspaceUpgradeRequired,
				Message: fmt.Sprintf("workspace schema version %d requires upgrade to version %d", ver, schemaVersion),
			}
		}
		oldInfo, vErr := legacy.VerifyMeta(conn, ver, appSecret, npPath)
		if vErr != nil {
			ow.rollbackAndClose()
			return nil, vErr
		}
		ow.info = oldInfo
		return ow, nil
	default:
		key, info, mErr := bootstrapAndLoadMeta(conn, npPath)
		if mErr != nil {
			ow.rollbackAndClose()
			return nil, mErr
		}
		ow.key = key
		ow.info = info
		return ow, nil
	}
}

// openMatching opens npPath like openCandidate, and reports whether matches accepts the prefix of
// the workspace it returns. A nil matches accepts every workspace. The caller must close the
// workspace even if it does not match.
//
// A write first reads the prefix in a read-only transaction, so it never waits for the write lock
// of an unrelated workspace. It then opens npPath again instead of upgrading that connection,
// because the connection would still refer to the old file if the workspace had been replaced in
// the meantime. The prefix is compared again under the lock for the same reason.
func (s *Store) openMatching(ctx context.Context, npPath string, readOnly, allowLegacy bool, matches func(prefix string) bool) (ow *openedWorkspace, matched bool, err error) {
	if matches == nil {
		matches = func(string) bool { return true }
	} else if !readOnly {
		probe, err := s.openCandidate(ctx, npPath, true, allowLegacy)
		if err != nil || probe == nil || !matches(probe.info.Prefix) {
			return probe, false, err
		}
		probe.rollbackAndClose()
	}
	ow, err = s.openCandidate(ctx, npPath, readOnly, allowLegacy)
	if err != nil || ow == nil {
		return nil, false, err
	}
	return ow, matches(ow.info.Prefix), nil
}

func (s *Store) openByDiscovery(ctx context.Context, opts core.DiscoveryOptions, readOnly, allowLegacy bool) (*openedWorkspace, error) {
	if opts.ExplicitWorkspace != "" {
		npPath := resolveExplicitNPPath(opts.ExplicitWorkspace, opts.CWD)
		if abs, err := filepath.Abs(npPath); err == nil {
			npPath = abs
		}
		var matches func(string) bool
		if opts.ExplicitPrefix != "" || len(opts.IDPrefixes) > 0 {
			matches = func(prefix string) bool { return core.CheckWorkspacePrefix(opts, prefix) == nil }
		}
		ow, matched, err := s.openMatching(ctx, npPath, readOnly, allowLegacy, matches)
		if err != nil {
			return nil, err
		}
		if ow == nil {
			return nil, core.NewWorkspaceNotFoundError(npPath)
		}
		if !matched {
			actual := ow.info.Prefix
			ow.rollbackAndClose()
			return nil, core.CheckWorkspacePrefix(opts, actual)
		}
		return ow, nil
	}

	inferred, err := core.InferPrefixFromIDs(opts.ExplicitPrefix, opts.IDPrefixes)
	if err != nil {
		return nil, err
	}
	var matches func(string) bool
	if targetPrefix := cmp.Or(opts.ExplicitPrefix, inferred); targetPrefix != "" {
		matches = func(prefix string) bool { return prefix == targetPrefix }
	}

	dir := filepath.Clean(opts.CWD)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	for {
		npPath := filepath.Join(dir, ".np")
		ow, matched, err := s.openMatching(ctx, npPath, readOnly, allowLegacy, matches)
		if err != nil {
			return nil, err
		}
		if ow != nil {
			if matched {
				return ow, nil
			}
			ow.rollbackAndClose()
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return nil, core.NewNoMatchingWorkspaceError()
}

// OpenRead implements core.ForReadingWorkspaces with a single SQLite open and deferred read transaction.
func (s *Store) OpenRead(ctx context.Context, opts core.DiscoveryOptions, fn func(core.ReadSession) error) (err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	ow, err := s.openByDiscovery(ctx, opts, true, false)
	if err != nil {
		return err
	}
	defer ow.rollbackAndClose()

	sess := &sqliteSession{tx: sqliteTx{conn: ow.conn, key: ow.key, info: ow.info}}
	if err := fn(sess); err != nil {
		return classifyIfDriverErr(err)
	}
	return nil
}

// OpenWrite implements core.ForWritingWorkspaces with one BEGIN IMMEDIATE transaction on the matching workspace.
func (s *Store) OpenWrite(ctx context.Context, opts core.DiscoveryOptions, fn func(core.WriteSession) error) (err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	ow, err := s.openByDiscovery(ctx, opts, false, false)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			ow.rollbackAndClose()
		} else {
			// Best-effort close after successful commit.
			_ = ow.conn.Close()
		}
	}()

	sess := &sqliteSession{tx: sqliteTx{conn: ow.conn, key: ow.key, info: ow.info}}
	if err := fn(sess); err != nil {
		return classifyIfDriverErr(err)
	}
	if err := commitTransaction(ctx, ow.conn, "commit write transaction"); err != nil {
		return err
	}
	committed = true
	return nil
}

// Reset implements core.ForManagingWorkspaces with folded discovery.
func (s *Store) Reset(ctx context.Context, opts core.DiscoveryOptions, newReplicaID string, newSalt []byte) (_ core.WorkspaceInfo, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := validateSaltLength(newSalt); err != nil {
		return core.WorkspaceInfo{}, err
	}
	ow, err := s.openByDiscovery(ctx, opts, false, true)
	if err != nil {
		return core.WorkspaceInfo{}, err
	}
	committed := false
	defer func() {
		if !committed {
			ow.rollbackAndClose()
		} else {
			// Best-effort close after successful reset commit.
			_ = ow.conn.Close()
		}
	}()

	oldPrefix := ow.info.Prefix
	if ow.schemaVersion < schemaVersion {
		// The retired schema's search tables have the same names. Dropping them here also
		// works when they are damaged.
		if err := dropSearchIndexes(ow.conn); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "drop search index")
		}
		if err := legacy.DropSchema(ow.conn, ow.schemaVersion); err != nil {
			return core.WorkspaceInfo{}, err
		}
		if err := initializeAndPopulateSchemaV2(ow.conn, oldPrefix, newReplicaID, crdt.HLC{}, newSalt, nil); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "reinitialize reset schema")
		}
	} else {
		for _, tbl := range protectedTables {
			if err := sqlitex.ExecuteTransient(ow.conn, fmt.Sprintf(`DELETE FROM %s;`, tbl), nil); err != nil {
				return core.WorkspaceInfo{}, classifySQLiteErr(err, "clear table "+tbl)
			}
		}
		if err := recreateSearchIndexes(ow.conn); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "recreate search index")
		}
		if err := sqlitex.ExecuteTransient(ow.conn, `DELETE FROM integrity_buckets;`, nil); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "clear integrity_buckets")
		}
		if err := sqlitex.ExecuteTransient(ow.conn, `DELETE FROM integrity_tables;`, nil); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "clear integrity_tables")
		}
		if err := populateSchemaV2InPlace(ow.conn, oldPrefix, newReplicaID, crdt.HLC{}, newSalt, nil); err != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(err, "repopulate reset workspace")
		}
	}

	if err := commitTransaction(ctx, ow.conn, "commit reset transaction"); err != nil {
		return core.WorkspaceInfo{}, err
	}
	committed = true
	return core.WorkspaceInfo{
		Path:      ow.npPath,
		Prefix:    oldPrefix,
		ReplicaID: newReplicaID,
	}, nil
}

// PlanWorkspaceUpgrade implements core.ForManagingWorkspaces with folded discovery.
func (s *Store) PlanWorkspaceUpgrade(ctx context.Context, opts core.DiscoveryOptions) (_ core.WorkspaceUpgradePlan, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	ow, err := s.openByDiscovery(ctx, opts, true, true)
	if err != nil {
		return core.WorkspaceUpgradePlan{}, err
	}
	defer ow.rollbackAndClose()

	if ow.schemaVersion == schemaVersion {
		return core.WorkspaceUpgradePlan{
			WorkspacePath:  ow.npPath,
			Prefix:         ow.info.Prefix,
			FromVersion:    schemaVersion,
			ToVersion:      schemaVersion,
			AlreadyCurrent: true,
		}, nil
	}

	exp, err := legacy.InspectAndExport(ow.conn, ow.schemaVersion, appSecret, ow.npPath)
	if err != nil {
		return core.WorkspaceUpgradePlan{}, err
	}
	return core.WorkspaceUpgradePlan{
		WorkspacePath:  ow.npPath,
		Prefix:         exp.Info.Prefix,
		FromVersion:    exp.FromVersion,
		ToVersion:      schemaVersion,
		OperationCount: len(exp.Operations),
		ActiveClaims:   exp.ActiveClaims,
		AlreadyCurrent: false,
	}, nil
}

// Upgrade implements core.ForManagingWorkspaces with folded discovery.
func (s *Store) Upgrade(ctx context.Context, opts core.DiscoveryOptions, newReplicaID string, newSalt []byte, minHLCPhysicalMS uint64) (_ core.WorkspaceUpgradeResult, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := validateSaltLength(newSalt); err != nil {
		return core.WorkspaceUpgradeResult{}, err
	}
	ow, err := s.openByDiscovery(ctx, opts, false, true)
	if err != nil {
		return core.WorkspaceUpgradeResult{}, err
	}
	committed := false
	defer func() {
		if !committed {
			ow.rollbackAndClose()
		} else {
			// Best-effort close after successful upgrade commit.
			_ = ow.conn.Close()
		}
	}()

	if ow.schemaVersion == schemaVersion {
		return core.WorkspaceUpgradeResult{
			Info:           ow.info,
			FromVersion:    schemaVersion,
			ToVersion:      schemaVersion,
			AlreadyCurrent: true,
		}, nil
	}

	exp, err := legacy.InspectAndExport(ow.conn, ow.schemaVersion, appSecret, ow.npPath)
	if err != nil {
		return core.WorkspaceUpgradeResult{}, err
	}

	hlc := exp.Info.HLC
	for _, op := range exp.Operations {
		if crdt.CompareHLC(op.HLC, hlc) > 0 {
			hlc = op.HLC
		}
	}
	if minHLCPhysicalMS > hlc.PhysicalMS {
		hlc = crdt.HLC{PhysicalMS: minHLCPhysicalMS, LogicalCounter: 0}
	}

	// The retired schema's search tables have the same names. Dropping them here also works
	// when they are damaged.
	if err := dropSearchIndexes(ow.conn); err != nil {
		return core.WorkspaceUpgradeResult{}, classifySQLiteErr(err, "drop search index")
	}
	if err := legacy.DropSchema(ow.conn, ow.schemaVersion); err != nil {
		return core.WorkspaceUpgradeResult{}, err
	}
	if err := initializeAndPopulateSchemaV2(ow.conn, exp.Info.Prefix, newReplicaID, hlc, newSalt, exp.Operations); err != nil {
		return core.WorkspaceUpgradeResult{}, classifySQLiteErr(err, "populate upgraded schema")
	}

	if err := commitTransaction(ctx, ow.conn, "commit upgrade transaction"); err != nil {
		return core.WorkspaceUpgradeResult{}, err
	}
	committed = true

	return core.WorkspaceUpgradeResult{
		Info: core.WorkspaceInfo{
			Path:      ow.npPath,
			Prefix:    exp.Info.Prefix,
			ReplicaID: newReplicaID,
			HLC:       hlc,
		},
		FromVersion:    exp.FromVersion,
		ToVersion:      schemaVersion,
		OperationCount: len(exp.Operations),
		BrokenClaims:   exp.ActiveClaims,
		AlreadyCurrent: false,
	}, nil
}

// RepairSearchIndex implements core.ForManagingWorkspaces.
// When dryRun is true it opens strictly read-only and verifies workspace_meta, tickets,
// and ticket_comments MACs without acquiring a write lock or mutating FTS5 tables.
func (s *Store) RepairSearchIndex(ctx context.Context, opts core.DiscoveryOptions, dryRun bool) (_ core.WorkspaceInfo, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	ow, err := s.openByDiscovery(ctx, opts, dryRun, false)
	if err != nil {
		return core.WorkspaceInfo{}, err
	}
	committed := false
	defer func() {
		if !committed {
			ow.rollbackAndClose()
		} else {
			// Best-effort close after successful search index commit.
			_ = ow.conn.Close()
		}
	}()

	for _, tbl := range []string{"tickets", "ticket_comments"} {
		fr, fb, vErr := verifyTableIntegrity(ow.conn, ow.key, tbl)
		if vErr != nil {
			return core.WorkspaceInfo{}, classifySQLiteErr(vErr, "verify "+tbl)
		}
		if fr > 0 || fb > 0 {
			return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: fmt.Sprintf("table %s failed integrity verification", tbl)}
		}
	}

	if dryRun {
		return ow.info, nil
	}

	if err := rebuildSearchIndexes(ow.conn); err != nil {
		return core.WorkspaceInfo{}, classifySQLiteErr(err, "rebuild search index")
	}

	if err := commitTransaction(ctx, ow.conn, "commit rebuild search index"); err != nil {
		return core.WorkspaceInfo{}, err
	}
	committed = true
	return ow.info, nil
}

// RepairClaims implements core.ForManagingWorkspaces.
// When dryRun is true it opens strictly read-only, and makes the same checks as the repair.
func (s *Store) RepairClaims(ctx context.Context, opts core.DiscoveryOptions, dryRun bool) (_ core.ClaimDamage, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	ow, err := s.openByDiscovery(ctx, opts, dryRun, false)
	if err != nil {
		return core.ClaimDamage{}, err
	}
	committed := false
	defer func() {
		if !committed {
			ow.rollbackAndClose()
		} else {
			// Best-effort close after successful claim repair commit.
			_ = ow.conn.Close()
		}
	}()

	if err := requireWritableClaims(ow.conn); err != nil {
		return core.ClaimDamage{}, err
	}
	// The result names tickets, so the table that they come from must verify.
	failingRows, failingBuckets, err := verifyTableIntegrity(ow.conn, ow.key, "tickets")
	if err != nil {
		return core.ClaimDamage{}, classifySQLiteErr(err, "verify tickets")
	}
	if failingRows > 0 || failingBuckets > 0 {
		return core.ClaimDamage{}, &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "table tickets failed integrity verification"}
	}
	verification, err := verifyClaims(ow.conn, ow.key, ow.info.Prefix)
	if err != nil {
		return core.ClaimDamage{}, classifySQLiteErr(err, "verify local_claims")
	}
	if dryRun || !verification.damage.IsPresent() {
		return verification.damage, nil
	}

	if err := removeUntrustedClaims(ow.conn, ow.key, verification); err != nil {
		return core.ClaimDamage{}, classifySQLiteErr(err, "repair local_claims")
	}
	if err := commitTransaction(ctx, ow.conn, "commit claim repair"); err != nil {
		return core.ClaimDamage{}, err
	}
	committed = true
	return verification.damage, nil
}

// InspectWorkspace implements core.ForInspectingWorkspaces, performing doctor-mode
// discovery, full integrity inspection, and callback execution inside a single read snapshot.
func (s *Store) InspectWorkspace(ctx context.Context, opts core.DiscoveryOptions, fn func(core.IntegrityReport, core.ReadSession) error) (err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	report := fn
	fn = func(integrity core.IntegrityReport, session core.ReadSession) error {
		// Cancellation makes checks and reads fail, which must not be reported as damage.
		if err := core.CanceledError(ctx); err != nil {
			return err
		}
		if err := report(integrity, session); err != nil {
			return err
		}
		return core.CanceledError(ctx)
	}
	inspectNPPath := func(npPath string, isExplicit bool) (bool, error) {
		dbPath := filepath.Join(npPath, dbFilename)
		st, statErr := os.Stat(npPath)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				if isExplicit {
					return true, fn(core.IntegrityReport{
						WorkspacePath:    npPath,
						OpenError:        &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("no .np workspace at %s", npPath)},
						WorkspaceMissing: true,
					}, nil)
				}
				return false, nil
			}
			return true, fn(core.IntegrityReport{
				WorkspacePath: npPath,
				OpenError:     &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("stat %s", npPath), Cause: statErr},
			}, nil)
		}
		if !st.IsDir() {
			return true, fn(core.IntegrityReport{
				WorkspacePath: npPath,
				OpenError:     &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: fmt.Sprintf("%s is not a directory", npPath)},
			}, nil)
		}
		if fileErr := checkDatabaseFile(npPath, dbPath); fileErr != nil {
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: fileErr}, nil)
		}

		conn, err := s.openConn(dbPath, true)
		if err != nil {
			se := classifySQLiteErr(err, "open database")
			if se.Kind == core.StorageLockTimeout {
				return true, se
			}
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
		}
		defer func() {
			// Best-effort close on read-only doctor inspection connection.
			_ = conn.Close()
		}()

		defer rollbackTransaction(conn)
		ver, verErr := s.beginTransaction(ctx, conn, true)
		if verErr != nil {
			se := classifySQLiteErr(verErr, "read schema version")
			if se.Kind == core.StorageLockTimeout {
				return true, se
			}
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
		}
		switch {
		case ver <= 0:
			return true, fn(core.IntegrityReport{
				WorkspacePath: npPath,
				OpenError:     &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: fmt.Sprintf("invalid workspace schema version %d", ver)},
			}, nil)
		case ver > schemaVersion:
			return true, fn(core.IntegrityReport{
				WorkspacePath: npPath,
				OpenError:     &core.StorageError{Kind: core.StorageWorkspaceIncompatible, Message: fmt.Sprintf("workspace schema version %d exceeds supported version %d", ver, schemaVersion)},
			}, nil)
		case ver < schemaVersion:
			if opts.ExplicitPrefix != "" {
				oldInfo, mErr := legacy.VerifyMeta(conn, ver, appSecret, npPath)
				if mErr != nil {
					se := classifySQLiteErr(mErr, "verify legacy workspace_meta")
					if se.Kind == core.StorageLockTimeout {
						return true, se
					}
					if se.Kind == core.StorageWorkspaceTampered {
						return true, fn(core.IntegrityReport{WorkspacePath: npPath, MetadataFailed: true}, nil)
					}
					return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
				}
				if oldInfo.Prefix != opts.ExplicitPrefix {
					if isExplicit {
						return true, core.CheckWorkspacePrefix(opts, oldInfo.Prefix)
					}
					return false, nil
				}
			}
			return true, fn(core.IntegrityReport{
				WorkspacePath: npPath,
				OpenError: &core.StorageError{
					Kind:    core.StorageWorkspaceUpgradeRequired,
					Message: fmt.Sprintf("workspace schema version %d requires upgrade to version %d", ver, schemaVersion),
				},
			}, nil)
		}

		// Current schema version: verify salt and workspace_meta first.
		var salt []byte
		if err := sqlitex.ExecuteTransient(conn, `SELECT val_blob FROM workspace_meta WHERE key = 'salt';`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *sqlite.Stmt) error {
				salt = make([]byte, stmt.ColumnLen(0))
				stmt.ColumnBytes(0, salt)
				return nil
			},
		}); err != nil {
			se := classifySQLiteErr(err, "read workspace salt")
			if se.Kind == core.StorageLockTimeout {
				return true, se
			}
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
		}
		if len(salt) != saltByteLength {
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, MetadataFailed: true}, nil)
		}
		key, err := deriveIntegrityKey(salt)
		if err != nil {
			return true, fn(core.IntegrityReport{
				WorkspacePath: npPath,
				OpenError:     &core.StorageError{Kind: core.StorageIOError, Message: "derive key", Cause: err},
			}, nil)
		}

		metaFailRows, metaFailBuckets, err := verifyTableIntegrity(conn, key, "workspace_meta")
		if err != nil {
			se := classifySQLiteErr(err, "verify workspace_meta")
			if se.Kind == core.StorageLockTimeout {
				return true, se
			}
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
		}
		if metaFailRows > 0 || metaFailBuckets > 0 {
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, MetadataFailed: true}, nil)
		}

		info := core.WorkspaceInfo{Path: npPath}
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
			se := classifySQLiteErr(err, "read workspace metadata")
			if se.Kind == core.StorageLockTimeout {
				return true, se
			}
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
		}
		if info.Prefix == "" || info.ReplicaID == "" {
			return true, fn(core.IntegrityReport{
				WorkspacePath: npPath,
				OpenError:     &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "incomplete workspace metadata"},
			}, nil)
		}
		if opts.ExplicitPrefix != "" && info.Prefix != opts.ExplicitPrefix {
			if isExplicit {
				return true, core.CheckWorkspacePrefix(opts, info.Prefix)
			}
			return false, nil
		}

		report := core.IntegrityReport{WorkspacePath: npPath}
		failedTables := make(map[string]bool)
		for _, tbl := range protectedTables[1:] {
			if tbl == "local_claims" {
				continue // Inspected last; see inspectClaims.
			}
			fr, fb, vErr := verifyTableIntegrity(conn, key, tbl)
			if vErr != nil {
				se := classifySQLiteErr(vErr, "verify "+tbl)
				if se.Kind == core.StorageLockTimeout {
					return true, se
				}
				return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
			}
			if fr > 0 || fb > 0 {
				failedTables[tbl] = true
				report.TableFailures = append(report.TableFailures, core.IntegrityTableFailure{
					TableName:      tbl,
					FailingRows:    fr,
					FailingBuckets: fb,
				})
			}
		}

		if !failedTables["operations"] {
			drift, dErr := findMaterializedDrift(conn, key, failedTables)
			if dErr != nil {
				se, isStorageErr := errors.AsType[*core.StorageError](dErr)
				if !isStorageErr {
					se = classifySQLiteErr(dErr, "compare materialized tables with operations")
				}
				if se.Kind == core.StorageLockTimeout {
					return true, se
				}
				return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
			}
			report.MaterializedDrift = drift
		}

		if !failedTables["tickets"] && !failedTables["ticket_comments"] && !failedTables["workspace_tallies"] {
			drift, dErr := findTallyDrift(conn)
			if dErr != nil {
				se := classifySQLiteErr(dErr, "compare workspace_tallies with tickets and comments")
				if se.Kind == core.StorageLockTimeout {
					return true, se
				}
				return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
			}
			report.TallyDrift = drift
		}

		if len(report.TableFailures) == 0 {
			damaged, fErr := findSearchIndexDamage(conn)
			if fErr != nil {
				se := classifySQLiteErr(fErr, "check search index")
				if se.Kind == core.StorageLockTimeout {
					return true, se
				}
				return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
			}
			report.SearchIndexDrifted = damaged
		}

		claimDamage, areClaimsReadable, cErr := inspectClaims(conn, key, info.Prefix)
		if cErr != nil {
			se := classifySQLiteErr(cErr, "verify local_claims")
			if se.Kind == core.StorageLockTimeout {
				return true, se
			}
			return true, fn(core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil)
		}
		report.ClaimDamage = claimDamage
		report.ClaimsUnreadable = !areClaimsReadable

		sess := &sqliteSession{tx: sqliteTx{conn: conn, key: key, info: info}}
		if err := fn(report, sess); err != nil {
			return true, classifyIfDriverErr(err)
		}
		return true, nil
	}

	if opts.ExplicitWorkspace != "" {
		npPath := resolveExplicitNPPath(opts.ExplicitWorkspace, opts.CWD)
		if abs, err := filepath.Abs(npPath); err == nil {
			npPath = abs
		}
		_, err := inspectNPPath(npPath, true)
		return err
	}

	dir := filepath.Clean(opts.CWD)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	absCWD := dir
	for {
		npPath := filepath.Join(dir, ".np")
		handled, err := inspectNPPath(npPath, false)
		if handled {
			return err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return fn(core.IntegrityReport{
		WorkspacePath:    absCWD,
		OpenError:        &core.StorageError{Kind: core.StorageIOError, Message: "no matching .np workspace found"},
		WorkspaceMissing: true,
	}, nil)
}
