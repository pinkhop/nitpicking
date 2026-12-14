# 36. Commands: `version`


## `version`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> version [shared-flags]`

**NP-CMD-VERSION-001:** `version` MUST execute without inspecting or opening any `.np/` workspace (`NP-FLAGS-001` item 3) and report:

- **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum:
    - `version`: Semantic Versioning 2.0.0 string identifying the `nit` CLI version,
    - `spec_version`: Semantic Versioning 2.0.0 string identifying the specification edition version from the edition metadata in [`SPEC.md`](./SPEC.md) (`NP-FLAGS-010`),
    - `bundle_versions`: sorted ascending array of supported integer bundle format versions, including `1` (`NP-FLAGS-010`),
    - `os`: non-empty string identifying the target operating system,
    - `arch`: non-empty string identifying the target processor architecture.
    Implementations MAY include additional non-conflicting build metadata fields (such as `commit` or `build_time`).
- **Output (`nitpicking`):** Display the `nitpicking` CLI version, the supported specification version (`NP-FLAGS-010`), the supported bundle format versions (`NP-FLAGS-010`), and the target operating system and processor architecture (optionally including build metadata) (`NP-NITPICKING-008`).
