# NetWeave Orchestration — Data Dictionary

**Document ID:** `NW-DB-DICT-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**Authoritative DDL:** [schema/schema_v001.sql](schema/schema_v001.sql) · **Type Rules:** [PHYSICAL_SCHEMA.md](PHYSICAL_SCHEMA.md)

The table below extends [PHYSICAL_SCHEMA.md](PHYSICAL_SCHEMA.md) with explicit **units, defaults, ownership, sensitivity, retention, and read/write patterns** per table (zero duplicate DDL).

| Table | Owning Module | Primary R/W Pattern | Default Values | Sensitivity | Retention Rule |
|---|---|---|---|---|---|
| `schema_migrations` | `MOD-20` | Read at boot; write on migrate | None | Low | Permanent |
| `app_settings` | `MOD-02` | Read at boot; rare write on UI edit | `policy_revision=1` | Low (non-secret JSON only) | Live (upsert) |
| `peer_trust` | `MOD-21` | Read on TLS connect; rare admin write | `max_transfer_bytes=2 GiB`, `revoked_at_utc=NULL` | **High** (public pins/token hashes only; zero plaintext secrets) | Until revoked + history cleared |
| `transfers` | `MOD-14` | Write on start/state/ACK; read on UI/boot | `collision_policy='fail'`, `acked_*=0`, `version=1` | Medium (contains relative local paths) | Active forever; terminal pruned after N days |
| `transfer_segments` | `MOD-17` | High-rate write during transfer; read on resume | `state='pending'`, `last_attempt_id=0`, `retry_count=0` | Low | Active forever; pruned with terminal transfer |
| `diagnostic_events` | `MOD-22` | Append-only bounded write; UI timeline read | None | Medium (must be secret-redacted) | Rolling age/row cap |
| `hardware_identities` | `MOD-04` | Read at boot; upsert on new adapter | `is_uncertain=0` | Medium (`mac_hint` optional) | Retain while referenced/seen |
| `network_profiles` | `MOD-02` | Read at boot; rare user edit | `is_metered=0`, `is_trusted=1` | Low | User-managed |
| `network_policies` | `MOD-02` | Read on policy load; rare user edit | `priority_rank=100`, `strict_bind=0`, `allow_fallback=1`, `allow_bulk_on_metered=0` | Low | Current active revision |
| `metric_samples` | `MOD-05` | Periodic batch rollup write; chart query read | All 6 metric avgs `NULL` | Low | Tiered rollup/pruning (`10s`→`60s`→`300s`→`3600s`) |

## Explicit Units
- `*_bytes` / `*_bytes_sum`: bytes (`INTEGER`, signed 64-bit, Go checks `<= math.MaxInt64`).
- `window_seconds`: seconds (`10`, `60`, `300`, `3600`).
- `rtt_ms_sum` / `rtt_ms_min` / `rtt_ms_max` / `jitter_ms_sum`: milliseconds (`REAL >= 0`, `NULL` = unknown).
- `counter_count`, `rtt_count`, `jitter_count`, `probe_ok_count`, `probe_fail_count`, `health_count`: valid sample counts enabling accurate weighted re-aggregation (`DB-08`).
- `*_utc`: RFC 3339 UTC timestamp string.
