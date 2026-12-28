# NetWeave Orchestration — Package & Dependency Architecture

**Document ID:** `NW-ARCH-PKG-01`<br>
**Phase:** 01.2 — Software Architecture (Closed — `ARC-01`, `ARC-06`)<br>
**Related Diagram:** [diagrams/06_package_dependency.mmd](diagrams/06_package_dependency.mmd)

---

## 1. Independent Composition Roots & Cohesive Packages

NetWeave uses **9 cohesive internal packages** (adding dependency-neutral `internal/domain` for correctness) and **2 independent composition roots** under `cmd/`:

```text
cmd/
├── netweave-desktop/     # Composition root 1: wires ALL desktop packages + Wails v3 bridge + desktop SQLite DB
└── netweave-receiver/    # Composition root 2: wires ONLY transfer(rx) + store(rx DB) + security + diag + domain

desktop/                  # Svelte 5 (JS) + Vite + Apache ECharts frontend (embedded by netweave-desktop)

internal/
├── domain/               # Pure value types, IDs, generations, enums, error categories, immutable snapshots (stdlib only)
├── security/             # TLS 1.3, PeerID auth/enrollment/revocation, symlink/reparse confinement, validation, redaction
├── diag/                 # Structured log/slog, redacted export, event timeline, local self-test
├── store/                # SQLite WAL owner, migrations, repos, serialized write queue, checkpoints
├── platform/             # Build-tagged OS providers (windows/linux/other), socket binder, scoped DNS, error mapping
├── netintel/             # DHIM, InterfaceRegistry(+generation), passive counters, active probes, health evaluator
├── orchestrator/         # Shared AllocationEngine + ReservationLedger, classifier, policy, 3x SOCKS5 listeners
├── transfer/             # TransferManager, segment planner, workers, TLS 1.3 peer client/server, recovery, reassembly
└── app/                  # LifecycleManager, ConfigManager, ServiceCoordinator (NEVER imported by services it constructs)
```

*Important:* `experiments/p01_interface_identification/` remains an isolated historical feasibility package and is never imported by `internal/`. Shared packages (`transfer`, `store`, `security`, `diag`, `domain`) **never** imply shared SQLite DB files or shared runtime state between desktop and receiver processes.

---

## 2. Explicit Package Import Matrix (Strict DAG — Zero Cycles)

Columns show allowed imports (`✓` = allowed, `—` = forbidden):

| Package ↓ imports → | `domain` | `security` | `diag` | `store` | `platform` | `netintel` | `orchestrator` | `transfer` | `app` |
|---|---|---|---|---|---|---|---|---|---|
| `internal/domain` | — | — | — | — | — | — | — | — | — |
| `internal/security` | ✓ | — | — | — | — | — | — | — | — |
| `internal/diag` | ✓ | ✓ | — | — | — | — | — | — | — |
| `internal/store` | ✓ | ✓ | — | — | — | — | — | — | — |
| `internal/platform` | ✓ | ✓ | — | — | — | — | — | — | — |
| `internal/netintel` | ✓ | — | ✓ | — | — | — | — | — | — |
| `internal/orchestrator` | ✓ | ✓ | ✓ | — | — | — | — | — | — |
| `internal/transfer` | ✓ | ✓ | ✓ | — | — | — | — | — | — |
| `internal/app` | ✓ | ✓ | ✓ | — | — | — | — | — | — |
| `cmd/netweave-desktop` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `cmd/netweave-receiver` | ✓ | ✓ | ✓ | ✓ | — | — | — | ✓ | — |

### Why This Matrix Is Structurally Acyclic
1. **Strict lower-layer DAG:** `domain` → `security` → `{diag, store, platform}`.
2. **Engine independence:** `netintel`, `orchestrator`, `transfer`, and `app` **never import `platform`, `store`, or each other** — they depend only on `domain`, `security`, `diag`, and small **consumer-owned Go interfaces** satisfied via explicit adapters wired at the composition roots (`cmd/netweave-desktop` and `cmd/netweave-receiver`)!
3. **`app` is never imported downward:** Zero service constructed by `internal/app` imports `internal/app`.
4. **Build-tag isolation:** Only `internal/platform` contains OS-specific networking syscalls (`//go:build windows`, `//go:build linux`).
5. **External dependency discipline:** Current root `go.mod` holds only `golang.org/x/sys v0.49.0`. No new dependencies added in Phase 01.2.
