package core

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// generatedHistories is how many random multi-replica histories each property
// test checks. Seeds are fixed, so a failure names a seed that reproduces it.
const generatedHistories = 150

var compareReducedState = cmp.AllowUnexported(crdt.ReducedComment{})

// historyShape sets how many tickets the generated replicas share, how many
// random steps build their histories, and whether field updates write parents
// instead of titles and descriptions.
type historyShape struct {
	tickets      int
	steps        int
	writeParents bool
}

// conflictHistories crowds writes onto few tickets, so that every kind of merge
// conflict occurs. It writes no parents, because a merge report lists hierarchy
// anomalies even when the merge adds nothing.
var conflictHistories = historyShape{tickets: 3, steps: 40}

// historyGenerator grows the operation sets of several replicas that edit the
// same tickets independently and occasionally pull each other's work.
type historyGenerator struct {
	shape     historyShape
	rng       *rand.Rand
	authors   []string
	ticketIDs []string // In ascending order, as relationship endpoints require.
	replicas  [][]crdt.Operation
	nextID    int
}

func generateReplicaHistories(seed uint64, shape historyShape) [][]crdt.Operation {
	g := &historyGenerator{
		shape:   shape,
		rng:     rand.New(rand.NewPCG(seed, 0)),
		authors: []string{"alice", "bob", "carol"},
	}
	var base []crdt.Operation
	for i := range shape.tickets {
		letter := string(rune('a' + i))
		ticketID := "FOO-" + strings.Repeat(letter, 6)
		g.ticketIDs = append(g.ticketIDs, ticketID)
		base = append(base, createTicket("root-"+letter, ticketID, uint64(i+1)))
	}
	for range g.authors {
		g.replicas = append(g.replicas, slices.Clone(base))
	}
	for range shape.steps {
		replica := g.rng.IntN(len(g.replicas))
		if g.rng.IntN(10) == 0 {
			g.pull(replica, g.rng.IntN(len(g.replicas)))
			continue
		}
		g.write(replica)
	}
	return g.replicas
}

func (g *historyGenerator) pull(into, from int) {
	known := make(map[string]bool)
	for _, op := range g.replicas[into] {
		known[op.OpID] = true
	}
	for _, op := range g.replicas[from] {
		if !known[op.OpID] {
			g.replicas[into] = append(g.replicas[into], op)
		}
	}
}

// write appends one valid operation that uses only what the replica has seen.
// Two replicas can reach the same clock value, which exercises stamp ties.
func (g *historyGenerator) write(replica int) {
	ops := g.replicas[replica]
	seen := crdt.Reduce(ops)
	live := slices.Sorted(maps.Keys(seen.Tickets))
	if len(live) == 0 {
		return
	}
	ticket := seen.Tickets[live[g.rng.IntN(len(live))]]

	g.nextID++
	op := crdt.Operation{
		OpID:      fmt.Sprintf("op-%03d", g.nextID),
		ReplicaID: "replica-" + g.authors[replica],
		Author:    g.authors[replica],
		TicketID:  ticket.TicketID,
	}
	for _, known := range ops {
		op.HLC.PhysicalMS = max(op.HLC.PhysicalMS, known.HLC.PhysicalMS)
	}
	op.HLC.PhysicalMS += 1 + g.rng.Uint64N(3)
	op.WallTimeMS = op.HLC.PhysicalMS + wallClockLeadMS

	root := seen.OpsByID[ticket.CreateOpID]
	switch choice := g.rng.IntN(20); {
	case choice < 6:
		fields := []crdt.FieldName{crdt.FieldTitle, crdt.FieldDescription}
		if g.shape.writeParents {
			fields = []crdt.FieldName{crdt.FieldParent}
		}
		field := fields[g.rng.IntN(len(fields))]
		op.OpType = crdt.OpFieldUpdate
		op.Payload = crdt.Payload{Field: field, FieldValue: new(op.OpID)}
		if field == crdt.FieldParent {
			op.Payload.FieldValue = g.pickHierarchyParent(op.TicketID)
		}
		op.CausalParent = g.pickParent(&root, ops, func(candidate crdt.Operation) bool {
			return candidate.OpType == crdt.OpFieldUpdate && candidate.TicketID == op.TicketID && candidate.Payload.Field == field
		})
	case choice < 9:
		op.OpType = crdt.OpStateSet
		op.Payload.State = []crdt.State{crdt.StateOpen, crdt.StateDeferred, crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed}[g.rng.IntN(5)]
		op.CausalParent = g.pickParent(&root, ops, func(candidate crdt.Operation) bool {
			return candidate.OpType == crdt.OpStateSet && candidate.TicketID == op.TicketID && candidate.Payload.State != crdt.StateClosed
		})
	case choice < 12:
		op.OpType = crdt.OpLabelSet
		op.Payload = crdt.Payload{LabelKey: "env", LabelValue: op.OpID}
		parentID := g.pickParent(&root, ops, func(candidate crdt.Operation) bool {
			return (candidate.OpType == crdt.OpLabelSet || candidate.OpType == crdt.OpLabelRemove) && candidate.TicketID == op.TicketID
		})
		op.CausalParent = parentID
		if seen.OpsByID[*parentID].OpType == crdt.OpLabelSet && g.rng.IntN(2) == 0 {
			op.OpType = crdt.OpLabelRemove
			op.Payload = crdt.Payload{LabelKey: "ENV"}
		}
	case choice < 16:
		g.writeRelationship(&op, ops, seen)
	case choice < 18:
		op.OpType = crdt.OpCommentAdd
		op.CausalParent = &root.OpID
		op.Payload = crdt.Payload{
			CommentID:       fmt.Sprintf("%s-c%06d", op.TicketID, g.nextID),
			CommentBody:     "Comment",
			ObservedSlotOps: observedSlotOpsForComment(op.TicketID, ticket, seen),
		}
	case choice < 19:
		var targets []string
		for _, candidate := range ops {
			switch candidate.OpType {
			case crdt.OpTicketCreate, crdt.OpTicketDelete, crdt.OpBranchDismiss:
			default:
				targets = append(targets, candidate.OpID)
			}
		}
		if len(targets) == 0 {
			return
		}
		op.OpType = crdt.OpBranchDismiss
		op.TicketID = ""
		op.CausalParent = &targets[g.rng.IntN(len(targets))]
	default:
		if g.rng.IntN(3) != 0 {
			return // Keep deletions rare so that other conflicts have tickets to occur on.
		}
		op.OpType = crdt.OpTicketDelete
		op.CausalParent = &root.OpID
		op.Payload.ObservedLeafOps = observedLeafOpsForDelete(op.TicketID, ticket, seen)
	}
	g.replicas[replica] = append(ops, op)
}

// writeRelationship turns op into a write to a random pair's blocking or
// related_to slot. A write must differ from its parent, and the first write of a
// slot cannot be a removal.
func (g *historyGenerator) writeRelationship(op *crdt.Operation, ops []crdt.Operation, seen crdt.ReducedState) {
	var pairs [][2]string
	for i, first := range g.ticketIDs {
		for _, second := range g.ticketIDs[i+1:] {
			pairs = append(pairs, [2]string{first, second})
		}
	}
	op.TicketID = ""
	op.Endpoints = pairs[g.rng.IntN(len(pairs))]
	op.OpType = []crdt.OpType{crdt.OpBlockingSet, crdt.OpRelatedSet}[g.rng.IntN(2)]
	op.CausalParent = g.pickParent(nil, ops, func(candidate crdt.Operation) bool {
		return candidate.OpType == op.OpType && candidate.Endpoints == op.Endpoints
	})

	parentDirection, parentState := crdt.BlockingNone, crdt.RelatedAbsent
	if op.CausalParent != nil {
		parent := seen.OpsByID[*op.CausalParent]
		parentDirection, parentState = parent.Payload.BlockingDirection, parent.Payload.RelatedState
	}
	if op.OpType == crdt.OpRelatedSet {
		op.Payload.RelatedState = crdt.RelatedPresent
		if parentState == crdt.RelatedPresent {
			op.Payload.RelatedState = crdt.RelatedAbsent
		}
		return
	}
	directions := slices.DeleteFunc(
		[]crdt.BlockingDirection{crdt.BlockingNone, crdt.BlockingABlockedByB, crdt.BlockingBBlockedByA},
		func(direction crdt.BlockingDirection) bool { return direction == parentDirection })
	op.Payload.BlockingDirection = directions[g.rng.IntN(len(directions))]
}

// pickHierarchyParent chooses any other ticket, or nil to clear the parent. The
// choice may be deleted or a descendant, because merging replicas can leave a
// ticket under a missing parent or in a cycle even though no command allows it.
func (g *historyGenerator) pickHierarchyParent(ticketID string) *string {
	candidates := []*string{nil}
	for _, id := range g.ticketIDs {
		if id != ticketID {
			candidates = append(candidates, new(id))
		}
	}
	return candidates[g.rng.IntN(len(candidates))]
}

// pickParent chooses any earlier write of a slot, or the slot's root. A nil root
// stands for a relationship slot's implicit root.
func (g *historyGenerator) pickParent(root *crdt.Operation, ops []crdt.Operation, writesSlot func(crdt.Operation) bool) *string {
	candidates := []*string{nil}
	if root != nil {
		candidates[0] = &root.OpID
	}
	for _, op := range ops {
		if writesSlot(op) {
			candidates = append(candidates, new(op.OpID))
		}
	}
	return candidates[g.rng.IntN(len(candidates))]
}

// inputOrders lists every order in which three bundles can be merged.
var inputOrders = [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}

func TestMergedState_AnyOrderGroupingOrRepetition_IsIdentical(t *testing.T) {
	t.Parallel()

	for seed := range uint64(generatedHistories) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()

			// Given
			replicas := generateReplicaHistories(seed, conflictHistories)
			union := requireValidUnion(t, replicas...)
			want := crdt.Reduce(union)

			// When
			got := make(map[string]crdt.ReducedState)
			for _, order := range inputOrders {
				first, second, third := replicas[order[0]], replicas[order[1]], replicas[order[2]]
				leftGrouped := requireValidUnion(t, requireValidUnion(t, first, second), third)
				rightGrouped := requireValidUnion(t, first, requireValidUnion(t, second, third))
				repeated := requireValidUnion(t, leftGrouped, second, leftGrouped)
				got[fmt.Sprintf("order %v, first two merged first", order)] = crdt.Reduce(leftGrouped)
				got[fmt.Sprintf("order %v, last two merged first", order)] = crdt.Reduce(rightGrouped)
				got[fmt.Sprintf("order %v, merged again", order)] = crdt.Reduce(repeated)
			}
			// The same set straight from storage, in no particular order.
			unordered := slices.Clone(union)
			rng := rand.New(rand.NewPCG(seed, 1))
			rng.Shuffle(len(unordered), func(i, j int) { unordered[i], unordered[j] = unordered[j], unordered[i] })
			got["operations shuffled"] = crdt.Reduce(unordered)

			// Then
			for how, state := range got {
				if diff := cmp.Diff(want, state, compareReducedState); diff != "" {
					t.Fatalf("%s: reduced state differs (-want +got):\n%s", how, diff)
				}
			}
		})
	}
}

func TestBuildMergeReport_RemergingAnInput_ReportsNothingNew(t *testing.T) {
	t.Parallel()

	for seed := range uint64(generatedHistories) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()

			// Given
			replicas := generateReplicaHistories(seed, conflictHistories)
			union := requireValidUnion(t, replicas...)

			// When
			report := BuildMergeReport(union, replicas[1])

			// Then
			want := MergeReport{
				AlreadyPresent:   len(replicas[1]),
				LocalOnlyCount:   len(union) - len(replicas[1]),
				TotalCombinedOps: len(union),
			}
			if diff := cmp.Diff(want, report); diff != "" {
				t.Fatalf("report mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestReports_GeneratedHistories_NameTheWriteThatWon(t *testing.T) {
	t.Parallel()

	// Every conflict category must occur in the generated histories; otherwise
	// the checks below would pass without checking anything.
	mergeCategories := make(map[string]int)
	combineCategories := make(map[string]int)

	for seed := range uint64(generatedHistories) {
		// Given
		replicas := generateReplicaHistories(seed, conflictHistories)
		local, incoming := replicas[0], replicas[1]
		mergedUnion := requireValidUnion(t, local, incoming)
		merged := crdt.Reduce(mergedUnion)
		combinedUnion := requireValidUnion(t, replicas...)
		combined := crdt.Reduce(combinedUnion)

		// When
		mergeReport := BuildMergeReport(local, incoming)
		mergeReportAgain := BuildMergeReport(local, incoming)
		var combineReports []MergeReport
		for _, order := range inputOrders {
			inputs := [][]crdt.Operation{replicas[order[0]], replicas[order[1]], replicas[order[2]]}
			combineReports = append(combineReports, BuildCombineReport(asBundles(inputs), combinedUnion))
		}

		// Then
		if diff := cmp.Diff(mergeReport, mergeReportAgain); diff != "" {
			t.Fatalf("seed %d: identical merges reported differently:\n%s", seed, diff)
		}
		for _, c := range mergeReport.Conflicts {
			mergeCategories[c.Category]++
			if !strings.HasPrefix(c.Category, "concurrent_") {
				continue
			}
			winningPath := slotOf(merged, c).WinningPathIDs
			if !winningPath[c.Winner.OpID] {
				t.Fatalf("seed %d: merge winner %s is not on the merged winning path: %s", seed, c.Winner.OpID, describeConflicts([]ConflictRecord{c}))
			}
			for _, loser := range c.Losers {
				if winningPath[loser.OpID] {
					t.Fatalf("seed %d: merge loser %s is on the merged winning path: %s", seed, loser.OpID, describeConflicts([]ConflictRecord{c}))
				}
			}
		}
		for i, report := range combineReports {
			if diff := cmp.Diff(combineReports[0].Conflicts, report.Conflicts); diff != "" {
				t.Fatalf("seed %d: combining in order %v reported different conflicts:\n%s", seed, inputOrders[i], diff)
			}
			if diff := cmp.Diff(combineReports[0].DivergedComments, report.DivergedComments); diff != "" {
				t.Fatalf("seed %d: combining in order %v reported different diverged comments:\n%s", seed, inputOrders[i], diff)
			}
		}
		for _, c := range combineReports[0].Conflicts {
			combineCategories[c.Category]++
			if !strings.HasPrefix(c.Category, "concurrent_") {
				continue
			}
			if want := slotOf(combined, c).WinningEnd.OpID; c.Winner.OpID != want {
				t.Fatalf("seed %d: combine winner is %s, but %s holds the final value: %s", seed, c.Winner.OpID, want, describeConflicts([]ConflictRecord{c}))
			}
		}
	}

	wantCategories := []string{
		"concurrent_field_write", "concurrent_label_write", "concurrent_relationship_write",
		"concurrent_state_write", "superseded_by_close", "superseded_by_delete",
	}
	if diff := cmp.Diff(wantCategories, slices.Sorted(maps.Keys(mergeCategories))); diff != "" {
		t.Errorf("merge conflict categories exercised (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantCategories, slices.Sorted(maps.Keys(combineCategories))); diff != "" {
		t.Errorf("combine conflict categories exercised (-want +got):\n%s", diff)
	}
}

// slotOf finds the reduced slot that a concurrent_* conflict describes.
func slotOf(state crdt.ReducedState, c ConflictRecord) crdt.SlotOutcome {
	switch c.Category {
	case "concurrent_field_write":
		return state.Tickets[c.TicketID].FieldSlots[crdt.FieldName(c.FieldOrKey)]
	case "concurrent_state_write":
		return state.Tickets[c.TicketID].StateSlot
	case "concurrent_label_write":
		return state.Tickets[c.TicketID].LabelSlots[c.FieldOrKey]
	default:
		if c.FieldOrKey == "blocking" {
			return state.BlockingSlots[c.Pair]
		}
		return state.RelatedSlots[c.Pair]
	}
}
