# NetWeave Transfer Protocol (`NWTP/1`)

**Document ID:** `NW-PROT-NWTP-01` | **Phase:** 01.6<br>
**Designation:** Application-layer multipath transfer protocol over **independent TCP connections secured with TLS 1.3** (NOT native MPTCP or Multipath QUIC).

---

## 1. Fixed Binary Frame Header (`16` Bytes, Big-Endian / Network Byte Order)

```text
Offset  Size  Field         Description
0       4     magic         ASCII "NWTP" (0x4E 0x57 0x54 0x50)
4       1     version       Protocol version = 0x01
5       1     msg_type      Numeric message identifier (0x01–0x0D; 0x0E–0x7F future; 0x80–0xFF extension)
6       2     flags         Bitmask (0x0001 = HAS_BINARY_PAYLOAD; rest must be 0)
8       4     meta_len      Length of bounded UTF-8 JSON metadata (0 .. 65,536 B)
12      4     payload_len   Length of streamed binary payload (0 .. 4,194,304 B)
```
Total max frame size: `16 + 65,536 + 4,194,304 = 4,259,856 B` (`~4.06 MiB`).
- **No base64 file payloads, no unbounded JSON!**
- **Header-first validation:** Parser reads **exact `16` bytes** via `io.ReadFull` (handles TCP fragmentation/coalescing!), validates `magic`, `version == 1`, known `msg_type`, unknown reserved flag bits == 0, `meta_len <= 65,536`, and `payload_len <= 4,194,304` **before allocating memory**.
- **Flag rule (`PR-07`):** `flags & 0x0001` (`HAS_BINARY_PAYLOAD`) **must** be `1` iff `payload_len > 0` (`SEGMENT_DATA` only); all bits `0xFFFE` must be `0`.
- **Streaming I/O:** Binary segment payload streams directly between disk/hasher and TLS socket in **`64 KiB` chunks** (never buffered whole in memory).
- **Mid-payload invalid frame:** If a frame fails validation after payload streaming begins (e.g., digest mismatch, EOF truncation, or deadline exceeded), discard the unverified attempt, **never** mark durable or ACK, and close the TLS connection cleanly.

## 2. Invalid / Error Frame Handling
- Bad `magic`, unsupported `version`, invalid `meta_len`/`payload_len`, or non-zero reserved flags → emit `ERROR` (if safe) and **immediately close TLS connection** (`ErrProtocol` / `ErrInvalidConfig`).
- Unknown `msg_type` → send `ERROR(UNSUPPORTED_TYPE)` and close connection (no silent skipping of unknown payloads).
- Truncated header/body or read deadline (`10 s` meta / segment deadline) → close cleanly, fail current `AttemptID`, preserve prior durable state.

## 3. Protocol State Machine

```mermaid
stateDiagram-v2
    [*] --> CONNECTED: TLS 1.3 mTLS verified
    CONNECTED --> READY: HELLO -> HELLO_ACK (version + caps)
    READY --> ACTIVE: TRANSFER_INIT -> TRANSFER_ACCEPT (or RESUME_REQUEST -> RESUME_RESPONSE)
    ACTIVE --> ACTIVE: SEGMENT_DATA -> SEGMENT_ACK / SEGMENT_REJECT
    ACTIVE --> VERIFYING: TRANSFER_COMPLETE (all segs durable)
    VERIFYING --> DONE: COMPLETE_ACK (full SHA-256 + atomic publish)
    ACTIVE --> CANCELLED: TRANSFER_CANCEL
    DONE --> READY: next transfer (persistent worker)
    CONNECTED --> CLOSED: ERROR / timeout / mismatch
    READY --> CLOSED: ERROR / timeout
    ACTIVE --> CLOSED: ERROR / link drop
```
