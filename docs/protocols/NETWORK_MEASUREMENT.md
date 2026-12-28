# NetWeave Orchestration — Network Measurement Algorithms

**Document ID:** `NW-PROT-MEAS-01` | **Phase:** 01.6 | **Scope:** `MOD-05` & `MOD-06` (`internal/netintel`).<br>
All formulas distinguish **provisional engineering defaults** from **experimentally verified values**. Monotonic clocks (`time.Now()` monotonic reading) are used for ALL elapsed durations; UTC wall clocks are used ONLY for persisted historical timestamps.

## 1. Distinct Capacity Terminology (Never Conflate)
1. **Negotiated link speed:** PHY/driver rate (e.g., `72.2 Mbps` Wi-Fi, `1.2 Gbps` virtual Npcap) — **not** throughput.
2. **Observed total interface traffic (`RxBps`/`TxBps`):** Host-wide OS octet deltas across *all* apps.
3. **Managed transfer goodput (`G_i`):** Useful verified NetWeave segment bytes ÷ elapsed segment transfer time (bytes/s).
4. **Estimated available capacity:** Unknown unless actively probed; **idle interface counters (`0 bps`) NEVER mean free capacity!**
5. **Shared bottleneck:** Two uplinks sharing the same upstream ISP/router (detected heuristically via identical egress IP).

## 2. Exact Formulas, Units & Edge Cases

| Metric | Formula | Units / Range | Unknown / Invalid Handling | Provisional Default |
|---|---|---|---|---|
| **Throughput (`RxBps`/`TxBps`)** | `deltaB = c_now - c_prev`; `bps = deltaB * 8 / dt_s` | `bps` (`>= 0`) | `c_prev` missing, `c_now < c_prev` (reset/wrap), or `dt_s <= 0` → **`nil`** (never negative) | Sample `1 s`; stale after `3 s` |
| **RTT (`R_i`)** | Monotonic TCP connect / probe echo duration | `ms` (`>= 0`) | Timeout/refused → record **loss**, do not update RTT | Probe `1 s` (`5 s` metered); timeout `2 s` |
| **Smoothed RTT (`SRTT`)** | EWMA (RFC 6298-inspired): `SRTT = (1 - α)*SRTT + α*R` | `ms` | Init `SRTT = R_0` on first valid sample | `α = 0.25` |
| **Jitter (`J_i`)** | RFC 3550-adapted **probe RTT delay variation** (not native RTP jitter!): `J = J + (\|D\| - J) / 16`, `D = R_k - R_{k-1}` | `ms` (`>= 0`) | `< 2` valid samples → **`nil`** | Window last `20` samples |
| **Probe Loss (`L_i`)** | **Application/TCP probe failure %** (not raw IP packet loss!): `L = 100 * failCount / (okCount + failCount)` | `%` (`0–100`) | `0` probes in window → **`nil`** (not `0%`!) | Sliding window `20` probes |
| **Goodput (`G_i`)** | Dispatch-to-durable-ACK `G_inst = S_verified / dt_ack`; `G = (1 - β)*G + β*G_inst` | `bytes/s` (`> 0`) | `< 1` completed seg → **`nil`**; ages to `nil` after `60 s` idle | `β = 0.30` |
| **Reachability (`PR-05`)** | Per `(PathRef, Endpoint)` — distinguishes **endpoint failure** from complete **interface failure** | `bool` / `nil` | Unprobed → `nil` | `1.0 s` interval, `1.5 s` timeout, max `2` overlapping → `3` fails detected in **`3.5–4.5 s <= 5.0 s`**! |
| **DNS Health** | Bound DNS lookup latency & success count (`bound` vs `os-fallback`) | `ms` / `bool` | Unsupported server → `os-resolver-fallback` | Every `15 s` |
| **Staleness** | `age = now_mono - last_valid_mono` | `s` | `age > staleThreshold` → drop confidence / `UNKNOWN` | Passive `3 s`; probe `6 s` (`15 s` metered) |

## 3. Worked Example
- **Counter delta:** `c_prev = 1,000,000 B`, `c_now = 2,250,000 B`, `dt = 1.0 s` → `RxBps = 1,250,000 × 8 / 1.0 = 10,000,000 bps` (`10.0 Mbps`).
- **Counter reset:** `c_prev = 5,000,000 B`, `c_now = 120,000 B` → `c_now < c_prev` → emit `nil` (`unavailable`), update `c_prev = 120,000 B`.
- **EWMA RTT:** `R_0 = 20 ms` → `SRTT = 20.0 ms`; `R_1 = 40 ms` → `SRTT = 0.75*20 + 0.25*40 = 25.0 ms`; `D = 20 ms`, `J_1 = 0 + (20 - 0)/16 = 1.25 ms`.
- **Loss:** `17` ok, `3` fail → `L = 100 * 3 / 20 = 15.0%`.

*Literature attribution:* EWMA RTT (Jacobson/Karels, RFC 6298 concept) and smoothed jitter (RFC 3550 §6.4.1) are standard networking algorithms adapted for application-layer probing. Active probing is **bounded and reduced/paused on metered links**.
