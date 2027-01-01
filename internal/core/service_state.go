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
	err = s.openWrite(ctx, req.Shared, []string{pref}, func(w WriteSession) error {
		subtree, err := requireSubtree(w, tid)
		if err != nil {
			return err
		}
		if subtree[tid].State == crdt.StateClosed {
			return NewError(CategoryValidationError, "already_closed", "Ticket already closed",
				fmt.Sprintf("ticket %s is already closed", tid))
		}

		claim, err := findClaim(w, tid)
		if err != nil {
			return err
		}
		if claim == nil && req.RetainClaim {
			return NewError(CategoryValidationError, "invalid_retain_claim", "Invalid --retain-claim",
				fmt.Sprintf("ticket %s is not claimed; --retain-claim cannot be used", tid))
		}

		childrenMap := computeStoredChildrenMap(subtree)
		desc := CollectDescendants(tid, childrenMap)
		var targetDesc []string
		for _, dID := range desc {
			if subtree[dID].State != crdt.StateClosed {
				targetDesc = append(targetDesc, dID)
			}
		}

		if !req.Cascade && len(targetDesc) > 0 {
			return NewError(CategoryValidationError, "non_closed_descendants", "Non-closed descendants",
				fmt.Sprintf("ticket %s has %d non-closed descendant(s); pass --cascade to close them", tid, len(targetDesc)))
		}
		if err := AuthorizeClaim(tid, claim, req.Token); err != nil {
			return err
		}
		if req.Cascade && len(targetDesc) > 0 {
			claimedDesc, err := claimedAmong(w, targetDesc)
			if err != nil {
				return err
			}
			if len(claimedDesc) > 0 {
				cErr := NewError(CategoryClaimConflict, "claimed_targets_blocking", "Claimed descendants block close",
					fmt.Sprintf("cannot cascade close %s because %d descendant(s) are claimed", tid, len(claimedDesc)))
				cErr.Context = &ErrorContext{TicketIDs: claimedDesc}
				return cErr
			}
		}

		toClose := append([]string{tid}, targetDesc...)
		slices.Sort(toClose)

		reduced, err := reduceScopedTickets(w, toClose, true)
		if err != nil {
			return err
		}

		emitter := s.newEmitter(w, author)
		var items []StateTransitionItem

		for _, closeID := range toClose {
			mt := reduced.Tickets[closeID]
			oldState := mt.State
			cid, err := emitter.emitClosure(mt, reduced, req.ClosingReason)
			if err != nil {
				return err
			}

			items = append(items, StateTransitionItem{
				TicketID:  closeID,
				OldState:  oldState,
				CommentID: cid,
			})
		}

		if err := emitter.appendTo(w); err != nil {
			return err
		}
		if claim != nil && !req.RetainClaim {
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
	if req.Shared.Mode != ModeNitpicking {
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

	findClosable := func(r ReadSession) ([]*TicketView, error) {
		if err := compiled.ValidateParentExists(r); err != nil {
			return nil, err
		}
		tq := compiled.ToTicketQuery()
		tq.States = []crdt.State{crdt.StateOpen}
		tq.Descendants = PresenceSome
		matched, err := r.QueryTickets(tq)
		if err != nil {
			return nil, err
		}
		if len(matched) == 0 {
			return nil, nil
		}
		views, err := hydrateTicketViews(r, matched, hydrateOptions{
			includeClaims:    true,
			includeReadiness: true,
		})
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(matched))
		for _, st := range matched {
			tv := views[st.TicketID]
			if slices.Contains(tv.ReasonsNotReady, "descendants_closed") {
				ids = append(ids, st.TicketID)
			}
		}
		slices.Sort(ids)
		out := make([]*TicketView, len(ids))
		for i, id := range ids {
			out[i] = views[id]
		}
		return out, nil
	}

	if req.DryRun {
		var res StateCloseCompletedResult
		err = s.openRead(ctx, req.Shared, compiled.IDPrefixes(), func(r ReadSession) error {
			candidates, err := findClosable(r)
			if err != nil {
				return err
			}
			res.DryRun = true
			for _, tv := range candidates {
				outcome := "would_close"
				if tv.Claimed {
					if onClaimed == OnClaimedSkip {
						outcome = "would_skip_claimed"
					} else {
						outcome = "would_fail_claimed"
					}
					res.SkippedClaimedIDs = append(res.SkippedClaimedIDs, tv.TicketID)
				} else {
					res.ClosedIDs = append(res.ClosedIDs, tv.TicketID)
				}
				res.Entries = append(res.Entries, CloseCompletedEntry{
					TicketID: tv.TicketID,
					Outcome:  outcome,
					Claimed:  tv.Claimed,
				})
			}
			return nil
		})
		return res, err
	}

	var res StateCloseCompletedResult
	err = s.openWrite(ctx, req.Shared, compiled.IDPrefixes(), func(w WriteSession) error {
		candidates, err := findClosable(w)
		if err != nil {
			return err
		}
		var claimedIDs []string
		var closingIDs []string
		for _, tv := range candidates {
			if tv.Claimed {
				claimedIDs = append(claimedIDs, tv.TicketID)
			} else {
				closingIDs = append(closingIDs, tv.TicketID)
			}
		}

		if onClaimed == OnClaimedFail && len(claimedIDs) > 0 {
			slices.Sort(claimedIDs)
			cErr := NewError(CategoryClaimConflict, "claimed_targets_blocking", "Claimed candidates block close-completed",
				fmt.Sprintf("%d closable parent ticket(s) are claimed", len(claimedIDs)))
			cErr.Context = &ErrorContext{TicketIDs: claimedIDs}
			return cErr
		}

		var reduced crdt.ReducedState
		if len(closingIDs) > 0 {
			reduced, err = reduceScopedTickets(w, closingIDs, true)
			if err != nil {
				return err
			}
		}

		emitter := s.newEmitter(w, author)

		for _, tv := range candidates {
			tid := tv.TicketID
			if tv.Claimed {
				res.SkippedClaimedIDs = append(res.SkippedClaimedIDs, tid)
				res.Entries = append(res.Entries, CloseCompletedEntry{
					TicketID: tid,
					Outcome:  "skipped_claimed",
					Claimed:  true,
				})
				continue
			}

			mt := reduced.Tickets[tid]
			if _, err := emitter.emitClosure(mt, reduced, reason); err != nil {
				return err
			}

			res.ClosedIDs = append(res.ClosedIDs, tid)
			res.Entries = append(res.Entries, CloseCompletedEntry{
				TicketID: tid,
				Outcome:  "closed",
				Claimed:  false,
			})
		}

		return emitter.appendTo(w)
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
	err = s.openWrite(ctx, req.Shared, []string{pref}, func(w WriteSession) error {
		var subtree map[string]StoredTicket
		if req.Cascade {
			subtree, err = w.LoadSubtrees([]string{tid}, 0)
		} else {
			subtree, err = w.GetTickets([]string{tid})
		}
		if err != nil {
			return err
		}
		st, ok := subtree[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		if st.State == crdt.StateClosed {
			return NewError(CategoryValidationError, "already_closed", "Ticket already closed",
				fmt.Sprintf("ticket %s is closed and cannot be deferred", tid))
		}
		if st.State == crdt.StateDeferred {
			return NewError(CategoryValidationError, "same_state_transition", "Ticket already deferred",
				fmt.Sprintf("ticket %s is already deferred", tid))
		}

		claim, err := findClaim(w, tid)
		if err != nil {
			return err
		}
		if claim == nil && req.RetainClaim {
			return NewError(CategoryValidationError, "invalid_retain_claim", "Invalid --retain-claim",
				fmt.Sprintf("ticket %s is not claimed; --retain-claim cannot be used", tid))
		}
		if err := AuthorizeClaim(tid, claim, req.Token); err != nil {
			return err
		}

		toTransition := []string{tid}
		var skipped []string
		if req.Cascade {
			childrenMap := computeStoredChildrenMap(subtree)
			openDescIDs := collectStateFrontierIDs(tid, crdt.StateOpen, subtree, childrenMap)
			claims, err := w.LoadClaims(openDescIDs)
			if err != nil {
				return err
			}
			desc, claimedDesc, skippedDesc := collectCascadeTargets(tid, crdt.StateOpen, onClaimed, subtree, claims, childrenMap)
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

		reduced, err := reduceScopedTickets(w, toTransition, false)
		if err != nil {
			return err
		}

		emitter := s.newEmitter(w, author)
		for _, id := range toTransition {
			mt := reduced.Tickets[id]
			if _, err := emitter.emitState(mt, crdt.StateDeferred); err != nil {
				return err
			}
		}
		if err := emitter.appendTo(w); err != nil {
			return err
		}
		if claim != nil && !req.RetainClaim {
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
		err = s.openWrite(ctx, req.Shared, compiled.IDPrefixes(), func(w WriteSession) error {
			if err := compiled.ValidateParentExists(w); err != nil {
				return err
			}
			tq := compiled.ToTicketQuery()
			tq.States = []crdt.State{crdt.StateDeferred}
			matched, err := w.QueryTickets(tq)
			if err != nil {
				return err
			}

			matchedIDs := make([]string, len(matched))
			for i, st := range matched {
				matchedIDs[i] = st.TicketID
			}
			slices.Sort(matchedIDs)

			var subtree map[string]StoredTicket
			var childrenMap map[string][]string
			claimCheckIDs := matchedIDs
			if req.Cascade && len(matchedIDs) > 0 {
				subtree, err = w.LoadSubtrees(matchedIDs, 0)
				if err != nil {
					return err
				}
				childrenMap = computeStoredChildrenMap(subtree)
				claimCheckIDs = make([]string, 0, len(subtree))
				for id, st := range subtree {
					if st.State == crdt.StateDeferred {
						claimCheckIDs = append(claimCheckIDs, id)
					}
				}
			}

			claims, err := w.LoadClaims(claimCheckIDs)
			if err != nil {
				return err
			}

			targetSet := make(map[string]bool)
			claimedSet := make(map[string]bool)

			for _, tid := range matchedIDs {
				if _, claimed := claims[tid]; claimed {
					claimedSet[tid] = true
					// Under --on-claimed fail, still collect claimed descendants across state-deferred subtree.
					if onClaimed == OnClaimedFail && req.Cascade {
						_, cDesc, _ := collectCascadeTargets(tid, crdt.StateDeferred, OnClaimedFail, subtree, claims, childrenMap)
						for _, id := range cDesc {
							claimedSet[id] = true
						}
					}
					continue
				}
				targetSet[tid] = true
				if req.Cascade {
					desc, cDesc, sDesc := collectCascadeTargets(tid, crdt.StateDeferred, onClaimed, subtree, claims, childrenMap)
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

			toTransition := sortedKeys(targetSet)
			skipped := sortedKeys(claimedSet)

			if len(toTransition) > 0 {
				reduced, err := reduceScopedTickets(w, toTransition, false)
				if err != nil {
					return err
				}
				emitter := s.newEmitter(w, author)
				for _, id := range toTransition {
					mt := reduced.Tickets[id]
					if _, err := emitter.emitState(mt, crdt.StateOpen); err != nil {
						return err
					}
				}
				if err := emitter.appendTo(w); err != nil {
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
	err = s.openWrite(ctx, req.Shared, []string{pref}, func(w WriteSession) error {
		var subtree map[string]StoredTicket
		if req.Cascade {
			subtree, err = w.LoadSubtrees([]string{tid}, 0)
		} else {
			subtree, err = w.GetTickets([]string{tid})
		}
		if err != nil {
			return err
		}
		st, ok := subtree[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		if st.State == crdt.StateClosed {
			return NewError(CategoryValidationError, "already_closed", "Ticket already closed",
				fmt.Sprintf("ticket %s is closed and cannot be undeferred", tid))
		}
		if st.State == crdt.StateOpen {
			return NewError(CategoryValidationError, "same_state_transition", "Ticket already open",
				fmt.Sprintf("ticket %s is already open", tid))
		}

		claim, err := findClaim(w, tid)
		if err != nil {
			return err
		}
		if claim == nil && req.RetainClaim {
			return NewError(CategoryValidationError, "invalid_retain_claim", "Invalid --retain-claim",
				fmt.Sprintf("ticket %s is not claimed; --retain-claim cannot be used", tid))
		}
		if err := AuthorizeClaim(tid, claim, req.Token); err != nil {
			return err
		}

		toTransition := []string{tid}
		var skipped []string
		if req.Cascade {
			childrenMap := computeStoredChildrenMap(subtree)
			defDescIDs := collectStateFrontierIDs(tid, crdt.StateDeferred, subtree, childrenMap)
			claims, err := w.LoadClaims(defDescIDs)
			if err != nil {
				return err
			}
			desc, claimedDesc, skippedDesc := collectCascadeTargets(tid, crdt.StateDeferred, onClaimed, subtree, claims, childrenMap)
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

		reduced, err := reduceScopedTickets(w, toTransition, false)
		if err != nil {
			return err
		}

		emitter := s.newEmitter(w, author)
		for _, id := range toTransition {
			mt := reduced.Tickets[id]
			if _, err := emitter.emitState(mt, crdt.StateOpen); err != nil {
				return err
			}
		}
		if err := emitter.appendTo(w); err != nil {
			return err
		}
		if claim != nil && !req.RetainClaim {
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

func collectStateFrontierIDs(
	rootID string,
	sourceState crdt.State,
	tickets map[string]StoredTicket,
	childrenMap map[string][]string,
) []string {
	visited := map[string]bool{rootID: true}
	var out []string
	queue := slices.Clone(childrenMap[rootID])
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if visited[cur] {
			continue
		}
		visited[cur] = true
		st, ok := tickets[cur]
		if !ok || st.State != sourceState {
			continue
		}
		out = append(out, cur)
		queue = append(queue, childrenMap[cur]...)
	}
	return out
}

func collectCascadeTargets(
	rootID string,
	sourceState crdt.State,
	onClaimed OnClaimedMode,
	tickets map[string]StoredTicket,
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
		st, ok := tickets[cur]
		if !ok || st.State != sourceState {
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
