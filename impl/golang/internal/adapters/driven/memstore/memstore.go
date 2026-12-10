// Package memstore provides the canonical in-memory behavioral adapter for
// core.ForStoringWorkspaces, supporting virtual filesystem discovery,
// multi-handle shared state, lock-timeout simulation, and atomic rollback.
package memstore

import (
	"context"
	"maps"
	"path"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

type entryKind int

const (
	kindDir entryKind = iota + 1
	kindFile
)

type workspaceData struct {
	writeLock           chan struct{}
	corrupted           bool
	incompatibleVersion bool
	meta                core.WorkspaceMeta
	ops                 []nitpicking.Operation
	opByID              map[string]nitpicking.Operation
	tickets             map[string]core.MaterializedTicket
	deletedIDs          map[string]struct{}
	claims              map[string]core.ClaimRecord
}

// Store is an in-memory implementation of core.ForStoringWorkspaces.
type Store struct {
	mu         sync.Mutex
	entries    map[string]entryKind
	workspaces map[string]*workspaceData
}

// New constructs an empty in-memory workspace store with root directory "/" initialized.
func New() *Store {
	return &Store{
		entries:    map[string]entryKind{"/": kindDir},
		workspaces: make(map[string]*workspaceData),
	}
}

// MkdirAll creates a virtual directory hierarchy for tests.
func (s *Store) MkdirAll(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mkdirAllLocked(cleanPath(dir))
}

// WriteFile creates a virtual non-directory file (and its parent directories) for tests.
func (s *Store) WriteFile(filePath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := cleanPath(filePath)
	s.mkdirAllLocked(path.Dir(p))
	s.entries[p] = kindFile
}

// CorruptWorkspace marks an initialized workspace as corrupted for testing CORE-DIAG-001 / CORE-ENV-003.
func (s *Store) CorruptWorkspace(workspacePath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	npPath := resolveNPPath(cleanPath(workspacePath))
	if ws, ok := s.workspaces[npPath]; ok {
		ws.corrupted = true
	}
}

// SetIncompatibleVersion marks an initialized workspace as having an unsupported format version.
func (s *Store) SetIncompatibleVersion(workspacePath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	npPath := resolveNPPath(cleanPath(workspacePath))
	if ws, ok := s.workspaces[npPath]; ok {
		ws.incompatibleVersion = true
	}
}

// AcquireWriteLockForTest acquires the workspace write lock and returns a release function,
// allowing tests to simulate cross-process lock contention and CORE-CONC-004 timeouts.
func (s *Store) AcquireWriteLockForTest(workspacePath string) func() {
	s.mu.Lock()
	npPath := resolveNPPath(cleanPath(workspacePath))
	ws := s.workspaces[npPath]
	s.mu.Unlock()
	if ws == nil {
		return func() {}
	}
	ws.writeLock <- struct{}{}
	return func() { <-ws.writeLock }
}

func (s *Store) mkdirAllLocked(dir string) {
	if dir == "" || dir == "/" {
		s.entries["/"] = kindDir
		return
	}
	parent := path.Dir(dir)
	if parent != dir {
		s.mkdirAllLocked(parent)
	}
	if _, exists := s.entries[dir]; !exists {
		s.entries[dir] = kindDir
	}
}

func cleanPath(p string) string {
	if p == "" {
		return "/"
	}
	return path.Clean(p)
}

func resolveNPPath(p string) string {
	if path.Base(p) == ".np" {
		return p
	}
	return path.Join(p, ".np")
}

// Init initializes a new .np/ workspace in rootDir (CORE-ENV-001, CORE-ENV-002).
func (s *Store) Init(_ context.Context, rootDir, prefix, replicaID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	root := cleanPath(rootDir)
	kind, exists := s.entries[root]
	if !exists || kind != kindDir {
		return &core.StoreError{Kind: core.StoreErrIO, Message: "root_dir does not exist or is not a directory"}
	}

	npPath := path.Join(root, ".np")
	if npKind, npExists := s.entries[npPath]; npExists {
		if npKind != kindDir {
			return &core.StoreError{Kind: core.StoreErrIO, Message: ".np exists and is not a directory"}
		}
		if _, initialized := s.workspaces[npPath]; initialized {
			return &core.StoreError{Kind: core.StoreErrAlreadyExists, Message: "workspace already initialized"}
		}
		// Check if empty uninitialized directory.
		prefixSlash := npPath + "/"
		for entryPath := range s.entries {
			if len(entryPath) > len(prefixSlash) && entryPath[:len(prefixSlash)] == prefixSlash {
				return &core.StoreError{Kind: core.StoreErrCorrupted, Message: ".np directory is non-empty and uninitialized"}
			}
		}
	}

	s.entries[npPath] = kindDir
	s.workspaces[npPath] = &workspaceData{
		writeLock: make(chan struct{}, 1),
		meta: core.WorkspaceMeta{
			Path:      npPath,
			Prefix:    prefix,
			ReplicaID: replicaID,
		},
		opByID:     make(map[string]nitpicking.Operation),
		tickets:    make(map[string]core.MaterializedTicket),
		deletedIDs: make(map[string]struct{}),
		claims:     make(map[string]core.ClaimRecord),
	}
	return nil
}

// DiscoverWorkspace resolves the canonical .np/ path (CORE-ENV-003).
func (s *Store) DiscoverWorkspace(_ context.Context, startDir, prefix, overridePath string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if overridePath != "" {
		npPath := resolveNPPath(cleanPath(overridePath))
		ws, err := s.inspectNPPathLocked(npPath)
		if err != nil {
			return "", err
		}
		if prefix != "" && ws.meta.Prefix != prefix {
			return "", validation.PrefixMismatchError("prefix", prefix, ws.meta.Prefix)
		}
		return npPath, nil
	}

	dir := cleanPath(startDir)
	kind, exists := s.entries[dir]
	if !exists || kind != kindDir {
		return "", &core.StoreError{Kind: core.StoreErrIO, Message: "start_dir does not exist or is not a directory"}
	}

	for {
		npPath := path.Join(dir, ".np")
		if _, npExists := s.entries[npPath]; npExists {
			ws, err := s.inspectNPPathLocked(npPath)
			if err != nil {
				return "", err
			}
			if prefix == "" || ws.meta.Prefix == prefix {
				return npPath, nil
			}
		}
		parent := path.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", &core.StoreError{Kind: core.StoreErrNotFound, Message: "no matching .np workspace found"}
}

func (s *Store) inspectNPPathLocked(npPath string) (*workspaceData, error) {
	kind, exists := s.entries[npPath]
	if !exists {
		return nil, &core.StoreError{Kind: core.StoreErrNotFound, Message: "workspace not found"}
	}
	if kind != kindDir {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: ".np is not a directory"}
	}
	ws, ok := s.workspaces[npPath]
	if !ok {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: ".np directory is uninitialized"}
	}
	if ws.incompatibleVersion {
		return nil, &core.StoreError{Kind: core.StoreErrIncompatibleVersion, Message: "unsupported workspace format version"}
	}
	if ws.corrupted {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace storage is corrupted"}
	}
	return ws, nil
}

// Open opens an initialized workspace handle (CORE-ENV-004).
func (s *Store) Open(_ context.Context, workspacePath string, lockTimeout time.Duration) (core.WorkspaceStore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	npPath := resolveNPPath(cleanPath(workspacePath))
	ws, err := s.inspectNPPathLocked(npPath)
	if err != nil {
		return nil, err
	}
	return &workspaceHandle{
		store:       s,
		ws:          ws,
		lockTimeout: lockTimeout,
	}, nil
}

// LoadDiagnosticSnapshot loads a read-only diagnostic snapshot directly from workspacePath (CORE-DIAG-001).
func (s *Store) LoadDiagnosticSnapshot(_ context.Context, workspacePath string) (core.DiagnosticSnapshot, error) {
	s.mu.Lock()
	npPath := resolveNPPath(cleanPath(workspacePath))
	ws, err := s.inspectNPPathLocked(npPath)
	if err != nil {
		s.mu.Unlock()
		return core.DiagnosticSnapshot{}, err
	}
	s.mu.Unlock()

	// Acquire shared/write lock briefly to read a consistent snapshot.
	ws.writeLock <- struct{}{}
	defer func() { <-ws.writeLock }()

	if ws.corrupted {
		return core.DiagnosticSnapshot{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace storage is corrupted"}
	}
	if ws.incompatibleVersion {
		return core.DiagnosticSnapshot{}, &core.StoreError{Kind: core.StoreErrIncompatibleVersion, Message: "unsupported workspace format version"}
	}

	tickets := make([]core.MaterializedTicket, 0, len(ws.tickets))
	for _, mt := range ws.tickets {
		tickets = append(tickets, cloneMaterializedTicket(mt))
	}
	claims := make([]core.ClaimRecord, 0, len(ws.claims))
	for _, c := range ws.claims {
		claims = append(claims, c)
	}
	return core.DiagnosticSnapshot{
		Meta:    ws.meta,
		Tickets: tickets,
		Claims:  claims,
	}, nil
}

type workspaceHandle struct {
	store       *Store
	ws          *workspaceData
	lockTimeout time.Duration
	closed      atomic.Bool
}

func (h *workspaceHandle) Close() error {
	h.closed.Store(true)
	return nil
}

func (h *workspaceHandle) InReadTx(ctx context.Context, fn func(tx core.ReadTx) error) error {
	if h.closed.Load() {
		return &core.StoreError{Kind: core.StoreErrClosed, Message: "workspace handle is closed"}
	}
	if err := h.acquireLock(ctx); err != nil {
		return err
	}
	defer func() { <-h.ws.writeLock }()

	if h.ws.corrupted {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace storage is corrupted"}
	}
	if h.ws.incompatibleVersion {
		return &core.StoreError{Kind: core.StoreErrIncompatibleVersion, Message: "unsupported workspace format version"}
	}
	return fn(&memTx{ws: h.ws})
}

func (h *workspaceHandle) InWriteTx(ctx context.Context, fn func(tx core.WriteTx) error) error {
	if h.closed.Load() {
		return &core.StoreError{Kind: core.StoreErrClosed, Message: "workspace handle is closed"}
	}
	if err := h.acquireLock(ctx); err != nil {
		return err
	}
	defer func() { <-h.ws.writeLock }()

	if h.ws.corrupted {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace storage is corrupted"}
	}
	if h.ws.incompatibleVersion {
		return &core.StoreError{Kind: core.StoreErrIncompatibleVersion, Message: "unsupported workspace format version"}
	}

	// Snapshot state for full atomic rollback on error or panic (CORE-CONC-003).
	snapMeta := h.ws.meta
	snapOps := slices.Clone(h.ws.ops)
	snapOpByID := maps.Clone(h.ws.opByID)
	snapTickets := make(map[string]core.MaterializedTicket, len(h.ws.tickets))
	for k, v := range h.ws.tickets {
		snapTickets[k] = cloneMaterializedTicket(v)
	}
	snapDeleted := maps.Clone(h.ws.deletedIDs)
	snapClaims := maps.Clone(h.ws.claims)

	committed := false
	defer func() {
		if !committed {
			h.ws.meta = snapMeta
			h.ws.ops = snapOps
			h.ws.opByID = snapOpByID
			h.ws.tickets = snapTickets
			h.ws.deletedIDs = snapDeleted
			h.ws.claims = snapClaims
		}
	}()

	if err := fn(&memTx{ws: h.ws}); err != nil {
		return err
	}
	committed = true
	return nil
}

func (h *workspaceHandle) acquireLock(ctx context.Context) error {
	timer := time.NewTimer(h.lockTimeout)
	defer timer.Stop()
	select {
	case h.ws.writeLock <- struct{}{}:
		return nil
	case <-timer.C:
		return &core.StoreError{Kind: core.StoreErrLockTimeout, Message: "lock contention timeout exceeded"}
	case <-ctx.Done():
		return &core.StoreError{Kind: core.StoreErrIO, Message: "context canceled waiting for lock", Cause: ctx.Err()}
	}
}

type memTx struct {
	ws *workspaceData
}

func (tx *memTx) GetMeta() (core.WorkspaceMeta, error) {
	return tx.ws.meta, nil
}

func (tx *memTx) SetMeta(meta core.WorkspaceMeta) error {
	tx.ws.meta = meta
	return nil
}

func (tx *memTx) ListOperations() ([]nitpicking.Operation, error) {
	out := make([]nitpicking.Operation, len(tx.ws.ops))
	for i, op := range tx.ws.ops {
		out[i] = cloneOperation(op)
	}
	return out, nil
}

func (tx *memTx) ListTicketOperations(ticketID string) ([]nitpicking.Operation, error) {
	var out []nitpicking.Operation
	for _, op := range tx.ws.ops {
		if op.TicketID == ticketID {
			out = append(out, cloneOperation(op))
		}
	}
	return out, nil
}

func (tx *memTx) AppendOperations(ops []nitpicking.Operation) error {
	for _, op := range ops {
		c := cloneOperation(op)
		tx.ws.ops = append(tx.ws.ops, c)
		tx.ws.opByID[c.OpID] = c
	}
	return nil
}

func (tx *memTx) HasTicketID(ticketID string) (bool, error) {
	if _, ok := tx.ws.tickets[ticketID]; ok {
		return true, nil
	}
	if _, del := tx.ws.deletedIDs[ticketID]; del {
		return true, nil
	}
	return false, nil
}

func (tx *memTx) GetTicket(ticketID string) (core.MaterializedTicket, bool, error) {
	mt, ok := tx.ws.tickets[ticketID]
	if !ok {
		return core.MaterializedTicket{}, false, nil
	}
	return cloneMaterializedTicket(mt), true, nil
}

func (tx *memTx) ListTickets() ([]core.MaterializedTicket, error) {
	out := make([]core.MaterializedTicket, 0, len(tx.ws.tickets))
	for _, mt := range tx.ws.tickets {
		out = append(out, cloneMaterializedTicket(mt))
	}
	return out, nil
}

func (tx *memTx) UpsertTicket(ticket core.MaterializedTicket) error {
	tx.ws.tickets[ticket.ID] = cloneMaterializedTicket(ticket)
	delete(tx.ws.deletedIDs, ticket.ID)
	return nil
}

func (tx *memTx) MarkTicketDeleted(ticketID string) error {
	delete(tx.ws.tickets, ticketID)
	tx.ws.deletedIDs[ticketID] = struct{}{}
	return nil
}

func (tx *memTx) ReplaceAllState(tickets []core.MaterializedTicket, deletedIDs []string, ops []nitpicking.Operation) error {
	tx.ws.tickets = make(map[string]core.MaterializedTicket, len(tickets))
	for _, mt := range tickets {
		tx.ws.tickets[mt.ID] = cloneMaterializedTicket(mt)
	}
	tx.ws.deletedIDs = make(map[string]struct{}, len(deletedIDs))
	for _, id := range deletedIDs {
		tx.ws.deletedIDs[id] = struct{}{}
	}
	tx.ws.ops = make([]nitpicking.Operation, len(ops))
	tx.ws.opByID = make(map[string]nitpicking.Operation, len(ops))
	for i, op := range ops {
		c := cloneOperation(op)
		tx.ws.ops[i] = c
		tx.ws.opByID[c.OpID] = c
	}
	return nil
}

func (tx *memTx) GetClaim(ticketID string) (core.ClaimRecord, bool, error) {
	c, ok := tx.ws.claims[ticketID]
	return c, ok, nil
}

func (tx *memTx) ListClaims() ([]core.ClaimRecord, error) {
	return slices.Collect(maps.Values(tx.ws.claims)), nil
}

func (tx *memTx) PutClaim(claim core.ClaimRecord) error {
	tx.ws.claims[claim.TicketID] = claim
	return nil
}

func (tx *memTx) DeleteClaim(ticketID string) error {
	delete(tx.ws.claims, ticketID)
	return nil
}

func (tx *memTx) ClearAllClaims() error {
	clear(tx.ws.claims)
	return nil
}

func cloneMaterializedTicket(mt core.MaterializedTicket) core.MaterializedTicket {
	out := mt
	if mt.Parent != nil {
		out.Parent = new(*mt.Parent)
	}
	out.Labels = slices.Clone(mt.Labels)
	out.BlockedBy = slices.Clone(mt.BlockedBy)
	out.RelatedTo = slices.Clone(mt.RelatedTo)
	out.Comments = slices.Clone(mt.Comments)
	out.WinningFieldOpIDs = maps.Clone(mt.WinningFieldOpIDs)
	out.SurvivingLabelOpIDs = cloneSliceMap(mt.SurvivingLabelOpIDs)
	out.SurvivingBlockedOps = cloneSliceMap(mt.SurvivingBlockedOps)
	out.SurvivingRelatedOps = cloneSliceMap(mt.SurvivingRelatedOps)
	out.LeafOpIDs = slices.Clone(mt.LeafOpIDs)
	return out
}

func cloneSliceMap(src map[string][]string) map[string][]string {
	if src == nil {
		return nil
	}
	dst := make(map[string][]string, len(src))
	for k, v := range src {
		dst[k] = slices.Clone(v)
	}
	return dst
}

func cloneOperation(op nitpicking.Operation) nitpicking.Operation {
	out := op
	if op.CausalParent != nil {
		out.CausalParent = new(*op.CausalParent)
	}
	switch p := op.Payload.(type) {
	case nitpicking.TicketCreatePayload:
		if p.Parent != nil {
			p.Parent = new(*p.Parent)
		}
		out.Payload = p
	case nitpicking.FieldUpdatePayload:
		if p.StringValue != nil {
			p.StringValue = new(*p.StringValue)
		}
		if p.PriorityValue != nil {
			p.PriorityValue = new(*p.PriorityValue)
		}
		if p.ParentValue != nil {
			p.ParentValue = new(*p.ParentValue)
		}
		out.Payload = p
	case nitpicking.TicketDeletePayload:
		p.ObservedLeafOps = slices.Clone(p.ObservedLeafOps)
		out.Payload = p
	}
	return out
}
