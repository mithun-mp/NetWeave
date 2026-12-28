# NetWeave Orchestration — Logical Model

**Document ID:** `NW-DB-LOG-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**Companion:** [CONCEPTUAL_MODEL.md](CONCEPTUAL_MODEL.md) · [schema/schema_v001.sql](schema/schema_v001.sql)

## Entity Relationship Rules & Cardinalities
1. **`peer_trust` 1:N `transfers`** (`ON DELETE RESTRICT`): A peer with transfer history cannot be deleted while referenced; revoke via `revoked_at_utc` instead.
2. **`transfers` 1:N `transfer_segments`** (`ON DELETE CASCADE`): Deleting a pruned terminal transfer removes its segment rows atomically.
3. **`hardware_identities` 1:N `network_profiles`** (`ON DELETE SET NULL`): Replacing/forgetting hardware does not erase saved network profile metadata (`is_metered`, `display_name`).
4. **`hardware_identities` 1:N `network_policies`** & **`network_profiles` 1:N `network_policies`** (`ON DELETE RESTRICT` — `DB-03`): Prevents accidental cascading removal of user policies or metered-network restrictions; policies must be retired/deleted explicitly first. Hardware unplug sets soft-retire `retired_at_utc` (never deletes).
5. **`hardware_identities` 1:N `metric_samples`** (`ON DELETE CASCADE`) & **`network_profiles` 1:N `metric_samples`** (`ON DELETE SET NULL`).
6. **`diagnostic_events.transfer_id`:** Soft nullable correlation reference (no hard FK so pruning completed transfers never drops audit logs).

## Separation of Identities
- **Runtime `ifIndex` / `InterfaceGeneration`:** Ephemeral — **never stored as PK**.
- **`hardware_identities.hw_id` (`host_key` UNIQUE):** Best-effort host-scoped durable adapter hint (`mac_hint` nullable, non-unique, non-PK).
- **`network_profiles.profile_id`:** Attached network identity (home Wi-Fi vs. cellular tether), holding `is_metered` & `is_trusted`.
- **`(transfer_id, role)`:** Composite PK so sender and receiver records remain unambiguous across separate DB files.
