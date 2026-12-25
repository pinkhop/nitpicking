package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// ReadyRequest holds inputs for ready (NP-CMD-READY-001).
type ReadyRequest struct {
	Shared       SharedOptions
	Labels       []string
	Parent       string
	ParentSet    bool
	Ancestors    []string
	Priorities   []string
	CreatedBy    string
	CreatedBySet bool
	OrderBy      []string
}

// QueryListRequest holds inputs for query list (NP-CMD-QUERY-001).
type QueryListRequest struct {
	Shared       SharedOptions
	States       []string
	Labels       []string
	Priorities   []string
	Parent       string
	ParentSet    bool
	Ancestors    []string
	Descendants  []string
	Root         bool
	Claimed      bool
	Unclaimed    bool
	Ready        bool
	NotReady     bool
	CreatedBy    string
	CreatedBySet bool
	OrderBy      []string
}

// QueryBlockedRequest holds inputs for query blocked (NP-CMD-QUERY-002).
type QueryBlockedRequest struct {
	Shared       SharedOptions
	Labels       []string
	Parent       string
	ParentSet    bool
	Ancestors    []string
	Descendants  []string
	Priorities   []string
	Claimed      bool
	Unclaimed    bool
	CreatedBy    string
	CreatedBySet bool
	OrderBy      []string
}

// QueryClosableRequest holds inputs for query closable (NP-CMD-QUERY-003).
type QueryClosableRequest struct {
	Shared       SharedOptions
	Labels       []string
	Parent       string
	ParentSet    bool
	Ancestors    []string
	Priorities   []string
	Claimed      bool
	Unclaimed    bool
	CreatedBy    string
	CreatedBySet bool
	OrderBy      []string
}

// QuerySearchRequest holds inputs for query search (NP-CMD-QUERY-004).
type QuerySearchRequest struct {
	Shared          SharedOptions
	Query           string
	IncludeComments bool
	States          []string
	Labels          []string
	Priorities      []string
	Parent          string
	ParentSet       bool
	Ancestors       []string
	Descendants     []string
	Claimed         bool
	Unclaimed       bool
	Ready           bool
	NotReady        bool
	CreatedBy       string
	CreatedBySet    bool
}

// QuerySearchHit is a matched ticket with optional match metadata for display.
type QuerySearchHit struct {
	Ticket        *TicketView
	MatchedAuthor bool
}

// TallyComments holds aggregate comment counts grouped by owning ticket state (NP-CMD-QUERY-005).
type TallyComments struct {
	Total    int
	Open     int
	Deferred int
	Closed   int
}

// TallyResult holds aggregate workspace counts (NP-CMD-QUERY-005).
type TallyResult struct {
	Total           int
	Open            int
	Deferred        int
	Closed          int
	Ready           int
	Claimed         int
	Comments        TallyComments
	ReasonsNotReady map[string]int
}

// Ready lists ready leaf tickets (NP-CMD-READY-001).
func (s *Service) Ready(ctx context.Context, req ReadyRequest) ([]*TicketView, error) {
	return s.QueryList(ctx, QueryListRequest{
		Shared:       req.Shared,
		Labels:       req.Labels,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Priorities:   req.Priorities,
		CreatedBy:    req.CreatedBy,
		CreatedBySet: req.CreatedBySet,
		Ready:        true,
		OrderBy:      req.OrderBy,
	})
}

// QueryList lists tickets matching composable AND filters (NP-CMD-QUERY-001).
func (s *Service) QueryList(ctx context.Context, req QueryListRequest) ([]*TicketView, error) {
	compiled, err := CompileTicketFilter(TicketFilter{
		States:       req.States,
		Labels:       req.Labels,
		Priorities:   req.Priorities,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Descendants:  req.Descendants,
		Root:         req.Root,
		Claimed:      req.Claimed,
		Unclaimed:    req.Unclaimed,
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
	err = s.openRead(ctx, req.Shared, compiled.IDPrefixes(), func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		if err := compiled.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if !compiled.Matches(tv, rm) {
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
func (s *Service) QueryBlocked(ctx context.Context, req QueryBlockedRequest) ([]*TicketView, error) {
	compiled, err := CompileTicketFilter(TicketFilter{
		Labels:       req.Labels,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Descendants:  req.Descendants,
		Priorities:   req.Priorities,
		Claimed:      req.Claimed,
		Unclaimed:    req.Unclaimed,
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
	err = s.openRead(ctx, req.Shared, compiled.IDPrefixes(), func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		if err := compiled.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if tv.State != crdt.StateOpen {
				continue
			}
			if !slices.Contains(tv.ReasonsNotReady, "blocked") && !slices.Contains(tv.ReasonsNotReady, "ancestor_blocked") {
				continue
			}
			if !compiled.Matches(tv, rm) {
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
func (s *Service) QueryClosable(ctx context.Context, req QueryClosableRequest) ([]*TicketView, error) {
	compiled, err := CompileTicketFilter(TicketFilter{
		Labels:       req.Labels,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Priorities:   req.Priorities,
		Claimed:      req.Claimed,
		Unclaimed:    req.Unclaimed,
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
	err = s.openRead(ctx, req.Shared, compiled.IDPrefixes(), func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		if err := compiled.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if tv.State != crdt.StateOpen || !slices.Contains(tv.ReasonsNotReady, "descendants_closed") {
				continue
			}
			if !compiled.Matches(tv, rm) {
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
	compiled, err := CompileTicketFilter(TicketFilter{
		States:       req.States,
		Labels:       req.Labels,
		Priorities:   req.Priorities,
		Parent:       req.Parent,
		ParentSet:    req.ParentSet,
		Ancestors:    req.Ancestors,
		Descendants:  req.Descendants,
		Claimed:      req.Claimed,
		Unclaimed:    req.Unclaimed,
		Ready:        req.Ready,
		NotReady:     req.NotReady,
		CreatedBy:    req.CreatedBy,
		CreatedBySet: req.CreatedBySet,
	})
	if err != nil {
		return nil, err
	}

	var hits []QuerySearchHit
	err = s.openRead(ctx, req.Shared, compiled.IDPrefixes(), func(_ WorkspaceInfo, rm ReadModel, r WorkspaceReader) error {
		if err := compiled.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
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
			if !compiled.Matches(tv, rm) {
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
			commentCount := len(tv.Comments)
			res.Comments.Total += commentCount
			switch tv.State {
			case crdt.StateOpen:
				res.Open++
				res.Comments.Open += commentCount
			case crdt.StateDeferred:
				res.Deferred++
				res.Comments.Deferred += commentCount
			case crdt.StateClosed:
				res.Closed++
				res.Comments.Closed += commentCount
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
