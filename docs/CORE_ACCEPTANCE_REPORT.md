# NetWeave Orchestration — Core `v0.1.0` Foundation Acceptance Report

**Document ID:** `NW-CORE-ACC-01` | **Phase:** 02.7 (Foundation Acceptance) | **Version Tag:** `v0.1.0-dev` *(release tag NOT created — pending owner approval)*<br>
**Accepted Code Commit:** `b5addd1a2d629ca262f437118cdcadb92dbd46d9`<br>
**Verified Remote CI Run:** [`https://github.com/mithun-mp/NetWeave/actions/runs/52448938866`](https://github.com/mithun-mp/NetWeave/actions/runs/52448938866) (`completed` / `success`)<br>
**Scope:** Backend foundation ONLY (`AC-01`–`AC-20` full-product acceptance remains incomplete; `60`-day schedule remains **`HIGH RISK`**).

---

## 1. Foundation Acceptance Catalogue (`CA-01`–`CA-15`)

| ID | Criterion | Status | Implementation / Evidence | Commit | Platform | Remaining Limitations |
|---|---|---|---|---|---|---|
| `CA-01` | Reproducible clean-clone builds | **PASS** | Shallow clone of public `main`, `go mod verify`, `CGO_ENABLED=0` builds, 0 leaked artifacts | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | — |
| `CA-02` | Desktop & receiver backend entrypoints | **PASS** | `cmd/netweave-desktop`, `cmd/netweave-receiver`: `--help`, `--version`, `--config`, `--check-config`, `--check-db`, `--run`, invalid-arg exit `2` | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | No UI, TLS listener, or networking yet |
| `CA-03` | Config precedence, validation, snapshots, persisted prefs | **PASS** | `internal/app/config*.go`, `bootstrap.go`, `TestRunnerWithRealStore`; `Effective` vs `Desired` + `PendingRestart` + `NoOp` | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | No live networking consumers yet |
| `CA-04` | Role-specific SQLite migrations & engine gate | **PASS** | `internal/store/migrations.go`; runtime `sqlite_version()=3.54.1 >= 3.51.3`; `10` desktop / `6` receiver tables; drift, role, future-schema, checksum checks | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | Power-loss durability untested |
| `CA-05` | Transaction atomicity, rollback, idempotency, recovery metadata | **PASS** | `internal/store/repos.go`, `store_test.go`; FK/PK numeric translation, revoked-peer reject, duplicate completion no double-count, terminal guard | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | DB rows do not prove external file sync/publication |
| `CA-06` | Cross-process DB ownership & lock recovery | **PASS** | `internal/store/lock*.go` (`LockFileEx` / `unix.Flock`); `TestCrossProcessDBOwnership`, `--run` `DB_LOCKED`, forced-kill recovery, symlink lockfile reject | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | Hard links / non-`.lock` third-party SQLite clients not blocked |
| `CA-07` | Startup ordering & failure rollback | **PASS** | `internal/app/runner.go`, `TestRunnerStartupRollbacks` (7 failure modes, reverse-order cleanup, `FAILED → STOPPED`) | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | — |
| `CA-08` | Graceful cancel, bounded shutdown, retryable cleanup | **PARTIAL** | Retryable `Store.Close` & `Runner.Shutdown` (`DRAINING` on timeout); Linux `SIGINT`/`SIGTERM` subprocess PASS | `b5addd1` | Win: direct cancel; Ubuntu: signal subprocess | Native Windows console-control signal subprocess untested |
| `CA-09` | Maintenance, checkpointing & bounded retention | **PASS** | `internal/app/maintenance.go`, `checkpoint.go`, `PruneRetention`; terminal-only pruning, incomplete checkpoint flag | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | Long-soak WAL growth not benchmarked |
| `CA-10` | Structured diagnostics & secret redaction | **PASS** | `internal/diag/diag.go`; JSON UTC logs, `LogValuer`/group/`Any` error redaction, non-deadlocking callback | `b5addd1` | Win11, Win2022, Ubuntu 24.04 | Key-based redaction cannot detect arbitrary secrets in plain `msg` |
| `CA-11` | Native Windows & Linux runtime tests | **PASS** | CI matrix `windows-2022` & `ubuntu-24.04` both `success` (incl. `perm_unix_test.go`, `signal_unix_test.go`) | `b5addd1` | Win2022, Ubuntu 24.04 | Kali desktop / Wails GTK4/WebKitGTK untested |
| `CA-12` | Race-detector verification | **PASS** | `go test -mod=readonly -race -count=1 -timeout=10m ./...` green on both OSes (`CGO_ENABLED=1`) | `b5addd1` | Win2022, Ubuntu 24.04 | — |
| `CA-13` | Dependency integrity & vulnerability scanning | **PASS** | `go mod verify` clean; Linux CI `govulncheck@v1.9.0` clean; local Windows `govulncheck@v1.1.4` clean | `b5addd1` | Win11, Ubuntu 24.04 | Local `v1.1.4` panics on Linux Go 1.27 SSA (CI pinned `v1.9.0`) |
| `CA-14` | Repository safety & reproducibility | **PASS** | SHA-pinned Actions (`checkout@v5.1.0`, `setup-go@v6.5.0`), `contents: read`, `persist-credentials: false`, clean-clone 0 leaked files | `b5addd1` | Public GitHub | — |
| `CA-15` | Accurate docs, status & limitations | **PASS** | `README.md`, `ACCEPTANCE_CRITERIA.md`, `REQUIREMENTS_TRACEABILITY.md`, `IMPLEMENTATION_PLAN.md`, this report | Current | All | `v0.1.0-dev` retained until release tag approval |

---

## 2. Platform & Security Verification Matrix

| Area | Windows (`windows-2022` CI + Win11 local) | Linux (`ubuntu-24.04` CI) |
|---|---|---|
| `go test` + `-race` (`CGO_ENABLED=1`) | **PASS** | **PASS** |
| `CGO_ENABLED=0` build + CLI smoke | **PASS** | **PASS** |
| Exclusive DB lock (`LockFileEx` / `unix.Flock`) | **PASS** | **PASS** |
| OS signal graceful shutdown (`SIGINT`/`SIGTERM`) | **PARTIAL** (direct cancel + kill recovery; console-ctrl untested) | **PASS** (`TestGracefulSignalShutdownUnix`) |
| Directory & file permissions | **PARTIAL** (`%APPDATA%` inherited user/SYSTEM/Admins only; custom temp dir inherited extra local sandbox group ACEs — `os.Chmod` does not strip NTFS ACLs) | **PASS** (`0700` dir, `0600` DB/WAL/SHM/lock) |
| `govulncheck` | Local `v1.1.4`: clean | CI `v1.9.0`: **PASS** |
| SQLite encryption at rest | Not implemented | Not implemented |

**Open pre-credential security gate:** Explicit Windows NTFS ACL hardening for custom `--data-dir` / `--db-path` locations **must** be implemented before storing real peer private keys or sensitive trust material (Phase `06`).

---

## 3. Statement Coverage Summary (Local Verified, `b5addd1`)

`internal/domain`: **`99.0%`** · `internal/transfer`: **`93.9%`** · `internal/app`: **`91.8%`** · `internal/diag`: **`90.7%`** · `internal/store`: **`81.8%`** · `cmd/netweave-desktop`: **`69.0%`** *(subprocess-tested `--run`)* · `cmd/netweave-receiver`: **`56.6%`** *(subprocess-tested `--run`)* · `experiments/p01_interface_identification`: **`44.1%`** *(untouched)* · **Overall: `81.4%`**.

---

## 4. Core Verdict & Phase `03.1` Readiness

- **NetWeave Core `v0.1.0` foundation:** **ACCEPTED** *(no release tag created; `v0.1.0-dev` retained pending explicit owner approval).*
- **Outstanding physical gates (do NOT block Phase `03.1`):** `P02` (dual physical uplink + reachable controlled endpoint), `P03`–`P04` (Windows `IP_UNICAST_IF`/`IPV6_UNICAST_IF` + 3-signal egress proof), native Kali desktop/Wails GTK4/WebKitGTK check.
- **Phase `03.1` (Production Interface Discovery & Registry):** **READY** — hardware-independent discovery, classification, runtime vs persistent identity separation, capability flags, `InterfaceRegistry`, and test doubles (informed by `P01`, without modifying `P01` or requiring a 2nd Wi-Fi adapter).
- **60-day schedule:** **`HIGH RISK`** (maintained until Phase `03`–`07` networking and physical tests produce evidence).
