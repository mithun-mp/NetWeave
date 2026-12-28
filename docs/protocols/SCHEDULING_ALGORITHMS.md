# NetWeave Orchestration — Shared Traffic Allocation & Scheduling

**Document ID:** `NW-PROT-SCHED-01` | **Phase:** 01.6 | **Scope:** Single shared authority `MOD-09` (`internal/orchestrator`).<br>
Both **SOCKS5 TCP CONNECT** listeners (`10801`/`10802`/`10803` ex.) and **multipath transfer workers** query this one scheduler. Established TCP connections **never** migrate mid-stream.

## 1. Normalized Inputs (Per Eligible Path `i`, Across Candidate Set `C`)
- `Q_health(i) = HealthScore(i) / 100` (if `UNKNOWN`, default neutral `0.50` with `low-confidence` flag — never beats healthy path of equal class!)
- `Q_lat(i) = clamp(1 - SRTT_i / 300 ms, 0, 1)` (missing → `0.50`)
- `Q_cap(i) = G_i / max_{j in C}(G_j)` when goodput known; else neutral `0.50` *(never uses raw link speed as fake throughput!)*
- `Q_load(i) = clamp(1 - activeLeases_i / maxLeases_i, 0, 1)` (accounts for shared proxy + transfer reservations!)
- `P_cost(i) = 1.0` if non-metered; `0.15` if metered & allowed; *filtered out* if metered & blocked for `bulk-transfer`

## 2. Profile Weight Matrix (Simple, Justified Defaults)

| Workload Profile | `w_health` | `w_lat` | `w_cap` | `w_load` | `w_cost` | Rationale |
|---|---:|---:|---:|---:|---:|---|
| **`interactive`** (`10801` ex.) | `0.25` | **`0.45`** | `0.05` | `0.15` | `0.10` | Prioritizes low RTT/jitter/loss |
| **`balanced`** (`10802` ex.) | `0.30` | `0.25` | `0.20` | `0.15` | `0.10` | General web/CLI default |
| **`bulk-transfer`** (`10803` ex. / MTE) | `0.20` | `0.05` | **`0.45`** | `0.10` | `0.20` | Maximizes goodput & respects metered cost |

```text
Score(i) = w_health*Q_health(i) + w_lat*Q_lat(i) + w_cap*Q_cap(i) + w_load*Q_load(i) + w_cost*P_cost(i)
```
*(All weights sum to `1.00` per profile. No bandwidth-guarantee claim without OS traffic shaping.)*

## 3. Deterministic Edge-Case Behavior
| Scenario | Deterministic Outcome |
|---|---|
| `0` eligible paths | Returns `ErrNoEligiblePath` with per-interface rejection reasons |
| `1` eligible path | Selects it (single-path mode; UI indicates no redundancy) |
| Preferred path unavailable | Selects next highest-scoring eligible path (unless hard-pinned → `ErrPolicyRejected`) |
| High-speed / high-latency vs. low-speed / idle | `interactive` favors low-latency idle path; `bulk-transfer` favors high-goodput path |
| Metered connection | Blocked for `bulk-transfer` unless `allow_bulk_on_metered=1`; penalized (`P_cost=0.15`) for interactive/balanced |
| All observations stale (`UNKNOWN`) | Neutral `0.50` scores; deterministic tie-breaker selects preferred priority → lowest `activeLeases` → lexicographic `InterfaceID` |
| `PolicyRevision` bump | Pending leases on invalidated paths revoked immediately; active flows drain cleanly |
| Tie-breaking & hysteresis | Require `ΔScore >= 0.05` (or `>= 5` health pts) to switch current sticky preference for identical workload class |
| Starvation prevention | `w_load` term penalizes saturated paths; `MOD-10` caps global slots per workload class so bulk transfers cannot starve interactive SOCKS5 flows |

## 4. Adaptive Multipath Segment Scheduling (Inside `internal/transfer`, Uses Shared Leases)

### Candidate Comparison
| Algorithm | Behavior | Weakness |
|---|---|---|
| Single best path | All segments on top path | Zero aggregation |
| Round Robin (RR) | Equal rotation | Slow link stalls completion (head-of-line tail) |
| Weighted RR (WRR) | Fixed ratio from prior estimate | Fails to adapt when RTT/congestion shifts |
| **Adaptive Earliest Completion (ECT)** | Assigns next segment to path minimizing estimated finish time | Needs clean handling of unmeasured paths & setup overhead |

### Refined ECT Formula (`PR-04` — Engineering Adaptation, Not Claimed Novel)
Original candidate: `ECT_i = H_i + (Q_i + S) / G_i`.
**Refinement to eliminate double-counting and clarify sequential worker semantics:**
- **One sequential TLS 1.3 worker per path per transfer:** Workers process **1 segment at a time** (no app-layer multiplexing in MVP).
- **Setup overhead `H_i`:** Paid **once** when opening a worker, **not** per segment — `H_i = 0` for an already-connected warm worker; `H_i = RTT_i + T_tls_est` (provisional `2 * RTT_i` if `T_tls_est` unknown) **only** for a cold worker.
- **Effective goodput `G_i`:** Measured end-to-end from **segment dispatch to durable `SEGMENT_ACK`** (`fsync` + SQLite `FULL` commit included automatically; **never** add a separate DB/fsync constant on top of `G_i`). Ages back to `nil` after **`60 s`** idle so stale throughput never dominates.
- **`Q_i`:** Exact remaining unacknowledged bytes queued/in-flight on worker `i` for **this transfer only** (zero double-counting with `S` or global proxy bytes; proxy contention reflects naturally via measured `G_i` and `MOD-10` caps).
- **Bounded exploration (`G_i == nil`):** Allow **at most 1 probe segment** per unmeasured eligible path (idle unmeasured paths first) to learn `G_0`. Failed exploration applies exponential backoff (`5 s`, `15 s`, `30 s`, capped at `60 s`) before retrying an unmeasured path.
- **Deterministic tie-breaking:** When `|ECT_i - ECT_j| <= 1 ms`, break ties by lowest `SRTT_i`, then lexicographic `InterfaceID`.
- **Receiver bottleneck guard:** Track aggregate receiver ACK rate; cap total concurrent workers globally so adding paths stops helping once receiver disk/CPU saturates.
- **Complexity:** `O(P)` per segment dispatch (`P` = leased paths, typically 2–4).
