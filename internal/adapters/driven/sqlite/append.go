package sqlite

import (
	"bytes"
	"cmp"
	"encoding/json/v2"
	"fmt"
	"slices"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

const ticketQueryChunkLen = 250

func (tx *sqliteTx) AppendOperations(ops []crdt.Operation, newHLC crdt.HLC) error {
	if len(ops) == 0 {
		return nil
	}

	incomingByID := make(map[string]crdt.Operation, len(ops))
	for _, op := range ops {
		incomingByID[op.OpID] = op
	}

	opBucketsToVerify := make(map[int]bool, len(ops)+8)
	newOpBuckets := make(map[int]bool, len(ops))
	affectedSet := make(map[string]bool, len(ops)*2)

	// 1. Resolve directly affected tickets from incoming operations.
	for _, op := range ops {
		newOpBuckets[bucketOf(op.OpID)] = true
		if op.CausalParent != nil {
			if _, inBatch := incomingByID[*op.CausalParent]; !inBatch {
				opBucketsToVerify[bucketOf(*op.CausalParent)] = true
			}
		}

		switch op.OpType {
		case crdt.OpBlockingSet, crdt.OpRelatedSet:
			affectedSet[op.Endpoints[0]] = true
			affectedSet[op.Endpoints[1]] = true
		case crdt.OpBranchDismiss:
			if op.CausalParent != nil {
				parentID := *op.CausalParent
				if target, ok := incomingByID[parentID]; ok && target.OpType != crdt.OpBranchDismiss {
					ta, tb := opTargetTickets(target, incomingByID)
					if ta != "" {
						affectedSet[ta] = true
					}
					if tb != nil {
						affectedSet[*tb] = true
					}
				} else {
					ta, tb, found, err := tx.lookupOpTargets(parentID, opBucketsToVerify)
					if err != nil {
						return err
					}
					if found {
						if ta != "" {
							affectedSet[ta] = true
						}
						if tb != nil {
							affectedSet[*tb] = true
						}
					}
				}
			}
		default:
			if op.TicketID != "" {
				affectedSet[op.TicketID] = true
			}
		}
	}

	// 2. Load existing neighborhood operations via indexed (ticket_a, seq) / (ticket_b, seq).
	loadedOpsByID := make(map[string]sequencedOp)
	if err := tx.loadNeighborhoodOps(sortedSetKeys(affectedSet), loadedOpsByID, opBucketsToVerify); err != nil {
		return err
	}

	// 1-hop deletion peer expansion: if any affected ticket has a ticket_delete (existing or incoming),
	// any peer sharing a relationship slot with it may have its relationship suppressed and its
	// comments' possibly_diverged_slots updated (NPB1-REDUCE-005, NPB1-REDUCE-009).
	deletedTickets := make(map[string]bool)
	for _, so := range loadedOpsByID {
		if so.op.OpType == crdt.OpTicketDelete {
			deletedTickets[so.op.TicketID] = true
		}
	}
	for _, op := range ops {
		if op.OpType == crdt.OpTicketDelete {
			deletedTickets[op.TicketID] = true
		}
	}
	if len(deletedTickets) > 0 {
		var expandedPeers []string
		checkRelOp := func(op crdt.Operation) {
			if op.OpType != crdt.OpBlockingSet && op.OpType != crdt.OpRelatedSet {
				return
			}
			a, b := op.Endpoints[0], op.Endpoints[1]
			if deletedTickets[a] && !affectedSet[b] {
				affectedSet[b] = true
				expandedPeers = append(expandedPeers, b)
			}
			if deletedTickets[b] && !affectedSet[a] {
				affectedSet[a] = true
				expandedPeers = append(expandedPeers, a)
			}
		}
		for _, so := range loadedOpsByID {
			checkRelOp(so.op)
		}
		for _, op := range ops {
			checkRelOp(op)
		}
		if len(expandedPeers) > 0 {
			slices.Sort(expandedPeers)
			if err := tx.loadNeighborhoodOps(expandedPeers, loadedOpsByID, opBucketsToVerify); err != nil {
				return err
			}
		}
	}

	// 3. Determine next seq from the tail of operations and include its bucket in verification.
	nextSeq, err := tx.nextOperationSeq(opBucketsToVerify)
	if err != nil {
		return err
	}

	// Verify all touched operations buckets BEFORE mutating anything, and any row that already
	// holds an incoming operation's primary key.
	incomingIDs := make([]string, 0, len(incomingByID))
	for opID := range incomingByID {
		incomingIDs = append(incomingIDs, opID)
	}
	if err := tx.readRowsByKey("operations", incomingIDs, opBucketsToVerify, nil); err != nil {
		return err
	}
	if err := verifyBucketsAndTable(tx.conn, tx.key, "operations", opBucketsToVerify); err != nil {
		return err
	}

	// Sort loaded operations by seq and assemble combined neighborhood slice + lookup map.
	existingSeqOps := make([]sequencedOp, 0, len(loadedOpsByID))
	for _, so := range loadedOpsByID {
		existingSeqOps = append(existingSeqOps, so)
	}
	slices.SortFunc(existingSeqOps, func(a, b sequencedOp) int {
		return cmp.Compare(a.seq, b.seq)
	})

	neighborhoodOps := make([]crdt.Operation, 0, len(existingSeqOps)+len(ops))
	opsByID := make(map[string]crdt.Operation, len(existingSeqOps)+len(ops))
	for _, so := range existingSeqOps {
		neighborhoodOps = append(neighborhoodOps, so.op)
		opsByID[so.op.OpID] = so.op
	}
	for _, op := range ops {
		neighborhoodOps = append(neighborhoodOps, op)
		opsByID[op.OpID] = op
	}

	affectedIDs := sortedSetKeys(affectedSet)

	// 4. Reduce the neighborhood, including the incoming operations.
	ticketVerifyBuckets := make(map[int]bool, len(affectedIDs))
	for _, tid := range affectedIDs {
		ticketVerifyBuckets[bucketOf(tid)] = true
	}
	peerStubs, err := tx.externalPeerStubs(neighborhoodOps, affectedSet, ticketVerifyBuckets)
	if err != nil {
		return err
	}
	reduced := crdt.Reduce(slices.Concat(neighborhoodOps, peerStubs))

	// 5. Load existing materialized rows for affectedIDs.
	labelVerifyBuckets := make(map[int]bool)
	commentVerifyBuckets := make(map[int]bool)
	relVerifyBuckets := make(map[int]bool)
	oldTickets, err := tx.loadExistingTickets(affectedIDs, ticketVerifyBuckets)
	if err != nil {
		return err
	}
	oldLabels, err := tx.loadExistingLabels(affectedIDs, labelVerifyBuckets)
	if err != nil {
		return err
	}
	oldComments, err := tx.loadExistingComments(affectedIDs, commentVerifyBuckets)
	if err != nil {
		return err
	}
	oldRels, err := tx.loadExistingRelationships(affectedIDs, relVerifyBuckets)
	if err != nil {
		return err
	}

	// 6. Compute desired materialized rows for affectedIDs and incident relationships.
	desired, err := buildMaterializedRows(tx.key, reduced, func(ticketID string) bool { return affectedSet[ticketID] })
	if err != nil {
		return err
	}
	newTickets, newLabels, newComments, newRels := desired.tickets, desired.labels, desired.comments, desired.relationships

	// 7. Compute minimal diffs, tally deltas, and buckets to verify BEFORE mutating any table.
	ticketMutatedBuckets := make(map[int]bool)
	var ticketsToDelete []string
	var ticketsToUpdate []desiredTicketRow
	var ticketsToInsert []desiredTicketRow

	for _, tid := range affectedIDs {
		oldT, hadOld := oldTickets[tid]
		newT, hasNew := newTickets[tid]
		switch {
		case hadOld && !hasNew:
			ticketsToDelete = append(ticketsToDelete, tid)
			ticketMutatedBuckets[bucketOf(tid)] = true
		case !hadOld && hasNew:
			ticketsToInsert = append(ticketsToInsert, newT)
			ticketMutatedBuckets[newT.bucketID] = true
		case hadOld && hasNew && !bytes.Equal(oldT.rowMAC, newT.rowMAC):
			ticketsToUpdate = append(ticketsToUpdate, newT)
			ticketMutatedBuckets[newT.bucketID] = true
		}
	}

	labelMutatedBuckets := make(map[int]bool)
	var labelsToDelete []string
	var labelsToUpsert []desiredLabelRow
	var insertedLabelPKs []string
	for pk, oldMAC := range oldLabels {
		newL, hasNew := newLabels[pk]
		if !hasNew {
			labelsToDelete = append(labelsToDelete, pk)
			labelMutatedBuckets[bucketOf(pk)] = true
		} else if !bytes.Equal(oldMAC, newL.rowMAC) {
			labelsToUpsert = append(labelsToUpsert, newL)
			labelMutatedBuckets[newL.bucketID] = true
		}
	}
	for pk, newL := range newLabels {
		if _, hadOld := oldLabels[pk]; !hadOld {
			labelsToUpsert = append(labelsToUpsert, newL)
			insertedLabelPKs = append(insertedLabelPKs, pk)
			labelMutatedBuckets[newL.bucketID] = true
		}
	}

	commentMutatedBuckets := make(map[int]bool)
	var commentsToDelete []string
	var commentsToUpdate []desiredCommentRow
	var commentsToInsert []desiredCommentRow
	var insertedCommentIDs []string
	for cid, oldC := range oldComments {
		newC, hasNew := newComments[cid]
		if !hasNew {
			commentsToDelete = append(commentsToDelete, cid)
			commentMutatedBuckets[bucketOf(cid)] = true
		} else if !bytes.Equal(oldC.rowMAC, newC.rowMAC) {
			commentsToUpdate = append(commentsToUpdate, newC)
			commentMutatedBuckets[newC.bucketID] = true
		}
	}
	for cid, newC := range newComments {
		if _, hadOld := oldComments[cid]; !hadOld {
			commentsToInsert = append(commentsToInsert, newC)
			insertedCommentIDs = append(insertedCommentIDs, cid)
			commentMutatedBuckets[newC.bucketID] = true
		}
	}

	relMutatedBuckets := make(map[int]bool)
	var relsToDelete []string
	var relsToUpsert []desiredRelRow
	var insertedRelPKs []string
	for pk, oldMAC := range oldRels {
		newR, hasNew := newRels[pk]
		if !hasNew {
			relsToDelete = append(relsToDelete, pk)
			relMutatedBuckets[bucketOf(pk)] = true
		} else if !bytes.Equal(oldMAC, newR.rowMAC) {
			relsToUpsert = append(relsToUpsert, newR)
			relMutatedBuckets[newR.bucketID] = true
		}
	}
	for pk, newR := range newRels {
		if _, hadOld := oldRels[pk]; !hadOld {
			relsToUpsert = append(relsToUpsert, newR)
			insertedRelPKs = append(insertedRelPKs, pk)
			relMutatedBuckets[newR.bucketID] = true
		}
	}

	// A row to insert was not found by its ticket. Check its primary key too, so that a forged
	// row holding that key under another ticket is reported instead of overwritten.
	if err := tx.readRowsByKey("ticket_labels", insertedLabelPKs, labelVerifyBuckets, nil); err != nil {
		return err
	}
	if err := tx.readRowsByKey("ticket_comments", insertedCommentIDs, commentVerifyBuckets, nil); err != nil {
		return err
	}
	if err := tx.readRowsByKey("ticket_relationships", insertedRelPKs, relVerifyBuckets, nil); err != nil {
		return err
	}

	// Seed historical neighborhood PK buckets from existingSeqOps so out-of-band deletions or
	// ticket_id moves on comments, labels, or relationships belonging to affected tickets are caught
	// before computing tally deltas or mutating materialized rows.
	for _, so := range existingSeqOps {
		switch so.op.OpType {
		case crdt.OpCommentAdd:
			if affectedSet[so.op.TicketID] && so.op.Payload.CommentID != "" {
				commentVerifyBuckets[bucketOf(so.op.Payload.CommentID)] = true
			}
		case crdt.OpLabelSet, crdt.OpLabelRemove:
			if affectedSet[so.op.TicketID] && so.op.Payload.LabelKey != "" {
				pk := so.op.TicketID + "\x00" + crdt.ASCIILower(so.op.Payload.LabelKey)
				labelVerifyBuckets[bucketOf(pk)] = true
			}
		case crdt.OpBlockingSet, crdt.OpRelatedSet:
			if affectedSet[so.op.Endpoints[0]] || affectedSet[so.op.Endpoints[1]] {
				if pk, storesRow := relationshipRowKey(so.op); storesRow {
					relVerifyBuckets[bucketOf(pk)] = true
				}
			}
		case crdt.OpTicketCreate, crdt.OpFieldUpdate, crdt.OpStateSet, crdt.OpTicketDelete, crdt.OpBranchDismiss:
			// Ticket and dismissal ops do not materialize rows into comment, label, or relationship tables.
		}
	}

	// Tally deltas per canonical state.
	oldCmtCountByTicket := make(map[string]int64, len(affectedIDs))
	for _, oldC := range oldComments {
		oldCmtCountByTicket[oldC.ticketID]++
	}
	deltaTickets := make(map[string]int64, 3)
	deltaComments := make(map[string]int64, 3)
	for _, tid := range affectedIDs {
		oldT, hadOld := oldTickets[tid]
		mt := reduced.Tickets[tid]
		oldCmtCnt := oldCmtCountByTicket[tid]
		switch {
		case hadOld && mt == nil:
			deltaTickets[oldT.state]--
			deltaComments[oldT.state] -= oldCmtCnt
		case !hadOld && mt != nil:
			st := string(mt.State)
			deltaTickets[st]++
			deltaComments[st] += int64(len(mt.Comments))
		case hadOld && mt != nil:
			newState := string(mt.State)
			newCmtCnt := int64(len(mt.Comments))
			if oldT.state != newState {
				deltaTickets[oldT.state]--
				deltaTickets[newState]++
				deltaComments[oldT.state] -= oldCmtCnt
				deltaComments[newState] += newCmtCnt
			} else if oldCmtCnt != newCmtCnt {
				deltaComments[newState] += newCmtCnt - oldCmtCnt
			}
		}
	}

	var changedTallyStates []string
	for _, st := range []string{string(crdt.StateOpen), string(crdt.StateDeferred), string(crdt.StateClosed)} {
		if deltaTickets[st] != 0 || deltaComments[st] != 0 {
			changedTallyStates = append(changedTallyStates, st)
		}
	}
	tallyVerifyBuckets := make(map[int]bool, len(changedTallyStates))
	oldTallies := make(map[string]tallyRow, len(changedTallyStates))
	if err := tx.readRowsByKey("workspace_tallies", changedTallyStates, tallyVerifyBuckets, func(row authenticatedRow) error {
		oldTallies[row.pk] = tallyRow{state: row.pk, ticketCount: row.ColumnInt64(2), commentCount: row.ColumnInt64(3)}
		return nil
	}); err != nil {
		return err
	}

	// 8. Verify every touched bucket across all tables BEFORE executing any write.
	if len(ticketVerifyBuckets) > 0 {
		if err := verifyBucketsAndTable(tx.conn, tx.key, "tickets", ticketVerifyBuckets); err != nil {
			return err
		}
	}
	if len(labelVerifyBuckets) > 0 {
		if err := verifyBucketsAndTable(tx.conn, tx.key, "ticket_labels", labelVerifyBuckets); err != nil {
			return err
		}
	}
	if len(commentVerifyBuckets) > 0 {
		if err := verifyBucketsAndTable(tx.conn, tx.key, "ticket_comments", commentVerifyBuckets); err != nil {
			return err
		}
	}
	if len(relVerifyBuckets) > 0 {
		if err := verifyBucketsAndTable(tx.conn, tx.key, "ticket_relationships", relVerifyBuckets); err != nil {
			return err
		}
	}
	if len(tallyVerifyBuckets) > 0 {
		if err := verifyBucketsAndTable(tx.conn, tx.key, "workspace_tallies", tallyVerifyBuckets); err != nil {
			return err
		}
	}

	// The stored rows must be exactly what the existing operations reduce to. Otherwise an
	// operation or a row was changed outside the program, and writing the new reduction would
	// give the wrong state valid MACs.
	stored := storedRows{tickets: oldTickets, labels: oldLabels, comments: oldComments, relationships: oldRels}
	existingOps := neighborhoodOps[:len(existingSeqOps)]
	if err := requireRowsMatchOperations(tx.key, stored, slices.Concat(existingOps, peerStubs), affectedSet); err != nil {
		return err
	}

	// 9. Apply minimal writes and recompute ONLY mutated buckets.
	seq := nextSeq
	for _, op := range ops {
		blob, err := json.Marshal(op)
		if err != nil {
			return err
		}
		bid := bucketOf(op.OpID)
		ticketA, ticketB := opTargetTickets(op, opsByID)
		mac := computeRowMAC(tx.key, "operations", []colVal{
			textCol(op.OpID),
			intCol(int64(bid)),
			intCol(seq),
			textCol(ticketA),
			nullableTextCol(ticketB),
			blobCol(blob),
		})
		var ticketBArg any
		if ticketB != nil {
			ticketBArg = *ticketB
		}
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO operations(op_id, bucket_id, seq, ticket_a, ticket_b, op_blob, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{op.OpID, bid, seq, ticketA, ticketBArg, blob, mac}}); err != nil {
			return err
		}
		seq++
	}
	if err := recomputeTableIntegrity(tx.conn, tx.key, "operations", newOpBuckets); err != nil {
		return err
	}

	// tickets + tickets_fts
	for _, tid := range ticketsToDelete {
		oldT := oldTickets[tid]
		if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM tickets_fts WHERE rowid = ?;`, &sqlitex.ExecOptions{Args: []any{oldT.rowID}}); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM tickets WHERE ticket_id = ?;`, &sqlitex.ExecOptions{Args: []any{tid}}); err != nil {
			return err
		}
	}
	for _, nt := range ticketsToUpdate {
		oldT := oldTickets[nt.ticketID]
		var parentArg any
		if nt.parent != nil {
			parentArg = *nt.parent
		}
		if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM tickets_fts WHERE rowid = ?;`, &sqlitex.ExecOptions{Args: []any{oldT.rowID}}); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(tx.conn,
			`UPDATE tickets SET bucket_id = ?, title = ?, description = ?, acceptance_criteria = ?, priority = ?, state = ?, author = ?, author_lower = ?, parent = ?, created_at_ms = ?, row_mac = ? WHERE ticket_id = ?;`,
			&sqlitex.ExecOptions{Args: []any{nt.bucketID, nt.title, nt.description, nt.acceptanceCriteria, nt.priority, nt.state, nt.author, nt.authorLower, parentArg, nt.createdAtMS, nt.rowMAC, nt.ticketID}}); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO tickets_fts(rowid, ticket_id, title, description, acceptance_criteria, author) VALUES (?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{oldT.rowID, nt.ticketID, nt.title, nt.description, nt.acceptanceCriteria, nt.author}}); err != nil {
			return err
		}
	}
	for _, nt := range ticketsToInsert {
		var parentArg any
		if nt.parent != nil {
			parentArg = *nt.parent
		}
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO tickets(ticket_id, bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, parent, created_at_ms, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{nt.ticketID, nt.bucketID, nt.title, nt.description, nt.acceptanceCriteria, nt.priority, nt.state, nt.author, nt.authorLower, parentArg, nt.createdAtMS, nt.rowMAC}}); err != nil {
			return err
		}
		newRowID := tx.conn.LastInsertRowID()
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT OR REPLACE INTO tickets_fts(rowid, ticket_id, title, description, acceptance_criteria, author) VALUES (?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{newRowID, nt.ticketID, nt.title, nt.description, nt.acceptanceCriteria, nt.author}}); err != nil {
			return err
		}
	}
	if len(ticketMutatedBuckets) > 0 {
		if err := recomputeTableIntegrity(tx.conn, tx.key, "tickets", ticketMutatedBuckets); err != nil {
			return err
		}
	}

	// ticket_labels
	for _, pk := range labelsToDelete {
		if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM ticket_labels WHERE pk = ?;`, &sqlitex.ExecOptions{Args: []any{pk}}); err != nil {
			return err
		}
	}
	for _, nl := range labelsToUpsert {
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO ticket_labels(pk, bucket_id, ticket_id, key_lower, key, value, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(pk) DO UPDATE SET bucket_id=excluded.bucket_id, ticket_id=excluded.ticket_id, key_lower=excluded.key_lower, key=excluded.key, value=excluded.value, row_mac=excluded.row_mac;`,
			&sqlitex.ExecOptions{Args: []any{nl.pk, nl.bucketID, nl.ticketID, nl.keyLower, nl.key, nl.value, nl.rowMAC}}); err != nil {
			return err
		}
	}
	if len(labelMutatedBuckets) > 0 {
		if err := recomputeTableIntegrity(tx.conn, tx.key, "ticket_labels", labelMutatedBuckets); err != nil {
			return err
		}
	}

	// ticket_comments + comments_fts
	for _, cid := range commentsToDelete {
		oldC := oldComments[cid]
		if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM comments_fts WHERE rowid = ?;`, &sqlitex.ExecOptions{Args: []any{oldC.rowID}}); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM ticket_comments WHERE comment_id = ?;`, &sqlitex.ExecOptions{Args: []any{cid}}); err != nil {
			return err
		}
	}
	for _, nc := range commentsToUpdate {
		oldC := oldComments[nc.commentID]
		if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM comments_fts WHERE rowid = ?;`, &sqlitex.ExecOptions{Args: []any{oldC.rowID}}); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(tx.conn,
			`UPDATE ticket_comments SET bucket_id = ?, ticket_id = ?, ord = ?, author = ?, author_lower = ?, body = ?, created_at_ms = ?, possibly_diverged_slots_json = ?, row_mac = ? WHERE comment_id = ?;`,
			&sqlitex.ExecOptions{Args: []any{nc.bucketID, nc.ticketID, nc.ord, nc.author, nc.authorLow, nc.body, nc.createdMS, nc.divJSON, nc.rowMAC, nc.commentID}}); err != nil {
			return err
		}
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO comments_fts(rowid, comment_id, ticket_id, author, body) VALUES (?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{oldC.rowID, nc.commentID, nc.ticketID, nc.author, nc.body}}); err != nil {
			return err
		}
	}
	for _, nc := range commentsToInsert {
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO ticket_comments(comment_id, bucket_id, ticket_id, ord, author, author_lower, body, created_at_ms, possibly_diverged_slots_json, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{nc.commentID, nc.bucketID, nc.ticketID, nc.ord, nc.author, nc.authorLow, nc.body, nc.createdMS, nc.divJSON, nc.rowMAC}}); err != nil {
			return err
		}
		newRowID := tx.conn.LastInsertRowID()
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT OR REPLACE INTO comments_fts(rowid, comment_id, ticket_id, author, body) VALUES (?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{newRowID, nc.commentID, nc.ticketID, nc.author, nc.body}}); err != nil {
			return err
		}
	}
	if len(commentMutatedBuckets) > 0 {
		if err := recomputeTableIntegrity(tx.conn, tx.key, "ticket_comments", commentMutatedBuckets); err != nil {
			return err
		}
	}

	// ticket_relationships
	for _, pk := range relsToDelete {
		if err := sqlitex.ExecuteTransient(tx.conn, `DELETE FROM ticket_relationships WHERE pk = ?;`, &sqlitex.ExecOptions{Args: []any{pk}}); err != nil {
			return err
		}
	}
	for _, nr := range relsToUpsert {
		if err := sqlitex.ExecuteTransient(tx.conn,
			`INSERT INTO ticket_relationships(pk, bucket_id, kind, a_id, b_id, value, row_mac) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(pk) DO UPDATE SET bucket_id=excluded.bucket_id, kind=excluded.kind, a_id=excluded.a_id, b_id=excluded.b_id, value=excluded.value, row_mac=excluded.row_mac;`,
			&sqlitex.ExecOptions{Args: []any{nr.pk, nr.bucketID, nr.kind, nr.aID, nr.bID, nr.value, nr.rowMAC}}); err != nil {
			return err
		}
	}
	if len(relMutatedBuckets) > 0 {
		if err := recomputeTableIntegrity(tx.conn, tx.key, "ticket_relationships", relMutatedBuckets); err != nil {
			return err
		}
	}

	// workspace_tallies incremental updates
	if len(changedTallyStates) > 0 {
		for _, st := range changedTallyStates {
			newT := oldTallies[st].ticketCount + deltaTickets[st]
			newC := oldTallies[st].commentCount + deltaComments[st]
			bid := bucketOf(st)
			mac := computeRowMAC(tx.key, "workspace_tallies", []colVal{
				textCol(st), intCol(int64(bid)), intCol(newT), intCol(newC),
			})
			if err := sqlitex.ExecuteTransient(tx.conn,
				`UPDATE workspace_tallies SET ticket_count = ?, comment_count = ?, row_mac = ? WHERE state = ?;`,
				&sqlitex.ExecOptions{Args: []any{newT, newC, mac, st}}); err != nil {
				return err
			}
		}
		if err := recomputeTableIntegrity(tx.conn, tx.key, "workspace_tallies", tallyVerifyBuckets); err != nil {
			return err
		}
	}

	return tx.updateMetaHLCAndReplica(tx.info.ReplicaID, newHLC)
}

type sequencedOp struct {
	seq int64
	op  crdt.Operation
}

// nextOperationSeq returns the seq of the next operation to append. Operations are numbered
// from 0 without gaps, so it fails with StorageWorkspaceTampered if one was deleted from
// anywhere but the end of the log, whichever ticket it belongs to. The row count is not
// authenticated, so an added row can hide a gap until its bucket is verified. It adds the
// newest operation's bucket to buckets, which the caller must verify.
func (tx *sqliteTx) nextOperationSeq(buckets map[int]bool) (int64, error) {
	nextSeq := int64(0)
	if err := tx.readRows(rowQuery{table: "operations", clauses: `ORDER BY o.seq DESC LIMIT 1`}, buckets, func(row authenticatedRow) error {
		nextSeq = row.ColumnInt64(2) + 1
		return nil
	}); err != nil {
		return 0, err
	}
	rowCount := int64(0)
	if err := sqlitex.ExecuteTransient(tx.conn, `SELECT count(*) FROM operations;`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			rowCount = stmt.ColumnInt64(0)
			return nil
		},
	}); err != nil {
		return 0, err
	}
	if rowCount != nextSeq {
		return 0, &core.StorageError{
			Kind:    core.StorageWorkspaceTampered,
			Message: fmt.Sprintf("table operations holds %d row(s) where its sequence requires %d", rowCount, nextSeq),
		}
	}
	return nextSeq, nil
}

func (tx *sqliteTx) lookupOpTargets(opID string, buckets map[int]bool) (string, *string, bool, error) {
	var ta string
	var tb *string
	found := false
	err := tx.readRowsByKey("operations", []string{opID}, buckets, func(row authenticatedRow) error {
		found = true
		ta = row.ColumnText(3)
		if row.ColumnType(4) != sqlite.TypeNull {
			tb = new(row.ColumnText(4))
		}
		return nil
	})
	return ta, tb, found, err
}

func (tx *sqliteTx) loadNeighborhoodOps(ticketIDs []string, out map[string]sequencedOp, buckets map[int]bool) error {
	for start := 0; start < len(ticketIDs); start += ticketQueryChunkLen {
		end := min(start+ticketQueryChunkLen, len(ticketIDs))
		chunk := ticketIDs[start:end]
		ph := placeholders(len(chunk))
		chunkArgs := stringSliceArgs(chunk)
		if err := tx.readRows(rowQuery{
			table:   "operations",
			clauses: fmt.Sprintf(`WHERE o.ticket_a IN (%s) OR o.ticket_b IN (%s) ORDER BY o.seq ASC`, ph, ph),
			args:    slices.Concat(chunkArgs, chunkArgs),
		}, buckets, func(row authenticatedRow) error {
			if _, exists := out[row.pk]; exists {
				return nil
			}
			blob := make([]byte, row.ColumnLen(5))
			row.ColumnBytes(5, blob)
			var op crdt.Operation
			if err := json.Unmarshal(blob, &op); err != nil {
				return &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "decode operation blob", Cause: err}
			}
			out[row.pk] = sequencedOp{seq: row.ColumnInt64(2), op: op}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (tx *sqliteTx) loadExistingTickets(ticketIDs []string, buckets map[int]bool) (map[string]existingTicketRow, error) {
	out := make(map[string]existingTicketRow, len(ticketIDs))
	for start := 0; start < len(ticketIDs); start += bucketQueryChunkLen {
		end := min(start+bucketQueryChunkLen, len(ticketIDs))
		chunk := ticketIDs[start:end]
		if err := tx.readRows(rowQuery{
			table:        "tickets",
			clauses:      fmt.Sprintf(`WHERE t.ticket_id IN (%s)`, placeholders(len(chunk))),
			args:         stringSliceArgs(chunk),
			extraColumns: `t.rowid`,
		}, buckets, func(row authenticatedRow) error {
			out[row.pk] = existingTicketRow{
				rowID:  row.ColumnInt64(row.firstExtraCol),
				state:  row.ColumnText(6),
				rowMAC: row.mac,
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// loadExistingLabels returns the row MAC of each label on ticketIDs, keyed by primary key.
func (tx *sqliteTx) loadExistingLabels(ticketIDs []string, buckets map[int]bool) (map[string][]byte, error) {
	out := make(map[string][]byte)
	for start := 0; start < len(ticketIDs); start += bucketQueryChunkLen {
		end := min(start+bucketQueryChunkLen, len(ticketIDs))
		chunk := ticketIDs[start:end]
		if err := tx.readRows(rowQuery{
			table:   "ticket_labels",
			clauses: fmt.Sprintf(`WHERE l.ticket_id IN (%s)`, placeholders(len(chunk))),
			args:    stringSliceArgs(chunk),
		}, buckets, func(row authenticatedRow) error {
			out[row.pk] = row.mac
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (tx *sqliteTx) loadExistingComments(ticketIDs []string, buckets map[int]bool) (map[string]existingCommentRow, error) {
	out := make(map[string]existingCommentRow)
	for start := 0; start < len(ticketIDs); start += bucketQueryChunkLen {
		end := min(start+bucketQueryChunkLen, len(ticketIDs))
		chunk := ticketIDs[start:end]
		if err := tx.readRows(rowQuery{
			table:        "ticket_comments",
			clauses:      fmt.Sprintf(`WHERE c.ticket_id IN (%s)`, placeholders(len(chunk))),
			args:         stringSliceArgs(chunk),
			extraColumns: `c.rowid`,
		}, buckets, func(row authenticatedRow) error {
			out[row.pk] = existingCommentRow{
				rowID:    row.ColumnInt64(row.firstExtraCol),
				ticketID: row.ColumnText(2),
				rowMAC:   row.mac,
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// loadExistingRelationships returns the row MAC of each relationship that touches
// ticketIDs, keyed by primary key.
func (tx *sqliteTx) loadExistingRelationships(ticketIDs []string, buckets map[int]bool) (map[string][]byte, error) {
	out := make(map[string][]byte)
	for start := 0; start < len(ticketIDs); start += ticketQueryChunkLen {
		end := min(start+ticketQueryChunkLen, len(ticketIDs))
		chunk := ticketIDs[start:end]
		ph := placeholders(len(chunk))
		chunkArgs := stringSliceArgs(chunk)
		if err := tx.readRows(rowQuery{
			table:   "ticket_relationships",
			clauses: fmt.Sprintf(`WHERE r.a_id IN (%s) OR r.b_id IN (%s)`, ph, ph),
			args:    slices.Concat(chunkArgs, chunkArgs),
		}, buckets, func(row authenticatedRow) error {
			out[row.pk] = row.mac
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func sortedSetKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func stringSliceArgs(ss []string) []any {
	args := make([]any, len(ss))
	for i, s := range ss {
		args[i] = s
	}
	return args
}
