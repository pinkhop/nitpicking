import Lean.Data.Json
import Nitpicking.BundleV1.Validation
import Nitpicking.BundleV1.Reduce
import Nitpicking.BundleV1.Convergence
import Nitpicking.BundleV1.CommentDivergence

/-!
# Executable Differential Oracle (`bundle-format/v1`)

This module bridges the machine-checked Lean 4 `bundle-format/v1` specification
(`Validation.lean`, `Reduce.lean`, `Convergence.lean`, `CommentDivergence.lean`) to the Go
implementation (`internal/crdt/validate.go`, `internal/crdt/reduce.go`) via a standalone native
executable (`crdt-oracle`) using only Lean 4 core (`Lean.Data.Json`) with zero external
dependencies.

It provides:
1. A total, zero-`partial` computable structural validator (`checkValidOps`, `checkValidBundle`,
   `checkValidMergeUnion`) matching `NPB1-VALID-002`–`004` with exact error-kind classification
   (`prefix_mismatch`, `conflicting_duplicate_op_id`, `ticket_id_collision`,
   `structural_violation`), together with soundness/completeness proofs tying it directly to
   `ValidOps` and `ValidBundle`.
2. Canonical JSON decoding and encoding for single-bundle (`"mode": "bundle"`) and multi-bundle
   merge (`"mode": "merge"`) requests (supporting both single JSON objects and batched JSON arrays
   on `stdin`).
3. A `main` entry point reading JSON from `stdin` and emitting canonical JSON on `stdout`.
-/

namespace Nitpicking.BundleV1

open Lean (Json)

/-! ### 1. Computable Structural Validator & Equivalence Proofs (`NPB1-VALID-002`–`004`) -/

/-- Structural validation error kinds aligned with `internal/crdt/validate.go`. -/
inductive ValidationErrorKind where
  | prefixMismatch
  | conflictingDuplicateOpId
  | ticketIdCollision
  | structuralViolation
  deriving DecidableEq, Repr

/-- Canonical wire string for `ValidationErrorKind`. -/
def ValidationErrorKind.toWireString : ValidationErrorKind → String
  | .prefixMismatch => "prefix_mismatch"
  | .conflictingDuplicateOpId => "conflicting_duplicate_op_id"
  | .ticketIdCollision => "ticket_id_collision"
  | .structuralViolation => "structural_violation"

/-- Failure payload returned by the computable structural validator. -/
structure ValidationFailure where
  kind : ValidationErrorKind
  message : String
  deriving DecidableEq, Repr

/-- Computable check for strictly ascending unsigned UTF-8 byte order (`StrictlySortedUtf8`). -/
def isStrictlySortedUtf8 : List String → Bool
  | [] => true
  | [_] => true
  | a :: b :: rest => decide (utf8Lt a b) && isStrictlySortedUtf8 (b :: rest)

theorem isStrictlySortedUtf8_eq_true_iff :
    ∀ xs : List String, isStrictlySortedUtf8 xs = true ↔ StrictlySortedUtf8 xs
  | [] => by simp [isStrictlySortedUtf8, StrictlySortedUtf8]
  | [_] => by simp [isStrictlySortedUtf8, StrictlySortedUtf8]
  | a :: b :: rest => by
    unfold isStrictlySortedUtf8 StrictlySortedUtf8
    rw [Bool.and_eq_true, decide_eq_true_eq, isStrictlySortedUtf8_eq_true_iff (b :: rest)]
    unfold StrictlySortedUtf8
    constructor
    · rintro ⟨hAB, hPair⟩
      have hBRel := (List.pairwise_cons.mp hPair).1
      refine List.pairwise_cons.mpr ⟨?_, hPair⟩
      intro z hz
      cases hz with
      | head => exact hAB
      | tail _ hTail => exact utf8Lt_trans hAB (hBRel z hTail)
    · intro hPair
      have hARel := (List.pairwise_cons.mp hPair).1
      have hTail := (List.pairwise_cons.mp hPair).2
      exact ⟨hARel b (List.Mem.head rest), hTail⟩

/-- Computable check for `OpDomainValid` (`NPB1-VALID-001` item 2). -/
def checkOpDomainValid (op : Operation) : Bool :=
  match op.payload, op.scope with
  | .ticketCreate _ _ _ _ state parent, .ticket tid =>
    decide (state ≠ .closed) && decide (parent ≠ some tid)
  | .fieldUpdate (.parent p), .ticket tid =>
    decide (p ≠ some tid)
  | .fieldUpdate _, .ticket _ => true
  | .stateSet _, .ticket _ => true
  | .ticketDelete leaves, .ticket _ =>
    !leaves.isEmpty && isStrictlySortedUtf8 leaves
  | .labelSet _ _, .ticket _ => true
  | .labelRemove _, .ticket _ => true
  | .blockingSet _, .pair ep =>
    decide (utf8Lt ep.ticketA ep.ticketB)
  | .relatedSet _, .pair ep =>
    decide (utf8Lt ep.ticketA ep.ticketB)
  | .commentAdd _ _ obs, .ticket _ =>
    isStrictlySortedUtf8 obs
  | .branchDismiss, .none => true
  | _, _ => false

theorem checkOpDomainValid_eq_true_iff (op : Operation) :
    checkOpDomainValid op = true ↔ OpDomainValid op := by
  unfold checkOpDomainValid OpDomainValid
  cases op.payload <;> cases op.scope
  all_goals
    try simp [Bool.and_eq_true, isStrictlySortedUtf8_eq_true_iff]
  · rename_i upd _
    cases upd <;> simp

/-- Computable check for `ValidParentForOp` (`NPB1-VALID-002` item 4). -/
def checkValidParentForOp (op p : Operation) : Bool :=
  match op.payload, p.payload with
  | .fieldUpdate _, .ticketCreate _ _ _ _ _ _ => true
  | .fieldUpdate upd, .fieldUpdate pUpd => decide (pUpd.field = upd.field)
  | .stateSet _, .ticketCreate _ _ _ _ _ _ => true
  | .stateSet _, .stateSet pState => decide (pState ≠ .closed)
  | .ticketDelete _, .ticketCreate _ _ _ _ _ _ => true
  | .ticketDelete _, .stateSet _ => true
  | .labelSet _ _, .ticketCreate _ _ _ _ _ _ => true
  | .labelSet k _, .labelSet pk _ => decide (asciiLower pk = asciiLower k)
  | .labelSet k _, .labelRemove pk => decide (asciiLower pk = asciiLower k)
  | .labelRemove k, .labelSet pk _ => decide (asciiLower pk = asciiLower k)
  | .blockingSet d, .blockingSet pd => decide (pd ≠ d)
  | .relatedSet s, .relatedSet ps => decide (ps ≠ s)
  | .commentAdd _ _ _, .ticketCreate _ _ _ _ _ _ => true
  | .branchDismiss, .fieldUpdate _ => true
  | .branchDismiss, .stateSet _ => true
  | .branchDismiss, .labelSet _ _ => true
  | .branchDismiss, .labelRemove _ => true
  | .branchDismiss, .blockingSet _ => true
  | .branchDismiss, .relatedSet _ => true
  | .branchDismiss, .commentAdd _ _ _ => true
  | _, _ => false

theorem checkValidParentForOp_eq_true_iff (op p : Operation) :
    checkValidParentForOp op p = true ↔ ValidParentForOp op p := by
  unfold checkValidParentForOp ValidParentForOp
  cases op.payload <;> cases p.payload <;> simp

/-- Computable check for `OpMatchesPrefix` (`NPB1-VALID-001` item 2). -/
def checkOpMatchesPrefix (bundlePrefix : String) (op : Operation) : Bool :=
  let scopeOk :=
    match op.scope with
    | .ticket tid => idMatchesPrefix bundlePrefix tid
    | .pair ep => idMatchesPrefix bundlePrefix ep.ticketA && idMatchesPrefix bundlePrefix ep.ticketB
    | .none => true
  let payloadOk :=
    match op.payload with
    | .ticketCreate _ _ _ _ _ (some parentTid) => idMatchesPrefix bundlePrefix parentTid
    | .fieldUpdate (.parent (some parentTid)) => idMatchesPrefix bundlePrefix parentTid
    | .commentAdd cid _ _ => idMatchesPrefix bundlePrefix cid
    | _ => true
  scopeOk && payloadOk

theorem checkOpMatchesPrefix_eq_true_iff (bundlePrefix : String) (op : Operation) :
    checkOpMatchesPrefix bundlePrefix op = true ↔ OpMatchesPrefix bundlePrefix op := by
  unfold checkOpMatchesPrefix OpMatchesPrefix
  rw [Bool.and_eq_true]
  refine and_congr ?_ ?_
  · cases op.scope <;> simp [Bool.and_eq_true]
  · cases hPay : op.payload with
    | ticketCreate _ _ _ _ _ par =>
      cases par <;> simp
    | fieldUpdate upd =>
      cases upd with
      | parent par => cases par <;> simp
      | _ => simp
    | commentAdd _ _ _ => simp
    | _ => simp

/-- Computable check for `NoConflictingBundleOpId` (`NPB1-VALID-003`). -/
def hasNoConflictingOpId (ops : List Operation) : Bool :=
  ops.all fun a => ops.all fun b => decide (a.opId = b.opId → a = b)

theorem hasNoConflictingOpId_eq_true_iff (ops : List Operation) :
    hasNoConflictingOpId ops = true ↔ NoConflictingBundleOpId ops := by
  unfold hasNoConflictingOpId NoConflictingBundleOpId
  simp only [List.all_eq_true, decide_eq_true_eq]

/-- Computable check for `UniqueBundleOpIds`. -/
def hasUniqueOpIds : List Operation → Bool
  | [] => true
  | x :: xs => !(xs.any fun y => decide (y.opId = x.opId)) && hasUniqueOpIds xs

theorem hasUniqueOpIds_eq_true_iff :
    ∀ ops : List Operation, hasUniqueOpIds ops = true ↔ UniqueBundleOpIds ops
  | [] => by simp [hasUniqueOpIds, UniqueBundleOpIds]
  | x :: xs => by
    unfold hasUniqueOpIds UniqueBundleOpIds
    simp only [Bool.and_eq_true, Bool.not_eq_true', List.any_eq_false, decide_eq_true_eq,
      List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and]
    rw [hasUniqueOpIds_eq_true_iff xs]
    rfl

/-- Computable check for `ValidOps.rootNullability` (`NPB1-VALID-002` item 1). -/
def checkRootNullability (ops : List Operation) : Bool :=
  ops.all fun op =>
    match op.payload with
    | .ticketCreate _ _ _ _ _ _ => op.causalParent.isNone
    | .blockingSet d =>
      match op.causalParent with
      | none => decide (d ≠ .none)
      | some _ => true
    | .relatedSet s =>
      match op.causalParent with
      | none => decide (s = .present)
      | some _ => true
    | _ => op.causalParent.isSome

theorem checkRootNullability_eq_true_iff (ops : List Operation) :
    checkRootNullability ops = true ↔
      ∀ op ∈ ops,
        match op.payload with
        | .ticketCreate _ _ _ _ _ _ => op.causalParent = none
        | .blockingSet d => op.causalParent = none → d ≠ .none
        | .relatedSet s => op.causalParent = none → s = .present
        | _ => op.causalParent ≠ none := by
  unfold checkRootNullability
  rw [List.all_eq_true]
  refine forall_congr' fun op => imp_congr_right fun _ => ?_
  cases op.payload <;> cases op.causalParent <;> simp

/-- Computable check for `ValidOps.uniqueTicketCreate` (`NPB1-VALID-002` item 1). -/
def checkUniqueTicketCreate (ops : List Operation) : Bool :=
  ops.all fun a =>
    match a.scope, a.payload with
    | .ticket tid, .ticketCreate _ _ _ _ _ _ =>
      ops.all fun b => decide (b.isTicketCreateFor tid = true → a = b)
    | _, _ => true

theorem checkUniqueTicketCreate_eq_true_iff (ops : List Operation) :
    checkUniqueTicketCreate ops = true ↔
      ∀ a ∈ ops, ∀ b ∈ ops, ∀ tid,
        a.isTicketCreateFor tid = true → b.isTicketCreateFor tid = true → a = b := by
  unfold checkUniqueTicketCreate
  simp only [List.all_eq_true]
  constructor
  · intro h a ha b hb tid haCreate hbCreate
    have hA := h a ha
    cases hS : a.scope <;> cases hP : a.payload <;>
      simp [Operation.isTicketCreateFor, hS, hP] at haCreate hA
    subst haCreate
    exact of_decide_eq_true (hA b hb) hbCreate
  · intro h a ha
    cases hS : a.scope <;> cases hP : a.payload <;> try rfl
    rename_i tid _ _ _ _ _ _
    simp only [List.all_eq_true, decide_eq_true_eq]
    intro b hb hbCreate
    exact h a ha b hb tid (by simp [Operation.isTicketCreateFor, hS, hP]) hbCreate

/-- Computable check for `ValidOps.parentExists` (`NPB1-VALID-002` item 2). -/
def checkParentExists (ops : List Operation) : Bool :=
  ops.all fun op =>
    match op.causalParent with
    | none => true
    | some pid => ops.any fun p => decide (p.opId = pid)

theorem checkParentExists_eq_true_iff (ops : List Operation) :
    checkParentExists ops = true ↔
      ∀ op ∈ ops, ∀ pid, op.causalParent = some pid → ∃ p ∈ ops, p.opId = pid := by
  unfold checkParentExists
  simp only [List.all_eq_true]
  constructor
  · intro h op hOp pid hPar
    have hO := h op hOp
    rw [hPar] at hO
    rcases List.any_eq_true.mp hO with ⟨p, hpMem, hpId⟩
    exact ⟨p, hpMem, of_decide_eq_true hpId⟩
  · intro h op hOp
    cases hPar : op.causalParent with
    | none => rfl
    | some pid =>
      rcases h op hOp pid hPar with ⟨p, hpMem, hpId⟩
      exact List.any_eq_true.mpr ⟨p, hpMem, decide_eq_true hpId⟩

/-- Computable check for `ValidOps.parentScope` (`NPB1-VALID-002` item 2). -/
def checkParentScope (ops : List Operation) : Bool :=
  ops.all fun op =>
    ops.all fun p =>
      if op.causalParent = some p.opId then
        match op.scope with
        | .ticket tid => decide (p.scope = .ticket tid)
        | .pair ep => decide (p.opType = op.opType ∧ p.scope = .pair ep)
        | .none => true
      else true

theorem checkParentScope_eq_true_iff (ops : List Operation) :
    checkParentScope ops = true ↔
      ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId →
        match op.scope with
        | .ticket tid => p.scope = .ticket tid
        | .pair ep => p.opType = op.opType ∧ p.scope = .pair ep
        | .none => True := by
  unfold checkParentScope
  simp only [List.all_eq_true]
  refine forall_congr' fun op => imp_congr_right fun _ =>
    forall_congr' fun p => imp_congr_right fun _ => ?_
  by_cases hPar : op.causalParent = some p.opId
  · simp only [hPar, ite_true, true_implies]
    cases op.scope <;> simp
  · simp [hPar]

/-- Computable check for `ValidOps.parentTypeValid` (`NPB1-VALID-002` item 4). -/
def checkParentTypeValid (ops : List Operation) : Bool :=
  ops.all fun op =>
    ops.all fun p =>
      if op.causalParent = some p.opId then checkValidParentForOp op p else true

theorem checkParentTypeValid_eq_true_iff (ops : List Operation) :
    checkParentTypeValid ops = true ↔
      ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId → ValidParentForOp op p := by
  unfold checkParentTypeValid
  simp only [List.all_eq_true]
  refine forall_congr' fun op => imp_congr_right fun _ =>
    forall_congr' fun p => imp_congr_right fun _ => ?_
  by_cases hPar : op.causalParent = some p.opId
  · simp [hPar, checkValidParentForOp_eq_true_iff]
  · simp [hPar]

/-- Computable check for `ValidOps.endpointsExist` (`NPB1-VALID-002` item 5). -/
def checkEndpointsExist (ops : List Operation) : Bool :=
  ops.all fun op =>
    match op.scope with
    | .pair ep =>
      (ops.any fun tc => tc.isTicketCreateFor ep.ticketA) &&
      (ops.any fun tc => tc.isTicketCreateFor ep.ticketB)
    | _ => true

theorem checkEndpointsExist_eq_true_iff (ops : List Operation) :
    checkEndpointsExist ops = true ↔
      ∀ op ∈ ops, ∀ ep, op.scope = .pair ep →
        (∃ tcA ∈ ops, tcA.isTicketCreateFor ep.ticketA = true) ∧
        (∃ tcB ∈ ops, tcB.isTicketCreateFor ep.ticketB = true) := by
  unfold checkEndpointsExist
  simp only [List.all_eq_true]
  constructor
  · intro h op hOp ep hScope
    have hO := h op hOp
    rw [hScope, Bool.and_eq_true, List.any_eq_true, List.any_eq_true] at hO
    exact hO
  · intro h op hOp
    cases hScope : op.scope with
    | pair ep =>
      rw [Bool.and_eq_true, List.any_eq_true, List.any_eq_true]
      exact h op hOp ep hScope
    | _ => rfl

/-- Computable check for `ValidOps.hlcParentMono` (`NPB1-VALID-002` item 7). -/
def checkHlcParentMono (ops : List Operation) : Bool :=
  ops.all fun op =>
    ops.all fun p =>
      if op.causalParent = some p.opId then decide (p.hlc < op.hlc) else true

theorem checkHlcParentMono_eq_true_iff (ops : List Operation) :
    checkHlcParentMono ops = true ↔
      ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId → p.hlc < op.hlc := by
  unfold checkHlcParentMono
  simp only [List.all_eq_true]
  refine forall_congr' fun op => imp_congr_right fun _ =>
    forall_congr' fun p => imp_congr_right fun _ => ?_
  by_cases hPar : op.causalParent = some p.opId
  · simp [hPar]
  · simp [hPar]

/-- Computable check for `ValidOps.hlcEndpointsMono` (`NPB1-VALID-002` item 7). -/
def checkHlcEndpointsMono (ops : List Operation) : Bool :=
  ops.all fun op =>
    match op.scope with
    | .pair ep =>
      ops.all fun tc =>
        if tc.isTicketCreateFor ep.ticketA || tc.isTicketCreateFor ep.ticketB then
          decide (tc.hlc < op.hlc)
        else true
    | _ => true

theorem checkHlcEndpointsMono_eq_true_iff (ops : List Operation) :
    checkHlcEndpointsMono ops = true ↔
      ∀ op ∈ ops, ∀ ep, op.scope = .pair ep →
        ∀ tc ∈ ops, (tc.isTicketCreateFor ep.ticketA = true ∨ tc.isTicketCreateFor ep.ticketB = true) →
          tc.hlc < op.hlc := by
  unfold checkHlcEndpointsMono
  simp only [List.all_eq_true]
  constructor
  · intro h op hOp ep hScope tc hTc hCreate
    have hO := h op hOp
    rw [hScope] at hO
    have hC := List.all_eq_true.mp hO tc hTc
    have hOr : (tc.isTicketCreateFor ep.ticketA || tc.isTicketCreateFor ep.ticketB) = true :=
      Bool.or_eq_true_iff.mpr hCreate
    simp only [hOr, ite_true, decide_eq_true_eq] at hC
    exact hC
  · intro h op hOp
    cases hScope : op.scope with
    | pair ep =>
      rw [List.all_eq_true]
      intro tc hTc
      by_cases hOr : (tc.isTicketCreateFor ep.ticketA || tc.isTicketCreateFor ep.ticketB) = true
      · simp only [hOr, ite_true, decide_eq_true_eq]
        exact h op hOp ep hScope tc hTc (Bool.or_eq_true_iff.mp hOr)
      · simp [hOr]
    | _ => rfl

/-- Computable check for `ValidOps.hlcDeleteLeavesMono` (`NPB1-VALID-002` item 7). -/
def checkHlcDeleteLeavesMono (ops : List Operation) : Bool :=
  ops.all fun op =>
    match op.payload with
    | .ticketDelete leaves =>
      leaves.all fun lid =>
        ops.all fun leaf =>
          if leaf.opId = lid then decide (leaf.hlc < op.hlc) else true
    | _ => true

theorem checkHlcDeleteLeavesMono_eq_true_iff (ops : List Operation) :
    checkHlcDeleteLeavesMono ops = true ↔
      ∀ op ∈ ops, ∀ leaves, op.payload = .ticketDelete leaves →
        ∀ lid ∈ leaves, ∀ leaf ∈ ops, leaf.opId = lid → leaf.hlc < op.hlc := by
  unfold checkHlcDeleteLeavesMono
  simp only [List.all_eq_true]
  constructor
  · intro h op hOp leaves hPay lid hLid leaf hLeaf hId
    have hO := h op hOp
    rw [hPay] at hO
    have hL := List.all_eq_true.mp (List.all_eq_true.mp hO lid hLid) leaf hLeaf
    simp only [hId, ite_true, decide_eq_true_eq] at hL
    exact hL
  · intro h op hOp
    cases hPay : op.payload with
    | ticketDelete leaves =>
      simp only [List.all_eq_true]
      intro lid hLid leaf hLeaf
      by_cases hId : leaf.opId = lid
      · simp only [hId, ite_true, decide_eq_true_eq]
        exact h op hOp leaves hPay lid hLid leaf hLeaf hId
      · simp [hId]
    | _ => rfl

/-- Computable check for `ValidOps.hlcCommentObservedMono` (`NPB1-VALID-002` item 7). -/
def checkHlcCommentObservedMono (ops : List Operation) : Bool :=
  ops.all fun op =>
    match op.payload with
    | .commentAdd _ _ obs =>
      obs.all fun rid =>
        ops.all fun ref =>
          if ref.opId = rid then decide (ref.hlc < op.hlc) else true
    | _ => true

theorem checkHlcCommentObservedMono_eq_true_iff (ops : List Operation) :
    checkHlcCommentObservedMono ops = true ↔
      ∀ op ∈ ops, ∀ cid body obs, op.payload = .commentAdd cid body obs →
        ∀ rid ∈ obs, ∀ ref ∈ ops, ref.opId = rid → ref.hlc < op.hlc := by
  unfold checkHlcCommentObservedMono
  simp only [List.all_eq_true]
  constructor
  · intro h op hOp cid body obs hPay rid hRid ref hRef hId
    have hO := h op hOp
    rw [hPay] at hO
    have hR := List.all_eq_true.mp (List.all_eq_true.mp hO rid hRid) ref hRef
    simp only [hId, ite_true, decide_eq_true_eq] at hR
    exact hR
  · intro h op hOp
    cases hPay : op.payload with
    | commentAdd cid body obs =>
      simp only [List.all_eq_true]
      intro rid hRid ref hRef
      by_cases hId : ref.opId = rid
      · simp only [hId, ite_true, decide_eq_true_eq]
        exact h op hOp cid body obs hPay rid hRid ref hRef hId
      · simp [hId]
    | _ => rfl

/--
Auxiliary characterization of `bundleAncestorChainFrom` requiring only `UniqueBundleOpIds`,
`parentExists`, and `hlcParentMono` so `checkDeleteLeavesReachable` can reuse it before full
`ValidOps` is established.
-/
theorem mem_bundleAncestorChainFrom_iff_of_hlcMono_aux {ops : List Operation}
    (hUniq : UniqueBundleOpIds ops)
    (hParExists : ∀ op ∈ ops, ∀ pid, op.causalParent = some pid → ∃ p ∈ ops, p.opId = pid)
    (hHlcMono : ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId → p.hlc < op.hlc) :
    ∀ n (cur : Operation),
      (bundleStrictlyBefore ops cur.hlc).length ≤ n → cur ∈ ops → ∀ oid,
      oid ∈ bundleAncestorChainFrom ops cur ↔
        ∃ a ∈ ops, a.opId = oid ∧ BundleAncestorOrSelf ops a cur := by
  intro n
  induction n with
  | zero =>
    intro cur hLen hCur oid
    cases hPar : cur.causalParent with
    | none =>
      unfold bundleAncestorChainFrom
      rw [hPar]
      simp only [List.mem_singleton]
      constructor
      · intro hEq
        exact ⟨cur, hCur, hEq.symm, Or.inl ⟨hCur, rfl⟩⟩
      · rintro ⟨a, haMem, haId, hAncestor⟩
        cases hAncestor with
        | inl hSelf => rw [← haId, hSelf.2]
        | inr hStrict =>
          cases hStrict with
          | single hEdge => have hE := hEdge.2.2; rw [hPar] at hE; cases hE
          | trans hEdge _ => have hE := hEdge.2.2; rw [hPar] at hE; cases hE
    | some pid =>
      rcases hParExists cur hCur pid hPar with ⟨p, hpMem, hpId⟩
      have hParP : cur.causalParent = some p.opId := by rw [hPar, hpId]
      have hLt : p.hlc < cur.hlc := hHlcMono cur hCur p hpMem hParP
      have hPos : 0 < (bundleStrictlyBefore ops cur.hlc).length :=
        List.length_pos_of_mem (a := p)
          (List.mem_filter.mpr ⟨hpMem, decide_eq_true hLt⟩)
      omega
  | succ k ih =>
    intro cur hLen hCur oid
    cases hPar : cur.causalParent with
    | none =>
      unfold bundleAncestorChainFrom
      rw [hPar]
      simp only [List.mem_singleton]
      constructor
      · intro hEq
        exact ⟨cur, hCur, hEq.symm, Or.inl ⟨hCur, rfl⟩⟩
      · rintro ⟨a, haMem, haId, hAncestor⟩
        cases hAncestor with
        | inl hSelf => rw [← haId, hSelf.2]
        | inr hStrict =>
          cases hStrict with
          | single hEdge => have hE := hEdge.2.2; rw [hPar] at hE; cases hE
          | trans hEdge _ => have hE := hEdge.2.2; rw [hPar] at hE; cases hE
    | some pid =>
      rcases hParExists cur hCur pid hPar with ⟨p, hpMem, hpId⟩
      have hLook : lookupBundleOp ops pid = some p := by
        rw [← hpId]
        exact lookupBundleOp_eq_some_of_mem hpMem hUniq.noConflicting
      have hParP : cur.causalParent = some p.opId := by rw [hPar, hpId]
      have hLt : p.hlc < cur.hlc := hHlcMono cur hCur p hpMem hParP
      have hDec : (bundleStrictlyBefore ops p.hlc).length <
          (bundleStrictlyBefore ops cur.hlc).length :=
        bundleStrictlyBefore_length_lt hpMem hLt
      have hLenP : (bundleStrictlyBefore ops p.hlc).length ≤ k := by omega
      have hUnfold : bundleAncestorChainFrom ops cur =
          cur.opId :: bundleAncestorChainFrom ops p := by
        conv => lhs; unfold bundleAncestorChainFrom
        rw [hPar]
        dsimp only
        split
        · next hNone => rw [hLook] at hNone; cases hNone
        · next parent hSome =>
          rw [hLook] at hSome
          cases hSome
          simp [hLt]
      rw [hUnfold, List.mem_cons, ih p hLenP hpMem oid]
      constructor
      · intro h
        cases h with
        | inl hSelf => exact ⟨cur, hCur, hSelf.symm, Or.inl ⟨hCur, rfl⟩⟩
        | inr hTail =>
          rcases hTail with ⟨a, haMem, haId, hAncestor⟩
          refine ⟨a, haMem, haId, Or.inr ?_⟩
          have hEdge : BundleParentEdge ops cur p := ⟨hCur, hpMem, hParP⟩
          cases hAncestor with
          | inl hAP => rw [hAP.2]; exact BundleAncestor.single hEdge
          | inr hStrict => exact BundleAncestor.trans hEdge hStrict
      · rintro ⟨a, haMem, haId, hAncestor⟩
        cases hAncestor with
        | inl hSelf => exact Or.inl (by rw [← haId, hSelf.2])
        | inr hStrict =>
          right
          cases hStrict with
          | single hEdge =>
            have hEqId : a.opId = p.opId := Option.some.inj (hEdge.2.2.symm.trans hParP)
            have hAP : a = p := hUniq.eq_of_opId_eq hEdge.2.1 hpMem hEqId
            exact ⟨a, haMem, haId, Or.inl ⟨haMem, hAP⟩⟩
          | trans hEdge hRest =>
            rename_i mid
            have hEqId : mid.opId = p.opId := Option.some.inj (hEdge.2.2.symm.trans hParP)
            have hMidP : mid = p := hUniq.eq_of_opId_eq hEdge.2.1 hpMem hEqId
            rw [hMidP] at hRest
            exact ⟨a, haMem, haId, Or.inr hRest⟩

theorem mem_bundleAncestorChainFrom_iff_of_hlcMono {ops : List Operation}
    (hUniq : UniqueBundleOpIds ops)
    (hParExists : ∀ op ∈ ops, ∀ pid, op.causalParent = some pid → ∃ p ∈ ops, p.opId = pid)
    (hHlcMono : ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId → p.hlc < op.hlc)
    {cur : Operation} (hCur : cur ∈ ops) {oid : String} :
    oid ∈ bundleAncestorChainFrom ops cur ↔
      ∃ a ∈ ops, a.opId = oid ∧ BundleAncestorOrSelf ops a cur :=
  mem_bundleAncestorChainFrom_iff_of_hlcMono_aux hUniq hParExists hHlcMono
    (bundleStrictlyBefore ops cur.hlc).length cur (Nat.le_refl _) hCur oid

/-- Computable check for `ValidOps.deleteLeavesReachable` (`NPB1-VALID-002` item 6). -/
def checkDeleteLeavesReachable (ops : List Operation) : Bool :=
  ops.all fun op =>
    match op.scope, op.payload with
    | .ticket tid, .ticketDelete leaves =>
      let allLeavesValid :=
        leaves.all fun lid =>
          ops.any fun leaf =>
            decide (leaf.opId = lid ∧ leaf.opType ≠ .ticketDelete ∧ leaf.touchesTicket tid = true)
      let parentCovered :=
        match op.causalParent with
        | none => true
        | some pid =>
          leaves.any fun lid =>
            match lookupBundleOp ops lid with
            | none => false
            | some leaf => decide (pid ∈ bundleAncestorChainFrom ops leaf)
      allLeavesValid && parentCovered
    | _, _ => true

theorem checkDeleteLeavesReachable_eq_true_iff {ops : List Operation}
    (hUniq : UniqueBundleOpIds ops)
    (hParExists : ∀ op ∈ ops, ∀ pid, op.causalParent = some pid → ∃ p ∈ ops, p.opId = pid)
    (hHlcMono : ∀ op ∈ ops, ∀ p ∈ ops, op.causalParent = some p.opId → p.hlc < op.hlc) :
    checkDeleteLeavesReachable ops = true ↔
      ∀ op ∈ ops, ∀ tid leaves,
        op.scope = .ticket tid → op.payload = .ticketDelete leaves →
        (∀ lid ∈ leaves, ∃ leaf ∈ ops,
          leaf.opId = lid ∧ leaf.opType ≠ .ticketDelete ∧ leaf.touchesTicket tid = true) ∧
        (∀ pid, op.causalParent = some pid →
          ∃ lid ∈ leaves, ∃ p ∈ ops, ∃ leaf ∈ ops,
            p.opId = pid ∧ leaf.opId = lid ∧ BundleAncestorOrSelf ops p leaf) := by
  unfold checkDeleteLeavesReachable
  simp only [List.all_eq_true]
  constructor
  · intro h op hOp tid leaves hScope hPay
    have hO := h op hOp
    rw [hScope, hPay, Bool.and_eq_true] at hO
    constructor
    · intro lid hLid
      have hLeaf := List.all_eq_true.mp hO.1 lid hLid
      rcases List.any_eq_true.mp hLeaf with ⟨leaf, hLeafMem, hLeafProp⟩
      exact ⟨leaf, hLeafMem, of_decide_eq_true hLeafProp⟩
    · intro pid hPar
      have hCov := hO.2
      rw [hPar] at hCov
      rcases List.any_eq_true.mp hCov with ⟨lid, hLid, hIn⟩
      cases hLook : lookupBundleOp ops lid with
      | none => simp [hLook] at hIn
      | some leaf =>
        simp only [hLook, decide_eq_true_eq] at hIn
        have hLeafMem := lookupBundleOp_mem hLook
        have hLeafId := lookupBundleOp_opId hLook
        rcases (mem_bundleAncestorChainFrom_iff_of_hlcMono hUniq hParExists hHlcMono hLeafMem).mp hIn with
          ⟨p, hpMem, hpId, hAncestor⟩
        exact ⟨lid, hLid, p, hpMem, leaf, hLeafMem, hpId, hLeafId, hAncestor⟩
  · intro h op hOp
    cases hScope : op.scope <;> cases hPay : op.payload <;> try rfl
    rename_i tid leaves
    rcases h op hOp tid leaves hScope hPay with ⟨hLeaves, hCov⟩
    rw [Bool.and_eq_true]
    constructor
    · rw [List.all_eq_true]
      intro lid hLid
      rcases hLeaves lid hLid with ⟨leaf, hLeafMem, hLeafProps⟩
      exact List.any_eq_true.mpr ⟨leaf, hLeafMem, decide_eq_true hLeafProps⟩
    · cases hPar : op.causalParent with
      | none => rfl
      | some pid =>
        rcases hCov pid hPar with ⟨lid, hLid, p, hpMem, leaf, hLeafMem, hpId, hLeafId, hAncestor⟩
        refine List.any_eq_true.mpr ⟨lid, hLid, ?_⟩
        have hLook : lookupBundleOp ops lid = some leaf := by
          rw [← hLeafId]
          exact lookupBundleOp_eq_some_of_mem hLeafMem hUniq.noConflicting
        rw [hLook, decide_eq_true_eq]
        exact (mem_bundleAncestorChainFrom_iff_of_hlcMono hUniq hParExists hHlcMono hLeafMem).mpr
          ⟨p, hpMem, hpId, hAncestor⟩

/-- Computable check for `ValidOps.commentObservedReachable` (`NPB1-VALID-002` item 6). -/
def checkCommentObservedReachable (ops : List Operation) : Bool :=
  ops.all fun op =>
    match op.scope, op.payload with
    | .ticket tid, .commentAdd _ _ obs =>
      obs.all fun rid =>
        ops.any fun ref =>
          decide (ref.opId = rid ∧ ref.isSlotWriter = true ∧ ref.touchesTicket tid = true)
    | _, _ => true

theorem checkCommentObservedReachable_eq_true_iff (ops : List Operation) :
    checkCommentObservedReachable ops = true ↔
      ∀ op ∈ ops, ∀ tid cid body obs,
        op.scope = .ticket tid → op.payload = .commentAdd cid body obs →
        ∀ rid ∈ obs, ∃ ref ∈ ops,
          ref.opId = rid ∧ ref.isSlotWriter = true ∧ ref.touchesTicket tid = true := by
  unfold checkCommentObservedReachable
  simp only [List.all_eq_true]
  constructor
  · intro h op hOp tid cid body obs hScope hPay rid hRid
    have hO := h op hOp
    rw [hScope, hPay] at hO
    have hR := List.all_eq_true.mp hO rid hRid
    rcases List.any_eq_true.mp hR with ⟨ref, hRefMem, hRefProp⟩
    exact ⟨ref, hRefMem, of_decide_eq_true hRefProp⟩
  · intro h op hOp
    cases hScope : op.scope <;> cases hPay : op.payload <;> try rfl
    rename_i tid cid body obs
    rw [List.all_eq_true]
    intro rid hRid
    rcases h op hOp tid cid body obs hScope hPay rid hRid with ⟨ref, hRefMem, hRefProps⟩
    exact List.any_eq_true.mpr ⟨ref, hRefMem, decide_eq_true hRefProps⟩

/--
Total, computable structural validator for a deduplicated operation set (`NPB1-VALID-002`–`003`),
reporting `ticket_id_collision` vs. `structural_violation` in agreement with `internal/crdt/validate.go`.
-/
def checkValidOps (ops : List Operation) : Except ValidationFailure Unit :=
  if !hasUniqueOpIds ops then
    .error ⟨.structuralViolation, "duplicate op_id in deduplicated operation set"⟩
  else if !(ops.all checkOpDomainValid) then
    .error ⟨.structuralViolation, "operation failed structural domain validation"⟩
  else if !checkUniqueTicketCreate ops then
    .error ⟨.ticketIdCollision, "duplicate ticket_create for the same ticket_id"⟩
  else if !checkRootNullability ops then
    .error ⟨.structuralViolation, "causal_parent root nullability violation"⟩
  else if !checkParentExists ops then
    .error ⟨.structuralViolation, "missing causal_parent operation"⟩
  else if !checkParentScope ops then
    .error ⟨.structuralViolation, "causal_parent scope mismatch"⟩
  else if !checkEndpointsExist ops then
    .error ⟨.structuralViolation, "relationship endpoint missing ticket_create"⟩
  else if !checkParentTypeValid ops then
    .error ⟨.structuralViolation, "per-op_type causal_parent constraint violation"⟩
  else if !checkHlcParentMono ops then
    .error ⟨.structuralViolation, "strict HLC monotonicity violated on causal_parent"⟩
  else if !checkHlcEndpointsMono ops then
    .error ⟨.structuralViolation, "strict HLC monotonicity violated on relationship endpoints"⟩
  else if !checkHlcDeleteLeavesMono ops then
    .error ⟨.structuralViolation, "strict HLC monotonicity violated on observed_leaf_ops"⟩
  else if !checkHlcCommentObservedMono ops then
    .error ⟨.structuralViolation, "strict HLC monotonicity violated on observed_slot_ops"⟩
  else if !checkDeleteLeavesReachable ops then
    .error ⟨.structuralViolation, "ticket_delete observed_leaf_ops reachability violation"⟩
  else if !checkCommentObservedReachable ops then
    .error ⟨.structuralViolation, "comment_add observed_slot_ops reachability violation"⟩
  else
    .ok ()

/-- Soundness and completeness of `checkValidOps` against `ValidOps`. -/
theorem checkValidOps_eq_ok_iff (ops : List Operation) :
    checkValidOps ops = .ok () ↔ ValidOps ops := by
  unfold checkValidOps
  constructor
  · intro h
    by_cases h1 : hasUniqueOpIds ops = true
    · simp only [h1, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
      by_cases h2 : (ops.all checkOpDomainValid) = true
      · simp only [h2, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
        by_cases h3 : checkUniqueTicketCreate ops = true
        · simp only [h3, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
          by_cases h4 : checkRootNullability ops = true
          · simp only [h4, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
            by_cases h5 : checkParentExists ops = true
            · simp only [h5, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
              by_cases h6 : checkParentScope ops = true
              · simp only [h6, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
                by_cases h7 : checkEndpointsExist ops = true
                · simp only [h7, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
                  by_cases h8 : checkParentTypeValid ops = true
                  · simp only [h8, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
                    by_cases h9 : checkHlcParentMono ops = true
                    · simp only [h9, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
                      by_cases h10 : checkHlcEndpointsMono ops = true
                      · simp only [h10, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
                        by_cases h11 : checkHlcDeleteLeavesMono ops = true
                        · simp only [h11, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
                          by_cases h12 : checkHlcCommentObservedMono ops = true
                          · simp only [h12, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
                            by_cases h13 : checkDeleteLeavesReachable ops = true
                            · simp only [h13, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
                              by_cases h14 : checkCommentObservedReachable ops = true
                              · have hUniq := (hasUniqueOpIds_eq_true_iff ops).mp h1
                                have hParEx := (checkParentExists_eq_true_iff ops).mp h5
                                have hHlcP := (checkHlcParentMono_eq_true_iff ops).mp h9
                                refine
                                  { uniqueOpId := hUniq
                                    domainValid := fun op hOp =>
                                      (checkOpDomainValid_eq_true_iff op).mp
                                        (List.all_eq_true.mp h2 op hOp)
                                    rootNullability := (checkRootNullability_eq_true_iff ops).mp h4
                                    uniqueTicketCreate := (checkUniqueTicketCreate_eq_true_iff ops).mp h3
                                    parentExists := hParEx
                                    parentScope := (checkParentScope_eq_true_iff ops).mp h6
                                    parentTypeValid := (checkParentTypeValid_eq_true_iff ops).mp h8
                                    endpointsExist := (checkEndpointsExist_eq_true_iff ops).mp h7
                                    deleteLeavesReachable :=
                                      (checkDeleteLeavesReachable_eq_true_iff hUniq hParEx hHlcP).mp h13
                                    commentObservedReachable :=
                                      (checkCommentObservedReachable_eq_true_iff ops).mp h14
                                    hlcParentMono := hHlcP
                                    hlcEndpointsMono := (checkHlcEndpointsMono_eq_true_iff ops).mp h10
                                    hlcDeleteLeavesMono := (checkHlcDeleteLeavesMono_eq_true_iff ops).mp h11
                                    hlcCommentObservedMono := (checkHlcCommentObservedMono_eq_true_iff ops).mp h12 }
                              · simp [h14] at h
                            · simp [h13] at h
                          · simp [h12] at h
                        · simp [h11] at h
                      · simp [h10] at h
                    · simp [h9] at h
                  · simp [h8] at h
                · simp [h7] at h
              · simp [h6] at h
            · simp [h5] at h
          · simp [h4] at h
        · simp [h3] at h
      · simp [h2] at h
    · simp [h1] at h
  · intro hValid
    have h1 : hasUniqueOpIds ops = true := (hasUniqueOpIds_eq_true_iff ops).mpr hValid.uniqueOpId
    have h2 : ops.all checkOpDomainValid = true :=
      List.all_eq_true.mpr fun op hOp =>
        (checkOpDomainValid_eq_true_iff op).mpr (hValid.domainValid op hOp)
    have h3 : checkUniqueTicketCreate ops = true :=
      (checkUniqueTicketCreate_eq_true_iff ops).mpr hValid.uniqueTicketCreate
    have h4 : checkRootNullability ops = true :=
      (checkRootNullability_eq_true_iff ops).mpr hValid.rootNullability
    have h5 : checkParentExists ops = true :=
      (checkParentExists_eq_true_iff ops).mpr hValid.parentExists
    have h6 : checkParentScope ops = true :=
      (checkParentScope_eq_true_iff ops).mpr hValid.parentScope
    have h7 : checkEndpointsExist ops = true :=
      (checkEndpointsExist_eq_true_iff ops).mpr hValid.endpointsExist
    have h8 : checkParentTypeValid ops = true :=
      (checkParentTypeValid_eq_true_iff ops).mpr hValid.parentTypeValid
    have h9 : checkHlcParentMono ops = true :=
      (checkHlcParentMono_eq_true_iff ops).mpr hValid.hlcParentMono
    have h10 : checkHlcEndpointsMono ops = true :=
      (checkHlcEndpointsMono_eq_true_iff ops).mpr hValid.hlcEndpointsMono
    have h11 : checkHlcDeleteLeavesMono ops = true :=
      (checkHlcDeleteLeavesMono_eq_true_iff ops).mpr hValid.hlcDeleteLeavesMono
    have h12 : checkHlcCommentObservedMono ops = true :=
      (checkHlcCommentObservedMono_eq_true_iff ops).mpr hValid.hlcCommentObservedMono
    have h13 : checkDeleteLeavesReachable ops = true :=
      (checkDeleteLeavesReachable_eq_true_iff
        hValid.uniqueOpId hValid.parentExists hValid.hlcParentMono).mpr hValid.deleteLeavesReachable
    have h14 : checkCommentObservedReachable ops = true :=
      (checkCommentObservedReachable_eq_true_iff ops).mpr hValid.commentObservedReachable
    simp [h1, h2, h3, h4, h5, h6, h7, h8, h9, h10, h11, h12, h13, h14]

/--
Total, computable validator for a single `Bundle` (`NPB1-VALID-001`–`003`), returning its
deduplicated operation list on success.
-/
def checkValidBundle (b : Bundle) : Except ValidationFailure (List Operation) :=
  if !hasNoConflictingOpId b.operations then
    .error ⟨.conflictingDuplicateOpId, "conflicting duplicate op_id in bundle"⟩
  else if !(b.operations.all (checkOpMatchesPrefix b.bundlePrefix)) then
    .error ⟨.structuralViolation, "operation identifier does not match bundle prefix"⟩
  else
    let deduped := dedupBundleOps b.operations
    match checkValidOps deduped with
    | .ok () => .ok deduped
    | .error err => .error err

/-- Soundness and completeness of `checkValidBundle` against `ValidBundle`. -/
theorem checkValidBundle_isOk_iff (b : Bundle) :
    (checkValidBundle b).isOk = true ↔ ValidBundle b := by
  unfold checkValidBundle ValidBundle
  constructor
  · intro h
    by_cases h1 : hasNoConflictingOpId b.operations = true
    · simp only [h1, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
      by_cases h2 : (b.operations.all (checkOpMatchesPrefix b.bundlePrefix)) = true
      · simp only [h2, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
        cases hOps : checkValidOps (dedupBundleOps b.operations) with
        | error e => simp [hOps, Except.isOk, Except.toBool] at h
        | ok u =>
          cases u
          exact ⟨(hasNoConflictingOpId_eq_true_iff b.operations).mp h1,
            (checkValidOps_eq_ok_iff _).mp hOps,
            fun op hOp => (checkOpMatchesPrefix_eq_true_iff b.bundlePrefix op).mp
              (List.all_eq_true.mp h2 op hOp)⟩
      · simp [h2, Except.isOk, Except.toBool] at h
    · simp [h1, Except.isOk, Except.toBool] at h
  · rintro ⟨hNoConf, hValidOps, hPrefix⟩
    have h1 : hasNoConflictingOpId b.operations = true :=
      (hasNoConflictingOpId_eq_true_iff b.operations).mpr hNoConf
    have h2 : b.operations.all (checkOpMatchesPrefix b.bundlePrefix) = true :=
      List.all_eq_true.mpr fun op hOp =>
        (checkOpMatchesPrefix_eq_true_iff b.bundlePrefix op).mpr (hPrefix op hOp)
    have h3 : checkValidOps (dedupBundleOps b.operations) = .ok () :=
      (checkValidOps_eq_ok_iff _).mpr hValidOps
    simp [h1, h2, h3, Except.isOk, Except.toBool]

/-- Helper validating each bundle in a merge list against `expectedPrefix` (`NPB1-VALID-004`). -/
def checkMergeInputBundles (expectedPrefix : String) :
    List Bundle → Except ValidationFailure Unit
  | [] => .ok ()
  | b :: rest =>
    if b.bundlePrefix != expectedPrefix then
      .error ⟨.prefixMismatch,
        s!"bundle prefix mismatch: expected {expectedPrefix}, got {b.bundlePrefix}"⟩
    else
      match checkValidBundle b with
      | .error err => .error err
      | .ok _ => checkMergeInputBundles expectedPrefix rest

theorem checkMergeInputBundles_sound {expectedPrefix : String} :
    ∀ {bs : List Bundle}, checkMergeInputBundles expectedPrefix bs = .ok () →
      ∀ b ∈ bs, b.bundlePrefix = expectedPrefix ∧ ValidBundle b
  | [], _, _, hMem => by cases hMem
  | b :: rest, hOk, x, hMem => by
    unfold checkMergeInputBundles at hOk
    by_cases hPfx : b.bundlePrefix = expectedPrefix
    · simp only [hPfx, bne_self_eq_false, Bool.false_eq_true, ↓reduceIte] at hOk
      cases hB : checkValidBundle b with
      | error e => simp [hB] at hOk
      | ok deduped =>
        simp only [hB] at hOk
        have hBValid : ValidBundle b :=
          (checkValidBundle_isOk_iff b).mp (by simp [hB, Except.isOk, Except.toBool])
        cases hMem with
        | head => exact ⟨hPfx, hBValid⟩
        | tail _ hTail => exact checkMergeInputBundles_sound hOk x hTail
    · have hBne : (b.bundlePrefix != expectedPrefix) = true := bne_iff_ne.mpr hPfx
      simp [hBne] at hOk

/--
Total, computable validator for merging a list of `Bundle`s (`NPB1-VALID-002`–`004`), matching
`internal/crdt/validate.go`'s `ValidateMergeUnion`.
-/
def checkValidMergeUnion (bundles : List Bundle) :
    Except ValidationFailure (String × List Operation) :=
  match bundles with
  | [] => .error ⟨.structuralViolation, "at least one bundle is required"⟩
  | b0 :: _ =>
    let expectedPrefix := b0.bundlePrefix
    match checkMergeInputBundles expectedPrefix bundles with
    | .error err => .error err
    | .ok () =>
      let combined := bundles.flatMap Bundle.operations
      if !hasNoConflictingOpId combined then
        .error ⟨.conflictingDuplicateOpId, "conflicting duplicate op_id across bundles"⟩
      else
        let deduped := dedupBundleOps combined
        match checkValidOps deduped with
        | .error err => .error err
        | .ok () => .ok (expectedPrefix, deduped)

/-- Soundness of `checkValidMergeUnion` against `ValidBundle` and `ValidOps`. -/
theorem checkValidMergeUnion_sound {bundles : List Bundle} {pfx : String} {deduped : List Operation}
    (h : checkValidMergeUnion bundles = .ok (pfx, deduped)) :
    bundles ≠ [] ∧
    (∀ b ∈ bundles, b.bundlePrefix = pfx ∧ ValidBundle b) ∧
    NoConflictingBundleOpId (bundles.flatMap Bundle.operations) ∧
    deduped = dedupBundleOps (bundles.flatMap Bundle.operations) ∧
    ValidOps deduped := by
  cases bundles with
  | nil => simp [checkValidMergeUnion] at h
  | cons b0 rest =>
    unfold checkValidMergeUnion at h
    cases hInputs : checkMergeInputBundles b0.bundlePrefix (b0 :: rest) with
    | error e => simp [hInputs] at h
    | ok u =>
      cases u
      simp only [hInputs, List.flatMap_cons] at h
      cases hNoConf : hasNoConflictingOpId (b0.operations ++ rest.flatMap Bundle.operations) with
      | false =>
        simp [hNoConf] at h
      | true =>
        simp only [hNoConf, Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
        cases hOps : checkValidOps (dedupBundleOps (b0.operations ++ rest.flatMap Bundle.operations)) with
        | error e => simp [hOps] at h
        | ok u2 =>
          cases u2
          simp only [hOps, Except.ok.injEq, Prod.mk.injEq] at h
          rcases h with ⟨hPfx, hDedup⟩
          subst hPfx
          subst hDedup
          exact ⟨List.cons_ne_nil _ _,
            checkMergeInputBundles_sound hInputs,
            (hasNoConflictingOpId_eq_true_iff _).mp hNoConf,
            rfl,
            (checkValidOps_eq_ok_iff _).mp hOps⟩


/-! ### 2. JSON Decoding (`Lean.Data.Json` -> `Operation` / `Bundle` / `OracleRequest`) -/

/-- Request envelope accepted by `crdt-oracle` on `stdin`. -/
inductive OracleRequest where
  | bundle (b : Bundle)
  | merge (bundles : List Bundle)
  deriving DecidableEq, Repr

private def getField? (obj : Json) (name : String) : Except String Json :=
  obj.getObjVal? name

private def getOptField? (obj : Json) (name : String) : Option Json :=
  match obj.getObjVal? name with
  | .ok j => if j.isNull then none else some j
  | .error _ => none

private def getStringField (obj : Json) (name : String) : Except String String := do
  let j ← getField? obj name
  j.getStr?

private def getNatField (obj : Json) (name : String) : Except String Nat := do
  let j ← getField? obj name
  j.getNat?

private def getOptStringField (obj : Json) (name : String) : Except String (Option String) := do
  match getOptField? obj name with
  | none => pure none
  | some j => pure (some (← j.getStr?))

private def getStringListField (obj : Json) (name : String) : Except String (List String) := do
  match getOptField? obj name with
  | none => pure []
  | some j =>
    let arr ← j.getArr?
    arr.toList.mapM Json.getStr?

private def parsePriority (s : String) : Except String Priority :=
  match s with
  | "P0" => .ok .p0
  | "P1" => .ok .p1
  | "P2" => .ok .p2
  | "P3" => .ok .p3
  | "P4" => .ok .p4
  | _ => .error s!"invalid priority: {s}"

private def parseTicketState (s : String) : Except String TicketState :=
  match s with
  | "open" => .ok .openState
  | "deferred" => .ok .deferred
  | "closed" => .ok .closed
  | _ => .error s!"invalid ticket state: {s}"

private def parseBlockingDirection (s : String) : Except String BlockingDirection :=
  match s with
  | "none" => .ok .none
  | "a_blocked_by_b" => .ok .aBlockedByB
  | "b_blocked_by_a" => .ok .bBlockedByA
  | _ => .error s!"invalid blocking direction: {s}"

private def parseRelatedState (s : String) : Except String RelatedState :=
  match s with
  | "absent" => .ok .absent
  | "present" => .ok .present
  | _ => .error s!"invalid related state: {s}"

private def parseHLC (j : Json) : Except String HLC := do
  let physicalMs ← getNatField j "physical_ms"
  let logicalCounter ← getNatField j "logical_counter"
  pure { physicalMs := physicalMs, logicalCounter := logicalCounter }

private def parseScope (j : Json) : Except String OpScope := do
  let tidOpt ← getOptStringField j "ticket_id"
  let epOpt := getOptField? j "endpoints"
  match tidOpt, epOpt with
  | some _, some _ =>
    .error "operation cannot specify both ticket_id and endpoints"
  | some tid, none =>
    pure (.ticket tid)
  | none, some epJson =>
    let arr ← epJson.getArr?
    let strs ← arr.toList.mapM Json.getStr?
    match strs with
    | [a, b] => pure (.pair { ticketA := a, ticketB := b })
    | _ => .error "endpoints must contain exactly 2 ticket IDs"
  | none, none =>
    pure .none

private def parseFieldPayload (payload : Json) : Except String FieldPayload := do
  let field ← getStringField payload "field"
  match field with
  | "title" =>
    let v ← getStringField payload "value"
    pure (.title v)
  | "description" =>
    let v ← getStringField payload "value"
    pure (.description v)
  | "acceptance_criteria" =>
    let v ← getStringField payload "value"
    pure (.acceptanceCriteria v)
  | "priority" =>
    let v ← getStringField payload "value"
    pure (.priority (← parsePriority v))
  | "parent" =>
    let v ← getOptStringField payload "value"
    pure (.parent v)
  | _ => .error s!"invalid field_update field: {field}"

private def parseOpPayload (opType : String) (payload : Json) : Except String OpPayload := do
  match opType with
  | "ticket_create" =>
    let title ← getStringField payload "title"
    let description ← getStringField payload "description"
    let ac ← getStringField payload "acceptance_criteria"
    let prio ← parsePriority (← getStringField payload "priority")
    let st ← parseTicketState (← getStringField payload "state")
    let parent ← getOptStringField payload "parent"
    pure (.ticketCreate title description ac prio st parent)
  | "field_update" =>
    pure (.fieldUpdate (← parseFieldPayload payload))
  | "state_set" =>
    pure (.stateSet (← parseTicketState (← getStringField payload "state")))
  | "ticket_delete" =>
    pure (.ticketDelete (← getStringListField payload "observed_leaf_ops"))
  | "label_set" =>
    let k ← getStringField payload "key"
    let v ← getStringField payload "value"
    pure (.labelSet k v)
  | "label_remove" =>
    let k ← getStringField payload "key"
    pure (.labelRemove k)
  | "blocking_set" =>
    pure (.blockingSet (← parseBlockingDirection (← getStringField payload "direction")))
  | "related_set" =>
    pure (.relatedSet (← parseRelatedState (← getStringField payload "state")))
  | "comment_add" =>
    let cid ← getStringField payload "comment_id"
    let body ← getStringField payload "body"
    let obs ← getStringListField payload "observed_slot_ops"
    pure (.commentAdd cid body obs)
  | "branch_dismiss" =>
    pure .branchDismiss
  | _ => .error s!"invalid op_type: {opType}"

/-- Decode one JSON object into a Lean `Operation`. -/
def decodeOperation (j : Json) : Except String Operation := do
  let opId ← getStringField j "op_id"
  let causalParent ← getOptStringField j "causal_parent"
  let replicaId ← getStringField j "replica_id"
  let hlc ← parseHLC (← getField? j "hlc")
  let wallTimeMs ← getNatField j "wall_time_ms"
  let author ← getStringField j "author"
  let scope ← parseScope j
  let opType ← getStringField j "op_type"
  let payloadJson ←
    match j.getObjVal? "payload" with
    | .ok pj => pure pj
    | .error _ => pure (Json.mkObj [])
  let payload ← parseOpPayload opType payloadJson
  pure
    { stamp := { hlc := hlc, replicaId := replicaId, opId := opId }
      causalParent := causalParent
      wallTimeMs := wallTimeMs
      author := author
      scope := scope
      payload := payload }

/-- Decode one JSON object into a Lean `Bundle`. -/
def decodeBundle (j : Json) : Except String Bundle := do
  let bundlePrefix ← getStringField j "prefix"
  let opsArr ← (← getField? j "operations").getArr?
  let ops ← opsArr.toList.mapM decodeOperation
  pure { bundlePrefix := bundlePrefix, operations := ops }

/-- Decode one JSON request object (`"mode": "bundle"` or `"mode": "merge"`, or raw bundle). -/
def decodeRequest (j : Json) : Except String OracleRequest := do
  match getOptField? j "mode" with
  | none =>
    pure (.bundle (← decodeBundle j))
  | some modeJson =>
    let mode ← modeJson.getStr?
    match mode with
    | "bundle" =>
      let bJson ← getField? j "bundle"
      pure (.bundle (← decodeBundle bJson))
    | "merge" =>
      let bsArr ← (← getField? j "bundles").getArr?
      let bs ← bsArr.toList.mapM decodeBundle
      pure (.merge bs)
    | _ => .error s!"unknown request mode: {mode}"


/-! ### 3. Canonical JSON Encoding (`ReducedState` -> `Lean.Json`) -/

private def priorityToString : Priority → String
  | .p0 => "P0"
  | .p1 => "P1"
  | .p2 => "P2"
  | .p3 => "P3"
  | .p4 => "P4"

private def ticketStateToString : TicketState → String
  | .openState => "open"
  | .deferred => "deferred"
  | .closed => "closed"

private def fieldNameToString : FieldName → String
  | .title => "title"
  | .description => "description"
  | .acceptanceCriteria => "acceptance_criteria"
  | .priority => "priority"
  | .parent => "parent"

private def opTypeToString : OpType → String
  | .ticketCreate => "ticket_create"
  | .fieldUpdate => "field_update"
  | .stateSet => "state_set"
  | .ticketDelete => "ticket_delete"
  | .labelSet => "label_set"
  | .labelRemove => "label_remove"
  | .blockingSet => "blocking_set"
  | .relatedSet => "related_set"
  | .commentAdd => "comment_add"
  | .branchDismiss => "branch_dismiss"

private def projectedBlockingDirectionToString : ProjectedBlockingDirection → String
  | .blockedBy => "blocked_by"
  | .blocks => "blocks"
  | .none => "none"

private def relatedStateToString : RelatedState → String
  | .absent => "absent"
  | .present => "present"

private def encodeOptString : Option String → Json
  | none => Json.null
  | some s => Json.str s

private def encodeStringList (xs : List String) : Json :=
  Json.arr (xs.map Json.str).toArray

private def encodeStringPair (p : String × String) : Json :=
  Json.arr #[Json.str p.1, Json.str p.2]

private def encodeEndpoints (ep : Endpoints) : Json :=
  Json.arr #[Json.str ep.ticketA, Json.str ep.ticketB]

private def encodeSlotOutcome {α : Type} (o : SlotOutcome α) : Json :=
  Json.mkObj
    [ ("winning_end_op_id", encodeOptString (o.winningEnd.map SlotOp.opId))
    , ("winning_path_op_ids", encodeStringList (sortUniqueStrings (o.winningPath.map SlotOp.opId)))
    , ("losing_end_op_ids", encodeStringList (o.losingEnds.map SlotOp.opId))
    , ("alternative_op_ids", encodeStringList (o.alternatives.map SlotOp.opId))
    ]

private def encodeReducedLabel (lbl : ReducedLabel) : Json :=
  Json.mkObj
    [ ("key_lower", Json.str lbl.keyLower)
    , ("key", Json.str lbl.key)
    , ("value", Json.str lbl.value)
    ]

private def encodeReducedComment (c : ReducedComment) : Json :=
  Json.mkObj
    [ ("comment_id", Json.str c.commentId)
    , ("op_id", Json.str c.opId)
    , ("author", Json.str c.author)
    , ("body", Json.str c.body)
    , ("created_at_ms", Json.num c.createdAtMs)
    , ("observed_slot_ops", encodeStringList c.observedSlotOps)
    , ("possibly_diverged_slots", encodeStringList c.possiblyDivergedSlots)
    ]

private def encodeFieldPayload (upd : FieldPayload) : Json :=
  match upd with
  | .title v =>
    Json.mkObj [("field", Json.str "title"), ("value", Json.str v)]
  | .description v =>
    Json.mkObj [("field", Json.str "description"), ("value", Json.str v)]
  | .acceptanceCriteria v =>
    Json.mkObj [("field", Json.str "acceptance_criteria"), ("value", Json.str v)]
  | .priority p =>
    Json.mkObj [("field", Json.str "priority"), ("value", Json.str (priorityToString p))]
  | .parent par =>
    Json.mkObj [("field", Json.str "parent"), ("value", encodeOptString par)]

private def encodeHistoryPayload (hp : HistoryPayload) : Json :=
  match hp with
  | .ticketCreate title desc ac prio st par =>
    Json.mkObj
      [ ("title", Json.str title)
      , ("description", Json.str desc)
      , ("acceptance_criteria", Json.str ac)
      , ("priority", Json.str (priorityToString prio))
      , ("state", Json.str (ticketStateToString st))
      , ("parent", encodeOptString par)
      ]
  | .fieldUpdate upd =>
    encodeFieldPayload upd
  | .stateSet st =>
    Json.mkObj [("state", Json.str (ticketStateToString st))]
  | .ticketDelete leaves =>
    Json.mkObj [("observed_leaf_ops", encodeStringList leaves)]
  | .labelSet k v =>
    Json.mkObj [("key", Json.str k), ("value", Json.str v)]
  | .labelRemove k =>
    Json.mkObj [("key", Json.str k)]
  | .blockingSet targetId dir =>
    Json.mkObj
      [ ("target_id", Json.str targetId)
      , ("direction", Json.str (projectedBlockingDirectionToString dir))
      ]
  | .relatedSet targetId st =>
    Json.mkObj
      [ ("target_id", Json.str targetId)
      , ("state", Json.str (relatedStateToString st))
      ]
  | .commentAdd cid body obs =>
    Json.mkObj
      [ ("comment_id", Json.str cid)
      , ("body", Json.str body)
      , ("observed_slot_ops", encodeStringList obs)
      ]
  | .branchDismiss dismissedOpId =>
    Json.mkObj [("dismissed_op_id", Json.str dismissedOpId)]

private def encodeHistoryEntry (e : HistoryEntry) : Json :=
  Json.mkObj
    [ ("op_id", Json.str e.opId)
    , ("author", Json.str e.author)
    , ("wall_time_ms", Json.num e.wallTimeMs)
    , ("op_type", Json.str (opTypeToString e.opType))
    , ("payload", encodeHistoryPayload e.payload)
    ]

private def encodeScalarFieldSlots (s : ScalarFieldSlots) : Json :=
  Json.mkObj
    [ (fieldNameToString .title, encodeSlotOutcome s.title)
    , (fieldNameToString .description, encodeSlotOutcome s.description)
    , (fieldNameToString .acceptanceCriteria, encodeSlotOutcome s.acceptanceCriteria)
    , (fieldNameToString .priority, encodeSlotOutcome s.priority)
    , (fieldNameToString .parent, encodeSlotOutcome s.parent)
    ]

private def encodeMaterializedTicket (mt : MaterializedTicket) : Json :=
  Json.mkObj
    [ ("ticket_id", Json.str mt.ticketId)
    , ("create_op_id", Json.str mt.createOpId)
    , ("author", Json.str mt.author)
    , ("created_at_ms", Json.num mt.createdAtMs)
    , ("title", Json.str mt.title)
    , ("description", Json.str mt.description)
    , ("acceptance_criteria", Json.str mt.acceptanceCriteria)
    , ("priority", Json.str (priorityToString mt.priority))
    , ("state", Json.str (ticketStateToString mt.state))
    , ("parent", encodeOptString mt.parent)
    , ("labels", Json.arr (mt.labels.map encodeReducedLabel).toArray)
    , ("blocked_by", encodeStringList mt.blockedBy)
    , ("blocks", encodeStringList mt.blocks)
    , ("related_to", encodeStringList mt.relatedTo)
    , ("comments", Json.arr (mt.comments.map encodeReducedComment).toArray)
    , ("audit_history", Json.arr (mt.auditHistory.map encodeHistoryEntry).toArray)
    , ("field_slots", encodeScalarFieldSlots mt.fieldSlots)
    , ("state_slot", encodeSlotOutcome mt.stateSlot)
    , ("label_slots", Json.arr (mt.labelSlots.map fun (kl, outcome) =>
        Json.mkObj [("key_lower", Json.str kl), ("outcome", encodeSlotOutcome outcome)]).toArray)
    ]

/-- Encode a full `ReducedState` as canonical JSON. -/
def encodeReducedState (rs : ReducedState) : Json :=
  Json.mkObj
    [ ("known_ticket_ids", encodeStringList rs.knownTicketIds)
    , ("deleted_ticket_ids", encodeStringList rs.deletedTicketIds)
    , ("dismissed_op_ids", encodeStringList rs.dismissedOpIds)
    , ("earliest_close_ops", Json.arr (rs.earliestCloseOps.map fun (tid, op) =>
        Json.mkObj [("ticket_id", Json.str tid), ("op_id", Json.str op.opId)]).toArray)
    , ("active_blocked_by", Json.arr (rs.activeBlockedBy.map encodeStringPair).toArray)
    , ("active_related", Json.arr (rs.activeRelated.map encodeEndpoints).toArray)
    , ("blocking_slots", Json.arr (rs.blockingSlots.map fun (ep, outcome) =>
        Json.mkObj [("endpoints", encodeEndpoints ep), ("outcome", encodeSlotOutcome outcome)]).toArray)
    , ("related_slots", Json.arr (rs.relatedSlots.map fun (ep, outcome) =>
        Json.mkObj [("endpoints", encodeEndpoints ep), ("outcome", encodeSlotOutcome outcome)]).toArray)
    , ("tickets", Json.arr (rs.tickets.map encodeMaterializedTicket).toArray)
    ]

/-- Encode a validation failure or valid reduced state as canonical oracle response JSON. -/
def encodeOracleResponse (res : Except ValidationFailure ReducedState) : Json :=
  match res with
  | .error err =>
    Json.mkObj
      [ ("valid", Json.bool false)
      , ("error_kind", Json.str err.kind.toWireString)
      , ("error_message", Json.str err.message)
      , ("state", Json.null)
      ]
  | .ok rs =>
    Json.mkObj
      [ ("valid", Json.bool true)
      , ("error_kind", Json.null)
      , ("error_message", Json.null)
      , ("state", encodeReducedState rs)
      ]

/-- Evaluate one `OracleRequest` via structural validation and deterministic reduction. -/
def evaluateRequest (req : OracleRequest) : Except ValidationFailure ReducedState :=
  match req with
  | .bundle b =>
    match checkValidBundle b with
    | .error err => .error err
    | .ok deduped => .ok (reduceOps deduped)
  | .merge bs =>
    match checkValidMergeUnion bs with
    | .error err => .error err
    | .ok (_, deduped) => .ok (reduceOps deduped)

/-- Process either a single JSON request object or a JSON array of request objects. -/
def processInputJson (j : Json) : Except String Json := do
  match j with
  | .arr items =>
    let responses ← items.toList.mapM fun item => do
      let req ← decodeRequest item
      pure (encodeOracleResponse (evaluateRequest req))
    pure (Json.arr responses.toArray)
  | _ =>
    let req ← decodeRequest j
    pure (encodeOracleResponse (evaluateRequest req))


/-! ### 4. Standard Axiom Audits & Executable Runner -/

#print axioms checkValidOps_eq_ok_iff
#print axioms checkValidBundle_isOk_iff
#print axioms checkValidMergeUnion_sound

/-- Native executable runner for `crdt-oracle`: reads JSON from `stdin`, writes canonical JSON to `stdout`. -/
def runCrdtOracle : IO UInt32 := do
  let input ← (← IO.getStdin).readToEnd
  match Lean.Json.parse input with
  | .error err =>
    IO.eprintln s!"crdt-oracle: JSON parse error: {err}"
    return 2
  | .ok j =>
    match processInputJson j with
    | .error err =>
      IO.eprintln s!"crdt-oracle: request decode error: {err}"
      return 2
    | .ok out =>
      IO.println out.compress
      return 0

end Nitpicking.BundleV1
