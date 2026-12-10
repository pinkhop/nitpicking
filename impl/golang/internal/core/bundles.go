package core

import (
	"context"
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/causaltree"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/diagnostics"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// CreateBundle captures the complete durable Causal Tree bundle excluding local claims (CORE-CRDT-006).
func (w *Workspace) CreateBundle(ctx context.Context) (nitpicking.Bundle, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.Bundle{}, err
	}
	var bundle nitpicking.Bundle
	err := w.store.InReadTx(ctx, func(tx ReadTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		ops, err := tx.ListOperations()
		if err != nil {
			return err
		}
		sorted := slices.Clone(ops)
		slices.SortFunc(sorted, nitpicking.CompareOperationStamp)
		bundle = nitpicking.Bundle{
			Version:    nitpicking.BundleVersion,
			Prefix:     meta.Prefix,
			Operations: sorted,
		}
		return nil
	})
	if err != nil {
		return nitpicking.Bundle{}, translateStoreError(err)
	}
	return bundle, nil
}

// RestoreBundle atomically replaces the workspace's durable state with bundle (CORE-CRDT-007).
func (w *Workspace) RestoreBundle(ctx context.Context, bundle nitpicking.Bundle) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	now, err := w.now()
	if err != nil {
		return err
	}
	nowMS := now.UnixMilli()

	newReplicaID, err := w.ids.NewReplicaID()
	if err != nil {
		return &nitpicking.Error{
			Category: nitpicking.ErrCategoryStorage,
			Message:  "failed to generate replica_id",
			Cause:    err,
		}
	}

	var metaAfter WorkspaceMeta
	var restoredMTs []MaterializedTicket

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		deduped, err := causaltree.ValidateBundle(bundle, meta.Prefix, nil)
		if err != nil {
			return err
		}

		reduced := causaltree.Reduce(deduped)
		var deletedIDs []string
		for id, rt := range reduced.Tickets {
			if rt.Deleted {
				deletedIDs = append(deletedIDs, id)
			} else {
				restoredMTs = append(restoredMTs, reducedToMaterialized(rt))
			}
		}
		slices.Sort(deletedIDs)

		if err := tx.ReplaceAllState(restoredMTs, deletedIDs, deduped); err != nil {
			return err
		}
		if err := tx.ClearAllClaims(); err != nil {
			return err
		}

		meta.ReplicaID = newReplicaID
		meta.HLC = causaltree.AdvanceRemote(nitpicking.HLC{}, deduped, nowMS)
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

	return w.rebuildSearchFromState(ctx, metaAfter, restoredMTs)
}

// MergeBundle deterministically merges bundle into the target workspace (or previews with dry_run) (CORE-CRDT-008..010).
func (w *Workspace) MergeBundle(ctx context.Context, bundle nitpicking.Bundle, opts nitpicking.MergeOptions) (nitpicking.MergeReport, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.MergeReport{}, err
	}

	if opts.DryRun {
		var report nitpicking.MergeReport
		err := w.store.InReadTx(ctx, func(tx ReadTx) error {
			meta, err := tx.GetMeta()
			if err != nil {
				return err
			}
			preOps, err := tx.ListOperations()
			if err != nil {
				return err
			}
			preMap := make(map[string]nitpicking.Operation, len(preOps))
			for _, op := range preOps {
				preMap[op.OpID] = op
			}
			deduped, err := causaltree.ValidateBundle(bundle, meta.Prefix, preMap)
			if err != nil {
				return err
			}
			report, _ = causaltree.ComputeMergeReport(preOps, deduped)
			return nil
		})
		if err != nil {
			return nitpicking.MergeReport{}, translateStoreError(err)
		}
		return report, nil
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.MergeReport{}, err
	}
	nowMS := now.UnixMilli()

	var report nitpicking.MergeReport
	var metaAfter WorkspaceMeta
	var postMTs []MaterializedTicket

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
		if err != nil {
			return err
		}
		preOps, err := tx.ListOperations()
		if err != nil {
			return err
		}
		preMap := make(map[string]nitpicking.Operation, len(preOps))
		for _, op := range preOps {
			preMap[op.OpID] = op
		}
		deduped, err := causaltree.ValidateBundle(bundle, meta.Prefix, preMap)
		if err != nil {
			return err
		}

		var postState *causaltree.ReducedState
		report, postState = causaltree.ComputeMergeReport(preOps, deduped)
		if report.OperationsAdded == 0 {
			return nil
		}

		var newlyIntegrated []nitpicking.Operation
		for _, op := range deduped {
			if _, exists := preMap[op.OpID]; !exists {
				newlyIntegrated = append(newlyIntegrated, op)
			}
		}

		allOps := make([]nitpicking.Operation, 0, len(preOps)+len(newlyIntegrated))
		allOps = append(allOps, preOps...)
		allOps = append(allOps, newlyIntegrated...)
		slices.SortFunc(allOps, nitpicking.CompareOperationStamp)

		var deletedIDs []string
		for id, rt := range postState.Tickets {
			if rt.Deleted {
				deletedIDs = append(deletedIDs, id)
			} else {
				postMTs = append(postMTs, reducedToMaterialized(rt))
			}
		}
		slices.Sort(deletedIDs)

		if err := tx.ReplaceAllState(postMTs, deletedIDs, allOps); err != nil {
			return err
		}

		// Preserve claims on surviving tickets; remove claims only on deleted tickets.
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		deletedSet := make(map[string]struct{}, len(deletedIDs))
		for _, id := range deletedIDs {
			deletedSet[id] = struct{}{}
		}
		for _, c := range claims {
			if _, isDel := deletedSet[c.TicketID]; isDel {
				if err := tx.DeleteClaim(c.TicketID); err != nil {
					return err
				}
			}
		}

		meta.HLC = causaltree.AdvanceRemote(meta.HLC, newlyIntegrated, nowMS)
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		return nil
	})
	if err != nil {
		return nitpicking.MergeReport{}, translateStoreError(err)
	}

	if report.OperationsAdded > 0 {
		if err := w.rebuildSearchFromState(ctx, metaAfter, postMTs); err != nil {
			return nitpicking.MergeReport{}, err
		}
	}
	return report, nil
}

// MergeWorkspace performs a one-way deterministic merge from source into w (CORE-CRDT-011).
func (w *Workspace) MergeWorkspace(
	ctx context.Context,
	source WorkspaceBundleSource,
	opts nitpicking.MergeOptions,
) (nitpicking.MergeReport, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.MergeReport{}, err
	}
	if source == nil {
		return nitpicking.MergeReport{}, validation.NewError("source_workspace", "source_workspace must not be nil")
	}

	sourceInfo, err := source.WorkspaceInfo(ctx)
	if err != nil {
		return nitpicking.MergeReport{}, err
	}
	targetInfo, err := w.WorkspaceInfo(ctx)
	if err != nil {
		return nitpicking.MergeReport{}, err
	}

	// Self-merge into the same canonical .np directory is an idempotent no-op.
	if sourceInfo.Path == targetInfo.Path {
		var report nitpicking.MergeReport
		err := w.store.InReadTx(ctx, func(tx ReadTx) error {
			ops, err := tx.ListOperations()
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
			_, _, nodes := buildTicketMap(mts, claims)
			report = nitpicking.MergeReport{
				OperationsAdded:          0,
				OperationsAlreadyPresent: len(ops),
				OperationsLocalOnly:      0,
				StructuralAnomalies:      hierarchy.DetectStructuralAnomalies(nodes),
			}
			return nil
		})
		if err != nil {
			return nitpicking.MergeReport{}, translateStoreError(err)
		}
		return report, nil
	}

	// Snapshot source and release its read lock before acquiring target's write lock (CORE-CRDT-011).
	bundle, err := source.CreateBundle(ctx)
	if err != nil {
		return nitpicking.MergeReport{}, err
	}
	return w.MergeBundle(ctx, bundle, opts)
}

// ApplyFix executes one named, idempotent automated remediation (CORE-DIAG-003).
func (w *Workspace) ApplyFix(
	ctx context.Context,
	checkID nitpicking.DiagnosticCheckID,
	author string,
	dryRun bool,
) (nitpicking.ApplyFixResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.ApplyFixResult{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.ApplyFixResult{}, err
	}
	if _, err := diagnostics.PlanFix(checkID, nil); err != nil {
		return nitpicking.ApplyFixResult{}, err
	}

	if dryRun {
		var res nitpicking.ApplyFixResult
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
			mods, err := diagnostics.PlanFix(checkID, nodes)
			if err != nil {
				return err
			}
			res = nitpicking.ApplyFixResult{
				AppliedCount:    0,
				ModifiedTickets: mods,
			}
			return nil
		})
		if err != nil {
			return nitpicking.ApplyFixResult{}, translateStoreError(err)
		}
		return res, nil
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.ApplyFixResult{}, err
	}
	nowMS := now.UnixMilli()

	var res nitpicking.ApplyFixResult
	var upserts []MaterializedTicket
	var metaAfter WorkspaceMeta

	err = w.store.InWriteTx(ctx, func(tx WriteTx) error {
		meta, err := tx.GetMeta()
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
		mods, err := diagnostics.PlanFix(checkID, nodes)
		if err != nil {
			return err
		}
		if len(mods) == 0 {
			res = nitpicking.ApplyFixResult{AppliedCount: 0}
			return nil
		}

		var ops []nitpicking.Operation
		for _, mod := range mods {
			mt := mtMap[mod.TicketID]

			fieldOpID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			parentFieldOp := mt.WinningFieldOpIDs[nitpicking.FieldParent]
			if parentFieldOp == "" {
				parentFieldOp = mt.CanonicalCreateOpID
			}
			ops = append(ops, nitpicking.Operation{
				OpID:         fieldOpID,
				CausalParent: new(parentFieldOp),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     mt.ID,
				OpType:       nitpicking.OpFieldUpdate,
				Payload:      nitpicking.FieldUpdatePayload{Field: nitpicking.FieldParent, ParentValue: nil},
			})
			mt.Parent = nil
			mt.WinningFieldOpIDs[nitpicking.FieldParent] = fieldOpID
			replaceLeafOp(&mt, []string{parentFieldOp}, fieldOpID)

			cmtOpID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate comment op_id", Cause: err}
			}
			cmtID, err := generateCommentID(w.ids, mt.ID, mt.Comments)
			if err != nil {
				return err
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			body := fmt.Sprintf("Automated fix (%s): cleared parent %s", checkID, mod.ClearedParentID)
			ops = append(ops, nitpicking.Operation{
				OpID:         cmtOpID,
				CausalParent: new(mt.CanonicalCreateOpID),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     mt.ID,
				OpType:       nitpicking.OpCommentAdd,
				Payload:      nitpicking.CommentAddPayload{CommentID: cmtID, Body: body},
			})
			mt.Comments = append(mt.Comments, nitpicking.Comment{
				ID:        cmtID,
				Author:    author,
				Body:      body,
				CreatedAt: now,
			})
			appendLeafOp(&mt, cmtOpID)
			if now.After(mt.MaxOwnWallTime) {
				mt.MaxOwnWallTime = now
			}
			if err := tx.UpsertTicket(mt); err != nil {
				return err
			}
			upserts = append(upserts, mt)
		}

		if err := tx.AppendOperations(ops); err != nil {
			return err
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		res = nitpicking.ApplyFixResult{
			AppliedCount:    len(mods),
			ModifiedTickets: mods,
		}
		return nil
	})
	if err != nil {
		return nitpicking.ApplyFixResult{}, translateStoreError(err)
	}
	if len(upserts) > 0 {
		if err := w.syncSearchDocs(ctx, metaAfter, upserts, nil); err != nil {
			return nitpicking.ApplyFixResult{}, err
		}
	}
	return res, nil
}
