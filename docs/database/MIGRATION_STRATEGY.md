# NetWeave Orchestration — Migration Strategy

**Document ID:** `NW-DB-MIG-01`<br>
**Phase:** 01.4 — Database Architecture

## 1. Independent Role-Scoped Migrations (`DB-02`)
- **Two independently executable SQL scripts:**
  - [schema/schema_v001_core.sql](schema/schema_v001_core.sql) (`role='core'`, `6` tables) — runs on **both** executables.
  - [schema/schema_v001_desktop.sql](schema/schema_v001_desktop.sql) (`role='desktop'`, `4` tables) — runs on **`netweave-desktop.db` ONLY**.
- **Role identification guard:** `app_settings` stores `schema.role` (`"desktop"` or `"receiver"`). Opening a receiver DB as desktop (or vice versa) **fails safely** before mutating tables.
- **Idempotency & checksums:** Each migration executes in one transaction (`_txlock=immediate`), records `(version, role, name, checksum_sha256, applied_at_utc)`, skips already-applied matching versions, and halts on checksum mismatch or future unsupported version.
- **Backup & restore:** Must use SQLite online backup API or closed-file copy (including `-wal`/`-shm` awareness when active connections exist). Never delete incompatible/corrupt DBs automatically.
