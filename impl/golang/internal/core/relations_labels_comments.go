package core

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/causaltree"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// AddRelationship adds a directional blocked_by/blocks or symmetric related_to link (CORE-TICKET-018, CORE-TICKET-019).
func (w *Workspace) AddRelationship(
	ctx context.Context,
	sourceID string,
	relType nitpicking.RelationshipType,
	targetID string,
	author string,
) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return err
	}
	if _, err := validation.ParseTicketID(sourceID, "", "source_id"); err != nil {
		return err
	}
	if _, err := validation.ParseTicketID(targetID, "", "target_id"); err != nil {
		return err
	}
	if relType != nitpicking.RelBlockedBy && relType != nitpicking.RelBlocks && relType != nitpicking.RelRelatedTo {
		return validation.NewError("rel_type", "rel_type must be blocked_by, blocks, or related_to")
	}

	now, err := w.now()
	if err != nil {
		return err
	}
	nowMS := now.UnixMilli()

	var upserts []MaterializedTicket
	var metaAfter WorkspaceMeta

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normSource, err := validation.ParseTicketID(sourceID, meta.Prefix, "source_id")
		if err != nil {
			return err
		}
		normTarget, err := validation.ParseTicketID(targetID, meta.Prefix, "target_id")
		if err != nil {
			return err
		}

		srcMT, srcOK, err := tx.GetTicket(normSource)
		if err != nil {
			return err
		}
		if !srcOK {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "source ticket not found", TicketIDs: []string{normSource}}
		}
		tgtMT, tgtOK, err := tx.GetTicket(normTarget)
		if err != nil {
			return err
		}
		if !tgtOK {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "target ticket not found", TicketIDs: []string{normTarget}}
		}
		if normSource == normTarget {
			return validation.NewError("target_id", "ticket cannot have a relationship with itself")
		}

		wireRel := relType
		ownerMT := srcMT
		otherMT := tgtMT
		if relType == nitpicking.RelBlocks {
			wireRel = nitpicking.RelBlockedBy
			ownerMT = tgtMT
			otherMT = srcMT
		}

		if wireRel == nitpicking.RelBlockedBy {
			if slices.Contains(ownerMT.BlockedBy, otherMT.ID) {
				return nil
			}
			opID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			op := nitpicking.Operation{
				OpID:         opID,
				CausalParent: new(ownerMT.CanonicalCreateOpID),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     ownerMT.ID,
				OpType:       nitpicking.OpRelAdd,
				Payload:      nitpicking.RelAddPayload{RelType: nitpicking.RelBlockedBy, TargetID: otherMT.ID},
			}
			ownerMT.BlockedBy = append(ownerMT.BlockedBy, otherMT.ID)
			slices.Sort(ownerMT.BlockedBy)
			if ownerMT.SurvivingBlockedOps == nil {
				ownerMT.SurvivingBlockedOps = make(map[string][]string)
			}
			ownerMT.SurvivingBlockedOps[otherMT.ID] = append(ownerMT.SurvivingBlockedOps[otherMT.ID], opID)
			appendLeafOp(&ownerMT, opID)
			if now.After(ownerMT.MaxOwnWallTime) {
				ownerMT.MaxOwnWallTime = now
			}
			if err := tx.AppendOperations([]nitpicking.Operation{op}); err != nil {
				return err
			}
			if err := tx.UpsertTicket(ownerMT); err != nil {
				return err
			}
			meta.MutationSeq++
			if err := tx.SetMeta(meta); err != nil {
				return err
			}
			metaAfter = meta
			upserts = []MaterializedTicket{ownerMT}
			return nil
		}

		// Symmetric related_to: active if either endpoint has a surviving rel_add targeting the other.
		if slices.Contains(ownerMT.RelatedTo, otherMT.ID) || slices.Contains(otherMT.RelatedTo, ownerMT.ID) {
			return nil
		}
		opID, err := w.ids.NewOpID()
		if err != nil {
			return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
		}
		meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
		op := nitpicking.Operation{
			OpID:         opID,
			CausalParent: new(ownerMT.CanonicalCreateOpID),
			ReplicaID:    meta.ReplicaID,
			HLC:          meta.HLC,
			WallTime:     now,
			Author:       author,
			TicketID:     ownerMT.ID,
			OpType:       nitpicking.OpRelAdd,
			Payload:      nitpicking.RelAddPayload{RelType: nitpicking.RelRelatedTo, TargetID: otherMT.ID},
		}
		ownerMT.RelatedTo = append(ownerMT.RelatedTo, otherMT.ID)
		slices.Sort(ownerMT.RelatedTo)
		if ownerMT.SurvivingRelatedOps == nil {
			ownerMT.SurvivingRelatedOps = make(map[string][]string)
		}
		ownerMT.SurvivingRelatedOps[otherMT.ID] = append(ownerMT.SurvivingRelatedOps[otherMT.ID], opID)
		appendLeafOp(&ownerMT, opID)
		if now.After(ownerMT.MaxOwnWallTime) {
			ownerMT.MaxOwnWallTime = now
		}
		if err := tx.AppendOperations([]nitpicking.Operation{op}); err != nil {
			return err
		}
		if err := tx.UpsertTicket(ownerMT); err != nil {
			return err
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		upserts = []MaterializedTicket{ownerMT}
		return nil
	})
	if err != nil {
		return translateStoreError(err)
	}
	return w.syncSearchDocs(ctx, metaAfter, upserts, nil)
}

// RemoveRelationship removes a directional blocked_by/blocks or symmetric related_to link (CORE-TICKET-018, CORE-CRDT-002).
func (w *Workspace) RemoveRelationship(
	ctx context.Context,
	sourceID string,
	relType nitpicking.RelationshipType,
	targetID string,
	author string,
) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return err
	}
	if _, err := validation.ParseTicketID(sourceID, "", "source_id"); err != nil {
		return err
	}
	if _, err := validation.ParseTicketID(targetID, "", "target_id"); err != nil {
		return err
	}
	if relType != nitpicking.RelBlockedBy && relType != nitpicking.RelBlocks && relType != nitpicking.RelRelatedTo {
		return validation.NewError("rel_type", "rel_type must be blocked_by, blocks, or related_to")
	}

	now, err := w.now()
	if err != nil {
		return err
	}
	nowMS := now.UnixMilli()

	var upserts []MaterializedTicket
	var metaAfter WorkspaceMeta

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normSource, err := validation.ParseTicketID(sourceID, meta.Prefix, "source_id")
		if err != nil {
			return err
		}
		normTarget, err := validation.ParseTicketID(targetID, meta.Prefix, "target_id")
		if err != nil {
			return err
		}

		srcMT, srcOK, err := tx.GetTicket(normSource)
		if err != nil {
			return err
		}
		if !srcOK {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "source ticket not found", TicketIDs: []string{normSource}}
		}
		tgtMT, tgtOK, err := tx.GetTicket(normTarget)
		if err != nil {
			return err
		}
		if !tgtOK {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "target ticket not found", TicketIDs: []string{normTarget}}
		}
		if normSource == normTarget {
			return validation.NewError("target_id", "ticket cannot have a relationship with itself")
		}

		if relType == nitpicking.RelBlockedBy || relType == nitpicking.RelBlocks {
			ownerMT := srcMT
			otherID := tgtMT.ID
			if relType == nitpicking.RelBlocks {
				ownerMT = tgtMT
				otherID = srcMT.ID
			}
			surviving := slices.Clone(ownerMT.SurvivingBlockedOps[otherID])
			if len(surviving) == 0 {
				return nil
			}
			slices.Sort(surviving)
			ops := make([]nitpicking.Operation, 0, len(surviving))
			for _, parentOpID := range surviving {
				opID, err := w.ids.NewOpID()
				if err != nil {
					return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
				}
				meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
				ops = append(ops, nitpicking.Operation{
					OpID:         opID,
					CausalParent: new(parentOpID),
					ReplicaID:    meta.ReplicaID,
					HLC:          meta.HLC,
					WallTime:     now,
					Author:       author,
					TicketID:     ownerMT.ID,
					OpType:       nitpicking.OpRelRemove,
					Payload:      nitpicking.RelRemovePayload{RelType: nitpicking.RelBlockedBy, TargetID: otherID},
				})
				replaceLeafOp(&ownerMT, []string{parentOpID}, opID)
			}
			delete(ownerMT.SurvivingBlockedOps, otherID)
			ownerMT.BlockedBy = slices.DeleteFunc(ownerMT.BlockedBy, func(id string) bool { return id == otherID })
			if now.After(ownerMT.MaxOwnWallTime) {
				ownerMT.MaxOwnWallTime = now
			}
			if err := tx.AppendOperations(ops); err != nil {
				return err
			}
			if err := tx.UpsertTicket(ownerMT); err != nil {
				return err
			}
			meta.MutationSeq++
			if err := tx.SetMeta(meta); err != nil {
				return err
			}
			metaAfter = meta
			upserts = []MaterializedTicket{ownerMT}
			return nil
		}

		// Symmetric related_to: retire surviving rel_add leaves on both endpoints in (ticket_id, causal_parent) order.
		type relLeaf struct {
			ticketID string
			targetID string
			opID     string
		}
		var leaves []relLeaf
		for _, opID := range srcMT.SurvivingRelatedOps[tgtMT.ID] {
			leaves = append(leaves, relLeaf{ticketID: srcMT.ID, targetID: tgtMT.ID, opID: opID})
		}
		for _, opID := range tgtMT.SurvivingRelatedOps[srcMT.ID] {
			leaves = append(leaves, relLeaf{ticketID: tgtMT.ID, targetID: srcMT.ID, opID: opID})
		}
		if len(leaves) == 0 {
			return nil
		}
		slices.SortFunc(leaves, func(a, b relLeaf) int {
			return cmp.Or(strings.Compare(a.ticketID, b.ticketID), strings.Compare(a.opID, b.opID))
		})

		var ops []nitpicking.Operation
		srcModified := false
		tgtModified := false
		for _, leaf := range leaves {
			opID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			ops = append(ops, nitpicking.Operation{
				OpID:         opID,
				CausalParent: new(leaf.opID),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     leaf.ticketID,
				OpType:       nitpicking.OpRelRemove,
				Payload:      nitpicking.RelRemovePayload{RelType: nitpicking.RelRelatedTo, TargetID: leaf.targetID},
			})
			if leaf.ticketID == srcMT.ID {
				replaceLeafOp(&srcMT, []string{leaf.opID}, opID)
				if now.After(srcMT.MaxOwnWallTime) {
					srcMT.MaxOwnWallTime = now
				}
				srcModified = true
			} else {
				replaceLeafOp(&tgtMT, []string{leaf.opID}, opID)
				if now.After(tgtMT.MaxOwnWallTime) {
					tgtMT.MaxOwnWallTime = now
				}
				tgtModified = true
			}
		}

		if err := tx.AppendOperations(ops); err != nil {
			return err
		}
		if srcModified {
			delete(srcMT.SurvivingRelatedOps, tgtMT.ID)
			srcMT.RelatedTo = slices.DeleteFunc(srcMT.RelatedTo, func(id string) bool { return id == tgtMT.ID })
			if err := tx.UpsertTicket(srcMT); err != nil {
				return err
			}
			upserts = append(upserts, srcMT)
		}
		if tgtModified {
			delete(tgtMT.SurvivingRelatedOps, srcMT.ID)
			tgtMT.RelatedTo = slices.DeleteFunc(tgtMT.RelatedTo, func(id string) bool { return id == srcMT.ID })
			if err := tx.UpsertTicket(tgtMT); err != nil {
				return err
			}
			upserts = append(upserts, tgtMT)
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		return nil
	})
	if err != nil {
		return translateStoreError(err)
	}
	return w.syncSearchDocs(ctx, metaAfter, upserts, nil)
}

// SetLabel attaches or replaces a key:value label on a ticket (CORE-TICKET-021, CORE-TICKET-025).
func (w *Workspace) SetLabel(ctx context.Context, ticketID, key, value, author string) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return err
	}
	if err := validation.ValidateLabelKey(key, "key"); err != nil {
		return err
	}
	if err := validation.ValidateLabelValue(value, "value"); err != nil {
		return err
	}

	now, err := w.now()
	if err != nil {
		return err
	}
	nowMS := now.UnixMilli()

	var updatedMT MaterializedTicket
	var metaAfter WorkspaceMeta
	var mutated bool

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		mt, ok, err := tx.GetTicket(normID)
		if err != nil {
			return err
		}
		if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}

		ops, err := applySetLabelOnTicket(tx, &meta, &mt, key, value, author, now, nowMS, w.ids)
		if err != nil {
			return err
		}
		if len(ops) == 0 {
			return nil
		}
		mutated = true
		if err := tx.AppendOperations(ops); err != nil {
			return err
		}
		if err := tx.UpsertTicket(mt); err != nil {
			return err
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		updatedMT = mt
		return nil
	})
	if err != nil {
		return translateStoreError(err)
	}
	if mutated {
		return w.syncSearchDocs(ctx, metaAfter, []MaterializedTicket{updatedMT}, nil)
	}
	return nil
}

func applySetLabelOnTicket(
	tx ReadTx,
	meta *WorkspaceMeta,
	mt *MaterializedTicket,
	key, value, author string,
	now time.Time,
	nowMS int64,
	ids ForGeneratingIDs,
) ([]nitpicking.Operation, error) {
	folded := validation.LabelKeyFold(key)
	surviving := slices.Clone(mt.SurvivingLabelOpIDs[folded])

	// CORE-TICKET-025: exact key & exact value already stored (with single surviving leaf) is a no-op.
	if len(surviving) == 1 {
		for _, lbl := range mt.Labels {
			if lbl.KeyFold == folded && lbl.Key == key && lbl.Value == value {
				return nil, nil
			}
		}
	}

	var storedKeyByOp map[string]string
	winningParent := mt.CanonicalCreateOpID
	var nonWinning []string
	if len(surviving) > 0 {
		tOps, err := tx.ListTicketOperations(mt.ID)
		if err != nil {
			return nil, err
		}
		opByID := make(map[string]nitpicking.Operation, len(tOps))
		storedKeyByOp = make(map[string]string, len(tOps))
		for _, op := range tOps {
			opByID[op.OpID] = op
			if op.OpType == nitpicking.OpLabelSet {
				if lp, ok := op.Payload.(nitpicking.LabelSetPayload); ok {
					storedKeyByOp[op.OpID] = lp.Key
				}
			}
		}
		slices.SortFunc(surviving, func(a, b string) int {
			return nitpicking.CompareOperationStamp(opByID[a], opByID[b])
		})
		winningParent = surviving[len(surviving)-1]
		if len(surviving) > 1 {
			nonWinning = slices.Clone(surviving[:len(surviving)-1])
			slices.Sort(nonWinning)
		}
	}

	var ops []nitpicking.Operation
	setOpID, err := ids.NewOpID()
	if err != nil {
		return nil, &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
	}
	meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
	ops = append(ops, nitpicking.Operation{
		OpID:         setOpID,
		CausalParent: new(winningParent),
		ReplicaID:    meta.ReplicaID,
		HLC:          meta.HLC,
		WallTime:     now,
		Author:       author,
		TicketID:     mt.ID,
		OpType:       nitpicking.OpLabelSet,
		Payload:      nitpicking.LabelSetPayload{Key: key, Value: value},
	})
	replaceLeafOp(mt, []string{winningParent}, setOpID)

	for _, loserOpID := range nonWinning {
		remOpID, err := ids.NewOpID()
		if err != nil {
			return nil, &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
		}
		meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
		retiredKey := storedKeyByOp[loserOpID]
		if retiredKey == "" {
			retiredKey = key
		}
		ops = append(ops, nitpicking.Operation{
			OpID:         remOpID,
			CausalParent: new(loserOpID),
			ReplicaID:    meta.ReplicaID,
			HLC:          meta.HLC,
			WallTime:     now,
			Author:       author,
			TicketID:     mt.ID,
			OpType:       nitpicking.OpLabelRemove,
			Payload:      nitpicking.LabelRemovePayload{Key: retiredKey},
		})
		replaceLeafOp(mt, []string{loserOpID}, remOpID)
	}

	if mt.SurvivingLabelOpIDs == nil {
		mt.SurvivingLabelOpIDs = make(map[string][]string)
	}
	mt.SurvivingLabelOpIDs[folded] = []string{setOpID}

	newLbl := MaterializedLabel{
		Key:       key,
		KeyFold:   folded,
		Value:     value,
		ValueNorm: validation.LabelValueComparisonKey(value),
	}
	replaced := false
	for i := range mt.Labels {
		if mt.Labels[i].KeyFold == folded {
			mt.Labels[i] = newLbl
			replaced = true
			break
		}
	}
	if !replaced {
		mt.Labels = append(mt.Labels, newLbl)
		slices.SortFunc(mt.Labels, func(a, b MaterializedLabel) int {
			return strings.Compare(a.KeyFold, b.KeyFold)
		})
	}
	if now.After(mt.MaxOwnWallTime) {
		mt.MaxOwnWallTime = now
	}
	return ops, nil
}

// RemoveLabel removes the label matching key ASCII case-insensitively (CORE-TICKET-021, CORE-TICKET-025).
func (w *Workspace) RemoveLabel(ctx context.Context, ticketID, key, author string) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return err
	}
	if err := validation.ValidateLabelKey(key, "key"); err != nil {
		return err
	}

	now, err := w.now()
	if err != nil {
		return err
	}
	nowMS := now.UnixMilli()

	var updatedMT MaterializedTicket
	var metaAfter WorkspaceMeta
	var mutated bool

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		mt, ok, err := tx.GetTicket(normID)
		if err != nil {
			return err
		}
		if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}

		folded := validation.LabelKeyFold(key)
		surviving := slices.Clone(mt.SurvivingLabelOpIDs[folded])
		if len(surviving) == 0 {
			return nil
		}
		slices.Sort(surviving)

		tOps, err := tx.ListTicketOperations(normID)
		if err != nil {
			return err
		}
		storedKeyByOp := make(map[string]string, len(tOps))
		for _, op := range tOps {
			if op.OpType == nitpicking.OpLabelSet {
				if lp, ok := op.Payload.(nitpicking.LabelSetPayload); ok {
					storedKeyByOp[op.OpID] = lp.Key
				}
			}
		}

		ops := make([]nitpicking.Operation, 0, len(surviving))
		for _, leafOpID := range surviving {
			remOpID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			retiredKey := storedKeyByOp[leafOpID]
			if retiredKey == "" {
				retiredKey = key
			}
			ops = append(ops, nitpicking.Operation{
				OpID:         remOpID,
				CausalParent: new(leafOpID),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     normID,
				OpType:       nitpicking.OpLabelRemove,
				Payload:      nitpicking.LabelRemovePayload{Key: retiredKey},
			})
			replaceLeafOp(&mt, []string{leafOpID}, remOpID)
		}

		delete(mt.SurvivingLabelOpIDs, folded)
		mt.Labels = slices.DeleteFunc(mt.Labels, func(l MaterializedLabel) bool { return l.KeyFold == folded })
		if now.After(mt.MaxOwnWallTime) {
			mt.MaxOwnWallTime = now
		}

		mutated = true
		if err := tx.AppendOperations(ops); err != nil {
			return err
		}
		if err := tx.UpsertTicket(mt); err != nil {
			return err
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		updatedMT = mt
		return nil
	})
	if err != nil {
		return translateStoreError(err)
	}
	if mutated {
		return w.syncSearchDocs(ctx, metaAfter, []MaterializedTicket{updatedMT}, nil)
	}
	return nil
}

// PropagateLabel copies one label key:value from parentID down to non-matching descendants (CORE-TICKET-022).
func (w *Workspace) PropagateLabel(ctx context.Context, parentID, key, author string) (nitpicking.PropagateLabelResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.PropagateLabelResult{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.PropagateLabelResult{}, err
	}
	if _, err := validation.ParseTicketID(parentID, "", "parent_id"); err != nil {
		return nitpicking.PropagateLabelResult{}, err
	}
	if err := validation.ValidateLabelKey(key, "key"); err != nil {
		return nitpicking.PropagateLabelResult{}, err
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.PropagateLabelResult{}, err
	}
	nowMS := now.UnixMilli()

	var res nitpicking.PropagateLabelResult
	var upserts []MaterializedTicket
	var metaAfter WorkspaceMeta

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normParent, err := validation.ParseTicketID(parentID, meta.Prefix, "parent_id")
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

		parentMT, ok := mtMap[normParent]
		if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "parent ticket not found", TicketIDs: []string{normParent}}
		}
		folded := validation.LabelKeyFold(key)
		var parentLabel *MaterializedLabel
		for i := range parentMT.Labels {
			if parentMT.Labels[i].KeyFold == folded {
				parentLabel = &parentMT.Labels[i]
				break
			}
		}
		if parentLabel == nil {
			return validation.NewError("key", "parent ticket does not carry the specified label")
		}

		descendants := hierarchy.Descendants(nodes, normParent)
		var ops []nitpicking.Operation
		var updatedIDs, skippedIDs []string

		for _, descID := range descendants {
			descMT := mtMap[descID]
			alreadyMatches := false
			for _, lbl := range descMT.Labels {
				if lbl.KeyFold == folded && lbl.ValueNorm == parentLabel.ValueNorm {
					alreadyMatches = true
					break
				}
			}
			if alreadyMatches {
				skippedIDs = append(skippedIDs, descID)
				continue
			}

			tOps, err := applySetLabelOnTicket(tx, &meta, &descMT, parentLabel.Key, parentLabel.Value, author, now, nowMS, w.ids)
			if err != nil {
				return err
			}
			if len(tOps) > 0 {
				ops = append(ops, tOps...)
				if err := tx.UpsertTicket(descMT); err != nil {
					return err
				}
				upserts = append(upserts, descMT)
				updatedIDs = append(updatedIDs, descID)
			}
		}

		if len(ops) > 0 {
			if err := tx.AppendOperations(ops); err != nil {
				return err
			}
			meta.MutationSeq++
			if err := tx.SetMeta(meta); err != nil {
				return err
			}
			metaAfter = meta
		}
		res = nitpicking.PropagateLabelResult{
			UpdatedIDs: updatedIDs,
			SkippedIDs: skippedIDs,
		}
		return nil
	})
	if err != nil {
		return nitpicking.PropagateLabelResult{}, translateStoreError(err)
	}
	if len(upserts) > 0 {
		if err := w.syncSearchDocs(ctx, metaAfter, upserts, nil); err != nil {
			return nitpicking.PropagateLabelResult{}, err
		}
	}
	return res, nil
}

// AddComment appends an immutable comment to any non-deleted ticket (CORE-TICKET-023).
func (w *Workspace) AddComment(ctx context.Context, ticketID, body, author string) (nitpicking.Comment, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.Comment{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.Comment{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.Comment{}, err
	}
	if err := validation.ValidateNonWhitespaceText(body, "body"); err != nil {
		return nitpicking.Comment{}, err
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.Comment{}, err
	}
	nowMS := now.UnixMilli()

	var created nitpicking.Comment
	var updatedMT MaterializedTicket
	var metaAfter WorkspaceMeta

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		mt, ok, err := tx.GetTicket(normID)
		if err != nil {
			return err
		}
		if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}

		opID, err := w.ids.NewOpID()
		if err != nil {
			return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
		}
		commentID, err := generateCommentID(w.ids, normID, mt.Comments)
		if err != nil {
			return err
		}
		meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
		op := nitpicking.Operation{
			OpID:         opID,
			CausalParent: new(mt.CanonicalCreateOpID),
			ReplicaID:    meta.ReplicaID,
			HLC:          meta.HLC,
			WallTime:     now,
			Author:       author,
			TicketID:     normID,
			OpType:       nitpicking.OpCommentAdd,
			Payload:      nitpicking.CommentAddPayload{CommentID: commentID, Body: body},
		}
		created = nitpicking.Comment{
			ID:        commentID,
			Author:    author,
			Body:      body,
			CreatedAt: now,
		}
		mt.Comments = append(mt.Comments, created)
		appendLeafOp(&mt, opID)
		if now.After(mt.MaxOwnWallTime) {
			mt.MaxOwnWallTime = now
		}

		if err := tx.AppendOperations([]nitpicking.Operation{op}); err != nil {
			return err
		}
		if err := tx.UpsertTicket(mt); err != nil {
			return err
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		updatedMT = mt
		return nil
	})
	if err != nil {
		return nitpicking.Comment{}, translateStoreError(err)
	}
	if err := w.syncSearchDocs(ctx, metaAfter, []MaterializedTicket{updatedMT}, nil); err != nil {
		return nitpicking.Comment{}, err
	}
	return created, nil
}

func generateCommentID(ids ForGeneratingIDs, ticketID string, existing []nitpicking.Comment) (string, error) {
	used := make(map[string]struct{}, len(existing))
	for _, c := range existing {
		used[c.ID] = struct{}{}
	}
	for range 1000 {
		suffix, err := ids.NewCommentSuffix()
		if err != nil {
			return "", &StoreError{Kind: StoreErrIO, Message: "generate comment_id", Cause: err}
		}
		candidate := ticketID + "-c" + suffix
		if _, dup := used[candidate]; !dup {
			return candidate, nil
		}
	}
	return "", &StoreError{Kind: StoreErrIO, Message: "exhausted comment suffix collision retries"}
}

// GetHistory returns the immutable chronological audit history for a non-deleted ticket (CORE-TICKET-024).
func (w *Workspace) GetHistory(ctx context.Context, ticketID string) ([]nitpicking.HistoryEntry, error) {
	if err := w.ensureOpen(); err != nil {
		return nil, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nil, err
	}

	var entries []nitpicking.HistoryEntry
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		normID, err := validation.ParseTicketID(ticketID, meta.Prefix, "ticket_id")
		if err != nil {
			return err
		}
		if _, ok, err := tx.GetTicket(normID); err != nil {
			return err
		} else if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}
		allOps, err := tx.ListOperations()
		if err != nil {
			return err
		}
		entries = causaltree.BuildHistory(normID, allOps)
		return nil
	})
	if err != nil {
		return nil, translateStoreError(err)
	}
	return entries, nil
}
