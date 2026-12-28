# NetWeave Orchestration — Transaction Catalogue

**Document ID:** `NW-DB-TX-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**Locking Mode:** `modernc.org/sqlite` DSN `_txlock=immediate` + serialized single-writer `*sql.DB` (`SetMaxOpenConns(1)`). Zero unmanaged raw `BEGIN IMMEDIATE` strings.

| # | Transaction | Tables (R / W) | Atomicity Boundary & Commit Point | Guard / Idempotency | On Failure |
|---|---|---|---|---|---|
| 1 | Initial config creation | W: `app_settings` | All default keys inserted in 1 tx | `INSERT OR IGNORE` (idempotent) | Rollback; fail init if unreadable |
| 2 | Config & policy revision update | R/W: `app_settings`, `network_policies` | Validate expected `policy_revision`, bump rev, replace policies | Optimistic check (`WHERE policy_revision=?`) | Rollback; keep prior snapshot |
| 3 | Network profile registration | R/W: `hardware_identities`, `network_profiles` | Upsert hardware hint + profile together | `ON CONFLICT(host_key)` / PK upsert | Rollback; retry transient busy |
| 4 | Batched metric persistence | W: `metric_samples` | Single short batch tx (lossy queue) | `UNIQUE(hw_id, bucket, window)` upsert | Drop batch on saturation/error; log counter |
| 5 | Peer enrollment / revocation | R/W: `peer_trust` | Insert or set `revoked_at_utc` | Idempotent if already revoked | Rollback; fail closed on auth |
| 6 | Transfer session creation | R: `peer_trust`; W: `transfers` | Verify peer active & within quota, insert `PENDING` | PK `(transfer_id, role)` | Rollback; reject transfer |
| 7 | Initial segment plan creation | R/W: `transfers`, `transfer_segments` | Insert all contiguous descriptors + update `segment_count` | Go verifies contiguous `[0, size)` before tx | Rollback; no orphan segments |
| 8 | Attempt state recording | W: `transfer_segments` | Update `last_attempt_id`, `retry_count`, `last_error_code` | Only if `state IN ('pending','failed')` | Non-fatal if superseded |
| 9 | **Verified segment completion** | R/W: `transfer_segments`, `transfers` | Mark segment `durable_complete`/`acked` **and** increment `acked_segment_count`/`acked_bytes` **only if not already durable** | Check `expected_sha256`; no double-count on duplicate/late ACK (`MC-04`) | Rollback; **withhold ACK** |
| 10 | Transfer progress reconciliation | R/W: `transfer_segments`, `transfers` | Recompute aggregates from segment rows | Exact sum matches DB state | Rollback |
| 11 | Transfer completion | R/W: `transfers` | Require `acked_segment_count=segment_count` + `VERIFYING→COMPLETED` + `durable_complete_at` | `WHERE state='VERIFYING' AND version=?` | Rollback; keep temp staged |
| 12 | Transfer cancellation | R/W: `transfers`, `transfer_segments` | Conditional transition to `CANCELLED` | No-op if already terminal | Rollback |
| 13 | Restart reconciliation | R/W: `transfers`, `transfer_segments` | Demote unverified/missing temp segments to `pending`; set `INTERRUPTED`/`PAUSED` | Never promotes unverified to `COMPLETED` | Rollback; safe retry |
| 14 | Retention & cleanup | R/W: `metric_samples`, `diagnostic_events`, terminal `transfers` | Bounded batch delete (never touches active/paused/interrupted transfers!) | Small chunk size avoids blocking writers | Log warning; resume next tick |
