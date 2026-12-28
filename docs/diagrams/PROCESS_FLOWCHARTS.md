# NetWeave Orchestration — Process Flowcharts (`fc_01` – `fc_08`)

**Document ID:** `NW-DFD-FC-01` | **Sources:** `docs/diagrams/flowcharts/*.mmd`

| # | Flowchart | Source | Key Decisions & Terminal States |
|---|---|---|---|
| 1 | Interface discovery & replacement | [flowcharts/fc_01_interface_replacement.mmd](flowcharts/fc_01_interface_replacement.mmd) | Conflict check, Npcap exception, sentinel MTU, `Gen+1`, soft-retire |
| 2 | Path selection & admission | [flowcharts/fc_02_path_selection.mmd](flowcharts/fc_02_path_selection.mmd) | Hard pin, metered block, deny filter, lease cap, `ADMITTED`/`REJECTED` |
| 3 | Scoped DNS & connection establishment | [flowcharts/fc_03_dns_binding.mmd](flowcharts/fc_03_dns_binding.mmd) | Stale gen check, `ATYP=0x03`, `tcp4`/`tcp6`, strict vs authorized fallback |
| 4 | Proxy request lifecycle | [flowcharts/fc_04_proxy_lifecycle.mmd](flowcharts/fc_04_proxy_lifecycle.mmd) | Loopback/auth, `CONNECT` only (`0x07`), self-dial (`0x02`), relay & release |
| 5 | Multipath transfer lifecycle | [flowcharts/fc_05_transfer_lifecycle.mmd](flowcharts/fc_05_transfer_lifecycle.mmd) | Zero-length shortcut, `ACTIVE`/`PAUSED`/`VERIFYING`/`COMPLETED`/`FAILED` |
| 6 | Segment retry & reassignment | [flowcharts/fc_06_segment_retry.mmd](flowcharts/fc_06_segment_retry.mmd) | Retryable vs terminal error, backoff + `ctx`, retry cap, reassign |
| 7 | Receiver durability & acknowledgement | [flowcharts/fc_07_receiver_durability.mmd](flowcharts/fc_07_receiver_durability.mmd) | Duplicate/late ACK, SHA-256 verify, `fsync`, DB commit → ACK eligible |
| 8 | Restart recovery | [flowcharts/fc_08_restart_recovery.mmd](flowcharts/fc_08_restart_recovery.mmd) | Source mtime check, temp presence, hash match, demote unverified |
