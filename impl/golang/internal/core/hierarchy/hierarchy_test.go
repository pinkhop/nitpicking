package hierarchy

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestEvaluateReadiness_SimultaneousConditionsWithoutMasking(t *testing.T) {
	t.Parallel()

	// Given
	nodes := map[string]TicketNode{
		"PRJ-blk01": {ID: "PRJ-blk01", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen},
		"PRJ-blk02": {ID: "PRJ-blk02", Priority: nitpicking.PriorityP2, State: nitpicking.StateDeferred},
		"PRJ-blkcl": {ID: "PRJ-blkcl", Priority: nitpicking.PriorityP2, State: nitpicking.StateClosed},
		"PRJ-root0": {ID: "PRJ-root0", Priority: nitpicking.PriorityP2, State: nitpicking.StateDeferred},
		"PRJ-par01": {
			ID:        "PRJ-par01",
			Priority:  nitpicking.PriorityP2,
			State:     nitpicking.StateOpen,
			Parent:    new("PRJ-root0"),
			BlockedBy: []string{"PRJ-blk02"},
		},
		"PRJ-focus": {
			ID:        "PRJ-focus",
			Priority:  nitpicking.PriorityP2,
			State:     nitpicking.StateOpen,
			Parent:    new("PRJ-par01"),
			Claimed:   true,
			BlockedBy: []string{"PRJ-blk01", "PRJ-blkcl", "PRJ-del99"},
		},
		"PRJ-chd01": {ID: "PRJ-chd01", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen, Parent: new("PRJ-focus")},
		"PRJ-chd02": {ID: "PRJ-chd02", Priority: nitpicking.PriorityP2, State: nitpicking.StateDeferred, Parent: new("PRJ-focus")},
	}

	// When
	ready, reasons := EvaluateReadiness(nodes, "PRJ-focus")

	// Then
	if ready {
		t.Fatalf("EvaluateReadiness() = true, want false")
	}
	wantReasons := []nitpicking.ReasonNotReady{
		nitpicking.ReasonClaimed,
		nitpicking.ReasonBlocked,
		nitpicking.ReasonAncestorBlocked,
		nitpicking.ReasonAncestorDeferred,
		nitpicking.ReasonDescendantsOpen,
		nitpicking.ReasonDescendantsDeferred,
	}
	if diff := cmp.Diff(wantReasons, reasons); diff != "" {
		t.Fatalf("reasons mismatch (-want +got):\n%s", diff)
	}
}

func TestDetectParentCycles_ExcludesNonCyclicHangingDescendants(t *testing.T) {
	t.Parallel()

	// Given
	nodes := map[string]TicketNode{
		"PRJ-00001": {ID: "PRJ-00001", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, Parent: new("PRJ-00002")},
		"PRJ-00002": {ID: "PRJ-00002", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, Parent: new("PRJ-00001")},
		"PRJ-00003": {ID: "PRJ-00003", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, Parent: new("PRJ-00001")},
	}

	// When
	cycles := DetectParentCycles(nodes)
	_, hasDepth := Depth(nodes, "PRJ-00003")

	// Then
	want := [][]string{{"PRJ-00001", "PRJ-00002"}}
	if diff := cmp.Diff(want, cycles); diff != "" {
		t.Fatalf("cycles mismatch (-want +got):\n%s", diff)
	}
	if hasDepth {
		t.Fatalf("Depth(PRJ-00003) should be undefined for cyclic ancestor")
	}
}

func TestDetectBlockerCycles_TarjanSCCWithExcludeClosed(t *testing.T) {
	t.Parallel()

	// Given
	nodes := map[string]TicketNode{
		"PRJ-a0001": {ID: "PRJ-a0001", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, BlockedBy: []string{"PRJ-a0002"}},
		"PRJ-a0002": {ID: "PRJ-a0002", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, BlockedBy: []string{"PRJ-a0001"}},
		"PRJ-c0001": {ID: "PRJ-c0001", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, BlockedBy: []string{"PRJ-c0002"}},
		"PRJ-c0002": {ID: "PRJ-c0002", State: nitpicking.StateClosed, Priority: nitpicking.PriorityP2, BlockedBy: []string{"PRJ-c0001"}},
	}

	// When
	openOnly := DetectBlockerCycles(nodes, true)
	allCycles := DetectBlockerCycles(nodes, false)

	// Then
	if diff := cmp.Diff([][]string{{"PRJ-a0001", "PRJ-a0002"}}, openOnly); diff != "" {
		t.Fatalf("openOnly SCC mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([][]string{{"PRJ-a0001", "PRJ-a0002"}, {"PRJ-c0001", "PRJ-c0002"}}, allCycles); diff != "" {
		t.Fatalf("allCycles SCC mismatch (-want +got):\n%s", diff)
	}
}

func TestBuildTicketTree_CyclicAncestryDoesNotDuplicateAsDescendant(t *testing.T) {
	t.Parallel()

	// Given
	nodes := map[string]TicketNode{
		"PRJ-00010": {ID: "PRJ-00010", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, Parent: new("PRJ-00020")},
		"PRJ-00020": {ID: "PRJ-00020", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, Parent: new("PRJ-00010")},
		"PRJ-00030": {ID: "PRJ-00030", State: nitpicking.StateOpen, Priority: nitpicking.PriorityP2, Parent: new("PRJ-00020")},
	}
	full := map[string]nitpicking.Ticket{
		"PRJ-00010": {ID: "PRJ-00010"},
		"PRJ-00020": {ID: "PRJ-00020"},
		"PRJ-00030": {ID: "PRJ-00030"},
	}

	// When
	tree := BuildTicketTree(full, nodes, "PRJ-00020", false)

	// Then
	if !tree.CycleTerminated || tree.CycleTargetID != "PRJ-00020" {
		t.Fatalf("expected CycleTerminated=true CycleTargetID=PRJ-00020, got (%v, %q)", tree.CycleTerminated, tree.CycleTargetID)
	}
	if diff := cmp.Diff([]string{"PRJ-00010", "PRJ-00020"}, tree.AncestryPathIDs); diff != "" {
		t.Fatalf("AncestryPathIDs mismatch (-want +got):\n%s", diff)
	}
	if len(tree.Root.Children) != 1 || tree.Root.Children[0].Ticket.ID != "PRJ-00020" {
		t.Fatalf("expected PRJ-00020 as sole child of PRJ-00010, got %+v", tree.Root.Children)
	}
	focusNode := tree.Root.Children[0]
	if len(focusNode.Children) != 1 || focusNode.Children[0].Ticket.ID != "PRJ-00030" {
		t.Fatalf("expected only PRJ-00030 under focus PRJ-00020 (no duplicate PRJ-00010), got %+v", focusNode.Children)
	}
}

func TestCompareTicketOrder_PriorityThenCanonicalIDIgnoresCreatedAt(t *testing.T) {
	t.Parallel()

	// Given: tickets across priorities and same-priority canonical IDs
	highUrgency := TicketNode{ID: "PRJ-z9999", Priority: nitpicking.PriorityP0}
	lowerID := TicketNode{ID: "PRJ-a0001", Priority: nitpicking.PriorityP1}
	higherID := TicketNode{ID: "PRJ-z0001", Priority: nitpicking.PriorityP1}

	// When / Then
	if got := CompareTicketOrder(highUrgency, lowerID); got >= 0 {
		t.Fatalf("CompareTicketOrder(P0, P1) = %d, want < 0", got)
	}
	if got := CompareTicketOrder(lowerID, higherID); got >= 0 {
		t.Fatalf("CompareTicketOrder(PRJ-a0001, PRJ-z0001) = %d, want < 0", got)
	}
}

func TestChildrenMap_OrdersByPriorityThenCanonicalID(t *testing.T) {
	t.Parallel()

	// Given: a parent with P1 children and a P0 child
	parentID := "PRJ-root1"
	nodes := map[string]TicketNode{
		parentID:    {ID: parentID, Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen},
		"PRJ-z0001": {ID: "PRJ-z0001", Priority: nitpicking.PriorityP1, State: nitpicking.StateOpen, Parent: &parentID},
		"PRJ-a0001": {ID: "PRJ-a0001", Priority: nitpicking.PriorityP1, State: nitpicking.StateOpen, Parent: &parentID},
		"PRJ-p0001": {ID: "PRJ-p0001", Priority: nitpicking.PriorityP0, State: nitpicking.StateOpen, Parent: &parentID},
	}

	// When
	children := ChildrenMap(nodes)

	// Then
	want := []string{"PRJ-p0001", "PRJ-a0001", "PRJ-z0001"}
	if diff := cmp.Diff(want, children[parentID]); diff != "" {
		t.Fatalf("ChildrenMap order mismatch (-want +got):\n%s", diff)
	}
}
