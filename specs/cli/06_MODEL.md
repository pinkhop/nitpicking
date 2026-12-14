# 6. Workspace State Layers and Conformance Unit

Conceptually, a Nitpicking workspace spans four categories of state:

| Conceptual Layer | Content | Ownership |
| --- | --- | --- |
| Operation set | The durable, replicated Causal Tree of immutable `Operation` records (`NPB1-MODEL-001`–`002`). | Defined in [`specs/bundle-format/v1/SPEC.md`](../bundle-format/v1/SPEC.md). |
| Materialized tickets | The deterministic reduction of the operation set: scalar fields, state, parent, labels, relationships, comments, `created_at`, creating `author`, audit history, and tombstones (`NPB1-REDUCE-001`–`006`). | Defined in [`specs/bundle-format/v1/SPEC.md`](../bundle-format/v1/SPEC.md). |
| Computed properties | Readiness (`ready`), `reasons_not_ready`, hierarchy depth, inherited blocking, and children, computed from materialized tickets and local claims. | Defined in this specification (`NP-HIERARCHY-*`, `NP-READINESS-*`, `NP-DIAGNOSTICS-*`). |
| Local state | Permanent `prefix`, `replica_id`, Hybrid Logical Clock `(physical_ms, logical_counter)`, and active local claims (`claim_token`, `claim_author`, `claimed_at`), none of which enters bundles or merges. | Defined in this specification (`NP-CLAIMS-*`, `NP-WRITES-*`). |

**NP-MODEL-001:** Every Nitpicking workspace MUST preserve the observable boundary between durable replicated state (operations and their deterministic reduction) and workspace-local state (`prefix`, `replica_id`, Hybrid Logical Clock, and active local claims): local state MUST NOT enter bundles or merges, and computed properties MUST reflect the current materialized tickets and local claims. Internal on-disk or in-memory storage organization is implementation-defined.

**NP-MODEL-002:** A conformant distribution MUST provide both `nitpicking` and `nit` operating concurrently on one shared `.np/` workspace store. Live `.np/` storage layouts remain private to each implementation stack; workspaces move between independent implementation stacks exclusively through canonical version `1` bundles conforming to [`specs/bundle-format/v1/SPEC.md`](../bundle-format/v1/SPEC.md).
