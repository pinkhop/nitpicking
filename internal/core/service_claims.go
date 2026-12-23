package core

import (
	"context"
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// ClaimListRequest holds inputs for claim list (NP-CMD-CLAIM-001).
type ClaimListRequest struct {
	Shared       SharedOptions
	States       []string
	Labels       []string
	Priorities   []string
	Parent       string
	ParentSet    bool
	Ancestors    []string
	Descendants  []string
	Ready        bool
	NotReady     bool
	CreatedBy    string
	CreatedBySet bool
	OrderBy      []string
}

// ClaimAcquireRequest holds inputs for claim acquire (NP-CMD-CLAIM-002).
type ClaimAcquireRequest struct {
	Shared       SharedOptions
	TicketID     string
	States       []string
	Labels       []string
	Priorities   []string
	Parent       string
	ParentSet    bool
	Ancestors    []string
	Descendants  []string
	Ready        bool
	NotReady     bool
	CreatedBy    string
	CreatedBySet bool
}

// ClaimReceipt is returned by claim acquire and claim next (contains one-time secret ClaimToken).
type ClaimReceipt struct {
	TicketID    string
	ClaimToken  string
	ClaimAuthor string
	ClaimedAtMS int64
}

// ClaimNextRequest holds inputs for claim next (NP-CMD-CLAIM-003).
type ClaimNextRequest struct {
	Shared       SharedOptions
	Labels       []string
	Parent       string
	ParentSet    bool
	Ancestors    []string
	Priorities   []string
	CreatedBy    string
	CreatedBySet bool
}

// ClaimBreakResult is returned by nitpicking claim break.
type ClaimBreakResult struct {
	TicketID    string
	WasClaimed  bool
	ClaimAuthor string
	ClaimedAtMS int64
}

// ClaimList lists active local claims without exposing tokens (NP-CMD-CLAIM-001).
func (s *Service) ClaimList(ctx context.Context, req ClaimListRequest) ([]*TicketView, error) {
	filter, err := CompileTicketFilter(TicketFilter{
		States:       req.States,
		Labels:       req.Labels,
		Priorities:   req.Priorities,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Descendants:  req.Descendants,
		Ready:        req.Ready,
		NotReady:     req.NotReady,
		CreatedBy:    req.CreatedBy,
		CreatedBySet: req.CreatedBySet,
	})
	if err != nil {
		return nil, err
	}
	sorts, err := parseSortSpecs(req.OrderBy)
	if err != nil {
		return nil, err
	}

	var out []*TicketView
	err = s.openRead(ctx, req.Shared, filter.IDPrefixes(), func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		if err := filter.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if !tv.Claimed || !filter.Matches(tv, rm) {
				continue
			}
			out = append(out, tv)
		}
		SortTickets(out, sorts)
		return nil
	})
	return out, err
}

// ClaimAcquire acquires an exclusive local claim on a specific ticket (NP-CMD-CLAIM-002).
func (s *Service) ClaimAcquire(ctx context.Context, req ClaimAcquireRequest) (ClaimReceipt, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return ClaimReceipt{}, err
	}
	pref, tid, err := ParseTicketID(req.TicketID)
	if err != nil {
		return ClaimReceipt{}, err
	}
	filter, err := CompileTicketFilter(TicketFilter{
		States:       req.States,
		Labels:       req.Labels,
		Priorities:   req.Priorities,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Descendants:  req.Descendants,
		Ready:        req.Ready,
		NotReady:     req.NotReady,
		CreatedBy:    req.CreatedBy,
		CreatedBySet: req.CreatedBySet,
	})
	if err != nil {
		return ClaimReceipt{}, err
	}

	prefixes := append([]string{pref}, filter.IDPrefixes()...)

	var res ClaimReceipt
	err = s.openWrite(ctx, req.Shared, prefixes, func(_ WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
		tv, ok := rm.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		if err := filter.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
		if !filter.Matches(tv, rm) {
			return NewError(CategoryValidationError, "guardrail_mismatch", "Ticket does not match guardrail filters",
				fmt.Sprintf("ticket %s does not match all supplied guardrail filters", tid))
		}
		if existing, claimed := claims[tid]; claimed {
			cErr := NewError(CategoryClaimConflict, "already_claimed", "Ticket already claimed",
				fmt.Sprintf("ticket %s is already claimed by %s", tid, existing.ClaimAuthor))
			cErr.Context = &ErrorContext{
				TicketID:    tid,
				ClaimAuthor: existing.ClaimAuthor,
				ClaimedAtMS: new(existing.ClaimedAtMS),
			}
			return cErr
		}

		token, err := GenerateClaimToken(s.rng)
		if err != nil {
			return err
		}
		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		cl := ClaimRecord{
			TicketID:    tid,
			TokenDigest: HashClaimToken(tid, token),
			ClaimAuthor: author,
			ClaimedAtMS: nowMS,
		}
		if err := w.PutClaim(cl); err != nil {
			return err
		}
		res = ClaimReceipt{
			TicketID:    tid,
			ClaimToken:  token,
			ClaimAuthor: author,
			ClaimedAtMS: nowMS,
		}
		return nil
	})
	return res, err
}

// ClaimNext atomically claims the first ready leaf ticket in default order (NP-CMD-CLAIM-003).
func (s *Service) ClaimNext(ctx context.Context, req ClaimNextRequest) (ClaimReceipt, error) {
	author, err := requireAuthor(req.Shared)
	if err != nil {
		return ClaimReceipt{}, err
	}
	filter, err := CompileTicketFilter(TicketFilter{
		Labels:       req.Labels,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Priorities:   req.Priorities,
		CreatedBy:    req.CreatedBy,
		CreatedBySet: req.CreatedBySet,
	})
	if err != nil {
		return ClaimReceipt{}, err
	}

	var res ClaimReceipt
	err = s.openWrite(ctx, req.Shared, filter.IDPrefixes(), func(_ WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		if err := filter.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
		var candidates []*TicketView
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if tv.Ready && filter.Matches(tv, rm) {
				candidates = append(candidates, tv)
			}
		}
		if len(candidates) == 0 {
			return NewError(CategoryNoReadyTicket, "no_ready_ticket", "No ready ticket",
				"zero matching ready leaf tickets in workspace")
		}
		slices.SortStableFunc(candidates, CompareTicketsDefault)
		target := candidates[0]

		token, err := GenerateClaimToken(s.rng)
		if err != nil {
			return err
		}
		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		cl := ClaimRecord{
			TicketID:    target.TicketID,
			TokenDigest: HashClaimToken(target.TicketID, token),
			ClaimAuthor: author,
			ClaimedAtMS: nowMS,
		}
		if err := w.PutClaim(cl); err != nil {
			return err
		}
		res = ClaimReceipt{
			TicketID:    target.TicketID,
			ClaimToken:  token,
			ClaimAuthor: author,
			ClaimedAtMS: nowMS,
		}
		return nil
	})
	return res, err
}

// ClaimRelease releases an active local claim using its claim_token (NP-CMD-CLAIM-004).
func (s *Service) ClaimRelease(ctx context.Context, shared SharedOptions, rawTicketID string, token OptionalToken) (string, error) {
	if !token.Present {
		return "", NewError(CategoryValidationError, "missing_claim_token", "Missing --claim-token",
			"--claim-token is required for claim release")
	}
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return "", err
	}

	err = s.openWrite(ctx, shared, []string{pref}, func(_ WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
		if _, ok := rm.Tickets[tid]; !ok {
			return ticketNotFoundErr(tid)
		}
		var clPtr *ClaimRecord
		if cl, claimed := claims[tid]; claimed {
			clPtr = &cl
		}
		if err := AuthorizeClaim(tid, clPtr, token); err != nil {
			return err
		}
		return w.DeleteClaim(tid)
	})
	return tid, err
}

// ClaimBreak force-releases a stuck local claim without a token (NP-CMD-CLAIM-005).
func (s *Service) ClaimBreak(ctx context.Context, shared SharedOptions, rawTicketID string) (ClaimBreakResult, error) {
	if shared.Mode == ModeNit {
		return ClaimBreakResult{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"claim break is not available in nit")
	}
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return ClaimBreakResult{}, err
	}

	var res ClaimBreakResult
	err = s.openWrite(ctx, shared, []string{pref}, func(_ WorkspaceInfo, rm ReadModel, claims map[string]ClaimRecord, w WorkspaceWriter) error {
		if _, ok := rm.Tickets[tid]; !ok {
			return ticketNotFoundErr(tid)
		}
		cl, claimed := claims[tid]
		if !claimed {
			res = ClaimBreakResult{TicketID: tid, WasClaimed: false}
			return nil
		}
		if err := w.DeleteClaim(tid); err != nil {
			return err
		}
		res = ClaimBreakResult{
			TicketID:    tid,
			WasClaimed:  true,
			ClaimAuthor: cl.ClaimAuthor,
			ClaimedAtMS: cl.ClaimedAtMS,
		}
		return nil
	})
	return res, err
}

func parseStateSet(raws []string) (map[crdt.State]bool, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	out := make(map[crdt.State]bool, len(raws))
	for _, r := range raws {
		st := crdt.State(r)
		if !st.Valid() {
			return nil, NewError(CategoryValidationError, "invalid_value", "Invalid state",
				fmt.Sprintf("state %q must be open, deferred, or closed", r))
		}
		out[st] = true
	}
	return out, nil
}

func parsePrioritySet(raws []string) (map[crdt.Priority]bool, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	out := make(map[crdt.Priority]bool, len(raws))
	for _, r := range raws {
		p, err := ParsePriority(r)
		if err != nil {
			return nil, err
		}
		out[p] = true
	}
	return out, nil
}
