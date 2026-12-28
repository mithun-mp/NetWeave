# NetWeave Orchestration — Entity Relationship Diagram

**Document ID:** `NW-DB-ERD-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**Sources:** [diagrams/netweave_erd.mmd](diagrams/netweave_erd.mmd) · [diagrams/netweave_erd.svg](diagrams/netweave_erd.svg)

## Diagram Summary
- **Blue zone (6 Shared Core Tables):** `schema_migrations`, `app_settings`, `peer_trust`, `transfers`, `transfer_segments`, `diagnostic_events` — deployed in **both** `netweave-desktop.db` and `netweave-receiver.db` (separate files, never shared across hosts).
- **Green zone (4 Desktop-Only Tables):** `hardware_identities`, `network_profiles`, `network_policies`, `metric_samples` — deployed **only** in `netweave-desktop.db`.
- **Relationships (7 FKs):**
  - `peer_trust ||--o{ transfers` (`ON DELETE RESTRICT`)
  - `transfers ||--o{ transfer_segments` (`ON DELETE CASCADE`)
  - `hardware_identities ||--o{ network_profiles` (`ON DELETE SET NULL`)
  - `hardware_identities ||--o{ network_policies` (`ON DELETE RESTRICT`)
  - `network_profiles ||--o{ network_policies` (`ON DELETE RESTRICT`)
  - `hardware_identities ||--o{ metric_samples` (`ON DELETE CASCADE`)
  - `network_profiles ||--o{ metric_samples` (`ON DELETE SET NULL`)

*Visual verification:* `netweave_erd.svg` (`1200×900`, exact 4:3) is parsed as valid XML and rendered via headless Microsoft Edge for visual layout inspection.
