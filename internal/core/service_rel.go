package core

import (
	"context"
	"fmt"
	"maps"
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
	err = s.openWrite(ctx, req.Shared, []string{srcPref, tgtPref}, func(w WriteSession) error {
		info := w.Metadata()
		tickets, err := w.GetTickets([]string{srcID, tgtID})
		if err != nil {
			return err
		}
		if _, ok := tickets[srcID]; !ok {
			return ticketNotFoundErr(srcID)
		}
		if _, ok := tickets[tgtID]; !ok {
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

		reduced, err := reduceScopedTickets(w, []string{srcID, tgtID}, false)
		if err != nil {
			return err
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)

		if req.Type == RelRelatedTo {
			slot := reduced.RelatedSlots[pair]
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
			ancestorMap, err := w.LoadAncestors([]string{srcID, tgtID})
			if err != nil {
				return err
			}
			if areStoredAncestorDescendant(srcID, tgtID, ancestorMap) {
				return NewError(CategoryValidationError, "hierarchy_violation", "Ancestor-descendant blocking forbidden",
					fmt.Sprintf("cannot add blocking relationship between ancestor/descendant tickets %s and %s", srcID, tgtID))
			}

			desiredDir := crdt.BlockingABlockedByB
			oppositeDir := crdt.BlockingBBlockedByA
			if blockedID == pair[1] {
				desiredDir = crdt.BlockingBBlockedByA
				oppositeDir = crdt.BlockingABlockedByB
			}

			slot := reduced.BlockingSlots[pair]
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

			// Local blocking cycle check over non-deleted, non-closed tickets via bounded BFS.
			cyclic, err := wouldCreateScopedBlockingCycle(w, tickets[blockedID], tickets[blockerID])
			if err != nil {
				return err
			}
			if cyclic {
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

func wouldCreateScopedBlockingCycle(r ReadSession, blockedT, blockerT StoredTicket) (bool, error) {
	if blockedT.State == crdt.StateClosed || blockerT.State == crdt.StateClosed {
		return false, nil
	}
	blockedID := blockedT.TicketID
	visited := map[string]bool{blockerT.TicketID: true}
	frontier := []string{blockerT.TicketID}

	for len(frontier) > 0 {
		rels, err := r.LoadRelationships(frontier)
		if err != nil {
			return false, err
		}
		var nextUnseen []string
		unseenSet := make(map[string]bool)
		for _, cur := range frontier {
			for _, nextBlocker := range rels[cur].BlockedBy {
				if nextBlocker == blockedID {
					return true, nil
				}
				if !visited[nextBlocker] && !unseenSet[nextBlocker] {
					unseenSet[nextBlocker] = true
					nextUnseen = append(nextUnseen, nextBlocker)
				}
			}
		}
		if len(nextUnseen) == 0 {
			break
		}
		nextTickets, err := r.GetTickets(nextUnseen)
		if err != nil {
			return false, err
		}
		frontier = frontier[:0]
		for _, id := range nextUnseen {
			visited[id] = true
			if st, ok := nextTickets[id]; ok && st.State != crdt.StateClosed {
				frontier = append(frontier, id)
			}
		}
	}
	return false, nil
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
	err = s.openWrite(ctx, req.Shared, []string{srcPref, tgtPref}, func(w WriteSession) error {
		info := w.Metadata()
		tickets, err := w.GetTickets([]string{srcID, tgtID})
		if err != nil {
			return err
		}
		if _, ok := tickets[srcID]; !ok {
			return ticketNotFoundErr(srcID)
		}
		if _, ok := tickets[tgtID]; !ok {
			return ticketNotFoundErr(tgtID)
		}

		pair := [2]string{srcID, tgtID}
		if pair[0] > pair[1] {
			pair[0], pair[1] = pair[1], pair[0]
		}

		reduced, err := reduceScopedTickets(w, []string{srcID, tgtID}, false)
		if err != nil {
			return err
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)

		if req.Type == RelRelatedTo {
			slot := reduced.RelatedSlots[pair]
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
			slot := reduced.BlockingSlots[pair]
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

// loadRelationshipGraph loads the tickets and relationships that a view of the workspace's
// graph needs. With includeClosed, that is every ticket. Otherwise, it is every open and
// deferred ticket, the relationships of those tickets, and the closed tickets that they name
// as a parent or in a relationship, so that closed history stays unread.
func loadRelationshipGraph(r ReadSession, includeClosed bool) (ActiveGraph, error) {
	if includeClosed {
		return r.LoadActiveGraph()
	}

	unclosed, err := r.QueryTickets(TicketQuery{States: []crdt.State{crdt.StateOpen, crdt.StateDeferred}})
	if err != nil {
		return ActiveGraph{}, err
	}
	graph := ActiveGraph{Tickets: make(map[string]StoredTicket, len(unclosed))}
	unclosedIDs := make([]string, 0, len(unclosed))
	for _, st := range unclosed {
		graph.Tickets[st.TicketID] = st
		unclosedIDs = append(unclosedIDs, st.TicketID)
	}
	relationships, err := r.LoadRelationships(unclosedIDs)
	if err != nil {
		return ActiveGraph{}, err
	}

	named := make(map[string]bool)
	blockedBy := make(map[[2]string]bool)
	related := make(map[[2]string]bool)
	for _, st := range unclosed {
		if st.Parent != nil {
			named[*st.Parent] = true
		}
		for _, blockerID := range relationships[st.TicketID].BlockedBy {
			named[blockerID] = true
			blockedBy[[2]string{st.TicketID, blockerID}] = true
		}
		for _, blockedID := range relationships[st.TicketID].Blocks {
			named[blockedID] = true
			blockedBy[[2]string{blockedID, st.TicketID}] = true
		}
		for _, peerID := range relationships[st.TicketID].RelatedTo {
			named[peerID] = true
			related[[2]string{min(st.TicketID, peerID), max(st.TicketID, peerID)}] = true
		}
	}
	graph.BlockedBy = sortedEdges(blockedBy)
	graph.Related = sortedEdges(related)

	for id := range graph.Tickets {
		delete(named, id)
	}
	namedTickets, err := r.GetTickets(sortedKeys(named))
	if err != nil {
		return ActiveGraph{}, err
	}
	maps.Copy(graph.Tickets, namedTickets)
	return graph, nil
}

// relationshipsByTicket returns the relationships of graph grouped by ticket, with sorted peers.
func relationshipsByTicket(graph ActiveGraph) map[string]TicketRelationships {
	byTicket := make(map[string]TicketRelationships)
	for _, edge := range graph.BlockedBy {
		blockedID, blockerID := edge[0], edge[1]

		ofBlocked := byTicket[blockedID]
		ofBlocked.BlockedBy = append(ofBlocked.BlockedBy, blockerID)
		byTicket[blockedID] = ofBlocked

		ofBlocker := byTicket[blockerID]
		ofBlocker.Blocks = append(ofBlocker.Blocks, blockedID)
		byTicket[blockerID] = ofBlocker
	}
	for _, pair := range graph.Related {
		firstID, secondID := pair[0], pair[1]

		ofFirst := byTicket[firstID]
		ofFirst.RelatedTo = append(ofFirst.RelatedTo, secondID)
		byTicket[firstID] = ofFirst

		ofSecond := byTicket[secondID]
		ofSecond.RelatedTo = append(ofSecond.RelatedTo, firstID)
		byTicket[secondID] = ofSecond
	}
	for _, peers := range byTicket {
		slices.Sort(peers.BlockedBy)
		slices.Sort(peers.Blocks)
		slices.Sort(peers.RelatedTo)
	}
	return byTicket
}

func sortedEdges(edges map[[2]string]bool) [][2]string {
	return slices.SortedFunc(maps.Keys(edges), func(a, b [2]string) int {
		return slices.Compare(a[:], b[:])
	})
}

// addDescendants adds the descendants that the children and readiness of the graph's open
// and deferred tickets depend on: all of them for an open ticket, and direct children for a
// deferred one.
func addDescendants(r ReadSession, graph ActiveGraph) error {
	var openIDs, deferredIDs []string
	for id, st := range graph.Tickets {
		switch st.State {
		case crdt.StateOpen:
			openIDs = append(openIDs, id)
		case crdt.StateDeferred:
			deferredIDs = append(deferredIDs, id)
		case crdt.StateClosed:
		}
	}
	descendants, err := r.LoadSubtrees(openIDs, 0)
	if err != nil {
		return err
	}
	children, err := r.LoadSubtrees(deferredIDs, 1)
	if err != nil {
		return err
	}
	maps.Copy(graph.Tickets, descendants)
	maps.Copy(graph.Tickets, children)
	return nil
}

// RelSummary computes grouped hierarchies, blocking chains, and related clusters (NP-CMD-REL-003).
func (s *Service) RelSummary(ctx context.Context, shared SharedOptions, includeClosed bool) (RelSummaryResult, error) {
	res := RelSummaryResult{IncludeClosed: includeClosed}
	err := s.openRead(ctx, shared, nil, func(r ReadSession) error {
		graph, err := loadRelationshipGraph(r, includeClosed)
		if err != nil {
			return err
		}
		all := make(map[string]*TicketView, len(graph.Tickets))
		included := make(map[string]*TicketView, len(graph.Tickets))
		for tid, st := range graph.Tickets {
			var parentCopy *string
			if st.Parent != nil {
				parentCopy = new(*st.Parent)
			}
			tv := &TicketView{
				TicketID: st.TicketID,
				State:    st.State,
				Parent:   parentCopy,
			}
			all[tid] = tv
			if includeClosed || tv.State != crdt.StateClosed {
				included[tid] = tv
			}
		}

		res.Hierarchies = buildHierarchyComponents(included, all)
		res.BlockingChains = buildBlockingChainComponents(included, graph.BlockedBy)
		res.RelatedClusters = buildRelatedClusters(included, graph.Related)
		return nil
	})
	if err != nil {
		return RelSummaryResult{}, err
	}
	return res, nil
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
	res := RelGraphResult{IncludeClosed: includeClosed}
	err := s.openRead(ctx, shared, nil, func(r ReadSession) error {
		graph, err := loadRelationshipGraph(r, includeClosed)
		if err != nil {
			return err
		}
		if !includeClosed {
			if err := addDescendants(r, graph); err != nil {
				return err
			}
		}
		claims, err := r.ListClaims()
		if err != nil {
			return err
		}
		claimMap := make(map[string]ClaimRecord, len(claims))
		for _, cl := range claims {
			claimMap[cl.TicketID] = cl
		}

		rows := &storedRows{
			tickets:       graph.Tickets,
			relationships: relationshipsByTicket(graph),
			claims:        claimMap,
		}
		childrenByParent := rows.childrenByParent()
		viewOptions := hydrateOptions{
			includeRelationships: true,
			includeChildren:      true,
			includeClaims:        true,
			includeReadiness:     true,
		}
		orderedIDs := slices.Sorted(maps.Keys(graph.Tickets))
		included := make(map[string]*TicketView, len(graph.Tickets))
		for _, tid := range orderedIDs {
			st := graph.Tickets[tid]
			if !includeClosed && st.State == crdt.StateClosed {
				continue
			}
			tv := rows.view(st, childrenByParent, viewOptions)
			included[tid] = tv
			res.Nodes = append(res.Nodes, tv)
		}

		for _, tv := range res.Nodes {
			if tv.Parent == nil {
				continue
			}
			pid := *tv.Parent
			if _, ok := included[pid]; ok {
				res.Edges = append(res.Edges, GraphEdge{EdgeType: "parent", SourceID: tv.TicketID, TargetID: pid, Dangling: false})
			} else if _, exists := graph.Tickets[pid]; !exists {
				res.Edges = append(res.Edges, GraphEdge{EdgeType: "parent", SourceID: tv.TicketID, TargetID: pid, Dangling: true})
			}
		}
		for _, e := range graph.BlockedBy {
			if included[e[0]] != nil && included[e[1]] != nil {
				res.Edges = append(res.Edges, GraphEdge{EdgeType: "blocked_by", SourceID: e[0], TargetID: e[1], Dangling: false})
			}
		}
		for _, pair := range graph.Related {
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
	if err != nil {
		return RelGraphResult{}, err
	}
	return res, nil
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
	err = s.openRead(ctx, shared, []string{pref}, func(r ReadSession) error {
		ancestors, err := r.LoadAncestors([]string{tid})
		if err != nil {
			return err
		}
		if _, ok := ancestors[tid]; !ok {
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
			curST := ancestors[curID]
			if curST.Parent == nil {
				break
			}
			pid := *curST.Parent
			if seen[pid] {
				cycleDetected = true
				cycleParentID = pid
				break
			}
			if _, ok := ancestors[pid]; !ok {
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

		treeTickets := make(map[string]StoredTicket, len(ancestors))
		for id, st := range ancestors {
			treeTickets[id] = st
		}

		switch expand {
		case ExpandAll:
			sub, err := r.LoadSubtrees([]string{path[0]}, 0)
			if err != nil {
				return err
			}
			for id, st := range sub {
				treeTickets[id] = st
			}
		case ExpandSiblings:
			expandedRoots := []string{tid}
			if focusedParentID != "" {
				expandedRoots = []string{focusedParentID}
			}
			sub, err := r.LoadSubtrees(expandedRoots, 0)
			if err != nil {
				return err
			}
			for id, st := range sub {
				treeTickets[id] = st
			}
			pathKids, err := r.LoadSubtrees(path, 1)
			if err != nil {
				return err
			}
			for id, st := range pathKids {
				treeTickets[id] = st
			}
		case ExpandTarget:
			sub, err := r.LoadSubtrees([]string{tid}, 0)
			if err != nil {
				return err
			}
			for id, st := range sub {
				treeTickets[id] = st
			}
			pathKids, err := r.LoadSubtrees(path, 1)
			if err != nil {
				return err
			}
			for id, st := range pathKids {
				treeTickets[id] = st
			}
		}

		ticketList := make([]StoredTicket, 0, len(treeTickets))
		for _, st := range treeTickets {
			ticketList = append(ticketList, st)
		}
		views, err := hydrateTicketViews(r, ticketList, hydrateOptions{
			includeChildren:  true,
			includeClaims:    true,
			includeReadiness: true,
		})
		if err != nil {
			return err
		}

		var buildNode func(nodeID string, expandChildren bool, branchSeen map[string]bool) *TreeNode
		buildNode = func(nodeID string, expandChildren bool, branchSeen map[string]bool) *TreeNode {
			tv := views[nodeID]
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
				if ctv, ok := views[cid]; ok {
					childTVs = append(childTVs, ctv)
				}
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
