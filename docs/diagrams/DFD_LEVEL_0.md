# DFD Level 0 — System Context

**Document ID:** `NW-DFD-L0-01` | **Sources:** [dfd/dfd_level0.mmd](dfd/dfd_level0.mmd) · [dfd/dfd_level0.svg](dfd/dfd_level0.svg)

## System Boundary
- **Inside boundary:** **NetWeave Desktop Application** (`cmd/netweave-desktop`, internal engines, desktop SQLite DB).
- **Outside boundary:** **7 External Entities** (`E1`–`E7`). The compatible **`netweave-receiver`** is external to the desktop boundary and also depicted separately in [DFD_LEVEL_2.md](DFD_LEVEL_2.md#h-receiver-side-context).

## External Entity Flow Summary (Balanced with Level 1)

| Entity | Inbound Flows (to NetWeave) | Outbound Flows (from NetWeave) |
|---|---|---|
| `E1` User / Operator | `F-01` Commands, config, policy & transfer requests | `F-02` Dashboard snapshots, alerts, decisions & diagnostic exports |
| `E2` SOCKS5 Client Apps | `F-03` SOCKS5 `CONNECT` requests & outbound TCP bytes | `F-04` SOCKS5 replies & inbound TCP bytes |
| `E3` OS Networking Stack | `F-05` Interface metadata, counters, hot-plug events, DNS replies | `F-06` Bound socket dials, DNS queries (no route/firewall edits) |
| `E4` Controlled Probe Endpoints | `F-07` Probe responses & observed client egress IP | `F-08` Bounded RTT/reachability probes |
| `E5` External Destination Services | `F-09` Remote TCP response payload | `F-10` Proxied outbound TCP payload |
| `E6` Remote NetWeave Receiver | `F-11` Peer auth status, durable segment ACKs / NACKs | `F-12` TLS 1.3 transfer manifest, segment payloads & control ops |
| `E7` Local Sender Filesystem | `F-13` Source file bytes & metadata (`size`, `mtime`, `SHA-256`) | `F-14` Redacted diagnostic snapshot export files |

*System boundary note (`DFD-02`):* `E7` represents **only** the local sender host filesystem. The receiver's staged/final filesystem, receiver SQLite DB, and **durable ACK creation** belong strictly inside external cooperating system `E6` (`cmd/netweave-receiver`). Every external flow `F-01`–`F-14` matches Level 1 semantically (source, destination, direction, and payload).
