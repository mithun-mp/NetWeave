# NetWeave Orchestration — Protocol & Security Test Vectors (`NWTP/1`)

**Document ID:** `NW-PROT-PTVEC-01` | **Phase:** 01.6

| ID | Scenario | Input / Header Hex (16 B) | Expected Behavior |
|---|---|---|---|
| `PTV-01` | Valid `SEGMENT_DATA` | `4E575450 01 05 0001 00000094 00100000` | Magic `NWTP`, `v1`, `meta=148 B`, `payload=1 MiB` → parse & stream |
| `PTV-02` | Invalid magic | `42414421 01 01 0000 00000010 00000000` | Reject immediately & close TLS conn |
| `PTV-03` | Unsupported version | `4E575450 02 01 0000 00000010 00000000` | Send `ERROR(UNSUPPORTED_VERSION)` & close |
| `PTV-04` | Oversized metadata | `4E575450 01 03 0000 00020000 00000000` (`128 KiB > 64 KiB`) | Reject **before alloc** & close |
| `PTV-05` | Oversized payload | `4E575450 01 05 0001 00000080 01000000` (`16 MiB > 4 MiB`) | Reject **before alloc** & close |
| `PTV-06` | Non-zero reserved flag | `4E575450 01 01 0002 00000010 00000000` | Reject invalid header & close |
| `PTV-07` | Truncated frame | Header declares `meta_len=100`, peer sends `40` B then EOF | Close cleanly; fail `AttemptID`; preserve prior durable state |
| `PTV-08` | Unknown `msg_type` | `4E575450 01 7F 0000 00000000 00000000` | `ERROR(UNSUPPORTED_TYPE)` & close |
| `PTV-09` | Conflicting `TRANSFER_INIT` | Same `transfer_id`, different `total_sha256` | Reject with `ERROR(CONFLICT)`; prior record untouched |
| `PTV-10` | Duplicate segment | Already `durable_complete` with **matching** `seg_sha256` | `SEGMENT_ACK(duplicate=true)`; zero double-count |
| `PTV-11` | Late ACK (older attempt) | `AttemptID=1` arrives after `AttemptID=2` persisted matching SHA | Idempotent `ACK`; no state regression |
| `PTV-12` | Conflicting segment retry | Same `segment_index`, **different** `seg_sha256` | `SEGMENT_REJECT(CONFLICT)`; never overwrite |
| `PTV-13` | Paginated resume | `65,536` segs, missing `[10,12)`, `[500,600)` | Bounded `RESUME_RESPONSE` (`max_ranges <= 512`) |
| `PTV-14` | Unauthorized peer / TLS 1.2 | Unknown SPKI fingerprint or TLS 1.2 ClientHello | Handshake aborted immediately |
| `PTV-15` | Traversal / ADS / reserved | `../x`, `C:\x`, `CON.txt`, `a.txt:hidden`, symlink | Rejected before creating temp file |
| `PTV-16` | Crash after DB commit pre-ACK | Kill receiver between SQLite `FULL` commit & ACK send | Retry hits `PTV-10` → recovers cleanly |
| `PTV-17` | Flag / payload mismatch (`PR-07`) | `4E575450 01 05 0000 00000080 00100000` (`flags=0`, `payload>0`) or `4E575450 01 01 0001 00000010 00000000` (`flags=1`, `payload=0`) | Reject invalid header immediately & close TLS conn |
