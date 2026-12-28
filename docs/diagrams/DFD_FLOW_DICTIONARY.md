# DFD Flow Dictionary (`F-01` – `F-26`)

**Document ID:** `NW-DFD-DICT-01` | **Balanced across Levels 0, 1, and 2.**

| Flow ID | Source → Dest | Data Description | Domain Types | Sensitivity | Persist? | Validation | FRs | Levels |
|---|---|---|---|---|---|---|---|---|
| `F-01` | `E1` → `P1`/`P7` | User cmds, policy edits, transfer requests | `UpdatePolicyCmd`, `StartTransferCmd` | Low–Med | Policy/tx yes | Port/range/path validation | `FR-WC-04`, `FR-MT-08`, `FR-UI-05` | L0, L1 |
| `F-02` | `P9` → `E1` | Dashboard DTOs, alerts, decision logs, diagnostics | `RegistrySnapshot`, `HealthSnapshot`, `DecisionRecord` | Low | No | Secret redaction | `FR-UI-01`–`06`, `FR-DG-03` | L0, L1 |
| `F-03` | `E2` → `P6` | SOCKS5 `CONNECT` req & outbound TCP bytes | RFC 1928 bytes | Low | No | Method/cmd/`ATYP`/bounds | `FR-TO-04`, `FR-TO-05` | L0, L1, L2-E |
| `F-04` | `P6` → `E2` | SOCKS5 replies & inbound TCP bytes | RFC 1928 reply + bytes | Low | No | Half-close/timeout | `FR-TO-04` | L0, L1, L2-E |
| `F-05` | `E3` → `P2`/`P3`/`P5` | OS interfaces, counters, hot-plug events, DNS replies | `RawAdapterRecord`, counters | Low | Hints/rollups | Buffer cap, reset check | `FR-IF-01`, `04`, `FR-NI-01`, `06` | L0, L1, L2-A/B/D |
| `F-06` | `P5` → `E3` | Bound socket dials & scoped DNS queries | `PathRef`, `Endpoint` | Low | No | Gen + family check | `FR-NB-01`–`03`, `FR-NI-06` | L0, L1, L2-D |
| `F-07` | `E4` → `P3` | Probe replies & observed client egress IP | Probe result | Low | Rollup only | Timeout/bounds | `FR-NI-02`–`05` | L0, L1, L2-B |
| `F-08` | `P3` → `E4` | Bounded RTT/reachability probes | `Endpoint` | Low | No | Configured target only | `FR-NI-02`–`05` | L0, L1, L2-B |
| `F-09` | `E5` → `P6` | Remote destination TCP response bytes | Raw TCP stream | Low | No | Relay buffer cap | `FR-TO-04` | L0, L1 |
| `F-10` | `P6` → `E5` | Proxied outbound TCP bytes | Raw TCP stream | Low | No | Loop guard | `FR-TO-04`, `FR-SC-02` | L0, L1, L2-E |
| `F-11` | `E6` → `P7` | Peer auth status, durable ACKs / NACKs | `SegmentAcknowledgement` | **High** (auth) | Durable state | TLS 1.3 + `(tx, seg, att, sha)` | `FR-MT-04`, `10`, `FR-SC-01` | L0, L1, L2-F |
| `F-12` | `P7` → `E6` | TLS 1.3 manifest, segments & control ops | `SegmentDescriptor` + bytes | **High** | Checkpoint | TLS 1.3 + `AttemptID` | `FR-MT-01`–`02`, `10` | L0, L1, L2-F |
| `F-13` | `E7` → `P7` | Source file bytes, size, `mtime`, SHA-256 | Stream + manifest | Med (path) | Manifest | Readable, unchanged | `FR-MT-01`, `09` | L0, L1, L2-F |
| `F-14` | `P9` → `E7` | Redacted diagnostic snapshot export JSON | JSON bytes | Low (redacted) | File | Redaction filter | `FR-DG-02`, `FR-SC-05` | L0, L1 |
| `F-15` | `P1` → `P4`/`P8` | Validated immutable config & `PolicyRevision` | `ConfigSnapshot` | Low | `D1` | Schema + no conflict | `FR-PS-02`, `FR-TO-03` | L1, L2-C |
| `F-16` | `P2` → `P3`/`P4`/`P9` | Immutable `RegistrySnapshot` + `InterfaceGeneration` | `NetworkInterface` | Low | `D2` hints | Conflict/sentinel rules | `FR-IF-01`–`06` | L1, L2-A |
| `F-17` | `P3` → `P4`/`P7`/`P9` | Immutable `HealthSnapshot` (`0–100`, state) | `HealthSnapshot` | Low | Rollup `D3` | Staleness/hysteresis | `FR-NI-07` | L1, L2-B |
| `F-18` | `P3` → `P8` | Lossy batched metric rollups (sums/counts/min/max) | `MetricRollup` | Low | `D3` (lossy) | Non-negative / `NULL` | `FR-NI-01`–`07` | L1, L2-B/G |
| `F-19` | `P6` → `P4` | Proxy workload request (profile from listener port) | `WorkloadRequest` | Low | No | Listener bounds | `FR-WC-02`, `FR-TO-04` | L1, L2-C/E |
| `F-20` | `P7` → `P4` | Transfer path lease request / release | `WorkloadRequest`, `ReservationID` | Low | No | Policy rev + TTL | `FR-MT-02`, `03` | L1, L2-C/F |
| `F-21` | `P4` → `P5`/`P6`/`P7` | Path decision, fallback policy & lease | `SchedulingDecision`, `ReservationLease` | Low | Ring only | Eligible + rev fence | `FR-TO-01`, `06`, `07` | L1, L2-C/D/E/F |
| `F-22` | `P4` → `P9` | Explainable scheduling decision ring | `DecisionRecord` | Low | Ring only | Bounded ring | `FR-TO-02` | L1, L2-C |
| `F-23` | `P5` → `P6`/`P7` | Bound `net.Conn` or typed bind/DNS error | `net.Conn`, `ErrorInfo` | Low | No | Family + gen match | `FR-NB-01`–`03` | L1, L2-D/E |
| `F-24` | `P7` → `P8` | Priority critical transfer/segment checkpoints | `TransferCheckpoint` | Med | `D5` (critical) | Backpressure; no drop | `FR-MT-09`, `FR-PS-03` | L1, L2-F/G |
| `F-25` | `P7` → `P9` | Transfer progress snapshot (durable ACK counts) | `TransferSession` | Low | Derived `D5` | No double-count | `FR-UI-04` | L1 |
| `F-26` | `P8` → `P1`/`P2`/`P7`/`P9` | Loaded config, HW hints, incomplete transfers, events | DB records | Low–Med | Read-only | Checksum + role guard | `FR-LC-04`, `FR-PS-01`–`04` | L1, L2-G |
