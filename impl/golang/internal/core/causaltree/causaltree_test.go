package causaltree

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestAdvanceRemote_IdempotentEmptyLeavesLocalUnchanged(t *testing.T) {
	t.Parallel()

	// Given
	local := nitpicking.HLC{PhysicalMS: 1796126405000, LogicalCounter: 1}

	// When
	got := AdvanceRemote(local, nil, 1796126410000)

	// Then
	if got != local {
		t.Fatalf("AdvanceRemote() = %+v, want %+v", got, local)
	}
}

func TestReduce_AddWinsLabelsAndMonotonicClose(t *testing.T) {
	t.Parallel()

	// Given
	t0 := time.UnixMilli(1000).UTC()
	ops := []nitpicking.Operation{
		{
			OpID: "op-1", ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
			Payload: nitpicking.TicketCreatePayload{Title: "Init", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen},
		},
		{
			OpID: "op-2", CausalParent: new("op-1"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1001, LogicalCounter: 0},
			WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpLabelSet,
			Payload: nitpicking.LabelSetPayload{Key: "env", Value: "dev"},
		},
		{
			OpID: "op-3", CausalParent: new("op-2"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1002, LogicalCounter: 0},
			WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpLabelRemove,
			Payload: nitpicking.LabelRemovePayload{Key: "env"},
		},
		{
			OpID: "op-4", CausalParent: new("op-2"), ReplicaID: "r-b", HLC: nitpicking.HLC{PhysicalMS: 1001, LogicalCounter: 1},
			WallTime: t0, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpLabelSet,
			Payload: nitpicking.LabelSetPayload{Key: "env", Value: "prod"},
		},
		{
			OpID: "op-5", CausalParent: new("op-1"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1003, LogicalCounter: 0},
			WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpStateSet,
			Payload: nitpicking.StateSetPayload{State: nitpicking.StateClosed},
		},
		{
			OpID: "op-6", CausalParent: new("op-1"), ReplicaID: "r-b", HLC: nitpicking.HLC{PhysicalMS: 1004, LogicalCounter: 0},
			WallTime: t0, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpStateSet,
			Payload: nitpicking.StateSetPayload{State: nitpicking.StateDeferred},
		},
	}

	// When
	state := Reduce(ops)

	// Then
	tk := state.Tickets["APP-00001"]
	if tk.State != nitpicking.StateClosed {
		t.Fatalf("State = %q, want closed", tk.State)
	}
	if diff := cmp.Diff(nitpicking.Label{Key: "env", Value: "prod"}, tk.Labels["env"]); diff != "" {
		t.Fatalf("label mismatch (-want +got):\n%s", diff)
	}
}

func TestComputeMergeReport_ObservedLeafOpsDistinguishesSequentialVsConcurrentDelete(t *testing.T) {
	t.Parallel()

	t0 := time.UnixMilli(1000).UTC()
	createOp := nitpicking.Operation{
		OpID: "op-create", ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
		Payload: nitpicking.TicketCreatePayload{Title: "T", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen},
	}
	labelOp := nitpicking.Operation{
		OpID: "op-label", CausalParent: new("op-create"), ReplicaID: "r-b", HLC: nitpicking.HLC{PhysicalMS: 1001, LogicalCounter: 0},
		WallTime: t0, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpLabelSet,
		Payload: nitpicking.LabelSetPayload{Key: "k", Value: "v"},
	}

	t.Run("sequential delete observing label emits zero conflicts", func(t *testing.T) {
		t.Parallel()

		// Given
		delOp := nitpicking.Operation{
			OpID: "op-del", CausalParent: new("op-create"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1002, LogicalCounter: 0},
			WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketDelete,
			Payload: nitpicking.TicketDeletePayload{ObservedLeafOps: []string{"op-label"}},
		}

		// When
		report, _ := ComputeMergeReport([]nitpicking.Operation{createOp, labelOp}, []nitpicking.Operation{delOp})

		// Then
		if len(report.Conflicts) != 0 {
			t.Fatalf("expected 0 conflicts, got %+v", report.Conflicts)
		}
	})

	t.Run("concurrent delete not observing label emits superseded_by_delete", func(t *testing.T) {
		t.Parallel()

		// Given
		delOp := nitpicking.Operation{
			OpID: "op-del", CausalParent: new("op-create"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1002, LogicalCounter: 0},
			WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketDelete,
			Payload: nitpicking.TicketDeletePayload{ObservedLeafOps: []string{"op-create"}},
		}

		// When
		report, _ := ComputeMergeReport([]nitpicking.Operation{createOp, labelOp}, []nitpicking.Operation{delOp})

		// Then
		want := []nitpicking.MergeConflict{
			{
				TicketID: "APP-00001",
				Category: nitpicking.ConflictSupersededByDelete,
				LocalOp: nitpicking.ConflictOpRef{
					OpID:     labelOp.OpID,
					Author:   labelOp.Author,
					WallTime: labelOp.WallTime,
				},
				IncomingOp: nitpicking.ConflictOpRef{
					OpID:     delOp.OpID,
					Author:   delOp.Author,
					WallTime: delOp.WallTime,
				},
				Winner: nitpicking.ConflictWinnerIncoming,
			},
		}
		if diff := cmp.Diff(want, report.Conflicts); diff != "" {
			t.Fatalf("Conflicts mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestCombineBundles_CrossBundleCausalResolutionAndReport(t *testing.T) {
	t.Parallel()

	// Given
	t0 := time.UnixMilli(1000).UTC()
	b1 := nitpicking.Bundle{
		Version: 1,
		Prefix:  "APP",
		Operations: []nitpicking.Operation{
			{
				OpID: "op-1", ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTime: t0, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
				Payload: nitpicking.TicketCreatePayload{Title: "One", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen},
			},
		},
	}
	b2 := nitpicking.Bundle{
		Version: 1,
		Prefix:  "APP",
		Operations: []nitpicking.Operation{
			{
				OpID: "op-2", CausalParent: new("op-1"), ReplicaID: "r-b", HLC: nitpicking.HLC{PhysicalMS: 1001, LogicalCounter: 0},
				WallTime: t0, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpFieldUpdate,
				Payload: nitpicking.FieldUpdatePayload{Field: nitpicking.FieldTitle, StringValue: new("Two")},
			},
		},
	}
	b3 := nitpicking.Bundle{
		Version: 1,
		Prefix:  "APP",
		Operations: []nitpicking.Operation{
			{
				OpID: "op-3", CausalParent: new("op-2"), ReplicaID: "r-c", HLC: nitpicking.HLC{PhysicalMS: 1002, LogicalCounter: 0},
				WallTime: t0, Author: "carol", TicketID: "APP-00001", OpType: nitpicking.OpFieldUpdate,
				Payload: nitpicking.FieldUpdatePayload{Field: nitpicking.FieldTitle, StringValue: new("Three")},
			},
		},
	}

	// When
	res, err := CombineBundles([]nitpicking.Bundle{b1, b2, b3})
	// Then
	if err != nil {
		t.Fatalf("CombineBundles() unexpected error: %v", err)
	}
	if len(res.Bundle.Operations) != 3 || res.Report.OperationsAdded != 2 {
		t.Fatalf("unexpected combine result: ops=%d added=%d", len(res.Bundle.Operations), res.Report.OperationsAdded)
	}
}

func TestComputeMergeReport_ConflictWinnerAllCategories(t *testing.T) {
	t.Parallel()

	tBase := time.UnixMilli(1000).UTC()
	tEarlier := time.UnixMilli(1500).UTC()
	tLater := time.UnixMilli(9000).UTC()

	baseCreate := nitpicking.Operation{
		OpID: "op-create", ReplicaID: "r-base", HLC: nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
		WallTime: tBase, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
		Payload: nitpicking.TicketCreatePayload{Title: "Init", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen},
	}

	t.Run("ticket_id_collision selects smaller 4-tuple stamp as winner", func(t *testing.T) {
		t.Parallel()

		// Given: opSmall has a smaller HLC stamp despite a later wall_time.
		opSmall := nitpicking.Operation{
			OpID: "op-c-small", ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTime: tLater, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
			Payload: nitpicking.TicketCreatePayload{Title: "Small", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen},
		}
		opLarge := nitpicking.Operation{
			OpID: "op-c-large", ReplicaID: "r-b", HLC: nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 1},
			WallTime: tEarlier, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpTicketCreate,
			Payload: nitpicking.TicketCreatePayload{Title: "Large", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen},
		}

		// When
		repLocalWins, _ := ComputeMergeReport([]nitpicking.Operation{opSmall}, []nitpicking.Operation{opLarge})
		repIncomingWins, _ := ComputeMergeReport([]nitpicking.Operation{opLarge}, []nitpicking.Operation{opSmall})

		// Then
		wantLocal := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictTicketIDCollision,
				LocalOp:    nitpicking.ConflictOpRef{OpID: opSmall.OpID, Author: opSmall.Author, WallTime: opSmall.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: opLarge.OpID, Author: opLarge.Author, WallTime: opLarge.WallTime},
				Winner:     nitpicking.ConflictWinnerLocal,
			},
		}
		if diff := cmp.Diff(wantLocal, repLocalWins.Conflicts); diff != "" {
			t.Fatalf("local-wins ticket_id_collision mismatch (-want +got):\n%s", diff)
		}

		wantIncoming := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictTicketIDCollision,
				LocalOp:    nitpicking.ConflictOpRef{OpID: opLarge.OpID, Author: opLarge.Author, WallTime: opLarge.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: opSmall.OpID, Author: opSmall.Author, WallTime: opSmall.WallTime},
				Winner:     nitpicking.ConflictWinnerIncoming,
			},
		}
		if diff := cmp.Diff(wantIncoming, repIncomingWins.Conflicts); diff != "" {
			t.Fatalf("incoming-wins ticket_id_collision mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("superseded_by_delete selects side carrying ticket_delete regardless of stamp", func(t *testing.T) {
		t.Parallel()

		// Given: editOp has a strictly greater HLC stamp than delOp, yet ticket_delete still wins.
		delOp := nitpicking.Operation{
			OpID: "op-del", CausalParent: new("op-create"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1005, LogicalCounter: 0},
			WallTime: tEarlier, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpTicketDelete,
			Payload: nitpicking.TicketDeletePayload{ObservedLeafOps: []string{"op-create"}},
		}
		editOp := nitpicking.Operation{
			OpID: "op-edit", CausalParent: new("op-create"), ReplicaID: "r-b", HLC: nitpicking.HLC{PhysicalMS: 5000, LogicalCounter: 0},
			WallTime: tLater, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpFieldUpdate,
			Payload: nitpicking.FieldUpdatePayload{Field: nitpicking.FieldTitle, StringValue: new("Updated")},
		}

		// When: case (a) incoming delete, case (b) local delete
		repCaseA, _ := ComputeMergeReport([]nitpicking.Operation{baseCreate, editOp}, []nitpicking.Operation{delOp})
		repCaseB, _ := ComputeMergeReport([]nitpicking.Operation{baseCreate, delOp}, []nitpicking.Operation{editOp})

		// Then
		wantCaseA := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictSupersededByDelete,
				LocalOp:    nitpicking.ConflictOpRef{OpID: editOp.OpID, Author: editOp.Author, WallTime: editOp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: delOp.OpID, Author: delOp.Author, WallTime: delOp.WallTime},
				Winner:     nitpicking.ConflictWinnerIncoming,
			},
		}
		if diff := cmp.Diff(wantCaseA, repCaseA.Conflicts); diff != "" {
			t.Fatalf("case (a) superseded_by_delete mismatch (-want +got):\n%s", diff)
		}

		wantCaseB := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictSupersededByDelete,
				LocalOp:    nitpicking.ConflictOpRef{OpID: delOp.OpID, Author: delOp.Author, WallTime: delOp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: editOp.OpID, Author: editOp.Author, WallTime: editOp.WallTime},
				Winner:     nitpicking.ConflictWinnerLocal,
			},
		}
		if diff := cmp.Diff(wantCaseB, repCaseB.Conflicts); diff != "" {
			t.Fatalf("case (b) superseded_by_delete mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("superseded_by_close selects side carrying closed state_set regardless of stamp", func(t *testing.T) {
		t.Parallel()

		// Given: deferOp has a strictly greater HLC stamp than closeOp, yet close still wins.
		closeOp := nitpicking.Operation{
			OpID: "op-close", CausalParent: new("op-create"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 1005, LogicalCounter: 0},
			WallTime: tEarlier, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpStateSet,
			Payload: nitpicking.StateSetPayload{State: nitpicking.StateClosed},
		}
		deferOp := nitpicking.Operation{
			OpID: "op-defer", CausalParent: new("op-create"), ReplicaID: "r-b", HLC: nitpicking.HLC{PhysicalMS: 5000, LogicalCounter: 0},
			WallTime: tLater, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpStateSet,
			Payload: nitpicking.StateSetPayload{State: nitpicking.StateDeferred},
		}

		// When: case (a) incoming close, case (b) local close
		repCaseA, _ := ComputeMergeReport([]nitpicking.Operation{baseCreate, deferOp}, []nitpicking.Operation{closeOp})
		repCaseB, _ := ComputeMergeReport([]nitpicking.Operation{baseCreate, closeOp}, []nitpicking.Operation{deferOp})

		// Then
		wantCaseA := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictSupersededByClose,
				LocalOp:    nitpicking.ConflictOpRef{OpID: deferOp.OpID, Author: deferOp.Author, WallTime: deferOp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: closeOp.OpID, Author: closeOp.Author, WallTime: closeOp.WallTime},
				Winner:     nitpicking.ConflictWinnerIncoming,
			},
		}
		if diff := cmp.Diff(wantCaseA, repCaseA.Conflicts); diff != "" {
			t.Fatalf("case (a) superseded_by_close mismatch (-want +got):\n%s", diff)
		}

		wantCaseB := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictSupersededByClose,
				LocalOp:    nitpicking.ConflictOpRef{OpID: closeOp.OpID, Author: closeOp.Author, WallTime: closeOp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: deferOp.OpID, Author: deferOp.Author, WallTime: deferOp.WallTime},
				Winner:     nitpicking.ConflictWinnerLocal,
			},
		}
		if diff := cmp.Diff(wantCaseB, repCaseB.Conflicts); diff != "" {
			t.Fatalf("case (b) superseded_by_close mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("concurrent_field_write follows 4-tuple operation stamp over wall_time", func(t *testing.T) {
		t.Parallel()

		// Given: opHighStamp has a higher HLC LogicalCounter (and greater stamp) despite an earlier wall_time.
		opHighStamp := nitpicking.Operation{
			OpID: "op-f-high", CausalParent: new("op-create"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 2000, LogicalCounter: 2},
			WallTime: tEarlier, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpFieldUpdate,
			Payload: nitpicking.FieldUpdatePayload{Field: nitpicking.FieldTitle, StringValue: new("HighStamp")},
		}
		opLowStamp := nitpicking.Operation{
			OpID: "op-f-low", CausalParent: new("op-create"), ReplicaID: "r-z", HLC: nitpicking.HLC{PhysicalMS: 2000, LogicalCounter: 1},
			WallTime: tLater, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpFieldUpdate,
			Payload: nitpicking.FieldUpdatePayload{Field: nitpicking.FieldTitle, StringValue: new("LowStamp")},
		}

		// When
		repLocalWins, stateLocal := ComputeMergeReport([]nitpicking.Operation{baseCreate, opHighStamp}, []nitpicking.Operation{opLowStamp})
		repIncomingWins, stateIncoming := ComputeMergeReport([]nitpicking.Operation{baseCreate, opLowStamp}, []nitpicking.Operation{opHighStamp})

		// Then
		if stateLocal.Tickets["APP-00001"].Title != "HighStamp" || stateIncoming.Tickets["APP-00001"].Title != "HighStamp" {
			t.Fatalf("expected HighStamp to win CRDT reduction, got local=%q incoming=%q",
				stateLocal.Tickets["APP-00001"].Title, stateIncoming.Tickets["APP-00001"].Title)
		}
		wantLocal := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictConcurrentFieldWrite,
				FieldOrKey: new("title"),
				LocalOp:    nitpicking.ConflictOpRef{OpID: opHighStamp.OpID, Author: opHighStamp.Author, WallTime: opHighStamp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: opLowStamp.OpID, Author: opLowStamp.Author, WallTime: opLowStamp.WallTime},
				Winner:     nitpicking.ConflictWinnerLocal,
			},
		}
		if diff := cmp.Diff(wantLocal, repLocalWins.Conflicts); diff != "" {
			t.Fatalf("local-wins concurrent_field_write mismatch (-want +got):\n%s", diff)
		}

		wantIncoming := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictConcurrentFieldWrite,
				FieldOrKey: new("title"),
				LocalOp:    nitpicking.ConflictOpRef{OpID: opLowStamp.OpID, Author: opLowStamp.Author, WallTime: opLowStamp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: opHighStamp.OpID, Author: opHighStamp.Author, WallTime: opHighStamp.WallTime},
				Winner:     nitpicking.ConflictWinnerIncoming,
			},
		}
		if diff := cmp.Diff(wantIncoming, repIncomingWins.Conflicts); diff != "" {
			t.Fatalf("incoming-wins concurrent_field_write mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("concurrent_state_write selects greater 4-tuple stamp as winner", func(t *testing.T) {
		t.Parallel()

		// Given: equal HLC, tie broken by ReplicaID ("r-b" > "r-a"), while r-b has an earlier wall_time.
		opHighStamp := nitpicking.Operation{
			OpID: "op-s-1", CausalParent: new("op-create"), ReplicaID: "r-b", HLC: nitpicking.HLC{PhysicalMS: 2000, LogicalCounter: 0},
			WallTime: tEarlier, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpStateSet,
			Payload: nitpicking.StateSetPayload{State: nitpicking.StateDeferred},
		}
		opLowStamp := nitpicking.Operation{
			OpID: "op-s-2", CausalParent: new("op-create"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 2000, LogicalCounter: 0},
			WallTime: tLater, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpStateSet,
			Payload: nitpicking.StateSetPayload{State: nitpicking.StateOpen},
		}

		// When
		repLocalWins, _ := ComputeMergeReport([]nitpicking.Operation{baseCreate, opHighStamp}, []nitpicking.Operation{opLowStamp})
		repIncomingWins, _ := ComputeMergeReport([]nitpicking.Operation{baseCreate, opLowStamp}, []nitpicking.Operation{opHighStamp})

		// Then
		wantLocal := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictConcurrentStateWrite,
				LocalOp:    nitpicking.ConflictOpRef{OpID: opHighStamp.OpID, Author: opHighStamp.Author, WallTime: opHighStamp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: opLowStamp.OpID, Author: opLowStamp.Author, WallTime: opLowStamp.WallTime},
				Winner:     nitpicking.ConflictWinnerLocal,
			},
		}
		if diff := cmp.Diff(wantLocal, repLocalWins.Conflicts); diff != "" {
			t.Fatalf("local-wins concurrent_state_write mismatch (-want +got):\n%s", diff)
		}

		wantIncoming := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictConcurrentStateWrite,
				LocalOp:    nitpicking.ConflictOpRef{OpID: opLowStamp.OpID, Author: opLowStamp.Author, WallTime: opLowStamp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: opHighStamp.OpID, Author: opHighStamp.Author, WallTime: opHighStamp.WallTime},
				Winner:     nitpicking.ConflictWinnerIncoming,
			},
		}
		if diff := cmp.Diff(wantIncoming, repIncomingWins.Conflicts); diff != "" {
			t.Fatalf("incoming-wins concurrent_state_write mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("concurrent_label_write selects greater 4-tuple stamp as winner", func(t *testing.T) {
		t.Parallel()

		// Given: equal HLC and ReplicaID, tie broken by OpID ("op-lbl-b" > "op-lbl-a"), with inverted wall_time.
		opHighStamp := nitpicking.Operation{
			OpID: "op-lbl-b", CausalParent: new("op-create"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 2000, LogicalCounter: 0},
			WallTime: tEarlier, Author: "bob", TicketID: "APP-00001", OpType: nitpicking.OpLabelSet,
			Payload: nitpicking.LabelSetPayload{Key: "Env", Value: "prod"},
		}
		opLowStamp := nitpicking.Operation{
			OpID: "op-lbl-a", CausalParent: new("op-create"), ReplicaID: "r-a", HLC: nitpicking.HLC{PhysicalMS: 2000, LogicalCounter: 0},
			WallTime: tLater, Author: "alice", TicketID: "APP-00001", OpType: nitpicking.OpLabelSet,
			Payload: nitpicking.LabelSetPayload{Key: "env", Value: "dev"},
		}

		// When
		repLocalWins, stateLocal := ComputeMergeReport([]nitpicking.Operation{baseCreate, opHighStamp}, []nitpicking.Operation{opLowStamp})
		repIncomingWins, stateIncoming := ComputeMergeReport([]nitpicking.Operation{baseCreate, opLowStamp}, []nitpicking.Operation{opHighStamp})

		// Then
		if stateLocal.Tickets["APP-00001"].Labels["env"].Value != "prod" || stateIncoming.Tickets["APP-00001"].Labels["env"].Value != "prod" {
			t.Fatalf("expected prod label to win reduction")
		}
		wantLocal := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictConcurrentLabelWrite,
				FieldOrKey: new("env"),
				LocalOp:    nitpicking.ConflictOpRef{OpID: opHighStamp.OpID, Author: opHighStamp.Author, WallTime: opHighStamp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: opLowStamp.OpID, Author: opLowStamp.Author, WallTime: opLowStamp.WallTime},
				Winner:     nitpicking.ConflictWinnerLocal,
			},
		}
		if diff := cmp.Diff(wantLocal, repLocalWins.Conflicts); diff != "" {
			t.Fatalf("local-wins concurrent_label_write mismatch (-want +got):\n%s", diff)
		}

		wantIncoming := []nitpicking.MergeConflict{
			{
				TicketID:   "APP-00001",
				Category:   nitpicking.ConflictConcurrentLabelWrite,
				FieldOrKey: new("env"),
				LocalOp:    nitpicking.ConflictOpRef{OpID: opLowStamp.OpID, Author: opLowStamp.Author, WallTime: opLowStamp.WallTime},
				IncomingOp: nitpicking.ConflictOpRef{OpID: opHighStamp.OpID, Author: opHighStamp.Author, WallTime: opHighStamp.WallTime},
				Winner:     nitpicking.ConflictWinnerIncoming,
			},
		}
		if diff := cmp.Diff(wantIncoming, repIncomingWins.Conflicts); diff != "" {
			t.Fatalf("incoming-wins concurrent_label_write mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestValidateBundle_CommentIDMustBeCanonicalAndMatchTicketID(t *testing.T) {
	t.Parallel()

	baseCreate := nitpicking.Operation{
		OpID:      "op-create-1",
		ReplicaID: "rep-a",
		HLC:       nitpicking.HLC{PhysicalMS: 1796126400000, LogicalCounter: 0},
		WallTime:  time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		Author:    "alice",
		TicketID:  "APP-00001",
		OpType:    nitpicking.OpTicketCreate,
		Payload: nitpicking.TicketCreatePayload{
			Title:    "Target ticket",
			Priority: nitpicking.PriorityP2,
			State:    nitpicking.StateOpen,
		},
	}

	t.Run("accepts canonical comment_id matching op.ticket_id", func(t *testing.T) {
		t.Parallel()
		b := nitpicking.Bundle{
			Version: 1,
			Prefix:  "APP",
			Operations: []nitpicking.Operation{
				baseCreate,
				{
					OpID:         "op-cmt-ok",
					CausalParent: new("op-create-1"),
					ReplicaID:    "rep-a",
					HLC:          nitpicking.HLC{PhysicalMS: 1796126401000, LogicalCounter: 0},
					WallTime:     time.Date(2026, 12, 1, 12, 0, 1, 0, time.UTC),
					Author:       "alice",
					TicketID:     "APP-00001",
					OpType:       nitpicking.OpCommentAdd,
					Payload:      nitpicking.CommentAddPayload{CommentID: "APP-00001-c1a2b3c", Body: "ok"},
				},
			},
		}
		if _, err := ValidateBundle(b, "APP", nil); err != nil {
			t.Fatalf("expected valid bundle, got %v", err)
		}
	})

	for _, badID := range []string{"cmt-1", "APP-00002-c1a2b3c", "APP-00001-C1a2b3c", "APP-00001-c1a2b3u"} {
		t.Run("rejects_"+badID, func(t *testing.T) {
			t.Parallel()
			b := nitpicking.Bundle{
				Version: 1,
				Prefix:  "APP",
				Operations: []nitpicking.Operation{
					baseCreate,
					{
						OpID:         "op-cmt-bad",
						CausalParent: new("op-create-1"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1796126401000, LogicalCounter: 0},
						WallTime:     time.Date(2026, 12, 1, 12, 0, 1, 0, time.UTC),
						Author:       "alice",
						TicketID:     "APP-00001",
						OpType:       nitpicking.OpCommentAdd,
						Payload:      nitpicking.CommentAddPayload{CommentID: badID, Body: "bad"},
					},
				},
			}
			_, err := ValidateBundle(b, "APP", nil)
			if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
				t.Fatalf("badID=%q: got err=%v, want validation_error", badID, err)
			}
		})
	}
}

func TestComputeMergeReport_OperationsLocalOnlyCounts(t *testing.T) {
	t.Parallel()

	mkCreate := func(opID, ticketID string, ms int64) nitpicking.Operation {
		return nitpicking.Operation{
			OpID:      opID,
			ReplicaID: "r-a",
			HLC:       nitpicking.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTime:  time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
			Author:    "alice",
			TicketID:  ticketID,
			OpType:    nitpicking.OpTicketCreate,
			Payload: nitpicking.TicketCreatePayload{
				Title:    "Ticket " + ticketID,
				Priority: nitpicking.PriorityP2,
				State:    nitpicking.StateOpen,
			},
		}
	}

	t.Run("partial overlap counts added, already present, and local-only", func(t *testing.T) {
		t.Parallel()

		// Given
		shared := mkCreate("op-shared", "APP-00001", 1000)
		localOnly := mkCreate("op-local", "APP-00002", 2000)
		incomingOnly := mkCreate("op-inc", "APP-00003", 3000)

		// When
		report, _ := ComputeMergeReport(
			[]nitpicking.Operation{shared, localOnly},
			[]nitpicking.Operation{shared, incomingOnly},
		)

		// Then
		if report.OperationsAdded != 1 || report.OperationsAlreadyPresent != 1 || report.OperationsLocalOnly != 1 {
			t.Fatalf("got added=%d present=%d localOnly=%d, want 1/1/1",
				report.OperationsAdded, report.OperationsAlreadyPresent, report.OperationsLocalOnly)
		}
	})

	t.Run("stale incoming subset reports zero added and positive local-only", func(t *testing.T) {
		t.Parallel()

		// Given
		op1 := mkCreate("op-1", "APP-00001", 1000)
		op2 := mkCreate("op-2", "APP-00002", 2000)
		op3 := mkCreate("op-3", "APP-00003", 3000)

		// When
		report, _ := ComputeMergeReport(
			[]nitpicking.Operation{op1, op2, op3},
			[]nitpicking.Operation{op1},
		)

		// Then
		if report.OperationsAdded != 0 || report.OperationsAlreadyPresent != 1 || report.OperationsLocalOnly != 2 {
			t.Fatalf("got added=%d present=%d localOnly=%d, want 0/1/2",
				report.OperationsAdded, report.OperationsAlreadyPresent, report.OperationsLocalOnly)
		}
	})

	t.Run("identical sets report zero local-only", func(t *testing.T) {
		t.Parallel()

		// Given
		op1 := mkCreate("op-1", "APP-00001", 1000)

		// When
		report, _ := ComputeMergeReport(
			[]nitpicking.Operation{op1},
			[]nitpicking.Operation{op1},
		)

		// Then
		if report.OperationsAdded != 0 || report.OperationsAlreadyPresent != 1 || report.OperationsLocalOnly != 0 {
			t.Fatalf("got added=%d present=%d localOnly=%d, want 0/1/0",
				report.OperationsAdded, report.OperationsAlreadyPresent, report.OperationsLocalOnly)
		}
	})

	t.Run("disjoint sets report all pre-merge ops as local-only", func(t *testing.T) {
		t.Parallel()

		// Given
		local1 := mkCreate("op-l1", "APP-00001", 1000)
		local2 := mkCreate("op-l2", "APP-00002", 2000)
		inc1 := mkCreate("op-i1", "APP-00003", 3000)

		// When
		report, _ := ComputeMergeReport(
			[]nitpicking.Operation{local1, local2},
			[]nitpicking.Operation{inc1},
		)

		// Then
		if report.OperationsAdded != 1 || report.OperationsAlreadyPresent != 0 || report.OperationsLocalOnly != 2 {
			t.Fatalf("got added=%d present=%d localOnly=%d, want 1/0/2",
				report.OperationsAdded, report.OperationsAlreadyPresent, report.OperationsLocalOnly)
		}
	})
}

func TestCombineBundles_OperationsLocalOnly(t *testing.T) {
	t.Parallel()

	mkCreate := func(opID, ticketID string, ms int64) nitpicking.Operation {
		return nitpicking.Operation{
			OpID:      opID,
			ReplicaID: "r-a",
			HLC:       nitpicking.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTime:  time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
			Author:    "alice",
			TicketID:  ticketID,
			OpType:    nitpicking.OpTicketCreate,
			Payload: nitpicking.TicketCreatePayload{
				Title:    "Ticket " + ticketID,
				Priority: nitpicking.PriorityP2,
				State:    nitpicking.StateOpen,
			},
		}
	}

	t.Run("single bundle reports deduplicated length as local-only", func(t *testing.T) {
		t.Parallel()

		// Given: B1 has 2 distinct operations with an identical duplicate op_id.
		op1 := mkCreate("op-1", "APP-00001", 1000)
		op2 := mkCreate("op-2", "APP-00002", 2000)
		b1 := nitpicking.Bundle{
			Version:    nitpicking.BundleVersion,
			Prefix:     "APP",
			Operations: []nitpicking.Operation{op1, op1, op2},
		}

		// When
		res, err := CombineBundles([]nitpicking.Bundle{b1})
		// Then
		if err != nil {
			t.Fatalf("CombineBundles([B1]) failed: %v", err)
		}
		if res.Report.OperationsAdded != 0 || res.Report.OperationsAlreadyPresent != 0 || res.Report.OperationsLocalOnly != 2 {
			t.Fatalf("got added=%d present=%d localOnly=%d, want 0/0/2",
				res.Report.OperationsAdded, res.Report.OperationsAlreadyPresent, res.Report.OperationsLocalOnly)
		}
	})

	t.Run("multi bundle reports B1-only operations", func(t *testing.T) {
		t.Parallel()

		// Given
		opShared := mkCreate("op-shared", "APP-00001", 1000)
		opB1Only := mkCreate("op-b1", "APP-00002", 2000)
		opB2Only := mkCreate("op-b2", "APP-00003", 3000)
		b1 := nitpicking.Bundle{Version: nitpicking.BundleVersion, Prefix: "APP", Operations: []nitpicking.Operation{opShared, opB1Only}}
		b2 := nitpicking.Bundle{Version: nitpicking.BundleVersion, Prefix: "APP", Operations: []nitpicking.Operation{opShared, opB2Only}}

		// When
		res, err := CombineBundles([]nitpicking.Bundle{b1, b2})
		// Then
		if err != nil {
			t.Fatalf("CombineBundles([B1, B2]) failed: %v", err)
		}
		if res.Report.OperationsAdded != 1 || res.Report.OperationsAlreadyPresent != 1 || res.Report.OperationsLocalOnly != 1 {
			t.Fatalf("got added=%d present=%d localOnly=%d, want 1/1/1",
				res.Report.OperationsAdded, res.Report.OperationsAlreadyPresent, res.Report.OperationsLocalOnly)
		}
	})
}
