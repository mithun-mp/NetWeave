# NetWeave Orchestration — v1 Implementation Plan & Phase 02 Execution Sequence

**Document ID:** `NW-FREEZE-PLAN-01` | **Phase:** 01.7 | **Companion:** [IMPLEMENTATION_BASELINE.md](IMPLEMENTATION_BASELINE.md)<br>
**Timeline:** `60` days total · **Schedule Risk:** **`HIGH RISK`** (single developer; strict MVP focus required)

---

## 1. Milestone Gates & Scope-Reduction Rules

| Day | Gate | Required Evidence | Mandatory Scope-Cut Trigger if Missed |
|---:|---|---|---|
| **6** | Design Freeze + Core Start | Phase `01.7` frozen; Phase `02.1`–`02.2` started | No new features; freeze design changes |
| **18** | Interfaces & Binding Feasibility | Windows `netintel` + `P02`–`P04` binding (or simulator fallback) + Linux CI cross-compile | Defer extra OS metadata & UI polish |
| **31** | Scheduling & Proxy | `MOD-09`/`MOD-10` allocator + 3 loopback SOCKS5 listeners + policy tests | Cut Should-tier scheduling extras; keep Adaptive ECT + RR + single-path |
| **41** | Secure Transfer Engine | NWTP/1 TLS 1.3 mTLS + `os.Root` receiver + pause/resume/crash recovery | Defer HTTP Range downloads & advanced analytics |
| **47** | **Feature Freeze** | All Must-tier FRs working end-to-end (desktop + headless receiver) | Drop all Should/Could items; bug-fix only |
| **55** | Release Candidate (`v0.9.0-rc`) | Full test suite (`-race`, `govulncheck`), benchmarks (`>= 5` runs/scenario), docs | Cut non-blocking visual enhancements |
| **60** | Final Delivery | Packaged Windows + Linux binaries, reproducible evaluation report, MCA thesis artifacts | Submit validated core honestly; report unverified HW items transparently |

---

## 2. Master Phases `02`–`09` Dependency-Ordered Backlog

| Phase | Days | Deliverable | Primary Packages | Depends On | Effort | Reqs / ACs | HW Dep | Completion Gate |
|---|---|---|---|:---:|:---:|---|:---:|---|
| **02** | 6–12 | **NetWeave Core `v0.1.0`** (scaffold, domain, config/diag, SQLite, lifecycle, CI) | `domain`, `diag`, `store`, `app`, `cmd/*` | `01.7` | 7 d | `NFR-05/06/08/11/12` | None | `go test -race`, SQLite `3.54.1` check, CI green |
| **03** | 13–18 | **Platform & Binding Layer** (Windows IP Helper + `IP_UNICAST_IF`; Linux netlink + `SO_BINDTODEVICE`; hot-plug) | `platform` | `02` | 6 d | `FR-01..10`, `AC-01..03` | **`P02–P04`**, Linux | 3-signal egress proof or explicit simulator gate |
| **04** | 19–24 | **Network Intelligence Engine** (passive deltas, EWMA RTT/jitter/loss, DNS probes, health FSM) | `netintel` | `03` | 6 d | `FR-11..22`, `AC-04..06` | Optional 2nd link | `ATV-01`–`09` pass; stale/reset safe |
| **05** | 25–31 | **Shared Orchestrator & SOCKS5** (`MOD-09`/`10` leases, policy engine, 3 loopback listeners, self-dial block) | `orchestrator` | `04` | 7 d | `FR-23..36`, `AC-07..10` | None (loopback) | `ATV-10`–`11`, `ATV-16`, strict-bind neg tests pass |
| **06** | 32–36 | **Security & Receiver Foundation** (Ed25519 keys, SPKI pin `VerifyConnection`, revocation sweep, `os.Root` fs) | `security` | `02` | 5 d | `FR-50..55`, `AC-15..16` | None | `PTV-14`–`15`, symlink/ADS/reparse neg tests pass |
| **07** | 37–43 | **NWTP/1 Multipath Transfer Engine** (framing, segment planner, Adaptive ECT, recovery, `netweave-receiver`) | `transfer`, `cmd/netweave-receiver` | `05`, `06` | 7 d | `FR-37..49`, `AC-11..14`, `17` | Loopback + 2nd link | `ATV-12`–`15`, `PTV-01`–`17`, crash-pre-ACK pass |
| **08** | 44–50 | **Wails v3 Desktop UI & Integration** (Svelte 5 + ECharts, live telemetry, transfer console, policy editor) | `desktop/frontend`, `cmd/netweave-desktop` | `05`, `07` | 7 d | `FR-56..66`, `AC-18..19` | None | `wails3 build` Win (+ Linux check), manual QA |
| **09** | 51–60 | **Hardening, Benchmarks & Delivery** (fault injection, `>= 5` run eval suite, packaging, report) | `tests/`, `benchmarks/`, `docs/` | `08` | 10 d | `AC-20`, `NFR-01..16` | **`P02–P04`**, Linux | `v1.0` candidate verified; candid report |

*(Total `60` calendar days; Phase `06` runs cleanly alongside/before `07` with zero circular imports. Parallelizing `06` tests during Days `30`–`34` buys buffer for Day `47` Feature Freeze.)*

---

## 3. Exact Phase `02.1`–`02.7` Execution Sequence (`NetWeave Core v0.1.0`)

Every task in Phase `02` is **100% hardware-independent** (no second uplink, no Linux laptop, and no `P02`–`P04` required to complete Core `v0.1.0`!).

| Sub-Phase | Deliverable | Target Files / Packages | Depends On | Key Acceptance Verification | HW Needed? |
|---|---|---|---|---|:---:|
| **`02.1`** | **Scaffolding & Dependencies** | `cmd/netweave-desktop/main.go`, `cmd/netweave-receiver/main.go`, empty package stubs under `internal/*`, add `modernc.org/sqlite v1.64.0` to `go.mod` | `01.7` freeze | `go build ./...`, `go mod verify`, `go vet ./...`, import DAG check (no cycle) | No |
| **`02.2`** | **Domain Foundation** | `internal/domain/` (23 types, enums, IDs, 15 error categories, 9 FSM transition guards, `PlanSegment` overflow guard) | `02.1` | Unit tests covering `ATV-14`/`15`, FSM invalid transitions, immutable snapshot copies | No |
| **`02.3`** | **Config & Diagnostics** | `internal/diag/` (structured JSON logger, secret/path redaction filter, config precedence loader, loopback-only SOCKS5 validator) | `02.2` | Redaction tests, external-bind SOCKS5 rejection (`PR-06`), config precedence tests | No |
| **`02.4`** | **Database Foundation** | `internal/store/` (single writer actor, bounded queues separating lossy telemetry vs critical checkpoints, `schema_v001_core.sql` + `schema_v001_desktop.sql` embedded migrations, role check) | `02.2`, `02.3` | **Runtime `SELECT sqlite_version() >= 3.51.3` assertion**, role-mismatch reject, `11/11` constraint neg tests, concurrent write/checkpoint stress test (`-race`) | No |
| **`02.5`** | **App Lifecycle & Composition** | `internal/app/` (`Runner`, context cancellation, graceful shutdown draining critical writes, startup runtime ID fencing) | `02.3`, `02.4` | Clean startup/shutdown with SIGINT/cancel, zero leaked goroutines (`goleak` or counter), no stale state restored from DB | No |
| **`02.6`** | **Automated Verification & CI** | `.github/workflows/ci.yml` (`gofmt`, `go vet`, `go test -race -count=1 ./...`, `govulncheck`, `windows/amd64` + `linux/amd64` build check) | `02.5` | CI workflow valid; all local checks green with zero warnings | No |
| **`02.7`** | **Core `v0.1.0` Acceptance** | Both binaries accept `--version` / `--check-db` / clean exit; update status note | `02.6` | Smoke run of both binaries (disposable temp DB), full `-race` + `govulncheck` pass, tag decision reviewed by owner | No |

---

## 4. Physical & Cross-Platform Validation Gates (Explicitly Tracked)

1. **`P02` (Dual Uplink):** Connect USB cellular tether + Wi-Fi/Ethernet simultaneously to a reachable controlled receiver endpoint.
2. **`P03`–`P04` (Egress Proof):** Prove explicit `IP_UNICAST_IF`/`IPV6_UNICAST_IF` bound sockets on Windows via socket info, interface counters, and targeted `tshark` capture.
3. **Linux Runtime:** Validate `SO_BINDTODEVICE` one-shot bind (kernel `>= 5.7`), netlink hot-plug, `os.Link` no-overwrite publish, and Wails v3 GTK4/WebKitGTK 6.0 build on native Kali/Ubuntu.
4. **Controlled Benchmarks:** Run all `8` scenarios in [BENCHMARK_METHODOLOGY.md](protocols/BENCHMARK_METHODOLOGY.md) (`>= 5` repeats each), explicitly separating loopback/simulated runs from physical multi-uplink results and reporting shared-bottleneck non-speedup honestly.

---

## 5. Phase 02 Status & Immediate Next Authorized Step

- **Phase `02.1`–`02.7` (`NetWeave Core v0.1.0` Foundation):** **COMPLETE & ACCEPTED** (code commit `b5addd1`; CI run [`52448938866`](https://github.com/mithun-mp/NetWeave/actions/runs/52448938866) green on `windows-2022` & `ubuntu-24.04`; see [CORE_ACCEPTANCE_REPORT.md](CORE_ACCEPTANCE_REPORT.md)). Version remains `v0.1.0-dev` (no release tag created).
- **Next authorized phase (pending explicit approval):** **`Phase 03.1 — Production Interface Discovery & Registry`** (hardware-independent core + OS providers + test doubles; `P02`–`P04` remain open physical gates).
