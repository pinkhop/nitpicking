import Nitpicking.BundleV1.Stamp
import Nitpicking.BundleV1.Slot
import Nitpicking.BundleV1.Validation
import Nitpicking.BundleV1.Reduce

/-!
Mathematical properties and full `NPB1-REDUCE-007` convergence of `bundle-format/v1`
Causal Tree reduction across all 10 `op_type` variants:
- tombstone monotonicity (`NPB1-REDUCE-001`),
- irreversible `"closed"` precedence, closure monotonicity, state-alternative suppression,
  and HLC-tie determinism for earliest `state_set("closed")` (`NPB1-REDUCE-003`, `NPB1-REDUCE-008`),
- ASCII label-key case-folding preserving winning original key casing (`NPB1-REDUCE-004`),
- symmetric endpoint deletion suppression and raw relationship-set retention for both
  `blocking` and `related_to` slots (`NPB1-REDUCE-005`, `NPB1-REDUCE-008`),
- grow-only comment tie-breaking and ticket-perspective audit history (`NPB1-REDUCE-006`), and
- full mathematical convergence (`NPB1-REDUCE-007`: membership invariance, permutation invariance,
  commutativity, associativity, and idempotence over valid deduplicated unions).
-/

namespace Nitpicking.BundleV1

private theorem filterMap_congr {α β : Type} {xs : List α} {f g : α → Option β}
    (h : ∀ x ∈ xs, f x = g x) : xs.filterMap f = xs.filterMap g := by
  induction xs with
  | nil => rfl
  | cons x rest ih =>
    simp only [List.filterMap_cons, h x (List.Mem.head rest)]
    cases g x <;> simp [ih (fun y hy => h y (List.Mem.tail x hy))]

/-! ### Tombstone Monotonicity (`NPB1-REDUCE-001`) -/

/-- Tombstones are monotonic under adding operations (`NPB1-REDUCE-001`). -/
theorem isDeletedTicket_mono {ops ops' : List Operation} (hSub : ∀ op ∈ ops, op ∈ ops')
    {tid : String} (hDel : isDeletedTicket ops tid = true) :
    isDeletedTicket ops' tid = true := by
  rcases isDeletedTicket_eq_true_iff.mp hDel with ⟨op, hOp, hIsDel⟩
  exact isDeletedTicket_eq_true_iff.mpr ⟨op, hSub op hOp, hIsDel⟩

/-- Tombstones persist from the left operand of a valid deduplicated union (`NPB1-REDUCE-001`). -/
theorem isDeletedTicket_dedupBundleUnion_left {xs ys : List Operation}
    (hNoConf : NoConflictingBundleOpId (xs ++ ys)) {tid : String}
    (hDel : isDeletedTicket xs tid = true) :
    isDeletedTicket (dedupBundleUnion xs ys) tid = true :=
  isDeletedTicket_mono (fun _ hOp => (mem_dedupBundleUnion_iff hNoConf).mpr (Or.inl hOp)) hDel

/-- Tombstones persist from the right operand of a valid deduplicated union (`NPB1-REDUCE-001`). -/
theorem isDeletedTicket_dedupBundleUnion_right {xs ys : List Operation}
    (hNoConf : NoConflictingBundleOpId (xs ++ ys)) {tid : String}
    (hDel : isDeletedTicket ys tid = true) :
    isDeletedTicket (dedupBundleUnion xs ys) tid = true :=
  isDeletedTicket_mono (fun _ hOp => (mem_dedupBundleUnion_iff hNoConf).mpr (Or.inr hOp)) hDel

/-- A deleted ticket never appears in `reduceTicket` or `(reduceOps ops).tickets`. -/
theorem deletedTicket_not_materialized {ops : List Operation} {tid : String}
    (hDel : isDeletedTicket ops tid = true) :
    reduceTicket ops tid = none ∧
      tid ∈ (reduceOps ops).deletedTicketIds ∧
      ∀ mt ∈ (reduceOps ops).tickets, mt.ticketId ≠ tid := by
  have hNone : reduceTicket ops tid = none := by
    unfold reduceTicket
    simp [hDel]
  refine ⟨hNone, mem_deletedTicketIds_iff.mpr hDel, ?_⟩
  intro mt hMt hEq
  unfold reduceOps at hMt
  rcases List.mem_filterMap.mp hMt with ⟨tid', hTid', hRed⟩
  have hTidEq : mt.ticketId = tid' := by
    unfold reduceTicket at hRed
    split at hRed
    · cases hRed
    · cases hCreate : findTicketCreate ops tid' with
      | none => simp [hCreate] at hRed
      | some tc =>
        simp only [hCreate] at hRed
        cases hPay : tc.payload <;> simp [hPay] at hRed
        rw [← hRed]
  rw [hTidEq] at hEq
  subst hEq
  rw [hNone] at hRed
  cases hRed

/-- Tombstone irreversibility across deduplicated merge unions (`NPB1-REDUCE-001`). -/
theorem tombstone_irreversible_under_merge {xs ys : List Operation}
    (hNoConf : NoConflictingBundleOpId (xs ++ ys)) {tid : String}
    (hDel : isDeletedTicket xs tid = true) :
    reduceTicket (dedupBundleUnion xs ys) tid = none ∧
      tid ∈ (reduceOps (dedupBundleUnion xs ys)).deletedTicketIds ∧
      ∀ mt ∈ (reduceOps (dedupBundleUnion xs ys)).tickets, mt.ticketId ≠ tid :=
  deletedTicket_not_materialized (isDeletedTicket_dedupBundleUnion_left hNoConf hDel)


/-! ### Irreversible `"closed"` Precedence, Alternative Suppression & HLC-Tie Determinism (`NPB1-REDUCE-003`, `NPB1-REDUCE-008`) -/

/-- Ticket closure is monotonic under adding operations (`NPB1-REDUCE-003`). -/
theorem isClosedTicket_mono {ops ops' : List Operation} (hSub : ∀ op ∈ ops, op ∈ ops')
    {tid : String} (hClosed : isClosedTicket ops tid = true) :
    isClosedTicket ops' tid = true := by
  rcases isClosedTicket_eq_true_iff.mp hClosed with ⟨op, hOp, hClose⟩
  exact isClosedTicket_eq_true_iff.mpr ⟨op, hSub op hOp, hClose⟩

/-- Ticket closure persists from the left operand of a valid deduplicated union (`NPB1-REDUCE-003`). -/
theorem isClosedTicket_dedupBundleUnion_left {xs ys : List Operation}
    (hNoConf : NoConflictingBundleOpId (xs ++ ys)) {tid : String}
    (hClosed : isClosedTicket xs tid = true) :
    isClosedTicket (dedupBundleUnion xs ys) tid = true :=
  isClosedTicket_mono (fun _ hOp => (mem_dedupBundleUnion_iff hNoConf).mpr (Or.inl hOp)) hClosed

/-- Ticket closure persists from the right operand of a valid deduplicated union (`NPB1-REDUCE-003`). -/
theorem isClosedTicket_dedupBundleUnion_right {xs ys : List Operation}
    (hNoConf : NoConflictingBundleOpId (xs ++ ys)) {tid : String}
    (hClosed : isClosedTicket ys tid = true) :
    isClosedTicket (dedupBundleUnion xs ys) tid = true :=
  isClosedTicket_mono (fun _ hOp => (mem_dedupBundleUnion_iff hNoConf).mpr (Or.inr hOp)) hClosed

/--
Irreversible `"closed"` precedence and state-alternative suppression (`NPB1-REDUCE-003`,
`NPB1-REDUCE-008` item 3): if any `state_set("closed")` exists for `tid` anywhere in `ops`,
the reduced state is `.closed` and state alternatives are `[]`.
-/
theorem closed_precedence_and_suppresses_alternatives {ops : List Operation}
    {tid createOpId : String} {initState : TicketState}
    (hClose : ∃ op ∈ ops, op.isStateCloseFor tid = true) :
    reduceTicketState ops tid createOpId initState = .closed ∧
      (reduceStateSlot ops tid createOpId).alternatives = [] := by
  have hClosed : isClosedTicket ops tid = true := isClosedTicket_eq_true_iff.mpr hClose
  constructor
  · unfold reduceTicketState
    simp [hClosed]
  · unfold reduceStateSlot
    simp [hClosed]

/-- Any materialized ticket with a `state_set("closed")` op has `state = .closed` and empty state alternatives. -/
theorem reduceTicket_closed_precedence {ops : List Operation} {tid : String}
    {mt : MaterializedTicket} (hRed : reduceTicket ops tid = some mt)
    (hClose : ∃ op ∈ ops, op.isStateCloseFor tid = true) :
    mt.state = .closed ∧ mt.stateSlot.alternatives = [] := by
  unfold reduceTicket at hRed
  split at hRed
  · cases hRed
  · cases hCreate : findTicketCreate ops tid with
    | none => simp [hCreate] at hRed
    | some tc =>
      simp only [hCreate] at hRed
      cases hPay : tc.payload <;> simp [hPay] at hRed
      subst hRed
      exact closed_precedence_and_suppresses_alternatives hClose

/-- `earliestCloseOp` selects a `state_set("closed")` op minimizing both `HLC` and 4-tuple stamp. -/
theorem earliestCloseOp_min_hlc {ops : List Operation} {tid : String} {c : Operation}
    (h : earliestCloseOp ops tid = some c) :
    c ∈ ops ∧ c.isStateCloseFor tid = true ∧
      ∀ op ∈ ops, op.isStateCloseFor tid = true → c.hlc ≤ op.hlc ∧ c.stamp ≤ op.stamp := by
  unfold earliestCloseOp closeOpsFor at h
  have hIn := List.mem_filter.mp (minOpByStamp_mem h)
  refine ⟨hIn.1, hIn.2, ?_⟩
  intro op hOp hClose
  have hOpIn : op ∈ ops.filter (fun o => o.isStateCloseFor tid) :=
    List.mem_filter.mpr ⟨hOp, hClose⟩
  have hStampLe : c.stamp ≤ op.stamp := minOpByStamp_le h op hOpIn
  exact ⟨hlc_le_of_stamp_le hStampLe, hStampLe⟩

/--
HLC-tie determinism for earliest `state_set("closed")`: any two minimal-HLC `state_set("closed")`
operations for `tid` share the exact same HLC, which equals `earliestCloseHlc ops tid`, and
`earliestCloseOp ops tid` breaks HLC ties deterministically by smallest 4-tuple stamp.
-/
theorem earliestCloseHlc_tie_deterministic {ops : List Operation} {tid : String}
    {c1 c2 : Operation}
    (h1Mem : c1 ∈ ops) (h1Close : c1.isStateCloseFor tid = true)
    (h1Min : ∀ op ∈ ops, op.isStateCloseFor tid = true → c1.hlc ≤ op.hlc)
    (h2Mem : c2 ∈ ops) (h2Close : c2.isStateCloseFor tid = true)
    (h2Min : ∀ op ∈ ops, op.isStateCloseFor tid = true → c2.hlc ≤ op.hlc) :
    c1.hlc = c2.hlc ∧ earliestCloseHlc ops tid = some c1.hlc := by
  have hEq : c1.hlc = c2.hlc := HLC.le_antisymm (h1Min c2 h2Mem h2Close) (h2Min c1 h1Mem h1Close)
  refine ⟨hEq, ?_⟩
  unfold earliestCloseHlc
  cases hEarliest : earliestCloseOp ops tid with
  | none =>
    have hClosed : isClosedTicket ops tid = true :=
      isClosedTicket_eq_true_iff.mpr ⟨c1, h1Mem, h1Close⟩
    unfold isClosedTicket at hClosed
    rw [hEarliest] at hClosed
    cases hClosed
  | some c =>
    rcases earliestCloseOp_min_hlc hEarliest with ⟨hcMem, hcClose, hcMin⟩
    have hcEq : c.hlc = c1.hlc :=
      HLC.le_antisymm (hcMin c1 h1Mem h1Close).1 (h1Min c hcMem hcClose)
    simp [hcEq]


/-! ### Labels — Winning Original Key Casing Preservation (`NPB1-REDUCE-004`) -/

/-- When a label slot's winning end is `label_set(origKey, val)`, exact `origKey` casing is preserved. -/
theorem reduceLabelForKey_preserves_winning_casing {ops : List Operation}
    {tid createOpId keyLower origKey val : String} {w : SlotOp LabelWrite}
    (hWin : (reduceLabelSlot ops tid createOpId keyLower).winningEnd = some w)
    (hSet : w.payload = .set origKey val) :
    reduceLabelForKey ops tid createOpId keyLower =
      some { keyLower := keyLower, key := origKey, value := val } := by
  unfold reduceLabelForKey
  rw [hWin]
  simp [hSet]

/-- When a label slot's winning end is `label_remove`, the label is absent. -/
theorem reduceLabelForKey_absent_of_remove {ops : List Operation}
    {tid createOpId keyLower origKey : String} {w : SlotOp LabelWrite}
    (hWin : (reduceLabelSlot ops tid createOpId keyLower).winningEnd = some w)
    (hRem : w.payload = .remove origKey) :
    reduceLabelForKey ops tid createOpId keyLower = none := by
  unfold reduceLabelForKey
  rw [hWin]
  simp [hRem]


/-! ### Symmetric Endpoint Deletion Suppression & Relationship-Set Retention (`NPB1-REDUCE-005`, `NPB1-REDUCE-008`) -/

/-- Endpoint deletion condition is symmetric in `{A, B}` regardless of canonical ordering. -/
theorem isEndpointDeleted_symm (ops : List Operation) (a b : String) :
    isEndpointDeleted ops ⟨a, b⟩ = isEndpointDeleted ops ⟨b, a⟩ := by
  unfold isEndpointDeleted
  exact Bool.or_comm _ _

/-- Deleting either endpoint of `{A, B}` suppresses `blocking` slot alternatives (`NPB1-REDUCE-008`). -/
theorem blockingSlot_alternatives_suppressed_of_deleted {ops : List Operation} {ep : Endpoints}
    (hDel : isDeletedTicket ops ep.ticketA = true ∨ isDeletedTicket ops ep.ticketB = true) :
    (reduceBlockingSlot ops ep).alternatives = [] := by
  have hEpDel : isEndpointDeleted ops ep = true := by
    unfold isEndpointDeleted
    rcases hDel with hA | hB
    · simp [hA]
    · simp [hB]
  unfold reduceBlockingSlot
  simp [hEpDel]

/-- Left-endpoint corollary: deleting `ep.ticketA` suppresses `blocking` alternatives. -/
theorem blockingSlot_alternatives_suppressed_of_deleted_left {ops : List Operation} {ep : Endpoints}
    (hDelA : isDeletedTicket ops ep.ticketA = true) :
    (reduceBlockingSlot ops ep).alternatives = [] :=
  blockingSlot_alternatives_suppressed_of_deleted (Or.inl hDelA)

/-- Right-endpoint corollary: deleting `ep.ticketB` suppresses `blocking` alternatives. -/
theorem blockingSlot_alternatives_suppressed_of_deleted_right {ops : List Operation} {ep : Endpoints}
    (hDelB : isDeletedTicket ops ep.ticketB = true) :
    (reduceBlockingSlot ops ep).alternatives = [] :=
  blockingSlot_alternatives_suppressed_of_deleted (Or.inr hDelB)

/-- Deleting either endpoint of `{A, B}` suppresses `related_to` slot alternatives (`NPB1-REDUCE-008`). -/
theorem relatedSlot_alternatives_suppressed_of_deleted {ops : List Operation} {ep : Endpoints}
    (hDel : isDeletedTicket ops ep.ticketA = true ∨ isDeletedTicket ops ep.ticketB = true) :
    (reduceRelatedSlot ops ep).alternatives = [] := by
  have hEpDel : isEndpointDeleted ops ep = true := by
    unfold isEndpointDeleted
    rcases hDel with hA | hB
    · simp [hA]
    · simp [hB]
  unfold reduceRelatedSlot
  simp [hEpDel]

/-- Left-endpoint corollary: deleting `ep.ticketA` suppresses `related_to` alternatives. -/
theorem relatedSlot_alternatives_suppressed_of_deleted_left {ops : List Operation} {ep : Endpoints}
    (hDelA : isDeletedTicket ops ep.ticketA = true) :
    (reduceRelatedSlot ops ep).alternatives = [] :=
  relatedSlot_alternatives_suppressed_of_deleted (Or.inl hDelA)

/-- Right-endpoint corollary: deleting `ep.ticketB` suppresses `related_to` alternatives. -/
theorem relatedSlot_alternatives_suppressed_of_deleted_right {ops : List Operation} {ep : Endpoints}
    (hDelB : isDeletedTicket ops ep.ticketB = true) :
    (reduceRelatedSlot ops ep).alternatives = [] :=
  relatedSlot_alternatives_suppressed_of_deleted (Or.inr hDelB)

/-- Active `blocked_by` projection omits any edge where either endpoint is deleted (`NPB1-REDUCE-005`). -/
theorem activeBlockedBy_omits_deleted_endpoint {ops : List Operation} {a b : String}
    (hDel : isDeletedTicket ops a = true ∨ isDeletedTicket ops b = true) :
    (a, b) ∉ activeBlockedBy ops ∧ (b, a) ∉ activeBlockedBy ops := by
  unfold activeBlockedBy
  constructor
  · intro hMem
    have hCond := (List.mem_filter.mp hMem).2
    rcases hDel with hA | hB
    · simp [hA] at hCond
    · simp [hB] at hCond
  · intro hMem
    have hCond := (List.mem_filter.mp hMem).2
    rcases hDel with hA | hB
    · simp [hA] at hCond
    · simp [hB] at hCond

/-- Active `related_to` projection omits any pair where either endpoint is deleted (`NPB1-REDUCE-005`). -/
theorem activeRelated_omits_deleted_endpoint {ops : List Operation} {ep : Endpoints}
    (hDel : isDeletedTicket ops ep.ticketA = true ∨ isDeletedTicket ops ep.ticketB = true) :
    ep ∉ activeRelated ops := by
  unfold activeRelated isEndpointDeleted
  intro hMem
  have hCond := (List.mem_filter.mp hMem).2
  rcases hDel with hA | hB
  · simp [hA] at hCond
  · simp [hB] at hCond

/-- Per-ticket active relationship projections (`blockedBy`, `blocks`, `relatedTo`) omit deleted peers. -/
theorem ticketRelationships_omit_deleted_peer {ops : List Operation} {tid peer : String}
    (hDel : isDeletedTicket ops peer = true) :
    peer ∉ ticketBlockedBy ops tid ∧
      peer ∉ ticketBlocks ops tid ∧
      peer ∉ ticketRelatedTo ops tid := by
  refine ⟨?_, ?_, ?_⟩
  · unfold ticketBlockedBy sortUniqueStrings
    rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_filterMap]
    rintro ⟨⟨a, b⟩, hMem, hSome⟩
    dsimp only at hSome
    split at hSome
    · next hEq =>
      cases hSome
      subst hEq
      exact (activeBlockedBy_omits_deleted_endpoint (Or.inr hDel)).1 hMem
    · cases hSome
  · unfold ticketBlocks sortUniqueStrings
    rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_filterMap]
    rintro ⟨⟨a, b⟩, hMem, hSome⟩
    dsimp only at hSome
    split at hSome
    · next hEq =>
      cases hSome
      subst hEq
      exact (activeBlockedBy_omits_deleted_endpoint (Or.inl hDel)).1 hMem
    · cases hSome
  · unfold ticketRelatedTo sortUniqueStrings
    rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_filterMap]
    rintro ⟨ep, hMem, hPeer⟩
    unfold Endpoints.peer at hPeer
    split at hPeer
    · cases hPeer
      exact activeRelated_omits_deleted_endpoint (Or.inr hDel) hMem
    · split at hPeer
      · cases hPeer
        exact activeRelated_omits_deleted_endpoint (Or.inl hDel) hMem
      · cases hPeer

/--
Raw relationship-set retention (`NPB1-REDUCE-005`): adding a `ticket_delete` operation
never changes `blockingRelationshipSet` or `relatedRelationshipSet` (deleted-endpoint edges
remain in the relationship sets while being omitted from the active projections).
-/
theorem relationshipSets_invariant_under_ticketDelete {ops : List Operation} {delOp : Operation}
    {leaves : List String} (hDelPay : delOp.payload = .ticketDelete leaves) :
    blockingRelationshipSet (delOp :: ops) = blockingRelationshipSet ops ∧
      relatedRelationshipSet (delOp :: ops) = relatedRelationshipSet ops := by
  have hBlockPairs : blockingPairs (delOp :: ops) = blockingPairs ops := by
    unfold blockingPairs
    simp [hDelPay]
  have hRelPairs : relatedPairs (delOp :: ops) = relatedPairs ops := by
    unfold relatedPairs
    simp [hDelPay]
  have hBlockOps : ∀ ep, blockingSlotOps (delOp :: ops) ep = blockingSlotOps ops ep := by
    intro ep
    unfold blockingSlotOps
    simp [hDelPay]
  have hRelOps : ∀ ep, relatedSlotOps (delOp :: ops) ep = relatedSlotOps ops ep := by
    intro ep
    unfold relatedSlotOps
    simp [hDelPay]
  have hBlockWin : ∀ ep,
      (reduceBlockingSlot (delOp :: ops) ep).winningEnd = (reduceBlockingSlot ops ep).winningEnd := by
    intro ep
    unfold reduceBlockingSlot
    dsimp only
    rw [hBlockOps ep]
    cases isEndpointDeleted (delOp :: ops) ep <;> cases isEndpointDeleted ops ep <;> rfl
  have hRelWin : ∀ ep,
      (reduceRelatedSlot (delOp :: ops) ep).winningEnd = (reduceRelatedSlot ops ep).winningEnd := by
    intro ep
    unfold reduceRelatedSlot
    dsimp only
    rw [hRelOps ep]
    cases isEndpointDeleted (delOp :: ops) ep <;> cases isEndpointDeleted ops ep <;> rfl
  have hBlockEdge : ∀ ep, blockingEdgeForPair (delOp :: ops) ep = blockingEdgeForPair ops ep := by
    intro ep
    unfold blockingEdgeForPair
    rw [hBlockWin ep]
  have hRelEdge : ∀ ep, relatedEdgeForPair (delOp :: ops) ep = relatedEdgeForPair ops ep := by
    intro ep
    unfold relatedEdgeForPair
    rw [hRelWin ep]
  constructor
  · unfold blockingRelationshipSet
    rw [hBlockPairs]
    congr 1
    exact filterMap_congr (fun ep _ => hBlockEdge ep)
  · unfold relatedRelationshipSet
    rw [hRelPairs]
    congr 1
    exact filterMap_congr (fun ep _ => hRelEdge ep)


/-! ### Comments Tie-Breaking & Audit History Perspective (`NPB1-REDUCE-006`) -/

/-- When multiple `comment_add` ops share a `comment_id`, the smallest 4-tuple stamp wins. -/
theorem winningCommentOp_smallest_stamp {ops : List Operation} {tid cid : String}
    {w : Operation} (hWin : winningCommentOp ops tid cid = some w) :
    w ∈ commentOpsForId ops tid cid ∧
      ∀ op ∈ commentOpsForId ops tid cid, w.stamp ≤ op.stamp :=
  ⟨minOpByStamp_mem hWin, minOpByStamp_le hWin⟩

/-- Active comments on a ticket are strictly sorted by `(wall_time_ms, stamp)` (`NPB1-REDUCE-006`). -/
theorem reduceCommentsForTicket_sorted {ops : List Operation} (hValid : ValidOps ops)
    (tid : String) : (reduceCommentsForTicket ops tid).Pairwise commentOrderLt := by
  unfold reduceCommentsForTicket
  refine pairwise_sortCommentsByOrder ?_
  have hCidsNodup : (commentIdsForTicket ops tid).Nodup :=
    nodup_of_pairwise_irrefl utf8StrictTotalOrder.irrefl
      (pairwise_sortUniqueBy utf8StrictTotalOrder _)
  have hDistinctAux : ∀ cids : List String, cids.Nodup →
      ((cids.filterMap fun cid => (winningCommentOp ops tid cid).bind toReducedComment).map
        ReducedComment.stamp).Nodup := by
    intro cids hNodup
    induction cids with
    | nil => simp
    | cons cid rest ih =>
      rcases List.nodup_cons.mp hNodup with ⟨hNotIn, hRestNodup⟩
      have hTail := ih hRestNodup
      simp only [List.filterMap_cons]
      cases hBind : (winningCommentOp ops tid cid).bind toReducedComment with
      | none => exact hTail
      | some rc =>
        simp only [List.map_cons, List.nodup_cons, List.mem_map]
        refine ⟨?_, hTail⟩
        rintro ⟨rc2, hRc2Mem, hStampEq⟩
        rcases List.mem_filterMap.mp hRc2Mem with ⟨cid2, hCid2Rest, hBind2⟩
        cases hWin1 : winningCommentOp ops tid cid with
        | none => simp [hWin1] at hBind
        | some op1 =>
          simp only [hWin1, Option.bind_some] at hBind
          cases hWin2 : winningCommentOp ops tid cid2 with
          | none => simp [hWin2] at hBind2
          | some op2 =>
            simp only [hWin2, Option.bind_some] at hBind2
            have hOp1Mem := (List.mem_filter.mp (minOpByStamp_mem hWin1)).1
            have hOp1Filt := (List.mem_filter.mp (minOpByStamp_mem hWin1)).2
            have hOp2Mem := (List.mem_filter.mp (minOpByStamp_mem hWin2)).1
            have hOp2Filt := (List.mem_filter.mp (minOpByStamp_mem hWin2)).2
            have hRc1Stamp : rc.stamp = op1.stamp := by
              unfold toReducedComment at hBind
              cases hP : op1.payload <;> simp [hP] at hBind
              rw [← hBind]
            have hRc2Stamp : rc2.stamp = op2.stamp := by
              unfold toReducedComment at hBind2
              cases hP : op2.payload <;> simp [hP] at hBind2
              rw [← hBind2]
            have hOpStampEq : op2.stamp = op1.stamp := by
              rw [← hRc2Stamp, ← hRc1Stamp, hStampEq]
            have hOpEq : op2 = op1 := hValid.uniqueOpId.eq_of_stamp_eq hOp2Mem hOp1Mem hOpStampEq
            subst hOpEq
            cases hSc : op2.scope <;> cases hP : op2.payload <;>
              simp [hSc, hP] at hOp1Filt hOp2Filt
            have hCidEq : cid = cid2 := hOp1Filt.2.symm.trans hOp2Filt.2
            rw [hCidEq] at hNotIn
            exact hNotIn hCid2Rest
  exact hDistinctAux (commentIdsForTicket ops tid) hCidsNodup

/-- Blocking audit-history perspective projection matches `NPB1-REDUCE-006` item 2 verbatim. -/
theorem projectBlockingDirection_perspective {ep : Endpoints} (hOrd : utf8Lt ep.ticketA ep.ticketB) :
    projectBlockingDirection ep ep.ticketA .aBlockedByB = .blockedBy ∧
      projectBlockingDirection ep ep.ticketB .aBlockedByB = .blocks ∧
      projectBlockingDirection ep ep.ticketA .bBlockedByA = .blocks ∧
      projectBlockingDirection ep ep.ticketB .bBlockedByA = .blockedBy ∧
      projectBlockingDirection ep ep.ticketA .none = .none ∧
      projectBlockingDirection ep ep.ticketB .none = .none := by
  have hNe : ep.ticketB ≠ ep.ticketA := fun h => by
    rw [h] at hOrd
    exact utf8Lt_irrefl _ hOrd
  have hNe' : ep.ticketA ≠ ep.ticketB := fun h => hNe h.symm
  simp [projectBlockingDirection, hNe, hNe']


/-! ### Membership-Equivalence Invariance Lemmas (`NPB1-REDUCE-007`) -/

theorem dismissedOpIds_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    dismissedOpIds xs = dismissedOpIds ys := by
  unfold dismissedOpIds sortUniqueStrings
  refine sortUniqueBy_eq_of_mem_iff utf8StrictTotalOrder ?_
  intro pid
  simp only [List.mem_filterMap, hMem]

theorem isDeletedTicket_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    isDeletedTicket xs tid = isDeletedTicket ys tid := by
  cases hX : isDeletedTicket xs tid <;> cases hY : isDeletedTicket ys tid
  · rfl
  · exfalso
    rcases isDeletedTicket_eq_true_iff.mp hY with ⟨op, hOpY, hDel⟩
    have hTrue : isDeletedTicket xs tid = true :=
      isDeletedTicket_eq_true_iff.mpr ⟨op, (hMem op).mpr hOpY, hDel⟩
    rw [hX] at hTrue; cases hTrue
  · exfalso
    rcases isDeletedTicket_eq_true_iff.mp hX with ⟨op, hOpX, hDel⟩
    have hTrue : isDeletedTicket ys tid = true :=
      isDeletedTicket_eq_true_iff.mpr ⟨op, (hMem op).mp hOpX, hDel⟩
    rw [hY] at hTrue; cases hTrue
  · rfl

theorem knownTicketIds_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    knownTicketIds xs = knownTicketIds ys := by
  unfold knownTicketIds sortUniqueStrings
  refine sortUniqueBy_eq_of_mem_iff utf8StrictTotalOrder ?_
  intro tid
  simp only [List.mem_filterMap, hMem]

theorem deletedTicketIds_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    deletedTicketIds xs = deletedTicketIds ys := by
  unfold deletedTicketIds sortUniqueStrings
  refine sortUniqueBy_eq_of_mem_iff utf8StrictTotalOrder ?_
  intro tid
  simp only [List.mem_filterMap, hMem]

theorem activeTicketIds_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    activeTicketIds xs = activeTicketIds ys := by
  unfold activeTicketIds
  rw [knownTicketIds_eq_of_mem_iff hMem]
  refine List.filter_congr ?_
  intro tid _
  rw [isDeletedTicket_eq_of_mem_iff hMem tid]

theorem findTicketCreate_eq_some_of_mem {ops : List Operation} (hValid : ValidOps ops)
    {tid : String} {tc : Operation} (hMem : tc ∈ ops) (hCreate : tc.isTicketCreateFor tid = true) :
    findTicketCreate ops tid = some tc := by
  unfold findTicketCreate
  cases hFind : ops.find? (fun op => op.isTicketCreateFor tid) with
  | none =>
    have hFalse := List.find?_eq_none.mp hFind tc hMem
    rw [hCreate] at hFalse
    exact absurd rfl hFalse
  | some tc' =>
    have hTc'Mem := List.mem_of_find?_eq_some hFind
    have hTc'Create := List.find?_some hFind
    have hEq := hValid.uniqueTicketCreate tc' hTc'Mem tc hMem tid hTc'Create hCreate
    rw [hEq]

theorem findTicketCreate_eq_of_mem_iff {xs ys : List Operation}
    (_hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    findTicketCreate xs tid = findTicketCreate ys tid := by
  cases hX : findTicketCreate xs tid with
  | none =>
    unfold findTicketCreate at hX ⊢
    refine (List.find?_eq_none.mpr ?_).symm
    intro op hOpY
    exact List.find?_eq_none.mp hX op ((hMem op).mpr hOpY)
  | some tc =>
    have hTcMemX := List.mem_of_find?_eq_some hX
    have hTcCreate := List.find?_some hX
    exact (findTicketCreate_eq_some_of_mem hValidY ((hMem tc).mp hTcMemX) hTcCreate).symm

theorem earliestCloseOp_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    earliestCloseOp xs tid = earliestCloseOp ys tid := by
  unfold earliestCloseOp closeOpsFor
  refine minOpByStamp_eq_of_mem_iff
    (hValidX.uniqueOpId.filter _) (hValidY.uniqueOpId.filter _) ?_
  intro op
  simp only [List.mem_filter, hMem]

theorem isClosedTicket_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    isClosedTicket xs tid = isClosedTicket ys tid := by
  unfold isClosedTicket
  rw [earliestCloseOp_eq_of_mem_iff hValidX hValidY hMem tid]

theorem allEarliestCloseOps_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    allEarliestCloseOps xs = allEarliestCloseOps ys := by
  unfold allEarliestCloseOps
  rw [knownTicketIds_eq_of_mem_iff hMem]
  refine filterMap_congr ?_
  intro tid _
  rw [earliestCloseOp_eq_of_mem_iff hValidX hValidY hMem tid]

theorem reduceFieldSlot_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) {tid : String} {tc : Operation}
    (hTcMem : tc ∈ xs) (hTcCreate : tc.isTicketCreateFor tid = true) (fn : FieldName) :
    reduceFieldSlot xs tid tc.opId fn = reduceFieldSlot ys tid tc.opId fn := by
  unfold reduceFieldSlot
  refine reduceSlot_eq_of_mem_iff
    (validSlotOps_fieldSlotOps hValidX hTcMem hTcCreate fn)
    (validSlotOps_fieldSlotOps hValidY ((hMem tc).mp hTcMem) hTcCreate fn)
    (fieldSlotOps_mem_iff_of_mem_iff hMem tid fn) ?_
  intro pid
  rw [dismissedOpIds_eq_of_mem_iff hMem]

theorem reduceStateSlot_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) {tid : String} {tc : Operation}
    (hTcMem : tc ∈ xs) (hTcCreate : tc.isTicketCreateFor tid = true) :
    reduceStateSlot xs tid tc.opId = reduceStateSlot ys tid tc.opId := by
  unfold reduceStateSlot
  have hRaw :
      reduceSlot (some tc.opId) (stateSlotOps xs tid) (dismissedOpIds xs) =
        reduceSlot (some tc.opId) (stateSlotOps ys tid) (dismissedOpIds ys) := by
    refine reduceSlot_eq_of_mem_iff
      (validSlotOps_stateSlotOps hValidX hTcMem hTcCreate)
      (validSlotOps_stateSlotOps hValidY ((hMem tc).mp hTcMem) hTcCreate)
      (stateSlotOps_mem_iff_of_mem_iff hMem tid) ?_
    intro pid
    rw [dismissedOpIds_eq_of_mem_iff hMem]
  rw [hRaw, isClosedTicket_eq_of_mem_iff hValidX hValidY hMem tid]

theorem labelKeysForTicket_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    labelKeysForTicket xs tid = labelKeysForTicket ys tid := by
  unfold labelKeysForTicket sortUniqueStrings
  refine sortUniqueBy_eq_of_mem_iff utf8StrictTotalOrder ?_
  intro kl
  simp only [List.mem_filterMap, hMem]

theorem reduceLabelSlot_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) {tid : String} {tc : Operation}
    (hTcMem : tc ∈ xs) (hTcCreate : tc.isTicketCreateFor tid = true) (kl : String) :
    reduceLabelSlot xs tid tc.opId kl = reduceLabelSlot ys tid tc.opId kl := by
  unfold reduceLabelSlot
  refine reduceSlot_eq_of_mem_iff
    (validSlotOps_labelSlotOps hValidX hTcMem hTcCreate kl)
    (validSlotOps_labelSlotOps hValidY ((hMem tc).mp hTcMem) hTcCreate kl)
    (labelSlotOps_mem_iff_of_mem_iff hMem tid kl) ?_
  intro pid
  rw [dismissedOpIds_eq_of_mem_iff hMem]

theorem blockingPairs_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    blockingPairs xs = blockingPairs ys := by
  unfold blockingPairs sortUniqueEndpoints
  refine sortUniqueBy_eq_of_mem_iff endpointsStrictTotalOrder ?_
  intro ep
  simp only [List.mem_filterMap, hMem]

theorem relatedPairs_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    relatedPairs xs = relatedPairs ys := by
  unfold relatedPairs sortUniqueEndpoints
  refine sortUniqueBy_eq_of_mem_iff endpointsStrictTotalOrder ?_
  intro ep
  simp only [List.mem_filterMap, hMem]

theorem isEndpointDeleted_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (ep : Endpoints) :
    isEndpointDeleted xs ep = isEndpointDeleted ys ep := by
  unfold isEndpointDeleted
  rw [isDeletedTicket_eq_of_mem_iff hMem ep.ticketA, isDeletedTicket_eq_of_mem_iff hMem ep.ticketB]

theorem reduceBlockingSlot_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (ep : Endpoints) :
    reduceBlockingSlot xs ep = reduceBlockingSlot ys ep := by
  unfold reduceBlockingSlot
  have hRaw :
      reduceSlot none (blockingSlotOps xs ep) (dismissedOpIds xs) =
        reduceSlot none (blockingSlotOps ys ep) (dismissedOpIds ys) := by
    refine reduceSlot_eq_of_mem_iff
      (validSlotOps_blockingSlotOps hValidX ep)
      (validSlotOps_blockingSlotOps hValidY ep)
      (blockingSlotOps_mem_iff_of_mem_iff hMem ep) ?_
    intro pid
    rw [dismissedOpIds_eq_of_mem_iff hMem]
  rw [hRaw, isEndpointDeleted_eq_of_mem_iff hMem ep]

theorem reduceRelatedSlot_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (ep : Endpoints) :
    reduceRelatedSlot xs ep = reduceRelatedSlot ys ep := by
  unfold reduceRelatedSlot
  have hRaw :
      reduceSlot none (relatedSlotOps xs ep) (dismissedOpIds xs) =
        reduceSlot none (relatedSlotOps ys ep) (dismissedOpIds ys) := by
    refine reduceSlot_eq_of_mem_iff
      (validSlotOps_relatedSlotOps hValidX ep)
      (validSlotOps_relatedSlotOps hValidY ep)
      (relatedSlotOps_mem_iff_of_mem_iff hMem ep) ?_
    intro pid
    rw [dismissedOpIds_eq_of_mem_iff hMem]
  rw [hRaw, isEndpointDeleted_eq_of_mem_iff hMem ep]

theorem blockingRelationshipSet_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    blockingRelationshipSet xs = blockingRelationshipSet ys := by
  unfold blockingRelationshipSet
  rw [blockingPairs_eq_of_mem_iff hMem]
  congr 1
  refine filterMap_congr ?_
  intro ep _
  unfold blockingEdgeForPair
  rw [reduceBlockingSlot_eq_of_mem_iff hValidX hValidY hMem ep]

theorem relatedRelationshipSet_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    relatedRelationshipSet xs = relatedRelationshipSet ys := by
  unfold relatedRelationshipSet
  rw [relatedPairs_eq_of_mem_iff hMem]
  congr 1
  refine filterMap_congr ?_
  intro ep _
  unfold relatedEdgeForPair
  rw [reduceRelatedSlot_eq_of_mem_iff hValidX hValidY hMem ep]

theorem activeBlockedBy_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    activeBlockedBy xs = activeBlockedBy ys := by
  unfold activeBlockedBy
  rw [blockingRelationshipSet_eq_of_mem_iff hValidX hValidY hMem]
  refine List.filter_congr ?_
  intro p _
  rw [isDeletedTicket_eq_of_mem_iff hMem p.1, isDeletedTicket_eq_of_mem_iff hMem p.2]

theorem activeRelated_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    activeRelated xs = activeRelated ys := by
  unfold activeRelated
  rw [relatedRelationshipSet_eq_of_mem_iff hValidX hValidY hMem]
  refine List.filter_congr ?_
  intro ep _
  rw [isEndpointDeleted_eq_of_mem_iff hMem ep]

theorem commentIdsForTicket_eq_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    commentIdsForTicket xs tid = commentIdsForTicket ys tid := by
  unfold commentIdsForTicket sortUniqueStrings
  refine sortUniqueBy_eq_of_mem_iff utf8StrictTotalOrder ?_
  intro cid
  simp only [List.mem_filterMap, hMem]

theorem winningCommentOp_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid cid : String) :
    winningCommentOp xs tid cid = winningCommentOp ys tid cid := by
  unfold winningCommentOp commentOpsForId
  refine minOpByStamp_eq_of_mem_iff
    (hValidX.uniqueOpId.filter _) (hValidY.uniqueOpId.filter _) ?_
  intro op
  simp only [List.mem_filter, hMem]

theorem reduceCommentsForTicket_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    reduceCommentsForTicket xs tid = reduceCommentsForTicket ys tid := by
  unfold reduceCommentsForTicket
  rw [commentIdsForTicket_eq_of_mem_iff hMem tid]
  congr 1
  refine filterMap_congr ?_
  intro cid _
  rw [winningCommentOp_eq_of_mem_iff hValidX hValidY hMem tid cid]

theorem reduceAuditHistory_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    reduceAuditHistory xs tid = reduceAuditHistory ys tid := by
  unfold reduceAuditHistory
  rw [sortOpsByStamp_eq_of_mem_iff hValidX.uniqueOpId hValidY.uniqueOpId hMem]
  refine filterMap_congr ?_
  intro op _
  unfold projectHistoryEntry
  cases op.scope <;> cases op.payload <;> try rfl
  cases op.causalParent with
  | none => rfl
  | some pid =>
    dsimp only
    rw [lookupBundleOp_eq_of_mem_iff hValidX.uniqueOpId.noConflicting
      hValidY.uniqueOpId.noConflicting hMem pid]

theorem reduceTicket_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) :
    reduceTicket xs tid = reduceTicket ys tid := by
  unfold reduceTicket
  rw [isDeletedTicket_eq_of_mem_iff hMem tid]
  split
  · rfl
  · rw [findTicketCreate_eq_of_mem_iff hValidX hValidY hMem tid]
    cases hCreate : findTicketCreate ys tid with
    | none => rfl
    | some tc =>
      have hTcMemY := List.mem_of_find?_eq_some hCreate
      have hTcMemX := (hMem tc).mpr hTcMemY
      have hTcCreate := List.find?_some hCreate
      dsimp only
      cases hPay : tc.payload <;> try rfl
      next initTitle initDesc initAc initPrio initState initParent =>
      dsimp only
      congr 1
      have hField : ∀ fn, reduceFieldSlot xs tid tc.opId fn = reduceFieldSlot ys tid tc.opId fn :=
        fun fn => reduceFieldSlot_eq_of_mem_iff hValidX hValidY hMem hTcMemX hTcCreate fn
      have hStateSlot : reduceStateSlot xs tid tc.opId = reduceStateSlot ys tid tc.opId :=
        reduceStateSlot_eq_of_mem_iff hValidX hValidY hMem hTcMemX hTcCreate
      have hLabels : reduceLabelsForTicket xs tid tc.opId = reduceLabelsForTicket ys tid tc.opId := by
        unfold reduceLabelsForTicket
        rw [labelKeysForTicket_eq_of_mem_iff hMem tid]
        refine filterMap_congr ?_
        intro kl _
        unfold reduceLabelForKey
        rw [reduceLabelSlot_eq_of_mem_iff hValidX hValidY hMem hTcMemX hTcCreate kl]
      have hLabelSlots :
          reduceLabelSlotsForTicket xs tid tc.opId = reduceLabelSlotsForTicket ys tid tc.opId := by
        unfold reduceLabelSlotsForTicket
        rw [labelKeysForTicket_eq_of_mem_iff hMem tid]
        refine List.map_congr_left ?_
        intro kl _
        rw [reduceLabelSlot_eq_of_mem_iff hValidX hValidY hMem hTcMemX hTcCreate kl]
      have hActiveBlocked := activeBlockedBy_eq_of_mem_iff hValidX hValidY hMem
      have hActiveRel := activeRelated_eq_of_mem_iff hValidX hValidY hMem
      have hBlockedBy : ticketBlockedBy xs tid = ticketBlockedBy ys tid := by
        unfold ticketBlockedBy; rw [hActiveBlocked]
      have hBlocks : ticketBlocks xs tid = ticketBlocks ys tid := by
        unfold ticketBlocks; rw [hActiveBlocked]
      have hRelatedTo : ticketRelatedTo xs tid = ticketRelatedTo ys tid := by
        unfold ticketRelatedTo; rw [hActiveRel]
      have hComments := reduceCommentsForTicket_eq_of_mem_iff hValidX hValidY hMem tid
      have hHistory := reduceAuditHistory_eq_of_mem_iff hValidX hValidY hMem tid
      have hTitle : reduceTitle xs tid tc.opId initTitle = reduceTitle ys tid tc.opId initTitle := by
        unfold reduceTitle; rw [hField .title]
      have hDesc : reduceDescription xs tid tc.opId initDesc = reduceDescription ys tid tc.opId initDesc := by
        unfold reduceDescription; rw [hField .description]
      have hAc : reduceAcceptanceCriteria xs tid tc.opId initAc = reduceAcceptanceCriteria ys tid tc.opId initAc := by
        unfold reduceAcceptanceCriteria; rw [hField .acceptanceCriteria]
      have hPrio : reducePriority xs tid tc.opId initPrio = reducePriority ys tid tc.opId initPrio := by
        unfold reducePriority; rw [hField .priority]
      have hPar : reduceParent xs tid tc.opId initParent = reduceParent ys tid tc.opId initParent := by
        unfold reduceParent; rw [hField .parent]
      have hState : reduceTicketState xs tid tc.opId initState = reduceTicketState ys tid tc.opId initState := by
        unfold reduceTicketState
        rw [isClosedTicket_eq_of_mem_iff hValidX hValidY hMem tid, hStateSlot]
      rw [hTitle, hDesc, hAc, hPrio, hState, hPar, hLabels, hBlockedBy, hBlocks, hRelatedTo,
        hComments, hHistory, hField .title, hField .description, hField .acceptanceCriteria,
        hField .priority, hField .parent, hStateSlot, hLabelSlots]


/-! ### Full `NPB1-REDUCE-007` Mathematical Convergence -/

/--
Membership-equivalence invariance of full `bundle-format/v1` reduction (`NPB1-REDUCE-007`):
any two valid deduplicated operation lists containing the exact same operations reduce to
the exact same `ReducedState` (operation set, materialized tickets, fields, state, labels,
relationships, alternatives, comments, and audit history).
-/
theorem reduceOps_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    reduceOps xs = reduceOps ys := by
  unfold reduceOps
  congr 1
  · exact sortOpsByStamp_eq_of_mem_iff hValidX.uniqueOpId hValidY.uniqueOpId hMem
  · exact knownTicketIds_eq_of_mem_iff hMem
  · exact deletedTicketIds_eq_of_mem_iff hMem
  · rw [activeTicketIds_eq_of_mem_iff hMem]
    exact filterMap_congr (fun tid _ => reduceTicket_eq_of_mem_iff hValidX hValidY hMem tid)
  · exact blockingRelationshipSet_eq_of_mem_iff hValidX hValidY hMem
  · exact relatedRelationshipSet_eq_of_mem_iff hValidX hValidY hMem
  · exact activeBlockedBy_eq_of_mem_iff hValidX hValidY hMem
  · exact activeRelated_eq_of_mem_iff hValidX hValidY hMem
  · rw [blockingPairs_eq_of_mem_iff hMem]
    refine List.map_congr_left ?_
    intro ep _
    rw [reduceBlockingSlot_eq_of_mem_iff hValidX hValidY hMem ep]
  · rw [relatedPairs_eq_of_mem_iff hMem]
    refine List.map_congr_left ?_
    intro ep _
    rw [reduceRelatedSlot_eq_of_mem_iff hValidX hValidY hMem ep]
  · exact dismissedOpIds_eq_of_mem_iff hMem
  · exact allEarliestCloseOps_eq_of_mem_iff hValidX hValidY hMem

/-- List-order (permutation) invariance of full `bundle-format/v1` reduction (`NPB1-REDUCE-007`). -/
theorem reduceOps_perm {xs ys : List Operation} (hValid : ValidOps xs) (hPerm : xs.Perm ys) :
    reduceOps xs = reduceOps ys :=
  reduceOps_eq_of_mem_iff hValid (hValid.of_perm hPerm) (fun _ => hPerm.mem_iff)

/-- Commutativity of full `bundle-format/v1` reduction over valid deduplicated unions (`NPB1-REDUCE-007`). -/
theorem reduceOps_dedupBundleUnion_comm {xs ys : List Operation}
    (hValidXY : ValidOps (dedupBundleUnion xs ys))
    (hNoConf : NoConflictingBundleOpId (xs ++ ys)) :
    reduceOps (dedupBundleUnion xs ys) = reduceOps (dedupBundleUnion ys xs) := by
  have hNoConfYX := noConflictingBundleOpId_comm hNoConf
  have hMem : ∀ op, op ∈ dedupBundleUnion xs ys ↔ op ∈ dedupBundleUnion ys xs := by
    intro op
    rw [mem_dedupBundleUnion_iff hNoConf, mem_dedupBundleUnion_iff hNoConfYX]
    exact Or.comm
  have hValidYX : ValidOps (dedupBundleUnion ys xs) :=
    hValidXY.of_mem_iff (uniqueBundleOpIds_dedupBundleOps (ys ++ xs)) hMem
  exact reduceOps_eq_of_mem_iff hValidXY hValidYX hMem

/-- Associativity of full `bundle-format/v1` reduction over valid deduplicated unions (`NPB1-REDUCE-007`). -/
theorem reduceOps_dedupBundleUnion_assoc {xs ys zs : List Operation}
    (hValidL : ValidOps (dedupBundleUnion (dedupBundleUnion xs ys) zs))
    (hNoConf : NoConflictingBundleOpId ((xs ++ ys) ++ zs)) :
    reduceOps (dedupBundleUnion (dedupBundleUnion xs ys) zs) =
      reduceOps (dedupBundleUnion xs (dedupBundleUnion ys zs)) := by
  have hNoConfXY : NoConflictingBundleOpId (xs ++ ys) :=
    fun a ha b hb => hNoConf a (List.mem_append_left zs ha) b (List.mem_append_left zs hb)
  have hNoConfYZ : NoConflictingBundleOpId (ys ++ zs) := by
    intro a ha b hb
    have ha' : a ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp ha with hY | hZ
      · exact List.mem_append_left zs (List.mem_append_right xs hY)
      · exact List.mem_append_right (xs ++ ys) hZ
    have hb' : b ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp hb with hY | hZ
      · exact List.mem_append_left zs (List.mem_append_right xs hY)
      · exact List.mem_append_right (xs ++ ys) hZ
    exact hNoConf a ha' b hb'
  have hNoConfL : NoConflictingBundleOpId (dedupBundleUnion xs ys ++ zs) := by
    intro a ha b hb
    have ha' : a ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp ha with hXY | hZ
      · exact List.mem_append_left zs (mem_of_mem_dedupBundleOps hXY)
      · exact List.mem_append_right (xs ++ ys) hZ
    have hb' : b ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp hb with hXY | hZ
      · exact List.mem_append_left zs (mem_of_mem_dedupBundleOps hXY)
      · exact List.mem_append_right (xs ++ ys) hZ
    exact hNoConf a ha' b hb'
  have hNoConfR : NoConflictingBundleOpId (xs ++ dedupBundleUnion ys zs) := by
    intro a ha b hb
    have ha' : a ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp ha with hX | hYZ
      · exact List.mem_append_left zs (List.mem_append_left ys hX)
      · rcases List.mem_append.mp (mem_of_mem_dedupBundleOps hYZ) with hY | hZ
        · exact List.mem_append_left zs (List.mem_append_right xs hY)
        · exact List.mem_append_right (xs ++ ys) hZ
    have hb' : b ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp hb with hX | hYZ
      · exact List.mem_append_left zs (List.mem_append_left ys hX)
      · rcases List.mem_append.mp (mem_of_mem_dedupBundleOps hYZ) with hY | hZ
        · exact List.mem_append_left zs (List.mem_append_right xs hY)
        · exact List.mem_append_right (xs ++ ys) hZ
    exact hNoConf a ha' b hb'
  have hMem :
      ∀ op, op ∈ dedupBundleUnion (dedupBundleUnion xs ys) zs ↔
        op ∈ dedupBundleUnion xs (dedupBundleUnion ys zs) := by
    intro op
    rw [mem_dedupBundleUnion_iff hNoConfL, mem_dedupBundleUnion_iff hNoConfXY,
      mem_dedupBundleUnion_iff hNoConfR, mem_dedupBundleUnion_iff hNoConfYZ]
    exact or_assoc
  have hValidR : ValidOps (dedupBundleUnion xs (dedupBundleUnion ys zs)) :=
    hValidL.of_mem_iff (uniqueBundleOpIds_dedupBundleOps _) hMem
  exact reduceOps_eq_of_mem_iff hValidL hValidR hMem

/-- Idempotence of full `bundle-format/v1` reduction over valid deduplicated unions (`NPB1-REDUCE-007`). -/
theorem reduceOps_dedupBundleUnion_idem {xs : List Operation} (hValid : ValidOps xs) :
    reduceOps (dedupBundleUnion xs xs) = reduceOps xs := by
  have hNoConfXX : NoConflictingBundleOpId (xs ++ xs) := by
    intro a ha b hb hId
    rcases List.mem_append.mp ha with ha1 | ha2 <;>
      rcases List.mem_append.mp hb with hb1 | hb2
    · exact hValid.uniqueOpId.eq_of_opId_eq ha1 hb1 hId
    · exact hValid.uniqueOpId.eq_of_opId_eq ha1 hb2 hId
    · exact hValid.uniqueOpId.eq_of_opId_eq ha2 hb1 hId
    · exact hValid.uniqueOpId.eq_of_opId_eq ha2 hb2 hId
  have hMem : ∀ op, op ∈ dedupBundleUnion xs xs ↔ op ∈ xs := by
    intro op
    rw [mem_dedupBundleUnion_iff hNoConfXX]
    exact ⟨fun | Or.inl h => h | Or.inr h => h, Or.inl⟩
  have hValidXX : ValidOps (dedupBundleUnion xs xs) :=
    hValid.of_mem_iff (uniqueBundleOpIds_dedupBundleOps _) (fun op => (hMem op).symm)
  exact reduceOps_eq_of_mem_iff hValidXX hValid hMem

/-- Merge two same-prefix logical bundles by deduplicated operation union (`NPB1-REDUCE-007`). -/
def mergeBundles (a b : Bundle) : Bundle :=
  { bundlePrefix := a.bundlePrefix, operations := dedupBundleUnion a.operations b.operations }

private theorem dedupBundleOps_eq_self_of_unique {ops : List Operation}
    (hUniq : UniqueBundleOpIds ops) : dedupBundleOps ops = ops := by
  induction ops with
  | nil => rfl
  | cons x rest ih =>
    unfold UniqueBundleOpIds at hUniq
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hUniq
    have hRest := ih hUniq.2
    unfold dedupBundleOps
    rw [hRest]
    have hNotAny : rest.any (fun y => decide (y.opId = x.opId)) = false := by
      cases hAny : rest.any (fun y => decide (y.opId = x.opId)) with
      | false => rfl
      | true =>
        rcases List.any_eq_true.mp hAny with ⟨y, hyMem, hyEq⟩
        exact absurd ⟨y, hyMem, of_decide_eq_true hyEq⟩ hUniq.1
    simp [hNotAny]

/-- Bundle-level commutativity (`NPB1-REDUCE-007`). -/
theorem reduceBundle_merge_comm {a b : Bundle}
    (hValidAB : ValidOps (dedupBundleUnion a.operations b.operations))
    (hNoConf : NoConflictingBundleOpId (a.operations ++ b.operations)) :
    reduceBundle (mergeBundles a b) = reduceBundle (mergeBundles b a) := by
  unfold reduceBundle mergeBundles
  dsimp only
  have hU1 : UniqueBundleOpIds (dedupBundleUnion a.operations b.operations) :=
    uniqueBundleOpIds_dedupBundleOps _
  have hU2 : UniqueBundleOpIds (dedupBundleUnion b.operations a.operations) :=
    uniqueBundleOpIds_dedupBundleOps _
  rw [dedupBundleOps_eq_self_of_unique hU1, dedupBundleOps_eq_self_of_unique hU2]
  exact reduceOps_dedupBundleUnion_comm hValidAB hNoConf

/-- Bundle-level associativity (`NPB1-REDUCE-007`). -/
theorem reduceBundle_merge_assoc {a b c : Bundle}
    (hValidL : ValidOps (dedupBundleUnion (dedupBundleUnion a.operations b.operations) c.operations))
    (hNoConf : NoConflictingBundleOpId ((a.operations ++ b.operations) ++ c.operations)) :
    reduceBundle (mergeBundles (mergeBundles a b) c) =
      reduceBundle (mergeBundles a (mergeBundles b c)) := by
  unfold reduceBundle mergeBundles
  dsimp only
  have hU1 : UniqueBundleOpIds (dedupBundleUnion (dedupBundleUnion a.operations b.operations) c.operations) :=
    uniqueBundleOpIds_dedupBundleOps _
  have hU2 : UniqueBundleOpIds (dedupBundleUnion a.operations (dedupBundleUnion b.operations c.operations)) :=
    uniqueBundleOpIds_dedupBundleOps _
  rw [dedupBundleOps_eq_self_of_unique hU1, dedupBundleOps_eq_self_of_unique hU2]
  exact reduceOps_dedupBundleUnion_assoc hValidL hNoConf

/-- Bundle-level idempotence (`NPB1-REDUCE-007`). -/
theorem reduceBundle_merge_idem {a : Bundle} (hValid : ValidBundle a) :
    reduceBundle (mergeBundles a a) = reduceBundle a := by
  unfold reduceBundle mergeBundles
  dsimp only
  have hNoConfAA : NoConflictingBundleOpId (a.operations ++ a.operations) := by
    intro x hx y hy hId
    rcases List.mem_append.mp hx with hx1 | hx2 <;>
      rcases List.mem_append.mp hy with hy1 | hy2
    · exact hValid.1 x hx1 y hy1 hId
    · exact hValid.1 x hx1 y hy2 hId
    · exact hValid.1 x hx2 y hy1 hId
    · exact hValid.1 x hx2 y hy2 hId
  have hNoConfUnion : NoConflictingBundleOpId (dedupBundleUnion a.operations a.operations) :=
    (uniqueBundleOpIds_dedupBundleOps _).noConflicting
  have hMem : ∀ op, op ∈ dedupBundleOps (dedupBundleUnion a.operations a.operations) ↔
      op ∈ dedupBundleOps a.operations := by
    intro op
    rw [mem_dedupBundleOps_iff hNoConfUnion,
      mem_dedupBundleUnion_iff hNoConfAA, mem_dedupBundleOps_iff hValid.1]
    exact ⟨fun | Or.inl h => h | Or.inr h => h, Or.inl⟩
  have hValidL := hValid.2.of_mem_iff (uniqueBundleOpIds_dedupBundleOps _) (fun op => (hMem op).symm)
  exact reduceOps_eq_of_mem_iff hValidL hValid.2 hMem


/-! ### End-to-End Concrete Sanity Checks (All 10 `op_type`s) & Axiom Audits -/

private def exCreateA : Operation :=
  { stamp := { hlc := ⟨10, 0⟩, replicaId := "r1", opId := "op-create-a" }
    causalParent := none
    wallTimeMs := 10
    author := "alice"
    scope := .ticket "NP-00000a"
    payload := .ticketCreate "Initial A" "" "" .p2 .openState none }

private def exCreateB : Operation :=
  { stamp := { hlc := ⟨11, 0⟩, replicaId := "r1", opId := "op-create-b" }
    causalParent := none
    wallTimeMs := 11
    author := "alice"
    scope := .ticket "NP-00000b"
    payload := .ticketCreate "Initial B" "" "" .p2 .openState none }

private def exFieldA : Operation :=
  { stamp := { hlc := ⟨12, 0⟩, replicaId := "r1", opId := "op-field-a" }
    causalParent := some "op-create-a"
    wallTimeMs := 12
    author := "alice"
    scope := .ticket "NP-00000a"
    payload := .fieldUpdate (.title "Updated A") }

private def exCloseA : Operation :=
  { stamp := { hlc := ⟨13, 0⟩, replicaId := "r1", opId := "op-close-a" }
    causalParent := some "op-create-a"
    wallTimeMs := 13
    author := "alice"
    scope := .ticket "NP-00000a"
    payload := .stateSet .closed }

private def exDeferA : Operation :=
  { stamp := { hlc := ⟨20, 0⟩, replicaId := "r2", opId := "op-defer-a" }
    causalParent := some "op-create-a"
    wallTimeMs := 20
    author := "bob"
    scope := .ticket "NP-00000a"
    payload := .stateSet .deferred }

private def exLabelSet1 : Operation :=
  { stamp := { hlc := ⟨14, 0⟩, replicaId := "r1", opId := "op-lbl-1" }
    causalParent := some "op-create-a"
    wallTimeMs := 14
    author := "alice"
    scope := .ticket "NP-00000a"
    payload := .labelSet "Env" "Dev" }

private def exLabelSet2 : Operation :=
  { stamp := { hlc := ⟨15, 0⟩, replicaId := "r2", opId := "op-lbl-2" }
    causalParent := some "op-lbl-1"
    wallTimeMs := 15
    author := "bob"
    scope := .ticket "NP-00000a"
    payload := .labelSet "ENV" "Prod" }

private def exLabelRemove : Operation :=
  { stamp := { hlc := ⟨14, 5⟩, replicaId := "r1", opId := "op-lbl-rm" }
    causalParent := some "op-lbl-1"
    wallTimeMs := 14
    author := "alice"
    scope := .ticket "NP-00000a"
    payload := .labelRemove "env" }

private def exBlock1 : Operation :=
  { stamp := { hlc := ⟨16, 0⟩, replicaId := "r1", opId := "op-blk-1" }
    causalParent := none
    wallTimeMs := 16
    author := "alice"
    scope := .pair ⟨"NP-00000a", "NP-00000b"⟩
    payload := .blockingSet .aBlockedByB }

private def exBlock2 : Operation :=
  { stamp := { hlc := ⟨17, 0⟩, replicaId := "r2", opId := "op-blk-2" }
    causalParent := none
    wallTimeMs := 17
    author := "bob"
    scope := .pair ⟨"NP-00000a", "NP-00000b"⟩
    payload := .blockingSet .bBlockedByA }

private def exRel1 : Operation :=
  { stamp := { hlc := ⟨18, 0⟩, replicaId := "r1", opId := "op-rel-1" }
    causalParent := none
    wallTimeMs := 18
    author := "alice"
    scope := .pair ⟨"NP-00000a", "NP-00000b"⟩
    payload := .relatedSet .present }

private def exComment1 : Operation :=
  { stamp := { hlc := ⟨19, 0⟩, replicaId := "r1", opId := "op-cmt-1" }
    causalParent := some "op-create-a"
    wallTimeMs := 19
    author := "alice"
    scope := .ticket "NP-00000a"
    payload := .commentAdd "NP-00000a-c000001" "First" [] }

private def exCommentDup : Operation :=
  { stamp := { hlc := ⟨21, 0⟩, replicaId := "r2", opId := "op-cmt-2" }
    causalParent := some "op-create-a"
    wallTimeMs := 21
    author := "bob"
    scope := .ticket "NP-00000a"
    payload := .commentAdd "NP-00000a-c000001" "Duplicate loser" [] }

private def exDismiss : Operation :=
  { stamp := { hlc := ⟨22, 0⟩, replicaId := "r1", opId := "op-dism-1" }
    causalParent := some "op-lbl-rm"
    wallTimeMs := 22
    author := "alice"
    scope := .none
    payload := .branchDismiss }

private def exDeleteB : Operation :=
  { stamp := { hlc := ⟨25, 0⟩, replicaId := "r1", opId := "op-del-b" }
    causalParent := some "op-create-b"
    wallTimeMs := 25
    author := "alice"
    scope := .ticket "NP-00000b"
    payload := .ticketDelete ["op-create-b"] }

private def exAllTenOps : List Operation :=
  [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
    exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB]

-- Closed wins over later-stamp concurrent `deferred` and suppresses state alternatives.
example :
    reduceTicketState exAllTenOps "NP-00000a" "op-create-a" .openState = .closed ∧
      (reduceStateSlot exAllTenOps "NP-00000a" "op-create-a").alternatives = [] :=
  closed_precedence_and_suppresses_alternatives
    ⟨exCloseA, by simp [exAllTenOps], by decide⟩

-- Deleting `NP-00000b` suppresses blocking and related-to alternatives symmetrically.
example :
    (reduceBlockingSlot exAllTenOps ⟨"NP-00000a", "NP-00000b"⟩).alternatives = [] ∧
      (reduceRelatedSlot exAllTenOps ⟨"NP-00000a", "NP-00000b"⟩).alternatives = [] :=
  ⟨blockingSlot_alternatives_suppressed_of_deleted_right (by decide),
   relatedSlot_alternatives_suppressed_of_deleted_right (by decide)⟩

-- Deleting `NP-00000b` omits edges from active projections while `NP-00000b` is in `deletedTicketIds`.
example :
    ("NP-00000a", "NP-00000b") ∉ activeBlockedBy exAllTenOps ∧
      ("NP-00000b", "NP-00000a") ∉ activeBlockedBy exAllTenOps ∧
      ⟨"NP-00000a", "NP-00000b"⟩ ∉ activeRelated exAllTenOps :=
  ⟨(activeBlockedBy_omits_deleted_endpoint (Or.inr (by decide))).1,
   (activeBlockedBy_omits_deleted_endpoint (Or.inr (by decide))).2,
   activeRelated_omits_deleted_endpoint (Or.inr (by decide))⟩

-- Comment deduplication by `comment_id` picks the smallest 4-tuple stamp (`exComment1`).
example :
    winningCommentOp exAllTenOps "NP-00000a" "NP-00000a-c000001" = some exComment1 := by
  decide

-- Duplicate `comment_id` operations both remain in audit history (`NPB1-REDUCE-006`).
example :
    (reduceAuditHistory exAllTenOps "NP-00000a").any (fun e => decide (e.opId = "op-cmt-1")) = true ∧
      (reduceAuditHistory exAllTenOps "NP-00000a").any (fun e => decide (e.opId = "op-cmt-2")) = true := by
  decide

-- `branch_dismiss` and pair-scoped relationships appear in `NP-00000a`'s perspective-projected history.
example :
    (reduceAuditHistory exAllTenOps "NP-00000a").any (fun e =>
        decide (e.opId = "op-blk-1" ∧ e.payload = .blockingSet "NP-00000b" .blockedBy)) = true ∧
      (reduceAuditHistory exAllTenOps "NP-00000a").any (fun e =>
        decide (e.opId = "op-blk-2" ∧ e.payload = .blockingSet "NP-00000b" .blocks)) = true ∧
      (reduceAuditHistory exAllTenOps "NP-00000a").any (fun e =>
        decide (e.opId = "op-dism-1" ∧ e.payload = .branchDismiss "op-lbl-rm")) = true := by
  decide

-- Non-vacuity check: `exAllTenOps` (exercising all 10 `op_type`s) satisfies `ValidOps`.
private theorem exAllTenOps_valid : ValidOps exAllTenOps := by
  refine
    { uniqueOpId := by unfold UniqueBundleOpIds; decide
      domainValid := by
        intro op hOp
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [OpDomainValid, StrictlySortedUtf8, exCreateA, exCreateB, exFieldA, exCloseA,
            exDeferA, exLabelSet1, exLabelSet2, exLabelRemove, exBlock1, exBlock2, exRel1,
            exComment1, exCommentDup, exDismiss, exDeleteB] <;>
          decide
      rootNullability := by
        intro op hOp
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
            exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB]
      uniqueTicketCreate := by
        intro a ha b hb tid hA hB
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at ha hb
        rcases ha with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.isTicketCreateFor, exCreateA, exCreateB, exFieldA, exCloseA, exDeferA,
            exLabelSet1, exLabelSet2, exLabelRemove, exBlock1, exBlock2, exRel1, exComment1,
            exCommentDup, exDismiss, exDeleteB] at hA <;>
          (rcases hb with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
            simp [Operation.isTicketCreateFor, exCreateA, exCreateB, exFieldA, exCloseA, exDeferA,
              exLabelSet1, exLabelSet2, exLabelRemove, exBlock1, exBlock2, exRel1, exComment1,
              exCommentDup, exDismiss, exDeleteB] at hB) <;>
          (try rfl) <;>
          (rw [← hA] at hB; exact absurd hB (by decide))
      parentExists := by
        intro op hOp pid hPar
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
            exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB] at hPar
        · subst hPar; exact ⟨exCreateA, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exCreateA, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exCreateA, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exCreateA, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exLabelSet1, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exLabelSet1, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exCreateA, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exCreateA, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exLabelRemove, by simp [exAllTenOps], rfl⟩
        · subst hPar; exact ⟨exCreateB, by simp [exAllTenOps], rfl⟩
      parentScope := by
        intro op hOp p hp hPar
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          rcases hp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.opId, exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1,
            exLabelSet2, exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup,
            exDismiss, exDeleteB] at hPar ⊢
      parentTypeValid := by
        intro op hOp p hp hPar
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          rcases hp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.opId, ValidParentForOp, exCreateA, exCreateB, exFieldA, exCloseA,
            exDeferA, exLabelSet1, exLabelSet2, exLabelRemove, exBlock1, exBlock2, exRel1,
            exComment1, exCommentDup, exDismiss, exDeleteB] at hPar ⊢ <;>
          decide
      endpointsExist := by
        intro op hOp ep hScope
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
            exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB] at hScope <;>
          (subst hScope; exact ⟨⟨exCreateA, by simp [exAllTenOps], rfl⟩, ⟨exCreateB, by simp [exAllTenOps], rfl⟩⟩)
      deleteLeavesReachable := by
        intro op hOp tid leaves hScope hPay
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
            exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB] at hScope hPay
        subst hScope hPay
        refine ⟨?_, ?_⟩
        · intro lid hLid
          simp at hLid
          subst hLid
          exact ⟨exCreateB, by simp [exAllTenOps], rfl, by decide, by decide⟩
        · intro pid hPar
          simp [exDeleteB] at hPar
          subst hPar
          exact ⟨"op-create-b", List.Mem.head _, exCreateB, by simp [exAllTenOps],
            exCreateB, by simp [exAllTenOps], rfl, rfl, Or.inl ⟨by simp [exAllTenOps], rfl⟩⟩
      commentObservedReachable := by
        intro op hOp tid cid body obs hScope hPay rid hRid
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
            exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB] at hPay <;>
          (rcases hPay with ⟨_, _, rfl⟩; cases hRid)
      hlcParentMono := by
        intro op hOp p hp hPar
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          rcases hp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.opId, exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1,
            exLabelSet2, exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup,
            exDismiss, exDeleteB] at hPar <;>
          decide
      hlcEndpointsMono := by
        intro op hOp ep hScope tc hTc hIs
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hTc
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
            exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB] at hScope <;>
          (subst hScope;
            rcases hTc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
            simp [Operation.isTicketCreateFor, exCreateA, exCreateB, exFieldA, exCloseA, exDeferA,
              exLabelSet1, exLabelSet2, exLabelRemove, exBlock1, exBlock2, exRel1, exComment1,
              exCommentDup, exDismiss, exDeleteB] at hIs <;>
            decide)
      hlcDeleteLeavesMono := by
        intro op hOp leaves hPay lid hLid leaf hLeaf hId
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hLeaf
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
            exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB] at hPay
        subst hPay
        simp at hLid; subst hLid
        rcases hLeaf with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.opId, exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1,
            exLabelSet2, exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup,
            exDismiss, exDeleteB] at hId
        decide
      hlcCommentObservedMono := by
        intro op hOp cid body obs hPay rid hRid _ _ _
        simp only [exAllTenOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exCreateA, exCreateB, exFieldA, exCloseA, exDeferA, exLabelSet1, exLabelSet2,
            exLabelRemove, exBlock1, exBlock2, exRel1, exComment1, exCommentDup, exDismiss, exDeleteB] at hPay <;>
          (rcases hPay with ⟨_, _, rfl⟩; cases hRid) }

-- Reversing the full 10-op_type bundle yields the exact same `ReducedState` (`NPB1-REDUCE-007`).
example : reduceOps exAllTenOps = reduceOps exAllTenOps.reverse :=
  reduceOps_perm exAllTenOps_valid (List.reverse_perm exAllTenOps).symm

#print axioms ticketRelationships_omit_deleted_peer
#print axioms reduceCommentsForTicket_sorted
#print axioms exAllTenOps_valid

#print axioms isDeletedTicket_mono
#print axioms tombstone_irreversible_under_merge
#print axioms isClosedTicket_mono
#print axioms closed_precedence_and_suppresses_alternatives
#print axioms reduceTicket_closed_precedence
#print axioms earliestCloseOp_min_hlc
#print axioms earliestCloseHlc_tie_deterministic
#print axioms reduceLabelForKey_preserves_winning_casing
#print axioms isEndpointDeleted_symm
#print axioms blockingSlot_alternatives_suppressed_of_deleted
#print axioms relatedSlot_alternatives_suppressed_of_deleted
#print axioms activeBlockedBy_omits_deleted_endpoint
#print axioms activeRelated_omits_deleted_endpoint
#print axioms relationshipSets_invariant_under_ticketDelete
#print axioms winningCommentOp_smallest_stamp
#print axioms projectBlockingDirection_perspective
#print axioms reduceOps_eq_of_mem_iff
#print axioms reduceOps_perm
#print axioms reduceOps_dedupBundleUnion_comm
#print axioms reduceOps_dedupBundleUnion_assoc
#print axioms reduceOps_dedupBundleUnion_idem
#print axioms reduceBundle_merge_comm
#print axioms reduceBundle_merge_assoc
#print axioms reduceBundle_merge_idem

end Nitpicking.BundleV1
