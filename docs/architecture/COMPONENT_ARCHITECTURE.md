# NetWeave Orchestration — Component Architecture

**Document ID:** `NW-ARCH-COMP-01`<br>
**Phase:** 01.2 — Software Architecture (Closed — `ARC-01`–`ARC-08`)<br>
**Related Diagram:** [diagrams/02_component_architecture.mmd](diagrams/02_component_architecture.mmd) · [diagrams/02_component_architecture.svg](diagrams/02_component_architecture.svg)

Logical components are grouped into **9 cohesive Go packages** under `internal/` (including dependency-neutral `internal/domain`) plus **2 independent composition roots** under `cmd/`.

---

## 1. Domain & Composition Roots (`internal/domain`, `cmd/*`)

| Package / Component | Responsibility | Dependencies | State Owned | Boundary / Notes |
|---|---|---|---|---|
| `internal/domain` | Dependency-neutral value types, IDs, enums, error categories, immutable snapshot structs | **Stdlib only** | None | Shared vocabulary — zero business logic, zero I/O |
| `cmd/netweave-desktop` + `desktop/` | **Desktop composition root:** wires `app`, `netintel`, `orchestrator`, `transfer`, `platform`, `store` (desktop DB), `security`, `diag`, and Wails v3 bridge/Svelte 5 UI | All desktop `internal/*` | Ephemeral UI view state only | Sole place constructing concrete adapters across packages; UI never touches OS/DB |
| `cmd/netweave-receiver` | **Headless receiver composition root:** wires only `transfer` (receiver mode), `store` (receiver DB), `security`, and `diag` | `domain`, `transfer`, `store`, `security`, `diag` | Receiver listener lifecycle | **No** desktop UI, **no** SOCKS5 proxy, **no** active network probes, **separate** SQLite DB |

## 2. Authoritative Runtime State Ownership (`ARC-03`)

There is **no** universal mutable `StateStore`. Exactly one domain owner mutates each state category and publishes **deeply immutable, versioned snapshots** (copied on publish so readers cannot mutate backing maps/slices):

| State Domain | Sole Authoritative Owner | Snapshot / Version | Reconciliation Mechanism |
|---|---|---|---|
| Application lifecycle & config | `internal/app` (`LifecycleManager`, `ConfigManager`) | `ConfigVersion` / `PolicyRevision` | Read current immutable config on demand |
| Interface state & generation | `internal/netintel` (`InterfaceRegistry`) | `RegistryVersion` + per-interface `InterfaceGeneration` | Coalesced wake → re-read latest snapshot |
| Passive & active telemetry | `internal/netintel` (`TelemetryCollector`) | Bounded ring snapshots | Conflated/sampled (UI drops stale frames) |
| Path health assessments | `internal/netintel` (`HealthEvaluator`) | `HealthVersion` | Coalesced wake → re-read latest snapshot |
| Workloads & scheduling decisions | `internal/orchestrator` (`AllocationEngine`) | `DecisionSeq` + bounded ring | Sync read / coalesced UI notify |
| Path resource reservations | `internal/orchestrator` (`ReservationLedger`) | `ReservationID` + lease expiry + `PolicyRevision` | Expire/reconcile on every admit/release tick |
| Transfer & segment runtime state | `internal/transfer` (`TransferManager`) | `TransferVersion` + `AttemptID` | Durable DB reconciliation on restart |
| Durable records | `internal/store` (`SQLiteOwner`) | SQLite transactions (`user_version`) | Single serialized writer; short tx |

## 3. Application Coordination Layer (`internal/app`)

- **Lifecycle Manager:** Deterministic startup/shutdown sequence, root `context.Context` cancellation, `sync.WaitGroup` tracking.
- **Configuration Manager:** Load, validate, and publish immutable `Config` + `PolicyRevision`; redact secrets.
- **Service Coordinator & Command Handler:** Validates and dispatches typed user commands across injected consumer-owned interfaces. **No engine imports `internal/app`.**

## 4. Network Intelligence Engine (`internal/netintel`)

- **DHIM & Interface Registry:** Calls `platform` discovery + hot-plug events, correlates std/native records, flags conflicts as `uncertain`, increments `InterfaceGeneration` on removal/re-add/identity change.
- **Capability & Sentinel Normalizer:** Normalizes MTU sentinels (`4294967295`/`-1`/`0`), tri-state `hasGateway`, optional counters (`*uint64`).
- **Passive Telemetry:** Monotonic `InOctets`/`OutOctets` deltas; resets emit `unavailable`.
- **Active Path Probes & DNS Evaluator:** Bounded probe pool for RTT, jitter, loss, gateway/target reachability, shared-egress detection, and optional interface-scoped DNS.
- **Path Health Evaluator:** Computes `0–100` score and `HEALTHY`/`DEGRADED`/`DOWN`/`UNKNOWN` with hysteresis; publishes immutable snapshots.

## 5. Traffic Orchestration Engine (`internal/orchestrator`) — **Shared Allocation Authority (`ARC-02`)**

Single global authority shared by **both** SOCKS5 connections and multipath transfers:
- **Workload Classifier:** Maps 3 configurable loopback SOCKS5 listeners (example ports `10801`/`10802`/`10803`) or direct transfer metadata to `WorkloadProfile` (**no DPI / transparent classification**).
- **Policy & Eligibility Evaluator:** Enforces allow/deny lists, metered-network rules, strict vs. authorized fallback, and `PolicyRevision` fencing.
- **Admission Control & Reservation Ledger:** Tracks global per-path concurrency/slot reservations (`ReservationID`), lease expiration, explicit release, fairness/starvation guards, and prevents contradictory allocations between proxy and transfer workloads.
- **Global Path Allocator & Explainable Decision Log:** Returns ranked path decisions + fallback lists + rejection reasons (separate from transfer-level segment planning inside `internal/transfer`).
- **Multi-Listener SOCKS5 Proxy:** RFC 1928 `CONNECT` (`ATYP` `0x01`/`0x03`/`0x04`); rejects `BIND`/`UDP ASSOCIATE` (`0x07`); self-dial loop guard (`0x02`); bounded handshakes, sessions, buffers, and timeouts.

## 6. Multipath Transfer Engine (`internal/transfer`)

- **Transfer Manager & Recovery Reconciler:** Owns transfer sessions (`PENDING`→`ACTIVE`/`PAUSED`/`COMPLETED`/`FAILED`), reconciles temp files vs. SQLite on restart, distinguishes **process-crash recovery** from **power-loss durability**.
- **Segment Planner (transfer-local only):** Streaming file chunking + full-file SHA-256 manifest; never duplicates global path policy — requests path leases from `orchestrator`'s reservation interface.
- **Bounded Workers & Peer Comm:** TLS 1.3 TCP workers using `AttemptID` fencing, bounded retry/backoff, and reassignment of stalled/unACKed segments.
- **Receiver Session Handler (`ARC-05`):** Authenticates `PeerID` via trust enrollment/revocation store, checks per-transfer authorization, enforces storage quotas, creates safe temp files (`O_CREATE|O_EXCL`, restrictive perms), rejects symlinks **and Windows reparse points**, protects against filesystem TOCTOU races, applies explicit destination collision policy, tracks 5 durability states before sending ACK, and atomically publishes final files only after full SHA-256 verification.

## 7. Infrastructure Packages

- **`internal/platform`:** Sole build-tag OS layer (`windows`, `linux`, fallback). Exposes discovery, hot-plug events, interface-bound socket dialing, interface-scoped DNS, capability detection, and typed error translation. No route/DNS/firewall edits.
- **`internal/store`:** Sole owner of `*sql.DB` (desktop and receiver use **separate** DB files). Serialized single writer, short tx, bounded queues (drops conflatable telemetry, never checkpoints), `ctx` timeouts, no nested conn acquisition inside tx, WAL checkpoint & retention.
- **`internal/security`:** TLS 1.3 min config, `PeerID` auth/trust store/revocation interface, constant-time token comparison, destination/loopback policy, symlink/reparse-point-aware file confinement, input validation, and secret redaction.
- **`internal/diag`:** Structured `log/slog`, redacted snapshot export, bounded event timeline, non-intrusive local self-test (`< 2 s`).
