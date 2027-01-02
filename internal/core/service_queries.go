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

// ticketListing describes a command that lists tickets.
type ticketListing struct {
	filter TicketFilter
	// onlyClaimed lists the tickets that have a claim, and skips the query if there are none.
	onlyClaimed bool
	// restrict narrows the query beyond what filter asks for. It is optional.
	restrict func(*TicketQuery)
	// anyReason, if set, keeps only the tickets that are not ready for one of these reasons.
	anyReason []string
	// load says which parts of the views to fill in besides readiness, which listTickets always
	// evaluates because the filter and anyReason need it.
	load    hydrateOptions
	orderBy []string
}

// listTickets returns the tickets that listing describes, in its order.
func (s *Service) listTickets(ctx context.Context, shared SharedOptions, listing ticketListing) ([]*TicketView, error) {
	filter, err := CompileTicketFilter(listing.filter)
	if err != nil {
		return nil, err
	}
	sorts, err := parseSortSpecs(listing.orderBy)
	if err != nil {
		return nil, err
	}

	var out []*TicketView
	err = s.openRead(ctx, shared, filter.IDPrefixes(), func(r ReadSession) error {
		if err := filter.ValidateParentExists(r); err != nil {
			return err
		}
		tq := filter.ToTicketQuery()
		if listing.onlyClaimed {
			claims, err := r.ListClaims()
			if err != nil {
				return err
			}
			if len(claims) == 0 {
				return nil
			}
			tq.Claimed = new(true)
		} else {
			narrowed, possible := narrowReadyTicketQuery(tq, filter.ready, filter.notReady)
			if !possible {
				return nil
			}
			tq = narrowed
		}
		if listing.restrict != nil {
			listing.restrict(&tq)
		}
		matched, err := r.QueryTickets(tq)
		if err != nil {
			return err
		}
		load := listing.load
		load.includeReadiness = true
		views, err := hydrateTicketViews(r, matched, load)
		if err != nil {
			return err
		}
		for _, st := range matched {
			tv := views[st.TicketID]
			if !filter.MatchesReady(tv) {
				continue
			}
			if listing.anyReason != nil {
				hasListedReason := isNotReadyForAny(tv, listing.anyReason)
				if !hasListedReason {
					continue
				}
			}
			out = append(out, tv)
		}
		SortTickets(out, sorts)
		return nil
	})
	return out, err
}

// isNotReadyForAny reports whether tv is not ready for at least one of reasons.
func isNotReadyForAny(tv *TicketView, reasons []string) bool {
	for _, reason := range reasons {
		if slices.Contains(tv.ReasonsNotReady, reason) {
			return true
		}
	}
	return false
}

// QueryList lists tickets matching composable AND filters (NP-CMD-QUERY-001).
func (s *Service) QueryList(ctx context.Context, req QueryListRequest) ([]*TicketView, error) {
	return s.listTickets(ctx, req.Shared, ticketListing{
		filter: TicketFilter{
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
		},
		load:    hydrateOptions{includeChildren: true, includeClaims: true},
		orderBy: req.OrderBy,
	})
}

// QueryBlocked lists open tickets blocked directly or through an open ancestor (NP-CMD-QUERY-002).
func (s *Service) QueryBlocked(ctx context.Context, req QueryBlockedRequest) ([]*TicketView, error) {
	return s.listTickets(ctx, req.Shared, ticketListing{
		filter: TicketFilter{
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
		},
		restrict: func(tq *TicketQuery) {
			tq.States = []crdt.State{crdt.StateOpen}
		},
		anyReason: []string{"blocked", "ancestor_blocked"},
		load:      hydrateOptions{includeChildren: true, includeClaims: true},
		orderBy:   req.OrderBy,
	})
}

// QueryClosable lists open parent tickets whose non-deleted descendants are all closed (NP-CMD-QUERY-003).
func (s *Service) QueryClosable(ctx context.Context, req QueryClosableRequest) ([]*TicketView, error) {
	return s.listTickets(ctx, req.Shared, ticketListing{
		filter: TicketFilter{
			Labels:       req.Labels,
			Parent:       req.Parent,
			ParentSet:    req.ParentSet,
			Ancestors:    req.Ancestors,
			Priorities:   req.Priorities,
			Claimed:      req.Claimed,
			Unclaimed:    req.Unclaimed,
			CreatedBy:    req.CreatedBy,
			CreatedBySet: req.CreatedBySet,
		},
		restrict: func(tq *TicketQuery) {
			tq.States = []crdt.State{crdt.StateOpen}
			tq.Descendants = PresenceSome
		},
		anyReason: []string{"descendants_closed"},
		load:      hydrateOptions{includeChildren: true, includeClaims: true},
		orderBy:   req.OrderBy,
	})
}

// QuerySearch searches non-deleted tickets across text fields and optionally comments (NP-CMD-QUERY-004).
func (s *Service) QuerySearch(ctx context.Context, req QuerySearchRequest) ([]QuerySearchHit, error) {
	if err := validateSearchQuery(req.Query); err != nil {
		return nil, err
	}
	matched, err := s.listTickets(ctx, req.Shared, ticketListing{
		filter: TicketFilter{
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
		},
		restrict: func(tq *TicketQuery) {
			tq.SearchQuery = new(req.Query)
			tq.IncludeComments = req.IncludeComments
		},
		load: hydrateOptions{includeComments: req.IncludeComments, includeChildren: true, includeClaims: true},
	})
	if err != nil {
		return nil, err
	}
	hits := make([]QuerySearchHit, len(matched))
	for i, tv := range matched {
		hits[i] = QuerySearchHit{
			Ticket:        tv,
			MatchedAuthor: matchesUnicode61Query(req.Query, tv.Author),
		}
	}
	return hits, nil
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
	res := TallyResult{ReasonsNotReady: reasons}

	err := s.openRead(ctx, shared, nil, func(r ReadSession) error {
		tallies, err := r.ReadTallies()
		if err != nil {
			return err
		}
		openTally := tallies.ByState[crdt.StateOpen]
		defTally := tallies.ByState[crdt.StateDeferred]
		closedTally := tallies.ByState[crdt.StateClosed]

		res.Open = openTally.Tickets
		res.Deferred = defTally.Tickets
		res.Closed = closedTally.Tickets
		res.Total = res.Open + res.Deferred + res.Closed
		res.Comments = TallyComments{
			Total:    openTally.Comments + defTally.Comments + closedTally.Comments,
			Open:     openTally.Comments,
			Deferred: defTally.Comments,
			Closed:   closedTally.Comments,
		}
		res.ReasonsNotReady["deferred"] = res.Deferred
		res.ReasonsNotReady["closed"] = res.Closed

		claims, err := r.ListClaims()
		if err != nil {
			return err
		}
		if len(claims) > 0 {
			claimedIDs := make([]string, len(claims))
			for i, cl := range claims {
				claimedIDs[i] = cl.TicketID
			}
			liveClaimed, err := r.GetTickets(claimedIDs)
			if err != nil {
				return err
			}
			res.Claimed = len(liveClaimed)
		}

		if res.Open == 0 {
			return nil
		}

		openTickets, err := r.QueryTickets(TicketQuery{States: []crdt.State{crdt.StateOpen}})
		if err != nil {
			return err
		}
		views, err := hydrateTicketViews(r, openTickets, hydrateOptions{
			includeReadiness: true,
		})
		if err != nil {
			return err
		}
		for _, st := range openTickets {
			tv := views[st.TicketID]
			if tv.Ready {
				res.Ready++
			}
			for _, reason := range tv.ReasonsNotReady {
				if _, ok := res.ReasonsNotReady[reason]; ok {
					res.ReasonsNotReady[reason]++
				}
			}
		}
		return nil
	})
	if err != nil {
		return TallyResult{}, err
	}
	return res, nil
}

func narrowReadyTicketQuery(tq TicketQuery, ready, notReady bool) (TicketQuery, bool) {
	if !ready || notReady {
		return tq, true
	}
	if len(tq.States) > 0 && !slices.Contains(tq.States, crdt.StateOpen) {
		return tq, false
	}
	tq.States = []crdt.State{crdt.StateOpen}
	if tq.Claimed != nil && *tq.Claimed {
		return tq, false
	}
	tq.Claimed = new(false)
	if tq.Descendants == PresenceSome {
		return tq, false
	}
	tq.Descendants = PresenceNone
	return tq, true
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

// matchesUnicode61Query reports whether field matches at least one whitespace-delimited
// token phrase in rawQuery under SQLite FTS5 unicode61 tokenization semantics.
func matchesUnicode61Query(rawQuery, field string) bool {
	fields := strings.Fields(rawQuery)
	if len(fields) == 0 {
		return false
	}
	var phrases [][]string
	for _, f := range fields {
		toks := tokenizeUnicode61(f)
		if len(toks) > 0 {
			phrases = append(phrases, toks)
		}
	}
	if len(phrases) == 0 {
		return false
	}
	fieldTokens := tokenizeUnicode61(field)
	for _, phrase := range phrases {
		if containsTokenPhrase(fieldTokens, phrase) {
			return true
		}
	}
	return false
}

func tokenizeUnicode61(s string) []string {
	var tokens []string
	var cur strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func containsTokenPhrase(tokens, phrase []string) bool {
	if len(phrase) == 0 || len(phrase) > len(tokens) {
		return false
	}
	for i := range len(tokens) - len(phrase) + 1 {
		if slices.Equal(tokens[i:i+len(phrase)], phrase) {
			return true
		}
	}
	return false
}
