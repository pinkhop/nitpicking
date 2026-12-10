// Package hierarchy implements cycle-safe parent-child traversals, depth
// calculation, simultaneous leaf-only readiness evaluation, graph/tree builders,
// and structural anomaly detection over non-deleted tickets.
package hierarchy

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// TicketNode is the lightweight non-deleted ticket projection used for
// hierarchy, readiness, and graph calculations.
type TicketNode struct {
	ID        string
	Title     string
	Priority  nitpicking.Priority
	State     nitpicking.State
	Parent    *string
	Claimed   bool
	BlockedBy []string
	RelatedTo []string
}

// CompareTicketOrder orders tickets by Priority (P0..P4) and canonical TicketID
// ascending (CORE-QUERY-002, CORE-CLAIM-004).
func CompareTicketOrder(a, b TicketNode) int {
	return cmp.Or(
		cmp.Compare(a.Priority.Rank(), b.Priority.Rank()),
		strings.Compare(a.ID, b.ID),
	)
}

// ChildrenMap maps each non-deleted parent ID to its direct non-deleted child IDs
// ordered by CompareTicketOrder.
func ChildrenMap(nodes map[string]TicketNode) map[string][]string {
	children := make(map[string][]string)
	for id, node := range nodes {
		if node.Parent == nil {
			continue
		}
		parentID := *node.Parent
		if _, exists := nodes[parentID]; !exists {
			continue
		}
		children[parentID] = append(children[parentID], id)
	}
	for parentID, ids := range children {
		slices.SortFunc(ids, func(a, b string) int {
			return CompareTicketOrder(nodes[a], nodes[b])
		})
		children[parentID] = ids
	}
	return children
}

// Ancestors walks upward from id strictly over non-deleted tickets using visited={id}.
// It returns nearest-first ancestor IDs, plus danglingParentID or cycleTargetID if terminated abnormally.
func Ancestors(nodes map[string]TicketNode, id string) (chain []string, danglingParentID, cycleTargetID string) {
	visited := map[string]struct{}{id: {}}
	currID := id
	for {
		node, ok := nodes[currID]
		if !ok || node.Parent == nil {
			return chain, "", ""
		}
		parentID := *node.Parent
		if _, seen := visited[parentID]; seen {
			return chain, "", parentID
		}
		if _, exists := nodes[parentID]; !exists {
			return chain, parentID, ""
		}
		visited[parentID] = struct{}{}
		chain = append(chain, parentID)
		currID = parentID
	}
}

// Descendants returns all non-deleted descendants of id sorted by canonical ID ascending.
func Descendants(nodes map[string]TicketNode, id string) []string {
	children := ChildrenMap(nodes)
	visited := map[string]struct{}{id: {}}
	queue := slices.Clone(children[id])
	var result []string
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		if _, seen := visited[curr]; seen {
			continue
		}
		visited[curr] = struct{}{}
		result = append(result, curr)
		for _, child := range children[curr] {
			if _, seen := visited[child]; !seen {
				queue = append(queue, child)
			}
		}
	}
	slices.Sort(result)
	return result
}

// SubtreeHeight returns the cycle-safe height of id's non-deleted subtree (1 for a leaf).
func SubtreeHeight(nodes map[string]TicketNode, id string) int {
	children := ChildrenMap(nodes)
	visited := map[string]struct{}{id: {}}
	return subtreeHeightRec(children, id, visited)
}

func subtreeHeightRec(children map[string][]string, id string, visited map[string]struct{}) int {
	maxChild := 0
	for _, child := range children[id] {
		if _, seen := visited[child]; seen {
			continue
		}
		visited[child] = struct{}{}
		h := subtreeHeightRec(children, child, visited)
		if h > maxChild {
			maxChild = h
		}
	}
	return 1 + maxChild
}

// Depth returns (depth, true) iff id is anchored to a non-deleted root (root=1).
// Tickets with a dangling parent or parent cycle have undefined depth (0, false) (CORE-HIER-003).
func Depth(nodes map[string]TicketNode, id string) (int, bool) {
	chain, dangling, cycle := Ancestors(nodes, id)
	if dangling != "" || cycle != "" {
		return 0, false
	}
	return 1 + len(chain), true
}

func hasUnresolvedDirectBlocker(nodes map[string]TicketNode, node TicketNode) bool {
	for _, blockerID := range node.BlockedBy {
		blocker, ok := nodes[blockerID]
		if !ok {
			continue
		}
		if blocker.State == nitpicking.StateOpen || blocker.State == nitpicking.StateDeferred {
			return true
		}
	}
	return false
}

// EvaluateReadiness computes (ready, reasons_not_ready) in canonical order without masking (CORE-READY-001..005).
func EvaluateReadiness(nodes map[string]TicketNode, id string) (bool, []nitpicking.ReasonNotReady) {
	node, ok := nodes[id]
	if !ok {
		return false, []nitpicking.ReasonNotReady{}
	}
	switch node.State {
	case nitpicking.StateDeferred:
		return false, []nitpicking.ReasonNotReady{nitpicking.ReasonDeferred}
	case nitpicking.StateClosed:
		return false, []nitpicking.ReasonNotReady{nitpicking.ReasonClosed}
	case nitpicking.StateOpen:
	}

	reasons := make([]nitpicking.ReasonNotReady, 0, 4)
	if node.Claimed {
		reasons = append(reasons, nitpicking.ReasonClaimed)
	}
	if hasUnresolvedDirectBlocker(nodes, node) {
		reasons = append(reasons, nitpicking.ReasonBlocked)
	}

	// Walk upward once to check open-ancestor blockers and nearest non-open/missing/cyclic ancestor.
	ancestorBlocked := false
	var nearestNonOpen nitpicking.ReasonNotReady
	visited := map[string]struct{}{id: {}}
	curr := node
	for curr.Parent != nil {
		parentID := *curr.Parent
		if _, seen := visited[parentID]; seen {
			nearestNonOpen = nitpicking.ReasonAncestorCycle
			break
		}
		parentNode, exists := nodes[parentID]
		if !exists {
			nearestNonOpen = nitpicking.ReasonAncestorMissing
			break
		}
		if parentNode.State == nitpicking.StateClosed {
			nearestNonOpen = nitpicking.ReasonAncestorClosed
			break
		}
		if parentNode.State == nitpicking.StateDeferred {
			nearestNonOpen = nitpicking.ReasonAncestorDeferred
			break
		}
		if hasUnresolvedDirectBlocker(nodes, parentNode) {
			ancestorBlocked = true
		}
		visited[parentID] = struct{}{}
		curr = parentNode
	}

	if ancestorBlocked {
		reasons = append(reasons, nitpicking.ReasonAncestorBlocked)
	}
	if nearestNonOpen != "" {
		reasons = append(reasons, nearestNonOpen)
	}

	desc := Descendants(nodes, id)
	if len(desc) > 0 {
		hasOpen := false
		hasDeferred := false
		allClosed := true
		for _, dID := range desc {
			switch nodes[dID].State {
			case nitpicking.StateOpen:
				hasOpen = true
				allClosed = false
			case nitpicking.StateDeferred:
				hasDeferred = true
				allClosed = false
			case nitpicking.StateClosed:
			}
		}
		if hasOpen {
			reasons = append(reasons, nitpicking.ReasonDescendantsOpen)
		}
		if hasDeferred {
			reasons = append(reasons, nitpicking.ReasonDescendantsDeferred)
		}
		if allClosed {
			reasons = append(reasons, nitpicking.ReasonDescendantsClosed)
		}
	}

	return len(reasons) == 0, reasons
}

// DirectAndInheritedBlockers computes sorted deduplicated direct and open-ancestor inherited
// unresolved blocker IDs for an open ticket (CORE-QUERY-004).
func DirectAndInheritedBlockers(nodes map[string]TicketNode, id string) (direct, inherited []string) {
	node, ok := nodes[id]
	if !ok {
		return nil, nil
	}
	directSet := make(map[string]struct{})
	for _, bID := range node.BlockedBy {
		if b, exists := nodes[bID]; exists && (b.State == nitpicking.StateOpen || b.State == nitpicking.StateDeferred) {
			directSet[bID] = struct{}{}
		}
	}

	inheritedSet := make(map[string]struct{})
	visited := map[string]struct{}{id: {}}
	curr := node
	for curr.Parent != nil {
		parentID := *curr.Parent
		if _, seen := visited[parentID]; seen {
			break
		}
		parentNode, exists := nodes[parentID]
		if !exists || parentNode.State != nitpicking.StateOpen {
			break
		}
		for _, bID := range parentNode.BlockedBy {
			if b, ok := nodes[bID]; ok && (b.State == nitpicking.StateOpen || b.State == nitpicking.StateDeferred) {
				if _, isDirect := directSet[bID]; !isDirect {
					inheritedSet[bID] = struct{}{}
				}
			}
		}
		visited[parentID] = struct{}{}
		curr = parentNode
	}

	direct = slices.Sorted(maps.Keys(directSet))
	inherited = slices.Sorted(maps.Keys(inheritedSet))
	return direct, inherited
}

// DetectDanglingParents returns sorted IDs of non-deleted tickets whose parent is missing/deleted.
func DetectDanglingParents(nodes map[string]TicketNode) []string {
	var out []string
	for id, node := range nodes {
		if node.Parent != nil {
			if _, ok := nodes[*node.Parent]; !ok {
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return out
}

// DetectParentCycles returns each disjoint parent cycle (strictly cycle members, sorted ascending),
// ordered by first member ID ascending (CORE-DIAG-001, CORE-CRDT-010).
func DetectParentCycles(nodes map[string]TicketNode) [][]string {
	seenCycles := make(map[string]struct{})
	var cycles [][]string

	sortedIDs := slices.Sorted(maps.Keys(nodes))
	for _, startID := range sortedIDs {
		indexInPath := make(map[string]int)
		var path []string
		currID := startID
		for {
			node, ok := nodes[currID]
			if !ok {
				break
			}
			if idx, seen := indexInPath[currID]; seen {
				cycle := slices.Clone(path[idx:])
				slices.Sort(cycle)
				key := strings.Join(cycle, ",")
				if _, dup := seenCycles[key]; !dup {
					seenCycles[key] = struct{}{}
					cycles = append(cycles, cycle)
				}
				break
			}
			indexInPath[currID] = len(path)
			path = append(path, currID)
			if node.Parent == nil {
				break
			}
			currID = *node.Parent
		}
	}

	slices.SortFunc(cycles, func(a, b []string) int {
		return strings.Compare(a[0], b[0])
	})
	return cycles
}

// DetectDepthExceeded returns sorted IDs of non-deleted tickets with defined depth > maxDepth (CORE-HIER-003).
func DetectDepthExceeded(nodes map[string]TicketNode, maxDepth int) []string {
	var out []string
	for id := range nodes {
		if d, ok := Depth(nodes, id); ok && d > maxDepth {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// DetectBlockerCycles runs Tarjan's SCC algorithm over active blocked_by edges
// and returns non-trivial SCCs (len >= 2) sorted by first member ID.
func DetectBlockerCycles(nodes map[string]TicketNode, excludeClosed bool) [][]string {
	index := 0
	indices := make(map[string]int, len(nodes))
	lowlink := make(map[string]int, len(nodes))
	onStack := make(map[string]bool, len(nodes))
	var stack []string
	var sccs [][]string

	var strongConnect func(v string)
	strongConnect = func(v string) {
		indices[v] = index
		lowlink[v] = index
		index++
		stack = append(stack, v)
		onStack[v] = true

		for _, w := range nodes[v].BlockedBy {
			wNode, ok := nodes[w]
			if !ok {
				continue
			}
			if excludeClosed && wNode.State == nitpicking.StateClosed {
				continue
			}
			if _, visited := indices[w]; !visited {
				strongConnect(w)
				if lowlink[w] < lowlink[v] {
					lowlink[v] = lowlink[w]
				}
			} else if onStack[w] {
				if indices[w] < lowlink[v] {
					lowlink[v] = indices[w]
				}
			}
		}

		if lowlink[v] == indices[v] {
			var scc []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				scc = append(scc, w)
				if w == v {
					break
				}
			}
			if len(scc) >= 2 {
				slices.Sort(scc)
				sccs = append(sccs, scc)
			}
		}
	}

	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		if excludeClosed && nodes[id].State == nitpicking.StateClosed {
			continue
		}
		if _, visited := indices[id]; !visited {
			strongConnect(id)
		}
	}

	slices.SortFunc(sccs, func(a, b []string) int {
		return strings.Compare(a[0], b[0])
	})
	return sccs
}

// DetectStructuralAnomalies computes all post-merge structural anomalies in canonical order (CORE-CRDT-010).
func DetectStructuralAnomalies(nodes map[string]TicketNode) []nitpicking.StructuralAnomaly {
	var anomalies []nitpicking.StructuralAnomaly
	for _, cycle := range DetectParentCycles(nodes) {
		anomalies = append(anomalies, nitpicking.StructuralAnomaly{
			Type:      nitpicking.AnomalyParentCycle,
			TicketIDs: cycle,
		})
	}
	if exceeded := DetectDepthExceeded(nodes, nitpicking.MaxHierarchyDepth); len(exceeded) > 0 {
		anomalies = append(anomalies, nitpicking.StructuralAnomaly{
			Type:      nitpicking.AnomalyDepthExceeded,
			TicketIDs: exceeded,
		})
	}
	if dangling := DetectDanglingParents(nodes); len(dangling) > 0 {
		anomalies = append(anomalies, nitpicking.StructuralAnomaly{
			Type:      nitpicking.AnomalyDanglingParent,
			TicketIDs: dangling,
		})
	}
	slices.SortFunc(anomalies, func(a, b nitpicking.StructuralAnomaly) int {
		return cmp.Or(
			strings.Compare(string(a.Type), string(b.Type)),
			strings.Compare(a.TicketIDs[0], b.TicketIDs[0]),
		)
	})
	return anomalies
}

// BuildGraph builds the complete active relationship graph of non-deleted tickets (CORE-QUERY-012).
func BuildGraph(nodes map[string]TicketNode) nitpicking.Graph {
	sortedIDs := slices.Sorted(maps.Keys(nodes))
	graphNodes := make([]nitpicking.GraphNode, 0, len(sortedIDs))
	var edges []nitpicking.GraphEdge
	relatedSeen := make(map[string]struct{})

	for _, id := range sortedIDs {
		node := nodes[id]
		ready, _ := EvaluateReadiness(nodes, id)
		graphNodes = append(graphNodes, nitpicking.GraphNode{
			ID:       node.ID,
			Title:    node.Title,
			Priority: node.Priority,
			State:    node.State,
			Ready:    ready,
			Claimed:  node.Claimed,
		})
		if node.Parent != nil {
			_, parentExists := nodes[*node.Parent]
			edges = append(edges, nitpicking.GraphEdge{
				Type:     nitpicking.EdgeParent,
				SourceID: node.ID,
				TargetID: *node.Parent,
				Dangling: !parentExists,
			})
		}
		for _, targetID := range node.BlockedBy {
			if _, ok := nodes[targetID]; ok {
				edges = append(edges, nitpicking.GraphEdge{
					Type:     nitpicking.EdgeBlockedBy,
					SourceID: node.ID,
					TargetID: targetID,
				})
			}
		}
		for _, targetID := range node.RelatedTo {
			if _, ok := nodes[targetID]; !ok {
				continue
			}
			a, b := node.ID, targetID
			if a > b {
				a, b = b, a
			}
			pairKey := a + "\x00" + b
			if _, dup := relatedSeen[pairKey]; !dup {
				relatedSeen[pairKey] = struct{}{}
				edges = append(edges, nitpicking.GraphEdge{
					Type:     nitpicking.EdgeRelatedTo,
					SourceID: a,
					TargetID: b,
				})
			}
		}
	}

	slices.SortFunc(edges, compareGraphEdge)
	return nitpicking.Graph{
		Nodes: graphNodes,
		Edges: edges,
	}
}

func compareGraphEdge(a, b nitpicking.GraphEdge) int {
	return cmp.Or(
		strings.Compare(string(a.Type), string(b.Type)),
		strings.Compare(a.SourceID, b.SourceID),
		strings.Compare(a.TargetID, b.TargetID),
	)
}

// ComputeDescendantProgress counts non-deleted descendants by state (CORE-QUERY-011).
func ComputeDescendantProgress(nodes map[string]TicketNode, id string) nitpicking.DescendantProgress {
	desc := Descendants(nodes, id)
	var prog nitpicking.DescendantProgress
	for _, dID := range desc {
		prog.Total++
		switch nodes[dID].State {
		case nitpicking.StateOpen:
			prog.Open++
		case nitpicking.StateDeferred:
			prog.Deferred++
		case nitpicking.StateClosed:
			prog.Closed++
		}
	}
	prog.DescendantsClosed = prog.Total > 0 && prog.Open == 0 && prog.Deferred == 0
	return prog
}

// BuildRelationshipSummary groups active relationships into hierarchies, blocking chains,
// and related clusters (CORE-QUERY-008).
func BuildRelationshipSummary(nodes map[string]TicketNode) nitpicking.RelationshipSummary {
	return nitpicking.RelationshipSummary{
		Hierarchies:     buildHierarchies(nodes),
		BlockingChains:  buildBlockingChains(nodes),
		RelatedClusters: buildRelatedClusters(nodes),
	}
}

func buildHierarchies(nodes map[string]TicketNode) []nitpicking.HierarchyComponent {
	adj := make(map[string][]string)
	hasParentEdge := make(map[string]bool)
	for id, node := range nodes {
		if node.Parent != nil {
			hasParentEdge[id] = true
			if _, ok := nodes[*node.Parent]; ok {
				adj[id] = append(adj[id], *node.Parent)
				adj[*node.Parent] = append(adj[*node.Parent], id)
				hasParentEdge[*node.Parent] = true
			}
		}
	}

	visited := make(map[string]bool)
	var comps []nitpicking.HierarchyComponent
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		if !hasParentEdge[id] || visited[id] {
			continue
		}
		members := bfsComponent(id, adj, visited)
		compNodes := make(map[string]TicketNode, len(members))
		var rootIDs []string
		var edges []nitpicking.GraphEdge
		hasDangling := false
		for _, m := range members {
			n := nodes[m]
			compNodes[m] = n
			if n.Parent == nil {
				rootIDs = append(rootIDs, m)
			} else {
				_, ok := nodes[*n.Parent]
				if !ok {
					hasDangling = true
				}
				edges = append(edges, nitpicking.GraphEdge{
					Type:     nitpicking.EdgeParent,
					SourceID: m,
					TargetID: *n.Parent,
					Dangling: !ok,
				})
			}
		}
		slices.SortFunc(edges, compareGraphEdge)
		comps = append(comps, nitpicking.HierarchyComponent{
			RootIDs:           rootIDs,
			MemberIDs:         members,
			Edges:             edges,
			HasCycle:          len(DetectParentCycles(compNodes)) > 0,
			HasDanglingParent: hasDangling,
		})
	}
	slices.SortFunc(comps, func(a, b nitpicking.HierarchyComponent) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return comps
}

func buildBlockingChains(nodes map[string]TicketNode) []nitpicking.BlockingChainComponent {
	adj := make(map[string][]string)
	hasEdge := make(map[string]bool)
	for id, node := range nodes {
		for _, target := range node.BlockedBy {
			if _, ok := nodes[target]; ok {
				hasEdge[id] = true
				hasEdge[target] = true
				adj[id] = append(adj[id], target)
				adj[target] = append(adj[target], id)
			}
		}
	}

	visited := make(map[string]bool)
	var comps []nitpicking.BlockingChainComponent
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		if !hasEdge[id] || visited[id] {
			continue
		}
		members := bfsComponent(id, adj, visited)
		compNodes := make(map[string]TicketNode, len(members))
		var edges []nitpicking.GraphEdge
		for _, m := range members {
			compNodes[m] = nodes[m]
			for _, target := range nodes[m].BlockedBy {
				if _, ok := nodes[target]; ok {
					edges = append(edges, nitpicking.GraphEdge{
						Type:     nitpicking.EdgeBlockedBy,
						SourceID: m,
						TargetID: target,
					})
				}
			}
		}
		slices.SortFunc(edges, compareGraphEdge)
		comps = append(comps, nitpicking.BlockingChainComponent{
			MemberIDs:    members,
			Edges:        edges,
			BlockerCycle: len(DetectBlockerCycles(compNodes, false)) > 0,
		})
	}
	slices.SortFunc(comps, func(a, b nitpicking.BlockingChainComponent) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return comps
}

func buildRelatedClusters(nodes map[string]TicketNode) []nitpicking.RelatedCluster {
	adj := make(map[string][]string)
	hasEdge := make(map[string]bool)
	for id, node := range nodes {
		for _, target := range node.RelatedTo {
			if _, ok := nodes[target]; ok {
				hasEdge[id] = true
				hasEdge[target] = true
				adj[id] = append(adj[id], target)
				adj[target] = append(adj[target], id)
			}
		}
	}

	visited := make(map[string]bool)
	var clusters []nitpicking.RelatedCluster
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		if !hasEdge[id] || visited[id] {
			continue
		}
		members := bfsComponent(id, adj, visited)
		clusters = append(clusters, nitpicking.RelatedCluster{MemberIDs: members})
	}
	slices.SortFunc(clusters, func(a, b nitpicking.RelatedCluster) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return clusters
}

func bfsComponent(start string, adj map[string][]string, visited map[string]bool) []string {
	queue := []string{start}
	visited[start] = true
	var members []string
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		members = append(members, curr)
		for _, next := range adj[curr] {
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	slices.Sort(members)
	return members
}

// BuildTicketTree builds the cycle-safe focused ancestry-and-descendant tree (CORE-QUERY-009).
func BuildTicketTree(
	fullTickets map[string]nitpicking.Ticket,
	nodes map[string]TicketNode,
	focusID string,
	expandSiblings bool,
) nitpicking.TicketTree {
	upChain, danglingID, cycleID := Ancestors(nodes, focusID)

	// Build top-down ancestry path ending at focusID.
	ancestry := make([]string, 0, len(upChain)+1)
	for _, u := range slices.Backward(upChain) {
		ancestry = append(ancestry, u)
	}
	ancestry = append(ancestry, focusID)

	ancestrySet := make(map[string]struct{}, len(ancestry))
	for _, id := range ancestry {
		ancestrySet[id] = struct{}{}
	}
	children := ChildrenMap(nodes)

	root := buildTreePathNode(fullTickets, children, ancestry, 0, ancestrySet, expandSiblings)
	return nitpicking.TicketTree{
		Root:             root,
		FocusTicketID:    focusID,
		AncestryPathIDs:  ancestry,
		CycleTerminated:  cycleID != "",
		CycleTargetID:    cycleID,
		DanglingParent:   danglingID != "",
		DanglingParentID: danglingID,
	}
}

func buildTreePathNode(
	fullTickets map[string]nitpicking.Ticket,
	children map[string][]string,
	ancestry []string,
	depthIdx int,
	ancestrySet map[string]struct{},
	expandSiblings bool,
) nitpicking.TicketTreeNode {
	id := ancestry[depthIdx]
	isFocus := depthIdx == len(ancestry)-1

	if isFocus {
		visited := maps.Clone(ancestrySet)
		return nitpicking.TicketTreeNode{
			Ticket:              fullTickets[id],
			IsFocus:             true,
			OnAncestryPath:      true,
			DescendantsExpanded: true,
			Children:            expandDescendants(fullTickets, children, id, visited),
		}
	}

	nextOnPath := ancestry[depthIdx+1]
	childIDs := children[id]
	outChildren := make([]nitpicking.TicketTreeNode, 0, len(childIDs))
	for _, childID := range childIDs {
		if childID == nextOnPath {
			outChildren = append(outChildren, buildTreePathNode(fullTickets, children, ancestry, depthIdx+1, ancestrySet, expandSiblings))
			continue
		}
		// Never duplicate another ancestry/cycle node as a sibling.
		if _, inAncestry := ancestrySet[childID]; inAncestry {
			continue
		}
		if expandSiblings {
			visited := maps.Clone(ancestrySet)
			visited[childID] = struct{}{}
			outChildren = append(outChildren, nitpicking.TicketTreeNode{
				Ticket:              fullTickets[childID],
				DescendantsExpanded: true,
				Children:            expandDescendants(fullTickets, children, childID, visited),
			})
		} else {
			outChildren = append(outChildren, nitpicking.TicketTreeNode{
				Ticket:              fullTickets[childID],
				DescendantsExpanded: false,
			})
		}
	}

	return nitpicking.TicketTreeNode{
		Ticket:              fullTickets[id],
		OnAncestryPath:      true,
		DescendantsExpanded: true,
		Children:            outChildren,
	}
}

func expandDescendants(
	fullTickets map[string]nitpicking.Ticket,
	children map[string][]string,
	parentID string,
	visited map[string]struct{},
) []nitpicking.TicketTreeNode {
	childIDs := children[parentID]
	var out []nitpicking.TicketTreeNode
	for _, childID := range childIDs {
		if _, seen := visited[childID]; seen {
			continue
		}
		visited[childID] = struct{}{}
		out = append(out, nitpicking.TicketTreeNode{
			Ticket:              fullTickets[childID],
			DescendantsExpanded: true,
			Children:            expandDescendants(fullTickets, children, childID, visited),
		})
	}
	return out
}
