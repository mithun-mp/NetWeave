# NetWeave project analysis

**Assessment (Day 01 / 60-day timeline).** NetWeave has a working, corrected Windows interface inventory tool (`P01`). All five defects identified in the initial audit (`P01-F01`–`P01-F05`) are now resolved with regression tests. The central product claim is still open: there is no result yet demonstrating simultaneous transmission through two intended uplinks, failover recovery, or throughput improvement. The next meaningful milestone is a verified two-uplink experiment (`P02`–`P04`).

**Scope.** This assessment reflects the Day 01 clean baseline (originally analyzed at `811013f`, now preserved locally under `archive/exp01-05-retired`). Archived UI and database results below are historical. The live inventory was sampled on December 23, 2026 UTC.

## What exists today

| Area | Current state | What the evidence supports |
|---|---|---|
| Interface discovery | One runnable Go package, P01 | A read-only CLI emits text or JSON with addresses, adapter identity, classification evidence, status, and optional driver counters. [P01 guide](../experiments/p01_interface_identification/README.md) |
| Dependencies | Go `1.27.5`, one direct dependency, `golang.org/x/sys v0.49.0` | The root module builds without a frontend toolchain or database. [Module manifest](../go.mod) |
| Windows and Linux | Windows collector implemented. Other platforms use Go's standard library and an explicit native-discovery warning. | Windows ran successfully. Linux/amd64 compiled. On the portable path, non-loopback adapters lack native classification evidence. [Portable fallback](../experiments/p01_interface_identification/discover_other.go) |
| Connectivity and transport | P02, P03, and P04 are specified only | Simultaneous connectivity, interface-bound TCP, and independent observation of egress each need a result. Scheduling, failover, multipath transport, and segmented transfer have no active implementation. [Feasibility plan](PHASE_0B_FEASIBILITY_PLAN.md) |
| Desktop and storage | EXP01–EXP05 retired. The SQLite smoke test and Wails/Svelte Command Center are in the local archive. | The project records demonstrate prior Windows UI integration and SQLite feasibility. EXP05 displayed passive and simulated telemetry. Its 28-second performance sample leaves long-run behavior open. [Cleanup](WORKSPACE_CLEANUP_REPORT.md) · [UI results](command-center/IMPLEMENTATION_REPORT.md) · [Performance measurements](command-center/PERFORMANCE_REPORT.md) |
| Product and delivery | All ten planned production/support directories are empty | There is no active desktop app, browser extension, native-messaging host, IPC schema, persistent store, package, system-test suite, or benchmark harness. P01 tests live alongside its source. [Repository map](../README.md) |

## What the verification showed

| Check performed in this review | Result |
|---|---|
| `go test -count=1 -race -cover -v ./...` | All three test functions passed. Windows statement coverage was **32.2%**. |
| Function-level coverage | Correlation **84.2%**, interface classification **72.7%**, and IP tagging **94.1%**. Both discovery functions and the CLI entry point had **0%** unit-test coverage. The separate live run exercised their normal path. |
| `go vet ./...`, `gofmt -l` on P01, `go mod verify` | Vet passed, formatting reported no files, and Go verified the modules. Some Go commands reported a denied optional stat-cache write and completed successfully. |
| Windows build and both CLI output modes | The executable produced readable text and parseable JSON. Both discovery paths returned **7** adapters. All seven correlated, with **0** warnings. |
| Live adapter composition | One physical Wi-Fi adapter was up with a gateway. One physical Ethernet adapter was down. P01 classified three adapters as virtual and two as loopback. The Npcap adapter reported a hardware flag of true and was correctly excluded from the physical classes. |
| Linux/amd64 build with CGO disabled | Cross-build passed. Native Linux execution, driver behavior, and Linux desktop integration remain unverified. |
| Fresh `govulncheck ./...` | Incomplete. The sandbox could not reach the public Go vulnerability database. Automatic approval review rejected the network-enabled retry because it could disclose private module metadata. The earlier scan in the cleanup report is historical. |

P01 reads portable interface records, enriches them with Windows IP Helper data, joins by interface index, and classifies the results. It preserves the reason for each classification and uses optional values for unavailable native counters. Those are worth retaining. On Windows, Go's own interface enumeration also uses `GetAdaptersAddresses`, so agreement between the two inventories checks the join. The snapshot contains no destination probe or observation of which adapter carried a connection. [Discovery](../experiments/p01_interface_identification/discover_windows.go) · [Correlation](../experiments/p01_interface_identification/classify.go) · [Snapshot fields](../experiments/p01_interface_identification/types.go)

## Findings in the retained implementation (`P01-F01`–`P01-F05` — Resolved Day 01)

| ID / Priority | Finding | Day 01 Resolution |
|---|---|---|
| **P01-F01 (High)** | Windows discovery could walk an invalid buffer after `ERROR_BUFFER_OVERFLOW` retry exhaustion | **Resolved.** Extracted `fetchAdaptersAddresses` returning a non-nil pointer only on success, with explicit retry-exhaustion error and `runtime.KeepAlive(buf)`. Covered by `discover_windows_test.go`. |
| **P01-F02 (Medium)** | Single-pair name/MAC mismatch marked `conflict` without setting `uncertain: true` | **Resolved.** Identity conflicts now force `uncertain: true` and append an explicit non-eligibility note to `classificationBasis`. Covered by MAC and name mismatch tests. |
| **P01-F03 (Medium)** | Missing gateway evidence defaulted to `false` on `go-only` records | **Resolved.** `CorrelatedInterface.HasGateway` is now nullable `*bool` (`true` = present, `false` = confirmed absent, `nil` = unavailable) with `fmtGatewayState()` and JSON round-trip tests. |
| **P01-F04 (Medium)** | Npcap loopback regression test used `HardwareInterface=false`, bypassing the explicit exception | **Resolved.** Added the observed `IfType=6`, `HardwareInterface=true`, `ConnectorPresent=true` Npcap test verifying the exact exception branch executes. |
| **P01-F05 (Low)** | Human output printed native loopback sentinel MTU `4294967295` raw | **Resolved.** Added `normalizeNativeMTU` / `normalizeStdMTU`, nullable `effectiveMtu` fields, and explicit sentinel labels while retaining raw `mtu` for diagnostics. |

*(The two leftover locked Rolldown `.node` stubs noted in the pre-cleanup audit were confirmed unlocked and removed cleanly on December 28, 2026.)*

## Architecture and repository implications

The independent architecture audit reviewed an earlier proposal, including a Python orchestration loop and FastAPI. The selected baseline now uses Go and Wails. The design still needs to specify which endpoint cooperates in a transfer, which operations each OS supports, who owns privileged network changes and recovery, and how a scheduler distinguishes two adapters from two genuinely independent paths. P01 supplies interface identity for that work. The repository contains no implementation evidence that closes those decisions. [Local architecture audit, pp. 9–10](../NetWeave_Independent_Architecture_Audit.pdf) · [Selected baseline](../README.md)

The original experimental snapshot (`811013f`, tagged `archive/exp01-05-retired`) is preserved strictly locally. The Day 01 clean production baseline uses an orphan `main` branch containing only `P01`, module files, Git config, and sanitized baseline documentation.

The onboarding documents (`README.md`, `DEVELOPMENT_SETUP.md`, `DEPENDENCY_MATRIX.md`) were updated on Day 01 to reflect the retired `EXP01`–`EXP05` status, active `golang.org/x/sys v0.49.0` root dependency, and corrected `P01` workflow.

## Next milestones

1. **Make discovery reliable enough to consume.** Close the retry and identity-conflict findings first. Add focused tests for those outcomes, the actual Npcap hardware flags, and unavailable gateway data.
2. **Make the baseline reproducible.** Review and record the intended cleanup, then align contributor instructions with the retained tree. A fresh checkout should lead a contributor to one working P01 build and test command.
3. **Prove two paths before building the scheduler.** The current snapshot shows one up physical adapter. With a second working uplink and a controlled endpoint, use P02 to establish reachability on each, P03 to exercise explicit binding, and P04 to independently confirm actual egress. Record any shared upstream dependency. Agreement between the intended interface and observed traffic is the acceptance criterion. [Experiment specifications](PHASE_0B_FEASIBILITY_PLAN.md)
4. **Validate the second target on native Linux.** Exercise portable discovery on representative physical and virtual adapters, document unavailable fields, and use those results to define the cross-platform contract before promising equivalent behavior. [Platform matrix](PLATFORM_COMPATIBILITY.md)
