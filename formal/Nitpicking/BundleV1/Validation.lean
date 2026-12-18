import Nitpicking.BundleV1.Stamp
import Nitpicking.BundleV1.Slot

/-!
Complete `bundle-format/v1` operation model (all 10 `op_type` variants),
ASCII-only label-key case-folding (`NPB1-REDUCE-004`), canonical deduplication
and sorting helpers, structural validity rules (`NPB1-VALID-002`–`003`),
bundle-level Causal Tree acyclicity, and bridge theorems extracting `Slot.lean`
`ValidSlotOps` for every slot family (`NPB1-MODEL-004`).
-/

namespace Nitpicking.BundleV1

/-! ### ASCII-Only Label-Key Case-Folding (`NPB1-REDUCE-004`) -/

/-- Fold ASCII uppercase `'A'`–`'Z'` to `'a'`–`'z'`, leaving all other characters untouched. -/
def asciiLowerChar (c : Char) : Char :=
  if 'A' ≤ c ∧ c ≤ 'Z' then
    Char.ofNat (c.toNat + 32)
  else
    c

/-- ASCII-only lowercase folding for label keys (`NPB1-MODEL-004`, `NPB1-REDUCE-004`). -/
def asciiLower (s : String) : String :=
  String.ofList (s.toList.map asciiLowerChar)

theorem asciiLowerChar_non_upper (c : Char) (h : ¬ ('A' ≤ c ∧ c ≤ 'Z')) :
    asciiLowerChar c = c := by
  unfold asciiLowerChar
  simp [h]

theorem asciiLowerChar_non_ascii (c : Char) (h : 128 ≤ c.toNat) :
    asciiLowerChar c = c := by
  refine asciiLowerChar_non_upper c ?_
  intro ⟨_, hLeZ⟩
  have hZ : c.toNat ≤ ('Z' : Char).toNat := hLeZ
  have hZVal : ('Z' : Char).toNat = 90 := rfl
  omega

theorem asciiLowerChar_idem (c : Char) :
    asciiLowerChar (asciiLowerChar c) = asciiLowerChar c := by
  unfold asciiLowerChar
  split
  · next h =>
    have hA : ('A' : Char).toNat ≤ c.toNat := h.1
    have hZ : c.toNat ≤ ('Z' : Char).toNat := h.2
    have hAVal : ('A' : Char).toNat = 65 := rfl
    have hZVal : ('Z' : Char).toNat = 90 := rfl
    have hValid : Nat.isValidChar (c.toNat + 32) := by
      unfold Nat.isValidChar
      left
      omega
    have hVal : (Char.ofNat (c.toNat + 32)).toNat = c.toNat + 32 := by
      simp only [Char.ofNat, hValid, ↓reduceDIte]
      rfl
    split
    · next h2 =>
      have hZ2 : (Char.ofNat (c.toNat + 32)).toNat ≤ ('Z' : Char).toNat := h2.2
      rw [hVal] at hZ2
      omega
    · rfl
  · rfl

theorem asciiLower_idem (s : String) : asciiLower (asciiLower s) = asciiLower s := by
  unfold asciiLower
  rw [String.toList_ofList, List.map_map]
  congr 1
  refine List.map_congr_left ?_
  intro c _
  exact asciiLowerChar_idem c


/-! ### Generic Strict-Total-Order Deduplicating Sort -/

/-- Specification of a strict total order paired with a matching `Ordering` comparator. -/
structure StrictTotalOrder {α : Type} (lt : α → α → Prop) (cmp : α → α → Ordering) : Prop where
  irrefl : ∀ a, ¬ lt a a
  trans : ∀ {a b c}, lt a b → lt b c → lt a c
  cmp_lt : ∀ {a b}, cmp a b = .lt ↔ lt a b
  cmp_eq : ∀ {a b}, cmp a b = .eq ↔ a = b
  cmp_gt : ∀ {a b}, cmp a b = .gt ↔ lt b a

/-- Insert `x` into a strictly sorted list ordered by `cmp`, deduplicating `.eq` matches. -/
def insertUniqueBy {α : Type} (cmp : α → α → Ordering) (x : α) : List α → List α
  | [] => [x]
  | y :: ys =>
    match cmp x y with
    | .lt => x :: y :: ys
    | .eq => y :: ys
    | .gt => y :: insertUniqueBy cmp x ys

/-- Canonically sort and deduplicate a list under `cmp`. -/
def sortUniqueBy {α : Type} (cmp : α → α → Ordering) : List α → List α
  | [] => []
  | x :: xs => insertUniqueBy cmp x (sortUniqueBy cmp xs)

theorem mem_insertUniqueBy {α : Type} {lt : α → α → Prop} {cmp : α → α → Ordering}
    (hOrd : StrictTotalOrder lt cmp) (x z : α) (xs : List α) :
    z ∈ insertUniqueBy cmp x xs ↔ z = x ∨ z ∈ xs := by
  induction xs with
  | nil => simp [insertUniqueBy]
  | cons y ys ih =>
    unfold insertUniqueBy
    cases hCmp : cmp x y
    · simp [List.mem_cons]
    · have hXY : x = y := hOrd.cmp_eq.mp hCmp
      subst hXY
      simp only [List.mem_cons]
      constructor
      · intro h; exact Or.inr h
      · intro h
        rcases h with rfl | h
        · exact Or.inl rfl
        · exact h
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

theorem mem_sortUniqueBy {α : Type} {lt : α → α → Prop} {cmp : α → α → Ordering}
    (hOrd : StrictTotalOrder lt cmp) (z : α) (xs : List α) :
    z ∈ sortUniqueBy cmp xs ↔ z ∈ xs := by
  induction xs with
  | nil => simp [sortUniqueBy]
  | cons y ys ih =>
    unfold sortUniqueBy
    rw [mem_insertUniqueBy hOrd, List.mem_cons, ih]

theorem pairwise_insertUniqueBy {α : Type} {lt : α → α → Prop} {cmp : α → α → Ordering}
    (hOrd : StrictTotalOrder lt cmp) {x : α} {xs : List α} (hSorted : xs.Pairwise lt) :
    (insertUniqueBy cmp x xs).Pairwise lt := by
  induction xs with
  | nil => simp [insertUniqueBy]
  | cons y ys ih =>
    unfold insertUniqueBy
    have hYRel := (List.pairwise_cons.mp hSorted).1
    have hYSorted := (List.pairwise_cons.mp hSorted).2
    cases hCmp : cmp x y
    · have hLt : lt x y := hOrd.cmp_lt.mp hCmp
      refine List.pairwise_cons.mpr ⟨?_, hSorted⟩
      intro z hz
      cases hz with
      | head => exact hLt
      | tail _ hzTail => exact hOrd.trans hLt (hYRel z hzTail)
    · exact hSorted
    · have hGt : lt y x := hOrd.cmp_gt.mp hCmp
      refine List.pairwise_cons.mpr ⟨?_, ih hYSorted⟩
      intro z hz
      rw [mem_insertUniqueBy hOrd] at hz
      cases hz with
      | inl hZX => rw [hZX]; exact hGt
      | inr hZYs => exact hYRel z hZYs

theorem pairwise_sortUniqueBy {α : Type} {lt : α → α → Prop} {cmp : α → α → Ordering}
    (hOrd : StrictTotalOrder lt cmp) (xs : List α) :
    (sortUniqueBy cmp xs).Pairwise lt := by
  induction xs with
  | nil => simp [sortUniqueBy]
  | cons y ys ih =>
    unfold sortUniqueBy
    exact pairwise_insertUniqueBy hOrd ih

theorem nodup_of_pairwise_irrefl {α : Type} {lt : α → α → Prop}
    (hIrrefl : ∀ a, ¬ lt a a) {xs : List α} (hSorted : xs.Pairwise lt) :
    xs.Nodup := by
  induction xs with
  | nil => simp
  | cons x rest ih =>
    have hRel := (List.pairwise_cons.mp hSorted).1
    have hTail := (List.pairwise_cons.mp hSorted).2
    refine List.nodup_cons.mpr ⟨?_, ih hTail⟩
    intro hx
    exact hIrrefl x (hRel x hx)

theorem eq_of_pairwise_lt_of_mem_iff {α : Type} {lt : α → α → Prop}
    (hIrrefl : ∀ a, ¬ lt a a) (hTrans : ∀ {a b c}, lt a b → lt b c → lt a c)
    {xs ys : List α} (hXs : xs.Pairwise lt) (hYs : ys.Pairwise lt)
    (hMem : ∀ z, z ∈ xs ↔ z ∈ ys) : xs = ys := by
  induction xs generalizing ys with
  | nil =>
    cases ys with
    | nil => rfl
    | cons y _ =>
      have hy : y ∈ ([] : List α) := (hMem y).mpr (List.Mem.head _)
      cases hy
  | cons x rest ih =>
    cases ys with
    | nil =>
      have hx : x ∈ ([] : List α) := (hMem x).mp (List.Mem.head _)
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
            exact absurd (hTrans (hyRel x hxRest) (hxRel y hyRest)) (hIrrefl _)
      subst hxy
      congr 1
      refine ih (List.pairwise_cons.mp hXs).2 (List.pairwise_cons.mp hYs).2 ?_
      intro z
      constructor
      · intro hz
        have hzY := (hMem z).mp (List.Mem.tail x hz)
        cases hzY with
        | head => exact absurd (hxRel x hz) (hIrrefl _)
        | tail _ hzRest => exact hzRest
      · intro hz
        have hzX := (hMem z).mpr (List.Mem.tail x hz)
        cases hzX with
        | head => exact absurd (hyRel x hz) (hIrrefl _)
        | tail _ hzRest => exact hzRest

theorem sortUniqueBy_eq_of_mem_iff {α : Type} {lt : α → α → Prop} {cmp : α → α → Ordering}
    (hOrd : StrictTotalOrder lt cmp) {xs ys : List α}
    (hMem : ∀ z, z ∈ xs ↔ z ∈ ys) :
    sortUniqueBy cmp xs = sortUniqueBy cmp ys := by
  refine eq_of_pairwise_lt_of_mem_iff hOrd.irrefl hOrd.trans
    (pairwise_sortUniqueBy hOrd xs) (pairwise_sortUniqueBy hOrd ys) ?_
  intro z
  rw [mem_sortUniqueBy hOrd, mem_sortUniqueBy hOrd]
  exact hMem z

/-- `StrictTotalOrder` instance for unsigned UTF-8 string comparison (`Stamp.lean`). -/
theorem utf8StrictTotalOrder : StrictTotalOrder utf8Lt utf8Compare where
  irrefl := utf8Lt_irrefl
  trans := utf8Lt_trans
  cmp_lt := utf8Compare_eq_lt_iff
  cmp_eq := utf8Compare_eq_eq_iff
  cmp_gt := utf8Compare_eq_gt_iff

/-- Canonically sort and deduplicate strings in unsigned UTF-8 byte order. -/
def sortUniqueStrings (xs : List String) : List String :=
  sortUniqueBy utf8Compare xs

/-- Strictly ascending unsigned UTF-8 byte order on string lists (`NPB1-VALID-001`). -/
def StrictlySortedUtf8 (xs : List String) : Prop :=
  xs.Pairwise utf8Lt

/-- Lexicographical unsigned UTF-8 byte order on ordered string pairs. -/
def stringPairLt (a b : String × String) : Prop :=
  utf8Lt a.1 b.1 ∨ (a.1 = b.1 ∧ utf8Lt a.2 b.2)

/-- Computable lexicographical unsigned UTF-8 comparison on ordered string pairs. -/
def stringPairCompare (a b : String × String) : Ordering :=
  match utf8Compare a.1 b.1 with
  | .lt => .lt
  | .gt => .gt
  | .eq => utf8Compare a.2 b.2

theorem stringPairStrictTotalOrder : StrictTotalOrder stringPairLt stringPairCompare where
  irrefl a h := by
    cases h with
    | inl h1 => exact utf8Lt_irrefl _ h1
    | inr h2 => exact utf8Lt_irrefl _ h2.2
  trans {a b c} hab hbc := by
    cases hab with
    | inl h1 =>
      cases hbc with
      | inl h2 => exact Or.inl (utf8Lt_trans h1 h2)
      | inr h2 => exact Or.inl (by rw [← h2.1]; exact h1)
    | inr h1 =>
      cases hbc with
      | inl h2 => exact Or.inl (by rw [h1.1]; exact h2)
      | inr h2 => exact Or.inr ⟨h1.1.trans h2.1, utf8Lt_trans h1.2 h2.2⟩
  cmp_lt {a b} := by
    unfold stringPairCompare stringPairLt
    cases h1 : utf8Compare a.1 b.1
    · simp [utf8Compare_eq_lt_iff.mp h1]
    · have hEq : a.1 = b.1 := utf8Compare_eq_eq_iff.mp h1
      constructor
      · intro h2; exact Or.inr ⟨hEq, utf8Compare_eq_lt_iff.mp h2⟩
      · intro hlt
        cases hlt with
        | inl h => exact absurd h (by rw [hEq]; exact utf8Lt_irrefl _)
        | inr h => exact utf8Compare_eq_lt_iff.mpr h.2
    · have hGt : utf8Lt b.1 a.1 := utf8Compare_eq_gt_iff.mp h1
      constructor
      · intro h; cases h
      · intro hlt
        cases hlt with
        | inl h => exact absurd h (utf8Lt_asymm hGt)
        | inr h => exact absurd hGt (by rw [h.1]; exact utf8Lt_irrefl _)
  cmp_eq {a b} := by
    cases a with
    | mk a1 a2 =>
      cases b with
      | mk b1 b2 =>
        unfold stringPairCompare
        cases h1 : utf8Compare a1 b1
        · have hlt := utf8Compare_eq_lt_iff.mp h1
          simp [show a1 ≠ b1 from fun h => by rw [h] at hlt; exact utf8Lt_irrefl _ hlt]
        · have heq := utf8Compare_eq_eq_iff.mp h1
          simp [heq, utf8Compare_eq_eq_iff]
        · have hgt := utf8Compare_eq_gt_iff.mp h1
          simp [show a1 ≠ b1 from fun h => by rw [h] at hgt; exact utf8Lt_irrefl _ hgt]
  cmp_gt {a b} := by
    unfold stringPairCompare stringPairLt
    cases h1 : utf8Compare a.1 b.1
    · have hLt : utf8Lt a.1 b.1 := utf8Compare_eq_lt_iff.mp h1
      constructor
      · intro h; cases h
      · intro hgt
        cases hgt with
        | inl h => exact absurd h (utf8Lt_asymm hLt)
        | inr h => exact absurd hLt (by rw [h.1]; exact utf8Lt_irrefl _)
    · have hEq : a.1 = b.1 := utf8Compare_eq_eq_iff.mp h1
      constructor
      · intro h2; exact Or.inr ⟨hEq.symm, utf8Compare_eq_gt_iff.mp h2⟩
      · intro hgt
        cases hgt with
        | inl h => exact absurd h (by rw [hEq]; exact utf8Lt_irrefl _)
        | inr h => exact utf8Compare_eq_gt_iff.mpr h.2
    · simp [utf8Compare_eq_gt_iff.mp h1]

/-- Canonically sort and deduplicate ordered string pairs. -/
def sortUniqueStringPairs (xs : List (String × String)) : List (String × String) :=
  sortUniqueBy stringPairCompare xs


/-! ### Domain Enumerations & All 10 `op_type` Variants (`NPB1-MODEL-002`, `NPB1-OP-004`) -/

/-- Canonical ticket priority (`NPB1-TYPE-005`). -/
inductive Priority where
  | p0
  | p1
  | p2
  | p3
  | p4
  deriving DecidableEq, Repr, Inhabited

/-- Canonical ticket lifecycle state (`NPB1-TYPE-005`). -/
inductive TicketState where
  | openState
  | deferred
  | closed
  deriving DecidableEq, Repr, Inhabited

/-- The five scalar ticket fields (`NPB1-MODEL-002`, `NPB1-MODEL-004`). -/
inductive FieldName where
  | title
  | description
  | acceptanceCriteria
  | priority
  | parent
  deriving DecidableEq, Repr, Inhabited

/-- Typed scalar field update payload (`NPB1-MODEL-002`, `NPB1-OP-004`). -/
inductive FieldPayload where
  | title (value : String)
  | description (value : String)
  | acceptanceCriteria (value : String)
  | priority (value : Priority)
  | parent (value : Option String)
  deriving DecidableEq, Repr

/-- Target `FieldName` of a `FieldPayload`. -/
def FieldPayload.field : FieldPayload → FieldName
  | .title _ => .title
  | .description _ => .description
  | .acceptanceCriteria _ => .acceptanceCriteria
  | .priority _ => .priority
  | .parent _ => .parent

/-- Blocking direction for a canonical pair `[ticketA, ticketB]` (`NPB1-MODEL-002`). -/
inductive BlockingDirection where
  | none
  | aBlockedByB
  | bBlockedByA
  deriving DecidableEq, Repr, Inhabited

/-- Related-to relationship state for a canonical pair `[ticketA, ticketB]` (`NPB1-MODEL-002`). -/
inductive RelatedState where
  | absent
  | present
  deriving DecidableEq, Repr, Inhabited

/-- All ten `bundle-format/v1` operation types (`NPB1-MODEL-002`, `NPB1-OP-004`). -/
inductive OpType where
  | ticketCreate
  | fieldUpdate
  | stateSet
  | ticketDelete
  | labelSet
  | labelRemove
  | blockingSet
  | relatedSet
  | commentAdd
  | branchDismiss
  deriving DecidableEq, Repr, Inhabited

/-- Canonical pair of relationship endpoints `[ticketA, ticketB]` (`NPB1-MODEL-002`). -/
structure Endpoints where
  ticketA : String
  ticketB : String
  deriving DecidableEq, Repr, Inhabited

/-- Whether `ep` contains `tid` as either endpoint. -/
def Endpoints.contains (ep : Endpoints) (tid : String) : Bool :=
  decide (ep.ticketA = tid ∨ ep.ticketB = tid)

/-- Return the peer endpoint of `tid` in `ep`, if `tid` is one of its endpoints. -/
def Endpoints.peer (ep : Endpoints) (tid : String) : Option String :=
  if ep.ticketA = tid then some ep.ticketB
  else if ep.ticketB = tid then some ep.ticketA
  else none

/-- Strict lexicographical unsigned UTF-8 byte order on `Endpoints`. -/
def Endpoints.lt (a b : Endpoints) : Prop :=
  utf8Lt a.ticketA b.ticketA ∨ (a.ticketA = b.ticketA ∧ utf8Lt a.ticketB b.ticketB)

/-- Computable lexicographical comparison on `Endpoints`. -/
def Endpoints.compare (a b : Endpoints) : Ordering :=
  match utf8Compare a.ticketA b.ticketA with
  | .lt => .lt
  | .gt => .gt
  | .eq => utf8Compare a.ticketB b.ticketB

theorem endpointsStrictTotalOrder : StrictTotalOrder Endpoints.lt Endpoints.compare where
  irrefl a h := by
    cases h with
    | inl h1 => exact utf8Lt_irrefl _ h1
    | inr h2 => exact utf8Lt_irrefl _ h2.2
  trans {a b c} hab hbc := by
    cases hab with
    | inl h1 =>
      cases hbc with
      | inl h2 => exact Or.inl (utf8Lt_trans h1 h2)
      | inr h2 => exact Or.inl (by rw [← h2.1]; exact h1)
    | inr h1 =>
      cases hbc with
      | inl h2 => exact Or.inl (by rw [h1.1]; exact h2)
      | inr h2 => exact Or.inr ⟨h1.1.trans h2.1, utf8Lt_trans h1.2 h2.2⟩
  cmp_lt {a b} := by
    unfold Endpoints.compare Endpoints.lt
    cases h1 : utf8Compare a.ticketA b.ticketA
    · simp [utf8Compare_eq_lt_iff.mp h1]
    · have hEq : a.ticketA = b.ticketA := utf8Compare_eq_eq_iff.mp h1
      constructor
      · intro h2; exact Or.inr ⟨hEq, utf8Compare_eq_lt_iff.mp h2⟩
      · intro hlt
        cases hlt with
        | inl h => exact absurd h (by rw [hEq]; exact utf8Lt_irrefl _)
        | inr h => exact utf8Compare_eq_lt_iff.mpr h.2
    · have hGt : utf8Lt b.ticketA a.ticketA := utf8Compare_eq_gt_iff.mp h1
      constructor
      · intro h; cases h
      · intro hlt
        cases hlt with
        | inl h => exact absurd h (utf8Lt_asymm hGt)
        | inr h => exact absurd hGt (by rw [h.1]; exact utf8Lt_irrefl _)
  cmp_eq {a b} := by
    cases a with
    | mk a1 a2 =>
      cases b with
      | mk b1 b2 =>
        unfold Endpoints.compare
        cases h1 : utf8Compare a1 b1
        · have hlt := utf8Compare_eq_lt_iff.mp h1
          simp [show a1 ≠ b1 from fun h => by rw [h] at hlt; exact utf8Lt_irrefl _ hlt]
        · have heq := utf8Compare_eq_eq_iff.mp h1
          simp [heq, utf8Compare_eq_eq_iff]
        · have hgt := utf8Compare_eq_gt_iff.mp h1
          simp [show a1 ≠ b1 from fun h => by rw [h] at hgt; exact utf8Lt_irrefl _ hgt]
  cmp_gt {a b} := by
    unfold Endpoints.compare Endpoints.lt
    cases h1 : utf8Compare a.ticketA b.ticketA
    · have hLt : utf8Lt a.ticketA b.ticketA := utf8Compare_eq_lt_iff.mp h1
      constructor
      · intro h; cases h
      · intro hgt
        cases hgt with
        | inl h => exact absurd h (utf8Lt_asymm hLt)
        | inr h => exact absurd hLt (by rw [h.1]; exact utf8Lt_irrefl _)
    · have hEq : a.ticketA = b.ticketA := utf8Compare_eq_eq_iff.mp h1
      constructor
      · intro h2; exact Or.inr ⟨hEq.symm, utf8Compare_eq_gt_iff.mp h2⟩
      · intro hgt
        cases hgt with
        | inl h => exact absurd h (by rw [hEq]; exact utf8Lt_irrefl _)
        | inr h => exact utf8Compare_eq_gt_iff.mpr h.2
    · simp [utf8Compare_eq_gt_iff.mp h1]

/-- Canonically sort and deduplicate `Endpoints` values. -/
def sortUniqueEndpoints (xs : List Endpoints) : List Endpoints :=
  sortUniqueBy Endpoints.compare xs

/-- Target scope carried by an `Operation` (`NPB1-MODEL-002` item 7). -/
inductive OpScope where
  | ticket (ticketId : String)
  | pair (endpoints : Endpoints)
  | none
  deriving DecidableEq, Repr, Inhabited

/-- Typed payload across all ten `op_type` variants (`NPB1-MODEL-002`, `NPB1-OP-004`). -/
inductive OpPayload where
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
  | blockingSet (direction : BlockingDirection)
  | relatedSet (state : RelatedState)
  | commentAdd (commentId : String) (body : String) (observedSlotOps : List String)
  | branchDismiss
  deriving DecidableEq, Repr

/-- Map an `OpPayload` to its `OpType`. -/
def OpPayload.opType : OpPayload → OpType
  | .ticketCreate _ _ _ _ _ _ => .ticketCreate
  | .fieldUpdate _ => .fieldUpdate
  | .stateSet _ => .stateSet
  | .ticketDelete _ => .ticketDelete
  | .labelSet _ _ => .labelSet
  | .labelRemove _ => .labelRemove
  | .blockingSet _ => .blockingSet
  | .relatedSet _ => .relatedSet
  | .commentAdd _ _ _ => .commentAdd
  | .branchDismiss => .branchDismiss

/-- Complete logical `bundle-format/v1` `Operation` record (`NPB1-MODEL-002`). -/
structure Operation where
  stamp : Stamp
  causalParent : Option String
  wallTimeMs : Nat
  author : String
  scope : OpScope
  payload : OpPayload
  deriving DecidableEq, Repr

/-- Operation identifier (`op_id`) of an `Operation`. -/
def Operation.opId (op : Operation) : String :=
  op.stamp.opId

/-- Hybrid Logical Clock pair of an `Operation`. -/
def Operation.hlc (op : Operation) : HLC :=
  op.stamp.hlc

/-- Originating replica identifier of an `Operation`. -/
def Operation.replicaId (op : Operation) : String :=
  op.stamp.replicaId

/-- Operation type of an `Operation`. -/
def Operation.opType (op : Operation) : OpType :=
  op.payload.opType

/-- Extract `ticket_id` when `op` has ticket scope. -/
def Operation.ticketId? (op : Operation) : Option String :=
  match op.scope with
  | .ticket tid => some tid
  | _ => none

/-- Extract `endpoints` when `op` has pair scope. -/
def Operation.endpoints? (op : Operation) : Option Endpoints :=
  match op.scope with
  | .pair ep => some ep
  | _ => none

/-- Whether `op` is a `ticket_create` targeting `tid`. -/
def Operation.isTicketCreateFor (op : Operation) (tid : String) : Bool :=
  match op.scope, op.payload with
  | .ticket t, .ticketCreate _ _ _ _ _ _ => decide (t = tid)
  | _, _ => false

/-- Whether `op` is a `ticket_delete` targeting `tid`. -/
def Operation.isTicketDeleteFor (op : Operation) (tid : String) : Bool :=
  match op.scope, op.payload with
  | .ticket t, .ticketDelete _ => decide (t = tid)
  | _, _ => false

/-- Whether `op` is a `state_set("closed")` targeting `tid`. -/
def Operation.isStateCloseFor (op : Operation) (tid : String) : Bool :=
  match op.scope, op.payload with
  | .ticket t, .stateSet .closed => decide (t = tid)
  | _, _ => false

/-- Whether `op` writes one of the five Causal Tree slots (`NPB1-MODEL-004`). -/
def Operation.isSlotWriter (op : Operation) : Bool :=
  match op.payload with
  | .fieldUpdate _ | .stateSet _ | .labelSet _ _ | .labelRemove _
  | .blockingSet _ | .relatedSet _ => true
  | _ => false

/-- Whether `op` is ticket-scoped for `tid` or pair-scoped with an endpoint equal to `tid`. -/
def Operation.touchesTicket (op : Operation) (tid : String) : Bool :=
  match op.scope with
  | .ticket t => decide (t = tid)
  | .pair ep => ep.contains tid
  | .none => false

/-- Logical `bundle-format/v1` `Bundle` (`NPB1-MODEL-001`). -/
structure Bundle where
  bundlePrefix : String
  operations : List Operation
  deriving DecidableEq, Repr


/-! ### Bundle Lookup, Deduplication & Stamp Sorting (`NPB1-VALID-003`) -/

/-- Look up an operation by `op_id` in a bundle operation list. -/
def lookupBundleOp (ops : List Operation) (id : String) : Option Operation :=
  match ops with
  | [] => none
  | op :: rest =>
    if op.opId = id then some op else lookupBundleOp rest id

theorem lookupBundleOp_mem {ops : List Operation} {id : String} {op : Operation}
    (h : lookupBundleOp ops id = some op) : op ∈ ops := by
  induction ops with
  | nil => simp [lookupBundleOp] at h
  | cons x xs ih =>
    unfold lookupBundleOp at h
    split at h
    · cases h; exact List.Mem.head xs
    · exact List.Mem.tail x (ih h)

theorem lookupBundleOp_opId {ops : List Operation} {id : String} {op : Operation}
    (h : lookupBundleOp ops id = some op) : op.opId = id := by
  induction ops with
  | nil => simp [lookupBundleOp] at h
  | cons x xs ih =>
    unfold lookupBundleOp at h
    split at h
    · next hEq => cases h; exact hEq
    · exact ih h

/-- Every operation in `ops` has a distinct `op_id`. -/
def UniqueBundleOpIds (ops : List Operation) : Prop :=
  (ops.map Operation.opId).Nodup

/-- No two entries in `ops` share an `op_id` with different content (`NPB1-VALID-003`). -/
def NoConflictingBundleOpId (ops : List Operation) : Prop :=
  ∀ a ∈ ops, ∀ b ∈ ops, a.opId = b.opId → a = b

theorem UniqueBundleOpIds.eq_of_opId_eq {ops : List Operation} (h : UniqueBundleOpIds ops)
    {a b : Operation} (ha : a ∈ ops) (hb : b ∈ ops) (hId : a.opId = b.opId) : a = b := by
  induction ops with
  | nil => cases ha
  | cons x xs ih =>
    unfold UniqueBundleOpIds at h
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at h
    have hTail : UniqueBundleOpIds xs := h.2
    cases ha with
    | head =>
      cases hb with
      | head => rfl
      | tail _ hbTail => exact absurd ⟨b, hbTail, hId.symm⟩ h.1
    | tail _ haTail =>
      cases hb with
      | head => exact absurd ⟨a, haTail, hId⟩ h.1
      | tail _ hbTail => exact ih hTail haTail hbTail

theorem UniqueBundleOpIds.noConflicting {ops : List Operation} (h : UniqueBundleOpIds ops) :
    NoConflictingBundleOpId ops :=
  fun _ ha _ hb hId => h.eq_of_opId_eq ha hb hId

theorem UniqueBundleOpIds.eq_of_stamp_eq {ops : List Operation} (h : UniqueBundleOpIds ops)
    {a b : Operation} (ha : a ∈ ops) (hb : b ∈ ops) (hStamp : a.stamp = b.stamp) : a = b :=
  h.eq_of_opId_eq ha hb (congrArg Stamp.opId hStamp)

theorem UniqueBundleOpIds.of_perm {xs ys : List Operation}
    (hPerm : xs.Perm ys) (h : UniqueBundleOpIds xs) : UniqueBundleOpIds ys := by
  unfold UniqueBundleOpIds at h ⊢
  exact (hPerm.map Operation.opId).nodup_iff.mp h

theorem UniqueBundleOpIds.cons_of_fresh {x : Operation} {xs : List Operation}
    (hFresh : ∀ op ∈ xs, op.opId ≠ x.opId) (hXs : UniqueBundleOpIds xs) :
    UniqueBundleOpIds (x :: xs) := by
  unfold UniqueBundleOpIds at hXs ⊢
  simp only [List.map_cons, List.nodup_cons, List.mem_map]
  refine ⟨?_, hXs⟩
  intro ⟨op, hMem, hEq⟩
  exact hFresh op hMem hEq

theorem UniqueBundleOpIds.filter {xs : List Operation} (p : Operation → Bool)
    (h : UniqueBundleOpIds xs) : UniqueBundleOpIds (xs.filter p) := by
  induction xs with
  | nil => simp [UniqueBundleOpIds]
  | cons x rest ih =>
    unfold UniqueBundleOpIds at h
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at h
    have hTail := ih h.2
    simp only [List.filter_cons]
    cases p x
    · exact hTail
    · refine hTail.cons_of_fresh ?_
      intro y hy hEq
      exact h.1 ⟨y, (List.mem_filter.mp hy).1, hEq⟩

theorem lookupBundleOp_eq_some_of_mem {ops : List Operation} {op : Operation}
    (hMem : op ∈ ops) (hNoConf : NoConflictingBundleOpId ops) :
    lookupBundleOp ops op.opId = some op := by
  induction ops with
  | nil => cases hMem
  | cons x xs ih =>
    unfold lookupBundleOp
    split
    · next hEq =>
      have hX : x = op := hNoConf x (List.Mem.head xs) op hMem hEq
      simp [hX]
    · next hNe =>
      cases hMem with
      | head => exact absurd rfl hNe
      | tail _ hTail =>
        exact ih hTail (fun a ha b hb => hNoConf a (List.Mem.tail x ha) b (List.Mem.tail x hb))

theorem lookupBundleOp_eq_none_of_not_mem {ops : List Operation} {id : String}
    (hNot : ∀ op ∈ ops, op.opId ≠ id) : lookupBundleOp ops id = none := by
  induction ops with
  | nil => rfl
  | cons x xs ih =>
    unfold lookupBundleOp
    split
    · next hEq => exact absurd hEq (hNot x (List.Mem.head xs))
    · exact ih (fun op hOp => hNot op (List.Mem.tail x hOp))

theorem lookupBundleOp_eq_of_mem_iff {xs ys : List Operation}
    (hNoConfX : NoConflictingBundleOpId xs) (hNoConfY : NoConflictingBundleOpId ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (id : String) :
    lookupBundleOp xs id = lookupBundleOp ys id := by
  cases hX : lookupBundleOp xs id with
  | none =>
    refine (lookupBundleOp_eq_none_of_not_mem ?_).symm
    intro op hOpY hId
    have hOpX : op ∈ xs := (hMem op).mpr hOpY
    have hSome := lookupBundleOp_eq_some_of_mem hOpX hNoConfX
    rw [hId, hX] at hSome
    cases hSome
  | some op =>
    have hOpX := lookupBundleOp_mem hX
    have hId := lookupBundleOp_opId hX
    have hOpY := (hMem op).mp hOpX
    rw [← hId]
    exact (lookupBundleOp_eq_some_of_mem hOpY hNoConfY).symm

/-- Deduplicate bundle operations by `op_id`, keeping the last occurrence (`NPB1-VALID-003`). -/
def dedupBundleOps : List Operation → List Operation
  | [] => []
  | x :: xs =>
    if (dedupBundleOps xs).any (fun y => decide (y.opId = x.opId)) then
      dedupBundleOps xs
    else
      x :: dedupBundleOps xs

/-- Deduplicated union of two bundle operation lists (`NPB1-VALID-003`, `NPB1-REDUCE-007`). -/
def dedupBundleUnion (xs ys : List Operation) : List Operation :=
  dedupBundleOps (xs ++ ys)

theorem mem_of_mem_dedupBundleOps {ops : List Operation} {x : Operation}
    (h : x ∈ dedupBundleOps ops) : x ∈ ops := by
  induction ops with
  | nil => simp [dedupBundleOps] at h
  | cons y ys ih =>
    unfold dedupBundleOps at h
    split at h
    · exact List.Mem.tail y (ih h)
    · cases h with
      | head => exact List.Mem.head ys
      | tail _ hTail => exact List.Mem.tail y (ih hTail)

theorem uniqueBundleOpIds_dedupBundleOps (ops : List Operation) :
    UniqueBundleOpIds (dedupBundleOps ops) := by
  induction ops with
  | nil => simp [dedupBundleOps, UniqueBundleOpIds]
  | cons y ys ih =>
    unfold dedupBundleOps
    split
    · exact ih
    · next hNo =>
      refine ih.cons_of_fresh ?_
      intro z hz hEq
      apply hNo
      exact List.any_eq_true.mpr ⟨z, hz, decide_eq_true hEq⟩

theorem mem_dedupBundleOps_iff {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops) {x : Operation} :
    x ∈ dedupBundleOps ops ↔ x ∈ ops := by
  constructor
  · exact mem_of_mem_dedupBundleOps
  · intro hMem
    induction ops with
    | nil => cases hMem
    | cons y ys ih =>
      have hTailNoConf : NoConflictingBundleOpId ys :=
        fun a ha b hb => hNoConf a (List.Mem.tail y ha) b (List.Mem.tail y hb)
      unfold dedupBundleOps
      split
      · next hAny =>
        cases hMem with
        | head =>
          rcases List.any_eq_true.mp hAny with ⟨z, hzDedup, hzEq⟩
          have hzMem : z ∈ ys := mem_of_mem_dedupBundleOps hzDedup
          have hzId : z.opId = x.opId := of_decide_eq_true hzEq
          have hZX : z = x := hNoConf z (List.Mem.tail x hzMem) x (List.Mem.head ys) hzId
          rwa [← hZX]
        | tail _ hTail => exact ih hTailNoConf hTail
      · cases hMem with
        | head => exact List.Mem.head _
        | tail _ hTail => exact List.Mem.tail y (ih hTailNoConf hTail)

theorem mem_dedupBundleUnion_iff {xs ys : List Operation}
    (hNoConf : NoConflictingBundleOpId (xs ++ ys)) {x : Operation} :
    x ∈ dedupBundleUnion xs ys ↔ x ∈ xs ∨ x ∈ ys := by
  unfold dedupBundleUnion
  rw [mem_dedupBundleOps_iff hNoConf, List.mem_append]

theorem noConflictingBundleOpId_comm {xs ys : List Operation}
    (h : NoConflictingBundleOpId (xs ++ ys)) : NoConflictingBundleOpId (ys ++ xs) := by
  intro a ha b hb hId
  exact h a (List.mem_append.mpr (List.mem_append.mp ha).symm)
    b (List.mem_append.mpr (List.mem_append.mp hb).symm) hId

/-- Canonical insertion of `Operation` by strictly ascending 4-tuple stamp. -/
def insertOpByStamp (op : Operation) : List Operation → List Operation
  | [] => [op]
  | x :: xs =>
    match Stamp.compare op.stamp x.stamp with
    | .lt => op :: x :: xs
    | .eq => op :: x :: xs
    | .gt => x :: insertOpByStamp op xs

/-- Canonical sort of `Operation` lists by 4-tuple operation stamp (`NPB1-MODEL-003`). -/
def sortOpsByStamp : List Operation → List Operation
  | [] => []
  | x :: xs => insertOpByStamp x (sortOpsByStamp xs)

/-- Strictly ascending 4-tuple stamp order on `Operation` lists. -/
def StrictlySortedOps (xs : List Operation) : Prop :=
  xs.Pairwise (fun a b => a.stamp < b.stamp)

theorem mem_insertOpByStamp (op x : Operation) (xs : List Operation) :
    x ∈ insertOpByStamp op xs ↔ x = op ∨ x ∈ xs := by
  induction xs with
  | nil => simp [insertOpByStamp]
  | cons y ys ih =>
    unfold insertOpByStamp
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

theorem mem_sortOpsByStamp (x : Operation) (xs : List Operation) :
    x ∈ sortOpsByStamp xs ↔ x ∈ xs := by
  induction xs with
  | nil => simp [sortOpsByStamp]
  | cons y ys ih =>
    unfold sortOpsByStamp
    rw [mem_insertOpByStamp, List.mem_cons, ih]

theorem strictlySortedOps_insertOpByStamp {op : Operation} {xs : List Operation}
    (hSorted : StrictlySortedOps xs) (hFresh : ∀ x ∈ xs, op.stamp ≠ x.stamp) :
    StrictlySortedOps (insertOpByStamp op xs) := by
  induction xs with
  | nil => simp [insertOpByStamp, StrictlySortedOps]
  | cons y ys ih =>
    unfold insertOpByStamp
    have hYSorted : StrictlySortedOps ys := (List.pairwise_cons.mp hSorted).2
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
      rw [mem_insertOpByStamp] at hz
      cases hz with
      | inl hZOp => rw [hZOp]; exact hGt
      | inr hZYs => exact hYRel z hZYs

theorem strictlySortedOps_sortOpsByStamp {xs : List Operation} (hUniq : UniqueBundleOpIds xs) :
    StrictlySortedOps (sortOpsByStamp xs) := by
  induction xs with
  | nil => simp [sortOpsByStamp, StrictlySortedOps]
  | cons y ys ih =>
    unfold UniqueBundleOpIds at hUniq
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hUniq
    have hTailUniq : UniqueBundleOpIds ys := hUniq.2
    refine strictlySortedOps_insertOpByStamp (ih hTailUniq) ?_
    intro x hx hStamp
    have hxMem : x ∈ ys := (mem_sortOpsByStamp x ys).mp hx
    have hId : x.opId = y.opId := (congrArg Stamp.opId hStamp).symm
    exact hUniq.1 ⟨x, hxMem, hId⟩

theorem sortOpsByStamp_eq_of_mem_iff {xs ys : List Operation}
    (hUniqX : UniqueBundleOpIds xs) (hUniqY : UniqueBundleOpIds ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) :
    sortOpsByStamp xs = sortOpsByStamp ys := by
  refine eq_of_pairwise_lt_of_mem_iff
    (lt := fun a b : Operation => a.stamp < b.stamp)
    (fun a => Stamp.lt_irrefl a.stamp)
    (fun hab hbc => Stamp.lt_trans hab hbc)
    (strictlySortedOps_sortOpsByStamp hUniqX)
    (strictlySortedOps_sortOpsByStamp hUniqY) ?_
  intro z
  rw [mem_sortOpsByStamp, mem_sortOpsByStamp]
  exact hMem z


/-! ### Structural Validity (`NPB1-VALID-002` items 1–7, `NPB1-VALID-003`) -/

/--
Per-operation structural domain validity (`NPB1-VALID-001` item 2, leaving lexical
`NPB1-TYPE-*` syntax abstract while enforcing scope shape, canonical endpoint order,
non-closed create state, non-self parent, and sorted observation lists).
-/
def OpDomainValid (op : Operation) : Prop :=
  match op.payload, op.scope with
  | .ticketCreate _ _ _ _ state parent, .ticket tid =>
    state ≠ .closed ∧ parent ≠ some tid
  | .fieldUpdate (.parent p), .ticket tid =>
    p ≠ some tid
  | .fieldUpdate _, .ticket _ => True
  | .stateSet _, .ticket _ => True
  | .ticketDelete leaves, .ticket _ =>
    leaves ≠ [] ∧ StrictlySortedUtf8 leaves
  | .labelSet _ _, .ticket _ => True
  | .labelRemove _, .ticket _ => True
  | .blockingSet _, .pair ep =>
    utf8Lt ep.ticketA ep.ticketB
  | .relatedSet _, .pair ep =>
    utf8Lt ep.ticketA ep.ticketB
  | .commentAdd _ _ obs, .ticket _ =>
    StrictlySortedUtf8 obs
  | .branchDismiss, .none => True
  | _, _ => False

/-- Per-`op_type` `causal_parent` constraint (`NPB1-VALID-002` item 4). -/
def ValidParentForOp (op p : Operation) : Prop :=
  match op.payload, p.payload with
  | .fieldUpdate _, .ticketCreate _ _ _ _ _ _ => True
  | .fieldUpdate upd, .fieldUpdate pUpd => pUpd.field = upd.field
  | .stateSet _, .ticketCreate _ _ _ _ _ _ => True
  | .stateSet _, .stateSet pState => pState ≠ .closed
  | .ticketDelete _, .ticketCreate _ _ _ _ _ _ => True
  | .ticketDelete _, .stateSet _ => True
  | .labelSet _ _, .ticketCreate _ _ _ _ _ _ => True
  | .labelSet k _, .labelSet pk _ => asciiLower pk = asciiLower k
  | .labelSet k _, .labelRemove pk => asciiLower pk = asciiLower k
  | .labelRemove k, .labelSet pk _ => asciiLower pk = asciiLower k
  | .blockingSet d, .blockingSet pd => pd ≠ d
  | .relatedSet s, .relatedSet ps => ps ≠ s
  | .commentAdd _ _ _, .ticketCreate _ _ _ _ _ _ => True
  | .branchDismiss, .fieldUpdate _ => True
  | .branchDismiss, .stateSet _ => True
  | .branchDismiss, .labelSet _ _ => True
  | .branchDismiss, .labelRemove _ => True
  | .branchDismiss, .blockingSet _ => True
  | .branchDismiss, .relatedSet _ => True
  | .branchDismiss, .commentAdd _ _ _ => True
  | _, _ => False

/-- Direct causal-parent edge in a bundle operation set. -/
def BundleParentEdge (ops : List Operation) (child parent : Operation) : Prop :=
  child ∈ ops ∧ parent ∈ ops ∧ child.causalParent = some parent.opId

/-- Strict Causal Tree ancestor relation (`BundleAncestor ops a b` means `a` is an ancestor of `b`). -/
inductive BundleAncestor (ops : List Operation) : Operation → Operation → Prop where
  | single {a b : Operation} : BundleParentEdge ops b a → BundleAncestor ops a b
  | trans {a b c : Operation} :
      BundleParentEdge ops c b → BundleAncestor ops a b → BundleAncestor ops a c

/-- Reflexive-transitive Causal Tree ancestor relation inside `ops`. -/
def BundleAncestorOrSelf (ops : List Operation) (a b : Operation) : Prop :=
  (a ∈ ops ∧ a = b) ∨ BundleAncestor ops a b

/-- Reachability of the implicit workspace root `∅` (`causalParent = none`). -/
inductive BundleReachesEmpty (ops : List Operation) : Operation → Prop where
  | atEmpty {op : Operation} : op ∈ ops → op.causalParent = none → BundleReachesEmpty ops op
  | step {op p : Operation} :
      op ∈ ops → p ∈ ops → op.causalParent = some p.opId →
      BundleReachesEmpty ops p → BundleReachesEmpty ops op

/--
Complete structural validity of a deduplicated `bundle-format/v1` operation set
(`NPB1-VALID-002` items 1–7 and `NPB1-VALID-003`). Acyclicity (item 3) is derived
as a theorem (`bundle_acyclic_of_valid`) from strict causal HLC monotonicity (item 7).
-/
structure ValidOps (ops : List Operation) : Prop where
  uniqueOpId : UniqueBundleOpIds ops
  domainValid : ∀ op ∈ ops, OpDomainValid op
  /-- Rule 1a: root nullability by `op_type`. -/
  rootNullability : ∀ op ∈ ops,
    match op.payload with
    | .ticketCreate _ _ _ _ _ _ => op.causalParent = none
    | .blockingSet d => op.causalParent = none → d ≠ .none
    | .relatedSet s => op.causalParent = none → s = .present
    | _ => op.causalParent ≠ none
  /-- Rule 1b: at most one distinct `ticket_create` per `ticket_id`. -/
  uniqueTicketCreate : ∀ a ∈ ops, ∀ b ∈ ops, ∀ tid,
    a.isTicketCreateFor tid = true → b.isTicketCreateFor tid = true → a = b
  /-- Rule 2a: every non-null `causal_parent` exists in `ops`. -/
  parentExists : ∀ op ∈ ops, ∀ pid,
    op.causalParent = some pid → ∃ p ∈ ops, p.opId = pid
  /-- Rule 2b: scope agreement between `op` and its `causal_parent`. -/
  parentScope : ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId →
    match op.scope with
    | .ticket tid => p.scope = .ticket tid
    | .pair ep => p.opType = op.opType ∧ p.scope = .pair ep
    | .none => True
  /-- Rule 4: per-`op_type` `causal_parent` constraints. -/
  parentTypeValid : ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId →
    ValidParentForOp op p
  /-- Rule 5: both endpoints of every relationship op have a `ticket_create`. -/
  endpointsExist : ∀ op ∈ ops, ∀ ep,
    op.scope = .pair ep →
    (∃ tcA ∈ ops, tcA.isTicketCreateFor ep.ticketA = true) ∧
    (∃ tcB ∈ ops, tcB.isTicketCreateFor ep.ticketB = true)
  /-- Rule 6a: `ticket_delete.observed_leaf_ops` reachability and parent coverage. -/
  deleteLeavesReachable : ∀ op ∈ ops, ∀ tid leaves,
    op.scope = .ticket tid → op.payload = .ticketDelete leaves →
    (∀ lid ∈ leaves, ∃ leaf ∈ ops,
      leaf.opId = lid ∧ leaf.opType ≠ .ticketDelete ∧ leaf.touchesTicket tid = true) ∧
    (∀ pid, op.causalParent = some pid →
      ∃ lid ∈ leaves, ∃ p ∈ ops, ∃ leaf ∈ ops,
        p.opId = pid ∧ leaf.opId = lid ∧ BundleAncestorOrSelf ops p leaf)
  /-- Rule 6b: `comment_add.observed_slot_ops` reachability. -/
  commentObservedReachable : ∀ op ∈ ops, ∀ tid cid body obs,
    op.scope = .ticket tid → op.payload = .commentAdd cid body obs →
    ∀ rid ∈ obs, ∃ ref ∈ ops,
      ref.opId = rid ∧ ref.isSlotWriter = true ∧ ref.touchesTicket tid = true
  /-- Rule 7a: strict HLC monotonicity along `causal_parent`. -/
  hlcParentMono : ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId →
    p.hlc < op.hlc
  /-- Rule 7b: strict HLC monotonicity from both endpoint `ticket_create`s to relationship ops. -/
  hlcEndpointsMono : ∀ op ∈ ops, ∀ ep, op.scope = .pair ep →
    ∀ tc ∈ ops, (tc.isTicketCreateFor ep.ticketA = true ∨ tc.isTicketCreateFor ep.ticketB = true) →
      tc.hlc < op.hlc
  /-- Rule 7c: strict HLC monotonicity from every `observed_leaf_ops` entry to `ticket_delete`. -/
  hlcDeleteLeavesMono : ∀ op ∈ ops, ∀ leaves, op.payload = .ticketDelete leaves →
    ∀ lid ∈ leaves, ∀ leaf ∈ ops, leaf.opId = lid → leaf.hlc < op.hlc
  /-- Rule 7d: strict HLC monotonicity from every `observed_slot_ops` entry to `comment_add`. -/
  hlcCommentObservedMono : ∀ op ∈ ops, ∀ cid body obs, op.payload = .commentAdd cid body obs →
    ∀ rid ∈ obs, ∀ ref ∈ ops, ref.opId = rid → ref.hlc < op.hlc

/-- Validity of a logical `Bundle` (deduplicating identical `op_id` entries per `NPB1-VALID-003`). -/
def ValidBundle (b : Bundle) : Prop :=
  NoConflictingBundleOpId b.operations ∧ ValidOps (dedupBundleOps b.operations)


/-! ### Bundle Acyclicity, Root Reachability & Membership Invariance (`NPB1-VALID-002` item 3) -/

theorem bundle_hlc_lt_of_ancestor {ops : List Operation} (hValid : ValidOps ops)
    {a b : Operation} (hAncestor : BundleAncestor ops a b) : a.hlc < b.hlc := by
  induction hAncestor with
  | single hEdge => exact hValid.hlcParentMono _ hEdge.1 _ hEdge.2.1 hEdge.2.2
  | trans hEdge _ ih => exact HLC.lt_trans ih (hValid.hlcParentMono _ hEdge.1 _ hEdge.2.1 hEdge.2.2)

/-- Strict HLC monotonicity implies bundle-level Causal Tree acyclicity (`NPB1-VALID-002` item 3). -/
theorem bundle_acyclic_of_valid {ops : List Operation} (hValid : ValidOps ops) (op : Operation) :
    ¬ BundleAncestor ops op op := by
  intro hCycle
  exact HLC.lt_irrefl op.hlc (bundle_hlc_lt_of_ancestor hValid hCycle)

/-- Operations in `ops` with strictly smaller `hlc` than `h`. -/
def bundleStrictlyBefore (ops : List Operation) (h : HLC) : List Operation :=
  ops.filter (fun op => decide (op.hlc < h))

theorem bundleStrictlyBefore_length_lt {ops : List Operation} {cur prev : Operation}
    (hMem : prev ∈ ops) (hLt : prev.hlc < cur.hlc) :
    (bundleStrictlyBefore ops prev.hlc).length < (bundleStrictlyBefore ops cur.hlc).length := by
  unfold bundleStrictlyBefore
  refine length_filter_lt_of_imp _ _ ops prev hMem ?_ ?_ ?_
  · simp [HLC.lt_irrefl]
  · simp [hLt]
  · intro x _ hx
    exact decide_eq_true (HLC.lt_trans (of_decide_eq_true hx) hLt)

theorem bundle_reachesEmpty_aux {ops : List Operation} (hValid : ValidOps ops) :
    ∀ n (op : Operation), (bundleStrictlyBefore ops op.hlc).length ≤ n → op ∈ ops →
      BundleReachesEmpty ops op := by
  intro n
  induction n with
  | zero =>
    intro op hLen hMem
    cases hPar : op.causalParent with
    | none => exact BundleReachesEmpty.atEmpty hMem hPar
    | some pid =>
      rcases hValid.parentExists op hMem pid hPar with ⟨p, hpMem, hpId⟩
      have hParP : op.causalParent = some p.opId := by rw [hPar, hpId]
      have hLt : p.hlc < op.hlc := hValid.hlcParentMono op hMem p hpMem hParP
      have hPos : 0 < (bundleStrictlyBefore ops op.hlc).length := by
        refine List.length_pos_of_mem (a := p) ?_
        unfold bundleStrictlyBefore
        exact List.mem_filter.mpr ⟨hpMem, decide_eq_true hLt⟩
      exact absurd (Nat.lt_of_lt_of_le hPos hLen) (Nat.lt_irrefl 0)
  | succ n ih =>
    intro op hLen hMem
    cases hPar : op.causalParent with
    | none => exact BundleReachesEmpty.atEmpty hMem hPar
    | some pid =>
      rcases hValid.parentExists op hMem pid hPar with ⟨p, hpMem, hpId⟩
      have hParP : op.causalParent = some p.opId := by rw [hPar, hpId]
      have hLt : p.hlc < op.hlc := hValid.hlcParentMono op hMem p hpMem hParP
      have hCardLt := bundleStrictlyBefore_length_lt hpMem hLt
      have hPLen : (bundleStrictlyBefore ops p.hlc).length ≤ n :=
        Nat.le_of_lt_succ (Nat.lt_of_lt_of_le hCardLt hLen)
      exact BundleReachesEmpty.step hMem hpMem hParP (ih p hPLen hpMem)

/-- Every operation in a valid operation set reaches `∅` in finite steps (`NPB1-VALID-002` item 3). -/
theorem bundle_reachesEmpty_of_valid {ops : List Operation} (hValid : ValidOps ops)
    {op : Operation} (hMem : op ∈ ops) : BundleReachesEmpty ops op :=
  bundle_reachesEmpty_aux hValid (bundleStrictlyBefore ops op.hlc).length op (Nat.le_refl _) hMem

theorem bundleAncestor_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) {a b : Operation}
    (hAncestor : BundleAncestor xs a b) : BundleAncestor ys a b := by
  induction hAncestor with
  | single hEdge =>
    exact BundleAncestor.single ⟨(hMem _).mp hEdge.1, (hMem _).mp hEdge.2.1, hEdge.2.2⟩
  | trans hEdge _ ih =>
    exact BundleAncestor.trans ⟨(hMem _).mp hEdge.1, (hMem _).mp hEdge.2.1, hEdge.2.2⟩ ih

theorem bundleAncestorOrSelf_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) {a b : Operation}
    (hAncestor : BundleAncestorOrSelf xs a b) : BundleAncestorOrSelf ys a b := by
  rcases hAncestor with ⟨hA, hEq⟩ | hStrict
  · exact Or.inl ⟨(hMem _).mp hA, hEq⟩
  · exact Or.inr (bundleAncestor_of_mem_iff hMem hStrict)

theorem ValidOps.of_mem_iff {xs ys : List Operation}
    (hValid : ValidOps xs) (hUniq : UniqueBundleOpIds ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) : ValidOps ys where
  uniqueOpId := hUniq
  domainValid op hOp := hValid.domainValid op ((hMem op).mpr hOp)
  rootNullability op hOp := hValid.rootNullability op ((hMem op).mpr hOp)
  uniqueTicketCreate a ha b hb tid hA hB :=
    hValid.uniqueTicketCreate a ((hMem a).mpr ha) b ((hMem b).mpr hb) tid hA hB
  parentExists op hOp pid hPar := by
    rcases hValid.parentExists op ((hMem op).mpr hOp) pid hPar with ⟨p, hpMem, hpId⟩
    exact ⟨p, (hMem p).mp hpMem, hpId⟩
  parentScope op hOp p hp hPar :=
    hValid.parentScope op ((hMem op).mpr hOp) p ((hMem p).mpr hp) hPar
  parentTypeValid op hOp p hp hPar :=
    hValid.parentTypeValid op ((hMem op).mpr hOp) p ((hMem p).mpr hp) hPar
  endpointsExist op hOp ep hScope := by
    rcases hValid.endpointsExist op ((hMem op).mpr hOp) ep hScope with ⟨⟨tcA, hA1, hA2⟩, ⟨tcB, hB1, hB2⟩⟩
    exact ⟨⟨tcA, (hMem tcA).mp hA1, hA2⟩, ⟨tcB, (hMem tcB).mp hB1, hB2⟩⟩
  deleteLeavesReachable op hOp tid leaves hScope hPay := by
    rcases hValid.deleteLeavesReachable op ((hMem op).mpr hOp) tid leaves hScope hPay with ⟨h1, h2⟩
    refine ⟨?_, ?_⟩
    · intro lid hLid
      rcases h1 lid hLid with ⟨leaf, hLeafM, hRest⟩
      exact ⟨leaf, (hMem leaf).mp hLeafM, hRest⟩
    · intro pid hPar
      rcases h2 pid hPar with ⟨lid, hLid, p, hpM, leaf, hLeafM, hpId, hLeafId, hAncestor⟩
      exact ⟨lid, hLid, p, (hMem p).mp hpM, leaf, (hMem leaf).mp hLeafM, hpId, hLeafId,
        bundleAncestorOrSelf_of_mem_iff hMem hAncestor⟩
  commentObservedReachable op hOp tid cid body obs hScope hPay rid hRid := by
    rcases hValid.commentObservedReachable op ((hMem op).mpr hOp) tid cid body obs hScope hPay rid hRid with
      ⟨ref, hRefM, hRest⟩
    exact ⟨ref, (hMem ref).mp hRefM, hRest⟩
  hlcParentMono op hOp p hp hPar :=
    hValid.hlcParentMono op ((hMem op).mpr hOp) p ((hMem p).mpr hp) hPar
  hlcEndpointsMono op hOp ep hScope tc hTc hIs :=
    hValid.hlcEndpointsMono op ((hMem op).mpr hOp) ep hScope tc ((hMem tc).mpr hTc) hIs
  hlcDeleteLeavesMono op hOp leaves hPay lid hLid leaf hLeaf hId :=
    hValid.hlcDeleteLeavesMono op ((hMem op).mpr hOp) leaves hPay lid hLid leaf ((hMem leaf).mpr hLeaf) hId
  hlcCommentObservedMono op hOp cid body obs hPay rid hRid ref hRef hId :=
    hValid.hlcCommentObservedMono op ((hMem op).mpr hOp) cid body obs hPay rid hRid ref ((hMem ref).mpr hRef) hId

theorem ValidOps.of_perm {xs ys : List Operation}
    (hValid : ValidOps xs) (hPerm : xs.Perm ys) : ValidOps ys :=
  ValidOps.of_mem_iff hValid (hValid.uniqueOpId.of_perm hPerm) (fun _ => hPerm.mem_iff)


/-! ### Bridge From `ValidOps` to Generic `Slot.lean` `ValidSlotOps` (`NPB1-MODEL-004`) -/

/-- Payload written to a label slot `(T, K)` (`NPB1-MODEL-004`, `NPB1-REDUCE-004`). -/
inductive LabelWrite where
  | set (origKey : String) (value : String)
  | remove (origKey : String)
  deriving DecidableEq, Repr

/-- Extract `SlotOp FieldPayload` entries for scalar field slot `(tid, fn)`. -/
def fieldSlotOps (ops : List Operation) (tid : String) (fn : FieldName) :
    List (SlotOp FieldPayload) :=
  ops.filterMap fun op =>
    match op.scope, op.payload with
    | .ticket t, .fieldUpdate upd =>
      if t = tid ∧ upd.field = fn then
        some { stamp := op.stamp, causalParent := op.causalParent, payload := upd }
      else
        none
    | _, _ => none

/-- Extract `SlotOp TicketState` entries for lifecycle state slot `(tid)`. -/
def stateSlotOps (ops : List Operation) (tid : String) : List (SlotOp TicketState) :=
  ops.filterMap fun op =>
    match op.scope, op.payload with
    | .ticket t, .stateSet st =>
      if t = tid then
        some { stamp := op.stamp, causalParent := op.causalParent, payload := st }
      else
        none
    | _, _ => none

/-- Extract `SlotOp LabelWrite` entries for ASCII case-folded label slot `(tid, keyLower)`. -/
def labelSlotOps (ops : List Operation) (tid : String) (keyLower : String) :
    List (SlotOp LabelWrite) :=
  ops.filterMap fun op =>
    match op.scope, op.payload with
    | .ticket t, .labelSet k v =>
      if t = tid ∧ asciiLower k = keyLower then
        some { stamp := op.stamp, causalParent := op.causalParent, payload := .set k v }
      else
        none
    | .ticket t, .labelRemove k =>
      if t = tid ∧ asciiLower k = keyLower then
        some { stamp := op.stamp, causalParent := op.causalParent, payload := .remove k }
      else
        none
    | _, _ => none

/-- Extract `SlotOp BlockingDirection` entries for pair-scoped blocking slot `ep`. -/
def blockingSlotOps (ops : List Operation) (ep : Endpoints) : List (SlotOp BlockingDirection) :=
  ops.filterMap fun op =>
    match op.scope, op.payload with
    | .pair e, .blockingSet dir =>
      if e = ep then
        some { stamp := op.stamp, causalParent := op.causalParent, payload := dir }
      else
        none
    | _, _ => none

/-- Extract `SlotOp RelatedState` entries for pair-scoped related-to slot `ep`. -/
def relatedSlotOps (ops : List Operation) (ep : Endpoints) : List (SlotOp RelatedState) :=
  ops.filterMap fun op =>
    match op.scope, op.payload with
    | .pair e, .relatedSet st =>
      if e = ep then
        some { stamp := op.stamp, causalParent := op.causalParent, payload := st }
      else
        none
    | _, _ => none

private theorem uniqueOpIds_of_filterMap {α : Type} {ops : List Operation}
    (f : Operation → Option (SlotOp α))
    (hPres : ∀ op s, f op = some s → s.opId = op.opId)
    (hUniq : UniqueBundleOpIds ops) : UniqueOpIds (ops.filterMap f) := by
  induction ops with
  | nil => simp [UniqueOpIds]
  | cons x rest ih =>
    unfold UniqueBundleOpIds at hUniq
    simp only [List.map_cons, List.nodup_cons, List.mem_map] at hUniq
    have hTail := ih hUniq.2
    simp only [List.filterMap_cons]
    cases hFx : f x with
    | none => exact hTail
    | some s =>
      refine hTail.cons_of_fresh ?_
      intro y hy hEq
      rcases List.mem_filterMap.mp hy with ⟨op, hOpMem, hOpF⟩
      have hYId := hPres op y hOpF
      have hSId := hPres x s hFx
      rw [hYId, hSId] at hEq
      exact hUniq.1 ⟨op, hOpMem, hEq⟩

theorem mem_fieldSlotOps_iff {ops : List Operation} {tid : String} {fn : FieldName}
    {s : SlotOp FieldPayload} :
    s ∈ fieldSlotOps ops tid fn ↔
      ∃ op ∈ ops, op.scope = .ticket tid ∧ op.payload = .fieldUpdate s.payload ∧
        s.payload.field = fn ∧ s.stamp = op.stamp ∧ s.causalParent = op.causalParent := by
  unfold fieldSlotOps
  rw [List.mem_filterMap]
  constructor
  · rintro ⟨op, hOp, hSome⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    next t upd =>
      rcases hSome with ⟨⟨rfl, hFn⟩, rfl⟩
      exact ⟨op, hOp, hScope, hPay, hFn, rfl, rfl⟩
  · rintro ⟨op, hOp, hScope, hPay, hFn, hStamp, hPar⟩
    refine ⟨op, hOp, ?_⟩
    cases s
    simp only at hStamp hPar hPay hFn
    subst hStamp hPar
    simp [hScope, hPay, hFn]

theorem mem_stateSlotOps_iff {ops : List Operation} {tid : String} {s : SlotOp TicketState} :
    s ∈ stateSlotOps ops tid ↔
      ∃ op ∈ ops, op.scope = .ticket tid ∧ op.payload = .stateSet s.payload ∧
        s.stamp = op.stamp ∧ s.causalParent = op.causalParent := by
  unfold stateSlotOps
  rw [List.mem_filterMap]
  constructor
  · rintro ⟨op, hOp, hSome⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    next t st =>
      rcases hSome with ⟨rfl, rfl⟩
      exact ⟨op, hOp, hScope, hPay, rfl, rfl⟩
  · rintro ⟨op, hOp, hScope, hPay, hStamp, hPar⟩
    refine ⟨op, hOp, ?_⟩
    cases s
    simp only at hStamp hPar hPay
    subst hStamp hPar
    simp [hScope, hPay]

theorem mem_labelSlotOps_iff {ops : List Operation} {tid keyLower : String}
    {s : SlotOp LabelWrite} :
    s ∈ labelSlotOps ops tid keyLower ↔
      ∃ op ∈ ops, op.scope = .ticket tid ∧ s.stamp = op.stamp ∧ s.causalParent = op.causalParent ∧
        ((∃ k v, op.payload = .labelSet k v ∧ asciiLower k = keyLower ∧ s.payload = .set k v) ∨
         (∃ k, op.payload = .labelRemove k ∧ asciiLower k = keyLower ∧ s.payload = .remove k)) := by
  unfold labelSlotOps
  rw [List.mem_filterMap]
  constructor
  · rintro ⟨op, hOp, hSome⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    · next t k v =>
      rcases hSome with ⟨⟨rfl, hKl⟩, rfl⟩
      exact ⟨op, hOp, hScope, rfl, rfl, Or.inl ⟨k, v, hPay, hKl, rfl⟩⟩
    · next t k =>
      rcases hSome with ⟨⟨rfl, hKl⟩, rfl⟩
      exact ⟨op, hOp, hScope, rfl, rfl, Or.inr ⟨k, hPay, hKl, rfl⟩⟩
  · rintro ⟨op, hOp, hScope, hStamp, hPar, hKind⟩
    refine ⟨op, hOp, ?_⟩
    cases s
    simp only at hStamp hPar hKind
    subst hStamp hPar
    rcases hKind with ⟨k, v, hPay, hKl, hPl⟩ | ⟨k, hPay, hKl, hPl⟩
    · subst hPl; simp [hScope, hPay, hKl]
    · subst hPl; simp [hScope, hPay, hKl]

theorem mem_blockingSlotOps_iff {ops : List Operation} {ep : Endpoints}
    {s : SlotOp BlockingDirection} :
    s ∈ blockingSlotOps ops ep ↔
      ∃ op ∈ ops, op.scope = .pair ep ∧ op.payload = .blockingSet s.payload ∧
        s.stamp = op.stamp ∧ s.causalParent = op.causalParent := by
  unfold blockingSlotOps
  rw [List.mem_filterMap]
  constructor
  · rintro ⟨op, hOp, hSome⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    next e dir =>
      rcases hSome with ⟨rfl, rfl⟩
      exact ⟨op, hOp, hScope, hPay, rfl, rfl⟩
  · rintro ⟨op, hOp, hScope, hPay, hStamp, hPar⟩
    refine ⟨op, hOp, ?_⟩
    cases s
    simp only at hStamp hPar hPay
    subst hStamp hPar
    simp [hScope, hPay]

theorem mem_relatedSlotOps_iff {ops : List Operation} {ep : Endpoints}
    {s : SlotOp RelatedState} :
    s ∈ relatedSlotOps ops ep ↔
      ∃ op ∈ ops, op.scope = .pair ep ∧ op.payload = .relatedSet s.payload ∧
        s.stamp = op.stamp ∧ s.causalParent = op.causalParent := by
  unfold relatedSlotOps
  rw [List.mem_filterMap]
  constructor
  · rintro ⟨op, hOp, hSome⟩
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    next e st =>
      rcases hSome with ⟨rfl, rfl⟩
      exact ⟨op, hOp, hScope, hPay, rfl, rfl⟩
  · rintro ⟨op, hOp, hScope, hPay, hStamp, hPar⟩
    refine ⟨op, hOp, ?_⟩
    cases s
    simp only at hStamp hPar hPay
    subst hStamp hPar
    simp [hScope, hPay]

theorem validSlotOps_fieldSlotOps {ops : List Operation} (hValid : ValidOps ops)
    {tid : String} {tc : Operation} (hTcMem : tc ∈ ops)
    (hTcCreate : tc.isTicketCreateFor tid = true) (fn : FieldName) :
    ValidSlotOps (some tc.opId) (fieldSlotOps ops tid fn) where
  uniqueOpId := by
    refine uniqueOpIds_of_filterMap _ ?_ hValid.uniqueOpId
    intro op s hSome
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    rcases hSome with ⟨_, rfl⟩
    rfl
  rootDisjoint s hS := by
    rcases mem_fieldSlotOps_iff.mp hS with ⟨op, hOp, _, hPay, _, hStamp, _⟩
    intro hEq
    have hIdEq : op.opId = tc.opId := by
      have h1 := Option.some.inj hEq
      change s.stamp.opId = tc.opId at h1
      rw [hStamp] at h1
      exact h1
    have hOpEq := hValid.uniqueOpId.eq_of_opId_eq hOp hTcMem hIdEq
    subst hOpEq
    cases hTcScope : op.scope <;> simp [Operation.isTicketCreateFor, hTcScope, hPay] at hTcCreate
  parentExists s hS := by
    rcases mem_fieldSlotOps_iff.mp hS with ⟨op, hOp, hScope, hPay, hFn, hStamp, hPar⟩
    have hNonNull : op.causalParent ≠ none := by
      have hR := hValid.rootNullability op hOp
      rw [hPay] at hR
      exact hR
    cases hOpPar : op.causalParent with
    | none => exact absurd hOpPar hNonNull
    | some pid =>
      rcases hValid.parentExists op hOp pid hOpPar with ⟨p, hpMem, hpId⟩
      have hOpParP : op.causalParent = some p.opId := by rw [hOpPar, hpId]
      have hpScope := hValid.parentScope op hOp p hpMem hOpParP
      rw [hScope] at hpScope
      have hpType := hValid.parentTypeValid op hOp p hpMem hOpParP
      unfold ValidParentForOp at hpType
      rw [hPay] at hpType
      cases hPPay : p.payload <;> simp [hPPay] at hpType
      · have hpCreate : p.isTicketCreateFor tid = true := by
          simp [Operation.isTicketCreateFor, hpScope, hPPay]
        have hPEq : p = tc := hValid.uniqueTicketCreate p hpMem tc hTcMem tid hpCreate hTcCreate
        left
        rw [hPar, hOpParP, hPEq]
      · next pUpd =>
        right
        refine ⟨{ stamp := p.stamp, causalParent := p.causalParent, payload := pUpd }, ?_, ?_⟩
        · exact mem_fieldSlotOps_iff.mpr ⟨p, hpMem, hpScope, hPPay, hpType.trans hFn, rfl, rfl⟩
        · rw [hPar, hOpParP]; rfl
  hlcMonotonic s1 hS1 s2 hS2 hPar := by
    rcases mem_fieldSlotOps_iff.mp hS1 with ⟨op1, hOp1, _, _, _, hStamp1, hPar1⟩
    rcases mem_fieldSlotOps_iff.mp hS2 with ⟨op2, hOp2, _, _, _, hStamp2, _⟩
    have hOpPar : op1.causalParent = some op2.opId := by
      rw [← hPar1, hPar]
      change some s2.stamp.opId = some op2.stamp.opId
      rw [hStamp2]
    change s2.stamp.hlc < s1.stamp.hlc
    rw [hStamp1, hStamp2]
    exact hValid.hlcParentMono op1 hOp1 op2 hOp2 hOpPar

theorem validSlotOps_stateSlotOps {ops : List Operation} (hValid : ValidOps ops)
    {tid : String} {tc : Operation} (hTcMem : tc ∈ ops)
    (hTcCreate : tc.isTicketCreateFor tid = true) :
    ValidSlotOps (some tc.opId) (stateSlotOps ops tid) where
  uniqueOpId := by
    refine uniqueOpIds_of_filterMap _ ?_ hValid.uniqueOpId
    intro op s hSome
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    rcases hSome with ⟨_, rfl⟩
    rfl
  rootDisjoint s hS := by
    rcases mem_stateSlotOps_iff.mp hS with ⟨op, hOp, _, hPay, hStamp, _⟩
    intro hEq
    have hIdEq : op.opId = tc.opId := by
      have h1 := Option.some.inj hEq
      change s.stamp.opId = tc.opId at h1
      rw [hStamp] at h1
      exact h1
    have hOpEq := hValid.uniqueOpId.eq_of_opId_eq hOp hTcMem hIdEq
    subst hOpEq
    cases hTcScope : op.scope <;> simp [Operation.isTicketCreateFor, hTcScope, hPay] at hTcCreate
  parentExists s hS := by
    rcases mem_stateSlotOps_iff.mp hS with ⟨op, hOp, hScope, hPay, _, hPar⟩
    have hNonNull : op.causalParent ≠ none := by
      have hR := hValid.rootNullability op hOp
      rw [hPay] at hR
      exact hR
    cases hOpPar : op.causalParent with
    | none => exact absurd hOpPar hNonNull
    | some pid =>
      rcases hValid.parentExists op hOp pid hOpPar with ⟨p, hpMem, hpId⟩
      have hOpParP : op.causalParent = some p.opId := by rw [hOpPar, hpId]
      have hpScope := hValid.parentScope op hOp p hpMem hOpParP
      rw [hScope] at hpScope
      have hpType := hValid.parentTypeValid op hOp p hpMem hOpParP
      unfold ValidParentForOp at hpType
      rw [hPay] at hpType
      cases hPPay : p.payload <;> simp [hPPay] at hpType
      · have hpCreate : p.isTicketCreateFor tid = true := by
          simp [Operation.isTicketCreateFor, hpScope, hPPay]
        have hPEq : p = tc := hValid.uniqueTicketCreate p hpMem tc hTcMem tid hpCreate hTcCreate
        left
        rw [hPar, hOpParP, hPEq]
      · next pSt =>
        right
        refine ⟨{ stamp := p.stamp, causalParent := p.causalParent, payload := pSt }, ?_, ?_⟩
        · exact mem_stateSlotOps_iff.mpr ⟨p, hpMem, hpScope, hPPay, rfl, rfl⟩
        · rw [hPar, hOpParP]; rfl
  hlcMonotonic s1 hS1 s2 hS2 hPar := by
    rcases mem_stateSlotOps_iff.mp hS1 with ⟨op1, hOp1, _, _, hStamp1, hPar1⟩
    rcases mem_stateSlotOps_iff.mp hS2 with ⟨op2, hOp2, _, _, hStamp2, _⟩
    have hOpPar : op1.causalParent = some op2.opId := by
      rw [← hPar1, hPar]
      change some s2.stamp.opId = some op2.stamp.opId
      rw [hStamp2]
    change s2.stamp.hlc < s1.stamp.hlc
    rw [hStamp1, hStamp2]
    exact hValid.hlcParentMono op1 hOp1 op2 hOp2 hOpPar

theorem validSlotOps_labelSlotOps {ops : List Operation} (hValid : ValidOps ops)
    {tid : String} {tc : Operation} (hTcMem : tc ∈ ops)
    (hTcCreate : tc.isTicketCreateFor tid = true) (keyLower : String) :
    ValidSlotOps (some tc.opId) (labelSlotOps ops tid keyLower) where
  uniqueOpId := by
    refine uniqueOpIds_of_filterMap _ ?_ hValid.uniqueOpId
    intro op s hSome
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    · rcases hSome with ⟨_, rfl⟩; rfl
    · rcases hSome with ⟨_, rfl⟩; rfl
  rootDisjoint s hS := by
    rcases mem_labelSlotOps_iff.mp hS with ⟨op, hOp, _, hStamp, _, hKind⟩
    intro hEq
    have hIdEq : op.opId = tc.opId := by
      have h1 := Option.some.inj hEq
      change s.stamp.opId = tc.opId at h1
      rw [hStamp] at h1
      exact h1
    have hOpEq := hValid.uniqueOpId.eq_of_opId_eq hOp hTcMem hIdEq
    subst hOpEq
    rcases hKind with ⟨_, _, hPay, _, _⟩ | ⟨_, hPay, _, _⟩
    · cases hTcScope : op.scope <;> simp [Operation.isTicketCreateFor, hTcScope, hPay] at hTcCreate
    · cases hTcScope : op.scope <;> simp [Operation.isTicketCreateFor, hTcScope, hPay] at hTcCreate
  parentExists s hS := by
    rcases mem_labelSlotOps_iff.mp hS with ⟨op, hOp, hScope, _, hPar, hKind⟩
    rcases hKind with ⟨k, v, hPay, hKl, _⟩ | ⟨k, hPay, hKl, _⟩
    · have hNonNull : op.causalParent ≠ none := by
        have hR := hValid.rootNullability op hOp; rw [hPay] at hR; exact hR
      cases hOpPar : op.causalParent with
      | none => exact absurd hOpPar hNonNull
      | some pid =>
        rcases hValid.parentExists op hOp pid hOpPar with ⟨p, hpMem, hpId⟩
        have hOpParP : op.causalParent = some p.opId := by rw [hOpPar, hpId]
        have hpScope := hValid.parentScope op hOp p hpMem hOpParP
        rw [hScope] at hpScope
        have hpType := hValid.parentTypeValid op hOp p hpMem hOpParP
        unfold ValidParentForOp at hpType
        rw [hPay] at hpType
        cases hPPay : p.payload <;> simp [hPPay] at hpType
        · have hpCreate : p.isTicketCreateFor tid = true := by
            simp [Operation.isTicketCreateFor, hpScope, hPPay]
          have hPEq : p = tc := hValid.uniqueTicketCreate p hpMem tc hTcMem tid hpCreate hTcCreate
          left
          rw [hPar, hOpParP, hPEq]
        · next pk pv =>
          right
          refine ⟨{ stamp := p.stamp, causalParent := p.causalParent, payload := .set pk pv }, ?_, ?_⟩
          · exact mem_labelSlotOps_iff.mpr
              ⟨p, hpMem, hpScope, rfl, rfl, Or.inl ⟨pk, pv, hPPay, hpType.trans hKl, rfl⟩⟩
          · rw [hPar, hOpParP]; rfl
        · next pk =>
          right
          refine ⟨{ stamp := p.stamp, causalParent := p.causalParent, payload := .remove pk }, ?_, ?_⟩
          · exact mem_labelSlotOps_iff.mpr
              ⟨p, hpMem, hpScope, rfl, rfl, Or.inr ⟨pk, hPPay, hpType.trans hKl, rfl⟩⟩
          · rw [hPar, hOpParP]; rfl
    · have hNonNull : op.causalParent ≠ none := by
        have hR := hValid.rootNullability op hOp; rw [hPay] at hR; exact hR
      cases hOpPar : op.causalParent with
      | none => exact absurd hOpPar hNonNull
      | some pid =>
        rcases hValid.parentExists op hOp pid hOpPar with ⟨p, hpMem, hpId⟩
        have hOpParP : op.causalParent = some p.opId := by rw [hOpPar, hpId]
        have hpScope := hValid.parentScope op hOp p hpMem hOpParP
        rw [hScope] at hpScope
        have hpType := hValid.parentTypeValid op hOp p hpMem hOpParP
        unfold ValidParentForOp at hpType
        rw [hPay] at hpType
        cases hPPay : p.payload <;> simp [hPPay] at hpType
        next pk pv =>
          right
          refine ⟨{ stamp := p.stamp, causalParent := p.causalParent, payload := .set pk pv }, ?_, ?_⟩
          · exact mem_labelSlotOps_iff.mpr
              ⟨p, hpMem, hpScope, rfl, rfl, Or.inl ⟨pk, pv, hPPay, hpType.trans hKl, rfl⟩⟩
          · rw [hPar, hOpParP]; rfl
  hlcMonotonic s1 hS1 s2 hS2 hPar := by
    rcases mem_labelSlotOps_iff.mp hS1 with ⟨op1, hOp1, _, hStamp1, hPar1, _⟩
    rcases mem_labelSlotOps_iff.mp hS2 with ⟨op2, hOp2, _, hStamp2, _, _⟩
    have hOpPar : op1.causalParent = some op2.opId := by
      rw [← hPar1, hPar]
      change some s2.stamp.opId = some op2.stamp.opId
      rw [hStamp2]
    change s2.stamp.hlc < s1.stamp.hlc
    rw [hStamp1, hStamp2]
    exact hValid.hlcParentMono op1 hOp1 op2 hOp2 hOpPar

theorem validSlotOps_blockingSlotOps {ops : List Operation} (hValid : ValidOps ops)
    (ep : Endpoints) : ValidSlotOps none (blockingSlotOps ops ep) where
  uniqueOpId := by
    refine uniqueOpIds_of_filterMap _ ?_ hValid.uniqueOpId
    intro op s hSome
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    rcases hSome with ⟨_, rfl⟩
    rfl
  rootDisjoint _ _ hEq := by cases hEq
  parentExists s hS := by
    rcases mem_blockingSlotOps_iff.mp hS with ⟨op, hOp, hScope, hPay, _, hPar⟩
    cases hOpPar : op.causalParent with
    | none => left; rw [hPar, hOpPar]
    | some pid =>
      rcases hValid.parentExists op hOp pid hOpPar with ⟨p, hpMem, hpId⟩
      have hOpParP : op.causalParent = some p.opId := by rw [hOpPar, hpId]
      have hpScope := hValid.parentScope op hOp p hpMem hOpParP
      rw [hScope] at hpScope
      have hpType := hValid.parentTypeValid op hOp p hpMem hOpParP
      unfold ValidParentForOp at hpType
      rw [hPay] at hpType
      cases hPPay : p.payload <;> simp [hPPay] at hpType
      next pDir =>
        right
        refine ⟨{ stamp := p.stamp, causalParent := p.causalParent, payload := pDir }, ?_, ?_⟩
        · exact mem_blockingSlotOps_iff.mpr ⟨p, hpMem, hpScope.2, hPPay, rfl, rfl⟩
        · rw [hPar, hOpParP]; rfl
  hlcMonotonic s1 hS1 s2 hS2 hPar := by
    rcases mem_blockingSlotOps_iff.mp hS1 with ⟨op1, hOp1, _, _, hStamp1, hPar1⟩
    rcases mem_blockingSlotOps_iff.mp hS2 with ⟨op2, hOp2, _, _, hStamp2, _⟩
    have hOpPar : op1.causalParent = some op2.opId := by
      rw [← hPar1, hPar]
      change some s2.stamp.opId = some op2.stamp.opId
      rw [hStamp2]
    change s2.stamp.hlc < s1.stamp.hlc
    rw [hStamp1, hStamp2]
    exact hValid.hlcParentMono op1 hOp1 op2 hOp2 hOpPar

theorem validSlotOps_relatedSlotOps {ops : List Operation} (hValid : ValidOps ops)
    (ep : Endpoints) : ValidSlotOps none (relatedSlotOps ops ep) where
  uniqueOpId := by
    refine uniqueOpIds_of_filterMap _ ?_ hValid.uniqueOpId
    intro op s hSome
    cases hScope : op.scope <;> cases hPay : op.payload <;> simp [hScope, hPay] at hSome
    rcases hSome with ⟨_, rfl⟩
    rfl
  rootDisjoint _ _ hEq := by cases hEq
  parentExists s hS := by
    rcases mem_relatedSlotOps_iff.mp hS with ⟨op, hOp, hScope, hPay, _, hPar⟩
    cases hOpPar : op.causalParent with
    | none => left; rw [hPar, hOpPar]
    | some pid =>
      rcases hValid.parentExists op hOp pid hOpPar with ⟨p, hpMem, hpId⟩
      have hOpParP : op.causalParent = some p.opId := by rw [hOpPar, hpId]
      have hpScope := hValid.parentScope op hOp p hpMem hOpParP
      rw [hScope] at hpScope
      have hpType := hValid.parentTypeValid op hOp p hpMem hOpParP
      unfold ValidParentForOp at hpType
      rw [hPay] at hpType
      cases hPPay : p.payload <;> simp [hPPay] at hpType
      next pSt =>
        right
        refine ⟨{ stamp := p.stamp, causalParent := p.causalParent, payload := pSt }, ?_, ?_⟩
        · exact mem_relatedSlotOps_iff.mpr ⟨p, hpMem, hpScope.2, hPPay, rfl, rfl⟩
        · rw [hPar, hOpParP]; rfl
  hlcMonotonic s1 hS1 s2 hS2 hPar := by
    rcases mem_relatedSlotOps_iff.mp hS1 with ⟨op1, hOp1, _, _, hStamp1, hPar1⟩
    rcases mem_relatedSlotOps_iff.mp hS2 with ⟨op2, hOp2, _, _, hStamp2, _⟩
    have hOpPar : op1.causalParent = some op2.opId := by
      rw [← hPar1, hPar]
      change some s2.stamp.opId = some op2.stamp.opId
      rw [hStamp2]
    change s2.stamp.hlc < s1.stamp.hlc
    rw [hStamp1, hStamp2]
    exact hValid.hlcParentMono op1 hOp1 op2 hOp2 hOpPar

theorem fieldSlotOps_mem_iff_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String) (fn : FieldName)
    (s : SlotOp FieldPayload) : s ∈ fieldSlotOps xs tid fn ↔ s ∈ fieldSlotOps ys tid fn := by
  simp only [mem_fieldSlotOps_iff, hMem]

theorem stateSlotOps_mem_iff_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid : String)
    (s : SlotOp TicketState) : s ∈ stateSlotOps xs tid ↔ s ∈ stateSlotOps ys tid := by
  simp only [mem_stateSlotOps_iff, hMem]

theorem labelSlotOps_mem_iff_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (tid keyLower : String)
    (s : SlotOp LabelWrite) : s ∈ labelSlotOps xs tid keyLower ↔ s ∈ labelSlotOps ys tid keyLower := by
  simp only [mem_labelSlotOps_iff, hMem]

theorem blockingSlotOps_mem_iff_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (ep : Endpoints)
    (s : SlotOp BlockingDirection) : s ∈ blockingSlotOps xs ep ↔ s ∈ blockingSlotOps ys ep := by
  simp only [mem_blockingSlotOps_iff, hMem]

theorem relatedSlotOps_mem_iff_of_mem_iff {xs ys : List Operation}
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (ep : Endpoints)
    (s : SlotOp RelatedState) : s ∈ relatedSlotOps xs ep ↔ s ∈ relatedSlotOps ys ep := by
  simp only [mem_relatedSlotOps_iff, hMem]


/-! ### Sanity Checks & Axiom Audits -/

example : asciiLower "Env-Prod_1" = "env-prod_1" := by decide
example : asciiLower "Ümlaut-AZ" = "Ümlaut-az" := by decide

#print axioms asciiLower_idem
#print axioms asciiLowerChar_non_ascii
#print axioms sortUniqueBy_eq_of_mem_iff
#print axioms bundle_acyclic_of_valid
#print axioms bundle_reachesEmpty_of_valid
#print axioms validSlotOps_fieldSlotOps
#print axioms validSlotOps_stateSlotOps
#print axioms validSlotOps_labelSlotOps
#print axioms validSlotOps_blockingSlotOps
#print axioms validSlotOps_relatedSlotOps

end Nitpicking.BundleV1
