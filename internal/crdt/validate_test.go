package crdt_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// validBaselineBundle returns a fresh, self-contained valid bundle covering all 10 op_types.
func validBaselineBundle() crdt.Bundle {
	return crdt.Bundle{
		Version: 1,
		Prefix:  "PRJ",
		Operations: []crdt.Operation{
			{
				OpID:       "op-create-a",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 100, LogicalCounter: 0},
				WallTimeMS: 100,
				Author:     "alice",
				TicketID:   "PRJ-000001",
				OpType:     crdt.OpTicketCreate,
				Payload: crdt.Payload{
					Title:              "Alpha",
					Description:        "desc a",
					AcceptanceCriteria: "ac a",
					Priority:           crdt.PriorityP1,
					State:              crdt.StateOpen,
				},
			},
			{
				OpID:       "op-create-b",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 101, LogicalCounter: 0},
				WallTimeMS: 101,
				Author:     "alice",
				TicketID:   "PRJ-000002",
				OpType:     crdt.OpTicketCreate,
				Payload: crdt.Payload{
					Title:    "Beta",
					Priority: crdt.PriorityP2,
					State:    crdt.StateOpen,
					Parent:   new("PRJ-000001"),
				},
			},
			{
				OpID:       "op-create-c",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 102, LogicalCounter: 0},
				WallTimeMS: 102,
				Author:     "alice",
				TicketID:   "PRJ-000003",
				OpType:     crdt.OpTicketCreate,
				Payload: crdt.Payload{
					Title:    "Gamma",
					Priority: crdt.PriorityP3,
					State:    crdt.StateDeferred,
				},
			},
			{
				OpID:         "op-field-title",
				CausalParent: new("op-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 200, LogicalCounter: 0},
				WallTimeMS:   200,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Alpha Updated")},
			},
			{
				OpID:         "op-state-def",
				CausalParent: new("op-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 201, LogicalCounter: 0},
				WallTimeMS:   201,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: crdt.StateDeferred},
			},
			{
				OpID:         "op-label-set",
				CausalParent: new("op-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 202, LogicalCounter: 0},
				WallTimeMS:   202,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpLabelSet,
				Payload:      crdt.Payload{LabelKey: "Env", LabelValue: "prod"},
			},
			{
				OpID:         "op-label-rem",
				CausalParent: new("op-label-set"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 203, LogicalCounter: 0},
				WallTimeMS:   203,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpLabelRemove,
				Payload:      crdt.Payload{LabelKey: "env"},
			},
			{
				OpID:       "op-blocking",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 204, LogicalCounter: 0},
				WallTimeMS: 204,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000002"},
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			{
				OpID:       "op-related",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 205, LogicalCounter: 0},
				WallTimeMS: 205,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000002"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				OpID:         "op-comment",
				CausalParent: new("op-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 206, LogicalCounter: 0},
				WallTimeMS:   206,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:       "PRJ-000001-c000001",
					CommentBody:     "Looks good",
					ObservedSlotOps: []string{"op-blocking", "op-field-title", "op-related"},
				},
			},
			{
				OpID:         "op-dismiss",
				CausalParent: new("op-field-title"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 207, LogicalCounter: 0},
				WallTimeMS:   207,
				Author:       "alice",
				OpType:       crdt.OpBranchDismiss,
			},
			{
				OpID:         "op-delete-c",
				CausalParent: new("op-create-c"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 208, LogicalCounter: 0},
				WallTimeMS:   208,
				Author:       "alice",
				TicketID:     "PRJ-000003",
				OpType:       crdt.OpTicketDelete,
				Payload:      crdt.Payload{ObservedLeafOps: []string{"op-create-c"}},
			},
		},
	}
}

func opIndex(t *testing.T, ops []crdt.Operation, id string) int {
	t.Helper()
	idx := slices.IndexFunc(ops, func(op crdt.Operation) bool { return op.OpID == id })
	if idx < 0 {
		t.Fatalf("setup: operation %q not found in baseline bundle", id)
	}
	return idx
}

func assertValidationError(t *testing.T, err error, wantKind crdt.ValidationErrorKind, wantOpID string) {
	t.Helper()
	_ = requireValidationError(t, err, wantKind, wantOpID)
}

func requireValidationError(t *testing.T, err error, wantKind crdt.ValidationErrorKind, wantOpID string) *crdt.ValidationError {
	t.Helper()
	ve, ok := errors.AsType[*crdt.ValidationError](err)
	if !ok {
		t.Fatalf("expected *crdt.ValidationError, got %v", err)
	}
	if ve.Kind != wantKind {
		t.Fatalf("ValidationError.Kind = %v, want %v (msg: %s)", ve.Kind, wantKind, ve.Message)
	}
	if wantOpID != "" && ve.OpID != wantOpID {
		t.Fatalf("ValidationError.OpID = %q, want %q (msg: %s)", ve.OpID, wantOpID, ve.Message)
	}
	return ve
}

func TestValidateBundle_ValidBaseline_Succeeds(t *testing.T) {
	t.Parallel()

	// Given
	b := validBaselineBundle()

	// When
	ops, err := crdt.ValidateBundle(b)
	// Then
	if err != nil {
		t.Fatalf("ValidateBundle(baseline) failed: %v", err)
	}
	if len(ops) != len(b.Operations) {
		t.Fatalf("got %d ops, want %d", len(ops), len(b.Operations))
	}
	for i := 1; i < len(ops); i++ {
		if crdt.CompareStamp(ops[i-1], ops[i]) >= 0 {
			t.Fatalf("ops[%d] stamp %v not strictly greater than ops[%d] %v", i, ops[i].HLC, i-1, ops[i-1].HLC)
		}
	}
}

func TestValidateBundle_NPB1_VALID_001_BundleAndEnvelopeRules(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(t *testing.T, b *crdt.Bundle)
		wantOpID string
	}{
		{
			name:   "bundle_version_zero",
			mutate: func(_ *testing.T, b *crdt.Bundle) { b.Version = 0 },
		},
		{
			name:   "bundle_version_two",
			mutate: func(_ *testing.T, b *crdt.Bundle) { b.Version = 2 },
		},
		{
			name:   "bundle_prefix_empty",
			mutate: func(_ *testing.T, b *crdt.Bundle) { b.Prefix = "" },
		},
		{
			name:   "bundle_prefix_lowercase",
			mutate: func(_ *testing.T, b *crdt.Bundle) { b.Prefix = "prj" },
		},
		{
			name:   "bundle_prefix_too_long",
			mutate: func(_ *testing.T, b *crdt.Bundle) { b.Prefix = "ABCDEFGHIJK" },
		},
		{
			name: "op_id_empty",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].OpID = ""
			},
		},
		{
			name: "op_id_whitespace",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].OpID = "op bad"
			},
			wantOpID: "op bad",
		},
		{
			name: "replica_id_empty",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].ReplicaID = ""
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "replica_id_non_printable",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].ReplicaID = "rep\x7f"
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "hlc_physical_ms_exceeds_max_safe",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].HLC.PhysicalMS = crdt.MaxSafeUint + 1
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "hlc_logical_counter_exceeds_max_safe",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].HLC.LogicalCounter = crdt.MaxSafeUint + 1
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "wall_time_ms_exceeds_max_safe",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].WallTimeMS = crdt.MaxSafeUint + 1
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "author_empty",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].Author = ""
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "author_exceeds_64_runes",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].Author = strings.Repeat("a", 65)
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "author_contains_whitespace",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].Author = "alice smith"
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "author_punctuation_only",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].Author = "---"
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "ticket_scoped_wrong_prefix",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].TicketID = "OTH-000001"
			},
			wantOpID: "op-field-title",
		},
		{
			name: "ticket_scoped_invalid_crockford_char",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].TicketID = "PRJ-00000i"
			},
			wantOpID: "op-field-title",
		},
		{
			name: "ticket_scoped_carries_endpoints",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].Endpoints = [2]string{"PRJ-000001", "PRJ-000002"}
			},
			wantOpID: "op-field-title",
		},
		{
			name: "pair_scoped_carries_ticket_id",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-blocking")].TicketID = "PRJ-000001"
			},
			wantOpID: "op-blocking",
		},
		{
			name: "pair_scoped_invalid_endpoint_0",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-blocking")].Endpoints[0] = "OTH-000001"
			},
			wantOpID: "op-blocking",
		},
		{
			name: "pair_scoped_invalid_endpoint_1",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-blocking")].Endpoints[1] = "PRJ-00000u"
			},
			wantOpID: "op-blocking",
		},
		{
			name: "pair_scoped_unsorted_endpoints",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-blocking")].Endpoints = [2]string{"PRJ-000002", "PRJ-000001"}
			},
			wantOpID: "op-blocking",
		},
		{
			name: "pair_scoped_self_relationship",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-related")].Endpoints = [2]string{"PRJ-000001", "PRJ-000001"}
			},
			wantOpID: "op-related",
		},
		{
			name: "branch_dismiss_with_ticket_id",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].TicketID = "PRJ-000001"
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "branch_dismiss_with_endpoints",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].Endpoints = [2]string{"PRJ-000001", "PRJ-000002"}
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "unknown_op_type",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].OpType = "mystery_op"
			},
			wantOpID: "op-dismiss",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			tc.mutate(t, &b)

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrStructuralViolation, tc.wantOpID)
		})
	}
}

func TestValidateBundle_NPB1_VALID_001_PayloadRules(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(t *testing.T, b *crdt.Bundle)
		wantOpID string
	}{
		{
			name: "ticket_create_empty_title",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-create-a")].Payload.Title = ""
			},
			wantOpID: "op-create-a",
		},
		{
			name: "ticket_create_punctuation_only_title",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-create-a")].Payload.Title = "!!!"
			},
			wantOpID: "op-create-a",
		},
		{
			name: "ticket_create_non_assignable_description",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-create-a")].Payload.Description = "bad\x00"
			},
			wantOpID: "op-create-a",
		},
		{
			name: "ticket_create_non_assignable_acceptance_criteria",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-create-a")].Payload.AcceptanceCriteria = "bad\x7f"
			},
			wantOpID: "op-create-a",
		},
		{
			name: "ticket_create_invalid_priority",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-create-a")].Payload.Priority = "P9"
			},
			wantOpID: "op-create-a",
		},
		{
			name: "ticket_create_state_closed",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-create-a")].Payload.State = crdt.StateClosed
			},
			wantOpID: "op-create-a",
		},
		{
			name: "ticket_create_malformed_parent",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-create-b")].Payload.Parent = new("BAD-000001")
			},
			wantOpID: "op-create-b",
		},
		{
			name: "ticket_create_self_parent",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-create-b")].Payload.Parent = new("PRJ-000002")
			},
			wantOpID: "op-create-b",
		},
		{
			name: "field_update_invalid_field",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].Payload.Field = "bogus"
			},
			wantOpID: "op-field-title",
		},
		{
			name: "field_update_title_nil",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].Payload.FieldValue = nil
			},
			wantOpID: "op-field-title",
		},
		{
			name: "field_update_title_invalid",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].Payload.FieldValue = new("   ")
			},
			wantOpID: "op-field-title",
		},
		{
			name: "field_update_description_nil",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				op := &b.Operations[opIndex(t, b.Operations, "op-field-title")]
				op.Payload = crdt.Payload{Field: crdt.FieldDescription, FieldValue: nil}
			},
			wantOpID: "op-field-title",
		},
		{
			name: "field_update_description_non_assignable",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				op := &b.Operations[opIndex(t, b.Operations, "op-field-title")]
				op.Payload = crdt.Payload{Field: crdt.FieldDescription, FieldValue: new("a\x00b")}
			},
			wantOpID: "op-field-title",
		},
		{
			name: "field_update_priority_invalid",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				op := &b.Operations[opIndex(t, b.Operations, "op-field-title")]
				op.Payload = crdt.Payload{Field: crdt.FieldPriority, FieldValue: new("P5")}
			},
			wantOpID: "op-field-title",
		},
		{
			name: "field_update_parent_malformed",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				op := &b.Operations[opIndex(t, b.Operations, "op-field-title")]
				op.Payload = crdt.Payload{Field: crdt.FieldParent, FieldValue: new("OTH-000002")}
			},
			wantOpID: "op-field-title",
		},
		{
			name: "field_update_parent_self",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				op := &b.Operations[opIndex(t, b.Operations, "op-field-title")]
				op.Payload = crdt.Payload{Field: crdt.FieldParent, FieldValue: new("PRJ-000001")}
			},
			wantOpID: "op-field-title",
		},
		{
			name: "state_set_invalid_state",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-state-def")].Payload.State = "deleted"
			},
			wantOpID: "op-state-def",
		},
		{
			name: "ticket_delete_empty_observed_leaf_ops",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-delete-c")].Payload.ObservedLeafOps = nil
			},
			wantOpID: "op-delete-c",
		},
		{
			name: "ticket_delete_unsorted_observed_leaf_ops",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-del-a", CausalParent: new("op-create-a"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 300}, WallTimeMS: 300, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete,
					Payload: crdt.Payload{ObservedLeafOps: []string{"op-state-def", "op-field-title"}},
				})
			},
			wantOpID: "op-del-a",
		},
		{
			name: "ticket_delete_duplicate_observed_leaf_ops",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-delete-c")].Payload.ObservedLeafOps = []string{"op-create-c", "op-create-c"}
			},
			wantOpID: "op-delete-c",
		},
		{
			name: "label_set_invalid_key_starts_with_digit",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-set")].Payload.LabelKey = "1bad"
			},
			wantOpID: "op-label-set",
		},
		{
			name: "label_set_invalid_key_contains_colon",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-set")].Payload.LabelKey = "a:b"
			},
			wantOpID: "op-label-set",
		},
		{
			name: "label_set_invalid_key_too_long",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-set")].Payload.LabelKey = strings.Repeat("k", 65)
			},
			wantOpID: "op-label-set",
		},
		{
			name: "label_set_invalid_value_empty",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-set")].Payload.LabelValue = ""
			},
			wantOpID: "op-label-set",
		},
		{
			name: "label_set_invalid_value_whitespace",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-set")].Payload.LabelValue = "a b"
			},
			wantOpID: "op-label-set",
		},
		{
			name: "label_set_invalid_value_punctuation_only",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-set")].Payload.LabelValue = "---"
			},
			wantOpID: "op-label-set",
		},
		{
			name: "label_set_invalid_value_too_long",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-set")].Payload.LabelValue = strings.Repeat("v", 257)
			},
			wantOpID: "op-label-set",
		},
		{
			name: "label_remove_invalid_key",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-rem")].Payload.LabelKey = ""
			},
			wantOpID: "op-label-rem",
		},
		{
			name: "blocking_set_invalid_direction",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-blocking")].Payload.BlockingDirection = "sideways"
			},
			wantOpID: "op-blocking",
		},
		{
			name: "related_set_invalid_state",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-related")].Payload.RelatedState = "maybe"
			},
			wantOpID: "op-related",
		},
		{
			name: "comment_add_wrong_ticket_in_comment_id",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].Payload.CommentID = "PRJ-000002-c000001"
			},
			wantOpID: "op-comment",
		},
		{
			name: "comment_add_invalid_crockford_comment_id",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].Payload.CommentID = "PRJ-000001-c00000o"
			},
			wantOpID: "op-comment",
		},
		{
			name: "comment_add_whitespace_only_body",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].Payload.CommentBody = " \t\n "
			},
			wantOpID: "op-comment",
		},
		{
			name: "comment_add_unsorted_observed_slot_ops",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].Payload.ObservedSlotOps = []string{"op-related", "op-blocking"}
			},
			wantOpID: "op-comment",
		},
		{
			name: "comment_add_duplicate_observed_slot_ops",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].Payload.ObservedSlotOps = []string{"op-blocking", "op-blocking"}
			},
			wantOpID: "op-comment",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			tc.mutate(t, &b)

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrStructuralViolation, tc.wantOpID)
		})
	}
}

func TestValidateBundle_NPB1_VALID_002_Rule1_RootsUnderEmpty(t *testing.T) {
	t.Parallel()

	t.Run("ticket_create_non_null_parent_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-create-b")].CausalParent = new("op-create-a")

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		assertValidationError(t, err, crdt.ErrStructuralViolation, "op-create-b")
	})

	t.Run("duplicate_distinct_ticket_create_collision_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		dup := b.Operations[opIndex(t, b.Operations, "op-create-a")]
		dup.OpID = "op-create-a-dup"
		dup.HLC.PhysicalMS = 150
		b.Operations = append(b.Operations, dup)

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		ve := requireValidationError(t, err, crdt.ErrTicketIDCollision, "")
		if diff := cmp.Diff([]string{"PRJ-000001"}, ve.TicketIDs); diff != "" {
			t.Fatalf("TicketIDs mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("blocking_set_none_with_null_parent_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-blocking")].Payload.BlockingDirection = crdt.BlockingNone

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		assertValidationError(t, err, crdt.ErrStructuralViolation, "op-blocking")
	})

	t.Run("related_set_absent_with_null_parent_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-related")].Payload.RelatedState = crdt.RelatedAbsent

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		assertValidationError(t, err, crdt.ErrStructuralViolation, "op-related")
	})

	t.Run("concurrent_initial_relationship_roots_accepted", func(t *testing.T) {
		t.Parallel()
		// Given: multiple distinct blocking_set and related_set ops with causal_parent == nil on same endpoints.
		b := validBaselineBundle()
		b.Operations = append(b.Operations,
			crdt.Operation{
				OpID: "op-blocking-fork", ReplicaID: "rep-2", HLC: crdt.HLC{PhysicalMS: 210}, WallTimeMS: 210,
				Author: "bob", Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpBlockingSet,
				Payload: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
			},
			crdt.Operation{
				OpID: "op-related-fork", ReplicaID: "rep-2", HLC: crdt.HLC{PhysicalMS: 211}, WallTimeMS: 211,
				Author: "bob", Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpRelatedSet,
				Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
		)

		// When
		_, err := crdt.ValidateBundle(b)
		// Then
		if err != nil {
			t.Fatalf("expected concurrent initial relationship ops to succeed, got %v", err)
		}
	})

	nonRootOps := []string{
		"op-field-title",
		"op-state-def",
		"op-label-set",
		"op-label-rem",
		"op-comment",
		"op-dismiss",
		"op-delete-c",
	}
	for _, opID := range nonRootOps {
		t.Run("null_parent_rejected_for_"+opID, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			b.Operations[opIndex(t, b.Operations, opID)].CausalParent = nil

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrStructuralViolation, opID)
		})
	}
}

func TestValidateBundle_NPB1_VALID_002_Rule2_ParentExistenceAndScope(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(t *testing.T, b *crdt.Bundle)
		wantOpID string
	}{
		{
			name: "missing_parent_ticket_scoped",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].CausalParent = new("op-nonexistent")
			},
			wantOpID: "op-field-title",
		},
		{
			name: "missing_parent_pair_scoped",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-blocking")].CausalParent = new("op-nonexistent")
			},
			wantOpID: "op-blocking",
		},
		{
			name: "missing_parent_branch_dismiss",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].CausalParent = new("op-nonexistent")
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "cross_ticket_parent",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].CausalParent = new("op-create-b")
			},
			wantOpID: "op-field-title",
		},
		{
			name: "pair_scoped_parent_wrong_op_type",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-blk-bad-parent", CausalParent: new("op-related"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 220}, WallTimeMS: 220, Author: "alice",
					Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpBlockingSet,
					Payload: crdt.Payload{BlockingDirection: crdt.BlockingNone},
				})
			},
			wantOpID: "op-blk-bad-parent",
		},
		{
			name: "pair_scoped_parent_different_endpoints",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-blk-wrong-pair", CausalParent: new("op-blocking"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 220}, WallTimeMS: 220, Author: "alice",
					Endpoints: [2]string{"PRJ-000001", "PRJ-000003"}, OpType: crdt.OpBlockingSet,
					Payload: crdt.Payload{BlockingDirection: crdt.BlockingNone},
				})
			},
			wantOpID: "op-blk-wrong-pair",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			tc.mutate(t, &b)

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrStructuralViolation, tc.wantOpID)
		})
	}
}

func TestValidateBundle_NPB1_VALID_002_Rule3_Acyclicity(t *testing.T) {
	t.Parallel()

	t.Run("self_cycle_field_update_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-field-title")].CausalParent = new("op-field-title")

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		assertValidationError(t, err, crdt.ErrStructuralViolation, "op-field-title")
	})

	t.Run("two_node_field_update_cycle_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-field-title")].CausalParent = new("op-field-cycle")
		b.Operations = append(b.Operations, crdt.Operation{
			OpID: "op-field-cycle", CausalParent: new("op-field-title"), ReplicaID: "rep-1",
			HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
			TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate,
			Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Cycle")},
		})

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		ve := requireValidationError(t, err, crdt.ErrStructuralViolation, "")
		if ve.OpID != "op-field-title" && ve.OpID != "op-field-cycle" {
			t.Fatalf("expected cycle OpID to name a cycle member, got %q", ve.OpID)
		}
	})

	t.Run("two_node_blocking_set_cycle_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-blocking")].CausalParent = new("op-blk-cycle")
		b.Operations = append(b.Operations, crdt.Operation{
			OpID: "op-blk-cycle", CausalParent: new("op-blocking"), ReplicaID: "rep-1",
			HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
			Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpBlockingSet,
			Payload: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
		})

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		ve := requireValidationError(t, err, crdt.ErrStructuralViolation, "")
		if ve.OpID != "op-blocking" && ve.OpID != "op-blk-cycle" {
			t.Fatalf("expected cycle OpID to name a cycle member, got %q", ve.OpID)
		}
	})

	t.Run("three_node_state_cycle_rejected", func(t *testing.T) {
		t.Parallel()
		// Given: op-state-def -> op-s2 -> op-s3 -> op-state-def (none closed, so passes Rule 4).
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-state-def")].CausalParent = new("op-s3")
		b.Operations = append(b.Operations,
			crdt.Operation{
				OpID: "op-s2", CausalParent: new("op-state-def"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 251}, WallTimeMS: 251, Author: "alice",
				TicketID: "PRJ-000001", OpType: crdt.OpStateSet,
				Payload: crdt.Payload{State: crdt.StateOpen},
			},
			crdt.Operation{
				OpID: "op-s3", CausalParent: new("op-s2"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 252}, WallTimeMS: 252, Author: "alice",
				TicketID: "PRJ-000001", OpType: crdt.OpStateSet,
				Payload: crdt.Payload{State: crdt.StateDeferred},
			},
		)

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		ve := requireValidationError(t, err, crdt.ErrStructuralViolation, "")
		if ve.OpID != "op-state-def" && ve.OpID != "op-s2" && ve.OpID != "op-s3" {
			t.Fatalf("expected cycle OpID to name a cycle member, got %q", ve.OpID)
		}
	})

	t.Run("ticket_delete_observing_node_in_cycle_terminates_and_rejects", func(t *testing.T) {
		t.Parallel()
		// Given: place an OpTicketDelete whose observed_leaf_ops enters the cycle BEFORE
		// the cycle nodes so that omitting validateAcyclicity would loop forever in
		// isAncestorOrSelf instead of being masked by HLC monotonicity checks.
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-field-title")].CausalParent = new("op-field-cycle")
		cycleOp := crdt.Operation{
			OpID: "op-field-cycle", CausalParent: new("op-field-title"), ReplicaID: "rep-1",
			HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
			TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate,
			Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Cycle")},
		}
		delBeforeCycle := crdt.Operation{
			OpID: "op-del-before-cycle", CausalParent: new("op-create-a"), ReplicaID: "rep-1",
			HLC: crdt.HLC{PhysicalMS: 300}, WallTimeMS: 300, Author: "alice",
			TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete,
			Payload: crdt.Payload{ObservedLeafOps: []string{"op-field-title"}},
		}
		b.Operations = append([]crdt.Operation{delBeforeCycle}, append(b.Operations, cycleOp)...)

		// When
		_, err := crdt.ValidateBundle(b)

		// Then
		ve := requireValidationError(t, err, crdt.ErrStructuralViolation, "")
		if ve.OpID != "op-field-title" && ve.OpID != "op-field-cycle" {
			t.Fatalf("expected cycle OpID to name a cycle member, got %q", ve.OpID)
		}
	})
}

func TestValidateBundle_NPB1_VALID_002_Rule4_PerTypeParentConstraints(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(t *testing.T, b *crdt.Bundle)
		wantOpID string
	}{
		{
			name: "field_update_parent_is_different_field",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-field-desc", CausalParent: new("op-field-title"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate,
					Payload: crdt.Payload{Field: crdt.FieldDescription, FieldValue: new("new desc")},
				})
			},
			wantOpID: "op-field-desc",
		},
		{
			name: "field_update_parent_is_state_set",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-field-bad", CausalParent: new("op-state-def"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate,
					Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("T")},
				})
			},
			wantOpID: "op-field-bad",
		},
		{
			name: "state_set_parent_is_closed_state_set",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations,
					crdt.Operation{
						OpID: "op-state-close", CausalParent: new("op-state-def"), ReplicaID: "rep-1",
						HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
						TicketID: "PRJ-000001", OpType: crdt.OpStateSet,
						Payload: crdt.Payload{State: crdt.StateClosed},
					},
					crdt.Operation{
						OpID: "op-state-after-close", CausalParent: new("op-state-close"), ReplicaID: "rep-1",
						HLC: crdt.HLC{PhysicalMS: 251}, WallTimeMS: 251, Author: "alice",
						TicketID: "PRJ-000001", OpType: crdt.OpStateSet,
						Payload: crdt.Payload{State: crdt.StateOpen},
					},
				)
			},
			wantOpID: "op-state-after-close",
		},
		{
			name: "state_set_parent_is_field_update",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-state-bad", CausalParent: new("op-field-title"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpStateSet,
					Payload: crdt.Payload{State: crdt.StateOpen},
				})
			},
			wantOpID: "op-state-bad",
		},
		{
			name: "ticket_delete_parent_is_field_update",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-del-bad", CausalParent: new("op-field-title"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete,
					Payload: crdt.Payload{ObservedLeafOps: []string{"op-field-title"}},
				})
			},
			wantOpID: "op-del-bad",
		},
		{
			name: "ticket_delete_parent_is_ticket_delete",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-del-2", CausalParent: new("op-delete-c"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000003", OpType: crdt.OpTicketDelete,
					Payload: crdt.Payload{ObservedLeafOps: []string{"op-create-c"}},
				})
			},
			wantOpID: "op-del-2",
		},
		{
			name: "label_set_parent_is_different_key",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-lbl-bad", CausalParent: new("op-label-set"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpLabelSet,
					Payload: crdt.Payload{LabelKey: "other", LabelValue: "v"},
				})
			},
			wantOpID: "op-lbl-bad",
		},
		{
			name: "label_remove_parent_is_ticket_create",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-rem")].CausalParent = new("op-create-a")
			},
			wantOpID: "op-label-rem",
		},
		{
			name: "label_remove_parent_is_label_remove",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-lbl-rem-2", CausalParent: new("op-label-rem"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpLabelRemove,
					Payload: crdt.Payload{LabelKey: "env"},
				})
			},
			wantOpID: "op-lbl-rem-2",
		},
		{
			name: "label_remove_parent_different_key",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-label-rem")].Payload.LabelKey = "tier"
			},
			wantOpID: "op-label-rem",
		},
		{
			name: "blocking_set_parent_same_direction",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-blk-same", CausalParent: new("op-blocking"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpBlockingSet,
					Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
				})
			},
			wantOpID: "op-blk-same",
		},
		{
			name: "related_set_parent_same_state",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-rel-same", CausalParent: new("op-related"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpRelatedSet,
					Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
				})
			},
			wantOpID: "op-rel-same",
		},
		{
			name: "comment_add_parent_not_ticket_create",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].CausalParent = new("op-field-title")
			},
			wantOpID: "op-comment",
		},
		{
			name: "branch_dismiss_parent_is_ticket_create",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-dismiss")].CausalParent = new("op-create-a")
			},
			wantOpID: "op-dismiss",
		},
		{
			name: "branch_dismiss_parent_is_ticket_delete",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-dismiss-del", CausalParent: new("op-delete-c"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					OpType: crdt.OpBranchDismiss,
				})
			},
			wantOpID: "op-dismiss-del",
		},
		{
			name: "branch_dismiss_parent_is_branch_dismiss",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-dismiss-2", CausalParent: new("op-dismiss"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					OpType: crdt.OpBranchDismiss,
				})
			},
			wantOpID: "op-dismiss-2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			tc.mutate(t, &b)

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrStructuralViolation, tc.wantOpID)
		})
	}
}

func TestValidateBundle_NPB1_VALID_002_Rule5_RelationshipEndpointsExist(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(b *crdt.Bundle)
		wantOpID string
	}{
		{
			name: "blocking_set_missing_endpoint_0_create",
			mutate: func(b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-blk-miss0", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250,
					Author: "alice", Endpoints: [2]string{"PRJ-000000", "PRJ-000001"}, OpType: crdt.OpBlockingSet,
					Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
				})
			},
			wantOpID: "op-blk-miss0",
		},
		{
			name: "blocking_set_missing_endpoint_1_create",
			mutate: func(b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-blk-miss1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250,
					Author: "alice", Endpoints: [2]string{"PRJ-000001", "PRJ-000009"}, OpType: crdt.OpBlockingSet,
					Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
				})
			},
			wantOpID: "op-blk-miss1",
		},
		{
			name: "related_set_missing_endpoint_0_create",
			mutate: func(b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-rel-miss0", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250,
					Author: "alice", Endpoints: [2]string{"PRJ-000000", "PRJ-000001"}, OpType: crdt.OpRelatedSet,
					Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
				})
			},
			wantOpID: "op-rel-miss0",
		},
		{
			name: "related_set_missing_endpoint_1_create",
			mutate: func(b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-rel-miss1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250,
					Author: "alice", Endpoints: [2]string{"PRJ-000001", "PRJ-000009"}, OpType: crdt.OpRelatedSet,
					Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
				})
			},
			wantOpID: "op-rel-miss1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			tc.mutate(&b)

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrStructuralViolation, tc.wantOpID)
		})
	}
}

func TestValidateBundle_NPB1_VALID_002_Rule6_ObservationReachability(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(t *testing.T, b *crdt.Bundle)
		wantOpID string
	}{
		{
			name: "ticket_delete_observed_leaf_missing",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-delete-c")].Payload.ObservedLeafOps = []string{"op-create-c", "op-missing"}
			},
			wantOpID: "op-delete-c",
		},
		{
			name: "ticket_delete_observed_leaf_is_ticket_delete",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-del-c-2", CausalParent: new("op-create-c"), ReplicaID: "rep-2",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "bob",
					TicketID: "PRJ-000003", OpType: crdt.OpTicketDelete,
					Payload: crdt.Payload{ObservedLeafOps: []string{"op-create-c", "op-delete-c"}},
				})
			},
			wantOpID: "op-del-c-2",
		},
		{
			name: "ticket_delete_observed_leaf_targets_other_ticket",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-delete-c")].Payload.ObservedLeafOps = []string{"op-create-a", "op-create-c"}
			},
			wantOpID: "op-delete-c",
		},
		{
			name: "ticket_delete_observed_leaf_non_incident_relationship",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-delete-c")].Payload.ObservedLeafOps = []string{"op-blocking", "op-create-c"}
			},
			wantOpID: "op-delete-c",
		},
		{
			name: "ticket_delete_observed_leaf_is_branch_dismiss",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-del-a", CausalParent: new("op-create-a"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete,
					Payload: crdt.Payload{ObservedLeafOps: []string{"op-create-a", "op-dismiss"}},
				})
			},
			wantOpID: "op-del-a",
		},
		{
			name: "ticket_delete_causal_parent_not_ancestor_of_any_observed_leaf",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-del-a-uncovered", CausalParent: new("op-state-def"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete,
					Payload: crdt.Payload{ObservedLeafOps: []string{"op-field-title"}},
				})
			},
			wantOpID: "op-del-a-uncovered",
		},
		{
			name: "comment_add_observed_slot_op_missing",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].Payload.ObservedSlotOps = []string{"op-missing"}
			},
			wantOpID: "op-comment",
		},
		{
			name: "comment_add_observed_slot_op_is_ticket_create",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].Payload.ObservedSlotOps = []string{"op-create-a"}
			},
			wantOpID: "op-comment",
		},
		{
			name: "comment_add_observed_slot_op_is_comment_add",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-comment-2", CausalParent: new("op-create-a"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpCommentAdd,
					Payload: crdt.Payload{
						CommentID:       "PRJ-000001-c000002",
						CommentBody:     "Second",
						ObservedSlotOps: []string{"op-comment"},
					},
				})
			},
			wantOpID: "op-comment-2",
		},
		{
			name: "comment_add_observed_slot_op_is_branch_dismiss",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-comment-2", CausalParent: new("op-create-a"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpCommentAdd,
					Payload: crdt.Payload{
						CommentID:       "PRJ-000001-c000002",
						CommentBody:     "Second",
						ObservedSlotOps: []string{"op-dismiss"},
					},
				})
			},
			wantOpID: "op-comment-2",
		},
		{
			name: "comment_add_observed_slot_op_targets_wrong_ticket",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations,
					crdt.Operation{
						OpID: "op-field-b", CausalParent: new("op-create-b"), ReplicaID: "rep-1",
						HLC: crdt.HLC{PhysicalMS: 220}, WallTimeMS: 220, Author: "alice",
						TicketID: "PRJ-000002", OpType: crdt.OpFieldUpdate,
						Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Beta 2")},
					},
					crdt.Operation{
						OpID: "op-comment-wrong-ticket", CausalParent: new("op-create-a"), ReplicaID: "rep-1",
						HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
						TicketID: "PRJ-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{
							CommentID:       "PRJ-000001-c000002",
							CommentBody:     "Wrong ticket ref",
							ObservedSlotOps: []string{"op-field-b"},
						},
					},
				)
			},
			wantOpID: "op-comment-wrong-ticket",
		},
		{
			name: "comment_add_observed_slot_op_non_incident_relationship",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-comment-non-inc", CausalParent: new("op-create-c"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
					TicketID: "PRJ-000003", OpType: crdt.OpCommentAdd,
					Payload: crdt.Payload{
						CommentID:       "PRJ-000003-c000001",
						CommentBody:     "Non-incident rel",
						ObservedSlotOps: []string{"op-blocking"},
					},
				})
			},
			wantOpID: "op-comment-non-inc",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			tc.mutate(t, &b)

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrStructuralViolation, tc.wantOpID)
		})
	}
}

func TestValidateBundle_NPB1_VALID_002_Rule7_StrictHLCMonotonicity(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(t *testing.T, b *crdt.Bundle)
		wantOpID string
	}{
		{
			name: "causal_parent_equal_hlc",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].HLC = crdt.HLC{PhysicalMS: 100, LogicalCounter: 0}
			},
			wantOpID: "op-field-title",
		},
		{
			name: "causal_parent_greater_hlc",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-field-title")].HLC = crdt.HLC{PhysicalMS: 99, LogicalCounter: 5}
			},
			wantOpID: "op-field-title",
		},
		{
			name: "blocking_set_hlc_equal_to_endpoint_0_create",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-blocking")].HLC = crdt.HLC{PhysicalMS: 100, LogicalCounter: 0}
			},
			wantOpID: "op-blocking",
		},
		{
			name: "blocking_set_hlc_equal_to_endpoint_1_create",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-blocking")].HLC = crdt.HLC{PhysicalMS: 101, LogicalCounter: 0}
			},
			wantOpID: "op-blocking",
		},
		{
			name: "related_set_hlc_less_than_endpoint_1_create",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-related")].HLC = crdt.HLC{PhysicalMS: 100, LogicalCounter: 9}
			},
			wantOpID: "op-related",
		},
		{
			name: "ticket_delete_hlc_equal_to_observed_leaf_op",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-del-a-eq", CausalParent: new("op-create-a"), ReplicaID: "rep-1",
					HLC: crdt.HLC{PhysicalMS: 204, LogicalCounter: 0}, WallTimeMS: 204, Author: "alice",
					TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete,
					Payload: crdt.Payload{ObservedLeafOps: []string{"op-blocking", "op-create-a"}},
				})
			},
			wantOpID: "op-del-a-eq",
		},
		{
			name: "comment_add_hlc_equal_to_observed_slot_op",
			mutate: func(t *testing.T, b *crdt.Bundle) {
				b.Operations[opIndex(t, b.Operations, "op-comment")].HLC = crdt.HLC{PhysicalMS: 205, LogicalCounter: 0}
			},
			wantOpID: "op-comment",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			tc.mutate(t, &b)

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrStructuralViolation, tc.wantOpID)
		})
	}

	t.Run("same_physical_ms_with_greater_logical_counter_accepted", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		b.Operations[opIndex(t, b.Operations, "op-field-title")].HLC = crdt.HLC{PhysicalMS: 100, LogicalCounter: 1}

		// When
		_, err := crdt.ValidateBundle(b)
		// Then
		if err != nil {
			t.Fatalf("expected HLC (100,1) > (100,0) to succeed, got %v", err)
		}
	})
}

func TestValidateBundle_NPB1_VALID_002_PermittedTransitionsAndAncestry(t *testing.T) {
	t.Parallel()

	t.Run("multi_hop_ancestor_covers_ticket_delete_causal_parent", func(t *testing.T) {
		t.Parallel()
		// Given: op-state-def -> op-state-close -> (leaf), ticket_delete parent is op-state-def
		// while observed_leaf_ops lists op-state-close (a descendant of op-state-def) and incident rels.
		b := validBaselineBundle()
		b.Operations = append(b.Operations,
			crdt.Operation{
				OpID: "op-state-close", CausalParent: new("op-state-def"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
				TicketID: "PRJ-000001", OpType: crdt.OpStateSet,
				Payload: crdt.Payload{State: crdt.StateClosed},
			},
			crdt.Operation{
				OpID: "op-del-a", CausalParent: new("op-state-def"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 260}, WallTimeMS: 260, Author: "alice",
				TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete,
				Payload: crdt.Payload{ObservedLeafOps: []string{"op-blocking", "op-related", "op-state-close"}},
			},
		)

		// When
		_, err := crdt.ValidateBundle(b)
		// Then
		if err != nil {
			t.Fatalf("expected multi-hop ancestor coverage to succeed, got %v", err)
		}
	})

	t.Run("case_insensitive_label_readd_and_relationship_transitions_accepted", func(t *testing.T) {
		t.Parallel()
		// Given: label_set("ENV") after label_remove("env"), blocking flip & clear, related toggle,
		// and branch_dismiss targeting all 7 permitted op types.
		b := validBaselineBundle()
		b.Operations = append(b.Operations,
			crdt.Operation{
				OpID: "op-label-readd", CausalParent: new("op-label-rem"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 250}, WallTimeMS: 250, Author: "alice",
				TicketID: "PRJ-000001", OpType: crdt.OpLabelSet,
				Payload: crdt.Payload{LabelKey: "ENV", LabelValue: "qa"},
			},
			crdt.Operation{
				OpID: "op-blk-flip", CausalParent: new("op-blocking"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 251}, WallTimeMS: 251, Author: "alice",
				Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpBlockingSet,
				Payload: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
			},
			crdt.Operation{
				OpID: "op-blk-clear", CausalParent: new("op-blk-flip"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 252}, WallTimeMS: 252, Author: "alice",
				Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpBlockingSet,
				Payload: crdt.Payload{BlockingDirection: crdt.BlockingNone},
			},
			crdt.Operation{
				OpID: "op-rel-abs", CausalParent: new("op-related"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 253}, WallTimeMS: 253, Author: "alice",
				Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpRelatedSet,
				Payload: crdt.Payload{RelatedState: crdt.RelatedAbsent},
			},
			crdt.Operation{
				OpID: "op-rel-pres", CausalParent: new("op-rel-abs"), ReplicaID: "rep-1",
				HLC: crdt.HLC{PhysicalMS: 254}, WallTimeMS: 254, Author: "alice",
				Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpRelatedSet,
				Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			crdt.Operation{OpID: "op-dis-state", CausalParent: new("op-state-def"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 260}, WallTimeMS: 260, Author: "alice", OpType: crdt.OpBranchDismiss},
			crdt.Operation{OpID: "op-dis-lset", CausalParent: new("op-label-set"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 261}, WallTimeMS: 261, Author: "alice", OpType: crdt.OpBranchDismiss},
			crdt.Operation{OpID: "op-dis-lrem", CausalParent: new("op-label-rem"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 262}, WallTimeMS: 262, Author: "alice", OpType: crdt.OpBranchDismiss},
			crdt.Operation{OpID: "op-dis-blk", CausalParent: new("op-blocking"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 263}, WallTimeMS: 263, Author: "alice", OpType: crdt.OpBranchDismiss},
			crdt.Operation{OpID: "op-dis-rel", CausalParent: new("op-related"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 264}, WallTimeMS: 264, Author: "alice", OpType: crdt.OpBranchDismiss},
			crdt.Operation{OpID: "op-dis-cmt", CausalParent: new("op-comment"), ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 265}, WallTimeMS: 265, Author: "alice", OpType: crdt.OpBranchDismiss},
		)

		// When
		_, err := crdt.ValidateBundle(b)
		// Then
		if err != nil {
			t.Fatalf("expected valid transitions and dismissals to succeed, got %v", err)
		}
	})
}

func TestValidateBundle_NPB1_VALID_003_DuplicateOpIDs(t *testing.T) {
	t.Parallel()

	t.Run("identical_duplicate_deduplicates_cleanly", func(t *testing.T) {
		t.Parallel()
		// Given
		b := validBaselineBundle()
		wantCount := len(b.Operations)
		b.Operations = append(b.Operations, b.Operations[0], b.Operations[3], b.Operations[opIndex(t, b.Operations, "op-dismiss")])

		// When
		ops, err := crdt.ValidateBundle(b)
		// Then
		if err != nil {
			t.Fatalf("ValidateBundle failed on identical duplicates: %v", err)
		}
		if len(ops) != wantCount {
			t.Fatalf("deduplicated count = %d, want %d", len(ops), wantCount)
		}
	})

	cases := []struct {
		name   string
		opID   string
		mutate func(dup *crdt.Operation)
	}{
		{
			name:   "differing_author",
			opID:   "op-create-a",
			mutate: func(dup *crdt.Operation) { dup.Author = "bob" },
		},
		{
			name:   "differing_hlc",
			opID:   "op-field-title",
			mutate: func(dup *crdt.Operation) { dup.HLC.LogicalCounter = 1 },
		},
		{
			name:   "differing_title_payload",
			opID:   "op-create-a",
			mutate: func(dup *crdt.Operation) { dup.Payload.Title = "Different" },
		},
		{
			name:   "differing_field_value",
			opID:   "op-field-title",
			mutate: func(dup *crdt.Operation) { dup.Payload.FieldValue = new("Other") },
		},
		{
			name:   "differing_state_payload",
			opID:   "op-state-def",
			mutate: func(dup *crdt.Operation) { dup.Payload.State = crdt.StateOpen },
		},
		{
			name:   "differing_label_value",
			opID:   "op-label-set",
			mutate: func(dup *crdt.Operation) { dup.Payload.LabelValue = "staging" },
		},
		{
			name:   "differing_blocking_direction",
			opID:   "op-blocking",
			mutate: func(dup *crdt.Operation) { dup.Payload.BlockingDirection = crdt.BlockingBBlockedByA },
		},
		{
			name:   "differing_observed_slot_ops",
			opID:   "op-comment",
			mutate: func(dup *crdt.Operation) { dup.Payload.ObservedSlotOps = []string{"op-field-title"} },
		},
		{
			name:   "differing_observed_leaf_ops",
			opID:   "op-delete-c",
			mutate: func(dup *crdt.Operation) { dup.Payload.ObservedLeafOps = []string{"op-create-a"} },
		},
		{
			name:   "differing_label_remove_key",
			opID:   "op-label-rem",
			mutate: func(dup *crdt.Operation) { dup.Payload.LabelKey = "ENV" },
		},
		{
			name:   "differing_related_state",
			opID:   "op-related",
			mutate: func(dup *crdt.Operation) { dup.Payload.RelatedState = crdt.RelatedAbsent },
		},
		{
			name:   "differing_parent_nil_vs_non_nil",
			opID:   "op-create-b",
			mutate: func(dup *crdt.Operation) { dup.Payload.Parent = nil },
		},
		{
			name:   "differing_branch_dismiss_causal_parent",
			opID:   "op-dismiss",
			mutate: func(dup *crdt.Operation) { dup.CausalParent = new("op-state-def") },
		},
	}

	for _, tc := range cases {
		t.Run("conflicting_"+tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			b := validBaselineBundle()
			dup := b.Operations[opIndex(t, b.Operations, tc.opID)]
			tc.mutate(&dup)
			b.Operations = append(b.Operations, dup)

			// When
			_, err := crdt.ValidateBundle(b)

			// Then
			assertValidationError(t, err, crdt.ErrConflictingDuplicateOpID, tc.opID)
		})
	}
}

func TestValidateMergeUnion_NPB1_VALID_004(t *testing.T) {
	t.Parallel()

	t.Run("zero_bundles_rejected", func(t *testing.T) {
		t.Parallel()
		// When
		_, _, err := crdt.ValidateMergeUnion()

		// Then
		assertValidationError(t, err, crdt.ErrStructuralViolation, "")
	})

	t.Run("invalid_first_prefix_rejected", func(t *testing.T) {
		t.Parallel()
		// When
		_, _, err := crdt.ValidateMergeUnion(crdt.Bundle{Version: 1, Prefix: "bad"})

		// Then
		assertValidationError(t, err, crdt.ErrStructuralViolation, "")
	})

	t.Run("prefix_mismatch_rejected_with_expected_and_actual", func(t *testing.T) {
		t.Parallel()
		// Given
		b1 := crdt.Bundle{Version: 1, Prefix: "PRJ"}
		b2 := crdt.Bundle{Version: 1, Prefix: "OTH"}

		// When
		_, _, err := crdt.ValidateMergeUnion(b1, b2)

		// Then
		ve := requireValidationError(t, err, crdt.ErrPrefixMismatch, "")
		if ve.ExpectedPrefix != "PRJ" || ve.ActualPrefix != "OTH" {
			t.Fatalf("prefixes = (%q, %q), want (%q, %q)", ve.ExpectedPrefix, ve.ActualPrefix, "PRJ", "OTH")
		}
	})

	t.Run("non_self_contained_second_bundle_rejected_even_when_union_has_parent", func(t *testing.T) {
		t.Parallel()
		// Given: b1 has ticket_create, b2 has only field_update (missing its parent locally).
		base := validBaselineBundle()
		b1 := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{base.Operations[opIndex(t, base.Operations, "op-create-a")]}}
		b2 := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{base.Operations[opIndex(t, base.Operations, "op-field-title")]}}

		// When
		_, _, err := crdt.ValidateMergeUnion(b1, b2)

		// Then
		assertValidationError(t, err, crdt.ErrStructuralViolation, "op-field-title")
	})

	t.Run("cross_bundle_conflicting_duplicate_op_id_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		op1 := crdt.Operation{
			OpID: "op-shared", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 100}, WallTimeMS: 100,
			Author: "alice", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "From A", Priority: crdt.PriorityP1, State: crdt.StateOpen},
		}
		op2 := op1
		op2.Payload.Title = "From B"
		b1 := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{op1}}
		b2 := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{op2}}

		// When
		_, _, err := crdt.ValidateMergeUnion(b1, b2)

		// Then
		assertValidationError(t, err, crdt.ErrConflictingDuplicateOpID, "op-shared")
	})

	t.Run("cross_bundle_ticket_id_collision_rejected", func(t *testing.T) {
		t.Parallel()
		// Given: two independently created tickets with distinct op_ids but identical TicketID.
		b1 := crdt.Bundle{
			Version: 1, Prefix: "PRJ",
			Operations: []crdt.Operation{{
				OpID: "op-create-rep1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 100}, WallTimeMS: 100,
				Author: "alice", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Ticket 1", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			}},
		}
		b2 := crdt.Bundle{
			Version: 1, Prefix: "PRJ",
			Operations: []crdt.Operation{{
				OpID: "op-create-rep2", ReplicaID: "rep-2", HLC: crdt.HLC{PhysicalMS: 101}, WallTimeMS: 101,
				Author: "bob", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Colliding Ticket", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			}},
		}

		// When
		_, _, err := crdt.ValidateMergeUnion(b1, b2)

		// Then
		ve := requireValidationError(t, err, crdt.ErrTicketIDCollision, "")
		if diff := cmp.Diff([]string{"PRJ-000001"}, ve.TicketIDs); diff != "" {
			t.Fatalf("TicketIDs mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("three_bundle_valid_union_deduplicates_and_sorts", func(t *testing.T) {
		t.Parallel()
		// Given
		createA := crdt.Operation{
			OpID: "op-a", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 100}, WallTimeMS: 100,
			Author: "alice", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "A", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		createB := crdt.Operation{
			OpID: "op-b", ReplicaID: "rep-2", HLC: crdt.HLC{PhysicalMS: 101}, WallTimeMS: 101,
			Author: "bob", TicketID: "PRJ-000002", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "B", Priority: crdt.PriorityP1, State: crdt.StateOpen},
		}
		updA := crdt.Operation{
			OpID: "op-a-upd", CausalParent: new("op-a"), ReplicaID: "rep-3", HLC: crdt.HLC{PhysicalMS: 200}, WallTimeMS: 200,
			Author: "carol", TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate,
			Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("A2")},
		}
		b1 := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{createA}}
		b2 := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{createA, createB}}
		b3 := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{createA, updA}}

		// When
		prefix, ops, err := crdt.ValidateMergeUnion(b1, b2, b3)
		// Then
		if err != nil {
			t.Fatalf("ValidateMergeUnion failed: %v", err)
		}
		if prefix != "PRJ" {
			t.Fatalf("prefix = %q, want PRJ", prefix)
		}
		want := []crdt.Operation{createA, createB, updA}
		if diff := cmp.Diff(want, ops); diff != "" {
			t.Fatalf("union ops mismatch (-want +got):\n%s", diff)
		}
	})
}
