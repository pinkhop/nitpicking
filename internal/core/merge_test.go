package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

const (
	ticketA = "FOO-aaaaaa"
	ticketB = "FOO-bbbbbb"
)

// wallClockLeadMS separates each operation's wall time from its HLC, so a
// report that confuses the two clocks fails the tests.
const wallClockLeadMS = 1000

// repeatedRuns is how often a test rebuilds a report to expose results that
// depend on Go's randomized map iteration.
const repeatedRuns = 100

func newOp(opID, parentOpID, author string, ms uint64, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
	op := crdt.Operation{
		OpID:       opID,
		ReplicaID:  "replica-" + author,
		HLC:        crdt.HLC{PhysicalMS: ms},
		WallTimeMS: ms + wallClockLeadMS,
		Author:     author,
		OpType:     opType,
		Payload:    payload,
	}
	if parentOpID != "" {
		op.CausalParent = &parentOpID
	}
	return op
}

func createTicket(opID, ticketID string, ms uint64) crdt.Operation {
	op := newOp(opID, "", "alice", ms, crdt.OpTicketCreate, crdt.Payload{
		Title:    "Base",
		Priority: crdt.PriorityP2,
		State:    crdt.StateOpen,
	})
	op.TicketID = ticketID
	return op
}

func onTicket(ticketID, opID, parentOpID, author string, ms uint64, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
	op := newOp(opID, parentOpID, author, ms, opType, payload)
	op.TicketID = ticketID
	return op
}

func setTitle(ticketID, opID, parentOpID, author string, ms uint64, title string) crdt.Operation {
	return onTicket(ticketID, opID, parentOpID, author, ms, crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldTitle, FieldValue: &title})
}

func setState(opID, parentOpID, author string, ms uint64, state crdt.State) crdt.Operation {
	return onTicket(ticketA, opID, parentOpID, author, ms, crdt.OpStateSet, crdt.Payload{State: state})
}

func setLabel(opID, parentOpID, author string, ms uint64, key, value string) crdt.Operation {
	return onTicket(ticketA, opID, parentOpID, author, ms, crdt.OpLabelSet, crdt.Payload{LabelKey: key, LabelValue: value})
}

func removeLabel(opID, parentOpID, author string, ms uint64, key string) crdt.Operation {
	return onTicket(ticketA, opID, parentOpID, author, ms, crdt.OpLabelRemove, crdt.Payload{LabelKey: key})
}

func addComment(opID, rootOpID, author string, ms uint64, commentID string, observedSlotOps ...string) crdt.Operation {
	return onTicket(ticketA, opID, rootOpID, author, ms, crdt.OpCommentAdd, crdt.Payload{
		CommentID:       commentID,
		CommentBody:     "Comment",
		ObservedSlotOps: observedSlotOps,
	})
}

func deleteTicket(ticketID, opID, rootOpID, author string, ms uint64, observedLeafOps ...string) crdt.Operation {
	return onTicket(ticketID, opID, rootOpID, author, ms, crdt.OpTicketDelete, crdt.Payload{ObservedLeafOps: observedLeafOps})
}

// setBlocking and setRelated write a relationship slot of the pair {ticketA, ticketB}.
func setBlocking(opID, parentOpID, author string, ms uint64, direction crdt.BlockingDirection) crdt.Operation {
	op := newOp(opID, parentOpID, author, ms, crdt.OpBlockingSet, crdt.Payload{BlockingDirection: direction})
	op.Endpoints = [2]string{ticketA, ticketB}
	return op
}

func setRelated(opID, parentOpID, author string, ms uint64, state crdt.RelatedState) crdt.Operation {
	op := newOp(opID, parentOpID, author, ms, crdt.OpRelatedSet, crdt.Payload{RelatedState: state})
	op.Endpoints = [2]string{ticketA, ticketB}
	return op
}

func dismiss(opID, targetOpID, author string, ms uint64) crdt.Operation {
	return newOp(opID, targetOpID, author, ms, crdt.OpBranchDismiss, crdt.Payload{})
}

// requireValidUnion fails the test when the inputs could not come from real
// bundles, and returns their deduplicated union.
func requireValidUnion(t *testing.T, inputs ...[]crdt.Operation) []crdt.Operation {
	t.Helper()
	_, union, err := crdt.ValidateMergeUnion(asBundles(inputs)...)
	if err != nil {
		t.Fatalf("precondition failed: the operation sets do not form a valid merge: %v", err)
	}
	return union
}

func asBundles(inputs [][]crdt.Operation) []crdt.Bundle {
	bundles := make([]crdt.Bundle, 0, len(inputs))
	for _, ops := range inputs {
		bundles = append(bundles, crdt.Bundle{Version: 1, Prefix: "FOO", Operations: ops})
	}
	return bundles
}

// describeConflicts renders every reported fact of each conflict on one line:
//
//	<category> <ticket or pair>[ <part>]: <winner> beat <loser>, <loser>
//
// where each side reads <side> <author>@<wall time> <op_id>=<value>.
func describeConflicts(conflicts []ConflictRecord) []string {
	lines := make([]string, 0, len(conflicts))
	for _, c := range conflicts {
		scope := c.TicketID
		if c.Pair != [2]string{} {
			scope = c.Pair[0] + "+" + c.Pair[1]
		}
		if c.FieldOrKey != "" {
			scope += " " + c.FieldOrKey
		}
		losers := make([]string, 0, len(c.Losers))
		for _, loser := range c.Losers {
			losers = append(losers, describeSide(loser))
		}
		lines = append(lines, fmt.Sprintf("%s %s: %s beat %s",
			c.Category, scope, describeSide(c.Winner), strings.Join(losers, ", ")))
	}
	return lines
}

func describeSide(info ConflictOpInfo) string {
	return fmt.Sprintf("%s %s@%d %s=%s", info.Side, info.Author, info.WallTimeMS, info.OpID, info.Value)
}

func TestBuildMergeReport_SlotWithSeveralForks_ReportsTheBranchThatWonTheMerge(t *testing.T) {
	t.Parallel()

	local := []crdt.Operation{
		createTicket("root", ticketA, 1),
		setTitle(ticketA, "A1", "root", "alice", 10, "Local first"),
		setTitle(ticketA, "A2", "A1", "alice", 20, "Local second"),
	}

	cases := []struct {
		name      string
		incoming  []crdt.Operation
		wantTitle string
		want      string
	}{
		{
			name: "incoming wins the first fork so the second fork is on a losing branch",
			incoming: []crdt.Operation{
				local[0], local[1],
				setTitle(ticketA, "B1", "root", "bob", 30, "Incoming at root"),
				setTitle(ticketA, "C1", "A1", "bob", 25, "Incoming at A1"),
			},
			wantTitle: "Incoming at root",
			want:      "concurrent_field_write FOO-aaaaaa title: incoming bob@1030 B1=Incoming at root beat local alice@1010 A1=Local first",
		},
		{
			name: "local wins the first fork and incoming wins the second",
			incoming: []crdt.Operation{
				local[0], local[1],
				setTitle(ticketA, "B1", "root", "bob", 5, "Incoming at root"),
				setTitle(ticketA, "C1", "A1", "bob", 25, "Incoming at A1"),
			},
			wantTitle: "Incoming at A1",
			want:      "concurrent_field_write FOO-aaaaaa title: incoming bob@1025 C1=Incoming at A1 beat incoming bob@1005 B1=Incoming at root, local alice@1020 A2=Local second",
		},
		{
			name: "local wins both forks",
			incoming: []crdt.Operation{
				local[0], local[1],
				setTitle(ticketA, "B1", "root", "bob", 5, "Incoming at root"),
				setTitle(ticketA, "C1", "A1", "bob", 15, "Incoming at A1"),
			},
			wantTitle: "Local second",
			want:      "concurrent_field_write FOO-aaaaaa title: local alice@1020 A2=Local second beat incoming bob@1005 B1=Incoming at root, incoming bob@1015 C1=Incoming at A1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			union := requireValidUnion(t, local, tc.incoming)
			if got := crdt.Reduce(union).Tickets[ticketA].Title; got != tc.wantTitle {
				t.Fatalf("precondition failed: merged title = %q, want %q", got, tc.wantTitle)
			}

			// When
			var reports [][]string
			for range repeatedRuns {
				reports = append(reports, describeConflicts(BuildMergeReport(local, tc.incoming).Conflicts))
			}

			// Then
			for run, got := range reports {
				if diff := cmp.Diff([]string{tc.want}, got); diff != "" {
					t.Fatalf("run %d: conflicts mismatch (-want +got):\n%s", run, diff)
				}
			}
		})
	}
}

func TestBuildCombineReport_LosingBranchesAtSeveralDepths_ReportsTheFinalWinningValue(t *testing.T) {
	t.Parallel()

	root := createTicket("root", ticketA, 1)
	a1 := setTitle(ticketA, "A1", "root", "alice", 10, "A1 title")

	cases := []struct {
		name      string
		inputs    [][]crdt.Operation
		wantTitle string
		want      string
	}{
		{
			name: "winning branch continues past the fork",
			inputs: [][]crdt.Operation{
				{root, a1},
				{
					root,
					setTitle(ticketA, "B1", "root", "bob", 30, "B1 title"),
					setTitle(ticketA, "B2", "B1", "bob", 40, "B2 title"),
				},
			},
			wantTitle: "B2 title",
			want:      "concurrent_field_write FOO-aaaaaa title: input bob@1040 B2=B2 title beat input alice@1010 A1=A1 title",
		},
		{
			name: "winning path has a fork at two depths",
			inputs: [][]crdt.Operation{
				{root, a1, setTitle(ticketA, "A2", "A1", "alice", 20, "A2 title")},
				{root, a1, setTitle(ticketA, "C1", "A1", "carol", 25, "C1 title")},
				{root, setTitle(ticketA, "B1", "root", "bob", 5, "B1 title")},
			},
			wantTitle: "C1 title",
			want:      "concurrent_field_write FOO-aaaaaa title: input carol@1025 C1=C1 title beat input bob@1005 B1=B1 title, input alice@1020 A2=A2 title",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			union := requireValidUnion(t, tc.inputs...)
			if got := crdt.Reduce(union).Tickets[ticketA].Title; got != tc.wantTitle {
				t.Fatalf("precondition failed: combined title = %q, want %q", got, tc.wantTitle)
			}

			// When
			var reports [][]string
			for range repeatedRuns {
				reports = append(reports, describeConflicts(BuildCombineReport(asBundles(tc.inputs), union).Conflicts))
			}

			// Then
			for run, got := range reports {
				if diff := cmp.Diff([]string{tc.want}, got); diff != "" {
					t.Fatalf("run %d: conflicts mismatch (-want +got):\n%s", run, diff)
				}
			}
		})
	}
}

// conflictCase is one pair of histories. The same pair is reported twice: as a
// merge of incoming into local, and as a combine of two input bundles.
type conflictCase struct {
	name        string
	local       []crdt.Operation
	incoming    []crdt.Operation
	wantMerge   []string
	wantCombine []string
}

func runConflictCases(t *testing.T, cases []conflictCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name+"/merge", func(t *testing.T) {
			t.Parallel()
			// Given
			requireValidUnion(t, tc.local, tc.incoming)
			// When
			var reports [][]string
			for range repeatedRuns {
				reports = append(reports, describeConflicts(BuildMergeReport(tc.local, tc.incoming).Conflicts))
			}
			// Then
			requireEveryReport(t, tc.wantMerge, reports)
		})
		t.Run(tc.name+"/combine", func(t *testing.T) {
			t.Parallel()
			// Given
			inputs := [][]crdt.Operation{tc.local, tc.incoming}
			union := requireValidUnion(t, inputs...)
			// When
			var reports [][]string
			for range repeatedRuns {
				reports = append(reports, describeConflicts(BuildCombineReport(asBundles(inputs), union).Conflicts))
			}
			// Then
			requireEveryReport(t, tc.wantCombine, reports)
		})
	}
}

// requireEveryReport checks that repeated builds of one report all match want,
// where a nil want means no conflicts.
func requireEveryReport(t *testing.T, want []string, reports [][]string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	for run, got := range reports {
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("run %d: conflicts mismatch (-want +got):\n%s", run, diff)
		}
	}
}

func TestConflictReports_SupersededByDelete(t *testing.T) {
	t.Parallel()

	rootA := createTicket("rootA", ticketA, 1)
	rootB := createTicket("rootB", ticketB, 2)

	runConflictCases(t, []conflictCase{
		{
			name:        "incoming delete did not observe a local edit",
			local:       []crdt.Operation{rootA, setTitle(ticketA, "E1", "rootA", "alice", 10, "Unseen")},
			incoming:    []crdt.Operation{rootA, deleteTicket(ticketA, "D1", "rootA", "bob", 20, "rootA")},
			wantMerge:   []string{"superseded_by_delete FOO-aaaaaa: incoming bob@1020 D1=deleted beat local alice@1010 E1=Unseen"},
			wantCombine: []string{"superseded_by_delete FOO-aaaaaa: input bob@1020 D1=deleted beat input alice@1010 E1=Unseen"},
		},
		{
			name:  "local delete did not observe incoming edits",
			local: []crdt.Operation{rootA, deleteTicket(ticketA, "D1", "rootA", "alice", 10, "rootA")},
			incoming: []crdt.Operation{
				rootA,
				setTitle(ticketA, "E1", "rootA", "bob", 20, "Unseen"),
				setLabel("L1", "rootA", "bob", 21, "env", "prod"),
				setState("S1", "rootA", "bob", 22, crdt.StateDeferred),
				addComment("M1", "rootA", "bob", 23, ticketA+"-c111111"),
			},
			wantMerge: []string{
				"superseded_by_delete FOO-aaaaaa: local alice@1010 D1=deleted beat " +
					"incoming bob@1020 E1=Unseen, incoming bob@1021 L1=env:prod, incoming bob@1022 S1=deferred, incoming bob@1023 M1=FOO-aaaaaa-c111111",
			},
			wantCombine: []string{
				"superseded_by_delete FOO-aaaaaa: input alice@1010 D1=deleted beat " +
					"input bob@1020 E1=Unseen, input bob@1021 L1=env:prod, input bob@1022 S1=deferred, input bob@1023 M1=FOO-aaaaaa-c111111",
			},
		},
		{
			name: "incoming delete observed the local edits through their last descendant",
			local: []crdt.Operation{
				rootA,
				setTitle(ticketA, "E1", "rootA", "alice", 10, "Seen first"),
				setTitle(ticketA, "E2", "E1", "alice", 11, "Seen last"),
			},
			incoming: []crdt.Operation{
				rootA,
				setTitle(ticketA, "E1", "rootA", "alice", 10, "Seen first"),
				setTitle(ticketA, "E2", "E1", "alice", 11, "Seen last"),
				deleteTicket(ticketA, "D1", "rootA", "bob", 20, "E2"),
			},
		},
		{
			name:  "edit missed by the local delete was observed by an incoming delete",
			local: []crdt.Operation{rootA, deleteTicket(ticketA, "D1", "rootA", "alice", 10, "rootA")},
			incoming: []crdt.Operation{
				rootA,
				setTitle(ticketA, "E1", "rootA", "bob", 20, "Seen by D2"),
				deleteTicket(ticketA, "D2", "rootA", "bob", 30, "E1"),
			},
		},
		{
			// The incoming edit collided with the delete the workspace already had,
			// so merge names the local delete. Combine has no local side and names
			// the latest delete.
			name:  "both sides deleted the ticket and neither observed an incoming edit",
			local: []crdt.Operation{rootA, deleteTicket(ticketA, "D1", "rootA", "alice", 10, "rootA")},
			incoming: []crdt.Operation{
				rootA,
				setTitle(ticketA, "E1", "rootA", "carol", 20, "Unseen"),
				deleteTicket(ticketA, "D2", "rootA", "bob", 30, "rootA"),
			},
			wantMerge:   []string{"superseded_by_delete FOO-aaaaaa: local alice@1010 D1=deleted beat incoming carol@1020 E1=Unseen"},
			wantCombine: []string{"superseded_by_delete FOO-aaaaaa: input bob@1030 D2=deleted beat input carol@1020 E1=Unseen"},
		},
		{
			name: "the latest of several local deletes is named",
			local: []crdt.Operation{
				rootA,
				deleteTicket(ticketA, "D1", "rootA", "alice", 10, "rootA"),
				deleteTicket(ticketA, "D2", "rootA", "carol", 11, "rootA"),
			},
			incoming:    []crdt.Operation{rootA, setTitle(ticketA, "E1", "rootA", "bob", 20, "Unseen")},
			wantMerge:   []string{"superseded_by_delete FOO-aaaaaa: local carol@1011 D2=deleted beat incoming bob@1020 E1=Unseen"},
			wantCombine: []string{"superseded_by_delete FOO-aaaaaa: input carol@1011 D2=deleted beat input bob@1020 E1=Unseen"},
		},
		{
			// Merge case (a) lists only local losers. Combine covers every input.
			name:  "the latest of several incoming deletes is named, and an incoming edit they missed is not a local loser",
			local: []crdt.Operation{rootA, setTitle(ticketA, "E1", "rootA", "alice", 10, "Local edit")},
			incoming: []crdt.Operation{
				rootA,
				setTitle(ticketA, "E2", "rootA", "dave", 15, "Incoming edit"),
				deleteTicket(ticketA, "D1", "rootA", "bob", 20, "rootA"),
				deleteTicket(ticketA, "D2", "rootA", "carol", 30, "rootA"),
			},
			wantMerge:   []string{"superseded_by_delete FOO-aaaaaa: incoming carol@1030 D2=deleted beat local alice@1010 E1=Local edit"},
			wantCombine: []string{"superseded_by_delete FOO-aaaaaa: input carol@1030 D2=deleted beat input alice@1010 E1=Local edit, input dave@1015 E2=Incoming edit"},
		},
		{
			name:        "incoming delete did not observe a local blocking relationship",
			local:       []crdt.Operation{rootA, rootB, setBlocking("R1", "", "alice", 10, crdt.BlockingABlockedByB)},
			incoming:    []crdt.Operation{rootA, rootB, deleteTicket(ticketB, "D1", "rootB", "bob", 20, "rootB")},
			wantMerge:   []string{"superseded_by_delete FOO-bbbbbb: incoming bob@1020 D1=deleted beat local alice@1010 R1=a_blocked_by_b"},
			wantCombine: []string{"superseded_by_delete FOO-bbbbbb: input bob@1020 D1=deleted beat input alice@1010 R1=a_blocked_by_b"},
		},
		{
			name:        "local delete did not observe an incoming related_to relationship",
			local:       []crdt.Operation{rootA, rootB, deleteTicket(ticketB, "D1", "rootB", "alice", 10, "rootB")},
			incoming:    []crdt.Operation{rootA, rootB, setRelated("R1", "", "bob", 20, crdt.RelatedPresent)},
			wantMerge:   []string{"superseded_by_delete FOO-bbbbbb: local alice@1010 D1=deleted beat incoming bob@1020 R1=present"},
			wantCombine: []string{"superseded_by_delete FOO-bbbbbb: input alice@1010 D1=deleted beat input bob@1020 R1=present"},
		},
		{
			name: "unobserved removal of relationships agrees with the delete",
			local: []crdt.Operation{
				rootA, rootB,
				setBlocking("R1", "", "alice", 10, crdt.BlockingABlockedByB),
				setRelated("R2", "", "alice", 11, crdt.RelatedPresent),
				setBlocking("R3", "R1", "alice", 12, crdt.BlockingNone),
				setRelated("R4", "R2", "alice", 13, crdt.RelatedAbsent),
			},
			incoming: []crdt.Operation{
				rootA, rootB,
				setBlocking("R1", "", "alice", 10, crdt.BlockingABlockedByB),
				setRelated("R2", "", "alice", 11, crdt.RelatedPresent),
				deleteTicket(ticketB, "D1", "rootB", "bob", 20, "R1", "R2", "rootB"),
			},
		},
	})
}

func TestConflictReports_SupersededByClose(t *testing.T) {
	t.Parallel()

	root := createTicket("root", ticketA, 1)

	runConflictCases(t, []conflictCase{
		{
			name:        "incoming close did not observe the local state write",
			local:       []crdt.Operation{root, setState("S1", "root", "alice", 30, crdt.StateDeferred)},
			incoming:    []crdt.Operation{root, setState("C1", "root", "bob", 20, crdt.StateClosed)},
			wantMerge:   []string{"superseded_by_close FOO-aaaaaa state: incoming bob@1020 C1=closed beat local alice@1030 S1=deferred"},
			wantCombine: []string{"superseded_by_close FOO-aaaaaa state: input bob@1020 C1=closed beat input alice@1030 S1=deferred"},
		},
		{
			name:  "local close did not observe incoming state writes",
			local: []crdt.Operation{root, setState("C1", "root", "alice", 10, crdt.StateClosed)},
			incoming: []crdt.Operation{
				root,
				setState("S1", "root", "bob", 20, crdt.StateDeferred),
				setState("S2", "S1", "bob", 21, crdt.StateOpen),
				setState("S3", "S2", "bob", 22, crdt.StateDeferred),
			},
			wantMerge: []string{
				"superseded_by_close FOO-aaaaaa state: local alice@1010 C1=closed beat " +
					"incoming bob@1020 S1=deferred, incoming bob@1021 S2=open, incoming bob@1022 S3=deferred",
			},
			wantCombine: []string{
				"superseded_by_close FOO-aaaaaa state: input alice@1010 C1=closed beat " +
					"input bob@1020 S1=deferred, input bob@1021 S2=open, input bob@1022 S3=deferred",
			},
		},
		{
			name:  "incoming close observed the local state write",
			local: []crdt.Operation{root, setState("S1", "root", "alice", 10, crdt.StateDeferred)},
			incoming: []crdt.Operation{
				root,
				setState("S1", "root", "alice", 10, crdt.StateDeferred),
				setState("C1", "S1", "bob", 20, crdt.StateClosed),
			},
		},
		{
			// NP-MERGE-004 case (a) looks for any new close that misses the local
			// write. NP-MERGE-006 exempts a write that some close observed.
			name:  "only one of two incoming closes observed the local state write",
			local: []crdt.Operation{root, setState("S1", "root", "alice", 10, crdt.StateDeferred)},
			incoming: []crdt.Operation{
				root,
				setState("S1", "root", "alice", 10, crdt.StateDeferred),
				setState("C1", "S1", "bob", 20, crdt.StateClosed),
				setState("C2", "root", "carol", 21, crdt.StateClosed),
			},
			wantMerge: []string{"superseded_by_close FOO-aaaaaa state: incoming carol@1021 C2=closed beat local alice@1010 S1=deferred"},
		},
		{
			name:  "only the later of two incoming closes observed the local state write",
			local: []crdt.Operation{root, setState("S1", "root", "alice", 10, crdt.StateDeferred)},
			incoming: []crdt.Operation{
				root,
				setState("S1", "root", "alice", 10, crdt.StateDeferred),
				setState("C1", "root", "carol", 20, crdt.StateClosed),
				setState("C2", "S1", "bob", 21, crdt.StateClosed),
			},
			wantMerge: []string{"superseded_by_close FOO-aaaaaa state: incoming carol@1020 C1=closed beat local alice@1010 S1=deferred"},
		},
		{
			name:  "the earliest of several incoming closes is named",
			local: []crdt.Operation{root, setState("S1", "root", "alice", 10, crdt.StateDeferred)},
			incoming: []crdt.Operation{
				root,
				setState("C1", "root", "bob", 20, crdt.StateClosed),
				setState("C2", "root", "carol", 21, crdt.StateClosed),
			},
			wantMerge:   []string{"superseded_by_close FOO-aaaaaa state: incoming bob@1020 C1=closed beat local alice@1010 S1=deferred"},
			wantCombine: []string{"superseded_by_close FOO-aaaaaa state: input bob@1020 C1=closed beat input alice@1010 S1=deferred"},
		},
		{
			name: "the earliest of several local closes is named",
			local: []crdt.Operation{
				root,
				setState("C1", "root", "alice", 10, crdt.StateClosed),
				setState("C2", "root", "carol", 11, crdt.StateClosed),
			},
			incoming:    []crdt.Operation{root, setState("S1", "root", "bob", 20, crdt.StateDeferred)},
			wantMerge:   []string{"superseded_by_close FOO-aaaaaa state: local alice@1010 C1=closed beat incoming bob@1020 S1=deferred"},
			wantCombine: []string{"superseded_by_close FOO-aaaaaa state: input alice@1010 C1=closed beat input bob@1020 S1=deferred"},
		},
		{
			// Merge compares only the local winning write, S2. Combine covers every
			// non-closed write in any input, including S1.
			name: "incoming close observed the winning local write but not a losing one",
			local: []crdt.Operation{
				root,
				setState("S1", "root", "alice", 10, crdt.StateOpen),
				setState("S2", "root", "carol", 11, crdt.StateDeferred),
			},
			incoming: []crdt.Operation{
				root,
				setState("S2", "root", "carol", 11, crdt.StateDeferred),
				setState("C1", "S2", "bob", 20, crdt.StateClosed),
			},
			wantCombine: []string{"superseded_by_close FOO-aaaaaa state: input bob@1020 C1=closed beat input alice@1010 S1=open"},
		},
		{
			name:     "both sides closed the ticket",
			local:    []crdt.Operation{root, setState("C1", "root", "alice", 10, crdt.StateClosed)},
			incoming: []crdt.Operation{root, setState("C2", "root", "bob", 20, crdt.StateClosed)},
		},
		{
			name:     "local side never wrote the state",
			local:    []crdt.Operation{root, setTitle(ticketA, "E1", "root", "alice", 10, "Edited")},
			incoming: []crdt.Operation{root, setState("C1", "root", "bob", 20, crdt.StateClosed)},
		},
		{
			name:  "incoming edits on a closed ticket do not touch the state",
			local: []crdt.Operation{root, setState("C1", "root", "alice", 10, crdt.StateClosed)},
			incoming: []crdt.Operation{
				root,
				setTitle(ticketA, "E1", "root", "bob", 20, "Edited"),
				setLabel("L1", "root", "bob", 21, "env", "prod"),
				addComment("M1", "root", "bob", 22, ticketA+"-c111111"),
			},
		},
	})
}

func TestConflictReports_ConcurrentFieldWrite(t *testing.T) {
	t.Parallel()

	root := createTicket("root", ticketA, 1)
	parentB := createTicket("rootB", ticketB, 2)
	setField := func(opID, parentOpID, author string, ms uint64, field crdt.FieldName, value *string) crdt.Operation {
		return onTicket(ticketA, opID, parentOpID, author, ms, crdt.OpFieldUpdate, crdt.Payload{Field: field, FieldValue: value})
	}

	runConflictCases(t, []conflictCase{
		{
			name:        "title, won by the incoming write",
			local:       []crdt.Operation{root, setField("A1", "root", "alice", 10, crdt.FieldTitle, new("Local"))},
			incoming:    []crdt.Operation{root, setField("B1", "root", "bob", 20, crdt.FieldTitle, new("Incoming"))},
			wantMerge:   []string{"concurrent_field_write FOO-aaaaaa title: incoming bob@1020 B1=Incoming beat local alice@1010 A1=Local"},
			wantCombine: []string{"concurrent_field_write FOO-aaaaaa title: input bob@1020 B1=Incoming beat input alice@1010 A1=Local"},
		},
		{
			name:        "description, won by the local write",
			local:       []crdt.Operation{root, setField("A1", "root", "alice", 20, crdt.FieldDescription, new("Local"))},
			incoming:    []crdt.Operation{root, setField("B1", "root", "bob", 10, crdt.FieldDescription, new("Incoming"))},
			wantMerge:   []string{"concurrent_field_write FOO-aaaaaa description: local alice@1020 A1=Local beat incoming bob@1010 B1=Incoming"},
			wantCombine: []string{"concurrent_field_write FOO-aaaaaa description: input alice@1020 A1=Local beat input bob@1010 B1=Incoming"},
		},
		{
			name:        "acceptance criteria, same value on both sides and tied clocks",
			local:       []crdt.Operation{root, setField("Z1", "root", "alice", 10, crdt.FieldAcceptanceCriteria, new("Same"))},
			incoming:    []crdt.Operation{root, setField("B1", "root", "bob", 10, crdt.FieldAcceptanceCriteria, new("Same"))},
			wantMerge:   []string{"concurrent_field_write FOO-aaaaaa acceptance_criteria: incoming bob@1010 B1=Same beat local alice@1010 Z1=Same"},
			wantCombine: []string{"concurrent_field_write FOO-aaaaaa acceptance_criteria: input bob@1010 B1=Same beat input alice@1010 Z1=Same"},
		},
		{
			name:        "priority",
			local:       []crdt.Operation{root, setField("A1", "root", "alice", 10, crdt.FieldPriority, new("P0"))},
			incoming:    []crdt.Operation{root, setField("B1", "root", "bob", 20, crdt.FieldPriority, new("P4"))},
			wantMerge:   []string{"concurrent_field_write FOO-aaaaaa priority: incoming bob@1020 B1=P4 beat local alice@1010 A1=P0"},
			wantCombine: []string{"concurrent_field_write FOO-aaaaaa priority: input bob@1020 B1=P4 beat input alice@1010 A1=P0"},
		},
		{
			name:        "parent, set against cleared",
			local:       []crdt.Operation{root, parentB, setField("A1", "root", "alice", 10, crdt.FieldParent, new(ticketB))},
			incoming:    []crdt.Operation{root, parentB, setField("B1", "root", "bob", 20, crdt.FieldParent, nil)},
			wantMerge:   []string{"concurrent_field_write FOO-aaaaaa parent: incoming bob@1020 B1=null beat local alice@1010 A1=FOO-bbbbbb"},
			wantCombine: []string{"concurrent_field_write FOO-aaaaaa parent: input bob@1020 B1=null beat input alice@1010 A1=FOO-bbbbbb"},
		},
		{
			// Merge names the competing write at the fork, B1. Combine names the
			// final value, B2 (NP-MERGE-006).
			name:  "winning incoming branch continues past the fork",
			local: []crdt.Operation{root, setField("A1", "root", "alice", 10, crdt.FieldTitle, new("Local"))},
			incoming: []crdt.Operation{
				root,
				setField("B1", "root", "bob", 20, crdt.FieldTitle, new("Incoming first")),
				setField("B2", "B1", "bob", 30, crdt.FieldTitle, new("Incoming second")),
			},
			wantMerge:   []string{"concurrent_field_write FOO-aaaaaa title: incoming bob@1020 B1=Incoming first beat local alice@1010 A1=Local"},
			wantCombine: []string{"concurrent_field_write FOO-aaaaaa title: input bob@1030 B2=Incoming second beat input alice@1010 A1=Local"},
		},
		{
			name:     "different fields do not compete",
			local:    []crdt.Operation{root, setField("A1", "root", "alice", 10, crdt.FieldTitle, new("Local"))},
			incoming: []crdt.Operation{root, setField("B1", "root", "bob", 20, crdt.FieldDescription, new("Incoming"))},
		},
		{
			name:  "incoming write extends the local winning end",
			local: []crdt.Operation{root, setField("A1", "root", "alice", 10, crdt.FieldTitle, new("Local"))},
			incoming: []crdt.Operation{
				root,
				setField("A1", "root", "alice", 10, crdt.FieldTitle, new("Local")),
				setField("B1", "A1", "bob", 20, crdt.FieldTitle, new("Follow-up")),
			},
		},
		{
			name: "incoming write extends a branch that had already lost locally",
			local: []crdt.Operation{
				root,
				setField("B1", "root", "bob", 10, crdt.FieldPriority, new("P1")),
				setField("A1", "root", "alice", 20, crdt.FieldPriority, new("P3")),
			},
			incoming: []crdt.Operation{
				root,
				setField("B1", "root", "bob", 10, crdt.FieldPriority, new("P1")),
				setField("B2", "B1", "bob", 90, crdt.FieldPriority, new("P0")),
			},
		},
		{
			name:  "competing writes arrive together on a ticket that is new to the local side",
			local: []crdt.Operation{parentB},
			incoming: []crdt.Operation{
				root, parentB,
				setField("A1", "root", "alice", 10, crdt.FieldTitle, new("First")),
				setField("B1", "root", "bob", 20, crdt.FieldTitle, new("Second")),
			},
		},
	})
}

func TestConflictReports_ConcurrentStateWrite(t *testing.T) {
	t.Parallel()

	root := createTicket("root", ticketA, 1)

	runConflictCases(t, []conflictCase{
		{
			name:        "open against deferred",
			local:       []crdt.Operation{root, setState("A1", "root", "alice", 10, crdt.StateDeferred)},
			incoming:    []crdt.Operation{root, setState("B1", "root", "bob", 20, crdt.StateOpen)},
			wantMerge:   []string{"concurrent_state_write FOO-aaaaaa state: incoming bob@1020 B1=open beat local alice@1010 A1=deferred"},
			wantCombine: []string{"concurrent_state_write FOO-aaaaaa state: input bob@1020 B1=open beat input alice@1010 A1=deferred"},
		},
		{
			name:  "incoming write follows the local write",
			local: []crdt.Operation{root, setState("A1", "root", "alice", 10, crdt.StateDeferred)},
			incoming: []crdt.Operation{
				root,
				setState("A1", "root", "alice", 10, crdt.StateDeferred),
				setState("B1", "A1", "bob", 20, crdt.StateOpen),
			},
		},
		{
			name: "a closed ticket reports superseded_by_close instead",
			local: []crdt.Operation{
				root,
				setState("A1", "root", "alice", 10, crdt.StateDeferred),
				setState("C1", "A1", "alice", 11, crdt.StateClosed),
			},
			incoming:    []crdt.Operation{root, setState("B1", "root", "bob", 20, crdt.StateOpen)},
			wantMerge:   []string{"superseded_by_close FOO-aaaaaa state: local alice@1011 C1=closed beat incoming bob@1020 B1=open"},
			wantCombine: []string{"superseded_by_close FOO-aaaaaa state: input alice@1011 C1=closed beat input bob@1020 B1=open"},
		},
	})
}

func TestConflictReports_ConcurrentLabelWrite(t *testing.T) {
	t.Parallel()

	root := createTicket("root", ticketA, 1)
	shared := setLabel("L1", "root", "alice", 5, "env", "dev")

	runConflictCases(t, []conflictCase{
		{
			name:        "keys that differ only in case share one slot",
			local:       []crdt.Operation{root, setLabel("A1", "root", "alice", 10, "Env", "dev")},
			incoming:    []crdt.Operation{root, setLabel("B1", "root", "bob", 20, "env", "prod")},
			wantMerge:   []string{"concurrent_label_write FOO-aaaaaa env: incoming bob@1020 B1=env:prod beat local alice@1010 A1=Env:dev"},
			wantCombine: []string{"concurrent_label_write FOO-aaaaaa env: input bob@1020 B1=env:prod beat input alice@1010 A1=Env:dev"},
		},
		{
			name:        "remove beats set",
			local:       []crdt.Operation{root, shared, setLabel("A1", "L1", "alice", 10, "env", "prod")},
			incoming:    []crdt.Operation{root, shared, removeLabel("B1", "L1", "bob", 20, "env")},
			wantMerge:   []string{"concurrent_label_write FOO-aaaaaa env: incoming bob@1020 B1=removed env beat local alice@1010 A1=env:prod"},
			wantCombine: []string{"concurrent_label_write FOO-aaaaaa env: input bob@1020 B1=removed env beat input alice@1010 A1=env:prod"},
		},
		{
			name:        "set beats remove",
			local:       []crdt.Operation{root, shared, setLabel("A1", "L1", "alice", 20, "env", "prod")},
			incoming:    []crdt.Operation{root, shared, removeLabel("B1", "L1", "bob", 10, "env")},
			wantMerge:   []string{"concurrent_label_write FOO-aaaaaa env: local alice@1020 A1=env:prod beat incoming bob@1010 B1=removed env"},
			wantCombine: []string{"concurrent_label_write FOO-aaaaaa env: input alice@1020 A1=env:prod beat input bob@1010 B1=removed env"},
		},
		{
			name:     "different keys do not compete",
			local:    []crdt.Operation{root, setLabel("A1", "root", "alice", 10, "env", "dev")},
			incoming: []crdt.Operation{root, setLabel("B1", "root", "bob", 20, "tier", "gold")},
		},
		{
			name:     "incoming removal follows the local set",
			local:    []crdt.Operation{root, shared},
			incoming: []crdt.Operation{root, shared, removeLabel("B1", "L1", "bob", 20, "env")},
		},
	})
}

func TestConflictReports_ConcurrentRelationshipWrite(t *testing.T) {
	t.Parallel()

	rootA := createTicket("rootA", ticketA, 1)
	rootB := createTicket("rootB", ticketB, 2)
	sharedBlock := setBlocking("R1", "", "alice", 5, crdt.BlockingABlockedByB)

	runConflictCases(t, []conflictCase{
		{
			name:        "opposing blocking directions",
			local:       []crdt.Operation{rootA, rootB, setBlocking("A1", "", "alice", 10, crdt.BlockingABlockedByB)},
			incoming:    []crdt.Operation{rootA, rootB, setBlocking("B1", "", "bob", 20, crdt.BlockingBBlockedByA)},
			wantMerge:   []string{"concurrent_relationship_write FOO-aaaaaa+FOO-bbbbbb blocking: incoming bob@1020 B1=b_blocked_by_a beat local alice@1010 A1=a_blocked_by_b"},
			wantCombine: []string{"concurrent_relationship_write FOO-aaaaaa+FOO-bbbbbb blocking: input bob@1020 B1=b_blocked_by_a beat input alice@1010 A1=a_blocked_by_b"},
		},
		{
			name:        "both sides relate the same pair",
			local:       []crdt.Operation{rootA, rootB, setRelated("A1", "", "alice", 20, crdt.RelatedPresent)},
			incoming:    []crdt.Operation{rootA, rootB, setRelated("B1", "", "bob", 10, crdt.RelatedPresent)},
			wantMerge:   []string{"concurrent_relationship_write FOO-aaaaaa+FOO-bbbbbb related_to: local alice@1020 A1=present beat incoming bob@1010 B1=present"},
			wantCombine: []string{"concurrent_relationship_write FOO-aaaaaa+FOO-bbbbbb related_to: input alice@1020 A1=present beat input bob@1010 B1=present"},
		},
		{
			name:        "fork below a shared relationship write",
			local:       []crdt.Operation{rootA, rootB, sharedBlock, setBlocking("A1", "R1", "alice", 10, crdt.BlockingNone)},
			incoming:    []crdt.Operation{rootA, rootB, sharedBlock, setBlocking("B1", "R1", "bob", 20, crdt.BlockingBBlockedByA)},
			wantMerge:   []string{"concurrent_relationship_write FOO-aaaaaa+FOO-bbbbbb blocking: incoming bob@1020 B1=b_blocked_by_a beat local alice@1010 A1=none"},
			wantCombine: []string{"concurrent_relationship_write FOO-aaaaaa+FOO-bbbbbb blocking: input bob@1020 B1=b_blocked_by_a beat input alice@1010 A1=none"},
		},
		{
			name:     "blocking and related_to do not compete",
			local:    []crdt.Operation{rootA, rootB, setBlocking("A1", "", "alice", 10, crdt.BlockingABlockedByB)},
			incoming: []crdt.Operation{rootA, rootB, setRelated("B1", "", "bob", 20, crdt.RelatedPresent)},
		},
		{
			name:     "incoming removal follows the local write",
			local:    []crdt.Operation{rootA, rootB, sharedBlock},
			incoming: []crdt.Operation{rootA, rootB, sharedBlock, setBlocking("B1", "R1", "bob", 20, crdt.BlockingNone)},
		},
		{
			name:  "a deleted first endpoint reports superseded_by_delete instead",
			local: []crdt.Operation{rootA, rootB, setBlocking("A1", "", "alice", 10, crdt.BlockingABlockedByB)},
			incoming: []crdt.Operation{
				rootA, rootB,
				setBlocking("B1", "", "bob", 20, crdt.BlockingBBlockedByA),
				deleteTicket(ticketA, "D1", "rootA", "bob", 30, "B1", "rootA"),
			},
			wantMerge:   []string{"superseded_by_delete FOO-aaaaaa: incoming bob@1030 D1=deleted beat local alice@1010 A1=a_blocked_by_b"},
			wantCombine: []string{"superseded_by_delete FOO-aaaaaa: input bob@1030 D1=deleted beat input alice@1010 A1=a_blocked_by_b"},
		},
		{
			name:  "a deleted second endpoint reports superseded_by_delete instead",
			local: []crdt.Operation{rootA, rootB, setBlocking("A1", "", "alice", 10, crdt.BlockingABlockedByB)},
			incoming: []crdt.Operation{
				rootA, rootB,
				setBlocking("B1", "", "bob", 20, crdt.BlockingBBlockedByA),
				deleteTicket(ticketB, "D1", "rootB", "bob", 30, "B1", "rootB"),
			},
			wantMerge:   []string{"superseded_by_delete FOO-bbbbbb: incoming bob@1030 D1=deleted beat local alice@1010 A1=a_blocked_by_b"},
			wantCombine: []string{"superseded_by_delete FOO-bbbbbb: input bob@1030 D1=deleted beat input alice@1010 A1=a_blocked_by_b"},
		},
	})
}

func TestConflictReports_SeveralRelationshipConflicts_AreListedInPairOrder(t *testing.T) {
	t.Parallel()

	// Given: four pairs, each related by both sides independently.
	tickets := []string{"FOO-aaaaaa", "FOO-bbbbbb", "FOO-cccccc", "FOO-dddddd", "FOO-eeeeee"}
	var local, incoming []crdt.Operation
	for i, ticketID := range tickets {
		root := createTicket("root"+ticketID, ticketID, uint64(i+1))
		local = append(local, root)
		incoming = append(incoming, root)
	}
	var want []string
	for _, peer := range tickets[1:] {
		pair := [2]string{tickets[0], peer}
		localWrite := newOp("A"+peer, "", "alice", 10, crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedPresent})
		localWrite.Endpoints = pair
		incomingWrite := newOp("B"+peer, "", "bob", 20, crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedPresent})
		incomingWrite.Endpoints = pair
		local = append(local, localWrite)
		incoming = append(incoming, incomingWrite)
		want = append(want, pair[0]+" "+pair[1])
	}
	union := requireValidUnion(t, local, incoming)
	pairsOf := func(report MergeReport) []string {
		var pairs []string
		for _, c := range report.Conflicts {
			pairs = append(pairs, c.Pair[0]+" "+c.Pair[1])
		}
		return pairs
	}

	// When
	var merged, combined [][]string
	for range repeatedRuns {
		merged = append(merged, pairsOf(BuildMergeReport(local, incoming)))
		combined = append(combined, pairsOf(BuildCombineReport(asBundles([][]crdt.Operation{local, incoming}), union)))
	}

	// Then
	requireEveryReport(t, want, merged)
	requireEveryReport(t, want, combined)
}

func TestBuildMergeReport_Counts(t *testing.T) {
	t.Parallel()

	rootA := createTicket("rootA", ticketA, 1)
	rootB := createTicket("rootB", ticketB, 2)
	localTitle := setTitle(ticketA, "A1", "rootA", "alice", 10, "Local")
	base := []crdt.Operation{rootA, rootB, localTitle}

	type counts struct {
		Added, AlreadyPresent, LocalOnly, TicketsChanged, TotalCombined int
	}
	cases := []struct {
		name     string
		incoming []crdt.Operation
		want     counts
	}{
		{
			name:     "identical operations change nothing",
			incoming: base,
			want:     counts{AlreadyPresent: 3, TotalCombined: 3},
		},
		{
			name:     "older operations change nothing",
			incoming: []crdt.Operation{rootA},
			want:     counts{AlreadyPresent: 1, LocalOnly: 2, TotalCombined: 3},
		},
		{
			name:     "new ticket",
			incoming: []crdt.Operation{createTicket("rootC", "FOO-cccccc", 20)},
			want:     counts{Added: 1, LocalOnly: 3, TicketsChanged: 1, TotalCombined: 4},
		},
		{
			name:     "winning field edit",
			incoming: []crdt.Operation{rootA, setTitle(ticketA, "B1", "rootA", "bob", 20, "Incoming")},
			want:     counts{Added: 1, AlreadyPresent: 1, LocalOnly: 2, TicketsChanged: 1, TotalCombined: 4},
		},
		{
			name:     "losing field edit is added without changing its ticket",
			incoming: []crdt.Operation{rootA, setTitle(ticketA, "B1", "rootA", "bob", 5, "Incoming")},
			want:     counts{Added: 1, AlreadyPresent: 1, LocalOnly: 2, TotalCombined: 4},
		},
		{
			name:     "label",
			incoming: []crdt.Operation{rootA, setLabel("B1", "rootA", "bob", 20, "env", "prod")},
			want:     counts{Added: 1, AlreadyPresent: 1, LocalOnly: 2, TicketsChanged: 1, TotalCombined: 4},
		},
		{
			name:     "state",
			incoming: []crdt.Operation{rootA, setState("B1", "rootA", "bob", 20, crdt.StateClosed)},
			want:     counts{Added: 1, AlreadyPresent: 1, LocalOnly: 2, TicketsChanged: 1, TotalCombined: 4},
		},
		{
			name:     "comment",
			incoming: []crdt.Operation{rootA, addComment("B1", "rootA", "bob", 20, ticketA+"-c111111")},
			want:     counts{Added: 1, AlreadyPresent: 1, LocalOnly: 2, TicketsChanged: 1, TotalCombined: 4},
		},
		{
			name:     "blocking relationship changes both tickets",
			incoming: []crdt.Operation{rootA, rootB, setBlocking("B1", "", "bob", 20, crdt.BlockingABlockedByB)},
			want:     counts{Added: 1, AlreadyPresent: 2, LocalOnly: 1, TicketsChanged: 2, TotalCombined: 4},
		},
		{
			name:     "related_to relationship changes both tickets",
			incoming: []crdt.Operation{rootA, rootB, setRelated("B1", "", "bob", 20, crdt.RelatedPresent)},
			want:     counts{Added: 1, AlreadyPresent: 2, LocalOnly: 1, TicketsChanged: 2, TotalCombined: 4},
		},
		{
			name:     "deleted ticket",
			incoming: []crdt.Operation{rootB, deleteTicket(ticketB, "B1", "rootB", "bob", 20, "rootB")},
			want:     counts{Added: 1, AlreadyPresent: 1, LocalOnly: 2, TicketsChanged: 1, TotalCombined: 4},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			requireValidUnion(t, base, tc.incoming)
			// When
			report := BuildMergeReport(base, tc.incoming)
			// Then
			got := counts{
				Added:          report.AddedCount,
				AlreadyPresent: report.AlreadyPresent,
				LocalOnly:      report.LocalOnlyCount,
				TicketsChanged: report.TicketsChanged,
				TotalCombined:  report.TotalCombinedOps,
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("counts mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestReports_StructuralAnomalies(t *testing.T) {
	t.Parallel()

	setParent := func(ticketID, opID, parentOpID, author string, ms uint64, parentTicketID string) crdt.Operation {
		return onTicket(ticketID, opID, parentOpID, author, ms, crdt.OpFieldUpdate,
			crdt.Payload{Field: crdt.FieldParent, FieldValue: &parentTicketID})
	}
	rootA := createTicket("rootA", ticketA, 1)
	rootB := createTicket("rootB", ticketB, 2)

	// Six tickets; the local side nests the first three and the incoming side
	// nests the last three, then hangs them below the local chain.
	chain := []string{"FOO-000001", "FOO-000002", "FOO-000003", "FOO-000004", "FOO-000005", "FOO-000006"}
	var chainRoots []crdt.Operation
	for i, ticketID := range chain {
		chainRoots = append(chainRoots, createTicket("root"+ticketID, ticketID, uint64(i+1)))
	}

	cases := []struct {
		name     string
		local    []crdt.Operation
		incoming []crdt.Operation
		want     []StructuralAnomaly
	}{
		{
			name:     "no anomaly",
			local:    []crdt.Operation{rootA, rootB, setParent(ticketA, "A1", "rootA", "alice", 10, ticketB)},
			incoming: []crdt.Operation{rootA, rootB},
		},
		{
			name:     "each side makes the other ticket the parent",
			local:    []crdt.Operation{rootA, rootB, setParent(ticketA, "A1", "rootA", "alice", 10, ticketB)},
			incoming: []crdt.Operation{rootA, rootB, setParent(ticketB, "B1", "rootB", "bob", 20, ticketA)},
			want:     []StructuralAnomaly{{CheckID: "parent_cycle", TicketIDs: []string{ticketA, ticketB}}},
		},
		{
			name:     "one side deletes the parent the other side assigned",
			local:    []crdt.Operation{rootA, rootB, setParent(ticketA, "A1", "rootA", "alice", 10, ticketB)},
			incoming: []crdt.Operation{rootA, rootB, deleteTicket(ticketB, "B1", "rootB", "bob", 20, "rootB")},
			want:     []StructuralAnomaly{{CheckID: "dangling_parent", TicketIDs: []string{ticketA}}},
		},
		{
			name: "two valid chains join into one that is too deep",
			local: append(slices.Clone(chainRoots),
				setParent(chain[1], "A1", "root"+chain[1], "alice", 10, chain[0]),
				setParent(chain[2], "A2", "root"+chain[2], "alice", 11, chain[1])),
			incoming: append(slices.Clone(chainRoots),
				setParent(chain[3], "B1", "root"+chain[3], "bob", 20, chain[2]),
				setParent(chain[4], "B2", "root"+chain[4], "bob", 21, chain[3]),
				setParent(chain[5], "B3", "root"+chain[5], "bob", 22, chain[4])),
			want: []StructuralAnomaly{{CheckID: "depth_exceeded", TicketIDs: []string{chain[5]}}},
		},
		{
			name: "an anomaly that predates the merge is still reported",
			local: []crdt.Operation{
				rootA, rootB,
				setParent(ticketA, "A1", "rootA", "alice", 10, ticketB),
				setParent(ticketB, "B1", "rootB", "bob", 20, ticketA),
			},
			incoming: []crdt.Operation{rootA, rootB},
			want:     []StructuralAnomaly{{CheckID: "parent_cycle", TicketIDs: []string{ticketA, ticketB}}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			inputs := [][]crdt.Operation{tc.local, tc.incoming}
			union := requireValidUnion(t, inputs...)
			// When
			merged := BuildMergeReport(tc.local, tc.incoming).Anomalies
			combined := BuildCombineReport(asBundles(inputs), union).Anomalies
			// Then
			if diff := cmp.Diff(tc.want, merged); diff != "" {
				t.Errorf("merge anomalies mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.want, combined); diff != "" {
				t.Errorf("combine anomalies mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestReports_DivergedComments(t *testing.T) {
	t.Parallel()

	root := createTicket("root", ticketA, 1)
	localTitle := setTitle(ticketA, "A1", "root", "alice", 10, "Local")
	lowTitle := setTitle(ticketA, "B1", "root", "bob", 5, "Losing")
	highTitle := setTitle(ticketA, "B1", "root", "bob", 20, "Winning")
	const commentID = ticketA + "-c111111"
	// M1 was written by alice after reading the title from A1.
	comment := addComment("M1", "root", "alice", 30, commentID, "A1")
	diverged := func(slots ...string) []DivergedCommentRecord {
		return []DivergedCommentRecord{{TicketID: ticketA, CommentID: commentID, Author: "alice", WallTimeMS: 1030, NewSlots: slots}}
	}

	cases := []struct {
		name        string
		local       []crdt.Operation
		incoming    []crdt.Operation
		wantMerge   []DivergedCommentRecord
		wantCombine []DivergedCommentRecord
	}{
		{
			name:        "the title the commenter read lost the merge",
			local:       []crdt.Operation{root, localTitle, comment},
			incoming:    []crdt.Operation{root, highTitle},
			wantMerge:   diverged("field:title"),
			wantCombine: diverged("field:title"),
		},
		{
			name:     "the title the commenter read won the merge",
			local:    []crdt.Operation{root, localTitle, comment},
			incoming: []crdt.Operation{root, lowTitle},
		},
		{
			name:        "an incoming comment had read a title that loses to the local one",
			local:       []crdt.Operation{root, highTitle},
			incoming:    []crdt.Operation{root, localTitle, comment},
			wantMerge:   diverged("field:title"),
			wantCombine: diverged("field:title"),
		},
		{
			name:     "a reviewer had dismissed the comment",
			local:    []crdt.Operation{root, localTitle, comment, dismiss("X1", "M1", "alice", 40)},
			incoming: []crdt.Operation{root, highTitle},
		},
		{
			name:     "the ticket was deleted",
			local:    []crdt.Operation{root, localTitle, comment},
			incoming: []crdt.Operation{root, localTitle, comment, highTitle, deleteTicket(ticketA, "D1", "root", "bob", 40, "A1", "B1", "M1")},
		},
		{
			// The comment had already diverged on the title, so only the label is new.
			name:  "only newly diverged slots are listed",
			local: []crdt.Operation{root, localTitle, highTitle, comment},
			incoming: []crdt.Operation{
				root,
				setLabel("L1", "root", "bob", 25, "env", "prod"),
			},
			wantMerge:   diverged("label:env"),
			wantCombine: diverged("label:env"),
		},
		{
			name:     "nothing is listed when no slot newly diverged",
			local:    []crdt.Operation{root, localTitle, highTitle, comment},
			incoming: []crdt.Operation{root, highTitle},
		},
		{
			// Merge compares against the local side only. Combine requires the slot
			// to have diverged already in every input that holds the comment.
			name:        "already diverged locally but not in the other input",
			local:       []crdt.Operation{root, localTitle, highTitle, comment},
			incoming:    []crdt.Operation{root, localTitle, comment},
			wantCombine: diverged("field:title"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			inputs := [][]crdt.Operation{tc.local, tc.incoming}
			union := requireValidUnion(t, inputs...)
			// When
			merged := BuildMergeReport(tc.local, tc.incoming).DivergedComments
			combined := BuildCombineReport(asBundles(inputs), union).DivergedComments
			// Then
			if diff := cmp.Diff(tc.wantMerge, merged); diff != "" {
				t.Errorf("merge diverged comments mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantCombine, combined); diff != "" {
				t.Errorf("combine diverged comments mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestBuildCombineReport_OneInput_ReportsOnlyAnomalies(t *testing.T) {
	t.Parallel()

	// Given: one bundle that already holds an unreviewed title conflict, a close
	// that missed a state write, a diverged comment, and a dangling parent.
	ops := []crdt.Operation{
		createTicket("rootA", ticketA, 1),
		createTicket("rootB", ticketB, 2),
		setTitle(ticketA, "A1", "rootA", "alice", 10, "Losing"),
		setTitle(ticketA, "B1", "rootA", "bob", 20, "Winning"),
		setState("S1", "rootA", "alice", 11, crdt.StateDeferred),
		setState("C1", "rootA", "bob", 21, crdt.StateClosed),
		addComment("M1", "rootA", "alice", 30, ticketA+"-c111111", "A1"),
		onTicket(ticketA, "P1", "rootA", "alice", 12, crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldParent, FieldValue: new(ticketB)}),
		deleteTicket(ticketB, "D1", "rootB", "bob", 40, "rootB"),
	}
	union := requireValidUnion(t, ops)

	// When
	got := BuildCombineReport(asBundles([][]crdt.Operation{ops}), union)

	// Then
	want := MergeReport{
		LocalOnlyCount:   9,
		Anomalies:        []StructuralAnomaly{{CheckID: "dangling_parent", TicketIDs: []string{ticketA}}},
		TotalCombinedOps: 9,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("report mismatch (-want +got):\n%s", diff)
	}
}

func TestBuildCombineReport_ThreeInputs(t *testing.T) {
	t.Parallel()

	root := createTicket("root", ticketA, 1)
	a1 := setTitle(ticketA, "A1", "root", "alice", 10, "From alice")
	b1 := setTitle(ticketA, "B1", "root", "bob", 20, "From bob")
	c1 := setTitle(ticketA, "C1", "root", "carol", 30, "From carol")

	cases := []struct {
		name   string
		inputs [][]crdt.Operation
		want   MergeReport
	}{
		{
			name:   "conflict lies between the second and third inputs",
			inputs: [][]crdt.Operation{{root}, {root, a1}, {root, b1}},
			want: MergeReport{
				AddedCount: 2, AlreadyPresent: 1, TotalCombinedOps: 3,
				Conflicts: []ConflictRecord{{
					Category: "concurrent_field_write", TicketID: ticketA, FieldOrKey: "title",
					Winner: ConflictOpInfo{Side: "input", OpID: "B1", Author: "bob", WallTimeMS: 1020, Value: "From bob"},
					Losers: []ConflictOpInfo{{Side: "input", OpID: "A1", Author: "alice", WallTimeMS: 1010, Value: "From alice"}},
				}},
			},
		},
		{
			name:   "one input already held both sides of the conflict",
			inputs: [][]crdt.Operation{{root, a1}, {root, b1}, {root, a1, b1}},
			want:   MergeReport{AddedCount: 1, AlreadyPresent: 2, TotalCombinedOps: 3},
		},
		{
			name:   "only the loser that never met the winner is reported",
			inputs: [][]crdt.Operation{{root, a1}, {root, b1, c1}, {root}},
			want: MergeReport{
				AddedCount: 2, AlreadyPresent: 1, LocalOnlyCount: 1, TotalCombinedOps: 4,
				Conflicts: []ConflictRecord{{
					Category: "concurrent_field_write", TicketID: ticketA, FieldOrKey: "title",
					Winner: ConflictOpInfo{Side: "input", OpID: "C1", Author: "carol", WallTimeMS: 1030, Value: "From carol"},
					Losers: []ConflictOpInfo{{Side: "input", OpID: "A1", Author: "alice", WallTimeMS: 1010, Value: "From alice"}},
				}},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			union := requireValidUnion(t, tc.inputs...)
			// When
			got := BuildCombineReport(asBundles(tc.inputs), union)
			// Then
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("report mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCompareOperationSets_SetRelationships_ReportsCountsAndLatestTimestamps(t *testing.T) {
	t.Parallel()

	const ticketC = "FOO-cccccc"

	withWall := func(op crdt.Operation, wallMS uint64) crdt.Operation {
		op.WallTimeMS = wallMS
		return op
	}

	opA := withWall(createTicket("op-a", ticketA, 100), 1_000)
	opAEdit := withWall(setTitle(ticketA, "op-a1", "op-a", "alice", 200, "Updated A"), 2_000)
	opB := withWall(createTicket("op-b", ticketB, 300), 3_000)
	opC1 := withWall(createTicket("op-c1", ticketC, 400), 4_000)
	opC2 := withWall(setTitle(ticketC, "op-c2", "op-c1", "bob", 500, "Updated C"), 5_000)
	opEpoch := withWall(createTicket("op-epoch", "FOO-dddddd", 10), 0)

	cases := []struct {
		name   string
		first  []crdt.Operation
		second []crdt.Operation
		want   CompareResult
	}{
		{
			name:   "empty",
			first:  nil,
			second: nil,
			want:   CompareResult{Prefix: "FOO"},
		},
		{
			name:   "equal",
			first:  []crdt.Operation{opA, opAEdit},
			second: []crdt.Operation{opA, opAEdit},
			want: CompareResult{
				Prefix:         "FOO",
				CommonCount:    2,
				CommonLatestMS: new(int64(2_000)),
			},
		},
		{
			name:   "subset",
			first:  []crdt.Operation{opA},
			second: []crdt.Operation{opA, opB, opC1},
			want: CompareResult{
				Prefix:          "FOO",
				CommonCount:     1,
				CommonLatestMS:  new(int64(1_000)),
				SecondOnlyCount: 2,
				SecondLatestMS:  new(int64(4_000)),
			},
		},
		{
			name:   "subset with empty first",
			first:  nil,
			second: []crdt.Operation{opA, opB},
			want: CompareResult{
				Prefix:          "FOO",
				SecondOnlyCount: 2,
				SecondLatestMS:  new(int64(3_000)),
			},
		},
		{
			name:   "superset",
			first:  []crdt.Operation{opA, opB, opC1},
			second: []crdt.Operation{opA},
			want: CompareResult{
				Prefix:         "FOO",
				CommonCount:    1,
				CommonLatestMS: new(int64(1_000)),
				FirstOnlyCount: 2,
				FirstLatestMS:  new(int64(4_000)),
			},
		},
		{
			name:   "superset with empty second",
			first:  []crdt.Operation{opA, opB},
			second: nil,
			want: CompareResult{
				Prefix:         "FOO",
				FirstOnlyCount: 2,
				FirstLatestMS:  new(int64(3_000)),
			},
		},
		{
			name:   "diverged",
			first:  []crdt.Operation{opA, opAEdit, opB},
			second: []crdt.Operation{opA, opAEdit, opC1, opC2},
			want: CompareResult{
				Prefix:          "FOO",
				CommonCount:     2,
				CommonLatestMS:  new(int64(2_000)),
				FirstOnlyCount:  1,
				FirstLatestMS:   new(int64(3_000)),
				SecondOnlyCount: 2,
				SecondLatestMS:  new(int64(5_000)),
			},
		},
		{
			name:   "disjoint",
			first:  []crdt.Operation{opB},
			second: []crdt.Operation{opC1, opC2},
			want: CompareResult{
				Prefix:          "FOO",
				FirstOnlyCount:  1,
				FirstLatestMS:   new(int64(3_000)),
				SecondOnlyCount: 2,
				SecondLatestMS:  new(int64(5_000)),
			},
		},
		{
			name:   "epoch wall time zero is reported rather than omitted",
			first:  []crdt.Operation{opEpoch},
			second: []crdt.Operation{opEpoch, withWall(setTitle("FOO-dddddd", "op-epoch-2", "op-epoch", "bob", 20, "Later"), 0)},
			want: CompareResult{
				Prefix:          "FOO",
				CommonCount:     1,
				CommonLatestMS:  new(int64(0)),
				SecondOnlyCount: 1,
				SecondLatestMS:  new(int64(0)),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			requireValidUnion(t, tc.first, tc.second)

			// When
			got := CompareOperationSets("FOO", tc.first, tc.second)

			// Then
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("CompareResult mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCompareOperationSets_DuplicateOperationsWithinOneSide_CountedOnce(t *testing.T) {
	t.Parallel()

	// Given
	common := createTicket("op-common", ticketA, 100)
	common.WallTimeMS = 1_500
	firstOnly := createTicket("op-first", ticketB, 200)
	firstOnly.WallTimeMS = 2_500
	secondOnly := createTicket("op-second", "FOO-cccccc", 300)
	secondOnly.WallTimeMS = 3_500

	first := []crdt.Operation{common, firstOnly, common, firstOnly, common}
	second := []crdt.Operation{common, secondOnly, secondOnly, common}

	// When
	got := CompareOperationSets("FOO", first, second)

	// Then
	want := CompareResult{
		Prefix:          "FOO",
		CommonCount:     1,
		CommonLatestMS:  new(int64(1_500)),
		FirstOnlyCount:  1,
		FirstLatestMS:   new(int64(2_500)),
		SecondOnlyCount: 1,
		SecondLatestMS:  new(int64(3_500)),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("CompareResult mismatch (-want +got):\n%s", diff)
	}
}

func TestCompareOperationSets_LatestTimestamps_UseWallTimeNotHLCRegardlessOfOrder(t *testing.T) {
	t.Parallel()

	// In each group, one operation has a higher HLC and lower WallTimeMS, while
	// the other has a lower HLC and higher WallTimeMS.
	makeOp := func(opID, ticketID string, hlcMS, hlcLogical uint64, wallMS uint64) crdt.Operation {
		op := createTicket(opID, ticketID, hlcMS)
		op.HLC.LogicalCounter = hlcLogical
		op.WallTimeMS = wallMS
		return op
	}

	commonHighHLC := makeOp("c-high-hlc", "FOO-aaaaaa", 9_000, 5, 1_500)
	commonHighWall := makeOp("c-high-wall", "FOO-bbbbbb", 2_000, 0, 4_500)
	firstHighHLC := makeOp("f-high-hlc", "FOO-cccccc", 9_500, 3, 2_100)
	firstHighWall := makeOp("f-high-wall", "FOO-dddddd", 1_000, 0, 5_100)
	secondHighHLC := makeOp("s-high-hlc", "FOO-eeeeee", 9_900, 9, 2_700)
	secondHighWall := makeOp("s-high-wall", "FOO-ffffff", 1_500, 0, 6_700)

	orders := []struct {
		name   string
		first  []crdt.Operation
		second []crdt.Operation
	}{
		{
			name:   "ascending wall time",
			first:  []crdt.Operation{commonHighHLC, commonHighWall, firstHighHLC, firstHighWall},
			second: []crdt.Operation{commonHighHLC, commonHighWall, secondHighHLC, secondHighWall},
		},
		{
			name:   "descending wall time",
			first:  []crdt.Operation{firstHighWall, firstHighHLC, commonHighWall, commonHighHLC},
			second: []crdt.Operation{secondHighWall, secondHighHLC, commonHighWall, commonHighHLC},
		},
	}

	want := CompareResult{
		Prefix:          "FOO",
		CommonCount:     2,
		CommonLatestMS:  new(int64(4_500)),
		FirstOnlyCount:  2,
		FirstLatestMS:   new(int64(5_100)),
		SecondOnlyCount: 2,
		SecondLatestMS:  new(int64(6_700)),
	}

	for _, tc := range orders {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			requireValidUnion(t, tc.first, tc.second)

			// When
			results := make([]CompareResult, 0, repeatedRuns)
			for range repeatedRuns {
				results = append(results, CompareOperationSets("FOO", tc.first, tc.second))
			}

			// Then
			for run, got := range results {
				if diff := cmp.Diff(want, got); diff != "" {
					t.Fatalf("run %d: CompareResult mismatch (-want +got):\n%s", run, diff)
				}
			}
		})
	}
}
