# NetWeave Orchestration — Health Scoring Algorithm

**Document ID:** `NW-PROT-HLTH-01` | **Phase:** 01.6 | **Scope:** `MOD-07` (`internal/netintel`).

## 1. Hard Eligibility vs. Soft Health Score (Never Mix)
A path **must** pass all hard gates before its numerical score is considered:
1. Administrative state `Up` & operational link `Up`.
2. Non-virtual, non-loopback (excl. Npcap loopback), non-uncertain (`uncertain == false`).
3. Valid non-APIPA IP address matching target address family (`tcp4`/`tcp6`).
4. Gateway present (`hasGateway == true`) or directly reachable destination.
5. Allowed by user policy (`mode != 'deny'`).

A disconnected, forbidden, or unsupported path **never** becomes eligible regardless of score.

## 2. Normalized Quality Sub-Scores (`[0, 1]`, Higher = Better)
Provisional ceilings (configurable): `RTT_max = 300 ms`, `Jitter_max = 100 ms`, `Loss_max = 25%`.
- `S_rtt = clamp(1 - SRTT / RTT_max, 0, 1)` (if `nil`, omit & renormalize weights over available metrics)
- `S_jit = clamp(1 - J / Jitter_max, 0, 1)`
- `S_loss = clamp(1 - L / Loss_max, 0, 1)`
- `S_dns = 1.0` (bound OK), `0.7` (fallback OK), `0.3` (DNS failed — literal IPs still work), `nil` (unprobed)

**Composite Health Score (`0–100`):**
```text
HealthScore = 100 * (w_rtt*S_rtt + w_jit*S_jit + w_loss*S_loss + w_dns*S_dns) / sum(active weights)
```
Provisional weights: `w_rtt = 0.40`, `w_jit = 0.15`, `w_loss = 0.35`, `w_dns = 0.10`.
If **all** probe metrics are missing/stale → `HealthScore = nil` and state = **`UNKNOWN`**.

## 3. State Machine & Hysteresis Transitions

```text
function evalHealth(prev, m, failStreak, okStreak):
    if m.stale or (m.srtt == nil and m.loss == nil):
        return UNKNOWN, nil
    if failStreak >= 3 or m.reachable == false:
        return DOWN, 0
    score = weightedNormalizedScore(m)
    switch prev:
        case DOWN, UNKNOWN:
            if okStreak >= 2 and score >= 50: return HEALTHY, score
            if okStreak >= 1: return RECOVERING, score
            return prev, score
        case RECOVERING:
            if failStreak >= 1: return DOWN, 0
            if okStreak >= 2 and score >= 65: return HEALTHY, score
            if okStreak >= 2: return DEGRADED, score
            return RECOVERING, score
        case HEALTHY:
            if score < 55: return DEGRADED, score   # enter DEGRADED below 55
            return HEALTHY, score
        case DEGRADED:
            if score >= 65: return HEALTHY, score   # 10-point hysteresis deadband
            return DEGRADED, score
```
*Worked example:* `SRTT = 30 ms` (`S_rtt=0.90`), `J = 10 ms` (`S_jit=0.90`), `L = 0%` (`S_loss=1.00`), `DNS = 1.0` → `100*(0.40*0.90 + 0.15*0.90 + 0.35*1.00 + 0.10*1.00) = 94.5` (`HEALTHY`).
If `SRTT = 180 ms` (`0.40`), `J = 50 ms` (`0.50`), `L = 10%` (`0.60`), `DNS = 0.7` → `100*(0.16 + 0.075 + 0.21 + 0.07) = 51.5` (`HEALTHY → DEGRADED`).
*Passive-only link:* zero traffic never increments `failStreak` or forces `DOWN`.
