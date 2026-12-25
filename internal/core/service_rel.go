package core

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// RelType identifies a CLI relationship type.
type RelType string

const (
	RelBlockedBy RelType = "blocked_by"
	RelBlocks    RelType = "blocks"
	RelRelatedTo RelType = "related_to"
)

// RelMutateRequest holds inputs for rel add / rel remove.
type RelMutateRequest struct {
	Shared SharedOptions
	Source string
	Type   RelType
	Target string
}

// RelMutateResult holds the normalized result of rel add / rel remove.
type RelMutateResult struct {
	SourceID string
	Type     RelType
	TargetID string
	NoOp     bool
}

// HierarchyEdge is one parent edge in rel summary.
type HierarchyEdge struct {
	ChildID  string
	ParentID string
	Dangling bool
}

// HierarchyComponent is one weakly connected hierarchy component in rel summary.
type HierarchyComponent struct {
	RootIDs           []string
	MemberIDs         []string
	Edges             []HierarchyEdge
	HasCycle          bool
	HasDanglingParent bool
}

// BlockingEdge is one directed blocking edge in rel summary.
type BlockingEdge struct {
	BlockedID string
	BlockerID string
}

// BlockingChainComponent is one weakly connected blocking component in rel summary.
type BlockingChainComponent struct {
	MemberIDs    []string
	Edges        []BlockingEdge
	BlockerCycle bool
}

// RelatedCluster is one connected related_to component in rel summary.
type RelatedCluster struct {
	MemberIDs []string
}

// RelSummaryResult holds the output of rel summary (NP-CMD-REL-003).
type RelSummaryResult struct {
	Hierarchies     []HierarchyComponent
	BlockingChains  []BlockingChainComponent
	RelatedClusters []RelatedCluster
	IncludeClosed   bool
}

// GraphEdge is one edge in rel graph (NP-CMD-REL-004).
type GraphEdge struct {
	EdgeType string // "parent" | "blocked_by" | "related_to"
	SourceID string
	TargetID string
	Dangling bool
}

// RelGraphResult holds the output of rel graph.
type RelGraphResult struct {
	Nodes         []*TicketView
	Edges         []GraphEdge
	IncludeClosed bool
}

// TreeNode is one node in rel tree (NP-CMD-REL-008).
type TreeNode struct {
	TicketID   string
	Title      string
	Priority   crdt.Priority
	State      crdt.State
	Ready      bool
	Claimed    bool
	ChildCount int
	Focused    bool
	Expanded   bool
	Children   []*TreeNode
}

// RelTreeResult holds the output of rel tree (NP-CMD-REL-005..008).
type RelTreeResult struct {
	Root             *TreeNode
	FocusedID        string
	DanglingParentID *string
	CycleDetected    bool
	CycleParentID    string
	Expand           ExpandMode
}

// RelAdd adds a directed blocking or symmetric related_to relationship (NP-CMD-REL-001).
func (s *Service) RelAdd(ctx context.Context, req RelMutateRequest) (RelMutateResult, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return RelMutateResult{}, err
	}
	srcPref, srcID, err := ParseTicketID(req.Source)
	if err != nil {
		return RelMutateResult{}, err
	}
	tgtPref, tgtID, err := ParseTicketID(req.Target)
	if err != nil {
		return RelMutateResult{}, err
	}
	switch req.Type {
	case RelBlockedBy, RelBlocks, RelRelatedTo:
	default:
		return RelMutateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid relationship type",
			fmt.Sprintf("relationship type %q must be blocked_by, blocks, or related_to", req.Type))
	}
	if srcID == tgtID && srcPref == tgtPref {
		return RelMutateResult{}, NewError(CategoryValidationError, "self_relationship", "Self-relationship forbidden",
			fmt.Sprintf("ticket %s cannot have a relationship with itself", srcID))
	}

	var res RelMutateResult
	err = s.openWrite(ctx, req.Shared, []string{srcPref, tgtPref}, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		if _, ok := rm.Tickets[srcID]; !ok {
			return ticketNotFoundErr(srcID)
		}
		if _, ok := rm.Tickets[tgtID]; !ok {
			return ticketNotFoundErr(tgtID)
		}
		if srcID == tgtID {
			return NewError(CategoryValidationError, "self_relationship", "Self-relationship forbidden",
				fmt.Sprintf("ticket %s cannot have a relationship with itself", srcID))
		}

		pair := [2]string{srcID, tgtID}
		if pair[0] > pair[1] {
			pair[0], pair[1] = pair[1], pair[0]
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)

		if req.Type == RelRelatedTo {
			slot := rm.Reduced.RelatedSlots[pair]
			if slot.WinningEnd != nil && slot.WinningEnd.Payload.RelatedState == crdt.RelatedPresent {
				res = RelMutateResult{SourceID: srcID, Type: req.Type, TargetID: tgtID, NoOp: true}
				return nil
			}
			if _, err := emitter.emitPairOp(pair, slotWinningParent(slot, ""), crdt.OpRelatedSet, crdt.Payload{
				RelatedState: crdt.RelatedPresent,
			}); err != nil {
				return err
			}
		} else {
			blockedID, blockerID := srcID, tgtID
			if req.Type == RelBlocks {
				blockedID, blockerID = tgtID, srcID
			}

			// Ancestor-descendant check (NP-CMD-REL-001).
			if AreAncestorDescendant(srcID, tgtID, rm.Reduced.Tickets) {
				return NewError(CategoryValidationError, "hierarchy_violation", "Ancestor-descendant blocking forbidden",
					fmt.Sprintf("cannot add blocking relationship between ancestor/descendant tickets %s and %s", srcID, tgtID))
			}

			desiredDir := crdt.BlockingABlockedByB
			oppositeDir := crdt.BlockingBBlockedByA
			if blockedID == pair[1] {
				desiredDir = crdt.BlockingBBlockedByA
				oppositeDir = crdt.BlockingABlockedByB
			}

			slot := rm.Reduced.BlockingSlots[pair]
			if slot.WinningEnd != nil {
				curDir := slot.WinningEnd.Payload.BlockingDirection
				if curDir == desiredDir {
					res = RelMutateResult{SourceID: srcID, Type: req.Type, TargetID: tgtID, NoOp: true}
					return nil
				}
				if curDir == oppositeDir {
					return NewError(CategoryValidationError, "opposite_blocking_active", "Opposite blocking relationship exists",
						fmt.Sprintf("%s already blocks %s; remove the opposing relationship first", blockedID, blockerID))
				}
			}

			// Local blocking cycle check over non-deleted, non-closed tickets.
			if wouldCreateBlockingCycle(rm, blockedID, blockerID) {
				return NewError(CategoryValidationError, "blocker_cycle", "Blocking cycle",
					fmt.Sprintf("adding %s blocked_by %s would create a blocking cycle", blockedID, blockerID))
			}

			if _, err := emitter.emitPairOp(pair, slotWinningParent(slot, ""), crdt.OpBlockingSet, crdt.Payload{
				BlockingDirection: desiredDir,
			}); err != nil {
				return err
			}
		}

		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		res = RelMutateResult{SourceID: srcID, Type: req.Type, TargetID: tgtID, NoOp: false}
		return nil
	})
	return res, err
}

func wouldCreateBlockingCycle(rm ReadModel, blockedID, blockerID string) bool {
	blockedT := rm.Tickets[blockedID]
	blockerT := rm.Tickets[blockerID]
	if blockedT == nil || blockerT == nil || blockedT.State == crdt.StateClosed || blockerT.State == crdt.StateClosed {
		return false
	}
	// Check if blockedID is reachable from blockerID along existing active blocked_by edges (non-closed).
	visited := map[string]bool{blockerID: true}
	queue := []string{blockerID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		tv := rm.Tickets[cur]
		if tv == nil || tv.State == crdt.StateClosed {
			continue
		}
		for _, nextBlocker := range tv.BlockedBy {
			if nextBlocker == blockedID {
				return true
			}
			if !visited[nextBlocker] {
				if nb := rm.Tickets[nextBlocker]; nb != nil && nb.State != crdt.StateClosed {
					visited[nextBlocker] = true
					queue = append(queue, nextBlocker)
				}
			}
		}
	}
	return false
}

// RelRemove removes an active relationship (NP-CMD-REL-002).
func (s *Service) RelRemove(ctx context.Context, req RelMutateRequest) (RelMutateResult, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return RelMutateResult{}, err
	}
	srcPref, srcID, err := ParseTicketID(req.Source)
	if err != nil {
		return RelMutateResult{}, err
	}
	tgtPref, tgtID, err := ParseTicketID(req.Target)
	if err != nil {
		return RelMutateResult{}, err
	}
	switch req.Type {
	case RelBlockedBy, RelBlocks, RelRelatedTo:
	default:
		return RelMutateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid relationship type",
			fmt.Sprintf("relationship type %q must be blocked_by, blocks, or related_to", req.Type))
	}
	if srcID == tgtID && srcPref == tgtPref {
		return RelMutateResult{}, NewError(CategoryValidationError, "self_relationship", "Self-relationship forbidden",
			fmt.Sprintf("ticket %s cannot have a relationship with itself", srcID))
	}

	var res RelMutateResult
	err = s.openWrite(ctx, req.Shared, []string{srcPref, tgtPref}, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		if _, ok := rm.Tickets[srcID]; !ok {
			return ticketNotFoundErr(srcID)
		}
		if _, ok := rm.Tickets[tgtID]; !ok {
			return ticketNotFoundErr(tgtID)
		}

		pair := [2]string{srcID, tgtID}
		if pair[0] > pair[1] {
			pair[0], pair[1] = pair[1], pair[0]
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)

		if req.Type == RelRelatedTo {
			slot := rm.Reduced.RelatedSlots[pair]
			if slot.WinningEnd == nil || slot.WinningEnd.Payload.RelatedState == crdt.RelatedAbsent {
				res = RelMutateResult{SourceID: srcID, Type: req.Type, TargetID: tgtID, NoOp: true}
				return nil
			}
			if _, err := emitter.emitPairOp(pair, slotWinningParent(slot, ""), crdt.OpRelatedSet, crdt.Payload{
				RelatedState: crdt.RelatedAbsent,
			}); err != nil {
				return err
			}
		} else {
			blockedID := srcID
			if req.Type == RelBlocks {
				blockedID = tgtID
			}
			desiredDir := crdt.BlockingABlockedByB
			if blockedID == pair[1] {
				desiredDir = crdt.BlockingBBlockedByA
			}
			slot := rm.Reduced.BlockingSlots[pair]
			if slot.WinningEnd == nil || slot.WinningEnd.Payload.BlockingDirection != desiredDir {
				res = RelMutateResult{SourceID: srcID, Type: req.Type, TargetID: tgtID, NoOp: true}
				return nil
			}
			if _, err := emitter.emitPairOp(pair, slotWinningParent(slot, ""), crdt.OpBlockingSet, crdt.Payload{
				BlockingDirection: crdt.BlockingNone,
			}); err != nil {
				return err
			}
		}

		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		res = RelMutateResult{SourceID: srcID, Type: req.Type, TargetID: tgtID, NoOp: false}
		return nil
	})
	return res, err
}

// RelSummary computes grouped hierarchies, blocking chains, and related clusters (NP-CMD-REL-003).
func (s *Service) RelSummary(ctx context.Context, shared SharedOptions, includeClosed bool) (RelSummaryResult, error) {
	var res RelSummaryResult
	res.IncludeClosed = includeClosed
	err := s.openRead(ctx, shared, nil, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		included := make(map[string]*TicketView)
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if includeClosed || tv.State != crdt.StateClosed {
				included[tid] = tv
			}
		}

		res.Hierarchies = buildHierarchyComponents(included, rm.Tickets)
		res.BlockingChains = buildBlockingChainComponents(included, rm.ActiveBlockedBy)
		res.RelatedClusters = buildRelatedClusters(included, rm.ActiveRelated)
		return nil
	})
	return res, err
}

func buildHierarchyComponents(included, all map[string]*TicketView) []HierarchyComponent {
	adj := make(map[string][]string)
	var edges []HierarchyEdge
	for tid, tv := range included {
		if tv.Parent == nil {
			continue
		}
		pid := *tv.Parent
		if _, inInc := included[pid]; inInc {
			adj[tid] = append(adj[tid], pid)
			adj[pid] = append(adj[pid], tid)
			edges = append(edges, HierarchyEdge{ChildID: tid, ParentID: pid, Dangling: false})
		} else if _, exists := all[pid]; !exists {
			// Genuinely dangling (deleted or unknown); omitted if parent is an excluded closed ticket.
			edges = append(edges, HierarchyEdge{ChildID: tid, ParentID: pid, Dangling: true})
		}
	}

	// Collect weakly connected components among tickets that participate in at least one included edge.
	hasEdge := make(map[string]bool)
	edgesByChild := make(map[string]HierarchyEdge)
	for _, e := range edges {
		hasEdge[e.ChildID] = true
		edgesByChild[e.ChildID] = e
		if !e.Dangling {
			hasEdge[e.ParentID] = true
		}
	}

	visited := make(map[string]bool)
	var orderedNodes []string
	for tid := range hasEdge {
		orderedNodes = append(orderedNodes, tid)
	}
	slices.Sort(orderedNodes)

	var comps []HierarchyComponent
	for _, start := range orderedNodes {
		if visited[start] {
			continue
		}
		var members []string
		queue := []string{start}
		visited[start] = true
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			members = append(members, cur)
			for _, nb := range adj[cur] {
				if !visited[nb] {
					visited[nb] = true
					queue = append(queue, nb)
				}
			}
		}
		slices.Sort(members)

		var compEdges []HierarchyEdge
		var roots []string
		hasDangling := false
		for _, m := range members {
			if e, ok := edgesByChild[m]; ok {
				compEdges = append(compEdges, e)
				if e.Dangling {
					hasDangling = true
					roots = append(roots, m)
				}
			} else {
				roots = append(roots, m)
			}
		}
		slices.Sort(roots)
		slices.SortFunc(compEdges, func(a, b HierarchyEdge) int {
			if c := strings.Compare(a.ChildID, b.ChildID); c != 0 {
				return c
			}
			return strings.Compare(a.ParentID, b.ParentID)
		})

		comps = append(comps, HierarchyComponent{
			RootIDs:           roots,
			MemberIDs:         members,
			Edges:             compEdges,
			HasCycle:          hasDirectedCycleInComponent(members, compEdges),
			HasDanglingParent: hasDangling,
		})
	}
	slices.SortFunc(comps, func(a, b HierarchyComponent) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return comps
}

func hasDirectedCycleInComponent(members []string, edges []HierarchyEdge) bool {
	next := make(map[string]string, len(edges))
	for _, e := range edges {
		if !e.Dangling {
			next[e.ChildID] = e.ParentID
		}
	}
	state := make(map[string]uint8, len(members))
	for _, m := range members {
		if state[m] != 0 {
			continue
		}
		var path []string
		cur := m
		for cur != "" {
			if state[cur] == 2 {
				break
			}
			if state[cur] == 1 {
				return true
			}
			state[cur] = 1
			path = append(path, cur)
			cur = next[cur]
		}
		for _, id := range path {
			state[id] = 2
		}
	}
	return false
}

func buildBlockingChainComponents(included map[string]*TicketView, activeBlockedBy [][2]string) []BlockingChainComponent {
	adj := make(map[string][]string)
	dirAdj := make(map[string][]string)
	var edges []BlockingEdge
	hasEdge := make(map[string]bool)

	for _, e := range activeBlockedBy {
		if included[e[0]] == nil || included[e[1]] == nil {
			continue
		}
		hasEdge[e[0]] = true
		hasEdge[e[1]] = true
		adj[e[0]] = append(adj[e[0]], e[1])
		adj[e[1]] = append(adj[e[1]], e[0])
		dirAdj[e[0]] = append(dirAdj[e[0]], e[1])
		edges = append(edges, BlockingEdge{BlockedID: e[0], BlockerID: e[1]})
	}

	var nodes []string
	for id := range hasEdge {
		nodes = append(nodes, id)
	}
	slices.Sort(nodes)

	visited := make(map[string]bool)
	var comps []BlockingChainComponent
	for _, start := range nodes {
		if visited[start] {
			continue
		}
		var members []string
		queue := []string{start}
		visited[start] = true
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			members = append(members, cur)
			for _, nb := range adj[cur] {
				if !visited[nb] {
					visited[nb] = true
					queue = append(queue, nb)
				}
			}
		}
		slices.Sort(members)

		memberSet := make(map[string]bool, len(members))
		for _, m := range members {
			memberSet[m] = true
		}
		var compEdges []BlockingEdge
		for _, e := range edges {
			if memberSet[e.BlockedID] {
				compEdges = append(compEdges, e)
			}
		}
		slices.SortFunc(compEdges, func(a, b BlockingEdge) int {
			if c := strings.Compare(a.BlockedID, b.BlockedID); c != 0 {
				return c
			}
			return strings.Compare(a.BlockerID, b.BlockerID)
		})

		comps = append(comps, BlockingChainComponent{
			MemberIDs:    members,
			Edges:        compEdges,
			BlockerCycle: hasDirectedCycleAdj(members, dirAdj),
		})
	}
	slices.SortFunc(comps, func(a, b BlockingChainComponent) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return comps
}

func hasDirectedCycleAdj(nodes []string, adj map[string][]string) bool {
	state := make(map[string]uint8, len(nodes))
	var dfs func(u string) bool
	dfs = func(u string) bool {
		state[u] = 1
		for _, v := range adj[u] {
			if state[v] == 1 {
				return true
			}
			if state[v] == 0 && dfs(v) {
				return true
			}
		}
		state[u] = 2
		return false
	}
	for _, n := range nodes {
		if state[n] == 0 && dfs(n) {
			return true
		}
	}
	return false
}

func buildRelatedClusters(included map[string]*TicketView, activeRelated [][2]string) []RelatedCluster {
	adj := make(map[string][]string)
	hasEdge := make(map[string]bool)
	for _, pair := range activeRelated {
		if included[pair[0]] == nil || included[pair[1]] == nil {
			continue
		}
		hasEdge[pair[0]] = true
		hasEdge[pair[1]] = true
		adj[pair[0]] = append(adj[pair[0]], pair[1])
		adj[pair[1]] = append(adj[pair[1]], pair[0])
	}

	var nodes []string
	for id := range hasEdge {
		nodes = append(nodes, id)
	}
	slices.Sort(nodes)

	visited := make(map[string]bool)
	var clusters []RelatedCluster
	for _, start := range nodes {
		if visited[start] {
			continue
		}
		var members []string
		queue := []string{start}
		visited[start] = true
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			members = append(members, cur)
			for _, nb := range adj[cur] {
				if !visited[nb] {
					visited[nb] = true
					queue = append(queue, nb)
				}
			}
		}
		slices.Sort(members)
		clusters = append(clusters, RelatedCluster{MemberIDs: members})
	}
	slices.SortFunc(clusters, func(a, b RelatedCluster) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return clusters
}

// RelGraph returns the active relationship graph (NP-CMD-REL-004).
func (s *Service) RelGraph(ctx context.Context, shared SharedOptions, includeClosed bool) (RelGraphResult, error) {
	var res RelGraphResult
	res.IncludeClosed = includeClosed
	err := s.openRead(ctx, shared, nil, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		included := make(map[string]*TicketView)
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if includeClosed || tv.State != crdt.StateClosed {
				included[tid] = tv
				res.Nodes = append(res.Nodes, tv)
			}
		}

		for _, tv := range res.Nodes {
			if tv.Parent == nil {
				continue
			}
			pid := *tv.Parent
			if _, ok := included[pid]; ok {
				res.Edges = append(res.Edges, GraphEdge{EdgeType: "parent", SourceID: tv.TicketID, TargetID: pid, Dangling: false})
			} else if _, exists := rm.Tickets[pid]; !exists {
				res.Edges = append(res.Edges, GraphEdge{EdgeType: "parent", SourceID: tv.TicketID, TargetID: pid, Dangling: true})
			}
		}
		for _, e := range rm.ActiveBlockedBy {
			if included[e[0]] != nil && included[e[1]] != nil {
				res.Edges = append(res.Edges, GraphEdge{EdgeType: "blocked_by", SourceID: e[0], TargetID: e[1], Dangling: false})
			}
		}
		for _, pair := range rm.ActiveRelated {
			if included[pair[0]] != nil && included[pair[1]] != nil {
				res.Edges = append(res.Edges, GraphEdge{EdgeType: "related_to", SourceID: pair[0], TargetID: pair[1], Dangling: false})
			}
		}

		slices.SortFunc(res.Edges, func(a, b GraphEdge) int {
			if c := strings.Compare(a.EdgeType, b.EdgeType); c != 0 {
				return c
			}
			if c := strings.Compare(a.SourceID, b.SourceID); c != 0 {
				return c
			}
			return strings.Compare(a.TargetID, b.TargetID)
		})
		return nil
	})
	return res, err
}

// RelTree constructs the cycle-safe focused hierarchy tree around ticketID (NP-CMD-REL-005..008).
func (s *Service) RelTree(ctx context.Context, shared SharedOptions, rawTicketID string, expand ExpandMode) (RelTreeResult, error) {
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return RelTreeResult{}, err
	}
	if expand == "" {
		expand = ExpandTarget
	}
	switch expand {
	case ExpandTarget, ExpandSiblings, ExpandAll:
	default:
		return RelTreeResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --expand mode",
			fmt.Sprintf("--expand must be target, siblings, or all, got %q", expand))
	}

	var res RelTreeResult
	err = s.openRead(ctx, shared, []string{pref}, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		if _, ok := rm.Tickets[tid]; !ok {
			return ticketNotFoundErr(tid)
		}

		// Walk upward to resolve root, dangling_parent_id, and cycle_detected (NP-CMD-REL-006).
		var pathRev []string
		seen := make(map[string]bool)
		curID := tid
		var danglingParent *string
		var cycleDetected bool
		var cycleParentID string

		for {
			seen[curID] = true
			pathRev = append(pathRev, curID)
			curTV := rm.Tickets[curID]
			if curTV.Parent == nil {
				break
			}
			pid := *curTV.Parent
			if seen[pid] {
				cycleDetected = true
				cycleParentID = pid
				break
			}
			if _, ok := rm.Tickets[pid]; !ok {
				danglingParent = new(pid)
				break
			}
			curID = pid
		}

		path := slices.Clone(pathRev)
		slices.Reverse(path) // path[0] is root, path[len-1] is tid
		pathSet := make(map[string]bool, len(path))
		for _, id := range path {
			pathSet[id] = true
		}

		var focusedParentID string
		if len(path) >= 2 {
			focusedParentID = path[len(path)-2]
		}

		var buildNode func(nodeID string, expandChildren bool, branchSeen map[string]bool) *TreeNode
		buildNode = func(nodeID string, expandChildren bool, branchSeen map[string]bool) *TreeNode {
			tv := rm.Tickets[nodeID]
			node := &TreeNode{
				TicketID:   tv.TicketID,
				Title:      tv.Title,
				Priority:   tv.Priority,
				State:      tv.State,
				Ready:      tv.Ready,
				Claimed:    tv.Claimed,
				ChildCount: tv.ChildCount,
				Focused:    nodeID == tid,
				Expanded:   expandChildren,
				Children:   []*TreeNode{},
			}
			if !expandChildren {
				return node
			}

			childTVs := make([]*TicketView, 0, len(tv.Children))
			for _, cid := range tv.Children {
				if pathSet[cid] && !isNextOnPath(path, nodeID, cid) {
					continue
				}
				if branchSeen[cid] {
					continue
				}
				childTVs = append(childTVs, rm.Tickets[cid])
			}
			SortTickets(childTVs, nil) // Default ticket order (NP-ORDERING-001).

			nextSeen := mapsCloneBool(branchSeen)
			nextSeen[nodeID] = true

			for _, ctv := range childTVs {
				cid := ctv.TicketID
				childExpand := false
				switch {
				case cid == tid:
					childExpand = true
				case pathSet[cid]:
					childExpand = true
				case pathSet[nodeID] && nodeID == tid:
					// Descendants of focused ticket are always expanded.
					childExpand = true
				case !pathSet[nodeID]:
					// Inside an already-expanded subtree (focused descendants or expanded siblings).
					childExpand = true
				case expand == ExpandAll:
					childExpand = true
				case expand == ExpandSiblings && nodeID == focusedParentID:
					childExpand = true
				}
				node.Children = append(node.Children, buildNode(cid, childExpand, nextSeen))
			}
			return node
		}

		rootNode := buildNode(path[0], true, map[string]bool{})
		res = RelTreeResult{
			Root:             rootNode,
			FocusedID:        tid,
			DanglingParentID: danglingParent,
			CycleDetected:    cycleDetected,
			CycleParentID:    cycleParentID,
			Expand:           expand,
		}
		return nil
	})
	return res, err
}

func isNextOnPath(path []string, parentID, childID string) bool {
	for i := range len(path) - 1 {
		if path[i] == parentID && path[i+1] == childID {
			return true
		}
	}
	return false
}
