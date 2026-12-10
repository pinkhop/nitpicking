package core

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/causaltree"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// Workspace is an open handle to a .np/ project workspace.
type Workspace struct {
	store        WorkspaceStore
	search       ForSearchingTickets
	ids          ForGeneratingIDs
	defaultClock ForReadingTime
	fixedTime    *time.Time
	clockFunc    func() time.Time
	closed       atomic.Bool
}

// Close releases all resources and locks held by this handle idempotently (CORE-ENV-005).
func (w *Workspace) Close() error {
	if w.closed.Swap(true) {
		return nil
	}
	return translateStoreError(w.store.Close())
}

func (w *Workspace) ensureOpen() error {
	if w.closed.Load() {
		return &nitpicking.Error{
			Category: nitpicking.ErrCategoryStorage,
			Message:  "workspace handle is closed",
		}
	}
	return nil
}

func (w *Workspace) now() (time.Time, error) {
	var raw time.Time
	switch {
	case w.fixedTime != nil:
		raw = *w.fixedTime
	case w.clockFunc != nil:
		raw = w.clockFunc()
	default:
		raw = w.defaultClock.Now()
	}
	return validation.ValidateAndFloorTimestamp(raw, "clock")
}

// WorkspaceInfo returns the workspace's canonical path, prefix, replica ID, and versions (CORE-ENV-006).
func (w *Workspace) WorkspaceInfo(ctx context.Context) (nitpicking.WorkspaceInfo, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.WorkspaceInfo{}, err
	}
	var info nitpicking.WorkspaceInfo
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		info = nitpicking.WorkspaceInfo{
			Path:            meta.Path,
			Prefix:          meta.Prefix,
			ReplicaID:       meta.ReplicaID,
			ContractVersion: nitpicking.ContractVersion,
			BundleVersion:   nitpicking.BundleVersion,
		}
		return nil
	})
	if err != nil {
		return nitpicking.WorkspaceInfo{}, translateStoreError(err)
	}
	return info, nil
}

// Reset atomically clears all durable operations, tickets, tombstones, comments,
// relationships, audit history, and active local claims while rotating replica_id,
// resetting HLC to (0, 0), and preserving the workspace's permanent prefix (CORE-ENV-009).
func (w *Workspace) Reset(ctx context.Context) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	newReplicaID, err := w.ids.NewReplicaID()
	if err != nil {
		return &nitpicking.Error{
			Category: nitpicking.ErrCategoryStorage,
			Message:  "failed to generate replica_id",
			Cause:    err,
		}
	}

	var meta WorkspaceMeta
	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		curMeta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		if err := tx.ReplaceAllState(nil, nil, nil); err != nil {
			return err
		}
		if err := tx.ClearAllClaims(); err != nil {
			return err
		}
		curMeta.ReplicaID = newReplicaID
		curMeta.HLC = nitpicking.HLC{}
		curMeta.MutationSeq++
		if err := tx.SetMeta(curMeta); err != nil {
			return err
		}
		meta = curMeta
		return nil
	})
	if err != nil {
		return translateStoreError(err)
	}

	return translateStoreError(w.search.RebuildIndex(ctx, meta.Path, meta.MutationSeq, nil))
}

func hashToken(token string) [32]byte {
	return sha256.Sum256([]byte(token))
}

func tokenMatches(rec ClaimRecord, token *string) bool {
	if token == nil {
		return false
	}
	digest := hashToken(*token)
	return subtle.ConstantTimeCompare(rec.TokenSHA256[:], digest[:]) == 1
}

func toHierarchyNode(mt MaterializedTicket, claimed bool) hierarchy.TicketNode {
	var parent *string
	if mt.Parent != nil {
		parent = new(*mt.Parent)
	}
	return hierarchy.TicketNode{
		ID:        mt.ID,
		Title:     mt.Title,
		Priority:  mt.Priority,
		State:     mt.State,
		Parent:    parent,
		Claimed:   claimed,
		BlockedBy: slices.Clone(mt.BlockedBy),
		RelatedTo: slices.Clone(mt.RelatedTo),
	}
}

func buildTicketMap(
	mts []MaterializedTicket,
	claims []ClaimRecord,
) (map[string]MaterializedTicket, map[string]ClaimRecord, map[string]hierarchy.TicketNode) {
	mtMap := make(map[string]MaterializedTicket, len(mts))
	for _, mt := range mts {
		mtMap[mt.ID] = mt
	}
	claimMap := make(map[string]ClaimRecord, len(claims))
	for _, c := range claims {
		claimMap[c.TicketID] = c
	}
	nodes := make(map[string]hierarchy.TicketNode, len(mts))
	for _, mt := range mts {
		_, claimed := claimMap[mt.ID]
		nodes[mt.ID] = toHierarchyNode(mt, claimed)
	}
	return mtMap, claimMap, nodes
}

func buildFullTicket(
	mt MaterializedTicket,
	mtMap map[string]MaterializedTicket,
	claimMap map[string]ClaimRecord,
	nodes map[string]hierarchy.TicketNode,
	childrenMap map[string][]string,
) nitpicking.Ticket {
	ready, reasons := hierarchy.EvaluateReadiness(nodes, mt.ID)

	labels := make([]nitpicking.Label, len(mt.Labels))
	for i, l := range mt.Labels {
		labels[i] = nitpicking.Label{Key: l.Key, Value: l.Value}
	}
	slices.SortFunc(labels, func(a, b nitpicking.Label) int {
		return strings.Compare(validation.LabelKeyFold(a.Key), validation.LabelKeyFold(b.Key))
	})

	blockedBy := make([]string, 0, len(mt.BlockedBy))
	for _, bID := range mt.BlockedBy {
		if _, ok := mtMap[bID]; ok {
			blockedBy = append(blockedBy, bID)
		}
	}
	slices.Sort(blockedBy)

	var blocks []string
	for id, other := range mtMap {
		if slices.Contains(other.BlockedBy, mt.ID) {
			blocks = append(blocks, id)
		}
	}
	slices.Sort(blocks)

	relatedSet := make(map[string]struct{})
	for _, rID := range mt.RelatedTo {
		if _, ok := mtMap[rID]; ok {
			relatedSet[rID] = struct{}{}
		}
	}
	for id, other := range mtMap {
		if slices.Contains(other.RelatedTo, mt.ID) {
			relatedSet[id] = struct{}{}
		}
	}
	relatedTo := slices.Sorted(maps.Keys(relatedSet))

	comments := slices.Clone(mt.Comments)
	var parent *string
	if mt.Parent != nil {
		parent = new(*mt.Parent)
	}

	claimRec, isClaimed := claimMap[mt.ID]
	var claimAuthor string
	var claimedAt *time.Time
	if isClaimed {
		claimAuthor = claimRec.Author
		t := claimRec.ClaimedAt
		claimedAt = &t
	}

	return nitpicking.Ticket{
		ID:                 mt.ID,
		Title:              mt.Title,
		Description:        mt.Description,
		AcceptanceCriteria: mt.AcceptanceCriteria,
		Priority:           mt.Priority,
		State:              mt.State,
		Author:             mt.Author,
		Parent:             parent,
		Labels:             labels,
		CreatedAt:          mt.CreatedAt,
		Ready:              ready,
		ReasonsNotReady:    reasons,
		Claimed:            isClaimed,
		ClaimAuthor:        claimAuthor,
		ClaimedAt:          claimedAt,
		BlockedBy:          blockedBy,
		Blocks:             blocks,
		RelatedTo:          relatedTo,
		Comments:           comments,
		ChildCount:         len(childrenMap[mt.ID]),
	}
}

func reducedToMaterialized(rt *causaltree.ReducedTicket) MaterializedTicket {
	labels := make([]MaterializedLabel, 0, len(rt.Labels))
	for _, folded := range slices.Sorted(maps.Keys(rt.Labels)) {
		lbl := rt.Labels[folded]
		labels = append(labels, MaterializedLabel{
			Key:       lbl.Key,
			KeyFold:   folded,
			Value:     lbl.Value,
			ValueNorm: validation.LabelValueComparisonKey(lbl.Value),
		})
	}
	var parent *string
	if rt.Parent != nil {
		parent = new(*rt.Parent)
	}
	return MaterializedTicket{
		ID:                  rt.ID,
		Title:               rt.Title,
		Description:         rt.Description,
		AcceptanceCriteria:  rt.AcceptanceCriteria,
		Priority:            rt.Priority,
		State:               rt.State,
		Author:              rt.Author,
		AuthorKey:           validation.AuthorComparisonKey(rt.Author),
		Parent:              parent,
		CreatedAt:           rt.CreatedAt,
		Labels:              labels,
		BlockedBy:           slices.Clone(rt.BlockedBy),
		RelatedTo:           slices.Clone(rt.RelatedTo),
		Comments:            slices.Clone(rt.Comments),
		CanonicalCreateOpID: rt.CanonicalCreateOpID,
		WinningFieldOpIDs:   maps.Clone(rt.WinningFieldOpIDs),
		WinningStateOpID:    rt.WinningStateOpID,
		SurvivingLabelOpIDs: cloneSliceMap(rt.SurvivingLabelOpIDs),
		SurvivingBlockedOps: cloneSliceMap(rt.SurvivingBlockedByOps),
		SurvivingRelatedOps: cloneSliceMap(rt.SurvivingRelatedToOps),
		LeafOpIDs:           slices.Clone(rt.LeafOpIDs),
		MaxOwnWallTime:      rt.MaxOwnWallTime,
	}
}

func cloneSliceMap(src map[string][]string) map[string][]string {
	if src == nil {
		return nil
	}
	dst := make(map[string][]string, len(src))
	for k, v := range src {
		dst[k] = slices.Clone(v)
	}
	return dst
}

func toSearchDocument(mt MaterializedTicket) SearchDocument {
	return SearchDocument{
		TicketID:           mt.ID,
		Title:              mt.Title,
		Description:        mt.Description,
		AcceptanceCriteria: mt.AcceptanceCriteria,
		State:              mt.State,
		Labels:             slices.Clone(mt.Labels),
		Comments:           slices.Clone(mt.Comments),
	}
}

func (w *Workspace) syncSearchDocs(ctx context.Context, meta WorkspaceMeta, upserts []MaterializedTicket, deletes []string) error {
	if len(upserts) == 0 && len(deletes) == 0 {
		return nil
	}
	for _, mt := range upserts {
		if err := w.search.UpsertDocument(ctx, meta.Path, meta.MutationSeq, toSearchDocument(mt)); err != nil {
			return translateStoreError(err)
		}
	}
	for _, id := range deletes {
		if err := w.search.DeleteDocument(ctx, meta.Path, meta.MutationSeq, id); err != nil {
			return translateStoreError(err)
		}
	}
	return nil
}

func (w *Workspace) rebuildSearchFromState(ctx context.Context, meta WorkspaceMeta, mts []MaterializedTicket) error {
	docs := make([]SearchDocument, len(mts))
	for i, mt := range mts {
		docs[i] = toSearchDocument(mt)
	}
	return translateStoreError(w.search.RebuildIndex(ctx, meta.Path, meta.MutationSeq, docs))
}

func (w *Workspace) ensureSearchFresh(ctx context.Context) (WorkspaceMeta, map[string]MaterializedTicket, map[string]ClaimRecord, error) {
	var meta WorkspaceMeta
	var mts []MaterializedTicket
	var claims []ClaimRecord
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		var err error
		meta, err = tx.GetMeta()
		if err != nil {
			return err
		}
		mts, err = tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err = tx.ListClaims()
		return err
	})
	if err != nil {
		return WorkspaceMeta{}, nil, nil, translateStoreError(err)
	}

	gen, err := w.search.GetGeneration(ctx, meta.Path)
	if err != nil {
		return WorkspaceMeta{}, nil, nil, translateStoreError(err)
	}
	if gen != meta.MutationSeq {
		if err := w.rebuildSearchFromState(ctx, meta, mts); err != nil {
			return WorkspaceMeta{}, nil, nil, err
		}
	}

	mtMap, claimMap, _ := buildTicketMap(mts, claims)
	return meta, mtMap, claimMap, nil
}

func matchesLabelFilters(labels []MaterializedLabel, filters []nitpicking.LabelFilter) bool {
	for _, f := range filters {
		foldKey := validation.LabelKeyFold(f.Key)
		matched := false
		for _, l := range labels {
			if l.KeyFold != foldKey {
				continue
			}
			if f.Wildcard || l.ValueNorm == validation.LabelValueComparisonKey(f.Value) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func validateLabelFilters(filters []nitpicking.LabelFilter, field string) error {
	for _, f := range filters {
		if err := validation.ValidateLabelFilter(f, field); err != nil {
			return err
		}
	}
	return nil
}

func appendLeafOp(mt *MaterializedTicket, opID string) {
	mt.LeafOpIDs = append(mt.LeafOpIDs, opID)
	slices.Sort(mt.LeafOpIDs)
}

func replaceLeafOp(mt *MaterializedTicket, retired []string, newOpID string) {
	if len(retired) > 0 {
		retiredSet := make(map[string]struct{}, len(retired))
		for _, id := range retired {
			retiredSet[id] = struct{}{}
		}
		filtered := mt.LeafOpIDs[:0]
		for _, id := range mt.LeafOpIDs {
			if _, drop := retiredSet[id]; !drop {
				filtered = append(filtered, id)
			}
		}
		mt.LeafOpIDs = filtered
	}
	if newOpID != "" {
		mt.LeafOpIDs = append(mt.LeafOpIDs, newOpID)
	}
	slices.Sort(mt.LeafOpIDs)
}
