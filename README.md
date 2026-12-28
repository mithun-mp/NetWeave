# NetWeave Orchestration

Desktop-first, hardware-independent, workload-aware multi-interface network orchestration and adaptive data transmission platform.

> **Project Status (Day 01 / 60-day development timeline):** Clean production baseline prepared. `EXP01`–`EXP05` are retired (preserved in local archive only). The **sole active implemented package** is read-only interface discovery experiment **`P01`** (`experiments/p01_interface_identification/`), with defects `P01-F01`–`P01-F05` corrected and regression-tested on Windows 11. Production implementation has **not** started; native Linux validation and multi-uplink experiments (`P02`–`P04`) remain pending.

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
| Production architecture (`cmd/`, `internal/`, `desktop/`, etc.) | **Planned (empty)** | All 10 production/support directories remain intentionally empty |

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

## Quick Verification (`P01`)

From `<PROJECT_ROOT>`:

```powershell
go vet ./...
go test -race -count=1 -v ./...
go run ./experiments/p01_interface_identification
go run ./experiments/p01_interface_identification --json
```

## Module Identifier

Provisional local Go module path: `netweave.local/netweave`.

## Documentation

- [`docs/ENVIRONMENT_AUDIT.md`](docs/ENVIRONMENT_AUDIT.md) — Windows host specification and toolchain summary (sanitized)
- [`docs/DEVELOPMENT_SETUP.md`](docs/DEVELOPMENT_SETUP.md) — Reproducible setup and active `P01` commands (historical `EXP01`–`EXP05` notes retained)
- [`docs/DEPENDENCY_MATRIX.md`](docs/DEPENDENCY_MATRIX.md) — Active vs. planned/historical dependencies with pinned versions
- [`docs/PLATFORM_COMPATIBILITY.md`](docs/PLATFORM_COMPATIBILITY.md) — Windows verified vs. Linux documented/unverified matrix
- [`docs/PHASE_0_REPORT.md`](docs/PHASE_0_REPORT.md) — Historical Phase 0A closure report
- [`docs/PHASE_0B_FEASIBILITY_PLAN.md`](docs/PHASE_0B_FEASIBILITY_PLAN.md) — Phase 0B `P01`–`P04` feasibility plan and `P01` results
- [`docs/WORKSPACE_CLEANUP_REPORT.md`](docs/WORKSPACE_CLEANUP_REPORT.md) — Retirement record for `EXP01`–`EXP05`
- [`docs/PROJECT_ANALYSIS.md`](docs/PROJECT_ANALYSIS.md) — Pre-implementation engineering assessment and `P01` defect closure
