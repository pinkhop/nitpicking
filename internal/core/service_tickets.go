package core

import (
	"context"
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// LabelPair is a validated user label key-value pair.
type LabelPair struct {
	Key   string
	Value string
}

// TicketCreateRequest holds inputs for ticket create.
type TicketCreateRequest struct {
	Shared             SharedOptions
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           crdt.Priority // empty defaults to P2
	State              crdt.State    // empty defaults to open
	Parent             *string
	Labels             []LabelPair
	Claim              bool
}

// TicketCreateResult holds the created ticket and optional one-time claim metadata.
type TicketCreateResult struct {
	TicketID    string
	CreatedAtMS int64
	Claimed     bool
	ClaimToken  string // Empty unless Claim == true.
	ClaimAuthor string
	ClaimedAtMS int64
}

// TicketUpdateRequest holds patch inputs for ticket update.
type TicketUpdateRequest struct {
	Shared             SharedOptions
	TicketID           string
	Title              *string
	Description        *string
	AcceptanceCriteria *string
	Priority           *crdt.Priority
	ParentSet          bool
	Parent             *string
}

// FieldChange records one changed field from ticket update.
type FieldChange struct {
	Field crdt.FieldName
	Value string // "cleared" / "" / canonical value for display
	IsNil bool
}

// TicketUpdateResult holds the result of ticket update.
type TicketUpdateResult struct {
	TicketID string
	Changes  []FieldChange
}

// TicketDeleteRequest holds inputs for nitpicking ticket delete.
type TicketDeleteRequest struct {
	Shared   SharedOptions
	TicketID string
	Children ChildrenDeleteMode
	Token    OptionalToken
}

// TicketDeleteOutcome records what happened to one ticket during delete.
type TicketDeleteOutcome struct {
	TicketID string
	Outcome  string // "deleted" | "deleted_descendant" | "detached"
}

// TicketDeleteResult holds the result of ticket delete.
type TicketDeleteResult struct {
	TicketID       string
	ChildrenMode   ChildrenDeleteMode
	HadChildren    bool
	DeletedCount   int
	DetachedCount  int
	TicketOutcomes []TicketDeleteOutcome
}

// TicketProgressResult holds descendant state counts (NP-CMD-TICKET-009).
type TicketProgressResult struct {
	TicketID          string
	Open              int
	Deferred          int
	Closed            int
	Total             int
	DescendantsClosed bool
}

// TicketCreate creates a new ticket and optionally acquires an atomic local claim (NP-CMD-TICKET-001..002).
func (s *Service) TicketCreate(ctx context.Context, req TicketCreateRequest) (TicketCreateResult, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return TicketCreateResult{}, err
	}
	if err := crdt.ValidateTitle(req.Title); err != nil {
		return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid title", err.Error())
	}
	if err := crdt.ValidateAssignables(req.Description); err != nil {
		return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid description", err.Error())
	}
	if err := crdt.ValidateAssignables(req.AcceptanceCriteria); err != nil {
		return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid acceptance_criteria", err.Error())
	}
	pri := req.Priority
	if pri == "" {
		pri = crdt.PriorityP2
	}
	if !pri.Valid() {
		return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid priority", fmt.Sprintf("invalid priority %q", pri))
	}
	st := req.State
	if st == "" {
		st = crdt.StateOpen
	}
	if st != crdt.StateOpen && st != crdt.StateDeferred {
		return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid initial state",
			fmt.Sprintf("ticket create state must be open or deferred, got %q", st))
	}

	seenLabelKeys := make(map[string]bool, len(req.Labels))
	for _, lp := range req.Labels {
		if err := crdt.ValidateLabelKey(lp.Key); err != nil {
			return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid label key", err.Error())
		}
		if IsReservedLabelKey(lp.Key) {
			return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Reserved label key",
				fmt.Sprintf("label key %q uses reserved np- prefix", lp.Key))
		}
		kl := crdt.ASCIILower(lp.Key)
		if seenLabelKeys[kl] {
			return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Duplicate label key",
				fmt.Sprintf("duplicate label key %q (case-insensitive)", lp.Key))
		}
		seenLabelKeys[kl] = true
		if err := crdt.ValidateLabelValue(lp.Value); err != nil {
			return TicketCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid label value", err.Error())
		}
	}

	var idPrefixes []string
	var parentID *string
	if req.Parent != nil {
		pPref, pNorm, err := ParseTicketID(*req.Parent)
		if err != nil {
			return TicketCreateResult{}, err
		}
		idPrefixes = append(idPrefixes, pPref)
		parentID = &pNorm
	}

	var res TicketCreateResult
	err = s.openWrite(ctx, req.Shared, idPrefixes, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		if parentID != nil {
			if err := ValidateParentChange(rm.Reduced.Tickets, rm.ActiveBlockedBy, "", *parentID); err != nil {
				return err
			}
		}

		tid, err := GenerateTicketID(info.Prefix, rm.KnownTicketIDs, s.rng)
		if err != nil {
			return err
		}
		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)

		createOp, err := emitter.emitTicketOp(tid, nil, crdt.OpTicketCreate, crdt.Payload{
			Title:              req.Title,
			Description:        req.Description,
			AcceptanceCriteria: req.AcceptanceCriteria,
			Priority:           pri,
			State:              st,
			Parent:             parentID,
		})
		if err != nil {
			return err
		}
		for _, lp := range req.Labels {
			if _, err := emitter.emitTicketOp(tid, &createOp.OpID, crdt.OpLabelSet, crdt.Payload{
				LabelKey:   lp.Key,
				LabelValue: lp.Value,
			}); err != nil {
				return err
			}
		}

		var token string
		if req.Claim {
			token, err = GenerateClaimToken(s.rng)
			if err != nil {
				return err
			}
		}

		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		if req.Claim {
			cl := ClaimRecord{
				TicketID:    tid,
				TokenDigest: HashClaimToken(tid, token),
				ClaimAuthor: author,
				ClaimedAtMS: nowMS,
			}
			if err := w.PutClaim(cl); err != nil {
				return err
			}
		}

		res = TicketCreateResult{
			TicketID:    tid,
			CreatedAtMS: nowMS,
			Claimed:     req.Claim,
			ClaimToken:  token,
			ClaimAuthor: author,
			ClaimedAtMS: nowMS,
		}
		return nil
	})
	return res, err
}

// TicketShow returns the complete read-model view of one non-deleted ticket (NP-CMD-TICKET-003).
func (s *Service) TicketShow(ctx context.Context, shared SharedOptions, rawTicketID string) (*TicketView, error) {
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return nil, err
	}
	var out *TicketView
	err = s.openRead(ctx, shared, []string{pref}, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		tv, ok := rm.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		out = tv
		return nil
	})
	return out, err
}

// TicketUpdate partially updates scalar fields or parent of a ticket (NP-CMD-TICKET-004..005).
func (s *Service) TicketUpdate(ctx context.Context, req TicketUpdateRequest) (TicketUpdateResult, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return TicketUpdateResult{}, err
	}
	pref, tid, err := ParseTicketID(req.TicketID)
	if err != nil {
		return TicketUpdateResult{}, err
	}

	if req.Title == nil && req.Description == nil && req.AcceptanceCriteria == nil && req.Priority == nil && !req.ParentSet {
		return TicketUpdateResult{}, NewError(CategoryValidationError, "empty_patch", "No fields to update",
			"specify at least one field to update")
	}

	if req.Title != nil {
		if err := crdt.ValidateTitle(*req.Title); err != nil {
			return TicketUpdateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid title", err.Error())
		}
	}
	if req.Description != nil {
		if err := crdt.ValidateAssignables(*req.Description); err != nil {
			return TicketUpdateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid description", err.Error())
		}
	}
	if req.AcceptanceCriteria != nil {
		if err := crdt.ValidateAssignables(*req.AcceptanceCriteria); err != nil {
			return TicketUpdateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid acceptance_criteria", err.Error())
		}
	}
	if req.Priority != nil && !req.Priority.Valid() {
		return TicketUpdateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid priority", fmt.Sprintf("invalid priority %q", *req.Priority))
	}

	idPrefixes := []string{pref}
	var newParent *string
	if req.ParentSet && req.Parent != nil {
		if *req.Parent == "" {
			detail := "parent cannot be empty string; pass null to clear parent"
			if req.Shared.Mode == ModeNitpicking {
				detail = "parent cannot be empty string; use --clear-parent"
			}
			return TicketUpdateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid parent", detail)
		}
		pPref, pNorm, err := ParseTicketID(*req.Parent)
		if err != nil {
			return TicketUpdateResult{}, err
		}
		idPrefixes = append(idPrefixes, pPref)
		newParent = &pNorm
	}

	var res TicketUpdateResult
	err = s.openWrite(ctx, req.Shared, idPrefixes, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		mt, ok := rm.Reduced.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		if req.ParentSet && newParent != nil {
			if err := ValidateParentChange(rm.Reduced.Tickets, rm.ActiveBlockedBy, tid, *newParent); err != nil {
				return err
			}
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)
		var changes []FieldChange

		if req.Title != nil && *req.Title != mt.Title {
			val := *req.Title
			if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.FieldSlots[crdt.FieldTitle], mt.CreateOpID), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldTitle, FieldValue: &val,
			}); err != nil {
				return err
			}
			changes = append(changes, FieldChange{Field: crdt.FieldTitle, Value: val})
		}
		if req.Description != nil && *req.Description != mt.Description {
			val := *req.Description
			if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.FieldSlots[crdt.FieldDescription], mt.CreateOpID), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldDescription, FieldValue: &val,
			}); err != nil {
				return err
			}
			changes = append(changes, FieldChange{Field: crdt.FieldDescription, Value: val, IsNil: val == ""})
		}
		if req.AcceptanceCriteria != nil && *req.AcceptanceCriteria != mt.AcceptanceCriteria {
			val := *req.AcceptanceCriteria
			if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.FieldSlots[crdt.FieldAcceptanceCriteria], mt.CreateOpID), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldAcceptanceCriteria, FieldValue: &val,
			}); err != nil {
				return err
			}
			changes = append(changes, FieldChange{Field: crdt.FieldAcceptanceCriteria, Value: val, IsNil: val == ""})
		}
		if req.Priority != nil && *req.Priority != mt.Priority {
			val := string(*req.Priority)
			if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.FieldSlots[crdt.FieldPriority], mt.CreateOpID), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldPriority, FieldValue: &val,
			}); err != nil {
				return err
			}
			changes = append(changes, FieldChange{Field: crdt.FieldPriority, Value: val})
		}
		if req.ParentSet && !equalStrPtr(newParent, mt.Parent) {
			if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.FieldSlots[crdt.FieldParent], mt.CreateOpID), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: newParent,
			}); err != nil {
				return err
			}
			if newParent == nil {
				changes = append(changes, FieldChange{Field: crdt.FieldParent, Value: "cleared", IsNil: true})
			} else {
				changes = append(changes, FieldChange{Field: crdt.FieldParent, Value: *newParent})
			}
		}

		if len(emitter.ops) > 0 {
			if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
				return err
			}
		}
		res = TicketUpdateResult{TicketID: tid, Changes: changes}
		return nil
	})
	return res, err
}

// TicketDelete permanently deletes a ticket with explicit child handling (NP-CMD-TICKET-006..007).
func (s *Service) TicketDelete(ctx context.Context, req TicketDeleteRequest) (TicketDeleteResult, error) {
	if req.Shared.Mode == ModeNit {
		return TicketDeleteResult{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"ticket delete is not available in nit")
	}
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return TicketDeleteResult{}, err
	}
	pref, tid, err := ParseTicketID(req.TicketID)
	if err != nil {
		return TicketDeleteResult{}, err
	}
	switch req.Children {
	case ChildrenUnset, ChildrenDelete, ChildrenDetach:
	default:
		return TicketDeleteResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --children mode",
			fmt.Sprintf("--children must be delete or detach, got %q", req.Children))
	}

	var res TicketDeleteResult
	err = s.openWrite(ctx, req.Shared, []string{pref}, func(info WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
		tv, ok := rm.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}

		hasChildren := len(tv.Children) > 0
		if hasChildren && req.Children == ChildrenUnset {
			err := NewError(CategoryValidationError, "children_mode_required", "Child handling required",
				fmt.Sprintf("ticket %s has %d child ticket(s); pass --children delete or --children detach", tid, len(tv.Children)))
			err.Hint = "Run with --children delete to delete all descendants, or --children detach to clear their parent link."
			return err
		}

		var clPtr *ClaimRecord
		if cl, claimed := claims[tid]; claimed {
			clPtr = &cl
		}
		if err := AuthorizeClaim(tid, clPtr, req.Token); err != nil {
			return err
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)
		var outcomes []TicketDeleteOutcome
		var claimsToDelete []string
		if clPtr != nil {
			claimsToDelete = append(claimsToDelete, tid)
		}

		if hasChildren && req.Children == ChildrenDelete {
			childrenMap := ComputeChildrenMap(rm.Reduced.Tickets)
			desc := CollectDescendants(tid, childrenMap)
			var claimedDesc []string
			for _, dID := range desc {
				if _, claimed := claims[dID]; claimed {
					claimedDesc = append(claimedDesc, dID)
				}
			}
			if len(claimedDesc) > 0 {
				slices.Sort(claimedDesc)
				cErr := NewError(CategoryClaimConflict, "claimed_descendants_blocking", "Claimed descendants block deletion",
					fmt.Sprintf("cannot delete descendants of %s because claimed descendant(s) exist", tid))
				cErr.Context = &ErrorContext{TicketIDs: claimedDesc}
				return cErr
			}

			outcomes = append(outcomes, TicketDeleteOutcome{TicketID: tid, Outcome: "deleted"})
			for _, dID := range desc {
				dMT := rm.Reduced.Tickets[dID]
				if _, err := emitter.emitTicketOp(dID, slotWinningParent(dMT.StateSlot, dMT.CreateOpID), crdt.OpTicketDelete, crdt.Payload{
					ObservedLeafOps: observedLeafOpsForDelete(dID, dMT, rm.Reduced),
				}); err != nil {
					return err
				}
				outcomes = append(outcomes, TicketDeleteOutcome{TicketID: dID, Outcome: "deleted_descendant"})
			}
			mt := rm.Reduced.Tickets[tid]
			if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.StateSlot, mt.CreateOpID), crdt.OpTicketDelete, crdt.Payload{
				ObservedLeafOps: observedLeafOpsForDelete(tid, mt, rm.Reduced),
			}); err != nil {
				return err
			}
			res = TicketDeleteResult{
				TicketID:       tid,
				ChildrenMode:   ChildrenDelete,
				HadChildren:    true,
				DeletedCount:   1 + len(desc),
				TicketOutcomes: outcomes,
			}
		} else if hasChildren && req.Children == ChildrenDetach {
			outcomes = append(outcomes, TicketDeleteOutcome{TicketID: tid, Outcome: "deleted"})
			for _, cID := range tv.Children {
				cMT := rm.Reduced.Tickets[cID]
				if _, err := emitter.emitTicketOp(cID, slotWinningParent(cMT.FieldSlots[crdt.FieldParent], cMT.CreateOpID), crdt.OpFieldUpdate, crdt.Payload{
					Field: crdt.FieldParent, FieldValue: nil,
				}); err != nil {
					return err
				}
				outcomes = append(outcomes, TicketDeleteOutcome{TicketID: cID, Outcome: "detached"})
			}
			mt := rm.Reduced.Tickets[tid]
			if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.StateSlot, mt.CreateOpID), crdt.OpTicketDelete, crdt.Payload{
				ObservedLeafOps: observedLeafOpsForDelete(tid, mt, rm.Reduced),
			}); err != nil {
				return err
			}
			res = TicketDeleteResult{
				TicketID:       tid,
				ChildrenMode:   ChildrenDetach,
				HadChildren:    true,
				DeletedCount:   1,
				DetachedCount:  len(tv.Children),
				TicketOutcomes: outcomes,
			}
		} else {
			mt := rm.Reduced.Tickets[tid]
			if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.StateSlot, mt.CreateOpID), crdt.OpTicketDelete, crdt.Payload{
				ObservedLeafOps: observedLeafOpsForDelete(tid, mt, rm.Reduced),
			}); err != nil {
				return err
			}
			res = TicketDeleteResult{
				TicketID:       tid,
				ChildrenMode:   req.Children,
				HadChildren:    false,
				DeletedCount:   1,
				TicketOutcomes: []TicketDeleteOutcome{{TicketID: tid, Outcome: "deleted"}},
			}
		}

		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		for _, cid := range claimsToDelete {
			if err := w.DeleteClaim(cid); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// TicketHistory returns the immutable audit history of one non-deleted ticket (NP-CMD-TICKET-008).
func (s *Service) TicketHistory(ctx context.Context, shared SharedOptions, rawTicketID string) ([]crdt.HistoryEntry, error) {
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return nil, err
	}
	var out []crdt.HistoryEntry
	err = s.openRead(ctx, shared, []string{pref}, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		mt, ok := rm.Reduced.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		out = slices.Clone(mt.AuditHistory)
		return nil
	})
	return out, err
}

// TicketProgress returns non-deleted descendant counts by state (NP-CMD-TICKET-009).
func (s *Service) TicketProgress(ctx context.Context, shared SharedOptions, rawTicketID string) (TicketProgressResult, error) {
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return TicketProgressResult{}, err
	}
	var res TicketProgressResult
	err = s.openRead(ctx, shared, []string{pref}, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		if _, ok := rm.Tickets[tid]; !ok {
			return ticketNotFoundErr(tid)
		}
		childrenMap := ComputeChildrenMap(rm.Reduced.Tickets)
		desc := CollectDescendants(tid, childrenMap)
		var openCount, defCount, closedCount int
		for _, dID := range desc {
			switch rm.Tickets[dID].State {
			case crdt.StateOpen:
				openCount++
			case crdt.StateDeferred:
				defCount++
			case crdt.StateClosed:
				closedCount++
			}
		}
		total := len(desc)
		res = TicketProgressResult{
			TicketID:          tid,
			Open:              openCount,
			Deferred:          defCount,
			Closed:            closedCount,
			Total:             total,
			DescendantsClosed: total > 0 && openCount == 0 && defCount == 0,
		}
		return nil
	})
	return res, err
}
