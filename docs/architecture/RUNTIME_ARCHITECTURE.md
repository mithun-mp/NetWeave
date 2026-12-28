# NetWeave Orchestration — Runtime Architecture & Scenarios

**Document ID:** `NW-ARCH-RUN-01`<br>
**Phase:** 01.2 — Software Architecture<br>
**Related Diagram:** [diagrams/04_runtime_architecture.mmd](diagrams/04_runtime_architecture.mmd)

---

## 1. Communication Model (No Universal Event Bus)

| Interaction Type | Mechanism | Rationale & Rules |
|---|---|---|
| Local orchestration calls | Direct synchronous Go calls + small interfaces | Explicit flow, compiler-checked, easy to trace & debug |
| User / engine mutations | Typed command structs handled by `ServiceCoordinator` | Validates inputs and avoids conflicting concurrent mutations |
| Cross-engine read state | **Domain-owned immutable versioned snapshots** (atomic pointer + version per owner — no universal `StateStore`) | Lock-free reads; deep immutability; zero data races (`NFR-11`) |
| State-change wakeup | Versioned non-blocking notification channel (capacity `1`, coalesced) | Slow consumers **reconcile by fetching the latest snapshot** — missed pings never lose state |
| High-frequency telemetry | Conflated/sampled bounded ring buffers & drop-oldest UI push | UI/DB stalls never backpressure probes or relays |
| Transfer durability events | Ordered bounded queue + synchronous SQLite tx commit before ACK | **Never dropped** — correctness & durability preserved |
| Work cancellation & timeouts | `context.Context` propagated from root lifecycle → per-op deadlines | Deterministic shutdown and leak prevention (`FR-LC-02`, `FR-LC-03`) |

---

## 2. Concurrency & Ownership Rules

- **Explicit ownership:** Each mutable map (interface registry, counter history, active transfer table, decision ring) is owned by **exactly one package/goroutine** or guarded by a small local mutex never held across I/O or DB calls.
- **No nested DB acquisition:** Calling a repository method while holding an open `*sql.Tx` is forbidden (`RC-05`). All write ops flow through a single serialized write owner with short transactions and `ctx` timeouts.
- **Bounded parallelism:** Active probes, SOCKS5 sessions, transfer workers, and persistence queues all enforce configurable hard caps (`NFR-12`). No fire-and-forget `go func()` without `WaitGroup`/cancel tracking.

---

## 3. Core Runtime Scenarios (14 Flows)

| # | Scenario | High-Level Interaction Flow |
|---|---|---|
| 1 | **Application startup** | `cmd` → `app.Start`: load/validate config → open/migrate SQLite (`store`) → init `platform` → start `netintel` initial discovery → bind loopback SOCKS5 listeners (`orchestrator`) → init `transfer` + reconcile incomplete transfers → attach Wails bridge/UI. Fatal init fails cleanly before opening window. |
| 2 | **Interface discovery** | `netintel` calls `platform.Discover()`, correlates std+native records, normalizes sentinels (`MTU`, tri-state `hasGateway`), excludes loopback/virtual/Npcap/conflicted adapters, increments `InterfaceGeneration`, publishes immutable snapshot v1. |
| 3 | **Interface hot-plug** | OS notification (`NotifyIpInterfaceChange` / `rtnetlink`) signals bounded refresh channel → `netintel` re-snapshots, bumps `InterfaceGeneration` (`<= 3 s`), emits versioned notice → `orchestrator` revokes stale leases & `transfer` drains workers on removed path. |
| 4 | **Adapter replacement** | Old adapter removed (generation invalidated; in-flight leases rejected); new adapter gets new identity + generation (no silent merge), UI prompts optional profile alias mapping, unconfirmed classification stays `uncertain`. |
| 5 | **Telemetry collection** | Single passive ticker (`1 s`) reads OS counters per interface, computes monotonic deltas (reset → `unavailable`), writes bounded ring buffer, publishes conflated snapshot, enqueues low-priority summary to `store` (drop if saturated). |
| 6 | **Workload submission** | Built-in managed transfer requests path leases from `orchestrator` using explicit `WorkloadProfile`; external apps opt in via one of the 3 configurable SOCKS5 listeners (`10801`/`10802`/`10803` examples). |
| 7 | **SOCKS5 connection allocation** | Listener enforces session cap & handshake deadline → validates RFC 1928 auth/cmd/`ATYP` & self-dial loop guard → requests path lease from shared `orchestrator` `ReservationLedger` → logs explainable `DecisionRecord` with `PolicyRevision`. |
| 8 | **Interface-scoped DNS & connect** | For `ATYP=0x03`, `platform` resolves via interface-bound DNS (or labels `os-resolver-fallback`) → validates `InterfaceGeneration` & `PolicyRevision` are current → dials explicit `"tcp4"`/`"tcp6"` bound socket. On pre-connect error: strict mode fails; authorized mode tries next allowed candidate; releases lease on close/fail. |
| 9 | **Multipath transfer initiation** | `ServiceCoordinator` validates source file → `transfer` streams file to build manifest + SHA-256 → persists initial record (`store`) → requests path reservations from `orchestrator` → spawns bounded TLS 1.3 workers (`AttemptID`) → receiver authenticates `PeerID`, checks authorization/quota/reparse-points, creates safe temp file. |
| 10 | **Path degradation** | Active probe detects elevated RTT/loss (`<= 5 s`) → `netintel` transitions path `HEALTHY → DEGRADED` (with hysteresis) → publishes new health snapshot → `orchestrator` updates reservation weights for *new* flows; `transfer` slows/stops new segment assignment to degraded path. |
| 11 | **Interface disconnection** | Link-down bumps `InterfaceGeneration` & marks path `DOWN` → existing bound proxy streams end naturally/error (no migration claimed) → `transfer` aborts workers on that path and releases reservations while surviving paths continue. |
| 12 | **Segment reassignment** | Stalled/failed segment hits deadline or disconnect → old `AttemptID` marked failed → segment returned idempotently to pending queue (bounded retries) → dispatched on surviving leased path with new `AttemptID` → late ACK from old attempt handled idempotently. |
| 13 | **Application crash recovery** | On restart, `Lifecycle` invokes `transfer.Reconcile()`: loads non-terminal transfers from `store`, checks staged temp file presence/length/segment hashes against DB metadata, demotes unverified/missing segments to pending, surfaces `PAUSED`/`INTERRUPTED` state for user resume. |
| 14 | **Graceful shutdown** | Window close / `SIGINT` / `SIGTERM` cancels root `ctx` → stops SOCKS5 listeners & new transfer jobs → waits bounded drain (`<= 5 s`) → flushes durable transfer checkpoints & WAL checkpoint → closes SQLite & releases handles → exits `0`. |
