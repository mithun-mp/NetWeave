# NetWeave Orchestration — Database Architecture

**Document ID:** `NW-DB-ARCH-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**Module Contracts Baseline:** `b519299c9eeb8eef28d286fa08b2258dd7e5e361`<br>
**Driver:** `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0`, planned re-add in Phase 02; **not** installed yet).

---

## 1. Independent Database Ownership & Schema Strategy

- **Two separate DB files — never shared across processes or hosts:**
  - **Desktop DB (`netweave-desktop.db`):** `%AppData%\NetWeave\` (Windows) / `$XDG_DATA_HOME/netweave/` (Linux).
  - **Receiver DB (`netweave-receiver.db`):** Configured receiver data directory (restricted perms `0600` on Linux, user-only ACL on Windows).
- **Schema strategy:** **Common core + role-specific migrations.** Six core tables (`schema_migrations`, `app_settings`, `peer_trust`, `transfers`, `transfer_segments`, `diagnostic_events`) run on both roles; four networking tables (`hardware_identities`, `network_profiles`, `network_policies`, `metric_samples`) migrate **only** on desktop.

## 2. Persistence Classification (What Does NOT Go in SQLite)

| Category | Examples | Storage |
|---|---|---|
| **Persistent SQLite state** | Schema version, non-secret settings/policies, hardware hints, network profiles, aggregated metrics, peer trust metadata, transfer manifests & segment durability state, bounded redacted diagnostic events | SQLite WAL |
| **Transient runtime state** | Live sockets, goroutines, `ProcessInstanceID`, `InterfaceGeneration`, ephemeral `ifIndex`, pending reservations, active leases, 1 Hz raw ring buffers, decision ring | **In memory only** |
| **Filesystem data** | Source files, staged partial transfer temp files, finalized verified files | Confined OS directories |
| **Protected secret material** | TLS private keys, raw bearer tokens, CA signing keys | External secret files (perms `0600`) / future OS keyring — **never** in SQLite plaintext |

## 3. SQLite Concurrency & Driver Configuration (`modernc.org/sqlite`)

Verified against official `pkg.go.dev/modernc.org/sqlite` docs:
- **Per-connection DSN parameters (writer vs. read pool — `DB-06`):**
  - **Writer pool (`SetMaxOpenConns(1)`):** `_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_txlock=immediate` *(uses `synchronous=FULL` on **both** desktop and receiver as the MVP durability baseline — `DB-05`!)*
  - **Optional read pool (read-only):** `_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=query_only(1)&_txlock=deferred` *(avoids turning read transactions into write-lock acquisitions!)*
- **Directory & file permissions (`DB-08`):** Linux app-data directories require traversal permissions (**`0700`**); DB, WAL, SHM, backup, and temp files use **`0600`** (equivalent user-only ACL on Windows).
- **WAL size caveat (`DB-06`):** Estimated WAL sizes are operational expectations, **never** guaranteed maximums; monitor WAL growth, incomplete checkpoints, and long-running readers blocking truncation.
- **SQLite WAL-reset bug (`DB-01`):** Versions through `3.51.2` have a rare WAL-reset corruption race (fixed in `3.51.3`, backported to `3.50.7` & `3.44.6`; ref: `https://www.sqlite.org/wal.html#the_wal_reset_bug`). Local `sqlite3.exe` validation used `3.50.6` (syntax/constraints only — **not** concurrency safety). Production requires a patched embedded engine verified at startup via `SELECT sqlite_version()`.
