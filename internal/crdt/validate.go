package crdt

import (
	"fmt"
	"slices"
	"strings"
)

// ValidationErrorKind classifies CRDT operation-set validation failures.
type ValidationErrorKind int

const (
	ErrUnknownValidation ValidationErrorKind = iota
	ErrStructuralViolation
	ErrPrefixMismatch
	ErrConflictingDuplicateOpID
	ErrTicketIDCollision
)

// ValidationError describes a domain or Causal Tree validity failure.
type ValidationError struct {
	Kind           ValidationErrorKind
	Message        string
	OpID           string
	TicketIDs      []string
	ExpectedPrefix string
	ActualPrefix   string
}

func (e *ValidationError) Error() string {
	return e.Message
}

func equalStringPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// EqualOperation reports whether two operations have identical semantic content.
func EqualOperation(a, b Operation) bool {
	if a.OpID != b.OpID ||
		!equalStringPtr(a.CausalParent, b.CausalParent) ||
		a.ReplicaID != b.ReplicaID ||
		a.HLC != b.HLC ||
		a.WallTimeMS != b.WallTimeMS ||
		a.Author != b.Author ||
		a.TicketID != b.TicketID ||
		a.Endpoints != b.Endpoints ||
		a.OpType != b.OpType {
		return false
	}
	ap, bp := a.Payload, b.Payload
	switch a.OpType {
	case OpTicketCreate:
		return ap.Title == bp.Title &&
			ap.Description == bp.Description &&
			ap.AcceptanceCriteria == bp.AcceptanceCriteria &&
			ap.Priority == bp.Priority &&
			ap.State == bp.State &&
			equalStringPtr(ap.Parent, bp.Parent)
	case OpFieldUpdate:
		return ap.Field == bp.Field && equalStringPtr(ap.FieldValue, bp.FieldValue)
	case OpStateSet:
		return ap.State == bp.State
	case OpTicketDelete:
		return slices.Equal(ap.ObservedLeafOps, bp.ObservedLeafOps)
	case OpLabelSet:
		return ap.LabelKey == bp.LabelKey && ap.LabelValue == bp.LabelValue
	case OpLabelRemove:
		return ap.LabelKey == bp.LabelKey
	case OpBlockingSet:
		return ap.BlockingDirection == bp.BlockingDirection
	case OpRelatedSet:
		return ap.RelatedState == bp.RelatedState
	case OpCommentAdd:
		return ap.CommentID == bp.CommentID &&
			ap.CommentBody == bp.CommentBody &&
			slices.Equal(ap.ObservedSlotOps, bp.ObservedSlotOps)
	case OpBranchDismiss:
		return true
	default:
		return false
	}
}

// Deduplicate removes semantically identical duplicate operations and rejects
// conflicting duplicate op_ids (NPB1-VALID-003).
func Deduplicate(ops []Operation) ([]Operation, error) {
	seen := make(map[string]Operation, len(ops))
	deduped := make([]Operation, 0, len(ops))
	for _, op := range ops {
		if prev, ok := seen[op.OpID]; ok {
			if !EqualOperation(prev, op) {
				return nil, &ValidationError{
					Kind:    ErrConflictingDuplicateOpID,
					Message: fmt.Sprintf("conflicting duplicate operation ID %q", op.OpID),
					OpID:    op.OpID,
				}
			}
			continue
		}
		seen[op.OpID] = op
		deduped = append(deduped, op)
	}
	return deduped, nil
}

// ValidateBundle validates a bundle against NPB1-VALID-001..003 and returns
// the deduplicated operations sorted in ascending 4-tuple stamp order.
func ValidateBundle(b Bundle) ([]Operation, error) {
	if b.Version != 1 {
		return nil, &ValidationError{
			Kind:    ErrStructuralViolation,
			Message: fmt.Sprintf("unsupported bundle version %d", b.Version),
		}
	}
	if err := ValidatePrefix(b.Prefix); err != nil {
		return nil, &ValidationError{
			Kind:    ErrStructuralViolation,
			Message: fmt.Sprintf("invalid bundle prefix %q: %v", b.Prefix, err),
		}
	}
	deduped, err := Deduplicate(b.Operations)
	if err != nil {
		return nil, err
	}
	if err := validateOperationSet(b.Prefix, deduped); err != nil {
		return nil, err
	}
	slices.SortFunc(deduped, CompareStamp)
	return deduped, nil
}

// ValidateMergeUnion validates each input bundle individually and then validates
// their deduplicated union against NPB1-VALID-004.
func ValidateMergeUnion(bundles ...Bundle) (string, []Operation, error) {
	if len(bundles) == 0 {
		return "", nil, &ValidationError{
			Kind:    ErrStructuralViolation,
			Message: "at least one bundle is required",
		}
	}
	prefix := bundles[0].Prefix
	if err := ValidatePrefix(prefix); err != nil {
		return "", nil, &ValidationError{
			Kind:    ErrStructuralViolation,
			Message: fmt.Sprintf("invalid bundle prefix %q: %v", prefix, err),
		}
	}
	totalOps := 0
	for i, b := range bundles {
		if b.Prefix != prefix {
			return "", nil, &ValidationError{
				Kind:           ErrPrefixMismatch,
				Message:        fmt.Sprintf("bundle prefix mismatch: expected %q, got %q", prefix, b.Prefix),
				ExpectedPrefix: prefix,
				ActualPrefix:   b.Prefix,
			}
		}
		if _, err := ValidateBundle(b); err != nil {
			return "", nil, fmt.Errorf("bundle %d: %w", i, err)
		}
		totalOps += len(b.Operations)
	}

	combined := make([]Operation, 0, totalOps)
	for _, b := range bundles {
		combined = append(combined, b.Operations...)
	}
	deduped, err := Deduplicate(combined)
	if err != nil {
		return "", nil, err
	}
	if err := validateOperationSet(prefix, deduped); err != nil {
		return "", nil, err
	}
	slices.SortFunc(deduped, CompareStamp)
	return prefix, deduped, nil
}

func validateOperationSet(prefix string, ops []Operation) error {
	byID := make(map[string]Operation, len(ops))
	creates := make(map[string]Operation)

	// Pass 1: NPB1-VALID-001 per-operation domain validation and root uniqueness.
	for _, op := range ops {
		if err := validateSingleOp(prefix, op); err != nil {
			return err
		}
		byID[op.OpID] = op
		if op.OpType == OpTicketCreate {
			if _, exists := creates[op.TicketID]; exists {
				return &ValidationError{
					Kind:      ErrTicketIDCollision,
					Message:   fmt.Sprintf("duplicate ticket_create for ticket %q", op.TicketID),
					TicketIDs: []string{op.TicketID},
				}
			}
			creates[op.TicketID] = op
		}
	}

	// Pass 2: NPB1-VALID-002 rules 1, 2, 4, 5 (roots, parent existence/scope/constraints, endpoints).
	for _, op := range ops {
		if err := validateOpParentAndEndpoints(op, byID, creates); err != nil {
			return err
		}
	}

	// Pass 3: NPB1-VALID-002 rule 3 (acyclicity) and rules 6 & 7 (reachability & HLC monotonicity).
	if err := validateAcyclicity(ops, byID); err != nil {
		return err
	}
	for _, op := range ops {
		if err := validateReachabilityAndHLC(op, byID, creates); err != nil {
			return err
		}
	}
	return nil
}

func validateSingleOp(prefix string, op Operation) error {
	if err := ValidateTokenASCII(op.OpID); err != nil {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("invalid op_id: %v", err), OpID: op.OpID}
	}
	if err := ValidateTokenASCII(op.ReplicaID); err != nil {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid replica_id: %v", op.OpID, err), OpID: op.OpID}
	}
	if err := ValidateTimestampMS(op.HLC.PhysicalMS); err != nil {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid hlc.physical_ms: %v", op.OpID, err), OpID: op.OpID}
	}
	if err := ValidateTimestampMS(op.HLC.LogicalCounter); err != nil {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid hlc.logical_counter: %v", op.OpID, err), OpID: op.OpID}
	}
	if err := ValidateTimestampMS(op.WallTimeMS); err != nil {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid wall_time_ms: %v", op.OpID, err), OpID: op.OpID}
	}
	if err := ValidateAuthor(op.Author); err != nil {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid author: %v", op.OpID, err), OpID: op.OpID}
	}

	switch op.OpType {
	case OpTicketCreate, OpFieldUpdate, OpStateSet, OpTicketDelete, OpLabelSet, OpLabelRemove, OpCommentAdd:
		if err := ValidateTicketID(op.TicketID, prefix); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %v", op.OpID, err), OpID: op.OpID}
		}
		if op.Endpoints != [2]string{} {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: ticket-scoped op must not have endpoints", op.OpID), OpID: op.OpID}
		}
	case OpBlockingSet, OpRelatedSet:
		if op.TicketID != "" {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: pair-scoped op must not have ticket_id", op.OpID), OpID: op.OpID}
		}
		if err := ValidateTicketID(op.Endpoints[0], prefix); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: endpoint[0]: %v", op.OpID, err), OpID: op.OpID}
		}
		if err := ValidateTicketID(op.Endpoints[1], prefix); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: endpoint[1]: %v", op.OpID, err), OpID: op.OpID}
		}
		if op.Endpoints[0] >= op.Endpoints[1] {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: endpoints must be strictly ordered (%q < %q)", op.OpID, op.Endpoints[0], op.Endpoints[1]), OpID: op.OpID}
		}
	case OpBranchDismiss:
		if op.TicketID != "" || op.Endpoints != [2]string{} {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: branch_dismiss must omit target scope", op.OpID), OpID: op.OpID}
		}
	default:
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: unknown op_type %q", op.OpID, op.OpType), OpID: op.OpID}
	}

	p := op.Payload
	switch op.OpType {
	case OpTicketCreate:
		if err := ValidateTitle(p.Title); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %v", op.OpID, err), OpID: op.OpID}
		}
		if err := ValidateAssignables(p.Description); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: description: %v", op.OpID, err), OpID: op.OpID}
		}
		if err := ValidateAssignables(p.AcceptanceCriteria); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: acceptance_criteria: %v", op.OpID, err), OpID: op.OpID}
		}
		if !p.Priority.Valid() {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid priority %q", op.OpID, p.Priority), OpID: op.OpID}
		}
		if p.State != StateOpen && p.State != StateDeferred {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: ticket_create state must be open or deferred, got %q", op.OpID, p.State), OpID: op.OpID}
		}
		if p.Parent != nil {
			if err := ValidateTicketID(*p.Parent, prefix); err != nil {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: parent: %v", op.OpID, err), OpID: op.OpID}
			}
			if *p.Parent == op.TicketID {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: ticket_create parent cannot equal ticket_id", op.OpID), OpID: op.OpID}
			}
		}
	case OpFieldUpdate:
		if !p.Field.Valid() {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid field %q", op.OpID, p.Field), OpID: op.OpID}
		}
		switch p.Field {
		case FieldTitle:
			if p.FieldValue == nil {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: title value must not be null", op.OpID), OpID: op.OpID}
			}
			if err := ValidateTitle(*p.FieldValue); err != nil {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %v", op.OpID, err), OpID: op.OpID}
			}
		case FieldDescription, FieldAcceptanceCriteria:
			if p.FieldValue == nil {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %s value must not be null", op.OpID, p.Field), OpID: op.OpID}
			}
			if err := ValidateAssignables(*p.FieldValue); err != nil {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %s: %v", op.OpID, p.Field, err), OpID: op.OpID}
			}
		case FieldPriority:
			if p.FieldValue == nil || !Priority(*p.FieldValue).Valid() {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid priority value", op.OpID), OpID: op.OpID}
			}
		case FieldParent:
			if p.FieldValue != nil {
				if err := ValidateTicketID(*p.FieldValue, prefix); err != nil {
					return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: parent: %v", op.OpID, err), OpID: op.OpID}
				}
				if *p.FieldValue == op.TicketID {
					return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: parent cannot equal ticket_id", op.OpID), OpID: op.OpID}
				}
			}
		}
	case OpStateSet:
		if !p.State.Valid() {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid state %q", op.OpID, p.State), OpID: op.OpID}
		}
	case OpTicketDelete:
		if len(p.ObservedLeafOps) == 0 {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: observed_leaf_ops must be non-empty", op.OpID), OpID: op.OpID}
		}
		if !isStrictlySortedASCII(p.ObservedLeafOps) {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: observed_leaf_ops must be deduplicated and strictly sorted", op.OpID), OpID: op.OpID}
		}
	case OpLabelSet:
		if err := ValidateLabelKey(p.LabelKey); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %v", op.OpID, err), OpID: op.OpID}
		}
		if err := ValidateLabelValue(p.LabelValue); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %v", op.OpID, err), OpID: op.OpID}
		}
	case OpLabelRemove:
		if err := ValidateLabelKey(p.LabelKey); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %v", op.OpID, err), OpID: op.OpID}
		}
	case OpBlockingSet:
		if !p.BlockingDirection.Valid() {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid blocking direction %q", op.OpID, p.BlockingDirection), OpID: op.OpID}
		}
	case OpRelatedSet:
		if !p.RelatedState.Valid() {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid related state %q", op.OpID, p.RelatedState), OpID: op.OpID}
		}
	case OpCommentAdd:
		if err := ValidateCommentID(p.CommentID, op.TicketID); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %v", op.OpID, err), OpID: op.OpID}
		}
		if err := ValidateCommentBody(p.CommentBody); err != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: %v", op.OpID, err), OpID: op.OpID}
		}
		if !isStrictlySortedASCII(p.ObservedSlotOps) {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: observed_slot_ops must be deduplicated and strictly sorted", op.OpID), OpID: op.OpID}
		}
	case OpBranchDismiss:
		// Empty payload.
	}
	return nil
}

func isStrictlySortedASCII(items []string) bool {
	for i := 1; i < len(items); i++ {
		if strings.Compare(items[i-1], items[i]) >= 0 {
			return false
		}
	}
	return true
}

func validateOpParentAndEndpoints(op Operation, byID, creates map[string]Operation) error {
	// Rule 1 & 2: root nullability and parent existence.
	if op.OpType == OpTicketCreate {
		if op.CausalParent != nil {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: ticket_create must have null causal_parent", op.OpID), OpID: op.OpID}
		}
		return nil
	}

	if op.OpType == OpBlockingSet || op.OpType == OpRelatedSet {
		// Rule 5: both endpoints must have ticket_create.
		if _, ok := creates[op.Endpoints[0]]; !ok {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: missing ticket_create for endpoint %s", op.OpID, op.Endpoints[0]), OpID: op.OpID}
		}
		if _, ok := creates[op.Endpoints[1]]; !ok {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: missing ticket_create for endpoint %s", op.OpID, op.Endpoints[1]), OpID: op.OpID}
		}
		if op.CausalParent == nil {
			if op.OpType == OpBlockingSet && op.Payload.BlockingDirection == BlockingNone {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: blocking_set(none) cannot have null causal_parent", op.OpID), OpID: op.OpID}
			}
			if op.OpType == OpRelatedSet && op.Payload.RelatedState == RelatedAbsent {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: related_set(absent) cannot have null causal_parent", op.OpID), OpID: op.OpID}
			}
			return nil
		}
		parent, ok := byID[*op.CausalParent]
		if !ok {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: causal_parent %q not found", op.OpID, *op.CausalParent), OpID: op.OpID}
		}
		if parent.OpType != op.OpType || parent.Endpoints != op.Endpoints {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: pair-scoped causal_parent mismatch", op.OpID), OpID: op.OpID}
		}
		if op.OpType == OpBlockingSet && parent.Payload.BlockingDirection == op.Payload.BlockingDirection {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: blocking_set causal_parent has identical direction", op.OpID), OpID: op.OpID}
		}
		if op.OpType == OpRelatedSet && parent.Payload.RelatedState == op.Payload.RelatedState {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: related_set causal_parent has identical state", op.OpID), OpID: op.OpID}
		}
		return nil
	}

	if op.CausalParent == nil {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s (%s): causal_parent must not be null", op.OpID, op.OpType), OpID: op.OpID}
	}
	parent, ok := byID[*op.CausalParent]
	if !ok {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: causal_parent %q not found", op.OpID, *op.CausalParent), OpID: op.OpID}
	}

	if op.OpType == OpBranchDismiss {
		switch parent.OpType {
		case OpFieldUpdate, OpStateSet, OpLabelSet, OpLabelRemove, OpBlockingSet, OpRelatedSet, OpCommentAdd:
			return nil
		default:
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: branch_dismiss cannot target %s", op.OpID, parent.OpType), OpID: op.OpID}
		}
	}

	// Ticket-scoped non-create ops: parent must target same ticket_id.
	if parent.TicketID != op.TicketID {
		return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: causal_parent targets %q, expected %q", op.OpID, parent.TicketID, op.TicketID), OpID: op.OpID}
	}

	switch op.OpType {
	case OpFieldUpdate:
		if parent.OpType != OpTicketCreate && !(parent.OpType == OpFieldUpdate && parent.Payload.Field == op.Payload.Field) {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid causal_parent for field_update", op.OpID), OpID: op.OpID}
		}
	case OpStateSet:
		if parent.OpType != OpTicketCreate && !(parent.OpType == OpStateSet && parent.Payload.State != StateClosed) {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid causal_parent for state_set", op.OpID), OpID: op.OpID}
		}
	case OpTicketDelete:
		if parent.OpType != OpTicketCreate && parent.OpType != OpStateSet {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid causal_parent for ticket_delete", op.OpID), OpID: op.OpID}
		}
	case OpLabelSet:
		keyLower := ASCIILower(op.Payload.LabelKey)
		validParent := parent.OpType == OpTicketCreate ||
			((parent.OpType == OpLabelSet || parent.OpType == OpLabelRemove) && ASCIILower(parent.Payload.LabelKey) == keyLower)
		if !validParent {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid causal_parent for label_set", op.OpID), OpID: op.OpID}
		}
	case OpLabelRemove:
		keyLower := ASCIILower(op.Payload.LabelKey)
		if parent.OpType != OpLabelSet || ASCIILower(parent.Payload.LabelKey) != keyLower {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: label_remove causal_parent must be matching label_set", op.OpID), OpID: op.OpID}
		}
	case OpCommentAdd:
		if parent.OpType != OpTicketCreate {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: comment_add causal_parent must be ticket_create", op.OpID), OpID: op.OpID}
		}
	default:
	}
	return nil
}

func validateAcyclicity(ops []Operation, byID map[string]Operation) error {
	// 0 = unvisited, 1 = visiting, 2 = visited
	state := make(map[string]uint8, len(ops))
	for _, op := range ops {
		if state[op.OpID] == 2 {
			continue
		}
		var path []string
		curID := op.OpID
		for curID != "" {
			if state[curID] == 2 {
				break
			}
			if state[curID] == 1 {
				return &ValidationError{
					Kind:    ErrStructuralViolation,
					Message: fmt.Sprintf("causal_parent cycle detected involving %q", curID),
					OpID:    curID,
				}
			}
			state[curID] = 1
			path = append(path, curID)
			curOp := byID[curID]
			if curOp.CausalParent == nil {
				curID = ""
			} else {
				curID = *curOp.CausalParent
			}
		}
		for _, id := range path {
			state[id] = 2
		}
	}
	return nil
}

func isAncestorOrSelf(ancestorID, nodeID string, byID map[string]Operation) bool {
	cur := nodeID
	for cur != "" {
		if cur == ancestorID {
			return true
		}
		op, ok := byID[cur]
		if !ok || op.CausalParent == nil {
			return false
		}
		cur = *op.CausalParent
	}
	return false
}

func opTouchesTicket(op Operation, ticketID string) bool {
	if op.TicketID == ticketID {
		return true
	}
	if op.OpType == OpBlockingSet || op.OpType == OpRelatedSet {
		return op.Endpoints[0] == ticketID || op.Endpoints[1] == ticketID
	}
	return false
}

func validateReachabilityAndHLC(op Operation, byID, creates map[string]Operation) error {
	if op.CausalParent != nil {
		parent := byID[*op.CausalParent]
		if CompareHLC(parent.HLC, op.HLC) >= 0 {
			return &ValidationError{
				Kind:    ErrStructuralViolation,
				Message: fmt.Sprintf("op %s: HLC must strictly exceed causal_parent %s", op.OpID, parent.OpID),
				OpID:    op.OpID,
			}
		}
	}

	if op.OpType == OpBlockingSet || op.OpType == OpRelatedSet {
		for _, ep := range op.Endpoints {
			tc := creates[ep]
			if CompareHLC(tc.HLC, op.HLC) >= 0 {
				return &ValidationError{
					Kind:    ErrStructuralViolation,
					Message: fmt.Sprintf("op %s: HLC must strictly exceed ticket_create %s", op.OpID, tc.OpID),
					OpID:    op.OpID,
				}
			}
		}
	}

	if op.OpType == OpTicketDelete {
		parentCovered := false
		for _, leafID := range op.Payload.ObservedLeafOps {
			leaf, ok := byID[leafID]
			if !ok {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: observed_leaf_op %q not found", op.OpID, leafID), OpID: op.OpID}
			}
			if leaf.OpType == OpTicketDelete || !opTouchesTicket(leaf, op.TicketID) {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: invalid observed_leaf_op %q", op.OpID, leafID), OpID: op.OpID}
			}
			if CompareHLC(leaf.HLC, op.HLC) >= 0 {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: HLC must strictly exceed observed_leaf_op %s", op.OpID, leafID), OpID: op.OpID}
			}
			if op.CausalParent != nil && isAncestorOrSelf(*op.CausalParent, leafID, byID) {
				parentCovered = true
			}
		}
		if !parentCovered {
			return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: causal_parent must be an ancestor of or equal to an observed_leaf_op", op.OpID), OpID: op.OpID}
		}
	}

	if op.OpType == OpCommentAdd {
		for _, slotOpID := range op.Payload.ObservedSlotOps {
			slotOp, ok := byID[slotOpID]
			if !ok {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: observed_slot_op %q not found", op.OpID, slotOpID), OpID: op.OpID}
			}
			switch slotOp.OpType {
			case OpFieldUpdate, OpStateSet, OpLabelSet, OpLabelRemove:
				if slotOp.TicketID != op.TicketID {
					return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: observed_slot_op %q targets wrong ticket", op.OpID, slotOpID), OpID: op.OpID}
				}
			case OpBlockingSet, OpRelatedSet:
				if slotOp.Endpoints[0] != op.TicketID && slotOp.Endpoints[1] != op.TicketID {
					return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: observed_slot_op %q does not reference ticket", op.OpID, slotOpID), OpID: op.OpID}
				}
			default:
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: observed_slot_op %q is not a slot-writing operation", op.OpID, slotOpID), OpID: op.OpID}
			}
			if CompareHLC(slotOp.HLC, op.HLC) >= 0 {
				return &ValidationError{Kind: ErrStructuralViolation, Message: fmt.Sprintf("op %s: HLC must strictly exceed observed_slot_op %s", op.OpID, slotOpID), OpID: op.OpID}
			}
		}
	}

	return nil
}
