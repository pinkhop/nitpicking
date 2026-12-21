# 35. Commands: `author`


## `author`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> author [--seed <string>] [shared-flags]`

**NP-CMD-AUTHOR-001:** `author` MUST execute without inspecting or opening any `.np/` workspace (`NP-FLAGS-001` item 3), validate any supplied `--seed <string>` against RFC 9839 Unicode Assignables (`NPB1-TYPE-001`), accepting `--seed ""` as a valid distinct seed and failing with `validation_error` otherwise, and produce a valid `Author` (`NPB1-TYPE-007`):

1.  **Seeded Mode (`--seed` Supplied):** Repeated invocations with the identical seed MUST return the identical `Author` value within the same implementation version (cross-implementation determinism is not required). Distinct seeds SHOULD produce varied valid `Author` values.
2.  **Unseeded Mode (`--seed` Omitted):** Output is intentionally non-reproducible; each invocation MUST draw from an unpredictable randomness source rather than a sequential or fixed-seed generator.
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"author": "<valid_author>"}`.
4.  **Output (`nitpicking`):** Display the generated valid author string on `stdout` (`NP-NITPICKING-008`).

**Note (Non-normative):** When generating human-readable author names from a word dictionary, prefer larger per-slot word lists over adding more word slots — expanding each slot's vocabulary improves perceived diversity and reduces visual collisions for humans more effectively than chaining additional slots drawn from small lists. For example, schemes such as `256 × 256 × 256` words or `256 × 256` words plus 3 Crockford Base32 characters yield concise, human-distinct names. It is up to each implementation whether to optimize for global uniqueness, high all-time uniqueness within a workspace, or simply minimizing collisions among concurrent sessions.
