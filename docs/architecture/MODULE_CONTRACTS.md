# NetWeave Orchestration — Module Contracts

**Document ID:** `NW-ARCH-MOD-01`<br>
**Phase:** 01.3 — Module Contract Design<br>
**Architecture Baseline:** `c6a472a68e4f0bd50079b01deb0569b0ee21bef0`<br>
**Scope:** Documentation-only contracts for all **23** logical modules grouped into **9** cohesive `internal/` packages + **2** composition roots. Go snippets are illustrative contracts — no `.go` implementation files exist yet.

---

## Contract Conventions (Apply to All Modules)

- **Caller & result ownership:** Callers own returned immutable snapshot values; callee owns internal mutable maps. Returned `error` values wrap `domain.ErrorCategory` (`errors.As` / `errors.Is`).
- **Cancellation & timeouts:** Every I/O or blocking method takes `ctx context.Context` as arg 1, honors `ctx.Done()` promptly, and applies an internal deadline cap from validated config.
- **Synchronization:** No module holds an internal mutex across network I/O, disk I/O, or SQLite transactions. All snapshots are deep-copied on publish.
- **Package rule:** Only `cmd/netweave-desktop` and `cmd/netweave-receiver` wire concrete dependencies; engines never import `internal/app`, `internal/platform`, `internal/store`, or each other.

---

## 1. `MOD-01` — Application Lifecycle & Composition (`internal/app`)
- **Responsibility:** Deterministic init order, `ProcessInstanceID` generation (`MC-03`), root `context.Context`, OS signal handling, `WaitGroup` drain, graceful shutdown (`<= ShutdownTimeout`).
- **Non-responsibility:** Business logic, SQL queries, OS socket calls, or importing engine internals downward.
- **Dependencies:** Consumer-owned `StartStopper` interfaces injected by composition root (`cmd/*`); `internal/diag`.
- **Interface:**
```go
type Service interface {
    Start(ctx context.Context) error
    Stop(ctx context.Context) error // idempotent, bounded by ctx
}
type LifecycleManager interface {
    Run(ctx context.Context) error
    InstanceID() domain.ProcessInstanceID // fresh per process start; never restored from DB
    RequestShutdown(reason string)
    State() domain.AppState // read-only atomic state
}
```
- **Restart fencing (`MC-03`):** Generates a fresh `ProcessInstanceID` on every launch. Live sockets, active reservations, monotonic deadlines, runtime `InterfaceGeneration`, scheduling decisions, and in-flight worker `AttemptID` values are **never** blindly restored from SQLite — operational state is rebuilt from current OS observations and reconciled durable transfer records.
- **Pre/Postconditions:** `Start` runs strictly once in dependency order; `Stop` runs in exact reverse order even on partial startup failure.
- **State / Sync / Cleanup:** Owns `AppState`, root cancel func, service slice; serialized by single lifecycle mutex (never held during `Stop` callbacks).
- **Cancel / Timeout / Errors:** Cancels root `ctx`, waits up to `ShutdownTimeout`, logs unfinished services, returns `ErrInternal` / `ErrCanceled`.
- **Retry / Idempotency / Security:** `Stop` is idempotent; never leaks tokens in shutdown logs.
- **Platform / Doubles / AC:** Identical across OS (`SIGINT`/`SIGTERM` + Windows console/window close). Double: `fakeService`. AC: `AC-18` (`FR-LC-01`–`03`).

## 2. `MOD-02` — Configuration & Policy Management (`internal/app`)
- **Responsibility:** **Sole authoritative owner** of runtime & persisted config (`MC-05`). Loads and validates in strict precedence order: (1) built-in safe defaults → (2) optional non-secret config file → (3) persisted DB preferences (`app_settings` / `network_policies`) → (4) environment variables → (5) explicit CLI overrides. Distinguishes **live-reconfigurable** vs. **restart-required** settings and **runtime overrides** vs. **persistent changes**; validates atomically before activation and rolls back on failure.
- **Non-responsibility:** Two independently writable config stores with ambiguous conflict resolution; persisting plaintext secrets in DB/logs/exports.
- **Dependencies:** `domain`, `security` (redactor/validator), `diag`, consumer `ConfigStore`.
- **Interface:**
```go
type ConfigProvider interface {
    Current() domain.ConfigSnapshot // lock-free immutable copy
    UpdatePolicy(ctx context.Context, cmd domain.UpdatePolicyCmd) (domain.PolicyRevision, error) // atomic validate+persist+publish
    ApplyRuntimeOverride(cmd domain.RuntimeOverrideCmd) error // ephemeral, non-persisted
    Watch() <-chan struct{} // coalesced buf=1 wake
}
```
- **Pre/Postconditions:** Rejects invalid ports, negative limits, conflicting listener ports, or non-loopback proxy without auth (`ErrInvalidConfig`). Failed persist or validation leaves the prior `ConfigSnapshot` and `PolicyRevision` untouched (atomic rollback).
- **State / Sync / Cleanup:** Owns atomic pointer to `ConfigSnapshot` + monotonic `PolicyRevision`; closes watch channel on stop.
- **Errors / Retry / Security:** Non-retryable `ErrInvalidConfig`, `ErrPolicyRejected`, `ErrDatabase`. Redacts secrets on export.
- **Platform / Doubles / AC:** OS app-data path resolved by composition root. Double: `memConfigStore`. AC: `AC-08`, `AC-16`, `AC-17` (`FR-PS-02`, `FR-SC-05`).

## 3. `MOD-03` — Interface Discovery & Classification (`internal/netintel` + `internal/platform`)
- **Responsibility:** Call platform discovery adapter, correlate std + native records, preserve `classificationBasis` & `uncertain`, normalize sentinels (`MTU`, tri-state `hasGateway`, `*uint64`), exclude Npcap loopback/virtual/conflicted adapters from physical uplinks.
- **Non-responsibility:** Active probing, socket binding, route editing, or guessing physical hardware from display names alone.
- **Dependencies:** `domain`, `diag`, consumer `PlatformDiscoverer`.
- **Interface:**
```go
type PlatformDiscoverer interface {
    Discover(ctx context.Context) ([]domain.RawAdapterRecord, []string, error)
}
type Classifier interface {
    Classify(std *domain.RawStdRecord, nat *domain.RawNativeRecord) (domain.InterfaceClass, []string, bool)
}
```
- **Pre/Postconditions:** Never traverses failed/invalid native buffers (`P01-F01`); name/MAC/index conflicts set `uncertain=true` (`P01-F02`).
- **State / Sync / Cleanup:** Stateless pure transform (caller owns output slice); zero OS handles retained.
- **Cancel / Timeout / Errors:** Honors `ctx`; returns `ErrUnsupportedCapability` / `ErrInternal` / partial warnings.
- **Platform / Doubles / AC:** Windows uses `GetAdaptersAddresses` + `GetIfEntry2Ex` (`P01` verified); Linux uses `rtnetlink` + `/sys/class/net` (unverified). Double: `fakeDiscoverer`. AC: `AC-01`, `AC-07` (`FR-IF-01`, `FR-IF-02`, `FR-IF-05`).

## 4. `MOD-04` — Interface Identity, Generation & Registry (`internal/netintel`)
- **Responsibility:** Sole owner of runtime `NetworkInterface` map, composite `HardwareIdentity` correlation, `NetworkProfileID` association, monotonic `InterfaceGeneration` fencing, hot-plug event subscription, and eligibility flag computation.
- **Non-responsibility:** Guessing adapter identity from MAC alone (MAC can be randomized/missing); mutating OS interfaces.
- **Dependencies:** `domain`, `diag`, consumer `InterfaceWatcher`.
- **Interface:**
```go
type InterfaceRegistry interface {
    Snapshot() domain.RegistrySnapshot // deeply immutable
    Lookup(id domain.InterfaceID, gen domain.InterfaceGeneration) (domain.NetworkInterface, error)
    Watch() <-chan struct{} // coalesced buf=1
    Run(ctx context.Context) error
}
```
- **Pre/Postconditions:** Removal/re-add/identity conflict bumps `InterfaceGeneration`; `Lookup` returns `ErrStaleInterface` on mismatch.
- **State / Sync / Cleanup:** Single owning goroutine publishes deep-copied snapshot via `atomic.Pointer`; closes native watcher cleanly on stop.
- **Cancel / Timeout / Errors:** Watcher failure falls back to bounded polling; emits `ErrUnsupportedCapability` warning.
- **Platform / Doubles / AC:** Windows `NotifyIpInterfaceChange`; Linux `rtnetlink` multicast (fallback poll `<= 5 s`). Double: `fakeWatcher` + `fakeClock`. AC: `AC-01`, `AC-02` (`FR-IF-03`, `FR-IF-04`, `FR-IF-06`, `NFR-03`).

## 5. `MOD-05` — Passive Telemetry (`internal/netintel`)
- **Responsibility:** Sample `InOctets`/`OutOctets` deltas over monotonic clock (`time.Duration`), compute RX/TX host-wide interface byte rates, handle counter resets/wraps/gaps honestly (`null`, never negative).
- **Non-responsibility:** Labeling passive rates as available bandwidth or application goodput; triggering active probes.
- **Dependencies:** `domain`, `diag`, `InterfaceRegistry`, consumer `CounterReader` & `TelemetrySink`.
- **Interface:**
```go
type TelemetryCollector interface {
    Latest() domain.TelemetrySnapshot // deeply immutable
    Run(ctx context.Context) error
}
```
- **State / Sync / Cleanup:** Owns previous counter map & bounded ring buffer; drops low-priority DB summary pushes if queue saturated.
- **Cancel / Timeout / Errors:** Stops promptly on `ctx.Done()`; counter error emits unavailable sample + warning.
- **Platform / Doubles / AC:** Double: `fakeCounterReader` + `fakeClock`. AC: `AC-03`, `AC-19` (`FR-NI-01`, `NFR-06`, `NFR-07`).

## 6. `MOD-06` — Active Path Probes (`internal/netintel`)
- **Responsibility:** Bounded worker pool executing configured TCP/probe RTT, jitter, loss, gateway/target reachability, shared-egress IP detection, and optional DNS probe bound to each eligible `(InterfaceID, InterfaceGeneration)`.
- **Non-responsibility:** Uncontrolled external scanning or bulk bandwidth testing (`iperf3` stays manual diagnostic only).
- **Dependencies:** `domain`, `diag`, consumer `PathDialer` & `DNSResolver`.
- **Interface:**
```go
type ProbeRunner interface {
    LatestSamples() domain.ProbeSnapshot
    Run(ctx context.Context) error
}
```
- **State / Sync / Cleanup:** Owns sliding windows per `(PathRef, Endpoint)`; discards samples from stale `InterfaceGeneration`.
- **Cancel / Timeout / Errors:** Per-probe strict timeout; classifies timeout/refused as loss sample (`ErrTimeout` / `ErrBindFailed`).
- **Security / Platform / Doubles / AC:** Only probes operator-configured endpoints. Double: `fakeDialer` + `fakeClock`. AC: `AC-04`, `AC-05` (`FR-NI-02`–`06`, `NFR-04`).

## 7. `MOD-07` — Health Scoring & Path Assessment (`internal/netintel`)
- **Responsibility:** Sole owner of `HealthSnapshot` (`0–100` score, `HEALTHY`/`DEGRADED`/`DOWN`/`UNKNOWN`), staleness decay, and hysteresis deadband preventing flapping.
- **Non-responsibility:** Making scheduling/policy decisions or issuing reservations.
- **Dependencies:** `domain`, `diag`, `TelemetryCollector`, `ProbeRunner`.
- **Interface:**
```go
type HealthEvaluator interface {
    Snapshot() domain.HealthSnapshot // immutable, versioned
    Watch() <-chan struct{}          // coalesced buf=1
}
```
- **State / Sync / Cleanup:** Single evaluator goroutine owns per-path hysteresis state machines; passive-only links never emit false `DOWN` from zero traffic.
- **Errors / Doubles / AC:** Missing/stale inputs drop state to `UNKNOWN`. Double: synthetic metric feed. AC: `AC-04` (`FR-NI-07`, `NFR-04`, `NFR-05`).

## 8. `MOD-08` — Workload Classification (`internal/orchestrator`)
- **Responsibility:** Deterministic mapping from configured SOCKS5 listener port (`10801`/`10802`/`10803` examples), direct transfer metadata, or explicit rules to `WorkloadProfile` + reason tag.
- **Non-responsibility:** Deep packet inspection or transparent classification of arbitrary browser traffic.
- **Dependencies:** `domain`.
- **Interface:**
```go
type WorkloadClassifier interface {
    Classify(req domain.WorkloadRequest) domain.WorkloadProfile
}
```
- **Pre/Postconditions:** Always yields a valid profile (defaults safely to `balanced` with reason `default-balanced`).
- **State / Sync:** Pure function over immutable `ConfigSnapshot`. Double: table-driven unit tests. AC: `AC-08` (`FR-WC-01`–`04`).

## 9. `MOD-09` — Path Eligibility & Scheduling (`internal/orchestrator`)
- **Responsibility:** Shared global path-selection authority combining `RegistrySnapshot`, `HealthSnapshot`, `ConfigSnapshot`/`PolicyRevision`, and `ReservationLedger` capacity. Produces ranked `SchedulingDecision` with explainable rejection reasons.
- **Non-responsibility:** File-level chunk/segment ordering (`MOD-15`), socket dialing (`MOD-13`), or silent policy bypass.
- **Dependencies:** `domain`, `diag`, `MOD-07` snapshot reader, `MOD-10` reservation authority.
- **Interface:**
```go
type PathAllocator interface {
    SelectAndReserve(ctx context.Context, req domain.WorkloadRequest) (domain.SchedulingDecision, domain.ReservationLease, error)
    RecentDecisions(limit int) []domain.DecisionRecord
}
```
- **State / Sync:** Owns bounded `DecisionRecord` ring buffer; respects hard pins, metered rules, strict vs. authorized fallback, and `PolicyRevision` fencing.
- **Errors / Doubles / AC:** Returns `ErrNoEligiblePath`, `ErrPolicyRejected`, `ErrResourceExhausted`. Double: deterministic snapshot fixture. AC: `AC-08`, `AC-10` (`FR-TO-01`–`03`, `FR-TO-07`, `NFR-05`).

## 10. `MOD-10` — Resource Admission & Reservations (`internal/orchestrator`)
- **Responsibility:** Sole owner of `ReservationLedger`, explicitly distinguishing **pending reservations** (`PENDING`/`GRANTED` with expiry TTL) from **active resource allocations** (`ACTIVE`/`IN_USE` bound to an established connection/worker) (`MC-01`). Tracks per-path concurrency slots, activation, renewal, idempotent release, cancellation/worker failure cleanup, policy-change handling, fairness/starvation guards across **both** proxy flows and multipath transfers.
- **Non-responsibility:** Enforcing OS-level bandwidth shaping that the scheduler cannot guarantee; deciding file segments.
- **Dependencies:** `domain`, `diag`.
- **Interface:**
```go
type ReservationLedger interface {
    Reserve(path domain.PathRef, wl domain.WorkloadID, profile domain.WorkloadProfile, rev domain.PolicyRevision, ttl time.Duration) (domain.ReservationLease, error)
    Activate(id domain.ReservationID) error // PENDING/GRANTED -> ACTIVE; prevents expiry eviction of live conns
    Renew(id domain.ReservationID, ttl time.Duration) error
    Release(id domain.ReservationID) // idempotent across all states
    RevokePending(currentRev domain.PolicyRevision, validPath func(domain.PathRef) bool) int
    Snapshot() domain.ReservationSnapshot
}
```
- **Pre/Postconditions (`MC-01`):** Expired **pending** reservations reclaim automatically, **never** evicting an `ACTIVE` established connection from accounting. On `PolicyRevision` bump, pending reservations on invalid/denied paths are revoked while existing `ACTIVE` connections are drained naturally (unless explicitly hard-revoked by policy/link-down). Duplicate `Release` is a safe no-op.
- **State / Sync / Cleanup:** Guarded by small mutex (no I/O inside lock); timer sweeps expired leases cleanly.
- **Doubles / AC:** `fakeClock` expiry/fairness tests. AC: `AC-08`, `AC-10`, `AC-12` (`FR-TO-01`, `NFR-12`).

## 11. `MOD-11` — SOCKS5 Listener & Connection Lifecycle (`internal/orchestrator`)
- **Responsibility:** Three configurable loopback RFC 1928 `CONNECT` listeners sharing `MOD-09`/`MOD-10`; validates auth method, command (`CONNECT` only), `ATYP` (`0x01`/`0x03`/`0x04`), destination policy, self-dial loop guard; relays TCP with half-close and releases lease on exit.
- **Non-responsibility:** `BIND`, `UDP ASSOCIATE` (rejected `0x07`), transparent interception, or established TCP migration.
- **Dependencies:** `domain`, `security`, `diag`, `MOD-08`, `MOD-09`, `MOD-10`, consumer `PathDialer` & `DNSResolver`.
- **Interface:**
```go
type ProxyServer interface {
    Start(ctx context.Context) error
    Stop(ctx context.Context) error
    ActiveSessions() int
}
```
- **Security / Bounds:** Loopback default; refuses non-loopback without auth; bounded concurrent sessions, handshake timeout, buffer size; blocks self-referential listener ports (`0x02`).
- **Errors / Retry:** Strict mode fails immediately; authorized fallback retries **only pre-connect** on allowed candidates.
- **Doubles / AC:** `fakeDialer` + `curl --socks5-hostname` integration. AC: `AC-09`, `AC-10` (`FR-TO-04`–`06`, `FR-SC-02`, `NFR-12`).

## 12. `MOD-12` — Interface-Specific DNS (`internal/platform`)
- **Responsibility:** Resolve domain names using explicit interface-bound UDP/TCP DNS queries when per-interface DNS server info is available; explicitly report `bound` vs. `os-resolver-fallback`.
- **Non-responsibility:** Blocking OS-wide or unrelated application DNS leaks; modifying system DNS settings.
- **Dependencies:** `domain`, `security`.
- **Interface:**
```go
type DNSResolver interface {
    Resolve(ctx context.Context, path domain.PathRef, host string, family domain.AddressFamily) (domain.DNSResult, error)
}
```
- **Errors / Platform:** Strict timeout; returns `ErrDNSFailure` or `ErrStaleInterface`. `DNSResult.Mode` honestly indicates `bound` vs. `os-resolver-fallback`.
- **Doubles / AC:** Local fake DNS server / `fakeResolver`. AC: `AC-06`, `AC-09` (`FR-NI-06`, `FR-TO-05`, `RC-03`).

## 13. `MOD-13` — Interface-Bound Sockets (`internal/platform`)
- **Responsibility:** Validate `(InterfaceID, InterfaceGeneration)` currency immediately before `setsockopt()`/`connect()`; bind explicit `"tcp4"`/`"tcp6"` sockets using Windows `IP_UNICAST_IF` (net byte order) / `IPV6_UNICAST_IF` (host byte order) or Linux `SO_BINDTODEVICE` (one-shot on unbound socket); translate OS errors to `domain.ErrorCategory`.
- **Non-responsibility:** Proving physical egress (requires `P03`–`P04`); claiming failed attempts emit zero wire packets; rebinding existing Linux sockets.
- **Dependencies:** `domain`, `security`.
- **Interface:**
```go
type PathDialer interface {
    DialContext(ctx context.Context, path domain.PathRef, ep domain.Endpoint, strict bool) (net.Conn, domain.DialMetadata, error)
}
```
- **Platform / Security / Errors:** Fresh socket per binding (no socket reuse across paths); rejects mismatched `(LocalAddr, ifIndex)` (`ErrBindFailed`) and stale generation (`ErrStaleInterface`).
- **Doubles / AC:** `fakeDialer` (unit), `P03`–`P04` (Windows physical), native Linux test. AC: `AC-06`, `AC-07` (`FR-NB-01`–`05`, `RC-03`).

## 14. `MOD-14` — Transfer Session Management (`internal/transfer`)
- **Responsibility:** Sole owner of runtime `TransferSession` map; handles `Start`, `Pause`, `Resume`, `Cancel`; requests/releases global path leases from `MOD-10`; coordinates restart reconciliation (`MOD-19`).
- **Non-responsibility:** Global path policy (`MOD-09`) or wire framing details (deferred to protocol phase).
- **Dependencies:** `domain`, `security`, `diag`, consumer `LeaseClient`, `TransferStore`, `SenderTransport`.
- **Interface:**
```go
type TransferManager interface {
    Start(ctx context.Context, req domain.StartTransferCmd) (domain.TransferID, error)
    Pause(ctx context.Context, id domain.TransferID) error
    Resume(ctx context.Context, id domain.TransferID) error
    Cancel(ctx context.Context, id domain.TransferID) error
    Snapshot() domain.TransferSnapshot
}
```
- **State / Sync / Cleanup:** Serializes session transitions; cancels worker contexts & releases leases cleanly on pause/cancel/shutdown.
- **Doubles / AC:** `memTransferStore`, `fakeTransport`, `fakeLeaseClient`. AC: `AC-12`, `AC-14` (`FR-MT-08`, `FR-MT-09`, `FR-LC-04`).

## 15. `MOD-15` — Segment Planning & Dispatch (`internal/transfer`)
- **Responsibility:** Streaming manifest creation (file size, offset/length descriptors, segment + full-file SHA-256 without buffering full file); adaptive dispatch of pending segments to idle leased workers avoiding slow-path tail stall.
- **Non-responsibility:** Global admission control (consumes leases from `MOD-10`).
- **Dependencies:** `domain`, consumer `FileReader`.
- **Interface:**
```go
type SegmentPlanner interface {
    BuildManifest(ctx context.Context, srcPath string, segSize int64) (domain.TransferManifest, error)
    NextPending(path domain.PathRef) (domain.SegmentDescriptor, domain.AttemptID, bool)
}
```
- **Bounds / Doubles / AC:** Constant streaming RAM (`NFR-07`, `NFR-09`). Double: in-memory reader + asymmetric mock workers. AC: `AC-11`, `AC-12` (`FR-MT-01`, `FR-MT-03`).

## 16. `MOD-16` — Sender & Receiver Operations (`internal/transfer`)
- **Responsibility:** Bounded per-path TLS 1.3 sender workers + standalone receiver session loop (`cmd/netweave-receiver`). Sender attaches `(TransferID, SegmentID, AttemptID)` to every attempt; receiver requires `PeerID` auth (`MOD-21`) and per-transfer authorization before accepting data.
- **Non-responsibility:** Starting UI, SOCKS5 proxy, or `netintel` probes on receiver (`ARC-06`).
- **Dependencies:** `domain`, `security`, `diag`, consumer `PathDialer` (sender), `ReceiverStorage` (receiver), `PeerAuth` (`MOD-21`).
- **Interface:**
```go
type ReceiverServer interface {
    Serve(ctx context.Context, ln net.Listener) error
}
```
- **Security / Bounds:** TLS 1.3 min; bounded concurrent peers/streams, frame sizes, read/write deadlines; rejects unauthorized transfers.
- **Doubles / AC:** Loopback TLS 1.3 tests with test certs. AC: `AC-12`, `AC-15` (`FR-MT-02`, `FR-MT-10`, `FR-SC-01`).

## 17. `MOD-17` — Segment Verification & Acknowledgements (`internal/transfer`)
- **Responsibility:** Enforce the exact durability boundary (`MC-06`): file write completion → segment integrity verification → required filesystem sync (`fsync`/flush) → SQLite transaction commit → ACK eligibility. **SQLite transactions and filesystem operations are NOT one atomic transaction.** Handles all 6 acknowledgement cases (`MC-04`) using authenticated `(TransferID, SegmentID, AttemptID, expectedSHA256)`: (1) duplicate ACK, (2) **valid late ACK** from an older attempt (accepted idempotently if digest matches — does **not** discard legitimate durable completion), (3) stale reservation event, (4) ACK for canceled transfer, (5) conflicting integrity metadata (`ErrIntegrityFailure`, never overwrites), (6) already-completed segment (no double-counting of useful bytes or completion).
- **Non-responsibility:** Sending ACK prior to disk write + required sync + durable checkpoint commit.
- **Dependencies:** `domain`, consumer `DurableWriter`.
- **Interface:**
```go
type SegmentVerifier interface {
    Accept(ctx context.Context, desc domain.SegmentDescriptor, attempt domain.AttemptID, payload io.Reader) (domain.SegmentAcknowledgement, error)
    Finalize(ctx context.Context, id domain.TransferID, expectedSHA256 string) error
}
```
- **Errors / Doubles / AC:** Digest/offset mismatch returns `NACK` (`ErrIntegrityFailure`); write failure withholds ACK. Double: bit-flip & write-fail injectors. AC: `AC-13`, `AC-14` (`FR-MT-04`, `FR-MT-07`).

## 18. `MOD-18` — Failure Recovery & Retransmission (`internal/transfer`)
- **Responsibility:** Track per-segment attempt deadlines, capped exponential backoff retries, mark stale `AttemptID` failed on path drop, return unACKed segments to pending queue for reassignment on surviving leased path.
- **Non-responsibility:** Infinite retry loops or retrying non-retryable auth/integrity-permanent/quota errors.
- **Dependencies:** `domain`.
- **Interface:**
```go
type RetryPolicy interface {
    OnFailure(seg domain.SegmentID, attempt domain.AttemptID, cat domain.ErrorCategory) (retry bool, delay time.Duration)
}
```
- **Doubles / AC:** `fakeClock` + drop-socket fault injection. AC: `AC-13` (`FR-MT-05`, `FR-EH-02`).

## 19. `MOD-19` — Filesystem & Durable-State Reconciliation (`internal/transfer` + `internal/security`)
- **Responsibility:** Safe temp file creation (`O_CREATE|O_EXCL`, restrictive mode `0600`), symlink **and Windows reparse-point** rejection, TOCTOU mitigation, storage quota enforcement, explicit collision policy (`fail`/`rename`/`overwrite`), DB-vs-temp reconciliation on restart, atomic final-file promotion after SHA-256 pass.
- **Non-responsibility:** Claiming OS page-cache persistence equals power-loss durability without explicit `fsync`/flush.
- **Dependencies:** `domain`, `security`.
- **Interface:**
```go
type StagedFileStore interface {
    OpenOrCreate(ctx context.Context, id domain.TransferID, relName string, totalSize int64, collision domain.CollisionPolicy) (domain.StagedFileHandle, error)
    Reconcile(ctx context.Context, rec domain.TransferRecord) (domain.ReconcileResult, error)
    PublishFinal(ctx context.Context, id domain.TransferID, h domain.StagedFileHandle) error
}
```
- **Security / Errors:** Rejects `..`, absolute paths, drive letters, NUL bytes, symlinks, Windows reparse points (`ErrPolicyRejected`/`ErrInvalidConfig`); enforces quota (`ErrStorageExhausted`).
- **Doubles / AC:** Temp-dir traversal/symlink/truncated-file fault tests. AC: `AC-14`, `AC-15` (`FR-MT-06`, `FR-MT-09`, `FR-SC-03`).

## 20. `MOD-20` — Database & Transaction Ownership (`internal/store`)
- **Responsibility:** Sole owner of `*sql.DB` (desktop and receiver use **separate** DB files). Separates **lossy telemetry persistence** (bounded drop/conflate queue) from **correctness-critical transfer persistence** (bounded priority queue with explicit accept/reject, backpressure, commit-result acknowledgement, fair scheduling so telemetry never starves checkpoints, `ctx` cancellation, and shutdown drain) (`MC-02`). Never silently drops a critical transfer checkpoint. Enforces short transactions, **no nested conn acquisition inside tx**, per-connection PRAGMAs, WAL checkpoint & retention pruning, and forward migrations.
- **Non-responsibility:** Sharing one DB across processes or treating WAL/`SetMaxOpenConns(1)` alone as sufficient correctness.
- **Dependencies:** `domain`, `security`.
- **Interface:**
```go
type Store interface {
    Migrate(ctx context.Context) error
    EnqueueTelemetry(sample domain.TelemetrySummary) bool // lossy: explicit false when full
    SaveTransferCheckpoint(ctx context.Context, cp domain.TransferCheckpoint) error // critical: waits for commit or error
    LoadIncompleteTransfers(ctx context.Context) ([]domain.TransferRecord, error)
    CheckpointWAL(ctx context.Context) error
    Close() error
}
```
- **Doubles / AC:** In-memory/temp SQLite concurrent stress + deadlock test. AC: `AC-16` (`FR-PS-01`–`04`, `RC-05`).

## 21. `MOD-21` — Peer Authentication & Authorization (`internal/security`)
- **Responsibility:** TLS 1.3 config (`MinVersion: tls.VersionTLS13`), authenticated `PeerID` verification (constant-time token compare or pinned mTLS cert), trust enrollment/revocation lookup contract, per-transfer authorization check (`can peer upload to root?`), secret redaction filter.
- **Non-responsibility:** Storing plaintext secrets in logs/exports; defining final certificate enrollment wire messages (deferred to protocol/security phase).
- **Dependencies:** `domain`.
- **Interface:**
```go
type PeerAuthenticator interface {
    Authenticate(state tls.ConnectionState, presentedToken []byte) (domain.PeerID, error)
    AuthorizeTransfer(peer domain.PeerID, relTarget string, sizeBytes int64) error
    IsRevoked(peer domain.PeerID) bool
}
```
- **Errors / Doubles / AC:** Returns `ErrAuthFailure` / `ErrPolicyRejected`. Double: `fakePeerAuth` + negative TLS 1.2/revoked-peer tests. AC: `AC-15` (`FR-MT-10`, `FR-SC-01`, `FR-SC-05`).

## 22. `MOD-22` — Diagnostics & Error Reporting (`internal/diag`)
- **Responsibility:** Structured `log/slog` wrapper with mandatory secret redaction, bounded event timeline ring buffer, redacted JSON diagnostic snapshot export, non-intrusive local self-test (`< 2 s`, zero external probes).
- **Non-responsibility:** Uploading telemetry externally or modifying OS state.
- **Dependencies:** `domain`, `security`.
- **Interface:**
```go
type Diagnostics interface {
    Logger(component string) *slog.Logger
    RecordEvent(ev domain.DiagnosticEvent)
    ExportSnapshot(ctx context.Context) ([]byte, error)
    RunSelfTest(ctx context.Context) domain.SelfTestReport
}
```
- **Doubles / AC:** Buffer sink checking zero raw secret leaks. AC: `AC-15`, `AC-18` (`FR-DG-01`–`04`, `FR-SC-05`).

## 23. `MOD-23` — Desktop Presentation Bridge (`cmd/netweave-desktop`)
- **Responsibility:** Thin Wails v3 service exposing typed Go methods to Svelte 5 JS UI, pushing coalesced/throttled DTO snapshots (~1 s nominal), mapping domain errors to clear messages, preserving honest unavailable/offline badges.
- **Non-responsibility:** Direct DB/OS/socket access, business logic, or silently substituting simulated data for live state.
- **Dependencies:** `internal/app`, `internal/domain`, Wails v3 runtime.
- **Interface:** Typed Wails-bound DTO methods (`GetDashboardSnapshot`, `UpdatePolicy`, `StartTransfer`, `PauseTransfer`, `ResumeTransfer`, `CancelTransfer`, `ExportDiagnostics`) — final bindings generated by `wails3 generate bindings`.
- **Doubles / AC:** Headless DTO mapping unit tests + manual UI check. AC: `AC-17` (`FR-UI-01`–`06`, `NFR-02`).
