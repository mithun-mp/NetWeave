# NetWeave Orchestration — Error & Recovery Contracts

**Document ID:** `NW-ARCH-ERR-01`<br>
**Phase:** 01.3 — Module Contract Design

Every error crossing a module boundary wraps one of **15 closed `domain.ErrorCategory` values** inside `ErrorInfo{Category, Code, Message, Retryable}` (with secrets/tokens redacted before logging or UI display).

| # | Category | Retryable? | Terminal? | User-Visible? | Security-Sensitive? | Fallback-Eligible (Pre-Connect)? | Typical Recovery / Action |
|---|---|---|---|---|---|---|---|
| 1 | `ErrInvalidConfig` | No | Yes | Yes | No | No | Reject load/update inline; keep prior valid snapshot |
| 2 | `ErrUnsupportedCapability` | No | Per-op | Yes | No | Yes (if policy allows) | Report unavailable feature honestly (no fake data) |
| 3 | `ErrStaleInterface` | Re-eval | No | Debug/Info | No | Yes (re-select fresh path) | Re-read `InterfaceRegistry`; abort old dial |
| 4 | `ErrNoEligiblePath` | Wait/Event | Per-op | Yes | No | No | Surface reason tags; pause transfer until path recovers |
| 5 | `ErrPolicyRejected` | No | Yes | Yes | Yes (audit) | No (respect hard deny/pin) | Reject SOCKS5 `0x02` or transfer; log rule ID |
| 6 | `ErrBindFailed` | Bounded (max 1) | Per-path | Yes | No | Only if `AllowFallback` | Strict mode fails; authorized mode tries next allowed path |
| 7 | `ErrDNSFailure` | Bounded | Per-op | Yes | No | Only if `AllowFallback` | Return SOCKS5 `0x04`; record DNS mode honestly |
| 8 | `ErrTimeout` | Bounded w/ backoff | After max | Yes | No | Yes (pre-connect/segment) | Reassign segment with new `AttemptID` |
| 9 | `ErrAuthFailure` | **No** | Yes | Yes | **Yes** | No | Close TLS conn immediately; audit without secret |
| 10 | `ErrIntegrityFailure` | Bounded (seg only) | Full-file | Yes | Yes | Yes (resend segment) | `NACK` bad segment; quarantine/delete full-file mismatch |
| 11 | `ErrStorageExhausted` | No | Yes | Yes | No | No | Withhold ACK; pause/fail transfer cleanly |
| 12 | `ErrDatabase` | Bounded (transient) | If persistent | Yes | No | No | Rollback tx; withhold ACK; degrade telemetry only |
| 13 | `ErrResourceExhausted` | Bounded / wait | Per-req | Yes | No | No | Reject/backpressure (never allocate unbounded memory) |
| 14 | `ErrCanceled` | No | Yes | Quiet/Info | No | No | Release leases, close handles, exit cleanly |
| 15 | `ErrInternal` | No | Yes | Yes (safe msg) | No | No | Log stack/context redacted; avoid panic leakage |

## Anti-Retry-Storm Rules
- Bounded attempts + capped exponential backoff with jitter (`ctx.Done()` interrupts wait immediately).
- Never retry `ErrAuthFailure`, `ErrPolicyRejected`, `ErrInvalidConfig`, `ErrStorageExhausted`, or `ErrCanceled`.
- Circuit guard pauses retries to a consistently failing path until health transitions back from `DOWN`.
