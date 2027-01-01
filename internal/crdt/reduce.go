package crdt

import (
	"cmp"
	"slices"
	"strings"
)

// SlotKind identifies the five slot families in NPB1-MODEL-004.
type SlotKind int

const (
	SlotUnknown SlotKind = iota
	SlotField
	SlotState
	SlotLabel
	SlotBlocking
	SlotRelated
)

// SlotOutcome captures the reduced winning path and ends of a single slot.
type SlotOutcome struct {
	RootOpID       string // "" for ∅ (pair-scoped slots)
	WinningEnd     *Operation
	WinningPathIDs map[string]bool
	LosingEnds     []Operation
	Alternatives   []Operation // Undismissed losing ends (empty if suppressed)
}

// ReducedComment is a materialized comment on a non-deleted ticket.
type ReducedComment struct {
	CommentID             string
	OpID                  string
	Author                string
	Body                  string
	CreatedAtMS           uint64
	ObservedSlotOps       []string
	PossiblyDivergedSlots []string
	op                    Operation
}

// HistoryPayload is the ticket-perspective projected payload for audit history.
type HistoryPayload struct {
	// ticket_create
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           Priority
	State              State
	Parent             *string
	HasParent          bool

	// field_update
	Field      FieldName
	FieldValue *string

	// label_set / label_remove
	LabelKey   string
	LabelValue string

	// blocking_set / related_set
	TargetID  string
	Direction string // "blocked_by" | "blocks" | "none"
	RelState  string // "present" | "absent"

	// comment_add
	CommentID       string
	CommentBody     string
	ObservedSlotOps []string

	// branch_dismiss
	DismissedOpID string
}

// HistoryEntry is one entry in a ticket's projected audit history (NPB1-REDUCE-006).
type HistoryEntry struct {
	OpID       string
	Author     string
	WallTimeMS uint64
	OpType     OpType
	Payload    HistoryPayload
}

// MaterializedTicket holds the deterministically reduced state of a non-deleted ticket.
type MaterializedTicket struct {
	TicketID           string
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           Priority
	State              State
	Author             string
	Parent             *string
	Labels             map[string]string // Preserves winning original key casing; keyed by original key.
	LabelKeysLower     map[string]string // ASCIILower(key) -> winning original key.
	CreatedAtMS        uint64
	CreateOpID         string

	BlockedBy []string // Active (both endpoints non-deleted), sorted ascending.
	Blocks    []string // Active (both endpoints non-deleted), sorted ascending.
	RelatedTo []string // Active (both endpoints non-deleted), sorted ascending.

	Comments     []ReducedComment
	AuditHistory []HistoryEntry

	// Slot outcomes for write causal_parent selection and merge analysis.
	FieldSlots map[FieldName]SlotOutcome
	StateSlot  SlotOutcome
	LabelSlots map[string]SlotOutcome // keyed by ASCIILower(key)
	LeafOpIDs  []string               // Non-branch_dismiss leaf ops in ticket subtree.
}

// ReducedState is the full deterministic reduction of a valid operation set.
type ReducedState struct {
	Tickets          map[string]*MaterializedTicket
	DeletedTickets   map[string]bool
	KnownTicketIDs   map[string]bool // Both non-deleted and tombstoned.
	BlockingSlots    map[[2]string]SlotOutcome
	RelatedSlots     map[[2]string]SlotOutcome
	ActiveBlockedBy  [][2]string // [blocked, blocker], sorted
	ActiveRelated    [][2]string // [a, b] with a < b, sorted
	OpsByID          map[string]Operation
	DismissedOpIDs   map[string]bool
	EarliestCloseOps map[string]Operation // ticket_id -> earliest-HLC state_set("closed")
}

// Reduce computes the deterministic reduction of ops (NPB1-REDUCE-001..009).
// Precondition: ops has passed ValidateBundle / ValidateMergeUnion.
func Reduce(ops []Operation) ReducedState {
	sorted := slices.Clone(ops)
	slices.SortFunc(sorted, CompareStamp)

	res := ReducedState{
		Tickets:          make(map[string]*MaterializedTicket),
		DeletedTickets:   make(map[string]bool),
		KnownTicketIDs:   make(map[string]bool),
		BlockingSlots:    make(map[[2]string]SlotOutcome),
		RelatedSlots:     make(map[[2]string]SlotOutcome),
		OpsByID:          make(map[string]Operation, len(sorted)),
		DismissedOpIDs:   make(map[string]bool),
		EarliestCloseOps: make(map[string]Operation),
	}

	creates := make(map[string]Operation)
	ticketOps := make(map[string][]Operation)
	blockingByPair := make(map[[2]string][]Operation)
	relatedByPair := make(map[[2]string][]Operation)
	hasNonDismissChild := make(map[string]bool)

	for _, op := range sorted {
		res.OpsByID[op.OpID] = op
		if op.CausalParent != nil && op.OpType != OpBranchDismiss {
			hasNonDismissChild[*op.CausalParent] = true
		}
		switch op.OpType {
		case OpTicketCreate:
			res.KnownTicketIDs[op.TicketID] = true
			creates[op.TicketID] = op
			ticketOps[op.TicketID] = append(ticketOps[op.TicketID], op)
		case OpTicketDelete:
			res.DeletedTickets[op.TicketID] = true
			ticketOps[op.TicketID] = append(ticketOps[op.TicketID], op)
		case OpFieldUpdate, OpLabelSet, OpLabelRemove, OpCommentAdd:
			ticketOps[op.TicketID] = append(ticketOps[op.TicketID], op)
		case OpStateSet:
			ticketOps[op.TicketID] = append(ticketOps[op.TicketID], op)
			if op.Payload.State == StateClosed {
				prev, ok := res.EarliestCloseOps[op.TicketID]
				if !ok || CompareHLC(op.HLC, prev.HLC) < 0 {
					res.EarliestCloseOps[op.TicketID] = op
				}
			}
		case OpBlockingSet:
			blockingByPair[op.Endpoints] = append(blockingByPair[op.Endpoints], op)
		case OpRelatedSet:
			relatedByPair[op.Endpoints] = append(relatedByPair[op.Endpoints], op)
		case OpBranchDismiss:
			if op.CausalParent != nil {
				res.DismissedOpIDs[*op.CausalParent] = true
			}
		}
	}

	// Reduce pair-scoped relationship slots.
	for pair, pOps := range blockingByPair {
		outcome := walkSlot("", pOps, res.DismissedOpIDs)
		if res.DeletedTickets[pair[0]] || res.DeletedTickets[pair[1]] {
			outcome.Alternatives = nil
		}
		res.BlockingSlots[pair] = outcome
	}
	for pair, pOps := range relatedByPair {
		outcome := walkSlot("", pOps, res.DismissedOpIDs)
		if res.DeletedTickets[pair[0]] || res.DeletedTickets[pair[1]] {
			outcome.Alternatives = nil
		}
		res.RelatedSlots[pair] = outcome
	}

	// Reduce non-deleted tickets.
	for tid, tc := range creates {
		if res.DeletedTickets[tid] {
			continue
		}
		tOps := ticketOps[tid]
		mt := &MaterializedTicket{
			TicketID:           tid,
			Title:              tc.Payload.Title,
			Description:        tc.Payload.Description,
			AcceptanceCriteria: tc.Payload.AcceptanceCriteria,
			Priority:           tc.Payload.Priority,
			State:              tc.Payload.State,
			Author:             tc.Author,
			Parent:             tc.Payload.Parent,
			Labels:             make(map[string]string),
			LabelKeysLower:     make(map[string]string),
			CreatedAtMS:        tc.WallTimeMS,
			CreateOpID:         tc.OpID,
			FieldSlots:         make(map[FieldName]SlotOutcome),
			LabelSlots:         make(map[string]SlotOutcome),
		}

		// Partition ops by slot.
		fieldOps := make(map[FieldName][]Operation)
		var stateOps []Operation
		labelOps := make(map[string][]Operation)
		var commentOps []Operation

		for _, op := range tOps {
			if !hasNonDismissChild[op.OpID] && op.OpType != OpBranchDismiss {
				mt.LeafOpIDs = append(mt.LeafOpIDs, op.OpID)
			}
			switch op.OpType {
			case OpFieldUpdate:
				fieldOps[op.Payload.Field] = append(fieldOps[op.Payload.Field], op)
			case OpStateSet:
				stateOps = append(stateOps, op)
			case OpLabelSet, OpLabelRemove:
				kl := ASCIILower(op.Payload.LabelKey)
				labelOps[kl] = append(labelOps[kl], op)
			case OpCommentAdd:
				commentOps = append(commentOps, op)
			default:
			}
		}

		// Scalar fields (NPB1-REDUCE-002).
		for _, fn := range []FieldName{FieldTitle, FieldDescription, FieldAcceptanceCriteria, FieldPriority, FieldParent} {
			outcome := walkSlot(tc.OpID, fieldOps[fn], res.DismissedOpIDs)
			mt.FieldSlots[fn] = outcome
			if outcome.WinningEnd != nil {
				val := outcome.WinningEnd.Payload.FieldValue
				switch fn {
				case FieldTitle:
					if val != nil {
						mt.Title = *val
					}
				case FieldDescription:
					if val != nil {
						mt.Description = *val
					}
				case FieldAcceptanceCriteria:
					if val != nil {
						mt.AcceptanceCriteria = *val
					}
				case FieldPriority:
					if val != nil {
						mt.Priority = Priority(*val)
					}
				case FieldParent:
					mt.Parent = val
				}
			}
		}

		// Lifecycle state (NPB1-REDUCE-003).
		stateOutcome := walkSlot(tc.OpID, stateOps, res.DismissedOpIDs)
		if _, closed := res.EarliestCloseOps[tid]; closed {
			mt.State = StateClosed
			stateOutcome.Alternatives = nil
		} else if stateOutcome.WinningEnd != nil {
			mt.State = stateOutcome.WinningEnd.Payload.State
		}
		mt.StateSlot = stateOutcome

		// Labels (NPB1-REDUCE-004).
		for kl, lOps := range labelOps {
			outcome := walkSlot(tc.OpID, lOps, res.DismissedOpIDs)
			mt.LabelSlots[kl] = outcome
			if outcome.WinningEnd != nil && outcome.WinningEnd.OpType == OpLabelSet {
				origKey := outcome.WinningEnd.Payload.LabelKey
				mt.Labels[origKey] = outcome.WinningEnd.Payload.LabelValue
				mt.LabelKeysLower[kl] = origKey
			}
		}

		// Comments deduplicated by comment_id keeping smallest 4-tuple stamp (NPB1-REDUCE-006).
		byCommentID := make(map[string]Operation)
		for _, op := range commentOps {
			cid := op.Payload.CommentID
			if prev, ok := byCommentID[cid]; !ok || CompareStamp(op, prev) < 0 {
				byCommentID[cid] = op
			}
		}
		for _, op := range byCommentID {
			mt.Comments = append(mt.Comments, ReducedComment{
				CommentID:       op.Payload.CommentID,
				OpID:            op.OpID,
				Author:          op.Author,
				Body:            op.Payload.CommentBody,
				CreatedAtMS:     op.WallTimeMS,
				ObservedSlotOps: slices.Clone(op.Payload.ObservedSlotOps),
				op:              op,
			})
		}
		slices.SortFunc(mt.Comments, func(a, b ReducedComment) int {
			if c := cmp.Compare(a.CreatedAtMS, b.CreatedAtMS); c != 0 {
				return c
			}
			return CompareStamp(a.op, b.op)
		})

		res.Tickets[tid] = mt
	}

	// Active relationship projections (both endpoints non-deleted).
	for pair, outcome := range res.BlockingSlots {
		if outcome.WinningEnd == nil || res.DeletedTickets[pair[0]] || res.DeletedTickets[pair[1]] {
			continue
		}
		tA, tB := res.Tickets[pair[0]], res.Tickets[pair[1]]
		if tA == nil || tB == nil {
			continue
		}
		switch outcome.WinningEnd.Payload.BlockingDirection {
		case BlockingABlockedByB:
			tA.BlockedBy = append(tA.BlockedBy, pair[1])
			tB.Blocks = append(tB.Blocks, pair[0])
			res.ActiveBlockedBy = append(res.ActiveBlockedBy, [2]string{pair[0], pair[1]})
		case BlockingBBlockedByA:
			tB.BlockedBy = append(tB.BlockedBy, pair[0])
			tA.Blocks = append(tA.Blocks, pair[1])
			res.ActiveBlockedBy = append(res.ActiveBlockedBy, [2]string{pair[1], pair[0]})
		case BlockingNone:
		}
	}
	for pair, outcome := range res.RelatedSlots {
		if outcome.WinningEnd == nil || res.DeletedTickets[pair[0]] || res.DeletedTickets[pair[1]] {
			continue
		}
		tA, tB := res.Tickets[pair[0]], res.Tickets[pair[1]]
		if tA == nil || tB == nil {
			continue
		}
		if outcome.WinningEnd.Payload.RelatedState == RelatedPresent {
			tA.RelatedTo = append(tA.RelatedTo, pair[1])
			tB.RelatedTo = append(tB.RelatedTo, pair[0])
			res.ActiveRelated = append(res.ActiveRelated, pair)
		}
	}
	for _, mt := range res.Tickets {
		slices.Sort(mt.BlockedBy)
		slices.Sort(mt.Blocks)
		slices.Sort(mt.RelatedTo)
	}
	slices.SortFunc(res.ActiveBlockedBy, func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	slices.SortFunc(res.ActiveRelated, func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})

	// Possibly diverged slots on comments (NPB1-REDUCE-009).
	hasComments := false
	for _, mt := range res.Tickets {
		if len(mt.Comments) > 0 {
			hasComments = true
			break
		}
	}
	if hasComments {
		incidentBlocking := make(map[string][][2]string)
		for pair := range res.BlockingSlots {
			incidentBlocking[pair[0]] = append(incidentBlocking[pair[0]], pair)
			if pair[1] != pair[0] {
				incidentBlocking[pair[1]] = append(incidentBlocking[pair[1]], pair)
			}
		}
		incidentRelated := make(map[string][][2]string)
		for pair := range res.RelatedSlots {
			incidentRelated[pair[0]] = append(incidentRelated[pair[0]], pair)
			if pair[1] != pair[0] {
				incidentRelated[pair[1]] = append(incidentRelated[pair[1]], pair)
			}
		}
		for tid, mt := range res.Tickets {
			if len(mt.Comments) == 0 {
				continue
			}
			bPairs := incidentBlocking[tid]
			rPairs := incidentRelated[tid]
			for i := range mt.Comments {
				mt.Comments[i].PossiblyDivergedSlots = computePossiblyDivergedSlots(tid, mt, mt.Comments[i], &res, bPairs, rPairs)
			}
		}
	}

	// Audit history per non-deleted ticket (NPB1-REDUCE-006).
	for _, op := range sorted {
		switch op.OpType {
		case OpTicketCreate, OpFieldUpdate, OpStateSet, OpLabelSet, OpLabelRemove, OpCommentAdd:
			if mt := res.Tickets[op.TicketID]; mt != nil {
				mt.AuditHistory = append(mt.AuditHistory, projectTicketHistory(op))
			}
		case OpBlockingSet, OpRelatedSet:
			for idx, ep := range op.Endpoints {
				if mt := res.Tickets[ep]; mt != nil {
					peer := op.Endpoints[1-idx]
					mt.AuditHistory = append(mt.AuditHistory, projectRelHistory(op, ep, peer))
				}
			}
		case OpBranchDismiss:
			if op.CausalParent != nil {
				target, ok := res.OpsByID[*op.CausalParent]
				if ok {
					entry := HistoryEntry{
						OpID:       op.OpID,
						Author:     op.Author,
						WallTimeMS: op.WallTimeMS,
						OpType:     OpBranchDismiss,
						Payload:    HistoryPayload{DismissedOpID: *op.CausalParent},
					}
					if target.TicketID != "" {
						if mt := res.Tickets[target.TicketID]; mt != nil {
							mt.AuditHistory = append(mt.AuditHistory, entry)
						}
					} else if target.OpType == OpBlockingSet || target.OpType == OpRelatedSet {
						for _, ep := range target.Endpoints {
							if mt := res.Tickets[ep]; mt != nil {
								mt.AuditHistory = append(mt.AuditHistory, entry)
							}
						}
					}
				}
			}
		default:
		}
	}

	return res
}

func walkSlot(rootOpID string, slotOps []Operation, dismissed map[string]bool) SlotOutcome {
	outcome := SlotOutcome{
		RootOpID:       rootOpID,
		WinningPathIDs: make(map[string]bool),
	}
	if len(slotOps) == 0 {
		return outcome
	}

	children := make(map[string][]Operation, len(slotOps))
	for _, op := range slotOps {
		p := ""
		if op.CausalParent != nil {
			p = *op.CausalParent
		}
		children[p] = append(children[p], op)
	}

	var winning Operation
	hasWinner := false

	cur := rootOpID
	for {
		kids := children[cur]
		if len(kids) == 0 {
			break
		}
		best := kids[0]
		for _, k := range kids[1:] {
			if CompareStamp(k, best) > 0 {
				best = k
			}
		}
		if best.OpID == rootOpID || outcome.WinningPathIDs[best.OpID] {
			break
		}
		winning = best
		hasWinner = true
		outcome.WinningPathIDs[best.OpID] = true
		cur = best.OpID
	}
	if hasWinner {
		outcome.WinningEnd = new(winning)
	}

	for _, op := range slotOps {
		if len(children[op.OpID]) > 0 {
			continue
		}
		if outcome.WinningEnd != nil && op.OpID == outcome.WinningEnd.OpID {
			continue
		}
		outcome.LosingEnds = append(outcome.LosingEnds, op)
		if !dismissed[op.OpID] {
			outcome.Alternatives = append(outcome.Alternatives, op)
		}
	}
	return outcome
}

func computePossiblyDivergedSlots(
	tid string,
	mt *MaterializedTicket,
	c ReducedComment,
	res *ReducedState,
	incidentBlocking [][2]string,
	incidentRelated [][2]string,
) []string {
	if res.DismissedOpIDs[c.OpID] {
		return nil
	}
	obs := make(map[string]bool)
	var stack []string
	stack = append(stack, c.ObservedSlotOps...)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if obs[id] {
			continue
		}
		obs[id] = true
		if op, ok := res.OpsByID[id]; ok && op.CausalParent != nil {
			stack = append(stack, *op.CausalParent)
		}
	}

	hasClosedInObserved := false
	for _, id := range c.ObservedSlotOps {
		if op, ok := res.OpsByID[id]; ok && op.OpType == OpStateSet && op.Payload.State == StateClosed {
			hasClosedInObserved = true
			break
		}
	}

	diverged := make(map[string]bool)

	// Part 1: Observed overridden or terminated context.
	for _, id := range c.ObservedSlotOps {
		r, ok := res.OpsByID[id]
		if !ok {
			continue
		}
		switch r.OpType {
		case OpFieldUpdate:
			slot := mt.FieldSlots[r.Payload.Field]
			if !slot.WinningPathIDs[r.OpID] {
				diverged["field:"+string(r.Payload.Field)] = true
			}
		case OpLabelSet, OpLabelRemove:
			kl := ASCIILower(r.Payload.LabelKey)
			slot := mt.LabelSlots[kl]
			if !slot.WinningPathIDs[r.OpID] {
				diverged["label:"+kl] = true
			}
		case OpStateSet:
			if r.Payload.State != StateClosed {
				if (mt.State == StateClosed && !hasClosedInObserved) || !mt.StateSlot.WinningPathIDs[r.OpID] {
					diverged["state"] = true
				}
			}
		case OpBlockingSet:
			peer := r.Endpoints[0]
			if peer == tid {
				peer = r.Endpoints[1]
			}
			if res.DeletedTickets[peer] {
				if r.Payload.BlockingDirection != BlockingNone {
					diverged["blocking:"+peer] = true
				}
			} else {
				slot := res.BlockingSlots[r.Endpoints]
				if !slot.WinningPathIDs[r.OpID] {
					diverged["blocking:"+peer] = true
				}
			}
		case OpRelatedSet:
			peer := r.Endpoints[0]
			if peer == tid {
				peer = r.Endpoints[1]
			}
			if res.DeletedTickets[peer] {
				if r.Payload.RelatedState == RelatedPresent {
					diverged["related_to:"+peer] = true
				}
			} else {
				slot := res.RelatedSlots[r.Endpoints]
				if !slot.WinningPathIDs[r.OpID] {
					diverged["related_to:"+peer] = true
				}
			}
		default:
		}
	}

	// Part 2: Unobserved earlier winning write.
	for fn, slot := range mt.FieldSlots {
		for wID := range slot.WinningPathIDs {
			w := res.OpsByID[wID]
			if !obs[wID] && CompareHLC(w.HLC, c.op.HLC) < 0 {
				diverged["field:"+string(fn)] = true
				break
			}
		}
	}
	for kl, slot := range mt.LabelSlots {
		for wID := range slot.WinningPathIDs {
			w := res.OpsByID[wID]
			if !obs[wID] && CompareHLC(w.HLC, c.op.HLC) < 0 {
				diverged["label:"+kl] = true
				break
			}
		}
	}
	if mt.State == StateClosed {
		if !hasClosedInObserved {
			if earliest, ok := res.EarliestCloseOps[tid]; ok && CompareHLC(earliest.HLC, c.op.HLC) < 0 {
				diverged["state"] = true
			}
		}
	} else {
		for wID := range mt.StateSlot.WinningPathIDs {
			w := res.OpsByID[wID]
			if !obs[wID] && CompareHLC(w.HLC, c.op.HLC) < 0 {
				diverged["state"] = true
				break
			}
		}
	}
	for _, pair := range incidentBlocking {
		slot := res.BlockingSlots[pair]
		peer := pair[0]
		if peer == tid {
			peer = pair[1]
		}
		if res.DeletedTickets[peer] {
			continue
		}
		for wID := range slot.WinningPathIDs {
			w := res.OpsByID[wID]
			if !obs[wID] && CompareHLC(w.HLC, c.op.HLC) < 0 {
				diverged["blocking:"+peer] = true
				break
			}
		}
	}
	for _, pair := range incidentRelated {
		slot := res.RelatedSlots[pair]
		peer := pair[0]
		if peer == tid {
			peer = pair[1]
		}
		if res.DeletedTickets[peer] {
			continue
		}
		for wID := range slot.WinningPathIDs {
			w := res.OpsByID[wID]
			if !obs[wID] && CompareHLC(w.HLC, c.op.HLC) < 0 {
				diverged["related_to:"+peer] = true
				break
			}
		}
	}

	if len(diverged) == 0 {
		return nil
	}
	out := make([]string, 0, len(diverged))
	for k := range diverged {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func projectTicketHistory(op Operation) HistoryEntry {
	hp := HistoryPayload{}
	switch op.OpType {
	case OpTicketCreate:
		hp.Title = op.Payload.Title
		hp.Description = op.Payload.Description
		hp.AcceptanceCriteria = op.Payload.AcceptanceCriteria
		hp.Priority = op.Payload.Priority
		hp.State = op.Payload.State
		hp.Parent = op.Payload.Parent
		hp.HasParent = true
	case OpFieldUpdate:
		hp.Field = op.Payload.Field
		hp.FieldValue = op.Payload.FieldValue
	case OpStateSet:
		hp.State = op.Payload.State
	case OpLabelSet:
		hp.LabelKey = op.Payload.LabelKey
		hp.LabelValue = op.Payload.LabelValue
	case OpLabelRemove:
		hp.LabelKey = op.Payload.LabelKey
	case OpCommentAdd:
		hp.CommentID = op.Payload.CommentID
		hp.CommentBody = op.Payload.CommentBody
		hp.ObservedSlotOps = slices.Clone(op.Payload.ObservedSlotOps)
	default:
	}
	return HistoryEntry{
		OpID:       op.OpID,
		Author:     op.Author,
		WallTimeMS: op.WallTimeMS,
		OpType:     op.OpType,
		Payload:    hp,
	}
}

func projectRelHistory(op Operation, self, peer string) HistoryEntry {
	hp := HistoryPayload{TargetID: peer}
	if op.OpType == OpBlockingSet {
		switch op.Payload.BlockingDirection {
		case BlockingNone:
			hp.Direction = "none"
		case BlockingABlockedByB:
			if self == op.Endpoints[0] {
				hp.Direction = "blocked_by"
			} else {
				hp.Direction = "blocks"
			}
		case BlockingBBlockedByA:
			if self == op.Endpoints[1] {
				hp.Direction = "blocked_by"
			} else {
				hp.Direction = "blocks"
			}
		}
	} else {
		hp.RelState = string(op.Payload.RelatedState)
	}
	return HistoryEntry{
		OpID:       op.OpID,
		Author:     op.Author,
		WallTimeMS: op.WallTimeMS,
		OpType:     op.OpType,
		Payload:    hp,
	}
}
