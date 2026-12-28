# NetWeave Orchestration — Control Plane & Data Plane

**Document ID:** `NW-ARCH-CDP-01`<br>
**Phase:** 01.2 — Software Architecture (Closed — `ARC-02`, `ARC-04`, `ARC-05`, `ARC-07`)<br>
**Related Diagram:** [diagrams/03_control_data_plane.mmd](diagrams/03_control_data_plane.mmd)

---

## 1. Plane Separation & Shared Allocation Authority (`ARC-02`)

- **Control Plane decides; Data Plane executes.** Control-plane components never block on payload `io.Copy` or segment transfers.
- **One global path allocation authority:** Both SOCKS5 proxy flows and multipath transfers request path leases from `internal/orchestrator`'s shared `ReservationLedger` & `AllocationEngine`. This prevents proxy bursts and transfer workers from independently oversubscribing the same link.
- **Clean split:** Global policy, eligibility, fairness, admission control, and lease reservation live in `internal/orchestrator`; file-specific chunk order, tail-stall reassignment, and worker dispatch live in `internal/transfer`.

## 2. Stale Decisions & Fencing (`ARC-04`)

Every cross-boundary operation carries explicit version/generation tokens validated before execution and on completion:

| Operation | Fencing Token(s) | On Stale / Mismatch |
|---|---|---|
| Interface discovery / hot-plug | `InterfaceGeneration` (monotonic per interface slot) | Discard stale probe/event; re-read registry |
| Bound socket establishment | `(InterfaceID, InterfaceGeneration, PolicyRevision)` | Abort dial with `ErrStaleInterface`; re-evaluate |
| Path decision & reservation | `(ReservationID, LeaseExpiry, PolicyRevision)` | Reject expired/revoked lease; re-admit |
| Transfer attempt & segment retry | `(TransferID, SegmentID, AttemptID)` | Drop outdated attempt output |
| Late acknowledgement | `(TransferID, SegmentID, AttemptID)` | Handle idempotently; never regress verified/persisted state |

*Critical caveat:* Checking `InterfaceGeneration` before `setsockopt()`/`connect()` narrows race windows but **does not prove physical packet egress** (an OS link swap can occur between check and syscall). Physical egress proof requires `P03`–`P04` verification.

## 3. Binding, DNS & Honest Fallback Semantics (`ARC-07`)

- **Strict binding:** Dials only the selected `(interface, generation, address family)`. Failures return typed errors (`ErrBindFailed`, `ErrStaleInterface`, `ErrUnsupportedCapability`).
- **Authorized pre-connect fallback:** Only when policy explicitly permits fallback, retries next **eligible & policy-allowed** path before TCP establishment. Never bypasses metered/deny rules.
- **Failed-attempt traffic caveat:** Failed connection attempts are **not** guaranteed to emit zero packets on the wire (e.g., outbound SYN timeouts, ICMP errors, or DNS queries may occur before failure is returned).
- **Address-family & DNS:** Explicit `"tcp4"`/`"tcp6"` per candidate path; interface-scoped DNS attempted when supported/configured, otherwise explicitly logged as `os-resolver-fallback`. Unrelated app/OS DNS leaks are out of scope.
- **Established TCP:** Zero mid-stream migration; flows remain bound until closed or OS link fails.
- **Unprivileged status:** Unprivileged execution is a **target capability** verified for `P01` on Windows 11 only; Linux `>= 5.7` one-shot `SO_BINDTODEVICE` remains unverified on native Linux.

## 4. Proxy Trust Boundary & Receiver Durability (`ARC-05`)

- **SOCKS5 proxy:** 3 configurable loopback listeners (`10801`/`10802`/`10803` examples), shared-host multi-user risk documented, optional RFC 1929 auth, bounded handshakes/sessions/buffers/timeouts, self-dial loop guard (`0x02`), rejects `BIND`/`UDP ASSOCIATE` (`0x07`).
- **Receiver security & confinement:** Authenticated `PeerID` with trust enrollment/revocation contract, per-transfer authorization, TLS 1.3 confidentiality/integrity, safe temp file creation (`O_CREATE|O_EXCL`, restrictive mode), symlink **and Windows reparse-point** rejection, filesystem TOCTOU mitigation (handle-relative checks where supported), explicit destination collision policy (`fail` / `rename` / `overwrite`), storage quotas, and idempotent retransmission.
- **5-state durability ordering:** `Received bytes` → `Verified segments` → `Persisted segments` → `Durable completion records` → `Acknowledged segments` (ACK sent **only after** verification & persistence). Process-crash recovery (OS page cache intact) is explicitly distinguished from power-loss durability (`fsync`/flush guarantees).
