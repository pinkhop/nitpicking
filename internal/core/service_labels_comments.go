package core

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// LabelPropagateResult holds the result of label propagate (NP-CMD-LABEL-003).
type LabelPropagateResult struct {
	Key        string
	Value      string
	UpdatedIDs []string
	SkippedIDs []string
}

// LabelValueStat holds usage counts for one label value (NP-CMD-LABEL-004).
type LabelValueStat struct {
	Value    string
	Total    int
	Open     int
	Deferred int
	Closed   int
}

// LabelListRequest holds inputs for label list (NP-CMD-LABEL-004).
type LabelListRequest struct {
	Shared      SharedOptions
	Ancestors   []string
	Descendants []string
}

// LabelListGroup holds all value stats for one lowercased label key.
type LabelListGroup struct {
	Key    string
	Values []LabelValueStat
}

// CommentAddResult holds the result of comment add (NP-CMD-COMMENT-001).
type CommentAddResult struct {
	CommentID   string
	CreatedAtMS int64
}

// CommentMatch is one result from comment show or comment search (NP-CMD-COMMENT-002..003).
type CommentMatch struct {
	TicketID      string
	Comment       CommentView
	MatchedAuthor bool
}

// CommentSearchRequest holds inputs for comment search (NP-CMD-COMMENT-003).
type CommentSearchRequest struct {
	Shared           SharedOptions
	Query            string
	TicketID         string
	TicketIDSet      bool
	CommentAuthor    string
	CommentAuthorSet bool
	Labels           []string
	Parent           string
	ParentSet        bool
	Ancestors        []string
	Descendants      []string
	States           []string
	Priorities       []string
	Claimed          bool
	Unclaimed        bool
	Ready            bool
	NotReady         bool
	CreatedBy        string
	CreatedBySet     bool
	Tree             string
	TreeSet          bool
	RelatedTo        string
	RelatedToSet     bool
}

// LabelSet attaches or replaces a workspace-owned key:value label on a ticket (NP-CMD-LABEL-001).
func (s *Service) LabelSet(ctx context.Context, shared SharedOptions, rawLabel, rawTicketID string) (string, string, string, error) {
	author, err := requireAuthor(shared)
	if err != nil {
		return "", "", "", err
	}
	key, val, err := ParseLabelAssignment(rawLabel)
	if err != nil {
		return "", "", "", err
	}
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return "", "", "", err
	}

	err = s.openWrite(ctx, shared, []string{pref}, func(w WriteSession) error {
		mt, err := requireMaterializedTicket(w, tid)
		if err != nil {
			return err
		}
		kl := crdt.ASCIILower(key)
		if existingKey, exists := mt.LabelKeysLower[kl]; exists {
			// Idempotent no-op ONLY if exact key casing AND exact value match (NP-WRITES-012).
			if existingKey == key && mt.Labels[existingKey] == val {
				return nil
			}
		}
		emitter := s.newEmitter(w, author)
		if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.LabelSlots[kl], mt.CreateOpID), crdt.OpLabelSet, crdt.Payload{
			LabelKey:   key,
			LabelValue: val,
		}); err != nil {
			return err
		}
		return emitter.appendTo(w)
	})
	if err != nil {
		return "", "", "", err
	}
	return tid, key, val, nil
}

// LabelRemove removes a label key from a ticket ASCII case-insensitively (NP-CMD-LABEL-002).
func (s *Service) LabelRemove(ctx context.Context, shared SharedOptions, rawKey, rawTicketID string) (string, string, error) {
	author, err := requireAuthor(shared)
	if err != nil {
		return "", "", err
	}
	key, err := ParseLabelKeyForUser(rawKey)
	if err != nil {
		return "", "", err
	}
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return "", "", err
	}

	err = s.openWrite(ctx, shared, []string{pref}, func(w WriteSession) error {
		mt, err := requireMaterializedTicket(w, tid)
		if err != nil {
			return err
		}
		kl := crdt.ASCIILower(key)
		storedKey, exists := mt.LabelKeysLower[kl]
		if !exists {
			return nil // Idempotent no-op.
		}
		emitter := s.newEmitter(w, author)
		if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.LabelSlots[kl], mt.CreateOpID), crdt.OpLabelRemove, crdt.Payload{
			LabelKey: storedKey,
		}); err != nil {
			return err
		}
		return emitter.appendTo(w)
	})
	if err != nil {
		return "", "", err
	}
	return tid, key, nil
}

// LabelPropagate propagates a parent ticket's label down to descendants (NP-CMD-LABEL-003).
func (s *Service) LabelPropagate(ctx context.Context, shared SharedOptions, rawKey, rawTicketID string) (LabelPropagateResult, error) {
	author, err := requireAuthor(shared)
	if err != nil {
		return LabelPropagateResult{}, err
	}
	key, err := ParseLabelKeyForUser(rawKey)
	if err != nil {
		return LabelPropagateResult{}, err
	}
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return LabelPropagateResult{}, err
	}

	var res LabelPropagateResult
	err = s.openWrite(ctx, shared, []string{pref}, func(w WriteSession) error {
		subtree, err := requireSubtree(w, tid)
		if err != nil {
			return err
		}
		childrenMap := computeStoredChildrenMap(subtree)
		desc := CollectDescendants(tid, childrenMap)

		reduced, err := reduceScopedTickets(w, append([]string{tid}, desc...), false)
		if err != nil {
			return err
		}
		mt, ok := reduced.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		kl := crdt.ASCIILower(key)
		storedKey, exists := mt.LabelKeysLower[kl]
		if !exists {
			return NewError(CategoryValidationError, "missing_label", "Label not present on ticket",
				fmt.Sprintf("ticket %s does not have label %q", tid, key))
		}
		val := mt.Labels[storedKey]

		updated := []string{}
		skipped := []string{}

		emitter := s.newEmitter(w, author)

		for _, dID := range desc {
			dMT := reduced.Tickets[dID]
			if dKey, dHas := dMT.LabelKeysLower[kl]; dHas && dMT.Labels[dKey] == val {
				skipped = append(skipped, dID)
				continue
			}
			updated = append(updated, dID)
			if _, err := emitter.emitTicketOp(dID, slotWinningParent(dMT.LabelSlots[kl], dMT.CreateOpID), crdt.OpLabelSet, crdt.Payload{
				LabelKey:   storedKey,
				LabelValue: val,
			}); err != nil {
				return err
			}
		}

		if err := emitter.appendTo(w); err != nil {
			return err
		}
		res = LabelPropagateResult{
			Key:        storedKey,
			Value:      val,
			UpdatedIDs: updated,
			SkippedIDs: skipped,
		}
		return nil
	})
	return res, err
}

// LabelList discovers all in-use lowercase label keys and value usage counts (NP-CMD-LABEL-004).
func (s *Service) LabelList(ctx context.Context, req LabelListRequest) ([]LabelListGroup, error) {
	ancestors, err := ParseHierarchyPresence("ancestors", req.Ancestors)
	if err != nil {
		return nil, err
	}
	descendants, err := ParseHierarchyPresence("descendants", req.Descendants)
	if err != nil {
		return nil, err
	}

	var out []LabelListGroup
	err = s.openRead(ctx, req.Shared, nil, func(r ReadSession) error {
		counts, err := r.ListLabels(toPresenceFilter(ancestors), toPresenceFilter(descendants))
		if err != nil {
			return err
		}
		byKey := make(map[string][]LabelValueStat)
		for _, sc := range counts {
			byKey[sc.KeyLower] = append(byKey[sc.KeyLower], LabelValueStat{
				Value:    sc.Value,
				Total:    sc.Total,
				Open:     sc.Open,
				Deferred: sc.Deferred,
				Closed:   sc.Closed,
			})
		}

		keys := make([]string, 0, len(byKey))
		for k := range byKey {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		out = make([]LabelListGroup, 0, len(keys))
		for _, k := range keys {
			vals := byKey[k]
			slices.SortFunc(vals, func(a, b LabelValueStat) int {
				if c := cmp.Compare(b.Total, a.Total); c != 0 {
					return c
				}
				return strings.Compare(a.Value, b.Value)
			})
			out = append(out, LabelListGroup{Key: k, Values: vals})
		}
		return nil
	})
	return out, err
}

// CommentAdd appends an immutable comment to any non-deleted ticket (NP-CMD-COMMENT-001).
func (s *Service) CommentAdd(ctx context.Context, shared SharedOptions, rawTicketID, body string) (CommentAddResult, error) {
	author, err := requireAuthor(shared)
	if err != nil {
		return CommentAddResult{}, err
	}
	pref, tid, err := ParseTicketID(rawTicketID)
	if err != nil {
		return CommentAddResult{}, err
	}
	if err := crdt.ValidateCommentBody(body); err != nil {
		return CommentAddResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid comment body", err.Error())
	}

	var res CommentAddResult
	err = s.openWrite(ctx, shared, []string{pref}, func(w WriteSession) error {
		mt, observedSlotOps, err := requireTicketForComment(w, tid)
		if err != nil {
			return err
		}
		emitter := s.newEmitter(w, author)
		cid, err := emitter.emitComment(mt, body, observedSlotOps)
		if err != nil {
			return err
		}
		if err := emitter.appendTo(w); err != nil {
			return err
		}
		res = CommentAddResult{CommentID: cid, CreatedAtMS: emitter.nowMS}
		return nil
	})
	return res, err
}

// CommentShow retrieves a single comment and its owning ticket ID (NP-CMD-COMMENT-002).
func (s *Service) CommentShow(ctx context.Context, shared SharedOptions, rawCommentID string) (CommentMatch, error) {
	pref, tid, cid, err := ParseCommentID(rawCommentID)
	if err != nil {
		return CommentMatch{}, err
	}

	var res CommentMatch
	err = s.openRead(ctx, shared, []string{pref}, func(r ReadSession) error {
		c, found, err := r.GetComment(cid)
		if err != nil {
			return err
		}
		if !found || c.TicketID != tid {
			return commentNotFoundErr(cid)
		}
		tickets, err := r.GetTickets([]string{tid})
		if err != nil {
			return err
		}
		if _, ok := tickets[tid]; !ok {
			return commentNotFoundErr(cid)
		}
		divs := slices.Clone(c.PossiblyDivergedSlots)
		if divs == nil {
			divs = []string{}
		}
		res = CommentMatch{
			TicketID: tid,
			Comment: CommentView{
				CommentID:             c.CommentID,
				Author:                c.Author,
				Body:                  c.Body,
				CreatedAtMS:           int64(c.CreatedAtMS), // #nosec G115 -- validated <= MaxSafeUint
				PossiblyDivergedSlots: divs,
			},
		}
		return nil
	})
	return res, err
}

// CommentSearch searches comment bodies and authors with structural filters (NP-CMD-COMMENT-003).
func (s *Service) CommentSearch(ctx context.Context, req CommentSearchRequest) ([]CommentMatch, error) {
	if err := validateSearchQuery(req.Query); err != nil {
		return nil, err
	}
	var authorLower string
	if req.CommentAuthorSet || req.CommentAuthor != "" {
		if err := crdt.ValidateAuthor(req.CommentAuthor); err != nil {
			return nil, NewError(CategoryValidationError, "invalid_value", "Invalid --comment-author", err.Error())
		}
		authorLower = crdt.ASCIILower(req.CommentAuthor)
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

	idPrefixes := compiled.IDPrefixes()
	var ticketFilter, treeFilter, relFilter string
	if req.TicketIDSet || req.TicketID != "" {
		p, norm, err := ParseTicketID(req.TicketID)
		if err != nil {
			return nil, err
		}
		idPrefixes = append(idPrefixes, p)
		ticketFilter = norm
	}
	if req.TreeSet || req.Tree != "" {
		p, norm, err := ParseTicketID(req.Tree)
		if err != nil {
			return nil, err
		}
		idPrefixes = append(idPrefixes, p)
		treeFilter = norm
	}
	if req.RelatedToSet || req.RelatedTo != "" {
		p, norm, err := ParseTicketID(req.RelatedTo)
		if err != nil {
			return nil, err
		}
		idPrefixes = append(idPrefixes, p)
		relFilter = norm
	}

	var matches []CommentMatch
	err = s.openRead(ctx, req.Shared, idPrefixes, func(r ReadSession) error {
		if err := compiled.ValidateParentExists(r); err != nil {
			return err
		}

		var scopedSet map[string]bool
		hasScope := false
		intersectScope := func(next map[string]bool) {
			if !hasScope {
				scopedSet = next
				hasScope = true
				return
			}
			for id := range scopedSet {
				if !next[id] {
					delete(scopedSet, id)
				}
			}
		}

		if ticketFilter != "" {
			got, err := r.GetTickets([]string{ticketFilter})
			if err != nil {
				return err
			}
			if _, ok := got[ticketFilter]; !ok {
				return ticketNotFoundErr(ticketFilter)
			}
			intersectScope(map[string]bool{ticketFilter: true})
		}
		if treeFilter != "" {
			subtree, err := r.LoadSubtrees([]string{treeFilter}, 0)
			if err != nil {
				return err
			}
			if _, ok := subtree[treeFilter]; !ok {
				return ticketNotFoundErr(treeFilter)
			}
			treeSet := make(map[string]bool, len(subtree))
			for id := range subtree {
				treeSet[id] = true
			}
			intersectScope(treeSet)
		}
		if relFilter != "" {
			got, err := r.GetTickets([]string{relFilter})
			if err != nil {
				return err
			}
			if _, ok := got[relFilter]; !ok {
				return ticketNotFoundErr(relFilter)
			}
			rels, err := r.LoadRelationships([]string{relFilter})
			if err != nil {
				return err
			}
			relSet := make(map[string]bool, len(rels[relFilter].RelatedTo))
			for _, id := range rels[relFilter].RelatedTo {
				relSet[id] = true
			}
			intersectScope(relSet)
		}

		tq, possible := narrowReadyTicketQuery(compiled.ToTicketQuery(), req.Ready, req.NotReady)
		if !possible {
			return nil
		}

		cq := CommentQuery{
			SearchQuery:  req.Query,
			TicketFilter: tq,
		}
		if authorLower != "" {
			cq.CommentAuthorLower = new(authorLower)
		}
		if hasScope {
			scopedIDs := sortedKeys(scopedSet)
			if len(scopedIDs) == 0 {
				return nil
			}
			cq.TicketIDs = scopedIDs
		}

		storedComments, err := r.SearchComments(cq)
		if err != nil {
			return err
		}
		if len(storedComments) == 0 {
			return nil
		}

		var ownerViews map[string]*TicketView
		if req.Ready || req.NotReady {
			ownerIDSet := make(map[string]bool, len(storedComments))
			for _, c := range storedComments {
				ownerIDSet[c.TicketID] = true
			}
			ownersMap, err := r.GetTickets(sortedKeys(ownerIDSet))
			if err != nil {
				return err
			}
			ownerSlice := make([]StoredTicket, 0, len(ownersMap))
			for _, st := range ownersMap {
				ownerSlice = append(ownerSlice, st)
			}
			ownerViews, err = hydrateTicketViews(r, ownerSlice, hydrateOptions{
				includeClaims:    true,
				includeReadiness: true,
			})
			if err != nil {
				return err
			}
		}

		for _, c := range storedComments {
			if ownerViews != nil {
				tv := ownerViews[c.TicketID]
				if tv == nil || !compiled.MatchesReady(tv) {
					continue
				}
			}
			divs := slices.Clone(c.PossiblyDivergedSlots)
			if divs == nil {
				divs = []string{}
			}
			matches = append(matches, CommentMatch{
				TicketID: c.TicketID,
				Comment: CommentView{
					CommentID:             c.CommentID,
					Author:                c.Author,
					Body:                  c.Body,
					CreatedAtMS:           int64(c.CreatedAtMS), // #nosec G115 -- validated <= MaxSafeUint
					PossiblyDivergedSlots: divs,
				},
				MatchedAuthor: matchesUnicode61Query(req.Query, c.Author),
			})
		}
		slices.SortFunc(matches, func(a, b CommentMatch) int {
			if c := cmp.Compare(a.Comment.CreatedAtMS, b.Comment.CreatedAtMS); c != 0 {
				return c
			}
			if c := strings.Compare(a.TicketID, b.TicketID); c != 0 {
				return c
			}
			return strings.Compare(a.Comment.CommentID, b.Comment.CommentID)
		})
		return nil
	})
	return matches, err
}
