# NetWeave Orchestration — Database Test Plan & Validation Record

**Document ID:** `NW-DB-TEST-01`<br>
**Phase:** 01.4 — Database Architecture

---

## 1. Planned Verification Suite (Phase 02 `internal/store` Tests)

| Category | Test Cases |
|---|---|
| Schema & migrations | Fresh desktop (`10` tables) & receiver (`6` tables) init; ordered migration; checksum mismatch reject; future-schema refuse-open; transactional rollback on mid-migration error |
| Constraints & FKs | `PRAGMA foreign_keys=ON` enforced on **every pooled connection**; duplicate PK/UK rejected; invalid enum/`CHECK` rejected; `strict_bind=1 AND allow_fallback=1` rejected; `acked_bytes > total_size_bytes` rejected; `NULL` vs `0` metric preserved |
| Numeric & boundary checks | Negative byte/offset/latency rejected; `uint64 > math.MaxInt64` rejected in Go; segment gap/overlap rejected in Go repo before tx |
| Concurrency & deadlock | Concurrent telemetry + transfer checkpoints + UI reads (`-race`); verify zero `SQLITE_BUSY` & zero nested conn acquisition deadlocks; `ctx` cancel exits promptly |
| Backpressure & durability | Full lossy telemetry queue returns `false` without dropping critical checkpoints; disk-full/commit failure rolls back & **withholds ACK** |
| Recovery & idempotency | Duplicate & valid late ACK do not double-count `acked_segment_count`/`acked_bytes`; conflicting SHA-256 returns `ErrIntegrityFailure`; crash at all 8 interruption points; DB-vs-truncated-temp reconciliation |
| Retention & WAL | Prune never touches `PENDING`/`ACTIVE`/`PAUSED`/`INTERRUPTED`; WAL passive checkpoint shrinks/bounds WAL; `PRAGMA integrity_check` passes |
| Cross-platform | Windows 11 + native Linux/Kali runs with `CGO_ENABLED=0` (`modernc.org/sqlite`) |

## 2. Phase 01.4 Design-Time Validation Executed
- **Engine version check (`DB-01`):** Official cached `modernc.org/sqlite@v1.64.0/CHANGELOG.md` confirms **`v1.64.0` embeds SQLite `3.54.1`** (patched against the WAL-reset bug fixed in `3.51.3`, ref: `https://www.sqlite.org/wal.html#the_wal_reset_bug`). Add a mandatory Phase 02 startup assertion running `SELECT sqlite_version()` (`>= 3.51.3`) plus concurrent write/checkpoint WAL stress tests.
- **Role-specific disposable DB validation (`DB-02`):** Executed separately against local **`sqlite3.exe 3.50.6`** (syntax/constraints only — **3.50.6 is unpatched for WAL-reset**, so this validates schema constraints, **not** concurrency safety!):
  - **Receiver DB** (`schema_v001_core.sql` only): `6` tables, `4` explicit indexes, `integrity_check: ok`.
  - **Desktop DB** (`schema_v001_core.sql` + `schema_v001_desktop.sql`): `10` tables, `8` explicit indexes, `integrity_check: ok`.
  - Both temporary databases are deleted immediately after validation.
