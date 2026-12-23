package core

import (
	"context"
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// StateCloseRequest holds inputs for state close.
type StateCloseRequest struct {
	Shared        SharedOptions
	TicketID      string
	ClosingReason string
	Token         OptionalToken
	RetainClaim   bool
	Cascade       bool
}

// StateTransitionItem records a single ticket outcome for state commands.
type StateTransitionItem struct {
	TicketID  string
	OldState  crdt.State
	CommentID string
}

// StateTransitionResult holds the result of state close, defer, or undefer.
type StateTransitionResult struct {
	TransitionedIDs   []string
	SkippedClaimedIDs []string
	Items             []StateTransitionItem
}

// DefaultCloseCompletedReason is the default closing reason recorded in the paired
// comment_add when --reason is omitted on nitpicking state close-completed (NP-CMD-STATE-008).
const DefaultCloseCompletedReason = "Closed because all descendant tickets are closed."

// StateCloseCompletedRequest holds inputs for nitpicking state close-completed.
type StateCloseCompletedRequest struct {
	Shared           SharedOptions
	ClosingReason    string
	ClosingReasonSet bool
	Labels           []string
	Parent           string
	ParentSet        bool
	Ancestors        []string
	Priorities       []string
	Unclaimed        bool
	CreatedBy        string
	CreatedBySet     bool
	OnClaimed        OnClaimedMode
	DryRun           bool
}

// CloseCompletedEntry records one candidate or processed ticket in state close-completed.
type CloseCompletedEntry struct {
	TicketID string
	Outcome  string // "closed" | "skipped_claimed" | "would_close" | "would_fail_claimed" | "would_skip_claimed"
	Claimed  bool
}

// StateCloseCompletedResult holds the result of state close-completed.
type StateCloseCompletedResult struct {
	DryRun            bool
	ClosedIDs         []string
	SkippedClaimedIDs []string
	Entries           []CloseCompletedEntry
}

// StateDeferRequest holds inputs for state defer.
type StateDeferRequest struct {
	Shared       SharedOptions
	TicketID     string
	Token        OptionalToken
	RetainClaim  bool
	Cascade      bool
	OnClaimed    OnClaimedMode
	OnClaimedSet bool
}

// StateUndeferRequest holds inputs for state undefer.
type StateUndeferRequest struct {
	Shared         SharedOptions
	TicketID       string
	TicketIDSet    bool // true when a positional <ticket_id> argument was supplied
	Labels         []string
	Parent         string
	ParentSet      bool
	Ancestors      []string
	Descendants    []string
	Priorities     []string
	Unclaimed      bool
	CreatedBy      string
	CreatedBySet   bool
	Token          OptionalToken
	RetainClaim    bool
	RetainClaimSet bool // true if --retain-claim or --no-retain-claim was explicitly passed
	Cascade        bool
	OnClaimed      OnClaimedMode
	OnClaimedSet   bool
}

// HasBatchFilter reports whether any batch-mode filter selector is set on the request.
func (r StateUndeferRequest) HasBatchFilter() bool {
	return len(r.Labels) > 0 ||
		r.ParentSet || r.Parent != "" ||
		len(r.Ancestors) > 0 ||
		len(r.Descendants) > 0 ||
		len(r.Priorities) > 0 ||
		r.Unclaimed ||
		r.CreatedBySet || r.CreatedBy != ""
}

// StateClose closes an open or deferred ticket (NP-CMD-STATE-007).
func (s *Service) StateClose(ctx context.Context, req StateCloseRequest) (StateTransitionResult, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return StateTransitionResult{}, err
	}
	pref, tid, err := ParseTicketID(req.TicketID)
	if err != nil {
		return StateTransitionResult{}, err
	}
	if err := crdt.ValidateCommentBody(req.ClosingReason); err != nil {
		return StateTransitionResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid closing reason", err.Error())
	}

	var res StateTransitionResult
	err = s.openWrite(ctx, req.Shared, []string{pref}, func(info WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
		tv, ok := rm.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		if tv.State == crdt.StateClosed {
			return NewError(CategoryValidationError, "already_closed", "Ticket already closed",
				fmt.Sprintf("ticket %s is already closed", tid))
		}

		var clPtr *ClaimRecord
		if cl, claimed := claims[tid]; claimed {
			clPtr = &cl
		}
		if clPtr == nil && req.RetainClaim {
			return NewError(CategoryValidationError, "invalid_retain_claim", "Invalid --retain-claim",
				fmt.Sprintf("ticket %s is not claimed; --retain-claim cannot be used", tid))
		}

		childrenMap := ComputeChildrenMap(rm.Reduced.Tickets)
		desc := CollectDescendants(tid, childrenMap)
		var targetDesc []string
		for _, dID := range desc {
			if rm.Tickets[dID].State != crdt.StateClosed {
				targetDesc = append(targetDesc, dID)
			}
		}

		if !req.Cascade && len(targetDesc) > 0 {
			return NewError(CategoryValidationError, "non_closed_descendants", "Non-closed descendants",
				fmt.Sprintf("ticket %s has %d non-closed descendant(s); pass --cascade to close them", tid, len(targetDesc)))
		}
		if err := AuthorizeClaim(tid, clPtr, req.Token); err != nil {
			return err
		}
		if req.Cascade && len(targetDesc) > 0 {
			var claimedDesc []string
			for _, dID := range targetDesc {
				if _, claimed := claims[dID]; claimed {
					claimedDesc = append(claimedDesc, dID)
				}
			}
			if len(claimedDesc) > 0 {
				slices.Sort(claimedDesc)
				cErr := NewError(CategoryClaimConflict, "claimed_targets_blocking", "Claimed descendants block close",
					fmt.Sprintf("cannot cascade close %s because %d descendant(s) are claimed", tid, len(claimedDesc)))
				cErr.Context = &ErrorContext{TicketIDs: claimedDesc}
				return cErr
			}
		}

		toClose := append([]string{tid}, targetDesc...)
		slices.Sort(toClose)

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)
		var items []StateTransitionItem

		for _, closeID := range toClose {
			mt := rm.Reduced.Tickets[closeID]
			oldState := mt.State
			stateOp, err := emitter.emitTicketOp(closeID, slotWinningParent(mt.StateSlot, mt.CreateOpID), crdt.OpStateSet, crdt.Payload{
				State: crdt.StateClosed,
			})
			if err != nil {
				return err
			}

			existingCIDs := make(map[string]bool, len(mt.Comments))
			for _, c := range mt.Comments {
				existingCIDs[c.CommentID] = true
			}
			cid, err := GenerateCommentID(closeID, existingCIDs, s.rng)
			if err != nil {
				return err
			}
			priorStateOp := ""
			if mt.StateSlot.WinningEnd != nil {
				priorStateOp = mt.StateSlot.WinningEnd.OpID
			}
			obsSlotOps := observedSlotOpsWithOverride(closeID, mt, rm.Reduced, priorStateOp, stateOp.OpID)

			if _, err := emitter.emitTicketOp(closeID, &mt.CreateOpID, crdt.OpCommentAdd, crdt.Payload{
				CommentID:       cid,
				CommentBody:     req.ClosingReason,
				ObservedSlotOps: obsSlotOps,
			}); err != nil {
				return err
			}

			items = append(items, StateTransitionItem{
				TicketID:  closeID,
				OldState:  oldState,
				CommentID: cid,
			})
		}

		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		if clPtr != nil && !req.RetainClaim {
			if err := w.DeleteClaim(tid); err != nil {
				return err
			}
		}

		res = StateTransitionResult{
			TransitionedIDs:   toClose,
			SkippedClaimedIDs: []string{},
			Items:             items,
		}
		return nil
	})
	return res, err
}

// StateCloseCompleted batch-closes open parents whose descendants are all closed (NP-CMD-STATE-008..009).
func (s *Service) StateCloseCompleted(ctx context.Context, req StateCloseCompletedRequest) (StateCloseCompletedResult, error) {
	if req.Shared.Mode == ModeNit {
		return StateCloseCompletedResult{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"state close-completed is not available in nit")
	}
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return StateCloseCompletedResult{}, err
	}
	reason := req.ClosingReason
	if !req.ClosingReasonSet && reason == "" {
		reason = DefaultCloseCompletedReason
	}
	if err := crdt.ValidateCommentBody(reason); err != nil {
		return StateCloseCompletedResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid closing reason", err.Error())
	}
	compiled, err := CompileTicketFilter(TicketFilter{
		Labels:       req.Labels,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Priorities:   req.Priorities,
		Unclaimed:    req.Unclaimed,
		CreatedBy:    req.CreatedBy,
		CreatedBySet: req.CreatedBySet,
	})
	if err != nil {
		return StateCloseCompletedResult{}, err
	}
	onClaimed := req.OnClaimed
	if onClaimed == "" {
		onClaimed = OnClaimedFail
	}
	if onClaimed != OnClaimedFail && onClaimed != OnClaimedSkip {
		return StateCloseCompletedResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --on-claimed",
			fmt.Sprintf("--on-claimed must be fail or skip, got %q", onClaimed))
	}

	if req.DryRun {
		var res StateCloseCompletedResult
		err = s.openRead(ctx, req.Shared, compiled.IDPrefixes(), func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
			if err := compiled.ValidateAgainstReadModel(rm); err != nil {
				return err
			}
			res.DryRun = true
			for _, tid := range rm.OrderedIDs {
				tv := rm.Tickets[tid]
				if tv.State != crdt.StateOpen || !slices.Contains(tv.ReasonsNotReady, "descendants_closed") {
					continue
				}
				if !compiled.Matches(tv, rm) {
					continue
				}
				outcome := "would_close"
				if tv.Claimed {
					if onClaimed == OnClaimedSkip {
						outcome = "would_skip_claimed"
					} else {
						outcome = "would_fail_claimed"
					}
					res.SkippedClaimedIDs = append(res.SkippedClaimedIDs, tid)
				} else {
					res.ClosedIDs = append(res.ClosedIDs, tid)
				}
				res.Entries = append(res.Entries, CloseCompletedEntry{
					TicketID: tid,
					Outcome:  outcome,
					Claimed:  tv.Claimed,
				})
			}
			return nil
		})
		return res, err
	}

	var res StateCloseCompletedResult
	err = s.openWrite(ctx, req.Shared, compiled.IDPrefixes(), func(info WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
		if err := compiled.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
		var candidates []string
		var claimedIDs []string
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if tv.State != crdt.StateOpen || !slices.Contains(tv.ReasonsNotReady, "descendants_closed") {
				continue
			}
			if !compiled.Matches(tv, rm) {
				continue
			}
			candidates = append(candidates, tid)
			if _, claimed := claims[tid]; claimed {
				claimedIDs = append(claimedIDs, tid)
			}
		}

		if onClaimed == OnClaimedFail && len(claimedIDs) > 0 {
			slices.Sort(claimedIDs)
			cErr := NewError(CategoryClaimConflict, "claimed_targets_blocking", "Claimed candidates block close-completed",
				fmt.Sprintf("%d closable parent ticket(s) are claimed", len(claimedIDs)))
			cErr.Context = &ErrorContext{TicketIDs: claimedIDs}
			return cErr
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)

		for _, tid := range candidates {
			if _, claimed := claims[tid]; claimed {
				res.SkippedClaimedIDs = append(res.SkippedClaimedIDs, tid)
				res.Entries = append(res.Entries, CloseCompletedEntry{
					TicketID: tid,
					Outcome:  "skipped_claimed",
					Claimed:  true,
				})
				continue
			}

			mt := rm.Reduced.Tickets[tid]
			stateOp, err := emitter.emitTicketOp(tid, slotWinningParent(mt.StateSlot, mt.CreateOpID), crdt.OpStateSet, crdt.Payload{
				State: crdt.StateClosed,
			})
			if err != nil {
				return err
			}
			existingCIDs := make(map[string]bool, len(mt.Comments))
			for _, c := range mt.Comments {
				existingCIDs[c.CommentID] = true
			}
			cid, err := GenerateCommentID(tid, existingCIDs, s.rng)
			if err != nil {
				return err
			}
			priorStateOp := ""
			if mt.StateSlot.WinningEnd != nil {
				priorStateOp = mt.StateSlot.WinningEnd.OpID
			}
			obsSlotOps := observedSlotOpsWithOverride(tid, mt, rm.Reduced, priorStateOp, stateOp.OpID)

			if _, err := emitter.emitTicketOp(tid, &mt.CreateOpID, crdt.OpCommentAdd, crdt.Payload{
				CommentID:       cid,
				CommentBody:     reason,
				ObservedSlotOps: obsSlotOps,
			}); err != nil {
				return err
			}

			res.ClosedIDs = append(res.ClosedIDs, tid)
			res.Entries = append(res.Entries, CloseCompletedEntry{
				TicketID: tid,
				Outcome:  "closed",
				Claimed:  false,
			})
		}

		if len(emitter.ops) > 0 {
			if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// StateDefer transitions an open ticket (and optionally open descendants) to deferred (NP-CMD-STATE-010).
func (s *Service) StateDefer(ctx context.Context, req StateDeferRequest) (StateTransitionResult, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return StateTransitionResult{}, err
	}
	pref, tid, err := ParseTicketID(req.TicketID)
	if err != nil {
		return StateTransitionResult{}, err
	}
	onClaimed := req.OnClaimed
	if onClaimed == "" {
		onClaimed = OnClaimedFail
	}
	if onClaimed != OnClaimedFail && onClaimed != OnClaimedSkip {
		return StateTransitionResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --on-claimed",
			fmt.Sprintf("--on-claimed must be fail or skip, got %q", onClaimed))
	}
	if req.OnClaimedSet && !req.Cascade {
		return StateTransitionResult{}, NewError(CategoryValidationError, "invalid_flag_combination", "Invalid flag combination",
			"--on-claimed requires --cascade on state defer")
	}

	var res StateTransitionResult
	err = s.openWrite(ctx, req.Shared, []string{pref}, func(info WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
		tv, ok := rm.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		if tv.State == crdt.StateClosed {
			return NewError(CategoryValidationError, "already_closed", "Ticket already closed",
				fmt.Sprintf("ticket %s is closed and cannot be deferred", tid))
		}
		if tv.State == crdt.StateDeferred {
			return NewError(CategoryValidationError, "same_state_transition", "Ticket already deferred",
				fmt.Sprintf("ticket %s is already deferred", tid))
		}

		var clPtr *ClaimRecord
		if cl, claimed := claims[tid]; claimed {
			clPtr = &cl
		}
		if clPtr == nil && req.RetainClaim {
			return NewError(CategoryValidationError, "invalid_retain_claim", "Invalid --retain-claim",
				fmt.Sprintf("ticket %s is not claimed; --retain-claim cannot be used", tid))
		}
		if err := AuthorizeClaim(tid, clPtr, req.Token); err != nil {
			return err
		}

		toTransition := []string{tid}
		var skipped []string
		if req.Cascade {
			childrenMap := ComputeChildrenMap(rm.Reduced.Tickets)
			desc, claimedDesc, skippedDesc := collectCascadeTargets(tid, crdt.StateOpen, onClaimed, rm.Tickets, claims, childrenMap)
			if onClaimed == OnClaimedFail && len(claimedDesc) > 0 {
				slices.Sort(claimedDesc)
				cErr := NewError(CategoryClaimConflict, "claimed_targets_blocking", "Claimed descendants block defer",
					fmt.Sprintf("cannot cascade defer %s because %d open descendant(s) are claimed", tid, len(claimedDesc)))
				cErr.Context = &ErrorContext{TicketIDs: claimedDesc}
				return cErr
			}
			toTransition = append(toTransition, desc...)
			skipped = skippedDesc
		}
		slices.Sort(toTransition)
		slices.Sort(skipped)
		if skipped == nil {
			skipped = []string{}
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)
		for _, id := range toTransition {
			mt := rm.Reduced.Tickets[id]
			if _, err := emitter.emitTicketOp(id, slotWinningParent(mt.StateSlot, mt.CreateOpID), crdt.OpStateSet, crdt.Payload{
				State: crdt.StateDeferred,
			}); err != nil {
				return err
			}
		}
		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		if clPtr != nil && !req.RetainClaim {
			if err := w.DeleteClaim(tid); err != nil {
				return err
			}
		}

		res = StateTransitionResult{
			TransitionedIDs:   toTransition,
			SkippedClaimedIDs: skipped,
		}
		return nil
	})
	return res, err
}

// StateUndefer transitions deferred ticket(s) to open (NP-CMD-STATE-011).
func (s *Service) StateUndefer(ctx context.Context, req StateUndeferRequest) (StateTransitionResult, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return StateTransitionResult{}, err
	}

	hasTicket := req.TicketIDSet || req.TicketID != ""
	hasBatch := req.HasBatchFilter()
	if hasTicket == hasBatch {
		return StateTransitionResult{}, NewError(CategoryValidationError, "invalid_flag_combination", "Invalid arguments",
			"specify either <ticket_id> or at least one batch filter, but not both")
	}

	onClaimed := req.OnClaimed
	if onClaimed == "" {
		onClaimed = OnClaimedFail
	}
	if onClaimed != OnClaimedFail && onClaimed != OnClaimedSkip {
		return StateTransitionResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --on-claimed",
			fmt.Sprintf("--on-claimed must be fail or skip, got %q", onClaimed))
	}

	// Batch mode.
	if hasBatch {
		if req.Token.Present {
			return StateTransitionResult{}, NewError(CategoryValidationError, "invalid_flag_combination", "Invalid --claim-token",
				"--claim-token is not supported in batch mode")
		}
		if req.RetainClaimSet || req.RetainClaim {
			return StateTransitionResult{}, NewError(CategoryValidationError, "invalid_flag_combination", "Invalid --retain-claim",
				"--retain-claim and --no-retain-claim are not supported in batch mode")
		}
		compiled, err := CompileTicketFilter(TicketFilter{
			Labels:       req.Labels,
			Parent:       req.Parent,
			ParentSet:    req.ParentSet,
			Ancestors:    req.Ancestors,
			Descendants:  req.Descendants,
			Priorities:   req.Priorities,
			Unclaimed:    req.Unclaimed,
			CreatedBy:    req.CreatedBy,
			CreatedBySet: req.CreatedBySet,
		})
		if err != nil {
			return StateTransitionResult{}, err
		}

		var res StateTransitionResult
		err = s.openWrite(ctx, req.Shared, compiled.IDPrefixes(), func(info WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
			if err := compiled.ValidateAgainstReadModel(rm); err != nil {
				return err
			}
			childrenMap := ComputeChildrenMap(rm.Reduced.Tickets)
			targetSet := make(map[string]bool)
			claimedSet := make(map[string]bool)

			for _, tid := range rm.OrderedIDs {
				tv := rm.Tickets[tid]
				if tv.State != crdt.StateDeferred || !compiled.Matches(tv, rm) {
					continue
				}
				if _, claimed := claims[tid]; claimed {
					claimedSet[tid] = true
					// Under --on-claimed fail, still collect claimed descendants across state-deferred subtree.
					if onClaimed == OnClaimedFail && req.Cascade {
						_, cDesc, _ := collectCascadeTargets(tid, crdt.StateDeferred, OnClaimedFail, rm.Tickets, claims, childrenMap)
						for _, id := range cDesc {
							claimedSet[id] = true
						}
					}
					continue
				}
				targetSet[tid] = true
				if req.Cascade {
					desc, cDesc, sDesc := collectCascadeTargets(tid, crdt.StateDeferred, onClaimed, rm.Tickets, claims, childrenMap)
					for _, id := range desc {
						targetSet[id] = true
					}
					for _, id := range cDesc {
						claimedSet[id] = true
					}
					for _, id := range sDesc {
						claimedSet[id] = true
					}
				}
			}

			if onClaimed == OnClaimedFail && len(claimedSet) > 0 {
				claimedIDs := sortedKeys(claimedSet)
				cErr := NewError(CategoryClaimConflict, "claimed_targets_blocking", "Claimed tickets block undefer",
					fmt.Sprintf("%d targeted deferred ticket(s) are claimed", len(claimedIDs)))
				cErr.Context = &ErrorContext{TicketIDs: claimedIDs}
				return cErr
			}

			// A directly label-matched unclaimed ticket might also have been seen as a skipped child? No,
			// only claimed tickets are in claimedSet.
			toTransition := sortedKeys(targetSet)
			skipped := sortedKeys(claimedSet)

			nowMS := s.clock.NowUTC().UTC().UnixMilli()
			emitter := newOpEmitter(info, author, nowMS, s.rng)
			for _, id := range toTransition {
				mt := rm.Reduced.Tickets[id]
				if _, err := emitter.emitTicketOp(id, slotWinningParent(mt.StateSlot, mt.CreateOpID), crdt.OpStateSet, crdt.Payload{
					State: crdt.StateOpen,
				}); err != nil {
					return err
				}
			}
			if len(emitter.ops) > 0 {
				if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
					return err
				}
			}
			res = StateTransitionResult{
				TransitionedIDs:   toTransition,
				SkippedClaimedIDs: skipped,
			}
			return nil
		})
		return res, err
	}

	// Single-ticket mode.
	pref, tid, err := ParseTicketID(req.TicketID)
	if err != nil {
		return StateTransitionResult{}, err
	}
	if req.OnClaimedSet && !req.Cascade {
		return StateTransitionResult{}, NewError(CategoryValidationError, "invalid_flag_combination", "Invalid flag combination",
			"--on-claimed requires --cascade on single-ticket state undefer")
	}

	var res StateTransitionResult
	err = s.openWrite(ctx, req.Shared, []string{pref}, func(info WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
		tv, ok := rm.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		if tv.State == crdt.StateClosed {
			return NewError(CategoryValidationError, "already_closed", "Ticket already closed",
				fmt.Sprintf("ticket %s is closed and cannot be undeferred", tid))
		}
		if tv.State == crdt.StateOpen {
			return NewError(CategoryValidationError, "same_state_transition", "Ticket already open",
				fmt.Sprintf("ticket %s is already open", tid))
		}

		var clPtr *ClaimRecord
		if cl, claimed := claims[tid]; claimed {
			clPtr = &cl
		}
		if clPtr == nil && req.RetainClaim {
			return NewError(CategoryValidationError, "invalid_retain_claim", "Invalid --retain-claim",
				fmt.Sprintf("ticket %s is not claimed; --retain-claim cannot be used", tid))
		}
		if err := AuthorizeClaim(tid, clPtr, req.Token); err != nil {
			return err
		}

		toTransition := []string{tid}
		var skipped []string
		if req.Cascade {
			childrenMap := ComputeChildrenMap(rm.Reduced.Tickets)
			desc, claimedDesc, skippedDesc := collectCascadeTargets(tid, crdt.StateDeferred, onClaimed, rm.Tickets, claims, childrenMap)
			if onClaimed == OnClaimedFail && len(claimedDesc) > 0 {
				slices.Sort(claimedDesc)
				cErr := NewError(CategoryClaimConflict, "claimed_targets_blocking", "Claimed descendants block undefer",
					fmt.Sprintf("cannot cascade undefer %s because %d deferred descendant(s) are claimed", tid, len(claimedDesc)))
				cErr.Context = &ErrorContext{TicketIDs: claimedDesc}
				return cErr
			}
			toTransition = append(toTransition, desc...)
			skipped = skippedDesc
		}
		slices.Sort(toTransition)
		slices.Sort(skipped)
		if skipped == nil {
			skipped = []string{}
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)
		for _, id := range toTransition {
			mt := rm.Reduced.Tickets[id]
			if _, err := emitter.emitTicketOp(id, slotWinningParent(mt.StateSlot, mt.CreateOpID), crdt.OpStateSet, crdt.Payload{
				State: crdt.StateOpen,
			}); err != nil {
				return err
			}
		}
		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		if clPtr != nil && !req.RetainClaim {
			if err := w.DeleteClaim(tid); err != nil {
				return err
			}
		}

		res = StateTransitionResult{
			TransitionedIDs:   toTransition,
			SkippedClaimedIDs: skipped,
		}
		return nil
	})
	return res, err
}

func collectCascadeTargets(
	rootID string,
	sourceState crdt.State,
	onClaimed OnClaimedMode,
	tickets map[string]*TicketView,
	claims map[string]ClaimRecord,
	childrenMap map[string][]string,
) (transitioned, failClaimed, skippedClaimed []string) {
	visited := map[string]bool{rootID: true}
	queue := slices.Clone(childrenMap[rootID])
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if visited[cur] {
			continue
		}
		visited[cur] = true
		tv := tickets[cur]
		if tv == nil || tv.State != sourceState {
			continue // Stop descent at any child whose state != sourceState.
		}
		if _, claimed := claims[cur]; claimed {
			if onClaimed == OnClaimedFail {
				failClaimed = append(failClaimed, cur)
				queue = append(queue, childrenMap[cur]...)
			} else {
				skippedClaimed = append(skippedClaimed, cur)
				// Stop descent beneath skipped claimed descendant.
			}
			continue
		}
		transitioned = append(transitioned, cur)
		queue = append(queue, childrenMap[cur]...)
	}
	return transitioned, failClaimed, skippedClaimed
}
