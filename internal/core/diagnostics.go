package core

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// DoctorFinding represents one diagnostic finding from workspace doctor (NP-DIAGNOSTICS-002).
type DoctorFinding struct {
	CheckID      string
	Category     string // "integrity" | "graph_health" | "lifecycle_hygiene"
	Severity     string // "error" | "warning" | "info"
	TicketIDs    []string
	Message      string
	WhyItMatters string
	Remediation  string
	Fixable      bool
}

// DoctorReport is the result of workspace doctor.
type DoctorReport struct {
	WorkspacePath string
	Healthy       bool
	Findings      []DoctorFinding
}

// ModifiedTicket describes a single planned or applied parent-clear fix.
type ModifiedTicket struct {
	TicketID        string
	ClearedParentID string
}

// FixResult is the result of workspace fix.
type FixResult struct {
	CheckID         string
	DryRun          bool
	AppliedCount    int
	ModifiedTickets []ModifiedTicket
	IndexRebuilt    bool
	ClaimDamage     ClaimDamage // What local_claims repaired, or would repair.
}

func severityRank(sev string) int {
	switch sev {
	case "error":
		return 0
	case "warning":
		return 1
	case "info":
		return 2
	default:
		return 3
	}
}

// SortFindings orders findings deterministically per NP-DIAGNOSTICS-002:
// (severity rank, check_id asc, first ticket_id asc, message asc).
func SortFindings(findings []DoctorFinding) {
	slices.SortFunc(findings, func(a, b DoctorFinding) int {
		if c := cmp.Compare(severityRank(a.Severity), severityRank(b.Severity)); c != 0 {
			return c
		}
		if c := strings.Compare(a.CheckID, b.CheckID); c != 0 {
			return c
		}
		aFirst, bFirst := "", ""
		if len(a.TicketIDs) > 0 {
			aFirst = a.TicketIDs[0]
		}
		if len(b.TicketIDs) > 0 {
			bFirst = b.TicketIDs[0]
		}
		if c := strings.Compare(aFirst, bFirst); c != 0 {
			return c
		}
		return strings.Compare(a.Message, b.Message)
	})
}

func findParentAnomalies(tickets map[string]*crdt.MaterializedTicket) (cycles [][]string, dangling, depthExceeded []string) {
	// 1. Dangling parents
	for tid, mt := range tickets {
		if mt.Parent != nil {
			if _, ok := tickets[*mt.Parent]; !ok {
				dangling = append(dangling, tid)
			}
		}
	}
	slices.Sort(dangling)

	// 2. Parent cycles (functional graph: out-degree <= 1). Find disjoint cycles.
	// 0 = unvisited, 1 = on current path, 2 = done
	state := make(map[string]uint8, len(tickets))
	var ordered []string
	for tid := range tickets {
		ordered = append(ordered, tid)
	}
	slices.Sort(ordered)

	for _, start := range ordered {
		if state[start] != 0 {
			continue
		}
		var path []string
		idxByID := make(map[string]int)
		cur := start
		for cur != "" {
			if state[cur] == 2 {
				break
			}
			if idx, inPath := idxByID[cur]; inPath {
				cyc := slices.Clone(path[idx:])
				slices.Sort(cyc)
				cycles = append(cycles, cyc)
				break
			}
			idxByID[cur] = len(path)
			path = append(path, cur)
			state[cur] = 1
			mt, ok := tickets[cur]
			if !ok || mt.Parent == nil {
				cur = ""
			} else {
				cur = *mt.Parent
			}
		}
		for _, id := range path {
			state[id] = 2
		}
	}
	slices.SortFunc(cycles, func(a, b []string) int {
		return strings.Compare(a[0], b[0])
	})

	// 3. Depth exceeded (defined depth > 5)
	depths := ComputeDepths(tickets)
	for _, tid := range ordered {
		if depths[tid] > MaxHierarchyDepth {
			depthExceeded = append(depthExceeded, tid)
		}
	}
	return cycles, dangling, depthExceeded
}

// EvaluateDiagnostics runs all 12 specification checks over the ReadModel (NP-DIAGNOSTICS-001).
func EvaluateDiagnostics(rm ReadModel, mode ClientMode) []DoctorFinding {
	var findings []DoctorFinding
	tickets := rm.Reduced.Tickets
	childrenMap := ComputeChildrenMap(tickets)

	cycles, dangling, depthExceeded := findParentAnomalies(tickets)
	inCycle := make(map[string]bool)
	for _, cyc := range cycles {
		for _, id := range cyc {
			inCycle[id] = true
		}
		findings = append(findings, DoctorFinding{
			CheckID:      "parent_cycle",
			Category:     "integrity",
			Severity:     "error",
			TicketIDs:    cyc,
			Message:      fmt.Sprintf("Parent cycle detected among %d ticket(s): %s", len(cyc), strings.Join(cyc, ", ")),
			WhyItMatters: "Cyclic parent links prevent hierarchy depth calculation and ancestor readiness evaluation.",
			Remediation:  "Run workspace fix parent_cycle to clear the parent link on the cycle member with the greatest ticket_id.",
			Fixable:      true,
		})
	}
	if len(dangling) > 0 {
		findings = append(findings, DoctorFinding{
			CheckID:      "dangling_parent",
			Category:     "integrity",
			Severity:     "error",
			TicketIDs:    dangling,
			Message:      fmt.Sprintf("%d ticket(s) reference a missing or deleted parent", len(dangling)),
			WhyItMatters: "Dangling parent references block hierarchy depth calculation and readiness checks.",
			Remediation:  "Run workspace fix dangling_parent to clear missing parent references.",
			Fixable:      true,
		})
	}
	if len(depthExceeded) > 0 {
		findings = append(findings, DoctorFinding{
			CheckID:      "depth_exceeded",
			Category:     "integrity",
			Severity:     "error",
			TicketIDs:    depthExceeded,
			Message:      fmt.Sprintf("%d ticket(s) exceed maximum hierarchy depth of %d", len(depthExceeded), MaxHierarchyDepth),
			WhyItMatters: "Hierarchies deeper than 5 levels violate the local hierarchy depth bound.",
			Remediation:  "Run workspace fix depth_exceeded to detach subtrees exceeding depth 5.",
			Fixable:      true,
		})
	}

	// closed_ticket_with_non_closed_descendant (topmost closed ancestor only)
	var closedWithNonClosed []string
	// deferred_ticket_with_open_descendant (topmost deferred ancestor only)
	var deferredWithOpen []string
	// blocks_descendants, deferred_blocker, closable_blocker, priority_inversion, closable_parent
	var blocksDesc, deferredBlocker, closableBlocker, priInversion, closableParent []string

	for _, tid := range rm.OrderedIDs {
		tv := rm.Tickets[tid]

		if tv.State == crdt.StateClosed && !inCycle[tid] && !hasAncestorInState(tid, tickets, crdt.StateClosed) {
			desc := CollectDescendants(tid, childrenMap)
			for _, dID := range desc {
				if d := rm.Tickets[dID]; d != nil && d.State != crdt.StateClosed {
					closedWithNonClosed = append(closedWithNonClosed, tid)
					break
				}
			}
		}

		if tv.State == crdt.StateDeferred && !inCycle[tid] &&
			!hasAncestorInState(tid, tickets, crdt.StateClosed) &&
			!hasAncestorInState(tid, tickets, crdt.StateDeferred) {
			desc := CollectDescendants(tid, childrenMap)
			for _, dID := range desc {
				if d := rm.Tickets[dID]; d != nil && d.State == crdt.StateOpen {
					deferredWithOpen = append(deferredWithOpen, tid)
					break
				}
			}
		}

		if tv.State != crdt.StateClosed && tv.Parent != nil {
			if p := rm.Tickets[*tv.Parent]; p != nil && p.State != crdt.StateClosed {
				if tv.Priority.Rank() < p.Priority.Rank() {
					priInversion = append(priInversion, tid)
				}
			}
		}

		if tv.State != crdt.StateOpen {
			continue
		}

		if len(tv.DirectBlockerIDs) > 0 {
			desc := CollectDescendants(tid, childrenMap)
			for _, dID := range desc {
				if d := rm.Tickets[dID]; d != nil && d.State == crdt.StateOpen {
					blocksDesc = append(blocksDesc, tid)
					break
				}
			}
		}

		hasDefBlk := false
		hasClosableBlk := false
		for _, bID := range tv.DirectBlockerIDs {
			b := rm.Tickets[bID]
			if b == nil {
				continue
			}
			if b.State == crdt.StateDeferred {
				hasDefBlk = true
			}
			if b.State == crdt.StateOpen && slices.Contains(b.ReasonsNotReady, "descendants_closed") {
				hasClosableBlk = true
			}
		}
		if hasDefBlk {
			deferredBlocker = append(deferredBlocker, tid)
		}
		if hasClosableBlk {
			closableBlocker = append(closableBlocker, tid)
		}
		if slices.Contains(tv.ReasonsNotReady, "descendants_closed") {
			closableParent = append(closableParent, tid)
		}
	}

	if len(closedWithNonClosed) > 0 {
		findings = append(findings, DoctorFinding{
			CheckID:      "closed_ticket_with_non_closed_descendant",
			Category:     "integrity",
			Severity:     "warning",
			TicketIDs:    closedWithNonClosed,
			Message:      fmt.Sprintf("%d closed ticket(s) have non-closed descendants", len(closedWithNonClosed)),
			WhyItMatters: "Open or deferred descendants under a closed ancestor are blocked from readiness by ancestor_closed.",
			Remediation:  "Close the remaining descendants or reparent them under an active ticket.",
			Fixable:      false,
		})
	}

	// blocker_cycle: Tarjan's SCC over effective-blocker graph of non-closed tickets.
	for _, bCyc := range findBlockerCycleSCCs(rm) {
		findings = append(findings, DoctorFinding{
			CheckID:      "blocker_cycle",
			Category:     "graph_health",
			Severity:     "error",
			TicketIDs:    bCyc,
			Message:      fmt.Sprintf("Blocking cycle detected among %d ticket(s): %s", len(bCyc), strings.Join(bCyc, ", ")),
			WhyItMatters: "Tickets in a blocking cycle can never become ready without breaking at least one dependency.",
			Remediation:  "Inspect the cycle with rel summary or rel graph and remove one or more blocked_by edges with rel remove.",
			Fixable:      false,
		})
	}

	if len(blocksDesc) > 0 {
		findings = append(findings, DoctorFinding{
			CheckID:      "blocks_descendants",
			Category:     "graph_health",
			Severity:     "warning",
			TicketIDs:    blocksDesc,
			Message:      fmt.Sprintf("%d open ticket(s) have unresolved blockers while having open descendants", len(blocksDesc)),
			WhyItMatters: "Unresolved blockers on an open ancestor block all of its open descendants via ancestor_blocked.",
			Remediation:  "Resolve or remove the ancestor's blockers, or move descendants if they are independent.",
			Fixable:      false,
		})
	}
	if len(deferredBlocker) > 0 {
		findings = append(findings, DoctorFinding{
			CheckID:      "deferred_blocker",
			Category:     "graph_health",
			Severity:     "warning",
			TicketIDs:    deferredBlocker,
			Message:      fmt.Sprintf("%d open ticket(s) are directly blocked by a deferred ticket", len(deferredBlocker)),
			WhyItMatters: "An open ticket blocked by a deferred ticket cannot become ready until the blocker is undeferred and closed.",
			Remediation:  "Undefer the blocking ticket or remove the blocking dependency.",
			Fixable:      false,
		})
	}
	if len(closableBlocker) > 0 {
		remediation := "Close the completed blocking parent ticket(s) with state close."
		if mode == ModeNitpicking {
			remediation = "Close the completed blocking parent ticket(s) with state close or state close-completed."
		}
		findings = append(findings, DoctorFinding{
			CheckID:      "closable_blocker",
			Category:     "graph_health",
			Severity:     "warning",
			TicketIDs:    closableBlocker,
			Message:      fmt.Sprintf("%d open ticket(s) are blocked by an open parent whose descendants are all closed", len(closableBlocker)),
			WhyItMatters: "Closing the completed blocking parent will immediately unblock dependent tickets.",
			Remediation:  remediation,
			Fixable:      false,
		})
	}
	if len(priInversion) > 0 {
		findings = append(findings, DoctorFinding{
			CheckID:      "priority_inversion",
			Category:     "graph_health",
			Severity:     "warning",
			TicketIDs:    priInversion,
			Message:      fmt.Sprintf("%d child ticket(s) have higher urgency than their parent", len(priInversion)),
			WhyItMatters: "Priority inversion can cause urgent child work to be overlooked when parents are triaged at lower priority.",
			Remediation:  "Raise the parent's priority or adjust the child's priority with ticket update.",
			Fixable:      false,
		})
	}
	if len(closableParent) > 0 {
		remediation := "Close completed parent tickets with state close."
		if mode == ModeNitpicking {
			remediation = "Close completed parent tickets with state close or nitpicking state close-completed."
		}
		findings = append(findings, DoctorFinding{
			CheckID:      "closable_parent",
			Category:     "lifecycle_hygiene",
			Severity:     "info",
			TicketIDs:    closableParent,
			Message:      fmt.Sprintf("%d open parent ticket(s) have all descendants closed", len(closableParent)),
			WhyItMatters: "Parent tickets with all children closed are ready to be closed to keep the backlog accurate.",
			Remediation:  remediation,
			Fixable:      false,
		})
	}
	if len(deferredWithOpen) > 0 {
		findings = append(findings, DoctorFinding{
			CheckID:      "deferred_ticket_with_open_descendant",
			Category:     "lifecycle_hygiene",
			Severity:     "info",
			TicketIDs:    deferredWithOpen,
			Message:      fmt.Sprintf("%d deferred ticket(s) have open descendants", len(deferredWithOpen)),
			WhyItMatters: "Open descendants under a deferred ancestor are blocked from readiness by ancestor_deferred.",
			Remediation:  "Undefer the ancestor or defer/reparent its open descendants.",
			Fixable:      false,
		})
	}
	return findings
}

func hasAncestorInState(tid string, tickets map[string]*crdt.MaterializedTicket, target crdt.State) bool {
	for _, ancestorID := range AncestorChain(tid, tickets) {
		if ancestor := tickets[ancestorID]; ancestor != nil && ancestor.State == target {
			return true
		}
	}
	return false
}

func findBlockerCycleSCCs(rm ReadModel) [][]string {
	// Effective-blocker graph over non-deleted non-closed tickets.
	active := make([]string, 0, len(rm.OrderedIDs))
	adj := make(map[string][]string)
	openAncestors := make(map[string][]string)

	for _, tid := range rm.OrderedIDs {
		tv := rm.Tickets[tid]
		if tv.State == crdt.StateClosed {
			continue
		}
		active = append(active, tid)

		// Direct non-closed blockers + inherited from open ancestors.
		edgeSet := make(map[string]bool)
		for _, bID := range tv.DirectBlockerIDs {
			edgeSet[bID] = true
		}
		seen := map[string]bool{tid: true}
		cur := tv
		for cur.Parent != nil {
			pid := *cur.Parent
			if seen[pid] {
				break
			}
			p, ok := rm.Tickets[pid]
			if !ok || p.State != crdt.StateOpen {
				break
			}
			seen[pid] = true
			openAncestors[tid] = append(openAncestors[tid], pid)
			for _, bID := range p.DirectBlockerIDs {
				edgeSet[bID] = true
			}
			cur = p
		}
		edges := make([]string, 0, len(edgeSet))
		for bID := range edgeSet {
			edges = append(edges, bID)
		}
		slices.Sort(edges)
		adj[tid] = edges
	}

	// Tarjan's SCC algorithm.
	index := 0
	indices := make(map[string]int, len(active))
	lowlink := make(map[string]int, len(active))
	onStack := make(map[string]bool, len(active))
	var stack []string
	var sccs [][]string

	var strongConnect func(v string)
	strongConnect = func(v string) {
		index++
		indices[v] = index
		lowlink[v] = index
		stack = append(stack, v)
		onStack[v] = true

		for _, w := range adj[v] {
			if indices[w] == 0 {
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
				sccs = append(sccs, scc)
			}
		}
	}

	for _, tid := range active {
		if indices[tid] == 0 {
			strongConnect(tid)
		}
	}

	var results [][]string
	for _, scc := range sccs {
		sccSet := make(map[string]bool, len(scc))
		for _, id := range scc {
			sccSet[id] = true
		}
		// Include open ancestors of SCC members whose direct blocked_by edge targets another SCC member.
		full := slices.Clone(scc)
		fullSet := mapsCloneBool(sccSet)
		for _, member := range scc {
			for _, ancestorID := range openAncestors[member] {
				if fullSet[ancestorID] {
					continue
				}
				ancestor := rm.Tickets[ancestorID]
				if ancestor == nil {
					continue
				}
				for _, bID := range ancestor.DirectBlockerIDs {
					if sccSet[bID] {
						full = append(full, ancestorID)
						fullSet[ancestorID] = true
						break
					}
				}
			}
		}
		slices.Sort(full)
		results = append(results, full)
	}
	slices.SortFunc(results, func(a, b []string) int {
		return strings.Compare(a[0], b[0])
	})
	return results
}

func mapsCloneBool(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	maps.Copy(out, m)
	return out
}
