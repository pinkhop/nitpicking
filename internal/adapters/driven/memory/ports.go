package memory

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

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

// checkSchemaVersion returns nil if this adapter can use a workspace with schema version ver.
func checkSchemaVersion(ver int) *core.StorageError {
	switch {
	case ver <= 0:
		return &core.StorageError{
			Kind:    core.StorageWorkspaceCorrupt,
			Message: fmt.Sprintf("invalid workspace schema version %d", ver),
		}
	case ver < currentSchemaVersion:
		return &core.StorageError{
			Kind:    core.StorageWorkspaceUpgradeRequired,
			Message: fmt.Sprintf("workspace schema version %d requires upgrade to version %d", ver, currentSchemaVersion),
		}
	case ver > currentSchemaVersion:
		return &core.StorageError{
			Kind:    core.StorageWorkspaceIncompatible,
			Message: fmt.Sprintf("workspace schema version %d exceeds supported version %d", ver, currentSchemaVersion),
		}
	default:
		return nil
	}
}

// candidatePaths lists the .np paths that opts may select, in the order to try them.
func candidatePaths(opts core.DiscoveryOptions) []string {
	if opts.ExplicitWorkspace != "" {
		return []string{resolveExplicitTarget(opts.ExplicitWorkspace, opts.CWD)}
	}
	var paths []string
	for dir := filepath.Clean(opts.CWD); ; dir = filepath.Dir(dir) {
		paths = append(paths, filepath.Join(dir, ".np"))
		if dir == filepath.Dir(dir) {
			return paths
		}
	}
}

// resolveWorkspaceLocked discovers a workspace while s.mu is held. It accepts a workspace
// that needs an upgrade only if allowLegacyVersion is true.
func (s *Store) resolveWorkspaceLocked(opts core.DiscoveryOptions, allowLegacyVersion bool) (*workspaceData, error) {
	if s.ForceBusy {
		return nil, &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}
	}
	isExplicit := opts.ExplicitWorkspace != ""
	targetPrefix := opts.ExplicitPrefix
	if !isExplicit {
		inferred, err := core.InferPrefixFromIDs(opts.ExplicitPrefix, opts.IDPrefixes)
		if err != nil {
			return nil, err
		}
		targetPrefix = cmp.Or(targetPrefix, inferred)
	}

	paths := candidatePaths(opts)
	for _, npPath := range paths {
		if se := s.corrupt[npPath]; se != nil {
			return nil, se
		}
		ws := s.workspaces[npPath]
		if ws == nil {
			continue
		}
		versionErr := checkSchemaVersion(ws.schemaVersion)
		if versionErr != nil && (!allowLegacyVersion || versionErr.Kind != core.StorageWorkspaceUpgradeRequired) {
			return nil, versionErr
		}
		if isExplicit {
			if err := core.CheckWorkspacePrefix(opts, ws.info.Prefix); err != nil {
				return nil, err
			}
			return ws, nil
		}
		if targetPrefix == "" || ws.info.Prefix == targetPrefix {
			return ws, nil
		}
	}
	if isExplicit {
		return nil, core.NewWorkspaceNotFoundError(paths[0])
	}
	return nil, core.NewNoMatchingWorkspaceError()
}

// withWorkspace runs fn on the workspace that opts selects, with s.mu held.
func (s *Store) withWorkspace(ctx context.Context, opts core.DiscoveryOptions, allowLegacyVersion bool, fn func(*workspaceData) error) (err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := core.CanceledError(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ws, err := s.resolveWorkspaceLocked(opts, allowLegacyVersion)
	if err != nil {
		return err
	}
	return fn(ws)
}

// Reset implements core.ForManagingWorkspaces.
func (s *Store) Reset(ctx context.Context, opts core.DiscoveryOptions, newReplicaID string, newSalt []byte) (info core.WorkspaceInfo, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := validateSaltLength(newSalt); err != nil {
		return core.WorkspaceInfo{}, err
	}
	err = s.withWorkspace(ctx, opts, true, func(ws *workspaceData) error {
		ws.ops = nil
		ws.renew(newReplicaID, crdt.HLC{})
		info = ws.info
		return nil
	})
	return info, err
}

// PlanWorkspaceUpgrade implements core.ForManagingWorkspaces.
func (s *Store) PlanWorkspaceUpgrade(ctx context.Context, opts core.DiscoveryOptions) (core.WorkspaceUpgradePlan, error) {
	var plan core.WorkspaceUpgradePlan
	err := s.withWorkspace(ctx, opts, true, func(ws *workspaceData) error {
		plan = core.WorkspaceUpgradePlan{
			WorkspacePath:  ws.info.Path,
			Prefix:         ws.info.Prefix,
			FromVersion:    ws.schemaVersion,
			ToVersion:      currentSchemaVersion,
			AlreadyCurrent: ws.schemaVersion == currentSchemaVersion,
		}
		if !plan.AlreadyCurrent {
			plan.OperationCount = len(ws.ops)
			plan.ActiveClaims = len(ws.claims)
		}
		return nil
	})
	return plan, err
}

// Upgrade implements core.ForManagingWorkspaces.
func (s *Store) Upgrade(ctx context.Context, opts core.DiscoveryOptions, newReplicaID string, newSalt []byte, minHLCPhysicalMS uint64) (result core.WorkspaceUpgradeResult, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := validateSaltLength(newSalt); err != nil {
		return core.WorkspaceUpgradeResult{}, err
	}
	err = s.withWorkspace(ctx, opts, true, func(ws *workspaceData) error {
		result = core.WorkspaceUpgradeResult{
			FromVersion:    ws.schemaVersion,
			ToVersion:      currentSchemaVersion,
			AlreadyCurrent: ws.schemaVersion == currentSchemaVersion,
		}
		if !result.AlreadyCurrent {
			result.OperationCount = len(ws.ops)
			result.BrokenClaims = len(ws.claims)
			hlc := ws.info.HLC
			for _, op := range ws.ops {
				if crdt.CompareHLC(op.HLC, hlc) > 0 {
					hlc = op.HLC
				}
			}
			if minHLCPhysicalMS > hlc.PhysicalMS {
				hlc = crdt.HLC{PhysicalMS: minHLCPhysicalMS}
			}
			ws.renew(newReplicaID, hlc)
		}
		result.Info = ws.info
		return nil
	})
	return result, err
}

// RepairSearchIndex implements core.ForManagingWorkspaces.
func (s *Store) RepairSearchIndex(ctx context.Context, opts core.DiscoveryOptions, dryRun bool) (core.WorkspaceInfo, error) {
	var info core.WorkspaceInfo
	err := s.withWorkspace(ctx, opts, false, func(ws *workspaceData) error {
		ws.ftsDrifted = ws.ftsDrifted && dryRun
		info = ws.info
		return nil
	})
	return info, err
}

// RepairClaims implements core.ForManagingWorkspaces.
func (s *Store) RepairClaims(ctx context.Context, opts core.DiscoveryOptions, dryRun bool) (core.ClaimDamage, error) {
	var damage core.ClaimDamage
	err := s.withWorkspace(ctx, opts, false, func(ws *workspaceData) error {
		damage = ws.claimDamage()
		if !dryRun {
			maps.DeleteFunc(ws.claims, func(_ string, claim core.ClaimRecord) bool { return !isReadableClaim(claim) })
		}
		return nil
	})
	return damage, err
}

// isReadableClaim reports whether commands accept claim. Unlike a claim in a database file, one in
// memory cannot be damaged in any other way.
func isReadableClaim(claim core.ClaimRecord) bool {
	return core.RequireLegalClaimText(claim) == nil
}

func (w *workspaceData) claimDamage() core.ClaimDamage {
	tickets := crdt.Reduce(w.ops).Tickets
	var damage core.ClaimDamage
	for ticketID, claim := range w.claims {
		if isReadableClaim(claim) {
			continue
		}
		if tickets[ticketID] == nil {
			damage.UnidentifiedClaims++
			continue
		}
		damage.TicketIDs = append(damage.TicketIDs, ticketID)
	}
	slices.Sort(damage.TicketIDs)
	return damage
}

// InspectWorkspace implements core.ForInspectingWorkspaces.
func (s *Store) InspectWorkspace(ctx context.Context, opts core.DiscoveryOptions, fn func(core.IntegrityReport, core.ReadSession) error) (err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := core.CanceledError(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceBusy {
		return &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}
	}
	report, session, err := s.inspectLocked(opts)
	if err != nil {
		return err
	}
	if err := fn(report, session); err != nil {
		return err
	}
	return core.CanceledError(ctx)
}

// inspectLocked reports on the workspace that opts selects. The session is nil if the
// report has an OpenError. The caller holds s.mu.
func (s *Store) inspectLocked(opts core.DiscoveryOptions) (core.IntegrityReport, core.ReadSession, error) {
	paths := candidatePaths(opts)
	for _, npPath := range paths {
		if se := s.corrupt[npPath]; se != nil {
			if se.Kind == core.StorageLockTimeout {
				return core.IntegrityReport{}, nil, se
			}
			return core.IntegrityReport{WorkspacePath: npPath, OpenError: se}, nil, nil
		}
		ws := s.workspaces[npPath]
		if ws == nil {
			continue
		}
		// The prefix of a workspace with an unknown schema version cannot be read.
		versionErr := checkSchemaVersion(ws.schemaVersion)
		isPrefixReadable := versionErr == nil || versionErr.Kind == core.StorageWorkspaceUpgradeRequired
		if isPrefixReadable && opts.ExplicitPrefix != "" && ws.info.Prefix != opts.ExplicitPrefix {
			if opts.ExplicitWorkspace != "" {
				return core.IntegrityReport{}, nil, core.CheckWorkspacePrefix(opts, ws.info.Prefix)
			}
			continue
		}
		if versionErr != nil {
			return core.IntegrityReport{WorkspacePath: npPath, OpenError: versionErr}, nil, nil
		}
		report := core.IntegrityReport{WorkspacePath: npPath, ClaimDamage: ws.claimDamage(), SearchIndexDrifted: ws.ftsDrifted}
		return report, &memSession{ws: ws.clone()}, nil
	}

	missing := core.IntegrityReport{
		WorkspacePath:    filepath.Clean(opts.CWD),
		OpenError:        &core.StorageError{Kind: core.StorageIOError, Message: "no matching .np workspace found"},
		WorkspaceMissing: true,
	}
	if opts.ExplicitWorkspace != "" {
		missing.WorkspacePath = paths[0]
		missing.OpenError.Message = fmt.Sprintf("no .np workspace at %s", paths[0])
	}
	return missing, nil, nil
}

// OpenRead implements core.ForReadingWorkspaces.
func (s *Store) OpenRead(ctx context.Context, opts core.DiscoveryOptions, fn func(core.ReadSession) error) error {
	return s.withWorkspace(ctx, opts, false, func(ws *workspaceData) error {
		return fn(&memSession{ws: ws.clone()})
	})
}

// OpenWrite implements core.ForWritingWorkspaces.
func (s *Store) OpenWrite(ctx context.Context, opts core.DiscoveryOptions, fn func(core.WriteSession) error) error {
	return s.withWorkspace(ctx, opts, false, func(ws *workspaceData) error {
		snap := ws.clone()
		if err := fn(&memSession{ws: snap}); err != nil {
			return err
		}
		if err := core.CanceledError(ctx); err != nil {
			return err
		}
		s.workspaces[ws.info.Path] = snap
		return nil
	})
}

// memSession answers every query by reducing the operation log again, so it holds no
// derived state that a write could leave out of date.
type memSession struct {
	ws *workspaceData
}

func (m *memSession) Metadata() core.WorkspaceInfo {
	return m.ws.info
}

func (m *memSession) AllOperations() ([]crdt.Operation, error) {
	return cloneOperations(m.ws.ops), nil
}

func (m *memSession) AppendOperations(ops []crdt.Operation, newHLC crdt.HLC) error {
	if len(ops) == 0 {
		return nil
	}
	return m.ReplaceAllOperations(slices.Concat(m.ws.ops, ops), m.ws.info.ReplicaID, newHLC)
}

func (m *memSession) ReplaceAllOperations(ops []crdt.Operation, newReplicaID string, newHLC crdt.HLC) error {
	if err := requireUniqueOpIDs(ops); err != nil {
		return err
	}
	m.ws.ops = cloneOperations(ops)
	m.ws.info.ReplicaID = newReplicaID
	m.ws.info.HLC = newHLC
	return nil
}

func (m *memSession) PutClaim(claim core.ClaimRecord) error {
	m.ws.claims[claim.TicketID] = claim
	return nil
}

func (m *memSession) DeleteClaim(ticketID string) error {
	delete(m.ws.claims, ticketID)
	return nil
}

func (m *memSession) ClearAllClaims() error {
	clear(m.ws.claims)
	return nil
}

func (m *memSession) tickets() map[string]*crdt.MaterializedTicket {
	return crdt.Reduce(m.ws.ops).Tickets
}

func toStoredTicket(mt *crdt.MaterializedTicket) core.StoredTicket {
	return core.StoredTicket{
		TicketID:           mt.TicketID,
		Title:              mt.Title,
		Description:        mt.Description,
		AcceptanceCriteria: mt.AcceptanceCriteria,
		Priority:           mt.Priority,
		State:              mt.State,
		Author:             mt.Author,
		Parent:             cloneString(mt.Parent),
		CreatedAtMS:        mt.CreatedAtMS,
	}
}

func toStoredComments(mt *crdt.MaterializedTicket) []core.StoredComment {
	var comments []core.StoredComment
	for ord, c := range mt.Comments {
		comments = append(comments, core.StoredComment{
			CommentID:             c.CommentID,
			TicketID:              mt.TicketID,
			Ord:                   ord,
			Author:                c.Author,
			Body:                  c.Body,
			CreatedAtMS:           c.CreatedAtMS,
			PossiblyDivergedSlots: slices.Clone(c.PossiblyDivergedSlots),
		})
	}
	return comments
}

// loadByTicket maps each of ticketIDs to what load returns for it. It leaves out tickets
// that do not exist and those for which load reports false.
func loadByTicket[V any](m *memSession, ticketIDs []string, load func(*crdt.MaterializedTicket) (V, bool)) map[string]V {
	out := make(map[string]V)
	tickets := m.tickets()
	for _, id := range ticketIDs {
		if mt := tickets[id]; mt != nil {
			if value, ok := load(mt); ok {
				out[id] = value
			}
		}
	}
	return out
}

func (m *memSession) GetTickets(ticketIDs []string) (map[string]core.StoredTicket, error) {
	return loadByTicket(m, ticketIDs, func(mt *crdt.MaterializedTicket) (core.StoredTicket, bool) {
		return toStoredTicket(mt), true
	}), nil
}

func (m *memSession) LoadLabels(ticketIDs []string) (map[string]map[string]string, error) {
	return loadByTicket(m, ticketIDs, func(mt *crdt.MaterializedTicket) (map[string]string, bool) {
		return maps.Clone(mt.Labels), len(mt.Labels) > 0
	}), nil
}

func (m *memSession) LoadComments(ticketIDs []string) (map[string][]core.StoredComment, error) {
	return loadByTicket(m, ticketIDs, func(mt *crdt.MaterializedTicket) ([]core.StoredComment, bool) {
		return toStoredComments(mt), len(mt.Comments) > 0
	}), nil
}

func (m *memSession) LoadRelationships(ticketIDs []string) (map[string]core.TicketRelationships, error) {
	return loadByTicket(m, ticketIDs, func(mt *crdt.MaterializedTicket) (core.TicketRelationships, bool) {
		rels := core.TicketRelationships{BlockedBy: mt.BlockedBy, Blocks: mt.Blocks, RelatedTo: mt.RelatedTo}
		return rels, len(mt.BlockedBy)+len(mt.Blocks)+len(mt.RelatedTo) > 0
	}), nil
}

func (m *memSession) HasTicketIDInHistory(ticketID string) (bool, error) {
	return slices.ContainsFunc(m.ws.ops, func(op crdt.Operation) bool { return op.TicketID == ticketID }), nil
}

// matchingTickets returns the tickets that match every predicate of q except its search
// query, sorted by ID.
func (m *memSession) matchingTickets(q core.TicketQuery) []*crdt.MaterializedTicket {
	tickets := m.tickets()
	children := core.ComputeChildrenMap(tickets)
	var out []*crdt.MaterializedTicket
	for _, id := range slices.Sorted(maps.Keys(tickets)) {
		mt := tickets[id]
		_, isClaimed := m.ws.claims[id]
		hasParent := mt.Parent != nil && tickets[*mt.Parent] != nil
		hasChildren := len(children[id]) > 0
		switch {
		case len(q.States) > 0 && !slices.Contains(q.States, mt.State),
			len(q.Priorities) > 0 && !slices.Contains(q.Priorities, mt.Priority),
			q.ParentID != nil && (mt.Parent == nil || *mt.Parent != *q.ParentID),
			q.CreatedByLower != nil && crdt.ASCIILower(mt.Author) != *q.CreatedByLower,
			q.Claimed != nil && isClaimed != *q.Claimed,
			// A ticket whose parent does not exist matches neither PresenceNone nor PresenceSome.
			q.Ancestors == core.PresenceNone && mt.Parent != nil,
			q.Ancestors == core.PresenceSome && !hasParent,
			q.Descendants == core.PresenceNone && hasChildren,
			q.Descendants == core.PresenceSome && !hasChildren,
			!matchesLabels(mt, q.Labels):
			continue
		}
		out = append(out, mt)
	}
	return out
}

func matchesLabels(mt *crdt.MaterializedTicket, predicates []core.LabelPredicate) bool {
	for _, p := range predicates {
		key, exists := mt.LabelKeysLower[p.KeyLower]
		if !exists || (p.Value != nil && mt.Labels[key] != *p.Value) {
			return false
		}
	}
	return true
}

func (m *memSession) QueryTickets(q core.TicketQuery) ([]core.StoredTicket, error) {
	matchesSearch := func(*crdt.MaterializedTicket) bool { return true }
	if q.SearchQuery != nil {
		phrases := queryPhrases(*q.SearchQuery)
		matchesSearch = func(mt *crdt.MaterializedTicket) bool {
			return matchesAllPhrases(phrases, mt.Title, mt.Description, mt.AcceptanceCriteria, mt.Author) ||
				q.IncludeComments && slices.ContainsFunc(mt.Comments, func(c crdt.ReducedComment) bool {
					return matchesAllPhrases(phrases, c.Body, c.Author)
				})
		}
	}
	var out []core.StoredTicket
	for _, mt := range m.matchingTickets(q) {
		if matchesSearch(mt) {
			out = append(out, toStoredTicket(mt))
		}
	}
	return out, nil
}

func (m *memSession) SearchComments(q core.CommentQuery) ([]core.StoredComment, error) {
	phrases := queryPhrases(q.SearchQuery)
	var out []core.StoredComment
	for _, mt := range m.matchingTickets(q.TicketFilter) {
		if q.TicketIDs != nil && !slices.Contains(q.TicketIDs, mt.TicketID) {
			continue
		}
		for _, c := range toStoredComments(mt) {
			isAuthorMatch := q.CommentAuthorLower == nil || crdt.ASCIILower(c.Author) == *q.CommentAuthorLower
			if isAuthorMatch && matchesAllPhrases(phrases, c.Body, c.Author) {
				out = append(out, c)
			}
		}
	}
	slices.SortFunc(out, func(a, b core.StoredComment) int {
		return cmp.Or(
			cmp.Compare(a.CreatedAtMS, b.CreatedAtMS),
			cmp.Compare(a.TicketID, b.TicketID),
			cmp.Compare(a.CommentID, b.CommentID),
		)
	})
	return out, nil
}

func (m *memSession) LoadAncestors(ticketIDs []string) (map[string]core.StoredTicket, error) {
	out := make(map[string]core.StoredTicket)
	tickets := m.tickets()
	for _, id := range ticketIDs {
		if tickets[id] == nil {
			continue
		}
		out[id] = toStoredTicket(tickets[id])
		for _, ancestorID := range core.AncestorChain(id, tickets) {
			out[ancestorID] = toStoredTicket(tickets[ancestorID])
		}
	}
	return out, nil
}

func (m *memSession) LoadSubtrees(rootIDs []string, maxDepth int) (map[string]core.StoredTicket, error) {
	out := make(map[string]core.StoredTicket)
	tickets := m.tickets()
	children := core.ComputeChildrenMap(tickets)
	level := rootIDs
	for depth := 0; len(level) > 0; depth++ {
		var nextLevel []string
		for _, id := range level {
			_, isLoaded := out[id]
			if isLoaded || tickets[id] == nil {
				continue
			}
			out[id] = toStoredTicket(tickets[id])
			if maxDepth <= 0 || depth < maxDepth {
				nextLevel = append(nextLevel, children[id]...)
			}
		}
		level = nextLevel
	}
	return out, nil
}

func (m *memSession) LoadActiveGraph() (core.ActiveGraph, error) {
	reduced := crdt.Reduce(m.ws.ops)
	tickets := make(map[string]core.StoredTicket, len(reduced.Tickets))
	for id, mt := range reduced.Tickets {
		tickets[id] = toStoredTicket(mt)
	}
	return core.ActiveGraph{Tickets: tickets, BlockedBy: reduced.ActiveBlockedBy, Related: reduced.ActiveRelated}, nil
}

func (m *memSession) ListLabels(ancestors, descendants core.PresenceFilter) ([]core.StoredLabelCount, error) {
	type label struct{ keyLower, value string }
	counts := make(map[label]core.StoredLabelCount)
	for _, mt := range m.matchingTickets(core.TicketQuery{Ancestors: ancestors, Descendants: descendants}) {
		for key, value := range mt.Labels {
			l := label{keyLower: crdt.ASCIILower(key), value: value}
			count := counts[l]
			count.KeyLower, count.Value = l.keyLower, l.value
			count.Total++
			switch mt.State {
			case crdt.StateOpen:
				count.Open++
			case crdt.StateDeferred:
				count.Deferred++
			case crdt.StateClosed:
				count.Closed++
			}
			counts[l] = count
		}
	}
	return slices.SortedFunc(maps.Values(counts), func(a, b core.StoredLabelCount) int {
		return cmp.Or(cmp.Compare(a.KeyLower, b.KeyLower), cmp.Compare(a.Value, b.Value))
	}), nil
}

func (m *memSession) GetComment(commentID string) (core.StoredComment, bool, error) {
	for _, mt := range m.tickets() {
		for _, c := range toStoredComments(mt) {
			if c.CommentID == commentID {
				return c, true, nil
			}
		}
	}
	return core.StoredComment{}, false, nil
}

func (m *memSession) GetClaim(ticketID string) (core.ClaimRecord, bool, error) {
	claim, ok := m.ws.claims[ticketID]
	return claim, ok, nil
}

func (m *memSession) LoadClaims(ticketIDs []string) (map[string]core.ClaimRecord, error) {
	out := make(map[string]core.ClaimRecord)
	for _, id := range ticketIDs {
		if claim, ok := m.ws.claims[id]; ok {
			out[id] = claim
		}
	}
	return out, nil
}

func (m *memSession) ListClaims() ([]core.ClaimRecord, error) {
	return slices.SortedFunc(maps.Values(m.ws.claims), func(a, b core.ClaimRecord) int {
		return cmp.Compare(a.TicketID, b.TicketID)
	}), nil
}

func (m *memSession) ReadTallies() (core.WorkspaceTallies, error) {
	byState := map[crdt.State]core.StateTally{crdt.StateOpen: {}, crdt.StateDeferred: {}, crdt.StateClosed: {}}
	for _, mt := range m.tickets() {
		tally := byState[mt.State]
		tally.Tickets++
		tally.Comments += len(mt.Comments)
		byState[mt.State] = tally
	}
	return core.WorkspaceTallies{ByState: byState}, nil
}

// operationTickets returns the IDs that SQLite stores op under: the ticket or the two
// endpoints that op names. A dismissal belongs to the tickets of the operation that it
// dismisses, or to its own op ID if there is no such operation.
func operationTickets(op crdt.Operation, opsByID map[string]crdt.Operation) []string {
	if op.OpType == crdt.OpBranchDismiss {
		if op.CausalParent == nil {
			return []string{op.OpID}
		}
		target, exists := opsByID[*op.CausalParent]
		if !exists || target.OpType == crdt.OpBranchDismiss {
			return []string{op.OpID}
		}
		op = target
	}
	if op.OpType == crdt.OpBlockingSet || op.OpType == crdt.OpRelatedSet {
		return op.Endpoints[:]
	}
	return []string{op.TicketID}
}

func (m *memSession) OperationsForTickets(ticketIDs []string) ([]crdt.Operation, error) {
	opsByID := make(map[string]crdt.Operation, len(m.ws.ops))
	for _, op := range m.ws.ops {
		opsByID[op.OpID] = op
	}
	var out []crdt.Operation
	for _, op := range m.ws.ops {
		isWanted := func(ticketID string) bool { return slices.Contains(ticketIDs, ticketID) }
		if slices.ContainsFunc(operationTickets(op, opsByID), isWanted) {
			out = append(out, op)
		}
	}
	return cloneOperations(out), nil
}
