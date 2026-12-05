# Nitpicking Bundle v1 (`bundle-format/v1`) — Example Catalog

**Version:** 0.1.0 &nbsp;|&nbsp; **Version Date:** 2026-12-03 &nbsp;|&nbsp; **Status:** Draft

**Governing Specification:** [Nitpicking Bundle v1 (`bundle-format/v1`) — File Format Specification](./SPEC.md) (`specs/bundle-format/v1/SPEC.md`), version 0.1.0, dated 2026-12-03


## Purpose and Authority

> [!IMPORTANT]
> **This example catalog is normative but not comprehensive.** Every example shows how the specification requires the implementation to behave in that scenario; behavior that differs does not conform. Some requirements have no example here, and the specification owner may hold back further examples to assess conformance later. Passing every example does not mean your implementation is complete. Build against the full specification, and use these examples to confirm your understanding of it.

This catalog is normative but not comprehensive, and it is not a conformance test suite: it does not define when an implementation is complete, and it is not input for an automated test harness. Its scenarios serve two purposes: they pin down gray areas where the specification's prose admits more than one reasonable reading, and they cover enough of the format's central behavior — framing, header version detection, Core Deterministic CBOR encoding, RFC 9839 text validation, closed operation payloads, 4-tuple operation-stamp ordering, and sub-millisecond timestamp flooring — that passing handcrafted tests derived from every example gives a baseline of confidence in the illustrated behavior. The governing specification — [Nitpicking Bundle v1 (`bundle-format/v1`) — File Format Specification](./SPEC.md), version 0.1.0, dated 2026-12-03 — defines the complete conformance contract, including requirements that have no example in this catalog.

Every scenario in this catalog is a direct application entailed by the cited requirements in [`SPEC.md`](./SPEC.md). Clarifying scenarios — those resolving prose that permits multiple reasonable readings through an owner-confirmed interpretation — carry a `clarification` field on the scenario entry naming the ambiguity and stating the owner's binding reading.

If any published example appears to contradict [`SPEC.md`](./SPEC.md), treat the disagreement as a specification-package defect and report it to the specification owner — by opening an issue in this repository citing the example's stable `id` and the conflicting `NPB1-*` requirement identifiers — rather than resolving the conflict locally by choosing either reading.

Tests derived from this catalog provide an additional behavioral check. They supplement — and never replace — the unit, collaboration, boundary, and component blackbox tests an implementation should maintain independently of these examples.


## Intended Implementor Workflow

Build your implementation against [`SPEC.md`](./SPEC.md), and use this catalog to verify your reading of the wire contract and identify valuable handcrafted tests. Normative status binds observable format conformance — the exact bytes written and the logical `Bundle` or rejection category produced when reading — not the structure or layer of your tests: an implementation must conform to every example's outcome, while you remain free to verify each behavior at whichever test level fits best or to rely on existing test coverage.

1.  Read an example alongside every `NPB1-*` requirement listed in its `illustrates` field.
2.  Decide whether adding or updating an automated test is worthwhile by weighing existing coverage, behavioral risk, setup cost, execution speed, and long-term maintenance. A scenario may warrant one test, several focused tests, manual verification, or no new test when existing suites already cover the behavior.
3.  Choose the most suitable test level — unit, collaboration, boundary, or blackbox codec — for the behavior in question. Although every example expresses an end-to-end wire byte stream or logical `Bundle` outcome, you do not need to test every scenario through filesystem I/O or a full storage stack. Prefer fast, focused unit and collaboration tests for deterministic CBOR rules, RFC 9839 scalar checks, 4-tuple stamp comparison, closed payload validation, and timestamp flooring, and reserve boundary tests for streaming readers and writers, truncated streams, trailing bytes, and integration with `core`.
4.  Handcraft one or more tests for the selected behavior, keeping fixtures and assertions under the implementation's control and referencing the example's stable `id` (and the relevant `NPB1-*` identifiers) in a test name or comment where traceability is helpful.


## Ownership and Independence

The specification owner maintains this catalog independently of implementation test suites, and its file layout, YAML structure, and wording are not a runtime interface.

- Implementors MUST NOT treat documents containing examples as input to a generic automated test harness.
- Implementors SHOULD NOT create tooling to generate automated test code from these examples.
- The specification owner may change the examples' representation language, YAML keys, file organization, and presentation at any time while preserving intellectual traceability through stable example IDs that are never reused.
- Implementation test suites should remain functional across pure representation changes in this catalog. A change in specified behavior may require updating implementation tests; reorganizing or reformatting these example files should not.

YAML is used here because structured notation makes hexadecimal byte sequences, logical `Bundle` records, and explicit `null` values concise and unambiguous for human readers; it does not establish a supported execution interface. Checking YAML syntax, hexadecimal encodings, stable IDs, and requirement links while authoring the catalog is an authoring check, not an implementation test harness.


## How to Read This Catalog

Every example in this catalog is completely self-contained and expresses one atomic file-format scenario. There is no global setup, no shared fixture file, no inherited scenario default, no cross-example YAML anchor, no `given`/`when`/`then` staging, and no invented library function name — each entry pairs logical `Bundle` data and wire byte sequences directly as pure file-format cases. Common notation and comparison rules explained in this guide govern how to read the examples; they never inject hidden setup.

### Catalog Map

The catalog is organized into four topic files under [`examples/`](./examples/), each carrying the same catalog and governing-specification metadata header so any file remains identifiable if read on its own.

| File | Scope | Primary `NPB1-*` Categories |
| --- | --- | --- |
| [`01-header-and-framing.yaml`](./examples/01-header-and-framing.yaml) | Empty v1 bundle, immediate `unsupported_version` detection on `bundle_version != 1`, tag `55799` and magic `"NPB\0"` prefix checks, closed v1 header map, truncation, and trailing bytes. | `NPB1-FRAME`, `NPB1-HDR`, `NPB1-CONF` |
| [`02-deterministic-cbor-and-text.yaml`](./examples/02-deterministic-cbor-and-text.yaml) | Non-minimal CBOR widths, indefinite lengths, unsorted and duplicate map keys, disallowed v1 CBOR types and tags, `2^53 - 1` integer boundaries, verbatim UTF-8, NFD, emoji, HT, CR, and LF preservation, invalid UTF-8, and RFC 9839 Unicode Assignables rejections. | `NPB1-FRAME`, `NPB1-HDR`, `NPB1-OP`, `NPB1-CONF` |
| [`03-operations-and-payloads.yaml`](./examples/03-operations-and-payloads.yaml) | All nine `op_type` variants and all five `field_update` fields, `causal_parent` nullability and explicit-null non-omission, closed payload schemas, and enumeration-code or non-canonical name rejections. | `NPB1-FRAME`, `NPB1-OP`, `NPB1-CDDL`, `NPB1-CONF` |
| [`04-ordering-timestamps-and-boundaries.yaml`](./examples/04-ordering-timestamps-and-boundaries.yaml) | Strictly ascending 4-tuple operation-stamp sorting and validation (unsigned UTF-8 byte order), duplicate 4-tuple stamp rejection, sub-millisecond `wall_time_utc` flooring and pre-1970 rejection (including `-500µs` before epoch), and the format-only boundary with `core`. | `NPB1-FRAME`, `NPB1-OP`, `NPB1-CONF` |

`NPB1-CONF-004` (version immutability governance) intentionally has no dedicated catalog scenario because it governs future format specification versioning rather than single-bundle encoding or decoding; it remains a binding requirement in [`SPEC.md`](./SPEC.md).

### File Metadata and Example Schema

Every YAML file under [`examples/`](./examples/) opens with an identical top-level `metadata` block pinning the catalog version and governing specification:

```yaml
metadata:
  version: "0.1.0"
  version_date: "2026-12-03"
  status: "Draft"
  specification:
    title: "Nitpicking Bundle v1 (`bundle-format/v1`) — File Format Specification"
    location: "specs/bundle-format/v1/SPEC.md"
    version: "0.1.0"
    version_date: "2026-12-03"
```

Below `metadata`, each file contains a top-level `examples` sequence whose entries each represent one atomic format scenario using these uniform keys:

- **`id`:** A unique, stable kebab-case identifier scoped to the catalog. IDs remain unchanged across reorganizations or reformatting, and retired IDs are never reused. When an obsolete ID must remain visible to prevent reuse, only a `Retired` tombstone appears, with no prior content, reason, or successor mapping.
- **`summary`:** A single-sentence description of the scenario.
- **`illustrates`:** A list of `NPB1-*` requirement identifiers from [`SPEC.md`](./SPEC.md) that the scenario puts into action. Listing an identifier traces the scenario to that requirement without claiming exhaustive coverage of it.
- **`direction`:** One of three strings specifying which codec direction the entry binds:
    - `"bidirectional"` — Carries `bundle` and `binary_hex`. Writing `bundle` MUST produce `binary_hex` byte-for-byte, and reading `binary_hex` MUST succeed and recover `bundle` identically (`NPB1-CONF-001`, `NPB1-CONF-002`, `NPB1-CONF-003`).
    - `"decode"` — Carries `input_binary_hex` and `rejection` (`"unsupported_version"` or `"invalid_bundle"`). Reading `input_binary_hex` MUST fail with that opaque format-level rejection category (`NPB1-CONF-002`).
    - `"encode"` — Carries `input_bundle` and either `output_binary_hex` (when valid non-canonical input normalizes to canonical wire bytes, such as unsorted operations ordered by 4-tuple stamp or sub-millisecond `wall_time_utc` instants floored to whole milliseconds) or `rejection` (`"unsupported_version"` or `"invalid_bundle"`, when the logical input violates version or format rules under `NPB1-CONF-001`).
- **`because`:** A concise byte-level or rule-level derivation explaining why the wire encoding, canonical normalization, or rejection category follows from the cited requirements.

### Notation and Comparison Rules

- **Hexadecimal Byte Streams (`binary_hex`, `input_binary_hex`, `output_binary_hex`):** Encoded as spaced uppercase hexadecimal byte pairs in a YAML literal block (`|`) with one line per top-level CBOR Sequence item (Item `0` on the first line, followed by one line per operation item), or as the empty string `""` for a zero-byte stream. Spaces and line breaks inside hexadecimal blocks exist purely for human readability; comparison strips all ASCII whitespace and requires exact byte-for-byte equality.
- **Logical `Bundle` YAML Representation (`bundle`, `input_bundle`):** Mirrors the logical `Bundle` and `Operation` model in [`SPEC.md`](./SPEC.md) Sections 7 and 8:
    - Top-level keys are `bundle_version`, `prefix`, and `operations` (the wire header's `operation_count` equals the exact length of `operations`).
    - Each operation carries `op_id`, `causal_parent`, `replica_id`, `hlc` (`{physical_ms: <uint>, logical_counter: <uint>}`), `wall_time_ms` (whole UTC milliseconds since `1970-01-01T00:00:00Z`), `author`, `ticket_id`, `op_type`, and `payload`.
    - Canonical logical enumeration strings follow `NPB1-OP-004`: `op_type` (`"ticket_create"`, `"field_update"`, `"state_set"`, `"ticket_delete"`, `"label_set"`, `"label_remove"`, `"rel_add"`, `"rel_remove"`, `"comment_add"`), `priority` (`"P0"`–`"P4"`), `state` (`"open"`, `"deferred"`, `"closed"`), `field` (`"title"`, `"description"`, `"acceptance_criteria"`, `"priority"`, `"parent"`), and `rel_type` (`"blocked_by"`, `"related_to"`).
    - When an `encode` scenario exercises sub-millisecond flooring or pre-1970 rejection (`NPB1-OP-002`), the operation supplies `wall_time_utc` — a quoted RFC 3339 UTC timestamp string such as `"2026-12-03T12:00:00.123999Z"` or `"1969-12-31T23:59:59.999500Z"` — instead of `wall_time_ms`.
    - Strings that YAML could coerce (such as `"0.1.0"`, numeric-looking identifiers, boolean-like words, empty strings `""`, and RFC 3339 timestamps) are quoted explicitly. Text strings — including non-ASCII UTF-8, NFD sequences, emoji, HT (`U+0009`), LF (`U+000A`), and CR (`U+000D`) — are compared byte-for-byte verbatim with no Unicode normalization, whitespace trimming, or case folding (`NPB1-FRAME-005`). `observed_leaf_ops` on `ticket_delete` is compared as an exact ordered list preserving element order verbatim (`NPB1-CONF-001`, `NPB1-CONF-002`).
- **Explicit `null` vs. Empty String `""` vs. Omitted Map Keys:** Explicit CBOR `null` (`0xF6`), empty CBOR text string `""` (`0x60`), and an omitted map key are strictly distinct. Every CBOR map in version `1` is closed (`NPB1-FRAME-006`): omitting any required key — including nullable keys (`causal_parent` on `ticket_create`, `parent` on `ticket_create`, and `value` when `field` is `"parent"` on `field_update`) — is invalid (`invalid_bundle`). Clearing `description` or `acceptance_criteria` encodes `""` (`0x60`), whereas an absent or cleared `parent` and `causal_parent` on `ticket_create` encode explicit `null` (`0xF6`).
- **Opaque Rejection Categories and Unconstrained Implementation Details:** Rejection expectations assert only the opaque format-level category (`"unsupported_version"` or `"invalid_bundle"`). Host-language APIs, buffered versus streaming interfaces, error structs or exception types, diagnostic message wording, optional diagnostic metadata (such as byte offsets or item indices), and transport or streaming I/O errors remain unconstrained ([`SPEC.md`](./SPEC.md) Sections 2, 5, and 9).
- **Format-Only Boundary with `core`:** This catalog binds only the version `1` wire format rules in [`SPEC.md`](./SPEC.md) Sections 7 and 8. Domain syntax validation (`Prefix`, `TicketID`, `Author`, `LabelKey`, `LabelValue`, `CommentBody`), `observed_leaf_ops` sorting or deduplication, and Causal Tree structural checks remain owned by `core` (`specs/core/SPEC.md`).

### Worked Reading: `header-future-version-before-opaque-body`

Consider [`header-future-version-before-opaque-body`](./examples/01-header-and-framing.yaml) from [`01-header-and-framing.yaml`](./examples/01-header-and-framing.yaml), which illustrates `NPB1-HDR-001`, `NPB1-HDR-002`, and `NPB1-CONF-002`:

```yaml
- id: header-future-version-before-opaque-body
  summary: "A stream starting with a valid header prefix for bundle_version 2 followed by non-v1 bytes fails immediately with unsupported_version."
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
    key 1 equal to safe uint 2 (01 02). Under NPB1-HDR-002 Step 2, a v1 reader fails
    immediately with unsupported_version without parsing the rest of Item 0 (key 2: boolean
    true, F5) or the opaque trailing bytes (28 B5 2F FD, a zstd frame header rather than CBOR).
```

Reading the four dimensions of this scenario shows how every catalog entry maps to observable format behavior:

- **What Is Given:** An 18-byte stream (`input_binary_hex`) whose first 12 bytes (`D9 D9 F7 A3 00 44 4E 50 42 00 01 02`) form a valid deterministic header prefix with `bundle_version: 2`, followed by a third header map entry carrying a CBOR boolean `true` (`02 F5`, disallowed in version `1`) and four opaque trailing bytes (`28 B5 2F FD`, a `zstd` frame magic header rather than CBOR).
- **What Happens:** Because `direction` is `"decode"`, a conformant version `1` reader attempts to decode `input_binary_hex`.
- **Why the Expected Outcome Follows:** Under `NPB1-HDR-002` Step 1, bytes `0`–`11` satisfy every deterministic prefix requirement of `NPB1-HDR-001` (tag `55799`, definite-length map with at least `2` entries, key `0` equal to `"NPB\0"`, and key `1` holding safe unsigned integer `2`). Under `NPB1-HDR-002` Step 2, seeing `bundle_version != 1` requires the reader to fail immediately with `unsupported_version` (`NPB1-CONF-002`) without parsing key `2` (`02 F5`) or inspecting the opaque trailing bytes (`28 B5 2F FD`). A reader that decodes the full Item `0` map or applies version `1` type rules before checking `bundle_version` would report `invalid_bundle` and fail to conform.
- **What the Example Leaves Unconstrained:** The expectation asserts only the opaque rejection category `"unsupported_version"`. It does not prescribe whether the reader consumes an in-memory byte slice or a stream, whether an underlying I/O buffer reads ahead before header inspection stops at key `1`, what host-language error type or message text is returned, or whether the implementation attaches additional diagnostic metadata such as the observed version number `2`.
