package core

import (
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// TicketFilter carries raw ticket-level filter inputs shared across commands
// that filter or guard tickets (NP-CMD-QUERY-001).
type TicketFilter struct {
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
}

// CompiledTicketFilter holds validated, parsed ticket-level filter criteria.
type CompiledTicketFilter struct {
	states         map[crdt.State]bool
	labels         []LabelFilter
	priorities     map[crdt.Priority]bool
	parentID       string
	parentPrefix   string
	ancestors      HierarchyPresence
	descendants    HierarchyPresence
	claimed        bool
	unclaimed      bool
	ready          bool
	notReady       bool
	createdByLower string
}

// CompileTicketFilter parses and validates a TicketFilter according to
// NP-CMD-QUERY-001, enforcing mutually exclusive flag pairs, hierarchy presence
// rules, syntax validation, and --parent prefix extraction.
func CompileTicketFilter(f TicketFilter) (CompiledTicketFilter, error) {
	if f.Root && len(f.Ancestors) > 0 {
		return CompiledTicketFilter{}, NewError(CategoryValidationError, "duplicate_flag", "Conflicting flags",
			"--root is a deprecated alias for --ancestors=none and cannot be combined with --ancestors")
	}
	ancestors, err := ParseHierarchyPresence("ancestors", f.Ancestors)
	if err != nil {
		return CompiledTicketFilter{}, err
	}
	if f.Root {
		ancestors = HierarchyPresenceNone
	}
	descendants, err := ParseHierarchyPresence("descendants", f.Descendants)
	if err != nil {
		return CompiledTicketFilter{}, err
	}

	hasParent := f.ParentSet || f.Parent != ""
	if hasParent && ancestors == HierarchyPresenceNone {
		detail := "--parent and --ancestors=none are mutually exclusive"
		if f.Root {
			detail = "--parent and --ancestors=none (or --root) are mutually exclusive"
		}
		return CompiledTicketFilter{}, NewError(CategoryValidationError, "invalid_flag_combination", "Conflicting flags", detail)
	}
	if f.Claimed && f.Unclaimed {
		return CompiledTicketFilter{}, NewError(CategoryValidationError, "invalid_flag_combination", "Conflicting flags",
			"--claimed and --unclaimed are mutually exclusive")
	}
	if f.Ready && f.NotReady {
		return CompiledTicketFilter{}, NewError(CategoryValidationError, "invalid_flag_combination", "Conflicting flags",
			"--ready and --not-ready are mutually exclusive")
	}

	states, err := parseStateSet(f.States)
	if err != nil {
		return CompiledTicketFilter{}, err
	}
	labels, err := parseLabelFilters(f.Labels)
	if err != nil {
		return CompiledTicketFilter{}, err
	}
	priorities, err := parsePrioritySet(f.Priorities)
	if err != nil {
		return CompiledTicketFilter{}, err
	}

	var createdByLower string
	if f.CreatedBySet || f.CreatedBy != "" {
		if err := crdt.ValidateAuthor(f.CreatedBy); err != nil {
			return CompiledTicketFilter{}, NewError(CategoryValidationError, "invalid_value", "Invalid --created-by", err.Error())
		}
		createdByLower = crdt.ASCIILower(f.CreatedBy)
	}

	var parentPrefix, parentID string
	if hasParent {
		pPref, pNorm, err := ParseTicketID(f.Parent)
		if err != nil {
			return CompiledTicketFilter{}, err
		}
		parentPrefix = pPref
		parentID = pNorm
	}

	return CompiledTicketFilter{
		states:         states,
		labels:         labels,
		priorities:     priorities,
		parentID:       parentID,
		parentPrefix:   parentPrefix,
		ancestors:      ancestors,
		descendants:    descendants,
		claimed:        f.Claimed,
		unclaimed:      f.Unclaimed,
		ready:          f.Ready,
		notReady:       f.NotReady,
		createdByLower: createdByLower,
	}, nil
}

// IDPrefixes returns any ticket ID prefixes extracted from the filter (e.g., --parent)
// for prefix validation and prefix-aware upward workspace discovery (NP-FLAGS-004..005).
func (f CompiledTicketFilter) IDPrefixes() []string {
	if f.parentPrefix == "" {
		return nil
	}
	return []string{f.parentPrefix}
}

// ValidateParentExists checks that any explicitly supplied --parent ticket exists in storage.
func (f CompiledTicketFilter) ValidateParentExists(r ReadSession) error {
	if f.parentID == "" {
		return nil
	}
	got, err := r.GetTickets([]string{f.parentID})
	if err != nil {
		return err
	}
	if _, ok := got[f.parentID]; !ok {
		return ticketNotFoundErr(f.parentID)
	}
	return nil
}

func toPresenceFilter(p HierarchyPresence) PresenceFilter {
	switch p {
	case HierarchyPresenceNone:
		return PresenceNone
	case HierarchyPresenceSome:
		return PresenceSome
	case HierarchyPresenceUnset:
		return PresenceAny
	default:
		return PresenceAny
	}
}

// ToTicketQuery converts all structural filter dimensions into a storage TicketQuery
// (excluding core-owned readiness predicates --ready / --not-ready).
func (f CompiledTicketFilter) ToTicketQuery() TicketQuery {
	var q TicketQuery
	if len(f.states) > 0 {
		for _, st := range []crdt.State{crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed} {
			if f.states[st] {
				q.States = append(q.States, st)
			}
		}
	}
	if len(f.priorities) > 0 {
		for _, p := range []crdt.Priority{crdt.PriorityP0, crdt.PriorityP1, crdt.PriorityP2, crdt.PriorityP3, crdt.PriorityP4} {
			if f.priorities[p] {
				q.Priorities = append(q.Priorities, p)
			}
		}
	}
	if len(f.labels) > 0 {
		q.Labels = make([]LabelPredicate, len(f.labels))
		for i, lf := range f.labels {
			lp := LabelPredicate{KeyLower: lf.KeyLower}
			if !lf.Wildcard {
				lp.Value = new(lf.Value)
			}
			q.Labels[i] = lp
		}
	}
	if f.parentID != "" {
		q.ParentID = new(f.parentID)
	}
	q.Ancestors = toPresenceFilter(f.ancestors)
	q.Descendants = toPresenceFilter(f.descendants)
	if f.claimed {
		q.Claimed = new(true)
	} else if f.unclaimed {
		q.Claimed = new(false)
	}
	if f.createdByLower != "" {
		q.CreatedByLower = new(f.createdByLower)
	}
	return q
}

// MatchesReady reports whether tv satisfies any --ready or --not-ready filter.
func (f CompiledTicketFilter) MatchesReady(tv *TicketView) bool {
	if f.ready && !tv.Ready {
		return false
	}
	if f.notReady && tv.Ready {
		return false
	}
	return true
}

// MatchesTicket evaluates all compiled filter dimensions against one StoredTicket
// using strictly bounded ReadSession queries (used by claim acquire guardrails).
func (f CompiledTicketFilter) MatchesTicket(r ReadSession, st StoredTicket) (bool, error) {
	if len(f.states) > 0 && !f.states[st.State] {
		return false, nil
	}
	if len(f.priorities) > 0 && !f.priorities[st.Priority] {
		return false, nil
	}
	if f.parentID != "" && (st.Parent == nil || *st.Parent != f.parentID) {
		return false, nil
	}
	if f.createdByLower != "" && crdt.ASCIILower(st.Author) != f.createdByLower {
		return false, nil
	}

	switch f.ancestors {
	case HierarchyPresenceUnset:
	case HierarchyPresenceNone:
		if st.Parent != nil {
			return false, nil
		}
	case HierarchyPresenceSome:
		if st.Parent == nil {
			return false, nil
		}
		pGot, err := r.GetTickets([]string{*st.Parent})
		if err != nil {
			return false, err
		}
		if _, ok := pGot[*st.Parent]; !ok {
			return false, nil
		}
	}

	needLabels := len(f.labels) > 0
	needChildren := f.descendants != HierarchyPresenceUnset
	needClaims := f.claimed || f.unclaimed
	needReadiness := f.ready || f.notReady
	if !needLabels && !needChildren && !needClaims && !needReadiness {
		return true, nil
	}

	views, err := hydrateTicketViews(r, []StoredTicket{st}, hydrateOptions{
		includeLabels:    needLabels,
		includeChildren:  needChildren,
		includeClaims:    needClaims,
		includeReadiness: needReadiness,
	})
	if err != nil {
		return false, err
	}
	tv := views[st.TicketID]

	switch f.descendants {
	case HierarchyPresenceUnset:
	case HierarchyPresenceNone:
		if tv.ChildCount > 0 {
			return false, nil
		}
	case HierarchyPresenceSome:
		if tv.ChildCount == 0 {
			return false, nil
		}
	}
	if f.claimed && !tv.Claimed {
		return false, nil
	}
	if f.unclaimed && tv.Claimed {
		return false, nil
	}
	if !f.MatchesReady(tv) {
		return false, nil
	}
	return matchesLabelFilters(tv, f.labels), nil
}
