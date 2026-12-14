# 15. Randomness

**NP-RANDOMNESS-001:** Every generated `claim_token` MUST NOT be reproducible or seedable, MUST be drawn from an unpredictable cryptographic randomness source carrying at least 128 bits of entropy so prior or future values cannot be predicted or recovered from observed values, and MUST be formatted as a non-empty printable non-whitespace ASCII string (`0x21`–`0x7E`).

**NP-RANDOMNESS-002:** Every generated workspace `replica_id` MUST be formatted as a non-empty printable non-whitespace ASCII string (`0x21`–`0x7E`) and MUST be generated so that two independently created workspaces do not share a `replica_id` (for example, by drawing at least 128 random bits).

**NP-RANDOMNESS-003:** Every generated 6-character Crockford's Base32 `TicketID` suffix MUST satisfy `NPB1-TYPE-003`, MUST NOT be assigned in sequence, MUST be generated so that two independent same-prefix workspaces are unlikely to collide across all $32^6$ (`1,073,741,824`) valid suffixes, and MUST differ from every `TicketID` already in the workspace (including previously deleted, tombstoned tickets, retrying automatically on collision).

**Note:** The 6-character Crockford's Base32 `TicketID` suffix space ($32^6 = 1,073,741,824$ suffixes) is designed for solo developers and small concurrent agent teams operating over modest offline-divergence windows rather than massive multi-thousand-ticket unmerged forks. Over this suffix space, birthday-paradox collision probability between two offline replicas creating $m$ and $k$ tickets is approximately $1 - e^{-mk / 32^6}$ (~0.00093% at $100 \times 100$, ~0.093% at $1,000 \times 1,000$, and ~2.30% at $5,000 \times 5,000$).

**NP-RANDOMNESS-004:** Every generated 6-character Crockford's Base32 `CommentID` suffix MUST satisfy `NPB1-TYPE-004`, MUST NOT be assigned in sequence, MUST be generated so that two independent same-prefix workspaces are unlikely to collide across all $32^6$ (`1,073,741,824`) valid suffixes, and MUST differ from every `comment_id` already on the target ticket (retrying automatically on collision).

**NP-RANDOMNESS-005:** Every CLI-generated `op_id` MUST satisfy `NPB1-MODEL-002` (non-empty printable non-whitespace ASCII), MUST NOT repeat within a workspace (including across `workspace reset` and `bundle restore`), and MUST provide cross-workspace global uniqueness without central coordination with at least 128 bits of collision resistance.

**Note:** Implementations can achieve at least 128 bits of cross-workspace collision resistance either by drawing at least 128 bits of unpredictable per-operation randomness (`NP-RANDOMNESS-001`) or by combining a 128-bit `replica_id` (`NP-RANDOMNESS-002`) with a strictly monotonic local counter or HLC `(physical_ms, logical_counter)` pair.
