package core_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestService_LabelSet_AddsNewLabel(t *testing.T) {
	t.Parallel()

	// Given
	const target = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: target})
	before := takeSnapshot(t, store)

	// When
	tid, key, val, err := svc.LabelSet(t.Context(), human(), "env:prod", target)
	// Then
	if err != nil {
		t.Fatalf("LabelSet: %v", err)
	}
	requireSame(t, "returned tuple", [3]string{target, "env", "prod"}, [3]string{tid, key, val})
	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(target, opID("create", target), crdt.OpLabelSet, crdt.Payload{
			LabelKey:   "env",
			LabelValue: "prod",
		}),
	}, before, after)
	requireSame(t, "reduced labels", map[string]string{"env": "prod"}, crdt.Reduce(after.Operations).Tickets[target].Labels)
}

func TestService_LabelSet_ReplacesExistingCaseInsensitively_AndUpdatesKeyCasing(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		seedKey   string
		seedVal   string
		newAssign string
		wantKey   string
		wantVal   string
	}{
		{
			name:      "different_value_and_casing",
			seedKey:   "Env",
			seedVal:   "dev",
			newAssign: "env:prod",
			wantKey:   "env",
			wantVal:   "prod",
		},
		{
			name:      "same_value_different_key_casing",
			seedKey:   "Env",
			seedVal:   "prod",
			newAssign: "ENV:prod",
			wantKey:   "ENV",
			wantVal:   "prod",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			const target = "APP-aaaaaa"
			svc, store := newSeededWorkspace(t, seedTicket{
				ID:     target,
				Labels: map[string]string{tc.seedKey: tc.seedVal},
			})
			before := takeSnapshot(t, store)

			// When
			tid, key, val, err := svc.LabelSet(t.Context(), human(), tc.newAssign, target)
			// Then
			if err != nil {
				t.Fatalf("LabelSet: %v", err)
			}
			requireSame(t, "returned tuple", [3]string{target, tc.wantKey, tc.wantVal}, [3]string{tid, key, val})
			after := takeSnapshot(t, store)
			requireEmitted(t, []crdt.Operation{
				byAlice(target, opID("label-"+tc.seedKey, target), crdt.OpLabelSet, crdt.Payload{
					LabelKey:   tc.wantKey,
					LabelValue: tc.wantVal,
				}),
			}, before, after)
			requireSame(t, "reduced labels", map[string]string{tc.wantKey: tc.wantVal}, crdt.Reduce(after.Operations).Tickets[target].Labels)
		})
	}
}

func TestService_LabelSet_ExactKeyAndValue_IsIdempotentNoOp(t *testing.T) {
	t.Parallel()

	// Given
	const target = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{
		ID:     target,
		Labels: map[string]string{"Env": "prod"},
	})
	before := takeSnapshot(t, store)

	// When
	tid, key, val, err := svc.LabelSet(t.Context(), human(), "Env:prod", target)
	// Then
	if err != nil {
		t.Fatalf("LabelSet: %v", err)
	}
	requireSame(t, "returned tuple", [3]string{target, "Env", "prod"}, [3]string{tid, key, val})
	requireSame(t, "workspace after no-op", before, takeSnapshot(t, store))
}

func TestService_LabelSet_ClaimedTicketWithoutToken_Succeeds(t *testing.T) {
	t.Parallel()

	// Given
	const target = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{ID: target, ClaimToken: "secret-token"})
	before := takeSnapshot(t, store)

	// When
	_, _, _, err := svc.LabelSet(t.Context(), human(), "env:prod", target)
	// Then
	if err != nil {
		t.Fatalf("LabelSet on claimed ticket: %v", err)
	}
	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(target, opID("create", target), crdt.OpLabelSet, crdt.Payload{
			LabelKey:   "env",
			LabelValue: "prod",
		}),
	}, before, after)
	requireSame(t, "claims preserved", []string{target}, after.claimedIDs())
}

func TestService_LabelSet_RejectsReservedAndInvalidInputsWithoutMutation(t *testing.T) {
	t.Parallel()

	const existing, deleted = "APP-aaaaaa", "APP-bbbbbb"
	cases := []struct {
		name     string
		shared   core.SharedOptions
		rawLabel string
		ticketID string
		wantCat  core.Category
	}{
		{name: "reserved_np_lower", shared: human(), rawLabel: "np-ready:true", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "reserved_np_upper", shared: human(), rawLabel: "NP-Admin:1", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "missing_colon", shared: human(), rawLabel: "env", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "empty_key", shared: human(), rawLabel: ":prod", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "empty_value", shared: human(), rawLabel: "env:", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "missing_author", shared: core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir}, rawLabel: "env:prod", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "malformed_ticket_id", shared: human(), rawLabel: "env:prod", ticketID: "bad-id", wantCat: core.CategoryValidationError},
		{name: "missing_ticket", shared: human(), rawLabel: "env:prod", ticketID: "APP-zzzzzz", wantCat: core.CategoryNotFound},
		{name: "deleted_ticket", shared: human(), rawLabel: "env:prod", ticketID: deleted, wantCat: core.CategoryNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t,
				seedTicket{ID: existing},
				seedTicket{ID: deleted, Deleted: true},
			)
			before := takeSnapshot(t, store)

			// When
			_, _, _, err := svc.LabelSet(t.Context(), tc.shared, tc.rawLabel, tc.ticketID)

			// Then
			requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
		})
	}
}

func TestService_LabelRemove_RemovesCaseInsensitively(t *testing.T) {
	t.Parallel()

	// Given
	const target = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{
		ID:     target,
		Labels: map[string]string{"Env": "prod", "team": "core"},
	})
	before := takeSnapshot(t, store)

	// When
	tid, key, err := svc.LabelRemove(t.Context(), human(), "env", target)
	// Then
	if err != nil {
		t.Fatalf("LabelRemove: %v", err)
	}
	requireSame(t, "returned tuple", [2]string{target, "env"}, [2]string{tid, key})
	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(target, opID("label-Env", target), crdt.OpLabelRemove, crdt.Payload{
			LabelKey: "Env",
		}),
	}, before, after)
	requireSame(t, "reduced labels", map[string]string{"team": "core"}, crdt.Reduce(after.Operations).Tickets[target].Labels)
}

func TestService_LabelRemove_AbsentLabel_IsIdempotentNoOp(t *testing.T) {
	t.Parallel()

	// Given
	const target = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{
		ID:     target,
		Labels: map[string]string{"team": "core"},
	})
	before := takeSnapshot(t, store)

	// When
	tid, key, err := svc.LabelRemove(t.Context(), human(), "env", target)
	// Then
	if err != nil {
		t.Fatalf("LabelRemove: %v", err)
	}
	requireSame(t, "returned tuple", [2]string{target, "env"}, [2]string{tid, key})
	requireSame(t, "workspace after no-op", before, takeSnapshot(t, store))
}

func TestService_LabelRemove_ClaimedTicketWithoutToken_Succeeds(t *testing.T) {
	t.Parallel()

	// Given
	const target = "APP-aaaaaa"
	svc, store := newSeededWorkspace(t, seedTicket{
		ID:         target,
		Labels:     map[string]string{"env": "prod"},
		ClaimToken: "secret-token",
	})
	before := takeSnapshot(t, store)

	// When
	_, _, err := svc.LabelRemove(t.Context(), human(), "env", target)
	// Then
	if err != nil {
		t.Fatalf("LabelRemove on claimed ticket: %v", err)
	}
	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(target, opID("label-env", target), crdt.OpLabelRemove, crdt.Payload{
			LabelKey: "env",
		}),
	}, before, after)
	requireSame(t, "claims preserved", []string{target}, after.claimedIDs())
}

func TestService_LabelRemove_RejectsReservedAndInvalidInputsWithoutMutation(t *testing.T) {
	t.Parallel()

	const existing, deleted = "APP-aaaaaa", "APP-bbbbbb"
	cases := []struct {
		name     string
		shared   core.SharedOptions
		rawKey   string
		ticketID string
		wantCat  core.Category
	}{
		{name: "reserved_np_lower", shared: human(), rawKey: "np-ready", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "reserved_np_upper", shared: human(), rawKey: "NP-Admin", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "invalid_key", shared: human(), rawKey: "bad key", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "missing_author", shared: core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir}, rawKey: "env", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "malformed_ticket_id", shared: human(), rawKey: "env", ticketID: "bad-id", wantCat: core.CategoryValidationError},
		{name: "missing_ticket", shared: human(), rawKey: "env", ticketID: "APP-zzzzzz", wantCat: core.CategoryNotFound},
		{name: "deleted_ticket", shared: human(), rawKey: "env", ticketID: deleted, wantCat: core.CategoryNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t,
				seedTicket{ID: existing, Labels: map[string]string{"env": "prod"}},
				seedTicket{ID: deleted, Deleted: true},
			)
			before := takeSnapshot(t, store)

			// When
			_, _, err := svc.LabelRemove(t.Context(), tc.shared, tc.rawKey, tc.ticketID)

			// Then
			requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
		})
	}
}

func TestService_LabelPropagate_CopiesToMultiLevelNonDeletedDescendantsAndSkipsMatching(t *testing.T) {
	t.Parallel()

	// Given
	const (
		root         = "APP-aaaaaa"
		childA       = "APP-bbbbbb"
		childB       = "APP-cccccc"
		childC       = "APP-dddddd"
		childDeleted = "APP-eeeeee"
		grand1       = "APP-ffffff"
		grand2       = "APP-gggggg"
	)
	svc, store := newSeededWorkspace(t,
		seedTicket{ID: root, Labels: map[string]string{"Env": "prod"}, ClaimToken: "root-tok"},
		seedTicket{ID: childA, Parent: root, ClaimToken: "child-tok"},
		seedTicket{ID: childB, Parent: root, Labels: map[string]string{"env": "staging"}},
		seedTicket{ID: childC, Parent: root, Labels: map[string]string{"ENV": "prod"}},
		seedTicket{ID: childDeleted, Parent: root, Deleted: true},
		seedTicket{ID: grand1, Parent: childA},
		seedTicket{ID: grand2, Parent: childA, Labels: map[string]string{"env": "prod"}},
	)
	before := takeSnapshot(t, store)

	// When
	res, err := svc.LabelPropagate(t.Context(), human(), "env", root)
	// Then
	if err != nil {
		t.Fatalf("LabelPropagate: %v", err)
	}
	requireSame(t, "propagate result", core.LabelPropagateResult{
		Key:        "Env",
		Value:      "prod",
		UpdatedIDs: []string{childA, childB, grand1},
		SkippedIDs: []string{childC, grand2},
	}, res)
	after := takeSnapshot(t, store)
	requireEmitted(t, []crdt.Operation{
		byAlice(childA, opID("create", childA), crdt.OpLabelSet, crdt.Payload{LabelKey: "Env", LabelValue: "prod"}),
		byAlice(childB, opID("label-env", childB), crdt.OpLabelSet, crdt.Payload{LabelKey: "Env", LabelValue: "prod"}),
		byAlice(grand1, opID("create", grand1), crdt.OpLabelSet, crdt.Payload{LabelKey: "Env", LabelValue: "prod"}),
	}, before, after)
	reduced := crdt.Reduce(after.Operations)
	requireSame(t, "childA labels", map[string]string{"Env": "prod"}, reduced.Tickets[childA].Labels)
	requireSame(t, "childB labels", map[string]string{"Env": "prod"}, reduced.Tickets[childB].Labels)
	requireSame(t, "grand1 labels", map[string]string{"Env": "prod"}, reduced.Tickets[grand1].Labels)
}

func TestService_LabelPropagate_NoDescendantsToUpdate_EmitsZeroOperations(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		tickets     []seedTicket
		wantSkipped []string
	}{
		{
			name:        "leaf_without_children",
			tickets:     []seedTicket{{ID: "APP-aaaaaa", Labels: map[string]string{"env": "prod"}}},
			wantSkipped: []string{},
		},
		{
			name: "all_descendants_already_match",
			tickets: []seedTicket{
				{ID: "APP-aaaaaa", Labels: map[string]string{"env": "prod"}},
				{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", Labels: map[string]string{"ENV": "prod"}},
			},
			wantSkipped: []string{"APP-bbbbbb"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, tc.tickets...)
			before := takeSnapshot(t, store)

			// When
			res, err := svc.LabelPropagate(t.Context(), human(), "env", "APP-aaaaaa")
			// Then
			if err != nil {
				t.Fatalf("LabelPropagate: %v", err)
			}
			requireSame(t, "propagate result", core.LabelPropagateResult{
				Key:        "env",
				Value:      "prod",
				UpdatedIDs: []string{},
				SkippedIDs: tc.wantSkipped,
			}, res)
			requireSame(t, "workspace unchanged", before, takeSnapshot(t, store))
		})
	}
}

func TestService_LabelPropagate_RejectsInvalidInputsAndMissingLabelWithoutMutation(t *testing.T) {
	t.Parallel()

	const existing, deleted = "APP-aaaaaa", "APP-bbbbbb"
	cases := []struct {
		name     string
		shared   core.SharedOptions
		rawKey   string
		ticketID string
		wantCat  core.Category
	}{
		{name: "reserved_np_key", shared: human(), rawKey: "np-ready", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "missing_source_label", shared: human(), rawKey: "missing", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "missing_author", shared: core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir}, rawKey: "env", ticketID: existing, wantCat: core.CategoryValidationError},
		{name: "malformed_ticket_id", shared: human(), rawKey: "env", ticketID: "bad-id", wantCat: core.CategoryValidationError},
		{name: "missing_ticket", shared: human(), rawKey: "env", ticketID: "APP-zzzzzz", wantCat: core.CategoryNotFound},
		{name: "deleted_ticket", shared: human(), rawKey: "env", ticketID: deleted, wantCat: core.CategoryNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t,
				seedTicket{ID: existing, Labels: map[string]string{"env": "prod"}},
				seedTicket{ID: deleted, Deleted: true},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.LabelPropagate(t.Context(), tc.shared, tc.rawKey, tc.ticketID)

			// Then
			requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
		})
	}
}

func TestService_LabelList_AggregatesLowercaseKeysOrdersCountsAndExcludesDeleted(t *testing.T) {
	t.Parallel()

	// Given
	svc, _ := newSeededWorkspace(t,
		seedTicket{ID: "APP-aaaaaa", State: crdt.StateOpen, Labels: map[string]string{"Env": "prod", "Team": "core", "np-system": "yes"}},
		seedTicket{ID: "APP-bbbbbb", State: crdt.StateDeferred, Labels: map[string]string{"env": "prod", "team": "api"}},
		seedTicket{ID: "APP-cccccc", State: crdt.StateClosed, Labels: map[string]string{"ENV": "staging", "team": "core"}},
		seedTicket{ID: "APP-dddddd", State: crdt.StateOpen, Labels: map[string]string{"team": "zeta"}},
		seedTicket{ID: "APP-eeeeee", State: crdt.StateOpen, Labels: map[string]string{"team": "alpha"}},
		seedTicket{ID: "APP-ffffff", State: crdt.StateOpen, Labels: map[string]string{"env": "deleted", "ghost": "true"}, Deleted: true},
	)

	// When
	groups, err := svc.LabelList(t.Context(), core.LabelListRequest{Shared: human()})
	// Then
	if err != nil {
		t.Fatalf("LabelList: %v", err)
	}
	want := []core.LabelListGroup{
		{
			Key: "env",
			Values: []core.LabelValueStat{
				{Value: "prod", Total: 2, Open: 1, Deferred: 1, Closed: 0},
				{Value: "staging", Total: 1, Open: 0, Deferred: 0, Closed: 1},
			},
		},
		{
			Key: "np-system",
			Values: []core.LabelValueStat{
				{Value: "yes", Total: 1, Open: 1, Deferred: 0, Closed: 0},
			},
		},
		{
			Key: "team",
			Values: []core.LabelValueStat{
				{Value: "core", Total: 2, Open: 1, Deferred: 0, Closed: 1},
				{Value: "alpha", Total: 1, Open: 1, Deferred: 0, Closed: 0},
				{Value: "api", Total: 1, Open: 0, Deferred: 1, Closed: 0},
				{Value: "zeta", Total: 1, Open: 1, Deferred: 0, Closed: 0},
			},
		},
	}
	requireSame(t, "label list groups", want, groups)
}

func TestService_LabelList_EmptyWorkspace_ReturnsEmptySlice(t *testing.T) {
	t.Parallel()

	// Given
	svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

	// When
	groups, err := svc.LabelList(t.Context(), core.LabelListRequest{Shared: human()})
	// Then
	if err != nil {
		t.Fatalf("LabelList: %v", err)
	}
	if len(groups) != 0 {
		t.Fatalf("expected empty label groups, got %+v", groups)
	}
}

func TestService_LabelList_HierarchyPresenceFilters(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		ancestors   []string
		descendants []string
		want        []core.LabelListGroup
	}{
		{
			name:        "standalone (ancestors none and descendants none)",
			ancestors:   []string{"none"},
			descendants: []string{"none"},
			want: []core.LabelListGroup{
				{Key: "role", Values: []core.LabelValueStat{{Value: "standalone", Total: 1, Open: 1}}},
			},
		},
		{
			name:        "top-level container (ancestors none and descendants some)",
			ancestors:   []string{"none"},
			descendants: []string{"some"},
			want: []core.LabelListGroup{
				{Key: "role", Values: []core.LabelValueStat{{Value: "top", Total: 1, Open: 1}}},
			},
		},
		{
			name:        "nested childless (ancestors some and descendants none)",
			ancestors:   []string{"some"},
			descendants: []string{"none"},
			want: []core.LabelListGroup{
				{Key: "role", Values: []core.LabelValueStat{{Value: "leaf", Total: 1, Closed: 1}}},
			},
		},
		{
			name:        "interior container and cycle (ancestors some and descendants some)",
			ancestors:   []string{"some"},
			descendants: []string{"some"},
			want: []core.LabelListGroup{
				{Key: "role", Values: []core.LabelValueStat{
					{Value: "cycle", Total: 2, Open: 2},
					{Value: "interior", Total: 1, Deferred: 1},
				}},
			},
		},
		{
			name:      "ancestors none excludes dangling parent",
			ancestors: []string{"none"},
			want: []core.LabelListGroup{
				{Key: "role", Values: []core.LabelValueStat{
					{Value: "standalone", Total: 1, Open: 1},
					{Value: "top", Total: 1, Open: 1},
				}},
			},
		},
		{
			name:        "descendants none includes dangling childless ticket",
			descendants: []string{"none"},
			want: []core.LabelListGroup{
				{Key: "role", Values: []core.LabelValueStat{
					{Value: "dangling", Total: 1, Open: 1},
					{Value: "leaf", Total: 1, Closed: 1},
					{Value: "standalone", Total: 1, Open: 1},
				}},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newSeededWorkspace(t,
				seedTicket{ID: "APP-aaaaaa", State: crdt.StateOpen, Labels: map[string]string{"role": "standalone"}},
				seedTicket{ID: "APP-bbbbbb", State: crdt.StateOpen, Labels: map[string]string{"role": "top"}},
				seedTicket{ID: "APP-cccccc", Parent: "APP-bbbbbb", State: crdt.StateDeferred, Labels: map[string]string{"role": "interior"}},
				seedTicket{ID: "APP-dddddd", Parent: "APP-cccccc", State: crdt.StateClosed, Labels: map[string]string{"role": "leaf"}},
				seedTicket{ID: "APP-eeeeee", Parent: "APP-zzzzzz", State: crdt.StateOpen, Labels: map[string]string{"role": "dangling"}},
				seedTicket{ID: "APP-ffffff", Parent: "APP-gggggg", State: crdt.StateOpen, Labels: map[string]string{"role": "cycle"}},
				seedTicket{ID: "APP-gggggg", Parent: "APP-ffffff", State: crdt.StateOpen, Labels: map[string]string{"role": "cycle"}},
			)

			// When
			groups, err := svc.LabelList(t.Context(), core.LabelListRequest{
				Shared:      human(),
				Ancestors:   tc.ancestors,
				Descendants: tc.descendants,
			})
			// Then
			if err != nil {
				t.Fatalf("LabelList: %v", err)
			}
			requireSame(t, "label list groups", tc.want, groups)
		})
	}
}

func TestService_LabelList_ValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		req  core.LabelListRequest
	}{
		{"invalid ancestors", core.LabelListRequest{Ancestors: []string{"any"}}},
		{"uppercase ancestors", core.LabelListRequest{Ancestors: []string{"NONE"}}},
		{"duplicate ancestors", core.LabelListRequest{Ancestors: []string{"none", "some"}}},
		{"invalid descendants", core.LabelListRequest{Descendants: []string{"true"}}},
		{"uppercase descendants", core.LabelListRequest{Descendants: []string{"SOME"}}},
		{"duplicate descendants", core.LabelListRequest{Descendants: []string{"none", "none"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", Labels: map[string]string{"k": "v"}})
			before := takeSnapshot(t, store)
			req := tc.req
			req.Shared = human()

			// When
			_, err := svc.LabelList(t.Context(), req)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	}
}

func TestService_CommentAdd_SucceedsInAnyStateAndOnClaimedTicketWithoutToken(t *testing.T) {
	t.Parallel()

	commentIDPattern := regexp.MustCompile(`^APP-[0-9a-hjkmnp-tv-z]{6}-c[0-9a-hjkmnp-tv-z]{6}$`)

	for _, state := range []crdt.State{crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed} {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()

			// Given
			const target = "APP-aaaaaa"
			svc, store := newSeededWorkspace(t, seedTicket{
				ID:         target,
				State:      state,
				Labels:     map[string]string{"env": "prod"},
				ClaimToken: "secret-token",
			})
			before := takeSnapshot(t, store)

			// When
			res, err := svc.CommentAdd(t.Context(), human(), target, "Investigated root cause.")
			// Then
			if err != nil {
				t.Fatalf("CommentAdd: %v", err)
			}
			if !commentIDPattern.MatchString(res.CommentID) {
				t.Fatalf("expected canonical CommentID, got %q", res.CommentID)
			}
			requireSame(t, "created_at", int64(nowMS), res.CreatedAtMS)

			observed := []string{opID("label-env", target)}
			if state != crdt.StateOpen {
				observed = append(observed, opID("state", target))
			}
			slices.Sort(observed)

			after := takeSnapshot(t, store)
			requireEmitted(t, []crdt.Operation{
				byAlice(target, opID("create", target), crdt.OpCommentAdd, crdt.Payload{
					CommentID:       "new-comment",
					CommentBody:     "Investigated root cause.",
					ObservedSlotOps: observed,
				}),
			}, before, after)
			requireSame(t, "claims preserved", []string{target}, after.claimedIDs())
		})
	}
}

func TestService_CommentAdd_RejectsInvalidInputsWithoutMutation(t *testing.T) {
	t.Parallel()

	const existing, deleted = "APP-aaaaaa", "APP-bbbbbb"
	cases := []struct {
		name     string
		shared   core.SharedOptions
		ticketID string
		body     string
		wantCat  core.Category
	}{
		{name: "empty_body", shared: human(), ticketID: existing, body: "", wantCat: core.CategoryValidationError},
		{name: "whitespace_body", shared: human(), ticketID: existing, body: "   \n\t ", wantCat: core.CategoryValidationError},
		{name: "control_char_body", shared: human(), ticketID: existing, body: "bad\x00body", wantCat: core.CategoryValidationError},
		{name: "missing_author", shared: core.SharedOptions{Mode: core.ModeNitpicking, CWD: projectDir}, ticketID: existing, body: "Valid body", wantCat: core.CategoryValidationError},
		{name: "malformed_ticket_id", shared: human(), ticketID: "bad-id", body: "Valid body", wantCat: core.CategoryValidationError},
		{name: "missing_ticket", shared: human(), ticketID: "APP-zzzzzz", body: "Valid body", wantCat: core.CategoryNotFound},
		{name: "deleted_ticket", shared: human(), ticketID: deleted, body: "Valid body", wantCat: core.CategoryNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t,
				seedTicket{ID: existing},
				seedTicket{ID: deleted, Deleted: true},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.CommentAdd(t.Context(), tc.shared, tc.ticketID, tc.body)

			// Then
			requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
		})
	}
}

func TestService_CommentShow_NormalizesCommentIDAndOmitsClaimToken(t *testing.T) {
	t.Parallel()

	// Given
	const target = "APP-aaaaaa"
	const cid = "APP-aaaaaa-c010100"
	svc, store := newSeededWorkspace(t, seedTicket{ID: target, ClaimToken: "secret-claim-token"})
	appendToWorkspace(t, store, crdt.Operation{
		OpID:         "comment-1",
		CausalParent: new(opID("create", target)),
		ReplicaID:    "replica-before",
		HLC:          crdt.HLC{PhysicalMS: seedStartMS + 100},
		WallTimeMS:   seedStartMS + 100,
		Author:       "bob",
		TicketID:     target,
		OpType:       crdt.OpCommentAdd,
		Payload: crdt.Payload{
			CommentID:   cid,
			CommentBody: "Exact comment body",
		},
	})

	// When: query using non-canonical Crockford Base32 characters (uppercase, i/l->1, o->0)
	match, err := svc.CommentShow(t.Context(), human(), "APP-AAAAAA-C0i0l0o")
	// Then
	if err != nil {
		t.Fatalf("CommentShow: %v", err)
	}
	requireSame(t, "comment match", core.CommentMatch{
		TicketID: target,
		Comment: core.CommentView{
			CommentID:             cid,
			Author:                "bob",
			Body:                  "Exact comment body",
			CreatedAtMS:           int64(seedStartMS + 100),
			PossiblyDivergedSlots: []string{},
		},
	}, match)
	rawJSON, err := json.Marshal(match)
	if err != nil {
		t.Fatalf("marshal match: %v", err)
	}
	if strings.Contains(string(rawJSON), "claim_token") || strings.Contains(string(rawJSON), "secret-claim-token") {
		t.Fatalf("comment show output leaked claim token: %s", rawJSON)
	}
}

func TestService_CommentShow_InvalidMissingOrDeleted_ReturnsError(t *testing.T) {
	t.Parallel()

	const existing, deleted = "APP-aaaaaa", "APP-bbbbbb"
	const deletedCID = "APP-bbbbbb-c111111"

	cases := []struct {
		name      string
		commentID string
		wantCat   core.Category
	}{
		{name: "malformed_comment_id", commentID: "APP-aaaaaa-bad", wantCat: core.CategoryValidationError},
		{name: "missing_ticket", commentID: "APP-zzzzzz-c111111", wantCat: core.CategoryNotFound},
		{name: "missing_comment_on_existing_ticket", commentID: "APP-aaaaaa-c999999", wantCat: core.CategoryNotFound},
		{name: "comment_on_deleted_ticket", commentID: deletedCID, wantCat: core.CategoryNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: existing}, seedTicket{ID: deleted})
			appendToWorkspace(t, store,
				crdt.Operation{
					OpID:         "comment-del",
					CausalParent: new(opID("create", deleted)),
					ReplicaID:    "replica-before",
					HLC:          crdt.HLC{PhysicalMS: seedStartMS + 100},
					WallTimeMS:   seedStartMS + 100,
					Author:       "bob",
					TicketID:     deleted,
					OpType:       crdt.OpCommentAdd,
					Payload:      crdt.Payload{CommentID: deletedCID, CommentBody: "Before delete"},
				},
				crdt.Operation{
					OpID:         "delete-b",
					CausalParent: new(opID("create", deleted)),
					ReplicaID:    "replica-before",
					HLC:          crdt.HLC{PhysicalMS: seedStartMS + 200},
					WallTimeMS:   seedStartMS + 200,
					Author:       "bob",
					TicketID:     deleted,
					OpType:       crdt.OpTicketDelete,
					Payload:      crdt.Payload{ObservedLeafOps: []string{opID("create", deleted)}},
				},
			)

			// When
			_, err := svc.CommentShow(t.Context(), human(), tc.commentID)

			// Then
			if refusal := asRefusal(t, err); refusal.Category != tc.wantCat {
				t.Fatalf("expected %s, got %v", tc.wantCat, refusal)
			}
		})
	}
}

func TestService_CommentSearch_ScopesFiltersSubstringAndOrdersDeterministically(t *testing.T) {
	t.Parallel()

	const (
		root    = "APP-aaaaaa"
		childA  = "APP-bbbbbb"
		childB  = "APP-cccccc"
		grandA1 = "APP-dddddd"
		peer    = "APP-eeeeee"
		deleted = "APP-ffffff"
	)

	seedCommentsWorkspace := func(t *testing.T) *core.Service {
		t.Helper()
		svc, store := newSeededWorkspace(t,
			seedTicket{ID: root, Labels: map[string]string{"area": "core"}},
			seedTicket{ID: childA, Parent: root, Labels: map[string]string{"area": "core"}, ClaimToken: "tok-a"},
			seedTicket{ID: childB, Parent: root, Labels: map[string]string{"area": "ui"}},
			seedTicket{ID: grandA1, Parent: childA, Labels: map[string]string{"area": "core"}},
			seedTicket{ID: peer, Labels: map[string]string{"area": "core"}},
			seedTicket{ID: deleted, Parent: root, Labels: map[string]string{"area": "core"}},
		)
		appendToWorkspace(t, store,
			crdt.Operation{
				OpID:       "rel-root-peer",
				ReplicaID:  "replica-before",
				HLC:        crdt.HLC{PhysicalMS: seedStartMS + 50},
				WallTimeMS: seedStartMS + 50,
				Author:     "seeder",
				Endpoints:  [2]string{root, peer},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			crdt.Operation{
				OpID:         "c-root",
				CausalParent: new(opID("create", root)),
				ReplicaID:    "replica-before",
				HLC:          crdt.HLC{PhysicalMS: seedStartMS + 100},
				WallTimeMS:   seedStartMS + 100,
				Author:       "Alice",
				TicketID:     root,
				OpType:       crdt.OpCommentAdd,
				Payload:      crdt.Payload{CommentID: "APP-aaaaaa-c111111", CommentBody: "Timeout in cache"},
			},
			crdt.Operation{
				OpID:         "c-childA-2",
				CausalParent: new(opID("create", childA)),
				ReplicaID:    "replica-before",
				HLC:          crdt.HLC{PhysicalMS: seedStartMS + 200},
				WallTimeMS:   seedStartMS + 200,
				Author:       "Alice",
				TicketID:     childA,
				OpType:       crdt.OpCommentAdd,
				Payload:      crdt.Payload{CommentID: "APP-bbbbbb-c222222", CommentBody: "Second at 200"},
			},
			crdt.Operation{
				OpID:         "c-childA-1",
				CausalParent: new(opID("create", childA)),
				ReplicaID:    "replica-before",
				HLC:          crdt.HLC{PhysicalMS: seedStartMS + 200, LogicalCounter: 1},
				WallTimeMS:   seedStartMS + 200,
				Author:       "Alice",
				TicketID:     childA,
				OpType:       crdt.OpCommentAdd,
				Payload:      crdt.Payload{CommentID: "APP-bbbbbb-c111111", CommentBody: "Timeout retry"},
			},
			crdt.Operation{
				OpID:         "c-childB",
				CausalParent: new(opID("create", childB)),
				ReplicaID:    "replica-before",
				HLC:          crdt.HLC{PhysicalMS: seedStartMS + 150},
				WallTimeMS:   seedStartMS + 150,
				Author:       "Timeout-Bot",
				TicketID:     childB,
				OpType:       crdt.OpCommentAdd,
				Payload:      crdt.Payload{CommentID: "APP-cccccc-c111111", CommentBody: "Unrelated body"},
			},
			crdt.Operation{
				OpID:         "c-grandA1",
				CausalParent: new(opID("create", grandA1)),
				ReplicaID:    "replica-before",
				HLC:          crdt.HLC{PhysicalMS: seedStartMS + 200, LogicalCounter: 2},
				WallTimeMS:   seedStartMS + 200,
				Author:       "bob",
				TicketID:     grandA1,
				OpType:       crdt.OpCommentAdd,
				Payload:      crdt.Payload{CommentID: "APP-dddddd-c111111", CommentBody: "Timeout in sub-step"},
			},
			crdt.Operation{
				OpID:         "c-peer",
				CausalParent: new(opID("create", peer)),
				ReplicaID:    "replica-before",
				HLC:          crdt.HLC{PhysicalMS: seedStartMS + 250},
				WallTimeMS:   seedStartMS + 250,
				Author:       "Alice",
				TicketID:     peer,
				OpType:       crdt.OpCommentAdd,
				Payload:      crdt.Payload{CommentID: "APP-eeeeee-c111111", CommentBody: "Timeout on peer"},
			},
			crdt.Operation{
				OpID:         "c-deleted",
				CausalParent: new(opID("create", deleted)),
				ReplicaID:    "replica-before",
				HLC:          crdt.HLC{PhysicalMS: seedStartMS + 300},
				WallTimeMS:   seedStartMS + 300,
				Author:       "Alice",
				TicketID:     deleted,
				OpType:       crdt.OpCommentAdd,
				Payload:      crdt.Payload{CommentID: "APP-ffffff-c111111", CommentBody: "Timeout on deleted"},
			},
			crdt.Operation{
				OpID:         "delete-f",
				CausalParent: new(opID("create", deleted)),
				ReplicaID:    "replica-before",
				HLC:          crdt.HLC{PhysicalMS: seedStartMS + 350},
				WallTimeMS:   seedStartMS + 350,
				Author:       "seeder",
				TicketID:     deleted,
				OpType:       crdt.OpTicketDelete,
				Payload:      crdt.Payload{ObservedLeafOps: []string{opID("create", deleted), opID("label-area", deleted)}},
			},
		)
		return svc
	}

	cases := []struct {
		name    string
		req     func() core.CommentSearchRequest
		wantIDs []string
	}{
		{
			name: "all_non_deleted_with_tie_breaker_ordering",
			req: func() core.CommentSearchRequest {
				return core.CommentSearchRequest{Shared: human(), Query: "timeout"}
			},
			wantIDs: []string{
				"APP-aaaaaa-c111111", // 100ms
				"APP-cccccc-c111111", // 150ms (author match)
				"APP-bbbbbb-c111111", // 200ms, ticket bbbbbb
				"APP-dddddd-c111111", // 200ms, ticket dddddd
				"APP-eeeeee-c111111", // 250ms
			},
		},
		{
			name: "partial_word_substring_does_not_match_under_unicode61",
			req: func() core.CommentSearchRequest {
				return core.CommentSearchRequest{Shared: human(), Query: "meou"}
			},
			wantIDs: []string{},
		},
		{
			name: "punctuation_only_query_returns_empty_without_error",
			req: func() core.CommentSearchRequest {
				return core.CommentSearchRequest{Shared: human(), Query: "---"}
			},
			wantIDs: []string{},
		},
		{
			name: "tree_and_comment_author_case_insensitive",
			req: func() core.CommentSearchRequest {
				return core.CommentSearchRequest{
					Shared:        human(),
					Query:         "timeout",
					Tree:          root,
					CommentAuthor: "alice",
				}
			},
			wantIDs: []string{"APP-aaaaaa-c111111", "APP-bbbbbb-c111111"},
		},
		{
			name: "parent_and_label_filter",
			req: func() core.CommentSearchRequest {
				return core.CommentSearchRequest{
					Shared: human(),
					Query:  "timeout",
					Parent: root,
					Labels: []string{"area:core"},
				}
			},
			wantIDs: []string{"APP-bbbbbb-c111111"},
		},
		{
			name: "ticket_filter",
			req: func() core.CommentSearchRequest {
				return core.CommentSearchRequest{
					Shared:   human(),
					Query:    "timeout",
					TicketID: grandA1,
				}
			},
			wantIDs: []string{"APP-dddddd-c111111"},
		},
		{
			name: "related_to_filter",
			req: func() core.CommentSearchRequest {
				return core.CommentSearchRequest{
					Shared:    human(),
					Query:     "timeout",
					RelatedTo: root,
				}
			},
			wantIDs: []string{"APP-eeeeee-c111111"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc := seedCommentsWorkspace(t)

			// When
			matches, err := svc.CommentSearch(t.Context(), tc.req())
			// Then
			if err != nil {
				t.Fatalf("CommentSearch: %v", err)
			}
			gotIDs := make([]string, 0, len(matches))
			for _, m := range matches {
				gotIDs = append(gotIDs, m.Comment.CommentID)
				if m.Comment.CommentID == "APP-cccccc-c111111" && !m.MatchedAuthor {
					t.Fatalf("expected MatchedAuthor=true for %s", m.Comment.CommentID)
				}
			}
			requireSame(t, "matched comment IDs", tc.wantIDs, gotIDs)
		})
	}
}

func TestService_CommentSearch_RejectsInvalidInputsAndMissingScopeTickets(t *testing.T) {
	t.Parallel()

	const existing, deleted = "APP-aaaaaa", "APP-bbbbbb"
	cases := []struct {
		name    string
		req     core.CommentSearchRequest
		wantCat core.Category
	}{
		{name: "empty_query", req: core.CommentSearchRequest{Shared: human(), Query: ""}, wantCat: core.CategoryValidationError},
		{name: "whitespace_query", req: core.CommentSearchRequest{Shared: human(), Query: "   \t"}, wantCat: core.CategoryValidationError},
		{name: "invalid_comment_author", req: core.CommentSearchRequest{Shared: human(), Query: "ok", CommentAuthor: "bad\nauthor"}, wantCat: core.CategoryValidationError},
		{name: "invalid_label_filter", req: core.CommentSearchRequest{Shared: human(), Query: "ok", Labels: []string{"nocolon"}}, wantCat: core.CategoryValidationError},
		{name: "malformed_ticket", req: core.CommentSearchRequest{Shared: human(), Query: "ok", TicketID: "bad"}, wantCat: core.CategoryValidationError},
		{name: "malformed_parent", req: core.CommentSearchRequest{Shared: human(), Query: "ok", Parent: "bad"}, wantCat: core.CategoryValidationError},
		{name: "malformed_tree", req: core.CommentSearchRequest{Shared: human(), Query: "ok", Tree: "bad"}, wantCat: core.CategoryValidationError},
		{name: "malformed_related_to", req: core.CommentSearchRequest{Shared: human(), Query: "ok", RelatedTo: "bad"}, wantCat: core.CategoryValidationError},
		{name: "missing_ticket", req: core.CommentSearchRequest{Shared: human(), Query: "ok", TicketID: "APP-zzzzzz"}, wantCat: core.CategoryNotFound},
		{name: "deleted_ticket", req: core.CommentSearchRequest{Shared: human(), Query: "ok", TicketID: deleted}, wantCat: core.CategoryNotFound},
		{name: "missing_parent", req: core.CommentSearchRequest{Shared: human(), Query: "ok", Parent: "APP-zzzzzz"}, wantCat: core.CategoryNotFound},
		{name: "deleted_parent", req: core.CommentSearchRequest{Shared: human(), Query: "ok", Parent: deleted}, wantCat: core.CategoryNotFound},
		{name: "missing_tree", req: core.CommentSearchRequest{Shared: human(), Query: "ok", Tree: "APP-zzzzzz"}, wantCat: core.CategoryNotFound},
		{name: "deleted_tree", req: core.CommentSearchRequest{Shared: human(), Query: "ok", Tree: deleted}, wantCat: core.CategoryNotFound},
		{name: "missing_related_to", req: core.CommentSearchRequest{Shared: human(), Query: "ok", RelatedTo: "APP-zzzzzz"}, wantCat: core.CategoryNotFound},
		{name: "deleted_related_to", req: core.CommentSearchRequest{Shared: human(), Query: "ok", RelatedTo: deleted}, wantCat: core.CategoryNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, _ := newSeededWorkspace(t,
				seedTicket{ID: existing},
				seedTicket{ID: deleted, Deleted: true},
			)

			// When
			_, err := svc.CommentSearch(t.Context(), tc.req)

			// Then
			if refusal := asRefusal(t, err); refusal.Category != tc.wantCat {
				t.Fatalf("expected %s, got %v", tc.wantCat, refusal)
			}
		})
	}
}

func TestService_CommentSearch_ReadinessEmptyRelatedAndCrossColumnAuthor(t *testing.T) {
	t.Parallel()

	// Given: an open parent (not ready: descendants_open), a ready open leaf, a closed leaf, and an unrelated ticket.
	svc, _ := newSeededWorkspace(t,
		seedTicket{ID: "APP-aaaaaa"},
		seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"},
		seedTicket{ID: "APP-cccccc", State: crdt.StateClosed},
	)
	cParent, err := svc.CommentAdd(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice-dev", CWD: projectDir}, "APP-aaaaaa", "Investigating cache-timeout")
	if err != nil {
		t.Fatalf("given parent comment: %v", err)
	}
	cLeaf, err := svc.CommentAdd(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: projectDir}, "APP-bbbbbb", "Leaf cache-timeout fix")
	if err != nil {
		t.Fatalf("given leaf comment: %v", err)
	}
	cClosed, err := svc.CommentAdd(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, Author: "carol", CWD: projectDir}, "APP-cccccc", "Closed cache-timeout note")
	if err != nil {
		t.Fatalf("given closed comment: %v", err)
	}

	// When
	readyHits, readyErr := svc.CommentSearch(t.Context(), core.CommentSearchRequest{Shared: human(), Query: "cache-timeout", Ready: true})
	notReadyHits, notReadyErr := svc.CommentSearch(t.Context(), core.CommentSearchRequest{Shared: human(), Query: "cache-timeout", NotReady: true})
	emptyRelHits, emptyRelErr := svc.CommentSearch(t.Context(), core.CommentSearchRequest{Shared: human(), Query: "cache-timeout", RelatedTo: "APP-aaaaaa"})
	crossHits, crossErr := svc.CommentSearch(t.Context(), core.CommentSearchRequest{Shared: human(), Query: "alice timeout"})
	_, missPunctErr := svc.CommentSearch(t.Context(), core.CommentSearchRequest{Shared: human(), Query: "---", TicketID: "APP-zzzzzz"})

	// Then
	if readyErr != nil || len(readyHits) != 1 || readyHits[0].Comment.CommentID != cLeaf.CommentID {
		t.Fatalf("expected only ready leaf comment %s, got %+v err=%v", cLeaf.CommentID, readyHits, readyErr)
	}
	if notReadyErr != nil || len(notReadyHits) != 2 || notReadyHits[0].Comment.CommentID != cParent.CommentID || notReadyHits[1].Comment.CommentID != cClosed.CommentID {
		t.Fatalf("expected parent+closed comments under --not-ready, got %+v err=%v", notReadyHits, notReadyErr)
	}
	if emptyRelErr != nil || len(emptyRelHits) != 0 {
		t.Fatalf("expected empty hits for existing ticket with no related_to neighbors, got %+v err=%v", emptyRelHits, emptyRelErr)
	}
	if crossErr != nil || len(crossHits) != 1 || crossHits[0].Comment.CommentID != cParent.CommentID || !crossHits[0].MatchedAuthor {
		t.Fatalf("expected cross-column comment hit with MatchedAuthor=true, got %+v err=%v", crossHits, crossErr)
	}
	if ref := asRefusal(t, missPunctErr); ref.Category != core.CategoryNotFound {
		t.Fatalf("expected not_found for missing --ticket with punctuation-only query, got %v", ref)
	}
}
