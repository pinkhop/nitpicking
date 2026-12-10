package bbolt

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	bolt "go.etcd.io/bbolt"
)

const defaultInspectTimeout = 2 * time.Second

// Adapter implements both core.ForStoringWorkspaces and core.ForSearchingTickets
// backed by a single bbolt database inside .np/.
type Adapter struct{}

// New constructs a new bbolt persistence and search adapter.
func New() *Adapter {
	return &Adapter{}
}

func resolveNPDir(workspacePath string) string {
	cleaned := filepath.Clean(workspacePath)
	if filepath.Base(cleaned) == ".np" {
		return cleaned
	}
	return filepath.Join(cleaned, ".np")
}

func canonicalPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return abs, nil
	}
	return resolved, nil
}

// openBoltDB opens dbPath with bbolt's OS flock bounded by timeout and any ctx deadline.
// Note: go.etcd.io/bbolt.Open does not accept a context.Context, so a deadline-less
// canceled ctx cannot abort an in-flight flock wait before timeout expires.
func openBoltDB(ctx context.Context, dbPath string, readOnly bool, timeout time.Duration) (*bolt.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, &core.StoreError{Kind: core.StoreErrIO, Message: "context canceled", Cause: err}
	}
	effectiveTimeout := max(timeout, time.Millisecond)
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, &core.StoreError{Kind: core.StoreErrIO, Message: "context deadline exceeded", Cause: context.DeadlineExceeded}
		}
		effectiveTimeout = min(effectiveTimeout, max(remaining, time.Millisecond))
	}

	db, err := bolt.Open(dbPath, 0o600, &bolt.Options{
		ReadOnly: readOnly,
		Timeout:  effectiveTimeout,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, &core.StoreError{Kind: core.StoreErrIO, Message: "context canceled", Cause: ctxErr}
		}
		return nil, translateError("open bbolt database", err)
	}
	return db, nil
}

// Init creates a new .np/ workspace in rootDir with permanent prefix (CORE-ENV-001, CORE-ENV-002).
func (a *Adapter) Init(ctx context.Context, rootDir, prefix, replicaID string) error {
	info, err := os.Stat(rootDir)
	if err != nil || !info.IsDir() {
		return &core.StoreError{Kind: core.StoreErrIO, Message: "root_dir does not exist or is not a directory", Cause: err}
	}

	npDir := filepath.Join(rootDir, ".np")
	createdNPDir := false
	if npInfo, statErr := os.Stat(npDir); statErr == nil {
		if !npInfo.IsDir() {
			return &core.StoreError{Kind: core.StoreErrIO, Message: ".np exists and is not a directory"}
		}
		entries, readErr := os.ReadDir(npDir)
		if readErr != nil {
			return &core.StoreError{Kind: core.StoreErrIO, Message: "read .np directory", Cause: readErr}
		}
		if len(entries) > 0 {
			if _, _, inspectErr := inspectWorkspaceDir(ctx, npDir, defaultInspectTimeout); inspectErr == nil {
				return &core.StoreError{Kind: core.StoreErrAlreadyExists, Message: "workspace already initialized"}
			}
			return &core.StoreError{Kind: core.StoreErrCorrupted, Message: ".np directory is non-empty and uninitialized"}
		}
	} else if !os.IsNotExist(statErr) {
		return &core.StoreError{Kind: core.StoreErrIO, Message: "stat .np directory", Cause: statErr}
	} else {
		if mkErr := os.Mkdir(npDir, 0o750); mkErr != nil {
			return &core.StoreError{Kind: core.StoreErrIO, Message: "create .np directory", Cause: mkErr}
		}
		createdNPDir = true
	}

	salt := make([]byte, sha256.Size)
	if _, err := rand.Read(salt); err != nil {
		if createdNPDir {
			// Best-effort cleanup of empty .np directory on failed salt generation.
			_ = os.RemoveAll(npDir)
		}
		return &core.StoreError{Kind: core.StoreErrIO, Message: "generate integrity salt", Cause: err}
	}

	dbPath := filepath.Join(npDir, dbFileName)
	db, err := openBoltDB(ctx, dbPath, false, 5*time.Second)
	if err != nil {
		if createdNPDir {
			// Best-effort cleanup of empty .np directory on failed DB creation.
			_ = os.RemoveAll(npDir)
		}
		return err
	}

	initSuccess := false
	alreadyInitialized := false
	defer func() {
		// Best-effort close on init exit; remove partial DB file on failure
		// unless another concurrent Init already initialized it.
		_ = db.Close()
		if !initSuccess && !alreadyInitialized {
			_ = os.Remove(dbPath)
			if createdNPDir {
				_ = os.RemoveAll(npDir)
			}
		}
	}()

	err = db.Update(func(tx *bolt.Tx) error {
		if existingMeta := tx.Bucket(bucketMeta); existingMeta != nil && existingMeta.Get([]byte(metaKeyWorkspace)) != nil {
			alreadyInitialized = true
			return &core.StoreError{Kind: core.StoreErrAlreadyExists, Message: "workspace already initialized"}
		}
		for _, name := range allBuckets {
			if _, createErr := tx.CreateBucketIfNotExists(name); createErr != nil {
				return createErr
			}
		}
		smBytes, encErr := encodeStoredMeta(storedMeta{
			FormatVersion: formatVersion,
			BundleVersion: supportedBundleVersion,
			Prefix:        prefix,
			ReplicaID:     replicaID,
			HLCPhysicalMS: 0,
			HLCLogical:    0,
			MutationSeq:   0,
			IntegritySalt: salt,
		})
		if encErr != nil {
			return encErr
		}
		metaB := tx.Bucket(bucketMeta)
		if err := metaB.Put([]byte(metaKeyWorkspace), smBytes); err != nil {
			return err
		}
		genBytes, genErr := cborMarshal(int64(0))
		if genErr != nil {
			return genErr
		}
		if err := tx.Bucket(bucketSearchMeta).Put([]byte(searchMetaKeyGeneration), genBytes); err != nil {
			return err
		}
		macBytes, macErr := computeIntegrityMAC(tx, salt)
		if macErr != nil {
			return macErr
		}
		return metaB.Put([]byte(metaKeyIntegrityMAC), macBytes)
	})
	if err != nil {
		return translateError("initialize bbolt workspace", err)
	}

	initSuccess = true
	return nil
}

// DiscoverWorkspace resolves the canonical .np/ path via override or prefix-aware upward walk (CORE-ENV-003).
func (a *Adapter) DiscoverWorkspace(ctx context.Context, startDir, prefix, overridePath string) (string, error) {
	if overridePath != "" {
		npDir := resolveNPDir(overridePath)
		meta, _, err := inspectWorkspaceDir(ctx, npDir, defaultInspectTimeout)
		if err != nil {
			return "", err
		}
		if prefix != "" && meta.Prefix != prefix {
			return "", validation.PrefixMismatchError("prefix", prefix, meta.Prefix)
		}
		return meta.Path, nil
	}

	info, err := os.Stat(startDir)
	if err != nil || !info.IsDir() {
		return "", &core.StoreError{Kind: core.StoreErrIO, Message: "start_dir does not exist or is not a directory", Cause: err}
	}
	dir, err := canonicalPath(startDir)
	if err != nil {
		return "", &core.StoreError{Kind: core.StoreErrIO, Message: "resolve start_dir", Cause: err}
	}

	for {
		npDir := filepath.Join(dir, ".np")
		if _, statErr := os.Stat(npDir); statErr == nil {
			meta, _, inspectErr := inspectWorkspaceDir(ctx, npDir, defaultInspectTimeout)
			if inspectErr != nil {
				return "", inspectErr
			}
			if prefix == "" || meta.Prefix == prefix {
				return meta.Path, nil
			}
		} else if !os.IsNotExist(statErr) {
			return "", &core.StoreError{Kind: core.StoreErrIO, Message: "stat .np directory", Cause: statErr}
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", &core.StoreError{Kind: core.StoreErrNotFound, Message: "no matching .np workspace found"}
}

// Open opens an initialized bbolt workspace handle (CORE-ENV-004).
func (a *Adapter) Open(ctx context.Context, workspacePath string, lockTimeout time.Duration) (core.WorkspaceStore, error) {
	npDir := resolveNPDir(workspacePath)
	meta, _, err := inspectWorkspaceDir(ctx, npDir, lockTimeout)
	if err != nil {
		return nil, err
	}
	return &workspaceHandle{
		npDir:       meta.Path,
		dbPath:      filepath.Join(meta.Path, dbFileName),
		lockTimeout: lockTimeout,
	}, nil
}

// LoadDiagnosticSnapshot loads a read-only snapshot directly from workspacePath (CORE-DIAG-001).
func (a *Adapter) LoadDiagnosticSnapshot(ctx context.Context, workspacePath string) (core.DiagnosticSnapshot, error) {
	npDir := resolveNPDir(workspacePath)
	canonDir, err := statAndCanonicalizeNPDir(npDir)
	if err != nil {
		return core.DiagnosticSnapshot{}, err
	}

	dbPath := filepath.Join(canonDir, dbFileName)
	db, err := openBoltDB(ctx, dbPath, true, defaultInspectTimeout)
	if err != nil {
		return core.DiagnosticSnapshot{}, err
	}
	defer func() {
		// Best-effort close of read-only diagnostic DB.
		_ = db.Close()
	}()

	var snap core.DiagnosticSnapshot
	err = db.View(func(tx *bolt.Tx) error {
		btx := &boltTx{tx: tx, npDir: canonDir}
		curMeta, sm, err := readAndVerifyMeta(tx, canonDir)
		if err != nil {
			return err
		}
		if err := verifyIntegrityMAC(tx, sm.IntegritySalt); err != nil {
			return err
		}
		tickets, err := btx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := btx.ListClaims()
		if err != nil {
			return err
		}
		snap = core.DiagnosticSnapshot{
			Meta:    curMeta,
			Tickets: tickets,
			Claims:  claims,
		}
		return nil
	})
	if err != nil {
		return core.DiagnosticSnapshot{}, translateError("load diagnostic snapshot", err)
	}
	return snap, nil
}

func statAndCanonicalizeNPDir(npDir string) (string, error) {
	info, err := os.Stat(npDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", &core.StoreError{Kind: core.StoreErrNotFound, Message: "workspace not found"}
		}
		return "", &core.StoreError{Kind: core.StoreErrIO, Message: "stat workspace", Cause: err}
	}
	if !info.IsDir() {
		return "", &core.StoreError{Kind: core.StoreErrCorrupted, Message: ".np is not a directory"}
	}

	dbPath := filepath.Join(npDir, dbFileName)
	dbInfo, err := os.Stat(dbPath)
	if err != nil || !dbInfo.Mode().IsRegular() {
		return "", &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace database missing or invalid"}
	}

	canonDir, err := canonicalPath(npDir)
	if err != nil {
		return "", &core.StoreError{Kind: core.StoreErrIO, Message: "canonicalize workspace path", Cause: err}
	}
	return canonDir, nil
}

func inspectWorkspaceDir(ctx context.Context, npDir string, timeout time.Duration) (core.WorkspaceMeta, storedMeta, error) {
	canonDir, err := statAndCanonicalizeNPDir(npDir)
	if err != nil {
		return core.WorkspaceMeta{}, storedMeta{}, err
	}

	db, err := openBoltDB(ctx, filepath.Join(canonDir, dbFileName), true, timeout)
	if err != nil {
		return core.WorkspaceMeta{}, storedMeta{}, err
	}
	defer func() {
		// Best-effort close of read-only inspection DB.
		_ = db.Close()
	}()

	var meta core.WorkspaceMeta
	var sm storedMeta
	err = db.View(func(tx *bolt.Tx) error {
		var readErr error
		meta, sm, readErr = readAndVerifyMeta(tx, canonDir)
		if readErr != nil {
			return readErr
		}
		return verifyIntegrityMAC(tx, sm.IntegritySalt)
	})
	if err != nil {
		return core.WorkspaceMeta{}, storedMeta{}, translateError("verify bbolt workspace", err)
	}
	return meta, sm, nil
}

func readAndVerifyMeta(tx *bolt.Tx, canonDir string) (core.WorkspaceMeta, storedMeta, error) {
	metaB := tx.Bucket(bucketMeta)
	if metaB == nil {
		return core.WorkspaceMeta{}, storedMeta{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "meta bucket missing"}
	}
	raw := metaB.Get([]byte(metaKeyWorkspace))
	if raw == nil {
		return core.WorkspaceMeta{}, storedMeta{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace_meta missing"}
	}
	sm, err := decodeStoredMeta(raw)
	if err != nil {
		return core.WorkspaceMeta{}, storedMeta{}, err
	}
	if sm.FormatVersion != formatVersion || sm.BundleVersion > supportedBundleVersion {
		return core.WorkspaceMeta{}, storedMeta{}, &core.StoreError{Kind: core.StoreErrIncompatibleVersion, Message: "unsupported workspace format or bundle version"}
	}
	if sm.Prefix == "" || sm.ReplicaID == "" || len(sm.IntegritySalt) != sha256.Size {
		return core.WorkspaceMeta{}, storedMeta{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace_meta incomplete"}
	}
	meta := core.WorkspaceMeta{
		Path:      canonDir,
		Prefix:    sm.Prefix,
		ReplicaID: sm.ReplicaID,
		HLC: nitpicking.HLC{
			PhysicalMS:     sm.HLCPhysicalMS,
			LogicalCounter: sm.HLCLogical,
		},
		MutationSeq: sm.MutationSeq,
	}
	return meta, sm, nil
}
