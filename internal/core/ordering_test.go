package core_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestCompareTicketsDefault_PriorityThenCanonicalTicketID(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		a    *core.TicketView
		b    *core.TicketView
		want int
	}{
		{
			name: "higher_urgency_priority_sorts_first",
			a:    &core.TicketView{TicketID: "NP-zzzzzz", Priority: crdt.PriorityP0},
			b:    &core.TicketView{TicketID: "NP-000000", Priority: crdt.PriorityP1},
			want: -1,
		},
		{
			name: "lower_urgency_priority_sorts_after",
			a:    &core.TicketView{TicketID: "NP-000000", Priority: crdt.PriorityP4},
			b:    &core.TicketView{TicketID: "NP-zzzzzz", Priority: crdt.PriorityP2},
			want: 1,
		},
		{
			name: "same_priority_uses_ticket_id_ascending",
			a:    &core.TicketView{TicketID: "NP-00000a", Priority: crdt.PriorityP2},
			b:    &core.TicketView{TicketID: "NP-00000b", Priority: crdt.PriorityP2},
			want: -1,
		},
		{
			name: "equal_priority_and_ticket_id_returns_zero",
			a:    &core.TicketView{TicketID: "NP-00000a", Priority: crdt.PriorityP2},
			b:    &core.TicketView{TicketID: "NP-00000a", Priority: crdt.PriorityP2},
			want: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := core.CompareTicketsDefault(tc.a, tc.b)

			// Then
			if got != tc.want {
				t.Fatalf("CompareTicketsDefault() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestSortTickets_EmptySpecs_UsesDefaultOrder(t *testing.T) {
	t.Parallel()

	// Given
	tickets := []*core.TicketView{
		{TicketID: "NP-00000c", Priority: crdt.PriorityP2},
		{TicketID: "NP-00000b", Priority: crdt.PriorityP4},
		{TicketID: "NP-00000a", Priority: crdt.PriorityP0},
		{TicketID: "NP-000001", Priority: crdt.PriorityP2},
		{TicketID: "NP-00000d", Priority: crdt.PriorityP1},
		{TicketID: "NP-00000e", Priority: crdt.PriorityP3},
	}

	// When
	core.SortTickets(tickets, nil)

	// Then
	got := ticketIDs(tickets)
	want := []string{"NP-00000a", "NP-00000d", "NP-000001", "NP-00000c", "NP-00000e", "NP-00000b"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("sorted ticket IDs mismatch (-want +got):\n%s", diff)
	}
}

func TestSortTickets_AllSortFields_AscAndDesc(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		field    core.SortField
		build    func() []*core.TicketView
		wantAsc  []string
		wantDesc []string
	}{
		{
			name:  "priority",
			field: core.SortPriority,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000003", Priority: crdt.PriorityP3},
					{TicketID: "NP-000001", Priority: crdt.PriorityP0},
					{TicketID: "NP-000004", Priority: crdt.PriorityP4},
					{TicketID: "NP-000002", Priority: crdt.PriorityP1},
					{TicketID: "NP-000005", Priority: crdt.PriorityP2},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000005", "NP-000003", "NP-000004"},
			wantDesc: []string{"NP-000004", "NP-000003", "NP-000005", "NP-000002", "NP-000001"},
		},
		{
			name:  "state",
			field: core.SortState,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000003", State: crdt.StateClosed},
					{TicketID: "NP-000001", State: crdt.StateOpen},
					{TicketID: "NP-000002", State: crdt.StateDeferred},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003"},
			wantDesc: []string{"NP-000003", "NP-000002", "NP-000001"},
		},
		{
			name:  "created_at",
			field: core.SortCreatedAt,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000002", CreatedAtMS: 2000},
					{TicketID: "NP-000003", CreatedAtMS: 3000},
					{TicketID: "NP-000001", CreatedAtMS: 1000},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003"},
			wantDesc: []string{"NP-000003", "NP-000002", "NP-000001"},
		},
		{
			name:  "child_count_numeric",
			field: core.SortChildCount,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000003", ChildCount: 10},
					{TicketID: "NP-000001", ChildCount: 0},
					{TicketID: "NP-000002", ChildCount: 2},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003"},
			wantDesc: []string{"NP-000003", "NP-000002", "NP-000001"},
		},
		{
			name:  "claimed",
			field: core.SortClaimed,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000003", Claimed: true},
					{TicketID: "NP-000001", Claimed: false},
					{TicketID: "NP-000004", Claimed: true},
					{TicketID: "NP-000002", Claimed: false},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003", "NP-000004"},
			wantDesc: []string{"NP-000003", "NP-000004", "NP-000001", "NP-000002"},
		},
		{
			name:  "ready",
			field: core.SortReady,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000003", Ready: true},
					{TicketID: "NP-000001", Ready: false},
					{TicketID: "NP-000004", Ready: true},
					{TicketID: "NP-000002", Ready: false},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003", "NP-000004"},
			wantDesc: []string{"NP-000003", "NP-000004", "NP-000001", "NP-000002"},
		},
		{
			name:  "ticket_id",
			field: core.SortTicketID,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-00000b"},
					{TicketID: "NP-00000c"},
					{TicketID: "NP-00000a"},
				}
			},
			wantAsc:  []string{"NP-00000a", "NP-00000b", "NP-00000c"},
			wantDesc: []string{"NP-00000c", "NP-00000b", "NP-00000a"},
		},
		{
			name:  "author_ascii_case_insensitive",
			field: core.SortAuthor,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000003", Author: "charlie"},
					{TicketID: "NP-000001", Author: "Alice"},
					{TicketID: "NP-000002", Author: "bob"},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003"},
			wantDesc: []string{"NP-000003", "NP-000002", "NP-000001"},
		},
		{
			name:  "title_ascii_case_insensitive",
			field: core.SortTitle,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000003", Title: "Gamma"},
					{TicketID: "NP-000001", Title: "alpha"},
					{TicketID: "NP-000002", Title: "Beta"},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003"},
			wantDesc: []string{"NP-000003", "NP-000002", "NP-000001"},
		},
		{
			name:  "claim_author_null_sorts_last_in_both_directions",
			field: core.SortClaimAuthor,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000004", ClaimAuthor: nil},
					{TicketID: "NP-000002", ClaimAuthor: new("bob")},
					{TicketID: "NP-000001", ClaimAuthor: new("Alice")},
					{TicketID: "NP-000003", ClaimAuthor: new("charlie")},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003", "NP-000004"},
			wantDesc: []string{"NP-000003", "NP-000002", "NP-000001", "NP-000004"},
		},
		{
			name:  "claimed_at_null_sorts_last_in_both_directions",
			field: core.SortClaimedAt,
			build: func() []*core.TicketView {
				return []*core.TicketView{
					{TicketID: "NP-000005", ClaimedAtMS: nil},
					{TicketID: "NP-000004", ClaimedAtMS: nil},
					{TicketID: "NP-000002", ClaimedAtMS: new(int64(2000))},
					{TicketID: "NP-000001", ClaimedAtMS: new(int64(1000))},
					{TicketID: "NP-000003", ClaimedAtMS: new(int64(3000))},
				}
			},
			wantAsc:  []string{"NP-000001", "NP-000002", "NP-000003", "NP-000004", "NP-000005"},
			wantDesc: []string{"NP-000003", "NP-000002", "NP-000001", "NP-000004", "NP-000005"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/asc", func(t *testing.T) {
			t.Parallel()

			// Given
			tickets := tc.build()

			// When
			core.SortTickets(tickets, []core.SortSpec{{Field: tc.field, Direction: core.SortAsc}})

			// Then
			if diff := cmp.Diff(tc.wantAsc, ticketIDs(tickets)); diff != "" {
				t.Fatalf("asc order mismatch (-want +got):\n%s", diff)
			}
		})

		t.Run(tc.name+"/desc", func(t *testing.T) {
			t.Parallel()

			// Given
			tickets := tc.build()

			// When
			core.SortTickets(tickets, []core.SortSpec{{Field: tc.field, Direction: core.SortDesc}})

			// Then
			if diff := cmp.Diff(tc.wantDesc, ticketIDs(tickets)); diff != "" {
				t.Fatalf("desc order mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSortTickets_NullableTiesFallThroughToSubsequentCriteriaAndTicketID(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		direction core.SortDirection
		want      []string
	}{
		{
			name:      "desc_puts_non_null_first_then_nulls_sorted_by_priority_then_ticket_id",
			direction: core.SortDesc,
			want:      []string{"NP-000001", "NP-000003", "NP-000002", "NP-000004"},
		},
		{
			name:      "asc_puts_non_null_first_then_nulls_sorted_by_priority_then_ticket_id",
			direction: core.SortAsc,
			want:      []string{"NP-000001", "NP-000003", "NP-000002", "NP-000004"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			tickets := []*core.TicketView{
				{TicketID: "NP-000004", ClaimAuthor: nil, Priority: crdt.PriorityP2},
				{TicketID: "NP-000002", ClaimAuthor: nil, Priority: crdt.PriorityP2},
				{TicketID: "NP-000003", ClaimAuthor: nil, Priority: crdt.PriorityP0},
				{TicketID: "NP-000001", ClaimAuthor: new("zoe"), Priority: crdt.PriorityP4},
			}
			specs := []core.SortSpec{
				{Field: core.SortClaimAuthor, Direction: tc.direction},
				{Field: core.SortPriority, Direction: core.SortAsc},
			}

			// When
			core.SortTickets(tickets, specs)

			// Then
			if diff := cmp.Diff(tc.want, ticketIDs(tickets)); diff != "" {
				t.Fatalf("order mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSortTickets_MultiKeyTieBreakingAndImplicitCanonicalTicketIDFallback(t *testing.T) {
	t.Parallel()

	// Given
	tickets := []*core.TicketView{
		{TicketID: "NP-00000d", State: crdt.StateOpen, Priority: crdt.PriorityP1, Author: "Fix"},
		{TicketID: "NP-00000b", State: crdt.StateOpen, Priority: crdt.PriorityP1, Author: "fix"},
		{TicketID: "NP-00000a", State: crdt.StateOpen, Priority: crdt.PriorityP2, Author: "alice"},
		{TicketID: "NP-00000c", State: crdt.StateDeferred, Priority: crdt.PriorityP0, Author: "alice"},
		{TicketID: "NP-00000e", State: crdt.StateOpen, Priority: crdt.PriorityP1, Author: "bob"},
	}
	specs := []core.SortSpec{
		{Field: core.SortState, Direction: core.SortAsc},
		{Field: core.SortPriority, Direction: core.SortDesc},
		{Field: core.SortAuthor, Direction: core.SortAsc},
	}

	// When
	core.SortTickets(tickets, specs)

	// Then:
	// 1. open before deferred
	// 2. within open, P2 (NP-00000a) before P1
	// 3. within open+P1, author "bob" (NP-00000e) before "fix"/"Fix"
	// 4. "fix" vs "Fix" tie on ascii_lower and fall back to ticket_id asc (NP-00000b before NP-00000d)
	want := []string{"NP-00000a", "NP-00000e", "NP-00000b", "NP-00000d", "NP-00000c"}
	if diff := cmp.Diff(want, ticketIDs(tickets)); diff != "" {
		t.Fatalf("multi-key order mismatch (-want +got):\n%s", diff)
	}
}

func ticketIDs(tickets []*core.TicketView) []string {
	ids := make([]string, len(tickets))
	for i, tv := range tickets {
		ids[i] = tv.TicketID
	}
	return ids
}
