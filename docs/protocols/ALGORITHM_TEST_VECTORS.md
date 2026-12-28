# NetWeave Orchestration — Algorithm Test Vectors (Deterministic)

**Document ID:** `NW-PROT-ATVEC-01` | **Phase:** 01.6<br>
All expected values below were **numerically cross-checked** via an isolated PowerShell verification script (not production Go code).

| ID | Category | Inputs | Expected Output |
|---|---|---|---|
| `ATV-01` | Counter Delta | `c_prev=1,000,000 B`, `c_now=2,250,000 B`, `dt=1.0 s` | `RxBps = 10,000,000 bps` (`10.0 Mbps`) |
| `ATV-02` | Counter Reset | `c_prev=5,000,000 B`, `c_now=120,000 B`, `dt=1.0 s` | `RxBps = nil` (`unavailable`), `c_prev ← 120,000` |
| `ATV-03` | Zero `dt` Guard | `c_prev=100`, `c_now=200`, `dt=0.0 s` | `RxBps = nil` (no divide-by-zero) |
| `ATV-04` | EWMA RTT & Jitter | `R_0=20 ms`, `R_1=40 ms`, `α=0.25` | `SRTT_0=20.0`, `SRTT_1=25.0 ms`, `J_1=1.25 ms` |
| `ATV-05` | Loss Percentage | `ok=17`, `fail=3` (window `20`) | `Loss = 15.0%` (`ok=0, fail=0 → nil`) |
| `ATV-06` | Health Healthy | `SRTT=30 ms`, `J=10 ms`, `L=0%`, `DNS=1.0` | `Score = 94.5` (`HEALTHY`) |
| `ATV-07` | Health Degraded | `SRTT=180 ms`, `J=50 ms`, `L=10%`, `DNS=0.7` | `Score = 51.5` (`HEALTHY → DEGRADED`) |
| `ATV-08` | Health Hysteresis | `prev=DEGRADED`, `Score=60.0` (below `65`) | Stays `DEGRADED` (no flap) |
| `ATV-09` | Hard Eligibility | `Score=95.0`, `uncertain=true` (or `mode=deny`) | `Eligible = false` (score ignored) |
| `ATV-10` | Workload Interactive | Path A: `SRTT=20 ms`, `G=10 MB/s`, `health=92`, `load=0.1`, `metered=0`; Path B: `SRTT=180 ms`, `G=50 MB/s`, `health=85`, `load=0.1`, `metered=0` | `interactive`: **A (`0.895`)** > B (`0.678`) |
| `ATV-11` | Workload Bulk | Same Path A & B as `ATV-10` | `bulk-transfer`: **B (`0.930`)** > A (`0.611`) |
| `ATV-12` | Adaptive ECT | Warm A: `H=0`, `Q=2 MiB`, `S=1 MiB`, `G=2 MiB/s`; Warm B: `H=0`, `Q=0`, `S=1 MiB`, `G=1 MiB/s` | `ECT_A = 1.50 s`, `ECT_B = 1.00 s` → pick **B** |
| `ATV-13` | Unmeasured Path | Path A: `G=2 MiB/s`; Path C: `G=nil` (0 in-flight) | Bounded exploration picks **C** once (`1` probe seg) |
| `ATV-14` | Segment Plan (`2.5 MiB`) | `total=2,621,440 B`, `seg=1,048,576 B` | `count=3`: `(0, 1048576)`, `(1048576, 1048576)`, `(2097152, 524288)` |
| `ATV-15` | Zero-Length File | `total=0`, `seg=1,048,576` | `count=0`, `total_sha256 = e3b0c442...b855` |
| `ATV-16` | Reservation Expiry | Pending `r1` (`TTL=15s` elapsed), Active `r2` (`TTL=15s` elapsed) | `r1 → EXPIRED` (reclaimed); `r2` stays **`ACTIVE`** |
