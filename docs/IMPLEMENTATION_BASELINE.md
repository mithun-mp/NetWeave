# NetWeave Orchestration — Frozen v1 Implementation Baseline

**Document ID:** `NW-FREEZE-BASE-01` | **Phase:** 01.7 (Final Design Freeze) | **Status:** **FROZEN FOR PHASE 02** (Design Only — No Production Code Implemented)<br>
**Repository:** Public GitHub repository (`main` branch; production baseline root `5cc93cf83f121f2e0916fdfae30c4b6e3652c632`)<br>
**Deadline:** `60` days · **Schedule Risk:** **`HIGH RISK`** · **Target OS:** Windows 10/11 & Native Linux (Kali/Ubuntu)

---

## 1. Authoritative Design Baseline Index

All baselines below are committed and synchronized with `origin/main`:

| Phase | Baseline | Commit | Primary Directory | Key Count |
|---|---|---|---|---|
| Day 01 | Production Root & Corrected P01 | `5cc93cf83f121f2e0916fdfae30c4b6e3652c632` | `.`, `docs/`, `experiments/p01_interface_identification/` | 23 files; P01-F01–F05 fixed |
| 01.1 | Product Requirements | `b5ac91f4b42b0bd86ddc51f7547af7a2cce3f3f7` | [docs/requirements/](requirements/PRODUCT_SCOPE.md) | 66 FRs (57M/8S/1C), 16 NFRs (15M/1S), 20 ACs |
| 01.2 | System Architecture & ADRs | `c6a472a68e4f0bd50079b01deb0569b0ee21bef0` | [docs/architecture/](architecture/SYSTEM_ARCHITECTURE.md), [docs/adr/](adr/README.md) | 9 packages, 9 ADRs, 6 `.mmd` + 1 SVG |
| 01.3 | Module Contracts & State | `b519299c9eeb8eef28d286fa08b2258dd7e5e361` | [docs/architecture/MODULE_CONTRACTS.md](architecture/MODULE_CONTRACTS.md) | 23 modules, 23 domain types, 9 FSMs, 15 err classes |
| 01.4 | Database Architecture | `46a87e0e684107878e16c97e755c276ca77000f2` | [docs/database/](database/DATABASE_ARCHITECTURE.md) | 10 desktop / 6 core `STRICT` tables, 14 tx contracts |
| 01.5 | DFDs & Runtime Workflows | `d5139e511a266489316e3c7a1a2f9ff62b4daa8d` | [docs/diagrams/](diagrams/README.md) | 9 processes (`P1`–`P9`), 26 flows, 29 `.mmd` + 2 SVGs |
| 01.6 | Algorithms, Protocol & Security | `9cf9feebbca25b546f552818d9add49bf9ee8d9b` | [docs/protocols/](protocols/TRANSFER_PROTOCOL.md) | 4 schedulers, 13 NWTP/1 msgs, 16 threats, 16 ATVs, 17 PTVs |

*(Historical note: retired UI experiments EXP01–EXP05 remain preserved only in local-only archive refs and external backup outside `origin/main`.)*

---

## 2. Approved v1 Product Scope Summary

**In-Scope (Mandatory MVP):**
- Hardware-independent interface discovery, classification, hot-plug handling, and passive/active network intelligence (Windows & native Linux).
- Shared single-authority traffic orchestration (`MOD-09`/`MOD-10`) across **3 loopback-only SOCKS5 TCP CONNECT listeners** (example ports `10801`/`10802`/`10803` for `interactive`, `balanced`, `bulk-transfer`) and managed transfers.
- Application-layer multipath file transfer (**NWTP/1** over independent **TLS 1.3 mTLS** connections with enrolled **Ed25519 SPKI pinning**), fixed `1 MiB` segments, `64 KiB` streaming buffers, per-segment + full-file SHA-256 verification, crash-safe resume, pause/cancel, and `os.Root`-confined receiver publishing.
- SQLite persistence (split `core` 6-table receiver schema + `desktop` 10-table schema), Wails v3 + Svelte 5 + ECharts desktop console, and headless receiver binary (`netweave-receiver`).

**Explicitly Out-of-Scope / Deferred:**
- Native MPTCP, Multipath QUIC, transparent system-wide routing/interception, custom kernel/virtual drivers, remote non-loopback SOCKS5 (RFC 1929 does not encrypt credentials), established TCP connection migration, ML scheduling, cloud relays, UDP ASSOCIATE / SOCKS BIND.

---

## 3. Frozen Technology Stack & Dependency Matrix

| Component | Frozen Version | License | Platform Support | Current Status | Phase 02 Gate |
|---|---|---|---|---|---|
| **Go** | `1.27.5` | BSD-3-Clause | Windows, Linux | Verified local (Windows) | Confirm Linux Go `1.26+` |
| **`golang.org/x/sys`** | `v0.49.0` | BSD-3-Clause | Windows, Linux | In `go.mod` & verified | Run `govulncheck` in CI |
| **`modernc.org/sqlite`** | `v1.64.0` (embeds SQLite **`3.54.1`**) | BSD-3-Clause | Windows, Linux (`CGO=0`) | Cached locally; **not yet in `go.mod`** | Runtime `SELECT sqlite_version()` (`>= 3.51.3`, patched WAL-reset) + WAL stress test |
| **Wails v3** | `v3.0.0` (CLI verified) | MIT | Win: WebView2; Linux: GTK4 + WebKitGTK 6.0 | CLI verified; **not yet in `go.mod`** | Scaffold & bind gen in Phase 08 |
| **Svelte** | `5.63.0` (JS, no TS) | MIT | Cross-platform WebView | Design frozen; **not yet installed** | Install & lock in Phase 08 |
| **Vite** | `8.4.5` | MIT | Cross-platform build | Design frozen; **not yet installed** | Install & lock in Phase 08 |
| **Apache ECharts** | `6.1.0` (modular imports) | Apache-2.0 | Cross-platform WebView | Design frozen; **not yet installed** | Install & lock in Phase 08 |
| **Local Tooling** | GCC `16.2.0-14.0.0-r3`, `gopls v0.25.0`, Delve `1.28.0`, `govulncheck v1.1.4`, `iperf3 3.22.2`, Wireshark/`tshark 5.0.1`, Node `v24.18.0`, npm `11.16.0`, WebView2 `159.0.4402.78`, Npcap (`AdminOnly=0`) | Various | Windows verified | Installed (see [DEPENDENCY_MATRIX.md](DEPENDENCY_MATRIX.md)) | Keep untouched unless CVE requires upgrade |

**Key Compatibility & Security Notes:**
- **SQLite WAL-reset bug:** `sqlite3.exe 3.50.6` CLI (used only for Phase 01.4 DDL syntax tests) is **unpatched** (`<= 3.51.2`). Production Go uses `modernc.org/sqlite v1.64.0` embedding SQLite `3.54.1` (patched since `3.51.3`, ref [SQLite WAL docs](https://www.sqlite.org/wal.html#the_wal_reset_bug)). Startup must verify `sqlite_version() >= 3.51.3` and refuse unpatched engines.
- **Wails v3 bindings:** `**/frontend/bindings/` is gitignored; builds must run `wails3 generate bindings` before frontend bundling.
- **Linux Wails v3:** Requires CGO + `build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev` (legacy `-tags gtk3` slated for removal in `v3.1`).
- **Go `os.Root`:** Available since Go `1.24`; still paired with basename allowlist, reserved-name/ADS filtering, and Windows reparse-point checks.

---

## 4. Final Frozen Repository Structure

```text
NetWeave/
├── cmd/
│   ├── netweave-desktop/        # Desktop Wails v3 entrypoint (composition root)
│   └── netweave-receiver/       # Headless TLS 1.3 NWTP/1 receiver entrypoint
├── internal/
│   ├── domain/                  # Dependency-neutral types, enums, IDs, errors (zero imports)
│   ├── app/                     # Composition root, lifecycle, startup/shutdown wiring
│   ├── diag/                    # Structured logging, redaction, diagnostic bundle export
│   ├── platform/                # OS adapters (Windows IP Helper/Winsock, Linux netlink/SO_BINDTODEVICE)
│   ├── store/                   # SQLite ownership, serialized writer, migrations (core + desktop)
│   ├── security/                # Ed25519 keys, TLS 1.3 VerifyConnection SPKI pin, os.Root fs confinement
│   ├── netintel/                # Discovery, passive/active measurement, health scoring, DNS probes
│   ├── orchestrator/            # Shared MOD-09/MOD-10 scheduler, lease pool, loopback SOCKS5 listeners
│   └── transfer/                # NWTP/1 framing, segment planner, Adaptive ECT, recovery engine
├── desktop/
│   └── frontend/                # Svelte 5 + JS + Vite + ECharts UI (bindings gitignored)
├── docs/                        # Frozen design baselines & historical Phase 0 records
├── experiments/
│   └── p01_interface_identification/   # Retained validated P01 experiment (do NOT alter)
├── tests/                       # Integration, loopback multipath, fault-injection tests
├── benchmarks/                  # Controlled harness (single-path, RR, WRR, Adaptive ECT)
└── .github/workflows/           # CI: gofmt, go vet, go test -race, govulncheck, cross-compile
```

*(Strictly respects the 9-package acyclic import DAG in [DEPENDENCY_ARCHITECTURE.md](architecture/DEPENDENCY_ARCHITECTURE.md); `internal/app` is never imported by any service package.)*

---

## 5. Frozen Technical & Operational Constants (Provisional Defaults)

| Parameter | Frozen Default | Authoritative Source |
|---|---|---|
| SOCKS5 listeners (loopback-only) | `127.0.0.1:10801` (interactive), `10802` (balanced), `10803` (bulk) | [SOCKS5_SPECIFICATION.md](protocols/SOCKS5_SPECIFICATION.md) |
| Global SOCKS5 session cap | `128` (`25%` interactive headroom; `32 KiB` relay buffers/dir) | [RESOURCE_ALLOCATION.md](protocols/RESOURCE_ALLOCATION.md) |
| Simultaneous transfers / workers | `4` transfers · `1` sequential TLS worker/path/tx · `12` workers total | [RESOURCE_ALLOCATION.md](protocols/RESOURCE_ALLOCATION.md) |
| Pending reservation lease TTL | `15 s` (`ACTIVE`/`IN_USE` never expires by timer) | [RESOURCE_ALLOCATION.md](protocols/RESOURCE_ALLOCATION.md) |
| Segment size / max file / max segs | `1 MiB` (`64 KiB`–`4 MiB`) · `16 GiB` · `65,536` (`8 KiB` bitmap) | [RESOURCE_ALLOCATION.md](protocols/RESOURCE_ALLOCATION.md) |
| NWTP/1 header / meta / payload caps | `16 B` BE (`flags=0x0001` iff `payload>0`) · `64 KiB` meta · `4 MiB` payload | [TRANSFER_PROTOCOL.md](protocols/TRANSFER_PROTOCOL.md) |
| Reachability probe / failure detect | `1.0 s` interval, `1.5 s` timeout, max `2` overlapping → `3.5–4.5 s <= 5.0 s` | [NETWORK_MEASUREMENT.md](protocols/NETWORK_MEASUREMENT.md) |
| Worst-case app buffer ceiling | `~11.0–13.5 MiB` (app buffers only, **not** total process RSS) | [RESOURCE_ALLOCATION.md](protocols/RESOURCE_ALLOCATION.md) |
| SQLite PRAGMAs | `WAL`, `synchronous=FULL`, `foreign_keys=1`, `busy_timeout=5000`, `_txlock=immediate` | [DATABASE_ARCHITECTURE.md](database/DATABASE_ARCHITECTURE.md) |

---

## 6. Design Freeze Verdict & Outstanding Physical Gates

- **Design Completeness:** **FROZEN** — all 6 design baselines (`01.1`–`01.6`) are mutually consistent, cross-checked, and published to `origin/main`.
- **Verified Evidence to Date:** Native Windows `P01` interface discovery & classification (`P01-F01`–`P01-F05` fixed, `-race` PASS, `govulncheck` clean); SQLite DDL syntax/constraint checks (`11/11` negative cases rejected on CLI `3.50.6`); deterministic math/hex verification for `ATV-01`–`16` and `PTV-01`–`17`.
- **Still Open (Hardware / Runtime Gates — NOT Design Blockers):**
  1. **Go `modernc.org/sqlite v1.64.0` runtime proof** (`SELECT sqlite_version() == 3.54.1` + concurrent WAL stress test) → **Phase 02.4**.
  2. **`P02`:** Second physical uplink (e.g., USB cellular tethering) + reachable controlled receiver host.
  3. **`P03`–`P04`:** Explicit Windows `IP_UNICAST_IF`/`IPV6_UNICAST_IF` socket binding + 3-signal egress proof (socket info, counters, controlled `tshark` capture).
  4. **Native Linux/Kali runtime:** `SO_BINDTODEVICE` one-shot bind (kernel `>= 5.7`), netlink hot-plug, Wails v3 GTK4/WebKitGTK 6.0 build.
  5. **Physical multi-uplink benchmarks:** Equal/unequal paths, asymmetric RTT, disconnect/recovery, shared upstream bottleneck (`>= 5` runs each).
