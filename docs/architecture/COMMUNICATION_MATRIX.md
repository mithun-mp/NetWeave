# NetWeave Orchestration — Communication Matrix

**Document ID:** `NW-ARCH-COMM-01`<br>
**Phase:** 01.3 — Module Contract Design<br>
**Principle:** Finite queues cannot stay lossless forever under arbitrary overload. Coalesced snapshots reconcile by re-reading latest state; durable transfer checkpoints block/backpressure rather than dropping correctness records.

| Source | Destination | Operation | Data Exchanged | Sync Model | Timeout | Failure / Overload Behavior | Owner of Result |
|---|---|---|---|---|---|---|---|
| `desktop/` UI | `MOD-23` Wails Bridge | User command RPC | Typed DTO cmd (`StartTransfer`, `UpdatePolicy`, etc.) | Sync RPC | Config cmd timeout | Reject inline with `ErrorInfo` | Caller (UI) |
| `MOD-23` Bridge | `MOD-01`/`02`/`14` | Dispatch command | Typed domain cmd | Sync Go call | `ctx` deadline | Typed error returned | Coordinator |
| `MOD-04` Registry | `MOD-09`/`06`/`23` | Publish registry update | Coalesced `chan struct{}` (buf=1) + immutable `RegistrySnapshot` | Non-blocking wake + atomic read | Non-blocking | Missed wakes reconciled by reading latest version | `MOD-04` owns state; reader owns snapshot |
| `MOD-04` Registry | `MOD-03` Platform | OS interface snapshot | `[]RawAdapterRecord`, warnings | Sync Go call + `ctx` | Probe timeout | Returns error / fallback warning | `MOD-04` |
| `MOD-05` Telemetry | `MOD-20` Store | Persist summary | `TelemetrySummary` | Bounded async queue | Non-blocking enqueue | **Drop oldest/conflate** when queue full | `MOD-20` |
| `MOD-06` Probes | `MOD-13`/`12` Platform | Bound probe dial / DNS | `PathRef`, `Endpoint` | Bounded worker pool + `ctx` | Per-probe timeout | Records failed sample (no crash) | `MOD-06` |
| `MOD-07` Health | `MOD-09`/`15`/`23` | Publish health update | Coalesced wake + `HealthSnapshot` | Atomic pointer + version | Non-blocking | Reader reconciles latest version | `MOD-07` |
| `MOD-11` SOCKS5 | `MOD-09`/`10` Allocator | Select & reserve path | `WorkloadRequest` → `SchedulingDecision`, `ReservationLease` | Sync Go call (short lock) | Fast in-memory | Returns `ErrNoEligiblePath`/`ErrResourceExhausted` | `MOD-10` owns lease; `MOD-11` must `Release` |
| `MOD-14` Transfer | `MOD-10` Ledger | Request/release path lease | `PathRef`, `WorkloadID`, `PolicyRevision` | Sync Go call (short lock) | Fast in-memory | Rejects if full/stale; transfer adapts to surviving paths | `MOD-10` owns lease; `MOD-14` must `Release` |
| `MOD-11`/`16` | `MOD-13`/`12` Platform | Bound DNS & TCP dial | `(PathRef, Endpoint, strict)` | Sync syscall + `ctx` | Dial timeout | Strict fails; authorized retries allowed path pre-connect | Caller owns `net.Conn` (must `Close`) |
| `MOD-16` Sender | `MOD-16` Receiver | Send segment (TLS 1.3) | Manifest / segment / `AttemptID` | TLS 1.3 TCP stream | Segment deadline | `MOD-18` marks attempt failed & reassigns | Receiver owns temp; ACK confirms persist |
| `MOD-17` Receiver | `MOD-19` StagedFile | Write verified offset | Verified segment bytes | Sync `WriteAt` + sync | Write timeout | Failure **withholds ACK** | `MOD-19` |
| `MOD-17` Receiver | `MOD-20` Store | Commit checkpoint | `TransferCheckpoint` | Priority serialized write tx | DB timeout | Failure **withholds ACK**; tx rolled back | `MOD-20` |
| `MOD-14` Sender | `MOD-20` Store | Save transfer state | `TransferCheckpoint` | Priority serialized write tx | DB timeout | Surface error; pause transfer if persistent | `MOD-20` |
| Any module | `MOD-22` Diag | Log / event record | Redacted `slog` / `DiagnosticEvent` | Bounded ring / async | Non-blocking | Evicts oldest event; never blocks caller | `MOD-22` |
| OS Signal / Close | `MOD-01` Lifecycle | Shutdown trigger | `ctx` cancel | Broadcast channel close | `ShutdownTimeout` | Forces exit after deadline, closes DB safely | `MOD-01` |
