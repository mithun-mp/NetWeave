# NetWeave Orchestration — Architecture Traceability Matrix

**Document ID:** `NW-ARCH-RTM-01`<br>
**Phase:** 01.2 — Software Architecture<br>
**Requirements Baseline:** `b5ac91f4b42b0bd86ddc51f7547af7a2cce3f3f7`<br>
**Coverage:** `66/66` FRs + `16/16` NFRs mapped to logical components and Go packages.

---

## 1. Functional Requirements → Architecture Package Mapping

| Req ID(s) | Logical Component(s) | Primary Package(s) | Plane |
|---|---|---|---|
| `FR-IF-01`, `FR-IF-04` | DHIM, Windows/Linux Providers, Event Hooks | `internal/netintel`, `internal/platform` | Control / Platform |
| `FR-IF-02`, `FR-IF-03`, `FR-IF-05`, `FR-IF-06` | Interface Registry, Identity/Generation, Normalizer, Eligibility | `internal/netintel` | Control |
| `FR-NI-01` | Passive Telemetry Collector | `internal/netintel`, `internal/platform` | Control |
| `FR-NI-02`, `FR-NI-03`, `FR-NI-04`, `FR-NI-05`, `FR-NI-07` | Active Path Probes, Health Evaluator & Aggregator | `internal/netintel` | Control |
| `FR-NI-06` | Interface-Scoped DNS Evaluator | `internal/netintel`, `internal/platform` | Control / Platform |
| `FR-WC-01`, `FR-WC-02`, `FR-WC-03`, `FR-WC-04` | Workload Classifier & Command Handler | `internal/orchestrator`, `internal/app` | Control |
| `FR-NB-01`, `FR-NB-02`, `FR-NB-03`, `FR-NB-04`, `FR-NB-05` | Socket Binder, Scoped DNS, Error Translator, Egress Hook | `internal/platform`, `internal/diag` | Platform / Data |
| `FR-TO-01`, `FR-TO-02`, `FR-TO-03`, `FR-TO-07` | Shared `AllocationEngine`, `ReservationLedger`, Policy, Decision Ring | `internal/orchestrator`, `internal/domain` | Control |
| `FR-TO-04`, `FR-TO-05`, `FR-TO-06` | Multi-Listener SOCKS5 Proxy & Pre-Connect Fallback | `internal/orchestrator`, `internal/platform` | Data |
| `FR-MT-01`, `FR-MT-03`, `FR-MT-08`, `FR-MT-09` | Transfer Manager, Segment Planner, Recovery Reconciler | `internal/transfer`, `internal/store`, `internal/domain` | Data / Persistence |
| `FR-MT-02`, `FR-MT-04`, `FR-MT-05`, `FR-MT-06`, `FR-MT-07` | Bounded Workers, Peer Comm, 5-State Durable ACK, Reassembly, SHA-256 | `internal/transfer` | Data |
| `FR-MT-10` | Authenticated TLS 1.3 Peer Receiver (independent root) | `cmd/netweave-receiver`, `internal/transfer`, `internal/security` | Data / Security |
| `FR-UI-01`, `FR-UI-02`, `FR-UI-03`, `FR-UI-04`, `FR-UI-05`, `FR-UI-06` | Svelte 5 Views & Wails v3 Bridge | `desktop/`, `cmd/netweave-desktop` | Presentation |
| `FR-PS-01`, `FR-PS-02`, `FR-PS-03`, `FR-PS-04` | SQLite Owner, Migrations, Repositories, Serialized Write Queue | `internal/store` | Persistence |
| `FR-SC-01`, `FR-SC-03`, `FR-SC-05` | TLS 1.3 Config, PeerID Auth/Revocation, Symlink/Reparse Confinement, Redaction | `internal/security` | Security |
| `FR-SC-02` | Loopback Proxy Trust Boundary & Loop Guard | `internal/orchestrator`, `internal/security` | Data / Security |
| `FR-SC-04`, `FR-SC-06` | Read-Only OS Integration & Least-Privilege Execution | `internal/platform`, `internal/app` | Platform |
| `FR-LC-01`, `FR-LC-02`, `FR-LC-03`, `FR-LC-04` | Lifecycle Manager, Context Tree, Reconciliation Hook | `internal/app`, `internal/transfer` | Control |
| `FR-DG-01`, `FR-DG-02`, `FR-DG-03`, `FR-DG-04` | Structured Logger, Snapshot Exporter, Event Timeline, Self-Test | `internal/diag` | Diagnostics |
| `FR-EH-01`, `FR-EH-02`, `FR-EH-03` | Error Taxonomy, Bounded Retries, Zero/Single-Uplink Degradation | `internal/platform`, `internal/app`, `internal/transfer` | Cross-Cutting |

## 2. Non-Functional Requirements → Architecture Mechanism

| NFR ID | Architectural Enforcement | Primary Package(s) |
|---|---|---|
| `NFR-01` | Dynamic interface map (zero fixed-size adapter arrays) | `internal/netintel`, `internal/transfer` |
| `NFR-02` | Coalesced versioned snapshot pushes (`1 s` nominal) | `internal/app`, `cmd/netweave-desktop` |
| `NFR-03` | Native OS event callbacks + bounded poll fallback | `internal/platform`, `internal/netintel` |
| `NFR-04` | Active probe pool with strict timeout & failure counter | `internal/netintel` |
| `NFR-05` | Periodic eval (`1–2 s`) with hysteresis deadband | `internal/orchestrator`, `internal/netintel` |
| `NFR-06` | Single passive ticker, conflated DB writes, event-driven hot-plug | `internal/netintel`, `internal/store` |
| `NFR-07` | Bounded ring buffers, streaming disk I/O (no full-file RAM load) | `internal/transfer`, `internal/netintel` |
| `NFR-08` | Full-file SHA-256 verification prior to atomic rename | `internal/transfer` |
| `NFR-09` | Streaming segment planner + `WriteAt` offset reassembly | `internal/transfer` |
| `NFR-10` | Portable core decoupled from thin OS wrappers via interfaces | All `internal/*` |
| `NFR-11` | Immutable snapshots, explicit state ownership, `-race` CI gate | `internal/app`, all `internal/*` |
| `NFR-12` | Hard caps on queues, workers, proxy sessions, log buffers | `internal/orchestrator`, `internal/transfer`, `internal/store` |
| `NFR-13` | Read-only discovery + per-socket binding only | `internal/platform` |
| `NFR-14` | Build-tag isolation in `internal/platform` + graceful stubs | `internal/platform` |
| `NFR-15` | TLS 1.3 min, constant-time auth, path confinement, redaction | `internal/security`, `internal/orchestrator`, `internal/transfer` |
| `NFR-16` | Shared-egress check + separate PHY/counter/goodput fields | `internal/netintel`, `internal/diag` |
