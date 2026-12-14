package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// QueryListRequest holds inputs for query list.
type QueryListRequest struct {
	Shared     SharedOptions
	States     []string
	Labels     []string
	Priorities []string
	Parent     string
	Root       bool
	Claimed    bool
	Unclaimed  bool
	Ready      bool
	NotReady   bool
	CreatedBy  string
	OrderBy    []string
}

// QuerySearchRequest holds inputs for query search.
type QuerySearchRequest struct {
	Shared          SharedOptions
	Query           string
	IncludeComments bool
	States          []string
	Labels          []string
}

// QuerySearchHit is a matched ticket with optional match metadata for display.
type QuerySearchHit struct {
	Ticket        *TicketView
	MatchedAuthor bool
}

// TallyResult holds aggregate workspace counts (NP-CMD-QUERY-005).
type TallyResult struct {
	Total           int
	Open            int
	Deferred        int
	Closed          int
	Ready           int
	Claimed         int
	ReasonsNotReady map[string]int
}

// Ready lists ready leaf tickets (NP-CMD-READY-001).
func (s *Service) Ready(ctx context.Context, shared SharedOptions, labels, orderBy []string) ([]*TicketView, error) {
	return s.QueryList(ctx, QueryListRequest{
		Shared:  shared,
		Labels:  labels,
		Ready:   true,
		OrderBy: orderBy,
	})
}

// QueryList lists tickets matching composable AND filters (NP-CMD-QUERY-001).
func (s *Service) QueryList(ctx context.Context, req QueryListRequest) ([]*TicketView, error) {
	if req.Parent != "" && req.Root {
		return nil, NewError(CategoryValidationError, "invalid_flag_combination", "Conflicting flags",
			"--parent and --root are mutually exclusive")
	}
	if req.Claimed && req.Unclaimed {
		return nil, NewError(CategoryValidationError, "invalid_flag_combination", "Conflicting flags",
			"--claimed and --unclaimed are mutually exclusive")
	}
	if req.Ready && req.NotReady {
		return nil, NewError(CategoryValidationError, "invalid_flag_combination", "Conflicting flags",
			"--ready and --not-ready are mutually exclusive")
	}

	states, err := parseStateSet(req.States)
	if err != nil {
		return nil, err
	}
	filters, err := parseLabelFilters(req.Labels)
	if err != nil {
		return nil, err
	}
	priorities, err := parsePrioritySet(req.Priorities)
	if err != nil {
		return nil, err
	}
	sorts, err := parseSortSpecs(req.OrderBy)
	if err != nil {
		return nil, err
	}

	var createdByLower string
	if req.CreatedBy != "" {
		if err := crdt.ValidateAuthor(req.CreatedBy); err != nil {
			return nil, NewError(CategoryValidationError, "invalid_value", "Invalid --created-by", err.Error())
		}
		createdByLower = crdt.ASCIILower(req.CreatedBy)
	}

	var idPrefixes []string
	var parentID string
	if req.Parent != "" {
		pPref, pNorm, err := ParseTicketID(req.Parent)
		if err != nil {
			return nil, err
		}
		idPrefixes = append(idPrefixes, pPref)
		parentID = pNorm
	}

	var out []*TicketView
	err = s.openRead(ctx, req.Shared, idPrefixes, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if len(states) > 0 && !states[tv.State] {
				continue
			}
			if len(priorities) > 0 && !priorities[tv.Priority] {
				continue
			}
			if req.Parent != "" && (tv.Parent == nil || *tv.Parent != parentID) {
				continue
			}
			if req.Root && tv.Parent != nil {
				continue
			}
			if req.Claimed && !tv.Claimed {
				continue
			}
			if req.Unclaimed && tv.Claimed {
				continue
			}
			if req.Ready && !tv.Ready {
				continue
			}
			if req.NotReady && tv.Ready {
				continue
			}
			if createdByLower != "" && crdt.ASCIILower(tv.Author) != createdByLower {
				continue
			}
			if !matchesLabelFilters(tv, filters) {
				continue
			}
			out = append(out, tv)
		}
		SortTickets(out, sorts)
		return nil
	})
	return out, err
}

// QueryBlocked lists open tickets blocked directly or through an open ancestor (NP-CMD-QUERY-002).
func (s *Service) QueryBlocked(ctx context.Context, shared SharedOptions, labels, orderBy []string) ([]*TicketView, error) {
	filters, err := parseLabelFilters(labels)
	if err != nil {
		return nil, err
	}
	sorts, err := parseSortSpecs(orderBy)
	if err != nil {
		return nil, err
	}

	var out []*TicketView
	err = s.openRead(ctx, shared, nil, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if tv.State != crdt.StateOpen {
				continue
			}
			if !slices.Contains(tv.ReasonsNotReady, "blocked") && !slices.Contains(tv.ReasonsNotReady, "ancestor_blocked") {
				continue
			}
			if !matchesLabelFilters(tv, filters) {
				continue
			}
			out = append(out, tv)
		}
		SortTickets(out, sorts)
		return nil
	})
	return out, err
}

// QueryClosable lists open parent tickets whose non-deleted descendants are all closed (NP-CMD-QUERY-003).
func (s *Service) QueryClosable(ctx context.Context, shared SharedOptions, labels, orderBy []string) ([]*TicketView, error) {
	filters, err := parseLabelFilters(labels)
	if err != nil {
		return nil, err
	}
	sorts, err := parseSortSpecs(orderBy)
	if err != nil {
		return nil, err
	}

	var out []*TicketView
	err = s.openRead(ctx, shared, nil, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if tv.State != crdt.StateOpen || !slices.Contains(tv.ReasonsNotReady, "descendants_closed") {
				continue
			}
			if !matchesLabelFilters(tv, filters) {
				continue
			}
			out = append(out, tv)
		}
		SortTickets(out, sorts)
		return nil
	})
	return out, err
}

// QuerySearch searches non-deleted tickets across text fields and optionally comments (NP-CMD-QUERY-004).
func (s *Service) QuerySearch(ctx context.Context, req QuerySearchRequest) ([]QuerySearchHit, error) {
	if err := validateSearchQuery(req.Query); err != nil {
		return nil, err
	}
	states, err := parseStateSet(req.States)
	if err != nil {
		return nil, err
	}
	filters, err := parseLabelFilters(req.Labels)
	if err != nil {
		return nil, err
	}

	var hits []QuerySearchHit
	err = s.openRead(ctx, req.Shared, nil, func(_ WorkspaceInfo, rm ReadModel, r WorkspaceReader) error {
		matchedIDs, err := r.SearchTickets(req.Query, req.IncludeComments)
		if err != nil {
			return err
		}
		matchedSet := make(map[string]bool, len(matchedIDs))
		for _, id := range matchedIDs {
			matchedSet[id] = true
		}

		qFold := strings.ToLower(req.Query)
		var matchedTickets []*TicketView
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if len(states) > 0 && !states[tv.State] {
				continue
			}
			if !matchesLabelFilters(tv, filters) {
				continue
			}
			if matchedSet[tid] || ticketMatchesQuerySubstring(tv, qFold, req.IncludeComments) {
				matchedTickets = append(matchedTickets, tv)
			}
		}
		SortTickets(matchedTickets, nil)
		hits = make([]QuerySearchHit, len(matchedTickets))
		for i, tv := range matchedTickets {
			hits[i] = QuerySearchHit{
				Ticket:        tv,
				MatchedAuthor: strings.Contains(strings.ToLower(tv.Author), qFold),
			}
		}
		return nil
	})
	return hits, err
}

// QueryTally computes aggregate workspace counts (NP-CMD-QUERY-005).
func (s *Service) QueryTally(ctx context.Context, shared SharedOptions) (TallyResult, error) {
	reasons := map[string]int{
		"claimed":              0,
		"blocked":              0,
		"ancestor_blocked":     0,
		"ancestor_closed":      0,
		"ancestor_deferred":    0,
		"ancestor_missing":     0,
		"ancestor_cycle":       0,
		"descendants_open":     0,
		"descendants_deferred": 0,
		"descendants_closed":   0,
		"deferred":             0,
		"closed":               0,
	}
	var res TallyResult
	res.ReasonsNotReady = reasons

	err := s.openRead(ctx, shared, nil, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		res.Total = len(rm.OrderedIDs)
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			switch tv.State {
			case crdt.StateOpen:
				res.Open++
			case crdt.StateDeferred:
				res.Deferred++
			case crdt.StateClosed:
				res.Closed++
			}
			if tv.Ready {
				res.Ready++
			}
			if tv.Claimed {
				res.Claimed++
			}
			for _, reason := range tv.ReasonsNotReady {
				if _, ok := res.ReasonsNotReady[reason]; ok {
					res.ReasonsNotReady[reason]++
				}
			}
		}
		return nil
	})
	return res, err
}

func validateSearchQuery(q string) error {
	if err := crdt.ValidateAssignables(q); err != nil {
		return NewError(CategoryValidationError, "invalid_value", "Invalid search query", err.Error())
	}
	for _, r := range q {
		if !unicode.Is(unicode.White_Space, r) {
			return nil
		}
	}
	return NewError(CategoryValidationError, "invalid_value", "Invalid search query",
		fmt.Sprintf("search query %q must contain at least one non-whitespace character", q))
}

func ticketMatchesQuerySubstring(tv *TicketView, qFold string, includeComments bool) bool {
	if strings.Contains(strings.ToLower(tv.Title), qFold) ||
		strings.Contains(strings.ToLower(tv.Description), qFold) ||
		strings.Contains(strings.ToLower(tv.AcceptanceCriteria), qFold) ||
		strings.Contains(strings.ToLower(tv.Author), qFold) {
		return true
	}
	if includeComments {
		for _, c := range tv.Comments {
			if strings.Contains(strings.ToLower(c.Body), qFold) ||
				strings.Contains(strings.ToLower(c.Author), qFold) {
				return true
			}
		}
	}
	return false
}
