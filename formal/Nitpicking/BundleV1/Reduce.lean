import Nitpicking.BundleV1.Stamp
import Nitpicking.BundleV1.Slot
import Nitpicking.BundleV1.Validation

/-!
Complete, total, zero-`partial` deterministic Causal Tree reduction across all 10
`bundle-format/v1` `op_type` variants (`NPB1-REDUCE-001` through `NPB1-REDUCE-006`,
`NPB1-REDUCE-008`, and `NPB1-REDUCE-009`), reusing the verified generic slot engine
from `Slot.lean`.
-/

namespace Nitpicking.BundleV1

/-! ### Minimum-Stamp Selection Helpers (`NPB1-REDUCE-003`, `NPB1-REDUCE-006`) -/

/-- Pick the operation with the smaller 4-tuple stamp (`NPB1-MODEL-003`). -/
def minOpStampPair (a b : Operation) : Operation :=
  match Stamp.compare a.stamp b.stamp with
  | .lt => a
  | .eq => a
  | .gt => b

theorem minOpStampPair_self_or_other (a b : Operation) :
    minOpStampPair a b = a ∨ minOpStampPair a b = b := by
  unfold minOpStampPair
  cases Stamp.compare a.stamp b.stamp <;> simp

theorem minOpStampPair_le_left (a b : Operation) :
    (minOpStampPair a b).stamp ≤ a.stamp := by
  unfold minOpStampPair
  cases h : Stamp.compare a.stamp b.stamp with
  | lt => exact Stamp.le_refl _
  | eq => exact Stamp.le_refl _
  | gt => exact Or.inl (Stamp.compare_eq_gt_iff.mp h)

theorem minOpStampPair_le_right (a b : Operation) :
    (minOpStampPair a b).stamp ≤ b.stamp := by
  unfold minOpStampPair
  cases h : Stamp.compare a.stamp b.stamp with
  | lt => exact Or.inl (Stamp.compare_eq_lt_iff.mp h)
  | eq =>
    have hEq := Stamp.compare_eq_eq_iff.mp h
    rw [hEq]
    exact Stamp.le_refl _
  | gt => exact Stamp.le_refl _

/-- Return the operation with the smallest 4-tuple stamp in `xs`, or `none` if empty. -/
def minOpByStamp : List Operation → Option Operation
  | [] => none
  | x :: xs =>
    match minOpByStamp xs with
    | none => some x
    | some best => some (minOpStampPair x best)

theorem minOpByStamp_eq_none_iff {xs : List Operation} :
    minOpByStamp xs = none ↔ xs = [] := by
  cases xs with
  | nil => simp [minOpByStamp]
  | cons x rest =>
    unfold minOpByStamp
    cases minOpByStamp rest <;> simp

theorem minOpByStamp_mem {xs : List Operation} {w : Operation}
    (h : minOpByStamp xs = some w) : w ∈ xs := by
  induction xs generalizing w with
  | nil => simp [minOpByStamp] at h
  | cons x rest ih =>
    unfold minOpByStamp at h
    cases hRest : minOpByStamp rest with
    | none =>
      simp [hRest] at h
      subst h
      exact List.Mem.head rest
    | some best =>
      simp [hRest] at h
      subst h
      cases minOpStampPair_self_or_other x best with
      | inl hX => rw [hX]; exact List.Mem.head rest
      | inr hB => rw [hB]; exact List.Mem.tail x (ih hRest)

theorem minOpByStamp_le {xs : List Operation} {w : Operation}
    (h : minOpByStamp xs = some w) : ∀ c ∈ xs, w.stamp ≤ c.stamp := by
  induction xs generalizing w with
  | nil => simp [minOpByStamp] at h
  | cons x rest ih =>
    intro c hc
    unfold minOpByStamp at h
    cases hRest : minOpByStamp rest with
    | none =>
      simp [hRest] at h
      subst h
      have hEmpty : rest = [] := minOpByStamp_eq_none_iff.mp hRest
      subst hEmpty
      cases hc with
      | head => exact Stamp.le_refl _
      | tail _ hMem => cases hMem
    | some best =>
      simp [hRest] at h
      subst h
      cases hc with
      | head => exact minOpStampPair_le_left x best
      | tail _ hcTail =>
        exact Stamp.le_trans (minOpStampPair_le_right x best) (ih hRest c hcTail)

theorem minOpByStamp_eq_of_isMin {xs : List Operation} (hUniq : UniqueBundleOpIds xs)
    {m : Operation} (hmMem : m ∈ xs) (hmMin : ∀ c ∈ xs, m.stamp ≤ c.stamp) :
    minOpByStamp xs = some m := by
  cases hRes : minOpByStamp xs with
  | none =>
    have hEmpty := minOpByStamp_eq_none_iff.mp hRes
    subst hEmpty
    cases hmMem
  | some w =>
    have hwMem := minOpByStamp_mem hRes
    have h1 : m.stamp ≤ w.stamp := hmMin w hwMem
    have h2 : w.stamp ≤ m.stamp := minOpByStamp_le hRes m hmMem
    have hStampEq : m.stamp = w.stamp := Stamp.le_antisymm h1 h2
    have hEq : m = w := hUniq.eq_of_stamp_eq hmMem hwMem hStampEq
    rw [hEq]

theorem minOpByStamp_eq_of_mem_iff {xs ys : List Operation}
    (_hUniqX : UniqueBundleOpIds xs) (hUniqY : UniqueBundleOpIds ys)
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) :
    minOpByStamp xs = minOpByStamp ys := by
  cases hX : minOpByStamp xs with
  | none =>
    have hEmptyX : xs = [] := minOpByStamp_eq_none_iff.mp hX
    have hEmptyY : ys = [] := by
      cases ys with
      | nil => rfl
      | cons y _ =>
        have hy : y ∈ xs := (hMem y).mpr (List.Mem.head _)
        rw [hEmptyX] at hy
        cases hy
    rw [hEmptyY]
    rfl
  | some w =>
    have hwX := minOpByStamp_mem hX
    have hwY := (hMem w).mp hwX
    have hwMinY : ∀ c ∈ ys, w.stamp ≤ c.stamp :=
      fun c hc => minOpByStamp_le hX c ((hMem c).mpr hc)
    exact (minOpByStamp_eq_of_isMin hUniqY hwY hwMinY).symm

theorem hlc_le_of_stamp_le {a b : Stamp} (h : a ≤ b) : a.hlc ≤ b.hlc := by
  cases h with
  | inl hLt =>
    cases hLt with
    | inl hHlc => exact Or.inl hHlc
    | inr hTail => exact Or.inr hTail.1
  | inr hEq =>
    rw [hEq]
    exact HLC.le_refl _


/-! ### Dismissals & Ticket Existence / Tombstones (`NPB1-REDUCE-001`, `NPB1-REDUCE-008`) -/

/-- Canonical sorted list of `op_id`s dismissed by at least one `branch_dismiss` (`NPB1-REDUCE-008`). -/
def dismissedOpIds (ops : List Operation) : List String :=
  sortUniqueStrings <| ops.filterMap fun op =>
    match op.payload, op.causalParent with
    | .branchDismiss, some pid => some pid
    | _, _ => none

theorem mem_dismissedOpIds_iff {ops : List Operation} {pid : String} :
    pid ∈ dismissedOpIds ops ↔
      ∃ op ∈ ops, op.payload = .branchDismiss ∧ op.causalParent = some pid := by
  unfold dismissedOpIds sortUniqueStrings
  rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_filterMap]
  constructor
  · rintro ⟨op, hOp, hSome⟩
    cases hPay : op.payload <;> cases hPar : op.causalParent <;> simp [hPay, hPar] at hSome
    subst hSome
    exact ⟨op, hOp, hPay, hPar⟩
  · rintro ⟨op, hOp, hPay, hPar⟩
    exact ⟨op, hOp, by simp [hPay, hPar]⟩

/-- Look up the `ticket_create` operation for `tid`, if present (`NPB1-REDUCE-001`). -/
def findTicketCreate (ops : List Operation) (tid : String) : Option Operation :=
  ops.find? (fun op => op.isTicketCreateFor tid)

/-- Whether `tid` has a `ticket_create` operation in `ops` (`NPB1-REDUCE-001`). -/
def isKnownTicket (ops : List Operation) (tid : String) : Bool :=
  (findTicketCreate ops tid).isSome

/-- Whether any `ticket_delete` operation in `ops` targets `tid` (`NPB1-REDUCE-001`). -/
def isDeletedTicket (ops : List Operation) (tid : String) : Bool :=
  ops.any (fun op => op.isTicketDeleteFor tid)

theorem isDeletedTicket_eq_true_iff {ops : List Operation} {tid : String} :
    isDeletedTicket ops tid = true ↔ ∃ op ∈ ops, op.isTicketDeleteFor tid = true := by
  unfold isDeletedTicket
  exact List.any_eq_true

/-- Canonical sorted list of all known `ticket_id`s (`NPB1-REDUCE-001`). -/
def knownTicketIds (ops : List Operation) : List String :=
  sortUniqueStrings <| ops.filterMap fun op =>
    match op.scope, op.payload with
    | .ticket tid, .ticketCreate _ _ _ _ _ _ => some tid
    | _, _ => none

theorem mem_knownTicketIds_iff {ops : List Operation} {tid : String} :
    tid ∈ knownTicketIds ops ↔ ∃ op ∈ ops, op.isTicketCreateFor tid = true := by
  unfold knownTicketIds sortUniqueStrings
  rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_filterMap]
  constructor
  · rintro ⟨op, hOp, hSome⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    subst hSome
    exact ⟨op, hOp, by simp [Operation.isTicketCreateFor, hScope, hPay]⟩
  · rintro ⟨op, hOp, hCreate⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;>
      simp [Operation.isTicketCreateFor, hScope, hPay] at hCreate
    subst hCreate
    exact ⟨op, hOp, by simp [hScope, hPay]⟩

/-- Canonical sorted list of all deleted (tombstoned) `ticket_id`s (`NPB1-REDUCE-001`). -/
def deletedTicketIds (ops : List Operation) : List String :=
  sortUniqueStrings <| ops.filterMap fun op =>
    match op.scope, op.payload with
    | .ticket tid, .ticketDelete _ => some tid
    | _, _ => none

theorem mem_deletedTicketIds_iff {ops : List Operation} {tid : String} :
    tid ∈ deletedTicketIds ops ↔ isDeletedTicket ops tid = true := by
  unfold deletedTicketIds sortUniqueStrings
  rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_filterMap, isDeletedTicket_eq_true_iff]
  constructor
  · rintro ⟨op, hOp, hSome⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    subst hSome
    exact ⟨op, hOp, by simp [Operation.isTicketDeleteFor, hScope, hPay]⟩
  · rintro ⟨op, hOp, hDel⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;>
      simp [Operation.isTicketDeleteFor, hScope, hPay] at hDel
    subst hDel
    exact ⟨op, hOp, by simp [hScope, hPay]⟩

/-- Canonical sorted list of non-deleted known `ticket_id`s (`NPB1-REDUCE-001`). -/
def activeTicketIds (ops : List Operation) : List String :=
  (knownTicketIds ops).filter (fun tid => !(isDeletedTicket ops tid))

theorem mem_activeTicketIds_iff {ops : List Operation} {tid : String} :
    tid ∈ activeTicketIds ops ↔
      (∃ op ∈ ops, op.isTicketCreateFor tid = true) ∧ isDeletedTicket ops tid = false := by
  unfold activeTicketIds
  rw [List.mem_filter, mem_knownTicketIds_iff]
  simp


/-! ### Earliest `state_set("closed")` & Lifecycle State (`NPB1-REDUCE-003`, `NPB1-REDUCE-008`) -/

/-- All `state_set("closed")` operations targeting `tid`. -/
def closeOpsFor (ops : List Operation) (tid : String) : List Operation :=
  ops.filter (fun op => op.isStateCloseFor tid)

/--
Deterministic earliest `state_set("closed")` operation for `tid`, selecting the minimum
4-tuple stamp (which minimizes `HLC` and breaks `HLC` ties deterministically).
-/
def earliestCloseOp (ops : List Operation) (tid : String) : Option Operation :=
  minOpByStamp (closeOpsFor ops tid)

/-- Minimum `HLC` among all `state_set("closed")` operations targeting `tid`, if any exist. -/
def earliestCloseHlc (ops : List Operation) (tid : String) : Option HLC :=
  (earliestCloseOp ops tid).map Operation.hlc

/-- Whether any `state_set("closed")` operation exists for `tid` (`NPB1-REDUCE-003`). -/
def isClosedTicket (ops : List Operation) (tid : String) : Bool :=
  (earliestCloseOp ops tid).isSome

theorem isClosedTicket_eq_true_iff {ops : List Operation} {tid : String} :
    isClosedTicket ops tid = true ↔ ∃ op ∈ ops, op.isStateCloseFor tid = true := by
  unfold isClosedTicket earliestCloseOp closeOpsFor
  cases hMin : minOpByStamp (ops.filter (fun op => op.isStateCloseFor tid)) with
  | none =>
    have hEmpty := minOpByStamp_eq_none_iff.mp hMin
    simp only [Option.isSome_none, Bool.false_eq_true, false_iff, not_exists, not_and]
    intro op hOp hClose
    have hIn : op ∈ ops.filter (fun op => op.isStateCloseFor tid) :=
      List.mem_filter.mpr ⟨hOp, hClose⟩
    rw [hEmpty] at hIn
    cases hIn
  | some c =>
    have hIn := List.mem_filter.mp (minOpByStamp_mem hMin)
    simp only [Option.isSome_some, true_iff]
    exact ⟨c, hIn.1, hIn.2⟩

/-- Canonical sorted association list of `(ticket_id, earliest_close_op)`. -/
def allEarliestCloseOps (ops : List Operation) : List (String × Operation) :=
  (knownTicketIds ops).filterMap fun tid =>
    (earliestCloseOp ops tid).map (fun c => (tid, c))

/--
Reduce lifecycle state slot for ticket `tid` (`NPB1-REDUCE-003`, `NPB1-REDUCE-008` item 3):
when the ticket is closed, state alternatives are suppressed (`[]`).
-/
def reduceStateSlot (ops : List Operation) (tid createOpId : String) : SlotOutcome TicketState :=
  let raw := reduceSlot (some createOpId) (stateSlotOps ops tid) (dismissedOpIds ops)
  if isClosedTicket ops tid then
    { raw with alternatives := [] }
  else
    raw

/-- Active lifecycle state for non-deleted ticket `tid` (`NPB1-REDUCE-003`). -/
def reduceTicketState (ops : List Operation) (tid createOpId : String)
    (initialState : TicketState) : TicketState :=
  if isClosedTicket ops tid then
    .closed
  else
    match (reduceStateSlot ops tid createOpId).winningEnd with
    | some w => w.payload
    | none => initialState


/-! ### Scalar Fields (`NPB1-REDUCE-002`, `NPB1-REDUCE-008`) -/

/-- Reduce one scalar field slot `(tid, fn)` via the generic slot engine (`NPB1-REDUCE-002`). -/
def reduceFieldSlot (ops : List Operation) (tid createOpId : String) (fn : FieldName) :
    SlotOutcome FieldPayload :=
  reduceSlot (some createOpId) (fieldSlotOps ops tid fn) (dismissedOpIds ops)

/-- Reduced outcomes for all five scalar fields of a ticket. -/
structure ScalarFieldSlots where
  title : SlotOutcome FieldPayload
  description : SlotOutcome FieldPayload
  acceptanceCriteria : SlotOutcome FieldPayload
  priority : SlotOutcome FieldPayload
  parent : SlotOutcome FieldPayload
  deriving DecidableEq, Repr

/-- Active `title` for a non-deleted ticket (`NPB1-REDUCE-002`). -/
def reduceTitle (ops : List Operation) (tid createOpId initial : String) : String :=
  match (reduceFieldSlot ops tid createOpId .title).winningEnd with
  | some w =>
    match w.payload with
    | .title v => v
    | _ => initial
  | none => initial

/-- Active `description` for a non-deleted ticket (`NPB1-REDUCE-002`). -/
def reduceDescription (ops : List Operation) (tid createOpId initial : String) : String :=
  match (reduceFieldSlot ops tid createOpId .description).winningEnd with
  | some w =>
    match w.payload with
    | .description v => v
    | _ => initial
  | none => initial

/-- Active `acceptance_criteria` for a non-deleted ticket (`NPB1-REDUCE-002`). -/
def reduceAcceptanceCriteria (ops : List Operation) (tid createOpId initial : String) : String :=
  match (reduceFieldSlot ops tid createOpId .acceptanceCriteria).winningEnd with
  | some w =>
    match w.payload with
    | .acceptanceCriteria v => v
    | _ => initial
  | none => initial

/-- Active `priority` for a non-deleted ticket (`NPB1-REDUCE-002`). -/
def reducePriority (ops : List Operation) (tid createOpId : String) (initial : Priority) :
    Priority :=
  match (reduceFieldSlot ops tid createOpId .priority).winningEnd with
  | some w =>
    match w.payload with
    | .priority v => v
    | _ => initial
  | none => initial

/-- Active `parent` for a non-deleted ticket (`NPB1-REDUCE-002`). -/
def reduceParent (ops : List Operation) (tid createOpId : String) (initial : Option String) :
    Option String :=
  match (reduceFieldSlot ops tid createOpId .parent).winningEnd with
  | some w =>
    match w.payload with
    | .parent v => v
    | _ => initial
  | none => initial


/-! ### Labels (`NPB1-REDUCE-004`, `NPB1-REDUCE-008`) -/

/-- Active materialized label preserving the winning operation's original key casing. -/
structure ReducedLabel where
  keyLower : String
  key : String
  value : String
  deriving DecidableEq, Repr

/-- Canonical sorted list of lowercase-folded label keys written on ticket `tid`. -/
def labelKeysForTicket (ops : List Operation) (tid : String) : List String :=
  sortUniqueStrings <| ops.filterMap fun op =>
    match op.scope, op.payload with
    | .ticket t, .labelSet k _ => if t = tid then some (asciiLower k) else none
    | .ticket t, .labelRemove k => if t = tid then some (asciiLower k) else none
    | _, _ => none

/-- Reduce label slot `(tid, keyLower)` via the generic slot engine (`NPB1-REDUCE-004`). -/
def reduceLabelSlot (ops : List Operation) (tid createOpId keyLower : String) :
    SlotOutcome LabelWrite :=
  reduceSlot (some createOpId) (labelSlotOps ops tid keyLower) (dismissedOpIds ops)

/-- Active label for `(tid, keyLower)`: present iff winning end is `label_set`, preserving casing. -/
def reduceLabelForKey (ops : List Operation) (tid createOpId keyLower : String) :
    Option ReducedLabel :=
  match (reduceLabelSlot ops tid createOpId keyLower).winningEnd with
  | some w =>
    match w.payload with
    | .set origKey val => some { keyLower := keyLower, key := origKey, value := val }
    | .remove _ => none
  | none => none

/-- Canonical list of active labels on ticket `tid`, sorted by lowercase-folded key. -/
def reduceLabelsForTicket (ops : List Operation) (tid createOpId : String) : List ReducedLabel :=
  (labelKeysForTicket ops tid).filterMap (reduceLabelForKey ops tid createOpId)

/-- Canonical list of label slot outcomes on ticket `tid`, sorted by lowercase-folded key. -/
def reduceLabelSlotsForTicket (ops : List Operation) (tid createOpId : String) :
    List (String × SlotOutcome LabelWrite) :=
  (labelKeysForTicket ops tid).map fun kl => (kl, reduceLabelSlot ops tid createOpId kl)


/-! ### Pair-Scoped Relationships (`NPB1-REDUCE-005`, `NPB1-REDUCE-008`) -/

/-- Canonical sorted list of pairs having at least one `blocking_set` operation. -/
def blockingPairs (ops : List Operation) : List Endpoints :=
  sortUniqueEndpoints <| ops.filterMap fun op =>
    match op.scope, op.payload with
    | .pair ep, .blockingSet _ => some ep
    | _, _ => none

/-- Canonical sorted list of pairs having at least one `related_set` operation. -/
def relatedPairs (ops : List Operation) : List Endpoints :=
  sortUniqueEndpoints <| ops.filterMap fun op =>
    match op.scope, op.payload with
    | .pair ep, .relatedSet _ => some ep
    | _, _ => none

/-- Symmetric endpoint-deletion predicate for canonical pair `{A, B}` (`NPB1-REDUCE-005`, `008`). -/
def isEndpointDeleted (ops : List Operation) (ep : Endpoints) : Bool :=
  isDeletedTicket ops ep.ticketA || isDeletedTicket ops ep.ticketB

/--
Reduce blocking slot `{A, B}` rooted at `∅` (`NPB1-REDUCE-005`, `NPB1-REDUCE-008` item 3):
deleting either endpoint suppresses alternatives symmetrically.
-/
def reduceBlockingSlot (ops : List Operation) (ep : Endpoints) : SlotOutcome BlockingDirection :=
  let raw := reduceSlot none (blockingSlotOps ops ep) (dismissedOpIds ops)
  if isEndpointDeleted ops ep then
    { raw with alternatives := [] }
  else
    raw

/--
Reduce related-to slot `{A, B}` rooted at `∅` (`NPB1-REDUCE-005`, `NPB1-REDUCE-008` item 3):
deleting either endpoint suppresses alternatives symmetrically.
-/
def reduceRelatedSlot (ops : List Operation) (ep : Endpoints) : SlotOutcome RelatedState :=
  let raw := reduceSlot none (relatedSlotOps ops ep) (dismissedOpIds ops)
  if isEndpointDeleted ops ep then
    { raw with alternatives := [] }
  else
    raw

/--
Blocking relationship-set edge for canonical pair `ep` (`(blocked, blocker)`), retained
even when either endpoint is deleted (`NPB1-REDUCE-005`).
-/
def blockingEdgeForPair (ops : List Operation) (ep : Endpoints) : Option (String × String) :=
  match (reduceBlockingSlot ops ep).winningEnd with
  | some w =>
    match w.payload with
    | .aBlockedByB => some (ep.ticketA, ep.ticketB)
    | .bBlockedByA => some (ep.ticketB, ep.ticketA)
    | .none => none
  | none => none

/-- Full `blocked_by` relationship set (including edges with deleted endpoints, `NPB1-REDUCE-005`). -/
def blockingRelationshipSet (ops : List Operation) : List (String × String) :=
  sortUniqueStringPairs <| (blockingPairs ops).filterMap (blockingEdgeForPair ops)

/--
Related-to relationship-set edge for canonical pair `ep`, retained even when either endpoint
is deleted (`NPB1-REDUCE-005`).
-/
def relatedEdgeForPair (ops : List Operation) (ep : Endpoints) : Option Endpoints :=
  match (reduceRelatedSlot ops ep).winningEnd with
  | some w =>
    match w.payload with
    | .present => some ep
    | .absent => none
  | none => none

/-- Full `related_to` relationship set (including edges with deleted endpoints, `NPB1-REDUCE-005`). -/
def relatedRelationshipSet (ops : List Operation) : List Endpoints :=
  sortUniqueEndpoints <| (relatedPairs ops).filterMap (relatedEdgeForPair ops)

/-- Active `blocked_by` projection omitting edges where either endpoint is deleted (`NPB1-REDUCE-005`). -/
def activeBlockedBy (ops : List Operation) : List (String × String) :=
  (blockingRelationshipSet ops).filter fun p =>
    !(isDeletedTicket ops p.1 || isDeletedTicket ops p.2)

/-- Active `related_to` projection omitting edges where either endpoint is deleted (`NPB1-REDUCE-005`). -/
def activeRelated (ops : List Operation) : List Endpoints :=
  (relatedRelationshipSet ops).filter fun ep => !(isEndpointDeleted ops ep)

/-- Active `blocked_by` peer IDs for ticket `tid`, sorted ascending. -/
def ticketBlockedBy (ops : List Operation) (tid : String) : List String :=
  sortUniqueStrings <| (activeBlockedBy ops).filterMap fun p =>
    if p.1 = tid then some p.2 else none

/-- Active `blocks` peer IDs for ticket `tid`, sorted ascending. -/
def ticketBlocks (ops : List Operation) (tid : String) : List String :=
  sortUniqueStrings <| (activeBlockedBy ops).filterMap fun p =>
    if p.2 = tid then some p.1 else none

/-- Active `related_to` peer IDs for ticket `tid`, sorted ascending. -/
def ticketRelatedTo (ops : List Operation) (tid : String) : List String :=
  sortUniqueStrings <| (activeRelated ops).filterMap fun ep => ep.peer tid


/-! ### Comment Context Divergence (`NPB1-REDUCE-009`) -/

/--
Total, well-founded Causal Tree ancestor-or-self walk in a bundle operation set starting from
`cur` (`NPB1-REDUCE-009`). Follows `cur.causalParent` via `lookupBundleOp` only when the parent
has strictly smaller `hlc` (always true on `ValidOps` by `hlcParentMono`), terminating via
`(bundleStrictlyBefore ops cur.hlc).length` with zero `partial`.
-/
def bundleAncestorChainFrom (ops : List Operation) (cur : Operation) : List String :=
  cur.opId ::
    match cur.causalParent with
    | none => []
    | some pid =>
      match hLook : lookupBundleOp ops pid with
      | none => []
      | some parent =>
        if hLt : parent.hlc < cur.hlc then
          have _ : (bundleStrictlyBefore ops parent.hlc).length <
              (bundleStrictlyBefore ops cur.hlc).length :=
            bundleStrictlyBefore_length_lt (lookupBundleOp_mem hLook) hLt
          bundleAncestorChainFrom ops parent
        else
          []
termination_by (bundleStrictlyBefore ops cur.hlc).length

/--
Computable `Obs(c)` ancestor closure (`NPB1-REDUCE-009`): canonical deduplicated,
unsigned-UTF-8-sorted list of `op_id`s that equal or are Causal Tree ancestors of at least one
`op_id` in `observedSlotOps`.
-/
def obsOpIds (ops : List Operation) (observedSlotOps : List String) : List String :=
  sortUniqueStrings <| observedSlotOps.flatMap fun rid =>
    match lookupBundleOp ops rid with
    | some ref => bundleAncestorChainFrom ops ref
    | none => []

/-- `Obs(c)` for a `comment_add` operation `c` (`NPB1-REDUCE-009`); empty for other `op_type`s. -/
def commentObsOpIds (ops : List Operation) (c : Operation) : List String :=
  match c.payload with
  | .commentAdd _ _ observed => obsOpIds ops observed
  | _ => []

/-- Canonical slot identifier for a scalar field (`NPB1-REDUCE-009`). -/
def fieldSlotId : FieldName → String
  | .title => "field:title"
  | .description => "field:description"
  | .acceptanceCriteria => "field:acceptance_criteria"
  | .priority => "field:priority"
  | .parent => "field:parent"

/-- All five scalar field names (`NPB1-MODEL-004`). -/
def allFieldNames : List FieldName :=
  [.title, .description, .acceptanceCriteria, .priority, .parent]

/-- Whether `oid` lies on a slot outcome's winning path (`SlotOutcome.winningPath`). -/
def opIdOnWinningPath {α : Type} (outcome : SlotOutcome α) (oid : String) : Bool :=
  outcome.winningPath.any (fun s => decide (s.opId = oid))

/-- Whether `observedSlotOps` directly contains any `state_set("closed")` targeting `tid`. -/
def hasClosedStateInObserved (ops : List Operation) (tid : String)
    (observedSlotOps : List String) : Bool :=
  observedSlotOps.any fun rid =>
    match lookupBundleOp ops rid with
    | some ref => ref.isStateCloseFor tid
    | none => false

/--
Part 1 of `NPB1-REDUCE-009` (observed overridden or terminated context) for one referenced
`op_id` in `c.payload.observed_slot_ops`.
-/
def divergedSlotForObservedRef (ops : List Operation) (tid createOpId : String)
    (hasClosedObs : Bool) (rid : String) : Option String :=
  match lookupBundleOp ops rid with
  | none => none
  | some ref =>
    match ref.scope, ref.payload with
    | .ticket t, .fieldUpdate upd =>
      if t = tid ∧ !opIdOnWinningPath (reduceFieldSlot ops tid createOpId upd.field) ref.opId then
        some (fieldSlotId upd.field)
      else
        none
    | .ticket t, .labelSet k _ =>
      let kl := asciiLower k
      if t = tid ∧ !opIdOnWinningPath (reduceLabelSlot ops tid createOpId kl) ref.opId then
        some ("label:" ++ kl)
      else
        none
    | .ticket t, .labelRemove k =>
      let kl := asciiLower k
      if t = tid ∧ !opIdOnWinningPath (reduceLabelSlot ops tid createOpId kl) ref.opId then
        some ("label:" ++ kl)
      else
        none
    | .ticket t, .stateSet st =>
      if t = tid ∧ st ≠ .closed then
        let closedWithoutObs := isClosedTicket ops tid && !hasClosedObs
        let notOnWin := !opIdOnWinningPath (reduceStateSlot ops tid createOpId) ref.opId
        if closedWithoutObs || notOnWin then
          some "state"
        else
          none
      else
        none
    | .pair ep, .blockingSet dir =>
      match ep.peer tid with
      | none => none
      | some peer =>
        let diverged :=
          if isDeletedTicket ops peer then
            decide (dir ≠ .none)
          else
            !opIdOnWinningPath (reduceBlockingSlot ops ep) ref.opId
        if diverged then some ("blocking:" ++ peer) else none
    | .pair ep, .relatedSet st =>
      match ep.peer tid with
      | none => none
      | some peer =>
        let diverged :=
          if isDeletedTicket ops peer then
            decide (st = .present)
          else
            !opIdOnWinningPath (reduceRelatedSlot ops ep) ref.opId
        if diverged then some ("related_to:" ++ peer) else none
    | _, _ => none

/-- Part 1 of `NPB1-REDUCE-009`: observed overridden or terminated context slot identifiers. -/
def observedDivergedSlots (ops : List Operation) (tid createOpId : String)
    (observedSlotOps : List String) : List String :=
  let hasClosedObs := hasClosedStateInObserved ops tid observedSlotOps
  observedSlotOps.filterMap (divergedSlotForObservedRef ops tid createOpId hasClosedObs)

/--
Whether a slot outcome has any winning-path operation `w` outside `obs` with `w.hlc < cHlc`
(`NPB1-REDUCE-009` Part 2).
-/
def hasUnobservedEarlierWinningWrite {α : Type} (outcome : SlotOutcome α)
    (obs : List String) (cHlc : HLC) : Bool :=
  outcome.winningPath.any fun w =>
    decide (w.opId ∉ obs ∧ w.hlc < cHlc)

/-- Part 2 (`NPB1-REDUCE-009`): scalar field slots with an unobserved earlier winning write. -/
def unobservedFieldDivergedSlots (ops : List Operation) (tid createOpId : String)
    (cHlc : HLC) (obs : List String) : List String :=
  allFieldNames.filterMap fun fn =>
    if hasUnobservedEarlierWinningWrite (reduceFieldSlot ops tid createOpId fn) obs cHlc then
      some (fieldSlotId fn)
    else
      none

/-- Part 2 (`NPB1-REDUCE-009`): label slots with an unobserved earlier winning write. -/
def unobservedLabelDivergedSlots (ops : List Operation) (tid createOpId : String)
    (cHlc : HLC) (obs : List String) : List String :=
  (labelKeysForTicket ops tid).filterMap fun kl =>
    if hasUnobservedEarlierWinningWrite (reduceLabelSlot ops tid createOpId kl) obs cHlc then
      some ("label:" ++ kl)
    else
      none

/--
Part 2 (`NPB1-REDUCE-009`): lifecycle state slot divergence (earliest-`state_set("closed")`
HLC rule when closed; winning-path unobserved earlier write otherwise).
-/
def unobservedStateDivergedSlots (ops : List Operation) (tid createOpId : String)
    (cHlc : HLC) (observedSlotOps obs : List String) : List String :=
  if isClosedTicket ops tid then
    let hasClosedObs := hasClosedStateInObserved ops tid observedSlotOps
    match earliestCloseHlc ops tid with
    | some closeHlc =>
      if !hasClosedObs && decide (closeHlc < cHlc) then ["state"] else []
    | none => []
  else
    if hasUnobservedEarlierWinningWrite (reduceStateSlot ops tid createOpId) obs cHlc then
      ["state"]
    else
      []

/--
Part 2 (`NPB1-REDUCE-009`): blocking relationship slots with a non-deleted peer and an
unobserved earlier winning write.
-/
def unobservedBlockingDivergedSlots (ops : List Operation) (tid : String)
    (cHlc : HLC) (obs : List String) : List String :=
  (blockingPairs ops).filterMap fun ep =>
    match ep.peer tid with
    | none => none
    | some peer =>
      if !isDeletedTicket ops peer &&
          hasUnobservedEarlierWinningWrite (reduceBlockingSlot ops ep) obs cHlc then
        some ("blocking:" ++ peer)
      else
        none

/--
Part 2 (`NPB1-REDUCE-009`): related-to relationship slots with a non-deleted peer and an
unobserved earlier winning write.
-/
def unobservedRelatedDivergedSlots (ops : List Operation) (tid : String)
    (cHlc : HLC) (obs : List String) : List String :=
  (relatedPairs ops).filterMap fun ep =>
    match ep.peer tid with
    | none => none
    | some peer =>
      if !isDeletedTicket ops peer &&
          hasUnobservedEarlierWinningWrite (reduceRelatedSlot ops ep) obs cHlc then
        some ("related_to:" ++ peer)
      else
        none

/--
Part 2 of `NPB1-REDUCE-009` (unobserved earlier winning writes / causal timeline inversion),
including the `"closed"` earliest-HLC rule and non-deleted peer restriction for relationships.
-/
def unobservedEarlierDivergedSlots (ops : List Operation) (tid createOpId : String)
    (cHlc : HLC) (observedSlotOps : List String) (obs : List String) : List String :=
  unobservedFieldDivergedSlots ops tid createOpId cHlc obs ++
    unobservedLabelDivergedSlots ops tid createOpId cHlc obs ++
    unobservedStateDivergedSlots ops tid createOpId cHlc observedSlotOps obs ++
    unobservedBlockingDivergedSlots ops tid cHlc obs ++
    unobservedRelatedDivergedSlots ops tid cHlc obs

/--
Raw possibly diverged slot set for comment `c` on `(tid, createOpId)` (`NPB1-REDUCE-009`),
deduplicated and sorted ascending in unsigned UTF-8/ASCII byte order before applying dismissal.
-/
def rawPossiblyDivergedSlots (ops : List Operation) (tid createOpId : String)
    (cHlc : HLC) (observedSlotOps : List String) : List String :=
  let obs := obsOpIds ops observedSlotOps
  sortUniqueStrings
    (observedDivergedSlots ops tid createOpId observedSlotOps ++
      unobservedEarlierDivergedSlots ops tid createOpId cHlc observedSlotOps obs)

/--
Computable `possibly_diverged_slots` for an active `comment_add` operation `c` on
`(tid, createOpId)` (`NPB1-REDUCE-009`): empty when `c.opId` is dismissed by a `branch_dismiss`
or when no slot diverged; otherwise deduplicated and sorted ascending in unsigned ASCII/UTF-8
byte order. Returns `[]` if `c` is not a `comment_add`.
-/
def computePossiblyDivergedSlots (ops : List Operation) (tid createOpId : String)
    (c : Operation) : List String :=
  match c.payload with
  | .commentAdd _ _ observed =>
    if c.opId ∈ dismissedOpIds ops then
      []
    else
      rawPossiblyDivergedSlots ops tid createOpId c.hlc observed
  | _ => []


/-! ### Grow-Only Comments & Audit History (`NPB1-REDUCE-006`, `NPB1-REDUCE-009`) -/

/--
Reduced comment record (`NPB1-REDUCE-006` item 1, `NPB1-REDUCE-009`), including
`possiblyDivergedSlots`.
-/
structure ReducedComment where
  commentId : String
  opId : String
  author : String
  body : String
  createdAtMs : Nat
  observedSlotOps : List String
  possiblyDivergedSlots : List String
  stamp : Stamp
  deriving DecidableEq, Repr

/-- Strict comment sort order `(wall_time_ms, hlc.physical_ms, hlc.logical_counter, replica_id, op_id)`. -/
def commentOrderLt (a b : ReducedComment) : Prop :=
  a.createdAtMs < b.createdAtMs ∨ (a.createdAtMs = b.createdAtMs ∧ a.stamp < b.stamp)

/-- Computable comment sort comparison (`NPB1-REDUCE-006` item 1). -/
def commentOrderCompare (a b : ReducedComment) : Ordering :=
  match Ord.compare a.createdAtMs b.createdAtMs with
  | .lt => .lt
  | .gt => .gt
  | .eq => Stamp.compare a.stamp b.stamp

theorem commentOrderLt_irrefl (a : ReducedComment) : ¬ commentOrderLt a a := by
  intro h
  cases h with
  | inl hW => exact Nat.lt_irrefl _ hW
  | inr hS => exact Stamp.lt_irrefl _ hS.2

theorem commentOrderLt_trans {a b c : ReducedComment}
    (hab : commentOrderLt a b) (hbc : commentOrderLt b c) : commentOrderLt a c := by
  cases hab with
  | inl hW1 =>
    cases hbc with
    | inl hW2 => exact Or.inl (Nat.lt_trans hW1 hW2)
    | inr hS2 => exact Or.inl (by rw [← hS2.1]; exact hW1)
  | inr hS1 =>
    cases hbc with
    | inl hW2 => exact Or.inl (by rw [hS1.1]; exact hW2)
    | inr hS2 => exact Or.inr ⟨hS1.1.trans hS2.1, Stamp.lt_trans hS1.2 hS2.2⟩

theorem commentOrderCompare_eq_lt_iff {a b : ReducedComment} :
    commentOrderCompare a b = .lt ↔ commentOrderLt a b := by
  unfold commentOrderCompare commentOrderLt
  cases hW : Ord.compare a.createdAtMs b.createdAtMs
  · simp [Nat.compare_eq_lt.mp hW]
  · have hEq := Nat.compare_eq_eq.mp hW
    constructor
    · intro hS; exact Or.inr ⟨hEq, Stamp.compare_eq_lt_iff.mp hS⟩
    · intro hlt
      cases hlt with
      | inl h => exact absurd h (by rw [hEq]; exact Nat.lt_irrefl _)
      | inr h => exact Stamp.compare_eq_lt_iff.mpr h.2
  · have hGt := Nat.compare_eq_gt.mp hW
    constructor
    · intro h; cases h
    · intro hlt
      cases hlt with
      | inl h => exact absurd h (Nat.lt_asymm hGt)
      | inr h => exact absurd hGt (by rw [h.1]; exact Nat.lt_irrefl _)

theorem commentOrderCompare_eq_gt_iff {a b : ReducedComment} :
    commentOrderCompare a b = .gt ↔ commentOrderLt b a := by
  unfold commentOrderCompare commentOrderLt
  cases hW : Ord.compare a.createdAtMs b.createdAtMs
  · have hLt := Nat.compare_eq_lt.mp hW
    constructor
    · intro h; cases h
    · intro hgt
      cases hgt with
      | inl h => exact absurd h (Nat.lt_asymm hLt)
      | inr h => exact absurd hLt (by rw [h.1]; exact Nat.lt_irrefl _)
  · have hEq := Nat.compare_eq_eq.mp hW
    constructor
    · intro hS; exact Or.inr ⟨hEq.symm, Stamp.compare_eq_gt_iff.mp hS⟩
    · intro hgt
      cases hgt with
      | inl h => exact absurd h (by rw [hEq]; exact Nat.lt_irrefl _)
      | inr h => exact Stamp.compare_eq_gt_iff.mpr h.2
  · simp [Nat.compare_eq_gt.mp hW]

/-- Insert a `ReducedComment` in ascending `(wall_time_ms, stamp)` order. -/
def insertCommentByOrder (c : ReducedComment) : List ReducedComment → List ReducedComment
  | [] => [c]
  | x :: xs =>
    match commentOrderCompare c x with
    | .lt => c :: x :: xs
    | .eq => c :: x :: xs
    | .gt => x :: insertCommentByOrder c xs

/-- Sort `ReducedComment`s in ascending `(wall_time_ms, stamp)` order (`NPB1-REDUCE-006`). -/
def sortCommentsByOrder : List ReducedComment → List ReducedComment
  | [] => []
  | x :: xs => insertCommentByOrder x (sortCommentsByOrder xs)

theorem mem_insertCommentByOrder (c z : ReducedComment) (xs : List ReducedComment) :
    z ∈ insertCommentByOrder c xs ↔ z = c ∨ z ∈ xs := by
  induction xs with
  | nil => simp [insertCommentByOrder]
  | cons y ys ih =>
    unfold insertCommentByOrder
    cases commentOrderCompare c y
    · simp [List.mem_cons]
    · simp [List.mem_cons]
    · simp only [List.mem_cons, ih]
      constructor
      · intro h
        rcases h with rfl | rfl | h
        · exact Or.inr (Or.inl rfl)
        · exact Or.inl rfl
        · exact Or.inr (Or.inr h)
      · intro h
        rcases h with rfl | rfl | h
        · exact Or.inr (Or.inl rfl)
        · exact Or.inl rfl
        · exact Or.inr (Or.inr h)

theorem mem_sortCommentsByOrder (z : ReducedComment) (xs : List ReducedComment) :
    z ∈ sortCommentsByOrder xs ↔ z ∈ xs := by
  induction xs with
  | nil => simp [sortCommentsByOrder]
  | cons y ys ih =>
    unfold sortCommentsByOrder
    rw [mem_insertCommentByOrder, List.mem_cons, ih]

theorem pairwise_insertCommentByOrder {c : ReducedComment} {xs : List ReducedComment}
    (hSorted : xs.Pairwise commentOrderLt) (hFresh : ∀ x ∈ xs, c.stamp ≠ x.stamp) :
    (insertCommentByOrder c xs).Pairwise commentOrderLt := by
  induction xs with
  | nil => simp [insertCommentByOrder]
  | cons y ys ih =>
    unfold insertCommentByOrder
    have hYRel := (List.pairwise_cons.mp hSorted).1
    have hYSorted := (List.pairwise_cons.mp hSorted).2
    have hFreshTail : ∀ z ∈ ys, c.stamp ≠ z.stamp :=
      fun z hz => hFresh z (List.Mem.tail y hz)
    cases hCmp : commentOrderCompare c y
    · have hLt := commentOrderCompare_eq_lt_iff.mp hCmp
      refine List.pairwise_cons.mpr ⟨?_, hSorted⟩
      intro z hz
      cases hz with
      | head => exact hLt
      | tail _ hzTail => exact commentOrderLt_trans hLt (hYRel z hzTail)
    · exfalso
      unfold commentOrderCompare at hCmp
      cases hW : Ord.compare c.createdAtMs y.createdAtMs <;> simp [hW] at hCmp
      exact hFresh y (List.Mem.head ys) (Stamp.compare_eq_eq_iff.mp hCmp)
    · have hGt := commentOrderCompare_eq_gt_iff.mp hCmp
      refine List.pairwise_cons.mpr ⟨?_, ih hYSorted hFreshTail⟩
      intro z hz
      rw [mem_insertCommentByOrder] at hz
      cases hz with
      | inl hZC => rw [hZC]; exact hGt
      | inr hZYs => exact hYRel z hZYs

theorem pairwise_sortCommentsByOrder {xs : List ReducedComment}
    (hDistinct : (xs.map ReducedComment.stamp).Nodup) :
    (sortCommentsByOrder xs).Pairwise commentOrderLt := by
  induction xs with
  | nil => simp [sortCommentsByOrder]
  | cons y ys ih =>
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hDistinct
    refine pairwise_insertCommentByOrder (ih hDistinct.2) ?_
    intro x hx hStamp
    have hxMem := (mem_sortCommentsByOrder x ys).mp hx
    exact hDistinct.1 ⟨x, hxMem, hStamp.symm⟩

theorem insertCommentByOrder_map_of_preserves_order (f : ReducedComment → ReducedComment)
    (hCreated : ∀ r, (f r).createdAtMs = r.createdAtMs)
    (hStamp : ∀ r, (f r).stamp = r.stamp)
    (c : ReducedComment) (xs : List ReducedComment) :
    insertCommentByOrder (f c) (xs.map f) = (insertCommentByOrder c xs).map f := by
  induction xs with
  | nil => rfl
  | cons y ys ih =>
    simp only [List.map_cons, insertCommentByOrder]
    have hCmp : commentOrderCompare (f c) (f y) = commentOrderCompare c y := by
      unfold commentOrderCompare
      rw [hCreated c, hCreated y, hStamp c, hStamp y]
    rw [hCmp]
    cases commentOrderCompare c y <;> simp [ih]

theorem sortCommentsByOrder_map_of_preserves_order (f : ReducedComment → ReducedComment)
    (hCreated : ∀ r, (f r).createdAtMs = r.createdAtMs)
    (hStamp : ∀ r, (f r).stamp = r.stamp)
    (xs : List ReducedComment) :
    sortCommentsByOrder (xs.map f) = (sortCommentsByOrder xs).map f := by
  induction xs with
  | nil => rfl
  | cons y ys ih =>
    simp only [List.map_cons, sortCommentsByOrder, ih]
    exact insertCommentByOrder_map_of_preserves_order f hCreated hStamp y (sortCommentsByOrder ys)

/-- Canonical sorted list of distinct `comment_id`s targeting `tid`. -/
def commentIdsForTicket (ops : List Operation) (tid : String) : List String :=
  sortUniqueStrings <| ops.filterMap fun op =>
    match op.scope, op.payload with
    | .ticket t, .commentAdd cid _ _ => if t = tid then some cid else none
    | _, _ => none

/-- All `comment_add` operations targeting `tid` with the given `comment_id`. -/
def commentOpsForId (ops : List Operation) (tid cid : String) : List Operation :=
  ops.filter fun op =>
    match op.scope, op.payload with
    | .ticket t, .commentAdd c _ _ => decide (t = tid ∧ c = cid)
    | _, _ => false

/-- Winning `comment_add` operation for `(tid, cid)` by smallest 4-tuple stamp (`NPB1-REDUCE-006`). -/
def winningCommentOp (ops : List Operation) (tid cid : String) : Option Operation :=
  minOpByStamp (commentOpsForId ops tid cid)

/-- Convert a `comment_add` operation on `(tid, createOpId)` to a `ReducedComment`. -/
def toReducedComment (ops : List Operation) (tid createOpId : String) (op : Operation) :
    Option ReducedComment :=
  match op.payload with
  | .commentAdd cid body obs =>
    some
      { commentId := cid
        opId := op.opId
        author := op.author
        body := body
        createdAtMs := op.wallTimeMs
        observedSlotOps := obs
        possiblyDivergedSlots := computePossiblyDivergedSlots ops tid createOpId op
        stamp := op.stamp }
  | _ => none

/-- Active reduced comments for non-deleted ticket `tid` (`NPB1-REDUCE-006` item 1, `NPB1-REDUCE-009`). -/
def reduceCommentsForTicket (ops : List Operation) (tid createOpId : String) : List ReducedComment :=
  sortCommentsByOrder <|
    (commentIdsForTicket ops tid).filterMap fun cid =>
      (winningCommentOp ops tid cid).bind (toReducedComment ops tid createOpId)

/-- Ticket-perspective blocking direction for audit history (`NPB1-REDUCE-006` item 2). -/
inductive ProjectedBlockingDirection where
  | blockedBy
  | blocks
  | none
  deriving DecidableEq, Repr, Inhabited

/-- Ticket-perspective projected payload for an audit history entry (`NPB1-REDUCE-006` item 2). -/
inductive HistoryPayload where
  | ticketCreate
      (title : String)
      (description : String)
      (acceptanceCriteria : String)
      (priority : Priority)
      (state : TicketState)
      (parent : Option String)
  | fieldUpdate (update : FieldPayload)
  | stateSet (state : TicketState)
  | ticketDelete (observedLeafOps : List String)
  | labelSet (key : String) (value : String)
  | labelRemove (key : String)
  | blockingSet (targetId : String) (direction : ProjectedBlockingDirection)
  | relatedSet (targetId : String) (state : RelatedState)
  | commentAdd (commentId : String) (body : String) (observedSlotOps : List String)
  | branchDismiss (dismissedOpId : String)
  deriving DecidableEq, Repr

/-- One entry in a ticket's projected audit history (`NPB1-REDUCE-006` item 2). -/
structure HistoryEntry where
  opId : String
  author : String
  wallTimeMs : Nat
  opType : OpType
  payload : HistoryPayload
  deriving DecidableEq, Repr

/-- Project a pair-scoped `BlockingDirection` onto ticket `tid`'s perspective (`NPB1-REDUCE-006`). -/
def projectBlockingDirection (ep : Endpoints) (tid : String) (dir : BlockingDirection) :
    ProjectedBlockingDirection :=
  match dir with
  | .none => .none
  | .aBlockedByB => if tid = ep.ticketA then .blockedBy else .blocks
  | .bBlockedByA => if tid = ep.ticketB then .blockedBy else .blocks

/-- Project an operation onto ticket `tid`'s audit history, if it belongs to `tid`'s history. -/
def projectHistoryEntry (ops : List Operation) (tid : String) (op : Operation) :
    Option HistoryEntry :=
  match op.scope, op.payload with
  | .ticket t, .ticketCreate title desc ac prio st par =>
    if t = tid then
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .ticketCreate title desc ac prio st par }
    else none
  | .ticket t, .fieldUpdate upd =>
    if t = tid then
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .fieldUpdate upd }
    else none
  | .ticket t, .stateSet st =>
    if t = tid then
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .stateSet st }
    else none
  | .ticket t, .ticketDelete leaves =>
    if t = tid then
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .ticketDelete leaves }
    else none
  | .ticket t, .labelSet k v =>
    if t = tid then
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .labelSet k v }
    else none
  | .ticket t, .labelRemove k =>
    if t = tid then
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .labelRemove k }
    else none
  | .ticket t, .commentAdd cid body obs =>
    if t = tid then
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .commentAdd cid body obs }
    else none
  | .pair ep, .blockingSet dir =>
    match ep.peer tid with
    | some peer =>
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .blockingSet peer (projectBlockingDirection ep tid dir) }
    | none => none
  | .pair ep, .relatedSet st =>
    match ep.peer tid with
    | some peer =>
      some
        { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
          payload := .relatedSet peer st }
    | none => none
  | .none, .branchDismiss =>
    match op.causalParent with
    | some pid =>
      match lookupBundleOp ops pid with
      | some target =>
        if target.touchesTicket tid then
          some
            { opId := op.opId, author := op.author, wallTimeMs := op.wallTimeMs, opType := op.opType
              payload := .branchDismiss pid }
        else none
      | none => none
    | none => none
  | _, _ => none

/-- Ticket-perspective audit history in ascending 4-tuple operation stamp order (`NPB1-REDUCE-006`). -/
def reduceAuditHistory (ops : List Operation) (tid : String) : List HistoryEntry :=
  (sortOpsByStamp ops).filterMap (projectHistoryEntry ops tid)


/-! ### Materialized Ticket & Full Bundle Reduction (`NPB1-REDUCE-001`–`009`) -/

/-- Deterministically reduced state of a non-deleted ticket (`NPB1-REDUCE-001`–`006`, `008`–`009`). -/
structure MaterializedTicket where
  ticketId : String
  createOpId : String
  author : String
  createdAtMs : Nat
  title : String
  description : String
  acceptanceCriteria : String
  priority : Priority
  state : TicketState
  parent : Option String
  labels : List ReducedLabel
  blockedBy : List String
  blocks : List String
  relatedTo : List String
  comments : List ReducedComment
  auditHistory : List HistoryEntry
  fieldSlots : ScalarFieldSlots
  stateSlot : SlotOutcome TicketState
  labelSlots : List (String × SlotOutcome LabelWrite)
  deriving DecidableEq, Repr

/-- Reduce a single known, non-deleted ticket from `ops`. -/
def reduceTicket (ops : List Operation) (tid : String) : Option MaterializedTicket :=
  if isDeletedTicket ops tid then
    none
  else
    match findTicketCreate ops tid with
    | none => none
    | some tc =>
      match tc.payload with
      | .ticketCreate initTitle initDesc initAc initPrio initState initParent =>
        some
          { ticketId := tid
            createOpId := tc.opId
            author := tc.author
            createdAtMs := tc.wallTimeMs
            title := reduceTitle ops tid tc.opId initTitle
            description := reduceDescription ops tid tc.opId initDesc
            acceptanceCriteria := reduceAcceptanceCriteria ops tid tc.opId initAc
            priority := reducePriority ops tid tc.opId initPrio
            state := reduceTicketState ops tid tc.opId initState
            parent := reduceParent ops tid tc.opId initParent
            labels := reduceLabelsForTicket ops tid tc.opId
            blockedBy := ticketBlockedBy ops tid
            blocks := ticketBlocks ops tid
            relatedTo := ticketRelatedTo ops tid
            comments := reduceCommentsForTicket ops tid tc.opId
            auditHistory := reduceAuditHistory ops tid
            fieldSlots :=
              { title := reduceFieldSlot ops tid tc.opId .title
                description := reduceFieldSlot ops tid tc.opId .description
                acceptanceCriteria := reduceFieldSlot ops tid tc.opId .acceptanceCriteria
                priority := reduceFieldSlot ops tid tc.opId .priority
                parent := reduceFieldSlot ops tid tc.opId .parent }
            stateSlot := reduceStateSlot ops tid tc.opId
            labelSlots := reduceLabelSlotsForTicket ops tid tc.opId }
      | _ => none

/-- Full deterministically reduced bundle state (`NPB1-REDUCE-001`–`009`). -/
structure ReducedState where
  operations : List Operation
  knownTicketIds : List String
  deletedTicketIds : List String
  tickets : List MaterializedTicket
  blockingRelationshipSet : List (String × String)
  relatedRelationshipSet : List Endpoints
  activeBlockedBy : List (String × String)
  activeRelated : List Endpoints
  blockingSlots : List (Endpoints × SlotOutcome BlockingDirection)
  relatedSlots : List (Endpoints × SlotOutcome RelatedState)
  dismissedOpIds : List String
  earliestCloseOps : List (String × Operation)
  deriving DecidableEq, Repr

/--
Total, computable, zero-`partial` deterministic Causal Tree reduction of a deduplicated
operation set (`NPB1-REDUCE-001`–`006`, `NPB1-REDUCE-008`–`009`).
-/
def reduceOps (ops : List Operation) : ReducedState where
  operations := sortOpsByStamp ops
  knownTicketIds := knownTicketIds ops
  deletedTicketIds := deletedTicketIds ops
  tickets := (activeTicketIds ops).filterMap (reduceTicket ops)
  blockingRelationshipSet := blockingRelationshipSet ops
  relatedRelationshipSet := relatedRelationshipSet ops
  activeBlockedBy := activeBlockedBy ops
  activeRelated := activeRelated ops
  blockingSlots := (blockingPairs ops).map fun ep => (ep, reduceBlockingSlot ops ep)
  relatedSlots := (relatedPairs ops).map fun ep => (ep, reduceRelatedSlot ops ep)
  dismissedOpIds := dismissedOpIds ops
  earliestCloseOps := allEarliestCloseOps ops

/-- Reduce a logical `Bundle` after deduplicating identical `op_id` entries (`NPB1-VALID-003`). -/
def reduceBundle (b : Bundle) : ReducedState :=
  reduceOps (dedupBundleOps b.operations)

#print axioms minOpByStamp_eq_of_mem_iff
#print axioms pairwise_sortCommentsByOrder
#print axioms sortCommentsByOrder_map_of_preserves_order
#print axioms isClosedTicket_eq_true_iff

end Nitpicking.BundleV1
