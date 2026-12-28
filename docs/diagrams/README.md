# NetWeave Orchestration — Data Flow Diagrams & Runtime Workflows

**Document ID:** `NW-DFD-INDEX-01`<br>
**Phase:** 01.5 — DFDs, Runtime Workflows, Sequences & Flowcharts<br>
**Database Baseline:** `46a87e0e684107878e16c97e755c276ca77000f2`

## Documentation Index
- [DFD_LEVEL_0.md](DFD_LEVEL_0.md) — System boundary, 7 external entities, balanced context diagram ([dfd/dfd_level0.mmd](dfd/dfd_level0.mmd) · [dfd/dfd_level0.svg](dfd/dfd_level0.svg))
- [DFD_LEVEL_1.md](DFD_LEVEL_1.md) — 9 principal processes (`P1`–`P9`), data stores `D1`–`D7` + transient `RT` ([dfd/dfd_level1.mmd](dfd/dfd_level1.mmd) · [dfd/dfd_level1.svg](dfd/dfd_level1.svg))
- [DFD_LEVEL_2.md](DFD_LEVEL_2.md) — 7 subprocess decompositions (`A`–`G`) + receiver-side context
- [DFD_FLOW_DICTIONARY.md](DFD_FLOW_DICTIONARY.md) — Complete balanced flow dictionary (`F-01` – `F-28`)
- [RUNTIME_WORKFLOWS.md](RUNTIME_WORKFLOWS.md) — High-level execution rules, queues, fencing, failure paths
- [SEQUENCE_DIAGRAMS.md](SEQUENCE_DIAGRAMS.md) — 12 implementation-oriented sequence diagrams (`sequence/*.mmd`)
- [PROCESS_FLOWCHARTS.md](PROCESS_FLOWCHARTS.md) — 8 decision flowcharts (`flowcharts/*.mmd`)
- [DIAGRAM_TRACEABILITY.md](DIAGRAM_TRACEABILITY.md) — Traceability across `66` FRs, `16` NFRs, `23` MODs, and `10` DB tables

*Notation convention:* Academic DFD notation — Rectangles = External Entities (`E*`), Rounded Processes = Data Transforms (`P*`), Open/Cylinder Stores = Persistent SQLite/FS (`D*`), Dashed Box = Volatile In-Memory Runtime State (`RT`). No direct `E ↔ D` or `D ↔ D` flows exist.
