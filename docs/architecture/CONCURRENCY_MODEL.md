# NetWeave Orchestration — Concurrency Model & Testing Design

**Document ID:** `NW-ARCH-CONC-01`<br>
**Phase:** 01.3 — Module Contract Design

---

## 1. Initialization & Reverse Shutdown Order

- **`cmd/netweave-desktop` startup:** `diag` → `security` → `config (MOD-02)` → `store (MOD-20 desktop DB)` → `platform (MOD-12/13)` → `netintel (MOD-03–07)` → `orchestrator (MOD-08–11)` → `transfer (MOD-14–19 sender)` → `app coordinator (MOD-01)` → `Wails bridge (MOD-23)`.
- **`cmd/netweave-receiver` startup:** `diag` → `security (MOD-21)` → `config` → `store (MOD-20 receiver DB)` → `transfer (MOD-16–19 receiver)` → TLS 1.3 listener.
- **Shutdown:** Exact reverse order triggered by root `context` cancellation, bounded by `ShutdownTimeout`, draining active workers via `sync.WaitGroup` and checkpointing transfers + WAL before closing `*sql.DB`.

## 2. Concurrency & Backpressure Rules

| Mechanism | Guarantee / Bound | Overload Behavior |
|---|---|---|
| Snapshot publication (`atomic.Pointer`) | Deeply immutable copy-on-publish | Lock-free reads; never blocks writers |
| Coalesced wake channels (`buf=1`) | Non-blocking send (`select { case ch <- struct{}{}: default: }`) | Drops redundant pings; reader reconciles latest version |
| Telemetry DB queue (`MOD-05 → MOD-20`) | Lossy bounded channel | Explicit `false`/drop/conflate when full (never blocks sampler) |
| Transfer checkpoint writes (`MOD-14/17 → MOD-20`) | Priority bounded queue w/ commit-result ACK (`MC-02`) | Backpressure + `ctx` cancel; **never silently drops**; fair scheduling vs. telemetry |
| SOCKS5 session pool (`MOD-11`) | Bounded semaphore (configurable cap) | Rejects excess connections cleanly with close/error |
| Probe & transfer worker pools (`MOD-06`, `MOD-16`) | Hard cap per interface & global | Schedules fairly using `MOD-10` `ReservationLedger` |
| SQLite transaction discipline (`MOD-20`) | Serialized write owner, short `BEGIN IMMEDIATE` tx, `ctx` timeouts | **Zero nested DB connection acquisitions inside an open tx** |

## 3. Cancellation, Ownership & Leak Prevention
- Every spawned goroutine belongs to a `WaitGroup` (or `errgroup`) and observes `ctx.Done()`.
- Every lock scope is strictly in-memory (no network, disk, or DB I/O while holding a mutex).
- `go test -race -count=1 ./...` + goroutine-count assertions verify zero races and zero leaks across repeated start/stop cycles.

## 4. Testability & Test-Double Strategy

| Boundary | Test Double | What It Verifies (Independent of Hardware) |
|---|---|---|
| `PlatformDiscoverer` / `InterfaceWatcher` | `fakeDiscoverer` / `fakeWatcher` | Classification, conflicts, generation bumps, hot-plug races |
| Clock (`now` / `after`) | `fakeClock` | Hysteresis, lease expiry, backoff, probe staleness deterministically |
| `CounterReader` / probe feed | Synthetic telemetry generator | Counter resets, wraps, gaps, loss %, jitter math |
| `PathDialer` / `DNSResolver` | `fakeDialer` / `fakeResolver` | Strict vs. fallback, stale generation, mismatch guard, DNS fallback |
| `Store` | Temp SQLite + fault-injected mock | `SQLITE_BUSY`, deadlock guard, ctx cancel, checkpoint rollback |
| `StagedFileStore` | Fault-injected temp FS | Traversal, symlink/reparse rejection, disk full, truncated temp recovery |
| `PeerAuthenticator` | `fakePeerAuth` + test TLS 1.3 certs | TLS 1.2 downgrade reject, revoked peer, unauthorized upload |
| Scheduler / planner | Deterministic fixture snapshots | Fairness, starvation avoidance, asymmetric path tail-stall handling |

*Honesty rule:* Passing simulation/loopback tests **never** substitutes for physical multi-uplink acceptance (`P02`–`P04`) or native Linux/Kali runtime verification.
