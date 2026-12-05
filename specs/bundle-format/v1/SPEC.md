# Nitpicking Bundle v1 (`bundle-format/v1`) — File Format Specification

- **Version:** 0.1.0
- **Version Date:** 2026-12-03
- **Status:** Draft


## 1. Purpose

This specification defines version `1` of the Nitpicking bundle binary file format (`bundle-format/v1`). A version `1` Nitpicking bundle serializes the complete, durable Causal Tree operation set of a single-prefix Nitpicking database — excluding strictly local work claims and reset tokens — into a compact, opaque, self-described binary byte stream that transfers losslessly across independently implemented Nitpicking stacks without string-key overhead, schema-compiler toolchains, or ambiguity between null, empty, and absent values.

Any conforming implementation writing a version `1` bundle produces a canonical byte stream that any other conforming implementation can read back into the exact logical `Bundle` defined in the Nitpicking Core Library (`core`) Behavioral Specification, while failing fast on unsupported format versions and malformed files.


## 2. Scope

### In Scope

- The canonical version `1` binary representation of a complete single-workspace `Bundle` from the Nitpicking Core Library (`core`) Behavioral Specification.
- File framing, version identification, deterministic encoding rules, and the normative grammar defining valid versus invalid version `1` bundle byte streams.
- Lossless mapping between version `1` bundle bytes and logical `Bundle` data, together with opaque format-level rejection categories (`unsupported_version` and `invalid_bundle`).

### Out of Scope

- Encoder and decoder implementations, programming-language APIs, function signatures, error representations, concurrency models, and memory-allocation strategies.
- Partial, incremental, diff, or delta bundles — a version `1` bundle always represents a complete single-workspace Nitpicking database.
- Transport, filesystem, storage, and streaming I/O layers, including any I/O, read, or write failures they encounter.
- Outer compression, filename conventions, extensions, filesystem paths, media-type registration, checksums, signatures, and encryption.
- Domain syntax validation and Causal Tree structural or merge integrity checks, which remain owned by `core`.
- Plain current-state JSON `export` and `import` formats, external issue-tracker importers, and legacy database migration formats.


## 3. Assumptions

- Producers and consumers map version `1` bundles to and from the logical `Bundle` and `Operation` data model defined in the Nitpicking Core Library (`core`) Behavioral Specification (`specs/core/SPEC.md`, Version `0.1.0`, dated `2026-12-02`).
- Bundles are exchanged in non-adversarial workflows; consumers rely on standard CBOR decoders to reject syntactically invalid CBOR and on `core` (`RestoreBundle`, `MergeBundle`, or `CombineBundles`) to enforce domain syntax, workspace prefix matching, and Causal Tree integrity after decoding.
- Callers that read or write bundles over files, pipes, sockets, or compressed streams handle streaming and transport I/O errors in their own I/O layer independently of this file format.
- Callers requiring outer compression, tamper detection, authenticity, or confidentiality wrap the opaque bundle byte stream externally.


## 4. Constraints

- **Technology Neutrality:** No requirement in this specification mandates a programming language, runtime, CBOR library, schema compiler, or third-party package.
- **Full-Database Representation:** Every version `1` bundle represents a complete single-prefix Nitpicking database; partial diff or delta encodings are excluded from this format.
- **Opaque Binary File Representation:** Version `1` bundles are binary CBOR Sequences (RFC 8742) carrying a mandatory NUL (`0x00`) byte inside the fixed header magic so binary-versus-text heuristics, such as those used by git, classify even a zero-operation bundle as opaque binary data. Outside the format codec, the file is treated as an opaque binary blob whose rejection outcomes do not leak internal container or parser formats.
- **No String Map Keys:** Every CBOR map in version `1` uses compact unsigned integer keys exclusively; string map keys are prohibited on the wire.
- **Strict Deterministic Wire Encoding:** Version `1` files conform to RFC 8949 Section 4.2 Core Deterministic Encoding and strictly ascending 4-tuple operation-stamp order so every valid operation set has a single unambiguous byte representation.
- **Boundary Contract with `core`:** All logical `Bundle` fields, operation types, enumeration members, whole-millisecond UTC timestamp semantics, and 4-tuple operation-stamp comparison rules align losslessly with the Nitpicking Core Library (`core`) Behavioral Specification (`specs/core/SPEC.md`, Version `0.1.0`, dated `2026-12-02`).


## 5. Conventions and Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 (RFC 2119 and RFC 8174) when, and only when, they appear in all capitals, as shown here.

Within this document, the Purpose section, sections whose headings are marked "(Non-normative)", and passages labeled "Note", "Rationale", or "Example" are non-normative: they explain the requirements and impose no obligations. All other content of this document is normative.

### Conformance Boundary

This specification establishes the conformance floor, not the ceiling. A conformant implementation satisfies every applicable normative requirement in this document for every version `1` bundle it writes or reads. An implementation is permitted to expose any host-language interface — buffered byte slices, streaming readers and writers, header-only inspection helpers, or language-idiomatic types and error wrappers — so long as no addition alters the version `1` wire byte layout, relaxes any rejection rule, weakens a required guarantee, or violates a stated constraint.

Every CBOR map defined in version `1` of this specification is **closed**: unknown map keys, missing map keys, and non-integer map keys are invalid.

### Requirement Identifiers

Every normative requirement carries a unique, stable, category-prefixed identifier of the form `NPB1-<CATEGORY>-<NNN>` (for example, `NPB1-FRAME-001` or `NPB1-OP-003`). Identifiers remain stable across reorganizations and are never reused.


## 6. Format Overview (Non-normative)

A version `1` Nitpicking bundle is a CBOR Sequence (RFC 8742) consisting of one tagged header item followed by `operation_count` untagged operation items in strictly ascending 4-tuple operation-stamp order. The item-shape notation below uses Concise Data Definition Language (CDDL, RFC 8610), where `#6.55799(...)` denotes CBOR Major Type 6 tag `55799` wrapping the enclosed item and `h'...'` denotes a hexadecimal byte string:

| Sequence Position | CBOR Item (CDDL) | Summary |
| --- | --- | --- |
| Item `0` | `#6.55799({0..3})` | Self-described CBOR tag `55799` wrapping the closed header map: magic `h'4E504200'` (`"NPB\0"`), `bundle_version` (`1`), `prefix`, and `operation_count`. |
| Items `1..N` | `{0..8}` | Closed operation map carrying envelope fields (`op_id`, `causal_parent`, `replica_id`, `hlc`, `wall_time_ms`, `author`, `ticket_id`, `op_type`) and a closed integer-keyed `payload` map selected by `op_type`. |

**Example:** An empty version `1` bundle for prefix `"PRJ"` (`operation_count: 0`) is the exact 19-byte sequence:

```text
D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00
```

Breakdown: `D9 D9 F7` (tag `55799`), `A4` (4-pair definite map), `00` (key `0`), `44 4E 50 42 00` (4-byte CBOR byte string `"NPB\0"`), `01` (key `1`), `01` (`bundle_version = 1`), `02` (key `2`), `63 50 52 4A` (`"PRJ"`), `03` (key `3`), `00` (`operation_count = 0`).


## 7. Wire Format Specification

### 7.1 Container Framing and Deterministic CBOR Profile

**NPB1-FRAME-001:** Every version `1` bundle MUST be a non-empty CBOR Sequence conforming to RFC 8742 consisting of exactly `1 + operation_count` top-level CBOR data items: one header item (Item `0`, per `NPB1-HDR-001`–`003`) immediately followed by `operation_count` operation items (Items `1` through `operation_count`, per `NPB1-OP-001`–`004`), with zero padding, zero trailer items, and zero trailing bytes after the final operation item. Any empty byte stream, any version `1` stream terminating before `operation_count` operation items have been completely decoded, or any byte remaining after Item `operation_count` MUST be rejected as `invalid_bundle`.

**NPB1-FRAME-002:** Every top-level CBOR data item and every nested CBOR value in a version `1` bundle MUST conform to **Core Deterministic Encoding** as defined in RFC 8949 Section 4.2. Specifically, every version `1` bundle MUST satisfy all of the following rules, and readers MUST reject any violation as `invalid_bundle`:

1.  **Preferred Shortest Encoding:** Every integer, container or string length prefix, and CBOR tag number MUST use its shortest valid CBOR argument representation (values `0`–`23` inline in the initial byte; `24`–`255` in 1 byte; `256`–`65535` in 2 bytes; `65536`–`4294967295` in 4 bytes; `4294967296`–`9007199254740991` in 8 bytes).
2.  **Definite Lengths Only:** Indefinite-length byte strings, text strings, arrays, and maps (additional information `31` and break stop codes `0xFF`) MUST NOT appear anywhere in a version `1` bundle.
3.  **Canonical Map-Key Ordering and Uniqueness:** Within every CBOR map, keys MUST appear in strictly ascending bytewise lexicographic order of their deterministic CBOR-encoded bytes (which, for the unsigned integer keys `0`–`8` used in version `1`, is strictly ascending integer order `0, 1, 2, ...`). Duplicate map keys MUST NOT appear.

**NPB1-FRAME-003:** Within a version `1` bundle, floating-point numbers, booleans (`0xF4`, `0xF5`), `undefined` (`0xF7`), unassigned simple values, negative integers (Major Type 1), and CBOR tags other than outer tag `55799` on Item `0` MUST NOT appear anywhere. CBOR `null` (`0xF6`) MUST appear only in positions explicitly typed as nullable (CBOR text string or `null`, written `tstr / null` in CDDL, per `NPB1-OP-001` and `NPB1-OP-004`). Byte strings (`bstr`, Major Type 2) MUST appear only as Item `0` key `0` (format magic, `NPB1-HDR-001`). Readers MUST reject any violation as `invalid_bundle`.

**NPB1-FRAME-004:** Every unsigned integer value in a version `1` bundle — including `bundle_version`, `operation_count`, `hlc.physical_ms`, `hlc.logical_counter`, and `wall_time_ms`, as well as all integer map keys and enumeration codes within their narrower schema ranges (`NPB1-OP-004`) — MUST be encoded as CBOR Major Type 0 (unsigned integer) within the inclusive closed range `0` through `9007199254740991` (`2^53 - 1`). Any negative integer or any integer strictly greater than `9007199254740991` is invalid (rejected by writers on encode and rejected as `invalid_bundle` by readers).

**Rationale:** Capping wire integers at `2^53 - 1` guarantees exact native representation across signed 64-bit integer stacks, unsigned 64-bit integer stacks, and IEEE-754 double-precision numeric environments without overflow or arbitrary-precision emulation, while covering over 285,000 years of millisecond timestamps.

**NPB1-FRAME-005:** Every CBOR text string (`tstr`, Major Type 3) in a version `1` bundle MUST be a well-formed UTF-8 byte sequence conforming to RFC 3629 and MUST contain exclusively Unicode scalar values belonging to the **Unicode Assignables** subset defined in RFC 9839 (rejecting surrogates, permanent noncharacters, `U+007F` DEL, C1 controls `U+0080`–`U+009F`, and C0 controls `U+0000`–`U+001F` other than horizontal tab `U+0009`, line feed `U+000A`, and carriage return `U+000D`). Writers and readers MUST enforce this rule (readers rejecting violations as `invalid_bundle`) and MUST preserve valid UTF-8 byte sequences verbatim without Unicode normalization, whitespace trimming, or case folding.

**Note:** Enforcing RFC 9839 Unicode Assignables rather than a versioned Unicode character database keeps file validity independent of host-runtime Unicode version updates while remaining consistent with `CORE-TYPE-001` and `CORE-TYPE-002` in the Nitpicking Core Library (`core`) Behavioral Specification.

**NPB1-FRAME-006:** Every CBOR map in a version `1` bundle MUST use unsigned integer keys exclusively and MUST contain its exact closed key set defined in `NPB1-HDR-003`, `NPB1-OP-001`, and `NPB1-OP-004` — zero missing keys and zero extra keys. Every nullable field (`causal_parent` on `ticket_create`, `parent` on `ticket_create`, and `value` on `field_update` when `field` is `parent`) MUST be encoded explicitly with its integer key mapped to CBOR `null` (`0xF6`) rather than omitted.

### 7.2 Bundle Header and Version Detection (Item 0)

**NPB1-HDR-001:** Every version `1` bundle MUST begin at byte `0` with the following deterministic header prefix for Item `0`:

1.  CBOR tag `55799` (Self-Described CBOR, RFC 8949 Section 3.4.6), deterministically encoded as the 3-byte sequence `0xD9 0xD9 0xF7`.
2.  A deterministic definite-length CBOR map header (Major Type 5, preferred shortest length encoding) declaring at least `2` key-value entries.
3.  First map entry: key `0` (`0x00`) mapped to the deterministic 4-byte CBOR byte string (`bstr`, Major Type 2) `h'4E504200'` (ASCII `"NPB"` followed by NUL `0x00`, encoded as `0x44 0x4E 0x50 0x42 0x00`).
4.  Second map entry: key `1` (`0x01`) mapped to `bundle_version`, a deterministic CBOR Major Type 0 unsigned integer in `0..9007199254740991`.

**Rationale:** Combining RFC 8949 tag `55799` with the 4-byte magic `"NPB\0"` lets generic inspection tools recognize CBOR, lets readers distinguish Nitpicking bundles from unrelated CBOR payloads, and guarantees a NUL (`0x00`) byte within the first 10 bytes so binary-versus-text heuristics, such as those used by git, classify even a zero-operation bundle as opaque binary data. Furthermore, because `0x00` and `0x01` are the two smallest possible leading bytes of any CBOR data item, keys `0` and `1` always appear first and second in any Core Deterministic CBOR map that contains them.

**NPB1-HDR-002:** A version `1` reader MUST inspect the beginning of the byte stream in the following deterministic precedence order before reading the remainder of Item `0` or any subsequent bytes:

1.  Verify the exact deterministic header prefix defined in `NPB1-HDR-001` (non-empty stream, deterministic tag `55799`, deterministic definite-length map header with at least `2` entries, first key `0` equal to the 4-byte magic `"NPB\0"` — written `h'4E504200'` in CDDL — and second key `1` holding a deterministic Major Type 0 unsigned integer in `0..9007199254740991`). Any failure MUST be rejected as `invalid_bundle`.
2.  Check `bundle_version` (key `1`). If `bundle_version` is not equal to `1`, the reader MUST fail immediately with `unsupported_version` without parsing the remaining entries of Item `0` or reading any subsequent bytes of the stream.
3.  When `bundle_version` equals `1`, enforce the complete closed version `1` header map (`NPB1-HDR-003`), deterministic CBOR rules (`NPB1-FRAME-002`), version `1` type restrictions (`NPB1-FRAME-003`), and RFC 3629 / RFC 9839 text rules (`NPB1-FRAME-005`). Any failure MUST be rejected as `invalid_bundle`.

**Rationale:** Stopping immediately at key `1` when `bundle_version != 1` allows a future version (for example, a version `2` header followed by a different body framing or encoding) to be cleanly reported as `unsupported_version` by version `1` readers without forcing version `1` readers to parse future header extensions or unrelated CBOR types.

**NPB1-HDR-003:** For `bundle_version` equal to `1`, Item `0` MUST be CBOR tag `55799` wrapping a deterministic 4-entry closed CBOR map (`0xA4`) with exact key set `{0, 1, 2, 3}` in ascending order (types below use CDDL notation from RFC 8610: `bstr` = CBOR byte string, `tstr` = CBOR text string, `uint` = CBOR unsigned integer, `h'...'` = hexadecimal bytes):

| Map Key | Logical Field | CBOR Type and Wire Constraints |
| --- | --- | --- |
| `0` | Format magic | `bstr`, exact 4 bytes `h'4E504200'` (`"NPB\0"`). |
| `1` | `bundle_version` | `uint`, exact value `1` (`0x01`). |
| `2` | `prefix` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `3` | `operation_count` | `uint`, in `0..9007199254740991`; MUST equal the exact number of operation items following Item `0`. |

### 7.3 Operation Envelope, Timestamps, Ordering, and Payloads (Items 1..N)

**NPB1-OP-001:** Each operation item in a version `1` bundle (Items `1` through `operation_count`) MUST be an untagged deterministic 9-entry closed CBOR map (`0xA9`) with exact key set `{0, 1, 2, 3, 4, 5, 6, 7, 8}` in ascending order (types below use CDDL notation from RFC 8610: `tstr` = CBOR text string, `uint` = CBOR unsigned integer):

| Map Key | Logical Field | CBOR Type and Wire Constraints |
| --- | --- | --- |
| `0` | `op_id` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `1` | `causal_parent` | `null` (`0xF6`) if and only if key `7` (`op_type`) is `0` (`ticket_create`); `tstr` satisfying `NPB1-FRAME-005` if and only if key `7` (`op_type`) is `1`–`8`. |
| `2` | `replica_id` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `3` | `hlc` | 2-element definite-length CBOR array (`0x82`) `[physical_ms, logical_counter]`, where both elements are `uint` in `0..9007199254740991`. |
| `4` | `wall_time_ms` | `uint` in `0..9007199254740991`, encoding logical `Operation.wall_time` as whole UTC milliseconds elapsed since `1970-01-01T00:00:00Z` per `NPB1-OP-002` (matching `CORE-TYPE-014` in the Nitpicking Core Library (`core`) Behavioral Specification). |
| `5` | `author` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `6` | `ticket_id` | `tstr`, satisfying `NPB1-FRAME-005`. |
| `7` | `op_type` | `uint` in `0..8` per `NPB1-OP-004`. |
| `8` | `payload` | Untagged deterministic closed CBOR map matching the exact schema for `op_type` per `NPB1-OP-004`. |

**NPB1-OP-002:** Operation envelope key `4` (`wall_time_ms`) MUST represent a non-negative whole number of UTC milliseconds elapsed since `1970-01-01T00:00:00Z` within `0..9007199254740991`. When encoding a logical `Operation.wall_time` represented with sub-millisecond precision, writers MUST first reject any instant strictly prior to `1970-01-01T00:00:00Z`, and MUST then floor (truncate toward `1970-01-01T00:00:00Z`) every non-negative instant to whole milliseconds before checking the `9007199254740991` upper bound.

**NPB1-OP-003:** Operations in a version `1` bundle (Items `1` through `operation_count`) MUST appear in **strictly ascending** order of their 4-tuple operation stamp `(hlc.physical_ms, hlc.logical_counter, replica_id, op_id)`, compared lexicographically using integer order on `physical_ms` and `logical_counter` and unsigned UTF-8 byte order on `replica_id` and `op_id` (matching `CORE-CRDT-004` in the Nitpicking Core Library (`core`) Behavioral Specification):

- Writers MUST order the bundle's operations into strictly ascending 4-tuple stamp order before emitting Item `1`, and MUST reject any input containing two operations with an identical 4-tuple stamp rather than emitting a duplicate stamp.
- Readers MUST verify that every operation after Item `1` has a 4-tuple stamp strictly greater than the immediately preceding operation's 4-tuple stamp, rejecting any out-of-order or equal pair as `invalid_bundle`.

**Note:** Because two distinct operations carrying the same `op_id` can still have differing `(hlc, replica_id)` stamps, strictly ascending 4-tuple order catches identical-stamp duplicates at the file format layer while leaving conflicting same-`op_id` detection across distinct stamps to `core` (`CORE-CRDT-007` and `CORE-CRDT-008`).

**NPB1-OP-004:** Operation type codes, enumeration codes, and closed integer-keyed payload maps (key `8` of each operation map) in a version `1` bundle MUST follow the exact mappings below (types use CDDL notation from RFC 8610: `tstr` = CBOR text string, `uint` = CBOR unsigned integer, `tstr / null` = CBOR text string or `null`). Any unknown code, non-canonical logical enumeration name on encode, wrong CBOR value type, missing key, or extra key is invalid (rejected by writers on encode and rejected as `invalid_bundle` by readers).

#### Enumeration Codes

| Logical Enumeration | Integer Code Mappings |
| --- | --- |
| `op_type` | `0` = `ticket_create`, `1` = `field_update`, `2` = `state_set`, `3` = `ticket_delete`, `4` = `label_set`, `5` = `label_remove`, `6` = `rel_add`, `7` = `rel_remove`, `8` = `comment_add` |
| `priority` | `0` = `P0`, `1` = `P1`, `2` = `P2`, `3` = `P3`, `4` = `P4` |
| `state` | `0` = `open`, `1` = `deferred`, `2` = `closed` |
| `field` | `0` = `title`, `1` = `description`, `2` = `acceptance_criteria`, `3` = `priority`, `4` = `parent` |
| `rel_type` | `0` = `blocked_by`, `1` = `related_to` |

#### Closed Payload Maps by `op_type`

| `op_type` Code | Logical `op_type` | Required Closed Payload Map (`key: logical field (CBOR type and constraints)`) |
| --- | --- | --- |
| `0` | `ticket_create` | `{0: title (tstr), 1: description (tstr), 2: acceptance_criteria (tstr), 3: priority (uint 0..4), 4: state (uint 0..1), 5: parent (tstr / null)}` |
| `1` | `field_update` | `{0: field (uint 0..4), 1: value}` where `value` MUST be `tstr` when `field` is `0`, `1`, or `2`; `uint` in `0..4` when `field` is `3`; and `tstr / null` when `field` is `4` |
| `2` | `state_set` | `{0: state (uint 0..2)}` |
| `3` | `ticket_delete` | `{0: observed_leaf_ops (non-empty definite-length array of tstr)}` |
| `4` | `label_set` | `{0: key (tstr), 1: value (tstr)}` |
| `5` | `label_remove` | `{0: key (tstr)}` |
| `6` | `rel_add` | `{0: rel_type (uint 0..1), 1: target_id (tstr)}` |
| `7` | `rel_remove` | `{0: rel_type (uint 0..1), 1: target_id (tstr)}` |
| `8` | `comment_add` | `{0: comment_id (tstr), 1: body (tstr)}` |

**Note:** In `ticket_create`, `state` code `2` (`closed`) is prohibited by the version `1` schema (`0..1`), matching `CORE-CRDT-002` in the Nitpicking Core Library (`core`) Behavioral Specification. In `field_update`, clearing `description` or `acceptance_criteria` encodes `""` (`tstr` of length `0`, `0x60`), whereas clearing `parent` encodes explicit CBOR `null` (`0xF6`).

### 7.4 Normative CDDL Grammar

**NPB1-CDDL-001:** Every version `1` bundle MUST conform to the following CDDL grammar (RFC 8610), interpreted as a top-level CBOR Sequence per RFC 8742 Section 4.1, in addition to the deterministic-encoding, RFC 9839 text, `operation_count`, and strictly ascending 4-tuple stamp-ordering rules defined in `NPB1-FRAME-001`–`006`, `NPB1-HDR-001`–`003`, and `NPB1-OP-001`–`004`:

```cddl
; Top-level CBOR Sequence (RFC 8742 Section 4.1): items appear
; consecutively on the wire with no enclosing CBOR array header.
bundle-v1 = [ header-v1, *operation ]

safe-uint = 0..9007199254740991 ; 0 .. 2^53 - 1
priority  = 0..4                ; 0=P0, 1=P1, 2=P2, 3=P3, 4=P4
rel-type  = 0..1                ; 0=blocked_by, 1=related_to
hlc       = [ physical_ms: safe-uint, logical_counter: safe-uint ]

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
  / op-rel-add
  / op-rel-remove
  / op-comment-add
)

op-common = (
  0: tstr,                      ; op_id
  2: tstr,                      ; replica_id
  3: hlc,                       ; [physical_ms, logical_counter]
  4: safe-uint,                 ; wall_time_ms
  5: tstr,                      ; author
  6: tstr,                      ; ticket_id
)

op-ticket-create = {
  op-common,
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
  op-common,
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
  op-common,
  1: tstr,                      ; causal_parent
  7: 2,                         ; op_type: state_set
  8: {
    0: 0..2,                    ; state (0=open, 1=deferred, 2=closed)
  },
}

op-ticket-delete = {
  op-common,
  1: tstr,                      ; causal_parent
  7: 3,                         ; op_type: ticket_delete
  8: {
    0: [+ tstr],                ; observed_leaf_ops (non-empty)
  },
}

op-label-set = {
  op-common,
  1: tstr,                      ; causal_parent
  7: 4,                         ; op_type: label_set
  8: {
    0: tstr,                    ; key
    1: tstr,                    ; value
  },
}

op-label-remove = {
  op-common,
  1: tstr,                      ; causal_parent
  7: 5,                         ; op_type: label_remove
  8: {
    0: tstr,                    ; key
  },
}

op-rel-add = {
  op-common,
  1: tstr,                      ; causal_parent
  7: 6,                         ; op_type: rel_add
  8: {
    0: rel-type,                ; rel_type (0=blocked_by, 1=related_to)
    1: tstr,                    ; target_id
  },
}

op-rel-remove = {
  op-common,
  1: tstr,                      ; causal_parent
  7: 7,                         ; op_type: rel_remove
  8: {
    0: rel-type,                ; rel_type (0=blocked_by, 1=related_to)
    1: tstr,                    ; target_id
  },
}

op-comment-add = {
  op-common,
  1: tstr,                      ; causal_parent
  7: 8,                         ; op_type: comment_add
  8: {
    0: tstr,                    ; comment_id
    1: tstr,                    ; body
  },
}
```

**Note:** In the CDDL grammar above, `op-common` groups keys `0, 2, 3, 4, 5, 6` separately from key `1` for readability; on the wire, `NPB1-FRAME-002` requires every map's keys to be serialized in strictly ascending bytewise order (`0, 1, 2, 3, 4, 5, 6, 7, 8`).


## 8. Conformance and Rejection Rules

### 8.1 Producer Conformance

**NPB1-CONF-001:** Given a logical `Bundle` (`bundle_version`, `prefix`, and `operations` matching the logical data model in the Nitpicking Core Library (`core`) Behavioral Specification), a conformant version `1` writer MUST enforce every format constraint in Section 7 and behave as follows:

1.  Check `bundle_version` first: if `bundle_version` is an unsigned integer in `0..9007199254740991` other than `1`, fail with `unsupported_version`; if negative or greater than `9007199254740991`, fail with `invalid_bundle`.
2.  Verify every version `1` format rule before emitting any output bytes, failing with `invalid_bundle` on any violation rather than emitting a non-conforming byte stream:
    - `operations` length is within `0..9007199254740991` (`NPB1-FRAME-004`).
    - Every text string satisfies RFC 3629 UTF-8 and RFC 9839 Unicode Assignables (`NPB1-FRAME-005`).
    - Every HLC component satisfies `0..9007199254740991` (`NPB1-FRAME-004`), and every `wall_time` satisfies `NPB1-OP-002` (rejecting pre-1970 instants and flooring non-negative sub-millisecond instants to whole milliseconds within `0..9007199254740991`).
    - Every `op_type`, enumeration member, `causal_parent` nullability rule, and closed payload shape satisfies `NPB1-OP-001` and `NPB1-OP-004`, with non-empty `observed_leaf_ops` on `ticket_delete`.
    - No two operations share an identical 4-tuple operation stamp (`NPB1-OP-003`).
3.  Order `operations` into strictly ascending 4-tuple stamp order (`NPB1-OP-003`) and emit the complete deterministic version `1` CBOR Sequence conforming to Section 7, preserving every text string and every `observed_leaf_ops` element order verbatim.

**Note:** Because every CBOR item conforms to RFC 8949 Section 4.2 Core Deterministic Encoding, every map has a fixed closed key set, and operations appear in strictly ascending 4-tuple stamp order, every semantically identical valid version `1` `Bundle` encodes to one exact byte sequence across all conformant writers.

### 8.2 Consumer Conformance and Rejection Categories

**NPB1-CONF-002:** When reading a candidate bundle byte stream, a conformant version `1` reader MUST fail fast and classify every format-level failure into exactly one of two opaque rejection categories (distinct from transport or streaming I/O errors outside the file format):

| Rejection Category | Triggering Conditions |
| --- | --- |
| `unsupported_version` | The byte stream starts with the valid deterministic header prefix (`NPB1-HDR-001`) carrying a safe unsigned `bundle_version` in `0..9007199254740991` other than `1` (`NPB1-HDR-002`). |
| `invalid_bundle` | Any other defect in the byte stream — including empty input, invalid CBOR syntax, non-deterministic CBOR (indefinite length, non-minimal widths, unsorted or duplicate map keys), missing or wrong tag `55799` or magic `h'4E504200'` (`"NPB\0"`), disallowed version `1` CBOR types or extra tags, negative integers or integers exceeding `2^53 - 1`, invalid RFC 3629 UTF-8 or disallowed RFC 9839 code points, missing or extra map keys, wrong value types or out-of-range enumeration codes, `causal_parent` nullability mismatched with `op_type`, empty `observed_leaf_ops`, fewer than `operation_count` operations before EOF, trailing items or trailing bytes after Item `operation_count`, or consecutive operations whose 4-tuple stamps are not strictly ascending. |

For every byte stream satisfying Section 7, a conformant version `1` reader MUST accept the stream and recover the logical `Bundle` (`bundle_version: 1`, `prefix`, and `operations` in their decoded strictly ascending 4-tuple stamp order), preserving every text string byte-for-byte, every integer, every `null` value, and every `observed_leaf_ops` list verbatim.

**Rationale:** Treating the file as opaque outside the codec ensures every stack reports the same two format-level outcomes without exposing internal container details (such as whether a failure occurred during CBOR parsing versus schema checking, or what framing a future version might use after the header).

**Note:** Format-layer validation stops at Section 7. Domain syntax rules (`Prefix`, `TicketID`, `Author`, `LabelKey`, `LabelValue`, `CommentBody`, `observed_leaf_ops` sorting/deduplication) and Causal Tree structural checks (parent existence, acyclicity, per-operation parent types, and duplicate `op_id` semantic comparison across distinct stamps) are enforced by `core` (`CORE-CRDT-007`, `CORE-CRDT-008`, and `CORE-CRDT-012`) rather than by the file format.

### 8.3 Lossless Round-Trip Equivalence

**NPB1-CONF-003:** For every logical `Bundle` _B_ satisfying the version `1` format constraints of Section 7 (with distinct 4-tuple operation stamps), encoding _B_ to a version `1` byte stream and decoding that byte stream MUST succeed and recover a logical `Bundle` equal to _B_ in `bundle_version`, `prefix`, and exact operation set (at whole-millisecond `wall_time` precision, preserving every text string byte-for-byte, every integer, every `null` value, and every `observed_leaf_ops` list verbatim, with `operations` ordered by strictly ascending 4-tuple stamp). Conversely, for every version `1` byte stream _S_ accepted by a conformant reader, encoding the decoded logical `Bundle` back to version `1` bytes MUST succeed and produce a byte stream bit-for-bit identical to _S_.

### 8.4 Version Immutability

**NPB1-CONF-004:** Format version `bundle_version: 1` is frozen to the wire layout, tag `55799`, magic `h'4E504200'` (`"NPB\0"`), closed map keys, enumeration integer codes, payload shapes, Core Deterministic CBOR profile, and stamp-ordering rules defined in Section 7. Any incompatible future bundle format MUST assign a distinct higher `bundle_version` under its own format specification; if future versions retain the Item `0` deterministic prefix of `NPB1-HDR-001` with a higher `bundle_version`, version `1` readers will recognize and reject them as `unsupported_version`.


## 9. Deliberate Omissions

- **Partial or Delta Bundles:** Diff, patch, and partial-operation bundles are intentionally excluded; version `1` bundles always serialize a complete single-workspace database.
- **Language APIs and Error Representation:** Function names, method layouts, buffered versus streaming interfaces, host-language error types, diagnostic message text, and optional diagnostic metadata (such as byte offsets or item indices) are intentionally left to implementations.
- **Transport, Storage, and Streaming I/O Errors:** Filesystem, network, and streaming I/O failure handling belongs to the calling I/O layer rather than the file format.
- **Compression, Filenames, and Media Types:** Outer compression (such as `zstd` or `gzip`), file naming conventions, extensions, and IANA media-type registration are intentionally left to calling applications.
- **Cryptographic Integrity and Confidentiality:** Checksums, hashes, digital signatures, and encryption are intentionally omitted; callers requiring integrity or confidentiality wrap the bundle bytes externally.
- **Adversarial Hardening and Resource Ceilings:** Normative memory limits, maximum bundle-size ceilings, and untrusted-input DoS mitigations are intentionally omitted; readers are assumed to operate on non-adversarial inputs using standard CBOR parsers.
- **Domain and Causal Tree Validation:** Semantic checks defined in `CORE-TYPE-003`–`013` and `CORE-CRDT-007`–`008` of the Nitpicking Core Library (`core`) Behavioral Specification are intentionally excluded from the file format and remain the responsibility of `core`.


## 10. Referenced Resources

- **Nitpicking Core Library (`core`) Behavioral Specification** — `specs/core/SPEC.md`, Version `0.1.0`, dated `2026-12-02`
- **RFC 3629** — _UTF-8, a transformation format of ISO 10646_, IETF STD 63 / RFC 3629 (November 2003), https://www.rfc-editor.org/rfc/rfc3629
- **RFC 8610** — _Concise Data Definition Language (CDDL): A Notational Convention to Express Concise Binary Object Representation (CBOR) and JSON Data Structures_, IETF RFC 8610 (June 2019), https://www.rfc-editor.org/rfc/rfc8610
- **RFC 8742** — _Concise Binary Object Representation (CBOR) Sequences_, IETF RFC 8742 (February 2020), https://www.rfc-editor.org/rfc/rfc8742
- **RFC 8949** — _Concise Binary Object Representation (CBOR)_, IETF STD 94 / RFC 8949 (December 2020), https://www.rfc-editor.org/rfc/rfc8949
- **RFC 9839** — _Unicode Character Repertoire Subsets_, IETF RFC 9839 (August 2025), https://www.rfc-editor.org/rfc/rfc9839
