# NetWeave Orchestration — Diagram Traceability Matrix

**Document ID:** `NW-DFD-TRC-01` | Maps DFDs, flows, sequences, and flowcharts to Requirements, Modules, and Database Tables.

| DFD Process | Flow IDs | Sequence(s) | Flowchart(s) | Modules | DB Tables | Req IDs |
|---|---|---|---|---|---|---|
| `P1` Control & Config | `F-01`, `F-15`, `F-26` | `seq_01`, `seq_12` | — | `MOD-01`, `MOD-02` | `app_settings`, `network_policies`, `schema_migrations` | `FR-LC-01`–`03`, `FR-PS-02`, `FR-SC-05` |
| `P2` Interfaces & Identity | `F-05`, `F-16`, `F-26` | `seq_02` | `fc_01` | `MOD-03`, `MOD-04` | `hardware_identities`, `network_profiles` | `FR-IF-01`–`06`, `NFR-03` |
| `P3` Telemetry & Health | `F-05`, `F-07`, `F-08`, `F-17`, `F-18` | `seq_03` | — | `MOD-05`–`07` | `metric_samples` | `FR-NI-01`–`07`, `NFR-04`, `NFR-06` |
| `P4` Workload & Allocation | `F-15`–`F-17`, `F-19`–`F-22` | `seq_04` | `fc_02` | `MOD-08`–`10` | `network_policies` (read) | `FR-WC-01`–`04`, `FR-TO-01`–`03`, `07`, `NFR-05`, `NFR-12` |
| `P5` Scoped DNS & Binding | `F-05`, `F-06`, `F-21`, `F-23` | `seq_06` | `fc_03` | `MOD-12`, `MOD-13` | — | `FR-NB-01`–`05`, `FR-NI-06`, `FR-SC-04`, `NFR-13` |
| `P6` SOCKS5 Proxy Relay | `F-03`, `F-04`, `F-09`, `F-10`, `F-19`, `F-21`, `F-23` | `seq_05` | `fc_04` | `MOD-11` | — | `FR-TO-04`–`06`, `FR-SC-02`, `NFR-12` |
| `P7` Multipath Transfer | `F-01`, `F-11`–`F-13`, `F-17`, `F-20`, `F-21`, `F-24`, `F-25` | `seq_07`–`10` | `fc_05`–`07` | `MOD-14`–`19`, `MOD-21` | `peer_trust`, `transfers`, `transfer_segments` | `FR-MT-01`–`10`, `FR-SC-01`, `03`, `NFR-08`, `NFR-09`, `NFR-15` |
| `P8` Persistence & Recovery | `F-15`, `F-18`, `F-24`, `F-26` | `seq_01`, `seq_11`, `seq_12` | `fc_08` | `MOD-20` | All `10` tables | `FR-PS-01`–`04`, `FR-LC-04`, `NFR-07`, `NFR-11` |
| `P9` UI & Diagnostics | `F-02`, `F-14`, `F-16`, `F-17`, `F-22`, `F-25`, `F-26` | `seq_01`, `seq_03`, `seq_12` | — | `MOD-22`, `MOD-23` | `diagnostic_events` | `FR-UI-01`–`06`, `FR-DG-01`–`04`, `FR-EH-01`–`03`, `NFR-02`, `NFR-16` |
