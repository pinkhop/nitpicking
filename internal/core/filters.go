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

// ValidateAgainstReadModel checks read-model-dependent preconditions such as
// verifying that an explicitly supplied --parent ticket exists and is not deleted.
func (f CompiledTicketFilter) ValidateAgainstReadModel(rm ReadModel) error {
	if f.parentID != "" && rm.Tickets[f.parentID] == nil {
		return ticketNotFoundErr(f.parentID)
	}
	return nil
}

// Matches reports whether tv satisfies all compiled filter dimensions under AND semantics.
func (f CompiledTicketFilter) Matches(tv *TicketView, rm ReadModel) bool {
	if len(f.states) > 0 && !f.states[tv.State] {
		return false
	}
	if len(f.priorities) > 0 && !f.priorities[tv.Priority] {
		return false
	}
	if f.parentID != "" && (tv.Parent == nil || *tv.Parent != f.parentID) {
		return false
	}
	if !MatchesHierarchyPresence(tv, rm, f.ancestors, f.descendants) {
		return false
	}
	if f.claimed && !tv.Claimed {
		return false
	}
	if f.unclaimed && tv.Claimed {
		return false
	}
	if f.ready && !tv.Ready {
		return false
	}
	if f.notReady && tv.Ready {
		return false
	}
	if f.createdByLower != "" && crdt.ASCIILower(tv.Author) != f.createdByLower {
		return false
	}
	return matchesLabelFilters(tv, f.labels)
}
