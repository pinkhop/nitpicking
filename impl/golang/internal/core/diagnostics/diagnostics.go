// Package diagnostics implements read-only workspace health checks (CORE-DIAG-001,
// CORE-DIAG-002) and deterministic single-check remediation planning (CORE-DIAG-003).
package diagnostics

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// WorkspaceIntegrityReport returns a single workspace_integrity error finding (CORE-DIAG-001).
func WorkspaceIntegrityReport(reason string) nitpicking.DiagnosticReport {
	return nitpicking.DiagnosticReport{
		Findings: []nitpicking.DiagnosticFinding{
			{
				CheckID:      nitpicking.CheckWorkspaceIntegrity,
				Category:     nitpicking.DiagCategoryIntegrity,
				Severity:     nitpicking.DiagSeverityError,
				TicketIDs:    []string{},
				Message:      fmt.Sprintf("Workspace storage is unreadable or invalid: %s", reason),
				WhyItMatters: "Ticket data and local claims cannot be trusted or operated on until workspace integrity is restored.",
				Remediation:  "Inspect the .np/ directory or restore from a known-good bundle.",
				Fixable:      false,
			},
		},
	}
}

// Evaluate runs all 11 ticket-level diagnostic checks over non-deleted tickets (CORE-DIAG-001, CORE-DIAG-002).
func Evaluate(
	nodes map[string]hierarchy.TicketNode,
	maxOwnWallTime map[string]time.Time,
	staleDeferredDays int,
	referenceTime time.Time,
) nitpicking.DiagnosticReport {
	var findings []nitpicking.DiagnosticFinding

	// Precompute readiness for all tickets once.
	reasonsByID := make(map[string][]nitpicking.ReasonNotReady, len(nodes))
	for id := range nodes {
		_, reasons := hierarchy.EvaluateReadiness(nodes, id)
		reasonsByID[id] = reasons
	}

	// 1. Integrity checks.
	if nonOpen := findNonOpenParentWithOpenDescendant(nodes); len(nonOpen) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckNonOpenParentWithOpenDescendant,
			Category:     nitpicking.DiagCategoryIntegrity,
			Severity:     nitpicking.DiagSeverityWarning,
			TicketIDs:    nonOpen,
			Message:      "Closed or deferred parent tickets have open descendants.",
			WhyItMatters: "Open descendants under a closed or deferred parent are blocked from becoming ready.",
			Remediation:  "Reopen the deferred parent, close or defer the descendants, or reparent the open descendants.",
			Fixable:      false,
		})
	}
	if dangling := hierarchy.DetectDanglingParents(nodes); len(dangling) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckDanglingParent,
			Category:     nitpicking.DiagCategoryIntegrity,
			Severity:     nitpicking.DiagSeverityError,
			TicketIDs:    dangling,
			Message:      "Tickets reference a missing or deleted parent.",
			WhyItMatters: "Dangling parent links block readiness with ancestor_missing and leave hierarchy depth undefined.",
			Remediation:  "Run ApplyFix with check_id=\"dangling_parent\" to detach affected tickets.",
			Fixable:      true,
		})
	}
	for _, cycle := range hierarchy.DetectParentCycles(nodes) {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckParentCycle,
			Category:     nitpicking.DiagCategoryIntegrity,
			Severity:     nitpicking.DiagSeverityError,
			TicketIDs:    cycle,
			Message:      "Parent-child cycle detected.",
			WhyItMatters: "Cyclic parent links prevent tickets from becoming ready and leave depth undefined.",
			Remediation:  "Run ApplyFix with check_id=\"parent_cycle\" to break the cycle.",
			Fixable:      true,
		})
	}
	if exceeded := hierarchy.DetectDepthExceeded(nodes, nitpicking.MaxHierarchyDepth); len(exceeded) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckDepthExceeded,
			Category:     nitpicking.DiagCategoryIntegrity,
			Severity:     nitpicking.DiagSeverityError,
			TicketIDs:    exceeded,
			Message:      "Tickets exceed the maximum hierarchy depth of 5.",
			WhyItMatters: "Deep hierarchies violate the local 5-level nesting invariant.",
			Remediation:  "Run ApplyFix with check_id=\"depth_exceeded\" to detach depth-6 subtrees.",
			Fixable:      true,
		})
	}

	// 2. Dependency graph health checks.
	for _, scc := range hierarchy.DetectBlockerCycles(nodes, true) {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckBlockerCycle,
			Category:     nitpicking.DiagCategoryGraphHealth,
			Severity:     nitpicking.DiagSeverityError,
			TicketIDs:    scc,
			Message:      "Blocking dependency cycle detected among non-closed tickets.",
			WhyItMatters: "Tickets in a blocker cycle deadlock each other and can never become ready.",
			Remediation:  "Remove at least one blocked_by relationship in the cycle.",
			Fixable:      false,
		})
	}

	var ancestorBlocked, deferredBlocker, closableBlocker, priorityInversion, closableParent, staleDeferred []string
	cutoff := referenceTime.Add(-time.Duration(staleDeferredDays) * 86400 * time.Second)

	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		node := nodes[id]
		reasons := reasonsByID[id]

		if node.State == nitpicking.StateOpen {
			if slices.Contains(reasons, nitpicking.ReasonAncestorBlocked) {
				ancestorBlocked = append(ancestorBlocked, id)
			}
			if slices.Contains(reasons, nitpicking.ReasonDescendantsClosed) {
				closableParent = append(closableParent, id)
			}
			hasDeferredBlocker := false
			hasClosableBlocker := false
			for _, bID := range node.BlockedBy {
				bNode, ok := nodes[bID]
				if !ok {
					continue
				}
				if bNode.State == nitpicking.StateDeferred {
					hasDeferredBlocker = true
				}
				if bNode.State == nitpicking.StateOpen && slices.Contains(reasonsByID[bID], nitpicking.ReasonDescendantsClosed) {
					hasClosableBlocker = true
				}
			}
			if hasDeferredBlocker {
				deferredBlocker = append(deferredBlocker, id)
			}
			if hasClosableBlocker {
				closableBlocker = append(closableBlocker, id)
			}
		}

		if node.State != nitpicking.StateClosed && node.Parent != nil {
			if pNode, ok := nodes[*node.Parent]; ok && pNode.State != nitpicking.StateClosed {
				if node.Priority.Rank() < pNode.Priority.Rank() {
					priorityInversion = append(priorityInversion, id)
				}
			}
		}

		if node.State == nitpicking.StateDeferred {
			if maxWall, ok := maxOwnWallTime[id]; ok && maxWall.Before(cutoff) {
				staleDeferred = append(staleDeferred, id)
			}
		}
	}

	if len(ancestorBlocked) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckAncestorBlock,
			Category:     nitpicking.DiagCategoryGraphHealth,
			Severity:     nitpicking.DiagSeverityWarning,
			TicketIDs:    ancestorBlocked,
			Message:      "Open tickets are blocked indirectly through an open ancestor.",
			WhyItMatters: "Inherited blockers prevent leaf tickets from becoming ready until the ancestor's blocker resolves.",
			Remediation:  "Resolve or remove the blocking dependency on the open ancestor.",
			Fixable:      false,
		})
	}
	if len(deferredBlocker) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckDeferredBlocker,
			Category:     nitpicking.DiagCategoryGraphHealth,
			Severity:     nitpicking.DiagSeverityWarning,
			TicketIDs:    deferredBlocker,
			Message:      "Open tickets are blocked by a deferred ticket.",
			WhyItMatters: "Open work waiting on deferred tickets cannot progress until the blocker is undeferred or removed.",
			Remediation:  "Undefer the blocking ticket or remove the blocked_by relationship.",
			Fixable:      false,
		})
	}
	if len(closableBlocker) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckClosableBlocker,
			Category:     nitpicking.DiagCategoryGraphHealth,
			Severity:     nitpicking.DiagSeverityWarning,
			TicketIDs:    closableBlocker,
			Message:      "Open tickets are blocked by an open parent whose descendants are all closed.",
			WhyItMatters: "Closing the completed parent blocker will unblock dependent work.",
			Remediation:  "Close the completed blocking parent ticket.",
			Fixable:      false,
		})
	}
	if len(priorityInversion) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckPriorityInversion,
			Category:     nitpicking.DiagCategoryGraphHealth,
			Severity:     nitpicking.DiagSeverityWarning,
			TicketIDs:    priorityInversion,
			Message:      "Non-closed child tickets have higher priority urgency than their non-closed parent.",
			WhyItMatters: "Priority inversion can cause urgent child work to be overlooked under lower-priority parents.",
			Remediation:  "Raise the parent's priority or adjust the child's priority.",
			Fixable:      false,
		})
	}

	// 3. Lifecycle hygiene checks.
	if len(closableParent) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckClosableParent,
			Category:     nitpicking.DiagCategoryLifecycleHygiene,
			Severity:     nitpicking.DiagSeverityInfo,
			TicketIDs:    closableParent,
			Message:      "Open parent tickets have all descendants closed.",
			WhyItMatters: "Completed parent tickets remain non-ready until explicitly closed.",
			Remediation:  "Review and close the completed parent tickets.",
			Fixable:      false,
		})
	}
	if len(staleDeferred) > 0 {
		findings = append(findings, nitpicking.DiagnosticFinding{
			CheckID:      nitpicking.CheckStaleDeferred,
			Category:     nitpicking.DiagCategoryLifecycleHygiene,
			Severity:     nitpicking.DiagSeverityInfo,
			TicketIDs:    staleDeferred,
			Message:      "Deferred tickets have had no activity within the configured threshold.",
			WhyItMatters: "Stale deferred tickets may represent forgotten work or items that should be closed or reopened.",
			Remediation:  "Undefer, update, or close the stale deferred tickets.",
			Fixable:      false,
		})
	}

	slices.SortFunc(findings, compareFinding)
	return nitpicking.DiagnosticReport{Findings: findings}
}

func findNonOpenParentWithOpenDescendant(nodes map[string]hierarchy.TicketNode) []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		node := nodes[id]
		if node.State == nitpicking.StateOpen {
			continue
		}
		for _, descID := range hierarchy.Descendants(nodes, id) {
			if nodes[descID].State == nitpicking.StateOpen {
				out = append(out, id)
				break
			}
		}
	}
	return out
}

func severityRank(s nitpicking.DiagnosticSeverity) int {
	switch s {
	case nitpicking.DiagSeverityError:
		return 0
	case nitpicking.DiagSeverityWarning:
		return 1
	case nitpicking.DiagSeverityInfo:
		return 2
	default:
		return 3
	}
}

func compareFinding(a, b nitpicking.DiagnosticFinding) int {
	firstA, firstB := "", ""
	if len(a.TicketIDs) > 0 {
		firstA = a.TicketIDs[0]
	}
	if len(b.TicketIDs) > 0 {
		firstB = b.TicketIDs[0]
	}
	return cmp.Or(
		cmp.Compare(severityRank(a.Severity), severityRank(b.Severity)),
		strings.Compare(string(a.CheckID), string(b.CheckID)),
		strings.Compare(firstA, firstB),
	)
}

// PlanFix computes the deterministic, idempotent list of parent-detaching modifications
// for one of the three supported fixable checks (CORE-DIAG-003).
func PlanFix(checkID nitpicking.DiagnosticCheckID, nodes map[string]hierarchy.TicketNode) ([]nitpicking.ModifiedTicket, error) {
	var modified []nitpicking.ModifiedTicket
	switch checkID {
	case nitpicking.CheckDanglingParent:
		for _, id := range hierarchy.DetectDanglingParents(nodes) {
			modified = append(modified, nitpicking.ModifiedTicket{
				TicketID:        id,
				ClearedParentID: *nodes[id].Parent,
			})
		}
	case nitpicking.CheckParentCycle:
		for _, cycle := range hierarchy.DetectParentCycles(nodes) {
			targetID := cycle[len(cycle)-1]
			modified = append(modified, nitpicking.ModifiedTicket{
				TicketID:        targetID,
				ClearedParentID: *nodes[targetID].Parent,
			})
		}
	case nitpicking.CheckDepthExceeded:
		working := maps.Clone(nodes)
		for {
			var depth6 []string
			for id := range working {
				if d, ok := hierarchy.Depth(working, id); ok && d == nitpicking.MaxHierarchyDepth+1 {
					depth6 = append(depth6, id)
				}
			}
			if len(depth6) == 0 {
				break
			}
			slices.Sort(depth6)
			for _, id := range depth6 {
				node := working[id]
				modified = append(modified, nitpicking.ModifiedTicket{
					TicketID:        id,
					ClearedParentID: *node.Parent,
				})
				node.Parent = nil
				working[id] = node
			}
		}
	case nitpicking.CheckWorkspaceIntegrity,
		nitpicking.CheckNonOpenParentWithOpenDescendant,
		nitpicking.CheckBlockerCycle,
		nitpicking.CheckAncestorBlock,
		nitpicking.CheckDeferredBlocker,
		nitpicking.CheckClosableBlocker,
		nitpicking.CheckPriorityInversion,
		nitpicking.CheckClosableParent,
		nitpicking.CheckStaleDeferred:
		return nil, &nitpicking.Error{
			Category: nitpicking.ErrCategoryValidation,
			Message:  fmt.Sprintf("diagnostic check %q is not fixable", checkID),
			Field:    "check_id",
		}
	default:
		return nil, &nitpicking.Error{
			Category: nitpicking.ErrCategoryValidation,
			Message:  fmt.Sprintf("unknown diagnostic check %q", checkID),
			Field:    "check_id",
		}
	}

	slices.SortFunc(modified, func(a, b nitpicking.ModifiedTicket) int {
		return strings.Compare(a.TicketID, b.TicketID)
	})
	return modified, nil
}
