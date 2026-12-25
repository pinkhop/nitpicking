# Agents Guide: Nitpicking Specifications (`specs/`)

This guide provides a compact navigation map for AI coding agents working with the Nitpicking specifications: the `bundle-format/v1` specification (`1.0.0`, Approved) and the chaptered CLI specification (`1.2.0`, Approved).


## Directory Layout

```text
specs/
├── README.md                  # Human-facing table of contents and nitpicking vs. nit positioning
├── AGENTS.md                  # This agent navigation map
├── cli/                       # CLI specification, one chapter per file
│   ├── SPEC.md                # Edition metadata and chapter index
│   └── NN_STEM.md             # Chapters 01..39, including 12 command chapters (45 leaf commands)
├── EXAMPLES.md                # Reading guide for CLI example scenarios
├── examples/                  # Normative (non-comprehensive) CLI example scenarios (01..10)
└── bundle-format/
    ├── README.md              # Bundle format version index
    ├── CRDT-GUIDE.md          # Non-normative Causal Tree CRDT guide
    ├── crdt-guide/            # Pikchr sources and rendered light/dark SVGs
    └── v1/
        ├── SPEC.md            # Operation model, canonical forms, validity, reduction, v1 wire format
        ├── EXAMPLES.md        # Reading guide for bundle-format/v1 examples
        └── examples/          # Normative (non-comprehensive) v1 format/model examples (01..05)
```


## Reading Order by Task

- **Implementing or modifying the `bundle-format/v1` codec or CRDT reduction:** Read [`bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md) and [`bundle-format/v1/EXAMPLES.md`](./bundle-format/v1/EXAMPLES.md) (plus [`bundle-format/CRDT-GUIDE.md`](./bundle-format/CRDT-GUIDE.md) for conceptual background). `bundle-format/v1` has zero dependencies on the CLI specification under `cli/`.
- **Implementing shared domain logic (readiness, hierarchy, claims, HLC advancement, diagnostics, merge reports):** Read chapters 1–21 and 24 of the CLI specification ([`cli/SPEC.md`](./cli/SPEC.md)) and [`bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md) Sections 7–10.
- **Implementing `nit` (JSON CLI):** Read chapters 17–21 of the CLI specification ([`cli/SPEC.md`](./cli/SPEC.md)) and chapter 22 ([`cli/22_NIT.md`](./cli/22_NIT.md)), then the `nit`-available entries (`Availability: nitpicking, nit` — 35 commands) in the command chapters ([`cli/25_CMD_READY.md`](./cli/25_CMD_READY.md) through [`cli/36_CMD_VERSION.md`](./cli/36_CMD_VERSION.md)).
- **Implementing `nitpicking` (human CLI):** Read chapters 17–21 of the CLI specification ([`cli/SPEC.md`](./cli/SPEC.md)) and chapter 23 ([`cli/23_NITPICKING.md`](./cli/23_NITPICKING.md)), then all 45 command entries in the command chapters ([`cli/25_CMD_READY.md`](./cli/25_CMD_READY.md) through [`cli/36_CMD_VERSION.md`](./cli/36_CMD_VERSION.md)).
- **Writing handcrafted tests from examples:** Read [`EXAMPLES.md`](./EXAMPLES.md) and the relevant [`examples/*.yaml`](./examples/) file (or [`bundle-format/v1/EXAMPLES.md`](./bundle-format/v1/EXAMPLES.md) for bundle scenarios). Interpret each example as an illustration of behavioral facts to apply in your implementation's own terms; never feed example YAML files into a generic automated test harness or code generator.


## Requirement Identifier Prefixes

- **`NPB1-*`** ([`bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md)): `NPB1-TYPE-*` (canonical forms), `NPB1-MODEL-*` (logical `Bundle`/`Operation` and 4-tuple stamp order), `NPB1-VALID-*` (structural and domain validity), `NPB1-REDUCE-*` (deterministic reduction and convergence), `NPB1-FRAME-*`, `NPB1-HDR-*`, `NPB1-OP-*`, `NPB1-CDDL-*`, `NPB1-CONF-*`.
- **`NP-*`** ([`cli/SPEC.md`](./cli/SPEC.md)): each family is named for the chapter file that defines it, with underscores written as hyphens (`cli/06_MODEL.md` defines `NP-MODEL-*`).
    - **Shared Chapters:** `NP-MODEL-*`, `NP-TYPES-*` (lenient CLI parsing), `NP-HIERARCHY-*`, `NP-READINESS-*`, `NP-CLAIMS-*`, `NP-WRITES-*`, `NP-MERGE-*`, `NP-DIAGNOSTICS-*`, `NP-ERRORS-*`, `NP-RANDOMNESS-*`, `NP-CONCURRENCY-*`, `NP-HELP-*`, `NP-FLAGS-*`, `NP-EXIT-CODES-*`, `NP-ORDERING-*`, `NP-OPERATIONAL-SAFETY-*`, `NP-NIT-*` (`nit`-specific rules), `NP-NITPICKING-*` (`nitpicking`-specific rules).
    - **Command Chapters:** `NP-CMD-READY-*`, `NP-CMD-TICKET-*`, `NP-CMD-STATE-*`, `NP-CMD-CLAIM-*`, `NP-CMD-QUERY-*`, `NP-CMD-REL-*`, `NP-CMD-LABEL-*`, `NP-CMD-COMMENT-*`, `NP-CMD-WORKSPACE-*`, `NP-CMD-BUNDLE-*`, `NP-CMD-AUTHOR-*`, `NP-CMD-VERSION-*`.


## Contract Boundaries

- **Chaptered CLI Specification:** The CLI specification is one specification split into one chapter per file under `cli/`. [`cli/SPEC.md`](./cli/SPEC.md) holds the canonical edition metadata and the chapter index; the Scope, Assumptions, Constraints, Conventions and Conformance, and Deliberate Omissions chapters apply to every chapter; and chapter 39 ([`cli/39_REFERENCED_RESOURCES.md`](./cli/39_REFERENCED_RESOURCES.md)) is the single `Referenced Resources` list for all chapters.
- **Conformance Bar:** Cross-implementation exactness is required for `bundle-format/v1` wire encoding, stored ticket data, deterministic reduction, and merge convergence. The CLI specification sets a floor rather than a ceiling: both CLIs share the 45-command semantics and fixed exit codes (`0`–`7` in `nitpicking`, with exit `7` for `already_exists` on `workspace init`; `0`–`6` in `nit`), `nit` guarantees its JSON-only, strictly non-interactive, non-destructive contract with required documented fields and fixed error `category` values (while permitting additive fields and implementation-chosen error `reason` tokens), and CLI surface conventions (argument-parsing habits, exact `reason` tokens, and `nitpicking` presentation — layout, styling, display order, timestamp format including relative time, and optional destructive confirmations) are intentionally left flexible, except that `nitpicking` displays canonical `TicketID` and `CommentID` values whenever shown.
- **One-Way Dependency:** The CLI specification chapters under `cli/` reference `bundle-format/v1/SPEC.md`, never the reverse.
- **Normative vs. Non-Normative:** Across the CLI specification (governed by `cli/05_CONVENTIONS_AND_CONFORMANCE.md`) and within `bundle-format/v1/SPEC.md`, only the Purpose chapter or section, chapters or sections marked `(Non-normative)`, and passages labeled `Note`, `Rationale`, or `Example` are non-normative; all other content is normative.
- **Example Catalogs:** Both [`EXAMPLES.md`](./EXAMPLES.md) and [`bundle-format/v1/EXAMPLES.md`](./bundle-format/v1/EXAMPLES.md) are **normative but not comprehensive**. Published examples illustrate behavioral facts that implementors interpret and apply in their own implementation's terms — never literal test-harness assertions — and passing every example does not establish full conformance.
