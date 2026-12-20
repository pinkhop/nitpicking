import Nitpicking.BundleV1.Convergence

/-!
Formal verification of `NPB1-REDUCE-009` comment context divergence (`Obs(c)` and
`possibly_diverged_slots`):

1. Soundness, completeness, and canonical unsigned UTF-8 ordering of total, well-founded `Obs(c)`
   (`bundleAncestorChainFrom`, `obsOpIds`, `commentObsOpIds`) and `computePossiblyDivergedSlots`.
2. List-order (permutation) invariance and earliest-`state_set("closed")` HLC-tie determinism.
3. Complete top-level positive soundness across all 15 Part 1 and Part 2 trigger branches plus
   deleted-peer relationship asymmetry (Part 1 active vs. `none`/`absent`; Part 2 deleted-peer skip).
4. Dismissal non-interference invariants: comment-targeting `branch_dismiss` forces
   `possibly_diverged_slots = []` without hiding or reordering comments or changing any slot value
   or slot outcome, and any fresh `branch_dismiss` not targeting `c'` (slot-targeting or
   comment-targeting) leaves `c'`'s `possibly_diverged_slots` unchanged.
5. Clean-history non-false-positive invariants, including both the winning-end theorem and the
   generalized winning-prefix theorem covering post-comment sequential edits via `Obs(c)` ancestor
   closure.
6. Concrete non-vacuous `ValidOps` sanity checks mirroring `specs/bundle-format/v1/examples/`
   and `#print axioms` audits.
-/

namespace Nitpicking.BundleV1


/-! ### 1. Soundness, Completeness & Canonical Ordering of `Obs(c)` (`NPB1-REDUCE-009`) -/

private theorem mem_bundleAncestorChainFrom_iff_aux {ops : List Operation} (hValid : ValidOps ops) :
    ∀ n (cur : Operation), (bundleStrictlyBefore ops cur.hlc).length ≤ n → cur ∈ ops →
      ∀ oid : String,
        oid ∈ bundleAncestorChainFrom ops cur ↔
          ∃ ancestor ∈ ops, ancestor.opId = oid ∧ BundleAncestorOrSelf ops ancestor cur := by
  intro n
  induction n with
  | zero =>
    intro cur hLen hCur oid
    rw [bundleAncestorChainFrom.eq_1]
    cases hPar : cur.causalParent with
    | none =>
      simp only [List.mem_singleton]
      constructor
      · intro hEq
        exact ⟨cur, hCur, hEq.symm, Or.inl ⟨hCur, rfl⟩⟩
      · rintro ⟨ancestor, hAncestorMem, hAncestorId, hAncestor⟩
        rcases hAncestor with ⟨_, rfl⟩ | hStrict
        · exact hAncestorId.symm
        · cases hStrict with
          | single hEdge =>
            have hE := hEdge.2.2
            rw [hPar] at hE
            cases hE
          | trans hEdge _ =>
            have hE := hEdge.2.2
            rw [hPar] at hE
            cases hE
    | some pid =>
      rcases hValid.parentExists cur hCur pid hPar with ⟨p, hpMem, hpId⟩
      have hParP : cur.causalParent = some p.opId := by rw [hPar, hpId]
      have hLt : p.hlc < cur.hlc := hValid.hlcParentMono cur hCur p hpMem hParP
      have hPos : 0 < (bundleStrictlyBefore ops cur.hlc).length :=
        List.length_pos_of_mem (a := p)
          (List.mem_filter.mpr ⟨hpMem, decide_eq_true hLt⟩)
      exact absurd (Nat.lt_of_lt_of_le hPos hLen) (Nat.lt_irrefl 0)
  | succ n ih =>
    intro cur hLen hCur oid
    rw [bundleAncestorChainFrom.eq_1]
    cases hPar : cur.causalParent with
    | none =>
      simp only [List.mem_singleton]
      constructor
      · intro hEq
        exact ⟨cur, hCur, hEq.symm, Or.inl ⟨hCur, rfl⟩⟩
      · rintro ⟨ancestor, _, hAncestorId, hAncestor⟩
        rcases hAncestor with ⟨_, rfl⟩ | hStrict
        · exact hAncestorId.symm
        · cases hStrict with
          | single hEdge =>
            have hE := hEdge.2.2
            rw [hPar] at hE
            cases hE
          | trans hEdge _ =>
            have hE := hEdge.2.2
            rw [hPar] at hE
            cases hE
    | some pid =>
      rcases hValid.parentExists cur hCur pid hPar with ⟨p, hpMem, hpId⟩
      have hParP : cur.causalParent = some p.opId := by rw [hPar, hpId]
      have hLook : lookupBundleOp ops pid = some p := by
        rw [← hpId]
        exact lookupBundleOp_eq_some_of_mem hpMem hValid.uniqueOpId.noConflicting
      have hLt : p.hlc < cur.hlc := hValid.hlcParentMono cur hCur p hpMem hParP
      have hCardLt := bundleStrictlyBefore_length_lt hpMem hLt
      have hPLen : (bundleStrictlyBefore ops p.hlc).length ≤ n :=
        Nat.le_of_lt_succ (Nat.lt_of_lt_of_le hCardLt hLen)
      have hEdgeCP : BundleParentEdge ops cur p := ⟨hCur, hpMem, hParP⟩
      dsimp only
      rw [hLook]
      simp only [hLt, ↓reduceDIte, List.mem_cons]
      rw [ih p hPLen hpMem oid]
      constructor
      · intro h
        rcases h with rfl | ⟨ancestor, hAncestorMem, hAncestorId, hAncestorP⟩
        · exact ⟨cur, hCur, rfl, Or.inl ⟨hCur, rfl⟩⟩
        · refine ⟨ancestor, hAncestorMem, hAncestorId, Or.inr ?_⟩
          rcases hAncestorP with ⟨_, rfl⟩ | hStrictP
          · exact BundleAncestor.single hEdgeCP
          · exact BundleAncestor.trans hEdgeCP hStrictP
      · rintro ⟨ancestor, hAncestorMem, hAncestorId, hAncestorCur⟩
        rcases hAncestorCur with ⟨_, rfl⟩ | hStrictCur
        · exact Or.inl hAncestorId.symm
        · refine Or.inr ⟨ancestor, hAncestorMem, hAncestorId, ?_⟩
          cases hStrictCur with
          | single hEdge =>
            have hPidEq : p.opId = ancestor.opId := by
              have h1 := hEdge.2.2
              rw [hParP] at h1
              exact Option.some.inj h1
            have hEq : ancestor = p := hValid.uniqueOpId.eq_of_opId_eq hAncestorMem hpMem hPidEq.symm
            exact Or.inl ⟨hAncestorMem, hEq⟩
          | trans hEdge hSub =>
            rename_i mid
            have hMidId : p.opId = mid.opId := by
              have h1 := hEdge.2.2
              rw [hParP] at h1
              exact Option.some.inj h1
            have hEq : mid = p := hValid.uniqueOpId.eq_of_opId_eq hEdge.2.1 hpMem hMidId.symm
            subst hEq
            exact Or.inr hSub

/--
Soundness and completeness of `bundleAncestorChainFrom` on valid operation sets:
`oid ∈ bundleAncestorChainFrom ops cur` iff `oid` identifies an operation in `ops` that equals
or is a Causal Tree ancestor of `cur`.
-/
theorem mem_bundleAncestorChainFrom_iff {ops : List Operation} (hValid : ValidOps ops)
    {cur : Operation} (hCur : cur ∈ ops) {oid : String} :
    oid ∈ bundleAncestorChainFrom ops cur ↔
      ∃ ancestor ∈ ops, ancestor.opId = oid ∧ BundleAncestorOrSelf ops ancestor cur :=
  mem_bundleAncestorChainFrom_iff_aux hValid (bundleStrictlyBefore ops cur.hlc).length
    cur (Nat.le_refl _) hCur oid

/--
Soundness and completeness of computable `Obs(c)` (`obsOpIds`, `NPB1-REDUCE-009`):
`oid ∈ obsOpIds ops observed` iff `oid` identifies an operation in `ops` that equals or is a
Causal Tree ancestor of at least one resolved `rid ∈ observed`.
-/
theorem mem_obsOpIds_iff {ops : List Operation} (hValid : ValidOps ops)
    {observed : List String} {oid : String} :
    oid ∈ obsOpIds ops observed ↔
      ∃ rid ∈ observed, ∃ ref ∈ ops, ref.opId = rid ∧
        ∃ ancestor ∈ ops, ancestor.opId = oid ∧ BundleAncestorOrSelf ops ancestor ref := by
  unfold obsOpIds sortUniqueStrings
  rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_flatMap]
  constructor
  · rintro ⟨rid, hRid, hIn⟩
    cases hLook : lookupBundleOp ops rid with
    | none => simp [hLook] at hIn
    | some ref =>
      simp only [hLook] at hIn
      have hRefMem := lookupBundleOp_mem hLook
      have hRefId := lookupBundleOp_opId hLook
      rcases (mem_bundleAncestorChainFrom_iff hValid hRefMem).mp hIn with
        ⟨ancestor, hAncestorMem, hAncestorId, hAncestor⟩
      exact ⟨rid, hRid, ref, hRefMem, hRefId, ancestor, hAncestorMem, hAncestorId, hAncestor⟩
  · rintro ⟨rid, hRid, ref, hRefMem, hRefId, ancestor, hAncestorMem, hAncestorId, hAncestor⟩
    refine ⟨rid, hRid, ?_⟩
    have hLook : lookupBundleOp ops rid = some ref := by
      rw [← hRefId]
      exact lookupBundleOp_eq_some_of_mem hRefMem hValid.uniqueOpId.noConflicting
    rw [hLook]
    exact (mem_bundleAncestorChainFrom_iff hValid hRefMem).mpr
      ⟨ancestor, hAncestorMem, hAncestorId, hAncestor⟩

/-- Soundness and completeness of `commentObsOpIds` for a `comment_add` operation (`NPB1-REDUCE-009`). -/
theorem mem_commentObsOpIds_iff {ops : List Operation} (hValid : ValidOps ops)
    {c : Operation} {cid body : String} {observed : List String} {oid : String}
    (hCPay : c.payload = .commentAdd cid body observed) :
    oid ∈ commentObsOpIds ops c ↔
      ∃ rid ∈ observed, ∃ ref ∈ ops, ref.opId = rid ∧
        ∃ ancestor ∈ ops, ancestor.opId = oid ∧ BundleAncestorOrSelf ops ancestor ref := by
  unfold commentObsOpIds
  rw [hCPay]
  exact mem_obsOpIds_iff hValid

/-- Membership-equivalence invariance of `commentObsOpIds` (`NPB1-REDUCE-007`, `009`). -/
theorem commentObsOpIds_eq_of_mem_iff {xs ys : List Operation}
    (hValidX : ValidOps xs) (hValidY : ValidOps ys)
    (hMem : ∀ op, op ∈ xs ↔ op ∈ ys) (c : Operation) :
    commentObsOpIds xs c = commentObsOpIds ys c := by
  unfold commentObsOpIds
  cases c.payload with
  | commentAdd _ _ observed => exact obsOpIds_eq_of_mem_iff hValidX hValidY hMem observed
  | _ => rfl

/-- List-order (permutation) invariance of `commentObsOpIds` (`NPB1-REDUCE-007`, `009`). -/
theorem commentObsOpIds_perm {xs ys : List Operation} (hValid : ValidOps xs) (hPerm : xs.Perm ys)
    (c : Operation) :
    commentObsOpIds xs c = commentObsOpIds ys c :=
  commentObsOpIds_eq_of_mem_iff hValid (hValid.of_perm hPerm) (fun _ => hPerm.mem_iff) c

/-- `obsOpIds` is always deduplicated and strictly sorted in ascending unsigned UTF-8 byte order. -/
theorem obsOpIds_strictlySortedUtf8 (ops : List Operation) (observed : List String) :
    StrictlySortedUtf8 (obsOpIds ops observed) := by
  unfold obsOpIds sortUniqueStrings StrictlySortedUtf8
  exact pairwise_sortUniqueBy utf8StrictTotalOrder _

/--
`computePossiblyDivergedSlots` always produces a deduplicated list strictly sorted in ascending
unsigned ASCII/UTF-8 byte order (`NPB1-REDUCE-009`).
-/
theorem computePossiblyDivergedSlots_strictlySortedUtf8 (ops : List Operation)
    (tid createOpId : String) (c : Operation) :
    StrictlySortedUtf8 (computePossiblyDivergedSlots ops tid createOpId c) := by
  unfold computePossiblyDivergedSlots
  cases c.payload with
  | commentAdd cid body observed =>
    dsimp only
    split
    · exact List.Pairwise.nil
    · unfold rawPossiblyDivergedSlots sortUniqueStrings StrictlySortedUtf8
      exact pairwise_sortUniqueBy utf8StrictTotalOrder _
  | _ => exact List.Pairwise.nil


/-! ### 2. Permutation Invariance & Earliest-Close HLC-Tie Determinism (`NPB1-REDUCE-007`, `009`) -/

/-- List-order (permutation) invariance of `Obs(c)` (`obsOpIds`). -/
theorem obsOpIds_perm {xs ys : List Operation} (hValid : ValidOps xs) (hPerm : xs.Perm ys)
    (observed : List String) :
    obsOpIds xs observed = obsOpIds ys observed :=
  obsOpIds_eq_of_mem_iff hValid (hValid.of_perm hPerm) (fun _ => hPerm.mem_iff) observed

/-- List-order (permutation) invariance of `computePossiblyDivergedSlots` (`NPB1-REDUCE-007`, `009`). -/
theorem computePossiblyDivergedSlots_perm {xs ys : List Operation}
    (hValid : ValidOps xs) (hPerm : xs.Perm ys) {tid : String} {tc : Operation}
    (hTcMem : tc ∈ xs) (hTcCreate : tc.isTicketCreateFor tid = true) (c : Operation) :
    computePossiblyDivergedSlots xs tid tc.opId c =
      computePossiblyDivergedSlots ys tid tc.opId c :=
  computePossiblyDivergedSlots_eq_of_mem_iff hValid (hValid.of_perm hPerm)
    (fun _ => hPerm.mem_iff) hTcMem hTcCreate c

/--
Earliest-`state_set("closed")` HLC-tie determinism for `possibly_diverged_slots` (`NPB1-REDUCE-009`):
when two `state_set("closed")` operations `c1, c2` for `tid` tie at the minimum HLC, they share the
exact same `earliestCloseHlc`, so Part 2's `"state"` divergence decision depends solely on that
shared HLC (never on tie-breaking replica/op_id or list order).
-/
theorem computePossiblyDivergedSlots_earliestClose_hlc_tie_deterministic
    {ops : List Operation} {tid createOpId cid body : String} {observed : List String}
    {c c1 c2 : Operation}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (h1Mem : c1 ∈ ops) (h1Close : c1.isStateCloseFor tid = true)
    (h1Min : ∀ op ∈ ops, op.isStateCloseFor tid = true → c1.hlc ≤ op.hlc)
    (h2Mem : c2 ∈ ops) (h2Close : c2.isStateCloseFor tid = true)
    (h2Min : ∀ op ∈ ops, op.isStateCloseFor tid = true → c2.hlc ≤ op.hlc) :
    c1.hlc = c2.hlc ∧
      earliestCloseHlc ops tid = some c1.hlc ∧
      (hasClosedStateInObserved ops tid observed = false → c1.hlc < c.hlc →
        "state" ∈ computePossiblyDivergedSlots ops tid createOpId c) ∧
      (¬ (c1.hlc < c.hlc) →
        "state" ∉ observedDivergedSlots ops tid createOpId observed →
        "state" ∉ computePossiblyDivergedSlots ops tid createOpId c) := by
  rcases earliestCloseHlc_tie_deterministic h1Mem h1Close h1Min h2Mem h2Close h2Min with
    ⟨hHlcEq, hEarliest⟩
  have hClosed : isClosedTicket ops tid = true :=
    isClosedTicket_eq_true_iff.mpr ⟨c1, h1Mem, h1Close⟩
  refine ⟨hHlcEq, hEarliest, ?_, ?_⟩
  · intro hNoClosedObs hEarlier
    unfold computePossiblyDivergedSlots
    rw [hCPay]
    simp only [hNotDismissed, ↓reduceIte]
    unfold rawPossiblyDivergedSlots sortUniqueStrings
    rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_append]
    refine Or.inr ?_
    unfold unobservedEarlierDivergedSlots
    simp only [List.mem_append]
    refine Or.inl (Or.inl (Or.inr ?_))
    unfold unobservedStateDivergedSlots
    simp [hClosed, hEarliest, hNoClosedObs, hEarlier]
  · intro hNotEarlier hNotPart1 hIn
    unfold computePossiblyDivergedSlots at hIn
    rw [hCPay] at hIn
    simp only [hNotDismissed, ↓reduceIte] at hIn
    unfold rawPossiblyDivergedSlots sortUniqueStrings at hIn
    rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_append] at hIn
    rcases hIn with hP1 | hP2
    · exact hNotPart1 hP1
    · unfold unobservedEarlierDivergedSlots at hP2
      simp only [List.mem_append] at hP2
      rcases hP2 with (((hF | hL) | hS) | hB) | hR
      · unfold unobservedFieldDivergedSlots at hF
        rcases List.mem_filterMap.mp hF with ⟨fn, _, hFn⟩
        split at hFn
        · have hEq : fieldSlotId fn = "state" := Option.some.inj hFn
          cases fn <;> simp [fieldSlotId] at hEq
        · cases hFn
      · unfold unobservedLabelDivergedSlots at hL
        rcases List.mem_filterMap.mp hL with ⟨kl, _, hKl⟩
        split at hKl
        · have hEq : "label:" ++ kl = "state" := Option.some.inj hKl
          have hPre : ("label:" ++ kl).toList = "state".toList := congrArg String.toList hEq
          simp at hPre
        · cases hKl
      · unfold unobservedStateDivergedSlots at hS
        simp [hClosed, hEarliest, hNotEarlier] at hS
      · unfold unobservedBlockingDivergedSlots at hB
        rcases List.mem_filterMap.mp hB with ⟨ep, _, hEp⟩
        cases hPeer : ep.peer tid with
        | none => simp [hPeer] at hEp
        | some peer =>
          simp only [hPeer] at hEp
          split at hEp
          · have hEq : "blocking:" ++ peer = "state" := Option.some.inj hEp
            have hPre : ("blocking:" ++ peer).toList = "state".toList := congrArg String.toList hEq
            simp at hPre
          · cases hEp
      · unfold unobservedRelatedDivergedSlots at hR
        rcases List.mem_filterMap.mp hR with ⟨ep, _, hEp⟩
        cases hPeer : ep.peer tid with
        | none => simp [hPeer] at hEp
        | some peer =>
          simp only [hPeer] at hEp
          split at hEp
          · have hEq : "related_to:" ++ peer = "state" := Option.some.inj hEp
            have hPre : ("related_to:" ++ peer).toList = "state".toList := congrArg String.toList hEq
            simp at hPre
          · cases hEp


/-! ### 3. Positive Inclusion & Deleted-Peer Relationship Asymmetry (`NPB1-REDUCE-009`) -/

private theorem mem_computePossiblyDivergedSlots_of_part1 {ops : List Operation}
    {tid createOpId cid body slot : String} {observed : List String} {c : Operation}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hPart1 : slot ∈ observedDivergedSlots ops tid createOpId observed) :
    slot ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  unfold computePossiblyDivergedSlots
  rw [hCPay]
  simp only [hNotDismissed, ↓reduceIte]
  unfold rawPossiblyDivergedSlots sortUniqueStrings
  rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_append]
  exact Or.inl hPart1

private theorem mem_computePossiblyDivergedSlots_of_part2 {ops : List Operation}
    {tid createOpId cid body slot : String} {observed : List String} {c : Operation}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hPart2 : slot ∈ unobservedEarlierDivergedSlots ops tid createOpId c.hlc observed
      (obsOpIds ops observed)) :
    slot ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  unfold computePossiblyDivergedSlots
  rw [hCPay]
  simp only [hNotDismissed, ↓reduceIte]
  unfold rawPossiblyDivergedSlots sortUniqueStrings
  rw [mem_sortUniqueBy utf8StrictTotalOrder, List.mem_append]
  exact Or.inr hPart2

/-- Part 1 positive soundness: an observed `field_update` off the winning path emits `"field:<fn>"`. -/
theorem mem_computePossiblyDivergedSlots_of_observed_field {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId cid body : String} {observed : List String} {c ref : Operation}
    {upd : FieldPayload}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hObs : ref.opId ∈ observed) (hRefMem : ref ∈ ops)
    (hScope : ref.scope = .ticket tid) (hPay : ref.payload = .fieldUpdate upd)
    (hOff : opIdOnWinningPath (reduceFieldSlot ops tid createOpId upd.field) ref.opId = false) :
    fieldSlotId upd.field ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part1 hCPay hNotDismissed ?_
  unfold observedDivergedSlots
  refine List.mem_filterMap.mpr ⟨ref.opId, hObs, ?_⟩
  unfold divergedSlotForObservedRef
  rw [lookupBundleOp_eq_some_of_mem hRefMem hNoConf]
  simp [hScope, hPay, hOff]

/-- Part 1 positive soundness: an observed `label_set` off the winning path emits `"label:<lower>"`. -/
theorem mem_computePossiblyDivergedSlots_of_observed_labelSet {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId cid body k v : String} {observed : List String} {c ref : Operation}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hObs : ref.opId ∈ observed) (hRefMem : ref ∈ ops)
    (hScope : ref.scope = .ticket tid) (hPay : ref.payload = .labelSet k v)
    (hOff : opIdOnWinningPath (reduceLabelSlot ops tid createOpId (asciiLower k)) ref.opId = false) :
    "label:" ++ asciiLower k ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part1 hCPay hNotDismissed ?_
  unfold observedDivergedSlots
  refine List.mem_filterMap.mpr ⟨ref.opId, hObs, ?_⟩
  unfold divergedSlotForObservedRef
  rw [lookupBundleOp_eq_some_of_mem hRefMem hNoConf]
  simp [hScope, hPay, hOff]

/-- Part 1 positive soundness: an observed `label_remove` off the winning path emits `"label:<lower>"`. -/
theorem mem_computePossiblyDivergedSlots_of_observed_labelRemove {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId cid body k : String} {observed : List String} {c ref : Operation}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hObs : ref.opId ∈ observed) (hRefMem : ref ∈ ops)
    (hScope : ref.scope = .ticket tid) (hPay : ref.payload = .labelRemove k)
    (hOff : opIdOnWinningPath (reduceLabelSlot ops tid createOpId (asciiLower k)) ref.opId = false) :
    "label:" ++ asciiLower k ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part1 hCPay hNotDismissed ?_
  unfold observedDivergedSlots
  refine List.mem_filterMap.mpr ⟨ref.opId, hObs, ?_⟩
  unfold divergedSlotForObservedRef
  rw [lookupBundleOp_eq_some_of_mem hRefMem hNoConf]
  simp [hScope, hPay, hOff]

/--
Part 1 positive soundness for `state_set` (`st ≠ .closed`): emits `"state"` when either
the ticket is closed without an observed `state_set("closed")` or `ref` is off the state winning path.
-/
theorem mem_computePossiblyDivergedSlots_of_observed_state {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId cid body : String} {observed : List String} {c ref : Operation}
    {st : TicketState}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hObs : ref.opId ∈ observed) (hRefMem : ref ∈ ops)
    (hScope : ref.scope = .ticket tid) (hPay : ref.payload = .stateSet st) (hNe : st ≠ .closed)
    (hTrig :
      (isClosedTicket ops tid = true ∧ hasClosedStateInObserved ops tid observed = false) ∨
      opIdOnWinningPath (reduceStateSlot ops tid createOpId) ref.opId = false) :
    "state" ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part1 hCPay hNotDismissed ?_
  unfold observedDivergedSlots
  refine List.mem_filterMap.mpr ⟨ref.opId, hObs, ?_⟩
  unfold divergedSlotForObservedRef
  rw [lookupBundleOp_eq_some_of_mem hRefMem hNoConf]
  rcases hTrig with ⟨hClosed, hNoObs⟩ | hOff
  · simp [hScope, hPay, hNe, hClosed, hNoObs]
  · simp [hScope, hPay, hNe, hOff]

/-- Part 1 positive soundness: observed `blocking_set` with non-deleted peer off winning path emits `"blocking:<peer>"`. -/
theorem mem_computePossiblyDivergedSlots_of_observed_blocking_active_peer {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId cid body peer : String} {observed : List String} {c ref : Operation}
    {ep : Endpoints} {dir : BlockingDirection}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hObs : ref.opId ∈ observed) (hRefMem : ref ∈ ops)
    (hScope : ref.scope = .pair ep) (hPay : ref.payload = .blockingSet dir)
    (hPeer : ep.peer tid = some peer) (hPeerAlive : isDeletedTicket ops peer = false)
    (hOff : opIdOnWinningPath (reduceBlockingSlot ops ep) ref.opId = false) :
    "blocking:" ++ peer ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part1 hCPay hNotDismissed ?_
  unfold observedDivergedSlots
  refine List.mem_filterMap.mpr ⟨ref.opId, hObs, ?_⟩
  unfold divergedSlotForObservedRef
  rw [lookupBundleOp_eq_some_of_mem hRefMem hNoConf]
  simp [hScope, hPay, hPeer, hPeerAlive, hOff]

/-- Part 1 positive soundness: observed `related_set` with non-deleted peer off winning path emits `"related_to:<peer>"`. -/
theorem mem_computePossiblyDivergedSlots_of_observed_related_active_peer {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId cid body peer : String} {observed : List String} {c ref : Operation}
    {ep : Endpoints} {st : RelatedState}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hObs : ref.opId ∈ observed) (hRefMem : ref ∈ ops)
    (hScope : ref.scope = .pair ep) (hPay : ref.payload = .relatedSet st)
    (hPeer : ep.peer tid = some peer) (hPeerAlive : isDeletedTicket ops peer = false)
    (hOff : opIdOnWinningPath (reduceRelatedSlot ops ep) ref.opId = false) :
    "related_to:" ++ peer ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part1 hCPay hNotDismissed ?_
  unfold observedDivergedSlots
  refine List.mem_filterMap.mpr ⟨ref.opId, hObs, ?_⟩
  unfold divergedSlotForObservedRef
  rw [lookupBundleOp_eq_some_of_mem hRefMem hNoConf]
  simp [hScope, hPay, hPeer, hPeerAlive, hOff]

private theorem hasUnobservedEarlierWinningWrite_eq_true_of_mem {α : Type}
    {outcome : SlotOutcome α} {obs : List String} {cHlc : HLC} {w : SlotOp α}
    (hw : w ∈ outcome.winningPath) (hNotObs : w.opId ∉ obs) (hLt : w.hlc < cHlc) :
    hasUnobservedEarlierWinningWrite outcome obs cHlc = true := by
  unfold hasUnobservedEarlierWinningWrite
  exact List.any_eq_true.mpr ⟨w, hw, decide_eq_true ⟨hNotObs, hLt⟩⟩

/-- Part 2 positive soundness: unobserved earlier scalar field winning write emits `"field:<fn>"`. -/
theorem mem_computePossiblyDivergedSlots_of_unobserved_field {ops : List Operation}
    {tid createOpId cid body : String} {observed : List String} {c : Operation}
    {fn : FieldName} {w : SlotOp FieldPayload}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hw : w ∈ (reduceFieldSlot ops tid createOpId fn).winningPath)
    (hNotObs : w.opId ∉ obsOpIds ops observed) (hLt : w.hlc < c.hlc) :
    fieldSlotId fn ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part2 hCPay hNotDismissed ?_
  unfold unobservedEarlierDivergedSlots
  simp only [List.mem_append]
  refine Or.inl (Or.inl (Or.inl (Or.inl ?_)))
  unfold unobservedFieldDivergedSlots
  have hFnMem : fn ∈ allFieldNames := by cases fn <;> simp [allFieldNames]
  refine List.mem_filterMap.mpr ⟨fn, hFnMem, ?_⟩
  simp [hasUnobservedEarlierWinningWrite_eq_true_of_mem hw hNotObs hLt]

/-- Part 2 positive soundness: unobserved earlier label winning write emits `"label:<kl>"`. -/
theorem mem_computePossiblyDivergedSlots_of_unobserved_label {ops : List Operation}
    {tid createOpId cid body kl : String} {observed : List String} {c : Operation}
    {w : SlotOp LabelWrite}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hKl : kl ∈ labelKeysForTicket ops tid)
    (hw : w ∈ (reduceLabelSlot ops tid createOpId kl).winningPath)
    (hNotObs : w.opId ∉ obsOpIds ops observed) (hLt : w.hlc < c.hlc) :
    "label:" ++ kl ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part2 hCPay hNotDismissed ?_
  unfold unobservedEarlierDivergedSlots
  simp only [List.mem_append]
  refine Or.inl (Or.inl (Or.inl (Or.inr ?_)))
  unfold unobservedLabelDivergedSlots
  refine List.mem_filterMap.mpr ⟨kl, hKl, ?_⟩
  simp [hasUnobservedEarlierWinningWrite_eq_true_of_mem hw hNotObs hLt]

/-- Part 2 positive soundness: on a non-closed ticket, unobserved earlier state write emits `"state"`. -/
theorem mem_computePossiblyDivergedSlots_of_unobserved_state_open {ops : List Operation}
    {tid createOpId cid body : String} {observed : List String} {c : Operation}
    {w : SlotOp TicketState}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hNotClosed : isClosedTicket ops tid = false)
    (hw : w ∈ (reduceStateSlot ops tid createOpId).winningPath)
    (hNotObs : w.opId ∉ obsOpIds ops observed) (hLt : w.hlc < c.hlc) :
    "state" ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part2 hCPay hNotDismissed ?_
  unfold unobservedEarlierDivergedSlots
  simp only [List.mem_append]
  refine Or.inl (Or.inl (Or.inr ?_))
  unfold unobservedStateDivergedSlots
  simp [hNotClosed, hasUnobservedEarlierWinningWrite_eq_true_of_mem hw hNotObs hLt]

/-- Part 2 positive soundness: unobserved earlier blocking write for non-deleted peer emits `"blocking:<peer>"`. -/
theorem mem_computePossiblyDivergedSlots_of_unobserved_blocking {ops : List Operation}
    {tid createOpId cid body peer : String} {observed : List String} {c : Operation}
    {ep : Endpoints} {w : SlotOp BlockingDirection}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hEp : ep ∈ blockingPairs ops) (hPeer : ep.peer tid = some peer)
    (hPeerAlive : isDeletedTicket ops peer = false)
    (hw : w ∈ (reduceBlockingSlot ops ep).winningPath)
    (hNotObs : w.opId ∉ obsOpIds ops observed) (hLt : w.hlc < c.hlc) :
    "blocking:" ++ peer ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part2 hCPay hNotDismissed ?_
  unfold unobservedEarlierDivergedSlots
  simp only [List.mem_append]
  refine Or.inl (Or.inr ?_)
  unfold unobservedBlockingDivergedSlots
  refine List.mem_filterMap.mpr ⟨ep, hEp, ?_⟩
  simp [hPeer, hPeerAlive, hasUnobservedEarlierWinningWrite_eq_true_of_mem hw hNotObs hLt]

/-- Part 2 positive soundness: unobserved earlier related-to write for non-deleted peer emits `"related_to:<peer>"`. -/
theorem mem_computePossiblyDivergedSlots_of_unobserved_related {ops : List Operation}
    {tid createOpId cid body peer : String} {observed : List String} {c : Operation}
    {ep : Endpoints} {w : SlotOp RelatedState}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hEp : ep ∈ relatedPairs ops) (hPeer : ep.peer tid = some peer)
    (hPeerAlive : isDeletedTicket ops peer = false)
    (hw : w ∈ (reduceRelatedSlot ops ep).winningPath)
    (hNotObs : w.opId ∉ obsOpIds ops observed) (hLt : w.hlc < c.hlc) :
    "related_to:" ++ peer ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part2 hCPay hNotDismissed ?_
  unfold unobservedEarlierDivergedSlots
  simp only [List.mem_append]
  refine Or.inr ?_
  unfold unobservedRelatedDivergedSlots
  refine List.mem_filterMap.mpr ⟨ep, hEp, ?_⟩
  simp [hPeer, hPeerAlive, hasUnobservedEarlierWinningWrite_eq_true_of_mem hw hNotObs hLt]

/--
Part 2 positive soundness: on a closed ticket, when `c` observes no `state_set("closed")` and
`earliestCloseHlc ops tid < c.hlc`, `"state"` is emitted (`NPB1-REDUCE-009`).
-/
theorem mem_computePossiblyDivergedSlots_of_unobserved_state_closed {ops : List Operation}
    {tid createOpId cid body : String} {observed : List String} {c : Operation}
    {closeHlc : HLC}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hClosed : isClosedTicket ops tid = true)
    (hNoClosedObs : hasClosedStateInObserved ops tid observed = false)
    (hEarliest : earliestCloseHlc ops tid = some closeHlc)
    (hLt : closeHlc < c.hlc) :
    "state" ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part2 hCPay hNotDismissed ?_
  unfold unobservedEarlierDivergedSlots
  simp only [List.mem_append]
  refine Or.inl (Or.inl (Or.inr ?_))
  unfold unobservedStateDivergedSlots
  simp [hClosed, hNoClosedObs, hEarliest, hLt]

/--
Part 1 deleted-peer asymmetry for `blocking_set` (`NPB1-REDUCE-009`): when peer `peer` is deleted,
observing an active direction (`dir ≠ .none`) flags `"blocking:<peer>"` regardless of winning-path
membership, whereas observing `dir = .none` never flags `"blocking:<peer>"`.
-/
theorem divergedSlotForObservedRef_blocking_deleted_peer {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId peer : String} {hasClosedObs : Bool}
    {ref : Operation} {ep : Endpoints} {dir : BlockingDirection}
    (hRefMem : ref ∈ ops) (hScope : ref.scope = .pair ep) (hPay : ref.payload = .blockingSet dir)
    (hPeer : ep.peer tid = some peer) (hPeerDel : isDeletedTicket ops peer = true) :
    (dir ≠ .none →
      divergedSlotForObservedRef ops tid createOpId hasClosedObs ref.opId =
        some ("blocking:" ++ peer)) ∧
    (dir = .none →
      divergedSlotForObservedRef ops tid createOpId hasClosedObs ref.opId = none) := by
  have hLook := lookupBundleOp_eq_some_of_mem hRefMem hNoConf
  constructor
  · intro hNe
    unfold divergedSlotForObservedRef
    simp [hLook, hScope, hPay, hPeer, hPeerDel, hNe]
  · intro hEq
    unfold divergedSlotForObservedRef
    simp [hLook, hScope, hPay, hPeer, hPeerDel, hEq]

/--
Part 1 deleted-peer asymmetry for `related_set` (`NPB1-REDUCE-009`): when peer `peer` is deleted,
observing `state = .present` flags `"related_to:<peer>"` regardless of winning-path membership,
whereas observing `state = .absent` never flags `"related_to:<peer>"`.
-/
theorem divergedSlotForObservedRef_related_deleted_peer {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId peer : String} {hasClosedObs : Bool}
    {ref : Operation} {ep : Endpoints} {st : RelatedState}
    (hRefMem : ref ∈ ops) (hScope : ref.scope = .pair ep) (hPay : ref.payload = .relatedSet st)
    (hPeer : ep.peer tid = some peer) (hPeerDel : isDeletedTicket ops peer = true) :
    (st = .present →
      divergedSlotForObservedRef ops tid createOpId hasClosedObs ref.opId =
        some ("related_to:" ++ peer)) ∧
    (st = .absent →
      divergedSlotForObservedRef ops tid createOpId hasClosedObs ref.opId = none) := by
  have hLook := lookupBundleOp_eq_some_of_mem hRefMem hNoConf
  constructor
  · intro hPres
    unfold divergedSlotForObservedRef
    simp [hLook, hScope, hPay, hPeer, hPeerDel, hPres]
  · intro hAbs
    unfold divergedSlotForObservedRef
    simp [hLook, hScope, hPay, hPeer, hPeerDel, hAbs]

/--
Part 1 top-level positive soundness for deleted-peer `blocking_set` (`dir ≠ .none`):
emits `"blocking:<peer>"` in `computePossiblyDivergedSlots` regardless of winning-path membership.
-/
theorem mem_computePossiblyDivergedSlots_of_observed_blocking_deleted_peer {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId cid body peer : String} {observed : List String} {c ref : Operation}
    {ep : Endpoints} {dir : BlockingDirection}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hObs : ref.opId ∈ observed) (hRefMem : ref ∈ ops)
    (hScope : ref.scope = .pair ep) (hPay : ref.payload = .blockingSet dir)
    (hPeer : ep.peer tid = some peer) (hPeerDel : isDeletedTicket ops peer = true)
    (hNe : dir ≠ .none) :
    "blocking:" ++ peer ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part1 hCPay hNotDismissed ?_
  unfold observedDivergedSlots
  exact List.mem_filterMap.mpr ⟨ref.opId, hObs,
    (divergedSlotForObservedRef_blocking_deleted_peer hNoConf hRefMem hScope hPay hPeer hPeerDel).1 hNe⟩

/--
Part 1 top-level positive soundness for deleted-peer `related_set` (`st = .present`):
emits `"related_to:<peer>"` in `computePossiblyDivergedSlots` regardless of winning-path membership.
-/
theorem mem_computePossiblyDivergedSlots_of_observed_related_deleted_peer {ops : List Operation}
    (hNoConf : NoConflictingBundleOpId ops)
    {tid createOpId cid body peer : String} {observed : List String} {c ref : Operation}
    {ep : Endpoints} {st : RelatedState}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hNotDismissed : c.opId ∉ dismissedOpIds ops)
    (hObs : ref.opId ∈ observed) (hRefMem : ref ∈ ops)
    (hScope : ref.scope = .pair ep) (hPay : ref.payload = .relatedSet st)
    (hPeer : ep.peer tid = some peer) (hPeerDel : isDeletedTicket ops peer = true)
    (hPres : st = .present) :
    "related_to:" ++ peer ∈ computePossiblyDivergedSlots ops tid createOpId c := by
  refine mem_computePossiblyDivergedSlots_of_part1 hCPay hNotDismissed ?_
  unfold observedDivergedSlots
  exact List.mem_filterMap.mpr ⟨ref.opId, hObs,
    (divergedSlotForObservedRef_related_deleted_peer hNoConf hRefMem hScope hPay hPeer hPeerDel).1 hPres⟩

/-- Part 2 (`NPB1-REDUCE-009`) never emits `"blocking:<peer>"` for a deleted peer. -/
theorem unobservedBlockingDivergedSlots_omits_deleted_peer {ops : List Operation}
    {tid peer : String} {cHlc : HLC} {obs : List String}
    (hPeerDel : isDeletedTicket ops peer = true) :
    "blocking:" ++ peer ∉ unobservedBlockingDivergedSlots ops tid cHlc obs := by
  intro hIn
  unfold unobservedBlockingDivergedSlots at hIn
  rcases List.mem_filterMap.mp hIn with ⟨ep, _, hEp⟩
  cases hPeer : ep.peer tid with
  | none => simp [hPeer] at hEp
  | some p =>
    simp only [hPeer] at hEp
    split at hEp
    · rename_i hCond
      have hEq : "blocking:" ++ p = "blocking:" ++ peer := Option.some.inj hEp
      have hpEq : p = peer := by
        have hChars := congrArg String.toList hEq
        simp only [String.toList_append, List.append_cancel_left_eq] at hChars
        exact String.ofList_toList (s := p) ▸ String.ofList_toList (s := peer) ▸
          congrArg String.ofList hChars
      subst hpEq
      simp [hPeerDel] at hCond
    · cases hEp

/-- Part 2 (`NPB1-REDUCE-009`) never emits `"related_to:<peer>"` for a deleted peer. -/
theorem unobservedRelatedDivergedSlots_omits_deleted_peer {ops : List Operation}
    {tid peer : String} {cHlc : HLC} {obs : List String}
    (hPeerDel : isDeletedTicket ops peer = true) :
    "related_to:" ++ peer ∉ unobservedRelatedDivergedSlots ops tid cHlc obs := by
  intro hIn
  unfold unobservedRelatedDivergedSlots at hIn
  rcases List.mem_filterMap.mp hIn with ⟨ep, _, hEp⟩
  cases hPeer : ep.peer tid with
  | none => simp [hPeer] at hEp
  | some p =>
    simp only [hPeer] at hEp
    split at hEp
    · rename_i hCond
      have hEq : "related_to:" ++ p = "related_to:" ++ peer := Option.some.inj hEp
      have hpEq : p = peer := by
        have hChars := congrArg String.toList hEq
        simp only [String.toList_append, List.append_cancel_left_eq] at hChars
        exact String.ofList_toList (s := p) ▸ String.ofList_toList (s := peer) ▸
          congrArg String.ofList hChars
      subst hpEq
      simp [hPeerDel] at hCond
    · cases hEp


/-! ### 4. Comment Dismissal Invariants Without Side Effects (`NPB1-REDUCE-009`) -/

/--
Any `branch_dismiss` naming `c.op_id` as `causal_parent` forces
`computePossiblyDivergedSlots ops tid createOpId c = []` (`NPB1-REDUCE-009`).
-/
theorem computePossiblyDivergedSlots_eq_nil_of_dismissed {ops : List Operation}
    {tid createOpId : String} {c d : Operation}
    (hDMem : d ∈ ops) (hDPay : d.payload = .branchDismiss)
    (hDPar : d.causalParent = some c.opId) :
    computePossiblyDivergedSlots ops tid createOpId c = [] := by
  have hDismissed : c.opId ∈ dismissedOpIds ops :=
    mem_dismissedOpIds_iff.mpr ⟨d, hDMem, hDPay, hDPar⟩
  unfold computePossiblyDivergedSlots
  cases c.payload with
  | commentAdd cid body observed =>
    simp [hDismissed]
  | _ => rfl

/-! #### Non-Interference of Adding a `branch_dismiss` (Comment-Targeting or Slot-Targeting) -/

private theorem mem_dismissedOpIds_cons_branchDismiss {ops : List Operation} {d : Operation}
    {targetId : String} (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some targetId)
    (pid : String) :
    pid ∈ dismissedOpIds (d :: ops) ↔ pid = targetId ∨ pid ∈ dismissedOpIds ops := by
  rw [mem_dismissedOpIds_iff, mem_dismissedOpIds_iff]
  constructor
  · rintro ⟨x, hxMem, hxPay, hxPar⟩
    cases hxMem with
    | head =>
      rw [hDPar] at hxPar
      exact Or.inl (Option.some.inj hxPar).symm
    | tail _ hxOps =>
      exact Or.inr ⟨x, hxOps, hxPay, hxPar⟩
  · intro h
    rcases h with rfl | ⟨x, hxOps, hxPay, hxPar⟩
    · exact ⟨d, List.Mem.head _, hDPay, hDPar⟩
    · exact ⟨x, List.Mem.tail _ hxOps, hxPay, hxPar⟩

private theorem alternatives_eq_of_dismissed_mem_iff {α : Type} (root : Option String)
    (ops : List (SlotOp α)) {d1 d2 : List String}
    (hMem : ∀ x, x ∈ d1 ↔ x ∈ d2) :
    alternatives root ops d1 = alternatives root ops d2 := by
  unfold alternatives
  refine List.filter_congr ?_
  intro s _
  simp [hMem]

private theorem reduceSlot_eq_of_dismissed_mem_iff {α : Type} (root : Option String)
    (ops : List (SlotOp α)) {d1 d2 : List String}
    (hMem : ∀ x, x ∈ d1 ↔ x ∈ d2) :
    reduceSlot root ops d1 = reduceSlot root ops d2 := by
  unfold reduceSlot
  rw [alternatives_eq_of_dismissed_mem_iff root ops hMem]

private theorem comment_opId_not_mem_slotOps {α : Type} {ops : List Operation}
    (hUniq : UniqueBundleOpIds ops) {c : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    {slotOps : List (SlotOp α)}
    (hSlotWriter : ∀ s ∈ slotOps, ∃ op ∈ ops, op.opId = s.opId ∧ op.isSlotWriter = true) :
    ∀ s ∈ slotOps, s.opId ≠ c.opId := by
  intro s hs hId
  rcases hSlotWriter s hs with ⟨op, hOpMem, hOpId, hWriter⟩
  have hOpEq : op = c := hUniq.eq_of_opId_eq hOpMem hCMem (hOpId.trans hId)
  subst hOpEq
  simp [Operation.isSlotWriter, hCPay] at hWriter

private theorem filterMap_congr {α β : Type} {f g : α → Option β} {xs : List α}
    (h : ∀ x ∈ xs, f x = g x) : xs.filterMap f = xs.filterMap g := by
  induction xs with
  | nil => rfl
  | cons x rest ih =>
    simp only [List.filterMap_cons, h x (List.Mem.head _),
      ih (fun y hy => h y (List.Mem.tail _ hy))]

private theorem reduceSlot_cons_commentDismiss_aux {α : Type} {ops : List Operation}
    (hValid : ValidOps ops) {c d : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (root : Option String) (slotOps : List (SlotOp α))
    (hSlotWriter : ∀ s ∈ slotOps, ∃ op ∈ ops, op.opId = s.opId ∧ op.isSlotWriter = true) :
    reduceSlot root slotOps (dismissedOpIds (d :: ops)) =
      reduceSlot root slotOps (dismissedOpIds ops) := by
  have hEqCons :
      reduceSlot root slotOps (dismissedOpIds (d :: ops)) =
        reduceSlot root slotOps (c.opId :: dismissedOpIds ops) :=
    reduceSlot_eq_of_dismissed_mem_iff root slotOps fun pid => by
      rw [mem_dismissedOpIds_cons_branchDismiss hDPay hDPar, List.mem_cons]
  rw [hEqCons]
  unfold reduceSlot
  congr 1
  refine alternatives_dismiss_non_losingEnd_noop root slotOps (dismissedOpIds ops) c.opId ?_
  intro s hsLosing hSId
  have hsMem : s ∈ slotOps := by
    unfold losingEnds at hsLosing
    exact (mem_sortByStamp s _).mp hsLosing |> (List.mem_filter.mp · |>.1)
  exact comment_opId_not_mem_slotOps hValid.uniqueOpId hCMem hCPay hSlotWriter s hsMem hSId

private theorem fieldSlotOps_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) (fn : FieldName) :
    fieldSlotOps (d :: ops) tid fn = fieldSlotOps ops tid fn := by
  unfold fieldSlotOps
  simp [hDPay]

private theorem stateSlotOps_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    stateSlotOps (d :: ops) tid = stateSlotOps ops tid := by
  unfold stateSlotOps
  simp [hDPay]

private theorem labelSlotOps_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid kl : String) :
    labelSlotOps (d :: ops) tid kl = labelSlotOps ops tid kl := by
  unfold labelSlotOps
  simp [hDPay]

private theorem blockingSlotOps_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (ep : Endpoints) :
    blockingSlotOps (d :: ops) ep = blockingSlotOps ops ep := by
  unfold blockingSlotOps
  simp [hDPay]

private theorem relatedSlotOps_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (ep : Endpoints) :
    relatedSlotOps (d :: ops) ep = relatedSlotOps ops ep := by
  unfold relatedSlotOps
  simp [hDPay]

private theorem isDeletedTicket_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    isDeletedTicket (d :: ops) tid = isDeletedTicket ops tid := by
  unfold isDeletedTicket
  simp [Operation.isTicketDeleteFor, hDPay]

private theorem closeOpsFor_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    closeOpsFor (d :: ops) tid = closeOpsFor ops tid := by
  unfold closeOpsFor
  simp [Operation.isStateCloseFor, hDPay]

private theorem earliestCloseOp_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    earliestCloseOp (d :: ops) tid = earliestCloseOp ops tid := by
  unfold earliestCloseOp
  rw [closeOpsFor_cons_branchDismiss hDPay]

private theorem earliestCloseHlc_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    earliestCloseHlc (d :: ops) tid = earliestCloseHlc ops tid := by
  unfold earliestCloseHlc
  rw [earliestCloseOp_cons_branchDismiss hDPay]

private theorem isClosedTicket_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    isClosedTicket (d :: ops) tid = isClosedTicket ops tid := by
  unfold isClosedTicket
  rw [earliestCloseOp_cons_branchDismiss hDPay]

private theorem isEndpointDeleted_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (ep : Endpoints) :
    isEndpointDeleted (d :: ops) ep = isEndpointDeleted ops ep := by
  unfold isEndpointDeleted
  rw [isDeletedTicket_cons_branchDismiss hDPay, isDeletedTicket_cons_branchDismiss hDPay]

private theorem findTicketCreate_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    findTicketCreate (d :: ops) tid = findTicketCreate ops tid := by
  unfold findTicketCreate
  simp [Operation.isTicketCreateFor, hDPay]

private theorem labelKeysForTicket_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    labelKeysForTicket (d :: ops) tid = labelKeysForTicket ops tid := by
  unfold labelKeysForTicket
  simp [hDPay]

private theorem blockingPairs_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) :
    blockingPairs (d :: ops) = blockingPairs ops := by
  unfold blockingPairs
  simp [hDPay]

private theorem relatedPairs_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) :
    relatedPairs (d :: ops) = relatedPairs ops := by
  unfold relatedPairs
  simp [hDPay]

private theorem commentIdsForTicket_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid : String) :
    commentIdsForTicket (d :: ops) tid = commentIdsForTicket ops tid := by
  unfold commentIdsForTicket
  simp [hDPay]

private theorem winningCommentOp_cons_branchDismiss {ops : List Operation} {d : Operation}
    (hDPay : d.payload = .branchDismiss) (tid cid : String) :
    winningCommentOp (d :: ops) tid cid = winningCommentOp ops tid cid := by
  unfold winningCommentOp commentOpsForId
  simp [hDPay]

/-- Dismissing a comment does not alter any scalar field slot outcome (`NPB1-REDUCE-009`). -/
theorem reduceFieldSlot_cons_commentDismiss {ops : List Operation} (hValid : ValidOps ops)
    {c d : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (t tcId : String) (fn : FieldName) :
    reduceFieldSlot (d :: ops) t tcId fn = reduceFieldSlot ops t tcId fn := by
  unfold reduceFieldSlot
  rw [fieldSlotOps_cons_branchDismiss hDPay]
  refine reduceSlot_cons_commentDismiss_aux hValid hCMem hCPay hDPay hDPar (some tcId) _ ?_
  intro s hs
  rcases (mem_fieldSlotOps_iff).mp hs with ⟨op, hOpMem, _, hPay, _, hStamp, _⟩
  exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, by simp [Operation.isSlotWriter, hPay]⟩

/-- Dismissing a comment does not alter any lifecycle state slot outcome (`NPB1-REDUCE-009`). -/
theorem reduceStateSlot_cons_commentDismiss {ops : List Operation} (hValid : ValidOps ops)
    {c d : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (t tcId : String) :
    reduceStateSlot (d :: ops) t tcId = reduceStateSlot ops t tcId := by
  unfold reduceStateSlot
  rw [stateSlotOps_cons_branchDismiss hDPay, isClosedTicket_cons_branchDismiss hDPay]
  have hRaw :
      reduceSlot (some tcId) (stateSlotOps ops t) (dismissedOpIds (d :: ops)) =
        reduceSlot (some tcId) (stateSlotOps ops t) (dismissedOpIds ops) := by
    refine reduceSlot_cons_commentDismiss_aux hValid hCMem hCPay hDPay hDPar (some tcId) _ ?_
    intro s hs
    rcases (mem_stateSlotOps_iff).mp hs with ⟨op, hOpMem, _, hPay, hStamp, _⟩
    exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, by simp [Operation.isSlotWriter, hPay]⟩
  rw [hRaw]

/-- Dismissing a comment does not alter any label slot outcome (`NPB1-REDUCE-009`). -/
theorem reduceLabelSlot_cons_commentDismiss {ops : List Operation} (hValid : ValidOps ops)
    {c d : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (t tcId kl : String) :
    reduceLabelSlot (d :: ops) t tcId kl = reduceLabelSlot ops t tcId kl := by
  unfold reduceLabelSlot
  rw [labelSlotOps_cons_branchDismiss hDPay]
  refine reduceSlot_cons_commentDismiss_aux hValid hCMem hCPay hDPay hDPar (some tcId) _ ?_
  intro s hs
  rcases (mem_labelSlotOps_iff).mp hs with
    ⟨op, hOpMem, _, hStamp, _, ⟨k, v, hPay, _, _⟩ | ⟨k, hPay, _, _⟩⟩
  · exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, by simp [Operation.isSlotWriter, hPay]⟩
  · exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, by simp [Operation.isSlotWriter, hPay]⟩

/-- Dismissing a comment does not alter any blocking relationship slot outcome (`NPB1-REDUCE-009`). -/
theorem reduceBlockingSlot_cons_commentDismiss {ops : List Operation} (hValid : ValidOps ops)
    {c d : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (ep : Endpoints) :
    reduceBlockingSlot (d :: ops) ep = reduceBlockingSlot ops ep := by
  unfold reduceBlockingSlot
  rw [blockingSlotOps_cons_branchDismiss hDPay, isEndpointDeleted_cons_branchDismiss hDPay]
  have hRaw :
      reduceSlot none (blockingSlotOps ops ep) (dismissedOpIds (d :: ops)) =
        reduceSlot none (blockingSlotOps ops ep) (dismissedOpIds ops) := by
    refine reduceSlot_cons_commentDismiss_aux hValid hCMem hCPay hDPay hDPar none _ ?_
    intro s hs
    rcases (mem_blockingSlotOps_iff).mp hs with ⟨op, hOpMem, _, hPay, hStamp, _⟩
    exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, by simp [Operation.isSlotWriter, hPay]⟩
  rw [hRaw]

/-- Dismissing a comment does not alter any related-to relationship slot outcome (`NPB1-REDUCE-009`). -/
theorem reduceRelatedSlot_cons_commentDismiss {ops : List Operation} (hValid : ValidOps ops)
    {c d : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (ep : Endpoints) :
    reduceRelatedSlot (d :: ops) ep = reduceRelatedSlot ops ep := by
  unfold reduceRelatedSlot
  rw [relatedSlotOps_cons_branchDismiss hDPay, isEndpointDeleted_cons_branchDismiss hDPay]
  have hRaw :
      reduceSlot none (relatedSlotOps ops ep) (dismissedOpIds (d :: ops)) =
        reduceSlot none (relatedSlotOps ops ep) (dismissedOpIds ops) := by
    refine reduceSlot_cons_commentDismiss_aux hValid hCMem hCPay hDPay hDPar none _ ?_
    intro s hs
    rcases (mem_relatedSlotOps_iff).mp hs with ⟨op, hOpMem, _, hPay, hStamp, _⟩
    exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, by simp [Operation.isSlotWriter, hPay]⟩
  rw [hRaw]

private theorem lookupBundleOp_cons_of_fresh {ops : List Operation} {d : Operation}
    (hFresh : ∀ op ∈ ops, op.opId ≠ d.opId) {id : String}
    (hExists : ∃ op ∈ ops, op.opId = id) :
    lookupBundleOp (d :: ops) id = lookupBundleOp ops id := by
  rcases hExists with ⟨op, hOpMem, hOpId⟩
  have hNe : d.opId ≠ id := by
    intro hEq
    exact hFresh op hOpMem (hOpId.trans hEq.symm)
  rw [lookupBundleOp]
  simp [hNe]

private theorem bundleAncestorChainFrom_cons_fresh_aux {ops : List Operation}
    (hValid : ValidOps ops) {d : Operation} (hFresh : ∀ op ∈ ops, op.opId ≠ d.opId) :
    ∀ n (cur : Operation), (bundleStrictlyBefore ops cur.hlc).length ≤ n → cur ∈ ops →
      bundleAncestorChainFrom (d :: ops) cur = bundleAncestorChainFrom ops cur := by
  intro n
  induction n with
  | zero =>
    intro cur hLen hCur
    rw [bundleAncestorChainFrom.eq_1, bundleAncestorChainFrom.eq_1]
    cases hPar : cur.causalParent with
    | none => rfl
    | some pid =>
      rcases hValid.parentExists cur hCur pid hPar with ⟨p, hpMem, hpId⟩
      have hParP : cur.causalParent = some p.opId := by rw [hPar, hpId]
      have hLt : p.hlc < cur.hlc := hValid.hlcParentMono cur hCur p hpMem hParP
      have hPos : 0 < (bundleStrictlyBefore ops cur.hlc).length :=
        List.length_pos_of_mem (a := p)
          (List.mem_filter.mpr ⟨hpMem, decide_eq_true hLt⟩)
      exact absurd (Nat.lt_of_lt_of_le hPos hLen) (Nat.lt_irrefl 0)
  | succ n ih =>
    intro cur hLen hCur
    rw [bundleAncestorChainFrom.eq_1, bundleAncestorChainFrom.eq_1]
    congr 1
    cases hPar : cur.causalParent with
    | none => rfl
    | some pid =>
      dsimp only
      rcases hValid.parentExists cur hCur pid hPar with ⟨p, hpMem, hpId⟩
      have hParP : cur.causalParent = some p.opId := by rw [hPar, hpId]
      have hLookCons := lookupBundleOp_cons_of_fresh hFresh ⟨p, hpMem, hpId⟩
      have hLookOps : lookupBundleOp ops pid = some p := by
        rw [← hpId]
        exact lookupBundleOp_eq_some_of_mem hpMem hValid.uniqueOpId.noConflicting
      rw [hLookCons, hLookOps]
      have hLt : p.hlc < cur.hlc := hValid.hlcParentMono cur hCur p hpMem hParP
      simp only [hLt, ↓reduceDIte]
      have hCardLt := bundleStrictlyBefore_length_lt hpMem hLt
      exact ih p (Nat.le_of_lt_succ (Nat.lt_of_lt_of_le hCardLt hLen)) hpMem

private theorem obsOpIds_cons_fresh {ops : List Operation} (hValid : ValidOps ops)
    {d : Operation} (hFresh : ∀ op ∈ ops, op.opId ≠ d.opId)
    {observed : List String} (hReach : ∀ rid ∈ observed, ∃ ref ∈ ops, ref.opId = rid) :
    obsOpIds (d :: ops) observed = obsOpIds ops observed := by
  unfold obsOpIds
  congr 1
  induction observed with
  | nil => rfl
  | cons rid rest ih =>
    simp only [List.flatMap_cons]
    have hRest := ih (fun r hr => hReach r (List.Mem.tail _ hr))
    rw [hRest]
    rcases hReach rid (List.Mem.head _) with ⟨ref, hRefMem, hRefId⟩
    have hLookCons := lookupBundleOp_cons_of_fresh hFresh ⟨ref, hRefMem, hRefId⟩
    have hLookOps : lookupBundleOp ops rid = some ref := by
      rw [← hRefId]
      exact lookupBundleOp_eq_some_of_mem hRefMem hValid.uniqueOpId.noConflicting
    rw [hLookCons, hLookOps]
    dsimp only
    rw [bundleAncestorChainFrom_cons_fresh_aux hValid hFresh
      (bundleStrictlyBefore ops ref.hlc).length ref (Nat.le_refl _) hRefMem]

private theorem reduceFieldSlot_winningPath_cons_branchDismiss {ops : List Operation}
    {d : Operation} (hDPay : d.payload = .branchDismiss) (t tcId : String) (fn : FieldName) :
    (reduceFieldSlot (d :: ops) t tcId fn).winningPath =
      (reduceFieldSlot ops t tcId fn).winningPath := by
  unfold reduceFieldSlot
  rw [fieldSlotOps_cons_branchDismiss hDPay]
  exact (reduceSlot_dismiss_non_interference (some tcId) (fieldSlotOps ops t fn)
    (dismissedOpIds (d :: ops)) (dismissedOpIds ops)).1

private theorem reduceStateSlot_winningPath_cons_branchDismiss {ops : List Operation}
    {d : Operation} (hDPay : d.payload = .branchDismiss) (t tcId : String) :
    (reduceStateSlot (d :: ops) t tcId).winningPath =
      (reduceStateSlot ops t tcId).winningPath := by
  unfold reduceStateSlot
  rw [stateSlotOps_cons_branchDismiss hDPay, isClosedTicket_cons_branchDismiss hDPay]
  split <;>
    exact (reduceSlot_dismiss_non_interference (some tcId) (stateSlotOps ops t)
      (dismissedOpIds (d :: ops)) (dismissedOpIds ops)).1

private theorem reduceLabelSlot_winningPath_cons_branchDismiss {ops : List Operation}
    {d : Operation} (hDPay : d.payload = .branchDismiss) (t tcId kl : String) :
    (reduceLabelSlot (d :: ops) t tcId kl).winningPath =
      (reduceLabelSlot ops t tcId kl).winningPath := by
  unfold reduceLabelSlot
  rw [labelSlotOps_cons_branchDismiss hDPay]
  exact (reduceSlot_dismiss_non_interference (some tcId) (labelSlotOps ops t kl)
    (dismissedOpIds (d :: ops)) (dismissedOpIds ops)).1

private theorem reduceBlockingSlot_winningPath_cons_branchDismiss {ops : List Operation}
    {d : Operation} (hDPay : d.payload = .branchDismiss) (ep : Endpoints) :
    (reduceBlockingSlot (d :: ops) ep).winningPath =
      (reduceBlockingSlot ops ep).winningPath := by
  unfold reduceBlockingSlot
  rw [blockingSlotOps_cons_branchDismiss hDPay, isEndpointDeleted_cons_branchDismiss hDPay]
  split <;>
    exact (reduceSlot_dismiss_non_interference none (blockingSlotOps ops ep)
      (dismissedOpIds (d :: ops)) (dismissedOpIds ops)).1

private theorem reduceRelatedSlot_winningPath_cons_branchDismiss {ops : List Operation}
    {d : Operation} (hDPay : d.payload = .branchDismiss) (ep : Endpoints) :
    (reduceRelatedSlot (d :: ops) ep).winningPath =
      (reduceRelatedSlot ops ep).winningPath := by
  unfold reduceRelatedSlot
  rw [relatedSlotOps_cons_branchDismiss hDPay, isEndpointDeleted_cons_branchDismiss hDPay]
  split <;>
    exact (reduceSlot_dismiss_non_interference none (relatedSlotOps ops ep)
      (dismissedOpIds (d :: ops)) (dismissedOpIds ops)).1

/--
Adding any fresh `branch_dismiss` `d` (targeting either a slot-writing operation or another comment,
i.e., `d.causalParent ≠ some c'.opId`) does not change `computePossiblyDivergedSlots` for any
valid comment `c'` in `ops` (`NPB1-REDUCE-008` item 4, `NPB1-REDUCE-009`).
-/
theorem computePossiblyDivergedSlots_cons_branchDismiss_other
    {ops : List Operation} (hValid : ValidOps ops)
    {d c' : Operation} {cid' body' t tcId : String} {obs' : List String}
    (hDPay : d.payload = .branchDismiss) (hDParNe : d.causalParent ≠ some c'.opId)
    (hFresh : ∀ op ∈ ops, op.opId ≠ d.opId)
    (hC'Mem : c' ∈ ops) (hC'Scope : c'.scope = .ticket t)
    (hC'Pay : c'.payload = .commentAdd cid' body' obs') :
    computePossiblyDivergedSlots (d :: ops) t tcId c' =
      computePossiblyDivergedSlots ops t tcId c' := by
  have hReach : ∀ rid ∈ obs', ∃ ref ∈ ops, ref.opId = rid := by
    intro rid hRid
    rcases hValid.commentObservedReachable c' hC'Mem t cid' body' obs' hC'Scope hC'Pay rid hRid with
      ⟨ref, hRefMem, hRefId, _, _⟩
    exact ⟨ref, hRefMem, hRefId⟩
  have hDismIff : c'.opId ∈ dismissedOpIds (d :: ops) ↔ c'.opId ∈ dismissedOpIds ops := by
    rw [mem_dismissedOpIds_iff, mem_dismissedOpIds_iff]
    constructor
    · rintro ⟨x, hxMem, hxPay, hxPar⟩
      cases hxMem with
      | head => exact absurd hxPar hDParNe
      | tail _ hxOps => exact ⟨x, hxOps, hxPay, hxPar⟩
    · rintro ⟨x, hxOps, hxPay, hxPar⟩
      exact ⟨x, List.Mem.tail _ hxOps, hxPay, hxPar⟩
  unfold computePossiblyDivergedSlots
  rw [hC'Pay]
  dsimp only
  by_cases hD : c'.opId ∈ dismissedOpIds ops
  · have hD' : c'.opId ∈ dismissedOpIds (d :: ops) := hDismIff.mpr hD
    simp [hD, hD']
  · have hD' : c'.opId ∉ dismissedOpIds (d :: ops) := fun h => hD (hDismIff.mp h)
    simp only [hD, hD', ↓reduceIte]
    unfold rawPossiblyDivergedSlots
    dsimp only
    rw [obsOpIds_cons_fresh hValid hFresh hReach]
    have hHasClosed :
        hasClosedStateInObserved (d :: ops) t obs' = hasClosedStateInObserved ops t obs' := by
      unfold hasClosedStateInObserved
      have aux : ∀ xs : List String, (∀ rid ∈ xs, ∃ ref ∈ ops, ref.opId = rid) →
          xs.any (fun rid => match lookupBundleOp (d :: ops) rid with
            | some ref => ref.isStateCloseFor t
            | none => false) =
          xs.any (fun rid => match lookupBundleOp ops rid with
            | some ref => ref.isStateCloseFor t
            | none => false) := by
        intro xs hR
        induction xs with
        | nil => rfl
        | cons rid rest ih =>
          simp only [List.any_cons, ih (fun r hr => hR r (List.Mem.tail _ hr))]
          rw [lookupBundleOp_cons_of_fresh hFresh (hR rid (List.Mem.head _))]
      exact aux obs' hReach
    have hPart1 :
        observedDivergedSlots (d :: ops) t tcId obs' = observedDivergedSlots ops t tcId obs' := by
      unfold observedDivergedSlots
      rw [hHasClosed]
      refine filterMap_congr ?_
      intro rid hRid
      unfold divergedSlotForObservedRef
      rw [lookupBundleOp_cons_of_fresh hFresh (hReach rid hRid)]
      cases lookupBundleOp ops rid with
      | none => rfl
      | some ref =>
        dsimp only
        cases ref.scope <;> cases ref.payload <;> try rfl
        · next t' upd =>
          simp only [opIdOnWinningPath,
            reduceFieldSlot_winningPath_cons_branchDismiss hDPay t tcId upd.field]
          rfl
        · next t' st =>
          simp only [opIdOnWinningPath,
            isClosedTicket_cons_branchDismiss hDPay t,
            reduceStateSlot_winningPath_cons_branchDismiss hDPay t tcId]
          rfl
        · next t' k _ =>
          simp only [opIdOnWinningPath,
            reduceLabelSlot_winningPath_cons_branchDismiss hDPay t tcId (asciiLower k)]
          rfl
        · next t' k =>
          simp only [opIdOnWinningPath,
            reduceLabelSlot_winningPath_cons_branchDismiss hDPay t tcId (asciiLower k)]
          rfl
        · next ep dir =>
          dsimp only
          cases ep.peer t with
          | none => rfl
          | some peer =>
            simp only [opIdOnWinningPath,
              isDeletedTicket_cons_branchDismiss hDPay peer,
              reduceBlockingSlot_winningPath_cons_branchDismiss hDPay ep]
            rfl
        · next ep st =>
          dsimp only
          cases ep.peer t with
          | none => rfl
          | some peer =>
            simp only [opIdOnWinningPath,
              isDeletedTicket_cons_branchDismiss hDPay peer,
              reduceRelatedSlot_winningPath_cons_branchDismiss hDPay ep]
            rfl
    have hPart2 :
        unobservedEarlierDivergedSlots (d :: ops) t tcId c'.hlc obs' (obsOpIds ops obs') =
          unobservedEarlierDivergedSlots ops t tcId c'.hlc obs' (obsOpIds ops obs') := by
      unfold unobservedEarlierDivergedSlots
      have hF :
          unobservedFieldDivergedSlots (d :: ops) t tcId c'.hlc (obsOpIds ops obs') =
            unobservedFieldDivergedSlots ops t tcId c'.hlc (obsOpIds ops obs') := by
        unfold unobservedFieldDivergedSlots hasUnobservedEarlierWinningWrite
        refine filterMap_congr ?_
        intro fn _
        rw [reduceFieldSlot_winningPath_cons_branchDismiss hDPay t tcId fn]
      have hL :
          unobservedLabelDivergedSlots (d :: ops) t tcId c'.hlc (obsOpIds ops obs') =
            unobservedLabelDivergedSlots ops t tcId c'.hlc (obsOpIds ops obs') := by
        unfold unobservedLabelDivergedSlots hasUnobservedEarlierWinningWrite
        rw [labelKeysForTicket_cons_branchDismiss hDPay t]
        refine filterMap_congr ?_
        intro kl _
        rw [reduceLabelSlot_winningPath_cons_branchDismiss hDPay t tcId kl]
      have hS :
          unobservedStateDivergedSlots (d :: ops) t tcId c'.hlc obs' (obsOpIds ops obs') =
            unobservedStateDivergedSlots ops t tcId c'.hlc obs' (obsOpIds ops obs') := by
        unfold unobservedStateDivergedSlots hasUnobservedEarlierWinningWrite
        rw [isClosedTicket_cons_branchDismiss hDPay t, hHasClosed,
          earliestCloseHlc_cons_branchDismiss hDPay t,
          reduceStateSlot_winningPath_cons_branchDismiss hDPay t tcId]
      have hB :
          unobservedBlockingDivergedSlots (d :: ops) t c'.hlc (obsOpIds ops obs') =
            unobservedBlockingDivergedSlots ops t c'.hlc (obsOpIds ops obs') := by
        unfold unobservedBlockingDivergedSlots hasUnobservedEarlierWinningWrite
        rw [blockingPairs_cons_branchDismiss hDPay]
        refine filterMap_congr ?_
        intro ep _
        cases ep.peer t with
        | none => rfl
        | some peer =>
          dsimp only
          rw [isDeletedTicket_cons_branchDismiss hDPay peer,
            reduceBlockingSlot_winningPath_cons_branchDismiss hDPay ep]
      have hR :
          unobservedRelatedDivergedSlots (d :: ops) t c'.hlc (obsOpIds ops obs') =
            unobservedRelatedDivergedSlots ops t c'.hlc (obsOpIds ops obs') := by
        unfold unobservedRelatedDivergedSlots hasUnobservedEarlierWinningWrite
        rw [relatedPairs_cons_branchDismiss hDPay]
        refine filterMap_congr ?_
        intro ep _
        cases ep.peer t with
        | none => rfl
        | some peer =>
          dsimp only
          rw [isDeletedTicket_cons_branchDismiss hDPay peer,
            reduceRelatedSlot_winningPath_cons_branchDismiss hDPay ep]
      rw [hF, hL, hS, hB, hR]
    rw [hPart1, hPart2]

/--
Adding a fresh `branch_dismiss` targeting comment `c.opId` does not change
`computePossiblyDivergedSlots` for any other valid comment `c'` in `ops` (`NPB1-REDUCE-009`).
-/
theorem computePossiblyDivergedSlots_cons_commentDismiss_other
    {ops : List Operation} (hValid : ValidOps ops)
    {c d c' : Operation} {cid body cid' body' t tcId : String} {obs obs' : List String}
    (_hCMem : c ∈ ops) (_hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (hFresh : ∀ op ∈ ops, op.opId ≠ d.opId)
    (hC'Mem : c' ∈ ops) (hC'Scope : c'.scope = .ticket t)
    (hC'Pay : c'.payload = .commentAdd cid' body' obs')
    (hNe : c'.opId ≠ c.opId) :
    computePossiblyDivergedSlots (d :: ops) t tcId c' =
      computePossiblyDivergedSlots ops t tcId c' :=
  computePossiblyDivergedSlots_cons_branchDismiss_other hValid hDPay
    (fun hEq => hNe (Option.some.inj (hDPar.symm.trans hEq)).symm)
    hFresh hC'Mem hC'Scope hC'Pay

/--
Comment-list preservation under `branch_dismiss` (`NPB1-REDUCE-009`):
adding a fresh `branch_dismiss` targeting `c.opId` clears `possiblyDivergedSlots` to `[]` on
`c`'s `ReducedComment` while preserving the exact list length, comment order, visibility, metadata,
and every other comment's `possiblyDivergedSlots`.
-/
theorem reduceCommentsForTicket_cons_commentDismiss
    {ops : List Operation} (hValid : ValidOps ops)
    {c d : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (hFresh : ∀ op ∈ ops, op.opId ≠ d.opId)
    (t tcId : String) :
    reduceCommentsForTicket (d :: ops) t tcId =
      (reduceCommentsForTicket ops t tcId).map fun rc =>
        if rc.opId = c.opId then { rc with possiblyDivergedSlots := [] } else rc := by
  let clearFn : ReducedComment → ReducedComment := fun rc =>
    if rc.opId = c.opId then { rc with possiblyDivergedSlots := [] } else rc
  have hCreated : ∀ r, (clearFn r).createdAtMs = r.createdAtMs := by
    intro r; dsimp [clearFn]; split <;> rfl
  have hStamp : ∀ r, (clearFn r).stamp = r.stamp := by
    intro r; dsimp [clearFn]; split <;> rfl
  unfold reduceCommentsForTicket
  rw [← sortCommentsByOrder_map_of_preserves_order clearFn hCreated hStamp]
  congr 1
  rw [commentIdsForTicket_cons_branchDismiss hDPay t]
  have aux : ∀ cids : List String,
      (cids.filterMap fun cid' =>
        (winningCommentOp (d :: ops) t cid').bind (toReducedComment (d :: ops) t tcId)) =
      ((cids.filterMap fun cid' =>
        (winningCommentOp ops t cid').bind (toReducedComment ops t tcId)).map clearFn) := by
    intro cids
    induction cids with
    | nil => rfl
    | cons cid' rest ih =>
      simp only [List.filterMap_cons, winningCommentOp_cons_branchDismiss hDPay t cid']
      cases hWin : winningCommentOp ops t cid' with
      | none => exact ih
      | some w =>
        have hWIn := List.mem_filter.mp (minOpByStamp_mem hWin)
        have hWMem : w ∈ ops := hWIn.1
        have hWFilt := hWIn.2
        cases hWScope : w.scope <;> cases hWPay : w.payload <;>
          simp [hWScope, hWPay] at hWFilt
        next wt wcid wbody wobs =>
        rcases hWFilt with ⟨rfl, rfl⟩
        simp only [Option.bind_some, toReducedComment, hWPay, List.map_cons]
        rw [ih]
        congr 1
        dsimp only [clearFn]
        by_cases hEq : w.opId = c.opId
        · have hOpEq : w = c := hValid.uniqueOpId.eq_of_opId_eq hWMem hCMem hEq
          have hDism : computePossiblyDivergedSlots (d :: ops) wt tcId w = [] := by
            rw [hOpEq]
            exact computePossiblyDivergedSlots_eq_nil_of_dismissed (List.Mem.head _) hDPay hDPar
          simp [hEq, hDism]
        · have hOther :=
            computePossiblyDivergedSlots_cons_commentDismiss_other (t := wt) (tcId := tcId)
              hValid hCMem hCPay hDPay hDPar hFresh hWMem hWScope hWPay hEq
          simp [hEq, hOther]
  exact aux (commentIdsForTicket ops t)

/--
Full ticket-level non-interference of comment `branch_dismiss` (`NPB1-REDUCE-009`):
adding a fresh `branch_dismiss` targeting `c.opId` preserves ticket existence and changes NO
materialized field, state, label, relationship, or slot outcome on any ticket `t`; the ONLY
comment change is clearing `c`'s `possiblyDivergedSlots` to `[]` without hiding or reordering
any comment.
-/
theorem reduceTicket_cons_commentDismiss {ops : List Operation} (hValid : ValidOps ops)
    {c d : Operation} {cid body : String} {obs : List String}
    (hCMem : c ∈ ops) (hCPay : c.payload = .commentAdd cid body obs)
    (hDPay : d.payload = .branchDismiss) (hDPar : d.causalParent = some c.opId)
    (hFresh : ∀ op ∈ ops, op.opId ≠ d.opId)
    (t : String) {mt : MaterializedTicket}
    (hBefore : reduceTicket ops t = some mt) :
    ∃ mt', reduceTicket (d :: ops) t = some mt' ∧
      mt'.ticketId = mt.ticketId ∧
      mt'.createOpId = mt.createOpId ∧
      mt'.author = mt.author ∧
      mt'.createdAtMs = mt.createdAtMs ∧
      mt'.title = mt.title ∧
      mt'.description = mt.description ∧
      mt'.acceptanceCriteria = mt.acceptanceCriteria ∧
      mt'.priority = mt.priority ∧
      mt'.state = mt.state ∧
      mt'.parent = mt.parent ∧
      mt'.labels = mt.labels ∧
      mt'.blockedBy = mt.blockedBy ∧
      mt'.blocks = mt.blocks ∧
      mt'.relatedTo = mt.relatedTo ∧
      mt'.fieldSlots = mt.fieldSlots ∧
      mt'.stateSlot = mt.stateSlot ∧
      mt'.labelSlots = mt.labelSlots ∧
      mt'.comments =
        mt.comments.map (fun rc =>
          if rc.opId = c.opId then { rc with possiblyDivergedSlots := [] } else rc) := by
  have hBlockSet :
      blockingRelationshipSet (d :: ops) = blockingRelationshipSet ops := by
    unfold blockingRelationshipSet
    rw [blockingPairs_cons_branchDismiss hDPay]
    congr 1
    refine filterMap_congr ?_
    intro ep _
    unfold blockingEdgeForPair
    rw [reduceBlockingSlot_cons_commentDismiss hValid hCMem hCPay hDPay hDPar ep]
  have hRelSet :
      relatedRelationshipSet (d :: ops) = relatedRelationshipSet ops := by
    unfold relatedRelationshipSet
    rw [relatedPairs_cons_branchDismiss hDPay]
    congr 1
    refine filterMap_congr ?_
    intro ep _
    unfold relatedEdgeForPair
    rw [reduceRelatedSlot_cons_commentDismiss hValid hCMem hCPay hDPay hDPar ep]
  have hActBlk : activeBlockedBy (d :: ops) = activeBlockedBy ops := by
    unfold activeBlockedBy
    rw [hBlockSet]
    refine List.filter_congr ?_
    intro p _
    rw [isDeletedTicket_cons_branchDismiss hDPay, isDeletedTicket_cons_branchDismiss hDPay]
  have hActRel : activeRelated (d :: ops) = activeRelated ops := by
    unfold activeRelated
    rw [hRelSet]
    refine List.filter_congr ?_
    intro ep _
    rw [isEndpointDeleted_cons_branchDismiss hDPay]
  unfold reduceTicket at hBefore ⊢
  rw [isDeletedTicket_cons_branchDismiss hDPay, findTicketCreate_cons_branchDismiss hDPay]
  split at hBefore
  · cases hBefore
  · rename_i hNotDel
    simp only [hNotDel]
    cases hFind : findTicketCreate ops t with
    | none => simp [hFind] at hBefore
    | some tc =>
      simp only [hFind] at hBefore ⊢
      cases hTcPay : tc.payload <;> simp [hTcPay] at hBefore ⊢
      next initTitle initDesc initAc initPrio initState initParent =>
      subst hBefore
      have hField : ∀ fn,
          reduceFieldSlot (d :: ops) t tc.opId fn = reduceFieldSlot ops t tc.opId fn :=
        reduceFieldSlot_cons_commentDismiss hValid hCMem hCPay hDPay hDPar t tc.opId
      have hStateSlot :=
        reduceStateSlot_cons_commentDismiss hValid hCMem hCPay hDPay hDPar t tc.opId
      have hLabelSlot : ∀ kl,
          reduceLabelSlot (d :: ops) t tc.opId kl = reduceLabelSlot ops t tc.opId kl :=
        reduceLabelSlot_cons_commentDismiss hValid hCMem hCPay hDPay hDPar t tc.opId
      refine ⟨rfl, rfl, rfl, rfl, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_⟩
      · unfold reduceTitle; rw [hField .title]
      · unfold reduceDescription; rw [hField .description]
      · unfold reduceAcceptanceCriteria; rw [hField .acceptanceCriteria]
      · unfold reducePriority; rw [hField .priority]
      · unfold reduceTicketState; rw [isClosedTicket_cons_branchDismiss hDPay, hStateSlot]
      · unfold reduceParent; rw [hField .parent]
      · unfold reduceLabelsForTicket
        rw [labelKeysForTicket_cons_branchDismiss hDPay]
        refine filterMap_congr ?_
        intro kl _
        unfold reduceLabelForKey
        rw [hLabelSlot kl]
      · unfold ticketBlockedBy; rw [hActBlk]
      · unfold ticketBlocks; rw [hActBlk]
      · unfold ticketRelatedTo; rw [hActRel]
      · simp [hField .title, hField .description, hField .acceptanceCriteria,
          hField .priority, hField .parent]
      · exact hStateSlot
      · unfold reduceLabelSlotsForTicket
        rw [labelKeysForTicket_cons_branchDismiss hDPay]
        refine List.map_congr_left ?_
        intro kl _
        rw [hLabelSlot kl]
      · exact reduceCommentsForTicket_cons_commentDismiss hValid hCMem hCPay hDPay hDPar hFresh t tc.opId


/-! ### 5. Clean-History Non-False-Positive Invariants (`NPB1-REDUCE-009`) -/

/--
Part 1 clean-context precondition: every `rid ∈ observed` that resolves in `ops` remains on its
slot's active winning path (and is not terminated by ticket closure or peer deletion).
-/
def CleanObservedContext (ops : List Operation) (tid createOpId : String)
    (observed : List String) : Prop :=
  ∀ rid ∈ observed, ∀ ref ∈ ops, ref.opId = rid →
    match ref.scope, ref.payload with
    | .ticket t, .fieldUpdate upd =>
      t = tid → opIdOnWinningPath (reduceFieldSlot ops tid createOpId upd.field) ref.opId = true
    | .ticket t, .labelSet k _ =>
      t = tid → opIdOnWinningPath (reduceLabelSlot ops tid createOpId (asciiLower k)) ref.opId = true
    | .ticket t, .labelRemove k =>
      t = tid → opIdOnWinningPath (reduceLabelSlot ops tid createOpId (asciiLower k)) ref.opId = true
    | .ticket t, .stateSet st =>
      t = tid → st ≠ .closed →
        (isClosedTicket ops tid = false ∨ hasClosedStateInObserved ops tid observed = true) ∧
          opIdOnWinningPath (reduceStateSlot ops tid createOpId) ref.opId = true
    | .pair ep, .blockingSet dir =>
      ∀ peer, ep.peer tid = some peer →
        if isDeletedTicket ops peer then
          dir = .none
        else
          opIdOnWinningPath (reduceBlockingSlot ops ep) ref.opId = true
    | .pair ep, .relatedSet st =>
      ∀ peer, ep.peer tid = some peer →
        if isDeletedTicket ops peer then
          st = .absent
        else
          opIdOnWinningPath (reduceRelatedSlot ops ep) ref.opId = true
    | _, _ => True

/--
Part 2 clean-timeline precondition: no active slot touching `tid` has an unobserved winning-path
write earlier than `cHlc` (and if `tid` is closed, either `observed` contains a
`state_set("closed")` or `earliestCloseHlc` is not strictly before `cHlc`).
-/
def NoUnobservedEarlierWinningWrites (ops : List Operation) (tid createOpId : String)
    (cHlc : HLC) (observed : List String) : Prop :=
  let obs := obsOpIds ops observed
  (∀ fn ∈ allFieldNames,
    ∀ w ∈ (reduceFieldSlot ops tid createOpId fn).winningPath,
      w.hlc < cHlc → w.opId ∈ obs) ∧
  (∀ kl ∈ labelKeysForTicket ops tid,
    ∀ w ∈ (reduceLabelSlot ops tid createOpId kl).winningPath,
      w.hlc < cHlc → w.opId ∈ obs) ∧
  (if isClosedTicket ops tid then
    hasClosedStateInObserved ops tid observed = true ∨
      ∀ closeHlc, earliestCloseHlc ops tid = some closeHlc → ¬ (closeHlc < cHlc)
  else
    ∀ w ∈ (reduceStateSlot ops tid createOpId).winningPath,
      w.hlc < cHlc → w.opId ∈ obs) ∧
  (∀ ep ∈ blockingPairs ops, ∀ peer, ep.peer tid = some peer →
    isDeletedTicket ops peer = false →
    ∀ w ∈ (reduceBlockingSlot ops ep).winningPath,
      w.hlc < cHlc → w.opId ∈ obs) ∧
  (∀ ep ∈ relatedPairs ops, ∀ peer, ep.peer tid = some peer →
    isDeletedTicket ops peer = false →
    ∀ w ∈ (reduceRelatedSlot ops ep).winningPath,
      w.hlc < cHlc → w.opId ∈ obs)

private theorem hasUnobservedEarlierWinningWrite_eq_false {α : Type} {outcome : SlotOutcome α}
    {obs : List String} {cHlc : HLC}
    (hAll : ∀ w ∈ outcome.winningPath, w.hlc < cHlc → w.opId ∈ obs) :
    hasUnobservedEarlierWinningWrite outcome obs cHlc = false := by
  unfold hasUnobservedEarlierWinningWrite
  cases hAny : outcome.winningPath.any (fun w => decide (w.opId ∉ obs ∧ w.hlc < cHlc)) with
  | false => rfl
  | true =>
    rcases List.any_eq_true.mp hAny with ⟨w, hwMem, hwCond⟩
    rcases of_decide_eq_true hwCond with ⟨hNotObs, hLt⟩
    exact absurd (hAll w hwMem hLt) hNotObs

private theorem filterMap_eq_nil_of_none {α β : Type} {xs : List α} {f : α → Option β}
    (hNone : ∀ x ∈ xs, f x = none) : xs.filterMap f = [] := by
  induction xs with
  | nil => rfl
  | cons x rest ih =>
    simp only [List.filterMap_cons, hNone x (List.Mem.head _)]
    exact ih (fun y hy => hNone y (List.Mem.tail _ hy))

private theorem observedDivergedSlots_eq_nil_of_clean {ops : List Operation}
    {tid createOpId : String} {observed : List String}
    (hClean : CleanObservedContext ops tid createOpId observed) :
    observedDivergedSlots ops tid createOpId observed = [] := by
  unfold observedDivergedSlots
  refine filterMap_eq_nil_of_none ?_
  intro rid hRid
  unfold divergedSlotForObservedRef
  cases hLook : lookupBundleOp ops rid with
  | none => rfl
  | some ref =>
    have hRefMem := lookupBundleOp_mem hLook
    have hRefId := lookupBundleOp_opId hLook
    have hSpec := hClean rid hRid ref hRefMem hRefId
    dsimp only
    cases hSc : ref.scope <;> cases hPay : ref.payload <;>
      simp only [hSc, hPay] at hSpec ⊢ <;> try rfl
    · next t upd =>
      by_cases ht : t = tid
      · simp [ht, hSpec ht]
      · simp [ht]
    · next t st =>
      by_cases ht : t = tid
      · by_cases hNe : st ≠ .closed
        · rcases hSpec ht hNe with ⟨hStateOk, hOnWin⟩
          rcases hStateOk with hNotClosed | hHasClosed
          · simp [ht, hNe, hNotClosed, hOnWin]
          · simp [ht, hNe, hHasClosed, hOnWin]
        · simp [ht, hNe]
      · simp [ht]
    · next t k _ =>
      by_cases ht : t = tid
      · simp [ht, hSpec ht]
      · simp [ht]
    · next t k =>
      by_cases ht : t = tid
      · simp [ht, hSpec ht]
      · simp [ht]
    · next ep dir =>
      cases hPeer : ep.peer tid with
      | none => rfl
      | some peer =>
        have hP := hSpec peer hPeer
        dsimp only
        by_cases hDel : isDeletedTicket ops peer = true
        · simp [hDel] at hP ⊢
          exact hP
        · have hDelF : isDeletedTicket ops peer = false := Bool.eq_false_iff.mpr hDel
          simp [hDelF] at hP ⊢
          exact hP
    · next ep st =>
      cases hPeer : ep.peer tid with
      | none => rfl
      | some peer =>
        have hP := hSpec peer hPeer
        dsimp only
        by_cases hDel : isDeletedTicket ops peer = true
        · simp [hDel] at hP ⊢
          rw [hP]
          decide
        · have hDelF : isDeletedTicket ops peer = false := Bool.eq_false_iff.mpr hDel
          simp [hDelF] at hP ⊢
          exact hP

private theorem unobservedEarlierDivergedSlots_eq_nil_of_clean {ops : List Operation}
    {tid createOpId : String} {cHlc : HLC} {observed : List String}
    (hNoUnobs : NoUnobservedEarlierWinningWrites ops tid createOpId cHlc observed) :
    unobservedEarlierDivergedSlots ops tid createOpId cHlc observed (obsOpIds ops observed) = [] := by
  rcases hNoUnobs with ⟨hF, hL, hS, hB, hR⟩
  unfold unobservedEarlierDivergedSlots
  have hFields : unobservedFieldDivergedSlots ops tid createOpId cHlc (obsOpIds ops observed) = [] := by
    unfold unobservedFieldDivergedSlots
    refine filterMap_eq_nil_of_none ?_
    intro fn hFn
    simp [hasUnobservedEarlierWinningWrite_eq_false (hF fn hFn)]
  have hLabels : unobservedLabelDivergedSlots ops tid createOpId cHlc (obsOpIds ops observed) = [] := by
    unfold unobservedLabelDivergedSlots
    refine filterMap_eq_nil_of_none ?_
    intro kl hKl
    simp [hasUnobservedEarlierWinningWrite_eq_false (hL kl hKl)]
  have hState :
      unobservedStateDivergedSlots ops tid createOpId cHlc observed (obsOpIds ops observed) = [] := by
    unfold unobservedStateDivergedSlots
    by_cases hClosed : isClosedTicket ops tid = true
    · simp only [hClosed, ↓reduceIte] at hS ⊢
      cases hEarliest : earliestCloseHlc ops tid with
      | none => rfl
      | some closeHlc =>
        rcases hS with hHasClosed | hNotEarlier
        · simp [hHasClosed]
        · simp [hNotEarlier closeHlc hEarliest]
    · have hClosedF : isClosedTicket ops tid = false := Bool.eq_false_iff.mpr hClosed
      simp only [hClosedF, Bool.false_eq_true, ↓reduceIte] at hS ⊢
      simp [hasUnobservedEarlierWinningWrite_eq_false hS]
  have hBlock : unobservedBlockingDivergedSlots ops tid cHlc (obsOpIds ops observed) = [] := by
    unfold unobservedBlockingDivergedSlots
    refine filterMap_eq_nil_of_none ?_
    intro ep hEp
    cases hPeer : ep.peer tid with
    | none => rfl
    | some peer =>
      dsimp only
      by_cases hDel : isDeletedTicket ops peer = true
      · simp [hDel]
      · have hDelF : isDeletedTicket ops peer = false := Bool.eq_false_iff.mpr hDel
        simp [hDelF, hasUnobservedEarlierWinningWrite_eq_false (hB ep hEp peer hPeer hDelF)]
  have hRel : unobservedRelatedDivergedSlots ops tid cHlc (obsOpIds ops observed) = [] := by
    unfold unobservedRelatedDivergedSlots
    refine filterMap_eq_nil_of_none ?_
    intro ep hEp
    cases hPeer : ep.peer tid with
    | none => rfl
    | some peer =>
      dsimp only
      by_cases hDel : isDeletedTicket ops peer = true
      · simp [hDel]
      · have hDelF : isDeletedTicket ops peer = false := Bool.eq_false_iff.mpr hDel
        simp [hDelF, hasUnobservedEarlierWinningWrite_eq_false (hR ep hEp peer hPeer hDelF)]
  simp [hFields, hLabels, hState, hBlock, hRel]

/--
Clean-history non-false-positive invariant (`NPB1-REDUCE-009`): a comment whose observed references
all remain on active winning paths (and un-terminated) with no unobserved earlier winning writes
produces `computePossiblyDivergedSlots ops tid createOpId c = []`.
-/
theorem computePossiblyDivergedSlots_eq_nil_of_clean_history {ops : List Operation}
    {tid createOpId cid body : String} {observed : List String} {c : Operation}
    (hCPay : c.payload = .commentAdd cid body observed)
    (hClean : CleanObservedContext ops tid createOpId observed)
    (hNoUnobs : NoUnobservedEarlierWinningWrites ops tid createOpId c.hlc observed) :
    computePossiblyDivergedSlots ops tid createOpId c = [] := by
  unfold computePossiblyDivergedSlots
  rw [hCPay]
  dsimp only
  split
  · rfl
  · unfold rawPossiblyDivergedSlots
    dsimp only
    rw [observedDivergedSlots_eq_nil_of_clean hClean,
      unobservedEarlierDivergedSlots_eq_nil_of_clean hNoUnobs]
    rfl

/-! #### Structural Winning-End Observation Corollary via `Obs(c)` Ancestor Closure -/

private theorem bundleAncestor_prepend {ops : List Operation} {a b c : Operation}
    (hEdge : BundleParentEdge ops b a) (hAncestor : BundleAncestor ops b c) :
    BundleAncestor ops a c := by
  induction hAncestor with
  | single hBC => exact BundleAncestor.trans hBC (BundleAncestor.single hEdge)
  | trans hCD _ ih => exact BundleAncestor.trans hCD ih

private theorem bundleAncestorOrSelf_of_isWinningPathFrom {α : Type} {ops : List Operation}
    (hValid : ValidOps ops) {slotOps : List (SlotOp α)}
    (hEmbed : ∀ s ∈ slotOps, ∃ op ∈ ops, op.opId = s.opId ∧ op.causalParent = s.causalParent)
    {parent : Option String} {path : List (SlotOp α)}
    (hSpec : IsWinningPathFrom slotOps parent path)
    {w wEnd : SlotOp α} (hw : w ∈ path) (hLast : path.getLast? = some wEnd) :
    ∃ opW ∈ ops, opW.opId = w.opId ∧
      ∃ opEnd ∈ ops, opEnd.opId = wEnd.opId ∧ BundleAncestorOrSelf ops opW opEnd := by
  induction hSpec generalizing w with
  | nil _ => cases hw
  | cons hMax hTail ih =>
    rename_i head tail
    have hHeadSlot : head ∈ slotOps := (mem_competingChildren.mp hMax.1).1
    rcases hEmbed head hHeadSlot with ⟨opHead, hOpHeadMem, hOpHeadId, _⟩
    cases hTail with
    | nil _ =>
      simp only [List.getLast?_singleton, Option.some.injEq] at hLast
      subst hLast
      simp only [List.mem_singleton] at hw
      subst hw
      exact ⟨opHead, hOpHeadMem, hOpHeadId, opHead, hOpHeadMem, hOpHeadId, Or.inl ⟨hOpHeadMem, rfl⟩⟩
    | cons hNextMax hNextTail =>
      rename_i next rest
      have hLastTail : (next :: rest).getLast? = some wEnd := by
        simpa [List.getLast?_cons_cons] using hLast
      cases hw with
      | head =>
        rcases ih (List.Mem.head _) hLastTail with
          ⟨opNext, hOpNextMem, hOpNextId, opEnd, hOpEndMem, hOpEndId, hNextAncestor⟩
        have hNextSlot : next ∈ slotOps := (mem_competingChildren.mp hNextMax.1).1
        have hNextPar : next.causalParent = some head.opId :=
          (mem_competingChildren.mp hNextMax.1).2
        rcases hEmbed next hNextSlot with ⟨opNext', hOpNext'Mem, hOpNext'Id, hOpNext'Par⟩
        have hNextEq : opNext = opNext' :=
          hValid.uniqueOpId.eq_of_opId_eq hOpNextMem hOpNext'Mem (hOpNextId.trans hOpNext'Id.symm)
        subst hNextEq
        have hEdge : BundleParentEdge ops opNext opHead :=
          ⟨hOpNextMem, hOpHeadMem, by rw [hOpNext'Par, hNextPar, hOpHeadId]⟩
        refine ⟨opHead, hOpHeadMem, hOpHeadId, opEnd, hOpEndMem, hOpEndId, Or.inr ?_⟩
        rcases hNextAncestor with ⟨_, rfl⟩ | hStrict
        · exact BundleAncestor.single hEdge
        · exact bundleAncestor_prepend hEdge hStrict
      | tail _ hwTail =>
        exact ih hwTail hLastTail

private theorem bundleAncestorOrSelf_of_isWinningPathFrom_le_hlc {α : Type} {ops : List Operation}
    (hValid : ValidOps ops) {slotOps : List (SlotOp α)}
    (hEmbed : ∀ s ∈ slotOps,
      ∃ op ∈ ops, op.opId = s.opId ∧ op.causalParent = s.causalParent ∧ op.hlc = s.hlc)
    {parent : Option String} {path : List (SlotOp α)}
    (hSpec : IsWinningPathFrom slotOps parent path)
    {w wObs : SlotOp α} (hw : w ∈ path) (hwObs : wObs ∈ path) (hLe : w.hlc ≤ wObs.hlc) :
    ∃ opW ∈ ops, opW.opId = w.opId ∧
      ∃ opObs ∈ ops, opObs.opId = wObs.opId ∧ BundleAncestorOrSelf ops opW opObs := by
  induction hSpec generalizing w wObs with
  | nil _ => cases hw
  | cons hMax hTail ih =>
    rename_i head tail
    have hHeadSlot : head ∈ slotOps := (mem_competingChildren.mp hMax.1).1
    rcases hEmbed head hHeadSlot with ⟨opHead, hOpHeadMem, hOpHeadId, _, hOpHeadHlc⟩
    have hHeadAncestorOfTail :
        ∀ x ∈ tail, ∃ opX ∈ ops, opX.opId = x.opId ∧ BundleAncestor ops opHead opX := by
      cases hTail with
      | nil _ => intro x hx; cases hx
      | cons hNextMax hNextTail =>
        rename_i next rest
        have hNextSlot : next ∈ slotOps := (mem_competingChildren.mp hNextMax.1).1
        have hNextPar : next.causalParent = some head.opId :=
          (mem_competingChildren.mp hNextMax.1).2
        rcases hEmbed next hNextSlot with ⟨opNext, hOpNextMem, hOpNextId, hOpNextPar, _⟩
        have hEdge : BundleParentEdge ops opNext opHead :=
          ⟨hOpNextMem, hOpHeadMem, by rw [hOpNextPar, hNextPar, hOpHeadId]⟩
        have go : ∀ {p : Option String} {ps : List (SlotOp α)},
            IsWinningPathFrom slotOps p ps →
            (∀ first, ps.head? = some first →
              ∃ opFirst ∈ ops, opFirst.opId = first.opId ∧ BundleAncestor ops opHead opFirst) →
            ∀ z ∈ ps, ∃ opZ ∈ ops, opZ.opId = z.opId ∧ BundleAncestor ops opHead opZ := by
          intro p ps hS
          induction hS with
          | nil _ => intro _ z hz; cases hz
          | cons hM hT ihT =>
            rename_i hd tl
            intro hHead z hz
            rcases hHead hd rfl with ⟨opHd, hOpHdMem, hOpHdId, hHdAncestor⟩
            cases hz with
            | head => exact ⟨opHd, hOpHdMem, hOpHdId, hHdAncestor⟩
            | tail _ hzTl =>
              refine ihT ?_ z hzTl
              intro first hFirst
              cases hT with
              | nil _ => simp at hFirst
              | cons hM2 hT2 =>
                rename_i nx rs
                simp only [List.head?_cons, Option.some.injEq] at hFirst
                subst hFirst
                have hNxSlot : nx ∈ slotOps := (mem_competingChildren.mp hM2.1).1
                have hNxPar : nx.causalParent = some hd.opId :=
                  (mem_competingChildren.mp hM2.1).2
                rcases hEmbed nx hNxSlot with ⟨opNx, hOpNxMem, hOpNxId, hOpNxPar, _⟩
                have hStep : BundleParentEdge ops opNx opHd :=
                  ⟨hOpNxMem, hOpHdMem, by rw [hOpNxPar, hNxPar, hOpHdId]⟩
                exact ⟨opNx, hOpNxMem, hOpNxId, BundleAncestor.trans hStep hHdAncestor⟩
        exact go (IsWinningPathFrom.cons hNextMax hNextTail) fun first hFirst => by
          simp only [List.head?_cons, Option.some.injEq] at hFirst
          subst hFirst
          exact ⟨opNext, hOpNextMem, hOpNextId, BundleAncestor.single hEdge⟩
    cases hw with
    | head =>
      cases hwObs with
      | head =>
        exact ⟨opHead, hOpHeadMem, hOpHeadId, opHead, hOpHeadMem, hOpHeadId,
          Or.inl ⟨hOpHeadMem, rfl⟩⟩
      | tail _ hwObsTail =>
        rcases hHeadAncestorOfTail wObs hwObsTail with ⟨opObs, hOpObsMem, hOpObsId, hStrict⟩
        exact ⟨opHead, hOpHeadMem, hOpHeadId, opObs, hOpObsMem, hOpObsId, Or.inr hStrict⟩
    | tail _ hwTail =>
      cases hwObs with
      | head =>
        exfalso
        rcases hHeadAncestorOfTail w hwTail with ⟨opW, hOpWMem, hOpWId, hStrict⟩
        have hWSlot : w ∈ slotOps := by
          -- Derive `opW.hlc = w.hlc` via `hEmbed` on `w ∈ tail`
          have hSub : ∀ {p : Option String} {ps : List (SlotOp α)},
              IsWinningPathFrom slotOps p ps → ∀ s ∈ ps, s ∈ slotOps := by
            intro p ps hS
            induction hS with
            | nil _ => intro _ hs; cases hs
            | cons hM _ ihS =>
              intro s hs
              cases hs with
              | head => exact (mem_competingChildren.mp hM.1).1
              | tail _ hsT => exact ihS s hsT
          exact hSub hTail w hwTail
        rcases hEmbed w hWSlot with ⟨opW', hOpW'Mem, hOpW'Id, _, hOpW'Hlc⟩
        have hEqW : opW = opW' :=
          hValid.uniqueOpId.eq_of_opId_eq hOpWMem hOpW'Mem (hOpWId.trans hOpW'Id.symm)
        subst hEqW
        have hStrictHlc : opHead.hlc < opW.hlc := bundle_hlc_lt_of_ancestor hValid hStrict
        rw [hOpHeadHlc, hOpW'Hlc] at hStrictHlc
        rcases hLe with hWLt | hWEq
        · exact HLC.lt_irrefl head.hlc (HLC.lt_trans hStrictHlc hWLt)
        · rw [hWEq] at hStrictHlc
          exact HLC.lt_irrefl head.hlc hStrictHlc
      | tail _ hwObsTail =>
        exact ih hwTail hwObsTail hLe

/--
Generalized prefix ancestor closure (`NPB1-REDUCE-009`): any operation `w` on a valid slot's
`winningPath` with `w.hlc ≤ wObs.hlc` for an observed winning-path node `wObs` automatically lies
in `obsOpIds ops observed`. This covers both observing the `winningEnd` and sequential edits
authored after a comment.
-/
theorem mem_obsOpIds_of_winningPath_le_hlc {α : Type} {ops : List Operation}
    (hValid : ValidOps ops) {root : Option String} {slotOps : List (SlotOp α)}
    (hSlotValid : ValidSlotOps root slotOps)
    (hEmbed : ∀ s ∈ slotOps,
      ∃ op ∈ ops, op.opId = s.opId ∧ op.causalParent = s.causalParent ∧ op.hlc = s.hlc)
    {observed : List String} {w wObs : SlotOp α}
    (hw : w ∈ winningPath root slotOps) (hwObs : wObs ∈ winningPath root slotOps)
    (hLe : w.hlc ≤ wObs.hlc) (hObs : wObs.opId ∈ observed) :
    w.opId ∈ obsOpIds ops observed := by
  have hSpec := winningPath_spec hSlotValid
  rcases bundleAncestorOrSelf_of_isWinningPathFrom_le_hlc hValid hEmbed hSpec hw hwObs hLe with
    ⟨opW, hOpWMem, hOpWId, opObs, hOpObsMem, hOpObsId, hAncestor⟩
  exact (mem_obsOpIds_iff hValid).mpr
    ⟨wObs.opId, hObs, opObs, hOpObsMem, hOpObsId, opW, hOpWMem, hOpWId, hAncestor⟩

/--
Any operation `w` on a valid slot's `winningPath` automatically lies in `obsOpIds ops observed`
whenever the slot's `winningEnd` is listed in `observed` (`NPB1-REDUCE-009` ancestor closure).
-/
theorem mem_obsOpIds_of_winningPath_end {α : Type} {ops : List Operation}
    (hValid : ValidOps ops) {root : Option String} {slotOps : List (SlotOp α)}
    (hSlotValid : ValidSlotOps root slotOps)
    (hEmbed : ∀ s ∈ slotOps, ∃ op ∈ ops, op.opId = s.opId ∧ op.causalParent = s.causalParent)
    {observed : List String} {w wEnd : SlotOp α}
    (hw : w ∈ winningPath root slotOps) (hEnd : winningEnd root slotOps = some wEnd)
    (hObsEnd : wEnd.opId ∈ observed) :
    w.opId ∈ obsOpIds ops observed := by
  have hSpec := winningPath_spec hSlotValid
  rcases bundleAncestorOrSelf_of_isWinningPathFrom hValid hEmbed hSpec hw hEnd with
    ⟨opW, hOpWMem, hOpWId, opEnd, hOpEndMem, hOpEndId, hAncestor⟩
  exact (mem_obsOpIds_iff hValid).mpr
    ⟨wEnd.opId, hObsEnd, opEnd, hOpEndMem, hOpEndId, opW, hOpWMem, hOpWId, hAncestor⟩

/--
Generalized structural clean-history invariant (`NPB1-REDUCE-009`) covering post-comment sequential
edits: if a comment `c` on valid `ops` has clean observed references and, for every active slot
touching `tid` and every winning-path write `w` strictly earlier than `c.hlc`, `c` observed some
winning-path node `wObs` with `w.hlc ≤ wObs.hlc` (e.g., the winning end at authoring time before
later sequential edits extended the branch), then `computePossiblyDivergedSlots ops tid tc.opId c = []`.
-/
theorem computePossiblyDivergedSlots_eq_nil_of_observing_winning_prefix
    {ops : List Operation} (hValid : ValidOps ops)
    {tid cid body : String} {observed : List String} {tc c : Operation}
    (hTcMem : tc ∈ ops) (hTcCreate : tc.isTicketCreateFor tid = true)
    (hCPay : c.payload = .commentAdd cid body observed)
    (hClean : CleanObservedContext ops tid tc.opId observed)
    (hFields : ∀ fn ∈ allFieldNames,
      ∀ w ∈ (reduceFieldSlot ops tid tc.opId fn).winningPath, w.hlc < c.hlc →
        ∃ wObs ∈ (reduceFieldSlot ops tid tc.opId fn).winningPath,
          w.hlc ≤ wObs.hlc ∧ wObs.opId ∈ observed)
    (hLabels : ∀ kl ∈ labelKeysForTicket ops tid,
      ∀ w ∈ (reduceLabelSlot ops tid tc.opId kl).winningPath, w.hlc < c.hlc →
        ∃ wObs ∈ (reduceLabelSlot ops tid tc.opId kl).winningPath,
          w.hlc ≤ wObs.hlc ∧ wObs.opId ∈ observed)
    (hState :
      if isClosedTicket ops tid then
        hasClosedStateInObserved ops tid observed = true ∨
          ∀ closeHlc, earliestCloseHlc ops tid = some closeHlc → ¬ (closeHlc < c.hlc)
      else
        ∀ w ∈ (reduceStateSlot ops tid tc.opId).winningPath, w.hlc < c.hlc →
          ∃ wObs ∈ (reduceStateSlot ops tid tc.opId).winningPath,
            w.hlc ≤ wObs.hlc ∧ wObs.opId ∈ observed)
    (hBlocking : ∀ ep ∈ blockingPairs ops, ∀ peer, ep.peer tid = some peer →
      isDeletedTicket ops peer = false →
      ∀ w ∈ (reduceBlockingSlot ops ep).winningPath, w.hlc < c.hlc →
        ∃ wObs ∈ (reduceBlockingSlot ops ep).winningPath,
          w.hlc ≤ wObs.hlc ∧ wObs.opId ∈ observed)
    (hRelated : ∀ ep ∈ relatedPairs ops, ∀ peer, ep.peer tid = some peer →
      isDeletedTicket ops peer = false →
      ∀ w ∈ (reduceRelatedSlot ops ep).winningPath, w.hlc < c.hlc →
        ∃ wObs ∈ (reduceRelatedSlot ops ep).winningPath,
          w.hlc ≤ wObs.hlc ∧ wObs.opId ∈ observed) :
    computePossiblyDivergedSlots ops tid tc.opId c = [] := by
  refine computePossiblyDivergedSlots_eq_nil_of_clean_history hCPay hClean ?_
  refine ⟨?_, ?_, ?_, ?_, ?_⟩
  · intro fn hFn w hw hLt
    rcases hFields fn hFn w hw hLt with ⟨wObs, hwObs, hLe, hObs⟩
    refine mem_obsOpIds_of_winningPath_le_hlc hValid
      (validSlotOps_fieldSlotOps hValid hTcMem hTcCreate fn) ?_ hw hwObs hLe hObs
    intro s hs
    rcases (mem_fieldSlotOps_iff).mp hs with ⟨op, hOpMem, _, _, _, hStamp, hPar⟩
    exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm, (congrArg Stamp.hlc hStamp).symm⟩
  · intro kl hKl w hw hLt
    rcases hLabels kl hKl w hw hLt with ⟨wObs, hwObs, hLe, hObs⟩
    refine mem_obsOpIds_of_winningPath_le_hlc hValid
      (validSlotOps_labelSlotOps hValid hTcMem hTcCreate kl) ?_ hw hwObs hLe hObs
    intro s hs
    rcases (mem_labelSlotOps_iff).mp hs with ⟨op, hOpMem, _, hStamp, hPar, _⟩
    exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm, (congrArg Stamp.hlc hStamp).symm⟩
  · by_cases hClosed : isClosedTicket ops tid = true
    · simp only [hClosed, ↓reduceIte] at hState ⊢
      exact hState
    · have hClosedF : isClosedTicket ops tid = false := Bool.eq_false_iff.mpr hClosed
      simp only [hClosedF, Bool.false_eq_true, ↓reduceIte] at hState ⊢
      intro w hw hLt
      rcases hState w hw hLt with ⟨wObs, hwObs, hLe, hObs⟩
      have hw' : w ∈ winningPath (some tc.opId) (stateSlotOps ops tid) := by
        unfold reduceStateSlot reduceSlot at hw; simp [hClosedF] at hw; exact hw
      have hwObs' : wObs ∈ winningPath (some tc.opId) (stateSlotOps ops tid) := by
        unfold reduceStateSlot reduceSlot at hwObs; simp [hClosedF] at hwObs; exact hwObs
      refine mem_obsOpIds_of_winningPath_le_hlc hValid
        (validSlotOps_stateSlotOps hValid hTcMem hTcCreate) ?_ hw' hwObs' hLe hObs
      intro s hs
      rcases (mem_stateSlotOps_iff).mp hs with ⟨op, hOpMem, _, _, hStamp, hPar⟩
      exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm, (congrArg Stamp.hlc hStamp).symm⟩
  · intro ep hEp peer hPeer hNotDel w hw hLt
    rcases hBlocking ep hEp peer hPeer hNotDel w hw hLt with ⟨wObs, hwObs, hLe, hObs⟩
    have hw' : w ∈ winningPath none (blockingSlotOps ops ep) := by
      unfold reduceBlockingSlot reduceSlot at hw; split at hw <;> exact hw
    have hwObs' : wObs ∈ winningPath none (blockingSlotOps ops ep) := by
      unfold reduceBlockingSlot reduceSlot at hwObs; split at hwObs <;> exact hwObs
    refine mem_obsOpIds_of_winningPath_le_hlc hValid
      (validSlotOps_blockingSlotOps hValid ep) ?_ hw' hwObs' hLe hObs
    intro s hs
    rcases (mem_blockingSlotOps_iff).mp hs with ⟨op, hOpMem, _, _, hStamp, hPar⟩
    exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm, (congrArg Stamp.hlc hStamp).symm⟩
  · intro ep hEp peer hPeer hNotDel w hw hLt
    rcases hRelated ep hEp peer hPeer hNotDel w hw hLt with ⟨wObs, hwObs, hLe, hObs⟩
    have hw' : w ∈ winningPath none (relatedSlotOps ops ep) := by
      unfold reduceRelatedSlot reduceSlot at hw; split at hw <;> exact hw
    have hwObs' : wObs ∈ winningPath none (relatedSlotOps ops ep) := by
      unfold reduceRelatedSlot reduceSlot at hwObs; split at hwObs <;> exact hwObs
    refine mem_obsOpIds_of_winningPath_le_hlc hValid
      (validSlotOps_relatedSlotOps hValid ep) ?_ hw' hwObs' hLe hObs
    intro s hs
    rcases (mem_relatedSlotOps_iff).mp hs with ⟨op, hOpMem, _, _, hStamp, hPar⟩
    exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm, (congrArg Stamp.hlc hStamp).symm⟩

private theorem winningEnd_some_of_winningPath_mem {α : Type} {root : Option String}
    {slotOps : List (SlotOp α)} {w : SlotOp α} (hw : w ∈ winningPath root slotOps) :
    ∃ wEnd, winningEnd root slotOps = some wEnd := by
  unfold winningEnd
  cases hPath : winningPath root slotOps with
  | nil => rw [hPath] at hw; cases hw
  | cons x xs =>
    exact ⟨(x :: xs).getLast (List.cons_ne_nil x xs), List.getLast?_eq_some_getLast _⟩

/--
Structural winning-end clean-history invariant (`NPB1-REDUCE-009`):
if a comment `c` on valid `ops` has clean observed references and, for every active slot touching
`tid`, either directly observes the slot's `winningEnd` (automatically covering the entire winning
path via `Obs(c)` ancestor closure) or has no winning-path write earlier than `c.hlc` (and for a
closed ticket, observes a `state_set("closed")` or precedes `earliestCloseHlc`), then
`computePossiblyDivergedSlots ops tid tc.opId c = []`.
-/
theorem computePossiblyDivergedSlots_eq_nil_of_observing_winning_ends
    {ops : List Operation} (hValid : ValidOps ops)
    {tid cid body : String} {observed : List String} {tc c : Operation}
    (hTcMem : tc ∈ ops) (hTcCreate : tc.isTicketCreateFor tid = true)
    (hCPay : c.payload = .commentAdd cid body observed)
    (hClean : CleanObservedContext ops tid tc.opId observed)
    (hFields : ∀ fn ∈ allFieldNames,
      (∀ wEnd, (reduceFieldSlot ops tid tc.opId fn).winningEnd = some wEnd → wEnd.opId ∈ observed) ∨
      (∀ w ∈ (reduceFieldSlot ops tid tc.opId fn).winningPath, ¬ (w.hlc < c.hlc)))
    (hLabels : ∀ kl ∈ labelKeysForTicket ops tid,
      (∀ wEnd, (reduceLabelSlot ops tid tc.opId kl).winningEnd = some wEnd → wEnd.opId ∈ observed) ∨
      (∀ w ∈ (reduceLabelSlot ops tid tc.opId kl).winningPath, ¬ (w.hlc < c.hlc)))
    (hState :
      if isClosedTicket ops tid then
        hasClosedStateInObserved ops tid observed = true ∨
          ∀ closeHlc, earliestCloseHlc ops tid = some closeHlc → ¬ (closeHlc < c.hlc)
      else
        (∀ wEnd, (reduceStateSlot ops tid tc.opId).winningEnd = some wEnd → wEnd.opId ∈ observed) ∨
        (∀ w ∈ (reduceStateSlot ops tid tc.opId).winningPath, ¬ (w.hlc < c.hlc)))
    (hBlocking : ∀ ep ∈ blockingPairs ops, ∀ peer, ep.peer tid = some peer →
      isDeletedTicket ops peer = false →
      (∀ wEnd, (reduceBlockingSlot ops ep).winningEnd = some wEnd → wEnd.opId ∈ observed) ∨
      (∀ w ∈ (reduceBlockingSlot ops ep).winningPath, ¬ (w.hlc < c.hlc)))
    (hRelated : ∀ ep ∈ relatedPairs ops, ∀ peer, ep.peer tid = some peer →
      isDeletedTicket ops peer = false →
      (∀ wEnd, (reduceRelatedSlot ops ep).winningEnd = some wEnd → wEnd.opId ∈ observed) ∨
      (∀ w ∈ (reduceRelatedSlot ops ep).winningPath, ¬ (w.hlc < c.hlc))) :
    computePossiblyDivergedSlots ops tid tc.opId c = [] := by
  refine computePossiblyDivergedSlots_eq_nil_of_clean_history hCPay hClean ?_
  refine ⟨?_, ?_, ?_, ?_, ?_⟩
  · intro fn hFn w hw hLt
    rcases hFields fn hFn with hObsEnd | hNoEarlier
    · rcases winningEnd_some_of_winningPath_mem hw with ⟨wEnd, hEnd⟩
      refine mem_obsOpIds_of_winningPath_end hValid
        (validSlotOps_fieldSlotOps hValid hTcMem hTcCreate fn) ?_ hw hEnd (hObsEnd wEnd hEnd)
      intro s hs
      rcases (mem_fieldSlotOps_iff).mp hs with ⟨op, hOpMem, _, _, _, hStamp, hPar⟩
      exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm⟩
    · exact absurd hLt (hNoEarlier w hw)
  · intro kl hKl w hw hLt
    rcases hLabels kl hKl with hObsEnd | hNoEarlier
    · rcases winningEnd_some_of_winningPath_mem hw with ⟨wEnd, hEnd⟩
      refine mem_obsOpIds_of_winningPath_end hValid
        (validSlotOps_labelSlotOps hValid hTcMem hTcCreate kl) ?_ hw hEnd (hObsEnd wEnd hEnd)
      intro s hs
      rcases (mem_labelSlotOps_iff).mp hs with ⟨op, hOpMem, _, hStamp, hPar, _⟩
      exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm⟩
    · exact absurd hLt (hNoEarlier w hw)
  · by_cases hClosed : isClosedTicket ops tid = true
    · simp only [hClosed, ↓reduceIte] at hState ⊢
      exact hState
    · have hClosedF : isClosedTicket ops tid = false := Bool.eq_false_iff.mpr hClosed
      simp only [hClosedF, Bool.false_eq_true, ↓reduceIte] at hState ⊢
      intro w hw hLt
      rcases hState with hObsEnd | hNoEarlier
      · have hw' : w ∈ winningPath (some tc.opId) (stateSlotOps ops tid) := by
          unfold reduceStateSlot reduceSlot at hw
          simp [hClosedF] at hw
          exact hw
        rcases winningEnd_some_of_winningPath_mem hw' with ⟨wEnd, hEnd⟩
        have hEnd' : (reduceStateSlot ops tid tc.opId).winningEnd = some wEnd := by
          unfold reduceStateSlot reduceSlot
          simp [hClosedF, hEnd]
        refine mem_obsOpIds_of_winningPath_end hValid
          (validSlotOps_stateSlotOps hValid hTcMem hTcCreate) ?_ hw' hEnd (hObsEnd wEnd hEnd')
        intro s hs
        rcases (mem_stateSlotOps_iff).mp hs with ⟨op, hOpMem, _, _, hStamp, hPar⟩
        exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm⟩
      · exact absurd hLt (hNoEarlier w hw)
  · intro ep hEp peer hPeer hNotDel w hw hLt
    rcases hBlocking ep hEp peer hPeer hNotDel with hObsEnd | hNoEarlier
    · have hw' : w ∈ winningPath none (blockingSlotOps ops ep) := by
        unfold reduceBlockingSlot reduceSlot at hw
        split at hw <;> exact hw
      rcases winningEnd_some_of_winningPath_mem hw' with ⟨wEnd, hEnd⟩
      have hEnd' : (reduceBlockingSlot ops ep).winningEnd = some wEnd := by
        unfold reduceBlockingSlot reduceSlot
        split <;> exact hEnd
      refine mem_obsOpIds_of_winningPath_end hValid
        (validSlotOps_blockingSlotOps hValid ep) ?_ hw' hEnd (hObsEnd wEnd hEnd')
      intro s hs
      rcases (mem_blockingSlotOps_iff).mp hs with ⟨op, hOpMem, _, _, hStamp, hPar⟩
      exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm⟩
    · exact absurd hLt (hNoEarlier w hw)
  · intro ep hEp peer hPeer hNotDel w hw hLt
    rcases hRelated ep hEp peer hPeer hNotDel with hObsEnd | hNoEarlier
    · have hw' : w ∈ winningPath none (relatedSlotOps ops ep) := by
        unfold reduceRelatedSlot reduceSlot at hw
        split at hw <;> exact hw
      rcases winningEnd_some_of_winningPath_mem hw' with ⟨wEnd, hEnd⟩
      have hEnd' : (reduceRelatedSlot ops ep).winningEnd = some wEnd := by
        unfold reduceRelatedSlot reduceSlot
        split <;> exact hEnd
      refine mem_obsOpIds_of_winningPath_end hValid
        (validSlotOps_relatedSlotOps hValid ep) ?_ hw' hEnd (hObsEnd wEnd hEnd')
      intro s hs
      rcases (mem_relatedSlotOps_iff).mp hs with ⟨op, hOpMem, _, _, hStamp, hPar⟩
      exact ⟨op, hOpMem, (congrArg Stamp.opId hStamp).symm, hPar.symm⟩
    · exact absurd hLt (hNoEarlier w hw)


/-! ### 6. Concrete Spec-Example Sanity Checks, Non-Vacuity Witnesses & Axiom Audits -/

-- Scenario mirroring `reduce-comment-possible-context-divergence-and-dismissal`
-- (`specs/bundle-format/v1/examples/05-model-validity-and-reduction.yaml`).
private def exDivCreateA : Operation :=
  { stamp := { hlc := ⟨1000, 0⟩, replicaId := "r1", opId := "op-create-a" }
    causalParent := none
    wallTimeMs := 1000
    author := "alice"
    scope := .ticket "PRJ-aaaaaa"
    payload := .ticketCreate "Ticket A" "" "" .p2 .openState none }

private def exDivCreateB : Operation :=
  { stamp := { hlc := ⟨1001, 0⟩, replicaId := "r1", opId := "op-create-b" }
    causalParent := none
    wallTimeMs := 1001
    author := "alice"
    scope := .ticket "PRJ-bbbbbb"
    payload := .ticketCreate "Ticket B" "" "" .p2 .openState none }

private def exDivPrioLose : Operation :=
  { stamp := { hlc := ⟨2000, 0⟩, replicaId := "r1", opId := "op-p0" }
    causalParent := some "op-create-a"
    wallTimeMs := 2000
    author := "alice"
    scope := .ticket "PRJ-aaaaaa"
    payload := .fieldUpdate (.priority .p0) }

private def exDivPrioWin : Operation :=
  { stamp := { hlc := ⟨3000, 0⟩, replicaId := "r2", opId := "op-p3" }
    causalParent := some "op-create-a"
    wallTimeMs := 3000
    author := "bob"
    scope := .ticket "PRJ-aaaaaa"
    payload := .fieldUpdate (.priority .p3) }

private def exDivDescWin : Operation :=
  { stamp := { hlc := ⟨4000, 0⟩, replicaId := "r2", opId := "op-desc" }
    causalParent := some "op-create-a"
    wallTimeMs := 4000
    author := "bob"
    scope := .ticket "PRJ-aaaaaa"
    payload := .fieldUpdate (.description "Updated description") }

private def exDivBlk : Operation :=
  { stamp := { hlc := ⟨2500, 0⟩, replicaId := "r1", opId := "op-blk" }
    causalParent := none
    wallTimeMs := 2500
    author := "alice"
    scope := .pair ⟨"PRJ-aaaaaa", "PRJ-bbbbbb"⟩
    payload := .blockingSet .aBlockedByB }

private def exDivDelB : Operation :=
  { stamp := { hlc := ⟨5000, 0⟩, replicaId := "r2", opId := "op-del-b" }
    causalParent := some "op-create-b"
    wallTimeMs := 5000
    author := "bob"
    scope := .ticket "PRJ-bbbbbb"
    payload := .ticketDelete ["op-create-b"] }

private def exDivC1 : Operation :=
  { stamp := { hlc := ⟨6000, 0⟩, replicaId := "r1", opId := "op-c1" }
    causalParent := some "op-create-a"
    wallTimeMs := 6000
    author := "alice"
    scope := .ticket "PRJ-aaaaaa"
    payload := .commentAdd "PRJ-aaaaaa-c000001" "Observed losing priority and deleted blocker"
      ["op-blk", "op-p0"] }

private def exDivC2 : Operation :=
  { stamp := { hlc := ⟨6100, 0⟩, replicaId := "r1", opId := "op-c2" }
    causalParent := some "op-create-a"
    wallTimeMs := 6100
    author := "alice"
    scope := .ticket "PRJ-aaaaaa"
    payload := .commentAdd "PRJ-aaaaaa-c000002" "Dismissed divergence comment"
      ["op-blk", "op-p0"] }

private def exDivDismissC2 : Operation :=
  { stamp := { hlc := ⟨7000, 0⟩, replicaId := "r2", opId := "op-dismiss-c2" }
    causalParent := some "op-c2"
    wallTimeMs := 7000
    author := "bob"
    scope := .none
    payload := .branchDismiss }

private def exDivCleanC3 : Operation :=
  { stamp := { hlc := ⟨8000, 0⟩, replicaId := "r2", opId := "op-c3" }
    causalParent := some "op-create-a"
    wallTimeMs := 8000
    author := "bob"
    scope := .ticket "PRJ-aaaaaa"
    payload := .commentAdd "PRJ-aaaaaa-c000003" "Clean comment observing active winning ends"
      ["op-desc", "op-p3"] }

private def exDivOps : List Operation :=
  [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
    exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3]

-- Non-vacuity witness: `exDivOps` satisfies `ValidOps`.
private theorem exDivOps_valid : ValidOps exDivOps := by
  refine
    { uniqueOpId := by unfold UniqueBundleOpIds; decide
      domainValid := by
        intro op hOp
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [OpDomainValid, StrictlySortedUtf8, exDivCreateA, exDivCreateB, exDivPrioLose,
            exDivPrioWin, exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
            exDivCleanC3] <;>
          decide
      rootNullability := by
        intro op hOp
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
            exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3]
      uniqueTicketCreate := by
        intro a ha b hb tid hA hB
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at ha hb
        rcases ha with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.isTicketCreateFor, exDivCreateA, exDivCreateB, exDivPrioLose,
            exDivPrioWin, exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
            exDivCleanC3] at hA <;>
          (rcases hb with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
            simp [Operation.isTicketCreateFor, exDivCreateA, exDivCreateB, exDivPrioLose,
              exDivPrioWin, exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
              exDivCleanC3] at hB) <;>
          (try rfl) <;>
          (rw [← hA] at hB; exact absurd hB (by decide))
      parentExists := by
        intro op hOp pid hPar
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
            exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3] at hPar
        · subst hPar; exact ⟨exDivCreateA, by simp [exDivOps], rfl⟩
        · subst hPar; exact ⟨exDivCreateA, by simp [exDivOps], rfl⟩
        · subst hPar; exact ⟨exDivCreateA, by simp [exDivOps], rfl⟩
        · subst hPar; exact ⟨exDivCreateB, by simp [exDivOps], rfl⟩
        · subst hPar; exact ⟨exDivCreateA, by simp [exDivOps], rfl⟩
        · subst hPar; exact ⟨exDivCreateA, by simp [exDivOps], rfl⟩
        · subst hPar; exact ⟨exDivC2, by simp [exDivOps], rfl⟩
        · subst hPar; exact ⟨exDivCreateA, by simp [exDivOps], rfl⟩
      parentScope := by
        intro op hOp p hp hPar
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          rcases hp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.opId, exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin,
            exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
            exDivCleanC3] at hPar ⊢
      parentTypeValid := by
        intro op hOp p hp hPar
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          rcases hp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.opId, ValidParentForOp, exDivCreateA, exDivCreateB, exDivPrioLose,
            exDivPrioWin, exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
            exDivCleanC3] at hPar ⊢
      endpointsExist := by
        intro op hOp ep hScope
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
            exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3] at hScope
        subst hScope
        exact ⟨⟨exDivCreateA, by simp [exDivOps], rfl⟩, ⟨exDivCreateB, by simp [exDivOps], rfl⟩⟩
      deleteLeavesReachable := by
        intro op hOp tid leaves hScope hPay
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
            exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3] at hScope hPay
        subst hScope hPay
        refine ⟨?_, ?_⟩
        · intro lid hLid
          simp at hLid; subst hLid
          exact ⟨exDivCreateB, by simp [exDivOps], rfl, by decide, by decide⟩
        · intro pid hPar
          simp [exDivDelB] at hPar; subst hPar
          exact ⟨"op-create-b", List.Mem.head _, exDivCreateB, by simp [exDivOps],
            exDivCreateB, by simp [exDivOps], rfl, rfl, Or.inl ⟨by simp [exDivOps], rfl⟩⟩
      commentObservedReachable := by
        intro op hOp tid cid body obs hScope hPay rid hRid
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
            exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3] at hScope hPay
        · rcases hPay with ⟨_, _, rfl⟩
          subst hScope
          simp only [List.mem_cons, List.not_mem_nil, or_false] at hRid
          rcases hRid with rfl | rfl
          · exact ⟨exDivBlk, by simp [exDivOps], rfl, by decide, by decide⟩
          · exact ⟨exDivPrioLose, by simp [exDivOps], rfl, by decide, by decide⟩
        · rcases hPay with ⟨_, _, rfl⟩
          subst hScope
          simp only [List.mem_cons, List.not_mem_nil, or_false] at hRid
          rcases hRid with rfl | rfl
          · exact ⟨exDivBlk, by simp [exDivOps], rfl, by decide, by decide⟩
          · exact ⟨exDivPrioLose, by simp [exDivOps], rfl, by decide, by decide⟩
        · rcases hPay with ⟨_, _, rfl⟩
          subst hScope
          simp only [List.mem_cons, List.not_mem_nil, or_false] at hRid
          rcases hRid with rfl | rfl
          · exact ⟨exDivDescWin, by simp [exDivOps], rfl, by decide, by decide⟩
          · exact ⟨exDivPrioWin, by simp [exDivOps], rfl, by decide, by decide⟩
      hlcParentMono := by
        intro op hOp p hp hPar
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hp
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          rcases hp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.opId, exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin,
            exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
            exDivCleanC3] at hPar <;>
          decide
      hlcEndpointsMono := by
        intro op hOp ep hScope tc hTc hIs
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hTc
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
            exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3] at hScope
        subst hScope
        rcases hTc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.isTicketCreateFor, exDivCreateA, exDivCreateB, exDivPrioLose,
            exDivPrioWin, exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
            exDivCleanC3] at hIs <;>
          decide
      hlcDeleteLeavesMono := by
        intro op hOp leaves hPay lid hLid leaf hLeaf hId
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hLeaf
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
            exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3] at hPay
        subst hPay
        simp at hLid; subst hLid
        rcases hLeaf with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [Operation.opId, exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin,
            exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
            exDivCleanC3] at hId
        decide
      hlcCommentObservedMono := by
        intro op hOp cid body obs hPay rid hRid ref hRef hId
        simp only [exDivOps, List.mem_cons, List.not_mem_nil, or_false] at hOp hRef
        rcases hOp with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
          simp [exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin, exDivDescWin, exDivBlk,
            exDivDelB, exDivC1, exDivC2, exDivDismissC2, exDivCleanC3] at hPay
        · rcases hPay with ⟨_, _, rfl⟩
          simp only [List.mem_cons, List.not_mem_nil, or_false] at hRid
          rcases hRid with rfl | rfl <;>
            (rcases hRef with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
              simp [Operation.opId, exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin,
                exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
                exDivCleanC3] at hId <;>
              decide)
        · rcases hPay with ⟨_, _, rfl⟩
          simp only [List.mem_cons, List.not_mem_nil, or_false] at hRid
          rcases hRid with rfl | rfl <;>
            (rcases hRef with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
              simp [Operation.opId, exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin,
                exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
                exDivCleanC3] at hId <;>
              decide)
        · rcases hPay with ⟨_, _, rfl⟩
          simp only [List.mem_cons, List.not_mem_nil, or_false] at hRid
          rcases hRid with rfl | rfl <;>
            (rcases hRef with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
              simp [Operation.opId, exDivCreateA, exDivCreateB, exDivPrioLose, exDivPrioWin,
                exDivDescWin, exDivBlk, exDivDelB, exDivC1, exDivC2, exDivDismissC2,
                exDivCleanC3] at hId <;>
              decide) }

-- `c1` reports Part 1 losing priority, Part 1 deleted blocker, and Part 2 unobserved earlier desc;
-- `c2` is cleared to `[]` by `op-dismiss-c2`; `c3` is a clean-history comment (`[]`).
private theorem exDiv_winningPath_title :
    (reduceFieldSlot exDivOps "PRJ-aaaaaa" "op-create-a" .title).winningPath = [] := by
  unfold reduceFieldSlot reduceSlot winningPath
  rw [show fieldSlotOps exDivOps "PRJ-aaaaaa" .title = [] from by decide]
  rfl

private theorem exDiv_winningPath_ac :
    (reduceFieldSlot exDivOps "PRJ-aaaaaa" "op-create-a" .acceptanceCriteria).winningPath = [] := by
  unfold reduceFieldSlot reduceSlot winningPath
  rw [show fieldSlotOps exDivOps "PRJ-aaaaaa" .acceptanceCriteria = [] from by decide]
  rfl

private theorem exDiv_winningPath_parent :
    (reduceFieldSlot exDivOps "PRJ-aaaaaa" "op-create-a" .parent).winningPath = [] := by
  unfold reduceFieldSlot reduceSlot winningPath
  rw [show fieldSlotOps exDivOps "PRJ-aaaaaa" .parent = [] from by decide]
  rfl

private theorem exDiv_winningPath_state :
    (reduceStateSlot exDivOps "PRJ-aaaaaa" "op-create-a").winningPath = [] := by
  unfold reduceStateSlot reduceSlot winningPath
  rw [show stateSlotOps exDivOps "PRJ-aaaaaa" = [] from by decide,
    show isClosedTicket exDivOps "PRJ-aaaaaa" = false from by decide]
  rfl

private def exDivPrioLoseSlot : SlotOp FieldPayload :=
  { stamp := exDivPrioLose.stamp, causalParent := exDivPrioLose.causalParent,
    payload := .priority .p0 }

private def exDivPrioWinSlot : SlotOp FieldPayload :=
  { stamp := exDivPrioWin.stamp, causalParent := exDivPrioWin.causalParent,
    payload := .priority .p3 }

private def exDivDescWinSlot : SlotOp FieldPayload :=
  { stamp := exDivDescWin.stamp, causalParent := exDivDescWin.causalParent,
    payload := .description "Updated description" }

private theorem exDiv_winningPath_prio :
    (reduceFieldSlot exDivOps "PRJ-aaaaaa" "op-create-a" .priority).winningPath =
      [exDivPrioWinSlot] := by
  unfold reduceFieldSlot reduceSlot winningPath
  have hOps : fieldSlotOps exDivOps "PRJ-aaaaaa" .priority =
      [exDivPrioLoseSlot, exDivPrioWinSlot] := by decide
  rw [hOps]
  have hMax :
      maxByStamp (competingChildren [exDivPrioLoseSlot, exDivPrioWinSlot] (some "op-create-a")) =
        some exDivPrioWinSlot := by decide
  rw [hMax]
  dsimp only
  rw [winningPathFrom.eq_1]
  have hNext :
      maxByStamp (strictCompetingChildren [exDivPrioLoseSlot, exDivPrioWinSlot] exDivPrioWinSlot) =
        none := by decide
  rw [hNext]

private theorem exDiv_winningPath_desc :
    (reduceFieldSlot exDivOps "PRJ-aaaaaa" "op-create-a" .description).winningPath =
      [exDivDescWinSlot] := by
  unfold reduceFieldSlot reduceSlot winningPath
  have hOps : fieldSlotOps exDivOps "PRJ-aaaaaa" .description = [exDivDescWinSlot] := by decide
  rw [hOps]
  have hMax :
      maxByStamp (competingChildren [exDivDescWinSlot] (some "op-create-a")) =
        some exDivDescWinSlot := by decide
  rw [hMax]
  dsimp only
  rw [winningPathFrom.eq_1]
  have hNext :
      maxByStamp (strictCompetingChildren [exDivDescWinSlot] exDivDescWinSlot) = none := by decide
  rw [hNext]

private theorem exDiv_chain_createA :
    bundleAncestorChainFrom exDivOps exDivCreateA = ["op-create-a"] := by
  rw [bundleAncestorChainFrom.eq_1]
  rfl

private theorem exDiv_chain_blk :
    bundleAncestorChainFrom exDivOps exDivBlk = ["op-blk"] := by
  rw [bundleAncestorChainFrom.eq_1]
  rfl

private theorem exDiv_chain_p0 :
    bundleAncestorChainFrom exDivOps exDivPrioLose = ["op-p0", "op-create-a"] := by
  rw [bundleAncestorChainFrom.eq_1]
  have hPar : exDivPrioLose.causalParent = some "op-create-a" := rfl
  have hLook : lookupBundleOp exDivOps "op-create-a" = some exDivCreateA := by decide
  have hLt : exDivCreateA.hlc < exDivPrioLose.hlc := by decide
  rw [hPar]
  dsimp only
  rw [hLook]
  simp only [hLt, ↓reduceDIte, exDiv_chain_createA]
  rfl

private theorem exDiv_chain_p3 :
    bundleAncestorChainFrom exDivOps exDivPrioWin = ["op-p3", "op-create-a"] := by
  rw [bundleAncestorChainFrom.eq_1]
  have hPar : exDivPrioWin.causalParent = some "op-create-a" := rfl
  have hLook : lookupBundleOp exDivOps "op-create-a" = some exDivCreateA := by decide
  have hLt : exDivCreateA.hlc < exDivPrioWin.hlc := by decide
  rw [hPar]
  dsimp only
  rw [hLook]
  simp only [hLt, ↓reduceDIte, exDiv_chain_createA]
  rfl

private theorem exDiv_chain_desc :
    bundleAncestorChainFrom exDivOps exDivDescWin = ["op-desc", "op-create-a"] := by
  rw [bundleAncestorChainFrom.eq_1]
  have hPar : exDivDescWin.causalParent = some "op-create-a" := rfl
  have hLook : lookupBundleOp exDivOps "op-create-a" = some exDivCreateA := by decide
  have hLt : exDivCreateA.hlc < exDivDescWin.hlc := by decide
  rw [hPar]
  dsimp only
  rw [hLook]
  simp only [hLt, ↓reduceDIte, exDiv_chain_createA]
  rfl

example :
    computePossiblyDivergedSlots exDivOps "PRJ-aaaaaa" "op-create-a" exDivC1 =
        ["blocking:PRJ-bbbbbb", "field:description", "field:priority"] ∧
      computePossiblyDivergedSlots exDivOps "PRJ-aaaaaa" "op-create-a" exDivC2 = [] ∧
      computePossiblyDivergedSlots exDivOps "PRJ-aaaaaa" "op-create-a" exDivCleanC3 = [] := by
  have hObs1 : obsOpIds exDivOps ["op-blk", "op-p0"] = ["op-blk", "op-create-a", "op-p0"] := by
    unfold obsOpIds
    simp only [List.flatMap_cons, List.flatMap_nil, List.append_nil]
    rw [show lookupBundleOp exDivOps "op-blk" = some exDivBlk from by decide,
      show lookupBundleOp exDivOps "op-p0" = some exDivPrioLose from by decide]
    dsimp only
    rw [exDiv_chain_blk, exDiv_chain_p0]
    decide
  have hObs3 : obsOpIds exDivOps ["op-desc", "op-p3"] = ["op-create-a", "op-desc", "op-p3"] := by
    unfold obsOpIds
    simp only [List.flatMap_cons, List.flatMap_nil, List.append_nil]
    rw [show lookupBundleOp exDivOps "op-desc" = some exDivDescWin from by decide,
      show lookupBundleOp exDivOps "op-p3" = some exDivPrioWin from by decide]
    dsimp only
    rw [exDiv_chain_desc, exDiv_chain_p3]
    decide
  refine ⟨?_, ?_, ?_⟩
  · unfold computePossiblyDivergedSlots
    dsimp only [exDivC1]
    have hNotDism : exDivC1.opId ∉ dismissedOpIds exDivOps := by decide
    simp only [exDivC1] at hNotDism
    simp only [hNotDism, ↓reduceIte]
    unfold rawPossiblyDivergedSlots observedDivergedSlots unobservedEarlierDivergedSlots
      unobservedFieldDivergedSlots unobservedLabelDivergedSlots unobservedStateDivergedSlots
      unobservedBlockingDivergedSlots unobservedRelatedDivergedSlots
      divergedSlotForObservedRef opIdOnWinningPath hasUnobservedEarlierWinningWrite
    rw [hObs1]
    simp only [allFieldNames, List.filterMap_cons, List.filterMap_nil,
      show labelKeysForTicket exDivOps "PRJ-aaaaaa" = [] from by decide,
      show isClosedTicket exDivOps "PRJ-aaaaaa" = false from by decide,
      show blockingPairs exDivOps = [⟨"PRJ-aaaaaa", "PRJ-bbbbbb"⟩] from by decide,
      show relatedPairs exDivOps = [] from by decide,
      show lookupBundleOp exDivOps "op-blk" = some exDivBlk from by decide,
      show lookupBundleOp exDivOps "op-p0" = some exDivPrioLose from by decide]
    dsimp only [exDivBlk, exDivPrioLose, FieldPayload.field]
    simp only [
      show Endpoints.peer ⟨"PRJ-aaaaaa", "PRJ-bbbbbb"⟩ "PRJ-aaaaaa" = some "PRJ-bbbbbb" from by decide,
      show isDeletedTicket exDivOps "PRJ-bbbbbb" = true from by decide,
      exDiv_winningPath_title, exDiv_winningPath_desc, exDiv_winningPath_ac,
      exDiv_winningPath_prio, exDiv_winningPath_parent, exDiv_winningPath_state]
    decide
  · exact computePossiblyDivergedSlots_eq_nil_of_dismissed
      (d := exDivDismissC2) (by simp [exDivOps]) rfl rfl
  · unfold computePossiblyDivergedSlots
    dsimp only [exDivCleanC3]
    have hNotDism : exDivCleanC3.opId ∉ dismissedOpIds exDivOps := by decide
    simp only [exDivCleanC3] at hNotDism
    simp only [hNotDism, ↓reduceIte]
    unfold rawPossiblyDivergedSlots observedDivergedSlots unobservedEarlierDivergedSlots
      unobservedFieldDivergedSlots unobservedLabelDivergedSlots unobservedStateDivergedSlots
      unobservedBlockingDivergedSlots unobservedRelatedDivergedSlots
      divergedSlotForObservedRef opIdOnWinningPath hasUnobservedEarlierWinningWrite
    rw [hObs3]
    simp only [allFieldNames, List.filterMap_cons, List.filterMap_nil,
      show labelKeysForTicket exDivOps "PRJ-aaaaaa" = [] from by decide,
      show isClosedTicket exDivOps "PRJ-aaaaaa" = false from by decide,
      show blockingPairs exDivOps = [⟨"PRJ-aaaaaa", "PRJ-bbbbbb"⟩] from by decide,
      show relatedPairs exDivOps = [] from by decide,
      show lookupBundleOp exDivOps "op-desc" = some exDivDescWin from by decide,
      show lookupBundleOp exDivOps "op-p3" = some exDivPrioWin from by decide]
    dsimp only [exDivDescWin, exDivPrioWin, FieldPayload.field]
    simp only [
      show Endpoints.peer ⟨"PRJ-aaaaaa", "PRJ-bbbbbb"⟩ "PRJ-aaaaaa" = some "PRJ-bbbbbb" from by decide,
      show isDeletedTicket exDivOps "PRJ-bbbbbb" = true from by decide,
      exDiv_winningPath_title, exDiv_winningPath_desc, exDiv_winningPath_ac,
      exDiv_winningPath_prio, exDiv_winningPath_parent, exDiv_winningPath_state]
    decide

-- Reversing `exDivOps` yields the exact same `ReducedState` including all `possiblyDivergedSlots`.
example : reduceOps exDivOps = reduceOps exDivOps.reverse :=
  reduceOps_perm exDivOps_valid (List.reverse_perm exDivOps).symm

-- Mixed-case label slot lowercase folding (`reduce-comment-divergence-mixed-case-label-lowercase`).
-- Comment HLC (2500) precedes the winning label write (3000) so Part 2 is empty (`[]`) and ONLY
-- Part 1 triggers `"label:env"`.
private def exMixedLabelLose : Operation :=
  { stamp := { hlc := ⟨2000, 0⟩, replicaId := "r1", opId := "op-lbl-lose" }
    causalParent := some "op-create-a"
    wallTimeMs := 2000
    author := "alice"
    scope := .ticket "PRJ-aaaaaa"
    payload := .labelSet "Env" "dev" }

private def exMixedLabelWin : Operation :=
  { stamp := { hlc := ⟨3000, 0⟩, replicaId := "r2", opId := "op-lbl-win" }
    causalParent := some "op-create-a"
    wallTimeMs := 3000
    author := "bob"
    scope := .ticket "PRJ-aaaaaa"
    payload := .labelSet "env" "prod" }

private def exMixedLabelComment : Operation :=
  { stamp := { hlc := ⟨2500, 0⟩, replicaId := "r1", opId := "op-cmt-lbl" }
    causalParent := some "op-create-a"
    wallTimeMs := 2500
    author := "alice"
    scope := .ticket "PRJ-aaaaaa"
    payload := .commentAdd "PRJ-aaaaaa-c000010" "Observed mixed-case label" ["op-lbl-lose"] }

private def exMixedLabelOps : List Operation :=
  [exMixedLabelComment, exDivCreateA, exMixedLabelLose, exMixedLabelWin]

private def exMixedLabelLoseSlot : SlotOp LabelWrite :=
  { stamp := exMixedLabelLose.stamp, causalParent := exMixedLabelLose.causalParent,
    payload := .set "Env" "dev" }

private def exMixedLabelWinSlot : SlotOp LabelWrite :=
  { stamp := exMixedLabelWin.stamp, causalParent := exMixedLabelWin.causalParent,
    payload := .set "env" "prod" }

example :
    unobservedEarlierDivergedSlots exMixedLabelOps "PRJ-aaaaaa" "op-create-a"
        exMixedLabelComment.hlc ["op-lbl-lose"] (obsOpIds exMixedLabelOps ["op-lbl-lose"]) = [] ∧
      computePossiblyDivergedSlots exMixedLabelOps
        "PRJ-aaaaaa" "op-create-a" exMixedLabelComment = ["label:env"] := by
  have hWinLbl :
      (reduceLabelSlot exMixedLabelOps "PRJ-aaaaaa" "op-create-a" "env").winningPath =
        [exMixedLabelWinSlot] := by
    unfold reduceLabelSlot reduceSlot winningPath
    have hOps : labelSlotOps exMixedLabelOps "PRJ-aaaaaa" "env" =
        [exMixedLabelLoseSlot, exMixedLabelWinSlot] := by decide
    rw [hOps]
    have hMax :
        maxByStamp (competingChildren [exMixedLabelLoseSlot, exMixedLabelWinSlot]
          (some "op-create-a")) = some exMixedLabelWinSlot := by decide
    rw [hMax]
    dsimp only
    rw [winningPathFrom.eq_1]
    have hNext :
        maxByStamp (strictCompetingChildren [exMixedLabelLoseSlot, exMixedLabelWinSlot]
          exMixedLabelWinSlot) = none := by decide
    rw [hNext]
  have hChainA : bundleAncestorChainFrom exMixedLabelOps exDivCreateA = ["op-create-a"] := by
    rw [bundleAncestorChainFrom.eq_1]; rfl
  have hChainLose :
      bundleAncestorChainFrom exMixedLabelOps exMixedLabelLose = ["op-lbl-lose", "op-create-a"] := by
    rw [bundleAncestorChainFrom.eq_1]
    have hPar : exMixedLabelLose.causalParent = some "op-create-a" := rfl
    have hLook : lookupBundleOp exMixedLabelOps "op-create-a" = some exDivCreateA := by decide
    have hLt : exDivCreateA.hlc < exMixedLabelLose.hlc := by decide
    rw [hPar]
    dsimp only
    rw [hLook]
    simp only [hLt, ↓reduceDIte, hChainA]
    rfl
  have hObs : obsOpIds exMixedLabelOps ["op-lbl-lose"] = ["op-create-a", "op-lbl-lose"] := by
    unfold obsOpIds
    simp only [List.flatMap_cons, List.flatMap_nil, List.append_nil]
    rw [show lookupBundleOp exMixedLabelOps "op-lbl-lose" = some exMixedLabelLose from by decide]
    dsimp only
    rw [hChainLose]
    decide
  have hWinTitle : (reduceFieldSlot exMixedLabelOps "PRJ-aaaaaa" "op-create-a" .title).winningPath = [] := by
    unfold reduceFieldSlot reduceSlot winningPath
    rw [show fieldSlotOps exMixedLabelOps "PRJ-aaaaaa" .title = [] from by decide]; rfl
  have hWinDesc : (reduceFieldSlot exMixedLabelOps "PRJ-aaaaaa" "op-create-a" .description).winningPath = [] := by
    unfold reduceFieldSlot reduceSlot winningPath
    rw [show fieldSlotOps exMixedLabelOps "PRJ-aaaaaa" .description = [] from by decide]; rfl
  have hWinAc : (reduceFieldSlot exMixedLabelOps "PRJ-aaaaaa" "op-create-a" .acceptanceCriteria).winningPath = [] := by
    unfold reduceFieldSlot reduceSlot winningPath
    rw [show fieldSlotOps exMixedLabelOps "PRJ-aaaaaa" .acceptanceCriteria = [] from by decide]; rfl
  have hWinPrio : (reduceFieldSlot exMixedLabelOps "PRJ-aaaaaa" "op-create-a" .priority).winningPath = [] := by
    unfold reduceFieldSlot reduceSlot winningPath
    rw [show fieldSlotOps exMixedLabelOps "PRJ-aaaaaa" .priority = [] from by decide]; rfl
  have hWinPar : (reduceFieldSlot exMixedLabelOps "PRJ-aaaaaa" "op-create-a" .parent).winningPath = [] := by
    unfold reduceFieldSlot reduceSlot winningPath
    rw [show fieldSlotOps exMixedLabelOps "PRJ-aaaaaa" .parent = [] from by decide]; rfl
  have hWinState : (reduceStateSlot exMixedLabelOps "PRJ-aaaaaa" "op-create-a").winningPath = [] := by
    unfold reduceStateSlot reduceSlot winningPath
    rw [show stateSlotOps exMixedLabelOps "PRJ-aaaaaa" = [] from by decide,
      show isClosedTicket exMixedLabelOps "PRJ-aaaaaa" = false from by decide]; rfl
  have hPart2Empty :
      unobservedEarlierDivergedSlots exMixedLabelOps "PRJ-aaaaaa" "op-create-a"
        exMixedLabelComment.hlc ["op-lbl-lose"] (obsOpIds exMixedLabelOps ["op-lbl-lose"]) = [] := by
    rw [hObs]
    unfold unobservedEarlierDivergedSlots unobservedFieldDivergedSlots unobservedLabelDivergedSlots
      unobservedStateDivergedSlots unobservedBlockingDivergedSlots unobservedRelatedDivergedSlots
      hasUnobservedEarlierWinningWrite
    simp only [allFieldNames, List.filterMap_cons, List.filterMap_nil,
      show labelKeysForTicket exMixedLabelOps "PRJ-aaaaaa" = ["env"] from by decide,
      show isClosedTicket exMixedLabelOps "PRJ-aaaaaa" = false from by decide,
      show blockingPairs exMixedLabelOps = [] from by decide,
      show relatedPairs exMixedLabelOps = [] from by decide,
      hWinTitle, hWinDesc, hWinAc, hWinPrio, hWinPar, hWinState, hWinLbl]
    decide
  refine ⟨hPart2Empty, ?_⟩
  unfold computePossiblyDivergedSlots
  dsimp only [exMixedLabelComment]
  have hNotDism : exMixedLabelComment.opId ∉ dismissedOpIds exMixedLabelOps := by decide
  simp only [exMixedLabelComment] at hNotDism
  simp only [hNotDism, ↓reduceIte]
  unfold rawPossiblyDivergedSlots
  dsimp only
  change sortUniqueStrings
    (observedDivergedSlots exMixedLabelOps "PRJ-aaaaaa" "op-create-a" ["op-lbl-lose"] ++
      unobservedEarlierDivergedSlots exMixedLabelOps "PRJ-aaaaaa" "op-create-a"
        exMixedLabelComment.hlc ["op-lbl-lose"] (obsOpIds exMixedLabelOps ["op-lbl-lose"])) =
    ["label:env"]
  rw [hPart2Empty]
  unfold observedDivergedSlots divergedSlotForObservedRef opIdOnWinningPath
  simp only [List.filterMap_cons, List.filterMap_nil, List.append_nil,
    show lookupBundleOp exMixedLabelOps "op-lbl-lose" = some exMixedLabelLose from by decide]
  dsimp only [exMixedLabelLose]
  simp only [show asciiLower "Env" = "env" from by decide, hWinLbl]
  decide

-- Closed-ticket HLC-tie scenario: two tied `state_set("closed")` ops earlier than comment.
private def exCloseTie1 : Operation :=
  { stamp := { hlc := ⟨3000, 0⟩, replicaId := "r1", opId := "op-close-1" }
    causalParent := some "op-create-a"
    wallTimeMs := 3000
    author := "alice"
    scope := .ticket "PRJ-aaaaaa"
    payload := .stateSet .closed }

private def exCloseTie2 : Operation :=
  { stamp := { hlc := ⟨3000, 0⟩, replicaId := "r2", opId := "op-close-2" }
    causalParent := some "op-create-a"
    wallTimeMs := 3000
    author := "bob"
    scope := .ticket "PRJ-aaaaaa"
    payload := .stateSet .closed }

private def exCloseCommentUnobs : Operation :=
  { stamp := { hlc := ⟨4000, 0⟩, replicaId := "r3", opId := "op-cmt-unobs" }
    causalParent := some "op-create-a"
    wallTimeMs := 4000
    author := "carol"
    scope := .ticket "PRJ-aaaaaa"
    payload := .commentAdd "PRJ-aaaaaa-c000020" "Did not see closure" [] }

private def exCloseCommentObs : Operation :=
  { stamp := { hlc := ⟨4000, 0⟩, replicaId := "r3", opId := "op-cmt-obs" }
    causalParent := some "op-create-a"
    wallTimeMs := 4000
    author := "carol"
    scope := .ticket "PRJ-aaaaaa"
    payload := .commentAdd "PRJ-aaaaaa-c000021" "Saw losing-stamp tied close" ["op-close-1"] }

private def exCloseTieOps : List Operation :=
  [exDivCreateA, exCloseTie1, exCloseTie2, exCloseCommentUnobs, exCloseCommentObs]

example :
    computePossiblyDivergedSlots exCloseTieOps
        "PRJ-aaaaaa" "op-create-a" exCloseCommentUnobs = ["state"] ∧
      computePossiblyDivergedSlots
        [exDivCreateA, exCloseTie2, exCloseTie1, exCloseCommentUnobs, exCloseCommentObs]
        "PRJ-aaaaaa" "op-create-a" exCloseCommentUnobs = ["state"] ∧
      computePossiblyDivergedSlots exCloseTieOps
        "PRJ-aaaaaa" "op-create-a" exCloseCommentObs = [] := by
  refine ⟨by decide, by decide, ?_⟩
  have hChainA : bundleAncestorChainFrom exCloseTieOps exDivCreateA = ["op-create-a"] := by
    rw [bundleAncestorChainFrom.eq_1]; rfl
  have hChainClose1 :
      bundleAncestorChainFrom exCloseTieOps exCloseTie1 = ["op-close-1", "op-create-a"] := by
    rw [bundleAncestorChainFrom.eq_1]
    have hPar : exCloseTie1.causalParent = some "op-create-a" := rfl
    have hLook : lookupBundleOp exCloseTieOps "op-create-a" = some exDivCreateA := by decide
    have hLt : exDivCreateA.hlc < exCloseTie1.hlc := by decide
    rw [hPar]
    dsimp only
    rw [hLook]
    simp only [hLt, ↓reduceDIte, hChainA]
    rfl
  have hObs : obsOpIds exCloseTieOps ["op-close-1"] = ["op-close-1", "op-create-a"] := by
    unfold obsOpIds
    simp only [List.flatMap_cons, List.flatMap_nil, List.append_nil]
    rw [show lookupBundleOp exCloseTieOps "op-close-1" = some exCloseTie1 from by decide]
    dsimp only
    rw [hChainClose1]
    decide
  unfold computePossiblyDivergedSlots
  dsimp only [exCloseCommentObs]
  have hNotDism : exCloseCommentObs.opId ∉ dismissedOpIds exCloseTieOps := by decide
  simp only [exCloseCommentObs] at hNotDism
  simp only [hNotDism, ↓reduceIte]
  unfold rawPossiblyDivergedSlots observedDivergedSlots unobservedEarlierDivergedSlots
    unobservedFieldDivergedSlots unobservedLabelDivergedSlots unobservedStateDivergedSlots
    unobservedBlockingDivergedSlots unobservedRelatedDivergedSlots
    divergedSlotForObservedRef hasUnobservedEarlierWinningWrite
  rw [hObs]
  simp only [allFieldNames, List.filterMap_cons, List.filterMap_nil,
    show labelKeysForTicket exCloseTieOps "PRJ-aaaaaa" = [] from by decide,
    show isClosedTicket exCloseTieOps "PRJ-aaaaaa" = true from by decide,
    show hasClosedStateInObserved exCloseTieOps "PRJ-aaaaaa" ["op-close-1"] = true from by decide,
    show earliestCloseHlc exCloseTieOps "PRJ-aaaaaa" = some ⟨3000, 0⟩ from by decide,
    show blockingPairs exCloseTieOps = [] from by decide,
    show relatedPairs exCloseTieOps = [] from by decide,
    show lookupBundleOp exCloseTieOps "op-close-1" = some exCloseTie1 from by decide,
    show (reduceFieldSlot exCloseTieOps "PRJ-aaaaaa" "op-create-a" .title).winningPath = [] from by
      unfold reduceFieldSlot reduceSlot winningPath
      rw [show fieldSlotOps exCloseTieOps "PRJ-aaaaaa" .title = [] from by decide]; rfl,
    show (reduceFieldSlot exCloseTieOps "PRJ-aaaaaa" "op-create-a" .description).winningPath = [] from by
      unfold reduceFieldSlot reduceSlot winningPath
      rw [show fieldSlotOps exCloseTieOps "PRJ-aaaaaa" .description = [] from by decide]; rfl,
    show (reduceFieldSlot exCloseTieOps "PRJ-aaaaaa" "op-create-a" .acceptanceCriteria).winningPath = [] from by
      unfold reduceFieldSlot reduceSlot winningPath
      rw [show fieldSlotOps exCloseTieOps "PRJ-aaaaaa" .acceptanceCriteria = [] from by decide]; rfl,
    show (reduceFieldSlot exCloseTieOps "PRJ-aaaaaa" "op-create-a" .priority).winningPath = [] from by
      unfold reduceFieldSlot reduceSlot winningPath
      rw [show fieldSlotOps exCloseTieOps "PRJ-aaaaaa" .priority = [] from by decide]; rfl,
    show (reduceFieldSlot exCloseTieOps "PRJ-aaaaaa" "op-create-a" .parent).winningPath = [] from by
      unfold reduceFieldSlot reduceSlot winningPath
      rw [show fieldSlotOps exCloseTieOps "PRJ-aaaaaa" .parent = [] from by decide]; rfl]
  decide

#print axioms mem_bundleAncestorChainFrom_iff
#print axioms mem_obsOpIds_iff
#print axioms mem_commentObsOpIds_iff
#print axioms commentObsOpIds_eq_of_mem_iff
#print axioms commentObsOpIds_perm
#print axioms obsOpIds_strictlySortedUtf8
#print axioms computePossiblyDivergedSlots_strictlySortedUtf8
#print axioms obsOpIds_eq_of_mem_iff
#print axioms computePossiblyDivergedSlots_eq_of_mem_iff
#print axioms obsOpIds_perm
#print axioms computePossiblyDivergedSlots_perm
#print axioms computePossiblyDivergedSlots_earliestClose_hlc_tie_deterministic
#print axioms mem_computePossiblyDivergedSlots_of_observed_field
#print axioms mem_computePossiblyDivergedSlots_of_observed_labelSet
#print axioms mem_computePossiblyDivergedSlots_of_observed_labelRemove
#print axioms mem_computePossiblyDivergedSlots_of_observed_state
#print axioms mem_computePossiblyDivergedSlots_of_observed_blocking_active_peer
#print axioms mem_computePossiblyDivergedSlots_of_observed_related_active_peer
#print axioms mem_computePossiblyDivergedSlots_of_observed_blocking_deleted_peer
#print axioms mem_computePossiblyDivergedSlots_of_observed_related_deleted_peer
#print axioms mem_computePossiblyDivergedSlots_of_unobserved_field
#print axioms mem_computePossiblyDivergedSlots_of_unobserved_label
#print axioms mem_computePossiblyDivergedSlots_of_unobserved_state_open
#print axioms mem_computePossiblyDivergedSlots_of_unobserved_state_closed
#print axioms mem_computePossiblyDivergedSlots_of_unobserved_blocking
#print axioms mem_computePossiblyDivergedSlots_of_unobserved_related
#print axioms divergedSlotForObservedRef_blocking_deleted_peer
#print axioms divergedSlotForObservedRef_related_deleted_peer
#print axioms unobservedBlockingDivergedSlots_omits_deleted_peer
#print axioms unobservedRelatedDivergedSlots_omits_deleted_peer
#print axioms computePossiblyDivergedSlots_eq_nil_of_dismissed
#print axioms reduceFieldSlot_cons_commentDismiss
#print axioms reduceStateSlot_cons_commentDismiss
#print axioms reduceLabelSlot_cons_commentDismiss
#print axioms reduceBlockingSlot_cons_commentDismiss
#print axioms reduceRelatedSlot_cons_commentDismiss
#print axioms computePossiblyDivergedSlots_cons_branchDismiss_other
#print axioms computePossiblyDivergedSlots_cons_commentDismiss_other
#print axioms reduceCommentsForTicket_cons_commentDismiss
#print axioms reduceTicket_cons_commentDismiss
#print axioms computePossiblyDivergedSlots_eq_nil_of_clean_history
#print axioms mem_obsOpIds_of_winningPath_le_hlc
#print axioms mem_obsOpIds_of_winningPath_end
#print axioms computePossiblyDivergedSlots_eq_nil_of_observing_winning_prefix
#print axioms computePossiblyDivergedSlots_eq_nil_of_observing_winning_ends
#print axioms exDivOps_valid

end Nitpicking.BundleV1
