package core

import (
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// MaxHierarchyDepth is the maximum permitted local parent-child depth (NP-HIERARCHY-004).
const MaxHierarchyDepth = 5

// ComputeChildrenMap returns a map from parent ticket_id -> sorted slice of direct non-deleted child IDs.
func ComputeChildrenMap(tickets map[string]*crdt.MaterializedTicket) map[string][]string {
	children := make(map[string][]string)
	for tid, mt := range tickets {
		if mt.Parent != nil {
			if _, ok := tickets[*mt.Parent]; ok {
				children[*mt.Parent] = append(children[*mt.Parent], tid)
			}
		}
	}
	for p := range children {
		slices.Sort(children[p])
	}
	return children
}

// CollectDescendants returns all non-deleted descendants of rootID (excluding rootID itself),
// terminating safely on cycles (NP-HIERARCHY-001..002).
func CollectDescendants(rootID string, children map[string][]string) []string {
	visited := map[string]bool{rootID: true}
	var out []string
	queue := slices.Clone(children[rootID])
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if visited[cur] {
			continue
		}
		visited[cur] = true
		out = append(out, cur)
		queue = append(queue, children[cur]...)
	}
	slices.Sort(out)
	return out
}

// ComputeDepths computes the defined hierarchy depth for every non-deleted ticket (NP-HIERARCHY-003).
// Tickets with dangling parents or on/below parent cycles have depth 0 (undefined).
func ComputeDepths(tickets map[string]*crdt.MaterializedTicket) map[string]int {
	depths := make(map[string]int, len(tickets))
	// 0 = unvisited, 1 = visiting, 2 = resolved
	state := make(map[string]uint8, len(tickets))

	var resolve func(tid string) int
	resolve = func(tid string) int {
		if state[tid] == 2 {
			return depths[tid]
		}
		if state[tid] == 1 {
			return 0 // cycle
		}
		state[tid] = 1
		mt, ok := tickets[tid]
		if !ok {
			state[tid] = 2
			return 0
		}
		d := 1
		if mt.Parent != nil {
			pDepth := resolve(*mt.Parent)
			if pDepth == 0 {
				d = 0
			} else {
				d = pDepth + 1
			}
		}
		depths[tid] = d
		state[tid] = 2
		return d
	}

	for tid := range tickets {
		resolve(tid)
	}
	return depths
}

// SubtreeHeight returns the maximum non-deleted downward height starting at rootID (leaf = 1),
// terminating safely on cycles.
func SubtreeHeight(rootID string, children map[string][]string) int {
	visited := make(map[string]bool)
	var dfs func(tid string) int
	dfs = func(tid string) int {
		if visited[tid] {
			return 0
		}
		visited[tid] = true
		maxChild := 0
		for _, cid := range children[tid] {
			h := dfs(cid)
			if h > maxChild {
				maxChild = h
			}
		}
		delete(visited, tid)
		return 1 + maxChild
	}
	return dfs(rootID)
}

// AncestorChain returns non-deleted ancestors of tid from immediate parent upward,
// stopping before any missing or previously visited (cyclic) ticket.
func AncestorChain(tid string, tickets map[string]*crdt.MaterializedTicket) []string {
	seen := map[string]bool{tid: true}
	var chain []string
	cur := tickets[tid]
	for cur != nil && cur.Parent != nil {
		pid := *cur.Parent
		if seen[pid] {
			break
		}
		p, ok := tickets[pid]
		if !ok {
			break
		}
		seen[pid] = true
		chain = append(chain, pid)
		cur = p
	}
	return chain
}

// AreAncestorDescendant reports whether a is an ancestor of b or b is an ancestor of a
// in the non-deleted parent graph (NP-HIERARCHY-001..002).
func AreAncestorDescendant(a, b string, tickets map[string]*crdt.MaterializedTicket) bool {
	if a == b {
		return false
	}
	return slices.Contains(AncestorChain(a, tickets), b) || slices.Contains(AncestorChain(b, tickets), a)
}

// ValidateParentChange enforces all six local mutation preconditions of NP-HIERARCHY-004
// when setting childID's parent to newParentID (pass childID == "" for ticket create).
func ValidateParentChange(tickets map[string]*crdt.MaterializedTicket, activeBlockedBy [][2]string, childID, newParentID string) error {
	// 1. Parent must exist and be non-deleted.
	parent, ok := tickets[newParentID]
	if !ok {
		err := NewError(CategoryNotFound, "ticket_not_found", "Parent ticket not found",
			fmt.Sprintf("parent ticket %s does not exist", newParentID))
		err.Context = &ErrorContext{TicketID: newParentID}
		return err
	}

	// 2. Parent must have defined hierarchy depth.
	depths := ComputeDepths(tickets)
	parentDepth := depths[newParentID]
	if parentDepth == 0 {
		return NewError(CategoryValidationError, "hierarchy_violation", "Invalid parent hierarchy",
			fmt.Sprintf("parent ticket %s has an undefined hierarchy depth (dangling or cyclic ancestor)", newParentID))
	}

	// 3. No self-parent or descendant cycle.
	if childID != "" && newParentID == childID {
		return NewError(CategoryValidationError, "hierarchy_violation", "Invalid parent hierarchy",
			fmt.Sprintf("ticket %s cannot be its own parent", childID))
	}
	children := ComputeChildrenMap(tickets)
	var subtree []string
	subtreeHeight := 1
	if childID != "" {
		desc := CollectDescendants(childID, children)
		if slices.Contains(desc, newParentID) {
			return NewError(CategoryValidationError, "hierarchy_violation", "Parent cycle",
				fmt.Sprintf("setting parent of %s to descendant %s would create a parent cycle", childID, newParentID))
		}
		subtree = append([]string{childID}, desc...)
		subtreeHeight = SubtreeHeight(childID, children)
	}

	// 4. Max depth <= 5.
	if parentDepth+subtreeHeight > MaxHierarchyDepth {
		return NewError(CategoryValidationError, "hierarchy_violation", "Maximum hierarchy depth exceeded",
			fmt.Sprintf("reparenting under %s (depth %d) with subtree height %d exceeds maximum depth %d",
				newParentID, parentDepth, subtreeHeight, MaxHierarchyDepth))
	}

	// 5. Parent must not be closed and must have no closed ancestor.
	ancestors := append([]string{newParentID}, AncestorChain(newParentID, tickets)...)
	if parent.State == crdt.StateClosed {
		return NewError(CategoryValidationError, "hierarchy_violation", "Closed parent",
			fmt.Sprintf("cannot attach under closed parent %s", newParentID))
	}
	for _, ancestorID := range ancestors[1:] {
		if ancestor := tickets[ancestorID]; ancestor != nil && ancestor.State == crdt.StateClosed {
			return NewError(CategoryValidationError, "hierarchy_violation", "Closed ancestor",
				fmt.Sprintf("cannot attach under %s because ancestor %s is closed", newParentID, ancestorID))
		}
	}

	// 6. No active blocked_by edge in either direction between moved subtree and parent's ancestor chain.
	if len(subtree) > 0 {
		subtreeSet := make(map[string]bool, len(subtree))
		for _, id := range subtree {
			subtreeSet[id] = true
		}
		ancestorSet := make(map[string]bool, len(ancestors))
		for _, id := range ancestors {
			ancestorSet[id] = true
		}
		for _, edge := range activeBlockedBy {
			if (subtreeSet[edge[0]] && ancestorSet[edge[1]]) || (ancestorSet[edge[0]] && subtreeSet[edge[1]]) {
				return NewError(CategoryValidationError, "hierarchy_violation", "Ancestor-descendant blocking conflict",
					fmt.Sprintf("active blocking relationship between %s and %s prevents parent link", edge[0], edge[1]))
			}
		}
	}

	return nil
}

// HierarchyPresence is the closed-enum filter value for --ancestors and --descendants
// (NP-FLAGS-008, NP-CMD-QUERY-001, NP-CMD-LABEL-004).
type HierarchyPresence string

const (
	// HierarchyPresenceUnset indicates no hierarchy presence filter was supplied.
	HierarchyPresenceUnset HierarchyPresence = ""
	// HierarchyPresenceNone matches tickets with zero ancestors/descendants.
	HierarchyPresenceNone HierarchyPresence = "none"
	// HierarchyPresenceSome matches tickets with one or more ancestors/descendants.
	HierarchyPresenceSome HierarchyPresence = "some"
)

// ParseHierarchyPresence parses a single-occurrence closed-enum --ancestors or
// --descendants flag slice, rejecting duplicate occurrences and values outside
// canonical lowercase "none" or "some" with validation_error.
func ParseHierarchyPresence(flagName string, values []string) (HierarchyPresence, error) {
	if len(values) == 0 {
		return HierarchyPresenceUnset, nil
	}
	if len(values) > 1 {
		return HierarchyPresenceUnset, NewError(
			CategoryValidationError,
			"duplicate_flag",
			"Duplicate flag",
			fmt.Sprintf("--%s may be specified at most once", flagName),
		)
	}
	switch values[0] {
	case string(HierarchyPresenceNone):
		return HierarchyPresenceNone, nil
	case string(HierarchyPresenceSome):
		return HierarchyPresenceSome, nil
	default:
		return HierarchyPresenceUnset, NewError(
			CategoryValidationError,
			"invalid_value",
			fmt.Sprintf("Invalid --%s value", flagName),
			fmt.Sprintf("--%s must be \"none\" or \"some\", got %q", flagName, values[0]),
		)
	}
}

// MatchesHierarchyPresence reports whether tv satisfies the supplied --ancestors
// and --descendants filters against rm (NP-CMD-QUERY-001, NP-CMD-LABEL-004).
func MatchesHierarchyPresence(tv *TicketView, rm ReadModel, ancestors, descendants HierarchyPresence) bool {
	switch ancestors {
	case HierarchyPresenceUnset:
	case HierarchyPresenceNone:
		if tv.Parent != nil {
			return false
		}
	case HierarchyPresenceSome:
		if tv.Parent == nil {
			return false
		}
		if _, ok := rm.Tickets[*tv.Parent]; !ok {
			return false
		}
	}

	switch descendants {
	case HierarchyPresenceUnset:
	case HierarchyPresenceNone:
		if tv.ChildCount > 0 {
			return false
		}
	case HierarchyPresenceSome:
		if tv.ChildCount == 0 {
			return false
		}
	}

	return true
}
