package core

import (
	"cmp"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// CompareTicketsDefault compares two tickets by priority (P0..P4) then canonical ticket_id ascending (NP-ORDERING-001).
func CompareTicketsDefault(a, b *TicketView) int {
	if c := cmp.Compare(a.Priority.Rank(), b.Priority.Rank()); c != 0 {
		return c
	}
	return strings.Compare(a.TicketID, b.TicketID)
}

// SortTickets sorts tickets in place using specs (defaulting to NP-ORDERING-001 when empty),
// always applying canonical ticket_id ascending as the final tie-breaker (NP-ORDERING-002).
func SortTickets(tickets []*TicketView, specs []SortSpec) {
	if len(specs) == 0 {
		slices.SortStableFunc(tickets, CompareTicketsDefault)
		return
	}
	slices.SortStableFunc(tickets, func(a, b *TicketView) int {
		for _, sp := range specs {
			if c := compareBySortSpec(a, b, sp); c != 0 {
				return c
			}
		}
		return strings.Compare(a.TicketID, b.TicketID)
	})
}

func compareBySortSpec(a, b *TicketView, sp SortSpec) int {
	// Nullable fields: null always sorts LAST in both asc and desc (NP-ORDERING-002 item 7).
	switch sp.Field {
	case SortClaimAuthor:
		if a.ClaimAuthor == nil && b.ClaimAuthor == nil {
			return 0
		}
		if a.ClaimAuthor == nil {
			return 1
		}
		if b.ClaimAuthor == nil {
			return -1
		}
		c := strings.Compare(crdt.ASCIILower(*a.ClaimAuthor), crdt.ASCIILower(*b.ClaimAuthor))
		if sp.Direction == SortDesc {
			return -c
		}
		return c
	case SortClaimedAt:
		if a.ClaimedAtMS == nil && b.ClaimedAtMS == nil {
			return 0
		}
		if a.ClaimedAtMS == nil {
			return 1
		}
		if b.ClaimedAtMS == nil {
			return -1
		}
		c := cmp.Compare(*a.ClaimedAtMS, *b.ClaimedAtMS)
		if sp.Direction == SortDesc {
			return -c
		}
		return c
	default:
	}

	var c int
	switch sp.Field {
	case SortPriority:
		c = cmp.Compare(a.Priority.Rank(), b.Priority.Rank())
	case SortState:
		c = cmp.Compare(a.State.Rank(), b.State.Rank())
	case SortCreatedAt:
		c = cmp.Compare(a.CreatedAtMS, b.CreatedAtMS)
	case SortChildCount:
		c = cmp.Compare(a.ChildCount, b.ChildCount)
	case SortClaimed:
		c = compareBool(a.Claimed, b.Claimed)
	case SortReady:
		c = compareBool(a.Ready, b.Ready)
	case SortTicketID:
		c = strings.Compare(a.TicketID, b.TicketID)
	case SortAuthor:
		c = strings.Compare(crdt.ASCIILower(a.Author), crdt.ASCIILower(b.Author))
	case SortTitle:
		c = strings.Compare(crdt.ASCIILower(a.Title), crdt.ASCIILower(b.Title))
	default:
	}
	if sp.Direction == SortDesc {
		return -c
	}
	return c
}

func compareBool(a, b bool) int {
	if a == b {
		return 0
	}
	if !a && b {
		return -1
	}
	return 1
}
