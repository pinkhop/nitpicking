package diagnostics

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestEvaluate_OrderingAndStaleDeferredBoundary(t *testing.T) {
	t.Parallel()

	// Given
	refTime := time.UnixMilli(1700000000000).UTC()
	exactCutoff := refTime.Add(-30 * 86400 * time.Second)
	older := exactCutoff.Add(-time.Millisecond)
	nodes := map[string]hierarchy.TicketNode{
		"PRJ-00001": {ID: "PRJ-00001", State: nitpicking.StateDeferred, Priority: nitpicking.PriorityP2},
		"PRJ-00002": {ID: "PRJ-00002", State: nitpicking.StateDeferred, Priority: nitpicking.PriorityP2},
		"PRJ-00003": {ID: "PRJ-00003", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, Parent: new("PRJ-ghost")},
	}
	maxWall := map[string]time.Time{
		"PRJ-00001": older,
		"PRJ-00002": exactCutoff,
		"PRJ-00003": refTime,
	}

	// When
	report := Evaluate(nodes, maxWall, 30, refTime)

	// Then
	if len(report.Findings) != 2 {
		t.Fatalf("expected 2 findings, got %d: %+v", len(report.Findings), report.Findings)
	}
	if report.Findings[0].CheckID != nitpicking.CheckDanglingParent || !report.Findings[0].Fixable {
		t.Fatalf("expected dangling_parent error first, got %+v", report.Findings[0])
	}
	if report.Findings[1].CheckID != nitpicking.CheckStaleDeferred {
		t.Fatalf("expected stale_deferred second, got %+v", report.Findings[1])
	}
	if diff := cmp.Diff([]string{"PRJ-00001"}, report.Findings[1].TicketIDs); diff != "" {
		t.Fatalf("stale_deferred ticket_ids mismatch (-want +got):\n%s", diff)
	}
}

func TestPlanFix_MultiPassDepthExceeded(t *testing.T) {
	t.Parallel()

	// Given: an 11-level chain (depth 1..11)
	nodes := make(map[string]hierarchy.TicketNode, 11)
	for i := 1; i <= 11; i++ {
		id := fmt.Sprintf("PRJ-%05d", i)
		var parent *string
		if i > 1 {
			parent = new(fmt.Sprintf("PRJ-%05d", i-1))
		}
		nodes[id] = hierarchy.TicketNode{
			ID:       id,
			State:    nitpicking.StateOpen,
			Priority: nitpicking.PriorityP2,
			Parent:   parent,
		}
	}

	// When
	mods, err := PlanFix(nitpicking.CheckDepthExceeded, nodes)
	// Then
	if err != nil {
		t.Fatalf("PlanFix() unexpected error: %v", err)
	}
	want := []nitpicking.ModifiedTicket{
		{TicketID: "PRJ-00006", ClearedParentID: "PRJ-00005"},
		{TicketID: "PRJ-00011", ClearedParentID: "PRJ-00010"},
	}
	if diff := cmp.Diff(want, mods); diff != "" {
		t.Fatalf("PlanFix() mismatch (-want +got):\n%s", diff)
	}
}
