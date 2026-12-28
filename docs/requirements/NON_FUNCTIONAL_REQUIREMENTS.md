# NetWeave Orchestration — Non-Functional Requirements

**Document ID:** `NW-REQ-NFR-01`<br>
**Phase:** 01.1 — Requirements Engineering<br>
**Baseline Commit:** `5cc93cf83f121f2e0916fdfae30c4b6e3652c632`

> **Evidence legend:** `VERIFIED` = experimentally demonstrated on Windows 11 in Phase 0A/`P01`. `HISTORICAL` = measured in retired `EXP04`/`EXP05` (not active code). `DESIGN TARGET` = planned engineering goal pending Phase 02+ measurement. **No combined bandwidth speedup is guaranteed without independent upstream paths and controlled receiver limits.**

---

## 1. Critical Revisions to Proposed Targets

Several initially proposed numeric targets were ambiguous or unmeasurable as stated and have been refined below:

| Proposed Target | Issue Identified | Revised Definition |
|---|---|---|
| "At least 3 concurrent network interfaces" | Host currently has **1** active physical uplink (`Wi-Fi`); physical validation requires extra hardware | Support `>= 3` simultaneous logical/physical interfaces in engine design & tests; physical acceptance allows **2 distinct physical uplinks + 1 simulated/virtual test fixture** until a 3rd physical adapter is available |
| "Idle backend CPU < 5%" | Ambiguous on multi-core CPUs (5% of 16 logical cores = 80% of 1 core!) | **`< 5%` of a single logical CPU core** (`~0.3%` total on 16-core host) averaged over 60 s idle with `1 s` passive sampling |
| "Idle backend memory < 100 MB" | Did not distinguish Go daemon from WebView2/WebKitGTK browser engine | **`< 100 MB` RSS for the Go backend process alone** (browser WebView renderer memory measured and reported separately) |
| "Path failure detection within 5 s" | Impossible from passive byte counters alone (an idle link sends 0 bytes!) | **`<= 5 s` under controlled active-probe conditions** (e.g., `1 s` probe cadence, 3 missed probes + timeout); passive-only mode reports `staleness`, not false outage |
| "Overall coverage >= 70%" | Thin Win32/Netlink syscall wrappers and `main()` inflate denominator without unit-test ROI | **`>= 80%` on core deterministic logic** (classifier, correlator, scheduler, segmenter, policy, state machine) and **`>= 70%` across non-OS-wrapper Go packages** (excluding `cmd/` entrypoints and OS syscall bindings tested via live integration) |
| "Test files of 10 MB, 100 MB, 1 GB" | Unspecified RAM constraint — naive buffering breaks `NFR-07` on 1 GB | All three sizes must **stream from disk** with bounded per-worker buffers (constant memory profile regardless of file size) |

---

## 2. Non-Functional Requirements Catalogue (`NFR-01` – `NFR-16`)

### `NFR-01` — Multi-Interface Concurrency
- **Category:** Scalability / Hardware Independence | **Priority:** Must
- **Description:** Core engines shall concurrently track, evaluate, and dispatch across at least `3` simultaneous network interfaces without hard-coded adapter limits or vendor-specific branching.
- **Measurement Condition:** Automated integration test with 3+ mock/loopback interfaces; physical acceptance with 2+ real uplinks (3rd physical adapter optional when hardware unavailable).
- **Acceptance Criterion:** Zero panics, races, or cross-interface state bleed across 3 concurrent interfaces.
- **Target Phase:** Phase 02 (`P02`–`P04` for physical) | **Evidence Status:** `DESIGN TARGET` (`P01` enumerates 6–7 Windows interfaces read-only).

### `NFR-02` — Dashboard Telemetry Refresh Cadence
- **Category:** Responsiveness | **Priority:** Should
- **Description:** Live telemetry snapshots delivered to the desktop UI shall refresh at a nominal `1 s` interval without stalling backend monitoring or blocking user input.
- **Measurement Condition:** Active desktop session on reference workstation with 3 interfaces and 1 active transfer.
- **Acceptance Criterion:** Median update interval `0.9–1.2 s`; slow UI consumers drop/coalesce stale frames rather than blocking collectors.
- **Target Phase:** Phase 02 (UI integration) | **Evidence Status:** `HISTORICAL` (retired `EXP05` achieved `1 s` cadence on Windows).

### `NFR-03` — Hot-Plug Interface Detection Latency
- **Category:** Responsiveness | **Priority:** Must
- **Description:** Interface additions, removals, and operational state transitions shall be detected within `<= 3 s` using native event APIs (Windows `NotifyIpInterfaceChange`, Linux `rtnetlink`).
- **Measurement Condition:** Plug/unplug Ethernet cable or USB tether during active monitoring; polling fallback (if event subscription unavailable) capped at `<= 5 s`.
- **Acceptance Criterion:** Transition appears in state store and event feed within `<= 3 s` on event-driven path (`<= 5 s` on fallback).
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET` (event hooks not yet implemented).

### `NFR-04` — Controlled Path Failure Detection Latency
- **Category:** Reliability | **Priority:** Must
- **Description:** Under configured active probing (`1 s` interval, bounded timeout), loss of reachability to a controlled test endpoint shall mark the path `DEGRADED`/`DOWN` within `<= 5 s`.
- **Measurement Condition:** Disconnect secondary uplink or block test endpoint port during active probe loop; passive-only links must not emit false `DOWN` solely from zero traffic.
- **Acceptance Criterion:** Failure transition recorded `<= 5 s` after fault injection; zero false positives during 5 minutes of healthy idle connectivity.
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET`.

### `NFR-05` — Scheduler Re-Evaluation Cadence & Stability
- **Category:** Performance / Stability | **Priority:** Must
- **Description:** The scheduler shall re-evaluate candidate path scores every `1–2 s` (or immediately on `PATH_DOWN`/`INTERFACE_REMOVED`) with hysteresis/cooldown thresholds to avoid oscillation.
- **Measurement Condition:** Controlled RTT oscillation (`±10 ms`) over 60 s must not cause rapid back-and-forth flipping for identical workloads.
- **Acceptance Criterion:** Re-evaluation executes within `1–2 s` (`< 10 ms` compute per tick); hysteresis suppresses flapping within configured deadband.
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET`.

### `NFR-06` — Idle Backend CPU Utilization
- **Category:** Efficiency | **Priority:** Must
- **Description:** When running discovery, passive polling (`1 s`), and UI idle state with zero active transfers or aggressive probes, the Go backend shall consume **`< 5%` of one logical CPU core**.
- **Measurement Condition:** 60-second average after 15 s warm-up on reference multi-core Windows/Linux workstation (explicitly log core count and active probe rate).
- **Acceptance Criterion:** Normalized single-core CPU `< 5%` (WebView renderer reported separately).
- **Target Phase:** Phase 02 | **Evidence Status:** `HISTORICAL` (retired `EXP05` total process incl. WebView2 measured `0.65%–0.94%` on 16 cores; Go-only retest required).

### `NFR-07` — Idle Backend Memory Footprint
- **Category:** Efficiency | **Priority:** Must
- **Description:** Idle Go backend Resident Set Size (RSS) shall remain **`< 100 MB`** and show no monotonic growth over a 30-minute soak (bounded telemetry ring buffers).
- **Measurement Condition:** Reference host, zero active transfers, steady `1 s` monitoring; during `1 GB` file transfer, backend memory must stay bounded (`<= 200 MB` target, independent of file size).
- **Acceptance Criterion:** Idle RSS `< 100 MB`; 30-minute drift `< 10 MB`; `1 GB` transfer uses streaming I/O (never buffers full file in RAM).
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET`.

### `NFR-08` — End-to-End File Integrity
- **Category:** Correctness / Reliability | **Priority:** Must
- **Description:** Every completed multipath transfer shall pass exact **SHA-256** digest equality between sender manifest and reassembled receiver file before being promoted out of staging.
- **Measurement Condition:** Normal, interrupted, resumed, and fault-injected transfers.
- **Acceptance Criterion:** 100% bit-for-bit SHA-256 match on completed files; corrupted transfers fail visibly and never overwrite final destination path.
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET`.

### `NFR-09` — Transfer Scale Matrix
- **Category:** Performance / Scalability | **Priority:** Must
- **Description:** The Multipath Transfer Engine shall reliably transfer, pause/resume, and verify files of **`10 MB`**, **`100 MB`**, and **`1 GB`** (MVP fallback if time-constrained: repeated `10 MB`/`100 MB` + at least one complete `1 GB` run).
- **Measurement Condition:** Controlled sender/receiver over loopback and multi-uplink paths; record exact goodput, duration, CPU, peak RSS, and segment retries.
- **Acceptance Criterion:** All three file sizes complete with exact SHA-256 match and bounded peak memory.
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET`.

### `NFR-10` — Automated Test Coverage
- **Category:** Maintainability | **Priority:** Must
- **Description:** Deterministic core business logic (classification, correlation, policy, scoring, scheduling, segmentation, recovery state machine, SOCKS5 parser) shall achieve **`>= 80%` statement coverage**; overall non-entrypoint/non-raw-syscall Go packages shall achieve **`>= 70%`**.
- **Measurement Condition:** `go test -race -coverprofile=... ./...` (report core vs. overall separately; thin OS wrappers validated by integration tests).
- **Acceptance Criterion:** Targets met at Phase 02 milestone freeze; coverage regressions flagged in review.
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET` (`P01` currently `44.1%` overall; `correlateInterfaces` `96.8%`, `fetchAdaptersAddresses` `86.2%`, `classifyInterface` `80.0%`).

### `NFR-11` — Data Race Freedom
- **Category:** Concurrency Safety | **Priority:** Must
- **Description:** All Go packages and test suites shall pass with zero data races detected by Go's `-race` detector.
- **Measurement Condition:** `CGO_ENABLED=1 go test -race -count=1 ./...` on Windows (MinGW-w64 GCC) and Linux (`gcc`).
- **Acceptance Criterion:** Exit code `0`, zero `WARNING: DATA RACE` reports.
- **Target Phase:** Ongoing (`P01`–Phase 02) | **Evidence Status:** `PARTIAL` (`P01` experiment `VERIFIED` on Windows 11 `5cc93cf`; production packages not yet built; Linux runtime `UNVERIFIED`).

### `NFR-12` — Bounded Resources & Backpressure
- **Category:** Robustness | **Priority:** Must
- **Description:** All event queues, telemetry ring buffers, active probe workers, SOCKS5 concurrent sessions, transfer workers, and SQLite write queues shall have explicit configurable upper bounds.
- **Measurement Condition:** Burst/overload unit tests (e.g., slow UI, flood of proxy dials, rapid interface churn).
- **Acceptance Criterion:** No unbounded goroutine or memory growth; excess load applies documented drop/coalesce/reject backpressure cleanly.
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET`.

### `NFR-13` — Zero Unauthorized OS Network Modifications
- **Category:** Safety / Compliance | **Priority:** Must
- **Description:** NetWeave shall never modify system routing tables, DNS settings, firewall rules, interface metrics, adapter power/link settings, or Windows registry networking keys without an explicit, separately approved privileged operation.
- **Measurement Condition:** Before/after snapshot diff of OS routes (`Get-NetRoute` / `ip route`), DNS, and firewall rules during acceptance runs.
- **Acceptance Criterion:** Exact diff is empty across all standard monitoring, SOCKS5 proxy, and multipath transfer workflows.
- **Target Phase:** Ongoing | **Evidence Status:** `PARTIAL` (`P01` experiment `VERIFIED` on Windows 11; production packages pending; Linux runtime `UNVERIFIED`).

### `NFR-14` — Cross-Platform Buildability & Graceful Degradation
- **Category:** Portability | **Priority:** Must
- **Description:** Codebase shall cleanly compile for both `windows/amd64` and `linux/amd64` using OS build tags (`//go:build windows`, `//go:build linux`, `//go:build !windows && !linux`). Unsupported OS-specific features shall emit explicit unavailable states rather than crashing or fabricating data.
- **Measurement Condition:** Native builds and runtime checks on Windows 11 and native Linux/Kali Linux; headless core remains buildable without GTK/WebKitGTK.
- **Acceptance Criterion:** Windows and native Linux builds and runtime tests pass with zero stub-as-real reporting.
- **Target Phase:** Phase 02 | **Evidence Status:** `PARTIAL` (Windows verified; `P01` cross-compiles for `linux/amd64` only — native Linux runtime **unverified**).

### `NFR-15` — Security & Data Confinement
- **Category:** Security | **Priority:** Must
- **Description:** Peer transfer channel requires **TLS 1.3 minimum** (`MinVersion: tls.VersionTLS13`) and peer authentication; receiver strictly confines writes inside configured root directory (blocking `..`, absolute paths, and symlink escapes); SOCKS5 proxy binds to loopback (`127.0.0.1`/`::1`) by default; logs and SQLite redact secrets/tokens and pass `govulncheck`.
- **Measurement Condition:** Negative security tests (TLS 1.2 rejection, unauthenticated request, `../` traversal, symlink escape, non-loopback warning, `govulncheck ./...`).
- **Acceptance Criterion:** 100% of negative security tests reject unauthorized operations; `0` known vulnerabilities in `govulncheck`.
- **Target Phase:** Phase 02 | **Evidence Status:** `PARTIAL` (`govulncheck` clean on `P01`; transfer/proxy controls pending Phase 02).

### `NFR-16` — Honest Throughput & Performance Reporting
- **Category:** Academic Integrity / Observability | **Priority:** Must
- **Description:** NetWeave shall report single-path baselines alongside multi-path measurements, explicitly flagging shared bottlenecks, RTT skew, and negotiated-link-rate vs. measured-goodput distinctions. **No marketing or unqualified guarantee of summed bandwidth shall be claimed.**
- **Measurement Condition:** Benchmark reports comparing Path A alone, Path B alone, and Path A+B combined to the same controlled receiver.
- **Acceptance Criterion:** Reports distinguish observed goodput, interface byte rate, negotiated PHY speed, and upstream bottleneck limits; regressions are reported candidly.
- **Target Phase:** Phase 02 | **Evidence Status:** `DESIGN TARGET`.
