package core

import (
	"context"
	"errors"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/causaltree"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/diagnostics"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// App provides workspace-free operations and opens workspace handles.
type App struct {
	store  ForStoringWorkspaces
	search ForSearchingTickets
	clock  ForReadingTime
	ids    ForGeneratingIDs
}

// NewApp constructs a core App wired with its driven ports.
func NewApp(
	store ForStoringWorkspaces,
	search ForSearchingTickets,
	clock ForReadingTime,
	ids ForGeneratingIDs,
) *App {
	return &App{
		store:  store,
		search: search,
		clock:  clock,
		ids:    ids,
	}
}

// Init initializes a new .np/ project workspace in rootDir with permanent prefix (CORE-ENV-001, CORE-ENV-002).
func (a *App) Init(ctx context.Context, rootDir, prefix string) error {
	if err := validation.ValidatePrefix(prefix, "prefix"); err != nil {
		return err
	}
	replicaID, err := a.ids.NewReplicaID()
	if err != nil {
		return &nitpicking.Error{
			Category: nitpicking.ErrCategoryStorage,
			Message:  "failed to generate workspace replica_id",
			Cause:    err,
		}
	}
	if err := a.store.Init(ctx, rootDir, prefix, replicaID); err != nil {
		return translateStoreError(err)
	}
	return nil
}

// DiscoverWorkspace resolves the canonical .np/ directory path (CORE-ENV-003).
func (a *App) DiscoverWorkspace(ctx context.Context, startDir string, opts nitpicking.DiscoverOptions) (string, error) {
	if opts.Prefix != "" {
		if err := validation.ValidatePrefix(opts.Prefix, "prefix"); err != nil {
			return "", err
		}
	}
	path, err := a.store.DiscoverWorkspace(ctx, startDir, opts.Prefix, opts.OverridePath)
	if err != nil {
		return "", translateStoreError(err)
	}
	return path, nil
}

// Open opens an initialized workspace handle (CORE-ENV-004, CORE-DET-001, CORE-CONC-004).
func (a *App) Open(ctx context.Context, workspacePath string, opts nitpicking.OpenOptions) (*Workspace, error) {
	lockTimeout := nitpicking.DefaultLockTimeout
	if opts.LockTimeout != nil {
		if *opts.LockTimeout <= 0 {
			return nil, validation.NewError("lock_timeout", "lock_timeout must be positive")
		}
		lockTimeout = *opts.LockTimeout
	}

	var fixedTime *time.Time
	if opts.FixedTime != nil {
		floored, err := validation.ValidateAndFloorTimestamp(*opts.FixedTime, "clock")
		if err != nil {
			return nil, err
		}
		fixedTime = &floored
	}

	wsStore, err := a.store.Open(ctx, workspacePath, lockTimeout)
	if err != nil {
		return nil, translateStoreError(err)
	}

	return &Workspace{
		store:        wsStore,
		search:       a.search,
		ids:          a.ids,
		defaultClock: a.clock,
		fixedTime:    fixedTime,
		clockFunc:    opts.Clock,
	}, nil
}

// Diagnose runs read-only workspace health checks directly on workspacePath (CORE-DIAG-001, CORE-DIAG-002).
func (a *App) Diagnose(ctx context.Context, workspacePath string, opts nitpicking.DiagnoseOptions) (nitpicking.DiagnosticReport, error) {
	staleDays := nitpicking.DefaultStaleDeferredDays
	if opts.StaleDeferredDays != nil {
		if *opts.StaleDeferredDays <= 0 {
			return nitpicking.DiagnosticReport{}, validation.NewError("stale_deferred_days", "stale_deferred_days must be positive")
		}
		staleDays = *opts.StaleDeferredDays
	}

	var refTime time.Time
	if opts.ReferenceTime != nil {
		floored, err := validation.ValidateAndFloorTimestamp(*opts.ReferenceTime, "reference_time")
		if err != nil {
			return nitpicking.DiagnosticReport{}, err
		}
		refTime = floored
	} else {
		floored, err := validation.ValidateAndFloorTimestamp(a.clock.Now(), "clock")
		if err != nil {
			return nitpicking.DiagnosticReport{}, err
		}
		refTime = floored
	}

	snap, err := a.store.LoadDiagnosticSnapshot(ctx, workspacePath)
	if err != nil {
		return diagnostics.WorkspaceIntegrityReport(err.Error()), nil
	}

	nodes := make(map[string]hierarchy.TicketNode, len(snap.Tickets))
	maxWall := make(map[string]time.Time, len(snap.Tickets))
	claimMap := make(map[string]bool, len(snap.Claims))
	for _, c := range snap.Claims {
		claimMap[c.TicketID] = true
	}
	for _, mt := range snap.Tickets {
		nodes[mt.ID] = toHierarchyNode(mt, claimMap[mt.ID])
		maxWall[mt.ID] = mt.MaxOwnWallTime
	}

	return diagnostics.Evaluate(nodes, maxWall, staleDays, refTime), nil
}

// CombineBundles performs a workspace-free pure merge of one or more same-prefix bundles (CORE-CRDT-012).
func (a *App) CombineBundles(bundles []nitpicking.Bundle) (nitpicking.CombineBundlesResult, error) {
	return causaltree.CombineBundles(bundles)
}

// GenerateSessionAuthor generates a valid Author string, deterministic when seed != nil (CORE-DET-002).
func (a *App) GenerateSessionAuthor(optionalSeed *string) (string, error) {
	if optionalSeed != nil {
		if err := validation.ValidateAssignables(*optionalSeed, "seed"); err != nil {
			return "", err
		}
	}
	author, err := a.ids.NewSessionAuthor(optionalSeed)
	if err != nil {
		return "", &nitpicking.Error{
			Category: nitpicking.ErrCategoryStorage,
			Message:  "failed to generate session author",
			Cause:    err,
		}
	}
	return author, nil
}

func translateStoreError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*nitpicking.Error](err); ok {
		return err
	}
	se, ok := errors.AsType[*StoreError](err)
	if !ok {
		return &nitpicking.Error{
			Category: nitpicking.ErrCategoryStorage,
			Message:  err.Error(),
			Cause:    err,
		}
	}
	switch se.Kind {
	case StoreErrNotFound:
		return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: se.Message, Cause: se}
	case StoreErrAlreadyExists:
		return &nitpicking.Error{Category: nitpicking.ErrCategoryAlreadyExists, Message: se.Message, Cause: se}
	case StoreErrUnknown, StoreErrCorrupted, StoreErrIncompatibleVersion, StoreErrLockTimeout, StoreErrIO, StoreErrClosed:
		return &nitpicking.Error{Category: nitpicking.ErrCategoryStorage, Message: se.Message, Cause: se}
	default:
		return &nitpicking.Error{Category: nitpicking.ErrCategoryStorage, Message: se.Message, Cause: se}
	}
}
