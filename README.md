# NetWeave Orchestration

Desktop-first, hardware-independent, workload-aware multi-interface network orchestration and adaptive data transmission platform.

> **Project Status (Core `v0.1.0` Foundation ACCEPTED — `v0.1.0-dev`, No Release Tag Yet):** Design baselines are frozen (`d01d23c`), and **Phase `02.1`–`02.7` is complete and accepted** (code commit `b5addd1`; native CI run [`52448938866`](https://github.com/mithun-mp/NetWeave/actions/runs/52448938866) **PASS** on `windows-2022` & `ubuntu-24.04`; see [`docs/CORE_ACCEPTANCE_REPORT.md`](docs/CORE_ACCEPTANCE_REPORT.md)). Active packages: CLI entrypoints (`--check-config`, `--check-db`, `--run`), `internal/domain`, `internal/transfer` segment planner, `internal/app`, `internal/diag`, and `internal/store` (SQLite `3.54.1` via `modernc.org/sqlite v1.64.0` + `LockFileEx`/`flock` ownership). Read-only experiment **`P01`** remains retained and untouched. Networking engines, SOCKS5, TLS 1.3 receiver, and desktop UI are **not yet implemented** (Phase `03`+).

## Product Objectives (Hardware-Independent)

- Operate across heterogeneous OS-exposed interfaces (built-in Wi-Fi, USB Wi-Fi adapters, Ethernet, USB tethering, cellular) without vendor, chipset, or interface-name lock-in.
- Separate interface discovery, destination-specific path reachability, intelligent workload scheduling, and multi-interface transfer execution.
- Target **Windows 10/11** (verified environment + `P01` runtime) and **native Linux / Kali Linux** (cross-build verified only; runtime unverified).

## Implemented vs. Planned Status

| Area | Status | Notes |
|---|---|---|
| Interface identification (`P01`) | **Implemented (read-only)** | Go `net.Interfaces()` + Windows IP Helper (`GetAdaptersAddresses`, `GetIfEntry2Ex`) with conflict uncertainty, tri-state `hasGateway`, Npcap `HW=true` exception, and MTU sentinel normalization |
| Windows dev environment (Phase 0A) | **Verified** | Go `1.27.5`, GCC `16.2.0`, Wails `v3.0.0`, Node `24.18.0`, `iperf3 3.22.2`, Wireshark/`tshark 5.0.1` + Npcap |
| `EXP01`–`EXP05` smoke tests & Command Center | **Retired** | Validated feasibility and discarded; preserved in local archive only |
| Multi-uplink feasibility (`P02`–`P04`) | **Planned** | Requires a second active physical uplink and controlled test endpoint |
| Native Linux / Kali validation | **Pending** | Portable `P01` path cross-compiles cleanly (`linux/amd64`); runtime untested |
| Production entrypoints (`cmd/netweave-desktop`, `cmd/netweave-receiver`) | **Backend runnable (`v0.1.0-dev`)** | `--help`, `--version`, `--config`, `--check-config`, `--check-db`, `--run` (exclusive DB lock, two-stage prefs, maintenance & graceful shutdown; no UI/networking yet) |
| Domain foundation (`internal/domain`) | **Implemented (stdlib-only)** | Core domain types, opaque/monotonic IDs, 15 error categories, 9 pure state-machine guards, deep-copy snapshots |
| Segment planner (`internal/transfer`) | **Implemented (pure logic)** | Overflow-safe `O(1)` planning (`1 MiB` default, `16 GiB` / `65,536` limits, `ATV-14`/`15`); no wire/TLS engine yet |
| Configuration management (`internal/app`) | **Implemented (Phase 02.3)** | Typed `Config`/`ConfigPatch`, `MC-05` precedence, strict JSON loader, cross-field validation, atomic `ConfigManager`; no SQLite prefs or lifecycle yet |
| Structured diagnostics (`internal/diag`) | **Implemented (Phase 02.3)** | `log/slog` JSON logger, UTC timestamps, correlation IDs, recursive key-based redaction, safe `ErrorInfo` attributes |
| SQLite persistence (`internal/store`) | **Implemented (Phase 02.4)** | `modernc.org/sqlite v1.64.0` (verified patched SQLite `>= 3.51.3`), embedded split migrations (`6` core / `10` desktop tables), bounded serialized writer, repos, WAL `PASSIVE` checkpoint & retention |
| Platform interface discovery (`internal/platform`) | **Implemented (Phase 03.1, read-only)** | Windows `GetAdaptersAddresses` + `GetIfEntry2Ex` & Linux `NETLINK_ROUTE` + `sysfs`; redacted `--list-interfaces` CLI; no hot-plug/registry/binding yet |
| Classification, capabilities & identity (`internal/netintel`) | **Implemented (Phase 03.2, published `8d23a7d`)** | Consumer-owned `Observation` adapter, deterministic Windows/Linux classification, honest capability summary (`binding_verified=false`), conservative host-scoped hardware/profile matching; CI green on `windows-2022` & `ubuntu-24.04` |
| Dynamic interface registry & hot-plug (`internal/netintel`) | **Implemented (Phase 03.3, published `28deba5`)** | Authoritative snapshot-versioned `Registry` (`ObservationSeq` + `ValidateStrictPathRef`), incomplete-discovery protection, bounded tombstones & events, `DiscoveryService` backoff loop, optional SQLite hardware persistence, and desktop `Runner` lifecycle integration; physical hot-plug remains unverified |
| Interface-specific socket binding (`internal/platform`) | **Implemented (Phase 03.4, published `64b0ad1`)** | Literal-IP `SocketBinder` (`MOD-13`): Windows `IP_UNICAST_IF` (net order set, host order readback) / `IPV6_UNICAST_IF` + real Windows native-bound TCP echo verified, Linux `SO_BINDTODEVICE` + error translation (pending CI), `EgressVerified=false` until physical `P03`–`P04` |
| Interface-scoped DNS (`internal/platform`) | **Implemented (Phase 03.5, published `59c1788`)** | Bound UDP & RFC 7766 TCP DNS (`MOD-12`, `golang.org/x/net v0.65.0` `dnsmessage`), real Windows native-bound UDP→TCP retry verified, `DialBoundHost()`, no OS resolver/public DNS fallback; physical DNS egress & `P02`–`P04` remain `UNVERIFIED` |
| Passive network telemetry (`internal/platform` + `internal/netintel`) | **Implemented (Phase 04.1, published `8a43846`)** | Native Windows `MIB_IF_ROW2` (`7/7` valid 64-bit) & Linux `NETLINK_ROUTE` `IFLA_STATS64`/`IFLA_STATS` counters, generation-fenced baselines, overflow-safe RX/TX throughput (`ATV-01`–`03`), reset/stale handling, bounded 10s SQLite `metric_samples` rollups, and desktop `Runner` lifecycle |
| Active path probes (`internal/netintel`, `MOD-06`) | **Implemented (Phase 04.2, disabled by default)** | Authorized-endpoint validation, bounded worker pool (`maxOverlap=2`, global cap `8`), EWMA SRTT & RFC 3550 delay variation (`ATV-04`), failure-rate window (`ATV-05`), generation/policy fencing, and out-of-order streak protection; zero external probes without enabled authorized targets |
| Remaining production modules (health scoring, `orchestrator`, UI) | **Not yet implemented** | Scheduled in Phases `04.3`–`09` per [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md) |

## Current vs. Proposed Technical Stack

- **Active root `go.mod` (`netweave.local/netweave`, Go `1.27.5`):**
  - `golang.org/x/sys v0.49.0` (only direct dependency — required by `P01`)
- **Proposed future stack (validated historically in Phase 0A; not currently in root `go.mod`):**
  - Desktop UI: Wails v3 (`v3.0.0`), Svelte 5 (JavaScript), Vite, Apache ECharts
  - Persistence: SQLite via Go `database/sql` + `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0`)
  - Browser extension: Chromium Manifest V3 (vanilla JS/HTML/CSS) + Native Messaging host in Go
  - Local IPC: Unix domain sockets (Linux) / Named pipes (Windows), versioned JSON

## Repository Structure

```text
NetWeave/
├── cmd/                # Planned CLI / desktop / agent entry points (empty)
├── internal/           # Planned private Go packages (empty)
├── desktop/            # Planned Wails desktop application (empty)
├── browser-extension/  # Planned Chromium MV3 extension (empty)
├── contracts/          # Planned shared IPC/data schemas (empty)
├── experiments/
│   └── p01_interface_identification/   # Active read-only interface discovery (corrected)
├── tests/              # Planned integration and system tests (empty)
├── benchmarks/         # Planned controlled benchmarks (empty)
├── scripts/            # Planned reproducible helper scripts (empty)
├── configs/            # Planned non-secret config templates (empty)
├── packaging/          # Planned OS packaging assets (empty)
└── docs/               # Baseline setup, feasibility, audit, and cleanup docs
```

## Automated Verification & CI

GitHub Actions workflow: [`.github/workflows/ci.yml`](.github/workflows/ci.yml) (runs on native `ubuntu-24.04` and `windows-2022` runners with `contents: read`, SHA-pinned actions, `gofmt`, `go vet`, import-DAG checks, unit tests, `-race` with `CGO_ENABLED=1`, `CGO_ENABLED=0` builds, CLI/DB smoke tests, and pinned `govulncheck@v1.9.0`).

> Note: Ubuntu CI verifies backend Linux execution (`unix.Flock`, `0700`/`0600` permissions, `SIGINT`/`SIGTERM` shutdown). It does **not** verify Kali-specific desktop runtime, Wails GTK4/WebKitGTK, or physical multi-uplink networking (`P02`–`P04`).

## Quick Verification

From `<PROJECT_ROOT>`:

```powershell
go vet ./...
go test -race -count=1 ./...
go test -mod=readonly -count=1 ./internal/store
go build ./...
go run ./cmd/netweave-desktop --version
go run ./cmd/netweave-desktop --check-config
go run ./cmd/netweave-desktop --check-db
go run ./cmd/netweave-desktop --list-interfaces
go run ./cmd/netweave-desktop --list-interfaces --json
go run ./cmd/netweave-desktop --run --data-dir "$env:TEMP\nw-desk-dev"
go run ./cmd/netweave-receiver --version
go run ./cmd/netweave-receiver --check-config
go run ./cmd/netweave-receiver --check-db
go run ./cmd/netweave-receiver --run --data-dir "$env:TEMP\nw-recv-dev"
go run ./experiments/p01_interface_identification
go run ./experiments/p01_interface_identification --json
```

## Module Identifier

Provisional local Go module path: `netweave.local/netweave`.

## Documentation

- [`docs/CORE_ACCEPTANCE_REPORT.md`](docs/CORE_ACCEPTANCE_REPORT.md) — Core `v0.1.0` foundation acceptance (`CA-01`–`CA-15`, CI evidence, open security/HW gates)
- [`docs/IMPLEMENTATION_BASELINE.md`](docs/IMPLEMENTATION_BASELINE.md) — Frozen v1 architecture, stack, and constants baseline
- [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md) — Phases `02`–`09` plan and Phase `02` completion status
- [`docs/ENVIRONMENT_AUDIT.md`](docs/ENVIRONMENT_AUDIT.md) — Windows host specification and toolchain summary (sanitized)
- [`docs/DEVELOPMENT_SETUP.md`](docs/DEVELOPMENT_SETUP.md) — Reproducible setup and active `P01` commands (historical `EXP01`–`EXP05` notes retained)
- [`docs/DEPENDENCY_MATRIX.md`](docs/DEPENDENCY_MATRIX.md) — Active vs. planned/historical dependencies with pinned versions
- [`docs/PLATFORM_COMPATIBILITY.md`](docs/PLATFORM_COMPATIBILITY.md) — Windows verified vs. Linux documented/unverified matrix
- [`docs/PHASE_0_REPORT.md`](docs/PHASE_0_REPORT.md) — Historical Phase 0A closure report
- [`docs/PHASE_0B_FEASIBILITY_PLAN.md`](docs/PHASE_0B_FEASIBILITY_PLAN.md) — Phase 0B `P01`–`P04` feasibility plan and `P01` results
- [`docs/WORKSPACE_CLEANUP_REPORT.md`](docs/WORKSPACE_CLEANUP_REPORT.md) — Retirement record for `EXP01`–`EXP05`
- [`docs/PROJECT_ANALYSIS.md`](docs/PROJECT_ANALYSIS.md) — Pre-implementation engineering assessment and `P01` defect closure
