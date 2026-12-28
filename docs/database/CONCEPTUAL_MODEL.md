# NetWeave Orchestration — Conceptual & Logical Models

**Document ID:** `NW-DB-MOD-01`<br>
**Phase:** 01.4 — Database Architecture

---

## 1. Entity Evaluation (Accepted vs. Deferred/Merged)

| Candidate Entity | Decision | Rationale |
|---|---|---|
| `schema_migrations` | **Keep (shared)** | Ordered version + checksum tracking |
| `app_settings` | **Keep (shared)** | Non-secret settings + `policy_revision` |
| `peer_trust` | **Keep (shared)** | Authenticated peer metadata, quotas, revocation (no plaintext secrets) |
| `transfers` | **Keep (shared)** | Sender & receiver transfer metadata (`role` scoped) |
| `transfer_segments` | **Keep (shared)** | Segment offsets, SHA-256, 5-stage durability state |
| `diagnostic_events` | **Keep (shared)** | Bounded redacted warn/error/audit events |
| `hardware_identities` | **Keep (desktop)** | Best-effort durable adapter hint (non-PK MAC) |
| `network_profiles` | **Keep (desktop)** | Attached network identity + `is_metered` flag |
| `network_policies` | **Keep (desktop)** | Allow/deny/prefer/pin rules + fallback policy |
| `metric_samples` | **Keep (desktop)** | Aggregated time-bucket rollups (10s/60s/300s/3600s) |
| `interface_sessions` | **Omit (runtime)** | Ephemeral attach/detach churn belongs in `InterfaceRegistry` memory |
| `transfer_attempts` | **Merge** | `last_attempt_id`, `retry_count`, `last_error_code` on `transfer_segments` avoids unbounded row growth |

**Total: `10` lean `STRICT` tables** (`6` shared core + `4` desktop-only). Zero generic EAV tables, zero premature analytics warehouses, zero file BLOBs.

## 2. Logical Model Summary

| Table | Role | Owning Mod | PK | Key FKs & Constraints | Cardinality / Retention | Req IDs |
|---|---|---|---|---|---|---|
| `schema_migrations` | Shared | `MOD-20` | `(version)` | `name UNIQUE`, 64-hex checksum | Permanent | `FR-PS-04` |
| `app_settings` | Shared | `MOD-02`/`20` | `(setting_key)` | `json_valid(value_json)` | Live (overwritten) | `FR-PS-02` |
| `peer_trust` | Shared | `MOD-21`/`20` | `(peer_id)` | No plaintext secrets | Retain until pruned/revoked | `FR-MT-10`, `FR-SC-01` |
| `transfers` | Shared | `MOD-14`/`20` | `(transfer_id, role)` | `peer_id` → `peer_trust` (`RESTRICT`) | Completed retained N days | `FR-MT-08`, `FR-MT-09`, `FR-PS-03` |
| `transfer_segments` | Shared | `MOD-17`/`20` | `(transfer_id, role, segment_index)` | `(transfer_id, role)` → `transfers` (`CASCADE`) | Pruned after terminal completion | `FR-MT-04`, `FR-MT-06`, `FR-PS-03` |
| `diagnostic_events` | Shared | `MOD-22`/`20` | `(event_id)` | Redacted message + optional `transfer_id` | Bounded row/age cap | `FR-DG-01`, `FR-DG-03` |
| `hardware_identities` | Desktop | `MOD-04`/`20` | `(hw_id)` | `host_key UNIQUE`; `mac_hint` nullable non-PK | Retain while referenced/active | `FR-IF-03`, `FR-PS-02` |
| `network_profiles` | Desktop | `MOD-02`/`20` | `(profile_id)` | `hw_id` → `hardware_identities` (`SET NULL`) | User-managed | `FR-IF-03`, `FR-TO-03` |
| `network_policies` | Desktop | `MOD-02`/`20` | `(policy_id)` | `profile_id`/`hw_id` (`CASCADE`), `NOT (strict AND fallback)` | Current revision | `FR-TO-03`, `FR-WC-04` |
| `metric_samples` | Desktop | `MOD-05`/`20` | `(sample_id)` | `hw_id` (`CASCADE`), `profile_id` (`SET NULL`), unique bucket | Rolling aggregation/pruning | `FR-NI-01`–`07`, `FR-PS-04` |

## 3. Intentional Denormalization & Normalization Notes
- `transfers.acked_segment_count` and `transfers.acked_bytes` are intentionally cached aggregates updated **atomically inside the same transaction** as `transfer_segments` completion so UI progress queries stay `O(1)` without scanning thousands of rows.
- All three identity concepts remain strictly separate: runtime `ifIndex` (memory only), `hardware_identities.hw_id` (best-effort durable adapter key, never MAC alone), and `network_profiles.profile_id` (attached network / metered flag).
