# NetWeave Orchestration — Transfer Persistence & Crash Recovery Model

**Document ID:** `NW-DB-REC-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**Key Rule (`MC-06`):** **SQLite transactions and filesystem operations are NOT one atomic transaction.** Every interruption point relies on explicit reconciliation between temp file contents and SQLite metadata.

---

## 1. Sender vs. Receiver Persistence
- **Sender (`role='sender'`):** Persists manifest, total SHA-256, segment descriptors, retry state, and durable ACK receipts received from peer. Never deletes/modifies the user's source file.
- **Receiver (`role='receiver'`):** Persists peer identity, allowed root, quota, staged temp path (`O_CREATE|O_EXCL`, restrictive mode `0600`), segment verification/persistence state, and final publication record. **Zero file payloads stored as BLOBs.**

## 2. Exact Interruption-Point Recovery Matrix

| Interruption Point | Disk State | SQLite State | Recovery Action on Restart |
|---|---|---|---|
| **1. Before file write** | Temp empty/unwritten | `state='pending'` | Sender retransmits segment cleanly |
| **2. During partial file write** | Partial/stale bytes at offset | `state='pending'` | Overwrite cleanly on retry (never ACKed) |
| **3. After write, before `fsync`** | Data in OS page cache (safe for process crash; **vulnerable to power loss**) | `state='pending'` | Re-verify offset SHA-256 against manifest; retransmit if mismatch/missing |
| **4. After `fsync`, before DB commit** | Verified bytes durable on disk | `state='pending'` | Reconciliation verifies segment hash on disk → may promote to `persisted` or re-request cleanly (zero corruption) |
| **5. After DB commit, before ACK sent** | Durable on disk | `state='durable_complete'` | Sender retries segment → receiver sees already durable matching SHA-256 → sends **idempotent duplicate ACK** (zero double-count) |
| **6. After ACK sent, before sender persists** | Receiver complete | Receiver `acked`; sender `pending` | Sender retransmits → receiver responds idempotently with ACK; sender catches up |
| **7. During final-file publication** | Staged temp intact (atomic rename incomplete) | `state='VERIFYING'` | Re-verify full staged SHA-256 → retry atomic publish respecting collision policy |
| **8. After publication, before `COMPLETED` commit** | Final file complete on disk | `state='VERIFYING'` | Verify final file SHA-256 matches `total_sha256` → commit `COMPLETED` + `durable_complete_at` |

## 3. Process-Crash Recovery vs. Power-Loss Durability & Quotas (`DB-05`, `DB-07`)
- **Durability baseline:** Both desktop and receiver default to **`synchronous=FULL`** (no unpredictable toggling between unrelated ops). Process crashes preserve committed WAL transactions; power-loss durability additionally requires explicit file `Sync()` (`fsync`/`FlushFileBuffers`) and directory sync where supported.
- **Storage quotas & file lifecycle (`DB-07`):** Receiver authorizes peer and verifies root confinement + symlink/reparse-point safety **before** creating any staged file. Admission checks concurrent `SUM(reserved_quota_bytes)` + available disk space + `max_transfer_bytes`. Disk-full withholds ACK cleanly; cancellation and orphan-temp cleanup delete only unreferenced staging files (never active/paused/interrupted transfers).
- **Zero-length files (`DB-04`):** `total_size_bytes=0`, `segment_count=0`, `total_sha256` = empty SHA-256 (`e3b0c442...`) skips segment transfer and moves straight to verify/publish.
- **Source modification detection:** Sender compares `source_mtime_utc` + size on resume/retransmit and fails safely if source changed.

## 4. Duplicate & Late ACK Rules (`MC-04`)
- Authenticated `(transfer_id, segment_index, attempt_id, expected_sha256)` governs every ACK.
- **Matching digest on already-durable segment (even from older attempt):** Accepted idempotently; **never** double-counts `acked_segment_count` or `acked_bytes`.
- **Conflicting digest:** Rejected with `ErrIntegrityFailure`; existing durable bytes never overwritten.
- **Canceled/deleted transfer:** Safely ignored without recreating state.
