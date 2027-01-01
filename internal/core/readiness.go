package core

import (
	"maps"
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// CommentView is the read-model representation of a comment.
type CommentView struct {
	CommentID             string
	Author                string
	Body                  string
	CreatedAtMS           int64
	PossiblyDivergedSlots []string
}

// TicketView is the unified read-model representation of a non-deleted ticket (NP-READINESS-001).
type TicketView struct {
	TicketID           string
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           crdt.Priority
	State              crdt.State
	Author             string
	Parent             *string
	Labels             map[string]string
	LabelKeysLower     map[string]string
	CreatedAtMS        int64

	Ready               bool
	ReasonsNotReady     []string
	DirectBlockerIDs    []string // Unresolved (open or deferred) direct blockers, sorted.
	InheritedBlockerIDs []string // Unresolved blockers from open ancestors, excluding direct, sorted.

	Claimed     bool
	ClaimAuthor *string
	ClaimedAtMS *int64

	BlockedBy  []string
	Blocks     []string
	RelatedTo  []string
	Comments   []CommentView
	ChildCount int
	Children   []string
}

// ReadModel holds all non-deleted tickets with computed readiness and claim metadata.
type ReadModel struct {
	Tickets         map[string]*TicketView
	OrderedIDs      []string
	ActiveBlockedBy [][2]string
	ActiveRelated   [][2]string
	Reduced         crdt.ReducedState
}

// BuildReadModel constructs a mutually consistent ReadModel from reduced CRDT state and local claims.
// It turns them into the rows that a session would load, so that its views and their readiness come
// from the same code as every other command's.
func BuildReadModel(reduced crdt.ReducedState, claims map[string]ClaimRecord) ReadModel {
	rows := &storedRows{
		tickets:       make(map[string]StoredTicket, len(reduced.Tickets)),
		labels:        make(map[string]map[string]string, len(reduced.Tickets)),
		comments:      make(map[string][]StoredComment, len(reduced.Tickets)),
		relationships: make(map[string]TicketRelationships, len(reduced.Tickets)),
		claims:        claims,
	}
	for tid, mt := range reduced.Tickets {
		rows.tickets[tid] = StoredTicket{
			TicketID:           tid,
			Title:              mt.Title,
			Description:        mt.Description,
			AcceptanceCriteria: mt.AcceptanceCriteria,
			Priority:           mt.Priority,
			State:              mt.State,
			Author:             mt.Author,
			Parent:             mt.Parent,
			CreatedAtMS:        mt.CreatedAtMS,
		}
		rows.labels[tid] = mt.Labels
		rows.relationships[tid] = TicketRelationships{
			BlockedBy: mt.BlockedBy,
			Blocks:    mt.Blocks,
			RelatedTo: mt.RelatedTo,
		}
		for _, c := range mt.Comments {
			comment := StoredComment{
				CommentID:             c.CommentID,
				Author:                c.Author,
				Body:                  c.Body,
				CreatedAtMS:           c.CreatedAtMS,
				PossiblyDivergedSlots: c.PossiblyDivergedSlots,
			}
			rows.comments[tid] = append(rows.comments[tid], comment)
		}
	}

	rm := ReadModel{
		Tickets:         make(map[string]*TicketView, len(reduced.Tickets)),
		OrderedIDs:      slices.Sorted(maps.Keys(reduced.Tickets)),
		ActiveBlockedBy: reduced.ActiveBlockedBy,
		ActiveRelated:   reduced.ActiveRelated,
		Reduced:         reduced,
	}
	childrenByParent := rows.childrenByParent()
	viewOptions := hydrateOptions{
		includeRelationships: true,
		includeChildren:      true,
		includeClaims:        true,
		includeReadiness:     true,
	}
	for tid, st := range rows.tickets {
		rm.Tickets[tid] = rows.view(st, childrenByParent, viewOptions)
	}
	return rm
}

// storedRows holds loaded rows, from which it builds ticket views. tickets also holds the
// neighborhood that the readiness rules need: ancestors, descendants, and blockers.
type storedRows struct {
	tickets       map[string]StoredTicket
	labels        map[string]map[string]string
	comments      map[string][]StoredComment
	relationships map[string]TicketRelationships
	claims        map[string]ClaimRecord
}

// childrenByParent returns the sorted child IDs of each ticket that has any.
func (rows *storedRows) childrenByParent() map[string][]string {
	children := make(map[string][]string)
	for id, st := range rows.tickets {
		if st.Parent != nil {
			children[*st.Parent] = append(children[*st.Parent], id)
		}
	}
	for _, childIDs := range children {
		slices.Sort(childIDs)
	}
	return children
}

// view builds the view of one ticket, with the parts that opts asks for.
func (rows *storedRows) view(st StoredTicket, childrenByParent map[string][]string, opts hydrateOptions) *TicketView {
	storedComments := rows.comments[st.TicketID]
	tv := &TicketView{
		TicketID:           st.TicketID,
		Title:              st.Title,
		Description:        st.Description,
		AcceptanceCriteria: st.AcceptanceCriteria,
		Priority:           st.Priority,
		State:              st.State,
		Author:             st.Author,
		Parent:             st.Parent,
		Labels:             map[string]string{},
		LabelKeysLower:     map[string]string{},
		CreatedAtMS:        int64(st.CreatedAtMS), // #nosec G115 -- validated <= MaxSafeUint
		BlockedBy:          []string{},
		Blocks:             []string{},
		RelatedTo:          []string{},
		Comments:           make([]CommentView, len(storedComments)),
	}
	for key, value := range rows.labels[st.TicketID] {
		tv.Labels[key] = value
		tv.LabelKeysLower[crdt.ASCIILower(key)] = key
	}
	for i, c := range storedComments {
		tv.Comments[i] = CommentView{
			CommentID:             c.CommentID,
			Author:                c.Author,
			Body:                  c.Body,
			CreatedAtMS:           int64(c.CreatedAtMS), // #nosec G115 -- validated <= MaxSafeUint
			PossiblyDivergedSlots: append([]string{}, c.PossiblyDivergedSlots...),
		}
	}
	if opts.includeRelationships {
		peers := rows.relationships[st.TicketID]
		tv.BlockedBy = append(tv.BlockedBy, peers.BlockedBy...)
		tv.Blocks = append(tv.Blocks, peers.Blocks...)
		tv.RelatedTo = append(tv.RelatedTo, peers.RelatedTo...)
	}
	if opts.includeChildren {
		tv.Children = slices.Clone(childrenByParent[st.TicketID])
		tv.ChildCount = len(tv.Children)
	}
	if opts.includeClaims {
		claim, claimed := rows.claims[st.TicketID]
		if claimed {
			tv.Claimed = true
			tv.ClaimAuthor = new(claim.ClaimAuthor)
			tv.ClaimedAtMS = new(claim.ClaimedAtMS)
		}
	}
	if opts.includeReadiness {
		applyReadinessRules(tv, rows, childrenByParent)
	}
	return tv
}

// walkOpenAncestors calls visit for each open ancestor from parentID upward. It stops at the
// nearest non-open, missing, or cyclic ancestor and returns the reason token for that stop, or
// "" when it reaches a root (NP-HIERARCHY-002, NP-READINESS-003).
func walkOpenAncestors(ticketID string, parentID *string, rows *storedRows, visit func(ancestorID string)) string {
	seen := map[string]bool{ticketID: true}
	for parentID != nil {
		ancestorID := *parentID
		if seen[ancestorID] {
			return "ancestor_cycle"
		}
		ancestor, found := rows.tickets[ancestorID]
		if !found {
			return "ancestor_missing"
		}
		switch ancestor.State {
		case crdt.StateClosed:
			return "ancestor_closed"
		case crdt.StateDeferred:
			return "ancestor_deferred"
		case crdt.StateOpen:
		}
		seen[ancestorID] = true
		visit(ancestorID)
		parentID = ancestor.Parent
	}
	return ""
}

// applyReadinessRules is the only implementation of NP-READINESS-002 through
// NP-READINESS-005. It sets the readiness fields of tv, and it appends reasons in the
// canonical order of NP-READINESS-003.
func applyReadinessRules(tv *TicketView, rows *storedRows, childrenByParent map[string][]string) {
	switch tv.State {
	case crdt.StateDeferred:
		tv.Ready = false
		tv.ReasonsNotReady = []string{"deferred"}
		return
	case crdt.StateClosed:
		tv.Ready = false
		tv.ReasonsNotReady = []string{"closed"}
		return
	case crdt.StateOpen:
	}

	isUnresolved := func(blockerID string) bool {
		blocker, found := rows.tickets[blockerID]
		return found && (blocker.State == crdt.StateOpen || blocker.State == crdt.StateDeferred)
	}
	reasons := []string{}

	// 1. claimed
	if _, claimed := rows.claims[tv.TicketID]; claimed {
		reasons = append(reasons, "claimed")
	}

	// 2. blocked (direct unresolved open or deferred blockers)
	directSet := make(map[string]bool)
	for _, bID := range rows.relationships[tv.TicketID].BlockedBy {
		if isUnresolved(bID) {
			directSet[bID] = true
			tv.DirectBlockerIDs = append(tv.DirectBlockerIDs, bID)
		}
	}
	slices.Sort(tv.DirectBlockerIDs)
	if len(tv.DirectBlockerIDs) > 0 {
		reasons = append(reasons, "blocked")
	}

	// 3-7. Upward ancestor walk, which stops for at most one reason.
	ancestorBlocked := false
	inheritedSet := make(map[string]bool)
	stopReason := walkOpenAncestors(tv.TicketID, tv.Parent, rows, func(ancestorID string) {
		for _, bID := range rows.relationships[ancestorID].BlockedBy {
			if !isUnresolved(bID) {
				continue
			}
			ancestorBlocked = true
			if !directSet[bID] && !inheritedSet[bID] {
				inheritedSet[bID] = true
				tv.InheritedBlockerIDs = append(tv.InheritedBlockerIDs, bID)
			}
		}
	})
	slices.Sort(tv.InheritedBlockerIDs)
	if ancestorBlocked {
		reasons = append(reasons, "ancestor_blocked")
	}
	if stopReason != "" {
		reasons = append(reasons, stopReason)
	}

	// 8-10. Descendants (NP-HIERARCHY-001..002).
	descendantIDs := CollectDescendants(tv.TicketID, childrenByParent)
	if len(descendantIDs) > 0 {
		var hasOpen, hasDeferred bool
		for _, dID := range descendantIDs {
			switch rows.tickets[dID].State {
			case crdt.StateOpen:
				hasOpen = true
			case crdt.StateDeferred:
				hasDeferred = true
			case crdt.StateClosed:
			}
		}
		if hasOpen {
			reasons = append(reasons, "descendants_open")
		}
		if hasDeferred {
			reasons = append(reasons, "descendants_deferred")
		}
		if !hasOpen && !hasDeferred {
			reasons = append(reasons, "descendants_closed")
		}
	}

	tv.Ready = len(reasons) == 0
	tv.ReasonsNotReady = reasons
}

type hydrateOptions struct {
	includeLabels        bool
	includeComments      bool
	includeRelationships bool
	includeChildren      bool
	includeClaims        bool
	includeReadiness     bool
}

// hydrateTicketViews materializes TicketViews for the supplied tickets using strictly
// bounded ReadSession loaders and evaluates NP-READINESS-001..005 inside internal/core.
func hydrateTicketViews(r ReadSession, tickets []StoredTicket, opts hydrateOptions) (map[string]*TicketView, error) {
	out := make(map[string]*TicketView, len(tickets))
	if len(tickets) == 0 {
		return out, nil
	}

	allIDs := make([]string, 0, len(tickets))
	knownTickets := make(map[string]StoredTicket, len(tickets))
	var openIDs []string
	var nonOpenIDs []string
	for _, st := range tickets {
		allIDs = append(allIDs, st.TicketID)
		knownTickets[st.TicketID] = st
		if st.State == crdt.StateOpen {
			openIDs = append(openIDs, st.TicketID)
		} else {
			nonOpenIDs = append(nonOpenIDs, st.TicketID)
		}
	}

	var labelsByTicket map[string]map[string]string
	if opts.includeLabels {
		var err error
		labelsByTicket, err = r.LoadLabels(allIDs)
		if err != nil {
			return nil, err
		}
	}

	var commentsByTicket map[string][]StoredComment
	if opts.includeComments {
		var err error
		commentsByTicket, err = r.LoadComments(allIDs)
		if err != nil {
			return nil, err
		}
	}

	var claimsByTicket map[string]ClaimRecord
	if opts.includeClaims {
		var err error
		claimsByTicket, err = r.LoadClaims(allIDs)
		if err != nil {
			return nil, err
		}
	} else if opts.includeReadiness && len(openIDs) > 0 {
		var err error
		claimsByTicket, err = r.LoadClaims(openIDs)
		if err != nil {
			return nil, err
		}
	}

	if opts.includeReadiness && len(openIDs) > 0 {
		ancestors, err := r.LoadAncestors(openIDs)
		if err != nil {
			return nil, err
		}
		for id, st := range ancestors {
			knownTickets[id] = st
		}

		openSubtrees, err := r.LoadSubtrees(openIDs, 0)
		if err != nil {
			return nil, err
		}
		for id, st := range openSubtrees {
			knownTickets[id] = st
		}
		if opts.includeChildren && len(nonOpenIDs) > 0 {
			directNonOpen, err := r.LoadSubtrees(nonOpenIDs, 1)
			if err != nil {
				return nil, err
			}
			for id, st := range directNonOpen {
				knownTickets[id] = st
			}
		}
	} else if opts.includeChildren {
		directChildren, err := r.LoadSubtrees(allIDs, 1)
		if err != nil {
			return nil, err
		}
		for id, st := range directChildren {
			knownTickets[id] = st
		}
	}

	// Collect all ticket IDs whose relationships are needed: all requested tickets if
	// includeRelationships, plus open candidates and their open ancestors for readiness.
	rows := &storedRows{
		tickets:  knownTickets,
		labels:   labelsByTicket,
		comments: commentsByTicket,
		claims:   claimsByTicket,
	}
	relIDSet := make(map[string]bool)
	if opts.includeRelationships {
		for _, id := range allIDs {
			relIDSet[id] = true
		}
	}
	if opts.includeReadiness {
		for _, id := range openIDs {
			relIDSet[id] = true
			// Why the walk stops matters only to the readiness rules.
			_ = walkOpenAncestors(id, knownTickets[id].Parent, rows, func(ancestorID string) {
				relIDSet[ancestorID] = true
			})
		}
	}

	var rels map[string]TicketRelationships
	if len(relIDSet) > 0 {
		relIDs := make([]string, 0, len(relIDSet))
		for id := range relIDSet {
			relIDs = append(relIDs, id)
		}
		var err error
		rels, err = r.LoadRelationships(relIDs)
		if err != nil {
			return nil, err
		}
		rows.relationships = rels
	}

	// Fetch any unresolved blocker ticket states not yet in knownTickets.
	if opts.includeReadiness && len(openIDs) > 0 {
		missingBlockers := make(map[string]bool)
		for id := range relIDSet {
			for _, bID := range rels[id].BlockedBy {
				if _, ok := knownTickets[bID]; !ok {
					missingBlockers[bID] = true
				}
			}
		}
		if len(missingBlockers) > 0 {
			ids := make([]string, 0, len(missingBlockers))
			for id := range missingBlockers {
				ids = append(ids, id)
			}
			extra, err := r.GetTickets(ids)
			if err != nil {
				return nil, err
			}
			for id, st := range extra {
				knownTickets[id] = st
			}
		}
	}

	childrenByParent := rows.childrenByParent()
	for _, st := range tickets {
		out[st.TicketID] = rows.view(st, childrenByParent, opts)
	}
	return out, nil
}
