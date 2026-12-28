# NetWeave Orchestration — Physical Schema Notes & Data Dictionary

**Document ID:** `NW-DB-PHY-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**SQL Source:** [schema/schema_v001.sql](schema/schema_v001.sql) (`STRICT` tables, SQLite `>= 3.37`).

---

## 1. Consistent Type Conventions

| Concept | SQLite Type | Go Type | Rule / Limit |
|---|---|---|---|
| Opaque IDs | `TEXT` | `string` | Non-empty bounded length (`<= 64` or `128`) |
| UTC timestamps | `TEXT` | `string` / `time.Time` | RFC 3339 UTC (`YYYY-MM-DDTHH:MM:SSZ` or fractional) |
| Byte counts / offsets / lengths | `INTEGER` | `int64` | Signed 64-bit max `9.22 EiB`; Go checks `uint64 <= math.MaxInt64` before insert |
| Rates / RTT / jitter / loss | `REAL` (nullable) | `*float64` | `NULL` = unavailable/unknown (**never** `0`!) |
| Booleans | `INTEGER` | `bool` | `CHECK (col IN (0, 1))` |
| SHA-256 digests | `TEXT` | `string` | Exact 64 lowercase hex chars (`CHECK length=64`) |
| Status enums | `TEXT` | `domain.*` | Closed `CHECK (col IN (...))` |

*Invariants enforced in Go repositories (not pure SQL):* exact contiguous `[0, total_size_bytes)` non-overlapping segment offsets, exact lowercase hex format for SHA-256, `uint64 → int64` overflow checks, symlink/reparse-point safety on `source_or_target_rel`/`staged_temp_rel`, and secret-free JSON payloads.

## 2. Concise Data Dictionary (Exact Match to `schema_v001.sql`)

| Table | Column | SQLite | Go | Null? | Constraint / Unit / Sensitivity / Notes |
|---|---|---|---|---|---|
| `schema_migrations` | `version`, `role`, `name`, `checksum_sha256`, `applied_at_utc` | `INT`, `TEXT`×4 | `int64`, `string`×4 | No | PK `version>=1`, `role IN ('core','desktop')`, UK `name`, 64-hex SHA-256 |
| `app_settings` | `setting_key`, `value_json`, `policy_revision`, `updated_at_utc` | `TEXT`×2, `INT`, `TEXT` | `string`×2, `uint64`, `time.Time` | No | PK key, `json_valid`, rev `>=1`, non-secret prefs only |
| `peer_trust` | `peer_id`, `display_name`, `role`, `auth_method`, `credential_ref`, `max_transfer_bytes`, `allowed_root_rel`, `enrolled_at_utc`, `revoked_at_utc` | `TEXT`×5, `INT`, `TEXT`×3 | `string`×5, `int64`, `*string`, `time.Time`, `*time.Time` | `allowed_root_rel`, `revoked_at_utc` | Role enum, `mtls-pin`/`bearer-token-hash` (**no raw secrets**), quota bytes `>0` |
| `transfers` | `transfer_id`, `role`, `peer_id`, `file_name`, `source_or_target_rel`, `source_mtime_utc`, `staged_temp_rel`, `collision_policy`, `total_size_bytes`, `reserved_quota_bytes`, `segment_size_bytes`, `segment_count`, `acked_segment_count`, `acked_bytes`, `total_sha256`, `state`, `durable_complete_at`, `last_error_code`, `last_error_msg`, `version`, `created_at_utc`, `updated_at_utc` | `TEXT`×8, `INT`×6, `TEXT`×5, `INT`, `TEXT`×2 | `string`, `int64`, `*string`, `uint64` | `source_mtime_utc`, `staged_temp_rel`, `durable_complete_at`, `last_error_*` | PK `(transfer_id, role)`, UK `(transfer_id, role, peer_id)`, FK `peer_id`, `seg_size>=65536`, `acked<=total`, zero-len rule |
| `transfer_segments` | `transfer_id`, `role`, `segment_index`, `offset_bytes`, `length_bytes`, `expected_sha256`, `state`, `last_attempt_id`, `retry_count`, `last_error_code`, `verified_at_utc`, `persisted_at_utc`, `acked_at_utc` | `TEXT`×2, `INT`×3, `TEXT`×2, `INT`×2, `TEXT`×4 | `string`, `uint32`, `int64`, `uint64`, `int`, `*string` | `last_error_code`, `*_at_utc` | PK `(transfer_id, role, segment_index)`, FK `CASCADE`, 6-state enum |
| `diagnostic_events` | `event_id`, `occurred_at_utc`, `severity`, `component`, `event_code`, `message`, `transfer_id`, `details_json` | `INT`, `TEXT`×7 | `int64`, `time.Time`, `string`, `*string` | `transfer_id`, `details_json` | Redacted; bounded retention |
| `hardware_identities` | `hw_id`, `host_key`, `mac_hint`, `bus_hint`, `adapter_class`, `user_alias`, `is_uncertain`, `first_seen_utc`, `last_seen_utc`, `retired_at_utc` | `TEXT`×6, `INT`, `TEXT`×3 | `string`, `*string`, `bool`, `time.Time`, `*time.Time` | `mac_hint`, `bus_hint`, `user_alias`, `retired_at_utc` | UK `host_key`, `mac_hint` non-PK, soft-retire on unplug |
| `network_profiles` | `profile_id`, `hw_id`, `display_name`, `network_guid_hint`, `is_metered`, `is_trusted`, `created_at_utc`, `updated_at_utc` | `TEXT`×4, `INT`×2, `TEXT`×2 | `string`, `*string`, `bool`, `time.Time` | `hw_id`, `network_guid_hint` | FK `SET NULL`, bool `0/1` |
| `network_policies` | `policy_id`, `policy_revision`, `profile_id`, `hw_id`, `mode`, `priority_rank`, `strict_bind`, `allow_fallback`, `allow_bulk_on_metered`, `updated_at_utc` | `TEXT`, `INT`, `TEXT`×3, `INT`×4, `TEXT` | `string`, `uint64`, `*string`, `int`, `bool` | `profile_id`, `hw_id` | FK `RESTRICT` (`DB-03`); `NOT (strict_bind=1 AND allow_fallback=1)` |
| `metric_samples` | `sample_id`, `hw_id`, `profile_id`, `bucket_start_utc`, `window_seconds`, `rx_bytes_sum`, `tx_bytes_sum`, `counter_count`, `rtt_ms_sum`, `rtt_ms_min`, `rtt_ms_max`, `rtt_count`, `jitter_ms_sum`, `jitter_count`, `probe_ok_count`, `probe_fail_count`, `health_score_sum`, `health_count` | `INT`, `TEXT`×3, `INT`×4, `REAL`×3, `INT`, `REAL`, `INT`×3, `REAL`, `INT` | `int64`, `string`, `*string`, `int`, `*int64`, `*float64` | `profile_id`, sums/min/max | Sums + valid counts + min/max (`DB-08`, no avg-of-avg); UK `(hw_id, bucket, window)` |

*Note:* Consolidated `PHYSICAL_SCHEMA.md` + `DATA_DICTIONARY.md` references point here (keeping exact companion files lightweight and zero-drift!).
