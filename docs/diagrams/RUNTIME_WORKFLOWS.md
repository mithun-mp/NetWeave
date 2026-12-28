# NetWeave Orchestration — Runtime Workflows

**Document ID:** `NW-DFD-WF-01` | **Cross-links:** [SEQUENCE_DIAGRAMS.md](SEQUENCE_DIAGRAMS.md) · [PROCESS_FLOWCHARTS.md](PROCESS_FLOWCHARTS.md)

## Key Execution Guarantees
1. **Single authoritative owner per domain:** `P2` (`InterfaceRegistry`), `P3` (`TelemetryCollector`, `HealthEvaluator`), `P4` (`AllocationEngine`, `ReservationLedger`), `P7` (`TransferManager`), `P8` (`SQLiteOwner`), `P1` (`LifecycleManager`/`ConfigManager`).
2. **No silent fallback:** `P5` validates `(InterfaceID, InterfaceGeneration, PolicyRevision)` before dialing; strict binding fails immediately, while authorized pre-connect fallback retries only policy-allowed eligible paths (established TCP never migrates).
3. **Priority persistence:** `P8` serves correctness-critical transfer checkpoints (`F-24`) with backpressure and commit-result acknowledgement; lossy telemetry rollups (`F-18`) drop/conflate cleanly when saturated.
4. **Durability before ACK (`MC-06`):** Receiver writes verified bytes → `fsync`/`FlushFileBuffers` → SQLite `synchronous=FULL` commit → emits ACK (`F-11`). SQLite and filesystem remain reconciled explicitly on restart (`P8.3`).
5. **Startup & shutdown order:** `P8 → P1 → P2 → P3 → P4 → P5 → P6 → P7 → P9`; graceful shutdown cancels root `context` and drains in exact reverse order with bounded timeout + WAL checkpoint.
6. **Zero-length & source-change guards:** `0 B` files skip segment loops (`total_sha256` = empty SHA-256); sender checks `source_mtime_utc` + size before resume.
