# NetWeave Orchestration — Segment Planning Pointer

**Document ID:** `NW-PROT-SEG-01` | **Phase:** 01.6

Consolidated into [RESOURCE_ALLOCATION.md](RESOURCE_ALLOCATION.md) (§2–§4) to avoid duplicated limits and drift. Key summary:
- **Fixed `1 MiB` segments** (shorter final segment), max `65,536` segments (`8 KiB` resume bitmap), `0 B` empty-file shortcut.
- **Persistent sequential TLS 1.3 worker per path** (no stream multiplexing in MVP); `64 KiB` streaming I/O buffers.
- **Overflow-safe** `index > math.MaxInt64 / segSize` check before multiplication.
- **Adaptive ECT** (`ECT_i = H_i + (Q_i + S) / G_i`, warm `H_i = 0`, bounded exploration for unmeasured paths) detailed in [SCHEDULING_ALGORITHMS.md](SCHEDULING_ALGORITHMS.md).
