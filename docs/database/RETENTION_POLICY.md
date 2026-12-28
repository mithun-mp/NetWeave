# NetWeave Orchestration — Retention Policy & Storage Growth Estimates

**Document ID:** `NW-DB-RET-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**Note:** Estimates below are **design calculations** (not yet benchmarked in `modernc.org/sqlite`). Provisional retention windows may be tuned after Phase 02 measurements.

---

## 1. Estimated Database Growth (3 Monitored Interfaces)

Raw row payload vs. estimated SQLite size (incl. B-tree pages, `AUTOINCREMENT`, and secondary indexes ≈ **2.2×–3×** overhead):

| Workload / Table | Sampling / Retention (Provisional) | Row Count | Raw Payload | Est. SQLite Size (w/ Index Overhead) |
|---|---|---|---|---|
| **If 1 Hz raw metrics were stored (REJECTED)** | 3 interfaces × 86,400 s × 7 days | `1,814,400` rows | `~210 MB` | **`~480–600 MB` (avoided!)** |
| `metric_samples` (`10 s` rollup) | Kept `24 h` | `25,920` rows | `~3.1 MB` | `~7–9 MB` |
| `metric_samples` (`60 s` rollup) | Kept `7 days` | `30,240` rows | `~3.6 MB` | `~8–11 MB` |
| `metric_samples` (`300 s` rollup) | Kept `30 days` | `25,920` rows | `~3.1 MB` | `~7–9 MB` |
| `transfers` + `transfer_segments` (`1 GB` @ `1 MiB` seg) | Active + `30 days` terminal (`~5` large transfers) | `~5,120` seg rows | `~1.0 MB` | `~2.5–3.5 MB` |
| `diagnostic_events` | Capped `10,000` rows / `30 days` | `<= 10,000` | `~2.5 MB` | `~5–7 MB` |
| **WAL file (`netweave-desktop.db-wal`)** | Passive checkpoint every `60 s` / `4 MB` | — | — | **`~1–8 MB` steady state** |
| **Total Steady-State Estimate (Desktop)** | Active retention bounds | — | `~13.3 MB` | **`~30–48 MB` typical** |

## 2. Retention & Maintenance Rules
1. **Never prune active or recoverable transfers:** `PruneHistory` deletes only `state IN ('COMPLETED','FAILED','CANCELLED')` older than retention limit (cascade deletes segments).
2. **Tiered metric retention:** Raw 1 Hz samples stay **in memory only**; SQLite receives batched rollups (`10s`/`60s`/`300s`/`3600s`).
3. **Chunked low-priority cleanup:** Deletes run in small bounded batches during idle intervals so transfers are never stalled.
4. **WAL management (`DB-06`):** Periodic `PRAGMA wal_checkpoint(PASSIVE)`; `TRUNCATE` on clean shutdown. Estimated WAL size (`~1–8 MB`) is operational, **not** a guaranteed maximum — monitor incomplete checkpoints and long-running readers.
5. **Permissions, security & privacy (`DB-08`):** Linux app-data directories use **`0700`** (traversal required); DB, `-wal`, `-shm`, backup, and temp files use **`0600`** (user-only ACL on Windows). User-requested history deletion removes terminal transfers, metrics, and diagnostic events cleanly. **SQLite is NOT encrypted at rest** by default.
