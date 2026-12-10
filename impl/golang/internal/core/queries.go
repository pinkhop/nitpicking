package core

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// GetTicket returns the full current state of a non-deleted ticket (CORE-QUERY-001).
func (w *Workspace) GetTicket(ctx context.Context, ticketID string) (nitpicking.Ticket, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.Ticket{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.Ticket{}, err
	}

	var ticket nitpicking.Ticket
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)
		mt, ok := mtMap[normID]
		if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}
		children := hierarchy.ChildrenMap(nodes)
		ticket = buildFullTicket(mt, mtMap, claimMap, nodes, children)
		return nil
	})
	if err != nil {
		return nitpicking.Ticket{}, translateStoreError(err)
	}
	return ticket, nil
}

// GetComment returns a single immutable comment and its owning canonical ticket_id (CORE-QUERY-014).
func (w *Workspace) GetComment(ctx context.Context, commentID string) (nitpicking.CommentRecord, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.CommentRecord{}, err
	}
	if _, _, err := validation.ParseCommentID(commentID, "", "comment_id"); err != nil {
		return nitpicking.CommentRecord{}, err
	}

	var rec nitpicking.CommentRecord
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normCommentID, normTicketID, err := validation.ParseCommentID(commentID, meta.Prefix, "comment_id")
		if err != nil {
			return err
		}
		mt, ok, err := tx.GetTicket(normTicketID)
		if err != nil {
			return err
		}
		if !ok {
			return &nitpicking.Error{
				Category:  nitpicking.ErrCategoryNotFound,
				Message:   "comment not found",
				Field:     "comment_id",
				TicketIDs: []string{normTicketID},
			}
		}
		for _, c := range mt.Comments {
			if c.ID == normCommentID {
				rec = nitpicking.CommentRecord{
					TicketID: normTicketID,
					Comment:  c,
				}
				return nil
			}
		}
		return &nitpicking.Error{
			Category:  nitpicking.ErrCategoryNotFound,
			Message:   "comment not found",
			Field:     "comment_id",
			TicketIDs: []string{normTicketID},
		}
	})
	if err != nil {
		return nitpicking.CommentRecord{}, translateStoreError(err)
	}
	return rec, nil
}

// ListTickets returns all non-deleted tickets matching filter in deterministic default order (CORE-QUERY-002).
func (w *Workspace) ListTickets(ctx context.Context, filter nitpicking.ListTicketsFilter) ([]nitpicking.Ticket, error) {
	if err := w.ensureOpen(); err != nil {
		return nil, err
	}
	for _, s := range filter.States {
		if err := validation.ValidateState(s, "states"); err != nil {
			return nil, err
		}
	}
	if err := validateLabelFilters(filter.Labels, "labels"); err != nil {
		return nil, err
	}
	for _, p := range filter.Priorities {
		if err := validation.ValidateCanonicalPriority(p, "priorities"); err != nil {
			return nil, err
		}
	}
	if filter.RootOnly && filter.Parent != nil {
		return nil, validation.NewError("parent", "root_only and parent cannot both be set")
	}
	if filter.Parent != nil {
		if _, err := validation.ParseTicketID(*filter.Parent, "", "parent"); err != nil {
			return nil, err
		}
	}
	if filter.Author != "" {
		if err := validation.ValidateAuthor(filter.Author); err != nil {
			return nil, err
		}
	}

	var result []nitpicking.Ticket
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		var normParent *string
		if filter.Parent != nil {
			p, err := validation.ParseTicketID(*filter.Parent, meta.Prefix, "parent")
			if err != nil {
				return err
			}
			normParent = &p
		}

		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)
		children := hierarchy.ChildrenMap(nodes)

		// Per CORE-QUERY-002, a valid same-prefix unknown or deleted parent ID returns [].
		if normParent != nil {
			if _, exists := mtMap[*normParent]; !exists {
				result = []nitpicking.Ticket{}
				return nil
			}
		}

		authorKey := ""
		if filter.Author != "" {
			authorKey = validation.AuthorComparisonKey(filter.Author)
		}

		var matchedNodes []hierarchy.TicketNode
		fullByID := make(map[string]nitpicking.Ticket)
		for _, mt := range mts {
			if len(filter.States) > 0 && !slices.Contains(filter.States, mt.State) {
				continue
			}
			if len(filter.Priorities) > 0 && !slices.Contains(filter.Priorities, mt.Priority) {
				continue
			}
			if !matchesLabelFilters(mt.Labels, filter.Labels) {
				continue
			}
			if filter.RootOnly && mt.Parent != nil {
				continue
			}
			if normParent != nil && (mt.Parent == nil || *mt.Parent != *normParent) {
				continue
			}
			if authorKey != "" && mt.AuthorKey != authorKey {
				continue
			}
			_, isClaimed := claimMap[mt.ID]
			if filter.Claimed != nil && isClaimed != *filter.Claimed {
				continue
			}
			full := buildFullTicket(mt, mtMap, claimMap, nodes, children)
			if filter.Ready != nil && full.Ready != *filter.Ready {
				continue
			}
			matchedNodes = append(matchedNodes, nodes[mt.ID])
			fullByID[mt.ID] = full
		}

		slices.SortFunc(matchedNodes, hierarchy.CompareTicketOrder)
		result = make([]nitpicking.Ticket, len(matchedNodes))
		for i, n := range matchedNodes {
			result[i] = fullByID[n.ID]
		}
		return nil
	})
	if err != nil {
		return nil, translateStoreError(err)
	}
	return result, nil
}

// ListReady returns all non-deleted ready tickets matching labelFilters in ClaimNextReady order (CORE-QUERY-003).
func (w *Workspace) ListReady(ctx context.Context, labelFilters []nitpicking.LabelFilter) ([]nitpicking.Ticket, error) {
	if err := w.ensureOpen(); err != nil {
		return nil, err
	}
	if err := validateLabelFilters(labelFilters, "label_filters"); err != nil {
		return nil, err
	}

	var result []nitpicking.Ticket
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)
		children := hierarchy.ChildrenMap(nodes)

		var readyNodes []hierarchy.TicketNode
		fullByID := make(map[string]nitpicking.Ticket)
		for _, mt := range mts {
			if !matchesLabelFilters(mt.Labels, labelFilters) {
				continue
			}
			full := buildFullTicket(mt, mtMap, claimMap, nodes, children)
			if !full.Ready {
				continue
			}
			readyNodes = append(readyNodes, nodes[mt.ID])
			fullByID[mt.ID] = full
		}
		slices.SortFunc(readyNodes, hierarchy.CompareTicketOrder)
		result = make([]nitpicking.Ticket, len(readyNodes))
		for i, n := range readyNodes {
			result[i] = fullByID[n.ID]
		}
		return nil
	})
	if err != nil {
		return nil, translateStoreError(err)
	}
	return result, nil
}

// ListBlocked returns open tickets blocked directly or through an open ancestor (CORE-QUERY-004).
func (w *Workspace) ListBlocked(ctx context.Context, labelFilters []nitpicking.LabelFilter) ([]nitpicking.BlockedTicket, error) {
	if err := w.ensureOpen(); err != nil {
		return nil, err
	}
	if err := validateLabelFilters(labelFilters, "label_filters"); err != nil {
		return nil, err
	}

	var result []nitpicking.BlockedTicket
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)
		children := hierarchy.ChildrenMap(nodes)

		var blockedNodes []hierarchy.TicketNode
		byID := make(map[string]nitpicking.BlockedTicket)
		for _, mt := range mts {
			if mt.State != nitpicking.StateOpen {
				continue
			}
			if !matchesLabelFilters(mt.Labels, labelFilters) {
				continue
			}
			full := buildFullTicket(mt, mtMap, claimMap, nodes, children)
			if !slices.Contains(full.ReasonsNotReady, nitpicking.ReasonBlocked) &&
				!slices.Contains(full.ReasonsNotReady, nitpicking.ReasonAncestorBlocked) {
				continue
			}
			direct, inherited := hierarchy.DirectAndInheritedBlockers(nodes, mt.ID)
			blockedNodes = append(blockedNodes, nodes[mt.ID])
			byID[mt.ID] = nitpicking.BlockedTicket{
				Ticket:              full,
				DirectBlockerIDs:    direct,
				InheritedBlockerIDs: inherited,
			}
		}
		slices.SortFunc(blockedNodes, hierarchy.CompareTicketOrder)
		result = make([]nitpicking.BlockedTicket, len(blockedNodes))
		for i, n := range blockedNodes {
			result[i] = byID[n.ID]
		}
		return nil
	})
	if err != nil {
		return nil, translateStoreError(err)
	}
	return result, nil
}

// SearchTickets searches non-deleted tickets matching query and options (CORE-QUERY-005).
func (w *Workspace) SearchTickets(ctx context.Context, query string, opts nitpicking.SearchTicketsOptions) ([]nitpicking.Ticket, error) {
	if err := w.ensureOpen(); err != nil {
		return nil, err
	}
	if err := validation.ValidateNonWhitespaceText(query, "query"); err != nil {
		return nil, err
	}
	for _, s := range opts.States {
		if err := validation.ValidateState(s, "states"); err != nil {
			return nil, err
		}
	}
	if err := validateLabelFilters(opts.Labels, "labels"); err != nil {
		return nil, err
	}

	meta, mtMap, claimMap, err := w.ensureSearchFresh(ctx)
	if err != nil {
		return nil, err
	}

	matchedIDs, err := w.search.SearchTickets(ctx, SearchTicketsQuery{
		WorkspacePath:   meta.Path,
		Query:           query,
		States:          opts.States,
		Labels:          opts.Labels,
		IncludeComments: opts.IncludeComments,
	})
	if err != nil {
		return nil, translateStoreError(err)
	}

	nodes := make(map[string]hierarchy.TicketNode, len(mtMap))
	for id, mt := range mtMap {
		_, claimed := claimMap[id]
		nodes[id] = toHierarchyNode(mt, claimed)
	}
	children := hierarchy.ChildrenMap(nodes)

	result := make([]nitpicking.Ticket, 0, len(matchedIDs))
	for _, id := range matchedIDs {
		if mt, ok := mtMap[id]; ok {
			result = append(result, buildFullTicket(mt, mtMap, claimMap, nodes, children))
		}
	}
	return result, nil
}

// SearchComments searches comments across non-deleted tickets matching scope (CORE-QUERY-006).
func (w *Workspace) SearchComments(ctx context.Context, query string, scope nitpicking.SearchCommentsScope) ([]nitpicking.CommentSearchResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nil, err
	}
	if err := validation.ValidateNonWhitespaceText(query, "query"); err != nil {
		return nil, err
	}
	if err := validateLabelFilters(scope.Labels, "labels"); err != nil {
		return nil, err
	}
	if scope.Author != "" {
		if err := validation.ValidateAuthor(scope.Author); err != nil {
			return nil, err
		}
	}
	for _, pair := range []struct {
		raw   string
		field string
	}{
		{scope.TicketID, "ticket_id"},
		{scope.ParentID, "parent_id"},
		{scope.TreeRootID, "tree_root_id"},
		{scope.RelatedToID, "related_to_id"},
	} {
		if pair.raw != "" {
			if _, err := validation.ParseTicketID(pair.raw, "", pair.field); err != nil {
				return nil, err
			}
		}
	}

	meta, mtMap, claimMap, err := w.ensureSearchFresh(ctx)
	if err != nil {
		return nil, err
	}

	nodes := make(map[string]hierarchy.TicketNode, len(mtMap))
	for id, mt := range mtMap {
		_, claimed := claimMap[id]
		nodes[id] = toHierarchyNode(mt, claimed)
	}

	var allowed map[string]struct{}
	intersect := func(set map[string]struct{}) {
		if allowed == nil {
			allowed = set
			return
		}
		for id := range allowed {
			if _, ok := set[id]; !ok {
				delete(allowed, id)
			}
		}
	}

	if scope.TicketID != "" {
		normID, err := validation.ParseTicketID(scope.TicketID, meta.Prefix, "ticket_id")
		if err != nil {
			return nil, err
		}
		if _, ok := mtMap[normID]; !ok {
			return nil, &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}
		intersect(map[string]struct{}{normID: {}})
	}
	if scope.ParentID != "" {
		normID, err := validation.ParseTicketID(scope.ParentID, meta.Prefix, "parent_id")
		if err != nil {
			return nil, err
		}
		if _, ok := mtMap[normID]; !ok {
			return nil, &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "parent_id not found", TicketIDs: []string{normID}}
		}
		set := make(map[string]struct{})
		for id, mt := range mtMap {
			if mt.Parent != nil && *mt.Parent == normID {
				set[id] = struct{}{}
			}
		}
		intersect(set)
	}
	if scope.TreeRootID != "" {
		normID, err := validation.ParseTicketID(scope.TreeRootID, meta.Prefix, "tree_root_id")
		if err != nil {
			return nil, err
		}
		if _, ok := mtMap[normID]; !ok {
			return nil, &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "tree_root_id not found", TicketIDs: []string{normID}}
		}
		set := map[string]struct{}{normID: {}}
		for _, dID := range hierarchy.Descendants(nodes, normID) {
			set[dID] = struct{}{}
		}
		intersect(set)
	}
	if scope.RelatedToID != "" {
		normID, err := validation.ParseTicketID(scope.RelatedToID, meta.Prefix, "related_to_id")
		if err != nil {
			return nil, err
		}
		if _, ok := mtMap[normID]; !ok {
			return nil, &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "related_to_id not found", TicketIDs: []string{normID}}
		}
		set := make(map[string]struct{})
		for _, rID := range mtMap[normID].RelatedTo {
			if _, ok := mtMap[rID]; ok && rID != normID {
				set[rID] = struct{}{}
			}
		}
		for id, mt := range mtMap {
			if id != normID && slices.Contains(mt.RelatedTo, normID) {
				set[id] = struct{}{}
			}
		}
		intersect(set)
	}

	if allowed != nil && len(allowed) == 0 {
		return []nitpicking.CommentSearchResult{}, nil
	}

	authorKey := ""
	if scope.Author != "" {
		authorKey = validation.AuthorComparisonKey(scope.Author)
	}
	results, err := w.search.SearchComments(ctx, SearchCommentsQuery{
		WorkspacePath:    meta.Path,
		Query:            query,
		AuthorKey:        authorKey,
		Labels:           scope.Labels,
		AllowedTicketIDs: allowed,
	})
	if err != nil {
		return nil, translateStoreError(err)
	}
	return results, nil
}

// ListLabels discovers all in-use lowercase label keys and value usage counts partitioned by ticket state (CORE-QUERY-007).
func (w *Workspace) ListLabels(ctx context.Context) ([]nitpicking.LabelSummary, error) {
	if err := w.ensureOpen(); err != nil {
		return nil, err
	}

	type valueBucket struct {
		representative string
		open           int
		deferred       int
		closed         int
	}
	var summaries []nitpicking.LabelSummary

	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		byKey := make(map[string]map[string]*valueBucket)
		for _, mt := range mts {
			for _, lbl := range mt.Labels {
				buckets := byKey[lbl.KeyFold]
				if buckets == nil {
					buckets = make(map[string]*valueBucket)
					byKey[lbl.KeyFold] = buckets
				}
				b := buckets[lbl.ValueNorm]
				if b == nil {
					b = &valueBucket{representative: lbl.Value}
					buckets[lbl.ValueNorm] = b
				} else if lbl.Value < b.representative {
					b.representative = lbl.Value
				}
				switch mt.State {
				case nitpicking.StateOpen:
					b.open++
				case nitpicking.StateDeferred:
					b.deferred++
				case nitpicking.StateClosed:
					b.closed++
				}
			}
		}

		summaries = make([]nitpicking.LabelSummary, 0, len(byKey))
		for _, key := range slices.Sorted(maps.Keys(byKey)) {
			buckets := byKey[key]
			vals := make([]nitpicking.LabelValueCount, 0, len(buckets))
			for _, b := range buckets {
				vals = append(vals, nitpicking.LabelValueCount{
					Value:    b.representative,
					Open:     b.open,
					Deferred: b.deferred,
					Closed:   b.closed,
				})
			}
			slices.SortFunc(vals, func(a, b nitpicking.LabelValueCount) int {
				totalA := a.Open + a.Deferred + a.Closed
				totalB := b.Open + b.Deferred + b.Closed
				return cmp.Or(
					cmp.Compare(totalB, totalA),
					strings.Compare(a.Value, b.Value),
				)
			})
			summaries = append(summaries, nitpicking.LabelSummary{Key: key, Values: vals})
		}
		return nil
	})
	if err != nil {
		return nil, translateStoreError(err)
	}
	return summaries, nil
}

// GetRelationshipSummary returns grouped hierarchies, blocking chains, and related clusters (CORE-QUERY-008).
func (w *Workspace) GetRelationshipSummary(ctx context.Context) (nitpicking.RelationshipSummary, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.RelationshipSummary{}, err
	}
	var summary nitpicking.RelationshipSummary
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		_, _, nodes := buildTicketMap(mts, claims)
		summary = hierarchy.BuildRelationshipSummary(nodes)
		return nil
	})
	if err != nil {
		return nitpicking.RelationshipSummary{}, translateStoreError(err)
	}
	return summary, nil
}

// GetTicketTree returns a cycle-safe focused ancestry-and-descendant tree (CORE-QUERY-009).
func (w *Workspace) GetTicketTree(ctx context.Context, ticketID string, expandSiblings bool) (nitpicking.TicketTree, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.TicketTree{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.TicketTree{}, err
	}

	var tree nitpicking.TicketTree
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)
		if _, ok := mtMap[normID]; !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}
		children := hierarchy.ChildrenMap(nodes)
		fullTickets := make(map[string]nitpicking.Ticket, len(mts))
		for _, mt := range mts {
			fullTickets[mt.ID] = buildFullTicket(mt, mtMap, claimMap, nodes, children)
		}
		tree = hierarchy.BuildTicketTree(fullTickets, nodes, normID, expandSiblings)
		return nil
	})
	if err != nil {
		return nitpicking.TicketTree{}, translateStoreError(err)
	}
	return tree, nil
}

// GetDescendantProgress counts non-deleted descendants of ticketID by state (CORE-QUERY-011).
func (w *Workspace) GetDescendantProgress(ctx context.Context, ticketID string) (nitpicking.DescendantProgress, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.DescendantProgress{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.DescendantProgress{}, err
	}

	var prog nitpicking.DescendantProgress
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, _, nodes := buildTicketMap(mts, claims)
		if _, ok := mtMap[normID]; !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}
		prog = hierarchy.ComputeDescendantProgress(nodes, normID)
		return nil
	})
	if err != nil {
		return nitpicking.DescendantProgress{}, translateStoreError(err)
	}
	return prog, nil
}

// GetGraph returns the complete active relationship graph of non-deleted tickets (CORE-QUERY-012).
func (w *Workspace) GetGraph(ctx context.Context) (nitpicking.Graph, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.Graph{}, err
	}
	var graph nitpicking.Graph
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		_, _, nodes := buildTicketMap(mts, claims)
		graph = hierarchy.BuildGraph(nodes)
		return nil
	})
	if err != nil {
		return nitpicking.Graph{}, translateStoreError(err)
	}
	return graph, nil
}

// GetTally returns aggregate workspace counts across all non-deleted tickets (CORE-QUERY-013).
func (w *Workspace) GetTally(ctx context.Context) (nitpicking.Tally, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.Tally{}, err
	}
	var tally nitpicking.Tally
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		_, claimMap, nodes := buildTicketMap(mts, claims)
		reasonsCount := make(map[nitpicking.ReasonNotReady]int, 12)
		for _, r := range nitpicking.AllReasonsNotReady() {
			reasonsCount[r] = 0
		}

		for _, mt := range mts {
			tally.Total++
			switch mt.State {
			case nitpicking.StateOpen:
				tally.Open++
			case nitpicking.StateDeferred:
				tally.Deferred++
			case nitpicking.StateClosed:
				tally.Closed++
			}
			if _, claimed := claimMap[mt.ID]; claimed {
				tally.Claimed++
			}
			ready, reasons := hierarchy.EvaluateReadiness(nodes, mt.ID)
			if ready {
				tally.Ready++
			}
			for _, r := range reasons {
				reasonsCount[r]++
			}
		}
		tally.ReasonsNotReady = reasonsCount
		return nil
	})
	if err != nil {
		return nitpicking.Tally{}, translateStoreError(err)
	}
	return tally, nil
}
