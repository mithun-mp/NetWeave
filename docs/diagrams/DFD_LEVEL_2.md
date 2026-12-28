# DFD Level 2 — Subprocess Decompositions (`A` – `G` + Receiver Context)

**Document ID:** `NW-DFD-L2-01` | **Sources:** `dfd/dfd_l2_*.mmd`

Each decomposition balances strictly with its parent Level 1 process flows.

## A. Dynamic Interface Management (`P2`) — [dfd/dfd_l2_p2_interfaces.mmd](dfd/dfd_l2_p2_interfaces.mmd)
`P2.1 Platform Discovery` → `P2.2 Classifier & Sentinel Normalizer` → `P2.3 Identity & Conflict Correlator` (`D2` hints) → `P2.4 Generation & Registry Publisher` (`RT`, `F-16`). Hot-plug events (`F-05`) and adapter replacement feed `P2.1` → `P2.3`, bumping `InterfaceGeneration` without deleting `D2` history.

## B. Network Intelligence (`P3`) — [dfd/dfd_l2_p3_intelligence.mmd](dfd/dfd_l2_p3_intelligence.mmd)
- `P3.1 Passive Counter Collector` → `P3.2 Monotonic Throughput Calculator` (reset → `null`).
- `P3.3 Active Probe Scheduler` (`F-08` → `F-07`) → `P3.4 Metric Normalizer` (RTT/jitter/loss/shared-egress).
- `P3.5 Health Evaluator` (hysteresis + staleness decay → `F-17` `HealthSnapshot`).
- `P3.6 Rollup Aggregator` (sums + valid counts + min/max → `F-18` lossy queue to `P8`/`D3`).

## C. Workload Scheduling & Allocation (`P4`) — [dfd/dfd_l2_p4_scheduling.mmd](dfd/dfd_l2_p4_scheduling.mmd)
`P4.1 Workload Intake` (`F-19`/`F-20`) → `P4.2 Profile Classifier` → `P4.3 Policy & Eligibility Filter` (`F-15`/`F-16`/`F-17`) → `P4.4 Reservation Admission` (pending vs. active leases, expiry, fairness) → `P4.5 Decision & Fallback Selector` (`F-21` lease, `F-22` decision ring). **One shared authority** for proxy and transfer.

## D. Network Communication (`P5`) — [dfd/dfd_l2_p5_binding.mmd](dfd/dfd_l2_p5_binding.mmd)
`P5.1 Generation & Policy Guard` → `P5.2 Interface-Scoped DNS` (`F-05`/`F-06`, labels `bound` vs. `os-resolver-fallback`) → `P5.3 Address-Family Selector` (`tcp4`/`tcp6`) → `P5.4 Bound Socket Dialer` (`IP_UNICAST_IF` / `SO_BINDTODEVICE`) → `P5.5 Reservation Activator & Error Mapper` (`F-23`).

## E. SOCKS5 Proxy (`P6`) — [dfd/dfd_l2_p6_socks5.mmd](dfd/dfd_l2_p6_socks5.mmd)
`P6.1 Loopback Listeners` (`10801`/`10802`/`10803` ex.) → `P6.2 Handshake & Optional Auth` → `P6.3 Command & Destination Validator` (reject `BIND`/`UDP` `0x07`; block self-dial `0x02`) → `P6.4 Profile & Lease Client` (`F-19`/`F-21`) → `P6.5 Scoped Dial` (`P5`) → `P6.6 Bidirectional Relay & Lease Release` (`F-04`/`F-10`).

## F. Multipath Transfer (`P7`) — [dfd/dfd_l2_p7_transfer.mmd](dfd/dfd_l2_p7_transfer.mmd)
`P7.1 Peer Auth Check` (`D4`) → `P7.2 Streaming Manifest & Segment Planner` (`F-13`) → `P7.3 Shared Lease Client` (`F-20`/`F-21`) → `P7.4 Bounded TLS 1.3 Workers` (`AttemptID`, `F-12`) → `P7.5 ACK & Idempotency Handler` (`F-11`, `MC-04`) → `P7.6 Retry/Reassign Coordinator` → `P7.7 Completion & Checkpoint Emitter` (`F-24` → `P8`/`D5`).

## G. Recovery & Persistence (`P8`) — [dfd/dfd_l2_p8_recovery.mmd](dfd/dfd_l2_p8_recovery.mmd)
`P8.1 Priority Write Queue & Fair Scheduler` (critical checkpoints vs. lossy telemetry) → `P8.2 Serialized SQLite Writer` (`synchronous=FULL`, `_txlock=immediate`) → `P8.3 Startup Recovery Loader` (`D5` + staged temp reconciliation) → `P8.4 WAL Checkpoint & Retention Pruner` (never deletes active/recoverable transfers).

## H. Receiver-Side Context (External Binary: `cmd/netweave-receiver`)
Independent executable (`D4`, `D5`, `D6`, confined `D7` staging root; **no** UI, SOCKS5, or probes):
`TLS 1.3 Accept` → `PeerID Auth & Revocation (D4)` → `Quota & Symlink/Reparse Confinement` → `Safe Temp WriteAt + SHA-256 Verify` → `fsync/Flush` → `SQLite Durable Commit (D5)` → `ACK Eligible` → `Full SHA-256 + Atomic Publish`!
