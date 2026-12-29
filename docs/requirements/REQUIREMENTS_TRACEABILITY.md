# NetWeave Orchestration — Requirements Traceability Matrix

**Document ID:** `NW-REQ-RTM-01`<br>
**Phase:** 01.1 — Requirements Engineering<br>
**Baseline Commit:** `5cc93cf83f121f2e0916fdfae30c4b6e3652c632`<br>
**Coverage Summary:** `66/66` Functional Requirements traced · `16/16` Non-Functional Requirements traced · `20/20` Acceptance Scenarios linked · `0` orphaned requirements.

---

## 1. Functional Requirements Traceability (`FR` → `AC` / Phase / Verification)

| Req ID | Domain | Priority | Acceptance Scenario(s) | Phase | Verification Method | Evidence Status |
|---|---|---|---|---|---|---|
| `FR-IF-01` | IF | Must | `AC-01`, `AC-07` | `P01` / `Ph2-A` | Unit + OS run | `PARTIAL` |
| `FR-IF-02` | IF | Must | `AC-01`, `AC-07` | `P01` / `Ph2-A` | Unit + OS comparison | `PARTIAL` |
| `FR-IF-03` | IF | Must | `AC-01` | `P01` / `Ph2-A` | Unit conflict tests | `PARTIAL` |
| `FR-IF-04` | IF | Must | `AC-02` | `Ph2-A` | Hardware plug/unplug | `DESIGN` |
| `FR-IF-05` | IF | Must | `AC-01` | `P01` / `Ph2-A` | Unit + live run | `PARTIAL` |
| `FR-IF-06` | IF | Must | `AC-02` | `Ph2-A` | Unit + `P02` | `DESIGN` |
| `FR-NI-01` | NI | Must | `AC-03` | `Ph2-A` | Unit + live run | `HISTORICAL` |
| `FR-NI-02` | NI | Must | `AC-04` | `Ph2-A` / `P02` | Loopback + `P02` | `DESIGN` |
| `FR-NI-03` | NI | Must | `AC-04` | `Ph2-A` | Unit math tests | `DESIGN` |
| `FR-NI-04` | NI | Must | `AC-04` | `Ph2-A` | Unit + fault injection | `DESIGN` |
| `FR-NI-05` | NI | Must | `AC-05` | `P02` / `Ph2-A` | `P02` dual-uplink | `DESIGN` |
| `FR-NI-06` | NI | Should | `AC-06` | `Ph2-A` | Unit + `P03` | `DESIGN` |
| `FR-NI-07` | NI | Must | `AC-04` | `Ph2-A` | Unit state-machine | `DESIGN` |
| `FR-WC-01` | WC | Must | `AC-08` | `Ph2-B` | Unit tests | `DESIGN` |
| `FR-WC-02` | WC | Must | `AC-08` | `Ph2-B` | Unit tests | `DESIGN` |
| `FR-WC-03` | WC | Must | `AC-08` | `Ph2-B` | Unit + UI test | `DESIGN` |
| `FR-WC-04` | WC | Should | `AC-08` | `Ph2-B` | Unit + UI test | `DESIGN` |
| `FR-NB-01` | NB | Must | `AC-06` | `P03` / `Ph2-B` | `P03` + `P04` wire | `DESIGN` |
| `FR-NB-02` | NB | Must | `AC-07` | `Ph2-B` | Native Linux test | `DESIGN` |
| `FR-NB-03` | NB | Must | `AC-06` | `P03` / `Ph2-B` | `P03` neg control | `DESIGN` |
| `FR-NB-04` | NB | Should | `AC-06` | `P04` / `Ph2-D` | `P04` 3-signal check | `DESIGN` |
| `FR-NB-05` | NB | Should | `AC-05` | `Ph2-B` | Unit test | `DESIGN` |
| `FR-TO-01` | TO | Must | `AC-08` | `Ph2-B` | Unit matrix tests | `DESIGN` |
| `FR-TO-02` | TO | Must | `AC-08` | `Ph2-B` | Unit + UI check | `DESIGN` |
| `FR-TO-03` | TO | Must | `AC-08` | `Ph2-B` | Unit policy tests | `DESIGN` |
| `FR-TO-04` | TO | Must | `AC-09` | `Ph2-B` | `curl` + unit tests | `DESIGN` |
| `FR-TO-05` | TO | Must | `AC-09` | `Ph2-B` | Unit + live `curl` | `DESIGN` |
| `FR-TO-06` | TO | Must | `AC-10` | `Ph2-B` | Fault-injected dial | `DESIGN` |
| `FR-TO-07` | TO | Must | `AC-10` | `Ph2-B` | Unit + `P02` failover | `DESIGN` |
| `FR-MT-01` | MT | Must | `AC-11` | `Ph2-C` | Unit (`0B`–`1GB`) | `DESIGN` |
| `FR-MT-02` | MT | Must | `AC-12` | `Ph2-C` | Loopback + dual-uplink | `DESIGN` |
| `FR-MT-03` | MT | Must | `AC-12` | `Ph2-C` | Asymmetric-path test | `DESIGN` |
| `FR-MT-04` | MT | Must | `AC-13` | `Ph2-C` | Unit + fault injection | `DESIGN` |
| `FR-MT-05` | MT | Must | `AC-13` | `Ph2-C` | Kill-link test | `DESIGN` |
| `FR-MT-06` | MT | Must | `AC-12` | `Ph2-C` | Out-of-order + `1GB` | `DESIGN` |
| `FR-MT-07` | MT | Must | `AC-12`, `AC-13` | `Ph2-C` | Bit-flip fault test | `DESIGN` |
| `FR-MT-08` | MT | Must | `AC-14` | `Ph2-C` | Unit + manual UI | `DESIGN` |
| `FR-MT-09` | MT | Must | `AC-14` | `Ph2-C` | Kill-and-restart | `DESIGN` |
| `FR-MT-10` | MT | Must | `AC-15` | `Ph2-C` | Security neg tests | `DESIGN` |
| `FR-UI-01` | UI | Must | `AC-17` | `Ph2-D` | Manual UI check | `HISTORICAL` |
| `FR-UI-02` | UI | Must | `AC-17` | `Ph2-D` | Manual UI + perf | `HISTORICAL` |
| `FR-UI-03` | UI | Must | `AC-17` | `Ph2-D` | Manual UI check | `DESIGN` |
| `FR-UI-04` | UI | Must | `AC-17` | `Ph2-D` | E2E UI test | `DESIGN` |
| `FR-UI-05` | UI | Should | `AC-17` | `Ph2-D` | Manual + restart | `DESIGN` |
| `FR-UI-06` | UI | Must | `AC-17` | `Ph2-D` | Manual inspection | `HISTORICAL` |
| `FR-PS-01` | PS | Must | `AC-16` | `Ph2-A` | Concurrent stress | `PARTIAL` (Core `internal/store` **PASS**) |
| `FR-PS-02` | PS | Must | `AC-16` | `Ph2-A` | Unit + restart | `PARTIAL` (Core prefs round-trip **PASS**) |
| `FR-PS-03` | PS | Must | `AC-14`, `AC-16` | `Ph2-C` | Crash/rollback test | `PARTIAL` (Metadata repos **PASS**; file recovery pending) |
| `FR-PS-04` | PS | Should | `AC-16` | `Ph2-A` | Unit migration test | `PARTIAL` (Split v1/v2 migrations **PASS**) |
| `FR-SC-01` | SC | Must | `AC-15` | `Ph2-C` | Security neg tests | `DESIGN` |
| `FR-SC-02` | SC | Must | `AC-09` | `Ph2-B` | Unit + socket check | `DESIGN` |
| `FR-SC-03` | SC | Must | `AC-15` | `Ph2-C` | Traversal neg tests | `DESIGN` |
| `FR-SC-04` | SC | Must | `AC-20` | `P01`–`Ph2-D` | Before/after OS diff | `PARTIAL` |
| `FR-SC-05` | SC | Must | `AC-15` | `Ph2-A`–`D` | Unit + log check | `PARTIAL` (Core redaction **PASS**) |
| `FR-SC-06` | SC | Must | `AC-07`, `AC-20` | `P01`–`Ph2-D` | Non-admin test | `PARTIAL` |
| `FR-LC-01` | LC | Must | `AC-18` | `Ph2-A` | Launch test | `PARTIAL` (Backend `--run` **PASS**) |
| `FR-LC-02` | LC | Must | `AC-18` | `Ph2-A` | Shutdown test | `PARTIAL` (Ubuntu `SIGINT`/`SIGTERM` **PASS**) |
| `FR-LC-03` | LC | Must | `AC-18` | `Ph2-A`–`C` | Leak tests | `PARTIAL` (Core `-race` **PASS**; full soak pending) |
| `FR-LC-04` | LC | Must | `AC-14` | `Ph2-C` | Kill-and-restart | `DESIGN` |
| `FR-DG-01` | DG | Must | `AC-18` | `Ph2-A` | Unit + runtime | `PARTIAL` (`internal/diag` JSON UTC **PASS**) |
| `FR-DG-02` | DG | Should | `AC-18` | `Ph2-D` | Export inspection | `DESIGN` |
| `FR-DG-03` | DG | Should | `AC-18` | `Ph2-D` | Unit + UI test | `HISTORICAL` |
| `FR-DG-04` | DG | Could | `AC-18` | `Ph2-D` | Local self-test | `DESIGN` |
| `FR-EH-01` | EH | Must | `AC-01`, `AC-03` | `P01`–`Ph2-D` | Unit tests | `PARTIAL` |
| `FR-EH-02` | EH | Must | `AC-01` | `P01`–`Ph2-C` | Unit retry/timeout | `PARTIAL` |
| `FR-EH-03` | EH | Must | `AC-10` | `Ph2-A`–`C` | Single/zero-uplink test | `DESIGN` |

---

## 2. Non-Functional Requirements Traceability (`NFR` → `AC` / Status)

| NFR ID | Title | Acceptance Scenario(s) | Evidence Status |
|---|---|---|---|
| `NFR-01` | Multi-Interface Concurrency (`>= 3` logical / `>= 2` physical) | `AC-05`, `AC-12` | `DESIGN TARGET` |
| `NFR-02` | Dashboard Refresh (`~1 s` nominal) | `AC-17` | `HISTORICAL` |
| `NFR-03` | Hot-Plug Detection (`<= 3 s` event / `<= 5 s` fallback) | `AC-02` | `DESIGN TARGET` |
| `NFR-04` | Controlled Path Failure Detection (`<= 5 s` active probe) | `AC-04` | `DESIGN TARGET` |
| `NFR-05` | Scheduler Re-Evaluation (`1–2 s` + hysteresis) | `AC-04`, `AC-10` | `DESIGN TARGET` |
| `NFR-06` | Idle Backend CPU (`< 5%` of 1 core equivalent) | `AC-19` | `HISTORICAL` |
| `NFR-07` | Idle Backend Memory (`< 100 MB` RSS, Go-only) | `AC-11`, `AC-19` | `DESIGN TARGET` |
| `NFR-08` | End-to-End SHA-256 Integrity | `AC-11`, `AC-12`, `AC-13` | `DESIGN TARGET` |
| `NFR-09` | Transfer Scale Matrix (`10 MB`, `100 MB`, `1 GB`) | `AC-11`, `AC-12` | `DESIGN TARGET` |
| `NFR-10` | Test Coverage (`>= 80%` core, `>= 70%` non-wrapper overall) | `AC-19` | `PARTIAL` (Core `81.4%` overall) |
| `NFR-11` | Zero Race Detector Errors | `AC-01`, `AC-19` | `VERIFIED (Core)` (Win2022 + Ubuntu 24.04 CI) |
| `NFR-12` | Bounded Resources & Backpressure | `AC-09`, `AC-18`, `AC-19` | `PARTIAL` (Writer queues **PASS**) |
| `NFR-13` | Zero Unauthorized OS Network Modifications | `AC-01`, `AC-06`, `AC-20` | `PARTIAL` (`P01` exp `VERIFIED` Win11) |
| `NFR-14` | Cross-Platform Buildability & Graceful Degradation | `AC-07` | `PARTIAL` (Core Win2022 + Ubuntu 24.04 CI **PASS**; Kali UI untested) |
| `NFR-15` | Security & Data Confinement | `AC-15`, `AC-19` | `PARTIAL` (`govulncheck@v1.9.0` clean; custom Win ACL pending) |
| `NFR-16` | Honest Throughput & Bottleneck Reporting | `AC-05`, `AC-12` | `DESIGN TARGET` |

---

## 3. Scope Priority Roll-Up

| Priority | FR Count | NFR Count | Notes |
|---|---:|---:|---|
| `Must` | `57` | `15` | Core mandatory requirements |
| `Should` | `8` | `1` | High-value supporting features (`FR-NI-06`, `FR-WC-04`, `FR-NB-04`, `FR-NB-05`, `FR-UI-05`, `FR-PS-04`, `FR-DG-02`, `FR-DG-03`, `NFR-02`) |
| `Could` | `1` | `0` | `FR-DG-04` (local self-test) |
| **Total** | **`66`** | **`16`** | **100% traced to `AC-01` – `AC-20`** |
