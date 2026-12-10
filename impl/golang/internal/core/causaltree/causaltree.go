// Package causaltree implements the workspace-wide single-parent Causal Tree CRDT:
// Hybrid Logical Clock progression, bundle validation, deterministic reduction,
// merge conflict/anomaly reporting, and pure in-memory bundle combination.
package causaltree

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/hierarchy"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// AdvanceLocal advances the workspace HLC for one emitted local operation (CORE-CRDT-003 item 1).
func AdvanceLocal(prev nitpicking.HLC, nowMS int64) nitpicking.HLC {
	nextMS := max(prev.PhysicalMS, nowMS)
	if nextMS == prev.PhysicalMS {
		return nitpicking.HLC{PhysicalMS: nextMS, LogicalCounter: prev.LogicalCounter + 1}
	}
	return nitpicking.HLC{PhysicalMS: nextMS, LogicalCounter: 0}
}

// AdvanceRemote advances the workspace HLC when integrating newlyIntegrated operations
// (CORE-CRDT-003 item 2). If newlyIntegrated is empty, local is returned unchanged.
func AdvanceRemote(local nitpicking.HLC, newlyIntegrated []nitpicking.Operation, nowMS int64) nitpicking.HLC {
	if len(newlyIntegrated) == 0 {
		return local
	}
	remMS := newlyIntegrated[0].HLC.PhysicalMS
	remC := newlyIntegrated[0].HLC.LogicalCounter
	for _, op := range newlyIntegrated[1:] {
		if op.HLC.PhysicalMS > remMS || (op.HLC.PhysicalMS == remMS && op.HLC.LogicalCounter > remC) {
			remMS = op.HLC.PhysicalMS
			remC = op.HLC.LogicalCounter
		}
	}
	nextMS := max(local.PhysicalMS, remMS, nowMS)
	var nextC int64
	switch {
	case nextMS == local.PhysicalMS && nextMS == remMS:
		nextC = max(local.LogicalCounter, remC) + 1
	case nextMS == local.PhysicalMS:
		nextC = local.LogicalCounter + 1
	case nextMS == remMS:
		nextC = remC + 1
	default:
		nextC = 0
	}
	return nitpicking.HLC{PhysicalMS: nextMS, LogicalCounter: nextC}
}

// OperationsSemanticallyEqual reports whether two operations have identical semantic content
// across all envelope fields, whole-millisecond WallTime, and typed payload (CORE-CRDT-007 item 4).
func OperationsSemanticallyEqual(a, b nitpicking.Operation) bool {
	if a.OpID != b.OpID ||
		!equalPtrString(a.CausalParent, b.CausalParent) ||
		a.ReplicaID != b.ReplicaID ||
		a.HLC != b.HLC ||
		a.WallTime.UnixMilli() != b.WallTime.UnixMilli() ||
		a.Author != b.Author ||
		a.TicketID != b.TicketID ||
		a.OpType != b.OpType {
		return false
	}
	return payloadsEqual(a.OpType, a.Payload, b.Payload)
}

func equalPtrString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func equalPtrPriority(a, b *nitpicking.Priority) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func payloadsEqual(opType nitpicking.OpType, pa, pb nitpicking.OperationPayload) bool {
	switch opType {
	case nitpicking.OpTicketCreate:
		a, okA := pa.(nitpicking.TicketCreatePayload)
		b, okB := pb.(nitpicking.TicketCreatePayload)
		return okA && okB &&
			a.Title == b.Title &&
			a.Description == b.Description &&
			a.AcceptanceCriteria == b.AcceptanceCriteria &&
			a.Priority == b.Priority &&
			a.State == b.State &&
			equalPtrString(a.Parent, b.Parent)
	case nitpicking.OpFieldUpdate:
		a, okA := pa.(nitpicking.FieldUpdatePayload)
		b, okB := pb.(nitpicking.FieldUpdatePayload)
		return okA && okB &&
			a.Field == b.Field &&
			equalPtrString(a.StringValue, b.StringValue) &&
			equalPtrPriority(a.PriorityValue, b.PriorityValue) &&
			equalPtrString(a.ParentValue, b.ParentValue)
	case nitpicking.OpStateSet:
		a, okA := pa.(nitpicking.StateSetPayload)
		b, okB := pb.(nitpicking.StateSetPayload)
		return okA && okB && a.State == b.State
	case nitpicking.OpTicketDelete:
		a, okA := pa.(nitpicking.TicketDeletePayload)
		b, okB := pb.(nitpicking.TicketDeletePayload)
		return okA && okB && slices.Equal(a.ObservedLeafOps, b.ObservedLeafOps)
	case nitpicking.OpLabelSet:
		a, okA := pa.(nitpicking.LabelSetPayload)
		b, okB := pb.(nitpicking.LabelSetPayload)
		return okA && okB && a.Key == b.Key && a.Value == b.Value
	case nitpicking.OpLabelRemove:
		a, okA := pa.(nitpicking.LabelRemovePayload)
		b, okB := pb.(nitpicking.LabelRemovePayload)
		return okA && okB && a.Key == b.Key
	case nitpicking.OpRelAdd:
		a, okA := pa.(nitpicking.RelAddPayload)
		b, okB := pb.(nitpicking.RelAddPayload)
		return okA && okB && a.RelType == b.RelType && a.TargetID == b.TargetID
	case nitpicking.OpRelRemove:
		a, okA := pa.(nitpicking.RelRemovePayload)
		b, okB := pb.(nitpicking.RelRemovePayload)
		return okA && okB && a.RelType == b.RelType && a.TargetID == b.TargetID
	case nitpicking.OpCommentAdd:
		a, okA := pa.(nitpicking.CommentAddPayload)
		b, okB := pb.(nitpicking.CommentAddPayload)
		return okA && okB && a.CommentID == b.CommentID && a.Body == b.Body
	default:
		return false
	}
}

func storageErr(msg string) error {
	return &nitpicking.Error{Category: nitpicking.ErrCategoryStorage, Message: msg}
}

// ValidateBundle validates bundle against CORE-CRDT-007 (when existingOps == nil)
// or CORE-CRDT-008 (when existingOps != nil), returning deduplicated normalized operations
// sorted in 4-tuple stamp order.
func ValidateBundle(
	bundle nitpicking.Bundle,
	targetPrefix string,
	existingOps map[string]nitpicking.Operation,
) ([]nitpicking.Operation, error) {
	if bundle.Version != nitpicking.BundleVersion {
		return nil, storageErr("unsupported bundle_version")
	}
	if err := validation.ValidatePrefix(bundle.Prefix, "prefix"); err != nil {
		return nil, err
	}
	if targetPrefix != "" && bundle.Prefix != targetPrefix {
		return nil, validation.PrefixMismatchError("prefix", targetPrefix, bundle.Prefix)
	}

	dedupedMap := make(map[string]nitpicking.Operation, len(bundle.Operations))
	for _, rawOp := range bundle.Operations {
		op, err := validateOperationSyntax(rawOp, bundle.Prefix)
		if err != nil {
			return nil, err
		}
		if prev, dup := dedupedMap[op.OpID]; dup {
			if !OperationsSemanticallyEqual(prev, op) {
				return nil, storageErr("conflicting duplicate op_id within bundle")
			}
			continue
		}
		if existingOps != nil {
			if existing, exists := existingOps[op.OpID]; exists {
				if !OperationsSemanticallyEqual(existing, op) {
					return nil, storageErr("conflicting duplicate op_id against target workspace")
				}
			}
		}
		dedupedMap[op.OpID] = op
	}

	resolutionPool := make(map[string]nitpicking.Operation, len(dedupedMap)+len(existingOps))
	maps.Copy(resolutionPool, existingOps)
	maps.Copy(resolutionPool, dedupedMap)

	deduped := slices.Collect(maps.Values(dedupedMap))
	slices.SortFunc(deduped, nitpicking.CompareOperationStamp)

	if err := validateCausalTree(deduped, resolutionPool); err != nil {
		return nil, err
	}
	return deduped, nil
}

func validateOperationSyntax(op nitpicking.Operation, prefix string) (nitpicking.Operation, error) {
	if err := validation.ValidateASCIIPrintableID(op.OpID, "op_id"); err != nil {
		return nitpicking.Operation{}, err
	}
	if op.CausalParent != nil {
		if err := validation.ValidateASCIIPrintableID(*op.CausalParent, "causal_parent"); err != nil {
			return nitpicking.Operation{}, err
		}
	}
	if (op.CausalParent == nil) != (op.OpType == nitpicking.OpTicketCreate) {
		return nitpicking.Operation{}, validation.NewError("causal_parent", "causal_parent nullability does not match op_type")
	}
	if err := validation.ValidateASCIIPrintableID(op.ReplicaID, "replica_id"); err != nil {
		return nitpicking.Operation{}, err
	}
	if op.HLC.PhysicalMS < 0 || op.HLC.LogicalCounter < 0 {
		return nitpicking.Operation{}, validation.NewError("hlc", "HLC components must be non-negative")
	}
	flooredWall, err := validation.ValidateAndFloorTimestamp(op.WallTime, "wall_time")
	if err != nil {
		return nitpicking.Operation{}, err
	}
	op.WallTime = flooredWall

	if err := validation.ValidateAuthor(op.Author); err != nil {
		return nitpicking.Operation{}, err
	}
	if !validation.IsCanonicalTicketID(op.TicketID, prefix) {
		return nitpicking.Operation{}, validation.NewError("ticket_id", "ticket_id must be canonical and match bundle prefix")
	}

	if err := validatePayloadSyntax(op, prefix); err != nil {
		return nitpicking.Operation{}, err
	}
	return op, nil
}

func validatePayloadSyntax(op nitpicking.Operation, prefix string) error {
	switch op.OpType {
	case nitpicking.OpTicketCreate:
		p, ok := op.Payload.(nitpicking.TicketCreatePayload)
		if !ok {
			return validation.NewError("payload", "invalid ticket_create payload")
		}
		if err := validation.ValidateTitle(p.Title); err != nil {
			return err
		}
		if err := validation.ValidateAssignables(p.Description, "description"); err != nil {
			return err
		}
		if err := validation.ValidateAssignables(p.AcceptanceCriteria, "acceptance_criteria"); err != nil {
			return err
		}
		if err := validation.ValidateCanonicalPriority(p.Priority, "priority"); err != nil {
			return err
		}
		if p.State != nitpicking.StateOpen && p.State != nitpicking.StateDeferred {
			return validation.NewError("state", "ticket_create state must be open or deferred")
		}
		if p.Parent != nil {
			if !validation.IsCanonicalTicketID(*p.Parent, prefix) || *p.Parent == op.TicketID {
				return validation.NewError("parent", "invalid parent ticket_id")
			}
		}
		return nil

	case nitpicking.OpFieldUpdate:
		p, ok := op.Payload.(nitpicking.FieldUpdatePayload)
		if !ok {
			return validation.NewError("payload", "invalid field_update payload")
		}
		switch p.Field {
		case nitpicking.FieldTitle:
			if p.StringValue == nil || p.PriorityValue != nil || p.ParentValue != nil {
				return validation.NewError("value", "title field_update requires string value")
			}
			return validation.ValidateTitle(*p.StringValue)
		case nitpicking.FieldDescription:
			if p.StringValue == nil || p.PriorityValue != nil || p.ParentValue != nil {
				return validation.NewError("value", "description field_update requires string value")
			}
			return validation.ValidateAssignables(*p.StringValue, "description")
		case nitpicking.FieldAcceptanceCriteria:
			if p.StringValue == nil || p.PriorityValue != nil || p.ParentValue != nil {
				return validation.NewError("value", "acceptance_criteria field_update requires string value")
			}
			return validation.ValidateAssignables(*p.StringValue, "acceptance_criteria")
		case nitpicking.FieldPriority:
			if p.PriorityValue == nil || p.StringValue != nil || p.ParentValue != nil {
				return validation.NewError("value", "priority field_update requires priority value")
			}
			return validation.ValidateCanonicalPriority(*p.PriorityValue, "priority")
		case nitpicking.FieldParent:
			if p.StringValue != nil || p.PriorityValue != nil {
				return validation.NewError("value", "parent field_update must not set non-parent values")
			}
			if p.ParentValue != nil && (!validation.IsCanonicalTicketID(*p.ParentValue, prefix) || *p.ParentValue == op.TicketID) {
				return validation.NewError("parent", "invalid parent ticket_id")
			}
			return nil
		default:
			return validation.NewError("field", "unknown field_update field")
		}

	case nitpicking.OpStateSet:
		p, ok := op.Payload.(nitpicking.StateSetPayload)
		if !ok {
			return validation.NewError("payload", "invalid state_set payload")
		}
		return validation.ValidateState(p.State, "state")

	case nitpicking.OpTicketDelete:
		p, ok := op.Payload.(nitpicking.TicketDeletePayload)
		if !ok {
			return validation.NewError("payload", "invalid ticket_delete payload")
		}
		if len(p.ObservedLeafOps) == 0 {
			return validation.NewError("observed_leaf_ops", "observed_leaf_ops must be non-empty")
		}
		for i, leafID := range p.ObservedLeafOps {
			if err := validation.ValidateASCIIPrintableID(leafID, "observed_leaf_ops"); err != nil {
				return err
			}
			if i > 0 && p.ObservedLeafOps[i-1] >= leafID {
				return validation.NewError("observed_leaf_ops", "observed_leaf_ops must be strictly ascending and deduplicated")
			}
		}
		return nil

	case nitpicking.OpLabelSet:
		p, ok := op.Payload.(nitpicking.LabelSetPayload)
		if !ok {
			return validation.NewError("payload", "invalid label_set payload")
		}
		if err := validation.ValidateLabelKey(p.Key, "key"); err != nil {
			return err
		}
		return validation.ValidateLabelValue(p.Value, "value")

	case nitpicking.OpLabelRemove:
		p, ok := op.Payload.(nitpicking.LabelRemovePayload)
		if !ok {
			return validation.NewError("payload", "invalid label_remove payload")
		}
		return validation.ValidateLabelKey(p.Key, "key")

	case nitpicking.OpRelAdd:
		p, ok := op.Payload.(nitpicking.RelAddPayload)
		if !ok {
			return validation.NewError("payload", "invalid rel_add payload")
		}
		if p.RelType != nitpicking.RelBlockedBy && p.RelType != nitpicking.RelRelatedTo {
			return validation.NewError("rel_type", "rel_type must be blocked_by or related_to")
		}
		if !validation.IsCanonicalTicketID(p.TargetID, prefix) || p.TargetID == op.TicketID {
			return validation.NewError("target_id", "invalid target_id")
		}
		return nil

	case nitpicking.OpRelRemove:
		p, ok := op.Payload.(nitpicking.RelRemovePayload)
		if !ok {
			return validation.NewError("payload", "invalid rel_remove payload")
		}
		if p.RelType != nitpicking.RelBlockedBy && p.RelType != nitpicking.RelRelatedTo {
			return validation.NewError("rel_type", "rel_type must be blocked_by or related_to")
		}
		if !validation.IsCanonicalTicketID(p.TargetID, prefix) || p.TargetID == op.TicketID {
			return validation.NewError("target_id", "invalid target_id")
		}
		return nil

	case nitpicking.OpCommentAdd:
		p, ok := op.Payload.(nitpicking.CommentAddPayload)
		if !ok {
			return validation.NewError("payload", "invalid comment_add payload")
		}
		if !validation.IsCanonicalCommentID(p.CommentID, op.TicketID) {
			return validation.NewError("comment_id", "invalid canonical comment_id for ticket")
		}
		return validation.ValidateNonWhitespaceText(p.Body, "body")

	default:
		return validation.NewError("op_type", "unknown op_type")
	}
}

func validateCausalTree(opsToCheck []nitpicking.Operation, pool map[string]nitpicking.Operation) error {
	// 1. Verify parent existence, same ticket_id, and per-op_type parent constraints.
	for _, op := range opsToCheck {
		if op.CausalParent == nil {
			continue
		}
		parent, ok := pool[*op.CausalParent]
		if !ok {
			return validation.NewError("causal_parent", "causal_parent operation not found")
		}
		if parent.TicketID != op.TicketID {
			return validation.NewError("causal_parent", "causal_parent targets a different ticket_id")
		}
		if err := validateParentOpType(op, parent); err != nil {
			return err
		}
	}

	// 2. Verify acyclicity (every op reaches a ticket_create root without cycles).
	state := make(map[string]uint8, len(pool)) // 1=visiting, 2=valid
	for _, op := range opsToCheck {
		if err := checkAcyclic(op.OpID, pool, state); err != nil {
			return err
		}
	}

	// 3. Verify ticket_delete.observed_leaf_ops against pool.
	for _, op := range opsToCheck {
		if op.OpType != nitpicking.OpTicketDelete {
			continue
		}
		delPayload, ok := op.Payload.(nitpicking.TicketDeletePayload)
		if !ok {
			return validation.NewError("payload", "invalid ticket_delete payload")
		}
		parentMatched := false
		for _, leafID := range delPayload.ObservedLeafOps {
			leafOp, ok := pool[leafID]
			if !ok {
				return validation.NewError("observed_leaf_ops", "observed_leaf_ops references missing operation")
			}
			if leafOp.TicketID != op.TicketID || leafOp.OpType == nitpicking.OpTicketDelete {
				return validation.NewError("observed_leaf_ops", "observed_leaf_ops must reference non-delete ops on the same ticket")
			}
			if op.CausalParent != nil && IsAncestorOrEqual(*op.CausalParent, leafID, pool) {
				parentMatched = true
			}
		}
		if !parentMatched {
			return validation.NewError("observed_leaf_ops", "ticket_delete causal_parent must be equal to or an ancestor of an observed leaf")
		}
	}
	return nil
}

func validateParentOpType(op, parent nitpicking.Operation) error {
	switch op.OpType {
	case nitpicking.OpTicketCreate:
		return validation.NewError("causal_parent", "ticket_create must have null causal_parent")
	case nitpicking.OpFieldUpdate:
		p, ok := op.Payload.(nitpicking.FieldUpdatePayload)
		if !ok {
			return validation.NewError("payload", "invalid field_update payload")
		}
		if parent.OpType == nitpicking.OpTicketCreate {
			return nil
		}
		if parent.OpType == nitpicking.OpFieldUpdate {
			if pp, ok := parent.Payload.(nitpicking.FieldUpdatePayload); ok && pp.Field == p.Field {
				return nil
			}
		}
		return validation.NewError("causal_parent", "field_update causal_parent must target ticket_create or same-field field_update")
	case nitpicking.OpStateSet:
		if parent.OpType == nitpicking.OpTicketCreate {
			return nil
		}
		if parent.OpType == nitpicking.OpStateSet {
			if pp, ok := parent.Payload.(nitpicking.StateSetPayload); ok && pp.State != nitpicking.StateClosed {
				return nil
			}
		}
		return validation.NewError("causal_parent", "state_set causal_parent must target ticket_create or non-closed state_set")
	case nitpicking.OpTicketDelete:
		if parent.OpType == nitpicking.OpTicketCreate || parent.OpType == nitpicking.OpStateSet {
			return nil
		}
		return validation.NewError("causal_parent", "ticket_delete causal_parent must target ticket_create or state_set")
	case nitpicking.OpLabelSet:
		p, ok := op.Payload.(nitpicking.LabelSetPayload)
		if !ok {
			return validation.NewError("payload", "invalid label_set payload")
		}
		k := validation.LabelKeyFold(p.Key)
		if parent.OpType == nitpicking.OpTicketCreate {
			return nil
		}
		if parent.OpType == nitpicking.OpLabelSet {
			if pp, ok := parent.Payload.(nitpicking.LabelSetPayload); ok && validation.LabelKeyFold(pp.Key) == k {
				return nil
			}
		}
		return validation.NewError("causal_parent", "label_set causal_parent must target ticket_create or same-key label_set")
	case nitpicking.OpLabelRemove:
		p, ok := op.Payload.(nitpicking.LabelRemovePayload)
		if !ok {
			return validation.NewError("payload", "invalid label_remove payload")
		}
		k := validation.LabelKeyFold(p.Key)
		if parent.OpType == nitpicking.OpLabelSet {
			if pp, ok := parent.Payload.(nitpicking.LabelSetPayload); ok && validation.LabelKeyFold(pp.Key) == k {
				return nil
			}
		}
		return validation.NewError("causal_parent", "label_remove causal_parent must target same-key label_set")
	case nitpicking.OpRelAdd, nitpicking.OpCommentAdd:
		if parent.OpType == nitpicking.OpTicketCreate {
			return nil
		}
		return validation.NewError("causal_parent", "rel_add/comment_add causal_parent must target ticket_create")
	case nitpicking.OpRelRemove:
		p, ok := op.Payload.(nitpicking.RelRemovePayload)
		if !ok {
			return validation.NewError("payload", "invalid rel_remove payload")
		}
		if parent.OpType == nitpicking.OpRelAdd {
			if rp, ok := parent.Payload.(nitpicking.RelAddPayload); ok && rp.RelType == p.RelType && rp.TargetID == p.TargetID {
				return nil
			}
		}
		return validation.NewError("causal_parent", "rel_remove causal_parent must target matching rel_add")
	default:
		return validation.NewError("op_type", "unknown op_type")
	}
}

func checkAcyclic(id string, pool map[string]nitpicking.Operation, state map[string]uint8) error {
	var path []string
	curr := id
	for {
		switch state[curr] {
		case 2:
			for _, p := range path {
				state[p] = 2
			}
			return nil
		case 1:
			return validation.NewError("causal_parent", "cycle detected in Causal Tree")
		}
		op, ok := pool[curr]
		if !ok {
			return validation.NewError("causal_parent", "missing causal_parent in Causal Tree")
		}
		state[curr] = 1
		path = append(path, curr)
		if op.CausalParent == nil {
			for _, p := range path {
				state[p] = 2
			}
			return nil
		}
		curr = *op.CausalParent
	}
}

// IsAncestorOrEqual reports whether ancestorID == descendantID or ancestorID is
// reachable by walking causal_parent upward from descendantID.
func IsAncestorOrEqual(ancestorID, descendantID string, pool map[string]nitpicking.Operation) bool {
	curr := descendantID
	for range len(pool) + 1 {
		if curr == ancestorID {
			return true
		}
		op, ok := pool[curr]
		if !ok || op.CausalParent == nil {
			return false
		}
		curr = *op.CausalParent
	}
	return false
}

// ReducedTicket holds the deterministically reduced CRDT state for a single ticket.
type ReducedTicket struct {
	ID                    string
	Deleted               bool
	CanonicalCreateOpID   string
	CreatedAt             time.Time
	Author                string
	Title                 string
	Description           string
	AcceptanceCriteria    string
	Priority              nitpicking.Priority
	Parent                *string
	State                 nitpicking.State
	WinningFieldOpIDs     map[nitpicking.FieldName]string
	WinningStateOpID      string
	Labels                map[string]nitpicking.Label // key: folded ASCII key
	SurvivingLabelOpIDs   map[string][]string         // key: folded ASCII key -> surviving op_ids (stamp ascending)
	BlockedBy             []string                    // sorted canonical target IDs
	SurvivingBlockedByOps map[string][]string         // targetID -> surviving rel_add op_ids
	RelatedTo             []string                    // sorted canonical target IDs (from this ticket's own surviving rel_adds)
	SurvivingRelatedToOps map[string][]string         // targetID -> surviving rel_add op_ids owned by this ticket
	Comments              []nitpicking.Comment        // deduplicated and ordered
	LeafOpIDs             []string                    // sorted ascending
	MaxOwnWallTime        time.Time
}

// ReducedState holds the full CRDT reduction across a workspace's operation set.
type ReducedState struct {
	OpByID  map[string]nitpicking.Operation
	Tickets map[string]*ReducedTicket
}

// Reduce computes the deterministic Causal Tree CRDT state from ops (CORE-CRDT-005).
func Reduce(ops []nitpicking.Operation) *ReducedState {
	sorted := slices.Clone(ops)
	slices.SortFunc(sorted, nitpicking.CompareOperationStamp)

	opByID := make(map[string]nitpicking.Operation, len(sorted))
	children := make(map[string][]nitpicking.Operation)
	opsByTicket := make(map[string][]nitpicking.Operation)

	for _, op := range sorted {
		opByID[op.OpID] = op
		opsByTicket[op.TicketID] = append(opsByTicket[op.TicketID], op)
		if op.CausalParent != nil {
			children[*op.CausalParent] = append(children[*op.CausalParent], op)
		}
	}

	tickets := make(map[string]*ReducedTicket, len(opsByTicket))
	for ticketID, tOps := range opsByTicket {
		rt := reduceTicket(ticketID, tOps, children)
		if rt != nil {
			tickets[ticketID] = rt
		}
	}

	return &ReducedState{
		OpByID:  opByID,
		Tickets: tickets,
	}
}

func reduceTicket(ticketID string, tOps []nitpicking.Operation, children map[string][]nitpicking.Operation) *ReducedTicket {
	var createOps []nitpicking.Operation
	var hasDelete bool
	var maxWall time.Time
	var leafOpIDs []string

	for _, op := range tOps {
		if op.OpType == nitpicking.OpTicketCreate {
			createOps = append(createOps, op)
		}
		if op.OpType == nitpicking.OpTicketDelete {
			hasDelete = true
		}
		if op.WallTime.After(maxWall) {
			maxWall = op.WallTime
		}
		if len(children[op.OpID]) == 0 {
			leafOpIDs = append(leafOpIDs, op.OpID)
		}
	}
	if len(createOps) == 0 {
		return nil
	}
	slices.Sort(leafOpIDs)

	canonicalCreate := createOps[0]
	cp, ok := canonicalCreate.Payload.(nitpicking.TicketCreatePayload)
	if !ok {
		return nil
	}

	rt := &ReducedTicket{
		ID:                    ticketID,
		Deleted:               hasDelete,
		CanonicalCreateOpID:   canonicalCreate.OpID,
		CreatedAt:             canonicalCreate.WallTime,
		Author:                canonicalCreate.Author,
		Title:                 cp.Title,
		Description:           cp.Description,
		AcceptanceCriteria:    cp.AcceptanceCriteria,
		Priority:              cp.Priority,
		Parent:                clonePtr(cp.Parent),
		State:                 cp.State,
		WinningFieldOpIDs:     make(map[nitpicking.FieldName]string, 5),
		WinningStateOpID:      canonicalCreate.OpID,
		Labels:                make(map[string]nitpicking.Label),
		SurvivingLabelOpIDs:   make(map[string][]string),
		SurvivingBlockedByOps: make(map[string][]string),
		SurvivingRelatedToOps: make(map[string][]string),
		LeafOpIDs:             leafOpIDs,
		MaxOwnWallTime:        maxWall,
	}

	// Scalar fields: tOps is already sorted ascending by stamp, so the last write wins.
	for _, fn := range []nitpicking.FieldName{
		nitpicking.FieldTitle,
		nitpicking.FieldDescription,
		nitpicking.FieldAcceptanceCriteria,
		nitpicking.FieldPriority,
		nitpicking.FieldParent,
	} {
		rt.WinningFieldOpIDs[fn] = canonicalCreate.OpID
	}
	var closedOp *nitpicking.Operation
	type commentEntry struct {
		comment nitpicking.Comment
		op      nitpicking.Operation
	}
	commentByID := make(map[string]commentEntry)

	for _, op := range tOps {
		switch op.OpType {
		case nitpicking.OpTicketCreate:
			p, ok := op.Payload.(nitpicking.TicketCreatePayload)
			if !ok {
				continue
			}
			rt.Title = p.Title
			rt.Description = p.Description
			rt.AcceptanceCriteria = p.AcceptanceCriteria
			rt.Priority = p.Priority
			rt.Parent = clonePtr(p.Parent)
			for _, fn := range []nitpicking.FieldName{
				nitpicking.FieldTitle,
				nitpicking.FieldDescription,
				nitpicking.FieldAcceptanceCriteria,
				nitpicking.FieldPriority,
				nitpicking.FieldParent,
			} {
				rt.WinningFieldOpIDs[fn] = op.OpID
			}
			if closedOp == nil {
				rt.State = p.State
				rt.WinningStateOpID = op.OpID
			}

		case nitpicking.OpFieldUpdate:
			p, ok := op.Payload.(nitpicking.FieldUpdatePayload)
			if !ok {
				continue
			}
			rt.WinningFieldOpIDs[p.Field] = op.OpID
			switch p.Field {
			case nitpicking.FieldTitle:
				rt.Title = *p.StringValue
			case nitpicking.FieldDescription:
				rt.Description = *p.StringValue
			case nitpicking.FieldAcceptanceCriteria:
				rt.AcceptanceCriteria = *p.StringValue
			case nitpicking.FieldPriority:
				rt.Priority = *p.PriorityValue
			case nitpicking.FieldParent:
				rt.Parent = clonePtr(p.ParentValue)
			}

		case nitpicking.OpStateSet:
			p, ok := op.Payload.(nitpicking.StateSetPayload)
			if !ok {
				continue
			}
			if p.State == nitpicking.StateClosed {
				if closedOp == nil {
					opCopy := op
					closedOp = &opCopy
					rt.State = nitpicking.StateClosed
					rt.WinningStateOpID = op.OpID
				}
			} else if closedOp == nil {
				rt.State = p.State
				rt.WinningStateOpID = op.OpID
			}

		case nitpicking.OpLabelSet:
			p, ok := op.Payload.(nitpicking.LabelSetPayload)
			if !ok {
				continue
			}
			folded := validation.LabelKeyFold(p.Key)
			if labelOpSurvives(op.OpID, folded, children) {
				rt.Labels[folded] = nitpicking.Label(p)
				rt.SurvivingLabelOpIDs[folded] = append(rt.SurvivingLabelOpIDs[folded], op.OpID)
			}

		case nitpicking.OpRelAdd:
			p, ok := op.Payload.(nitpicking.RelAddPayload)
			if !ok {
				continue
			}
			if relOpSurvives(op.OpID, children) {
				switch p.RelType {
				case nitpicking.RelBlockedBy:
					rt.SurvivingBlockedByOps[p.TargetID] = append(rt.SurvivingBlockedByOps[p.TargetID], op.OpID)
				case nitpicking.RelRelatedTo:
					rt.SurvivingRelatedToOps[p.TargetID] = append(rt.SurvivingRelatedToOps[p.TargetID], op.OpID)
				case nitpicking.RelBlocks:
				}
			}

		case nitpicking.OpCommentAdd:
			p, ok := op.Payload.(nitpicking.CommentAddPayload)
			if !ok {
				continue
			}
			if _, dup := commentByID[p.CommentID]; !dup {
				// tOps is ascending by stamp, so the first occurrence has the smallest stamp.
				commentByID[p.CommentID] = commentEntry{
					comment: nitpicking.Comment{
						ID:        p.CommentID,
						Author:    op.Author,
						Body:      p.Body,
						CreatedAt: op.WallTime,
					},
					op: op,
				}
			}

		case nitpicking.OpTicketDelete, nitpicking.OpLabelRemove, nitpicking.OpRelRemove:
		}
	}

	rt.BlockedBy = slices.Sorted(maps.Keys(rt.SurvivingBlockedByOps))
	rt.RelatedTo = slices.Sorted(maps.Keys(rt.SurvivingRelatedToOps))

	if len(commentByID) > 0 {
		entries := slices.Collect(maps.Values(commentByID))
		slices.SortFunc(entries, func(a, b commentEntry) int {
			return cmp.Or(
				cmp.Compare(a.comment.CreatedAt.UnixMilli(), b.comment.CreatedAt.UnixMilli()),
				nitpicking.CompareOperationStamp(a.op, b.op),
			)
		})
		rt.Comments = make([]nitpicking.Comment, len(entries))
		for i, e := range entries {
			rt.Comments[i] = e.comment
		}
	}

	return rt
}

func labelOpSurvives(opID, foldedKey string, children map[string][]nitpicking.Operation) bool {
	for _, child := range children[opID] {
		switch child.OpType {
		case nitpicking.OpLabelSet:
			if p, ok := child.Payload.(nitpicking.LabelSetPayload); ok && validation.LabelKeyFold(p.Key) == foldedKey {
				return false
			}
		case nitpicking.OpLabelRemove:
			if p, ok := child.Payload.(nitpicking.LabelRemovePayload); ok && validation.LabelKeyFold(p.Key) == foldedKey {
				return false
			}
		case nitpicking.OpTicketCreate, nitpicking.OpFieldUpdate, nitpicking.OpStateSet,
			nitpicking.OpTicketDelete, nitpicking.OpRelAdd, nitpicking.OpRelRemove, nitpicking.OpCommentAdd:
		}
	}
	return true
}

func relOpSurvives(opID string, children map[string][]nitpicking.Operation) bool {
	for _, child := range children[opID] {
		if child.OpType == nitpicking.OpRelRemove {
			return false
		}
	}
	return true
}

func clonePtr(p *string) *string {
	if p == nil {
		return nil
	}
	return new(*p)
}

// BuildHistory builds the immutable chronological audit history for ticketID (CORE-CRDT-005 item 8, CORE-TICKET-024).
func BuildHistory(ticketID string, allOps []nitpicking.Operation) []nitpicking.HistoryEntry {
	sorted := slices.Clone(allOps)
	slices.SortFunc(sorted, nitpicking.CompareOperationStamp)

	var entries []nitpicking.HistoryEntry
	for _, op := range sorted {
		if op.TicketID == ticketID {
			entries = append(entries, nitpicking.HistoryEntry{
				OpID:     op.OpID,
				Author:   op.Author,
				WallTime: op.WallTime,
				OpType:   op.OpType,
				Payload:  op.Payload,
			})
			continue
		}
		switch op.OpType {
		case nitpicking.OpRelAdd:
			p, ok := op.Payload.(nitpicking.RelAddPayload)
			if ok && p.TargetID == ticketID {
				projected := p.RelType
				if p.RelType == nitpicking.RelBlockedBy {
					projected = nitpicking.RelBlocks
				}
				entries = append(entries, nitpicking.HistoryEntry{
					OpID:     op.OpID,
					Author:   op.Author,
					WallTime: op.WallTime,
					OpType:   op.OpType,
					Payload:  nitpicking.RelAddPayload{RelType: projected, TargetID: op.TicketID},
				})
			}
		case nitpicking.OpRelRemove:
			p, ok := op.Payload.(nitpicking.RelRemovePayload)
			if ok && p.TargetID == ticketID {
				projected := p.RelType
				if p.RelType == nitpicking.RelBlockedBy {
					projected = nitpicking.RelBlocks
				}
				entries = append(entries, nitpicking.HistoryEntry{
					OpID:     op.OpID,
					Author:   op.Author,
					WallTime: op.WallTime,
					OpType:   op.OpType,
					Payload:  nitpicking.RelRemovePayload{RelType: projected, TargetID: op.TicketID},
				})
			}
		case nitpicking.OpTicketCreate, nitpicking.OpFieldUpdate, nitpicking.OpStateSet,
			nitpicking.OpTicketDelete, nitpicking.OpLabelSet, nitpicking.OpLabelRemove, nitpicking.OpCommentAdd:
		}
	}
	return entries
}

// ComputeMergeReport computes the deterministic MergeReport and post-merge ReducedState
// for merging incomingDeduped into preMergeOps (CORE-CRDT-010).
func ComputeMergeReport(preMergeOps, incomingDeduped []nitpicking.Operation) (nitpicking.MergeReport, *ReducedState) {
	preMap := make(map[string]nitpicking.Operation, len(preMergeOps))
	for _, op := range preMergeOps {
		preMap[op.OpID] = op
	}

	var newlyIntegrated []nitpicking.Operation
	seenIncoming := make(map[string]struct{}, len(incomingDeduped))
	alreadyPresent := 0
	for _, op := range incomingDeduped {
		if _, seen := seenIncoming[op.OpID]; seen {
			continue
		}
		seenIncoming[op.OpID] = struct{}{}
		if _, exists := preMap[op.OpID]; exists {
			alreadyPresent++
		} else {
			newlyIntegrated = append(newlyIntegrated, op)
		}
	}

	mergedOps := make([]nitpicking.Operation, 0, len(preMergeOps)+len(newlyIntegrated))
	mergedOps = append(mergedOps, preMergeOps...)
	mergedOps = append(mergedOps, newlyIntegrated...)
	slices.SortFunc(mergedOps, nitpicking.CompareOperationStamp)

	preState := Reduce(preMergeOps)
	postState := Reduce(mergedOps)

	nodes := ToHierarchyNodes(postState)
	anomalies := hierarchy.DetectStructuralAnomalies(nodes)
	conflicts := detectConflicts(preMergeOps, newlyIntegrated, preState, postState)

	return nitpicking.MergeReport{
		OperationsAdded:          len(newlyIntegrated),
		OperationsAlreadyPresent: alreadyPresent,
		OperationsLocalOnly:      len(preMap) - alreadyPresent,
		StructuralAnomalies:      anomalies,
		Conflicts:                conflicts,
	}, postState
}

// ToHierarchyNodes converts non-deleted tickets in ReducedState to hierarchy.TicketNode map.
// Symmetric related_to edges are materialized on both endpoints for graph/scope queries.
func ToHierarchyNodes(state *ReducedState) map[string]hierarchy.TicketNode {
	nodes := make(map[string]hierarchy.TicketNode, len(state.Tickets))
	relatedAdj := make(map[string]map[string]struct{})
	for id, rt := range state.Tickets {
		if rt.Deleted {
			continue
		}
		for _, targetID := range rt.RelatedTo {
			if target, ok := state.Tickets[targetID]; ok && !target.Deleted {
				if relatedAdj[id] == nil {
					relatedAdj[id] = make(map[string]struct{})
				}
				if relatedAdj[targetID] == nil {
					relatedAdj[targetID] = make(map[string]struct{})
				}
				relatedAdj[id][targetID] = struct{}{}
				relatedAdj[targetID][id] = struct{}{}
			}
		}
	}
	for id, rt := range state.Tickets {
		if rt.Deleted {
			continue
		}
		var related []string
		if len(relatedAdj[id]) > 0 {
			related = slices.Sorted(maps.Keys(relatedAdj[id]))
		}
		nodes[id] = hierarchy.TicketNode{
			ID:        rt.ID,
			Title:     rt.Title,
			Priority:  rt.Priority,
			State:     rt.State,
			Parent:    clonePtr(rt.Parent),
			BlockedBy: slices.Clone(rt.BlockedBy),
			RelatedTo: related,
		}
	}
	return nodes
}

func detectConflicts(
	preMergeOps, newlyIntegrated []nitpicking.Operation,
	preState, postState *ReducedState,
) []nitpicking.MergeConflict {
	if len(newlyIntegrated) == 0 {
		return nil
	}
	preByTicket := groupByTicketSorted(preMergeOps)
	newByTicket := groupByTicketSorted(newlyIntegrated)

	var conflicts []nitpicking.MergeConflict
	for _, ticketID := range slices.Sorted(maps.Keys(postState.Tickets)) {
		postTicket := postState.Tickets[ticketID]
		preTicket := preState.Tickets[ticketID]
		preOps := preByTicket[ticketID]
		newOps := newByTicket[ticketID]
		if len(preOps) == 0 || len(newOps) == 0 {
			continue
		}

		// 1. ticket_id_collision
		preCreate, hasPreCreate := earliestCreate(preOps)
		newCreate, hasNewCreate := earliestCreate(newOps)
		if hasPreCreate && hasNewCreate {
			conflicts = append(conflicts, makeConflict(
				ticketID,
				nitpicking.ConflictTicketIDCollision,
				nil,
				preCreate,
				newCreate,
				smallerStampWinner(preCreate, newCreate),
			))
		}

		// 2. superseded_by_delete
		if c, ok := detectSupersededByDelete(ticketID, preOps, newOps, postState); ok {
			conflicts = append(conflicts, c)
		}

		if postTicket.Deleted {
			continue
		}

		// 3. superseded_by_close
		if c, ok := detectSupersededByClose(ticketID, preTicket, preOps, newOps, postState); ok {
			conflicts = append(conflicts, c)
		}

		// 4. concurrent_field_write
		for _, fn := range []nitpicking.FieldName{
			nitpicking.FieldTitle,
			nitpicking.FieldDescription,
			nitpicking.FieldAcceptanceCriteria,
			nitpicking.FieldPriority,
			nitpicking.FieldParent,
		} {
			localOp, hasLocal := greatestFieldOp(preOps, fn)
			incOp, hasInc := greatestFieldOp(newOps, fn)
			if !hasLocal || !hasInc || localOp.OpID == incOp.OpID {
				continue
			}
			if localOp.OpType == nitpicking.OpTicketCreate && incOp.OpType == nitpicking.OpTicketCreate {
				continue
			}
			if !IsAncestorOrEqual(localOp.OpID, incOp.OpID, postState.OpByID) &&
				!IsAncestorOrEqual(incOp.OpID, localOp.OpID, postState.OpByID) {
				conflicts = append(conflicts, makeConflict(
					ticketID,
					nitpicking.ConflictConcurrentFieldWrite,
					new(string(fn)),
					localOp,
					incOp,
					greaterStampWinner(localOp, incOp),
				))
			}
		}

		// 5. concurrent_state_write (post-merge non-deleted, non-closed)
		if postTicket.State != nitpicking.StateClosed {
			localOp, hasLocal := greatestStateOp(preOps)
			incOp, hasInc := greatestStateOp(newOps)
			if hasLocal && hasInc && localOp.OpID != incOp.OpID &&
				!(localOp.OpType == nitpicking.OpTicketCreate && incOp.OpType == nitpicking.OpTicketCreate) &&
				!IsAncestorOrEqual(localOp.OpID, incOp.OpID, postState.OpByID) &&
				!IsAncestorOrEqual(incOp.OpID, localOp.OpID, postState.OpByID) {
				conflicts = append(conflicts, makeConflict(
					ticketID,
					nitpicking.ConflictConcurrentStateWrite,
					nil,
					localOp,
					incOp,
					greaterStampWinner(localOp, incOp),
				))
			}
		}

		// 6. concurrent_label_write
		for _, foldedKey := range slices.Sorted(maps.Keys(postTicket.SurvivingLabelOpIDs)) {
			survivingIDs := postTicket.SurvivingLabelOpIDs[foldedKey]
			var bestPre, bestNew *nitpicking.Operation
			for _, opID := range survivingIDs {
				op := postState.OpByID[opID]
				if isInOps(opID, preOps) {
					bestPre = maxStampOp(bestPre, op)
				} else if isInOps(opID, newOps) {
					bestNew = maxStampOp(bestNew, op)
				}
			}
			if bestPre != nil && bestNew != nil {
				conflicts = append(conflicts, makeConflict(
					ticketID,
					nitpicking.ConflictConcurrentLabelWrite,
					new(foldedKey),
					*bestPre,
					*bestNew,
					greaterStampWinner(*bestPre, *bestNew),
				))
			}
		}
	}

	slices.SortFunc(conflicts, compareMergeConflict)
	return conflicts
}

func groupByTicketSorted(ops []nitpicking.Operation) map[string][]nitpicking.Operation {
	grouped := make(map[string][]nitpicking.Operation)
	for _, op := range ops {
		grouped[op.TicketID] = append(grouped[op.TicketID], op)
	}
	for id, list := range grouped {
		slices.SortFunc(list, nitpicking.CompareOperationStamp)
		grouped[id] = list
	}
	return grouped
}

func earliestCreate(ops []nitpicking.Operation) (nitpicking.Operation, bool) {
	for _, op := range ops {
		if op.OpType == nitpicking.OpTicketCreate {
			return op, true
		}
	}
	return nitpicking.Operation{}, false
}

func detectSupersededByDelete(
	ticketID string,
	preOps, newOps []nitpicking.Operation,
	postState *ReducedState,
) (nitpicking.MergeConflict, bool) {
	observedLeaves := make(map[string]struct{})
	var preDel, newDel *nitpicking.Operation
	for _, op := range preOps {
		if op.OpType == nitpicking.OpTicketDelete {
			if preDel == nil {
				opCopy := op
				preDel = &opCopy
			}
			if dp, ok := op.Payload.(nitpicking.TicketDeletePayload); ok {
				for _, leaf := range dp.ObservedLeafOps {
					observedLeaves[leaf] = struct{}{}
				}
			}
		}
	}
	for _, op := range newOps {
		if op.OpType == nitpicking.OpTicketDelete {
			if newDel == nil {
				opCopy := op
				newDel = &opCopy
			}
			if dp, ok := op.Payload.(nitpicking.TicketDeletePayload); ok {
				for _, leaf := range dp.ObservedLeafOps {
					observedLeaves[leaf] = struct{}{}
				}
			}
		}
	}
	if len(observedLeaves) == 0 {
		return nitpicking.MergeConflict{}, false
	}

	isObserved := func(opID string) bool {
		for leafID := range observedLeaves {
			if IsAncestorOrEqual(opID, leafID, postState.OpByID) {
				return true
			}
		}
		return false
	}

	if preDel == nil && newDel != nil {
		for _, preOp := range slices.Backward(preOps) {
			if preOp.OpType != nitpicking.OpTicketDelete && !isObserved(preOp.OpID) {
				return makeConflict(ticketID, nitpicking.ConflictSupersededByDelete, nil, preOp, *newDel, nitpicking.ConflictWinnerIncoming), true
			}
		}
	}
	if preDel != nil {
		for _, newOp := range slices.Backward(newOps) {
			if newOp.OpType != nitpicking.OpTicketDelete && !isObserved(newOp.OpID) {
				return makeConflict(ticketID, nitpicking.ConflictSupersededByDelete, nil, *preDel, newOp, nitpicking.ConflictWinnerLocal), true
			}
		}
	}
	return nitpicking.MergeConflict{}, false
}

func detectSupersededByClose(
	ticketID string,
	preTicket *ReducedTicket,
	preOps, newOps []nitpicking.Operation,
	postState *ReducedState,
) (nitpicking.MergeConflict, bool) {
	if preTicket == nil {
		return nitpicking.MergeConflict{}, false
	}
	if preTicket.State != nitpicking.StateClosed {
		var newClose *nitpicking.Operation
		for _, op := range newOps {
			if op.OpType == nitpicking.OpStateSet {
				if sp, ok := op.Payload.(nitpicking.StateSetPayload); ok && sp.State == nitpicking.StateClosed {
					opCopy := op
					newClose = &opCopy
					break
				}
			}
		}
		if newClose == nil {
			return nitpicking.MergeConflict{}, false
		}
		wLocal, ok := postState.OpByID[preTicket.WinningStateOpID]
		if ok && wLocal.OpType == nitpicking.OpStateSet &&
			!IsAncestorOrEqual(wLocal.OpID, newClose.OpID, postState.OpByID) {
			return makeConflict(ticketID, nitpicking.ConflictSupersededByClose, nil, wLocal, *newClose, nitpicking.ConflictWinnerIncoming), true
		}
		return nitpicking.MergeConflict{}, false
	}

	// Pre-merge ticket was already closed.
	localClose := postState.OpByID[preTicket.WinningStateOpID]
	for _, op := range slices.Backward(newOps) {
		if op.OpType == nitpicking.OpStateSet {
			if sp, ok := op.Payload.(nitpicking.StateSetPayload); ok {
				if (sp.State == nitpicking.StateOpen || sp.State == nitpicking.StateDeferred) &&
					!IsAncestorOrEqual(op.OpID, localClose.OpID, postState.OpByID) {
					return makeConflict(ticketID, nitpicking.ConflictSupersededByClose, nil, localClose, op, nitpicking.ConflictWinnerLocal), true
				}
			}
		}
	}
	return nitpicking.MergeConflict{}, false
}

func greatestFieldOp(ops []nitpicking.Operation, fn nitpicking.FieldName) (nitpicking.Operation, bool) {
	for _, op := range slices.Backward(ops) {

		if op.OpType == nitpicking.OpTicketCreate {
			return op, true
		}
		if op.OpType == nitpicking.OpFieldUpdate {
			if fp, ok := op.Payload.(nitpicking.FieldUpdatePayload); ok && fp.Field == fn {
				return op, true
			}
		}
	}
	return nitpicking.Operation{}, false
}

func greatestStateOp(ops []nitpicking.Operation) (nitpicking.Operation, bool) {
	for _, op := range slices.Backward(ops) {
		if op.OpType == nitpicking.OpTicketCreate || op.OpType == nitpicking.OpStateSet {
			return op, true
		}
	}
	return nitpicking.Operation{}, false
}

func isInOps(opID string, ops []nitpicking.Operation) bool {
	for _, op := range ops {
		if op.OpID == opID {
			return true
		}
	}
	return false
}

func maxStampOp(curr *nitpicking.Operation, candidate nitpicking.Operation) *nitpicking.Operation {
	if curr == nil || nitpicking.CompareOperationStamp(*curr, candidate) < 0 {
		return new(candidate)
	}
	return curr
}

func smallerStampWinner(localOp, incomingOp nitpicking.Operation) nitpicking.ConflictWinner {
	if nitpicking.CompareOperationStamp(localOp, incomingOp) < 0 {
		return nitpicking.ConflictWinnerLocal
	}
	return nitpicking.ConflictWinnerIncoming
}

func greaterStampWinner(localOp, incomingOp nitpicking.Operation) nitpicking.ConflictWinner {
	if nitpicking.CompareOperationStamp(localOp, incomingOp) > 0 {
		return nitpicking.ConflictWinnerLocal
	}
	return nitpicking.ConflictWinnerIncoming
}

func makeConflict(
	ticketID string,
	cat nitpicking.ConflictCategory,
	fieldOrKey *string,
	localOp, incomingOp nitpicking.Operation,
	winner nitpicking.ConflictWinner,
) nitpicking.MergeConflict {
	return nitpicking.MergeConflict{
		TicketID:   ticketID,
		Category:   cat,
		FieldOrKey: fieldOrKey,
		LocalOp: nitpicking.ConflictOpRef{
			OpID:     localOp.OpID,
			Author:   localOp.Author,
			WallTime: localOp.WallTime,
		},
		IncomingOp: nitpicking.ConflictOpRef{
			OpID:     incomingOp.OpID,
			Author:   incomingOp.Author,
			WallTime: incomingOp.WallTime,
		},
		Winner: winner,
	}
}

func compareMergeConflict(a, b nitpicking.MergeConflict) int {
	return cmp.Or(
		strings.Compare(a.TicketID, b.TicketID),
		strings.Compare(string(a.Category), string(b.Category)),
		comparePtrString(a.FieldOrKey, b.FieldOrKey),
	)
}

func comparePtrString(a, b *string) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	return strings.Compare(*a, *b)
}

// CombineBundles performs a workspace-free pure merge of one or more same-prefix bundles (CORE-CRDT-012).
func CombineBundles(bundles []nitpicking.Bundle) (nitpicking.CombineBundlesResult, error) {
	if len(bundles) == 0 {
		return nitpicking.CombineBundlesResult{}, validation.NewError("bundles", "bundles list must not be empty")
	}

	firstDeduped, err := ValidateBundle(bundles[0], "", nil)
	if err != nil {
		return nitpicking.CombineBundlesResult{}, err
	}
	prefix := bundles[0].Prefix
	if len(bundles) == 1 {
		report, _ := ComputeMergeReport(firstDeduped, nil)
		return nitpicking.CombineBundlesResult{
			Bundle: nitpicking.Bundle{
				Version:    nitpicking.BundleVersion,
				Prefix:     prefix,
				Operations: firstDeduped,
			},
			Report: report,
		}, nil
	}

	// Validate each subsequent bundle's version, prefix, per-op syntax, and duplicate op_ids.
	unionMap := make(map[string]nitpicking.Operation, len(firstDeduped))
	for _, op := range firstDeduped {
		unionMap[op.OpID] = op
	}
	incomingMap := make(map[string]nitpicking.Operation)

	for _, b := range bundles[1:] {
		if b.Version != nitpicking.BundleVersion {
			return nitpicking.CombineBundlesResult{}, storageErr("unsupported bundle_version")
		}
		if err := validation.ValidatePrefix(b.Prefix, "prefix"); err != nil {
			return nitpicking.CombineBundlesResult{}, err
		}
		if b.Prefix != prefix {
			return nitpicking.CombineBundlesResult{}, validation.PrefixMismatchError("prefix", prefix, b.Prefix)
		}
		for _, rawOp := range b.Operations {
			op, err := validateOperationSyntax(rawOp, b.Prefix)
			if err != nil {
				return nitpicking.CombineBundlesResult{}, err
			}
			if prev, exists := unionMap[op.OpID]; exists {
				if !OperationsSemanticallyEqual(prev, op) {
					return nitpicking.CombineBundlesResult{}, storageErr("conflicting duplicate op_id across bundles")
				}
			} else {
				unionMap[op.OpID] = op
			}
			if prevInc, exists := incomingMap[op.OpID]; exists {
				if !OperationsSemanticallyEqual(prevInc, op) {
					return nitpicking.CombineBundlesResult{}, storageErr("conflicting duplicate op_id across bundles")
				}
			} else {
				incomingMap[op.OpID] = op
			}
		}
	}

	unionOps := slices.Collect(maps.Values(unionMap))
	slices.SortFunc(unionOps, nitpicking.CompareOperationStamp)
	if err := validateCausalTree(unionOps, unionMap); err != nil {
		return nitpicking.CombineBundlesResult{}, err
	}

	incomingOps := slices.Collect(maps.Values(incomingMap))
	slices.SortFunc(incomingOps, nitpicking.CompareOperationStamp)

	report, _ := ComputeMergeReport(firstDeduped, incomingOps)
	return nitpicking.CombineBundlesResult{
		Bundle: nitpicking.Bundle{
			Version:    nitpicking.BundleVersion,
			Prefix:     prefix,
			Operations: unionOps,
		},
		Report: report,
	}, nil
}
