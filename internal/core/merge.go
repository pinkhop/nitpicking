package core

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// ConflictOpInfo describes one side (winning or losing) of a merge conflict.
type ConflictOpInfo struct {
	Side       string // "local" | "incoming" | "input"
	OpID       string
	Author     string
	WallTimeMS uint64
	Value      string
}

// ConflictRecord describes a single conflict detected during bundle merge or combine.
type ConflictRecord struct {
	Category   string // superseded_by_delete, superseded_by_close, concurrent_field_write, concurrent_state_write, concurrent_label_write, concurrent_relationship_write
	TicketID   string // Ticket ID (or first endpoint for pair-scoped)
	Pair       [2]string
	FieldOrKey string // field name, lowercased label key, "state", "blocking", "related_to", or ""
	Winner     ConflictOpInfo
	Losers     []ConflictOpInfo
}

// DivergedCommentRecord describes an active comment whose possibly_diverged_slots grew.
type DivergedCommentRecord struct {
	TicketID   string
	CommentID  string
	Author     string
	WallTimeMS uint64
	NewSlots   []string
}

// StructuralAnomaly describes a persistent post-merge structural anomaly.
type StructuralAnomaly struct {
	CheckID   string // "parent_cycle" | "depth_exceeded" | "dangling_parent"
	TicketIDs []string
}

// MergeReport holds all observable facts for bundle merge and bundle combine (NP-MERGE-002..007).
type MergeReport struct {
	AddedCount       int
	AlreadyPresent   int
	LocalOnlyCount   int
	TicketsChanged   int
	Conflicts        []ConflictRecord
	DivergedComments []DivergedCommentRecord
	Anomalies        []StructuralAnomaly
	TotalCombinedOps int
}

// CompareResult holds the read-only comparison facts for bundle compare (NP-MERGE-008).
type CompareResult struct {
	Prefix          string
	CommonCount     int
	CommonLatestMS  *int64
	FirstOnlyCount  int
	FirstLatestMS   *int64
	SecondOnlyCount int
	SecondLatestMS  *int64
}

// BuildMergeReport computes the MergeReport comparing preOps against incomingOps (NP-MERGE-002..007).
func BuildMergeReport(preOps, incomingOps []crdt.Operation) MergeReport {
	preByID := make(map[string]crdt.Operation, len(preOps))
	for _, op := range preOps {
		preByID[op.OpID] = op
	}
	inByID := make(map[string]crdt.Operation, len(incomingOps))
	for _, op := range incomingOps {
		inByID[op.OpID] = op
	}

	var added, alreadyPresent, localOnly int
	newOpsByID := make(map[string]crdt.Operation)
	for id, op := range inByID {
		if _, ok := preByID[id]; ok {
			alreadyPresent++
		} else {
			added++
			newOpsByID[id] = op
		}
	}
	for id := range preByID {
		if _, ok := inByID[id]; !ok {
			localOnly++
		}
	}

	combined := make([]crdt.Operation, 0, len(preByID)+len(newOpsByID))
	for _, op := range preByID {
		combined = append(combined, op)
	}
	for _, op := range newOpsByID {
		combined = append(combined, op)
	}
	slices.SortFunc(combined, crdt.CompareStamp)

	preReduced := crdt.Reduce(preOps)
	postReduced := crdt.Reduce(combined)

	changed := countTicketsChanged(preReduced, postReduced)
	conflicts := detectMergeConflicts(preOps, preByID, newOpsByID, preReduced, postReduced)
	diverged := detectMergeDivergedComments(preReduced, postReduced)
	anomalies := collectStructuralAnomalies(postReduced)

	return MergeReport{
		AddedCount:       added,
		AlreadyPresent:   alreadyPresent,
		LocalOnlyCount:   localOnly,
		TicketsChanged:   changed,
		Conflicts:        conflicts,
		DivergedComments: diverged,
		Anomalies:        anomalies,
		TotalCombinedOps: len(combined),
	}
}

// BuildCombineReport computes the MergeReport for bundle combine over 1..N validated bundles.
func BuildCombineReport(bundles []crdt.Bundle, combinedOps []crdt.Operation) MergeReport {
	if len(bundles) == 1 {
		reduced := crdt.Reduce(combinedOps)
		return MergeReport{
			LocalOnlyCount:   len(combinedOps),
			Anomalies:        collectStructuralAnomalies(reduced),
			TotalCombinedOps: len(combinedOps),
		}
	}

	firstByID := make(map[string]crdt.Operation, len(bundles[0].Operations))
	for _, op := range bundles[0].Operations {
		firstByID[op.OpID] = op
	}
	otherByID := make(map[string]crdt.Operation)
	for _, b := range bundles[1:] {
		for _, op := range b.Operations {
			otherByID[op.OpID] = op
		}
	}

	var added, alreadyPresent, localOnly int
	for id := range otherByID {
		if _, ok := firstByID[id]; ok {
			alreadyPresent++
		} else {
			added++
		}
	}
	for id := range firstByID {
		if _, ok := otherByID[id]; !ok {
			localOnly++
		}
	}

	postReduced := crdt.Reduce(combinedOps)
	inputOpSets := make([]map[string]bool, len(bundles))
	inputReduced := make([]crdt.ReducedState, len(bundles))
	for i, b := range bundles {
		m := make(map[string]bool, len(b.Operations))
		for _, op := range b.Operations {
			m[op.OpID] = true
		}
		inputOpSets[i] = m
		inputReduced[i] = crdt.Reduce(b.Operations)
	}

	conflicts := detectCombineConflicts(bundles, inputOpSets, postReduced)
	diverged := detectCombineDivergedComments(inputOpSets, inputReduced, postReduced)
	anomalies := collectStructuralAnomalies(postReduced)

	return MergeReport{
		AddedCount:       added,
		AlreadyPresent:   alreadyPresent,
		LocalOnlyCount:   localOnly,
		Conflicts:        conflicts,
		DivergedComments: diverged,
		Anomalies:        anomalies,
		TotalCombinedOps: len(combinedOps),
	}
}

// CompareOperationSets computes the deduplicated comparison between two operation sets (NP-MERGE-008).
func CompareOperationSets(prefix string, first, second []crdt.Operation) CompareResult {
	firstMap := make(map[string]crdt.Operation, len(first))
	for _, op := range first {
		firstMap[op.OpID] = op
	}
	secondMap := make(map[string]crdt.Operation, len(second))
	for _, op := range second {
		secondMap[op.OpID] = op
	}

	res := CompareResult{Prefix: prefix}
	var commonMax, firstMax, secondMax uint64

	for id, op := range firstMap {
		if _, ok := secondMap[id]; ok {
			res.CommonCount++
			if res.CommonLatestMS == nil || op.WallTimeMS > commonMax {
				commonMax = op.WallTimeMS
				res.CommonLatestMS = new(int64(commonMax)) // #nosec G115 -- validated <= MaxSafeUint
			}
		} else {
			res.FirstOnlyCount++
			if res.FirstLatestMS == nil || op.WallTimeMS > firstMax {
				firstMax = op.WallTimeMS
				res.FirstLatestMS = new(int64(firstMax)) // #nosec G115 -- validated <= MaxSafeUint
			}
		}
	}
	for id, op := range secondMap {
		if _, ok := firstMap[id]; !ok {
			res.SecondOnlyCount++
			if res.SecondLatestMS == nil || op.WallTimeMS > secondMax {
				secondMax = op.WallTimeMS
				res.SecondLatestMS = new(int64(secondMax)) // #nosec G115 -- validated <= MaxSafeUint
			}
		}
	}
	return res
}

func countTicketsChanged(pre, post crdt.ReducedState) int {
	changed := 0
	for tid, postT := range post.Tickets {
		preT, ok := pre.Tickets[tid]
		if !ok {
			changed++
			continue
		}
		if ticketMaterialStateDiffers(preT, postT) {
			changed++
		}
	}
	for tid := range post.DeletedTickets {
		if !pre.DeletedTickets[tid] {
			changed++
		}
	}
	return changed
}

func ticketMaterialStateDiffers(a, b *crdt.MaterializedTicket) bool {
	if a.Title != b.Title ||
		a.Description != b.Description ||
		a.AcceptanceCriteria != b.AcceptanceCriteria ||
		a.Priority != b.Priority ||
		a.State != b.State ||
		!equalStrPtr(a.Parent, b.Parent) ||
		!maps.Equal(a.Labels, b.Labels) ||
		!slices.Equal(a.BlockedBy, b.BlockedBy) ||
		!slices.Equal(a.Blocks, b.Blocks) ||
		!slices.Equal(a.RelatedTo, b.RelatedTo) ||
		len(a.Comments) != len(b.Comments) {
		return true
	}
	for i := range a.Comments {
		if a.Comments[i].CommentID != b.Comments[i].CommentID ||
			!slices.Equal(a.Comments[i].PossiblyDivergedSlots, b.Comments[i].PossiblyDivergedSlots) {
			return true
		}
	}
	return false
}

func equalStrPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func isOpAncestorOrSelf(ancestorID, nodeID string, opsByID map[string]crdt.Operation) bool {
	cur := nodeID
	for cur != "" {
		if cur == ancestorID {
			return true
		}
		op, ok := opsByID[cur]
		if !ok || op.CausalParent == nil {
			return false
		}
		cur = *op.CausalParent
	}
	return false
}

func opAffectsTicketForDelete(op crdt.Operation, tid string) bool {
	if op.TicketID == tid && op.OpType != crdt.OpTicketDelete {
		return true
	}
	if op.OpType == crdt.OpBlockingSet && (op.Endpoints[0] == tid || op.Endpoints[1] == tid) {
		return op.Payload.BlockingDirection != crdt.BlockingNone
	}
	if op.OpType == crdt.OpRelatedSet && (op.Endpoints[0] == tid || op.Endpoints[1] == tid) {
		return op.Payload.RelatedState == crdt.RelatedPresent
	}
	return false
}

func observedByDeletionSet(tid string, opsByID map[string]crdt.Operation) (map[string]bool, []crdt.Operation) {
	obs := make(map[string]bool)
	var deletes []crdt.Operation
	var stack []string
	for _, op := range opsByID {
		if op.OpType == crdt.OpTicketDelete && op.TicketID == tid {
			deletes = append(deletes, op)
			stack = append(stack, op.Payload.ObservedLeafOps...)
		}
	}
	slices.SortFunc(deletes, crdt.CompareStamp)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if obs[id] {
			continue
		}
		obs[id] = true
		if op, ok := opsByID[id]; ok && op.CausalParent != nil {
			stack = append(stack, *op.CausalParent)
		}
	}
	return obs, deletes
}

func sideLabel(opID string, preByID map[string]crdt.Operation) string {
	if _, ok := preByID[opID]; ok {
		return "local"
	}
	return "incoming"
}

func formatOpValue(op crdt.Operation) string {
	switch op.OpType {
	case crdt.OpTicketCreate:
		return op.Payload.Title
	case crdt.OpFieldUpdate:
		if op.Payload.FieldValue == nil {
			return "null"
		}
		return *op.Payload.FieldValue
	case crdt.OpStateSet:
		return string(op.Payload.State)
	case crdt.OpTicketDelete:
		return "deleted"
	case crdt.OpLabelSet:
		return fmt.Sprintf("%s:%s", op.Payload.LabelKey, op.Payload.LabelValue)
	case crdt.OpLabelRemove:
		return fmt.Sprintf("removed %s", op.Payload.LabelKey)
	case crdt.OpBlockingSet:
		return string(op.Payload.BlockingDirection)
	case crdt.OpRelatedSet:
		return string(op.Payload.RelatedState)
	case crdt.OpCommentAdd:
		return op.Payload.CommentID
	default:
		return string(op.OpType)
	}
}

func makeConflictOpInfo(side string, op crdt.Operation) ConflictOpInfo {
	return ConflictOpInfo{
		Side:       side,
		OpID:       op.OpID,
		Author:     op.Author,
		WallTimeMS: op.WallTimeMS,
		Value:      formatOpValue(op),
	}
}

func detectMergeConflicts(
	preOps []crdt.Operation,
	preByID, newOpsByID map[string]crdt.Operation,
	preReduced, postReduced crdt.ReducedState,
) []ConflictRecord {
	var conflicts []ConflictRecord

	// 1. superseded_by_delete (NP-MERGE-003).
	deletedIDs := make([]string, 0, len(postReduced.DeletedTickets))
	for tid := range postReduced.DeletedTickets {
		deletedIDs = append(deletedIDs, tid)
	}
	slices.Sort(deletedIDs)

	for _, tid := range deletedIDs {
		obs, deletes := observedByDeletionSet(tid, postReduced.OpsByID)
		if len(deletes) == 0 {
			continue
		}
		winDel := deletes[len(deletes)-1]
		var losers []ConflictOpInfo
		if !preReduced.DeletedTickets[tid] {
			// Case (a): pre-merge had affecting ops not observed by incoming delete.
			for _, op := range preOps {
				if opAffectsTicketForDelete(op, tid) && !obs[op.OpID] {
					losers = append(losers, makeConflictOpInfo("local", op))
				}
			}
		} else {
			// Case (b): pre-merge already deleted, incoming has affecting ops not observed.
			for _, op := range newOpsByID {
				if opAffectsTicketForDelete(op, tid) && !obs[op.OpID] {
					losers = append(losers, makeConflictOpInfo("incoming", op))
				}
			}
		}
		if len(losers) > 0 {
			conflicts = append(conflicts, ConflictRecord{
				Category: "superseded_by_delete",
				TicketID: tid,
				Winner:   makeConflictOpInfo(sideLabel(winDel.OpID, preByID), winDel),
				Losers:   losers,
			})
		}
	}

	// 2. superseded_by_close & ticket-scoped concurrent_* (NP-MERGE-004, NP-MERGE-005).
	ticketIDs := make([]string, 0, len(postReduced.Tickets))
	for tid := range postReduced.Tickets {
		ticketIDs = append(ticketIDs, tid)
	}
	slices.Sort(ticketIDs)

	for _, tid := range ticketIDs {
		postT := postReduced.Tickets[tid]
		preT := preReduced.Tickets[tid]
		if preT == nil {
			continue
		}

		// superseded_by_close
		if postT.State == crdt.StateClosed {
			if preT.State != crdt.StateClosed {
				// Case (a)
				var newCloses []crdt.Operation
				for _, op := range newOpsByID {
					if op.OpType == crdt.OpStateSet && op.TicketID == tid && op.Payload.State == crdt.StateClosed {
						newCloses = append(newCloses, op)
					}
				}
				if len(newCloses) > 0 && preT.StateSlot.WinningEnd != nil && preT.StateSlot.WinningEnd.OpType == crdt.OpStateSet {
					wLocal := *preT.StateSlot.WinningEnd
					slices.SortFunc(newCloses, crdt.CompareStamp)
					covered := false
					for _, nc := range newCloses {
						if isOpAncestorOrSelf(wLocal.OpID, nc.OpID, postReduced.OpsByID) {
							covered = true
							break
						}
					}
					if !covered {
						conflicts = append(conflicts, ConflictRecord{
							Category:   "superseded_by_close",
							TicketID:   tid,
							FieldOrKey: "state",
							Winner:     makeConflictOpInfo("incoming", newCloses[0]),
							Losers:     []ConflictOpInfo{makeConflictOpInfo("local", wLocal)},
						})
					}
				}
			} else {
				// Case (b): pre-merge was already closed; incoming has non-closed state_set not ancestor of any pre-merge close.
				var preCloses []crdt.Operation
				for _, op := range preOps {
					if op.OpType == crdt.OpStateSet && op.TicketID == tid && op.Payload.State == crdt.StateClosed {
						preCloses = append(preCloses, op)
					}
				}
				slices.SortFunc(preCloses, crdt.CompareStamp)
				var losers []ConflictOpInfo
				for _, op := range newOpsByID {
					if op.OpType == crdt.OpStateSet && op.TicketID == tid && op.Payload.State != crdt.StateClosed {
						ancestorOfPre := false
						for _, pc := range preCloses {
							if isOpAncestorOrSelf(op.OpID, pc.OpID, postReduced.OpsByID) {
								ancestorOfPre = true
								break
							}
						}
						if !ancestorOfPre {
							losers = append(losers, makeConflictOpInfo("incoming", op))
						}
					}
				}
				if len(losers) > 0 && len(preCloses) > 0 {
					conflicts = append(conflicts, ConflictRecord{
						Category:   "superseded_by_close",
						TicketID:   tid,
						FieldOrKey: "state",
						Winner:     makeConflictOpInfo("local", preCloses[0]),
						Losers:     losers,
					})
				}
			}
		}

		// concurrent_field_write
		for _, fn := range []crdt.FieldName{crdt.FieldTitle, crdt.FieldDescription, crdt.FieldAcceptanceCriteria, crdt.FieldPriority, crdt.FieldParent} {
			if c, ok := checkSlotMergeFork("concurrent_field_write", tid, [2]string{}, string(fn),
				preT.FieldSlots[fn], preByID, newOpsByID, func(op crdt.Operation) bool {
					return op.OpType == crdt.OpFieldUpdate && op.TicketID == tid && op.Payload.Field == fn
				}); ok {
				conflicts = append(conflicts, c)
			}
		}

		// concurrent_state_write (non-closed only)
		if postT.State != crdt.StateClosed {
			if c, ok := checkSlotMergeFork("concurrent_state_write", tid, [2]string{}, "state",
				preT.StateSlot, preByID, newOpsByID, func(op crdt.Operation) bool {
					return op.OpType == crdt.OpStateSet && op.TicketID == tid
				}); ok {
				conflicts = append(conflicts, c)
			}
		}

		// concurrent_label_write
		labelKeys := make(map[string]bool)
		for kl := range preT.LabelSlots {
			labelKeys[kl] = true
		}
		for kl := range postT.LabelSlots {
			labelKeys[kl] = true
		}
		sortedKeys := make([]string, 0, len(labelKeys))
		for kl := range labelKeys {
			sortedKeys = append(sortedKeys, kl)
		}
		slices.Sort(sortedKeys)
		for _, kl := range sortedKeys {
			if c, ok := checkSlotMergeFork("concurrent_label_write", tid, [2]string{}, kl,
				preT.LabelSlots[kl], preByID, newOpsByID, func(op crdt.Operation) bool {
					return (op.OpType == crdt.OpLabelSet || op.OpType == crdt.OpLabelRemove) &&
						op.TicketID == tid && crdt.ASCIILower(op.Payload.LabelKey) == kl
				}); ok {
				conflicts = append(conflicts, c)
			}
		}
	}

	// 3. Pair-scoped relationship merge forks (NP-MERGE-005).
	pairSet := make(map[[2]string]bool)
	for p := range preReduced.BlockingSlots {
		pairSet[p] = true
	}
	for p := range postReduced.BlockingSlots {
		pairSet[p] = true
	}
	for p := range preReduced.RelatedSlots {
		pairSet[p] = true
	}
	for p := range postReduced.RelatedSlots {
		pairSet[p] = true
	}
	pairs := make([][2]string, 0, len(pairSet))
	for p := range pairSet {
		pairs = append(pairs, p)
	}
	slices.SortFunc(pairs, func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})

	for _, pair := range pairs {
		if postReduced.DeletedTickets[pair[0]] || postReduced.DeletedTickets[pair[1]] {
			continue
		}
		if c, ok := checkSlotMergeFork("concurrent_relationship_write", pair[0], pair, "blocking",
			preReduced.BlockingSlots[pair], preByID, newOpsByID, func(op crdt.Operation) bool {
				return op.OpType == crdt.OpBlockingSet && op.Endpoints == pair
			}); ok {
			conflicts = append(conflicts, c)
		}
		if c, ok := checkSlotMergeFork("concurrent_relationship_write", pair[0], pair, "related_to",
			preReduced.RelatedSlots[pair], preByID, newOpsByID, func(op crdt.Operation) bool {
				return op.OpType == crdt.OpRelatedSet && op.Endpoints == pair
			}); ok {
			conflicts = append(conflicts, c)
		}
	}

	return conflicts
}

func checkSlotMergeFork(
	category, tid string, pair [2]string, fieldOrKey string,
	preSlot crdt.SlotOutcome,
	preByID, newOpsByID map[string]crdt.Operation,
	matchesSlot func(crdt.Operation) bool,
) (ConflictRecord, bool) {
	// Pre-merge winning path nodes (including root).
	pathNodes := map[string]bool{preSlot.RootOpID: true}
	for id := range preSlot.WinningPathIDs {
		pathNodes[id] = true
	}

	// Group pre-merge and new-merge competing children by parent node on the pre-merge winning path.
	preChildren := make(map[string][]crdt.Operation)
	newChildren := make(map[string][]crdt.Operation)
	for _, op := range preByID {
		if !matchesSlot(op) {
			continue
		}
		p := ""
		if op.CausalParent != nil {
			p = *op.CausalParent
		}
		if pathNodes[p] {
			preChildren[p] = append(preChildren[p], op)
		}
	}
	for _, op := range newOpsByID {
		if !matchesSlot(op) {
			continue
		}
		p := ""
		if op.CausalParent != nil {
			p = *op.CausalParent
		}
		if pathNodes[p] {
			newChildren[p] = append(newChildren[p], op)
		}
	}

	for parentID, nKids := range newChildren {
		pKids := preChildren[parentID]
		if len(pKids) == 0 || len(nKids) == 0 {
			continue
		}
		allKids := append(slices.Clone(pKids), nKids...)
		slices.SortFunc(allKids, crdt.CompareStamp)
		winner := allKids[len(allKids)-1]
		losers := make([]ConflictOpInfo, 0, len(allKids)-1)
		for _, k := range allKids[:len(allKids)-1] {
			losers = append(losers, makeConflictOpInfo(sideLabel(k.OpID, preByID), k))
		}
		return ConflictRecord{
			Category:   category,
			TicketID:   tid,
			Pair:       pair,
			FieldOrKey: fieldOrKey,
			Winner:     makeConflictOpInfo(sideLabel(winner.OpID, preByID), winner),
			Losers:     losers,
		}, true
	}
	return ConflictRecord{}, false
}

func detectCombineConflicts(bundles []crdt.Bundle, inputOpSets []map[string]bool, postReduced crdt.ReducedState) []ConflictRecord {
	var conflicts []ConflictRecord

	// superseded_by_delete
	var deletedIDs []string
	for tid := range postReduced.DeletedTickets {
		deletedIDs = append(deletedIDs, tid)
	}
	slices.Sort(deletedIDs)
	for _, tid := range deletedIDs {
		obs, deletes := observedByDeletionSet(tid, postReduced.OpsByID)
		if len(deletes) == 0 {
			continue
		}
		winDel := deletes[len(deletes)-1]
		var losers []ConflictOpInfo
		for _, op := range postReduced.OpsByID {
			if opAffectsTicketForDelete(op, tid) && !obs[op.OpID] {
				losers = append(losers, makeConflictOpInfo("input", op))
			}
		}
		if len(losers) > 0 {
			conflicts = append(conflicts, ConflictRecord{
				Category: "superseded_by_delete",
				TicketID: tid,
				Winner:   makeConflictOpInfo("input", winDel),
				Losers:   losers,
			})
		}
	}

	// Ticket-scoped checks
	var ticketIDs []string
	for tid := range postReduced.Tickets {
		ticketIDs = append(ticketIDs, tid)
	}
	slices.Sort(ticketIDs)

	for _, tid := range ticketIDs {
		mt := postReduced.Tickets[tid]
		if mt.State == crdt.StateClosed {
			var closes []crdt.Operation
			var nonCloses []crdt.Operation
			for _, op := range postReduced.OpsByID {
				if op.OpType == crdt.OpStateSet && op.TicketID == tid {
					if op.Payload.State == crdt.StateClosed {
						closes = append(closes, op)
					} else {
						nonCloses = append(nonCloses, op)
					}
				}
			}
			slices.SortFunc(closes, crdt.CompareStamp)
			var losers []ConflictOpInfo
			for _, nc := range nonCloses {
				covered := false
				for _, cl := range closes {
					if isOpAncestorOrSelf(nc.OpID, cl.OpID, postReduced.OpsByID) {
						covered = true
						break
					}
				}
				if !covered {
					losers = append(losers, makeConflictOpInfo("input", nc))
				}
			}
			if len(losers) > 0 && len(closes) > 0 {
				conflicts = append(conflicts, ConflictRecord{
					Category:   "superseded_by_close",
					TicketID:   tid,
					FieldOrKey: "state",
					Winner:     makeConflictOpInfo("input", closes[0]),
					Losers:     losers,
				})
			}
		}

		for _, fn := range []crdt.FieldName{crdt.FieldTitle, crdt.FieldDescription, crdt.FieldAcceptanceCriteria, crdt.FieldPriority, crdt.FieldParent} {
			if c, ok := checkCombineSlotFork("concurrent_field_write", tid, [2]string{}, string(fn),
				mt.FieldSlots[fn], postReduced.OpsByID, inputOpSets, func(op crdt.Operation) bool {
					return op.OpType == crdt.OpFieldUpdate && op.TicketID == tid && op.Payload.Field == fn
				}); ok {
				conflicts = append(conflicts, c)
			}
		}
		if mt.State != crdt.StateClosed {
			if c, ok := checkCombineSlotFork("concurrent_state_write", tid, [2]string{}, "state",
				mt.StateSlot, postReduced.OpsByID, inputOpSets, func(op crdt.Operation) bool {
					return op.OpType == crdt.OpStateSet && op.TicketID == tid
				}); ok {
				conflicts = append(conflicts, c)
			}
		}
		var labelKeys []string
		for kl := range mt.LabelSlots {
			labelKeys = append(labelKeys, kl)
		}
		slices.Sort(labelKeys)
		for _, kl := range labelKeys {
			if c, ok := checkCombineSlotFork("concurrent_label_write", tid, [2]string{}, kl,
				mt.LabelSlots[kl], postReduced.OpsByID, inputOpSets, func(op crdt.Operation) bool {
					return (op.OpType == crdt.OpLabelSet || op.OpType == crdt.OpLabelRemove) &&
						op.TicketID == tid && crdt.ASCIILower(op.Payload.LabelKey) == kl
				}); ok {
				conflicts = append(conflicts, c)
			}
		}
	}

	// Pair-scoped checks
	for pair, slot := range postReduced.BlockingSlots {
		if postReduced.DeletedTickets[pair[0]] || postReduced.DeletedTickets[pair[1]] {
			continue
		}
		if c, ok := checkCombineSlotFork("concurrent_relationship_write", pair[0], pair, "blocking",
			slot, postReduced.OpsByID, inputOpSets, func(op crdt.Operation) bool {
				return op.OpType == crdt.OpBlockingSet && op.Endpoints == pair
			}); ok {
			conflicts = append(conflicts, c)
		}
	}
	for pair, slot := range postReduced.RelatedSlots {
		if postReduced.DeletedTickets[pair[0]] || postReduced.DeletedTickets[pair[1]] {
			continue
		}
		if c, ok := checkCombineSlotFork("concurrent_relationship_write", pair[0], pair, "related_to",
			slot, postReduced.OpsByID, inputOpSets, func(op crdt.Operation) bool {
				return op.OpType == crdt.OpRelatedSet && op.Endpoints == pair
			}); ok {
			conflicts = append(conflicts, c)
		}
	}
	_ = bundles
	return conflicts
}

func checkCombineSlotFork(
	category, tid string, pair [2]string, fieldOrKey string,
	postSlot crdt.SlotOutcome,
	opsByID map[string]crdt.Operation,
	inputOpSets []map[string]bool,
	matchesSlot func(crdt.Operation) bool,
) (ConflictRecord, bool) {
	pathNodes := map[string]bool{postSlot.RootOpID: true}
	for id := range postSlot.WinningPathIDs {
		pathNodes[id] = true
	}
	children := make(map[string][]crdt.Operation)
	for _, op := range opsByID {
		if !matchesSlot(op) {
			continue
		}
		p := ""
		if op.CausalParent != nil {
			p = *op.CausalParent
		}
		if pathNodes[p] {
			children[p] = append(children[p], op)
		}
	}
	for _, kids := range children {
		if len(kids) < 2 {
			continue
		}
		slices.SortFunc(kids, crdt.CompareStamp)
		winner := kids[len(kids)-1]
		var crossLosers []ConflictOpInfo
		for _, loser := range kids[:len(kids)-1] {
			sameBundle := false
			for _, set := range inputOpSets {
				if set[winner.OpID] && set[loser.OpID] {
					sameBundle = true
					break
				}
			}
			if !sameBundle {
				crossLosers = append(crossLosers, makeConflictOpInfo("input", loser))
			}
		}
		if len(crossLosers) > 0 {
			return ConflictRecord{
				Category:   category,
				TicketID:   tid,
				Pair:       pair,
				FieldOrKey: fieldOrKey,
				Winner:     makeConflictOpInfo("input", winner),
				Losers:     crossLosers,
			}, true
		}
	}
	return ConflictRecord{}, false
}

func detectMergeDivergedComments(pre, post crdt.ReducedState) []DivergedCommentRecord {
	var out []DivergedCommentRecord
	var tids []string
	for tid := range post.Tickets {
		tids = append(tids, tid)
	}
	slices.Sort(tids)

	for _, tid := range tids {
		postT := post.Tickets[tid]
		preDivByCID := make(map[string]map[string]bool)
		if preT := pre.Tickets[tid]; preT != nil {
			for _, c := range preT.Comments {
				s := make(map[string]bool, len(c.PossiblyDivergedSlots))
				for _, slot := range c.PossiblyDivergedSlots {
					s[slot] = true
				}
				preDivByCID[c.CommentID] = s
			}
		}
		for _, c := range postT.Comments {
			if post.DismissedOpIDs[c.OpID] {
				continue
			}
			preSet := preDivByCID[c.CommentID]
			var newly []string
			for _, slot := range c.PossiblyDivergedSlots {
				if !preSet[slot] {
					newly = append(newly, slot)
				}
			}
			if len(newly) > 0 {
				out = append(out, DivergedCommentRecord{
					TicketID:   tid,
					CommentID:  c.CommentID,
					Author:     c.Author,
					WallTimeMS: c.CreatedAtMS,
					NewSlots:   newly,
				})
			}
		}
	}
	return out
}

func detectCombineDivergedComments(inputOpSets []map[string]bool, inputReduced []crdt.ReducedState, post crdt.ReducedState) []DivergedCommentRecord {
	var out []DivergedCommentRecord
	var tids []string
	for tid := range post.Tickets {
		tids = append(tids, tid)
	}
	slices.Sort(tids)

	for _, tid := range tids {
		mt := post.Tickets[tid]
		for _, c := range mt.Comments {
			if post.DismissedOpIDs[c.OpID] || len(c.PossiblyDivergedSlots) == 0 {
				continue
			}
			var newly []string
			for _, slot := range c.PossiblyDivergedSlots {
				inAllContaining := true
				for i, set := range inputOpSets {
					if !set[c.OpID] {
						continue
					}
					found := false
					if inT := inputReduced[i].Tickets[tid]; inT != nil {
						for _, ic := range inT.Comments {
							if ic.CommentID == c.CommentID && slices.Contains(ic.PossiblyDivergedSlots, slot) {
								found = true
								break
							}
						}
					}
					if !found {
						inAllContaining = false
						break
					}
				}
				if !inAllContaining {
					newly = append(newly, slot)
				}
			}
			if len(newly) > 0 {
				out = append(out, DivergedCommentRecord{
					TicketID:   tid,
					CommentID:  c.CommentID,
					Author:     c.Author,
					WallTimeMS: c.CreatedAtMS,
					NewSlots:   newly,
				})
			}
		}
	}
	return out
}

func collectStructuralAnomalies(reduced crdt.ReducedState) []StructuralAnomaly {
	var anomalies []StructuralAnomaly
	cycles, dangling, depthExceeded := findParentAnomalies(reduced.Tickets)
	for _, cyc := range cycles {
		anomalies = append(anomalies, StructuralAnomaly{CheckID: "parent_cycle", TicketIDs: cyc})
	}
	if len(depthExceeded) > 0 {
		anomalies = append(anomalies, StructuralAnomaly{CheckID: "depth_exceeded", TicketIDs: depthExceeded})
	}
	if len(dangling) > 0 {
		anomalies = append(anomalies, StructuralAnomaly{CheckID: "dangling_parent", TicketIDs: dangling})
	}
	return anomalies
}
