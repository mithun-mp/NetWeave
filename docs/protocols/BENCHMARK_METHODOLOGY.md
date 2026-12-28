# NetWeave Orchestration — Academic Evaluation & Benchmark Methodology

**Document ID:** `NW-PROT-BENCH-01` | **Phase:** 01.6

## 1. Algorithms Compared (Identical Test Harness & Controlled Endpoint)
1. **Best single-path transfer** (baseline)
2. **Round Robin (RR)**
3. **Weighted Round Robin (WRR)**
4. **Proposed Adaptive ECT** (with bounded exploration & shared `MOD-10` reservations)

## 2. Recorded Metrics
Useful application goodput (Mbps, verified bytes ÷ wall time), end-to-end completion time (s), per-path utilization (%), retransmitted bytes & retry count, failover recovery time (s), Go backend CPU (% of 1 core) & peak RSS (MB), SHA-256 pass rate (100% required), protocol framing overhead (%), and **interactive RTT p50/p95 under concurrent bulk transfer**.

## 3. Controlled Scenarios (Minimum `5` Repeated Runs Each; Report Median + IQR / Min–Max)
1. Equal-capacity independent paths · 2. Unequal-capacity paths (e.g., Wi-Fi vs. USB tether) · 3. Asymmetric RTTs · 4. Injected path degradation · 5. Complete mid-transfer link disconnect · 6. Link recovery mid-transfer · 7. Metered-network policy active · 8. **Shared upstream bottleneck** (Wi-Fi + Ethernet behind same ISP — explicitly demonstrates zero fake speedup!).

## 4. Academic Integrity & Separation
- Report **failed runs**, variances, receiver bottlenecks, and regressions candidly.
- Strictly separate **simulated/loopback algorithm results** from **physical multi-uplink evidence** (`P02`–`P04`+).
- **Zero fabricated measurements** — all data tables remain blank until actual Phase 02 runs execute.
