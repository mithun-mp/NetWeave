# DFD Level 1 — Principal Process Decomposition

**Document ID:** `NW-DFD-L1-01` | **Sources:** [dfd/dfd_level1.mmd](dfd/dfd_level1.mmd) · [dfd/dfd_level1.svg](dfd/dfd_level1.svg)

## Principal Processes (`P1` – `P9`)

| ID | Process | Owning Module(s) | Key Inputs | Key Outputs |
|---|---|---|---|---|
| `P1` | Application Control & Config | `MOD-01`, `MOD-02` | `F-01` user cmds, `D1` stored config | `F-15` validated config/policy rev, lifecycle cancel |
| `P2` | Interface Discovery & Identity | `MOD-03`, `MOD-04` | `F-05` OS metadata/hot-plug, `D2` HW hints | `F-16` registry snapshot + `InterfaceGeneration`, `D2` updates |
| `P3` | Network Telemetry & Health | `MOD-05`, `MOD-06`, `MOD-07` | `F-05` counters, `F-07` probe results, `F-16` registry | `F-08` probes, `F-17` health snapshot, `F-18` lossy rollups (`D3`) |
| `P4` | Workload Classification & Allocation | `MOD-08`, `MOD-09`, `MOD-10` | `F-15` policy, `F-16`/`F-17` snapshots, `F-19`/`F-20` workload reqs | `F-21` path decision & lease, `F-22` decision records |
| `P5` | Scoped DNS & Bound Connection | `MOD-12`, `MOD-13` | `F-21` leased `PathRef` + target, `F-05` DNS replies | `F-06` bound dial/DNS, `F-23` connected `net.Conn` / typed err |
| `P6` | SOCKS5 Proxy Relay | `MOD-11` | `F-03` client `CONNECT`/bytes, `F-23` bound conn | `F-04` replies/bytes, `F-10` remote payload, `F-19` workload req |
| `P7` | Multipath Transfer Management | `MOD-14`–`MOD-19`, `MOD-21` | `F-01` transfer cmd, `F-13` source bytes, `F-11` ACKs, `D4`/`D5` | `F-12` TLS 1.3 segments, `F-20` lease req, `F-24` critical checkpoints |
| `P8` | Persistent Storage & Recovery | `MOD-20` | `F-18` lossy rollups, `F-24` critical checkpoints, `F-15`/`F-16` | `D1`–`D6` read/write (serialized single writer, `synchronous=FULL`) |
| `P9` | Presentation & Diagnostics | `MOD-22`, `MOD-23` | `F-16`, `F-17`, `F-22`, `F-25` transfer status, `D6` | `F-02` UI snapshots/alerts, `F-14` redacted exports |

## Logical Data Stores → Physical Schema Mapping

| Store | Type | Physical Mapping (`schema_v001`) |
|---|---|---|
| `D1` | Persistent | `app_settings`, `network_policies`, `schema_migrations` |
| `D2` | Persistent | `hardware_identities`, `network_profiles` |
| `D3` | Persistent | `metric_samples` (rollups only — never 1 Hz raw) |
| `D4` | Persistent | `peer_trust` (public pins/token hashes only) |
| `D5` | Persistent | `transfers`, `transfer_segments` |
| `D6` | Persistent | `diagnostic_events` (bounded redacted log) |
| `D7` | Local Sender FS (`E7`) | Source file & redacted export destination (zero SQLite BLOBs; receiver FS lives inside external `E6`) |
| `RT` | **Transient (Memory)** | `InterfaceRegistry`, Telemetry Ring, `HealthSnapshot`, `ReservationLedger`, Decision Ring |

*Semantic balancing (`DFD-01` / `DFD-02`):* `P8` mediates all reads/writes to `D1`–`D6` (`F-26` carries read results back to `P1`/`P2`/`P7`/`P9`). Receiver-side durable ACK creation happens strictly on `E6`.
