# Formal Verification Guide and Theorem Catalog

This guide explains how to read Nitpicking's Lean 4 formal verification output and documents every proven theorem, witness, and differential check in [`formal/`](./). Everything in `formal/` — including this document — is strictly non-normative relative to [`specs/bundle-format/v1/SPEC.md`](../specs/bundle-format/v1/SPEC.md): where a formalization and a specification disagree, the specification governs. For installation and day-to-day commands, see [`formal/README.md`](README.md); for the architectural rationale, see [`docs/DESIGN.md`](../docs/DESIGN.md).


## How to Read Verification Output

Nitpicking provides two local, opt-in Make targets for formal verification: `make verify-formal` builds and audits all machine-checked Lean 4 proofs, and `make verify-formal-diff` compiles the native Lean differential oracle (`crdt-oracle`) and cross-checks it against the Go CRDT engine in [`internal/crdt/`](../internal/crdt/). Both targets are intentionally excluded from `make ci` and GitHub Actions so routine Go builds never require Lean.

### Running and Reading `make verify-formal`

`make verify-formal` invokes [`scripts/verify-formal.sh`](scripts/verify-formal.sh), which runs `cd formal && lake build`, formats the build output using [`scripts/theorem-descriptions.tsv`](scripts/theorem-descriptions.tsv), and enforces that every audited theorem uses standard Lean 4 axioms only. A passing run looks like this:

```text
Verifying Lean 4 formal proofs under formal/ (lake build)...

[Replayed] Nitpicking.BundleV1.Stamp — Unsigned UTF-8, HLC, and 4-tuple operation stamp strict total order (NPB1-MODEL-003, NPB1-VALID-002)
  PASS  HLC.lt_irrefl — HLC pair order is irreflexive (no HLC is less than itself) [no axioms]
  PASS  HLC.lt_trichotomous — HLC pair order is trichotomous (any two HLCs compare as <, =, or >) [propext]
  PASS  Stamp.compare_eq_lt_iff — Computable Stamp.compare agrees with propositional Stamp.< [propext, Classical.choice, Quot.sound]

...

[Replayed] Nitpicking.BundleV1.Differential — Soundness and completeness of computable structural validators used by crdt-oracle (NPB1-VALID-001..004)
  PASS  checkValidOps_eq_ok_iff — Computable checkValidOps succeeds if and only if ValidOps holds (sound and complete) [propext, Classical.choice, Quot.sound]
  PASS  checkValidBundle_isOk_iff — Computable checkValidBundle succeeds if and only if ValidBundle holds (sound and complete) [propext, Classical.choice, Quot.sound]
  PASS  checkValidMergeUnion_sound — Passing checkValidMergeUnion implies all inputs are valid same-prefix bundles with a valid deduplicated union [propext, Classical.choice, Quot.sound]

Summary: 7 proof modules verified (0 built, 7 replayed); 140/140 audited theorems passed (standard Lean axioms only; 0 warnings, 0 sorry).
Guide:   formal/THEOREMS.md (run 'make verify-formal-diff' to cross-check Go crdt against crdt-oracle)
```

Each part of the output communicates a specific fact:

- **Module Header (`[Built]` or `[Replayed]`):** `[Built]` means Lake compiled and kernel-checked the `.lean` file from scratch during this run; `[Replayed]` means the compiled `.olean` artifact in `formal/.lake/` was already up to date with its source and dependencies, so Lake replayed its recorded diagnostics without recompiling.
- **Per-Theorem Status (`PASS` or `FAIL`):** `PASS` confirms the theorem was kernel-checked and relies exclusively on standard Lean 4 axioms; `FAIL` flags a forbidden axiom, an unexpected warning or error diagnostic, or a missing/stale description entry, and causes `make verify-formal` to exit non-zero.
- **Theorem Name and Plain-English Summary:** The concise name inside the module (with `(witness)` appended to private non-vacuity and negative witnesses), followed by a plain-English statement of what the theorem proves.
- **Axiom Badge (`[...]`):** The exact set of axioms that the theorem and its transitive dependencies invoke, normalized onto one line (`[no axioms]`, `[propext]`, `[propext, Quot.sound]`, or `[propext, Classical.choice, Quot.sound]`).
- **Summary Footer:** Reports total modules emitted by Lake (all 9 library modules including the `Nitpicking` and `Nitpicking.BundleV1` aggregators on a clean build, or the 7 leaf modules carrying saved `#print axioms` diagnostics on a cached/replayed run), total audited theorems passed (`140/140`), and confirmation of zero warnings and zero `sorry` placeholders.

### Running and Reading Raw `lake build` Output

You can always bypass the formatter and invoke Lake directly with `cd formal && lake build` (or `cd formal && lake clean && lake build` to force a clean rebuild). Raw Lake output contains three kinds of lines:

```text
ℹ [3/21] Replayed Nitpicking.BundleV1.Stamp
info: Nitpicking/BundleV1/Stamp.lean:839:0: 'Nitpicking.BundleV1.HLC.lt_irrefl' does not depend on any axioms
info: Nitpicking/BundleV1/Stamp.lean:849:0: 'Nitpicking.BundleV1.Stamp.compare_eq_lt_iff' depends on axioms: [propext, Classical.choice, Quot.sound]
...
info: Nitpicking/BundleV1/Slot.lean:1988:0: 'Nitpicking.BundleV1.winningPath_stable_under_losing_branch_growth' depends on axioms: [propext,
 Classical.choice,
 Quot.sound]
...
info: Nitpicking/BundleV1/Convergence.lean:2126:0: '_private.Nitpicking.BundleV1.Convergence.0.Nitpicking.BundleV1.exAllTenOps_valid' depends on axioms: [propext,
 Classical.choice,
 Quot.sound]
Build completed successfully (21 jobs).
```

- **Build Job Counters (`[N/21]`):** Lake schedules multiple jobs per module (parsing, elaborating, writing `.olean` and `.ilean` traces, and generating C files). `21 jobs` is the complete build graph for the 9 library modules (`Nitpicking`, `Nitpicking.BundleV1`, and its 7 submodules).
- **Why `Replayed` Still Emits `info:` Lines:** Each `.lean` module ends with `#print axioms <theorem>` commands. Lean records every `info:` diagnostic produced during elaboration inside the module's build trace. On subsequent runs, Lake verifies the module's input hash has not changed and replays those recorded `info:` lines verbatim under `Replayed <Module>`. Seeing `Replayed` does not mean checks were skipped — it means the cached, kernel-checked artifact is still exact.
- **Wrapped Axiom Lists and `_private.*` Names:** When a `#print axioms` line exceeds Lean's pretty-printer column width, Lean wraps `[propext, Classical.choice, Quot.sound]` across multiple lines. Private witness theorems appear under Lean's internal hygiene prefix `_private.<Module>.0.<QualifiedName>`. `make verify-formal` joins wrapped lines and displays private witnesses with a `(witness)` tag.

### Understanding Lean 4 Axioms

Lean 4's kernel checks every proof against dependent type theory plus a small, explicit set of axioms. Because `#print axioms` inspects the **transitive closure** of everything a theorem calls — including every supporting helper lemma and standard-library definition — auditing a top-level theorem automatically audits its entire proof tree.

| Axiom Badge | Formal Name | Plain-English Meaning |
| --- | --- | --- |
| `[no axioms]` | None | The proof is purely constructive and kernel-computational, relying solely on Lean's core type theory without invoking any extra axioms. |
| `propext` | Propositional Extensionality | Two propositions that are logically equivalent (`P ↔ Q`) are treated as equal (`P = Q`). This is standard in Lean's `simp` and `rw` rewriting engine. |
| `Classical.choice` | Axiom of Choice | Given a nonempty type, a witness element exists (used behind the scenes for classical logic such as excluded middle and decidability of arbitrary predicates). |
| `Quot.sound` | Quotient Soundness | Values related by an equivalence relation become equal in a quotient type (used internally by Lean's standard library for quotient-based abstractions and equality proofs). |

Together, `{propext, Classical.choice, Quot.sound}` form Lean 4's standard, universally accepted mathematical foundation (equiconsistent with standard ZFC set theory plus universes).

### Guardrails: `warningAsError` and Forbidden Axioms

Two independent guardrails ensure that passing verification means every proof is genuinely complete:

1.  **Compiler Guardrail (`warningAsError = true` in [`lakefile.toml`](lakefile.toml)):** Lean treats every warning — including any `sorry` placeholder, unused variable, or linter warning — as a hard build error. If a `sorry` or warning exists anywhere in `formal/`, `lake build` fails immediately with a non-zero exit code, and `make verify-formal` prints the raw compiler error verbatim and exits with `lake`'s non-zero status.
2.  **Axiom Guardrail (`make verify-formal`):** Even if a proof compiles with zero warnings, Lean allows non-standard axioms to compile quietly without warning. Examples include:
    - `sorryAx` — emitted whenever a proof uses `sorry` (also blocked by `warningAsError = true`).
    - `Lean.ofReduceBool` and `Lean.trustCompiler` — emitted by `native_decide`, which delegates evaluation to the unverified native code generator instead of Lean's trusted kernel.
    - Custom `axiom` declarations — user-declared unproven assumptions (for example, `Nitpicking.BundleV1.myUnprovenAssumption`).

    `make verify-formal` parses every `#print axioms` diagnostic emitted by `lake build` and fails with exit code `1` if any axiom outside `{propext, Classical.choice, Quot.sound}` appears, if any `warning:` or `error:` line appears, if zero `#print axioms` diagnostics are observed, or if [`scripts/theorem-descriptions.tsv`](scripts/theorem-descriptions.tsv) is out of sync with the emitted `#print axioms` checks.


## Specification Traceability and Abstraction Boundary

The Lean 4 formalization models the structural validity rules (`NPB1-VALID-002`–`004`), the logical operation and slot model (`NPB1-MODEL-001`–`004`), and the full Causal Tree reduction and convergence rules (`NPB1-REDUCE-001`–`009`) verbatim against [`specs/bundle-format/v1/SPEC.md`](../specs/bundle-format/v1/SPEC.md).

Lexical `NPB1-TYPE-*` syntax constraints (such as Crockford Base32 grammar, RFC 9839 Unicode Assignables, string length ceilings, and `2^53 - 1` timestamp bounds) remain abstract in Lean because Go unit and boundary tests already verify them exhaustively. Two reduction-affecting lexical rules are modeled verbatim as explicit exceptions: unsigned UTF-8 byte order on operation stamp strings (`NPB1-MODEL-003`) and ASCII-only label key case-folding that preserves the winning operation's original key casing (`NPB1-REDUCE-004`).

| Spec Requirement | Topic | Proving Lean Module(s) | Key Audited Theorems | Go Differential Cross-Check |
| --- | --- | --- | --- | --- |
| `NPB1-MODEL-001`, `002` | Logical `Bundle` and all 10 `op_type`s | `Validation`, `Reduce`, `Convergence` | `exAllTenOps_valid` | `TestDifferentialCRDT_RandomizedValidBundles`, `FuzzDifferentialCRDT` |
| `NPB1-MODEL-003` | 4-tuple operation stamp strict total order and unsigned UTF-8 byte order | `Stamp` | `Stamp.lt_{irrefl,asymm,trans,trichotomous}`, `Stamp.lt_or_gt_of_opId_ne`, `Stamp.compare_eq_lt_iff` | All differential tests (tie-breaking across HLC, replica, `op_id`) |
| `NPB1-MODEL-004` | Slots, competing children, winning path/end, and losing-branch stability | `Slot`, `Validation` | `winningPath_spec`, `existsUnique_winningPath`, `existsUnique_winningEnd`, `winningPath_stable_under_losing_branch_growth`, `validSlotOps_*` | `TestDifferentialCRDT_RandomizedValidBundles`, `TestDifferentialCRDT_TargetedEdgeCases` |
| `NPB1-VALID-001`–`003` | Domain validity, 7 Causal Tree rules, acyclicity, and duplicate `op_id` deduplication | `Validation`, `Slot`, `Differential` | `acyclic_of_hlcMonotonic`, `bundle_acyclic_of_valid`, `bundle_reachesEmpty_of_valid`, `checkValidOps_eq_ok_iff`, `checkValidBundle_isOk_iff` | `TestDifferentialCRDT_StructuralValidationMutations` (44 cases), `TestDifferentialCRDT_RandomizedStructuralMutations` (50 cases) |
| `NPB1-VALID-004` | Same-prefix merge-union validity sufficiency (binary and N-ary) | `Validation`, `Convergence`, `Differential` | `validOps_dedupBundleUnion`, `validBundle_mergeBundles`, `validBundle_mergeBundleList`, `exCrossPrefix_merge_invalid`, `checkValidMergeUnion_sound` | `TestDifferentialCRDT_RandomizedMergeUnions` (60 merges), `TestDifferentialCRDT_StructuralValidationMutations` |
| `NPB1-REDUCE-001` | Ticket existence and irreversible monotonic tombstones | `Reduce`, `Convergence` | `isDeletedTicket_mono`, `tombstone_irreversible_under_merge` | `TestDifferentialCRDT_RandomizedValidBundles`, `TestDifferentialCRDT_RandomizedMergeUnions` |
| `NPB1-REDUCE-002` | Scalar field slots (`title`, `description`, `acceptance_criteria`, `priority`, `parent`) | `Slot`, `Validation`, `Reduce`, `Convergence` | `validSlotOps_fieldSlotOps`, `reduceOps_eq_of_mem_iff` | All differential tests |
| `NPB1-REDUCE-003` | Lifecycle state slot, irreversible `"closed"` precedence, and earliest close HLC | `Reduce`, `Convergence` | `isClosedTicket_mono`, `closed_precedence_and_suppresses_alternatives`, `earliestCloseOp_min_hlc`, `earliestCloseHlc_tie_deterministic` | `TestDifferentialCRDT_TargetedEdgeCases` (`hlc_tied_closed_override_and_comment_divergence`) |
| `NPB1-REDUCE-004` | ASCII case-folded labels preserving winning original key casing | `Validation`, `Reduce`, `Convergence` | `asciiLower_idem`, `asciiLowerChar_non_ascii`, `validSlotOps_labelSlotOps`, `reduceLabelForKey_preserves_winning_casing` | `TestDifferentialCRDT_TargetedEdgeCases` (`deleted_peer_relationship_asymmetry_and_resurfacing_dismissal`) |
| `NPB1-REDUCE-005` | Pair-scoped `blocking` and `related_to`, raw set retention, and active projection filtering | `Validation`, `Reduce`, `Convergence` | `isEndpointDeleted_symm`, `activeBlockedBy_omits_deleted_endpoint`, `activeRelated_omits_deleted_endpoint`, `ticketRelationships_omit_deleted_peer`, `relationshipSets_invariant_under_ticketDelete` | `TestDifferentialCRDT_RandomizedValidBundles`, `TestDifferentialCRDT_TargetedEdgeCases` |
| `NPB1-REDUCE-006` | Grow-only comments (smallest-stamp dedup, canonical order) and perspective audit history | `Reduce`, `Convergence` | `winningCommentOp_smallest_stamp`, `reduceCommentsForTicket_sorted`, `projectBlockingDirection_perspective` | `TestDifferentialCRDT_RandomizedValidBundles`, `TestDifferentialCRDT_TargetedEdgeCases` |
| `NPB1-REDUCE-007` | Mathematical convergence (permutation invariance, commutativity, associativity, idempotence, N-ary merge) | `Slot`, `Convergence`, `CommentDivergence` | `reduceSlot_dedupUnion_{comm,assoc,idem}`, `reduceOps_perm`, `reduceBundle_merge_{comm,assoc,idem}_of_valid`, `reduceBundle_mergeBundleList_perm_of_valid`, `computePossiblyDivergedSlots_perm` | `TestDifferentialCRDT_RandomizedValidBundles` (20 reversed), `TestDifferentialCRDT_RandomizedMergeUnions` (forward vs. reversed) |
| `NPB1-REDUCE-008` | Alternatives, `branch_dismiss` non-interference, no-ops, re-surfacing, and suppression | `Slot`, `Convergence`, `CommentDivergence` | `reduceSlot_dismiss_non_interference`, `alternatives_dismiss_{winningPath,nonLeaf}_noop`, `alternatives_resurface_after_dismiss`, `blockingSlot_alternatives_suppressed_of_deleted`, `relatedSlot_alternatives_suppressed_of_deleted`, `reduce*Slot_cons_commentDismiss` | `TestDifferentialCRDT_TargetedEdgeCases`, `TestDifferentialCRDT_RandomizedValidBundles` |
| `NPB1-REDUCE-009` | Comment `possibly_diverged_slots` (`Obs(c)`, Parts 1–2, deleted-peer asymmetry, dismissal, clean history) | `Reduce`, `CommentDivergence` | `mem_obsOpIds_iff`, `computePossiblyDivergedSlots_strictlySortedUtf8`, `mem_computePossiblyDivergedSlots_of_*`, `divergedSlotForObservedRef_*_deleted_peer`, `computePossiblyDivergedSlots_eq_nil_of_dismissed`, `computePossiblyDivergedSlots_eq_nil_of_observing_winning_prefix` | `TestDifferentialCRDT_TargetedEdgeCases`, `TestDifferentialCRDT_RandomizedValidBundles` |


## Proven Theorems by Module

Across the 7 proof modules imported by [`Nitpicking.lean`](Nitpicking.lean) via [`Nitpicking/BundleV1.lean`](Nitpicking/BundleV1.lean), the workspace contains **404 public theorems**, **78 private helper and witness theorems**, **32 concrete `example` checks**, and **140 `#print axioms`-audited theorems and witnesses** — with zero `sorry`, zero `partial` definitions, and zero custom axioms. Every section below catalogs all audited theorems in that module and summarizes the supporting lemmas that build up to them.

### 1. `Nitpicking.BundleV1.Stamp` — Operation Stamp Total Order

**Source:** [`Nitpicking/BundleV1/Stamp.lean`](Nitpicking/BundleV1/Stamp.lean) — **Spec Scope:** `NPB1-MODEL-003`, `NPB1-VALID-002` item 7.

**Why It Matters:** Deterministic Causal Tree conflict resolution depends on every pair of distinct operations having a single, unambiguous order across every replica and implementation language. `Stamp.lean` formalizes unsigned UTF-8 byte order (`utf8Lt` / `utf8Compare`), the Hybrid Logical Clock pair `HLC = (physicalMs, logicalCounter)`, and the 4-tuple operation stamp `Stamp = (hlc.physicalMs, hlc.logicalCounter, replicaId, opId)`, proving that both `HLC` and `Stamp` are strict total orders whose computable `compare` functions agree exactly with their propositional `<` relations.

| Audited Theorem | What It Establishes | Spec Ref |
| --- | --- | --- |
| `HLC.lt_irrefl` | No `HLC` is strictly less than itself (`¬(a < a)`). | `NPB1-VALID-002`, `NPB1-MODEL-003` |
| `HLC.lt_asymm` | If `a < b`, then `¬(b < a)`. | `NPB1-VALID-002`, `NPB1-MODEL-003` |
| `HLC.lt_trans` | If `a < b` and `b < c`, then `a < c`. | `NPB1-VALID-002`, `NPB1-MODEL-003` |
| `HLC.lt_trichotomous` | For any two HLCs `a` and `b`, exactly one of `a < b`, `a = b`, or `b < a` holds. | `NPB1-VALID-002`, `NPB1-MODEL-003` |
| `HLC.compare_eq_lt_iff` | Computable `HLC.compare a b = .lt` holds if and only if `a < b`. | `NPB1-VALID-002`, `NPB1-MODEL-003` |
| `Stamp.lt_irrefl` | No 4-tuple operation stamp is strictly less than itself. | `NPB1-MODEL-003` |
| `Stamp.lt_asymm` | If stamp `a < b`, then `¬(b < a)`. | `NPB1-MODEL-003` |
| `Stamp.lt_trans` | If stamp `a < b` and `b < c`, then `a < c`. | `NPB1-MODEL-003` |
| `Stamp.lt_trichotomous` | Any two stamps satisfy `a < b`, `a = b`, or `b < a`. | `NPB1-MODEL-003` |
| `Stamp.lt_or_gt_of_opId_ne` | Any two operations with distinct `op_id`s are strictly ordered, even if their `HLC` and `replica_id` are identical. | `NPB1-MODEL-003` |
| `Stamp.compare_eq_lt_iff` | Computable `Stamp.compare a b = .lt` holds if and only if `a < b`. | `NPB1-MODEL-003` |

**Supporting Lemmas and Witnesses:** `Stamp.lean` also proves UTF-8 injectivity (`utf8Bytes_inj`), strict total order and computable comparison equivalence on unsigned byte lists (`byteListLt_*`, `byteListCompare_eq_*`) and UTF-8 strings (`utf8Lt_*`, `utf8Compare_eq_*`), non-strict total order properties (`le_refl`, `le_trans`, `le_antisymm`, `le_total`), `Std.LawfulEqOrd` / `Std.OrientedOrd` / `Std.TransOrd` instances for `HLC` and `Stamp`, and 9 kernel-decided `example` checks covering prefix ordering, multi-byte UTF-8 (`"z" < "é" < "😀"`), and all four stamp tie-breakers.

### 2. `Nitpicking.BundleV1.Slot` — Generic Causal Tree Slot Reduction

**Source:** [`Nitpicking/BundleV1/Slot.lean`](Nitpicking/BundleV1/Slot.lean) — **Spec Scope:** `NPB1-MODEL-004`, `NPB1-VALID-002` items 1–3 & 7, `NPB1-VALID-003`, `NPB1-REDUCE-007`, `NPB1-REDUCE-008`.

**Why It Matters:** All five mutable slot families in `bundle-format/v1` (scalar fields, lifecycle state, labels, blocking edges, and related-to edges) share one polymorphic Causal Tree reduction algorithm. `Slot.lean` proves that strict HLC monotonicity guarantees acyclicity and finite root reachability, defines total well-founded `parentChain` and `winningPath` functions with zero `partial`, proves uniqueness of the winning path and winning end, proves that growing a losing branch with arbitrarily large timestamps can never overturn an earlier fork choice, proves all `branch_dismiss` invariants, and proves semilattice convergence at the generic slot level.

| Audited Theorem | What It Establishes | Spec Ref |
| --- | --- | --- |
| `parentChain_nodup` | The computable causal parent chain from any valid operation never visits a node twice. | `NPB1-VALID-002` item 3 |
| `parentChain_getLast_reaches_root` | The computable causal parent chain terminates at a node whose parent is the slot root. | `NPB1-VALID-002` items 1–3 |
| `acyclic_of_hlcMonotonic` | Strict HLC monotonicity (`NPB1-VALID-002` item 7) implies no operation is its own Causal Tree ancestor. | `NPB1-VALID-002` items 3 & 7 |
| `reachesRoot_of_valid` | Every operation in a `ValidSlotOps` set reaches the slot root in finitely many parent steps. | `NPB1-VALID-002` items 2–3 |
| `winningPath_spec` | The total, well-founded computable `winningPath` satisfies the declarative `IsWinningPath` specification. | `NPB1-MODEL-004` |
| `isWinningPath_unique` | At most one path can satisfy `IsWinningPath` when operation IDs are unique. | `NPB1-MODEL-004` |
| `existsUnique_winningPath` | Every `ValidSlotOps` slot has a unique winning path. | `NPB1-MODEL-004` |
| `existsUnique_winningEnd` | Every `ValidSlotOps` slot has a unique winning end. | `NPB1-MODEL-004` |
| `winningEnd_eq_none_iff` | A valid slot has `winningEnd = none` (falling back to the slot root) if and only if no operation writes to the slot. | `NPB1-MODEL-004` |
| `winningPath_stable_under_losing_branch_growth` | Adding valid operations beneath nodes outside the current `winningPath` never changes `winningPath`, regardless of how large their timestamps are. | `NPB1-MODEL-004` |
| `winningEnd_stable_under_losing_branch_growth` | Adding valid operations beneath nodes outside the current `winningPath` never changes `winningEnd`. | `NPB1-MODEL-004` |
| `reduceSlot_dismiss_non_interference` | Changing the set of dismissed `op_id`s never alters `winningPath`, `winningEnd`, or `losingEnds`. | `NPB1-REDUCE-008` |
| `alternatives_dismiss_winningPath_noop` | Dismissing any node on the winning path leaves `alternatives` unchanged. | `NPB1-REDUCE-008` |
| `alternatives_dismiss_nonLeaf_noop` | Dismissing any internal (non-leaf) node leaves `alternatives` unchanged. | `NPB1-REDUCE-008` |
| `alternatives_resurface_after_dismiss` | Appending a fresh valid child beneath a dismissed losing end leaves `winningPath`/`winningEnd` unchanged, removes the old end, and surfaces the new leaf in `alternatives` (`isInConflict = true`). | `NPB1-REDUCE-008` |
| `reduceSlot_perm` | Generic slot reduction produces the exact same `SlotOutcome` under any permutation of the operation list. | `NPB1-REDUCE-007` |
| `reduceSlot_dedupUnion_comm` | Generic slot reduction over deduplicated union is commutative (`A ∪ B = B ∪ A`). | `NPB1-REDUCE-007`, `NPB1-VALID-003` |
| `reduceSlot_dedupUnion_assoc` | Generic slot reduction over deduplicated union is associative (`(A ∪ B) ∪ C = A ∪ (B ∪ C)`). | `NPB1-REDUCE-007`, `NPB1-VALID-003` |
| `reduceSlot_dedupUnion_idem` | Generic slot reduction over deduplicated union is idempotent (`A ∪ A = A`). | `NPB1-REDUCE-007`, `NPB1-VALID-003` |

**Supporting Lemmas and Witnesses:** `Slot.lean` also proves `lookupOp` soundness, `UniqueOpIds` consequences, filter-cardinality termination measures (`strictlyBefore_length_lt`, `strictlyAfter_length_lt`), `maxByStamp` and canonical stamp sorting uniqueness (`sortByStamp_eq_of_mem_iff`), the exact partition of slot ends into `winningEnd` and `losingEnds` (`opEnd_iff_winningEnd_or_losingEnd`), specialized corollaries for losing-child and losing-end appends, and 9 concrete `example` checks.

### 3. `Nitpicking.BundleV1.Validation` — Bundle Structural Validity and Merge-Union Sufficiency

**Source:** [`Nitpicking/BundleV1/Validation.lean`](Nitpicking/BundleV1/Validation.lean) — **Spec Scope:** `NPB1-MODEL-001`–`004`, `NPB1-VALID-001`–`004`, `NPB1-REDUCE-004`.

**Why It Matters:** `Validation.lean` defines the full `bundle-format/v1` operation algebra across all 10 `op_type` variants and encodes all 7 rules of `NPB1-VALID-002` plus `NPB1-VALID-003` in the 14-field `ValidOps` predicate and `ValidBundle` wrapper. Its centerpiece result proves `NPB1-VALID-004` merge-union sufficiency: merging individually valid same-prefix bundles (two at a time or in an N-ary list) that have no conflicting duplicate `op_id`s and no colliding distinct `ticket_create` operations is **guaranteed** to produce a valid merged bundle without introducing cycles, dangling references, or broken HLC monotonicity. It also bridges bundle-level `ValidOps` down to `Slot.lean`'s `ValidSlotOps` for all five slot families.

| Audited Theorem | What It Establishes | Spec Ref |
| --- | --- | --- |
| `asciiLower_idem` | Applying ASCII-only label key lowercasing twice produces the same string as applying it once. | `NPB1-REDUCE-004` |
| `asciiLowerChar_non_ascii` | Non-ASCII Unicode code points (`≥ 128`) are left byte-for-byte untouched by label key folding. | `NPB1-REDUCE-004` |
| `sortUniqueBy_eq_of_mem_iff` | Canonical deduplicating sort under any `StrictTotalOrder` produces identical lists for sets with identical membership. | `NPB1-REDUCE-007` |
| `bundle_acyclic_of_valid` | Bundle-level strict HLC monotonicity implies no operation in a `ValidOps` set is its own Causal Tree ancestor. | `NPB1-VALID-002` items 3 & 7 |
| `bundle_reachesEmpty_of_valid` | Every operation in a `ValidOps` set reaches the virtual root `∅` in finitely many `causal_parent` steps. | `NPB1-VALID-002` items 1–3 |
| `validOps_dedupBundleUnion` | The deduplicated union of two `ValidOps` sets with no conflicting `op_id`s and no `ticket_create` collision satisfies all 14 `ValidOps` invariants. | `NPB1-VALID-002`–`004` |
| `validOps_dedupBundleUnion_of_union_uniqueTicketCreate` | Equivalent sufficiency form taking combined unique-`ticket_create` directly as the collision precondition. | `NPB1-VALID-004` |
| `validOps_dedupBundleUnion_of_cross` | Equivalent sufficiency form taking pairwise cross-set `NoCrossTicketCreateCollision` as the precondition. | `NPB1-VALID-004` |
| `bundle_acyclic_dedupBundleUnion` | Merging two valid, compatible operation sets never introduces a `causal_parent` cycle. | `NPB1-VALID-002` item 3, `NPB1-VALID-004` |
| `bundle_reachesEmpty_dedupBundleUnion` | Every operation in a merged compatible operation set still reaches the virtual root `∅`. | `NPB1-VALID-002` item 3, `NPB1-VALID-004` |
| `validOps_dedupBundleUnion_self` | Self-merging a `ValidOps` set preserves `ValidOps`. | `NPB1-VALID-003`–`004` |
| `validOps_dedupBundleUnion_assoc_left` | Merging three pairwise compatible `ValidOps` sets in left-associated order `(X ∪ Y) ∪ Z` preserves `ValidOps`. | `NPB1-VALID-004` |
| `validBundle_mergeBundles` | Merging two `ValidBundle`s that satisfy `MergeCompatibleBundles` (same prefix, no conflicting `op_id`, no `ticket_create` collision) yields a `ValidBundle`. | `NPB1-VALID-001`, `NPB1-VALID-004` |
| `validBundle_mergeBundles_self` | Self-merging a `ValidBundle` yields a `ValidBundle`. | `NPB1-VALID-004` |
| `validBundle_mergeBundles_assoc_left` | Three-way left-associated bundle merge of pairwise compatible `ValidBundle`s yields a `ValidBundle`. | `NPB1-VALID-004` |
| `validBundle_mergeBundleList` | N-ary merge (`mergeBundleList`) of any list of pairwise compatible same-prefix `ValidBundle`s (including the empty list, which yields an empty bundle with the shared prefix) yields a `ValidBundle`. | `NPB1-VALID-004` |
| `mem_mergeBundleList_iff` | An operation belongs to `mergeBundleList` if and only if it belongs to at least one input bundle. | `NPB1-VALID-003`–`004` |
| `mergeBundleList_prefix` | `mergeBundleList` preserves the shared canonical `prefix` of all input bundles. | `NPB1-VALID-001`, `NPB1-VALID-004` |
| `validSlotOps_fieldSlotOps` | Filtering a `ValidOps` bundle to a single `(ticket_id, field)` scalar slot satisfies `ValidSlotOps`. | `NPB1-MODEL-004`, `NPB1-REDUCE-002` |
| `validSlotOps_stateSlotOps` | Filtering a `ValidOps` bundle to a ticket's lifecycle state slot satisfies `ValidSlotOps`. | `NPB1-MODEL-004`, `NPB1-REDUCE-003` |
| `validSlotOps_labelSlotOps` | Filtering a `ValidOps` bundle to an ASCII-folded `(ticket_id, key)` label slot satisfies `ValidSlotOps`. | `NPB1-MODEL-004`, `NPB1-REDUCE-004` |
| `validSlotOps_blockingSlotOps` | Filtering a `ValidOps` bundle to a canonical pair's blocking slot satisfies `ValidSlotOps`. | `NPB1-MODEL-004`, `NPB1-REDUCE-005` |
| `validSlotOps_relatedSlotOps` | Filtering a `ValidOps` bundle to a canonical pair's related-to slot satisfies `ValidSlotOps`. | `NPB1-MODEL-004`, `NPB1-REDUCE-005` |

**Supporting Lemmas and Witnesses:** `Validation.lean` also proves `lookupBundleOp` and `dedupBundleOps` membership equivalences, `UniqueBundleOpIds` preservation, `ValidOps` invariance under membership equivalence and permutation, `StrictTotalOrder` instances for UTF-8 strings, string pairs, and canonical `Endpoints`, slot-extractor membership characterizations, and 2 `decide` examples verifying ASCII folding preserves `'Ü'`.

### 4. `Nitpicking.BundleV1.Reduce` — Total Reduction Across All 10 Operation Types

**Source:** [`Nitpicking/BundleV1/Reduce.lean`](Nitpicking/BundleV1/Reduce.lean) — **Spec Scope:** `NPB1-REDUCE-001`–`009`.

**Why It Matters:** `Reduce.lean` defines the complete, executable, zero-`partial` specification reducer (`reduceOps` and `reduceBundle`) producing `ReducedState` — covering ticket existence and tombstones, all five scalar fields, irreversible `"closed"` precedence and earliest close HLC, ASCII-folded labels with winning casing, pair-scoped blocking/related sets and active projections, grow-only deduplicated comments with `possibly_diverged_slots`, and ticket-perspective audit history. Because `Convergence.lean` and `CommentDivergence.lean` prove the main behavioral theorems directly over `Reduce.lean`'s definitions, `Reduce.lean` audits its foundational reduction helpers.

| Audited Theorem | What It Establishes | Spec Ref |
| --- | --- | --- |
| `minOpByStamp_eq_of_mem_iff` | Selecting the operation with the smallest 4-tuple stamp (used for earliest close and duplicate `comment_id` tie-breaking) depends only on set membership. | `NPB1-REDUCE-003`, `NPB1-REDUCE-006`, `NPB1-REDUCE-007` |
| `pairwise_sortCommentsByOrder` | `sortCommentsByOrder` always produces a list strictly sorted by `(wall_time_ms, stamp)`. | `NPB1-REDUCE-006` |
| `sortCommentsByOrder_map_of_preserves_order` | Any transformation preserving `(wall_time_ms, stamp)` commutes with canonical comment sorting (used to prove comment dismissal preserves exact comment order). | `NPB1-REDUCE-006`, `NPB1-REDUCE-009` |
| `isClosedTicket_eq_true_iff` | `isClosedTicket ops tid = true` holds if and only if some `state_set("closed")` operation in `ops` targets `tid`. | `NPB1-REDUCE-003` |

**Supporting Definitions and Lemmas:** `Reduce.lean` also proves total well-founded `bundleAncestorChainFrom`, `minOpByStamp` minimality and membership lemmas, predicate characterizations for `dismissedOpIds`, `knownTicketIds`, `deletedTicketIds`, and `activeTicketIds`, and irreflexivity/transitivity/comparison lemmas for `commentOrderLt`.

### 5. `Nitpicking.BundleV1.Convergence` — Full Bundle-Format/v1 Invariants and Merge Convergence

**Source:** [`Nitpicking/BundleV1/Convergence.lean`](Nitpicking/BundleV1/Convergence.lean) — **Spec Scope:** `NPB1-VALID-003`–`004`, `NPB1-REDUCE-001`–`008`.

**Why It Matters:** `Convergence.lean` proves every domain-level reduction invariant across the full `bundle-format/v1` specification and composes `NPB1-VALID-004` merge validity with `NPB1-REDUCE-007` mathematical convergence — establishing that any two or more compatible same-prefix bundles converge to the exact same `ReducedState` (including materialized tickets, slot outcomes, alternatives, comments, `possibly_diverged_slots`, active relationships, and audit history) regardless of merge order, grouping, duplication, or operation list order. It also includes machine-checked non-vacuity witnesses proving the theorem preconditions are actually satisfiable and a negative witness proving cross-prefix merges are rejected.

| Audited Theorem | What It Establishes | Spec Ref |
| --- | --- | --- |
| `isDeletedTicket_mono` | Once a `ticket_delete` exists for a ticket, growing the operation set can never un-delete it. | `NPB1-REDUCE-001` |
| `tombstone_irreversible_under_merge` | A ticket deleted in either merge operand stays deleted and unmaterialized in the merged reduced state. | `NPB1-REDUCE-001` |
| `isClosedTicket_mono` | Once a `state_set("closed")` exists for a ticket, growing the operation set can never un-close it. | `NPB1-REDUCE-003` |
| `closed_precedence_and_suppresses_alternatives` | Any `state_set("closed")` forces lifecycle state `"closed"` (even against higher-stamped open/deferred branches) and suppresses all state slot alternatives. | `NPB1-REDUCE-003`, `NPB1-REDUCE-008` |
| `reduceTicket_closed_precedence` | In any materialized ticket with a `state_set("closed")`, `mt.state = .closed` and `mt.stateSlot.alternatives = []`. | `NPB1-REDUCE-003`, `NPB1-REDUCE-008` |
| `earliestCloseOp_min_hlc` | `earliestCloseOp` achieves both minimum `HLC` and minimum 4-tuple stamp among all `state_set("closed")` operations for the ticket. | `NPB1-REDUCE-003` |
| `earliestCloseHlc_tie_deterministic` | Any two minimal-HLC close operations share the exact same `HLC` equal to `earliestCloseHlc` (smallest 4-tuple stamp selection is established by `earliestCloseOp_min_hlc`). | `NPB1-REDUCE-003`, `NPB1-REDUCE-009` |
| `reduceLabelForKey_preserves_winning_casing` | When a label slot's winning end is `label_set(origKey, value)`, the reduced label preserves `origKey` verbatim rather than the folded lowercase key. | `NPB1-REDUCE-004` |
| `isEndpointDeleted_symm` | Endpoint deletion status for a pair `{a, b}` is symmetric in `a` and `b`. | `NPB1-REDUCE-005` |
| `blockingSlot_alternatives_suppressed_of_deleted` | Deleting either endpoint of a canonical pair forces its blocking slot `alternatives` to `[]`. | `NPB1-REDUCE-005`, `NPB1-REDUCE-008` |
| `relatedSlot_alternatives_suppressed_of_deleted` | Deleting either endpoint of a canonical pair forces its related-to slot `alternatives` to `[]`. | `NPB1-REDUCE-005`, `NPB1-REDUCE-008` |
| `activeBlockedBy_omits_deleted_endpoint` | The global active `blocked_by` projection contains no edge touching any deleted ticket. | `NPB1-REDUCE-005` |
| `activeRelated_omits_deleted_endpoint` | The global active `related` projection contains no edge touching any deleted ticket. | `NPB1-REDUCE-005` |
| `ticketRelationships_omit_deleted_peer` | A materialized ticket's `blockedBy`, `blocks`, and `relatedTo` lists omit every deleted peer. | `NPB1-REDUCE-005` |
| `relationshipSets_invariant_under_ticketDelete` | Adding a `ticket_delete` leaves the raw `blockingRelationshipSet` and `relatedRelationshipSet` unchanged (edges are retained behind the scenes while hidden from active projections). | `NPB1-REDUCE-005` |
| `winningCommentOp_smallest_stamp` | Duplicate `comment_add` operations sharing a `comment_id` deterministically pick the one with the smallest 4-tuple stamp. | `NPB1-REDUCE-006` |
| `reduceCommentsForTicket_sorted` | Reduced comments for every ticket are strictly sorted ascending by `(wall_time_ms, stamp)`. | `NPB1-REDUCE-006` |
| `projectBlockingDirection_perspective` | Audit history projects `a_blocked_by_b`, `b_blocked_by_a`, and `none` into the exact `blocked_by` / `blocks` / `none` perspective for both `ticket_a` and `ticket_b`. | `NPB1-REDUCE-006` |
| `reduceOps_eq_of_mem_iff` | Full `ReducedState` across all 10 `op_type`s depends solely on operation set membership. | `NPB1-REDUCE-007` |
| `reduceOps_perm` | Full `ReducedState` is invariant under arbitrary permutations of the operation list. | `NPB1-REDUCE-007` |
| `reduceOps_dedupBundleUnion_comm` | Full reduction over deduplicated union is commutative when the union is valid. | `NPB1-REDUCE-007` |
| `reduceOps_dedupBundleUnion_assoc` | Full reduction over deduplicated union is associative when both associations are valid. | `NPB1-REDUCE-007` |
| `reduceOps_dedupBundleUnion_idem` | Full reduction over deduplicated union is idempotent (`reduceOps (X ∪ X) = reduceOps X`). | `NPB1-REDUCE-007` |
| `reduceBundle_merge_comm` | Bundle-level merge reduction is commutative when the merged bundle is valid. | `NPB1-REDUCE-007` |
| `reduceBundle_merge_assoc` | Bundle-level merge reduction is associative when the merged bundles are valid. | `NPB1-REDUCE-007` |
| `reduceBundle_merge_idem` | Bundle-level merge reduction is idempotent. | `NPB1-REDUCE-007` |
| `reduceOps_merge_comm_of_valid` | Composed `NPB1-VALID-004` + `NPB1-REDUCE-007`: individual `ValidOps` plus compatibility imply commutative merged reduction (deriving merged validity internally). | `NPB1-VALID-004`, `NPB1-REDUCE-007` |
| `reduceOps_merge_assoc_of_valid` | Composed `NPB1-VALID-004` + `NPB1-REDUCE-007`: individual `ValidOps` plus pairwise compatibility imply associative three-way merged reduction. | `NPB1-VALID-004`, `NPB1-REDUCE-007` |
| `reduceBundle_merge_comm_of_valid` | Composed bundle-level commutativity directly from individual `ValidBundle`s and `MergeCompatibleBundles`. | `NPB1-VALID-004`, `NPB1-REDUCE-007` |
| `reduceBundle_merge_assoc_of_valid` | Composed bundle-level associativity directly from individual `ValidBundle`s and pairwise `MergeCompatibleBundles`. | `NPB1-VALID-004`, `NPB1-REDUCE-007` |
| `reduceBundle_mergeBundleList_perm_of_valid` | N-ary merge convergence: merging any permutation of a compatible list of same-prefix `ValidBundle`s yields the exact same `ReducedState`. | `NPB1-VALID-004`, `NPB1-REDUCE-007` |
| `exAllTenOps_valid` (witness) | Non-vacuity witness: a concrete 15-operation fixture exercising all 10 `op_type`s satisfies `ValidOps`. | `NPB1-MODEL-002`, `NPB1-VALID-002` |
| `exMergeBundles_valid_union` (witness) | Non-vacuity witness: two concrete same-prefix bundles satisfy `ValidBundle`, `MergeCompatibleBundles`, and `ValidBundle (mergeBundles b1 b2)`. | `NPB1-VALID-004` |
| `exCrossPrefix_merge_invalid` (witness) | Negative witness: merging individually valid `"AAA"` and `"BBB"` bundles fails `ValidBundle` (proving prefix enforcement is non-trivial). | `NPB1-VALID-001`, `NPB1-VALID-004` |

**Supporting Lemmas and Witnesses:** `Convergence.lean` also proves 39 additional per-component `*_eq_of_mem_iff` invariance bridges beyond `reduceOps_eq_of_mem_iff` above (covering every field, slot, label, relationship, comment, divergence, and audit helper — including `obsOpIds_eq_of_mem_iff` and `computePossiblyDivergedSlots_eq_of_mem_iff`, which are audited in `CommentDivergence.lean`), `deletedTicket_not_materialized`, `reduceLabelForKey_absent_of_remove`, left/right endpoint suppression corollaries, and 8 executable `example` checks.

### 6. `Nitpicking.BundleV1.CommentDivergence` — Comment Context Divergence Invariants

**Source:** [`Nitpicking/BundleV1/CommentDivergence.lean`](Nitpicking/BundleV1/CommentDivergence.lean) — **Spec Scope:** `NPB1-REDUCE-007`, `NPB1-REDUCE-008` item 4, `NPB1-REDUCE-009`.

**Why It Matters:** When concurrent replicas edit a ticket while another replica posts a comment, the comment may have been written against outdated context. `NPB1-REDUCE-009` computes `possibly_diverged_slots` from two sources — Part 1 (observed slot writes that lost or whose peer was deleted) and Part 2 (unobserved winning writes with an earlier HLC than the comment) — while allowing dismissal via `branch_dismiss`. `CommentDivergence.lean` proves `Obs(c)` soundness and completeness, canonical ASCII sorting, permutation invariance, HLC-tie determinism on closure, all Part 1 and Part 2 positive triggers, the deleted-peer relationship asymmetry, zero-side-effect comment dismissal, and clean-history non-false-positive guarantees (including sequential edits written after the comment).

| Audited Theorem | What It Establishes | Spec Ref |
| --- | --- | --- |
| `mem_bundleAncestorChainFrom_iff` | Computable `bundleAncestorChainFrom` contains an `op_id` if and only if that operation is a Causal Tree ancestor-or-self of the starting operation. | `NPB1-REDUCE-009` |
| `mem_obsOpIds_iff` | Computable `obsOpIds` is sound and complete for the declarative `Obs(c)` ancestor closure of `observed_slot_ops`. | `NPB1-REDUCE-009` |
| `mem_commentObsOpIds_iff` | `commentObsOpIds` is sound and complete for a `comment_add` operation's `Obs(c)` set. | `NPB1-REDUCE-009` |
| `commentObsOpIds_eq_of_mem_iff` | A comment's `Obs(c)` set depends only on operation set membership. | `NPB1-REDUCE-007`, `NPB1-REDUCE-009` |
| `commentObsOpIds_perm` | A comment's `Obs(c)` set is invariant under operation list permutations. | `NPB1-REDUCE-007`, `NPB1-REDUCE-009` |
| `obsOpIds_strictlySortedUtf8` | `obsOpIds` is deduplicated and strictly sorted in ascending unsigned UTF-8 order. | `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_strictlySortedUtf8` | `possibly_diverged_slots` is always deduplicated and strictly sorted in ascending unsigned UTF-8/ASCII order. | `NPB1-REDUCE-009` |
| `obsOpIds_eq_of_mem_iff` (defined in `Convergence.lean`) | `obsOpIds` depends only on operation set membership. | `NPB1-REDUCE-007`, `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_eq_of_mem_iff` (defined in `Convergence.lean`) | `computePossiblyDivergedSlots` depends only on operation set membership. | `NPB1-REDUCE-007`, `NPB1-REDUCE-009` |
| `obsOpIds_perm` | `obsOpIds` is invariant under operation list permutations. | `NPB1-REDUCE-007`, `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_perm` | `computePossiblyDivergedSlots` is invariant under operation list permutations. | `NPB1-REDUCE-007`, `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_earliestClose_hlc_tie_deterministic` | When multiple `state_set("closed")` operations tie at the minimum HLC, `"state"` divergence depends solely on whether that shared HLC is strictly less than `hlc(c)`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_observed_field` | Part 1 trigger: an observed `field_update` not on its slot's winning path flags `"field:<field>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_observed_labelSet` | Part 1 trigger: an observed `label_set` not on its folded slot's winning path flags `"label:<lowercase_key>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_observed_labelRemove` | Part 1 trigger: an observed `label_remove` not on its folded slot's winning path flags `"label:<lowercase_key>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_observed_state` | Part 1 trigger: an observed `state_set` that is off the winning path — or any non-closed observation on a closed ticket without an observed close — flags `"state"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_observed_blocking_active_peer` | Part 1 trigger: an observed `blocking_set` with a non-deleted peer that is off the winning path flags `"blocking:<peer>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_observed_related_active_peer` | Part 1 trigger: an observed `related_set` with a non-deleted peer that is off the winning path flags `"related_to:<peer>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_observed_blocking_deleted_peer` | Part 1 trigger: an observed active (`direction ≠ none`) `blocking_set` whose peer was deleted flags `"blocking:<peer>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_observed_related_deleted_peer` | Part 1 trigger: an observed active (`state = present`) `related_set` whose peer was deleted flags `"related_to:<peer>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_unobserved_field` | Part 2 trigger: a winning-path `field_update` outside `Obs(c)` with `hlc < hlc(c)` flags `"field:<field>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_unobserved_label` | Part 2 trigger: a winning-path label op outside `Obs(c)` with `hlc < hlc(c)` flags `"label:<lowercase_key>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_unobserved_state_open` | Part 2 trigger (non-closed ticket): a winning-path `state_set` outside `Obs(c)` with `hlc < hlc(c)` flags `"state"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_unobserved_state_closed` | Part 2 trigger (closed ticket): no observed close op and an earliest `state_set("closed")` with `hlc < hlc(c)` flags `"state"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_unobserved_blocking` | Part 2 trigger: a winning-path `blocking_set` with an active peer outside `Obs(c)` and `hlc < hlc(c)` flags `"blocking:<peer>"`. | `NPB1-REDUCE-009` |
| `mem_computePossiblyDivergedSlots_of_unobserved_related` | Part 2 trigger: a winning-path `related_set` with an active peer outside `Obs(c)` and `hlc < hlc(c)` flags `"related_to:<peer>"`. | `NPB1-REDUCE-009` |
| `divergedSlotForObservedRef_blocking_deleted_peer` | Deleted-peer asymmetry (blocking): flags `"blocking:<peer>"` if and only if the observed write was active (`direction ≠ none`); observing `none` yields `none`. | `NPB1-REDUCE-009` |
| `divergedSlotForObservedRef_related_deleted_peer` | Deleted-peer asymmetry (related-to): flags `"related_to:<peer>"` if and only if the observed write was `present`; observing `absent` yields `none`. | `NPB1-REDUCE-009` |
| `unobservedBlockingDivergedSlots_omits_deleted_peer` | Part 2 never emits `"blocking:<peer>"` when `peer` is deleted. | `NPB1-REDUCE-009` |
| `unobservedRelatedDivergedSlots_omits_deleted_peer` | Part 2 never emits `"related_to:<peer>"` when `peer` is deleted. | `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_eq_nil_of_dismissed` | Any `branch_dismiss` naming `c.opId` clears `c`'s `possibly_diverged_slots` to `[]`. | `NPB1-REDUCE-009` |
| `reduceFieldSlot_cons_commentDismiss` | Adding a `branch_dismiss` targeting a comment leaves every scalar field slot outcome unchanged. | `NPB1-REDUCE-008` item 4 |
| `reduceStateSlot_cons_commentDismiss` | Adding a `branch_dismiss` targeting a comment leaves the lifecycle state slot outcome unchanged. | `NPB1-REDUCE-008` item 4 |
| `reduceLabelSlot_cons_commentDismiss` | Adding a `branch_dismiss` targeting a comment leaves every label slot outcome unchanged. | `NPB1-REDUCE-008` item 4 |
| `reduceBlockingSlot_cons_commentDismiss` | Adding a `branch_dismiss` targeting a comment leaves every blocking slot outcome unchanged. | `NPB1-REDUCE-008` item 4 |
| `reduceRelatedSlot_cons_commentDismiss` | Adding a `branch_dismiss` targeting a comment leaves every related-to slot outcome unchanged. | `NPB1-REDUCE-008` item 4 |
| `computePossiblyDivergedSlots_cons_branchDismiss_other` | Any fresh `branch_dismiss` (whether slot-targeting or comment-targeting) that does not name `c'` leaves `c'`'s `possibly_diverged_slots` unchanged. | `NPB1-REDUCE-008`, `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_cons_commentDismiss_other` | Corollary: dismissing another comment leaves `c'`'s `possibly_diverged_slots` unchanged. | `NPB1-REDUCE-009` |
| `reduceCommentsForTicket_cons_commentDismiss` | Dismissing a comment preserves exact comment list length, order, visibility, metadata, and every other comment's divergence, clearing only the targeted comment's `possibly_diverged_slots`. | `NPB1-REDUCE-006`, `NPB1-REDUCE-009` |
| `reduceTicket_cons_commentDismiss` | Full ticket-level non-interference: dismissing a comment changes nothing in `MaterializedTicket` except that comment's `possibly_diverged_slots` (and audit history). | `NPB1-REDUCE-008`, `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_eq_nil_of_clean_history` | When `CleanObservedContext` and `NoUnobservedEarlierWinningWrites` both hold, `possibly_diverged_slots = []`. | `NPB1-REDUCE-009` |
| `mem_obsOpIds_of_winningPath_le_hlc` | Observing any winning-path node `wObs` automatically includes every earlier winning-path node (`w.hlc ≤ wObs.hlc`) inside `Obs(c)`. | `NPB1-REDUCE-009` |
| `mem_obsOpIds_of_winningPath_end` | Observing a slot's `winningEnd` covers the entire `winningPath` inside `Obs(c)`. | `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_eq_nil_of_observing_winning_prefix` | Generalized clean-history theorem: a comment observing a winning prefix never false-positives even when sequential edits are appended after the comment. | `NPB1-REDUCE-009` |
| `computePossiblyDivergedSlots_eq_nil_of_observing_winning_ends` | A comment observing the current winning ends (and close state if closed) never produces false-positive divergence. | `NPB1-REDUCE-009` |
| `exDivOps_valid` (witness) | Non-vacuity witness: a concrete fixture mirroring `05-model-validity-and-reduction.yaml` satisfies `ValidOps`. | `NPB1-VALID-002`, `NPB1-REDUCE-009` |

**Supporting Witnesses:** `CommentDivergence.lean` also includes 4 executable `example` checks mirroring `reduce-comment-possible-context-divergence-and-dismissal`, permutation invariance of `exDivOps`, `reduce-comment-divergence-mixed-case-label-lowercase`, and the closed-ticket HLC-tie scenario from [`specs/bundle-format/v1/examples/05-model-validity-and-reduction.yaml`](../specs/bundle-format/v1/examples/05-model-validity-and-reduction.yaml).

### 7. `Nitpicking.BundleV1.Differential` — Computable Structural Validators

**Source:** [`Nitpicking/BundleV1/Differential.lean`](Nitpicking/BundleV1/Differential.lean) — **Spec Scope:** `NPB1-VALID-001`–`004`.

**Why It Matters:** `Validation.lean` states structural validity as mathematical propositions (`Prop`), which cannot be executed directly on JSON inputs at runtime. `Differential.lean` implements total, zero-`partial` computable validators (`checkValidOps`, `checkValidBundle`, and `checkValidMergeUnion`), proves them sound and complete against the propositional definitions, and wraps them with Lean 4's built-in `Lean.Data.Json` codec (`runCrdtOracle`) so the differential oracle runs the exact mathematically verified model.

| Audited Theorem | What It Establishes | Spec Ref |
| --- | --- | --- |
| `checkValidOps_eq_ok_iff` | Computable `checkValidOps ops = .ok ()` holds if and only if propositional `ValidOps ops` holds (full soundness and completeness). | `NPB1-VALID-002`, `NPB1-VALID-003` |
| `checkValidBundle_isOk_iff` | Computable `(checkValidBundle b).isOk = true` holds if and only if propositional `ValidBundle b` holds (full soundness and completeness). | `NPB1-VALID-001`–`003` |
| `checkValidMergeUnion_sound` | When `checkValidMergeUnion` returns `.ok (pfx, deduped)`, the bundle list is nonempty, every bundle shares `pfx` and satisfies `ValidBundle`, `NoConflictingBundleOpId` holds across the combined operations, `deduped` is the deduplicated union, and `ValidOps deduped` holds. | `NPB1-VALID-004` |

**Supporting Lemmas:** `Differential.lean` proves 16 exact `= true ↔ Prop` equivalence theorems covering every individual `NPB1-VALID-001`–`003` rule (`isStrictlySortedUtf8`, `checkOpDomainValid`, `checkValidParentForOp`, `checkOpMatchesPrefix`, `hasNoConflictingOpId`, `hasUniqueOpIds`, `checkRootNullability`, `checkUniqueTicketCreate`, `checkParentExists`, `checkParentScope`, `checkParentTypeValid`, `checkEndpointsExist`, and all four `checkHlc*Mono` checks), plus 4 ancestor-chain and reachability equivalence lemmas (`mem_bundleAncestorChainFrom_iff_of_hlcMono`, `checkDeleteLeavesReachable_eq_true_iff`, `checkCommentObservedReachable_eq_true_iff`) and `checkMergeInputBundles_sound`.


## Differential Oracle and Go Cross-Check (`make verify-formal-diff`)

Machine-checked proofs establish that the Lean specification model satisfies every mathematical invariant, while `make verify-formal-diff` bridges that proven model to the production Go implementation in [`internal/crdt/`](../internal/crdt/).

### Native Lean Executable (`crdt-oracle`)

[`Nitpicking/BundleV1/OracleMain.lean`](Nitpicking/BundleV1/OracleMain.lean) provides the thin `_root_.main` entry point for the `[[lean_exe]] crdt-oracle` target in [`lakefile.toml`](lakefile.toml) (kept outside [`Nitpicking.lean`](Nitpicking.lean) so `_root_.main` never pollutes the proof library). The compiled native binary reads single or batched JSON requests (`bundle` or `merge`) from `stdin`, executes `checkValidBundle` / `checkValidMergeUnion` and `reduceOps` directly from the proven modules, and emits canonical JSON results — including exact `valid` status, `error_kind` (`prefix_mismatch`, `conflicting_duplicate_op_id`, `ticket_id_collision`, `structural_violation`), and the complete `ReducedState` — to `stdout`.

### Go Cross-Check and Fuzz Harness

[`internal/crdt/differential_formal_test.go`](../internal/crdt/differential_formal_test.go) (`//go:build formal`, `package crdt_test`) drives `formal/.lake/build/bin/crdt-oracle` and compares every output field against `crdt.ValidateBundle`, `crdt.ValidateMergeUnion`, and `crdt.Reduce` using `cmp.Diff`:

| Test or Fuzz Target | What It Cross-Checks Against `crdt-oracle` | Spec Ref |
| --- | --- | --- |
| `TestDifferentialCRDT_RandomizedValidBundles` | 120 seeded multi-replica valid Causal Trees (1–5 tickets, 2–5 replicas, 10–59 operations across all 10 `op_type`s, deliberate HLC ties, mixed-case labels, duplicate `comment_id`s, `wall_time_ms` collisions, `branch_dismiss` with re-surfacing, `ticket_delete`, and injected identical duplicates), plus reversed-order permutation invariance on 20 bundles. | `NPB1-MODEL-002`–`004`, `NPB1-VALID-002`–`003`, `NPB1-REDUCE-001`–`009` |
| `TestDifferentialCRDT_RandomizedMergeUnions` | 60 multi-replica histories partitioned into 2–4 individually valid self-contained bundles, verified in both forward and reversed bundle merge orders. | `NPB1-VALID-004`, `NPB1-REDUCE-007` |
| `TestDifferentialCRDT_TargetedEdgeCases` | Two adversarial hand-crafted scenarios with both Lean-vs.-Go diffing and direct value assertions: (1) HLC-tied `state_set("closed")` overriding a higher-stamped `deferred` write with 6 comment-divergence probes; (2) deleted-peer relationship asymmetry, dismissal plus re-surfacing, ASCII label casing preservation (`"ENV"` vs. `"env"`), and duplicate `comment_id` smallest-stamp tie-breaking. | `NPB1-REDUCE-003`–`009` |
| `TestDifferentialCRDT_StructuralValidationMutations` | 44 targeted cases — 39 single-bundle cases (1 positive case `valid003_identical_duplicate_accepted` confirming identical-duplicate deduplication plus 38 invalid mutations) and 5 invalid multi-bundle merge cases — exercising every rule of `NPB1-VALID-001`–`004` (conflicting duplicate `op_id`, root nullability, `ticket_id_collision`, missing/cross-ticket/wrong-type parents, self-cycles and 2-node cycles, per-`op_type` parent constraints, missing endpoint creates, unreachable delete/comment observations, all four HLC monotonicity classes, empty merges, `prefix_mismatch`, non-self-contained inputs, and cross-bundle collisions), verifying matching `valid` status and exact `error_kind` on every rejection. | `NPB1-VALID-001`–`004` |
| `TestDifferentialCRDT_RandomizedStructuralMutations` | 50 randomized valid bundles each mutated with one of 7 structural faults (missing parent, HLC regression, conflicting duplicate `op_id`, duplicate `ticket_create`, self-cycle, root nullability violation, or wrong prefix), verifying identical rejection and `error_kind`. | `NPB1-VALID-001`–`004` |
| `FuzzDifferentialCRDT` | Native Go fuzz target (run opt-in via `go test -tags formal -fuzz=FuzzDifferentialCRDT ./internal/crdt`) generating arbitrary valid single bundles, valid multi-bundle merges, mutated single bundles, and invalid multi-bundle merges. | `NPB1-VALID-001`–`004`, `NPB1-REDUCE-001`–`009` |

Run the standard differential suite from the repository root with:

```shell
make verify-formal-diff
```
