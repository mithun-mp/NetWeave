# NetWeave Orchestration — Resource Allocation & Segment Planning

**Document ID:** `NW-PROT-RES-01` | **Phase:** 01.6 | **Scope:** `MOD-10` & `MOD-15` (consolidates `RESOURCE_ALLOCATION.md` + `SEGMENT_PLANNING.md` notes; companion files cross-linked).

## 1. Shared Resource Reservation Limits (`MOD-10`)
Provisional MVP defaults (configurable via `MOD-02`; tune empirically in Phase 02):
- Global concurrent SOCKS5 sessions: **`128`** (reserved interactive share: `25%` minimum headroom so bulk cannot starve interactive flows!)
- Global simultaneous transfers: **`4`**
- Max TLS 1.3 workers per path per transfer: **`1`** (persistent sequential segment loop — **no** app-layer multiplexing in MVP!)
- Total workers across all transfers: **`12`** (covers e.g. `3` paths × `4` transfers)
- Pending reservation lease TTL: **`15 s`** (`PENDING`/`GRANTED` expires automatically; `ACTIVE`/`IN_USE` **never** expires by timer — only explicit `Release`, close, or hard link-down/policy revoke!)

## 2. Segment Planning Parameters (`MOD-15`)
- **Fixed-size segments** with a shorter final segment (simpler offset math, predictable RAM & recovery than variable sizes).
- Provisional segment size: **`1 MiB` (`1,048,576 B`)** (min `64 KiB`, max `4 MiB`).
- Max supported file size (MVP): **`16 GiB`** (`17,179,869,184 B`; well within signed `int64` max `9.22 EiB`).
- Max segment count: **`65,536`** (at `1 MiB`, supports up to `64 GiB`; bounds resume bitmap size to **`8 KiB`**!).
- Streaming I/O buffer size: **`64 KiB`** per worker (constant peak RAM: `12 workers × 64 KiB ≈ 768 KiB` + headers — **never** loads `1 GB` file into memory!).

## 3. Overflow-Safe Offset & Length Calculation
```text
func planSegment(totalSize, segSize int64, index int64) (offset, length int64, ok bool):
    if totalSize < 0 or segSize < 65536 or index < 0: return 0, 0, false
    if index > math.MaxInt64 / segSize: return 0, 0, false  # overflow guard
    offset = index * segSize
    if offset >= totalSize: return 0, 0, false
    rem = totalSize - offset
    if rem < segSize: length = rem else: length = segSize
    return offset, length, true
```
- **Zero-length file (`totalSize == 0`):** `segment_count = 0`, `total_sha256 = e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` (SHA-256 of empty bytes). Skips `SEGMENT_DATA`, proceeds directly to `TRANSFER_COMPLETE` → verify → publish!

## 4. Timeouts & Retry Budget (Provisional)
- TCP connect timeout: **`5 s`** · TLS 1.3 handshake timeout: **`5 s`** · NWTP/1 header/metadata read timeout: **`10 s`** · Segment transfer deadline: **`max(15 s, 3 * S / max(G_i, 64 KiB/s))`** (capped at `120 s`).
- Per-segment retry budget: **`5` retries** with jittered exponential backoff (`1 s`, `2 s`, `4 s`, `8 s`, `16 s`); aborts immediately on non-retryable `ERROR`/`SEGMENT_REJECT(CONFLICT)`.

## 5. Worst-Case Application-Controlled Buffer Memory (`PR-08`)
*(Application buffers ONLY — **not** total Go runtime/GC/SQLite/WebView2 process RSS!)*
- SOCKS5 relay buffers: `128 sessions × 2 dirs × 32 KiB` = **`8.00 MiB`**
- Transfer streaming + meta buffers: `12 workers × (64 KiB stream + 64 KiB meta)` = **`1.50 MiB`**
- Sender manifest hashes (`16 GiB` @ `1 MiB` seg): `16,384 × 32 B` = **`0.50 MiB`** (`65,536 × 32 B = 2.00 MiB` max)
- Probe pool + ring buffers: **`~1–2 MiB`**
- **Total worst-case app-controlled buffer ceiling:** **`~11–13.5 MiB`** (well below `NFR-07`'s `< 100 MB` Go-only idle RSS target).
- **>3 interfaces rule:** Global `12`-worker cap allocates slots fairly to the highest-ranked leased paths across active transfers (e.g., `4` interfaces × `1` transfer = `4` workers; `4` transfers × `4` interfaces capped at `12` total).
- **Benchmark fairness:** Every scheduling algorithm runs under identical worker caps, segment size, and `synchronous=FULL`; end-to-end times **include** preparation/hashing overhead (transfer-only reported separately).
