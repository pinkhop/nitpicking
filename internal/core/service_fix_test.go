package core_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func findDoctorCheck(findings []core.DoctorFinding, checkID string) []core.DoctorFinding {
	var out []core.DoctorFinding
	for _, f := range findings {
		if f.CheckID == checkID {
			out = append(out, f)
		}
	}
	return out
}

func TestService_WorkspaceFix_DanglingParent(t *testing.T) {
	t.Parallel()

	// setupDangling seeds:
	// - APP-dead00 (deleted)
	// - APP-dng001 (parent: APP-dead00 set at create, claimed)
	// - APP-dng002 (parent: APP-vnk999 set via OpFieldUpdate so prior parent slot op is non-create)
	// - APP-chd001 (parent: APP-dng001 — valid child of a dangling ticket, must not be detached)
	setupDangling := func(t *testing.T) (*core.Service, *memory.Store) {
		t.Helper()
		svc, store := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-dead00", Deleted: true},
			seedTicket{ID: "APP-dng001", Parent: "APP-dead00", ClaimToken: "tok-1"},
			seedTicket{ID: "APP-dng002"},
			seedTicket{ID: "APP-chd001", Parent: "APP-dng001"},
		)
		appendToWorkspace(t, store, remoteOperation("APP-dng002", "prior-unk-parent", 20, crdt.OpFieldUpdate, crdt.Payload{
			Field: crdt.FieldParent, FieldValue: new("APP-vnk999"),
		}))
		doc, err := svc.WorkspaceDoctor(t.Context(), human())
		if err != nil {
			t.Fatalf("precondition failed: doctor: %v", err)
		}
		found := findDoctorCheck(doc.Findings, "dangling_parent")
		if len(found) != 1 || doc.Healthy || !found[0].Fixable {
			t.Fatalf("precondition failed: expected 1 fixable dangling_parent finding, got healthy=%v findings=%+v", doc.Healthy, doc.Findings)
		}
		requireSame(t, "precondition dangling ticket IDs", []string{"APP-dng001", "APP-dng002"}, found[0].TicketIDs)
		return svc, store
	}

	t.Run("dry run plans repairs without mutating workspace or clearing doctor finding", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := setupDangling(t)
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "dangling_parent", true)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix dry-run: %v", err)
		}
		requireSame(t, "dry-run result", core.FixResult{
			CheckID:      "dangling_parent",
			DryRun:       true,
			AppliedCount: 0,
			ModifiedTickets: []core.ModifiedTicket{
				{TicketID: "APP-dng001", ClearedParentID: "APP-dead00"},
				{TicketID: "APP-dng002", ClearedParentID: "APP-vnk999"},
			},
		}, res)
		requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))

		doc, err := svc.WorkspaceDoctor(t.Context(), human())
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		if len(findDoctorCheck(doc.Findings, "dangling_parent")) != 1 || doc.Healthy {
			t.Fatalf("expected dangling_parent finding to remain after dry run, got %+v", doc)
		}
	})

	t.Run("real run clears dangling parents, emits audit comments, preserves claims, and clears finding", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := setupDangling(t)
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "dangling_parent", false)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix: %v", err)
		}
		requireSame(t, "fix result", core.FixResult{
			CheckID:      "dangling_parent",
			DryRun:       false,
			AppliedCount: 2,
			ModifiedTickets: []core.ModifiedTicket{
				{TicketID: "APP-dng001", ClearedParentID: "APP-dead00"},
				{TicketID: "APP-dng002", ClearedParentID: "APP-vnk999"},
			},
		}, res)

		after := takeSnapshot(t, store)
		requireValidHistory(t, after)
		requireClockAdvanced(t, before, after)
		requireSame(t, "claims preserved", []string{"APP-dng001"}, after.claimedIDs())

		added := after.operationsSince(before)
		if len(added) != 4 {
			t.Fatalf("expected 4 emitted ops (2 field_update + 2 comment_add), got %d", len(added))
		}
		// Verify dng002's field_update chains onto prior-unk-parent and its comment observes the new field_update op (not prior-unk-parent).
		dng2Field, dng2Comment := added[2], added[3]
		if dng2Field.OpType != crdt.OpFieldUpdate || dng2Field.CausalParent == nil || *dng2Field.CausalParent != "prior-unk-parent" {
			t.Fatalf("expected dng002 field_update to chain onto prior-unk-parent, got %+v", dng2Field)
		}
		if dng2Comment.OpType != crdt.OpCommentAdd || !strings.Contains(dng2Comment.Payload.CommentBody, "APP-vnk999") {
			t.Fatalf("expected audit comment naming APP-vnk999, got %+v", dng2Comment)
		}
		if !slices.Contains(dng2Comment.Payload.ObservedSlotOps, dng2Field.OpID) || slices.Contains(dng2Comment.Payload.ObservedSlotOps, "prior-unk-parent") {
			t.Fatalf("expected comment ObservedSlotOps to contain %s and omit prior-unk-parent, got %v", dng2Field.OpID, dng2Comment.Payload.ObservedSlotOps)
		}

		// Child keeps its parent.
		reduced := crdt.Reduce(after.Operations)
		if reduced.Tickets["APP-chd001"].Parent == nil || *reduced.Tickets["APP-chd001"].Parent != "APP-dng001" {
			t.Fatalf("expected APP-chd001 to keep parent APP-dng001, got %+v", reduced.Tickets["APP-chd001"].Parent)
		}

		doc, err := svc.WorkspaceDoctor(t.Context(), human())
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		if len(findDoctorCheck(doc.Findings, "dangling_parent")) != 0 || !doc.Healthy {
			t.Fatalf("expected healthy workspace with 0 dangling_parent findings, got %+v", doc)
		}
	})

	t.Run("second run is idempotent no-op", func(t *testing.T) {
		t.Parallel()

		// Given: already fixed.
		svc, store := setupDangling(t)
		if _, err := svc.WorkspaceFix(t.Context(), human(), "dangling_parent", false); err != nil {
			t.Fatalf("precondition failed: WorkspaceFix: %v", err)
		}
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "dangling_parent", false)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix second run: %v", err)
		}
		requireSame(t, "idempotent result", core.FixResult{
			CheckID:         "dangling_parent",
			DryRun:          false,
			AppliedCount:    0,
			ModifiedTickets: []core.ModifiedTicket{},
		}, res)
		requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
	})
}

func TestService_WorkspaceFix_ParentCycle(t *testing.T) {
	t.Parallel()

	// setupCycles seeds two disjoint cycles delivered via BundleMerge:
	// - Cycle 1: APP-aaaaaa -> APP-bbbbbb -> APP-cccccc -> APP-aaaaaa, plus hanging APP-zzzzzz -> APP-aaaaaa (greater ID than cycle members!)
	// - Cycle 2: APP-dddddd <-> APP-eeeeee
	setupCycles := func(t *testing.T) (*core.Service, *memory.Store) {
		t.Helper()
		base := []seedTicket{
			{ID: "APP-aaaaaa"},
			{ID: "APP-cccccc", Parent: "APP-aaaaaa"},
			{ID: "APP-bbbbbb", Parent: "APP-cccccc"},
			{ID: "APP-dddddd"},
			{ID: "APP-eeeeee", Parent: "APP-dddddd"},
			{ID: "APP-zzzzzz", Parent: "APP-aaaaaa"},
		}
		svc, store := newSeededWorkspace(t, base...)
		bundleOps := append(seedOperations(base[:5]...),
			remoteOperation("APP-aaaaaa", "cyc-ab", 20, crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-bbbbbb"),
			}),
			remoteOperation("APP-dddddd", "cyc-de", 21, crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-eeeeee"),
			}),
		)
		path := writeBundle(t, store, bundleOps...)
		if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
			t.Fatalf("precondition failed: BundleMerge: %v", err)
		}
		doc, err := svc.WorkspaceDoctor(t.Context(), human())
		if err != nil {
			t.Fatalf("precondition failed: doctor: %v", err)
		}
		found := findDoctorCheck(doc.Findings, "parent_cycle")
		if len(found) != 2 || doc.Healthy {
			t.Fatalf("precondition failed: expected 2 parent_cycle findings, got %+v", doc)
		}
		requireSame(t, "cycle 1 members", []string{"APP-aaaaaa", "APP-bbbbbb", "APP-cccccc"}, found[0].TicketIDs)
		requireSame(t, "cycle 2 members", []string{"APP-dddddd", "APP-eeeeee"}, found[1].TicketIDs)
		return svc, store
	}

	t.Run("dry run plans breaking greatest cycle member without mutating", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := setupCycles(t)
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "parent_cycle", true)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix dry-run: %v", err)
		}
		requireSame(t, "dry-run result", core.FixResult{
			CheckID:      "parent_cycle",
			DryRun:       true,
			AppliedCount: 0,
			ModifiedTickets: []core.ModifiedTicket{
				{TicketID: "APP-cccccc", ClearedParentID: "APP-aaaaaa"},
				{TicketID: "APP-eeeeee", ClearedParentID: "APP-dddddd"},
			},
		}, res)
		requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
	})

	t.Run("real run breaks each cycle at greatest member, keeps hanging descendant, clears finding", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := setupCycles(t)
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "parent_cycle", false)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix: %v", err)
		}
		requireSame(t, "fix result", core.FixResult{
			CheckID:      "parent_cycle",
			DryRun:       false,
			AppliedCount: 2,
			ModifiedTickets: []core.ModifiedTicket{
				{TicketID: "APP-cccccc", ClearedParentID: "APP-aaaaaa"},
				{TicketID: "APP-eeeeee", ClearedParentID: "APP-dddddd"},
			},
		}, res)

		after := takeSnapshot(t, store)
		requireValidHistory(t, after)
		requireClockAdvanced(t, before, after)

		// Hanging descendant APP-zzzzzz stays attached to APP-aaaaaa.
		reduced := crdt.Reduce(after.Operations)
		if reduced.Tickets["APP-zzzzzz"].Parent == nil || *reduced.Tickets["APP-zzzzzz"].Parent != "APP-aaaaaa" {
			t.Fatalf("expected APP-zzzzzz to keep parent APP-aaaaaa, got %+v", reduced.Tickets["APP-zzzzzz"].Parent)
		}

		doc, err := svc.WorkspaceDoctor(t.Context(), human())
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		if len(findDoctorCheck(doc.Findings, "parent_cycle")) != 0 || !doc.Healthy {
			t.Fatalf("expected healthy workspace with 0 parent_cycle findings, got %+v", doc)
		}
	})

	t.Run("second run is idempotent no-op", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := setupCycles(t)
		if _, err := svc.WorkspaceFix(t.Context(), human(), "parent_cycle", false); err != nil {
			t.Fatalf("precondition failed: WorkspaceFix: %v", err)
		}
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "parent_cycle", false)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix second run: %v", err)
		}
		requireSame(t, "idempotent result", core.FixResult{
			CheckID:         "parent_cycle",
			DryRun:          false,
			AppliedCount:    0,
			ModifiedTickets: []core.ModifiedTicket{},
		}, res)
		requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
	})
}

func TestService_WorkspaceFix_DepthExceeded(t *testing.T) {
	t.Parallel()

	// setupDepthExceeded seeds:
	// - 11-level chain via BundleMerge: d01 -> d02 -> d03 -> d04 -> d05 -> d06a (APP-zzzz06) -> d07 -> d08 -> d09 -> d10 -> d11 (APP-aaaa11)
	// - second depth-6 branch: d06b (APP-bbbb06) -> d05
	// - 6-level chain under dangling parent (undefined depth, must NOT be reported or detached)
	// - 6-level chain under merged parent cycle (undefined depth, must NOT be reported or detached)
	setupDepthExceeded := func(t *testing.T) (*core.Service, *memory.Store) {
		t.Helper()
		cycBase := []seedTicket{
			{ID: "APP-cyc001"},
			{ID: "APP-cyc002", Parent: "APP-cyc001"},
		}
		chainBase := []seedTicket{
			{ID: "APP-d01000"},
			{ID: "APP-d02000", Parent: "APP-d01000"},
			{ID: "APP-d03000", Parent: "APP-d02000"},
			{ID: "APP-d04000", Parent: "APP-d03000"},
			{ID: "APP-d05000", Parent: "APP-d04000"},
			{ID: "APP-zzzz06"}, // reparented under d05000 via merge -> depth 6
			{ID: "APP-d07000", Parent: "APP-zzzz06"},
			{ID: "APP-d08000", Parent: "APP-d07000"},
			{ID: "APP-d09000", Parent: "APP-d08000"},
			{ID: "APP-d10000", Parent: "APP-d09000"},
			{ID: "APP-aaaa11", Parent: "APP-d10000"}, // depth 11 -> becomes depth 6 after zzzz06 is detached
			{ID: "APP-bbbb06"},                       // reparented under d05000 via merge -> depth 6
		}
		all := append(slices.Clone(cycBase), chainBase...)
		all = append(all,
			seedTicket{ID: "APP-dead00", Deleted: true},
			seedTicket{ID: "APP-vd0100", Parent: "APP-dead00"},
			seedTicket{ID: "APP-vd0200", Parent: "APP-vd0100"},
			seedTicket{ID: "APP-vd0300", Parent: "APP-vd0200"},
			seedTicket{ID: "APP-vd0400", Parent: "APP-vd0300"},
			seedTicket{ID: "APP-vd0500", Parent: "APP-vd0400"},
			seedTicket{ID: "APP-vd0600", Parent: "APP-vd0500"},
			seedTicket{ID: "APP-vc0100", Parent: "APP-cyc001"},
			seedTicket{ID: "APP-vc0200", Parent: "APP-vc0100"},
			seedTicket{ID: "APP-vc0300", Parent: "APP-vc0200"},
			seedTicket{ID: "APP-vc0400", Parent: "APP-vc0300"},
			seedTicket{ID: "APP-vc0500", Parent: "APP-vc0400"},
			seedTicket{ID: "APP-vc0600", Parent: "APP-vc0500"},
		)
		svc, store := newSeededWorkspace(t, all...)

		bundleOps := append(seedOperations(append(slices.Clone(cycBase), chainBase...)...),
			remoteOperation("APP-cyc001", "merge-cyc", 50, crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-cyc002"),
			}),
			remoteOperation("APP-zzzz06", "merge-z06", 51, crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-d05000"),
			}),
			remoteOperation("APP-bbbb06", "merge-b06", 52, crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-d05000"),
			}),
		)
		path := writeBundle(t, store, bundleOps...)
		if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
			t.Fatalf("precondition failed: BundleMerge: %v", err)
		}

		doc, err := svc.WorkspaceDoctor(t.Context(), human())
		if err != nil {
			t.Fatalf("precondition failed: doctor: %v", err)
		}
		found := findDoctorCheck(doc.Findings, "depth_exceeded")
		if len(found) != 1 {
			t.Fatalf("precondition failed: expected 1 depth_exceeded finding, got %+v", doc.Findings)
		}
		// Sorted canonical IDs of defined-depth > 5 tickets only (no ud* or uc*).
		wantDepthIDs := []string{
			"APP-aaaa11", "APP-bbbb06", "APP-d07000", "APP-d08000", "APP-d09000", "APP-d10000", "APP-zzzz06",
		}
		requireSame(t, "precondition depth_exceeded ticket IDs", wantDepthIDs, found[0].TicketIDs)
		return svc, store
	}

	t.Run("dry run plans multi-pass detachment without mutating", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := setupDepthExceeded(t)
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "depth_exceeded", true)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix dry-run: %v", err)
		}
		requireSame(t, "dry-run result", core.FixResult{
			CheckID:      "depth_exceeded",
			DryRun:       true,
			AppliedCount: 0,
			ModifiedTickets: []core.ModifiedTicket{
				{TicketID: "APP-aaaa11", ClearedParentID: "APP-d10000"},
				{TicketID: "APP-bbbb06", ClearedParentID: "APP-d05000"},
				{TicketID: "APP-zzzz06", ClearedParentID: "APP-d05000"},
			},
		}, res)
		requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
	})

	t.Run("real run detaches only defined-depth > 5 points and clears depth_exceeded finding", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := setupDepthExceeded(t)
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "depth_exceeded", false)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix: %v", err)
		}
		requireSame(t, "fix result", core.FixResult{
			CheckID:      "depth_exceeded",
			DryRun:       false,
			AppliedCount: 3,
			ModifiedTickets: []core.ModifiedTicket{
				{TicketID: "APP-aaaa11", ClearedParentID: "APP-d10000"},
				{TicketID: "APP-bbbb06", ClearedParentID: "APP-d05000"},
				{TicketID: "APP-zzzz06", ClearedParentID: "APP-d05000"},
			},
		}, res)

		after := takeSnapshot(t, store)
		requireValidHistory(t, after)
		requireClockAdvanced(t, before, after)

		// Undefined-depth chains remain attached.
		reduced := crdt.Reduce(after.Operations)
		if reduced.Tickets["APP-vd0600"].Parent == nil || *reduced.Tickets["APP-vd0600"].Parent != "APP-vd0500" {
			t.Fatalf("expected APP-vd0600 to remain attached, got %+v", reduced.Tickets["APP-vd0600"].Parent)
		}
		if reduced.Tickets["APP-vc0600"].Parent == nil || *reduced.Tickets["APP-vc0600"].Parent != "APP-vc0500" {
			t.Fatalf("expected APP-vc0600 to remain attached, got %+v", reduced.Tickets["APP-vc0600"].Parent)
		}

		doc, err := svc.WorkspaceDoctor(t.Context(), human())
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		if len(findDoctorCheck(doc.Findings, "depth_exceeded")) != 0 {
			t.Fatalf("expected 0 depth_exceeded findings, got %+v", doc.Findings)
		}
		if len(findDoctorCheck(doc.Findings, "dangling_parent")) != 1 || len(findDoctorCheck(doc.Findings, "parent_cycle")) != 1 {
			t.Fatalf("expected dangling_parent and parent_cycle findings to remain, got %+v", doc.Findings)
		}
	})

	t.Run("second run is idempotent no-op", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := setupDepthExceeded(t)
		if _, err := svc.WorkspaceFix(t.Context(), human(), "depth_exceeded", false); err != nil {
			t.Fatalf("precondition failed: WorkspaceFix: %v", err)
		}
		before := takeSnapshot(t, store)

		// When
		res, err := svc.WorkspaceFix(t.Context(), human(), "depth_exceeded", false)
		// Then
		if err != nil {
			t.Fatalf("WorkspaceFix second run: %v", err)
		}
		requireSame(t, "idempotent result", core.FixResult{
			CheckID:         "depth_exceeded",
			DryRun:          false,
			AppliedCount:    0,
			ModifiedTickets: []core.ModifiedTicket{},
		}, res)
		requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
	})
}

func TestService_WorkspaceFix_ValidationAndModes(t *testing.T) {
	t.Parallel()

	t.Run("nit and nitpicking both allow the three mandatory parent checks", func(t *testing.T) {
		t.Parallel()

		for _, mode := range []core.ClientMode{core.ModeNit, core.ModeNitpicking} {
			for _, check := range []string{"dangling_parent", "parent_cycle", "depth_exceeded"} {
				t.Run(string(rune('0'+mode))+"/"+check, func(t *testing.T) {
					t.Parallel()

					svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-dead00", Deleted: true}, seedTicket{ID: "APP-dng000", Parent: "APP-dead00"})
					sh := human()
					sh.Mode = mode
					res, err := svc.WorkspaceFix(t.Context(), sh, check, false)
					if err != nil {
						t.Fatalf("WorkspaceFix(%s): %v", check, err)
					}
					if res.CheckID != check {
						t.Fatalf("unexpected check ID %q", res.CheckID)
					}
					_ = store
				})
			}
		}
	})

	t.Run("refusals: missing author on dry-run with zero findings, disallowed and unknown checks", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name   string
			mode   core.ClientMode
			author string
			check  string
			dryRun bool
		}{
			{"missing author on dry-run", core.ModeNitpicking, "", "dangling_parent", true},
			{"blocker_cycle non-fixable", core.ModeNitpicking, "alice", "blocker_cycle", false},
			{"all blanket mode rejected", core.ModeNitpicking, "alice", "all", false},
			{"unknown check rejected", core.ModeNit, "alice", "nonexistent", false},
			{"search_index rejected in nit", core.ModeNit, "alice", "search_index", false},
			{"local_claims rejected in nit", core.ModeNit, "alice", "local_claims", false},
			{"local_claims rejected in nit on dry-run", core.ModeNit, "alice", "local_claims", true},
			{"local_claims missing author on dry-run", core.ModeNitpicking, "", "local_claims", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
				before := takeSnapshot(t, store)
				sh := human()
				sh.Mode = tc.mode
				sh.Author = tc.author

				_, err := svc.WorkspaceFix(t.Context(), sh, tc.check, tc.dryRun)
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}
	})
}
