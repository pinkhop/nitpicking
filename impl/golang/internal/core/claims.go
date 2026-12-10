package core

import (
	"context"
	"maps"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// ClaimByID acquires an exclusive local claim on ticketID (CORE-CLAIM-001..003).
func (w *Workspace) ClaimByID(
	ctx context.Context,
	ticketID string,
	author string,
	labelFilters []nitpicking.LabelFilter,
) (nitpicking.ClaimResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.ClaimResult{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.ClaimResult{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.ClaimResult{}, err
	}
	if err := validateLabelFilters(labelFilters, "label_filters"); err != nil {
		return nitpicking.ClaimResult{}, err
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.ClaimResult{}, err
	}
	token, err := w.ids.NewClaimToken()
	if err != nil {
		return nitpicking.ClaimResult{}, &nitpicking.Error{
			Category: nitpicking.ErrCategoryStorage,
			Message:  "failed to generate claim_token",
			Cause:    err,
		}
	}
	digest := hashToken(token)

	var res nitpicking.ClaimResult
	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)

		mt, ok := mtMap[normID]
		if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}
		if !matchesLabelFilters(mt.Labels, labelFilters) {
			return validation.NewError("label_filters", "ticket does not match supplied label filters")
		}
		if _, claimed := claimMap[normID]; claimed {
			return &nitpicking.Error{
				Category:  nitpicking.ErrCategoryClaimConflict,
				Message:   "ticket is already claimed",
				TicketIDs: []string{normID},
			}
		}

		claimRec := ClaimRecord{
			TicketID:    normID,
			TokenSHA256: digest,
			Author:      author,
			ClaimedAt:   now,
		}
		if err := tx.PutClaim(claimRec); err != nil {
			return err
		}
		claimMap[normID] = claimRec
		node := nodes[normID]
		node.Claimed = true
		nodes[normID] = node

		children := hierarchy.ChildrenMap(nodes)
		res = nitpicking.ClaimResult{
			ClaimToken: token,
			Ticket:     buildFullTicket(mt, mtMap, claimMap, nodes, children),
			Author:     author,
			ClaimedAt:  now,
		}
		return nil
	})
	if err != nil {
		return nitpicking.ClaimResult{}, translateStoreError(err)
	}
	return res, nil
}

// ClaimNextReady atomically claims the first ready ticket in default ticket order matching labelFilters (CORE-CLAIM-004).
func (w *Workspace) ClaimNextReady(
	ctx context.Context,
	author string,
	labelFilters []nitpicking.LabelFilter,
) (nitpicking.ClaimResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.ClaimResult{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.ClaimResult{}, err
	}
	if err := validateLabelFilters(labelFilters, "label_filters"); err != nil {
		return nitpicking.ClaimResult{}, err
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.ClaimResult{}, err
	}
	token, err := w.ids.NewClaimToken()
	if err != nil {
		return nitpicking.ClaimResult{}, &nitpicking.Error{
			Category: nitpicking.ErrCategoryStorage,
			Message:  "failed to generate claim_token",
			Cause:    err,
		}
	}
	digest := hashToken(token)

	var res nitpicking.ClaimResult
	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)

		var readyNodes []hierarchy.TicketNode
		for _, id := range slices.Sorted(maps.Keys(mtMap)) {
			if !matchesLabelFilters(mtMap[id].Labels, labelFilters) {
				continue
			}
			if ready, _ := hierarchy.EvaluateReadiness(nodes, id); ready {
				readyNodes = append(readyNodes, nodes[id])
			}
		}
		if len(readyNodes) == 0 {
			return &nitpicking.Error{
				Category: nitpicking.ErrCategoryNotFound,
				Message:  "no matching ready ticket found",
			}
		}
		slices.SortFunc(readyNodes, hierarchy.CompareTicketOrder)
		chosenID := readyNodes[0].ID

		claimRec := ClaimRecord{
			TicketID:    chosenID,
			TokenSHA256: digest,
			Author:      author,
			ClaimedAt:   now,
		}
		if err := tx.PutClaim(claimRec); err != nil {
			return err
		}
		claimMap[chosenID] = claimRec
		node := nodes[chosenID]
		node.Claimed = true
		nodes[chosenID] = node

		children := hierarchy.ChildrenMap(nodes)
		res = nitpicking.ClaimResult{
			ClaimToken: token,
			Ticket:     buildFullTicket(mtMap[chosenID], mtMap, claimMap, nodes, children),
			Author:     author,
			ClaimedAt:  now,
		}
		return nil
	})
	if err != nil {
		return nitpicking.ClaimResult{}, translateStoreError(err)
	}
	return res, nil
}

// ReleaseClaim explicitly releases an active local claim using its secret claim_token (CORE-CLAIM-005).
func (w *Workspace) ReleaseClaim(ctx context.Context, ticketID, claimToken string) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return err
	}

	err := w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		if _, ok, err := tx.GetTicket(normID); err != nil {
			return err
		} else if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}

		rec, claimed, err := tx.GetClaim(normID)
		if err != nil {
			return err
		}
		if !claimed {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryClaimConflict, Message: "ticket is not claimed", TicketIDs: []string{normID}}
		}
		if !tokenMatches(rec, &claimToken) {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryClaimConflict, Message: "invalid claim_token", TicketIDs: []string{normID}}
		}
		return tx.DeleteClaim(normID)
	})
	if err != nil {
		return translateStoreError(err)
	}
	return nil
}

// BreakClaim force-releases any active local claim on ticketID without a claim_token (CORE-CLAIM-006).
func (w *Workspace) BreakClaim(ctx context.Context, ticketID string) (nitpicking.BreakClaimResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.BreakClaimResult{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.BreakClaimResult{}, err
	}

	var res nitpicking.BreakClaimResult
	err := w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		if _, ok, err := tx.GetTicket(normID); err != nil {
			return err
		} else if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}

		rec, claimed, err := tx.GetClaim(normID)
		if err != nil {
			return err
		}
		if !claimed {
			res = nitpicking.BreakClaimResult{Broken: false}
			return nil
		}
		if err := tx.DeleteClaim(normID); err != nil {
			return err
		}
		priorTime := rec.ClaimedAt
		res = nitpicking.BreakClaimResult{
			Broken:         true,
			PriorAuthor:    rec.Author,
			PriorClaimedAt: &priorTime,
		}
		return nil
	})
	if err != nil {
		return nitpicking.BreakClaimResult{}, translateStoreError(err)
	}
	return res, nil
}
