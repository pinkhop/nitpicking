package core

import (
	"context"
	"maps"
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// openRead runs fn in a read session on the workspace that shared and idPrefixes select, and
// translates any storage error for the caller's mode. The session fails instead of returning text
// that could never have been valid.
func (s *Service) openRead(ctx context.Context, shared SharedOptions, idPrefixes []string, fn func(ReadSession) error) error {
	opts, err := buildDiscoveryOptions(shared, idPrefixes...)
	if err != nil {
		return err
	}
	err = s.reader.OpenRead(ctx, opts, func(r ReadSession) error {
		return fn(legalTextReadSession{unchecked: r})
	})
	return s.translateErr(shared.Mode, err)
}

// openWrite is openRead for a write session.
func (s *Service) openWrite(ctx context.Context, shared SharedOptions, idPrefixes []string, fn func(WriteSession) error) error {
	opts, err := buildDiscoveryOptions(shared, idPrefixes...)
	if err != nil {
		return err
	}
	err = s.writer.OpenWrite(ctx, opts, func(w WriteSession) error {
		return fn(newLegalTextWriteSession(w))
	})
	return s.translateErr(shared.Mode, err)
}

// requireTicket loads one non-deleted ticket, and fails with ticket_not_found if there is none.
func requireTicket(r ReadSession, ticketID string) (StoredTicket, error) {
	tickets, err := r.GetTickets([]string{ticketID})
	if err != nil {
		return StoredTicket{}, err
	}
	ticket, ok := tickets[ticketID]
	if !ok {
		return StoredTicket{}, ticketNotFoundErr(ticketID)
	}
	return ticket, nil
}

// requireSubtree loads a ticket and all of its descendants, and fails with ticket_not_found if
// there is no such ticket.
func requireSubtree(r ReadSession, rootID string) (map[string]StoredTicket, error) {
	subtree, err := r.LoadSubtrees([]string{rootID}, 0)
	if err != nil {
		return nil, err
	}
	if _, ok := subtree[rootID]; !ok {
		return nil, ticketNotFoundErr(rootID)
	}
	return subtree, nil
}

// requireMaterializedTicket reduces the operations of one non-deleted ticket, and fails with
// ticket_not_found if there is none.
func requireMaterializedTicket(r ReadSession, ticketID string) (*crdt.MaterializedTicket, error) {
	if _, err := requireTicket(r, ticketID); err != nil {
		return nil, err
	}
	reduced, err := reduceScopedTickets(r, []string{ticketID}, false)
	if err != nil {
		return nil, err
	}
	mt, ok := reduced.Tickets[ticketID]
	if !ok {
		return nil, ticketNotFoundErr(ticketID)
	}
	return mt, nil
}

// requireTicketForComment is requireMaterializedTicket for a ticket that gets a comment. It also
// returns the operations that the comment must record as observed, which depend on whether the
// ticket's relationship peers still exist.
func requireTicketForComment(r ReadSession, ticketID string) (*crdt.MaterializedTicket, []string, error) {
	if _, err := requireTicket(r, ticketID); err != nil {
		return nil, nil, err
	}
	reduced, err := reduceScopedTickets(r, []string{ticketID}, true)
	if err != nil {
		return nil, nil, err
	}
	mt, ok := reduced.Tickets[ticketID]
	if !ok {
		return nil, nil, ticketNotFoundErr(ticketID)
	}
	observedSlotOps := observedSlotOpsForComment(ticketID, mt, reduced)
	return mt, observedSlotOps, nil
}

// findClaim returns the active claim on a ticket, or nil if the ticket is unclaimed.
func findClaim(r ReadSession, ticketID string) (*ClaimRecord, error) {
	claim, claimed, err := r.GetClaim(ticketID)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, nil
	}
	return &claim, nil
}

// claimedAmong returns the tickets in ticketIDs that are claimed, sorted.
func claimedAmong(r ReadSession, ticketIDs []string) ([]string, error) {
	claims, err := r.LoadClaims(ticketIDs)
	if err != nil {
		return nil, err
	}
	claimedIDs := slices.Sorted(maps.Keys(claims))
	return claimedIDs, nil
}
