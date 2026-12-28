# NWTP/1 — Protocol Message Catalogue (`13` Minimal Types)

**Document ID:** `NW-PROT-MSG-01` | **Phase:** 01.6 | **Header:** `16` bytes (`NWTP`, `ver=1`, big-endian; `PR-07`: `flags=0x0001` iff `payload_len > 0`, reserved bits `0xFFFE` must be `0`).<br>
Merged `TRANSFER_STATUS` into `RESUME_RESPONSE` (eliminates redundant status message). All metadata is bounded JSON (`<= 64 KiB`, `DisallowUnknownFields`).

| ID | Message | Dir | Allowed State | Required Meta Fields (`payload_len` rule) | Auth / Idempotency / Response |
|---|---|---|---|---|---|
| `0x01` | `HELLO` | S→R | `CONNECTED` | `client_version`, `max_seg_bytes`, `features[]` (`payload=0`) | mTLS verified; replies `HELLO_ACK` or `ERROR` |
| `0x02` | `HELLO_ACK` | R→S | `CONNECTED` | `server_version`, `peer_id`, `max_seg_bytes`, `max_file_bytes` (`payload=0`) | Moves to `READY` |
| `0x03` | `TRANSFER_INIT` | S→R | `READY` | `transfer_id`, `file_name`, `total_size`, `seg_size`, `seg_count`, `total_sha256`, `collision_policy` (`payload=0`) | Idempotent if identical meta; **conflicting meta rejected** (`ERROR`); replies `TRANSFER_ACCEPT` |
| `0x04` | `TRANSFER_ACCEPT` | R→S | `READY` | `transfer_id`, `existing_state`, `accepted_bytes` (`payload=0`) | Moves to `ACTIVE` (or `VERIFYING` if `total_size==0`) |
| `0x05` | `SEGMENT_DATA` | S→R | `ACTIVE` | `transfer_id`, `segment_index`, `attempt_id`, `offset`, `length`, `seg_sha256` (`payload=length`) | Bound to authenticated peer & transfer; replies `SEGMENT_ACK` or `SEGMENT_REJECT` |
| `0x06` | `SEGMENT_ACK` | R→S | `ACTIVE` | `transfer_id`, `segment_index`, `attempt_id`, `durability`, `duplicate` (`payload=0`) | Sent **only** after verify + `fsync` + SQLite `FULL` commit |
| `0x07` | `SEGMENT_REJECT` | R→S | `ACTIVE` | `transfer_id`, `segment_index`, `attempt_id`, `code`, `retryable` (`payload=0`) | Bad digest/offset/quota; never overwrites durable segment |
| `0x08` | `RESUME_REQUEST` | S→R | `READY`/`ACTIVE` | `transfer_id`, `total_sha256`, `page_offset`, `max_ranges` (`payload=0`) | Bounded query (`max_ranges <= 512`) |
| `0x09` | `RESUME_RESPONSE` | R→S | `READY`/`ACTIVE` | `transfer_id`, `state`, `total_segs`, `acked_segs`, `missing_ranges[[s,e]]`, `next_offset`, `has_more` (`payload=0`) | Paginated missing ranges (unbounded lists **forbidden**!) |
| `0x0A` | `TRANSFER_COMPLETE` | S→R | `ACTIVE`/`VERIFYING` | `transfer_id`, `total_sha256` (`payload=0`) | Triggers full-file SHA-256 + atomic publish |
| `0x0B` | `COMPLETE_ACK` | R→S | `VERIFYING` | `transfer_id`, `verified_sha256`, `published_name` (`payload=0`) | Only sent after full SHA-256 match + commit |
| `0x0C` | `TRANSFER_CANCEL` | S→R | `READY`/`ACTIVE`/`VERIFYING` | `transfer_id`, `reason` (`payload=0`) | Idempotent; releases staged quota per policy |
| `0x0D` | `ERROR` | Either | Any | `code`, `message` (redacted), `fatal` (`payload=0`) | Reserved IDs: `0x0E`–`0x7F` future, `0x80`–`0xFF` extension |

*(Count: `13` compact types `0x01`–`0x0D`, zero bloat; `TRANSFER_STATUS` folded into `RESUME_RESPONSE`.)*

## Example Encoded Header (`SEGMENT_DATA`, `meta_len=148`, `payload_len=1,048,576`)
```text
4E 57 54 50  01  05  00 01  00 00 00 94  00 10 00 00
"NWTP"       v1  SEG FLAG1  148 bytes    1 MiB
```
