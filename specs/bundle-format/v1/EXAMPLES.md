# Nitpicking Operation Model and Bundle Format, Version 1 (`bundle-format/v1`) — Example Catalog

**Version:** 1.0.0 &nbsp;|&nbsp; **Version Date:** 2026-12-13 &nbsp;|&nbsp; **Status:** Approved

**Governing Specification:** [Nitpicking Operation Model and Bundle Format, Version 1 (`bundle-format/v1`) — Specification](./SPEC.md) (`specs/bundle-format/v1/SPEC.md`), version 1.0.0, dated 2026-12-13


## Purpose and Authority

> [!IMPORTANT]
> **This example catalog is normative but not comprehensive.** Every example shows how the specification requires the implementation to behave in that scenario; behavior that differs does not conform. Some requirements have no example here, and the specification owner may hold back further examples to assess conformance later. Passing every example does not mean your implementation is complete. Build against the full specification, and use these examples to confirm your understanding of it.

This catalog is normative but not comprehensive, and it is not a conformance test suite: it does not define when an implementation is complete, and it is not input for an automated test harness. Its scenarios cover enough of the format's central behavior and edge cases — canonical value forms, Causal Tree structural validity, deterministic reduction, framing, header version detection, Core Deterministic CBOR encoding, RFC 9839 text validation, closed operation payloads, 4-tuple operation-stamp ordering, and whole-millisecond timestamp bounds — that passing handcrafted tests derived from every example gives a baseline of confidence in the illustrated behavior. The governing specification — [Nitpicking Operation Model and Bundle Format, Version 1 (`bundle-format/v1`) — Specification](./SPEC.md), version 1.0.0, dated 2026-12-13 — defines the complete conformance contract, including requirements that have no example in this catalog.

Every scenario in this catalog is a direct application entailed by the cited requirements in [`SPEC.md`](./SPEC.md).

If any published example appears to contradict [`SPEC.md`](./SPEC.md), treat the disagreement as a specification-package defect and report it to the specification owner — by opening an issue in this repository citing the example's stable `id` and the conflicting `NPB1-*` requirement identifiers — rather than resolving the conflict locally by choosing either reading.

Tests derived from this catalog provide an additional behavioral check. They supplement — and never replace — the unit, collaboration, boundary, and component blackbox tests an implementation should maintain independently of these examples.


## Intended Implementor Workflow

Build your implementation against [`SPEC.md`](./SPEC.md), and use this catalog to verify your reading of the wire contract and identify valuable handcrafted tests. Normative status binds observable format conformance — the exact bytes written and the logical `Bundle` or rejection category produced when reading — not the structure or layer of your tests: an implementation must conform to every example's outcome, while you remain free to verify each behavior at whichever test level fits best or to rely on existing test coverage.

1.  Read an example alongside every `NPB1-*` requirement listed in its `illustrates` field.
2.  Decide whether adding or updating an automated test is worthwhile by weighing existing coverage, behavioral risk, setup cost, execution speed, and long-term maintenance. A scenario may warrant one test, several focused tests, manual verification, or no new test when existing suites already cover the behavior.
3.  Choose the most suitable test level — unit, collaboration, boundary, or blackbox codec — for the behavior in question. Although every example expresses an end-to-end wire byte stream, operation-set validation, or reduction outcome, you do not need to test every scenario through filesystem I/O or a full storage stack. Prefer fast, focused unit and collaboration tests for deterministic CBOR rules, RFC 9839 scalar checks, 4-tuple stamp comparison, closed payload validation, and Causal Tree reduction, and reserve boundary tests for streaming readers and writers, truncated streams, and trailing bytes.
4.  Handcraft one or more tests for the selected behavior, keeping fixtures and assertions under the implementation's control and referencing the example's stable `id` (and the relevant `NPB1-*` identifiers) in a test name or comment where traceability is helpful.


## Ownership and Independence

The specification owner maintains this catalog independently of implementation test suites, and its file layout, YAML structure, and wording are not a runtime interface.

- Implementors must not treat documents containing examples as input to a generic automated test harness.
- Implementors should not create tooling to generate automated test code from these examples.
- The specification owner may change the examples' representation language, YAML keys, file organization, and presentation at any time while preserving intellectual traceability through stable example IDs that are never reused.
- Implementation test suites should remain functional across pure representation changes in this catalog. A change in specified behavior may require updating implementation tests; reorganizing or reformatting these example files should not.

YAML is used here because structured notation makes hexadecimal byte sequences, logical `Bundle` records, and explicit `null` values concise and unambiguous for human readers; it does not establish a supported execution interface. Checking YAML syntax, hexadecimal encodings, stable IDs, and requirement links while authoring the catalog is an authoring check, not an implementation test harness.


## How to Read This Catalog

Every example in this catalog is completely self-contained and expresses one atomic file-format scenario. There is no global setup, no shared fixture file, no inherited scenario default, no cross-example YAML anchor, no `given`/`when`/`then` staging, and no invented library function name — each entry pairs logical `Bundle` data and wire byte sequences directly as pure file-format cases. Common notation and comparison rules explained in this guide govern how to read the examples; they never inject hidden setup.

### Catalog Map

The catalog is organized into five topic files under [`examples/`](./examples/), each carrying the same catalog and governing-specification metadata header so any file remains identifiable if read on its own.

| File | Scope | Primary `NPB1-*` Categories |
| --- | --- | --- |
| [`01-header-and-framing.yaml`](./examples/01-header-and-framing.yaml) | Empty v1 bundle, `unsupported_version` rejection precedence on `bundle_version != 1`, tag `55799` and magic `"NPB\0"` prefix checks, closed v1 header map, truncation, and trailing bytes. | `NPB1-FRAME`, `NPB1-HDR`, `NPB1-CONF` |
| [`02-deterministic-cbor-and-text.yaml`](./examples/02-deterministic-cbor-and-text.yaml) | Non-minimal CBOR widths, indefinite lengths, unsorted and duplicate map keys, disallowed v1 CBOR types and tags, `2^53 - 1` integer boundaries, verbatim UTF-8, NFD, emoji, HT, CR, and LF preservation, invalid UTF-8, and RFC 9839 Unicode Assignables rejections. | `NPB1-FRAME`, `NPB1-HDR`, `NPB1-OP`, `NPB1-CONF` |
| [`03-operations-and-payloads.yaml`](./examples/03-operations-and-payloads.yaml) | All ten `op_type` variants and all five `field_update` fields, `causal_parent` nullability and explicit-null non-omission, closed payload schemas, and enumeration-code or non-canonical name rejections. | `NPB1-FRAME`, `NPB1-OP`, `NPB1-CDDL`, `NPB1-CONF` |
| [`04-ordering-timestamps-and-boundaries.yaml`](./examples/04-ordering-timestamps-and-boundaries.yaml) | Strictly ascending 4-tuple operation-stamp sorting and validation (lexicographical unsigned UTF-8 byte order), duplicate 4-tuple stamp rejection, negative `wall_time_ms` rejection, and the wire-only boundary with Section 9. | `NPB1-FRAME`, `NPB1-OP`, `NPB1-CONF` |
| [`05-model-validity-and-reduction.yaml`](./examples/05-model-validity-and-reduction.yaml) | 4-tuple tie-breaking, domain and Causal Tree structural validity (`Prefix`, `TicketID`, `CommentID`, `Author`, `LabelKey` including `np-*`, `LabelValue`, `CommentBody`, HLC monotonicity, `state_set` after `closed`, `label_set`, `label_remove`, root-level `blocking_set` and `related_set` parent/transition/endpoint rules, `branch_dismiss` parent rules, case-insensitive label key matching, `observed_leaf_ops` and `observed_slot_ops` sorting and reachability, duplicate `op_id` deduplication and conflicts, and duplicate `ticket_create` / `TicketID` collision rejections), deterministic reduction along winning paths, alternatives and branch dismissal, possible comment context divergence and dismissal, and merge commutativity, associativity, and idempotency. | `NPB1-TYPE`, `NPB1-MODEL`, `NPB1-VALID`, `NPB1-REDUCE` |

`NPB1-CONF-004` (version `1` immutability) intentionally has no standalone scenario beyond the version-detection and wire-conformance scenarios in [`01-header-and-framing.yaml`](./examples/01-header-and-framing.yaml) through [`04-ordering-timestamps-and-boundaries.yaml`](./examples/04-ordering-timestamps-and-boundaries.yaml); it remains a binding requirement in [`SPEC.md`](./SPEC.md).

### File Metadata and Example Schema

Every YAML file under [`examples/`](./examples/) opens with an identical top-level `metadata` block pinning the catalog version and governing specification:

```yaml
metadata:
  version: "1.0.0"
  version_date: "2026-12-13"
  status: "Approved"
  specification:
    title: "Nitpicking Operation Model and Bundle Format, Version 1 (`bundle-format/v1`) — Specification"
    location: "specs/bundle-format/v1/SPEC.md"
    version: "1.0.0"
    version_date: "2026-12-13"
```

Below `metadata`, each file contains a top-level `examples` sequence whose entries each represent one atomic format scenario using these uniform keys:

- **`id`:** A unique, stable kebab-case identifier scoped to the catalog. IDs remain unchanged across reorganizations or reformatting, and retired IDs are never reused. When an obsolete ID must remain visible to prevent reuse, only a `Retired` tombstone appears, with no prior content, reason, or successor mapping.
- **`summary`:** A single-sentence description of the scenario.
- **`illustrates`:** A list of `NPB1-*` requirement identifiers from [`SPEC.md`](./SPEC.md) that the scenario puts into action. Listing an identifier traces the scenario to that requirement without claiming exhaustive coverage of it.
- **`direction`:** One of six strings specifying which contract aspect the entry binds:
    - `"bidirectional"` — Carries `bundle` and `binary_hex`. Writing `bundle` produces `binary_hex` byte-for-byte, and reading `binary_hex` succeeds and recovers `bundle` identically (`NPB1-CONF-001`, `NPB1-CONF-002`, `NPB1-CONF-003`).
    - `"decode"` — Carries `input_binary_hex` and `rejection` (`"unsupported_version"` or `"invalid_bundle"`). Reading `input_binary_hex` fails with that opaque format-level rejection category (`NPB1-CONF-002`).
    - `"encode"` — Carries `input_bundle` and either `output_binary_hex` (when valid non-canonical input normalizes to canonical wire bytes, such as unsorted operations ordered by 4-tuple stamp) or `rejected: true` (when the logical input violates version or format rules under `NPB1-CONF-001`, emitting zero bytes without prescribing writer-side category strings).
    - `"validate"` — Carries `bundle` (for self-contained validation) or `bundle_a` and `bundle_b` (for multi-bundle merge validation under `NPB1-VALID-004`) together with `expect`, illustrating operation-set domain or Causal Tree structural validation (`NPB1-VALID-001`–`004`). `expect` carries `valid` (`true` or `false`) and optionally `conflicting_duplicate_op_id: true` when validation fails specifically due to a conflicting duplicate `op_id` (`NPB1-VALID-003`).
    - `"reduce"` — Carries `bundle` and `expect` illustrating deterministic Causal Tree reduction (`NPB1-REDUCE-001`–`006` and `NPB1-REDUCE-008`–`009`). `expect` carries `tickets` (a map from `TicketID` to expected materialized ticket properties using subset semantics: every asserted field — such as `title`, `description`, `acceptance_criteria`, `priority`, `state`, `parent`, `deleted`, `labels`, `blocked_by`, `related_to`, or `comments` with `comment_id`, `body`, `created_at`, and `possibly_diverged_slots` — matches the reduced ticket, while unasserted fields are unconstrained), optionally `alternatives` (described below), optionally `relationship_alternatives` (described below), optionally `audit_history_op_ids` (a map from `TicketID` to the exact ordered list of `op_id`s in that ticket's projected audit history under `NPB1-REDUCE-006` item 2), and optionally `audit_history` (a map from `TicketID` to the exact ordered list of projected audit entries carrying `op_id`, `op_type`, `author`, `wall_time_ms`, and projected `payload` under `NPB1-REDUCE-006` item 2, which is `{dismissed_op_id}` on every `branch_dismiss` entry and perspective-projected `{target_id, direction}` / `{target_id, state}` on relationship entries). In `tickets`, `blocked_by` and `related_to` assert the **active relationship projection** defined in `NPB1-REDUCE-005` (relationship-set edges whose endpoints are both non-deleted tickets, omitting edges where either endpoint is deleted).
        - **`alternatives`:** A map from `TicketID` to the complete list of that ticket's ticket-scoped alternatives (`NPB1-REDUCE-008`); an empty list asserts that every ticket-scoped slot of the ticket is settled, and a ticket absent from the map is unconstrained. The list is compared as a set: the order of its entries carries no meaning. Each entry carries `slot`, `op_id` (the undismissed losing end), and `outcome` (what that end expresses).
        - **`relationship_alternatives`:** A map from canonical pair key `"<ticket_a>:<ticket_b>"` (`ticket_a < ticket_b`) to the complete list of that pair's relationship alternatives (`NPB1-REDUCE-008`, compared as a set; empty list asserts both relationship slots of the pair are settled). Each entry carries `slot` (`"blocking"` or `"related_to"`), `op_id`, and `outcome`.
        - **`slot` Notation:** `"field:<field>"` for a scalar field (for example `"field:title"`), `"state"` for the lifecycle state, and `"label:<key>"` for a label with the key ASCII case-folded to lowercase (for example `"label:env"`) under `alternatives`; `"blocking"` or `"related_to"` under `relationship_alternatives`. In `possibly_diverged_slots` (`NPB1-REDUCE-009`), ticket-scoped slots use `"field:<field>"`, `"state"`, and `"label:<key>"`, while incident relationship slots use `"blocking:<peer_id>"` and `"related_to:<peer_id>"`.
        - **`outcome` Notation:** `{value: <value>}` for a scalar field, `{state: <state>}` for the lifecycle state, `{present: true, key: <key>, value: <value>}` or `{present: false}` for a label, `{direction: <"none"|"a_blocked_by_b"|"b_blocked_by_a">}` for a blocking slot, and `{state: <"absent"|"present">}` for a related-to slot.
    - `"converge"` — Carries `bundle_a`, `bundle_b`, optionally `bundle_c`, and `expect` illustrating set-union commutativity, associativity, and idempotency (`NPB1-REDUCE-007`). `expect` carries `equivalent_orders` (a list of parenthesized union evaluation trees that all yield identical deduplicated operation sets, materialized ticket states, alternatives, comments, and audit histories), `tickets` (subset semantics, with `blocked_by` and `related_to` asserting the active relationship projection of `NPB1-REDUCE-005`), and `audit_history_op_ids` (map from `TicketID` to ordered audit history `op_id`s). Each entry in `equivalent_orders` is a YAML sequence of bundle names (`"bundle_a"`, `"bundle_b"`, `"bundle_c"`) and nested sequences: a single-element sequence `["bundle_a"]` denotes reducing `bundle_a` alone, a two-element sequence `["bundle_a", "bundle_b"]` denotes reducing the deduplicated union `bundle_a ∪ bundle_b`, and nested sequences such as `[["bundle_a", "bundle_b"], "bundle_c"]` or `["bundle_a", ["bundle_b", "bundle_c"]]` denote grouped union evaluation order (`(A ∪ B) ∪ C` versus `A ∪ (B ∪ C)`).
- **`because`:** A concise byte-level or rule-level derivation explaining why the wire encoding, canonical normalization, or rejection category follows from the cited requirements.

### Notation and Comparison Rules

- **Hexadecimal Byte Streams (`binary_hex`, `input_binary_hex`, `output_binary_hex`):** Encoded as spaced uppercase hexadecimal byte pairs in a YAML literal block (`|`) with one line per top-level CBOR Sequence item (Item `0` on the first line, followed by one line per operation item), or as the empty string `""` for a zero-byte stream. Spaces and line breaks inside hexadecimal blocks exist purely for human readability; comparison strips all ASCII whitespace and requires exact byte-for-byte equality.
- **Logical `Bundle` YAML Representation (`bundle`, `input_bundle`):** Mirrors the logical `Bundle` and `Operation` model in [`SPEC.md`](./SPEC.md) Sections 7 and 8:
    - Top-level keys are `bundle_version`, `prefix`, and `operations` (the wire header's `operation_count` equals the exact length of `operations`).
    - Each operation carries `op_id`, `causal_parent`, `replica_id`, `hlc` (`{physical_ms: <uint>, logical_counter: <uint>}`), `wall_time_ms` (whole UTC milliseconds since `1970-01-01T00:00:00Z`), `author`, target scope (`ticket_id` for ticket-scoped operations, `endpoints` `[ticket_a, ticket_b]` for `blocking_set` and `related_set`, omitted for `branch_dismiss`), `op_type`, and `payload` (the empty map `{}` for `branch_dismiss`).
    - Canonical logical enumeration strings follow `NPB1-OP-004`: `op_type` (`"ticket_create"`, `"field_update"`, `"state_set"`, `"ticket_delete"`, `"label_set"`, `"label_remove"`, `"blocking_set"`, `"related_set"`, `"comment_add"`, `"branch_dismiss"`), `priority` (`"P0"`–`"P4"`), `state` (`"open"`, `"deferred"`, `"closed"`), `field` (`"title"`, `"description"`, `"acceptance_criteria"`, `"priority"`, `"parent"`), `blocking_direction` (`"none"`, `"a_blocked_by_b"`, `"b_blocked_by_a"`), and `related_state` (`"absent"`, `"present"`).
    - Strings that YAML could coerce (such as `"0.8.0"`, numeric-looking identifiers, boolean-like words, and empty strings `""`) are quoted explicitly. Text strings — including non-ASCII UTF-8, NFD sequences, emoji, HT (`U+0009`), LF (`U+000A`), and CR (`U+000D`) — are compared byte-for-byte verbatim with no Unicode normalization, whitespace trimming, or case folding (`NPB1-FRAME-005`). `observed_leaf_ops` on `ticket_delete` and `observed_slot_ops` on `comment_add` are compared as exact ordered lists preserving element order verbatim (`NPB1-CONF-001`, `NPB1-CONF-002`).
- **Explicit `null` vs. Empty String `""` vs. Omitted Map Keys:** Explicit CBOR `null` (`0xF6`), empty CBOR text string `""` (`0x60`), and an omitted map key are strictly distinct. Every CBOR map in version `1` is closed (`NPB1-FRAME-006`): omitting any required key — including nullable keys (`causal_parent` on `ticket_create`, `blocking_set`, and `related_set`; `parent` on `ticket_create`; and `value` when `field` is `"parent"` on `field_update`) — is invalid (`invalid_bundle`), while `branch_dismiss` omits key `6` by schema (`0xA8`). Clearing `description` or `acceptance_criteria` encodes `""` (`0x60`), whereas an absent or cleared `parent` and `causal_parent` attaching to `∅` encode explicit `null` (`0xF6`).
- **Opaque Rejection Categories and Unconstrained Implementation Details:** Decode rejection expectations assert only the opaque format-level category (`"unsupported_version"` or `"invalid_bundle"`), while encode failure expectations assert `rejected: true` (rejecting invalid inputs with zero emitted bytes without prescribing writer-side category strings). Host-language APIs, buffered versus streaming interfaces, error structs or exception types, diagnostic message wording, optional diagnostic metadata (such as byte offsets or item indices), and transport or streaming I/O errors remain unconstrained ([`SPEC.md`](./SPEC.md) Sections 2, 5, and 13).
- **Wire-Only Boundary with Section 9:** Wire-format scenarios (`bidirectional`, `decode`, `encode`) bind only the version `1` wire format rules in [`SPEC.md`](./SPEC.md) Sections 11 and 12. Domain syntax validation (`Prefix`, 6-character-suffix `TicketID`, `CommentID`, `Author`, `LabelKey`, `LabelValue`, `CommentBody`), `observed_leaf_ops` sorting or deduplication, and Causal Tree structural checks (`NPB1-TYPE-008` permits `np-*` label keys in durable bundle operations) are governed by [`SPEC.md`](./SPEC.md) Section 9 (`NPB1-VALID-001`–`004`) and illustrated in `validate`, `reduce`, and `converge` scenarios.

### Worked Reading: `header-future-version-before-opaque-body`

Consider [`header-future-version-before-opaque-body`](./examples/01-header-and-framing.yaml) from [`01-header-and-framing.yaml`](./examples/01-header-and-framing.yaml), which illustrates `NPB1-HDR-001`, `NPB1-HDR-002`, and `NPB1-CONF-002`:

```yaml
- id: header-future-version-before-opaque-body
  summary: "A stream starting with a valid header prefix for bundle_version 2 followed by non-v1 bytes is rejected as unsupported_version."
  illustrates:
    - NPB1-HDR-001
    - NPB1-HDR-002
    - NPB1-CONF-002
  direction: decode
  input_binary_hex: |
    D9 D9 F7 A3 00 44 4E 50 42 00 01 02 02 F5 28 B5 2F FD
  rejection: "unsupported_version"
  because: >
    Bytes 0..11 match the deterministic header prefix of NPB1-HDR-001: tag 55799 (D9 D9 F7),
    3-entry definite map (A3, >= 2), key 0 equal to magic "NPB\0" (00 44 4E 50 42 00), and
    key 1 equal to safe uint 2 (01 02). Under NPB1-HDR-002 Step 2, unsupported_version takes
    precedence over the rest of Item 0 (key 2: boolean true, F5) and the opaque trailing
    bytes (28 B5 2F FD, a zstd frame header rather than CBOR).
```

Reading the four dimensions of this scenario shows how every catalog entry maps to observable format behavior:

- **What Is Given:** An 18-byte stream (`input_binary_hex`) whose first 12 bytes (`D9 D9 F7 A3 00 44 4E 50 42 00 01 02`) form a valid deterministic header prefix with `bundle_version: 2`, followed by a third header map entry carrying a CBOR boolean `true` (`02 F5`, disallowed in version `1`) and four opaque trailing bytes (`28 B5 2F FD`, a `zstd` frame magic header rather than CBOR).
- **What Happens:** Because `direction` is `"decode"`, a conformant version `1` reader attempts to decode `input_binary_hex`.
- **Why the Expected Outcome Follows:** Under `NPB1-HDR-002` Step 1, bytes `0`–`11` satisfy every deterministic prefix requirement of `NPB1-HDR-001` (tag `55799`, definite-length map with at least `2` entries, key `0` equal to `"NPB\0"`, and key `1` holding safe unsigned integer `2`). Under `NPB1-HDR-002` Step 2, because `bundle_version != 1`, the reader classifies the failure as `unsupported_version` (`NPB1-CONF-002`), taking precedence over key `2` (`02 F5`) and the opaque trailing bytes (`28 B5 2F FD`). A reader that rejects the stream as `invalid_bundle` due to version `1` type rules or non-CBOR trailing bytes would fail to conform.
- **What the Example Leaves Unconstrained:** The expectation asserts only the opaque rejection category `"unsupported_version"`. It does not prescribe whether the reader consumes an in-memory byte slice or a stream, how much of the input an underlying I/O buffer reads, what host-language error type or message text is returned, or whether the implementation attaches additional diagnostic metadata such as the observed version number `2`.
