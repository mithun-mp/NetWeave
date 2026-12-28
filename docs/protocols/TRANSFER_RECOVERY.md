# NetWeave Orchestration — Transfer Integrity & Recovery Protocol

**Document ID:** `NW-PROT-REC-01` | **Phase:** 01.6 | **Companion:** [../database/RECOVERY_MODEL.md](../database/RECOVERY_MODEL.md).

## 1. Bounded Manifest Strategy & Immutable Source Identity (`PR-01`)
- At `16 GiB` / `1 MiB` segments (`16,384` segments), raw SHA-256 digests alone occupy `512 KiB` — **exceeding the `64 KiB` metadata frame cap**.
- **Chosen MVP design (simple, bounded):**
  1. **Sender retains expected per-segment digests locally** (computed in one streaming pass and stored in sender `transfer_segments.expected_sha256`).
  2. **`TRANSFER_INIT`** sends only compact summary metadata (`< 512 B`): `transfer_id`, `file_name`, `total_size`, `seg_size`, `seg_count`, `total_sha256`, `collision_policy` — bound strictly to authenticated `PeerID`.
  3. **Each `SEGMENT_DATA` frame carries its own `seg_sha256`** (`64` hex chars). Receiver persists `(transfer_id, role, segment_index, expected_sha256)` on first valid acceptance; any subsequent retransmission with a **conflicting** digest/offset/length is rejected (`SEGMENT_REJECT(CONFLICT)`).
  4. **Concurrent source modification detection:** Timestamp + size alone is **not** cryptographic proof. On every segment read (and resume), sender re-checks `size` + `mtime` **and compares the newly hashed segment against its stored expected `seg_sha256`** — any mismatch aborts immediately (`ErrIntegrityFailure`).
  5. **Whole-file integrity:** Receiver computes full-file SHA-256 of the staged temp file and compares to `total_sha256` from `TRANSFER_INIT` before atomic publication. Zero-length files (`total_size == 0`) verify empty SHA-256 (`e3b0c442...`) directly.
- On Windows, optional `FILE_SHARE_READ`-only open reduces concurrent mutation risk; on Linux, rely on stored-digest comparison + `inode`/`mtime` checks.

## 2. Exact Durability, Concurrency & ACK Sequence (`PR-03`)
```text
1. Acquire in-memory per-(transfer_id, segment_index) claim (single writer per segment; competing attempts return duplicate/in-progress or CONFLICT)
2. Stream bytes in 64 KiB chunks into SHA-256 hasher & WriteAt staged temp offset (distinct offsets may execute concurrently!)
3. Verify segment SHA-256, offset, length, and bounds (never overwrite already-durable segments!)
4. file.Sync() (fsync / FlushFileBuffers)
5. SQLite synchronous=FULL tx commit (mark segment durable_complete + update transfer totals)
6. Emit SEGMENT_ACK (ONLY NOW eligible!)
```
- **Safe no-overwrite publication:** Open staging files via `os.Root` (`O_CREATE|O_EXCL|O_RDWR`, mode `0600`). For `collision_policy='fail'`, publish via no-overwrite primitive (`os.Link` + `os.Remove` on Linux; Windows `MoveFileExW` without `MOVEFILE_REPLACE_EXISTING`); explicit `'overwrite'` uses atomic rename. Distinguish process-crash recovery (page cache intact) from power-loss durability (`fsync`/dir sync).
- **Commit succeeded, ACK lost:** Retry matches already-durable `seg_sha256` → **`SEGMENT_ACK(duplicate=true)`** (zero double-count).
- **Conflicting retransmission:** Different `seg_sha256`/offset/length → `SEGMENT_REJECT(CONFLICT)`; durable bytes untouched.

## 3. Bounded Paginated Resume Negotiation
- Unbounded segment lists in a single message are **forbidden**.
- Sender sends `RESUME_REQUEST(page_offset, max_ranges <= 512)`.
- Receiver returns `RESUME_RESPONSE` with compressed half-open intervals `missing_ranges: [[start, end], ...]` (`end` exclusive), `next_offset`, and `has_more` — keeping every frame tiny even for `65,536`-segment files (worst-case bitmap alternative = `8 KiB` for 65,536 bits).

## 4. Pause, Cancel & Final Verification Races
- **Pause/Cancel race:** Receiver ignores `SEGMENT_DATA` arriving for a `CANCELLED` transfer safely (no state resurrection).
- **Final publication:** Receiver computes **full-file SHA-256** of staged temp file before atomic rename into final destination (respecting collision policy `fail`/`rename`/`overwrite`) and **only then** commits `COMPLETED` + emits `COMPLETE_ACK`.
- Zero-length files (`total_size == 0`) verify empty SHA-256 (`e3b0c442...`) and publish atomically.
