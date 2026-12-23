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

	err = s.openWrite(ctx, shared, []string{pref}, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		mt, ok := rm.Reduced.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		kl := crdt.ASCIILower(key)
		if existingKey, exists := mt.LabelKeysLower[kl]; exists {
			// Idempotent no-op ONLY if exact key casing AND exact value match (NP-WRITES-012).
			if existingKey == key && mt.Labels[existingKey] == val {
				return nil
			}
		}
		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)
		if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.LabelSlots[kl], mt.CreateOpID), crdt.OpLabelSet, crdt.Payload{
			LabelKey:   key,
			LabelValue: val,
		}); err != nil {
			return err
		}
		return w.AppendOperations(emitter.ops, emitter.hlc)
	})
	return tid, key, val, err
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

	err = s.openWrite(ctx, shared, []string{pref}, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		mt, ok := rm.Reduced.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		kl := crdt.ASCIILower(key)
		storedKey, exists := mt.LabelKeysLower[kl]
		if !exists {
			return nil // Idempotent no-op.
		}
		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)
		if _, err := emitter.emitTicketOp(tid, slotWinningParent(mt.LabelSlots[kl], mt.CreateOpID), crdt.OpLabelRemove, crdt.Payload{
			LabelKey: storedKey,
		}); err != nil {
			return err
		}
		return w.AppendOperations(emitter.ops, emitter.hlc)
	})
	return tid, key, err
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
	err = s.openWrite(ctx, shared, []string{pref}, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		mt, ok := rm.Reduced.Tickets[tid]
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

		childrenMap := ComputeChildrenMap(rm.Reduced.Tickets)
		desc := CollectDescendants(tid, childrenMap)
		updated := []string{}
		skipped := []string{}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)

		for _, dID := range desc {
			dMT := rm.Reduced.Tickets[dID]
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

		if len(emitter.ops) > 0 {
			if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
				return err
			}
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
	err = s.openRead(ctx, req.Shared, nil, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		byKey := make(map[string]map[string]*LabelValueStat)
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if !MatchesHierarchyPresence(tv, rm, ancestors, descendants) {
				continue
			}
			for k, v := range tv.Labels {
				kl := crdt.ASCIILower(k)
				vals := byKey[kl]
				if vals == nil {
					vals = make(map[string]*LabelValueStat)
					byKey[kl] = vals
				}
				st := vals[v]
				if st == nil {
					st = &LabelValueStat{Value: v}
					vals[v] = st
				}
				st.Total++
				switch tv.State {
				case crdt.StateOpen:
					st.Open++
				case crdt.StateDeferred:
					st.Deferred++
				case crdt.StateClosed:
					st.Closed++
				}
			}
		}

		keys := make([]string, 0, len(byKey))
		for k := range byKey {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		out = make([]LabelListGroup, 0, len(keys))
		for _, k := range keys {
			valsMap := byKey[k]
			vals := make([]LabelValueStat, 0, len(valsMap))
			for _, st := range valsMap {
				vals = append(vals, *st)
			}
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
	err = s.openWrite(ctx, shared, []string{pref}, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		mt, ok := rm.Reduced.Tickets[tid]
		if !ok {
			return ticketNotFoundErr(tid)
		}
		existingCIDs := make(map[string]bool, len(mt.Comments))
		for _, c := range mt.Comments {
			existingCIDs[c.CommentID] = true
		}
		cid, err := GenerateCommentID(tid, existingCIDs, s.rng)
		if err != nil {
			return err
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)
		if _, err := emitter.emitTicketOp(tid, &mt.CreateOpID, crdt.OpCommentAdd, crdt.Payload{
			CommentID:       cid,
			CommentBody:     body,
			ObservedSlotOps: observedSlotOpsForComment(tid, mt, rm.Reduced),
		}); err != nil {
			return err
		}
		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		res = CommentAddResult{CommentID: cid, CreatedAtMS: nowMS}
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
	err = s.openRead(ctx, shared, []string{pref}, func(_ WorkspaceInfo, rm ReadModel, _ WorkspaceReader) error {
		tv, ok := rm.Tickets[tid]
		if !ok {
			return commentNotFoundErr(cid)
		}
		for _, c := range tv.Comments {
			if c.CommentID == cid {
				res = CommentMatch{TicketID: tid, Comment: c}
				return nil
			}
		}
		return commentNotFoundErr(cid)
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
	err = s.openRead(ctx, req.Shared, idPrefixes, func(_ WorkspaceInfo, rm ReadModel, r WorkspaceReader) error {
		if err := compiled.ValidateAgainstReadModel(rm); err != nil {
			return err
		}
		if ticketFilter != "" && rm.Tickets[ticketFilter] == nil {
			return ticketNotFoundErr(ticketFilter)
		}
		var treeSet map[string]bool
		if treeFilter != "" {
			if rm.Tickets[treeFilter] == nil {
				return ticketNotFoundErr(treeFilter)
			}
			childrenMap := ComputeChildrenMap(rm.Reduced.Tickets)
			desc := CollectDescendants(treeFilter, childrenMap)
			treeSet = make(map[string]bool, 1+len(desc))
			treeSet[treeFilter] = true
			for _, id := range desc {
				treeSet[id] = true
			}
		}
		var relSet map[string]bool
		if relFilter != "" {
			rtv := rm.Tickets[relFilter]
			if rtv == nil {
				return ticketNotFoundErr(relFilter)
			}
			relSet = make(map[string]bool, len(rtv.RelatedTo))
			for _, id := range rtv.RelatedTo {
				relSet[id] = true
			}
		}

		matchedCIDs, err := r.SearchComments(req.Query)
		if err != nil {
			return err
		}
		matchedSet := make(map[string]bool, len(matchedCIDs))
		for _, id := range matchedCIDs {
			matchedSet[id] = true
		}

		qFold := strings.ToLower(req.Query)
		for _, tid := range rm.OrderedIDs {
			tv := rm.Tickets[tid]
			if ticketFilter != "" && tid != ticketFilter {
				continue
			}
			if treeSet != nil && !treeSet[tid] {
				continue
			}
			if relSet != nil && !relSet[tid] {
				continue
			}
			if !compiled.Matches(tv, rm) {
				continue
			}
			for _, c := range tv.Comments {
				if authorLower != "" && crdt.ASCIILower(c.Author) != authorLower {
					continue
				}
				if matchedSet[c.CommentID] || strings.Contains(strings.ToLower(c.Body), qFold) || strings.Contains(strings.ToLower(c.Author), qFold) {
					matches = append(matches, CommentMatch{
						TicketID:      tid,
						Comment:       c,
						MatchedAuthor: strings.Contains(strings.ToLower(c.Author), qFold),
					})
				}
			}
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
