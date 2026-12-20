import Nitpicking.BundleV1.Stamp

/-!
Generic polymorphic Causal Tree slot (`NPB1-MODEL-004`, `NPB1-VALID-002`, `NPB1-REDUCE-007`,
`NPB1-REDUCE-008`) over an abstract payload type `α`.
-/

namespace Nitpicking.BundleV1

/-! ### Core Types & Lookup -/

/--
An operation targeting a single generic Causal Tree slot with abstract payload `α`.
-/
structure SlotOp (α : Type) where
  stamp : Stamp
  causalParent : Option String
  payload : α
  deriving DecidableEq, Repr

/-- Operation identifier (`op_id`) of a `SlotOp`. -/
def SlotOp.opId {α : Type} (op : SlotOp α) : String :=
  op.stamp.opId

/-- Hybrid Logical Clock pair of a `SlotOp`. -/
def SlotOp.hlc {α : Type} (op : SlotOp α) : HLC :=
  op.stamp.hlc

/-- Originating replica identifier of a `SlotOp`. -/
def SlotOp.replicaId {α : Type} (op : SlotOp α) : String :=
  op.stamp.replicaId

/-- Look up an operation by `op_id` in an operation list. -/
def lookupOp {α : Type} (ops : List (SlotOp α)) (id : String) : Option (SlotOp α) :=
  match ops with
  | [] => none
  | op :: rest =>
    if op.opId = id then some op else lookupOp rest id

theorem lookupOp_mem {α : Type} {ops : List (SlotOp α)} {id : String} {op : SlotOp α}
    (h : lookupOp ops id = some op) : op ∈ ops := by
  induction ops with
  | nil => simp [lookupOp] at h
  | cons x xs ih =>
    unfold lookupOp at h
    split at h
    · cases h
      exact List.Mem.head xs
    · exact List.Mem.tail x (ih h)

theorem lookupOp_opId {α : Type} {ops : List (SlotOp α)} {id : String} {op : SlotOp α}
    (h : lookupOp ops id = some op) : op.opId = id := by
  induction ops with
  | nil => simp [lookupOp] at h
  | cons x xs ih =>
    unfold lookupOp at h
    split at h
    · next hEq =>
      cases h
      exact hEq
    · exact ih h

theorem lookupOp_eq_some_of_mem {α : Type} {ops : List (SlotOp α)} {op : SlotOp α}
    (hMem : op ∈ ops) (hNoConflict : ∀ a ∈ ops, ∀ b ∈ ops, a.opId = b.opId → a = b) :
    lookupOp ops op.opId = some op := by
  induction ops with
  | nil => cases hMem
  | cons x xs ih =>
    unfold lookupOp
    split
    · next hEq =>
      have hX : x = op := hNoConflict x (List.Mem.head xs) op hMem hEq
      simp [hX]
    · next hNe =>
      cases hMem with
      | head => exact absurd rfl hNe
      | tail _ hTail =>
        exact ih hTail (fun a ha b hb => hNoConflict a (List.Mem.tail x ha) b (List.Mem.tail x hb))


/-! ### Validity & Acyclicity (`NPB1-VALID-002` items 3 & 7, `NPB1-VALID-003`) -/

/-- Every operation in `ops` has a distinct `op_id`. -/
def UniqueOpIds {α : Type} (ops : List (SlotOp α)) : Prop :=
  (ops.map SlotOp.opId).Nodup

/-- No two entries in `ops` share an `op_id` with different content (`NPB1-VALID-003`). -/
def NoConflictingOpId {α : Type} (ops : List (SlotOp α)) : Prop :=
  ∀ a ∈ ops, ∀ b ∈ ops, a.opId = b.opId → a = b

theorem UniqueOpIds.nodup {α : Type} {ops : List (SlotOp α)} (h : UniqueOpIds ops) :
    ops.Nodup := by
  induction ops with
  | nil => simp
  | cons x xs ih =>
    unfold UniqueOpIds at h
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at h
    refine List.nodup_cons.mpr ⟨?_, ih h.2⟩
    intro hx
    exact h.1 ⟨x, hx, rfl⟩

theorem UniqueOpIds.eq_of_opId_eq {α : Type} {ops : List (SlotOp α)}
    (h : UniqueOpIds ops) {a b : SlotOp α} (ha : a ∈ ops) (hb : b ∈ ops)
    (hId : a.opId = b.opId) : a = b := by
  induction ops with
  | nil => cases ha
  | cons x xs ih =>
    unfold UniqueOpIds at h
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at h
    have hTail : UniqueOpIds xs := h.2
    cases ha with
    | head =>
      cases hb with
      | head => rfl
      | tail _ hbTail =>
        exact absurd ⟨b, hbTail, hId.symm⟩ h.1
    | tail _ haTail =>
      cases hb with
      | head =>
        exact absurd ⟨a, haTail, hId⟩ h.1
      | tail _ hbTail =>
        exact ih hTail haTail hbTail

theorem UniqueOpIds.noConflicting {α : Type} {ops : List (SlotOp α)} (h : UniqueOpIds ops) :
    NoConflictingOpId ops :=
  fun _ ha _ hb hId => h.eq_of_opId_eq ha hb hId

theorem UniqueOpIds.eq_of_stamp_eq {α : Type} {ops : List (SlotOp α)}
    (h : UniqueOpIds ops) {a b : SlotOp α} (ha : a ∈ ops) (hb : b ∈ ops)
    (hStamp : a.stamp = b.stamp) : a = b :=
  h.eq_of_opId_eq ha hb (congrArg Stamp.opId hStamp)

theorem UniqueOpIds.stamp_ne_of_ne {α : Type} {ops : List (SlotOp α)}
    (h : UniqueOpIds ops) {a b : SlotOp α} (ha : a ∈ ops) (hb : b ∈ ops)
    (hne : a ≠ b) : a.stamp ≠ b.stamp :=
  fun hStamp => hne (h.eq_of_stamp_eq ha hb hStamp)

theorem UniqueOpIds.of_perm {α : Type} {xs ys : List (SlotOp α)}
    (hPerm : xs.Perm ys) (h : UniqueOpIds xs) : UniqueOpIds ys := by
  unfold UniqueOpIds at h ⊢
  exact (hPerm.map SlotOp.opId).nodup_iff.mp h

theorem UniqueOpIds.cons_of_fresh {α : Type} {x : SlotOp α} {xs : List (SlotOp α)}
    (hFresh : ∀ op ∈ xs, op.opId ≠ x.opId) (hXs : UniqueOpIds xs) :
    UniqueOpIds (x :: xs) := by
  unfold UniqueOpIds at hXs ⊢
  simp only [List.map_cons, List.nodup_cons, List.mem_map]
  refine ⟨?_, hXs⟩
  intro ⟨op, hMem, hEq⟩
  exact hFresh op hMem hEq

/--
Structural validity of a slot operation set rooted at `root` (`none` for `∅`, or
`some createOpId` for a ticket's `ticket_create`), capturing unique `op_id`,
root disjointness, parent existence, and strict causal HLC monotonicity
(`NPB1-VALID-002` items 1, 2, 3, and 7).
-/
structure ValidSlotOps {α : Type} (root : Option String) (ops : List (SlotOp α)) : Prop where
  uniqueOpId : UniqueOpIds ops
  rootDisjoint : ∀ op ∈ ops, some op.opId ≠ root
  parentExists : ∀ op ∈ ops, op.causalParent = root ∨ ∃ p ∈ ops, op.causalParent = some p.opId
  hlcMonotonic : ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId → p.hlc < op.hlc

theorem ValidSlotOps.of_mem_iff {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValid : ValidSlotOps root xs) (hUniq : UniqueOpIds ys)
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) : ValidSlotOps root ys where
  uniqueOpId := hUniq
  rootDisjoint op hOp := hValid.rootDisjoint op ((hMem op).mpr hOp)
  parentExists op hOp := by
    rcases hValid.parentExists op ((hMem op).mpr hOp) with hRoot | ⟨p, hpMem, hpEq⟩
    · exact Or.inl hRoot
    · exact Or.inr ⟨p, (hMem p).mp hpMem, hpEq⟩
  hlcMonotonic op hOp p hp hPar :=
    hValid.hlcMonotonic op ((hMem op).mpr hOp) p ((hMem p).mpr hp) hPar

theorem ValidSlotOps.of_perm {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValid : ValidSlotOps root xs) (hPerm : xs.Perm ys) : ValidSlotOps root ys :=
  ValidSlotOps.of_mem_iff hValid (hValid.uniqueOpId.of_perm hPerm) (fun _ => hPerm.mem_iff)

/-- Direct causal-parent edge inside `ops`. -/
def ParentEdge {α : Type} (ops : List (SlotOp α)) (child parent : SlotOp α) : Prop :=
  child ∈ ops ∧ parent ∈ ops ∧ child.causalParent = some parent.opId

/-- Transitive causal-ancestor relation (`IsAncestor ops ancestor desc` means `ancestor` is a strict ancestor of `desc`). -/
inductive IsAncestor {α : Type} (ops : List (SlotOp α)) : SlotOp α → SlotOp α → Prop where
  | single {a b : SlotOp α} : ParentEdge ops b a → IsAncestor ops a b
  | trans {a b c : SlotOp α} : ParentEdge ops c b → IsAncestor ops a b → IsAncestor ops a c

theorem hlc_lt_of_isAncestor {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {a b : SlotOp α} (hAncestor : IsAncestor ops a b) :
    a.hlc < b.hlc := by
  induction hAncestor with
  | single hEdge =>
    exact hValid.hlcMonotonic _ hEdge.1 _ hEdge.2.1 hEdge.2.2
  | trans hEdge _ ih =>
    exact HLC.lt_trans ih (hValid.hlcMonotonic _ hEdge.1 _ hEdge.2.1 hEdge.2.2)

/-- Strict HLC monotonicity implies Causal Tree acyclicity (`NPB1-VALID-002` items 3 and 7). -/
theorem acyclic_of_hlcMonotonic {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (op : SlotOp α) : ¬ IsAncestor ops op op := by
  intro hCycle
  exact HLC.lt_irrefl op.hlc (hlc_lt_of_isAncestor hValid hCycle)

/-- Reachability of the slot root `root` by following `causalParent` links. -/
inductive ReachesRoot {α : Type} (root : Option String) (ops : List (SlotOp α)) :
    SlotOp α → Prop where
  | atRoot {op : SlotOp α} : op ∈ ops → op.causalParent = root → ReachesRoot root ops op
  | step {op p : SlotOp α} :
      op ∈ ops → p ∈ ops → op.causalParent = some p.opId →
      ReachesRoot root ops p → ReachesRoot root ops op

/-! ### Filter Cardinality Helpers for Well-Founded Termination -/

theorem length_filter_le_of_imp {α : Type} (p q : α → Bool) (xs : List α)
    (hImp : ∀ x ∈ xs, p x = true → q x = true) :
    (xs.filter p).length ≤ (xs.filter q).length := by
  induction xs with
  | nil => simp
  | cons x rest ih =>
    have hRest : ∀ y ∈ rest, p y = true → q y = true :=
      fun y hy => hImp y (List.Mem.tail x hy)
    have ih' := ih hRest
    simp only [List.filter_cons]
    cases hp : p x
    · cases hq : q x
      · exact ih'
      · simp only
        exact Nat.le_succ_of_le ih'
    · have hq : q x = true := hImp x (List.Mem.head rest) hp
      simp [hq, ih']

theorem length_filter_lt_of_imp {α : Type} (p q : α → Bool) (xs : List α)
    (w : α) (hwMem : w ∈ xs) (hpw : p w = false) (hqw : q w = true)
    (hImp : ∀ x ∈ xs, p x = true → q x = true) :
    (xs.filter p).length < (xs.filter q).length := by
  induction xs with
  | nil => cases hwMem
  | cons x rest ih =>
    have hRest : ∀ y ∈ rest, p y = true → q y = true :=
      fun y hy => hImp y (List.Mem.tail x hy)
    cases hwMem with
    | head =>
      simp only [List.filter_cons, hpw, hqw]
      exact Nat.lt_succ_of_le (length_filter_le_of_imp p q rest hRest)
    | tail _ hTail =>
      have ih' := ih hTail hRest
      simp only [List.filter_cons]
      cases hp : p x
      · cases hq : q x
        · exact ih'
        · simp only
          exact Nat.lt_succ_of_lt ih'
      · have hq : q x = true := hImp x (List.Mem.head rest) hp
        simp [hq, ih']

/-- Operations in `ops` with strictly smaller `hlc` than `h`. -/
def strictlyBefore {α : Type} (ops : List (SlotOp α)) (h : HLC) : List (SlotOp α) :=
  ops.filter (fun op => decide (op.hlc < h))

theorem strictlyBefore_length_lt {α : Type} {ops : List (SlotOp α)} {cur prev : SlotOp α}
    (hMem : prev ∈ ops) (hLt : prev.hlc < cur.hlc) :
    (strictlyBefore ops prev.hlc).length < (strictlyBefore ops cur.hlc).length := by
  unfold strictlyBefore
  refine length_filter_lt_of_imp _ _ ops prev hMem ?_ ?_ ?_
  · simp [HLC.lt_irrefl]
  · simp [hLt]
  · intro x _ hx
    have hxLt : x.hlc < prev.hlc := of_decide_eq_true hx
    exact decide_eq_true (HLC.lt_trans hxLt hLt)

/--
Total well-founded parent chain from `cur` toward `root` (terminates by strictly
decreasing cardinality of operations with `hlc < cur.hlc`).
-/
def parentChain {α : Type} (ops : List (SlotOp α)) (cur : SlotOp α) : List (SlotOp α) :=
  match cur.causalParent with
  | none => [cur]
  | some pid =>
    match _hLook : lookupOp ops pid with
    | none => [cur]
    | some p =>
      if _hLt : p.hlc < cur.hlc then
        cur :: parentChain ops p
      else
        [cur]
termination_by (strictlyBefore ops cur.hlc).length
decreasing_by
  exact strictlyBefore_length_lt (lookupOp_mem _hLook) _hLt

theorem reachesRoot_of_valid_aux {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) :
    ∀ n (op : SlotOp α), (strictlyBefore ops op.hlc).length ≤ n → op ∈ ops →
      ReachesRoot root ops op := by
  intro n
  induction n with
  | zero =>
    intro op hLen hMem
    rcases hValid.parentExists op hMem with hRoot | ⟨p, hpMem, hpEq⟩
    · exact ReachesRoot.atRoot hMem hRoot
    · have hLt : p.hlc < op.hlc := hValid.hlcMonotonic op hMem p hpMem hpEq
      have hPos : 0 < (strictlyBefore ops op.hlc).length := by
        refine List.length_pos_of_mem (a := p) ?_
        unfold strictlyBefore
        exact List.mem_filter.mpr ⟨hpMem, decide_eq_true hLt⟩
      exact absurd (Nat.lt_of_lt_of_le hPos hLen) (Nat.lt_irrefl 0)
  | succ n ih =>
    intro op hLen hMem
    rcases hValid.parentExists op hMem with hRoot | ⟨p, hpMem, hpEq⟩
    · exact ReachesRoot.atRoot hMem hRoot
    · have hLt : p.hlc < op.hlc := hValid.hlcMonotonic op hMem p hpMem hpEq
      have hCardLt : (strictlyBefore ops p.hlc).length < (strictlyBefore ops op.hlc).length :=
        strictlyBefore_length_lt hpMem hLt
      have hPLen : (strictlyBefore ops p.hlc).length ≤ n :=
        Nat.le_of_lt_succ (Nat.lt_of_lt_of_le hCardLt hLen)
      exact ReachesRoot.step hMem hpMem hpEq (ih p hPLen hpMem)

/-- Every operation in a valid slot operation set reaches `root` (`NPB1-VALID-002` item 3). -/
theorem reachesRoot_of_valid {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {op : SlotOp α} (hMem : op ∈ ops) :
    ReachesRoot root ops op :=
  reachesRoot_of_valid_aux hValid (strictlyBefore ops op.hlc).length op (Nat.le_refl _) hMem

theorem parentChain_hlc_le_head {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (cur : SlotOp α) :
    ∀ x ∈ parentChain ops cur, x.hlc ≤ cur.hlc := by
  intro x hx
  rw [parentChain] at hx
  split at hx
  · simp at hx; subst hx; exact HLC.le_refl _
  · split at hx
    · simp at hx; subst hx; exact HLC.le_refl _
    · next _ _ p _ =>
      split at hx
      · next hLt =>
        simp only [List.mem_cons] at hx
        cases hx with
        | inl hEq => subst hEq; exact HLC.le_refl _
        | inr hTail =>
          exact HLC.le_trans (parentChain_hlc_le_head hValid p x hTail) (Or.inl hLt)
      · simp at hx; subst hx; exact HLC.le_refl _
termination_by (strictlyBefore ops cur.hlc).length
decreasing_by
  all_goals exact strictlyBefore_length_lt (lookupOp_mem ‹_›) ‹_›

theorem parentChain_nodup {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (cur : SlotOp α) :
    (parentChain ops cur).Nodup := by
  rw [parentChain]
  split
  · simp
  · split
    · simp
    · next _ _ p _ =>
      split
      · next hLt =>
        refine List.nodup_cons.mpr ⟨?_, parentChain_nodup hValid p⟩
        intro hMem
        have hLe := parentChain_hlc_le_head hValid p cur hMem
        exact HLC.lt_irrefl _ (HLC.lt_of_lt_of_le_or_eq hLt hLe)
      · simp
termination_by (strictlyBefore ops cur.hlc).length
decreasing_by
  all_goals exact strictlyBefore_length_lt (lookupOp_mem ‹_›) ‹_›
where
  HLC.lt_of_lt_of_le_or_eq {a b : HLC} (hab : a < b) (hba : b ≤ a) : a < a := by
    cases hba with
    | inl h => exact HLC.lt_trans hab h
    | inr h => subst h; exact hab

theorem parentChain_getLast_reaches_root {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {cur : SlotOp α} (hMem : cur ∈ ops) :
    ∃ last, (parentChain ops cur).getLast? = some last ∧ last ∈ ops ∧ last.causalParent = root := by
  rw [parentChain]
  rcases hValid.parentExists cur hMem with hRoot | ⟨p, hpMem, hpEq⟩
  · split
    · exact ⟨cur, rfl, hMem, hRoot⟩
    · next rid hRootEq =>
      have hNone : lookupOp ops rid = none := by
        cases hLook : lookupOp ops rid with
        | none => rfl
        | some q =>
          have hQMem := lookupOp_mem hLook
          have hQId := lookupOp_opId hLook
          have hDisj := hValid.rootDisjoint q hQMem
          rw [← hRoot, hRootEq, hQId] at hDisj
          exact absurd rfl hDisj
      split
      · exact ⟨cur, rfl, hMem, hRoot⟩
      · next hSome => rw [hNone] at hSome; cases hSome
  · have hLook : lookupOp ops p.opId = some p :=
      lookupOp_eq_some_of_mem hpMem hValid.uniqueOpId.noConflicting
    have hLt : p.hlc < cur.hlc := hValid.hlcMonotonic cur hMem p hpMem hpEq
    have ⟨last, hLast, hLastMem, hLastRoot⟩ := parentChain_getLast_reaches_root hValid hpMem
    have hNonEmpty : parentChain ops p ≠ [] := by
      intro hEmpty
      simp [hEmpty] at hLast
    refine ⟨last, ?_, hLastMem, hLastRoot⟩
    simp only [hpEq]
    split
    · next hNone => rw [hLook] at hNone; cases hNone
    · next p' hSome =>
      rw [hLook] at hSome
      cases hSome
      split
      · have hConsLast : (cur :: parentChain ops p).getLast? = (parentChain ops p).getLast? := by
          cases hP : parentChain ops p with
          | nil => exact absurd hP hNonEmpty
          | cons _ _ => rfl
        rw [hConsLast]
        exact hLast
      · next hNotLt => exact absurd hLt hNotLt
termination_by (strictlyBefore ops cur.hlc).length
decreasing_by
  all_goals exact strictlyBefore_length_lt hpMem hLt


/-! ### Total, Computable Slot Walk (`NPB1-MODEL-004`, `NPB1-REDUCE-008`) -/

/-- Competing children of `parent` for this slot (`NPB1-MODEL-004` item 1). -/
def competingChildren {α : Type} (ops : List (SlotOp α)) (parent : Option String) :
    List (SlotOp α) :=
  ops.filter (fun op => decide (op.causalParent = parent))

theorem mem_competingChildren {α : Type} {ops : List (SlotOp α)} {parent : Option String}
    {op : SlotOp α} :
    op ∈ competingChildren ops parent ↔ op ∈ ops ∧ op.causalParent = parent := by
  unfold competingChildren
  simp [List.mem_filter]

theorem competingChildren_mem_iff_of_mem_iff {α : Type} {xs ys : List (SlotOp α)}
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) (parent : Option String) (op : SlotOp α) :
    op ∈ competingChildren xs parent ↔ op ∈ competingChildren ys parent := by
  simp only [mem_competingChildren, hMem]

/-- Pick the operation with the greater 4-tuple stamp (`NPB1-MODEL-003`). -/
def maxStampPair {α : Type} (a b : SlotOp α) : SlotOp α :=
  match Stamp.compare a.stamp b.stamp with
  | .lt => b
  | .eq => a
  | .gt => a

theorem maxStampPair_self_or_other {α : Type} (a b : SlotOp α) :
    maxStampPair a b = a ∨ maxStampPair a b = b := by
  unfold maxStampPair
  cases Stamp.compare a.stamp b.stamp <;> simp

theorem left_le_maxStampPair {α : Type} (a b : SlotOp α) :
    a.stamp ≤ (maxStampPair a b).stamp := by
  unfold maxStampPair
  cases h : Stamp.compare a.stamp b.stamp with
  | lt => exact Or.inl (Stamp.compare_eq_lt_iff.mp h)
  | eq => exact Stamp.le_refl _
  | gt => exact Stamp.le_refl _

theorem right_le_maxStampPair {α : Type} (a b : SlotOp α) :
    b.stamp ≤ (maxStampPair a b).stamp := by
  unfold maxStampPair
  cases h : Stamp.compare a.stamp b.stamp with
  | lt => exact Stamp.le_refl _
  | eq =>
    have hEq := Stamp.compare_eq_eq_iff.mp h
    rw [hEq]
    exact Stamp.le_refl _
  | gt => exact Or.inl (Stamp.compare_eq_gt_iff.mp h)

/-- Return the operation with the greatest 4-tuple stamp in `xs`, or `none` if empty. -/
def maxByStamp {α : Type} : List (SlotOp α) → Option (SlotOp α)
  | [] => none
  | x :: xs =>
    match maxByStamp xs with
    | none => some x
    | some best => some (maxStampPair x best)

theorem maxByStamp_eq_none_iff {α : Type} {xs : List (SlotOp α)} :
    maxByStamp xs = none ↔ xs = [] := by
  cases xs with
  | nil => simp [maxByStamp]
  | cons x rest =>
    unfold maxByStamp
    cases maxByStamp rest <;> simp

theorem maxByStamp_mem {α : Type} {xs : List (SlotOp α)} {w : SlotOp α}
    (h : maxByStamp xs = some w) : w ∈ xs := by
  induction xs generalizing w with
  | nil => simp [maxByStamp] at h
  | cons x rest ih =>
    unfold maxByStamp at h
    cases hRest : maxByStamp rest with
    | none =>
      simp [hRest] at h
      subst h
      exact List.Mem.head rest
    | some best =>
      simp [hRest] at h
      subst h
      cases maxStampPair_self_or_other x best with
      | inl hX => rw [hX]; exact List.Mem.head rest
      | inr hB => rw [hB]; exact List.Mem.tail x (ih hRest)

theorem maxByStamp_ge {α : Type} {xs : List (SlotOp α)} {w : SlotOp α}
    (h : maxByStamp xs = some w) : ∀ c ∈ xs, c.stamp ≤ w.stamp := by
  induction xs generalizing w with
  | nil => simp [maxByStamp] at h
  | cons x rest ih =>
    intro c hc
    unfold maxByStamp at h
    cases hRest : maxByStamp rest with
    | none =>
      simp [hRest] at h
      subst h
      have hEmpty : rest = [] := maxByStamp_eq_none_iff.mp hRest
      subst hEmpty
      cases hc with
      | head => exact Stamp.le_refl _
      | tail _ hMem => cases hMem
    | some best =>
      simp [hRest] at h
      subst h
      cases hc with
      | head => exact left_le_maxStampPair x best
      | tail _ hcTail =>
        exact Stamp.le_trans (ih hRest c hcTail) (right_le_maxStampPair x best)

theorem maxByStamp_eq_of_isMax {α : Type} {xs : List (SlotOp α)}
    (hUniq : UniqueOpIds xs) {m : SlotOp α} (hmMem : m ∈ xs)
    (hmMax : ∀ c ∈ xs, c.stamp ≤ m.stamp) : maxByStamp xs = some m := by
  cases hRes : maxByStamp xs with
  | none =>
    have hEmpty := maxByStamp_eq_none_iff.mp hRes
    subst hEmpty
    cases hmMem
  | some w =>
    have hwMem := maxByStamp_mem hRes
    have h1 : w.stamp ≤ m.stamp := hmMax w hwMem
    have h2 : m.stamp ≤ w.stamp := maxByStamp_ge hRes m hmMem
    have hStampEq : w.stamp = m.stamp := Stamp.le_antisymm h1 h2
    have hEq : w = m := hUniq.eq_of_stamp_eq hwMem hmMem hStampEq
    rw [hEq]

theorem maxByStamp_eq_of_mem_iff {α : Type} {xs ys : List (SlotOp α)}
    (_hUniqX : UniqueOpIds xs) (hUniqY : UniqueOpIds ys)
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) :
    maxByStamp xs = maxByStamp ys := by
  cases hX : maxByStamp xs with
  | none =>
    have hEmptyX : xs = [] := maxByStamp_eq_none_iff.mp hX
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
    have hwX := maxByStamp_mem hX
    have hwY := (hMem w).mp hwX
    have hwMaxY : ∀ c ∈ ys, c.stamp ≤ w.stamp :=
      fun c hc => maxByStamp_ge hX c ((hMem c).mpr hc)
    exact (maxByStamp_eq_of_isMax hUniqY hwY hwMaxY).symm

/-- Operations in `ops` with strictly greater `hlc` than `h`. -/
def strictlyAfter {α : Type} (ops : List (SlotOp α)) (h : HLC) : List (SlotOp α) :=
  ops.filter (fun op => decide (h < op.hlc))

theorem strictlyAfter_length_lt {α : Type} {ops : List (SlotOp α)} {cur next : SlotOp α}
    (hMem : next ∈ ops) (hLt : cur.hlc < next.hlc) :
    (strictlyAfter ops next.hlc).length < (strictlyAfter ops cur.hlc).length := by
  unfold strictlyAfter
  refine length_filter_lt_of_imp _ _ ops next hMem ?_ ?_ ?_
  · simp [HLC.lt_irrefl]
  · simp [hLt]
  · intro x _ hx
    have hxLt : next.hlc < x.hlc := of_decide_eq_true hx
    exact decide_eq_true (HLC.lt_trans hLt hxLt)

/--
Competing children of `cur` filtered to strictly greater `hlc` so `winningPathFrom`
terminates by well-founded recursion without `partial`, while remaining identical to
`competingChildren ops (some cur.opId)` on all valid operation sets.
-/
def strictCompetingChildren {α : Type} (ops : List (SlotOp α)) (cur : SlotOp α) :
    List (SlotOp α) :=
  (competingChildren ops (some cur.opId)).filter (fun c => decide (cur.hlc < c.hlc))

theorem strictCompetingChildren_mem {α : Type} {ops : List (SlotOp α)} {cur c : SlotOp α} :
    c ∈ strictCompetingChildren ops cur ↔
      c ∈ competingChildren ops (some cur.opId) ∧ cur.hlc < c.hlc := by
  unfold strictCompetingChildren
  simp [List.mem_filter]

theorem strictCompetingChildren_eq_of_valid {α : Type} {root : Option String}
    {ops : List (SlotOp α)} (hValid : ValidSlotOps root ops) {cur : SlotOp α} (hMem : cur ∈ ops) :
    strictCompetingChildren ops cur = competingChildren ops (some cur.opId) := by
  unfold strictCompetingChildren
  refine List.filter_eq_self.mpr ?_
  intro c hc
  have hcPair := mem_competingChildren.mp hc
  exact decide_eq_true (hValid.hlcMonotonic c hcPair.1 cur hMem hcPair.2)

/--
Total well-founded slot walk starting at `cur` (`NPB1-MODEL-004` item 2), terminating by
strictly decreasing cardinality of operations with `hlc > cur.hlc` (zero `partial`).
-/
def winningPathFrom {α : Type} (ops : List (SlotOp α)) (cur : SlotOp α) : List (SlotOp α) :=
  match _hMax : maxByStamp (strictCompetingChildren ops cur) with
  | none => [cur]
  | some best => cur :: winningPathFrom ops best
termination_by (strictlyAfter ops cur.hlc).length
decreasing_by
  have hMem : best ∈ strictCompetingChildren ops cur := maxByStamp_mem _hMax
  have hPair := strictCompetingChildren_mem.mp hMem
  exact strictlyAfter_length_lt (mem_competingChildren.mp hPair.1).1 hPair.2

/-- Total computable winning path of a slot rooted at `root` (`NPB1-MODEL-004` item 2). -/
def winningPath {α : Type} (root : Option String) (ops : List (SlotOp α)) : List (SlotOp α) :=
  match maxByStamp (competingChildren ops root) with
  | none => []
  | some first => winningPathFrom ops first

/-- Total computable winning end of a slot (`none` iff no operation writes the slot). -/
def winningEnd {α : Type} (root : Option String) (ops : List (SlotOp α)) : Option (SlotOp α) :=
  (winningPath root ops).getLast?

/-- Canonical insertion by strictly ascending 4-tuple operation stamp. -/
def insertByStamp {α : Type} (op : SlotOp α) : List (SlotOp α) → List (SlotOp α)
  | [] => [op]
  | x :: xs =>
    match Stamp.compare op.stamp x.stamp with
    | .lt => op :: x :: xs
    | .eq => op :: x :: xs
    | .gt => x :: insertByStamp op xs

/-- Canonical sort of operations by 4-tuple operation stamp. -/
def sortByStamp {α : Type} : List (SlotOp α) → List (SlotOp α)
  | [] => []
  | x :: xs => insertByStamp x (sortByStamp xs)

/-- Strictly ascending 4-tuple stamp order on a list. -/
def StrictlySorted {α : Type} (xs : List (SlotOp α)) : Prop :=
  xs.Pairwise (fun a b => a.stamp < b.stamp)

theorem mem_insertByStamp {α : Type} (op x : SlotOp α) (xs : List (SlotOp α)) :
    x ∈ insertByStamp op xs ↔ x = op ∨ x ∈ xs := by
  induction xs with
  | nil => simp [insertByStamp]
  | cons y ys ih =>
    unfold insertByStamp
    cases Stamp.compare op.stamp y.stamp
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

theorem mem_sortByStamp {α : Type} (x : SlotOp α) (xs : List (SlotOp α)) :
    x ∈ sortByStamp xs ↔ x ∈ xs := by
  induction xs with
  | nil => simp [sortByStamp]
  | cons y ys ih =>
    unfold sortByStamp
    rw [mem_insertByStamp, List.mem_cons, ih]

theorem strictlySorted_insertByStamp {α : Type} {op : SlotOp α} {xs : List (SlotOp α)}
    (hSorted : StrictlySorted xs) (hFresh : ∀ x ∈ xs, op.stamp ≠ x.stamp) :
    StrictlySorted (insertByStamp op xs) := by
  induction xs with
  | nil => simp [insertByStamp, StrictlySorted]
  | cons y ys ih =>
    unfold insertByStamp
    have hYSorted : StrictlySorted ys := (List.pairwise_cons.mp hSorted).2
    have hYRel : ∀ z ∈ ys, y.stamp < z.stamp := (List.pairwise_cons.mp hSorted).1
    have hFreshTail : ∀ z ∈ ys, op.stamp ≠ z.stamp :=
      fun z hz => hFresh z (List.Mem.tail y hz)
    cases hCmp : Stamp.compare op.stamp y.stamp
    · have hLt : op.stamp < y.stamp := Stamp.compare_eq_lt_iff.mp hCmp
      refine List.pairwise_cons.mpr ⟨?_, hSorted⟩
      intro z hz
      cases hz with
      | head => exact hLt
      | tail _ hzTail => exact Stamp.lt_trans hLt (hYRel z hzTail)
    · have hEq : op.stamp = y.stamp := Stamp.compare_eq_eq_iff.mp hCmp
      exact absurd hEq (hFresh y (List.Mem.head ys))
    · have hGt : y.stamp < op.stamp := Stamp.compare_eq_gt_iff.mp hCmp
      refine List.pairwise_cons.mpr ⟨?_, ih hYSorted hFreshTail⟩
      intro z hz
      rw [mem_insertByStamp] at hz
      cases hz with
      | inl hZOp => rw [hZOp]; exact hGt
      | inr hZYs => exact hYRel z hZYs

theorem strictlySorted_sortByStamp {α : Type} {xs : List (SlotOp α)} (hUniq : UniqueOpIds xs) :
    StrictlySorted (sortByStamp xs) := by
  induction xs with
  | nil => simp [sortByStamp, StrictlySorted]
  | cons y ys ih =>
    unfold UniqueOpIds at hUniq
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hUniq
    have hTailUniq : UniqueOpIds ys := hUniq.2
    refine strictlySorted_insertByStamp (ih hTailUniq) ?_
    intro x hx hStamp
    have hxMem : x ∈ ys := (mem_sortByStamp x ys).mp hx
    have hId : x.opId = y.opId := (congrArg Stamp.opId hStamp).symm
    exact hUniq.1 ⟨x, hxMem, hId⟩

theorem eq_of_strictlySorted_of_mem_iff {α : Type} {xs ys : List (SlotOp α)}
    (hXs : StrictlySorted xs) (hYs : StrictlySorted ys) (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) :
    xs = ys := by
  induction xs generalizing ys with
  | nil =>
    cases ys with
    | nil => rfl
    | cons y _ =>
      have hy : y ∈ ([] : List (SlotOp α)) := (hMem y).mpr (List.Mem.head _)
      cases hy
  | cons x rest ih =>
    cases ys with
    | nil =>
      have hx : x ∈ ([] : List (SlotOp α)) := (hMem x).mp (List.Mem.head _)
      cases hx
    | cons y restY =>
      have hxRel := (List.pairwise_cons.mp hXs).1
      have hyRel := (List.pairwise_cons.mp hYs).1
      have hxInY : x ∈ y :: restY := (hMem x).mp (List.Mem.head rest)
      have hyInX : y ∈ x :: rest := (hMem y).mpr (List.Mem.head restY)
      have hxy : x = y := by
        cases hxInY with
        | head => rfl
        | tail _ hxRest =>
          cases hyInX with
          | head => rfl
          | tail _ hyRest =>
            exact absurd (Stamp.lt_trans (hyRel x hxRest) (hxRel y hyRest)) (Stamp.lt_irrefl _)
      subst hxy
      congr 1
      refine ih (List.pairwise_cons.mp hXs).2 (List.pairwise_cons.mp hYs).2 ?_
      intro z
      constructor
      · intro hz
        have hzY := (hMem z).mp (List.Mem.tail x hz)
        cases hzY with
        | head =>
          exact absurd (hxRel x hz) (Stamp.lt_irrefl _)
        | tail _ hzRest => exact hzRest
      · intro hz
        have hzX := (hMem z).mpr (List.Mem.tail x hz)
        cases hzX with
        | head =>
          exact absurd (hyRel x hz) (Stamp.lt_irrefl _)
        | tail _ hzRest => exact hzRest

theorem sortByStamp_eq_of_mem_iff {α : Type} {xs ys : List (SlotOp α)}
    (hUniqX : UniqueOpIds xs) (hUniqY : UniqueOpIds ys) (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) :
    sortByStamp xs = sortByStamp ys := by
  refine eq_of_strictlySorted_of_mem_iff (strictlySorted_sortByStamp hUniqX)
    (strictlySorted_sortByStamp hUniqY) ?_
  intro z
  rw [mem_sortByStamp, mem_sortByStamp]
  exact hMem z

/-- Whether `op` has no competing children for this slot (`NPB1-MODEL-004` item 3). -/
def isOpEnd {α : Type} (ops : List (SlotOp α)) (op : SlotOp α) : Bool :=
  (competingChildren ops (some op.opId)).isEmpty

/--
Canonical list of losing ends of the slot (`NPB1-MODEL-004` item 3): every operation in `ops`
that has no competing children and is not the winning end, canonically ordered by 4-tuple stamp.
-/
def losingEnds {α : Type} (root : Option String) (ops : List (SlotOp α)) : List (SlotOp α) :=
  let wEnd := winningEnd root ops
  sortByStamp <| ops.filter (fun op =>
    isOpEnd ops op &&
      match wEnd with
      | none => true
      | some w => decide (op.opId ≠ w.opId))

/--
Unreviewed alternatives (`NPB1-REDUCE-008` item 2): losing ends not named by `dismissed`.
-/
def alternatives {α : Type} (root : Option String) (ops : List (SlotOp α))
    (dismissed : List String) : List (SlotOp α) :=
  (losingEnds root ops).filter (fun op => decide (op.opId ∉ dismissed))

/-- Conflict status (`NPB1-REDUCE-008` item 3): true iff at least one alternative exists. -/
def isInConflict {α : Type} (root : Option String) (ops : List (SlotOp α))
    (dismissed : List String) : Bool :=
  !(alternatives root ops dismissed).isEmpty

/-- Complete reduced outcome of a generic slot. -/
structure SlotOutcome (α : Type) where
  winningPath : List (SlotOp α)
  winningEnd : Option (SlotOp α)
  losingEnds : List (SlotOp α)
  alternatives : List (SlotOp α)
  deriving DecidableEq, Repr

/-- Reduce a generic slot into its winning path, winning end, losing ends, and alternatives. -/
def reduceSlot {α : Type} (root : Option String) (ops : List (SlotOp α))
    (dismissed : List String) : SlotOutcome α where
  winningPath := winningPath root ops
  winningEnd := winningEnd root ops
  losingEnds := losingEnds root ops
  alternatives := alternatives root ops dismissed


/-! ### Uniqueness and Totality of Winning Path & Winning End (`NPB1-MODEL-004`) -/

/-- `w` is a competing child of `parent` with maximal 4-tuple operation stamp. -/
def IsMaxCompetingChild {α : Type} (ops : List (SlotOp α)) (parent : Option String)
    (w : SlotOp α) : Prop :=
  w ∈ competingChildren ops parent ∧ ∀ c ∈ competingChildren ops parent, c.stamp ≤ w.stamp

/-- Declarative specification of the winning path starting from `parent` (`NPB1-MODEL-004` item 2). -/
inductive IsWinningPathFrom {α : Type} (ops : List (SlotOp α)) :
    Option String → List (SlotOp α) → Prop where
  | nil {parent : Option String} :
      competingChildren ops parent = [] → IsWinningPathFrom ops parent []
  | cons {parent : Option String} {w : SlotOp α} {rest : List (SlotOp α)} :
      IsMaxCompetingChild ops parent w →
      IsWinningPathFrom ops (some w.opId) rest →
      IsWinningPathFrom ops parent (w :: rest)

/-- Declarative specification of the slot's winning path (`NPB1-MODEL-004` item 2). -/
def IsWinningPath {α : Type} (root : Option String) (ops : List (SlotOp α))
    (path : List (SlotOp α)) : Prop :=
  IsWinningPathFrom ops root path

/-- Declarative specification of the slot's winning end (`NPB1-MODEL-004` item 3). -/
def IsWinningEnd {α : Type} (root : Option String) (ops : List (SlotOp α))
    (wEnd : Option (SlotOp α)) : Prop :=
  ∃ path, IsWinningPath root ops path ∧ path.getLast? = wEnd

theorem winningPathFrom_spec {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {cur : SlotOp α} (hMem : cur ∈ ops) :
    ∃ tail, winningPathFrom ops cur = cur :: tail ∧ IsWinningPathFrom ops (some cur.opId) tail := by
  unfold winningPathFrom
  have hEq : strictCompetingChildren ops cur = competingChildren ops (some cur.opId) :=
    strictCompetingChildren_eq_of_valid hValid hMem
  cases hMax : maxByStamp (strictCompetingChildren ops cur) with
  | none =>
    exact ⟨[], rfl, IsWinningPathFrom.nil (by
      have hEmptyStrict : strictCompetingChildren ops cur = [] := maxByStamp_eq_none_iff.mp hMax
      rwa [hEq] at hEmptyStrict)⟩
  | some best =>
    have hBestStrict : best ∈ strictCompetingChildren ops cur := maxByStamp_mem hMax
    have hBestMem : best ∈ competingChildren ops (some cur.opId) :=
      (strictCompetingChildren_mem.mp hBestStrict).1
    have hBestInOps : best ∈ ops := (mem_competingChildren.mp hBestMem).1
    have hBestGe : ∀ c ∈ competingChildren ops (some cur.opId), c.stamp ≤ best.stamp := by
      intro c hc
      rw [← hEq] at hc
      exact maxByStamp_ge hMax c hc
    have ⟨tail, hTailEq, hTailSpec⟩ := winningPathFrom_spec hValid hBestInOps
    refine ⟨winningPathFrom ops best, ?_, ?_⟩
    · simp only
    · rw [hTailEq]
      exact IsWinningPathFrom.cons ⟨hBestMem, hBestGe⟩ hTailSpec
termination_by (strictlyAfter ops cur.hlc).length
decreasing_by
  have hPair := strictCompetingChildren_mem.mp (maxByStamp_mem hMax)
  exact strictlyAfter_length_lt (mem_competingChildren.mp hPair.1).1 hPair.2

/-- `winningPath` satisfies the declarative `IsWinningPath` specification on all valid slot op sets. -/
theorem winningPath_spec {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) :
    IsWinningPath root ops (winningPath root ops) := by
  unfold IsWinningPath winningPath
  cases hMax : maxByStamp (competingChildren ops root) with
  | none =>
    exact IsWinningPathFrom.nil (maxByStamp_eq_none_iff.mp hMax)
  | some first =>
    have hFirstMem : first ∈ competingChildren ops root := maxByStamp_mem hMax
    have hFirstInOps : first ∈ ops := (mem_competingChildren.mp hFirstMem).1
    have hFirstGe : ∀ c ∈ competingChildren ops root, c.stamp ≤ first.stamp := maxByStamp_ge hMax
    have ⟨tail, hTailEq, hTailSpec⟩ := winningPathFrom_spec hValid hFirstInOps
    dsimp only
    rw [hTailEq]
    exact IsWinningPathFrom.cons ⟨hFirstMem, hFirstGe⟩ hTailSpec

theorem isMaxCompetingChild_unique {α : Type} {ops : List (SlotOp α)}
    (hUniq : UniqueOpIds ops) {parent : Option String} {w1 w2 : SlotOp α}
    (h1 : IsMaxCompetingChild ops parent w1) (h2 : IsMaxCompetingChild ops parent w2) :
    w1 = w2 := by
  have hw1Ops : w1 ∈ ops := (mem_competingChildren.mp h1.1).1
  have hw2Ops : w2 ∈ ops := (mem_competingChildren.mp h2.1).1
  have h12 : w1.stamp ≤ w2.stamp := h2.2 w1 h1.1
  have h21 : w2.stamp ≤ w1.stamp := h1.2 w2 h2.1
  exact hUniq.eq_of_stamp_eq hw1Ops hw2Ops (Stamp.le_antisymm h12 h21)

/-- Uniqueness of the declarative winning path from any `parent` (`NPB1-MODEL-004`). -/
theorem isWinningPath_unique {α : Type} {ops : List (SlotOp α)} (hUniq : UniqueOpIds ops)
    {parent : Option String} {p1 p2 : List (SlotOp α)}
    (h1 : IsWinningPathFrom ops parent p1) (h2 : IsWinningPathFrom ops parent p2) :
    p1 = p2 := by
  induction h1 generalizing p2 with
  | nil hEmpty1 =>
    cases h2 with
    | nil => rfl
    | cons hMax2 _ =>
      have hwMem := hMax2.1
      rw [hEmpty1] at hwMem
      cases hwMem
  | cons hMax1 _ ih =>
    cases h2 with
    | nil hEmpty2 =>
      have hwMem := hMax1.1
      rw [hEmpty2] at hwMem
      cases hwMem
    | cons hMax2 hRest2 =>
      have hEq : _ = _ := isMaxCompetingChild_unique hUniq hMax1 hMax2
      subst hEq
      congr 1
      exact ih hRest2

/-- Existence and uniqueness (totality) of the winning path (`NPB1-MODEL-004`). -/
theorem existsUnique_winningPath {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) :
    ∃ path, IsWinningPath root ops path ∧ ∀ p', IsWinningPath root ops p' → p' = path :=
  ⟨winningPath root ops, winningPath_spec hValid,
    fun _ hPath => isWinningPath_unique hValid.uniqueOpId hPath (winningPath_spec hValid)⟩

/-- Existence and uniqueness (totality) of the winning end (`NPB1-MODEL-004`). -/
theorem existsUnique_winningEnd {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) :
    ∃ wEnd, IsWinningEnd root ops wEnd ∧ ∀ w', IsWinningEnd root ops w' → w' = wEnd := by
  refine ⟨winningEnd root ops, ⟨winningPath root ops, winningPath_spec hValid, rfl⟩, ?_⟩
  rintro wEnd ⟨path, hPath, hLast⟩
  have hPathEq : path = winningPath root ops :=
    isWinningPath_unique hValid.uniqueOpId hPath (winningPath_spec hValid)
  subst hPathEq
  exact hLast.symm

theorem isWinningPathFrom_mem_ops {α : Type} {ops : List (SlotOp α)} {parent : Option String}
    {path : List (SlotOp α)} (hPath : IsWinningPathFrom ops parent path) :
    ∀ w ∈ path, w ∈ ops := by
  induction hPath with
  | nil => intro _ hw; cases hw
  | cons hMax _ ih =>
    intro w hw
    cases hw with
    | head => exact (mem_competingChildren.mp hMax.1).1
    | tail _ hwTail => exact ih w hwTail

theorem winningPath_mem_ops {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {w : SlotOp α} (hw : w ∈ winningPath root ops) :
    w ∈ ops :=
  isWinningPathFrom_mem_ops (winningPath_spec hValid) w hw

theorem isWinningPathFrom_parent_eq {α : Type} {ops : List (SlotOp α)} {parent : Option String}
    {path : List (SlotOp α)} (hPath : IsWinningPathFrom ops parent path) :
    ∀ w ∈ path, w.causalParent = parent ∨ ∃ p ∈ path, w.causalParent = some p.opId := by
  induction hPath with
  | nil => intro _ hw; cases hw
  | @cons _ w0 rest hMax _ ih =>
    intro w hw
    cases hw with
    | head => exact Or.inl (mem_competingChildren.mp hMax.1).2
    | tail _ hwTail =>
      rcases ih w hwTail with hPar | ⟨p, hpMem, hpEq⟩
      · exact Or.inr ⟨w0, List.Mem.head rest, hPar⟩
      · exact Or.inr ⟨p, List.Mem.tail w0 hpMem, hpEq⟩

theorem isWinningPathFrom_getLast_isOpEnd {α : Type} {ops : List (SlotOp α)}
    {parent : Option String} {path : List (SlotOp α)} (hPath : IsWinningPathFrom ops parent path)
    {w : SlotOp α} (hLast : path.getLast? = some w) :
    w ∈ ops ∧ isOpEnd ops w = true := by
  induction hPath with
  | nil => simp at hLast
  | @cons _ w0 rest hMax hRest ih =>
    cases hRest with
    | nil hEmpty =>
      simp at hLast
      subst hLast
      exact ⟨(mem_competingChildren.mp hMax.1).1, by unfold isOpEnd; simp [hEmpty]⟩
    | @cons _ w1 rest1 hMax2 hRest2 =>
      have hLastTail : (w1 :: rest1).getLast? = some w := by
        simpa using hLast
      exact ih hLastTail

/-- When `winningEnd` is `some w`, `w` is in `ops` and has no competing children. -/
theorem winningEnd_isOpEnd {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {w : SlotOp α} (hEnd : winningEnd root ops = some w) :
    w ∈ ops ∧ isOpEnd ops w = true :=
  isWinningPathFrom_getLast_isOpEnd (winningPath_spec hValid) hEnd

/-- `winningEnd` is `none` if and only if `ops` is empty (totality on valid slot ops). -/
theorem winningEnd_eq_none_iff {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) :
    winningEnd root ops = none ↔ ops = [] := by
  constructor
  · intro hNone
    cases ops with
    | nil => rfl
    | cons op rest =>
      have hReachRoot : ∀ x, ReachesRoot root (op :: rest) x → competingChildren (op :: rest) root ≠ [] := by
        intro x hx
        induction hx with
        | atRoot hMem hRoot =>
          intro hEmpty
          have hIn : _ ∈ competingChildren (op :: rest) root := mem_competingChildren.mpr ⟨hMem, hRoot⟩
          rw [hEmpty] at hIn
          cases hIn
        | step _ _ _ _ ih => exact ih
      have hRootNonEmpty := hReachRoot op (reachesRoot_of_valid hValid (List.Mem.head rest))
      have hSpec := winningPath_spec hValid
      cases hPath : winningPath root (op :: rest) with
      | nil =>
        rw [hPath] at hSpec
        cases hSpec with
        | nil hEmpty => exact absurd hEmpty hRootNonEmpty
      | cons x xs =>
        unfold winningEnd at hNone
        rw [hPath] at hNone
        simp at hNone
  · intro hEmpty
    subst hEmpty
    simp [winningEnd, winningPath, competingChildren, maxByStamp]

theorem isWinningPathFrom_nonLast_has_child {α : Type} {ops : List (SlotOp α)}
    {parent : Option String} {path : List (SlotOp α)} (hPath : IsWinningPathFrom ops parent path)
    {w : SlotOp α} (hw : w ∈ path) (hNotLast : path.getLast? ≠ some w) :
    isOpEnd ops w = false := by
  induction hPath with
  | nil => cases hw
  | @cons _ w0 rest _ hRest ih =>
    cases hRest with
    | nil =>
      cases hw with
      | head => simp at hNotLast
      | tail _ hMem => cases hMem
    | @cons _ w1 rest1 hMax2 _ =>
      cases hw with
      | head =>
        unfold isOpEnd
        have hChildMem : w1 ∈ competingChildren ops (some w.opId) := hMax2.1
        cases hKids : competingChildren ops (some w.opId) with
        | nil => rw [hKids] at hChildMem; cases hChildMem
        | cons _ _ => rfl
      | tail _ hwTail =>
        have hNotLastTail : (w1 :: rest1).getLast? ≠ some w := by
          simpa using hNotLast
        exact ih hwTail hNotLastTail

theorem mem_losingEnds_iff {α : Type} {root : Option String} {ops : List (SlotOp α)}
    {op : SlotOp α} :
    op ∈ losingEnds root ops ↔
      op ∈ ops ∧ isOpEnd ops op = true ∧
        match winningEnd root ops with
        | none => True
        | some w => op.opId ≠ w.opId := by
  unfold losingEnds
  rw [mem_sortByStamp, List.mem_filter]
  simp only [Bool.and_eq_true]
  cases winningEnd root ops with
  | none => simp
  | some w => simp

/-- No operation on the winning path is a losing end (`NPB1-MODEL-004` item 3). -/
theorem winningPath_not_losingEnd {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {w : SlotOp α} (hw : w ∈ winningPath root ops) :
    w ∉ losingEnds root ops := by
  intro hLosing
  have hPair := mem_losingEnds_iff.mp hLosing
  by_cases hLast : (winningPath root ops).getLast? = some w
  · have hWEnd : winningEnd root ops = some w := hLast
    rw [hWEnd] at hPair
    exact hPair.2.2 rfl
  · have hFalse := isWinningPathFrom_nonLast_has_child (winningPath_spec hValid) hw hLast
    rw [hPair.2.1] at hFalse
    cases hFalse

/-- Every operation end in `ops` is either the winning end or a losing end (`NPB1-MODEL-004`). -/
theorem opEnd_iff_winningEnd_or_losingEnd {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {op : SlotOp α} (hMem : op ∈ ops)
    (hEnd : isOpEnd ops op = true) :
    winningEnd root ops = some op ∨ op ∈ losingEnds root ops := by
  cases hW : winningEnd root ops with
  | none =>
    exact Or.inr (mem_losingEnds_iff.mpr ⟨hMem, hEnd, by rw [hW]; trivial⟩)
  | some w =>
    by_cases hEq : op.opId = w.opId
    · have hwMem : w ∈ ops := (winningEnd_isOpEnd hValid hW).1
      have hOpEq : op = w := hValid.uniqueOpId.eq_of_opId_eq hMem hwMem hEq
      subst hOpEq
      exact Or.inl rfl
    · exact Or.inr (mem_losingEnds_iff.mpr ⟨hMem, hEnd, by rw [hW]; exact hEq⟩)


/-! ### Winning-Path Stability Under Losing-Branch Growth (`NPB1-MODEL-004`) -/

/-- `l` is a losing child of `root` or of some node on `winningPath root ops`. -/
def IsLosingChild {α : Type} (root : Option String) (ops : List (SlotOp α))
    (l : SlotOp α) : Prop :=
  l ∈ ops ∧ (l.causalParent = root ∨ ∃ w ∈ winningPath root ops, l.causalParent = some w.opId) ∧
    l ∉ winningPath root ops

theorem isAncestor_winningPath_mem {α : Type} {root : Option String} {ops ops' : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (hValid' : ValidSlotOps root ops')
    (hSub : ∀ x ∈ ops, x ∈ ops') {a w : SlotOp α}
    (hw : w ∈ winningPath root ops) (hAncestor : IsAncestor ops' a w) :
    a ∈ winningPath root ops := by
  induction hAncestor with
  | @single b0 hEdge =>
    have hbOps : b0 ∈ ops := winningPath_mem_ops hValid hw
    have haInOps : a ∈ ops := by
      rcases hValid.parentExists b0 hbOps with hRoot | ⟨p, hpMem, hpEq⟩
      · have hDisj := hValid'.rootDisjoint a hEdge.2.1
        rw [hEdge.2.2] at hRoot
        exact absurd hRoot hDisj
      · have hpInOps' : p ∈ ops' := hSub p hpMem
        rw [hEdge.2.2] at hpEq
        have hIdEq : a.opId = p.opId := Option.some.inj hpEq
        have hAP : a = p := hValid'.uniqueOpId.eq_of_opId_eq hEdge.2.1 hpInOps' hIdEq
        rwa [hAP]
    rcases isWinningPathFrom_parent_eq (winningPath_spec hValid) b0 hw with hRoot | ⟨p, hpPath, hpEq⟩
    · have hDisj := hValid'.rootDisjoint a hEdge.2.1
      rw [hEdge.2.2] at hRoot
      exact absurd hRoot hDisj
    · rw [hEdge.2.2] at hpEq
      have hIdEq : a.opId = p.opId := Option.some.inj hpEq
      have hAP : a = p := hValid.uniqueOpId.eq_of_opId_eq haInOps (winningPath_mem_ops hValid hpPath) hIdEq
      rwa [hAP]
  | @trans b0 c0 hEdge _ ih =>
    have hcOps : c0 ∈ ops := winningPath_mem_ops hValid hw
    have hbInOps : b0 ∈ ops := by
      rcases hValid.parentExists c0 hcOps with hRoot | ⟨p, hpMem, hpEq⟩
      · have hDisj := hValid'.rootDisjoint b0 hEdge.2.1
        rw [hEdge.2.2] at hRoot
        exact absurd hRoot hDisj
      · have hpInOps' : p ∈ ops' := hSub p hpMem
        rw [hEdge.2.2] at hpEq
        have hIdEq : b0.opId = p.opId := Option.some.inj hpEq
        have hBP : b0 = p := hValid'.uniqueOpId.eq_of_opId_eq hEdge.2.1 hpInOps' hIdEq
        rwa [hBP]
    rcases isWinningPathFrom_parent_eq (winningPath_spec hValid) c0 hw with hRoot | ⟨p, hpPath, hpEq⟩
    · have hDisj := hValid'.rootDisjoint b0 hEdge.2.1
      rw [hEdge.2.2] at hRoot
      exact absurd hRoot hDisj
    · rw [hEdge.2.2] at hpEq
      have hIdEq : b0.opId = p.opId := Option.some.inj hpEq
      have hBP : b0 = p := hValid.uniqueOpId.eq_of_opId_eq hbInOps (winningPath_mem_ops hValid hpPath) hIdEq
      rw [← hBP] at hpPath
      exact ih hpPath

theorem winningPath_stable_of_no_attach_to_winning {α : Type} {root : Option String}
    {ops ops' : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (hValid' : ValidSlotOps root ops')
    (hSub : ∀ x ∈ ops, x ∈ ops')
    (hNoAttach : ∀ x ∈ ops', x ∉ ops →
      x.causalParent ≠ root ∧ ∀ w ∈ winningPath root ops, x.causalParent ≠ some w.opId) :
    winningPath root ops' = winningPath root ops := by
  have hSpec := winningPath_spec hValid
  have hSpec' := winningPath_spec hValid'
  suffices hIsPath : IsWinningPathFrom ops' root (winningPath root ops) by
    exact isWinningPath_unique hValid'.uniqueOpId hSpec' hIsPath
  have hWalk :
      ∀ (parent : Option String) (path : List (SlotOp α)),
        IsWinningPathFrom ops parent path →
        (parent = root ∨ ∃ w ∈ winningPath root ops, parent = some w.opId) →
        (∀ x ∈ path, x ∈ winningPath root ops) →
        IsWinningPathFrom ops' parent path := by
    intro parent path hP hPar hPathSub
    induction hP with
    | @nil parent' hEmpty =>
      refine IsWinningPathFrom.nil ?_
      cases hKids : competingChildren ops' parent' with
      | nil => rfl
      | cons x xs =>
        have hxMem : x ∈ competingChildren ops' parent' := by rw [hKids]; exact List.Mem.head xs
        have hxPair := mem_competingChildren.mp hxMem
        by_cases hxOld : x ∈ ops
        · have hxOldKid : x ∈ competingChildren ops parent' := mem_competingChildren.mpr ⟨hxOld, hxPair.2⟩
          rw [hEmpty] at hxOldKid
          cases hxOldKid
        · have hNA := hNoAttach x hxPair.1 hxOld
          rcases hPar with hRoot | ⟨w, hwPath, hwEq⟩
          · exact absurd (hxPair.2.trans hRoot) hNA.1
          · exact absurd (hxPair.2.trans hwEq) (hNA.2 w hwPath)
    | @cons parent w rest hMax hRest ih =>
      refine IsWinningPathFrom.cons ⟨?_, ?_⟩
        (ih (Or.inr ⟨w, hPathSub w (List.Mem.head rest), rfl⟩)
          (fun x hx => hPathSub x (List.Mem.tail w hx)))
      · have hwPair := mem_competingChildren.mp hMax.1
        exact mem_competingChildren.mpr ⟨hSub w hwPair.1, hwPair.2⟩
      · intro c hc
        have hcPair := mem_competingChildren.mp hc
        by_cases hcOld : c ∈ ops
        · exact hMax.2 c (mem_competingChildren.mpr ⟨hcOld, hcPair.2⟩)
        · have hNA := hNoAttach c hcPair.1 hcOld
          rcases hPar with hRoot | ⟨w0, hw0Path, hw0Eq⟩
          · exact absurd (hcPair.2.trans hRoot) hNA.1
          · exact absurd (hcPair.2.trans hw0Eq) (hNA.2 w0 hw0Path)
  exact hWalk root (winningPath root ops) hSpec (Or.inl rfl) (fun _ hx => hx)

/--
Winning-path stability under losing-branch growth (`NPB1-MODEL-004`): adding any valid
operations beneath operations outside the winning path never alters the winning path,
regardless of how large their 4-tuple stamps are.
-/
theorem winningPath_stable_under_losing_branch_growth {α : Type} {root : Option String}
    {ops ops' : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (hValid' : ValidSlotOps root ops')
    (hSub : ∀ x ∈ ops, x ∈ ops')
    (hUnderLosing : ∀ x ∈ ops', x ∉ ops → ∃ l ∈ ops, l ∉ winningPath root ops ∧ IsAncestor ops' l x) :
    winningPath root ops' = winningPath root ops := by
  refine winningPath_stable_of_no_attach_to_winning hValid hValid' hSub ?_
  intro x hxIn hxNotOld
  rcases hUnderLosing x hxIn hxNotOld with ⟨l, hlOps, hlNotPath, hAncestor⟩
  have hParentAncestor :
      ∀ {a b : SlotOp α}, IsAncestor ops' a b → ∃ p ∈ ops', b.causalParent = some p.opId ∧ (p = a ∨ IsAncestor ops' a p) := by
    intro a b hAB
    induction hAB with
    | single hEdge => exact ⟨_, hEdge.2.1, hEdge.2.2, Or.inl rfl⟩
    | trans hEdge hRest _ => exact ⟨_, hEdge.2.1, hEdge.2.2, Or.inr hRest⟩
  rcases hParentAncestor hAncestor with ⟨p, hpIn, hpEq, hP⟩
  refine ⟨?_, ?_⟩
  · intro hRoot
    rw [hpEq] at hRoot
    exact hValid'.rootDisjoint p hpIn hRoot
  · intro w hwPath hWEq
    rw [hpEq] at hWEq
    have hId : p.opId = w.opId := Option.some.inj hWEq
    have hPW : p = w := hValid'.uniqueOpId.eq_of_opId_eq hpIn (hSub w (winningPath_mem_ops hValid hwPath)) hId
    subst hPW
    cases hP with
    | inl hEq => subst hEq; exact hlNotPath hwPath
    | inr hAncestorP => exact hlNotPath (isAncestor_winningPath_mem hValid hValid' hSub hwPath hAncestorP)

/-- Winning-end stability under losing-branch growth (`NPB1-MODEL-004`). -/
theorem winningEnd_stable_under_losing_branch_growth {α : Type} {root : Option String}
    {ops ops' : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (hValid' : ValidSlotOps root ops')
    (hSub : ∀ x ∈ ops, x ∈ ops')
    (hUnderLosing : ∀ x ∈ ops', x ∉ ops → ∃ l ∈ ops, l ∉ winningPath root ops ∧ IsAncestor ops' l x) :
    winningEnd root ops' = winningEnd root ops := by
  unfold winningEnd
  rw [winningPath_stable_under_losing_branch_growth hValid hValid' hSub hUnderLosing]

/-- Winning-path stability when new valid operations grow beneath losing children. -/
theorem winningPath_stable_under_losing_child_growth {α : Type} {root : Option String}
    {ops ops' : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (hValid' : ValidSlotOps root ops')
    (hSub : ∀ x ∈ ops, x ∈ ops')
    (hUnderLosingChild : ∀ x ∈ ops', x ∉ ops →
      ∃ l, IsLosingChild root ops l ∧ IsAncestor ops' l x) :
    winningPath root ops' = winningPath root ops :=
  winningPath_stable_under_losing_branch_growth hValid hValid' hSub
    (fun x hx hxOld =>
      let ⟨l, hlChild, hAncestor⟩ := hUnderLosingChild x hx hxOld
      ⟨l, hlChild.1, hlChild.2.2, hAncestor⟩)

/-- Winning-end stability when new valid operations grow beneath losing children. -/
theorem winningEnd_stable_under_losing_child_growth {α : Type} {root : Option String}
    {ops ops' : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) (hValid' : ValidSlotOps root ops')
    (hSub : ∀ x ∈ ops, x ∈ ops')
    (hUnderLosingChild : ∀ x ∈ ops', x ∉ ops →
      ∃ l, IsLosingChild root ops l ∧ IsAncestor ops' l x) :
    winningEnd root ops' = winningEnd root ops := by
  unfold winningEnd
  rw [winningPath_stable_under_losing_child_growth hValid hValid' hSub hUnderLosingChild]

theorem validSlotOps_cons_of_attach {α : Type} {root : Option String} {ops : List (SlotOp α)}
    (hValid : ValidSlotOps root ops) {parent newOp : SlotOp α} (hpMem : parent ∈ ops)
    (hPar : newOp.causalParent = some parent.opId) (hHlc : parent.hlc < newOp.hlc)
    (hFresh : ∀ op ∈ ops, op.opId ≠ newOp.opId) (hNotRoot : some newOp.opId ≠ root) :
    ValidSlotOps root (newOp :: ops) where
  uniqueOpId := hValid.uniqueOpId.cons_of_fresh hFresh
  rootDisjoint op hOp := by
    cases hOp with
    | head => exact hNotRoot
    | tail _ hTail => exact hValid.rootDisjoint op hTail
  parentExists op hOp := by
    cases hOp with
    | head => exact Or.inr ⟨parent, List.Mem.tail newOp hpMem, hPar⟩
    | tail _ hTail =>
      rcases hValid.parentExists op hTail with hR | ⟨p, hpM, hpE⟩
      · exact Or.inl hR
      · exact Or.inr ⟨p, List.Mem.tail newOp hpM, hpE⟩
  hlcMonotonic op hOp p hp hOpPar := by
    cases hOp with
    | head =>
      cases hp with
      | head =>
        rw [hPar] at hOpPar
        have hEq := Option.some.inj hOpPar
        exact absurd hEq (hFresh parent hpMem)
      | tail _ hpTail =>
        rw [hPar] at hOpPar
        have hIdEq : parent.opId = p.opId := Option.some.inj hOpPar
        have hPEq : parent = p := hValid.uniqueOpId.eq_of_opId_eq hpMem hpTail hIdEq
        rw [← hPEq]
        exact hHlc
    | tail _ hOpTail =>
      cases hp with
      | head =>
        rcases hValid.parentExists op hOpTail with hR | ⟨q, hqM, hqE⟩
        · rw [hR] at hOpPar
          exact absurd hOpPar.symm hNotRoot
        · rw [hqE] at hOpPar
          have hIdEq : q.opId = newOp.opId := Option.some.inj hOpPar
          exact absurd hIdEq (hFresh q hqM)
      | tail _ hpTail =>
        exact hValid.hlcMonotonic op hOpTail p hpTail hOpPar

/-- Appending a single valid operation beneath a losing end preserves `winningPath`. -/
theorem winningPath_stable_under_append_to_losing_end {α : Type} {root : Option String}
    {ops : List (SlotOp α)} (hValid : ValidSlotOps root ops) {e newOp : SlotOp α}
    (heLosing : e ∈ losingEnds root ops) (hPar : newOp.causalParent = some e.opId)
    (hHlc : e.hlc < newOp.hlc) (hFresh : ∀ op ∈ ops, op.opId ≠ newOp.opId)
    (hNotRoot : some newOp.opId ≠ root) :
    winningPath root (newOp :: ops) = winningPath root ops := by
  have heMem : e ∈ ops := (mem_losingEnds_iff.mp heLosing).1
  have hValid' := validSlotOps_cons_of_attach hValid heMem hPar hHlc hFresh hNotRoot
  refine winningPath_stable_under_losing_branch_growth hValid hValid'
    (fun x hx => List.Mem.tail newOp hx) ?_
  intro x hxIn hxNotOld
  cases hxIn with
  | head =>
    refine ⟨e, heMem, fun hePath => winningPath_not_losingEnd hValid hePath heLosing, ?_⟩
    exact IsAncestor.single ⟨List.Mem.head ops, List.Mem.tail newOp heMem, hPar⟩
  | tail _ hxTail => exact absurd hxTail hxNotOld

/-- Appending a single valid operation beneath a losing end preserves `winningEnd`. -/
theorem winningEnd_stable_under_append_to_losing_end {α : Type} {root : Option String}
    {ops : List (SlotOp α)} (hValid : ValidSlotOps root ops) {e newOp : SlotOp α}
    (heLosing : e ∈ losingEnds root ops) (hPar : newOp.causalParent = some e.opId)
    (hHlc : e.hlc < newOp.hlc) (hFresh : ∀ op ∈ ops, op.opId ≠ newOp.opId)
    (hNotRoot : some newOp.opId ≠ root) :
    winningEnd root (newOp :: ops) = winningEnd root ops := by
  unfold winningEnd
  rw [winningPath_stable_under_append_to_losing_end hValid heLosing hPar hHlc hFresh hNotRoot]


/-! ### `branch_dismiss` Invariants (`NPB1-REDUCE-008`) -/

/--
`branch_dismiss` non-interference (`NPB1-REDUCE-008` item 4): dismissal never changes
`winningPath`, `winningEnd`, or `losingEnds`.
-/
theorem reduceSlot_dismiss_non_interference {α : Type} (root : Option String)
    (ops : List (SlotOp α)) (dismissed1 dismissed2 : List String) :
    (reduceSlot root ops dismissed1).winningPath = (reduceSlot root ops dismissed2).winningPath ∧
      (reduceSlot root ops dismissed1).winningEnd = (reduceSlot root ops dismissed2).winningEnd ∧
      (reduceSlot root ops dismissed1).losingEnds = (reduceSlot root ops dismissed2).losingEnds :=
  ⟨rfl, rfl, rfl⟩

/--
Dismissing any `op_id` that is not a losing end is a no-op on `alternatives`
(`NPB1-REDUCE-008` item 4).
-/
theorem alternatives_dismiss_non_losingEnd_noop {α : Type} (root : Option String)
    (ops : List (SlotOp α)) (dismissed : List String) (targetId : String)
    (hNotLosing : ∀ x ∈ losingEnds root ops, x.opId ≠ targetId) :
    alternatives root ops (targetId :: dismissed) = alternatives root ops dismissed := by
  unfold alternatives
  refine List.filter_congr ?_
  intro x hx
  have hNe : x.opId ≠ targetId := hNotLosing x hx
  simp [List.mem_cons, hNe]

/--
Dismissing an operation on the winning path is a no-op on `alternatives`
(`NPB1-REDUCE-008` item 4).
-/
theorem alternatives_dismiss_winningPath_noop {α : Type} {root : Option String}
    {ops : List (SlotOp α)} (hValid : ValidSlotOps root ops)
    (dismissed : List String) {w : SlotOp α} (hw : w ∈ winningPath root ops) :
    alternatives root ops (w.opId :: dismissed) = alternatives root ops dismissed := by
  refine alternatives_dismiss_non_losingEnd_noop root ops dismissed w.opId ?_
  intro x hx hIdEq
  have hxMem : x ∈ ops := (mem_losingEnds_iff.mp hx).1
  have hwMem : w ∈ ops := winningPath_mem_ops hValid hw
  have hEq : x = w := hValid.uniqueOpId.eq_of_opId_eq hxMem hwMem hIdEq
  subst hEq
  exact winningPath_not_losingEnd hValid hw hx

/--
Dismissing a non-leaf operation (one with competing children) is a no-op on `alternatives`
(`NPB1-REDUCE-008` item 4).
-/
theorem alternatives_dismiss_nonLeaf_noop {α : Type} {root : Option String}
    {ops : List (SlotOp α)} (hValid : ValidSlotOps root ops)
    (dismissed : List String) {op : SlotOp α} (hMem : op ∈ ops)
    (hHasKids : competingChildren ops (some op.opId) ≠ []) :
    alternatives root ops (op.opId :: dismissed) = alternatives root ops dismissed := by
  refine alternatives_dismiss_non_losingEnd_noop root ops dismissed op.opId ?_
  intro x hx hIdEq
  have hxPair := mem_losingEnds_iff.mp hx
  have hEq : x = op := hValid.uniqueOpId.eq_of_opId_eq hxPair.1 hMem hIdEq
  subst hEq
  unfold isOpEnd at hxPair
  have hEmpty : competingChildren ops (some x.opId) = [] := List.isEmpty_iff.mp hxPair.2.1
  exact hHasKids hEmpty

/--
Re-surfacing invariant (`NPB1-REDUCE-008`): when a new valid operation `newOp` attaches
beneath a previously dismissed losing end `e`, `winningPath` and `winningEnd` are unchanged,
`e` stops being an end (and is no longer in `losingEnds` or `alternatives`), and `newOp`
surfaces in `losingEnds` and `alternatives` so the slot is back in conflict.
-/
theorem alternatives_resurface_after_dismiss {α : Type} {root : Option String}
    {ops : List (SlotOp α)} (hValid : ValidSlotOps root ops) {e newOp : SlotOp α}
    (dismissed : List String) (heLosing : e ∈ losingEnds root ops)
    (_heDismissed : e.opId ∈ dismissed) (hPar : newOp.causalParent = some e.opId)
    (hHlc : e.hlc < newOp.hlc) (hFresh : ∀ op ∈ ops, op.opId ≠ newOp.opId)
    (hNotRoot : some newOp.opId ≠ root) (hNewNotDismissed : newOp.opId ∉ dismissed) :
    let ops' := newOp :: ops
    ValidSlotOps root ops' ∧
      winningPath root ops' = winningPath root ops ∧
      winningEnd root ops' = winningEnd root ops ∧
      e ∉ losingEnds root ops' ∧
      e ∉ alternatives root ops' dismissed ∧
      newOp ∈ losingEnds root ops' ∧
      newOp ∈ alternatives root ops' dismissed ∧
      isInConflict root ops' dismissed = true := by
  intro ops'
  have heMem : e ∈ ops := (mem_losingEnds_iff.mp heLosing).1
  have hValid' := validSlotOps_cons_of_attach hValid heMem hPar hHlc hFresh hNotRoot
  have hPathEq := winningPath_stable_under_append_to_losing_end hValid heLosing hPar hHlc hFresh hNotRoot
  have hEndEq : winningEnd root ops' = winningEnd root ops := by
    unfold winningEnd
    rw [hPathEq]
  have heNotEnd' : isOpEnd ops' e = false := by
    unfold isOpEnd
    have hNewKid : newOp ∈ competingChildren ops' (some e.opId) :=
      mem_competingChildren.mpr ⟨List.Mem.head ops, hPar⟩
    cases hKids : competingChildren ops' (some e.opId) with
    | nil => rw [hKids] at hNewKid; cases hNewKid
    | cons _ _ => rfl
  have heNotLosing' : e ∉ losingEnds root ops' := by
    intro hMem
    have hEnd := (mem_losingEnds_iff.mp hMem).2.1
    rw [heNotEnd'] at hEnd
    cases hEnd
  have heNotAlt' : e ∉ alternatives root ops' dismissed := by
    unfold alternatives
    simp [heNotLosing']
  have hNewEnd' : isOpEnd ops' newOp = true := by
    unfold isOpEnd
    refine List.isEmpty_iff.mpr ?_
    cases hKids : competingChildren (newOp :: ops) (some newOp.opId) with
    | nil => rfl
    | cons k ks =>
      have hkMem : k ∈ competingChildren ops' (some newOp.opId) := by
        show k ∈ competingChildren (newOp :: ops) (some newOp.opId)
        rw [hKids]; exact List.Mem.head ks
      have hkPair := mem_competingChildren.mp hkMem
      have hkLt : newOp.hlc < k.hlc := hValid'.hlcMonotonic k hkPair.1 newOp (List.Mem.head ops) hkPair.2
      have hkIn : k ∈ newOp :: ops := hkPair.1
      cases hkIn with
      | head => exact absurd hkLt (HLC.lt_irrefl _)
      | tail _ hkOld =>
        rcases hValid.parentExists k hkOld with hkR | ⟨q, hqM, hqE⟩
        · rw [hkR] at hkPair
          exact absurd hkPair.2.symm hNotRoot
        · rw [hqE] at hkPair
          exact absurd (Option.some.inj hkPair.2) (hFresh q hqM)
  have hNewNotWin' :
      match winningEnd root ops' with
      | none => True
      | some w => newOp.opId ≠ w.opId := by
    rw [hEndEq]
    cases hW : winningEnd root ops with
    | none => trivial
    | some w =>
      have hwMem : w ∈ ops := (winningEnd_isOpEnd hValid hW).1
      exact fun hEq => hFresh w hwMem hEq.symm
  have hNewLosing' : newOp ∈ losingEnds root ops' :=
    mem_losingEnds_iff.mpr ⟨List.Mem.head ops, hNewEnd', hNewNotWin'⟩
  have hNewAlt' : newOp ∈ alternatives root ops' dismissed := by
    unfold alternatives
    exact List.mem_filter.mpr ⟨hNewLosing', decide_eq_true hNewNotDismissed⟩
  have hConflict : isInConflict root ops' dismissed = true := by
    unfold isInConflict
    cases hAlts : alternatives root ops' dismissed with
    | nil => rw [hAlts] at hNewAlt'; cases hNewAlt'
    | cons _ _ => rfl
  exact ⟨hValid', hPathEq, hEndEq, heNotLosing', heNotAlt', hNewLosing', hNewAlt', hConflict⟩


/-! ### Permutation Invariance & Convergence (`NPB1-REDUCE-007`, `NPB1-VALID-003`) -/

/-- Deduplicate operations by `op_id`, keeping the last occurrence. -/
def dedupByOpId {α : Type} : List (SlotOp α) → List (SlotOp α)
  | [] => []
  | x :: xs =>
    if (dedupByOpId xs).any (fun y => decide (y.opId = x.opId)) then
      dedupByOpId xs
    else
      x :: dedupByOpId xs

/-- Deduplicated union of two operation lists (`NPB1-REDUCE-007`). -/
def dedupUnion {α : Type} (xs ys : List (SlotOp α)) : List (SlotOp α) :=
  dedupByOpId (xs ++ ys)

theorem mem_of_mem_dedupByOpId {α : Type} {ops : List (SlotOp α)} {x : SlotOp α}
    (h : x ∈ dedupByOpId ops) : x ∈ ops := by
  induction ops with
  | nil => simp [dedupByOpId] at h
  | cons y ys ih =>
    unfold dedupByOpId at h
    split at h
    · exact List.Mem.tail y (ih h)
    · cases h with
      | head => exact List.Mem.head ys
      | tail _ hTail => exact List.Mem.tail y (ih hTail)

theorem uniqueOpIds_dedupByOpId {α : Type} (ops : List (SlotOp α)) :
    UniqueOpIds (dedupByOpId ops) := by
  induction ops with
  | nil => simp [dedupByOpId, UniqueOpIds]
  | cons y ys ih =>
    unfold dedupByOpId
    split
    · exact ih
    · next hNo =>
      refine ih.cons_of_fresh ?_
      intro z hz hEq
      apply hNo
      exact List.any_eq_true.mpr ⟨z, hz, decide_eq_true hEq⟩

theorem mem_dedupByOpId_iff {α : Type} {ops : List (SlotOp α)}
    (hNoConflict : NoConflictingOpId ops) {x : SlotOp α} :
    x ∈ dedupByOpId ops ↔ x ∈ ops := by
  constructor
  · exact mem_of_mem_dedupByOpId
  · intro hMem
    induction ops with
    | nil => cases hMem
    | cons y ys ih =>
      have hTailNoConf : NoConflictingOpId ys :=
        fun a ha b hb => hNoConflict a (List.Mem.tail y ha) b (List.Mem.tail y hb)
      unfold dedupByOpId
      split
      · next hAny =>
        cases hMem with
        | head =>
          rcases List.any_eq_true.mp hAny with ⟨z, hzDedup, hzEq⟩
          have hzMem : z ∈ ys := mem_of_mem_dedupByOpId hzDedup
          have hzId : z.opId = x.opId := of_decide_eq_true hzEq
          have hZX : z = x := hNoConflict z (List.Mem.tail x hzMem) x (List.Mem.head ys) hzId
          rwa [← hZX]
        | tail _ hTail => exact ih hTailNoConf hTail
      · cases hMem with
        | head => exact List.Mem.head _
        | tail _ hTail => exact List.Mem.tail y (ih hTailNoConf hTail)

theorem mem_dedupUnion_iff {α : Type} {xs ys : List (SlotOp α)}
    (hNoConflict : NoConflictingOpId (xs ++ ys)) {x : SlotOp α} :
    x ∈ dedupUnion xs ys ↔ x ∈ xs ∨ x ∈ ys := by
  unfold dedupUnion
  rw [mem_dedupByOpId_iff hNoConflict, List.mem_append]

theorem ValidSlotOps.dedupUnion {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hX : ValidSlotOps root xs) (hY : ValidSlotOps root ys)
    (hNoConflict : NoConflictingOpId (xs ++ ys)) :
    ValidSlotOps root (dedupUnion xs ys) where
  uniqueOpId := uniqueOpIds_dedupByOpId (xs ++ ys)
  rootDisjoint op hOp := by
    rcases (mem_dedupUnion_iff hNoConflict).mp hOp with hInX | hInY
    · exact hX.rootDisjoint op hInX
    · exact hY.rootDisjoint op hInY
  parentExists op hOp := by
    rcases (mem_dedupUnion_iff hNoConflict).mp hOp with hInX | hInY
    · rcases hX.parentExists op hInX with hR | ⟨p, hpM, hpE⟩
      · exact Or.inl hR
      · exact Or.inr ⟨p, (mem_dedupUnion_iff hNoConflict).mpr (Or.inl hpM), hpE⟩
    · rcases hY.parentExists op hInY with hR | ⟨p, hpM, hpE⟩
      · exact Or.inl hR
      · exact Or.inr ⟨p, (mem_dedupUnion_iff hNoConflict).mpr (Or.inr hpM), hpE⟩
  hlcMonotonic op hOp p hp hPar := by
    have hMemOp := (mem_dedupUnion_iff hNoConflict).mp hOp
    have hMemP := (mem_dedupUnion_iff hNoConflict).mp hp
    have hInBoth : (op ∈ xs ∧ p ∈ xs) ∨ (op ∈ ys ∧ p ∈ ys) := by
      rcases hMemOp with hOpX | hOpY
      · rcases hX.parentExists op hOpX with hR | ⟨q, hqM, hqE⟩
        · rw [hR] at hPar
          rcases hMemP with hPX | hPY
          · exact absurd hPar.symm (hX.rootDisjoint p hPX)
          · exact absurd hPar.symm (hY.rootDisjoint p hPY)
        · rw [hqE] at hPar
          have hId : q.opId = p.opId := Option.some.inj hPar
          have hQP : q = p := hNoConflict q (List.mem_append_left ys hqM) p
            (List.mem_append.mpr hMemP) hId
          subst hQP
          exact Or.inl ⟨hOpX, hqM⟩
      · rcases hY.parentExists op hOpY with hR | ⟨q, hqM, hqE⟩
        · rw [hR] at hPar
          rcases hMemP with hPX | hPY
          · exact absurd hPar.symm (hX.rootDisjoint p hPX)
          · exact absurd hPar.symm (hY.rootDisjoint p hPY)
        · rw [hqE] at hPar
          have hId : q.opId = p.opId := Option.some.inj hPar
          have hQP : q = p := hNoConflict q (List.mem_append_right xs hqM) p
            (List.mem_append.mpr hMemP) hId
          subst hQP
          exact Or.inr ⟨hOpY, hqM⟩
    rcases hInBoth with ⟨h1, h2⟩ | ⟨h1, h2⟩
    · exact hX.hlcMonotonic op h1 p h2 hPar
    · exact hY.hlcMonotonic op h1 p h2 hPar

theorem winningPath_eq_of_mem_iff {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValidX : ValidSlotOps root xs) (hValidY : ValidSlotOps root ys)
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) :
    winningPath root xs = winningPath root ys := by
  have hSpecX := winningPath_spec hValidX
  have hSpecY := winningPath_spec hValidY
  suffices hOnY : IsWinningPathFrom ys root (winningPath root xs) by
    exact isWinningPath_unique hValidY.uniqueOpId hOnY hSpecY
  have hLift : ∀ (parent : Option String) (path : List (SlotOp α)),
      IsWinningPathFrom xs parent path → IsWinningPathFrom ys parent path := by
    intro parent path hP
    induction hP with
    | @nil parent' hEmpty =>
      refine IsWinningPathFrom.nil ?_
      cases hKids : competingChildren ys parent' with
      | nil => rfl
      | cons z zs =>
        have hzY : z ∈ competingChildren ys parent' := by rw [hKids]; exact List.Mem.head zs
        have hzX : z ∈ competingChildren xs parent' :=
          (competingChildren_mem_iff_of_mem_iff hMem parent' z).mpr hzY
        rw [hEmpty] at hzX
        cases hzX
    | @cons parent w rest hMax _ ih =>
      refine IsWinningPathFrom.cons ⟨?_, ?_⟩ ih
      · exact (competingChildren_mem_iff_of_mem_iff hMem parent w).mp hMax.1
      · intro c hc
        exact hMax.2 c ((competingChildren_mem_iff_of_mem_iff hMem parent c).mpr hc)
  exact hLift root (winningPath root xs) hSpecX

theorem winningEnd_eq_of_mem_iff {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValidX : ValidSlotOps root xs) (hValidY : ValidSlotOps root ys)
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) :
    winningEnd root xs = winningEnd root ys := by
  unfold winningEnd
  rw [winningPath_eq_of_mem_iff hValidX hValidY hMem]

theorem isOpEnd_eq_of_mem_iff {α : Type} {xs ys : List (SlotOp α)}
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) (op : SlotOp α) :
    isOpEnd xs op = isOpEnd ys op := by
  unfold isOpEnd
  cases hX : (competingChildren xs (some op.opId)).isEmpty <;>
    cases hY : (competingChildren ys (some op.opId)).isEmpty
  · rfl
  · exfalso
    have hYEmpty : competingChildren ys (some op.opId) = [] := List.isEmpty_iff.mp hY
    cases hKidsX : competingChildren xs (some op.opId) with
    | nil => simp [hKidsX] at hX
    | cons k _ =>
      have hkX : k ∈ competingChildren xs (some op.opId) := by rw [hKidsX]; exact List.Mem.head _
      have hkY := (competingChildren_mem_iff_of_mem_iff hMem (some op.opId) k).mp hkX
      rw [hYEmpty] at hkY
      cases hkY
  · exfalso
    have hXEmpty : competingChildren xs (some op.opId) = [] := List.isEmpty_iff.mp hX
    cases hKidsY : competingChildren ys (some op.opId) with
    | nil => simp [hKidsY] at hY
    | cons k _ =>
      have hkY : k ∈ competingChildren ys (some op.opId) := by rw [hKidsY]; exact List.Mem.head _
      have hkX := (competingChildren_mem_iff_of_mem_iff hMem (some op.opId) k).mpr hkY
      rw [hXEmpty] at hkX
      cases hkX
  · rfl

theorem UniqueOpIds.filter {α : Type} {xs : List (SlotOp α)} (p : SlotOp α → Bool)
    (h : UniqueOpIds xs) : UniqueOpIds (xs.filter p) := by
  induction xs with
  | nil => simp [UniqueOpIds]
  | cons x rest ih =>
    unfold UniqueOpIds at h
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at h
    have hTail := ih h.2
    simp only [List.filter_cons]
    cases p x
    · exact hTail
    · refine hTail.cons_of_fresh ?_
      intro y hy hEq
      have hyMem : y ∈ rest := (List.mem_filter.mp hy).1
      exact h.1 ⟨y, hyMem, hEq⟩

theorem losingEnds_eq_of_mem_iff {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValidX : ValidSlotOps root xs) (hValidY : ValidSlotOps root ys)
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) :
    losingEnds root xs = losingEnds root ys := by
  have hWEnd : winningEnd root xs = winningEnd root ys :=
    winningEnd_eq_of_mem_iff hValidX hValidY hMem
  unfold losingEnds
  dsimp only
  rw [hWEnd]
  refine sortByStamp_eq_of_mem_iff (hValidX.uniqueOpId.filter _) (hValidY.uniqueOpId.filter _) ?_
  intro op
  simp only [List.mem_filter, Bool.and_eq_true]
  rw [hMem op, isOpEnd_eq_of_mem_iff hMem op]

theorem alternatives_eq_of_mem_iff {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValidX : ValidSlotOps root xs) (hValidY : ValidSlotOps root ys)
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) {dismX dismY : List String}
    (hDism : ∀ id, id ∈ dismX ↔ id ∈ dismY) :
    alternatives root xs dismX = alternatives root ys dismY := by
  unfold alternatives
  rw [losingEnds_eq_of_mem_iff hValidX hValidY hMem]
  refine List.filter_congr ?_
  intro op _
  simp [hDism op.opId]

theorem reduceSlot_eq_of_mem_iff {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValidX : ValidSlotOps root xs) (hValidY : ValidSlotOps root ys)
    (hMem : ∀ x, x ∈ xs ↔ x ∈ ys) {dismX dismY : List String}
    (hDism : ∀ id, id ∈ dismX ↔ id ∈ dismY) :
    reduceSlot root xs dismX = reduceSlot root ys dismY := by
  unfold reduceSlot
  rw [winningPath_eq_of_mem_iff hValidX hValidY hMem,
    winningEnd_eq_of_mem_iff hValidX hValidY hMem,
    losingEnds_eq_of_mem_iff hValidX hValidY hMem,
    alternatives_eq_of_mem_iff hValidX hValidY hMem hDism]

/-- Permutation invariance of `winningPath`. -/
theorem winningPath_perm {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValid : ValidSlotOps root xs) (hPerm : xs.Perm ys) :
    winningPath root xs = winningPath root ys :=
  winningPath_eq_of_mem_iff hValid (hValid.of_perm hPerm) (fun _ => hPerm.mem_iff)

/-- Permutation invariance of `winningEnd`. -/
theorem winningEnd_perm {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValid : ValidSlotOps root xs) (hPerm : xs.Perm ys) :
    winningEnd root xs = winningEnd root ys :=
  winningEnd_eq_of_mem_iff hValid (hValid.of_perm hPerm) (fun _ => hPerm.mem_iff)

/-- Permutation invariance of `losingEnds`. -/
theorem losingEnds_perm {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValid : ValidSlotOps root xs) (hPerm : xs.Perm ys) :
    losingEnds root xs = losingEnds root ys :=
  losingEnds_eq_of_mem_iff hValid (hValid.of_perm hPerm) (fun _ => hPerm.mem_iff)

/-- Permutation invariance of `alternatives`. -/
theorem alternatives_perm {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValid : ValidSlotOps root xs) (hPerm : xs.Perm ys)
    {dismX dismY : List String} (hDism : dismX.Perm dismY) :
    alternatives root xs dismX = alternatives root ys dismY :=
  alternatives_eq_of_mem_iff hValid (hValid.of_perm hPerm) (fun _ => hPerm.mem_iff)
    (fun _ => hDism.mem_iff)

/-- Permutation invariance of `reduceSlot`. -/
theorem reduceSlot_perm {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hValid : ValidSlotOps root xs) (hPerm : xs.Perm ys)
    {dismX dismY : List String} (hDism : dismX.Perm dismY) :
    reduceSlot root xs dismX = reduceSlot root ys dismY :=
  reduceSlot_eq_of_mem_iff hValid (hValid.of_perm hPerm) (fun _ => hPerm.mem_iff)
    (fun _ => hDism.mem_iff)

theorem noConflictingOpId_comm {α : Type} {xs ys : List (SlotOp α)}
    (h : NoConflictingOpId (xs ++ ys)) : NoConflictingOpId (ys ++ xs) := by
  intro a ha b hb hId
  exact h a (List.mem_append.mpr (List.mem_append.mp ha).symm)
    b (List.mem_append.mpr (List.mem_append.mp hb).symm) hId

/-- Commutativity of generic slot reduction over valid deduplicated unions (`NPB1-REDUCE-007`). -/
theorem reduceSlot_dedupUnion_comm {α : Type} {root : Option String} {xs ys : List (SlotOp α)}
    (hX : ValidSlotOps root xs) (hY : ValidSlotOps root ys)
    (hNoConflict : NoConflictingOpId (xs ++ ys))
    (dismX dismY : List String) :
    reduceSlot root (dedupUnion xs ys) (dismX ++ dismY) =
      reduceSlot root (dedupUnion ys xs) (dismY ++ dismX) := by
  have hNoConfYX := noConflictingOpId_comm hNoConflict
  refine reduceSlot_eq_of_mem_iff
    (hX.dedupUnion hY hNoConflict) (hY.dedupUnion hX hNoConfYX) ?_ ?_
  · intro z
    rw [mem_dedupUnion_iff hNoConflict, mem_dedupUnion_iff hNoConfYX]
    exact Or.comm
  · intro id
    simp only [List.mem_append]
    exact Or.comm

/-- Associativity of generic slot reduction over valid deduplicated unions (`NPB1-REDUCE-007`). -/
theorem reduceSlot_dedupUnion_assoc {α : Type} {root : Option String}
    {xs ys zs : List (SlotOp α)}
    (hX : ValidSlotOps root xs) (hY : ValidSlotOps root ys) (hZ : ValidSlotOps root zs)
    (hNoConfXY : NoConflictingOpId (xs ++ ys))
    (hNoConfYZ : NoConflictingOpId (ys ++ zs))
    (hNoConfXYZ : NoConflictingOpId ((xs ++ ys) ++ zs))
    (dismX dismY dismZ : List String) :
    reduceSlot root (dedupUnion (dedupUnion xs ys) zs) ((dismX ++ dismY) ++ dismZ) =
      reduceSlot root (dedupUnion xs (dedupUnion ys zs)) (dismX ++ (dismY ++ dismZ)) := by
  have hValidXY := hX.dedupUnion hY hNoConfXY
  have hValidYZ := hY.dedupUnion hZ hNoConfYZ
  have hNoConfL : NoConflictingOpId (dedupUnion xs ys ++ zs) := by
    intro a ha b hb hId
    have ha' : a ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp ha with haXY | haZ
      · exact List.mem_append_left zs (mem_of_mem_dedupByOpId haXY)
      · exact List.mem_append_right (xs ++ ys) haZ
    have hb' : b ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp hb with hbXY | hbZ
      · exact List.mem_append_left zs (mem_of_mem_dedupByOpId hbXY)
      · exact List.mem_append_right (xs ++ ys) hbZ
    exact hNoConfXYZ a ha' b hb' hId
  have hNoConfR : NoConflictingOpId (xs ++ dedupUnion ys zs) := by
    intro a ha b hb hId
    have ha' : a ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp ha with haX | haYZ
      · exact List.mem_append_left zs (List.mem_append_left ys haX)
      · rcases List.mem_append.mp (mem_of_mem_dedupByOpId haYZ) with haY | haZ
        · exact List.mem_append_left zs (List.mem_append_right xs haY)
        · exact List.mem_append_right (xs ++ ys) haZ
    have hb' : b ∈ (xs ++ ys) ++ zs := by
      rcases List.mem_append.mp hb with hbX | hbYZ
      · exact List.mem_append_left zs (List.mem_append_left ys hbX)
      · rcases List.mem_append.mp (mem_of_mem_dedupByOpId hbYZ) with hbY | hbZ
        · exact List.mem_append_left zs (List.mem_append_right xs hbY)
        · exact List.mem_append_right (xs ++ ys) hbZ
    exact hNoConfXYZ a ha' b hb' hId
  refine reduceSlot_eq_of_mem_iff
    (hValidXY.dedupUnion hZ hNoConfL) (hX.dedupUnion hValidYZ hNoConfR) ?_ ?_
  · intro w
    rw [mem_dedupUnion_iff hNoConfL, mem_dedupUnion_iff hNoConfXY,
      mem_dedupUnion_iff hNoConfR, mem_dedupUnion_iff hNoConfYZ]
    exact or_assoc
  · intro id
    simp only [List.mem_append]
    exact or_assoc

/-- Idempotence of generic slot reduction over valid deduplicated unions (`NPB1-REDUCE-007`). -/
theorem reduceSlot_dedupUnion_idem {α : Type} {root : Option String} {xs : List (SlotOp α)}
    (hX : ValidSlotOps root xs) (dism : List String) :
    reduceSlot root (dedupUnion xs xs) (dism ++ dism) = reduceSlot root xs dism := by
  have hNoConfXX : NoConflictingOpId (xs ++ xs) := by
    intro a ha b hb hId
    rcases List.mem_append.mp ha with ha1 | ha2 <;>
      rcases List.mem_append.mp hb with hb1 | hb2
    · exact hX.uniqueOpId.eq_of_opId_eq ha1 hb1 hId
    · exact hX.uniqueOpId.eq_of_opId_eq ha1 hb2 hId
    · exact hX.uniqueOpId.eq_of_opId_eq ha2 hb1 hId
    · exact hX.uniqueOpId.eq_of_opId_eq ha2 hb2 hId
  refine reduceSlot_eq_of_mem_iff (hX.dedupUnion hX hNoConfXX) hX ?_ ?_
  · intro w
    rw [mem_dedupUnion_iff hNoConfXX]
    exact ⟨fun | Or.inl h => h | Or.inr h => h, Or.inl⟩
  · intro id
    simp only [List.mem_append]
    exact ⟨fun | Or.inl h => h | Or.inr h => h, Or.inl⟩


/-! ### Concrete `decide` Sanity Checks & Axiom Audits -/

private def exOp1 : SlotOp String :=
  { stamp := { hlc := ⟨10, 0⟩, replicaId := "r1", opId := "op1" }
    causalParent := none
    payload := "v1" }

private def exOp2 : SlotOp String :=
  { stamp := { hlc := ⟨20, 0⟩, replicaId := "r2", opId := "op2" }
    causalParent := none
    payload := "v2" }

private def exOp3 : SlotOp String :=
  { stamp := { hlc := ⟨30, 0⟩, replicaId := "r1", opId := "op3" }
    causalParent := some "op1"
    payload := "v3-losing-branch-larger-stamp" }

example : winningEnd none ([] : List (SlotOp String)) = none := by
  simp [winningEnd, winningPath, competingChildren, maxByStamp]

private theorem ex_winningPath_123 :
    winningPath none [exOp1, exOp2, exOp3] = [exOp2] := by
  have hCmp12 : Stamp.compare exOp1.stamp exOp2.stamp = .lt := by decide
  have hRootKids : competingChildren [exOp1, exOp2, exOp3] none = [exOp1, exOp2] := by decide
  have hMax : maxByStamp [exOp1, exOp2] = some exOp2 := by
    simp [maxByStamp, maxStampPair, hCmp12]
  have hStrict : strictCompetingChildren [exOp1, exOp2, exOp3] exOp2 = [] := by decide
  unfold winningPath
  rw [hRootKids, hMax]
  dsimp only
  unfold winningPathFrom
  rw [hStrict]
  simp [maxByStamp]

example :
    winningEnd none [exOp1, exOp2, exOp3] = some exOp2 := by
  simp [winningEnd, ex_winningPath_123]

example :
    losingEnds none [exOp1, exOp2, exOp3] = [exOp3] := by
  unfold losingEnds
  rw [show winningEnd none [exOp1, exOp2, exOp3] = some exOp2 from by
    simp [winningEnd, ex_winningPath_123]]
  decide

example :
    alternatives none [exOp1, exOp2, exOp3] ["op1"] = [exOp3] := by
  unfold alternatives
  rw [show losingEnds none [exOp1, exOp2, exOp3] = [exOp3] from by
    unfold losingEnds
    rw [show winningEnd none [exOp1, exOp2, exOp3] = some exOp2 from by
      simp [winningEnd, ex_winningPath_123]]
    decide]
  decide

example :
    alternatives none [exOp1, exOp2, exOp3] ["op3"] = [] := by
  unfold alternatives
  rw [show losingEnds none [exOp1, exOp2, exOp3] = [exOp3] from by
    unfold losingEnds
    rw [show winningEnd none [exOp1, exOp2, exOp3] = some exOp2 from by
      simp [winningEnd, ex_winningPath_123]]
    decide]
  decide

private def exOp4 : SlotOp String :=
  { stamp := { hlc := ⟨40, 0⟩, replicaId := "r1", opId := "op4" }
    causalParent := some "op3"
    payload := "v4-resurfaced-beneath-dismissed-losing-end" }

private theorem ex_valid_123 : ValidSlotOps none [exOp1, exOp2, exOp3] := by
  refine ⟨by simp [UniqueOpIds, SlotOp.opId, exOp1, exOp2, exOp3], ?_, ?_, ?_⟩
  · intro op hOp
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hOp
    rcases hOp with rfl | rfl | rfl <;> simp [SlotOp.opId, exOp1, exOp2, exOp3]
  · intro op hOp
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hOp
    rcases hOp with rfl | rfl | rfl
    · exact Or.inl rfl
    · exact Or.inl rfl
    · exact Or.inr ⟨exOp1, List.Mem.head _, rfl⟩
  · intro op hOp p hp hPar
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hOp hp
    rcases hOp with rfl | rfl | rfl <;>
      rcases hp with rfl | rfl | rfl <;>
      simp [SlotOp.opId, exOp1, exOp2, exOp3] at hPar
    decide

example :
    winningEnd none [exOp4, exOp1, exOp2, exOp3] = some exOp2 := by
  have heLosing : exOp3 ∈ losingEnds none [exOp1, exOp2, exOp3] := by
    unfold losingEnds
    rw [show winningEnd none [exOp1, exOp2, exOp3] = some exOp2 from by
      simp [winningEnd, ex_winningPath_123]]
    decide
  rw [winningEnd_stable_under_append_to_losing_end ex_valid_123 heLosing rfl (by decide)
    (by simp [exOp1, exOp2, exOp3, exOp4]; decide) (by simp [exOp4])]
  simp [winningEnd, ex_winningPath_123]

example :
    alternatives none [exOp1, exOp2, exOp3] ["op2"] =
      alternatives none [exOp1, exOp2, exOp3] [] :=
  alternatives_dismiss_winningPath_noop ex_valid_123 [] (w := exOp2)
    (by rw [ex_winningPath_123]; exact List.Mem.head _)

example :
    isInConflict none [exOp4, exOp1, exOp2, exOp3] ["op3"] = true := by
  have heLosing : exOp3 ∈ losingEnds none [exOp1, exOp2, exOp3] := by
    unfold losingEnds
    rw [show winningEnd none [exOp1, exOp2, exOp3] = some exOp2 from by
      simp [winningEnd, ex_winningPath_123]]
    decide
  exact (alternatives_resurface_after_dismiss ex_valid_123 ["op3"] heLosing
    (List.Mem.head _) rfl (by decide) (by simp [exOp1, exOp2, exOp3, exOp4]; decide)
    (by simp [exOp4]) (by simp [exOp4]; decide)).2.2.2.2.2.2.2

example :
    reduceSlot none (dedupUnion [exOp1, exOp2] [exOp2, exOp3]) [] =
      reduceSlot none [exOp3, exOp2, exOp1] [] := by
  have hDedup : dedupUnion [exOp1, exOp2] [exOp2, exOp3] = [exOp1, exOp2, exOp3] := by decide
  rw [hDedup]
  have hPerm : ([exOp1, exOp2, exOp3] : List (SlotOp String)).Perm [exOp3, exOp2, exOp1] := by
    decide
  exact reduceSlot_perm ex_valid_123 hPerm List.Perm.nil

#print axioms parentChain_nodup
#print axioms parentChain_getLast_reaches_root
#print axioms acyclic_of_hlcMonotonic
#print axioms reachesRoot_of_valid
#print axioms winningPath_spec
#print axioms isWinningPath_unique
#print axioms existsUnique_winningPath
#print axioms existsUnique_winningEnd
#print axioms winningEnd_eq_none_iff
#print axioms winningPath_stable_under_losing_branch_growth
#print axioms winningEnd_stable_under_losing_branch_growth
#print axioms reduceSlot_dismiss_non_interference
#print axioms alternatives_dismiss_winningPath_noop
#print axioms alternatives_dismiss_nonLeaf_noop
#print axioms alternatives_resurface_after_dismiss
#print axioms reduceSlot_perm
#print axioms reduceSlot_dedupUnion_comm
#print axioms reduceSlot_dedupUnion_assoc
#print axioms reduceSlot_dedupUnion_idem

end Nitpicking.BundleV1
