# Nitpicking Operation Model and Bundle Format, Version 1 (`bundle-format/v1`) — Specification

- **Version:** 1.0.0
- **Version Date:** 2026-12-13
- **Status:** Approved


## 1. Purpose

This specification defines the durable operation model, structural validity rules, deterministic Causal Tree reduction rules, and version `1` binary wire file format (`bundle-format/v1`) for Nitpicking. A version `1` Nitpicking bundle serializes the complete, durable Causal Tree operation set of a single-prefix Nitpicking database — excluding strictly local work claims — into a compact, opaque, self-described binary byte stream that transfers losslessly across independently implemented Nitpicking stacks without string-key overhead, schema-compiler toolchains, or ambiguity between null, empty, and absent values.

Because the reduction rules define what a bundle means and any bundle producer or consumer must know which operation sets are valid and what ticket state they produce, the logical operation model, canonical value forms, structural validity checks, and reduction semantics live alongside the version `1` wire encoding in this document. Any conforming implementation writing a version `1` bundle produces a canonical byte stream that any other conforming implementation can decode, validate, and reduce to the exact same materialized ticket state, while rejecting unsupported format versions, malformed wire streams, and structurally invalid operation sets.


## 2. Scope

### In Scope

- Canonical value forms for durable data: UTF-8 and RFC 9839 Unicode Assignables, `Prefix`, canonical `TicketID`, canonical `CommentID`, `Priority`, `State`, `Title`, `Description`, `AcceptanceCriteria`, `Author`, `LabelKey`, `LabelValue`, `CommentBody`, and whole-millisecond UTC timestamps.
- The logical `Bundle` and `Operation` data model, the ten `op_type` variants and their `causal_parent` and payload rules, and the 4-tuple operation-stamp total order.
- Structural and domain validity of a self-contained bundle and of combined same-prefix self-contained bundles, including Causal Tree acyclicity, per-operation parent constraints, symmetric relationship endpoint existence, `observed_leaf_ops` and `observed_slot_ops` invariants, and conflicting duplicate `op_id` detection.
- Deterministic Causal Tree reduction rules from any valid operation set to materialized ticket state, unreviewed alternatives, comments (including possible context divergence and dismissal), and audit history, together with mathematical convergence (commutativity, associativity, and idempotency of set union followed by reduction).
- File framing, version identification, Core Deterministic CBOR encoding rules, closed integer-keyed map schemas, and the normative CDDL grammar for version `1` bundle byte streams.
- Lossless round-trip equivalence between logical `Bundle` values and version `1` byte streams, opaque wire-level rejection categories (`unsupported_version` and `invalid_bundle`), and version `1` immutability.

### Out of Scope

- Command-line interfaces, workspace discovery, Hybrid Logical Clock generation and advancement on write, lenient CLI input parsing, computed readiness, local claims, diagnostics, automated fixes, and merge conflict-reporting structures.
- Host-language encoder and decoder API shapes, function signatures, and error representations, as well as programming-language bindings, concurrency models, and memory-allocation strategies.
- Partial, incremental, diff, or delta bundles — a version `1` bundle always represents a complete single-workspace Nitpicking database.
- Transport, filesystem, storage, and streaming I/O layers, including any I/O, read, or write failures they encounter.
- Outer compression, filename conventions, extensions, filesystem paths, media-type registration, checksums, signatures, and encryption.
- Plain current-state JSON interchange formats, external issue-tracker importers, and legacy database migration formats.


## 3. Assumptions

- Producers and consumers operate in non-adversarial workflows and rely on standard CBOR decoders to reject syntactically invalid CBOR.
- Callers that read or write bundles over files, pipes, sockets, or compressed streams handle streaming and transport I/O errors in their own I/O layer independently of this specification.
- Callers requiring outer compression, tamper detection, authenticity, or confidentiality wrap the opaque bundle byte stream externally.


## 4. Constraints

- **Technology Neutrality:** No requirement in this specification mandates a programming language, runtime, CBOR library, schema compiler, or third-party package.
- **Full-Database Representation:** Every version `1` bundle represents a complete single-prefix Nitpicking database; partial diff or delta encodings are excluded from this format.
- **Opaque Binary File Representation:** Version `1` bundles are binary CBOR Sequences (RFC 8742) carrying a mandatory NUL (`0x00`) byte inside the fixed header magic so binary-versus-text heuristics, such as those used by git, classify even a zero-operation bundle as opaque binary data. Outside the format codec, the file is treated as an opaque binary blob whose wire rejection outcomes do not leak internal container or parser formats.
- **No String Map Keys:** Every CBOR map in version `1` uses compact unsigned integer keys exclusively and follows a closed map schema (`NPB1-FRAME-006`); string map keys are prohibited on the wire.
- **Strict Deterministic Wire Encoding:** Version `1` files conform to RFC 8949 Section 4.2 Core Deterministic Encoding and strictly ascending 4-tuple operation-stamp order so every valid operation set has a single unambiguous byte representation.
- **Local-Only Claims Excluded:** Strictly local work claims never enter `Bundle` records, `Operation` records, or version `1` wire streams.


## 5. Conventions and Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 (RFC 2119 and RFC 8174) when, and only when, they appear in all capitals, as shown here.

Within this document, the Purpose section, sections whose headings are marked "(Non-normative)", and passages labeled "Note", "Rationale", or "Example" are non-normative: they explain the requirements and impose no obligations. All other content of this document is normative.

### Conformance Boundary

This specification establishes the conformance floor, not the ceiling. A conformant implementation satisfies every applicable normative requirement in this document for every logical `Bundle` and version `1` bundle byte stream it validates, reduces, writes, or reads. An implementation is permitted to expose any host-language interface — buffered byte slices, streaming readers and writers, header-only inspection helpers, in-memory reduction helpers, or language-idiomatic types and error wrappers — so long as no addition alters the version `1` wire byte layout, changes any reduction result, relaxes any validity or rejection rule, weakens a required guarantee, or violates a stated constraint.

Every CBOR map defined in version `1` of this specification is **closed** per `NPB1-FRAME-006` (unknown map keys, missing map keys, and non-integer map keys are invalid).

### Requirement Identifiers

Every normative requirement carries a unique, stable, category-prefixed identifier of the form `NPB1-<CATEGORY>-<NNN>` (for example, `NPB1-TYPE-001`, `NPB1-MODEL-002`, `NPB1-VALID-001`, `NPB1-REDUCE-001`, or `NPB1-FRAME-001`). Identifiers remain stable across reorganizations and are never reused.


## 6. Format Overview (Non-normative)

A version `1` Nitpicking bundle is a CBOR Sequence (RFC 8742) consisting of one tagged header item followed by `operation_count` untagged operation items in strictly ascending 4-tuple operation-stamp order. The item-shape notation below uses Concise Data Definition Language (CDDL, RFC 8610), where `#6.55799(...)` denotes CBOR Major Type 6 tag `55799` wrapping the enclosed item and `h'...'` denotes a hexadecimal byte string:

| Sequence Position | CBOR Item (CDDL) | Summary |
| --- | --- | --- |
| Item `0` | `#6.55799({0..3})` | Self-described CBOR tag `55799` wrapping the closed header map: magic `h'4E504200'` (`"NPB\0"`), `bundle_version` (`1`), `prefix`, and `operation_count`. |
| Items `1..N` | `{0..8}` / `{0..5, 7, 8}` | Closed operation map carrying common envelope fields (`op_id`, `causal_parent`, `replica_id`, `hlc`, `wall_time_ms`, `author`), scope key `6` (`ticket_id` for ticket-scoped operations, `[ticket_a, ticket_b]` endpoints for pair-scoped relationship operations, or omitted for `branch_dismiss`), `op_type`, and a closed integer-keyed `payload` map selected by `op_type`. |

**Example:** An empty version `1` bundle for prefix `"PRJ"` (`operation_count: 0`) is the exact 19-byte sequence:

```text
D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00
```

Breakdown: `D9 D9 F7` (tag `55799`), `A4` (4-pair definite map), `00` (key `0`), `44 4E 50 42 00` (4-byte CBOR byte string `"NPB\0"`), `01` (key `1`), `01` (`bundle_version = 1`), `02` (key `2`), `63 50 52 4A` (`"PRJ"`), `03` (key `3`), `00` (`operation_count = 0`).


## 7. Canonical Value Forms

These requirements define the canonical syntax and encoding of durable domain values stored inside operations and bundles.

**NPB1-TYPE-001:** All text values in a logical `Bundle` MUST be encoded as valid UTF-8 sequences of Unicode scalar values conforming to The Unicode Standard (Version 16.0.0) and RFC 3629, and MUST contain exclusively code points belonging to the **Unicode Assignables** subset defined in RFC 9839 (rejecting surrogates, permanent noncharacters, `U+007F` DEL, C1 controls `U+0080`–`U+009F`, and C0 controls `U+0000`–`U+001F` other than horizontal tab `U+0009`, line feed `U+000A`, and carriage return `U+000D`). Stored text values MUST be preserved byte-for-byte verbatim without silent Unicode normalization, whitespace trimming, or case folding.

**NPB1-TYPE-002:** A `Prefix` MUST consist of 1–10 uppercase ASCII letters (`A`–`Z`).

**NPB1-TYPE-003:** A canonical `TicketID` MUST have the form `<PREFIX>-<SUFFIX>`, where `<PREFIX>` is a valid `Prefix` (`NPB1-TYPE-002`) whose uppercase ASCII prefix equals `bundle.prefix` (`NPB1-VALID-001`) and `<SUFFIX>` consists of exactly 6 lowercase characters drawn from the 32-character Crockford's Base32 alphabet `0123456789abcdefghjkmnpqrstvwxyz` (omitting `i`, `l`, `o`, and `u`).

**NPB1-TYPE-004:** A canonical `CommentID` MUST have the form `<TICKET_ID>-c<COMMENT_SUFFIX>` (equivalently `<PREFIX>-<TICKET_SUFFIX>-c<COMMENT_SUFFIX>`, where `<TICKET_SUFFIX>` is the 6-character `TicketID` suffix), where `<TICKET_ID>` is a canonical `TicketID` (`NPB1-TYPE-003`), `c` is the literal lowercase ASCII namespace marker for comments, and `<COMMENT_SUFFIX>` consists of exactly 6 lowercase characters drawn from the 32-character Crockford's Base32 alphabet `0123456789abcdefghjkmnpqrstvwxyz`.

**NPB1-TYPE-005:** Canonical `Priority` MUST be one of the five ordered strings `"P0"`, `"P1"`, `"P2"`, `"P3"`, and `"P4"` (from highest urgency `"P0"` to lowest urgency `"P4"`). Canonical `State` MUST be one of the three user-visible strings `"open"`, `"deferred"`, and `"closed"`.

**NPB1-TYPE-006:** A ticket `title` MUST be a non-empty string satisfying `NPB1-TYPE-001` that contains at least one code point in Unicode General Category `L` (Letter) or `N` (Number). `description` and `acceptance_criteria` are independent ticket fields; each MUST be a string satisfying `NPB1-TYPE-001` and MAY be empty (`""`).

**NPB1-TYPE-007:** An `Author` MUST satisfy `NPB1-TYPE-001`, contain 1–64 Unicode scalar values, contain no code point carrying the Unicode `White_Space` property, and contain at least one code point in Unicode General Category `L` or `N`.

**NPB1-TYPE-008:** A `LabelKey` MUST consist of 1–64 ASCII bytes whose first byte is an ASCII letter (`A`–`Z`, `a`–`z`) or underscore (`_`), and whose remaining bytes are printable non-whitespace ASCII bytes (`0x21`–`0x7E`) excluding colon (`:`). A `LabelValue` MUST satisfy `NPB1-TYPE-001`, occupy 1–256 UTF-8 bytes, contain no code point carrying the Unicode `White_Space` property, and contain at least one code point in Unicode General Category `L` or `N`.

**Note:** Label keys starting with `np-` (under ASCII case-insensitive comparison) are permitted on the wire and in durable `label_set` and `label_remove` operations for system and built-in use, while user-facing CLIs restrict user-initiated mutations targeting `np-*`.

**NPB1-TYPE-009:** A `CommentBody` MUST satisfy `NPB1-TYPE-001` and MUST contain at least one code point that does not carry the Unicode `White_Space` property.

**NPB1-TYPE-010:** Every timestamp stored in a durable operation (`wall_time_ms` and Hybrid Logical Clock `physical_ms`) MUST be a non-negative integer representing whole UTC milliseconds elapsed since `1970-01-01T00:00:00Z` within `0..9007199254740991` (`2^53 - 1`).


## 8. Logical Operation Model and Stamp Order

**NPB1-MODEL-001:** A canonical logical `Bundle` MUST consist of:

1.  `bundle_version`: integer format version `1`.
2.  `prefix`: the workspace's permanent `Prefix` (`NPB1-TYPE-002`).
3.  `operations`: a set of immutable `Operation` records forming one single rooted, acyclic, single-parent **Causal Tree** for the entire workspace, rooted at the workspace's implicit virtual root `∅` (scoped to `prefix`). Every `ticket_create` operation and every initial pair-scoped relationship operation (`blocking_set` or `related_set` with `causal_parent: null`) attaches directly to `∅`; every other ticket-scoped operation attaches via `causal_parent` to an earlier operation targeting the same `ticket_id`, every subsequent relationship operation attaches to an earlier relationship operation of the same `op_type` and `endpoints`, and every `branch_dismiss` attaches to the operation it dismisses (where "earlier" means having a strictly smaller HLC pair `(physical_ms, logical_counter)` per `NPB1-VALID-002`). The set represents every durable mutation in the workspace, including internal deletion markers (tombstones), and contains zero local claim records.

**Note:** Using an implicit virtual workspace root `∅` rather than a stored root operation lets independently initialized same-prefix workspaces unify seamlessly into one single Causal Tree when merged — provided no two distinct `ticket_create` operations collide on the same `ticket_id` (`NPB1-VALID-002`, `NPB1-VALID-004`). Hanging pair-scoped relationship slots (`blocking_set` and `related_set`) directly off `∅` treats relationships symmetrically between both endpoints rather than attaching an edge to one arbitrary ticket's `ticket_create`; concurrent initial relationship writes for the same pair are ordinary competing children of `∅` rather than collisions. Within each slot, `causal_parent` identifies the specific earlier operation that the new mutation semantically acts upon (for example, the operation that wrote the value being replaced, or the exact `label_set` being removed), not merely the most recent chronological write on the ticket.

**NPB1-MODEL-002:** Every `Operation` record in a `Bundle` MUST carry:

1.  `op_id`: a non-empty printable non-whitespace ASCII (`0x21`–`0x7E`) identifier for this operation.
2.  `causal_parent`:
    - `null` (attaching to the implicit workspace root `∅`) for every `ticket_create`;
    - `null` (attaching to `∅` for an initial non-empty relationship write) or the `op_id` of an earlier operation of the same `op_type` and `endpoints` for `blocking_set` and `related_set`;
    - the `op_id` of an earlier operation targeting the same `ticket_id` for `field_update`, `state_set`, `ticket_delete`, `label_set`, `label_remove`, and `comment_add`;
    - the `op_id` of an earlier operation it dismisses for `branch_dismiss`.
3.  `replica_id`: the originating workspace's non-empty printable non-whitespace ASCII (`0x21`–`0x7E`) replica identifier.
4.  `hlc`: a Hybrid Logical Clock pair `(physical_ms, logical_counter)`, where both `physical_ms` (whole milliseconds elapsed since `1970-01-01T00:00:00Z`) and `logical_counter` (causal tie-breaking counter) are integers in `0..9007199254740991`.
5.  `wall_time_ms`: non-negative whole UTC milliseconds since `1970-01-01T00:00:00Z` (`NPB1-TYPE-010`) when the operation was authored.
6.  `author`: valid `Author` (`NPB1-TYPE-007`).
7.  **Target Scope (by `op_type`):**
    - For ticket-scoped operations (`ticket_create`, `field_update`, `state_set`, `ticket_delete`, `label_set`, `label_remove`, `comment_add`): `ticket_id`, a canonical `TicketID` (`NPB1-TYPE-003`) matching `bundle.prefix`.
    - For pair-scoped relationship operations (`blocking_set`, `related_set`): `endpoints`, a 2-element ordered pair `[ticket_a, ticket_b]` of distinct canonical `TicketID`s matching `bundle.prefix` where `ticket_a` sorts strictly before `ticket_b` in lexicographical unsigned ASCII byte order.
    - For `branch_dismiss`: omitted (the dismissed operation named by `causal_parent` already identifies the target ticket or ticket pair).
8.  `op_type` and typed `payload` drawn strictly from the table below:

| `op_type` | Scope | `causal_parent` Rule | Required Payload Fields |
| --- | --- | --- | --- |
| `ticket_create` | `ticket_id` | `null` (attaches to implicit workspace root `∅`) | `title` (`NPB1-TYPE-006`), `description` (`NPB1-TYPE-006`), `acceptance_criteria` (`NPB1-TYPE-006`), `priority` (`"P0"`–`"P4"`), `state` (`"open"` or `"deferred"`), `parent` (canonical `TicketID` != `ticket_id`, or `null`) |
| `field_update` | `ticket_id` | `ticket_create` or `field_update` for the same `field` | `field` (`"title"`, `"description"`, `"acceptance_criteria"`, `"priority"`, or `"parent"`), `value` (canonical `title`/`description`/`acceptance_criteria` string, canonical `priority`, or canonical `TicketID != ticket_id` / `null` for `parent`) |
| `state_set` | `ticket_id` | `ticket_create` or `state_set` whose `state != "closed"` | `state` (`"open"`, `"deferred"`, or `"closed"`) |
| `ticket_delete` | `ticket_id` | `ticket_create` or `state_set` | `observed_leaf_ops` (non-empty deduplicated list, sorted strictly ascending in lexicographical unsigned ASCII byte order per `NPB1-VALID-001`, of existing non-`ticket_delete` `op_id`s targeting `ticket_id` or pair-scoped relationship `op_id`s whose `endpoints` contains `ticket_id`) |
| `label_set` | `ticket_id` | `ticket_create`, or a `label_set` or `label_remove` with matching ASCII case-folded `key` | `key` (`NPB1-TYPE-008`), `value` (`NPB1-TYPE-008`) |
| `label_remove` | `ticket_id` | `label_set` with matching ASCII case-folded `key` | `key` (`NPB1-TYPE-008`, matching its `causal_parent` `label_set` node's `key` ASCII case-insensitively; exact case equality is not required by validation) |
| `blocking_set` | `endpoints` | `null` (when `direction != "none"`), or an earlier `blocking_set` with identical `endpoints` whose `direction != op.payload.direction` | `direction` (`"none"`, `"a_blocked_by_b"`, or `"b_blocked_by_a"`, where `"a_blocked_by_b"` means `endpoints[0]` is blocked by `endpoints[1]` and `"b_blocked_by_a"` means `endpoints[1]` is blocked by `endpoints[0]`) |
| `related_set` | `endpoints` | `null` (when `state == "present"`), or an earlier `related_set` with identical `endpoints` whose `state != op.payload.state` | `state` (`"absent"` or `"present"`) |
| `comment_add` | `ticket_id` | `ticket_create` | `comment_id` (canonical `CommentID` per `NPB1-TYPE-004` whose embedded `ticket_id` equals `op.ticket_id`), `body` (`NPB1-TYPE-009`), `observed_slot_ops` (deduplicated list, possibly empty, sorted strictly ascending in lexicographical unsigned ASCII byte order per `NPB1-VALID-001`, of existing slot-writing `op_id`s targeting `ticket_id` or pair-scoped relationship `op_id`s whose `endpoints` contains `ticket_id`) |
| `branch_dismiss` | _(from `causal_parent`)_ | `field_update`, `state_set`, `label_set`, `label_remove`, `blocking_set`, `related_set`, or `comment_add` | None (empty payload) |

**Rationale:** In `ticket_delete`, `observed_leaf_ops` is not required to reduce a bundle into materialized ticket state — any `ticket_delete` operation permanently tombstones its ticket regardless of payload. Instead, it records every leaf, ignoring `branch_dismiss`, in the ticket's local Causal Tree subtree and in incident relationship slots that the deleting replica had already seen when authoring the deletion, without introducing multi-parent DAG edges into the single-parent Causal Tree. During a merge, consumers can therefore distinguish prior synced edits (ancestors of `observed_leaf_ops`) from genuinely concurrent edits authored on another replica. Similarly, `comment_add.observed_slot_ops` records the active winning ends of mutated ticket slots and active incident relationship slots observed when the comment was authored (excluding prior comments and dismissals to keep size bounded by mutated slots), allowing reduction to detect when a merge may have invalidated the context the commenter read (`NPB1-REDUCE-009`).

**Note:** A `branch_dismiss` operation records that a reviewer looked at the outcome expressed by its `causal_parent` — either a losing slot end (`NPB1-REDUCE-008`) or a comment with possibly diverged context (`NPB1-REDUCE-009`) — and dismissed its unreviewed status. It needs no payload or redundant target scope: its `causal_parent` names the dismissed operation, and its envelope `author` and `wall_time_ms` record who dismissed it and when. No operation can attach to a `branch_dismiss`.

**NPB1-MODEL-003:** For total deterministic ordering across all implementations, every `Operation` MUST be ordered by its 4-tuple **operation stamp** `(hlc.physical_ms, hlc.logical_counter, replica_id, op_id)`, compared lexicographically using integer order on `physical_ms` and `logical_counter` and lexicographical unsigned UTF-8 byte order on `replica_id` and `op_id` (comparing raw UTF-8 byte sequences from index `0`, where a strict prefix sorts before any longer string sharing that prefix — not CBOR length-first map-key order). Two distinct operations MAY share the same `(hlc, replica_id)` pair provided their `op_id` values differ and every causal reference satisfies strict HLC monotonicity (`NPB1-VALID-002` item 7), with deterministic total order resolved by `op_id`.

**NPB1-MODEL-004 (Slots, Competing Children, and Winning Paths):** A **slot** is one independently resolved part of a ticket or of a canonical pair of tickets `{A, B}` (where `A` sorts strictly before `B` in unsigned ASCII byte order). Each slot has a fixed root and a fixed set of operations that _write_ it:

| Slot | Root of Slot Walk | Operations That Write the Slot |
| --- | --- | --- |
| Scalar field `(T, field)`, one for each of `title`, `description`, `acceptance_criteria`, `priority`, and `parent` | `T`'s `ticket_create` | Every `field_update` targeting `T` for that `field` |
| Lifecycle state `(T)` | `T`'s `ticket_create` | Every `state_set` targeting `T` |
| Label `(T, K)`, one for each label key `K` folded to lowercase (A–Z to a–z) | `T`'s `ticket_create` | Every `label_set` and `label_remove` targeting `T` whose `key` folds to `K` |
| Blocking relationship `{A, B}` (`A < B`) | Implicit workspace root `∅` | Every `blocking_set` with `endpoints = [A, B]` |
| Related-to relationship `{A, B}` (`A < B`) | Implicit workspace root `∅` | Every `related_set` with `endpoints = [A, B]` |

`ticket_create`, `ticket_delete`, `comment_add`, and `branch_dismiss` operations write no slot. For a slot `S`, the following terms MUST be interpreted exactly as defined here:

1.  **Competing Children:** The competing children of a node `N` (either an operation or the implicit workspace root `∅`) for `S` are the operations that write `S` whose `causal_parent` is `N` (or `null` when `N` is `∅`).
2.  **Winning Path:** The winning path of `S` starts at `S`'s root (`T`'s `ticket_create` for a ticket slot, or `∅` for a relationship slot). From each node on the path, the path continues to that node's competing child with the **greatest** 4-tuple operation stamp (`NPB1-MODEL-003`), and it stops at the first node that has no competing children. Each step compares only the competing children of one node; no operation beneath a competing child influences which child is chosen.
3.  **Ends:** An end of `S` is `S`'s root (when no operation writes `S`) or an operation that writes `S`, provided it has no competing children for `S`. The **winning end** is the last node on the winning path. Every other end (always an operation) is a **losing end**.

**Note:** Resolving a slot is a walk down the tree from the slot's root (`ticket_create` or `∅`). Wherever two or more operations wrote the same slot against the same parent, the walk takes the one with the greatest stamp and ignores the others together with everything beneath them, even when an operation beneath a losing child carries a later stamp than every operation on the winning path. Operations that write different slots never compete, so a `label_set` and a `field_update` sharing a `causal_parent` — or a `blocking_set` and a `related_set` both attaching to `∅` for the same pair `{A, B}` — are independent.


## 9. Structural and Domain Validity of an Operation Set

**NPB1-VALID-001:** To pass operation-set validation (before reduction or integration into a database), every logical `Bundle` MUST satisfy all of the following bundle-level and per-operation domain rules:

1.  `bundle_version` MUST equal `1`, and `bundle.prefix` MUST be a valid `Prefix` (`NPB1-TYPE-002`).
2.  Every `Operation` MUST satisfy `NPB1-TYPE-001`–`010` and `NPB1-MODEL-002` — specifically:
    - `op_id` and `replica_id` MUST be non-empty printable non-whitespace ASCII (`0x21`–`0x7E`);
    - `hlc.physical_ms`, `hlc.logical_counter`, and `wall_time_ms` MUST be integers in `0..9007199254740991`;
    - `author` MUST satisfy `NPB1-TYPE-007`;
    - for ticket-scoped operations (`ticket_create`, `field_update`, `state_set`, `ticket_delete`, `label_set`, `label_remove`, `comment_add`), `ticket_id` MUST be a canonical `TicketID` (`NPB1-TYPE-003`) whose prefix equals `bundle.prefix`;
    - for pair-scoped relationship operations (`blocking_set`, `related_set`), `endpoints` MUST be a 2-element ordered pair `[ticket_a, ticket_b]` of canonical `TicketID`s matching `bundle.prefix` where `ticket_a` sorts strictly before `ticket_b` in lexicographical unsigned ASCII byte order (forbidding self-relationships);
    - for `branch_dismiss`, neither `ticket_id` nor `endpoints` is carried;
    - in `ticket_create`: `title`, `description`, and `acceptance_criteria` MUST satisfy `NPB1-TYPE-006`, `priority` MUST be `"P0"`–`"P4"`, `state` MUST be `"open"` or `"deferred"` (`"closed"` is invalid), and non-null `parent` MUST be a canonical `TicketID` matching `bundle.prefix` with `parent != ticket_id`;
    - in `field_update`: `field` MUST be one of `"title"`, `"description"`, `"acceptance_criteria"`, `"priority"`, or `"parent"`, and `value` MUST satisfy `NPB1-TYPE-006` (for `"title"`, `"description"`, `"acceptance_criteria"`), `"P0"`–`"P4"` (for `"priority"`), or `null` / canonical `TicketID` matching `bundle.prefix` with `value != ticket_id` (for `"parent"`);
    - in `state_set`: `state` MUST be `"open"`, `"deferred"`, or `"closed"`;
    - in `ticket_delete`: `observed_leaf_ops` MUST be a non-empty, deduplicated list sorted strictly ascending in lexicographical unsigned ASCII byte order (where a strict prefix sorts before any longer string sharing that prefix);
    - in `label_set`: `key` and `value` MUST satisfy `NPB1-TYPE-008`;
    - in `label_remove`: `key` MUST satisfy `NPB1-TYPE-008`;
    - in `blocking_set`: `direction` MUST be `"none"`, `"a_blocked_by_b"`, or `"b_blocked_by_a"`;
    - in `related_set`: `state` MUST be `"absent"` or `"present"`;
    - in `comment_add`: `comment_id` MUST be a canonical `CommentID` (`NPB1-TYPE-004`) whose embedded `ticket_id` equals `op.ticket_id`, `body` MUST satisfy `NPB1-TYPE-009`, and `observed_slot_ops` MUST be a deduplicated list (possibly empty) sorted strictly ascending in lexicographical unsigned ASCII byte order;
    - in `branch_dismiss`: the payload MUST be empty.

**NPB1-VALID-002:** A self-contained `Bundle` MUST form one valid, acyclic, single-parent Causal Tree rooted at the implicit workspace root `∅` (`NPB1-MODEL-001`), satisfying all seven structural rules below:

1.  **Roots Under `∅`:** Every `ticket_create` operation MUST have `causal_parent: null`, and after deduplicating semantically identical `op_id` entries (`NPB1-VALID-003`), the operation set MUST contain at most one distinct `ticket_create` operation per `ticket_id`. A `blocking_set` operation MAY have `causal_parent: null` if and only if `direction != "none"`; a `related_set` operation MAY have `causal_parent: null` if and only if `state == "present"`; multiple distinct `blocking_set` or `related_set` operations for the same `endpoints` MAY attach to `null` (concurrent forks at `∅`). Every other `op_type` (`field_update`, `state_set`, `ticket_delete`, `label_set`, `label_remove`, `comment_add`, and `branch_dismiss`) MUST carry a non-null `causal_parent`.
2.  **Parent Existence and Scope:** Every non-null `causal_parent` MUST name an `op_id` present in `bundle.operations`. For ticket-scoped non-`ticket_create` operations, `causal_parent` MUST be a ticket-scoped operation targeting the same `ticket_id`. For pair-scoped relationship operations with non-null `causal_parent`, `causal_parent` MUST have the same `op_type` and identical `endpoints`.
3.  **Acyclicity:** Following `causal_parent` links from any operation MUST terminate at `null` without encountering a cycle.
4.  **Per-Type Parent Constraints:** Every `causal_parent` MUST satisfy the parent rule for `op.op_type` (`NPB1-MODEL-002`):
    - `field_update(field)`: a `ticket_create` or a `field_update` for the same `field`;
    - `state_set`: a `ticket_create` or a `state_set` whose `state != "closed"`;
    - `ticket_delete`: a `ticket_create` or a `state_set`;
    - `label_set(key)`: a `ticket_create`, or a `label_set` or `label_remove` with matching ASCII case-folded `key`;
    - `label_remove(key)`: a `label_set` with matching ASCII case-folded `key` (exact ASCII case equality is not required);
    - `blocking_set`: `null` (when `direction != "none"`), or an earlier `blocking_set` with identical `endpoints` whose `payload.direction != op.payload.direction` (forbidding redundant sequential repeats while permitting direct `"a_blocked_by_b"` ↔ `"b_blocked_by_a"` transitions);
    - `related_set`: `null` (when `state == "present"`), or an earlier `related_set` with identical `endpoints` whose `payload.state != op.payload.state` (enforcing strict `"present"` ↔ `"absent"` alternation);
    - `comment_add`: a `ticket_create`;
    - `branch_dismiss`: a `field_update`, `state_set`, `label_set`, `label_remove`, `blocking_set`, `related_set`, or `comment_add`.
5.  **Symmetric Relationship Endpoint Existence:** For every `blocking_set` and `related_set` operation with `endpoints = [ticket_a, ticket_b]`, `bundle.operations` MUST contain the `ticket_create` operation for `ticket_a` and the `ticket_create` operation for `ticket_b`.
6.  **Observation Reference Reachability:**
    - In every `ticket_delete` operation targeting `T`, every `op_id` in `observed_leaf_ops` MUST resolve to an existing non-`ticket_delete` operation in `bundle.operations` that is either a ticket-scoped operation targeting `T` or a pair-scoped relationship operation (`blocking_set` or `related_set`) whose `endpoints` contains `T`. In addition, `ticket_delete.causal_parent` MUST equal or be a Causal Tree ancestor of at least one `op_id` in `observed_leaf_ops`.
    - In every `comment_add` operation targeting `T`, every `op_id` in `observed_slot_ops` MUST resolve to an existing slot-writing operation in `bundle.operations` that is either a ticket-scoped slot-writing operation (`field_update`, `state_set`, `label_set`, or `label_remove`) targeting `T` or a pair-scoped relationship operation (`blocking_set` or `related_set`) whose `endpoints` contains `T`.
7.  **Strict Causal HLC Monotonicity:** Comparing HLC pairs `(physical_ms, logical_counter)` lexicographically, every causal reference MUST strictly increase the HLC:
    - for every operation `op` with non-null `causal_parent`, `hlc(causal_parent) < hlc(op)`;
    - for every `blocking_set` and `related_set` operation `op` with `endpoints = [ticket_a, ticket_b]`, `hlc(ticket_create(ticket_a)) < hlc(op)` and `hlc(ticket_create(ticket_b)) < hlc(op)`;
    - for every `ticket_delete` operation `op` and every `leaf` in `op.payload.observed_leaf_ops`, `hlc(leaf) < hlc(op)`;
    - for every `comment_add` operation `op` and every `ref` in `op.payload.observed_slot_ops`, `hlc(ref) < hlc(op)`.

**NPB1-VALID-003:** Within a single `Bundle` or across multiple operation sets being combined or merged, if two `Operation` entries share the same `op_id` with **non-identical semantic content** (comparing all envelope fields including `causal_parent`, `replica_id`, `hlc`, `wall_time_ms`, `author`, `ticket_id` or `endpoints`, `op_type`, and all `payload` fields including `observed_leaf_ops` and `observed_slot_ops` order), validation MUST fail with a conflicting-duplicate `op_id` error. Duplicate entries with the same `op_id` and identical semantic content MUST deduplicate to a single operation.

**NPB1-VALID-004:** When validating an incoming `Bundle` for merge into an existing same-prefix operation set (or combining a sequence of bundles `[B_1, B_2, ..., B_n]`), every input bundle MUST share the same canonical `prefix` and MUST individually satisfy `NPB1-VALID-001`, `NPB1-VALID-002`, and `NPB1-VALID-003` as a valid self-contained Causal Tree, and the deduplicated union of their operations MUST also satisfy `NPB1-VALID-001`, `NPB1-VALID-002`, and `NPB1-VALID-003` — including conflicting duplicate `op_id` detection (`NPB1-VALID-003`) and the single-`ticket_create`-per-`ticket_id` uniqueness rule of `NPB1-VALID-002` item 1, so any cross-bundle `TicketID` collision where two distinct `ticket_create` operations target the same `ticket_id` MUST fail validation.


## 10. Deterministic Reduction and Convergence

Given any valid operation set `Ops` for a `prefix` (`NPB1-VALID-001`–`004`), the deterministic Causal Tree rules below define how `Ops` reduces to materialized ticket state, unreviewed alternatives, comments, and audit history. Slots, competing children, winning paths, and ends are defined in `NPB1-MODEL-004`.

**NPB1-REDUCE-001 (Existence and Monotonic Tombstone):** A `ticket_id` is known if a `ticket_create` operation in `Ops` targets `ticket_id` (unique per `NPB1-VALID-002` item 1). If any `ticket_delete` operation in `Ops` targets `ticket_id`, the ticket is permanently deleted (tombstoned). For any known ticket, `created_at` (`wall_time_ms`) and creating `author` MUST come from that ticket's `ticket_create` operation.

**NPB1-REDUCE-002 (Scalar Fields — Winning Path per Field):** For each non-deleted ticket and each scalar field (`title`, `description`, `acceptance_criteria`, `priority`, `parent`) independently, the active value MUST be the value written by the winning end of that field's slot (`NPB1-MODEL-004`): the `value` of a `field_update`, or the field's value in the ticket's `ticket_create` payload when no `field_update` for that `field` exists.

**NPB1-REDUCE-003 (Lifecycle State — Closed Wins, Otherwise Winning Path):** If any `ticket_delete` operation exists for `ticket_id`, the ticket is deleted. Otherwise, if any `state_set` operation with `state = "closed"` exists for `ticket_id`, the active `state` MUST be `"closed"`, wherever that operation sits in the ticket's subtree. Otherwise, the active `state` MUST be the `state` (`"open"` or `"deferred"`) written by the winning end of the ticket's lifecycle state slot (`NPB1-MODEL-004`): the `state` of a `state_set`, or the `state` in the ticket's `ticket_create` payload when no `state_set` exists.

**NPB1-REDUCE-004 (Labels — Winning Path per Key):** For each non-deleted ticket `T` and each lowercase-folded key `K`, the label MUST be present with the exact `(key, value)` written by the winning end of slot `(T, K)` (`NPB1-MODEL-004`) when that end is a `label_set`, and MUST be absent when that end is a `label_remove` or `T`'s `ticket_create`.

**NPB1-REDUCE-005 (Relationships — Winning Path per Pair Slot):** For each canonical pair `{A, B}` (`A < B` in lexicographical unsigned ASCII byte order):

1.  **Blocking Relationship:** Walk the blocking slot `{A, B}` from `∅` (`NPB1-MODEL-004`). If the winning end is a `blocking_set` with `direction = "a_blocked_by_b"`, the ordered pair `(A, B)` (`A` blocked by `B`) MUST be present in the `blocked_by` **relationship set**; if `"b_blocked_by_a"`, `(B, A)` (`B` blocked by `A`) MUST be present in the `blocked_by` relationship set; if `"none"` or `∅` (no `blocking_set` operations), neither pair is present.
2.  **Related-To Relationship:** Walk the `related_to` slot `{A, B}` from `∅` (`NPB1-MODEL-004`). The unordered pair `{A, B}` MUST be present in the `related_to` **relationship set** if and only if the winning end is a `related_set` with `state = "present"`; it is absent when the winning end is `"absent"` or `∅`.

Edges where either endpoint is deleted (tombstoned) MUST remain in the relationship set, whereas the **active relationship projection** MUST include only relationship-set edges whose endpoints `A` and `B` are both non-deleted tickets (omitting edges where either endpoint is deleted).

**NPB1-REDUCE-006 (Comments and Audit History — Grow-Only Sets):**

1.  **Comments:** Active comments for a non-deleted ticket `T` MUST be the union of all `comment_add` operations targeting `T`, deduplicated by `comment_id` (if two distinct `op_id`s share the same `comment_id`, the operation with the **smallest** 4-tuple operation stamp wins), ordered by `(wall_time_ms, hlc.physical_ms, hlc.logical_counter, replica_id, op_id)` ascending, with each comment's `created_at` equal to `op.wall_time_ms` and its unreviewed possible context divergence computed per `NPB1-REDUCE-009`.
2.  **Audit History:** Audit history for a non-deleted ticket `T` MUST consist of:
    - all ticket-scoped durable operations whose `ticket_id` is `T` (including `comment_add`),
    - every `blocking_set` and `related_set` operation whose `endpoints` contains `T`, and
    - every `branch_dismiss` operation whose `causal_parent` is a ticket-scoped operation targeting `T` or a pair-scoped relationship operation whose `endpoints` contains `T`,

    ordered by 4-tuple operation stamp (`NPB1-MODEL-003`) ascending. Each entry in `T`'s audit history represents an event from `T`'s perspective and MUST expose `op_id`, `author`, `wall_time_ms`, `op_type`, and projected `payload`:
    - for ticket-scoped operations targeting `T`, the operation's own `payload` unchanged;
    - for `blocking_set` operations with `endpoints = [A, B]` containing `T` (letting `P` be the peer endpoint other than `T`), the perspective projection `{target_id: P, direction}` where `direction` is `"blocked_by"` when `(T == A and payload.direction == "a_blocked_by_b")` or `(T == B and payload.direction == "b_blocked_by_a")`, `"blocks"` when `(T == A and payload.direction == "b_blocked_by_a")` or `(T == B and payload.direction == "a_blocked_by_b")`, or `"none"` when `payload.direction == "none"`;
    - for `related_set` operations with `endpoints = [A, B]` containing `T` (letting `P` be the peer endpoint other than `T`), the perspective projection `{target_id: P, state: payload.state}` (`"present"` or `"absent"`);
    - for `branch_dismiss` operations, `{dismissed_op_id}` where `dismissed_op_id` is `op.causal_parent` (the dismissed operation's `op_id`).

**Note:** Every slot has exactly one value after reduction, chosen without version vectors or multi-parent DAG edges. When one replica removes a label while another replica sets a new value for it against the same `label_set`, the two operations are competing children and the one with the greater stamp wins, whichever kind it is. Because a pair's blocking slot holds `"none"`, `"a_blocked_by_b"`, and `"b_blocked_by_a"` in one slot under `∅`, opposing blocking directions authored offline compete directly instead of creating a 2-ticket blocking cycle: the greater stamp wins and the opposing direction becomes an alternative (`NPB1-REDUCE-008`). In the vanishingly unlikely event that two replicas independently generate the same `comment_id` for distinct `comment_add` operations on the same ticket, deterministic tie-breaking selects the comment with the smallest 4-tuple operation stamp and does not surface the losing comment in the reduced comment list, while both operations remain in audit history.

**NPB1-REDUCE-007 (Mathematical Convergence):** Set union (deduplicated by `op_id` per `NPB1-VALID-003`) followed by reduction (`NPB1-REDUCE-001`–`006` and `NPB1-REDUCE-008`–`009`) MUST be commutative, associative, and idempotent across all valid same-prefix bundles whose union satisfies `NPB1-VALID-003`–`004`: for any self-contained same-prefix bundles _A_, _B_, and _C_ whose union is valid, reducing `A ∪ B` yields the exact same operation set, materialized ticket state, alternatives, comments (including `possibly_diverged_slots`), and audit history as reducing `B ∪ A`, reducing `(A ∪ B) ∪ C` yields the exact same result as reducing `A ∪ (B ∪ C)`, and reducing `A ∪ A` yields the exact same result as reducing `A`.

**NPB1-REDUCE-008 (Alternatives and Branch Dismissal):** For every ticket-scoped slot of every non-deleted ticket, and for every relationship slot (`blocking` and `related_to`) of every canonical pair `{A, B}` (`A < B`) where both `A` and `B` are non-deleted (`NPB1-MODEL-004`), reduction MUST determine the slot's unreviewed alternatives:

1.  **Dismissed Ends:** A losing end is dismissed if and only if at least one `branch_dismiss` operation names it as `causal_parent`.
2.  **Alternatives:** The alternatives of a slot MUST be exactly the set of its losing ends that are not dismissed; the alternatives carry no order. Each alternative MUST carry the losing end's `op_id` together with the outcome that end expresses under `NPB1-REDUCE-002`–`005`: a field value, a state, a label `(key, value)` or label absence, a blocking direction (`"none"`, `"a_blocked_by_b"`, or `"b_blocked_by_a"`), or a related-to state (`"absent"` or `"present"`). An operation that writes the slot but has competing children is not an end and is never an alternative.
3.  **Conflict Status:** A slot is **in conflict** when it has at least one alternative and **settled** otherwise. The lifecycle state slot of a ticket whose active `state` is `"closed"` MUST have no alternatives. A relationship slot where either endpoint `A` or `B` is deleted MUST have no alternatives.
4.  **No Effect on Values:** A `branch_dismiss` operation MUST NOT change any slot's winning path or value. A `branch_dismiss` whose `causal_parent` is a slot-writing operation that is not currently a losing end (an operation on the winning path, or an operation with competing children) has no effect on values or alternatives; it still appears in audit history.

**Note:** Because relationship slots live under `∅` and belong symmetrically to `{A, B}`, deleting either `A` or `B` suppresses the pair's active projection and alternatives symmetrically regardless of which ticket carries the lesser `TicketID`.

**Note:** Dismissal is tied to one end. When a replica later writes a slot again beneath a dismissed end, that end gains a competing child and stops being an end, so its dismissal no longer matters and the new end beneath it is an alternative until it is dismissed in turn. A conflict is therefore fully reviewed only when every losing end, including each end beneath a fork inside a losing branch, has been dismissed.

**NPB1-REDUCE-009 (Possible Comment Context Divergence and Dismissal):** Because a comment's prose is opaque to the CRDT, reduction cannot determine whether a comment is semantically inaccurate, but it MUST deterministically compute whether concurrent changes _may_ have diverged from the ticket context the commenter observed. For each non-deleted ticket `T` and each active `comment_add` operation `c` targeting `T` (`NPB1-REDUCE-006` item 1), let `Obs(c)` be the set of operations in `Ops` that equal or are Causal Tree ancestors of at least one `op_id` in `c.payload.observed_slot_ops`. Compute `c`'s raw possibly diverged slot set as the union of:

1.  **Observed Overridden or Terminated Context:**
    - For each `field_update(field)` `r ∈ c.payload.observed_slot_ops`: include `"field:<field>"` if `r` is not on `(T, field)`'s winning path.
    - For each `label_set` or `label_remove` `r ∈ c.payload.observed_slot_ops` with lowercase-folded key `K`: include `"label:<K>"` if `r` is not on `(T, K)`'s winning path.
    - For each `state_set` `r ∈ c.payload.observed_slot_ops` with `state != "closed"`: include `"state"` if `T`'s active state is `"closed"` (and `c.payload.observed_slot_ops` contains no `state_set("closed")`) or if `r` is not on `T`'s lifecycle state winning path.
    - For each `blocking_set` `r ∈ c.payload.observed_slot_ops` on `{A, B}` (letting `P` be the peer endpoint other than `T`): include `"blocking:<P>"` if (`P` is deleted and `r.payload.direction != "none"`) or (`P` is non-deleted and `r` is not on `{A, B}`'s blocking winning path).
    - For each `related_set` `r ∈ c.payload.observed_slot_ops` on `{A, B}` (letting `P` be the peer endpoint other than `T`): include `"related_to:<P>"` if (`P` is deleted and `r.payload.state == "present"`) or (`P` is non-deleted and `r` is not on `{A, B}`'s related-to winning path).
2.  **Unobserved Earlier Winning Write (Causal Timeline Inversion):**
    - For each scalar field slot `(T, field)`: include `"field:<field>"` if any operation `w` that writes `(T, field)` and lies on its winning path satisfies `w ∉ Obs(c)` and `hlc(w) < hlc(c)`.
    - For each label slot `(T, K)` (with lowercase-folded key `K`): include `"label:<K>"` if any operation `w` that writes `(T, K)` and lies on its winning path satisfies `w ∉ Obs(c)` and `hlc(w) < hlc(c)`.
    - For `T`'s lifecycle state slot: if `T`'s active state is `"closed"`, include `"state"` if `c.payload.observed_slot_ops` contains no `state_set("closed")` and the earliest `state_set("closed")` on `T` has `hlc < hlc(c)`; otherwise, include `"state"` if any operation `w` that writes `T`'s lifecycle state slot and lies on its winning path satisfies `w ∉ Obs(c)` and `hlc(w) < hlc(c)`.
    - For each canonical pair `{A, B}` containing `T` whose peer endpoint `P` is non-deleted: include `"blocking:<P>"` if any operation `w` that writes `{A, B}`'s blocking slot and lies on its winning path satisfies `w ∉ Obs(c)` and `hlc(w) < hlc(c)`, and include `"related_to:<P>"` if any operation `w` that writes `{A, B}`'s related-to slot and lies on its winning path satisfies `w ∉ Obs(c)` and `hlc(w) < hlc(c)`.

A comment `c` is **dismissed** if and only if at least one `branch_dismiss` operation names `c.op_id` as `causal_parent`. The comment's unreviewed **`possibly_diverged_slots`** MUST be `[]` when `c` is dismissed or its raw possibly diverged slot set is empty, and otherwise the deduplicated raw possibly diverged slot identifiers sorted ascending in lexicographical unsigned ASCII byte order.

**Note:** A non-empty `possibly_diverged_slots` list signals only that the comment _might_ refer to ticket state that changed concurrently or lost a conflict; it does not prove that the comment's text is inaccurate, and `branch_dismiss` lets a reviewer mark the comment as checked without altering or hiding the comment itself.


## 11. Wire Format Specification

### 11.1 Container Framing and Deterministic CBOR Profile

**NPB1-FRAME-001:** Every version `1` bundle MUST be a non-empty CBOR Sequence conforming to RFC 8742 consisting of exactly `1 + operation_count` top-level CBOR data items: one header item (Item `0`, per `NPB1-HDR-001`–`003`) immediately followed by `operation_count` operation items (Items `1` through `operation_count`, per `NPB1-OP-001`, `NPB1-OP-003`, and `NPB1-OP-004`), with zero padding, zero trailer items, and zero trailing bytes after the final operation item. Any empty byte stream, any version `1` stream terminating before `operation_count` operation items have been completely decoded, or any byte remaining after Item `operation_count` MUST be rejected as `invalid_bundle`.

**NPB1-FRAME-002:** Every top-level CBOR data item and every nested CBOR value in a version `1` bundle MUST conform to **Core Deterministic Encoding** as defined in RFC 8949 Section 4.2. Specifically, every version `1` bundle MUST satisfy all of the following rules, and readers MUST reject any violation as `invalid_bundle`:

1.  **Preferred Shortest Encoding:** Every integer, container or string length prefix, and CBOR tag number MUST use its shortest valid CBOR argument representation (values `0`–`23` inline in the initial byte; `24`–`255` in 1 byte; `256`–`65535` in 2 bytes; `65536`–`4294967295` in 4 bytes; `4294967296`–`9007199254740991` in 8 bytes).
2.  **Definite Lengths Only:** Indefinite-length byte strings, text strings, arrays, and maps (additional information `31` and break stop codes `0xFF`) MUST NOT appear anywhere in a version `1` bundle.
3.  **Canonical Map-Key Ordering and Uniqueness:** Within every CBOR map, keys MUST appear in strictly ascending bytewise lexicographic order of their deterministic CBOR-encoded bytes (which, for the unsigned integer keys `0`–`8` used in version `1`, is strictly ascending integer order `0, 1, 2, ...`). Duplicate map keys MUST NOT appear.

**NPB1-FRAME-003:** Within a version `1` bundle, floating-point numbers, booleans (`0xF4`, `0xF5`), `undefined` (`0xF7`), unassigned simple values, negative integers (Major Type 1), and CBOR tags other than outer tag `55799` on Item `0` MUST NOT appear anywhere. CBOR `null` (`0xF6`) MUST appear only in positions explicitly typed as nullable (CBOR text string or `null`, written `tstr / null` in CDDL, per `NPB1-OP-001` and `NPB1-OP-004`). Byte strings (`bstr`, Major Type 2) MUST appear only as Item `0` key `0` (format magic, `NPB1-HDR-001`). Readers MUST reject any violation as `invalid_bundle`.

**NPB1-FRAME-004:** Every unsigned integer value in a version `1` bundle — including `bundle_version`, `operation_count`, `hlc.physical_ms`, `hlc.logical_counter`, and `wall_time_ms`, as well as all integer map keys and enumeration codes within their narrower schema ranges (`NPB1-OP-004`) — MUST be encoded as CBOR Major Type 0 (unsigned integer) within the inclusive closed range `0` through `9007199254740991` (`2^53 - 1`). Any negative integer or any integer strictly greater than `9007199254740991` is invalid (rejected by writers on encode and rejected as `invalid_bundle` by readers).

**Rationale:** Capping wire integers at `2^53 - 1` guarantees exact native representation across signed 64-bit integer stacks, unsigned 64-bit integer stacks, and IEEE-754 double-precision numeric environments without overflow or arbitrary-precision emulation, while covering over 285,000 years of millisecond timestamps.

**NPB1-FRAME-005:** Every CBOR text string (`tstr`, Major Type 3) in a version `1` bundle MUST satisfy `NPB1-TYPE-001` (well-formed UTF-8 per RFC 3629 containing exclusively RFC 9839 Unicode Assignables). Writers and readers MUST enforce this rule (readers rejecting violations as `invalid_bundle`) and MUST preserve valid UTF-8 byte sequences verbatim without Unicode normalization, whitespace trimming, or case folding.

**NPB1-FRAME-006:** Every CBOR map in a version `1` bundle MUST use unsigned integer keys exclusively and MUST contain its exact closed key set defined in `NPB1-HDR-003`, `NPB1-OP-001`, and `NPB1-OP-004` — zero missing keys and zero extra keys. Every nullable field (`causal_parent` on `ticket_create`, `blocking_set`, and `related_set`; `parent` on `ticket_create`; and `value` on `field_update` when `field` is `parent`) MUST be encoded explicitly with its integer key mapped to CBOR `null` (`0xF6`) rather than omitted. Key `6` is absent by schema on `branch_dismiss` (`op_type: 9`), which is a closed 8-entry map (`0xA8`).

### 11.2 Bundle Header and Version Detection (Item 0)

**NPB1-HDR-001:** Every version `1` bundle MUST begin at byte `0` with the following deterministic header prefix for Item `0`:

1.  CBOR tag `55799` (Self-Described CBOR, RFC 8949 Section 3.4.6), deterministically encoded as the 3-byte sequence `0xD9 0xD9 0xF7`.
2.  A deterministic definite-length CBOR map header (Major Type 5, preferred shortest length encoding) declaring at least `2` key-value entries.
3.  First map entry: key `0` (`0x00`) mapped to the deterministic 4-byte CBOR byte string (`bstr`, Major Type 2) `h'4E504200'` (ASCII `"NPB"` followed by NUL `0x00`, encoded as `0x44 0x4E 0x50 0x42 0x00`).
4.  Second map entry: key `1` (`0x01`) mapped to `bundle_version`, a deterministic CBOR Major Type 0 unsigned integer in `0..9007199254740991`.

**Rationale:** Combining RFC 8949 tag `55799` with the 4-byte magic `"NPB\0"` lets generic inspection tools recognize CBOR, lets readers distinguish Nitpicking bundles from unrelated CBOR payloads, and guarantees a NUL (`0x00`) byte within the first 10 bytes so binary-versus-text heuristics, such as those used by git, classify even a zero-operation bundle as opaque binary data. Furthermore, because `0x00` and `0x01` are the two smallest possible leading bytes of any CBOR data item, keys `0` and `1` always appear first and second in any Core Deterministic CBOR map that contains them.

**NPB1-HDR-002:** A version `1` reader MUST classify header and version defects according to the following observable rejection precedence:

1.  If the beginning of the byte stream does not match the exact deterministic header prefix defined in `NPB1-HDR-001` (non-empty stream, deterministic tag `55799`, deterministic definite-length map header with at least `2` entries, first key `0` equal to the 4-byte magic `"NPB\0"` — written `h'4E504200'` in CDDL — and second key `1` holding a deterministic Major Type 0 unsigned integer in `0..9007199254740991`), the reader MUST reject the stream as `invalid_bundle`.
2.  Otherwise, if `bundle_version` (key `1`) is not equal to `1`, the reader MUST reject the stream as `unsupported_version`. This `unsupported_version` classification MUST take precedence over any defects in the remaining entries of Item `0` or any subsequent bytes of the stream (including non-v1 CBOR types, extra keys, truncation, non-CBOR body bytes, or trailing bytes).
3.  Otherwise (`bundle_version` equals `1`), the reader MUST enforce the complete closed version `1` header map (`NPB1-HDR-003`), deterministic CBOR rules (`NPB1-FRAME-002`), version `1` type restrictions (`NPB1-FRAME-003`), and RFC 3629 / RFC 9839 text rules (`NPB1-FRAME-005`), rejecting any failure as `invalid_bundle`.

**Rationale:** Giving `unsupported_version` precedence over later header entries and body bytes whenever the deterministic header prefix carries `bundle_version != 1` allows a future version (for example, a version `2` header followed by a different body framing or encoding) to be cleanly reported as `unsupported_version` by version `1` readers regardless of future header extensions or non-v1 body bytes.

**NPB1-HDR-003:** For `bundle_version` equal to `1`, Item `0` MUST be CBOR tag `55799` wrapping a deterministic 4-entry closed CBOR map (`0xA4`) with exact key set `{0, 1, 2, 3}` in ascending order (types below use CDDL notation from RFC 8610: `bstr` = CBOR byte string, `tstr` = CBOR text string, `uint` = CBOR unsigned integer, `h'...'` = hexadecimal bytes):

| Map Key | Logical Field | CBOR Type and Wire Constraints |
| --- | --- | --- |
| `0` | Format magic | `bstr`, exact 4 bytes `h'4E504200'` (`"NPB\0"`). |
| `1` | `bundle_version` | `uint`, exact value `1` (`0x01`). |
| `2` | `prefix` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `3` | `operation_count` | `uint`, in `0..9007199254740991`; MUST equal the exact number of operation items following Item `0`. |

### 11.3 Operation Envelope, Timestamps, Ordering, and Payloads (Items 1..N)

**NPB1-OP-001:** Each operation item in a version `1` bundle (Items `1` through `operation_count`) MUST be an untagged deterministic closed CBOR map whose key set is determined by key `7` (`op_type`): a 9-entry map (`0xA9`) with exact key set `{0, 1, 2, 3, 4, 5, 6, 7, 8}` in ascending order for `op_type` `0`–`8`, or an 8-entry map (`0xA8`) with exact key set `{0, 1, 2, 3, 4, 5, 7, 8}` (omitting key `6`) in ascending order for `op_type` `9` (`branch_dismiss`) (types below use CDDL notation from RFC 8610: `tstr` = CBOR text string, `uint` = CBOR unsigned integer, `tstr / null` = CBOR text string or `null`):

| Map Key | Logical Field | CBOR Type and Wire Constraints |
| --- | --- | --- |
| `0` | `op_id` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `1` | `causal_parent` | `null` (`0xF6`) if and only if key `7` (`op_type`) is `0` (`ticket_create`); `tstr / null` (`0xF6` or `tstr` satisfying `NPB1-FRAME-005`) if and only if key `7` (`op_type`) is `6` (`blocking_set`) or `7` (`related_set`); `tstr` satisfying `NPB1-FRAME-005` if and only if key `7` (`op_type`) is `1`–`5`, `8`, or `9`. |
| `2` | `replica_id` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `3` | `hlc` | 2-element definite-length CBOR array (`0x82`) `[physical_ms, logical_counter]`, where both elements are `uint` in `0..9007199254740991`. |
| `4` | `wall_time_ms` | `uint` in `0..9007199254740991`, encoding logical `Operation.wall_time_ms` as whole UTC milliseconds elapsed since `1970-01-01T00:00:00Z` per `NPB1-TYPE-010`. |
| `5` | `author` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `6` | `ticket_id` or `endpoints` | For `op_type` `0`–`5` and `8`: `tstr` (`ticket_id`), satisfying `NPB1-FRAME-005`. For `op_type` `6` and `7`: 2-element definite-length CBOR array (`0x82`) `[ticket_a, ticket_b]` (`endpoints`), where both elements are `tstr` satisfying `NPB1-FRAME-005`. For `op_type` `9` (`branch_dismiss`): key `6` MUST NOT be present. |
| `7` | `op_type` | `uint` in `0..9` per `NPB1-OP-004`. |
| `8` | `payload` | Untagged deterministic closed CBOR map matching the exact schema for `op_type` per `NPB1-OP-004`. |

**NPB1-OP-002:** Retired.

**NPB1-OP-003:** Operations in a version `1` bundle (Items `1` through `operation_count`) MUST appear in **strictly ascending** order of their 4-tuple operation stamp `(hlc.physical_ms, hlc.logical_counter, replica_id, op_id)` (`NPB1-MODEL-003`):

- Writers MUST deduplicate semantically identical duplicate operations (entries sharing identical envelope and payload fields per `NPB1-VALID-003`) before checking 4-tuple stamp uniqueness, MUST reject any input containing two distinct operations with an identical 4-tuple stamp (a conflicting duplicate `op_id` sharing the same stamp) rather than emitting a duplicate stamp, and MUST order the resulting operations into strictly ascending 4-tuple stamp order before emitting Item `1` (setting header `operation_count` to the exact deduplicated count).
- Readers MUST verify that every operation after Item `1` has a 4-tuple stamp strictly greater than the immediately preceding operation's 4-tuple stamp, rejecting any out-of-order or equal pair as `invalid_bundle`.

**Note:** Because two distinct operations carrying the same `op_id` can still have differing `(hlc, replica_id)` stamps, strictly ascending 4-tuple order catches identical-stamp duplicates at the wire format layer while leaving conflicting same-`op_id` detection across distinct stamps to `NPB1-VALID-003`.

**NPB1-OP-004:** Operation type codes, enumeration codes, and closed integer-keyed payload maps (key `8` of each operation map) in a version `1` bundle MUST follow the exact mappings below (types use CDDL notation from RFC 8610: `tstr` = CBOR text string, `uint` = CBOR unsigned integer, `tstr / null` = CBOR text string or `null`). Any unknown code, non-canonical logical enumeration name on encode, wrong CBOR value type, missing key, or extra key is invalid (rejected by writers on encode and rejected as `invalid_bundle` by readers).

#### Enumeration Codes

| Logical Enumeration | Integer Code Mappings |
| --- | --- |
| `op_type` | `0` = `ticket_create`, `1` = `field_update`, `2` = `state_set`, `3` = `ticket_delete`, `4` = `label_set`, `5` = `label_remove`, `6` = `blocking_set`, `7` = `related_set`, `8` = `comment_add`, `9` = `branch_dismiss` |
| `priority` | `0` = `P0`, `1` = `P1`, `2` = `P2`, `3` = `P3`, `4` = `P4` |
| `state` | `0` = `open`, `1` = `deferred`, `2` = `closed` |
| `field` | `0` = `title`, `1` = `description`, `2` = `acceptance_criteria`, `3` = `priority`, `4` = `parent` |
| `blocking_direction` | `0` = `none`, `1` = `a_blocked_by_b`, `2` = `b_blocked_by_a` |
| `related_state` | `0` = `absent`, `1` = `present` |

#### Closed Payload Maps by `op_type`

| `op_type` Code | Logical `op_type` | Required Closed Payload Map (`key: logical field (CBOR type and constraints)`) |
| --- | --- | --- |
| `0` | `ticket_create` | `{0: title (tstr), 1: description (tstr), 2: acceptance_criteria (tstr), 3: priority (uint 0..4), 4: state (uint 0..1), 5: parent (tstr / null)}` |
| `1` | `field_update` | `{0: field (uint 0..4), 1: value}` where `value` MUST be `tstr` when `field` is `0`, `1`, or `2`; `uint` in `0..4` when `field` is `3`; and `tstr / null` when `field` is `4` |
| `2` | `state_set` | `{0: state (uint 0..2)}` |
| `3` | `ticket_delete` | `{0: observed_leaf_ops (non-empty definite-length array of tstr)}` |
| `4` | `label_set` | `{0: key (tstr), 1: value (tstr)}` |
| `5` | `label_remove` | `{0: key (tstr)}` |
| `6` | `blocking_set` | `{0: direction (uint 0..2)}` |
| `7` | `related_set` | `{0: state (uint 0..1)}` |
| `8` | `comment_add` | `{0: comment_id (tstr), 1: body (tstr), 2: observed_slot_ops (definite-length array of tstr, may be empty)}` |
| `9` | `branch_dismiss` | `{}` (the empty map, `0xA0`) |

**Note:** In `ticket_create`, `state` code `2` (`closed`) is prohibited by the version `1` schema (`0..1`), matching `NPB1-VALID-001`. In `field_update`, clearing `description` or `acceptance_criteria` encodes `""` (`tstr` of length `0`, `0x60`), whereas clearing `parent` encodes explicit CBOR `null` (`0xF6`).

### 11.4 Normative CDDL Grammar

**NPB1-CDDL-001:** Every version `1` bundle MUST conform to the following CDDL grammar (RFC 8610), interpreted as a top-level CBOR Sequence per RFC 8742 Section 4.1, in addition to the deterministic-encoding, RFC 9839 text, `operation_count`, and strictly ascending 4-tuple stamp-ordering rules defined in `NPB1-FRAME-001`–`006`, `NPB1-HDR-001`–`003`, `NPB1-OP-001`, `NPB1-OP-003`, and `NPB1-OP-004`:

```cddl
; Top-level CBOR Sequence (RFC 8742 Section 4.1): items appear
; consecutively on the wire with no enclosing CBOR array header.
bundle-v1 = [ header-v1, *operation ]

safe-uint          = 0..9007199254740991 ; 0 .. 2^53 - 1
priority           = 0..4                ; 0=P0, 1=P1, 2=P2, 3=P3, 4=P4
blocking-direction = 0..2                ; 0=none, 1=a_blocked_by_b, 2=b_blocked_by_a
related-state      = 0..1                ; 0=absent, 1=present
hlc                = [ physical_ms: safe-uint, logical_counter: safe-uint ]
endpoints          = [ ticket_a: tstr, ticket_b: tstr ]

header-v1 = #6.55799({          ; CBOR Major Type 6 tag 55799 (Self-Described CBOR)
  0: h'4E504200',               ; magic ("NPB\0")
  1: 1,                         ; bundle_version
  2: tstr,                      ; prefix
  3: safe-uint,                 ; operation_count
})

operation = (
    op-ticket-create
  / op-field-update
  / op-state-set
  / op-ticket-delete
  / op-label-set
  / op-label-remove
  / op-blocking-set
  / op-related-set
  / op-comment-add
  / op-branch-dismiss
)

op-common = (
  0: tstr,                      ; op_id
  2: tstr,                      ; replica_id
  3: hlc,                       ; [physical_ms, logical_counter]
  4: safe-uint,                 ; wall_time_ms
  5: tstr,                      ; author
)

op-ticket-common = (
  op-common,
  6: tstr,                      ; ticket_id
)

op-ticket-create = {
  op-ticket-common,
  1: null,                      ; causal_parent (always null for ticket_create)
  7: 0,                         ; op_type: ticket_create
  8: {
    0: tstr,                    ; title
    1: tstr,                    ; description
    2: tstr,                    ; acceptance_criteria
    3: priority,                ; priority (0..4)
    4: 0..1,                    ; state (0=open, 1=deferred)
    5: tstr / null,             ; parent
  },
}

op-field-update = {
  op-ticket-common,
  1: tstr,                      ; causal_parent
  7: 1,                         ; op_type: field_update
  8: (
      { 0: 0, 1: tstr }         ; title
    / { 0: 1, 1: tstr }         ; description
    / { 0: 2, 1: tstr }         ; acceptance_criteria
    / { 0: 3, 1: priority }     ; priority
    / { 0: 4, 1: tstr / null }  ; parent
  ),
}

op-state-set = {
  op-ticket-common,
  1: tstr,                      ; causal_parent
  7: 2,                         ; op_type: state_set
  8: {
    0: 0..2,                    ; state (0=open, 1=deferred, 2=closed)
  },
}

op-ticket-delete = {
  op-ticket-common,
  1: tstr,                      ; causal_parent
  7: 3,                         ; op_type: ticket_delete
  8: {
    0: [+ tstr],                ; observed_leaf_ops (non-empty)
  },
}

op-label-set = {
  op-ticket-common,
  1: tstr,                      ; causal_parent
  7: 4,                         ; op_type: label_set
  8: {
    0: tstr,                    ; key
    1: tstr,                    ; value
  },
}

op-label-remove = {
  op-ticket-common,
  1: tstr,                      ; causal_parent
  7: 5,                         ; op_type: label_remove
  8: {
    0: tstr,                    ; key
  },
}

op-blocking-set = {
  op-common,
  1: tstr / null,               ; causal_parent (null attaches to ∅)
  6: endpoints,                 ; [ticket_a, ticket_b]
  7: 6,                         ; op_type: blocking_set
  8: {
    0: blocking-direction,      ; 0=none, 1=a_blocked_by_b, 2=b_blocked_by_a
  },
}

op-related-set = {
  op-common,
  1: tstr / null,               ; causal_parent (null attaches to ∅)
  6: endpoints,                 ; [ticket_a, ticket_b]
  7: 7,                         ; op_type: related_set
  8: {
    0: related-state,           ; 0=absent, 1=present
  },
}

op-comment-add = {
  op-ticket-common,
  1: tstr,                      ; causal_parent
  7: 8,                         ; op_type: comment_add
  8: {
    0: tstr,                    ; comment_id
    1: tstr,                    ; body
    2: [* tstr],                ; observed_slot_ops (may be empty)
  },
}

op-branch-dismiss = {
  op-common,
  1: tstr,                      ; causal_parent (the dismissed operation)
  7: 9,                         ; op_type: branch_dismiss (omits key 6)
  8: {},                        ; empty payload
}
```

**Note:** In the CDDL grammar above, `op-common` and `op-ticket-common` group shared keys separately from key `1` for readability; on the wire, `NPB1-FRAME-002` requires every map's keys to be serialized in strictly ascending bytewise order (`0, 1, 2, 3, 4, 5, 6, 7, 8` for `op_type` `0`–`8`, and `0, 1, 2, 3, 4, 5, 7, 8` for `op_type` `9`).


## 12. Conformance, Rejection Rules, and Immutability

### 12.1 Producer Conformance

**NPB1-CONF-001:** Given any logical `Bundle` structure (`bundle_version`, `prefix`, and `operations`), a conformant version `1` wire writer MUST encode every wire-valid input satisfying Section 11 (independent of Section 9 operation-set validation), MUST enforce every wire-format constraint in Section 11, and MUST satisfy all of the following observable requirements:

1.  If `bundle_version` is not equal to `1` (whether an unsigned integer other than `1`, negative, or greater than `9007199254740991`), the writer MUST reject the input and emit zero output bytes.
2.  If the input violates any version `1` wire-format rule below, the writer MUST reject the input and emit zero output bytes rather than emitting a partial or non-conforming byte stream:
    - `operations` deduplicated length is within `0..9007199254740991` (`NPB1-FRAME-004`).
    - Every text string satisfies RFC 3629 UTF-8 and RFC 9839 Unicode Assignables (`NPB1-FRAME-005`).
    - Every `hlc.physical_ms`, `hlc.logical_counter`, and `wall_time_ms` is a whole integer within `0..9007199254740991` (`NPB1-FRAME-004`, `NPB1-TYPE-010`).
    - Every `op_type`, enumeration member, `causal_parent` nullability rule, and closed payload shape satisfies `NPB1-OP-001` and `NPB1-OP-004`, with non-empty `observed_leaf_ops` on `ticket_delete`.
    - After deduplicating semantically identical duplicate operations (`NPB1-VALID-003`), no two distinct operations share an identical 4-tuple operation stamp (`NPB1-OP-003`).
3.  For every wire-valid input, the writer MUST deduplicate semantically identical duplicate operations (`NPB1-VALID-003`), order the remaining operations into strictly ascending 4-tuple stamp order (`NPB1-OP-003`), and emit the complete deterministic version `1` CBOR Sequence conforming to Section 11 (with header `operation_count` equal to the deduplicated count), preserving every text string, every `observed_leaf_ops` element order, and every `observed_slot_ops` element order verbatim.

**Note:** Because every CBOR item conforms to RFC 8949 Section 4.2 Core Deterministic Encoding, every map has a fixed closed key set, and operations appear in strictly ascending 4-tuple stamp order, every semantically identical valid version `1` `Bundle` encodes to one exact byte sequence across all conformant writers.

### 12.2 Consumer Conformance and Rejection Categories

**NPB1-CONF-002:** When reading a candidate bundle byte stream, a conformant version `1` wire reader MUST classify every wire-format failure into exactly one of two opaque rejection categories (distinct from transport or streaming I/O errors outside the file format, and distinct from semantic and Causal Tree validation in Section 9), applying the rejection precedence in `NPB1-HDR-002`:

| Rejection Category | Triggering Conditions |
| --- | --- |
| `unsupported_version` | The byte stream starts with the valid deterministic header prefix (`NPB1-HDR-001`) carrying a safe unsigned `bundle_version` in `0..9007199254740991` other than `1` (`NPB1-HDR-002`). |
| `invalid_bundle` | Any other defect in the wire byte stream — including empty input, invalid CBOR syntax, non-deterministic CBOR (indefinite length, non-minimal widths, unsorted or duplicate map keys), missing or wrong tag `55799` or magic `h'4E504200'` (`"NPB\0"`), disallowed version `1` CBOR types or extra tags, negative integers or integers exceeding `2^53 - 1`, invalid RFC 3629 UTF-8 or disallowed RFC 9839 code points, missing or extra map keys, wrong value types or out-of-range enumeration codes, `causal_parent` nullability mismatched with `op_type`, empty `observed_leaf_ops`, fewer than `operation_count` operations before EOF, trailing items or trailing bytes after Item `operation_count`, or consecutive operations whose 4-tuple stamps are not strictly ascending. |

For every wire-valid byte stream satisfying Section 11, a conformant version `1` wire reader MUST decode the stream and recover the logical `Bundle` (`bundle_version: 1`, `prefix`, and `operations` in their decoded strictly ascending 4-tuple stamp order), preserving every text string byte-for-byte, every integer, every `null` value, every `observed_leaf_ops` list, and every `observed_slot_ops` list verbatim.

**Rationale:** Treating the file as opaque outside the codec ensures every stack reports the same two wire-level outcomes without exposing internal container details (such as whether a failure occurred during CBOR parsing versus schema checking, or what framing a future version might use after the header).

**Note:** Wire-layer decoding stops at Section 11; domain syntax rules (`NPB1-VALID-001`), Causal Tree structural checks (`NPB1-VALID-002`, `NPB1-VALID-004`), and duplicate `op_id` semantic comparison (`NPB1-VALID-003`) are enforced at the operation-set validation layer (Section 9) before reduction (Section 10).

### 12.3 Lossless Round-Trip Equivalence

**NPB1-CONF-003:** For every wire-valid logical `Bundle` _B_ satisfying the version `1` wire-format constraints of Section 11 (with no two distinct operations sharing an identical 4-tuple operation stamp), encoding _B_ to a version `1` byte stream and decoding that byte stream MUST succeed and recover a logical `Bundle` equal to _B_ in `bundle_version`, `prefix`, and exact deduplicated operation set (preserving every text string byte-for-byte, every integer, every `null` value, every `observed_leaf_ops` list, and every `observed_slot_ops` list verbatim, with `operations` ordered by strictly ascending 4-tuple stamp). Conversely, for every wire-valid version `1` byte stream _S_ decoded by a conformant reader, encoding the decoded logical `Bundle` back to version `1` bytes MUST succeed and produce a byte stream bit-for-bit identical to _S_.

### 12.4 Version Immutability

**NPB1-CONF-004:** Format version `bundle_version: 1` is immutable with respect to the canonical value forms, logical operation model, operation-set validation rules, deterministic reduction rules, wire layout, tag `55799`, magic `h'4E504200'` (`"NPB\0"`), closed map keys, enumeration integer codes, payload shapes, Core Deterministic CBOR profile, and stamp-ordering rules defined in Sections 7–11. A conformant version `1` writer MUST NOT emit a stream carrying `bundle_version: 1` that deviates from Sections 11–12, and a conformant version `1` reader MUST reject any stream carrying the Item `0` deterministic header prefix (`NPB1-HDR-001`) with a `bundle_version` other than `1` as `unsupported_version` (`NPB1-HDR-002`).


## 13. Deliberate Omissions

- **Partial or Delta Bundles:** Diff, patch, and partial-operation bundles are intentionally excluded; version `1` bundles always serialize a complete single-workspace database.
- **Language APIs and Error Representation:** Function names, method layouts, buffered versus streaming interfaces, host-language error types, diagnostic message text, and optional diagnostic metadata (such as byte offsets or item indices) are intentionally left to implementations.
- **Transport, Storage, and Streaming I/O Errors:** Filesystem, network, and streaming I/O failure handling belongs to the calling I/O layer rather than this specification.
- **Compression, Filenames, and Media Types:** Outer compression (such as `zstd` or `gzip`), file naming conventions, extensions, and IANA media-type registration are intentionally left to calling applications.
- **Cryptographic Integrity and Confidentiality:** Checksums, hashes, digital signatures, and encryption are intentionally omitted; callers requiring integrity or confidentiality wrap the bundle bytes externally.
- **Adversarial Hardening and Resource Ceilings:** Normative memory limits, maximum bundle-size ceilings, and untrusted-input DoS mitigations are intentionally omitted; readers are assumed to operate on non-adversarial inputs using standard CBOR parsers.


## 14. Referenced Resources

- **Crockford's Base32** — Douglas Crockford, _Base32 Encoding_, https://www.crockford.com/base32.html, SHA-256 `7a3aa04f5dd76fcedcf2fbbc357759ac2ffb5794685e412bf9017f33f6a85060` (the complete 32-character alphabet is stated inline in `NPB1-TYPE-003` and `NPB1-TYPE-004`).
- **RFC 2119** — _Key words for use in RFCs to Indicate Requirement Levels_, IETF BCP 14 / RFC 2119 (March 1997), https://www.rfc-editor.org/rfc/rfc2119
- **RFC 3629** — _UTF-8, a transformation format of ISO 10646_, IETF STD 63 / RFC 3629 (November 2003), https://www.rfc-editor.org/rfc/rfc3629
- **RFC 8174** — _Ambiguity of Uppercase vs Lowercase in RFC 2119 Key Words_, IETF BCP 14 / RFC 8174 (May 2017), https://www.rfc-editor.org/rfc/rfc8174
- **RFC 8610** — _Concise Data Definition Language (CDDL): A Notational Convention to Express Concise Binary Object Representation (CBOR) and JSON Data Structures_, IETF RFC 8610 (June 2019), https://www.rfc-editor.org/rfc/rfc8610
- **RFC 8742** — _Concise Binary Object Representation (CBOR) Sequences_, IETF RFC 8742 (February 2020), https://www.rfc-editor.org/rfc/rfc8742
- **RFC 8949** — _Concise Binary Object Representation (CBOR)_, IETF STD 94 / RFC 8949 (December 2020), https://www.rfc-editor.org/rfc/rfc8949
- **RFC 9839** — _Unicode Character Repertoire Subsets_, IETF RFC 9839 (August 2025), https://www.rfc-editor.org/rfc/rfc9839
- **The Unicode Standard** — Unicode Consortium, _The Unicode Standard, Version 16.0.0_ (September 2024), https://www.unicode.org/versions/Unicode16.0.0/
