# NetWeave Orchestration — Sequence Diagrams Catalogue (`seq_01` – `seq_12`)

**Document ID:** `NW-DFD-SEQ-01` | **Sources:** `docs/diagrams/sequence/*.mmd`

| # | Diagram | Source | Key Elements Covered |
|---|---|---|---|
| 1 | Application startup | [sequence/seq_01_startup.mmd](sequence/seq_01_startup.mmd) | Ordered init, `schema.role` guard, `SELECT sqlite_version()` check, fatal-init abort |
| 2 | Interface discovery & hot-plug | [sequence/seq_02_discovery_hotplug.mmd](sequence/seq_02_discovery_hotplug.mmd) | `alt` conflict/Npcap, `InterfaceGeneration` bump, coalesced wake |
| 3 | Telemetry & health evaluation | [sequence/seq_03_telemetry_health.mmd](sequence/seq_03_telemetry_health.mmd) | `par` passive+probe, counter reset→`null`, hysteresis, lossy `F-18` |
| 4 | Workload classification & allocation | [sequence/seq_04_workload_allocation.mmd](sequence/seq_04_workload_allocation.mmd) | Shared `MOD-09`/`MOD-10`, pending reservation vs active, `alt` policy deny |
| 5 | SOCKS5 connection establishment | [sequence/seq_05_socks5_connect.mmd](sequence/seq_05_socks5_connect.mmd) | Auth, `CONNECT` only, `0x07`/`0x02` rejects, lease activate & release |
| 6 | Interface-specific DNS & binding | [sequence/seq_06_dns_binding.mmd](sequence/seq_06_dns_binding.mmd) | `alt` stale gen, bound DNS vs fallback, strict vs authorized retry |
| 7 | Authenticated transfer initiation | [sequence/seq_07_transfer_init.mmd](sequence/seq_07_transfer_init.mmd) | TLS 1.3 + `PeerID` auth, quota & reparse-point check, manifest tx |
| 8 | Parallel segment dispatch & durable ACK | [sequence/seq_08_segment_dispatch_ack.mmd](sequence/seq_08_segment_dispatch_ack.mmd) | `par` workers, verify→`fsync`→DB commit→ACK, `alt` duplicate/late ACK |
| 9 | Network failure & segment reassignment | [sequence/seq_09_failure_reassignment.mmd](sequence/seq_09_failure_reassignment.mmd) | Deadline/drop, stale `AttemptID`, bounded retry on surviving lease |
| 10 | Pause, resume & cancellation | [sequence/seq_10_pause_resume_cancel.mmd](sequence/seq_10_pause_resume_cancel.mmd) | Drain, checkpoint, skip durable ACKed on resume, lease release |
| 11 | Application restart & reconciliation | [sequence/seq_11_restart_recovery.mmd](sequence/seq_11_restart_recovery.mmd) | Load incomplete, check temp vs DB, demote unverified, `INTERRUPTED→PAUSED` |
| 12 | Graceful shutdown | [sequence/seq_12_graceful_shutdown.mmd](sequence/seq_12_graceful_shutdown.mmd) | `ctx` cancel, reverse drain, durable flush, WAL `TRUNCATE`, DB close |
