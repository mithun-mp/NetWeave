# NetWeave Orchestration — System Architecture

**Document ID:** `NW-ARCH-SYS-01`<br>
**Phase:** 01.2 — Software Architecture<br>
**Requirements Baseline:** `b5ac91f4b42b0bd86ddc51f7547af7a2cce3f3f7`<br>
**Status:** Design baseline — **Phase 02 production implementation on HOLD.**

---

## 1. Architectural Style

NetWeave uses a **modular monolith** in Go with a **single separate lightweight executable** for the remote peer receiver (`netweave-receiver`). This minimizes deployment, debugging, and IPC overhead for one developer within a 60-day schedule while keeping strict internal package boundaries so engines remain independently testable.

```mermaid
flowchart TB
    User["User / Local Applications"]
    subgraph Host["Local Host (Windows 10/11 or Native Linux / Kali)"]
        Desktop["NetWeave Desktop App<br/>(Go Modular Monolith + Wails v3 + Svelte 5)"]
    end
    subgraph Remote["Controlled Remote Peer"]
        Receiver["netweave-receiver<br/>(Headless Go TLS 1.3 Executable)"]
    end
    Internet["Target Servers / Internet"]
    OSNet["Host OS Network Stack<br/>(Wi-Fi, Ethernet, USB Tether)"]

    User -->|"UI interactions"| Desktop
    User -->|"Explicit SOCKS5 TCP CONNECT<br/>(10801 / 10802 / 10803 examples)"| Desktop
    Desktop <-->|"Interface-bound sockets<br/>(unprivileged where supported)"| OSNet
    OSNet <-->|"TCP / TLS 1.3 multipath segments"| Receiver
    OSNet <-->|"Proxied TCP flows"| Internet
```

*Mermaid source also stored in [diagrams/01_system_context.mmd](diagrams/01_system_context.mmd).*

---

## 2. Architectural Planes & Separation

| Plane | Packages | Responsibility | Strict Boundary Rule |
|---|---|---|---|
| **Presentation Layer** | `cmd/netweave-desktop`, `desktop/` | Svelte 5 dashboard, charts, transfer controls, config editor, diagnostics view via Wails v3 bridge | Never calls OS APIs, sockets, or SQLite directly; consumes immutable domain snapshots & dispatches typed commands |
| **Control Plane** | `internal/app`, `internal/netintel`, `internal/orchestrator` (policy/scheduler/reservations) | Lifecycle, config, interface discovery, metrics, health scoring, workload profiles, policy, **single shared** path allocation & reservation authority | Each domain owns its mutable state exclusively; makes **decisions**, never holds blocking bulk payload buffers |
| **Data Plane** | `internal/orchestrator` (SOCKS5 relay), `internal/transfer`, `cmd/netweave-receiver` | Interface-bound TCP dialing, SOCKS5 relay, TLS 1.3 segmentation, parallel workers, reassembly, SHA-256 | Never writes directly to UI or mutates policy; consumes immutable snapshots, fenced reservations & bounded queues |
| **Persistence Plane** | `internal/store` | Owned SQLite WAL database, migrations, serialized write queue, transactions, retention pruning | Sole owner of `*sql.DB` handles; desktop and receiver maintain **separate** DB files & runtime state |
| **Platform Abstraction Layer** | `internal/platform` | OS-neutral interfaces + `windows`/`linux`/fallback implementations for discovery, events, socket binding, DNS | Isolates all syscalls & build tags; never fabricates unavailable metrics or claims egress from binding alone |
| **Domain & Cross-Cutting** | `internal/domain`, `internal/security`, `internal/diag` | Dependency-neutral value types/IDs/error categories (`domain`); TLS 1.3, peer auth, confinement, redaction (`security`); `log/slog`, timeline, self-test (`diag`) | `domain` imports stdlib only; zero upward dependencies on engines or UI |

---

## 3. Core Engineering Constraints

1. **Hardware independence:** No vendor, chipset, or interface-name assumptions; all capabilities discovered dynamically and flagged when uncertain.
2. **Unprivileged operation (target capability):** Designed to run as a standard user on Windows 10/11 and Linux `>= 5.7` (one-shot `SO_BINDTODEVICE`); zero unauthorized OS routing, firewall, DNS, or registry edits. *(Verified for `P01` on Windows 11 only; Linux runtime remains unverified.)*
3. **Explicit trust boundaries:** Loopback-only SOCKS5 listeners by default (shared-host local multi-user access documented as a trust-boundary risk); TLS 1.3 + authenticated `PeerID`, enrollment/revocation contract, per-transfer authorization, symlink/reparse-point-safe confinement, and storage quotas on the receiver.
4. **Honest assumptions:** Socket binding and generation fencing do **not** alone prove physical packet egress (`P03`–`P04`); failed bound attempts are not assumed to emit zero packets on the wire; receiver reachability across NAT/CGNAT is **not** assumed; combined throughput speedup is **not** guaranteed.
5. **No premature detail:** Wire framing fields, SQL DDL, and scoring equations are deferred to **Phase 01.3 (Module Contracts)**.

---

## 4. Related Architecture Documents

- [COMPONENT_ARCHITECTURE.md](COMPONENT_ARCHITECTURE.md) — Responsibilities, state ownership, boundaries for every logical component
- [CONTROL_DATA_PLANE.md](CONTROL_DATA_PLANE.md) — Plane interactions, binding rules, DNS, strict vs. authorized fallback
- [RUNTIME_ARCHITECTURE.md](RUNTIME_ARCHITECTURE.md) — Concurrency, versioned state notifications, and all 14 runtime scenarios
- [DEPLOYMENT_ARCHITECTURE.md](DEPLOYMENT_ARCHITECTURE.md) — Windows, Linux/Kali, receiver, NAT/CGNAT, privilege models
- [DEPENDENCY_ARCHITECTURE.md](DEPENDENCY_ARCHITECTURE.md) — Cohesive Go package map & acyclic import rules
- [ARCHITECTURE_TRACEABILITY.md](ARCHITECTURE_TRACEABILITY.md) — Mapping of all 66 FRs & 16 NFRs to packages/components
- [../adr/](../adr/) — 9 Architecture Decision Records (`ADR-001` – `ADR-009`)
