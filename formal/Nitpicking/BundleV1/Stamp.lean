/-!
Formalization of Hybrid Logical Clock pairs (`HLC`), unsigned UTF-8 byte order
on strings, and 4-tuple operation stamps (`NPB1-MODEL-003`, `NPB1-VALID-002` item 7).
-/

namespace Nitpicking.BundleV1

/-! ### Unsigned UTF-8 Byte Order -/

/-- Raw UTF-8 byte sequence of a `String` as a list of unsigned bytes. -/
def utf8Bytes (s : String) : List UInt8 :=
  s.toByteArray.data.toList

theorem utf8Bytes_inj {s t : String} (h : utf8Bytes s = utf8Bytes t) : s = t := by
  unfold utf8Bytes at h
  have hArr : s.toByteArray.data = t.toByteArray.data := Array.toList_inj.mp h
  have hBytes : s.toByteArray = t.toByteArray := ByteArray.ext hArr
  exact String.toByteArray_inj.mp hBytes

/-- Lexicographical unsigned byte order from index `0` (`NPB1-MODEL-003`). -/
def byteListLt : List UInt8 → List UInt8 → Prop
  | [], [] => False
  | [], _ :: _ => True
  | _ :: _, [] => False
  | a :: as, b :: bs => a < b ∨ (a = b ∧ byteListLt as bs)

/-- Computable lexicographical comparison on unsigned byte lists. -/
def byteListCompare : List UInt8 → List UInt8 → Ordering
  | [], [] => .eq
  | [], _ :: _ => .lt
  | _ :: _, [] => .gt
  | a :: as, b :: bs =>
    match Ord.compare a.toNat b.toNat with
    | .lt => .lt
    | .gt => .gt
    | .eq => byteListCompare as bs

theorem byteListLt_irrefl : ∀ xs : List UInt8, ¬ byteListLt xs xs
  | [] => fun h => h
  | x :: xs => fun h =>
    match h with
    | Or.inl hlt => UInt8.lt_irrefl x hlt
    | Or.inr ⟨_, hrest⟩ => byteListLt_irrefl xs hrest

theorem byteListLt_asymm : ∀ {xs ys : List UInt8}, byteListLt xs ys → ¬ byteListLt ys xs
  | [], [], h => False.elim h
  | [], _ :: _, _ => fun h => h
  | _ :: _, [], h => False.elim h
  | x :: xs, y :: ys, hxy => fun hyx =>
    match hxy, hyx with
    | Or.inl hlt1, Or.inl hlt2 => UInt8.lt_asymm hlt1 hlt2
    | Or.inl hlt1, Or.inr ⟨hyxEq, _⟩ => by
      rw [hyxEq] at hlt1
      exact UInt8.lt_irrefl _ hlt1
    | Or.inr ⟨hxyEq, _⟩, Or.inl hlt2 => by
      rw [hxyEq] at hlt2
      exact UInt8.lt_irrefl _ hlt2
    | Or.inr ⟨_, hrest1⟩, Or.inr ⟨_, hrest2⟩ =>
      byteListLt_asymm hrest1 hrest2

theorem byteListLt_trans :
    ∀ {xs ys zs : List UInt8}, byteListLt xs ys → byteListLt ys zs → byteListLt xs zs
  | [], _ :: _, _ :: _, _, _ => trivial
  | _ :: _, [], _, h1, _ => False.elim h1
  | _ :: _, _ :: _, [], _, h2 => False.elim h2
  | [], [], _, h1, _ => False.elim h1
  | x :: xs, y :: ys, z :: zs, hxy, hyz =>
    match hxy, hyz with
    | Or.inl hlt1, Or.inl hlt2 => Or.inl (UInt8.lt_trans hlt1 hlt2)
    | Or.inl hlt1, Or.inr ⟨hyzEq, _⟩ => by
      rw [← hyzEq]
      exact Or.inl hlt1
    | Or.inr ⟨hxyEq, _⟩, Or.inl hlt2 => by
      rw [hxyEq]
      exact Or.inl hlt2
    | Or.inr ⟨hxyEq, hrest1⟩, Or.inr ⟨hyzEq, hrest2⟩ =>
      Or.inr ⟨hxyEq.trans hyzEq, byteListLt_trans hrest1 hrest2⟩

theorem byteListLt_trichotomous :
    ∀ xs ys : List UInt8, byteListLt xs ys ∨ xs = ys ∨ byteListLt ys xs
  | [], [] => Or.inr (Or.inl rfl)
  | [], _ :: _ => Or.inl trivial
  | _ :: _, [] => Or.inr (Or.inr trivial)
  | x :: xs, y :: ys =>
    if hlt : x < y then
      Or.inl (Or.inl hlt)
    else if heq : x = y then
      match byteListLt_trichotomous xs ys with
      | Or.inl hrest => Or.inl (Or.inr ⟨heq, hrest⟩)
      | Or.inr (Or.inl hEqTail) => Or.inr (Or.inl (by rw [heq, hEqTail]))
      | Or.inr (Or.inr hrest) => Or.inr (Or.inr (Or.inr ⟨heq.symm, hrest⟩))
    else
      have hgt : y < x := by
        cases Nat.lt_trichotomy y.toNat x.toNat with
        | inl h => exact UInt8.lt_iff_toNat_lt.mpr h
        | inr h =>
          cases h with
          | inl hNatEq => exact absurd (UInt8.toNat_inj.mp hNatEq.symm) heq
          | inr h => exact absurd (UInt8.lt_iff_toNat_lt.mpr h) hlt
      Or.inr (Or.inr (Or.inl hgt))

private theorem uint8_nat_compare_eq_lt_iff {a b : UInt8} :
    Ord.compare a.toNat b.toNat = .lt ↔ a < b :=
  Nat.compare_eq_lt.trans UInt8.lt_iff_toNat_lt.symm

private theorem uint8_nat_compare_eq_eq_iff {a b : UInt8} :
    Ord.compare a.toNat b.toNat = .eq ↔ a = b :=
  Nat.compare_eq_eq.trans UInt8.toNat_inj

private theorem uint8_nat_compare_eq_gt_iff {a b : UInt8} :
    Ord.compare a.toNat b.toNat = .gt ↔ b < a :=
  Nat.compare_eq_gt.trans UInt8.lt_iff_toNat_lt.symm

theorem byteListCompare_eq_lt_iff :
    ∀ {xs ys : List UInt8}, byteListCompare xs ys = .lt ↔ byteListLt xs ys
  | [], [] => by simp [byteListCompare, byteListLt]
  | [], _ :: _ => by simp [byteListCompare, byteListLt]
  | _ :: _, [] => by simp [byteListCompare, byteListLt]
  | x :: xs, y :: ys => by
    unfold byteListCompare byteListLt
    cases h : Ord.compare x.toNat y.toNat
    · simp [uint8_nat_compare_eq_lt_iff.mp h]
    · have heq : x = y := uint8_nat_compare_eq_eq_iff.mp h
      have ih := byteListCompare_eq_lt_iff (xs := xs) (ys := ys)
      constructor
      · intro hrest
        exact Or.inr ⟨heq, ih.mp hrest⟩
      · intro hlt
        cases hlt with
        | inl hxy =>
          rw [heq] at hxy
          exact absurd hxy (UInt8.lt_irrefl _)
        | inr hpair => exact ih.mpr hpair.2
    · have hgt : y < x := uint8_nat_compare_eq_gt_iff.mp h
      constructor
      · intro hcon
        cases hcon
      · intro hlt
        cases hlt with
        | inl hxy => exact absurd hxy (UInt8.lt_asymm hgt)
        | inr hpair =>
          rw [hpair.1] at hgt
          exact absurd hgt (UInt8.lt_irrefl _)

theorem byteListCompare_eq_eq_iff :
    ∀ {xs ys : List UInt8}, byteListCompare xs ys = .eq ↔ xs = ys
  | [], [] => by simp [byteListCompare]
  | [], _ :: _ => by simp [byteListCompare]
  | _ :: _, [] => by simp [byteListCompare]
  | x :: xs, y :: ys => by
    unfold byteListCompare
    cases h : Ord.compare x.toNat y.toNat
    · have hlt : x < y := uint8_nat_compare_eq_lt_iff.mp h
      simp [show x ≠ y from fun heq => by rw [heq] at hlt; exact UInt8.lt_irrefl _ hlt]
    · have heq : x = y := uint8_nat_compare_eq_eq_iff.mp h
      have ih := byteListCompare_eq_eq_iff (xs := xs) (ys := ys)
      simp [heq, ih]
    · have hgt : y < x := uint8_nat_compare_eq_gt_iff.mp h
      simp [show x ≠ y from fun heq => by rw [heq] at hgt; exact UInt8.lt_irrefl _ hgt]

theorem byteListCompare_eq_gt_iff :
    ∀ {xs ys : List UInt8}, byteListCompare xs ys = .gt ↔ byteListLt ys xs
  | [], [] => by simp [byteListCompare, byteListLt]
  | [], _ :: _ => by simp [byteListCompare, byteListLt]
  | _ :: _, [] => by simp [byteListCompare, byteListLt]
  | x :: xs, y :: ys => by
    unfold byteListCompare byteListLt
    cases h : Ord.compare x.toNat y.toNat
    · have hlt : x < y := uint8_nat_compare_eq_lt_iff.mp h
      constructor
      · intro hcon
        cases hcon
      · intro hyx
        cases hyx with
        | inl hyxLt => exact absurd hyxLt (UInt8.lt_asymm hlt)
        | inr hpair =>
          rw [hpair.1] at hlt
          exact absurd hlt (UInt8.lt_irrefl _)
    · have heq : x = y := uint8_nat_compare_eq_eq_iff.mp h
      have ih := byteListCompare_eq_gt_iff (xs := xs) (ys := ys)
      constructor
      · intro hrest
        exact Or.inr ⟨heq.symm, ih.mp hrest⟩
      · intro hyx
        cases hyx with
        | inl hyxLt =>
          rw [heq] at hyxLt
          exact absurd hyxLt (UInt8.lt_irrefl _)
        | inr hpair => exact ih.mpr hpair.2
    · simp [uint8_nat_compare_eq_gt_iff.mp h]

instance instDecidableByteListLt (xs ys : List UInt8) : Decidable (byteListLt xs ys) :=
  decidable_of_iff (byteListCompare xs ys = .lt) byteListCompare_eq_lt_iff

/-- Lexicographical unsigned UTF-8 byte order on `String` (`NPB1-MODEL-003`). -/
def utf8Lt (s t : String) : Prop :=
  byteListLt (utf8Bytes s) (utf8Bytes t)

/-- Computable lexicographical unsigned UTF-8 byte comparison on `String`. -/
def utf8Compare (s t : String) : Ordering :=
  byteListCompare (utf8Bytes s) (utf8Bytes t)

theorem utf8Lt_irrefl (s : String) : ¬ utf8Lt s s :=
  byteListLt_irrefl (utf8Bytes s)

theorem utf8Lt_asymm {s t : String} (h : utf8Lt s t) : ¬ utf8Lt t s :=
  byteListLt_asymm h

theorem utf8Lt_trans {s t u : String} (hst : utf8Lt s t) (htu : utf8Lt t u) : utf8Lt s u :=
  byteListLt_trans hst htu

theorem utf8Lt_trichotomous (s t : String) : utf8Lt s t ∨ s = t ∨ utf8Lt t s := by
  cases byteListLt_trichotomous (utf8Bytes s) (utf8Bytes t) with
  | inl h => exact Or.inl h
  | inr h =>
    cases h with
    | inl hBytes => exact Or.inr (Or.inl (utf8Bytes_inj hBytes))
    | inr hgt => exact Or.inr (Or.inr hgt)

theorem utf8Compare_eq_lt_iff {s t : String} : utf8Compare s t = .lt ↔ utf8Lt s t :=
  byteListCompare_eq_lt_iff

theorem utf8Compare_eq_eq_iff {s t : String} : utf8Compare s t = .eq ↔ s = t := by
  unfold utf8Compare
  rw [byteListCompare_eq_eq_iff]
  exact ⟨utf8Bytes_inj, congrArg utf8Bytes⟩

theorem utf8Compare_eq_gt_iff {s t : String} : utf8Compare s t = .gt ↔ utf8Lt t s :=
  byteListCompare_eq_gt_iff

instance instDecidableUtf8Lt (s t : String) : Decidable (utf8Lt s t) :=
  decidable_of_iff (utf8Compare s t = .lt) utf8Compare_eq_lt_iff


/-! ### Hybrid Logical Clock (`HLC`) -/

/-- Hybrid Logical Clock timestamp pair `(physical_ms, logical_counter)`. -/
structure HLC where
  physicalMs : Nat
  logicalCounter : Nat
  deriving DecidableEq, Repr, Inhabited

/-- Strict lexicographical HLC order (`NPB1-VALID-002` item 7, `NPB1-MODEL-003`). -/
def HLC.lt (a b : HLC) : Prop :=
  a.physicalMs < b.physicalMs ∨
    (a.physicalMs = b.physicalMs ∧ a.logicalCounter < b.logicalCounter)

/-- Non-strict HLC order. -/
def HLC.le (a b : HLC) : Prop :=
  HLC.lt a b ∨ a = b

/-- Computable lexicographical HLC comparison. -/
def HLC.compare (a b : HLC) : Ordering :=
  match Ord.compare a.physicalMs b.physicalMs with
  | .lt => .lt
  | .gt => .gt
  | .eq => Ord.compare a.logicalCounter b.logicalCounter

instance : LT HLC := ⟨HLC.lt⟩
instance : LE HLC := ⟨HLC.le⟩
instance : Ord HLC := ⟨HLC.compare⟩

theorem HLC.lt_def {a b : HLC} :
    (a < b) ↔ a.physicalMs < b.physicalMs ∨
      (a.physicalMs = b.physicalMs ∧ a.logicalCounter < b.logicalCounter) :=
  Iff.rfl

theorem HLC.le_def {a b : HLC} : (a ≤ b) ↔ a < b ∨ a = b :=
  Iff.rfl

theorem HLC.lt_irrefl (a : HLC) : ¬ (a < a) := by
  intro h
  cases h with
  | inl hPhys => exact Nat.lt_irrefl a.physicalMs hPhys
  | inr hPair => exact Nat.lt_irrefl a.logicalCounter hPair.2

theorem HLC.lt_asymm {a b : HLC} (hab : a < b) : ¬ (b < a) := by
  intro hba
  cases hab with
  | inl hPhys =>
    cases hba with
    | inl hPhys' => exact Nat.lt_asymm hPhys hPhys'
    | inr hPair => rw [hPair.1] at hPhys; exact Nat.lt_irrefl _ hPhys
  | inr hPair =>
    cases hba with
    | inl hPhys' => rw [hPair.1] at hPhys'; exact Nat.lt_irrefl _ hPhys'
    | inr hPair' => exact Nat.lt_asymm hPair.2 hPair'.2

theorem HLC.lt_trans {a b c : HLC} (hab : a < b) (hbc : b < c) : a < c := by
  cases hab with
  | inl hPhysAB =>
    cases hbc with
    | inl hPhysBC => exact Or.inl (Nat.lt_trans hPhysAB hPhysBC)
    | inr hPairBC => exact Or.inl (by rw [← hPairBC.1]; exact hPhysAB)
  | inr hPairAB =>
    cases hbc with
    | inl hPhysBC => exact Or.inl (by rw [hPairAB.1]; exact hPhysBC)
    | inr hPairBC => exact Or.inr ⟨hPairAB.1.trans hPairBC.1, Nat.lt_trans hPairAB.2 hPairBC.2⟩

theorem HLC.lt_trichotomous (a b : HLC) : a < b ∨ a = b ∨ b < a := by
  cases a with
  | mk ap al =>
    cases b with
    | mk bp bl =>
      cases Nat.lt_trichotomy ap bp with
      | inl h => exact Or.inl (Or.inl h)
      | inr h =>
        cases h with
        | inl hPhysEq =>
          cases Nat.lt_trichotomy al bl with
          | inl hLog => exact Or.inl (Or.inr ⟨hPhysEq, hLog⟩)
          | inr hLog =>
            cases hLog with
            | inl hLogEq => exact Or.inr (Or.inl (by simp [hPhysEq, hLogEq]))
            | inr hLogGt => exact Or.inr (Or.inr (Or.inr ⟨hPhysEq.symm, hLogGt⟩))
        | inr hPhysGt => exact Or.inr (Or.inr (Or.inl hPhysGt))

theorem HLC.compare_eq_lt_iff {a b : HLC} : HLC.compare a b = .lt ↔ a < b := by
  unfold HLC.compare
  cases h : Ord.compare a.physicalMs b.physicalMs
  · have hlt : a.physicalMs < b.physicalMs := Nat.compare_eq_lt.mp h
    simp [HLC.lt_def, hlt]
  · have heq : a.physicalMs = b.physicalMs := Nat.compare_eq_eq.mp h
    constructor
    · intro hLog
      exact Or.inr ⟨heq, Nat.compare_eq_lt.mp hLog⟩
    · intro hlt
      cases hlt with
      | inl hPhys => exact absurd hPhys (by rw [heq]; exact Nat.lt_irrefl _)
      | inr hPair => exact Nat.compare_eq_lt.mpr hPair.2
  · have hgt : b.physicalMs < a.physicalMs := Nat.compare_eq_gt.mp h
    constructor
    · intro hcon
      cases hcon
    · intro hlt
      cases hlt with
      | inl hPhys => exact absurd hPhys (Nat.lt_asymm hgt)
      | inr hPair => exact absurd hgt (by rw [hPair.1]; exact Nat.lt_irrefl _)

theorem HLC.compare_eq_eq_iff {a b : HLC} : HLC.compare a b = .eq ↔ a = b := by
  unfold HLC.compare
  cases a with
  | mk ap al =>
    cases b with
    | mk bp bl =>
      cases h : Ord.compare ap bp
      · have hlt : ap < bp := Nat.compare_eq_lt.mp h
        simp [show ap ≠ bp from Nat.ne_of_lt hlt]
      · have heq : ap = bp := Nat.compare_eq_eq.mp h
        simp [heq]
      · have hgt : bp < ap := Nat.compare_eq_gt.mp h
        simp [show ap ≠ bp from (Nat.ne_of_lt hgt).symm]

theorem HLC.compare_eq_gt_iff {a b : HLC} : HLC.compare a b = .gt ↔ b < a := by
  unfold HLC.compare
  cases h : Ord.compare a.physicalMs b.physicalMs
  · have hlt : a.physicalMs < b.physicalMs := Nat.compare_eq_lt.mp h
    constructor
    · intro hcon
      cases hcon
    · intro hba
      cases hba with
      | inl hPhys => exact absurd hPhys (Nat.lt_asymm hlt)
      | inr hPair => exact absurd hlt (by rw [hPair.1]; exact Nat.lt_irrefl _)
  · have heq : a.physicalMs = b.physicalMs := Nat.compare_eq_eq.mp h
    constructor
    · intro hLog
      exact Or.inr ⟨heq.symm, Nat.compare_eq_gt.mp hLog⟩
    · intro hba
      cases hba with
      | inl hPhys => exact absurd hPhys (by rw [heq]; exact Nat.lt_irrefl _)
      | inr hPair => exact Nat.compare_eq_gt.mpr hPair.2
  · have hgt : b.physicalMs < a.physicalMs := Nat.compare_eq_gt.mp h
    simp [HLC.lt_def, hgt]

instance instDecidableHlcLt (a b : HLC) : Decidable (a < b) :=
  decidable_of_iff (HLC.compare a b = .lt) HLC.compare_eq_lt_iff

instance instDecidableHlcLe (a b : HLC) : Decidable (a ≤ b) :=
  inferInstanceAs (Decidable (a < b ∨ a = b))

instance : Std.LawfulEqOrd HLC where
  compare_self {_a} := HLC.compare_eq_eq_iff.mpr rfl
  eq_of_compare := HLC.compare_eq_eq_iff.mp

instance : Std.OrientedOrd HLC where
  eq_swap {a b} := by
    cases h : HLC.compare a b
    · have hlt : a < b := HLC.compare_eq_lt_iff.mp h
      have hgt : HLC.compare b a = .gt := HLC.compare_eq_gt_iff.mpr hlt
      change HLC.compare a b = (HLC.compare b a).swap
      simp [h, hgt]
    · have heq : a = b := HLC.compare_eq_eq_iff.mp h
      subst heq
      have heq' : HLC.compare a a = .eq := HLC.compare_eq_eq_iff.mpr rfl
      change HLC.compare a a = (HLC.compare a a).swap
      simp [heq']
    · have hgt : b < a := HLC.compare_eq_gt_iff.mp h
      have hlt : HLC.compare b a = .lt := HLC.compare_eq_lt_iff.mpr hgt
      change HLC.compare a b = (HLC.compare b a).swap
      simp [h, hlt]

instance : Std.TransOrd HLC where
  isLE_trans {a b c} hab hbc := by
    have habLe : a < b ∨ a = b := by
      cases h : HLC.compare a b with
      | lt => exact Or.inl (HLC.compare_eq_lt_iff.mp h)
      | eq => exact Or.inr (HLC.compare_eq_eq_iff.mp h)
      | gt => simp [show Ord.compare a b = HLC.compare a b from rfl, h] at hab
    have hbcLe : b < c ∨ b = c := by
      cases h : HLC.compare b c with
      | lt => exact Or.inl (HLC.compare_eq_lt_iff.mp h)
      | eq => exact Or.inr (HLC.compare_eq_eq_iff.mp h)
      | gt => simp [show Ord.compare b c = HLC.compare b c from rfl, h] at hbc
    have hacLe : a < c ∨ a = c := by
      cases habLe with
      | inl habLt =>
        cases hbcLe with
        | inl hbcLt => exact Or.inl (HLC.lt_trans habLt hbcLt)
        | inr hbcEq => subst hbcEq; exact Or.inl habLt
      | inr habEq =>
        subst habEq
        exact hbcLe
    cases hacLe with
    | inl hacLt =>
      have h := HLC.compare_eq_lt_iff.mpr hacLt
      change (HLC.compare a c).isLE = true
      simp [h]
    | inr hacEq =>
      have h := HLC.compare_eq_eq_iff.mpr hacEq
      change (HLC.compare a c).isLE = true
      simp [h]

theorem HLC.eq_of_not_lt_of_not_gt {a b : HLC} (h1 : ¬ (a < b)) (h2 : ¬ (b < a)) : a = b := by
  cases HLC.lt_trichotomous a b with
  | inl hlt => exact absurd hlt h1
  | inr h =>
    cases h with
    | inl heq => exact heq
    | inr hgt => exact absurd hgt h2

theorem HLC.le_refl (a : HLC) : a ≤ a :=
  Or.inr rfl

theorem HLC.le_trans {a b c : HLC} (hab : a ≤ b) (hbc : b ≤ c) : a ≤ c := by
  cases hab with
  | inl hlt =>
    cases hbc with
    | inl hlt' => exact Or.inl (HLC.lt_trans hlt hlt')
    | inr heq => subst heq; exact Or.inl hlt
  | inr heq =>
    subst heq
    exact hbc

theorem HLC.le_antisymm {a b : HLC} (hab : a ≤ b) (hba : b ≤ a) : a = b := by
  cases hab with
  | inl hlt =>
    cases hba with
    | inl hlt' => exact absurd hlt' (HLC.lt_asymm hlt)
    | inr heq => exact heq.symm
  | inr heq => exact heq

theorem HLC.le_total (a b : HLC) : a ≤ b ∨ b ≤ a := by
  cases HLC.lt_trichotomous a b with
  | inl hlt => exact Or.inl (Or.inl hlt)
  | inr h =>
    cases h with
    | inl heq => exact Or.inl (Or.inr heq)
    | inr hgt => exact Or.inr (Or.inl hgt)


/-! ### 4-Tuple Operation Stamp (`NPB1-MODEL-003`) -/

/--
Canonical 4-tuple operation stamp `(hlc.physical_ms, hlc.logical_counter, replica_id, op_id)`
per `NPB1-MODEL-003`.
-/
structure Stamp where
  hlc : HLC
  replicaId : String
  opId : String
  deriving DecidableEq, Repr, Inhabited

/-- Physical millisecond component of a 4-tuple operation stamp. -/
def Stamp.physicalMs (s : Stamp) : Nat :=
  s.hlc.physicalMs

/-- Logical counter component of a 4-tuple operation stamp. -/
def Stamp.logicalCounter (s : Stamp) : Nat :=
  s.hlc.logicalCounter

/-- Strict lexicographical 4-tuple operation stamp order (`NPB1-MODEL-003`). -/
def Stamp.lt (a b : Stamp) : Prop :=
  a.hlc < b.hlc ∨
    (a.hlc = b.hlc ∧
      (utf8Lt a.replicaId b.replicaId ∨
        (a.replicaId = b.replicaId ∧ utf8Lt a.opId b.opId)))

/-- Non-strict operation stamp order. -/
def Stamp.le (a b : Stamp) : Prop :=
  Stamp.lt a b ∨ a = b

/-- Computable lexicographical 4-tuple operation stamp comparison (`NPB1-MODEL-003`). -/
def Stamp.compare (a b : Stamp) : Ordering :=
  match HLC.compare a.hlc b.hlc with
  | .lt => .lt
  | .gt => .gt
  | .eq =>
    match utf8Compare a.replicaId b.replicaId with
    | .lt => .lt
    | .gt => .gt
    | .eq => utf8Compare a.opId b.opId

instance : LT Stamp := ⟨Stamp.lt⟩
instance : LE Stamp := ⟨Stamp.le⟩
instance : Ord Stamp := ⟨Stamp.compare⟩

theorem Stamp.lt_def {a b : Stamp} :
    (a < b) ↔ a.hlc < b.hlc ∨
      (a.hlc = b.hlc ∧
        (utf8Lt a.replicaId b.replicaId ∨
          (a.replicaId = b.replicaId ∧ utf8Lt a.opId b.opId))) :=
  Iff.rfl

theorem Stamp.le_def {a b : Stamp} : (a ≤ b) ↔ a < b ∨ a = b :=
  Iff.rfl

theorem Stamp.lt_of_hlc_lt {a b : Stamp} (h : a.hlc < b.hlc) : a < b :=
  Or.inl h

theorem Stamp.lt_irrefl (a : Stamp) : ¬ (a < a) := by
  intro h
  cases h with
  | inl hHlc => exact HLC.lt_irrefl a.hlc hHlc
  | inr hTail =>
    cases hTail.2 with
    | inl hRep => exact utf8Lt_irrefl a.replicaId hRep
    | inr hOp => exact utf8Lt_irrefl a.opId hOp.2

theorem Stamp.lt_asymm {a b : Stamp} (hab : a < b) : ¬ (b < a) := by
  intro hba
  cases hab with
  | inl hHlc =>
    cases hba with
    | inl hHlc' => exact HLC.lt_asymm hHlc hHlc'
    | inr hTail => rw [hTail.1] at hHlc; exact HLC.lt_irrefl _ hHlc
  | inr hTail =>
    cases hba with
    | inl hHlc' => rw [hTail.1] at hHlc'; exact HLC.lt_irrefl _ hHlc'
    | inr hTail' =>
      cases hTail.2 with
      | inl hRep =>
        cases hTail'.2 with
        | inl hRep' => exact utf8Lt_asymm hRep hRep'
        | inr hOp' => rw [hOp'.1] at hRep; exact utf8Lt_irrefl _ hRep
      | inr hOp =>
        cases hTail'.2 with
        | inl hRep' => rw [hOp.1] at hRep'; exact utf8Lt_irrefl _ hRep'
        | inr hOp' => exact utf8Lt_asymm hOp.2 hOp'.2

theorem Stamp.lt_trans {a b c : Stamp} (hab : a < b) (hbc : b < c) : a < c := by
  cases hab with
  | inl hHlcAB =>
    cases hbc with
    | inl hHlcBC => exact Or.inl (HLC.lt_trans hHlcAB hHlcBC)
    | inr hTailBC => exact Or.inl (by rw [← hTailBC.1]; exact hHlcAB)
  | inr hTailAB =>
    cases hbc with
    | inl hHlcBC => exact Or.inl (by rw [hTailAB.1]; exact hHlcBC)
    | inr hTailBC =>
      refine Or.inr ⟨hTailAB.1.trans hTailBC.1, ?_⟩
      cases hTailAB.2 with
      | inl hRepAB =>
        cases hTailBC.2 with
        | inl hRepBC => exact Or.inl (utf8Lt_trans hRepAB hRepBC)
        | inr hOpBC => exact Or.inl (by rw [← hOpBC.1]; exact hRepAB)
      | inr hOpAB =>
        cases hTailBC.2 with
        | inl hRepBC => exact Or.inl (by rw [hOpAB.1]; exact hRepBC)
        | inr hOpBC => exact Or.inr ⟨hOpAB.1.trans hOpBC.1, utf8Lt_trans hOpAB.2 hOpBC.2⟩

theorem Stamp.lt_trichotomous (a b : Stamp) : a < b ∨ a = b ∨ b < a := by
  cases a with
  | mk aHlc aRep aOp =>
    cases b with
    | mk bHlc bRep bOp =>
      cases HLC.lt_trichotomous aHlc bHlc with
      | inl hHlc => exact Or.inl (Or.inl hHlc)
      | inr hHlc =>
        cases hHlc with
        | inl hHlcEq =>
          cases utf8Lt_trichotomous aRep bRep with
          | inl hRep => exact Or.inl (Or.inr ⟨hHlcEq, Or.inl hRep⟩)
          | inr hRep =>
            cases hRep with
            | inl hRepEq =>
              cases utf8Lt_trichotomous aOp bOp with
              | inl hOp => exact Or.inl (Or.inr ⟨hHlcEq, Or.inr ⟨hRepEq, hOp⟩⟩)
              | inr hOp =>
                cases hOp with
                | inl hOpEq => exact Or.inr (Or.inl (by simp [hHlcEq, hRepEq, hOpEq]))
                | inr hOpGt =>
                  exact Or.inr (Or.inr (Or.inr ⟨hHlcEq.symm, Or.inr ⟨hRepEq.symm, hOpGt⟩⟩))
            | inr hRepGt =>
              exact Or.inr (Or.inr (Or.inr ⟨hHlcEq.symm, Or.inl hRepGt⟩))
        | inr hHlcGt => exact Or.inr (Or.inr (Or.inl hHlcGt))

theorem Stamp.lt_or_gt_of_ne {a b : Stamp} (hne : a ≠ b) : a < b ∨ b < a := by
  cases Stamp.lt_trichotomous a b with
  | inl hlt => exact Or.inl hlt
  | inr h =>
    cases h with
    | inl heq => exact absurd heq hne
    | inr hgt => exact Or.inr hgt

theorem Stamp.lt_or_gt_of_opId_ne {a b : Stamp} (hne : a.opId ≠ b.opId) : a < b ∨ b < a :=
  Stamp.lt_or_gt_of_ne (fun h => hne (congrArg Stamp.opId h))

theorem Stamp.compare_eq_lt_iff {a b : Stamp} : Stamp.compare a b = .lt ↔ a < b := by
  unfold Stamp.compare
  cases hHlc : HLC.compare a.hlc b.hlc
  · have hlt : a.hlc < b.hlc := HLC.compare_eq_lt_iff.mp hHlc
    simp [Stamp.lt_def, hlt]
  · have hHlcEq : a.hlc = b.hlc := HLC.compare_eq_eq_iff.mp hHlc
    cases hRep : utf8Compare a.replicaId b.replicaId
    · have hRepLt : utf8Lt a.replicaId b.replicaId := utf8Compare_eq_lt_iff.mp hRep
      simp [Stamp.lt_def, hHlcEq, hRepLt]
    · have hRepEq : a.replicaId = b.replicaId := utf8Compare_eq_eq_iff.mp hRep
      constructor
      · intro hOp
        exact Or.inr ⟨hHlcEq, Or.inr ⟨hRepEq, utf8Compare_eq_lt_iff.mp hOp⟩⟩
      · intro hlt
        cases hlt with
        | inl h => exact absurd h (by rw [hHlcEq]; exact HLC.lt_irrefl _)
        | inr hTail =>
          cases hTail.2 with
          | inl h => exact absurd h (by rw [hRepEq]; exact utf8Lt_irrefl _)
          | inr hOp => exact utf8Compare_eq_lt_iff.mpr hOp.2
    · have hRepGt : utf8Lt b.replicaId a.replicaId := utf8Compare_eq_gt_iff.mp hRep
      constructor
      · intro hcon
        cases hcon
      · intro hlt
        cases hlt with
        | inl h => exact absurd h (by rw [hHlcEq]; exact HLC.lt_irrefl _)
        | inr hTail =>
          cases hTail.2 with
          | inl h => exact absurd h (utf8Lt_asymm hRepGt)
          | inr hOp => exact absurd hRepGt (by rw [hOp.1]; exact utf8Lt_irrefl _)
  · have hHlcGt : b.hlc < a.hlc := HLC.compare_eq_gt_iff.mp hHlc
    constructor
    · intro hcon
      cases hcon
    · intro hlt
      cases hlt with
      | inl h => exact absurd h (HLC.lt_asymm hHlcGt)
      | inr hTail => exact absurd hHlcGt (by rw [hTail.1]; exact HLC.lt_irrefl _)

theorem Stamp.compare_eq_eq_iff {a b : Stamp} : Stamp.compare a b = .eq ↔ a = b := by
  unfold Stamp.compare
  cases a with
  | mk aHlc aRep aOp =>
    cases b with
    | mk bHlc bRep bOp =>
      cases hHlc : HLC.compare aHlc bHlc
      · have hlt : aHlc < bHlc := HLC.compare_eq_lt_iff.mp hHlc
        simp [show aHlc ≠ bHlc from fun h => by rw [h] at hlt; exact HLC.lt_irrefl _ hlt]
      · have hHlcEq : aHlc = bHlc := HLC.compare_eq_eq_iff.mp hHlc
        cases hRep : utf8Compare aRep bRep
        · have hlt : utf8Lt aRep bRep := utf8Compare_eq_lt_iff.mp hRep
          simp [show aRep ≠ bRep from fun h => by rw [h] at hlt; exact utf8Lt_irrefl _ hlt]
        · have hRepEq : aRep = bRep := utf8Compare_eq_eq_iff.mp hRep
          simp [hHlcEq, hRepEq, utf8Compare_eq_eq_iff]
        · have hgt : utf8Lt bRep aRep := utf8Compare_eq_gt_iff.mp hRep
          simp [show aRep ≠ bRep from fun h => by rw [h] at hgt; exact utf8Lt_irrefl _ hgt]
      · have hgt : bHlc < aHlc := HLC.compare_eq_gt_iff.mp hHlc
        simp [show aHlc ≠ bHlc from fun h => by rw [h] at hgt; exact HLC.lt_irrefl _ hgt]

theorem Stamp.compare_eq_gt_iff {a b : Stamp} : Stamp.compare a b = .gt ↔ b < a := by
  unfold Stamp.compare
  cases hHlc : HLC.compare a.hlc b.hlc
  · have hHlcLt : a.hlc < b.hlc := HLC.compare_eq_lt_iff.mp hHlc
    constructor
    · intro hcon
      cases hcon
    · intro hba
      cases hba with
      | inl h => exact absurd h (HLC.lt_asymm hHlcLt)
      | inr hTail => exact absurd hHlcLt (by rw [hTail.1]; exact HLC.lt_irrefl _)
  · have hHlcEq : a.hlc = b.hlc := HLC.compare_eq_eq_iff.mp hHlc
    cases hRep : utf8Compare a.replicaId b.replicaId
    · have hRepLt : utf8Lt a.replicaId b.replicaId := utf8Compare_eq_lt_iff.mp hRep
      constructor
      · intro hcon
        cases hcon
      · intro hba
        cases hba with
        | inl h => exact absurd h (by rw [hHlcEq]; exact HLC.lt_irrefl _)
        | inr hTail =>
          cases hTail.2 with
          | inl h => exact absurd h (utf8Lt_asymm hRepLt)
          | inr hOp => exact absurd hRepLt (by rw [hOp.1]; exact utf8Lt_irrefl _)
    · have hRepEq : a.replicaId = b.replicaId := utf8Compare_eq_eq_iff.mp hRep
      constructor
      · intro hOp
        exact Or.inr ⟨hHlcEq.symm, Or.inr ⟨hRepEq.symm, utf8Compare_eq_gt_iff.mp hOp⟩⟩
      · intro hba
        cases hba with
        | inl h => exact absurd h (by rw [hHlcEq]; exact HLC.lt_irrefl _)
        | inr hTail =>
          cases hTail.2 with
          | inl h => exact absurd h (by rw [hRepEq]; exact utf8Lt_irrefl _)
          | inr hOp => exact utf8Compare_eq_gt_iff.mpr hOp.2
    · have hRepGt : utf8Lt b.replicaId a.replicaId := utf8Compare_eq_gt_iff.mp hRep
      simp [Stamp.lt_def, hHlcEq, hRepGt]
  · have hHlcGt : b.hlc < a.hlc := HLC.compare_eq_gt_iff.mp hHlc
    simp [Stamp.lt_def, hHlcGt]

instance instDecidableStampLt (a b : Stamp) : Decidable (a < b) :=
  decidable_of_iff (Stamp.compare a b = .lt) Stamp.compare_eq_lt_iff

instance instDecidableStampLe (a b : Stamp) : Decidable (a ≤ b) :=
  inferInstanceAs (Decidable (a < b ∨ a = b))

instance : Std.LawfulEqOrd Stamp where
  compare_self {_a} := Stamp.compare_eq_eq_iff.mpr rfl
  eq_of_compare := Stamp.compare_eq_eq_iff.mp

instance : Std.OrientedOrd Stamp where
  eq_swap {a b} := by
    cases h : Stamp.compare a b
    · have hlt : a < b := Stamp.compare_eq_lt_iff.mp h
      have hgt : Stamp.compare b a = .gt := Stamp.compare_eq_gt_iff.mpr hlt
      change Stamp.compare a b = (Stamp.compare b a).swap
      simp [h, hgt]
    · have heq : a = b := Stamp.compare_eq_eq_iff.mp h
      subst heq
      have heq' : Stamp.compare a a = .eq := Stamp.compare_eq_eq_iff.mpr rfl
      change Stamp.compare a a = (Stamp.compare a a).swap
      simp [heq']
    · have hgt : b < a := Stamp.compare_eq_gt_iff.mp h
      have hlt : Stamp.compare b a = .lt := Stamp.compare_eq_lt_iff.mpr hgt
      change Stamp.compare a b = (Stamp.compare b a).swap
      simp [h, hlt]

instance : Std.TransOrd Stamp where
  isLE_trans {a b c} hab hbc := by
    have habLe : a < b ∨ a = b := by
      cases h : Stamp.compare a b with
      | lt => exact Or.inl (Stamp.compare_eq_lt_iff.mp h)
      | eq => exact Or.inr (Stamp.compare_eq_eq_iff.mp h)
      | gt => simp [show Ord.compare a b = Stamp.compare a b from rfl, h] at hab
    have hbcLe : b < c ∨ b = c := by
      cases h : Stamp.compare b c with
      | lt => exact Or.inl (Stamp.compare_eq_lt_iff.mp h)
      | eq => exact Or.inr (Stamp.compare_eq_eq_iff.mp h)
      | gt => simp [show Ord.compare b c = Stamp.compare b c from rfl, h] at hbc
    have hacLe : a < c ∨ a = c := by
      cases habLe with
      | inl habLt =>
        cases hbcLe with
        | inl hbcLt => exact Or.inl (Stamp.lt_trans habLt hbcLt)
        | inr hbcEq => subst hbcEq; exact Or.inl habLt
      | inr habEq =>
        subst habEq
        exact hbcLe
    cases hacLe with
    | inl hacLt =>
      have h := Stamp.compare_eq_lt_iff.mpr hacLt
      change (Stamp.compare a c).isLE = true
      simp [h]
    | inr hacEq =>
      have h := Stamp.compare_eq_eq_iff.mpr hacEq
      change (Stamp.compare a c).isLE = true
      simp [h]

theorem Stamp.eq_of_not_lt_of_not_gt {a b : Stamp} (h1 : ¬ (a < b)) (h2 : ¬ (b < a)) : a = b := by
  cases Stamp.lt_trichotomous a b with
  | inl hlt => exact absurd hlt h1
  | inr h =>
    cases h with
    | inl heq => exact heq
    | inr hgt => exact absurd hgt h2

theorem Stamp.le_refl (a : Stamp) : a ≤ a :=
  Or.inr rfl

theorem Stamp.le_trans {a b c : Stamp} (hab : a ≤ b) (hbc : b ≤ c) : a ≤ c := by
  cases hab with
  | inl hlt =>
    cases hbc with
    | inl hlt' => exact Or.inl (Stamp.lt_trans hlt hlt')
    | inr heq => subst heq; exact Or.inl hlt
  | inr heq =>
    subst heq
    exact hbc

theorem Stamp.le_antisymm {a b : Stamp} (hab : a ≤ b) (hba : b ≤ a) : a = b := by
  cases hab with
  | inl hlt =>
    cases hba with
    | inl hlt' => exact absurd hlt' (Stamp.lt_asymm hlt)
    | inr heq => exact heq.symm
  | inr heq => exact heq

theorem Stamp.le_total (a b : Stamp) : a ≤ b ∨ b ≤ a := by
  cases Stamp.lt_trichotomous a b with
  | inl hlt => exact Or.inl (Or.inl hlt)
  | inr h =>
    cases h with
    | inl heq => exact Or.inl (Or.inr heq)
    | inr hgt => exact Or.inr (Or.inl hgt)


/-! ### Concrete `decide` Sanity Checks & Axiom Audits -/

example : utf8Lt "" "a" := by decide
example : utf8Lt "a" "ab" := by decide
example : utf8Lt "ab" "b" := by decide
example : utf8Lt "z" "é" := by decide
example : utf8Lt "é" "😀" := by decide

example :
    ({ hlc := ⟨100, 0⟩, replicaId := "r2", opId := "op2" } : Stamp) <
    ({ hlc := ⟨101, 0⟩, replicaId := "r1", opId := "op1" } : Stamp) := by decide

example :
    ({ hlc := ⟨100, 0⟩, replicaId := "r2", opId := "op2" } : Stamp) <
    ({ hlc := ⟨100, 1⟩, replicaId := "r1", opId := "op1" } : Stamp) := by decide

example :
    ({ hlc := ⟨100, 1⟩, replicaId := "ab", opId := "op2" } : Stamp) <
    ({ hlc := ⟨100, 1⟩, replicaId := "b", opId := "op1" } : Stamp) := by decide

example :
    ({ hlc := ⟨100, 1⟩, replicaId := "r1", opId := "op1" } : Stamp) <
    ({ hlc := ⟨100, 1⟩, replicaId := "r1", opId := "op2" } : Stamp) := by decide

#print axioms HLC.lt_irrefl
#print axioms HLC.lt_asymm
#print axioms HLC.lt_trans
#print axioms HLC.lt_trichotomous
#print axioms HLC.compare_eq_lt_iff
#print axioms Stamp.lt_irrefl
#print axioms Stamp.lt_asymm
#print axioms Stamp.lt_trans
#print axioms Stamp.lt_trichotomous
#print axioms Stamp.lt_or_gt_of_opId_ne
#print axioms Stamp.compare_eq_lt_iff

end Nitpicking.BundleV1
