# NetWeave Orchestration — Product Scope & Feasibility Baseline

**Document ID:** `NW-REQ-SCOPE-01`<br>
**Phase:** 01.1 — Requirements Engineering, Scope Validation, and Documentation<br>
**Baseline Commit:** `5cc93cf83f121f2e0916fdfae30c4b6e3652c632`<br>
**Development Window:** 60 calendar days (single primary developer)<br>
**Target Platforms:** Microsoft Windows 10/11 (`amd64`) and native Linux, including Kali Linux (`amd64`)<br>
**Repository Visibility:** Public (no secrets, personal paths, or host-specific network addresses permitted)<br>
**Implementation Status:** Phase 01.1 documentation only. **Phase 02 production implementation is on HOLD.**

---

## 1. Product Purpose & Core Engines

NetWeave Orchestration is a desktop-first, hardware-independent multi-interface network monitoring, workload-aware traffic steering, and application-layer multipath file transfer platform. It operates purely on OS-exposed network interfaces (Wi-Fi, Ethernet, USB tethering, cellular modems) without vendor, chipset, or interface-name lock-in.

```mermaid
flowchart LR
    UI["Desktop UI<br/>(Wails v3 + Svelte 5 + ECharts)"]
    NIE["Network Intelligence Engine<br/>(Discovery, Metrics, Health)"]
    TOE["Traffic Orchestration Engine<br/>(Profiles, Scheduler, SOCKS5)"]
    MTE["Multipath Transfer Engine<br/>(Segments, TLS 1.3, SHA-256)"]
    PS["Persistence<br/>(SQLite WAL)"]
    OS["Platform Providers<br/>(Windows IP Helper / Linux Netlink)"]

    UI <--> NIE
    UI <--> TOE
    UI <--> MTE
    NIE --> TOE
    NIE --> MTE
    NIE <--> OS
    TOE <--> OS
    MTE <--> OS
    NIE --> PS
    TOE --> PS
    MTE --> PS
```

| Core Engine | Primary Responsibility | Verified Baseline Today |
|---|---|---|
| **Network Intelligence Engine (NIE)** | Dynamic interface discovery, classification, identity, hot-plug handling, passive counters, active probes (RTT/jitter/loss/DNS/reachability), health scoring, degradation/recovery detection | `P01` experiment read-only snapshot verified on Windows 11 (`5cc93cf`); production `NIE` package **not implemented**; Linux runtime **unverified** |
| **Traffic Orchestration Engine (TOE)** | Explicit workload profiles (`latency-sensitive`, `balanced`, `bulk-transfer`), policy rules, metered-network controls, adaptive path selection for **new** connections, explicit local proxy, explainable decisions | **Not implemented** (design only; blocked on `P02`–`P04` egress proof) |
| **Multipath Transfer Engine (MTE)** | File segmentation, concurrent interface-bound TCP workers, adaptive scheduling, ACK/retry/reassignment, ordered reassembly, SHA-256 verification, pause/resume/cancel, persistent recovery, TLS 1.3 authenticated peer receiver | **Not implemented** (design only; requires controlled receiver endpoint) |

Supporting subsystems: Desktop UI, Application Lifecycle, Persistence (SQLite), Security & Confinement, Platform Abstraction (`windows`/`linux`), Diagnostics, and Runtime State Management.

---

## 2. Explicit Scope Boundaries

### 2.1 Mandatory (In-Scope Baseline)
- Windows 10/11 and native Linux (including Kali Linux) execution.
- Wi-Fi, Ethernet, and USB tethering discovery when exposed by the OS (no adapter-specific code).
- Real-time passive network monitoring plus bounded active probes to configured endpoints.
- **Workload-aware, policy-constrained selection** of **new** outbound connections with explainable decision logs across three configurable local **SOCKS5 TCP CONNECT** listeners sharing a single scheduling engine: example ports `10801` (`latency-sensitive`/interactive), `10802` (`balanced`), and `10803` (`bulk-transfer`) — ports are configurable examples, not hardcoded values.
- **Explicit application opt-in:** Applications select a workload profile by pointing to the corresponding local listener port (e.g., `curl --socks5-hostname 127.0.0.1:10803 ...`); built-in managed transfers submit workload metadata directly to the scheduler. NetWeave does **not** claim transparent classification of arbitrary browser activities.
- Secure application-layer multipath file transfer to a compatible NetWeave receiver over **TLS 1.3** with **SHA-256** verification, pause/resume/cancel, and crash recovery.
- Desktop dashboard (Wails v3 + Svelte 5 + JS + Apache ECharts) and persistent SQLite metadata.

### 2.2 Explicit Non-Goals (Do Not Promise)
- **No transparent system-wide traffic interception** (no WFP callouts, TUN/TAP drivers, or `iptables`/`nftables` hijacking in v1).
- **No arbitrary encrypted workload classification** (no deep packet inspection of TLS payloads; classification uses explicit user/application profiles and destination/port hints only).
- **No established TCP connection migration** (existing TCP flows cannot move across interfaces mid-stream without native MPTCP or a relay; failover applies to **new** connections or **unacknowledged transfer segments**).
- **No unconditional bandwidth-aggregation guarantee** (combined throughput depends on independent upstream links, shared bottlenecks, receiver limits, Wi-Fi contention, and RTT skew).
- **No unauthorized OS routing, DNS, firewall, metric, or registry modifications.**

### 2.3 Stretch Scope (Only After Mandatory MVP Passes)
| Feature | Prerequisite / Rationale |
|---|---|
| HTTP Range-based multipath downloads | Remote HTTP server must support `Accept-Ranges: bytes` and consistent `ETag`/`Last-Modified` |
| HTTP CONNECT proxy compatibility | Secondary helper for legacy WinINET/HTTP-only clients after SOCKS5 works |
| Shared bottleneck estimation | Requires multi-uplink controlled experiments (`P02`–`P04`+) and statistical correlation |
| Advanced monitoring analytics | Long-horizon trend charts beyond live/short-window telemetry |
| Additional scheduling algorithms | Baseline ships weighted health/latency/cost scoring first |
| Independent QUIC transport | Separate transport adapter; not required to prove multipath file transfer contribution |

### 2.4 Deferred Scope (Explicitly Out of 60-Day Window)
Native MPTCP (`IPPROTO_MPTCP` — Linux-only, absent from Winsock), Multipath QUIC, transparent system-wide routing, custom virtual network drivers (NDIS/Wintun/TUN), machine-learning schedulers, and cloud relay infrastructure.

---

## 3. Proxy Protocol Selection: SOCKS5 TCP CONNECT vs. HTTP CONNECT

| Dimension | **SOCKS5 TCP CONNECT (RFC 1928)** | HTTP CONNECT (RFC 9110) |
|---|---|---|
| Protocol framing | Compact binary header (~150–250 LoC in Go); minimal parsing ambiguity | Text HTTP/1.1 framing; header folding, smuggling, status/body edge cases |
| Address & DNS control | Explicit `ATYP`: `0x01` (IPv4), `0x04` (IPv6), `0x03` (domain name for **proxy-side DNS**) — lets clients prevent DNS leaks or delegate DNS cleanly | Authority string `host:port`; proxy always receives hostname unless client pre-resolves |
| Client ecosystem | `curl --socks5-hostname`, Firefox/Chrome `--proxy-server=socks5://`, `git`, SSH `ProxyCommand`, Go `x/net/proxy` | Better native compatibility with Windows WinINET/system proxy dialogs and corporate HTTP tooling |
| Auth & loopback safety | Simple RFC 1929 user/pass option or loopback-only no-auth | Basic/Digest header handling |
| UDP support | Defined in RFC 1928 (`UDP ASSOCIATE`), **deferred** for v1 | Not supported |
| 60-day implementation risk | **Low** | Low–Medium |

**Decision:** Adopt **`SOCKS5 TCP CONNECT` (RFC 1928)** as the **sole mandatory proxy protocol** for the 60-day baseline, supporting `ATYP` `0x01`, `0x03`, and `0x04` (with `UDP ASSOCIATE` explicitly rejected with reply code `0x07 Command not supported`). List `HTTP CONNECT` as a **Stretch** enhancement only for clients that cannot speak SOCKS5. Document clearly in user guides that applications must opt in to the proxy (no transparent interception).

---

## 4. Technology Stack Verification (Authoritative Baseline)

No new dependencies are installed in Phase 01.1. The table records compatibility verified from official docs and Phase 0A records:

| Component | Baseline Version | Verification Source & Compatibility Notes | Status |
|---|---|---|---|
| Go | `1.27.5` | Official Go toolchain; satisfies Wails v3 (`Go 1.26+`) | Verified (Windows) |
| `golang.org/x/sys` | `v0.49.0` | Sole active direct dependency in root `go.mod` (`P01`) | Verified (Windows) |
| Wails v3 | `v3.0.0` | Requires Go `1.26+`; Windows uses WebView2 (`CGO=0` or `1`); **Linux default requires CGO + `build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev`** (`-tags gtk3` legacy fallback slated for removal in `v3.1`) | Windows verified; **Linux untested** |
| Svelte / Vite / ECharts | `5.63.0` / `8.4.5` / `6.1.0` | Plain JS (no TypeScript); historically validated in retired `EXP04`–`EXP05` (removed from active tree) | Historical Windows PASS |
| `modernc.org/sqlite` | `v1.64.0` (planned re-add) | Pure Go (`CGO_ENABLED=0`); **single-writer constraint** requires WAL + `busy_timeout` + `SetMaxOpenConns(1)` write pool + `BEGIN IMMEDIATE` to prevent `SQLITE_BUSY` | Historical Windows PASS |
| Windows Networking | IP Helper API + Winsock | `GetAdaptersAddresses`, `GetIfEntry2Ex`, `IP_UNICAST_IF` (network byte order), `IPV6_UNICAST_IF` (host byte order), `NotifyIpInterfaceChange` | `P01` verified; binding pending `P03` |
| Linux Networking | Netlink / `sysfs` / sockets | `rtnetlink`, `/sys/class/net`, **`SO_BINDTODEVICE`** (unprivileged **one-shot bind** on unbound sockets since Linux `5.7`; rebind/unbind requires `CAP_NET_RAW`) | **Unverified on native Linux** |
| Transport / Crypto | Go stdlib `crypto/tls`, `crypto/sha256` | Enforce TLS 1.3 minimum (`MinVersion: tls.VersionTLS13`) for peer transfer channel; SHA-256 end-to-end check | Standard library |
| Concurrency | Modular monolith | Goroutines, bounded channels, `context.Context`, explicit ownership | Standard library |

---

## 5. 60-Day Scope Feasibility & Minimum Viable Product (MVP)

**Realistic Assessment:** Implementing all 66 functional requirements **plus** native Linux runtime validation **plus** 3-physical-uplink testing **plus** a full polished desktop UI by **one developer learning Go** within **60 calendar days** is **HIGH RISK**.

To protect the MCA academic research contribution (hardware-independent intelligence + explainable adaptive orchestration + verified multipath segmented transfer with failover/recovery), apply the following **MVP Core vs. Cut-Line**:

| Tier | Capabilities Included | Action If Schedule Slips |
|---|---|---|
| **MVP Core (Non-Negotiable)** | Corrected `P01` + hot-plug; passive throughput + active RTT/loss/reachability probes; health scoring; 3 workload profiles; explainable path selection; Windows (`P03`–`P04` verified) + Linux `SO_BINDTODEVICE`; **SOCKS5 TCP CONNECT** proxy; TLS 1.3 authenticated multipath segmented TCP transfer (`10 MB`, `100 MB`, `1 GB` streaming) with SHA-256, ACK, reassignment, pause/resume/crash recovery; SQLite WAL persistence; clean functional desktop dashboard | **Never cut** — forms the core thesis contribution |
| **MVP De-scoped If Behind** | Full `1 GB` multi-run soak suite (keep 1 verified `1 GB` run + repeated `10 MB`/`100 MB`); 3rd physical adapter requirement (validate 2 physical uplinks + 1 simulated/loopback unit test); rich historical analytics charts (keep live + 5-min window); installer packaging (`msi`/`.deb`); `HTTP CONNECT` | Trim first in Days 45–55 if behind |
| **Post-Day-60** | All Stretch and Deferred items (§2.3–§2.4) | Explicitly documented as future work |

### 5.1 Early Feasibility Milestone Gates
- **Day 6:** Architecture freeze (`Phase 01.2` + `Phase 01.3` contracts locked; early scope-cut review if open risks block design).
- **Day 18:** Interface management and binding feasibility (`NIE` + `NB`; run `P02`–`P04` and native Linux binding as early as hardware permits — missing hardware recorded explicitly as a **blocked physical acceptance gate**).
- **Day 31:** Scheduling and proxy (`TOE` + 3-listener SOCKS5 TCP CONNECT + loopback tests; trigger early scope trim if behind).
- **Day 41:** Secure transfer engine (`MTE` + TLS 1.3 receiver + durable crash recovery + `10 MB`/`100 MB`/`1 GB`).
- **Day 47:** Feature freeze (desktop UI integration + diagnostics + Linux/Kali runtime verification; no new features after Day 47).
- **Day 55:** Release candidate (full acceptance matrix, soak/coverage/security gates).
- **Day 60:** Final delivery (benchmark honesty review, thesis documentation freeze).

*Scope-reduction rule:* Scope-cut decisions are evaluated at **every milestone gate** (Days 6, 18, 31, 41) rather than deferred entirely to Days 45–55. Native Linux runtime and `P02`–`P04` physical binding experiments are scheduled at the earliest available opportunity; unavailable hardware is logged as a **blocked physical acceptance gate** without falsifying completion.

---

## 6. Critical Feasibility Risk Register

| Risk ID | Risk Description | Impact | Mitigation | Requires `P02`–`P04`? |
|---|---|---|---|---|
| **RSK-01** | Actual packet egress differs from bound `LocalAddr` (weak-host/metric leak) | **High** | Verify with 3 orthogonal signals (socket, `GetIfEntry2` counters, filtered `tshark`) | **Yes (`P03`–`P04`)** |
| **RSK-02** | Windows vs. Linux privilege divergence (`IP_UNICAST_IF` vs. `SO_BINDTODEVICE` one-shot on Linux 5.7+; rebind needs `CAP_NET_RAW`) | **Medium** | Never reuse/rebind sockets across interfaces; create fresh sockets per binding | **Yes** + Linux run |
| **RSK-03** | Interface-specific DNS leaks via OS default resolver | **High** | Resolve via explicit interface-bound UDP/TCP DNS dialer where possible; otherwise pass pre-resolved IPs and label OS-resolver fallback honestly | **Yes (`P03`)** |
| **RSK-04** | Overlapping IPv4 subnets (e.g., two routers both using `192.168.1.0/24`) | **High** | Detect duplicate gateway/subnet prefixes, warn user, mark ambiguity rather than silently misrouting | **Yes (`P02`)** |
| **RSK-05** | IPv4/IPv6 asymmetry (`Ipv6IfIndex=0`, dual-stack Happy Eyeballs bypassing binding) | **Medium** | Dial explicit `"tcp4"`/`"tcp6"` per candidate path; mark unavailable family `NOT TESTED` | **Yes (`P03`)** |
| **RSK-06** | VPN, virtual, and Npcap loopback adapters masquerading as physical uplinks | **High** | Preserve `P01` kernel-flag + exception rules; exclude loopback/virtual/uncertain by default | Verified in `P01`; retest with VPN |
| **RSK-07** | USB tethering identification uncertainty (often reports as RNDIS/Ethernet `IfType=6`) | **Medium** | Never guess tether solely from `IfType`; expose override/profile tag and preserve uncertainty | **Yes (`P02`)** |
| **RSK-08** | Adapter replacement & unstable identifiers (`ifIndex`, name, randomized MAC) | **Medium** | Track composite host identity (Windows LUID/InterfaceGUID, Linux `ifindex`/sysfs path) + user profile mapping | Partial (`P01` done) |
| **RSK-09** | NAT / CGNAT blocking inbound peer receiver connections | **High** | Require directly reachable/port-forwarded LAN/VM receiver (cloud relay is **Deferred**) | **Yes (`P02`)** |
| **RSK-10** | Applications ignoring explicit SOCKS5 proxy settings (or leaking DNS) | **Medium** | Document per-app setup (`--socks5-hostname`); never promise transparent steering | No (design limit) |
| **RSK-11** | Shared upstream bottleneck (e.g., Wi-Fi + Ethernet behind same ISP line) | **High** | Measure shared egress IP in `P02`; warn when paths share upstream fate; never promise speedup | **Yes (`P02`)** |
| **RSK-12** | Metered cellular/tethered data depletion | **Medium** | Support explicit `metered` flag + policy blocking bulk workloads unless overridden | No |
| **RSK-13** | Transfer crash/interruption leaving corrupt or partial output | **High** | Write to staged temp file, fsync checkpoints, atomic rename **only** after full SHA-256 pass | No (fault injection) |
| **RSK-14** | Receiver path traversal / unauthorized file overwrite / unauthenticated sender | **Critical** | Canonicalize root confinement (`filepath.Clean` + relative prefix check), reject symlinks/`..`, TLS 1.3 + auth token/mTLS | No (unit/sec tests) |
| **RSK-15** | Concurrent SQLite `SQLITE_BUSY` locking errors under telemetry + transfer writes | **Medium** | Separate read pool + `SetMaxOpenConns(1)` write pool, WAL mode, `busy_timeout`, `BEGIN IMMEDIATE` | No (stress test) |
| **RSK-16** | Resource exhaustion (unbounded goroutines, proxy sockets, telemetry buffers, 1 GB RAM load) | **High** | Bounded worker pools, bounded channels, streaming file I/O, per-connection caps | No (stress test) |
| **RSK-17** | Native Linux Wails v3 build dependency friction (GTK4/WebKitGTK 6.0 missing on older Debian/Kali bases) | **Medium** | Verify on target Kali/Ubuntu early; keep headless Go core decoupled from Wails UI | Linux run required |

---

## 7. Open Architectural Decisions for Phase 01.2

1. Exact controlled test endpoint topology for `P02`–`P04` and multipath receiver demos (LAN peer vs. VM).
2. Transfer peer authentication mode for v1 (pre-shared bearer token over TLS 1.3 vs. pinned self-signed mutual TLS certificates).
3. Canonical Wails v3 frontend binding regeneration workflow in CI/local dev (since `**/frontend/bindings/` is gitignored).
4. Exact reference machine specification and single-core vs. total-CPU normalization formula for `NFR-06`.
