package core

import (
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

type opEmitter struct {
	replicaID string
	author    string
	nowMS     int64
	hlc       crdt.HLC
	rng       ForGeneratingRandomness
	ops       []crdt.Operation
}

func newOpEmitter(info WorkspaceInfo, author string, nowMS int64, rng ForGeneratingRandomness) *opEmitter {
	return &opEmitter{
		replicaID: info.ReplicaID,
		author:    author,
		nowMS:     nowMS,
		hlc:       info.HLC,
		rng:       rng,
	}
}

// newEmitter returns an emitter that continues from the clock stored in the workspace.
func (s *Service) newEmitter(w WriteSession, author string) *opEmitter {
	info := w.Metadata()
	now := s.clock.NowUTC().UTC()
	nowMS := now.UnixMilli()
	return newOpEmitter(info, author, nowMS, s.rng)
}

func (e *opEmitter) emitTicketOp(ticketID string, causalParent *string, opType crdt.OpType, payload crdt.Payload) (crdt.Operation, error) {
	nextHLC, err := AdvanceLocal(e.hlc, e.nowMS)
	if err != nil {
		return crdt.Operation{}, err
	}
	opID, err := GenerateOpID(e.rng)
	if err != nil {
		return crdt.Operation{}, err
	}
	op := crdt.Operation{
		OpID:         opID,
		CausalParent: causalParent,
		ReplicaID:    e.replicaID,
		HLC:          nextHLC,
		WallTimeMS:   uint64(e.nowMS), // #nosec G115 -- validated in AdvanceLocal
		Author:       e.author,
		TicketID:     ticketID,
		OpType:       opType,
		Payload:      payload,
	}
	e.hlc = nextHLC
	e.ops = append(e.ops, op)
	return op, nil
}

func (e *opEmitter) emitPairOp(endpoints [2]string, causalParent *string, opType crdt.OpType, payload crdt.Payload) (crdt.Operation, error) {
	nextHLC, err := AdvanceLocal(e.hlc, e.nowMS)
	if err != nil {
		return crdt.Operation{}, err
	}
	opID, err := GenerateOpID(e.rng)
	if err != nil {
		return crdt.Operation{}, err
	}
	op := crdt.Operation{
		OpID:         opID,
		CausalParent: causalParent,
		ReplicaID:    e.replicaID,
		HLC:          nextHLC,
		WallTimeMS:   uint64(e.nowMS), // #nosec G115 -- validated in AdvanceLocal
		Author:       e.author,
		Endpoints:    endpoints,
		OpType:       opType,
		Payload:      payload,
	}
	e.hlc = nextHLC
	e.ops = append(e.ops, op)
	return op, nil
}

// emitState sets the state of the ticket that mt describes.
func (e *opEmitter) emitState(mt *crdt.MaterializedTicket, state crdt.State) (crdt.Operation, error) {
	causalParent := slotWinningParent(mt.StateSlot, mt.CreateOpID)
	payload := crdt.Payload{State: state}
	return e.emitTicketOp(mt.TicketID, causalParent, crdt.OpStateSet, payload)
}

// emitComment adds a comment to the ticket that mt describes, and returns the comment's ID.
func (e *opEmitter) emitComment(mt *crdt.MaterializedTicket, body string, observedSlotOps []string) (string, error) {
	existingIDs := make(map[string]bool, len(mt.Comments))
	for _, c := range mt.Comments {
		existingIDs[c.CommentID] = true
	}
	commentID, err := GenerateCommentID(mt.TicketID, existingIDs, e.rng)
	if err != nil {
		return "", err
	}
	payload := crdt.Payload{
		CommentID:       commentID,
		CommentBody:     body,
		ObservedSlotOps: observedSlotOps,
	}
	_, err = e.emitTicketOp(mt.TicketID, &mt.CreateOpID, crdt.OpCommentAdd, payload)
	if err != nil {
		return "", err
	}
	return commentID, nil
}

// emitClosure closes the ticket that mt describes and adds the comment that gives the reason.
// It returns the comment's ID.
func (e *opEmitter) emitClosure(mt *crdt.MaterializedTicket, reduced crdt.ReducedState, reason string) (string, error) {
	stateOp, err := e.emitState(mt, crdt.StateClosed)
	if err != nil {
		return "", err
	}
	// The comment follows the new state, so it observes that instead of the state it replaced.
	replacedOpID := ""
	if mt.StateSlot.WinningEnd != nil {
		replacedOpID = mt.StateSlot.WinningEnd.OpID
	}
	observed := observedSlotOpsWithOverride(mt.TicketID, mt, reduced, replacedOpID, stateOp.OpID)
	return e.emitComment(mt, reason, observed)
}

// appendTo writes the emitted operations. It writes nothing if there are none.
func (e *opEmitter) appendTo(w WriteSession) error {
	if len(e.ops) == 0 {
		return nil
	}
	return w.AppendOperations(e.ops, e.hlc)
}

func slotWinningParent(slot crdt.SlotOutcome, fallbackRoot string) *string {
	if slot.WinningEnd != nil {
		return new(slot.WinningEnd.OpID)
	}
	if fallbackRoot == "" {
		return nil
	}
	return new(fallbackRoot)
}

func observedLeafOpsForDelete(tid string, mt *crdt.MaterializedTicket, reduced crdt.ReducedState) []string {
	seen := make(map[string]bool)
	for _, id := range mt.LeafOpIDs {
		seen[id] = true
	}
	for pair, slot := range reduced.BlockingSlots {
		if pair[0] != tid && pair[1] != tid {
			continue
		}
		if slot.WinningEnd != nil {
			seen[slot.WinningEnd.OpID] = true
		}
		for _, le := range slot.LosingEnds {
			seen[le.OpID] = true
		}
	}
	for pair, slot := range reduced.RelatedSlots {
		if pair[0] != tid && pair[1] != tid {
			continue
		}
		if slot.WinningEnd != nil {
			seen[slot.WinningEnd.OpID] = true
		}
		for _, le := range slot.LosingEnds {
			seen[le.OpID] = true
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func observedSlotOpsForComment(tid string, mt *crdt.MaterializedTicket, reduced crdt.ReducedState) []string {
	return observedSlotOpsWithOverride(tid, mt, reduced, "", "")
}

func observedSlotOpsWithOverride(tid string, mt *crdt.MaterializedTicket, reduced crdt.ReducedState, replaceOldOpID, newOpID string) []string {
	seen := make(map[string]bool)
	for _, slot := range mt.FieldSlots {
		if slot.WinningEnd != nil {
			seen[slot.WinningEnd.OpID] = true
		}
	}
	for _, slot := range mt.LabelSlots {
		if slot.WinningEnd != nil {
			seen[slot.WinningEnd.OpID] = true
		}
	}
	if mt.State == crdt.StateClosed {
		if earliest, ok := reduced.EarliestCloseOps[tid]; ok {
			seen[earliest.OpID] = true
		}
	} else if mt.StateSlot.WinningEnd != nil {
		seen[mt.StateSlot.WinningEnd.OpID] = true
	}

	for pair, slot := range reduced.BlockingSlots {
		if pair[0] != tid && pair[1] != tid {
			continue
		}
		peer := pair[0]
		if peer == tid {
			peer = pair[1]
		}
		if reduced.DeletedTickets[peer] || slot.WinningEnd == nil {
			continue
		}
		seen[slot.WinningEnd.OpID] = true
	}
	for pair, slot := range reduced.RelatedSlots {
		if pair[0] != tid && pair[1] != tid {
			continue
		}
		peer := pair[0]
		if peer == tid {
			peer = pair[1]
		}
		if reduced.DeletedTickets[peer] || slot.WinningEnd == nil {
			continue
		}
		seen[slot.WinningEnd.OpID] = true
	}

	if replaceOldOpID != "" {
		delete(seen, replaceOldOpID)
	}
	if newOpID != "" {
		seen[newOpID] = true
	}

	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// reduceScopedTickets loads and reduces only the operations touching ticketIDs.
// When resolvePeerDeletions is true (for comment_add observed_slot_ops), any external
// relationship peer absent from MAC-verified live tickets is marked deleted so
// reduced.DeletedTickets[peer] matches full-workspace reduction without scanning
// external peers' operation buckets (NPB1-VALID-001..002).
func reduceScopedTickets(r ReadSession, ticketIDs []string, resolvePeerDeletions bool) (crdt.ReducedState, error) {
	ops, err := r.OperationsForTickets(ticketIDs)
	if err != nil {
		return crdt.ReducedState{}, err
	}
	reduced := crdt.Reduce(ops)
	if !resolvePeerDeletions {
		return reduced, nil
	}

	targetSet := make(map[string]bool, len(ticketIDs))
	for _, id := range ticketIDs {
		targetSet[id] = true
	}
	externalPeerSet := make(map[string]bool)
	for pair, slot := range reduced.BlockingSlots {
		if slot.WinningEnd == nil {
			continue
		}
		if !targetSet[pair[0]] {
			externalPeerSet[pair[0]] = true
		}
		if !targetSet[pair[1]] {
			externalPeerSet[pair[1]] = true
		}
	}
	for pair, slot := range reduced.RelatedSlots {
		if slot.WinningEnd == nil {
			continue
		}
		if !targetSet[pair[0]] {
			externalPeerSet[pair[0]] = true
		}
		if !targetSet[pair[1]] {
			externalPeerSet[pair[1]] = true
		}
	}
	if len(externalPeerSet) == 0 {
		return reduced, nil
	}

	externalPeers := sortedKeys(externalPeerSet)
	livePeers, err := r.GetTickets(externalPeers)
	if err != nil {
		return crdt.ReducedState{}, err
	}
	for _, pid := range externalPeers {
		if _, alive := livePeers[pid]; !alive {
			if reduced.DeletedTickets == nil {
				reduced.DeletedTickets = make(map[string]bool)
			}
			reduced.DeletedTickets[pid] = true
		}
	}
	return reduced, nil
}
