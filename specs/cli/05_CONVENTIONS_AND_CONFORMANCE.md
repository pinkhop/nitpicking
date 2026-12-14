# 5. Conventions and Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" across this specification are to be interpreted as described in BCP 14 (RFC 2119 and RFC 8174) when, and only when, they appear in all capitals, as shown here.

Across this specification, the Purpose chapter, chapters and sections whose headings are marked "(Non-normative)", and passages labeled "Note", "Rationale", or "Example" are non-normative: they explain the requirements and impose no obligations. All other content is normative.


## Conformance Boundary

This specification (comprising the index [`specs/cli/SPEC.md`](./SPEC.md) and the chapter files it lists) establishes the behavioral floor for conformance, not the ceiling. The unit of conformance is a distribution providing both `nitpicking` and `nit` operating on one shared `.np/` workspace store (`NP-MODEL-002`).

Conformance applies at different levels of strictness across surfaces:

| Surface | Conformance Bar |
| --- | --- |
| Bundle wire format (`bundle-format/v1`) | **Exact:** bundles move across independent implementations. |
| Stored ticket data, deterministic reduction, and merge convergence | **Exact:** replicas converge to identical materialized state. |
| The 45 commands and their effects on data; readiness, hierarchy, and claim rules | **Same:** every implementation performs the same operations with the same domain semantics and data effects. |
| `nit` character (JSON-only, strictly non-interactive, non-destructive trust boundary) and process exit codes (`0`–`7` in `nitpicking`, `0`–`6` in `nit`) | **Fixed:** scripts and autonomous agents rely on these boundaries and exit codes. |
| `nit` JSON payloads (success responses and error envelopes) | **Floor, not ceiling:** documented required fields and error `category` values are guaranteed; implementations may include additive fields. |
| Flag and positional argument grammar (including `--flag=value`, hidden commands or flags, help layout, `--no-<flag>` conventions, and comma-splitting habits), exact `nit` error `reason` tokens, and `nitpicking` presentation (except that displayed `TicketID` and `CommentID` values use canonical form) | **Free:** each implementation follows its own parser and presentation conventions. |

Intentional looseness on CLI surface details is a deliberate design feature of this specification, not an oversight or underspecification. Cross-implementation exactness is intentionally not a goal for either `nitpicking` or `nit`: independent implementations relate as Linux and macOS/BSD userlands (or GNU `tar` and BSD `tar`) do — someone familiar with one can navigate the other, and both perform the same operations on compatible data, while scripts and automations target one chosen implementation rather than swapping implementations interchangeably. Tighter stack-specific conventions — such as exact JSON object schemas, flag-parsing habits, human presentation layout, or fixed error `reason` taxonomies — belong in an implementation's own design document rather than in this implementation-neutral behavioral specification.

An implementation is permitted to provide additional compatible flags, helper subcommands, hidden commands or flags, presentation enhancements, authoring workflows, additive `nit` JSON fields, or durable or computed/virtual `np-*` system labels without bumping the specification or bundle-format version, so long as no addition conflicts with a normative requirement, weakens a required safety guard or guarantee, omits or alters a required documented `nit` JSON field or error `category` (`NP-NIT-005`–`006`, `NP-NIT-012`), or violates a stated constraint (such as introducing permanently excluded commands into `nit`).


## Invocation Synopsis and Availability Notation

Command synopses in the command chapters ([`25_CMD_READY.md`](./25_CMD_READY.md) through [`36_CMD_VERSION.md`](./36_CMD_VERSION.md)) use the following conventions:

- `<cli> <group> <subcommand>` or `<cli> <command>` shows literal command tokens.
- `<name>` denotes a required positional argument or required flag value; `<a|b|c>` or `<P0..P4>` denotes a required value drawn from the listed literals or range; `<filter>` denotes a label filter (`key:value` or `key:*`).
- `[<name>]` or `[token]` denotes an optional positional argument or optional flag.
- `...` denotes a repeatable flag.
- `a | b` denotes mutually exclusive argument or flag forms; `(a | b)` denotes a required mutually exclusive choice.
- `[shared-flags]` denotes the three shared flags (`--workspace`, `--prefix`, `--author`).
- `[content-input]` (on `nitpicking` authoring commands) denotes optional implementation-defined authoring input mechanisms (such as `--interactive` or `--in-editor`) offered alongside the canonical authoring flags (`NP-NITPICKING-002`–`004`).

Listed commands, subcommands, and flags define a behavioral floor rather than a closed set unless exclusivity or closure is stated explicitly (such as `nit`'s excluded command surface in `NP-NIT-011` or the exact command scope of `--claim-token` in `NP-FLAGS-007`). Every requirement inside a command entry in a command chapter applies to every executable listed in that entry's **Availability** line unless a clause names `nit` or `nitpicking` explicitly.


## Applicability of Shared Chapters

The requirements in [Help, Grammar Errors, and Discoverability](./17_HELP.md), [Shared Flags, Environment Variables, and Workspace Discovery](./18_FLAGS.md), [Exit Codes and Error Precedence](./19_EXIT_CODES.md), [Ordering](./20_ORDERING.md), and [Operational Safety](./21_OPERATIONAL_SAFETY.md) govern invocation, help, discoverability, shared flags and environment variables, workspace discovery, exit codes, error precedence, ordering, and operational safety across both `nitpicking` and `nit`.

The cross-cutting requirements in [`06_MODEL.md`](./06_MODEL.md) through [`23_NITPICKING.md`](./23_NITPICKING.md) apply alongside each command's specific validation, effect, and output rules in the command chapters ([`25_CMD_READY.md`](./25_CMD_READY.md) through [`36_CMD_VERSION.md`](./36_CMD_VERSION.md)).


## Requirement Identifiers

Every normative requirement in this specification carries a unique, stable identifier of the form `NP-<FAMILY>-<NNN>`, where `<NNN>` is a three-digit number. `<FAMILY>` is the stem of the defining chapter's filename (the part after the two-digit chapter number), with underscores written as hyphens: [`06_MODEL.md`](./06_MODEL.md) defines `NP-MODEL-001`, [`18_FLAGS.md`](./18_FLAGS.md) defines `NP-FLAGS-001`, and [`26_CMD_TICKET.md`](./26_CMD_TICKET.md) defines `NP-CMD-TICKET-001`. Each chapter defines at most one family. If a published requirement is ever split into lettered sub-requirements of the form `NP-<FAMILY>-<NNN>-A`, `NP-<FAMILY>-<NNN>-B`, and so on, citing the parent stem without a letter suffix refers collectively to all of its live lettered sub-requirements. Identifiers remain stable across reorganizations, are never reused, and when retired after publication carry only `Retired.` as a tombstone.
