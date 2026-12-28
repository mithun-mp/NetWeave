# NetWeave Orchestration — Module Traceability Matrix

**Document ID:** `NW-ARCH-MTRC-01`<br>
**Phase:** 01.3 — Module Contract Design<br>
**Coverage:** `66/66` FRs + `16/16` NFRs mapped to `MOD-01`–`MOD-23`, owning Go packages, and primary test doubles.

---

## 1. Functional Requirements → Owning Module(s)

| Req ID | Module(s) | Package(s) | Primary Test Double |
|---|---|---|---|
| `FR-IF-01` | `MOD-03` | `internal/netintel`, `internal/platform` | `fakeDiscoverer` |
| `FR-IF-02` | `MOD-03` | `internal/netintel` | `fakeDiscoverer` + fixtures |
| `FR-IF-03` | `MOD-04` | `internal/netintel` | `fakeDiscoverer` / `fakeWatcher` |
| `FR-IF-04` | `MOD-04` | `internal/netintel`, `internal/platform` | `fakeWatcher` + `fakeClock` |
| `FR-IF-05` | `MOD-03` | `internal/netintel` | Unit sentinel fixtures |
| `FR-IF-06` | `MOD-04`, `MOD-09` | `internal/netintel`, `internal/orchestrator` | Registry snapshot fixtures |
| `FR-NI-01` | `MOD-05` | `internal/netintel` | `fakeCounterReader` + `fakeClock` |
| `FR-NI-02` | `MOD-06` | `internal/netintel` | `fakeDialer` + `fakeClock` |
| `FR-NI-03` | `MOD-06` | `internal/netintel` | Synthetic RTT feed |
| `FR-NI-04` | `MOD-06` | `internal/netintel` | Fault-injected dialer |
| `FR-NI-05` | `MOD-06` | `internal/netintel` | `P02` + `fakeDialer` |
| `FR-NI-06` | `MOD-06`, `MOD-12` | `internal/netintel`, `internal/platform` | `fakeResolver` |
| `FR-NI-07` | `MOD-07` | `internal/netintel` | Synthetic metric feed + `fakeClock` |
| `FR-WC-01` | `MOD-08` | `internal/orchestrator` | Table-driven fixtures |
| `FR-WC-02` | `MOD-08`, `MOD-11` | `internal/orchestrator` | Table-driven fixtures |
| `FR-WC-03` | `MOD-08`, `MOD-09` | `internal/orchestrator` | Snapshot fixtures |
| `FR-WC-04` | `MOD-02`, `MOD-09` | `internal/app`, `internal/orchestrator` | `memConfigStore` |
| `FR-NB-01` | `MOD-13` | `internal/platform` | `fakeDialer` + `P03`/`P04` |
| `FR-NB-02` | `MOD-13` | `internal/platform` | Native Linux test |
| `FR-NB-03` | `MOD-13`, `MOD-04` | `internal/platform`, `internal/netintel` | `fakeDialer` mismatch test |
| `FR-NB-04` | `MOD-22`, `MOD-13` | `internal/diag`, `internal/platform` | `P04` 3-signal hook |
| `FR-NB-05` | `MOD-04`, `MOD-09` | `internal/netintel`, `internal/orchestrator` | Duplicate-subnet fixture |
| `FR-TO-01` | `MOD-09`, `MOD-10` | `internal/orchestrator` | Snapshot + `fakeClock` |
| `FR-TO-02` | `MOD-09` | `internal/orchestrator` | Decision-ring check |
| `FR-TO-03` | `MOD-02`, `MOD-09`, `MOD-10` | `internal/app`, `internal/orchestrator` | Policy matrix tests |
| `FR-TO-04` | `MOD-11` | `internal/orchestrator` | `fakeDialer` + `curl` |
| `FR-TO-05` | `MOD-11`, `MOD-12` | `internal/orchestrator`, `internal/platform` | `fakeResolver` + `curl` |
| `FR-TO-06` | `MOD-09`, `MOD-11`, `MOD-13` | `internal/orchestrator`, `internal/platform` | Fault-injected dialer |
| `FR-TO-07` | `MOD-09`, `MOD-10` | `internal/orchestrator` | `fakeClock` + snapshot swaps |
| `FR-MT-01` | `MOD-15` | `internal/transfer` | In-memory `FileReader` |
| `FR-MT-02` | `MOD-16`, `MOD-10` | `internal/transfer`, `internal/orchestrator` | `fakeDialer` + loopback TLS |
| `FR-MT-03` | `MOD-15`, `MOD-10` | `internal/transfer`, `internal/orchestrator` | Asymmetric mock workers |
| `FR-MT-04` | `MOD-17` | `internal/transfer` | Duplicate / write-fail injector |
| `FR-MT-05` | `MOD-18` | `internal/transfer` | `fakeClock` + drop-socket |
| `FR-MT-06` | `MOD-19` | `internal/transfer` | Temp FS fault tests |
| `FR-MT-07` | `MOD-17`, `MOD-19` | `internal/transfer` | Bit-flip injector |
| `FR-MT-08` | `MOD-14` | `internal/transfer` | `memTransferStore` |
| `FR-MT-09` | `MOD-14`, `MOD-19`, `MOD-20` | `internal/transfer`, `internal/store` | Truncated temp + kill test |
| `FR-MT-10` | `MOD-16`, `MOD-21` | `internal/transfer`, `internal/security` | Loopback TLS 1.3 + `fakePeerAuth` |
| `FR-UI-01` | `MOD-23` | `cmd/netweave-desktop` | DTO mapping tests |
| `FR-UI-02` | `MOD-23` | `cmd/netweave-desktop` | Manual + snapshot tests |
| `FR-UI-03` | `MOD-23`, `MOD-09` | `cmd/netweave-desktop`, `internal/orchestrator` | DTO mapping tests |
| `FR-UI-04` | `MOD-23`, `MOD-14` | `cmd/netweave-desktop`, `internal/transfer` | E2E UI test |
| `FR-UI-05` | `MOD-23`, `MOD-02` | `cmd/netweave-desktop`, `internal/app` | `memConfigStore` |
| `FR-UI-06` | `MOD-23`, `MOD-22` | `cmd/netweave-desktop`, `internal/diag` | Unavailable/offline fixture |
| `FR-PS-01` | `MOD-20` | `internal/store` | Concurrent SQLite stress |
| `FR-PS-02` | `MOD-20`, `MOD-02` | `internal/store`, `internal/app` | Temp SQLite restart |
| `FR-PS-03` | `MOD-20`, `MOD-14` | `internal/store`, `internal/transfer` | Rollback/crash test |
| `FR-PS-04` | `MOD-20` | `internal/store` | Migration/retention test |
| `FR-SC-01` | `MOD-21` | `internal/security` | TLS 1.2 / auth neg tests |
| `FR-SC-02` | `MOD-11`, `MOD-21` | `internal/orchestrator`, `internal/security` | Loop/non-loopback tests |
| `FR-SC-03` | `MOD-19`, `MOD-21` | `internal/transfer`, `internal/security` | Traversal/symlink/reparse tests |
| `FR-SC-04` | `MOD-03`, `MOD-13` | `internal/platform` | OS route/firewall diff |
| `FR-SC-05` | `MOD-21`, `MOD-22` | `internal/security`, `internal/diag` | Redaction buffer sink |
| `FR-SC-06` | `MOD-01`, `MOD-13` | `internal/app`, `internal/platform` | Non-admin execution |
| `FR-LC-01` | `MOD-01` | `internal/app` | `fakeService` order test |
| `FR-LC-02` | `MOD-01` | `internal/app` | Reverse-stop + ctx test |
| `FR-LC-03` | `MOD-01` | `internal/app` | Goroutine leak test |
| `FR-LC-04` | `MOD-14`, `MOD-19` | `internal/transfer` | Kill-and-restart test |
| `FR-DG-01` | `MOD-22` | `internal/diag` | JSON log sink check |
| `FR-DG-02` | `MOD-22` | `internal/diag` | Export redaction test |
| `FR-DG-03` | `MOD-22` | `internal/diag` | Ring-buffer test |
| `FR-DG-04` | `MOD-22` | `internal/diag` | Local self-test |
| `FR-EH-01` | `MOD-22`, all | `internal/domain`, all | Unit error-category tests |
| `FR-EH-02` | `MOD-18`, `MOD-03`, `MOD-13` | `internal/transfer`, `internal/platform` | `fakeClock` retry bound |
| `FR-EH-03` | `MOD-04`, `MOD-09`, `MOD-14` | `internal/netintel`, `internal/orchestrator`, `internal/transfer` | 0/1-uplink fixtures |

## 2. Non-Functional Requirements → Owning Module(s)

| NFR ID | Owning Module(s) | Enforcement Mechanism |
|---|---|---|
| `NFR-01` | `MOD-04`, `MOD-10`, `MOD-16` | Dynamic maps, zero hard-coded adapter limits |
| `NFR-02` | `MOD-23` | Coalesced `1 s` nominal DTO push |
| `NFR-03` | `MOD-04` | OS events + bounded poll fallback (`<= 5 s`) |
| `NFR-04` | `MOD-06`, `MOD-07` | Active probe pool + failure threshold |
| `NFR-05` | `MOD-07`, `MOD-09` | Periodic eval + hysteresis deadband |
| `NFR-06` | `MOD-05`, `MOD-20` | Single ticker, conflated DB writes |
| `NFR-07` | `MOD-05`, `MOD-15`, `MOD-22` | Bounded rings + streaming disk I/O |
| `NFR-08` | `MOD-17`, `MOD-19` | Full-file SHA-256 prior to atomic publish |
| `NFR-09` | `MOD-15`, `MOD-16`, `MOD-19` | Streaming `10 MB`/`100 MB`/`1 GB` |
| `NFR-10` | All `MOD-01`–`MOD-22` | Consumer interfaces + fake doubles |
| `NFR-11` | All | Immutable snapshots, explicit ownership, `-race` |
| `NFR-12` | `MOD-10`, `MOD-11`, `MOD-16`, `MOD-20`, `MOD-22` | Hard caps & backpressure |
| `NFR-13` | `MOD-03`, `MOD-13` | Read-only OS discovery + socket bind only |
| `NFR-14` | `MOD-03`, `MOD-12`, `MOD-13` | Build-tag isolation + graceful stubs |
| `NFR-15` | `MOD-11`, `MOD-19`, `MOD-21`, `MOD-22` | TLS 1.3, auth, confinement, redaction |
| `NFR-16` | `MOD-05`, `MOD-06`, `MOD-22` | Shared-egress flag + separate rate semantics |
