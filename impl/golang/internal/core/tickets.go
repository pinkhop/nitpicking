package core

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/causaltree"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// CreateTicket creates a new open or deferred ticket with optional labels and atomic claim (CORE-TICKET-001..003).
func (w *Workspace) CreateTicket(ctx context.Context, input nitpicking.CreateTicketInput) (nitpicking.CreateTicketResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.CreateTicketResult{}, err
	}
	if err := validation.ValidateAuthor(input.Author); err != nil {
		return nitpicking.CreateTicketResult{}, err
	}
	if err := validation.ValidateTitle(input.Title); err != nil {
		return nitpicking.CreateTicketResult{}, err
	}
	if err := validation.ValidateAssignables(input.Description, "description"); err != nil {
		return nitpicking.CreateTicketResult{}, err
	}
	if err := validation.ValidateAssignables(input.AcceptanceCriteria, "acceptance_criteria"); err != nil {
		return nitpicking.CreateTicketResult{}, err
	}

	prio := input.Priority
	if prio == "" {
		prio = nitpicking.PriorityP2
	} else if err := validation.ValidateCanonicalPriority(prio, "priority"); err != nil {
		return nitpicking.CreateTicketResult{}, err
	}

	initState := input.InitialState
	if initState == "" {
		initState = nitpicking.StateOpen
	} else if initState == nitpicking.StateClosed {
		return nitpicking.CreateTicketResult{}, validation.NewError("initial_state", "initial_state cannot be closed")
	} else if err := validation.ValidateState(initState, "initial_state"); err != nil {
		return nitpicking.CreateTicketResult{}, err
	}

	seenLabelKeys := make(map[string]struct{}, len(input.Labels))
	for _, lbl := range input.Labels {
		if err := validation.ValidateLabelKey(lbl.Key, "labels"); err != nil {
			return nitpicking.CreateTicketResult{}, err
		}
		if err := validation.ValidateLabelValue(lbl.Value, "labels"); err != nil {
			return nitpicking.CreateTicketResult{}, err
		}
		folded := validation.LabelKeyFold(lbl.Key)
		if _, dup := seenLabelKeys[folded]; dup {
			return nitpicking.CreateTicketResult{}, validation.NewError("labels", "duplicate label key in CreateTicket.labels")
		}
		seenLabelKeys[folded] = struct{}{}
	}

	if input.Parent != nil {
		if _, err := validation.ParseTicketID(*input.Parent, "", "parent"); err != nil {
			return nitpicking.CreateTicketResult{}, err
		}
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.CreateTicketResult{}, err
	}
	nowMS := now.UnixMilli()

	var claimToken string
	var claimDigest [32]byte
	if input.Claim {
		claimToken, err = w.ids.NewClaimToken()
		if err != nil {
			return nitpicking.CreateTicketResult{}, &nitpicking.Error{
				Category: nitpicking.ErrCategoryStorage,
				Message:  "failed to generate claim_token",
				Cause:    err,
			}
		}
		claimDigest = hashToken(claimToken)
	}

	var resultTicket nitpicking.Ticket
	var metaAfter WorkspaceMeta
	var createdMT MaterializedTicket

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
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)

		var parentPtr *string
		if input.Parent != nil {
			normParent, err := validation.ParseTicketID(*input.Parent, meta.Prefix, "parent")
			if err != nil {
				return err
			}
			if _, ok := mtMap[normParent]; !ok {
				return &nitpicking.Error{
					Category:  nitpicking.ErrCategoryNotFound,
					Message:   "parent ticket not found",
					Field:     "parent",
					TicketIDs: []string{normParent},
				}
			}
			depth, hasDepth := hierarchy.Depth(nodes, normParent)
			if !hasDepth {
				return validation.NewError("parent", "parent ticket has undefined hierarchy depth")
			}
			if depth+1 > nitpicking.MaxHierarchyDepth {
				return validation.NewError("parent", "parent hierarchy depth would exceed maximum of 5")
			}
			parentPtr = &normParent
		}

		// Generate collision-free TicketID across non-deleted and tombstoned IDs (CORE-TICKET-002).
		var ticketID string
		for range 1000 {
			suffix, err := w.ids.NewTicketSuffix()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate ticket suffix", Cause: err}
			}
			candidate := meta.Prefix + "-" + suffix
			exists, err := tx.HasTicketID(candidate)
			if err != nil {
				return err
			}
			if !exists {
				ticketID = candidate
				break
			}
		}
		if ticketID == "" {
			return &StoreError{Kind: StoreErrIO, Message: "exhausted ticket suffix collision retries"}
		}

		createOpID, err := w.ids.NewOpID()
		if err != nil {
			return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
		}
		meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
		createOp := nitpicking.Operation{
			OpID:         createOpID,
			CausalParent: nil,
			ReplicaID:    meta.ReplicaID,
			HLC:          meta.HLC,
			WallTime:     now,
			Author:       input.Author,
			TicketID:     ticketID,
			OpType:       nitpicking.OpTicketCreate,
			Payload: nitpicking.TicketCreatePayload{
				Title:              input.Title,
				Description:        input.Description,
				AcceptanceCriteria: input.AcceptanceCriteria,
				Priority:           prio,
				State:              initState,
				Parent:             parentPtr,
			},
		}

		sortedLabels := slices.Clone(input.Labels)
		slices.SortFunc(sortedLabels, func(a, b nitpicking.Label) int {
			return strings.Compare(validation.LabelKeyFold(a.Key), validation.LabelKeyFold(b.Key))
		})

		ops := make([]nitpicking.Operation, 0, 1+len(sortedLabels))
		ops = append(ops, createOp)

		matLabels := make([]MaterializedLabel, 0, len(sortedLabels))
		survivingLabelOps := make(map[string][]string, len(sortedLabels))
		leafOps := []string{createOpID}
		for _, lbl := range sortedLabels {
			lOpID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate label op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			ops = append(ops, nitpicking.Operation{
				OpID:         lOpID,
				CausalParent: new(createOpID),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       input.Author,
				TicketID:     ticketID,
				OpType:       nitpicking.OpLabelSet,
				Payload:      nitpicking.LabelSetPayload(lbl),
			})
			folded := validation.LabelKeyFold(lbl.Key)
			matLabels = append(matLabels, MaterializedLabel{
				Key:       lbl.Key,
				KeyFold:   folded,
				Value:     lbl.Value,
				ValueNorm: validation.LabelValueComparisonKey(lbl.Value),
			})
			survivingLabelOps[folded] = []string{lOpID}
			leafOps = append(leafOps, lOpID)
		}
		slices.Sort(leafOps)

		createdMT = MaterializedTicket{
			ID:                  ticketID,
			Title:               input.Title,
			Description:         input.Description,
			AcceptanceCriteria:  input.AcceptanceCriteria,
			Priority:            prio,
			State:               initState,
			Author:              input.Author,
			AuthorKey:           validation.AuthorComparisonKey(input.Author),
			Parent:              parentPtr,
			CreatedAt:           now,
			Labels:              matLabels,
			CanonicalCreateOpID: createOpID,
			WinningFieldOpIDs: map[nitpicking.FieldName]string{
				nitpicking.FieldTitle:              createOpID,
				nitpicking.FieldDescription:        createOpID,
				nitpicking.FieldAcceptanceCriteria: createOpID,
				nitpicking.FieldPriority:           createOpID,
				nitpicking.FieldParent:             createOpID,
			},
			WinningStateOpID:    createOpID,
			SurvivingLabelOpIDs: survivingLabelOps,
			SurvivingBlockedOps: make(map[string][]string),
			SurvivingRelatedOps: make(map[string][]string),
			LeafOpIDs:           leafOps,
			MaxOwnWallTime:      now,
		}

		if err := tx.AppendOperations(ops); err != nil {
			return err
		}
		if err := tx.UpsertTicket(createdMT); err != nil {
			return err
		}
		if input.Claim {
			claimRec := ClaimRecord{
				TicketID:    ticketID,
				TokenSHA256: claimDigest,
				Author:      input.Author,
				ClaimedAt:   now,
			}
			if err := tx.PutClaim(claimRec); err != nil {
				return err
			}
			claimMap[ticketID] = claimRec
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta

		mtMap[ticketID] = createdMT
		nodes[ticketID] = toHierarchyNode(createdMT, input.Claim)
		children := hierarchy.ChildrenMap(nodes)
		resultTicket = buildFullTicket(createdMT, mtMap, claimMap, nodes, children)
		return nil
	})
	if err != nil {
		return nitpicking.CreateTicketResult{}, translateStoreError(err)
	}

	if err := w.syncSearchDocs(ctx, metaAfter, []MaterializedTicket{createdMT}, nil); err != nil {
		return nitpicking.CreateTicketResult{}, err
	}
	return nitpicking.CreateTicketResult{Ticket: resultTicket, ClaimToken: claimToken}, nil
}

// UpdateTicket applies partial-update semantics to a non-deleted ticket without requiring a claim (CORE-TICKET-004, CORE-TICKET-005).
func (w *Workspace) UpdateTicket(ctx context.Context, ticketID string, patch nitpicking.UpdateTicketPatch, author string) (nitpicking.Ticket, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.Ticket{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.Ticket{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.Ticket{}, err
	}
	if !patch.Title.Set && !patch.Description.Set && !patch.AcceptanceCriteria.Set && !patch.Priority.Set && !patch.Parent.Set {
		return nitpicking.Ticket{}, validation.NewError("patch", "UpdateTicket patch must specify at least one field")
	}
	if patch.Title.Set {
		if patch.Title.Null {
			return nitpicking.Ticket{}, validation.NewError("title", "title cannot be cleared")
		}
		if err := validation.ValidateTitle(patch.Title.Value); err != nil {
			return nitpicking.Ticket{}, err
		}
	}
	if patch.Description.Set && !patch.Description.Null {
		if err := validation.ValidateAssignables(patch.Description.Value, "description"); err != nil {
			return nitpicking.Ticket{}, err
		}
	}
	if patch.AcceptanceCriteria.Set && !patch.AcceptanceCriteria.Null {
		if err := validation.ValidateAssignables(patch.AcceptanceCriteria.Value, "acceptance_criteria"); err != nil {
			return nitpicking.Ticket{}, err
		}
	}
	if patch.Priority.Set {
		if patch.Priority.Null {
			return nitpicking.Ticket{}, validation.NewError("priority", "priority cannot be cleared")
		}
		if err := validation.ValidateCanonicalPriority(patch.Priority.Value, "priority"); err != nil {
			return nitpicking.Ticket{}, err
		}
	}
	if patch.Parent.Set && !patch.Parent.Null {
		if _, err := validation.ParseTicketID(patch.Parent.Value, "", "parent"); err != nil {
			return nitpicking.Ticket{}, err
		}
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.Ticket{}, err
	}
	nowMS := now.UnixMilli()

	var updatedTicket nitpicking.Ticket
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
		var newParentPtr *string
		if patch.Parent.Set && !patch.Parent.Null {
			normParent, err := validation.ParseTicketID(patch.Parent.Value, meta.Prefix, "parent")
			if err != nil {
				return err
			}
			newParentPtr = &normParent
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

		if patch.Parent.Set && newParentPtr != nil {
			parentID := *newParentPtr
			if parentID == normID {
				return validation.NewError("parent", "ticket cannot be its own parent")
			}
			if _, exists := mtMap[parentID]; !exists {
				return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "parent ticket not found", Field: "parent", TicketIDs: []string{parentID}}
			}
			if slices.Contains(hierarchy.Descendants(nodes, normID), parentID) {
				return validation.NewError("parent", "parent cannot be a descendant of the ticket")
			}
			parentDepth, hasDepth := hierarchy.Depth(nodes, parentID)
			if !hasDepth {
				return validation.NewError("parent", "parent ticket has undefined hierarchy depth")
			}
			if parentDepth+hierarchy.SubtreeHeight(nodes, normID) > nitpicking.MaxHierarchyDepth {
				return validation.NewError("parent", "hierarchy depth would exceed maximum of 5")
			}
		}

		var ops []nitpicking.Operation
		emitField := func(fn nitpicking.FieldName, payload nitpicking.FieldUpdatePayload) error {
			opID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			parentOp := mt.WinningFieldOpIDs[fn]
			if parentOp == "" {
				parentOp = mt.CanonicalCreateOpID
			}
			ops = append(ops, nitpicking.Operation{
				OpID:         opID,
				CausalParent: new(parentOp),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     normID,
				OpType:       nitpicking.OpFieldUpdate,
				Payload:      payload,
			})
			mt.WinningFieldOpIDs[fn] = opID
			replaceLeafOp(&mt, []string{parentOp}, opID)
			return nil
		}

		if patch.Title.Set && patch.Title.Value != mt.Title {
			val := patch.Title.Value
			if err := emitField(nitpicking.FieldTitle, nitpicking.FieldUpdatePayload{Field: nitpicking.FieldTitle, StringValue: &val}); err != nil {
				return err
			}
			mt.Title = val
		}
		if patch.Description.Set {
			val := patch.Description.Value
			if patch.Description.Null {
				val = ""
			}
			if val != mt.Description {
				if err := emitField(nitpicking.FieldDescription, nitpicking.FieldUpdatePayload{Field: nitpicking.FieldDescription, StringValue: &val}); err != nil {
					return err
				}
				mt.Description = val
			}
		}
		if patch.AcceptanceCriteria.Set {
			val := patch.AcceptanceCriteria.Value
			if patch.AcceptanceCriteria.Null {
				val = ""
			}
			if val != mt.AcceptanceCriteria {
				if err := emitField(nitpicking.FieldAcceptanceCriteria, nitpicking.FieldUpdatePayload{Field: nitpicking.FieldAcceptanceCriteria, StringValue: &val}); err != nil {
					return err
				}
				mt.AcceptanceCriteria = val
			}
		}
		if patch.Priority.Set && patch.Priority.Value != mt.Priority {
			val := patch.Priority.Value
			if err := emitField(nitpicking.FieldPriority, nitpicking.FieldUpdatePayload{Field: nitpicking.FieldPriority, PriorityValue: &val}); err != nil {
				return err
			}
			mt.Priority = val
		}
		if patch.Parent.Set && !equalOptString(newParentPtr, mt.Parent) {
			if err := emitField(nitpicking.FieldParent, nitpicking.FieldUpdatePayload{Field: nitpicking.FieldParent, ParentValue: newParentPtr}); err != nil {
				return err
			}
			mt.Parent = newParentPtr
		}

		// CORE-TICKET-025: idempotent no-op emits zero operations and leaves HLC unchanged.
		if len(ops) == 0 {
			children := hierarchy.ChildrenMap(nodes)
			updatedTicket = buildFullTicket(mt, mtMap, claimMap, nodes, children)
			return nil
		}

		mutated = true
		if now.After(mt.MaxOwnWallTime) {
			mt.MaxOwnWallTime = now
		}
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

		mtMap[normID] = mt
		_, claimed := claimMap[normID]
		nodes[normID] = toHierarchyNode(mt, claimed)
		children := hierarchy.ChildrenMap(nodes)
		updatedTicket = buildFullTicket(mt, mtMap, claimMap, nodes, children)
		return nil
	})
	if err != nil {
		return nitpicking.Ticket{}, translateStoreError(err)
	}

	if mutated {
		if err := w.syncSearchDocs(ctx, metaAfter, []MaterializedTicket{updatedMT}, nil); err != nil {
			return nitpicking.Ticket{}, err
		}
	}
	return updatedTicket, nil
}

func equalOptString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// TransitionState transitions a ticket (and optionally same-state descendants) across open/deferred/closed (CORE-TICKET-008..012).
func (w *Workspace) TransitionState(
	ctx context.Context,
	ticketID string,
	targetState nitpicking.State,
	author string,
	opts nitpicking.TransitionOptions,
) (nitpicking.TransitionResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.TransitionResult{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.TransitionResult{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.TransitionResult{}, err
	}
	if err := validation.ValidateState(targetState, "target_state"); err != nil {
		return nitpicking.TransitionResult{}, err
	}
	claimMode := opts.ClaimMode
	if claimMode == "" {
		claimMode = nitpicking.ClaimModeFailOnClaimed
	} else if claimMode != nitpicking.ClaimModeFailOnClaimed && claimMode != nitpicking.ClaimModeSkipClaimed {
		return nitpicking.TransitionResult{}, validation.NewError("claim_mode", "invalid claim_mode")
	}
	if targetState == nitpicking.StateClosed {
		if err := validation.ValidateNonWhitespaceText(opts.ClosingReason, "closing_reason"); err != nil {
			return nitpicking.TransitionResult{}, err
		}
	} else if opts.ClosingReason != "" {
		return nitpicking.TransitionResult{}, validation.NewError("closing_reason", "closing_reason is only allowed when transitioning to closed")
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.TransitionResult{}, err
	}
	nowMS := now.UnixMilli()

	var res nitpicking.TransitionResult
	var upserts []MaterializedTicket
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
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)

		rootMT, ok := mtMap[normID]
		if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}
		if rootMT.State == nitpicking.StateClosed {
			return validation.NewError("target_state", "closed tickets cannot transition to another state")
		}
		if rootMT.State == targetState {
			return validation.NewError("target_state", "ticket is already in target_state")
		}

		rootClaim, rootClaimed := claimMap[normID]
		if !rootClaimed && opts.RetainClaim {
			return validation.NewError("retain_claim", "retain_claim cannot be true on an unclaimed ticket")
		}
		if rootClaimed {
			if !tokenMatches(rootClaim, opts.ClaimToken) {
				return &nitpicking.Error{Category: nitpicking.ErrCategoryClaimConflict, Message: "missing or invalid claim_token", TicketIDs: []string{normID}}
			}
		} else if opts.ClaimToken != nil {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryClaimConflict, Message: "claim_token supplied for unclaimed ticket", TicketIDs: []string{normID}}
		}

		sourceState := rootMT.State
		targetIDs := []string{normID}
		var skippedClaimed []string

		if opts.Cascade {
			children := hierarchy.ChildrenMap(nodes)
			visited := map[string]struct{}{normID: {}}
			var claimedDesc []string

			var walk func(parentID string)
			walk = func(parentID string) {
				for _, childID := range children[parentID] {
					if _, seen := visited[childID]; seen {
						continue
					}
					visited[childID] = struct{}{}
					childMT := mtMap[childID]
					if childMT.State != sourceState {
						continue
					}
					if _, childClaimed := claimMap[childID]; childClaimed {
						if claimMode == nitpicking.ClaimModeFailOnClaimed {
							claimedDesc = append(claimedDesc, childID)
							walk(childID)
						} else {
							skippedClaimed = append(skippedClaimed, childID)
						}
						continue
					}
					targetIDs = append(targetIDs, childID)
					walk(childID)
				}
			}
			walk(normID)

			if len(claimedDesc) > 0 {
				slices.Sort(claimedDesc)
				return &nitpicking.Error{
					Category:  nitpicking.ErrCategoryClaimConflict,
					Message:   "cascade blocked by claimed descendant tickets",
					TicketIDs: claimedDesc,
				}
			}
		}

		slices.Sort(targetIDs)
		slices.Sort(skippedClaimed)

		var ops []nitpicking.Operation
		for _, id := range targetIDs {
			mt := mtMap[id]
			opID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			prevStateOp := mt.WinningStateOpID
			if prevStateOp == "" {
				prevStateOp = mt.CanonicalCreateOpID
			}
			ops = append(ops, nitpicking.Operation{
				OpID:         opID,
				CausalParent: new(prevStateOp),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     id,
				OpType:       nitpicking.OpStateSet,
				Payload:      nitpicking.StateSetPayload{State: targetState},
			})
			mt.State = targetState
			mt.WinningStateOpID = opID
			replaceLeafOp(&mt, []string{prevStateOp}, opID)

			if targetState == nitpicking.StateClosed {
				cmtOpID, err := w.ids.NewOpID()
				if err != nil {
					return &StoreError{Kind: StoreErrIO, Message: "generate comment op_id", Cause: err}
				}
				cmtID, err := generateCommentID(w.ids, id, mt.Comments)
				if err != nil {
					return err
				}
				meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
				ops = append(ops, nitpicking.Operation{
					OpID:         cmtOpID,
					CausalParent: new(mt.CanonicalCreateOpID),
					ReplicaID:    meta.ReplicaID,
					HLC:          meta.HLC,
					WallTime:     now,
					Author:       author,
					TicketID:     id,
					OpType:       nitpicking.OpCommentAdd,
					Payload:      nitpicking.CommentAddPayload{CommentID: cmtID, Body: opts.ClosingReason},
				})
				mt.Comments = append(mt.Comments, nitpicking.Comment{
					ID:        cmtID,
					Author:    author,
					Body:      opts.ClosingReason,
					CreatedAt: now,
				})
				appendLeafOp(&mt, cmtOpID)
			}
			if now.After(mt.MaxOwnWallTime) {
				mt.MaxOwnWallTime = now
			}
			if err := tx.UpsertTicket(mt); err != nil {
				return err
			}
			upserts = append(upserts, mt)
		}

		if rootClaimed && !opts.RetainClaim {
			if err := tx.DeleteClaim(normID); err != nil {
				return err
			}
		}
		if err := tx.AppendOperations(ops); err != nil {
			return err
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		res = nitpicking.TransitionResult{
			TransitionedIDs:   targetIDs,
			SkippedClaimedIDs: skippedClaimed,
		}
		return nil
	})
	if err != nil {
		return nitpicking.TransitionResult{}, translateStoreError(err)
	}

	if err := w.syncSearchDocs(ctx, metaAfter, upserts, nil); err != nil {
		return nitpicking.TransitionResult{}, err
	}
	return res, nil
}

// CloseCompleted previews or single-pass batch-closes open parent tickets whose descendants are all closed (CORE-TICKET-013).
func (w *Workspace) CloseCompleted(ctx context.Context, author string, opts nitpicking.CloseCompletedOptions) (nitpicking.CloseCompletedResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.CloseCompletedResult{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.CloseCompletedResult{}, err
	}
	if err := validation.ValidateNonWhitespaceText(opts.ClosingReason, "closing_reason"); err != nil {
		return nitpicking.CloseCompletedResult{}, err
	}
	if err := validateLabelFilters(opts.LabelFilters, "label_filters"); err != nil {
		return nitpicking.CloseCompletedResult{}, err
	}
	claimMode := opts.ClaimMode
	if claimMode == "" {
		claimMode = nitpicking.ClaimModeFailOnClaimed
	} else if claimMode != nitpicking.ClaimModeFailOnClaimed && claimMode != nitpicking.ClaimModeSkipClaimed {
		return nitpicking.CloseCompletedResult{}, validation.NewError("claim_mode", "invalid claim_mode")
	}

	if opts.DryRun {
		var res nitpicking.CloseCompletedResult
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
			candidates, claimed := selectCompletedCandidates(mtMap, claimMap, nodes, opts.LabelFilters)
			res = nitpicking.CloseCompletedResult{
				CandidateIDs: candidates,
				ClaimedIDs:   claimed,
			}
			return nil
		})
		if err != nil {
			return nitpicking.CloseCompletedResult{}, translateStoreError(err)
		}
		return res, nil
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.CloseCompletedResult{}, err
	}
	nowMS := now.UnixMilli()

	var res nitpicking.CloseCompletedResult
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
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)
		candidates, claimed := selectCompletedCandidates(mtMap, claimMap, nodes, opts.LabelFilters)

		if len(claimed) > 0 && claimMode == nitpicking.ClaimModeFailOnClaimed {
			return &nitpicking.Error{
				Category:  nitpicking.ErrCategoryClaimConflict,
				Message:   "completed parent tickets are claimed",
				TicketIDs: claimed,
			}
		}

		claimedSet := make(map[string]struct{}, len(claimed))
		for _, id := range claimed {
			claimedSet[id] = struct{}{}
		}
		var toClose []string
		for _, id := range candidates {
			if _, isClaimed := claimedSet[id]; !isClaimed {
				toClose = append(toClose, id)
			}
		}

		if len(toClose) == 0 {
			res = nitpicking.CloseCompletedResult{
				SkippedClaimedIDs: claimed,
			}
			return nil
		}

		var ops []nitpicking.Operation
		for _, id := range toClose {
			mt := mtMap[id]
			opID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			prevStateOp := mt.WinningStateOpID
			if prevStateOp == "" {
				prevStateOp = mt.CanonicalCreateOpID
			}
			ops = append(ops, nitpicking.Operation{
				OpID:         opID,
				CausalParent: new(prevStateOp),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     id,
				OpType:       nitpicking.OpStateSet,
				Payload:      nitpicking.StateSetPayload{State: nitpicking.StateClosed},
			})
			mt.State = nitpicking.StateClosed
			mt.WinningStateOpID = opID
			replaceLeafOp(&mt, []string{prevStateOp}, opID)

			cmtOpID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate comment op_id", Cause: err}
			}
			cmtID, err := generateCommentID(w.ids, id, mt.Comments)
			if err != nil {
				return err
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			ops = append(ops, nitpicking.Operation{
				OpID:         cmtOpID,
				CausalParent: new(mt.CanonicalCreateOpID),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     id,
				OpType:       nitpicking.OpCommentAdd,
				Payload:      nitpicking.CommentAddPayload{CommentID: cmtID, Body: opts.ClosingReason},
			})
			mt.Comments = append(mt.Comments, nitpicking.Comment{
				ID:        cmtID,
				Author:    author,
				Body:      opts.ClosingReason,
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
		res = nitpicking.CloseCompletedResult{
			ClosedIDs:         toClose,
			SkippedClaimedIDs: claimed,
		}
		return nil
	})
	if err != nil {
		return nitpicking.CloseCompletedResult{}, translateStoreError(err)
	}

	if err := w.syncSearchDocs(ctx, metaAfter, upserts, nil); err != nil {
		return nitpicking.CloseCompletedResult{}, err
	}
	return res, nil
}

func selectCompletedCandidates(
	mtMap map[string]MaterializedTicket,
	claimMap map[string]ClaimRecord,
	nodes map[string]hierarchy.TicketNode,
	filters []nitpicking.LabelFilter,
) (candidates, claimed []string) {
	for _, id := range slices.Sorted(maps.Keys(mtMap)) {
		mt := mtMap[id]
		if mt.State != nitpicking.StateOpen {
			continue
		}
		if !matchesLabelFilters(mt.Labels, filters) {
			continue
		}
		_, reasons := hierarchy.EvaluateReadiness(nodes, id)
		if !slices.Contains(reasons, nitpicking.ReasonDescendantsClosed) {
			continue
		}
		candidates = append(candidates, id)
		if _, isClaimed := claimMap[id]; isClaimed {
			claimed = append(claimed, id)
		}
	}
	return candidates, claimed
}

// BatchUndefer transitions multiple deferred tickets to open (CORE-TICKET-014).
func (w *Workspace) BatchUndefer(ctx context.Context, input nitpicking.BatchUndeferInput) (nitpicking.BatchUndeferResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.BatchUndeferResult{}, err
	}
	if err := validation.ValidateAuthor(input.Author); err != nil {
		return nitpicking.BatchUndeferResult{}, err
	}
	hasIDs := len(input.TicketIDs) > 0
	hasFilters := len(input.LabelFilters) > 0
	if hasIDs == hasFilters {
		return nitpicking.BatchUndeferResult{}, validation.NewError("target_selector", "must supply either ticket_ids or label_filters exclusively")
	}
	if hasIDs {
		for _, id := range input.TicketIDs {
			if _, err := validation.ParseTicketID(id, "", "ticket_ids"); err != nil {
				return nitpicking.BatchUndeferResult{}, err
			}
		}
	}
	if hasFilters {
		if err := validateLabelFilters(input.LabelFilters, "label_filters"); err != nil {
			return nitpicking.BatchUndeferResult{}, err
		}
	}
	claimMode := input.ClaimMode
	if claimMode == "" {
		claimMode = nitpicking.ClaimModeFailOnClaimed
	} else if claimMode != nitpicking.ClaimModeFailOnClaimed && claimMode != nitpicking.ClaimModeSkipClaimed {
		return nitpicking.BatchUndeferResult{}, validation.NewError("claim_mode", "invalid claim_mode")
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.BatchUndeferResult{}, err
	}
	nowMS := now.UnixMilli()

	var res nitpicking.BatchUndeferResult
	var upserts []MaterializedTicket
	var metaAfter WorkspaceMeta
	var mutated bool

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
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)

		var seedIDs []string
		if hasIDs {
			seen := make(map[string]struct{}, len(input.TicketIDs))
			for _, rawID := range input.TicketIDs {
				normID, err := validation.ParseTicketID(rawID, meta.Prefix, "ticket_ids")
				if err != nil {
					return err
				}
				if _, dup := seen[normID]; !dup {
					seen[normID] = struct{}{}
					seedIDs = append(seedIDs, normID)
				}
			}
			for _, id := range seedIDs {
				mt, ok := mtMap[id]
				if !ok {
					return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{id}}
				}
				if mt.State != nitpicking.StateDeferred {
					return validation.NewError("ticket_ids", "selected ticket is not in deferred state")
				}
			}
		} else {
			for _, id := range slices.Sorted(maps.Keys(mtMap)) {
				mt := mtMap[id]
				if mt.State == nitpicking.StateDeferred && matchesLabelFilters(mt.Labels, input.LabelFilters) {
					seedIDs = append(seedIDs, id)
				}
			}
			if len(seedIDs) == 0 {
				return nil
			}
		}

		targetSet := make(map[string]struct{})
		skippedSet := make(map[string]struct{})
		claimedConflictSet := make(map[string]struct{})

		children := hierarchy.ChildrenMap(nodes)
		var walkCascade func(id string, visited map[string]struct{})
		walkCascade = func(id string, visited map[string]struct{}) {
			for _, childID := range children[id] {
				if _, seen := visited[childID]; seen {
					continue
				}
				visited[childID] = struct{}{}
				if mtMap[childID].State != nitpicking.StateDeferred {
					continue
				}
				if _, isClaimed := claimMap[childID]; isClaimed {
					if claimMode == nitpicking.ClaimModeFailOnClaimed {
						claimedConflictSet[childID] = struct{}{}
						walkCascade(childID, visited)
					} else {
						skippedSet[childID] = struct{}{}
					}
					continue
				}
				targetSet[childID] = struct{}{}
				walkCascade(childID, visited)
			}
		}

		for _, seedID := range seedIDs {
			if _, isClaimed := claimMap[seedID]; isClaimed {
				if claimMode == nitpicking.ClaimModeFailOnClaimed {
					claimedConflictSet[seedID] = struct{}{}
					if input.Cascade {
						walkCascade(seedID, map[string]struct{}{seedID: {}})
					}
				} else {
					skippedSet[seedID] = struct{}{}
				}
				continue
			}
			targetSet[seedID] = struct{}{}
			if input.Cascade {
				walkCascade(seedID, map[string]struct{}{seedID: {}})
			}
		}

		if len(claimedConflictSet) > 0 {
			return &nitpicking.Error{
				Category:  nitpicking.ErrCategoryClaimConflict,
				Message:   "batch undefer blocked by claimed tickets",
				TicketIDs: slices.Sorted(maps.Keys(claimedConflictSet)),
			}
		}

		targetIDs := slices.Sorted(maps.Keys(targetSet))
		skippedIDs := slices.Sorted(maps.Keys(skippedSet))

		if len(targetIDs) == 0 {
			res = nitpicking.BatchUndeferResult{SkippedClaimedIDs: skippedIDs}
			return nil
		}

		mutated = true
		var ops []nitpicking.Operation
		for _, id := range targetIDs {
			mt := mtMap[id]
			opID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			prevStateOp := mt.WinningStateOpID
			if prevStateOp == "" {
				prevStateOp = mt.CanonicalCreateOpID
			}
			ops = append(ops, nitpicking.Operation{
				OpID:         opID,
				CausalParent: new(prevStateOp),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       input.Author,
				TicketID:     id,
				OpType:       nitpicking.OpStateSet,
				Payload:      nitpicking.StateSetPayload{State: nitpicking.StateOpen},
			})
			mt.State = nitpicking.StateOpen
			mt.WinningStateOpID = opID
			replaceLeafOp(&mt, []string{prevStateOp}, opID)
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
		res = nitpicking.BatchUndeferResult{
			UndeferredIDs:     targetIDs,
			SkippedClaimedIDs: skippedIDs,
		}
		return nil
	})
	if err != nil {
		return nitpicking.BatchUndeferResult{}, translateStoreError(err)
	}

	if mutated {
		if err := w.syncSearchDocs(ctx, metaAfter, upserts, nil); err != nil {
			return nitpicking.BatchUndeferResult{}, err
		}
	}
	return res, nil
}

// DeleteTicket permanently deletes a ticket in any state with explicit child handling (CORE-TICKET-015..017).
func (w *Workspace) DeleteTicket(ctx context.Context, ticketID, author string, opts nitpicking.DeleteTicketOptions) (nitpicking.DeleteTicketResult, error) {
	if err := w.ensureOpen(); err != nil {
		return nitpicking.DeleteTicketResult{}, err
	}
	if err := validation.ValidateAuthor(author); err != nil {
		return nitpicking.DeleteTicketResult{}, err
	}
	if _, err := validation.ParseTicketID(ticketID, "", "ticket_id"); err != nil {
		return nitpicking.DeleteTicketResult{}, err
	}
	if opts.ChildMode != "" &&
		opts.ChildMode != nitpicking.ChildModeDelete &&
		opts.ChildMode != nitpicking.ChildModeDetach &&
		opts.ChildMode != nitpicking.ChildModeDangling {
		return nitpicking.DeleteTicketResult{}, validation.NewError("child_mode", "invalid child_mode")
	}

	now, err := w.now()
	if err != nil {
		return nitpicking.DeleteTicketResult{}, err
	}
	nowMS := now.UnixMilli()

	var deletedIDs []string
	var detachedIDs []string
	var danglingIDs []string
	var appliedChildMode nitpicking.ChildMode
	var normTargetID string
	var upserts []MaterializedTicket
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
		normTargetID = normID
		mts, err := tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err := tx.ListClaims()
		if err != nil {
			return err
		}
		mtMap, claimMap, nodes := buildTicketMap(mts, claims)

		targetMT, ok := mtMap[normID]
		if !ok {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "ticket not found", TicketIDs: []string{normID}}
		}

		children := hierarchy.ChildrenMap(nodes)
		directChildren := children[normID]
		hasChildren := len(directChildren) > 0
		if hasChildren && opts.ChildMode == "" {
			return validation.NewError("child_mode", "child_mode is required when deleting a ticket with children")
		}

		targetClaim, targetClaimed := claimMap[normID]
		if targetClaimed {
			if !tokenMatches(targetClaim, opts.ClaimToken) {
				return &nitpicking.Error{Category: nitpicking.ErrCategoryClaimConflict, Message: "missing or invalid claim_token", TicketIDs: []string{normID}}
			}
		} else if opts.ClaimToken != nil {
			return &nitpicking.Error{Category: nitpicking.ErrCategoryClaimConflict, Message: "claim_token supplied for unclaimed ticket", TicketIDs: []string{normID}}
		}

		var ops []nitpicking.Operation
		emitDelete := func(mt MaterializedTicket) error {
			opID, err := w.ids.NewOpID()
			if err != nil {
				return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
			}
			meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
			parentStateOp := mt.WinningStateOpID
			if parentStateOp == "" {
				parentStateOp = mt.CanonicalCreateOpID
			}
			leaves := slices.Clone(mt.LeafOpIDs)
			if len(leaves) == 0 {
				leaves = []string{parentStateOp}
			}
			slices.Sort(leaves)
			ops = append(ops, nitpicking.Operation{
				OpID:         opID,
				CausalParent: new(parentStateOp),
				ReplicaID:    meta.ReplicaID,
				HLC:          meta.HLC,
				WallTime:     now,
				Author:       author,
				TicketID:     mt.ID,
				OpType:       nitpicking.OpTicketDelete,
				Payload:      nitpicking.TicketDeletePayload{ObservedLeafOps: leaves},
			})
			return nil
		}

		if hasChildren {
			appliedChildMode = opts.ChildMode
		}
		if hasChildren && opts.ChildMode == nitpicking.ChildModeDelete {
			desc := hierarchy.Descendants(nodes, normID)
			var claimedDesc []string
			for _, dID := range desc {
				if _, isClaimed := claimMap[dID]; isClaimed {
					claimedDesc = append(claimedDesc, dID)
				}
			}
			if len(claimedDesc) > 0 {
				slices.Sort(claimedDesc)
				return &nitpicking.Error{
					Category:  nitpicking.ErrCategoryClaimConflict,
					Message:   "descendant tickets hold active claims",
					TicketIDs: claimedDesc,
				}
			}
			allDelete := append([]string{normID}, desc...)
			slices.Sort(allDelete)
			for _, dID := range allDelete {
				if err := emitDelete(mtMap[dID]); err != nil {
					return err
				}
				if err := tx.MarkTicketDeleted(dID); err != nil {
					return err
				}
				if _, isClaimed := claimMap[dID]; isClaimed {
					if err := tx.DeleteClaim(dID); err != nil {
						return err
					}
				}
				deletedIDs = append(deletedIDs, dID)
			}
		} else {
			if hasChildren && opts.ChildMode == nitpicking.ChildModeDetach {
				sortedChildren := slices.Clone(directChildren)
				slices.Sort(sortedChildren)
				for _, childID := range sortedChildren {
					childMT := mtMap[childID]
					opID, err := w.ids.NewOpID()
					if err != nil {
						return &StoreError{Kind: StoreErrIO, Message: "generate op_id", Cause: err}
					}
					meta.HLC = causaltree.AdvanceLocal(meta.HLC, nowMS)
					parentFieldOp := childMT.WinningFieldOpIDs[nitpicking.FieldParent]
					if parentFieldOp == "" {
						parentFieldOp = childMT.CanonicalCreateOpID
					}
					ops = append(ops, nitpicking.Operation{
						OpID:         opID,
						CausalParent: new(parentFieldOp),
						ReplicaID:    meta.ReplicaID,
						HLC:          meta.HLC,
						WallTime:     now,
						Author:       author,
						TicketID:     childID,
						OpType:       nitpicking.OpFieldUpdate,
						Payload:      nitpicking.FieldUpdatePayload{Field: nitpicking.FieldParent, ParentValue: nil},
					})
					childMT.Parent = nil
					childMT.WinningFieldOpIDs[nitpicking.FieldParent] = opID
					replaceLeafOp(&childMT, []string{parentFieldOp}, opID)
					if now.After(childMT.MaxOwnWallTime) {
						childMT.MaxOwnWallTime = now
					}
					if err := tx.UpsertTicket(childMT); err != nil {
						return err
					}
					upserts = append(upserts, childMT)
				}
				detachedIDs = sortedChildren
			} else if hasChildren && opts.ChildMode == nitpicking.ChildModeDangling {
				danglingIDs = slices.Clone(directChildren)
				slices.Sort(danglingIDs)
			}
			if err := emitDelete(targetMT); err != nil {
				return err
			}
			if err := tx.MarkTicketDeleted(normID); err != nil {
				return err
			}
			if targetClaimed {
				if err := tx.DeleteClaim(normID); err != nil {
					return err
				}
			}
			deletedIDs = []string{normID}
		}

		if err := tx.AppendOperations(ops); err != nil {
			return err
		}
		meta.MutationSeq++
		if err := tx.SetMeta(meta); err != nil {
			return err
		}
		metaAfter = meta
		return nil
	})
	if err != nil {
		return nitpicking.DeleteTicketResult{}, translateStoreError(err)
	}

	if err := w.syncSearchDocs(ctx, metaAfter, upserts, deletedIDs); err != nil {
		return nitpicking.DeleteTicketResult{}, err
	}

	return nitpicking.DeleteTicketResult{
		TicketID:         normTargetID,
		DeletedIDs:       deletedIDs,
		DetachedIDs:      detachedIDs,
		DanglingIDs:      danglingIDs,
		AppliedChildMode: appliedChildMode,
	}, nil
}
