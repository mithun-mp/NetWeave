# NetWeave Orchestration — Runtime State Machines

**Document ID:** `NW-ARCH-SM-01`<br>
**Phase:** 01.3 — Module Contract Design<br>
**Scope:** Legal states, guards, owners, side effects, persistence, and illegal transitions for all **9** runtime state machines. Wire protocol fields are deferred to protocol design.

---

## 1. Application Lifecycle (`MOD-01`)
`INIT → STARTING → RUNNING → DRAINING → STOPPED` (fatal init: `STARTING → FAILED → STOPPED`).
- **Illegal:** `STOPPED → RUNNING` (restart requires fresh process); `INIT → DRAINING`.
- **Concurrent shutdown:** First cancel wins (`sync.Once`); duplicate `RequestShutdown` calls are no-ops.

## 2. Network Interface Availability (`MOD-04`)
```mermaid
stateDiagram-v2
    [*] --> Detected
    Detected --> Eligible: non-virtual, non-uncertain, oper-up, gateway ok
    Detected --> Ineligible: disconnected / APIPA / loopback / virtual / conflict
    Ineligible --> Eligible: state change + valid metadata (Gen+1)
    Eligible --> Disconnected: link-down (Gen+1)
    Eligible --> Removed: hot-unplug (Gen+1)
    Disconnected --> Eligible: link-up (Gen+1)
    Disconnected --> Removed: hot-unplug (Gen+1)
    Removed --> Detected: re-inserted (new Gen, no silent merge)
```
- **Stale events:** Events carrying `gen < currentGen` are dropped. **Adapter replacement** always starts at `Detected` with a new `InterfaceGeneration`.

## 3. Path Health (`MOD-07`)
`UNKNOWN → HEALTHY ↔ DEGRADED → DOWN → HEALTHY` (hysteresis required on `DEGRADED ↔ HEALTHY` and `DOWN → HEALTHY`).
- **Passive-only rule:** Zero traffic on passive counters never drives `HEALTHY → DOWN`; missing/stale active probes transition to `UNKNOWN`.

## 4. Proxy Connection Lifecycle (`MOD-11`)
`ACCEPTED → HANDSHAKING → AUTHORIZING → ALLOCATING → DIALING → RELAYING → CLOSING → CLOSED` (any pre-`RELAYING` error → `REJECTED → CLOSING → CLOSED`).
- **Illegal:** `RELAYING → DIALING` (no established TCP migration).
- **Guard:** Always releases `ReservationLease` on entry to `CLOSING`.

## 5. Workload Allocation (`MOD-09`)
`SUBMITTED → CLASSIFIED → POLICY_CHECKED → ADMITTED → ACTIVE → RELEASED` (failure: `POLICY_CHECKED → REJECTED`, `ADMITTED → EXPIRED`).
- **Stale policy:** `PolicyRevision` bump triggers re-check for **new** allocations; active flows honor graceful drain or explicit policy revoke.

## 6. Resource Reservation (`MOD-10`, `MC-01`)
`REQUESTED → PENDING/GRANTED → ACTIVE/IN_USE → RELEASED` (expiry of **pending** only: `PENDING/GRANTED → EXPIRED`; link drop/hard policy revoke: `PENDING|ACTIVE → REVOKED`).
- **Rule:** An expired pending reservation **never** evicts an `ACTIVE` established connection from resource accounting; `ACTIVE` leases transition only via `Release`, worker/conn close, or explicit hard revocation.
- **Idempotency:** Duplicate `Release(id)` after `RELEASED`/`EXPIRED`/`REVOKED` is a safe no-op.

## 7. Transfer Session (`MOD-14`, persisted in `MOD-20`)
```mermaid
stateDiagram-v2
    [*] --> PENDING
    PENDING --> ACTIVE: manifest persisted & peer authorized
    ACTIVE --> PAUSED: user pause / 0 uplinks / shutdown
    ACTIVE --> VERIFYING: all segments durable-ACKed
    ACTIVE --> FAILED: retries exhausted / fatal disk or auth error
    ACTIVE --> CANCELLED: user cancel
    PAUSED --> ACTIVE: resume (skip durable ACKed segments)
    PAUSED --> CANCELLED: user cancel
    VERIFYING --> COMPLETED: full SHA-256 match + atomic publish
    VERIFYING --> FAILED: SHA-256 mismatch (quarantine/delete temp)
    PENDING --> INTERRUPTED: crash detected on restart
    ACTIVE --> INTERRUPTED: crash detected on restart
    INTERRUPTED --> PAUSED: reconciled temp vs DB
    INTERRUPTED --> FAILED: missing/corrupt source or unrecoverable temp
```
- **Illegal:** `COMPLETED → ACTIVE`; `CANCELLED → ACTIVE`; `FAILED → COMPLETED` without verified restart.
- **Process crash vs. power loss:** Restart reconciliation demotes any unverified segment in temp file back to `PENDING` (`RC-04`).

## 8. Individual Segment (`MOD-15`/`17`/`18`, receiver durability in `MOD-19`/`20`)
`PENDING → DISPATCHED(AttemptID) → RECEIVED_BYTES → VERIFIED → PERSISTED → DURABLE_COMPLETE → ACKED`
- Failure/timeout at `DISPATCHED`..`VERIFIED`: old `AttemptID` → `FAILED_ATTEMPT`, segment → `PENDING` (if retries remain) else transfer `FAILED`.
- **Late & duplicate ACK rules (`MC-04`):** Authenticated `(TransferID, SegmentID, AttemptID, expectedSHA256)` governs handling: (1) duplicate ACK → idempotent no-op, no double-count; (2) **valid late ACK** from an older attempt whose digest matches → accepted idempotently (does **not** discard legitimate durable completion); (3) ACK for canceled transfer → ignored safely; (4) conflicting integrity metadata → rejected (`ErrIntegrityFailure`, never overwrites).
- **Illegal:** Sending `ACKED` before file write + verify + required sync + durable DB commit (`MC-06`).

## 9. Peer Connection (`MOD-16`/`21`)
`CONNECTING → TLS_HANDSHAKE → AUTHENTICATING → AUTHORIZED → ACTIVE → DRAINING → CLOSED` (failure: `→ REJECTED → CLOSED`).
- **Guard:** Rejects TLS < 1.3, revoked `PeerID`, or unauthorized transfer immediately before reading segment payload.
