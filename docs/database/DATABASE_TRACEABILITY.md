# NetWeave Orchestration — Database Traceability Matrix

**Document ID:** `NW-DB-TRC-01`<br>
**Phase:** 01.4 — Database Architecture

| Requirement / Module | Tables Used | Repository / Tx | Key Invariant |
|---|---|---|---|
| `FR-IF-03`, `MOD-04` | `hardware_identities`, `network_profiles` | `NetworkRepo` (Tx #3) | Ephemeral `ifIndex`/MAC never authoritative PK |
| `FR-NI-01`–`07`, `MOD-05`–`07` | `metric_samples` | `NetworkRepo` (Tx #4) | Lossy rollup queue; `NULL` = unknown |
| `FR-WC-04`, `FR-TO-03`, `FR-PS-02`, `MOD-02` | `app_settings`, `network_policies`, `network_profiles` | `ConfigRepo` (Tx #1, #2) | Optimistic `policy_revision`; `NOT (strict AND fallback)` |
| `FR-MT-01`, `FR-MT-08`, `FR-MT-09`, `FR-PS-03`, `MOD-14`–`15` | `transfers`, `transfer_segments` | `TransferRepo` (Tx #6, #7, #11–#13) | Contiguous manifest in Go; active transfers never pruned |
| `FR-MT-04`–`07`, `MOD-17`–`19` | `transfer_segments`, `transfers` | `TransferRepo` (Tx #8–#10) | Atomic completion + aggregate update; ACK after persist |
| `FR-MT-10`, `FR-SC-01`, `MOD-21` | `peer_trust` | `PeerTrustRepo` (Tx #5) | Public pins/hashes only; zero plaintext secrets |
| `FR-PS-01`, `FR-PS-04`, `MOD-20` | `schema_migrations`, all | `Store` (Tx #14 + migrations) | Per-conn PRAGMAs, `_txlock=immediate`, no nested tx |
| `FR-DG-01`, `FR-DG-03`, `FR-SC-05`, `MOD-22` | `diagnostic_events` | `DiagnosticsRepo` (Tx #14) | Redacted messages; bounded retention |
| `FR-LC-04`, `MOD-01`, `MOD-14` | `transfers`, `transfer_segments` | `TransferRepo` (Tx #13) | DB-vs-temp reconciliation on restart |
| `NFR-06`, `NFR-07`, `NFR-12` | `metric_samples`, `diagnostic_events` | `NetworkRepo` / `DiagnosticsRepo` | Rollups + bounded retention avoid 500 MB DB bloat |
| `NFR-08`, `NFR-09`, `NFR-15` | `transfers`, `transfer_segments`, `peer_trust` | `TransferRepo` / `PeerTrustRepo` | 64-hex SHA-256, zero BLOB payloads, zero raw secrets |
