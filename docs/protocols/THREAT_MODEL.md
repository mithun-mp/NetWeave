# NetWeave Orchestration — Threat Model (Practical MVP)

**Document ID:** `NW-PROT-THR-01` | **Phase:** 01.6

| # | Threat | Asset / Boundary | Attack Scenario | Impact | Mitigation | Verification | Residual Risk |
|---|---|---|---|---|---|---|---|
| 1 | Untrusted network peer | Receiver / TLS edge | Active MITM or rogue host connects | Eavesdropping / tamper | TLS 1.3 min + pinned Ed25519 SPKI mTLS; `SessionTicketsDisabled` | TLS 1.2 & wrong-cert neg test | Low |
| 2 | Unknown transfer sender | Receiver / auth | Unenrolled peer attempts `TRANSFER_INIT` | Unauthorized write | Reject in handshake (`revoked_at_utc IS NULL` check) | Unknown/revoked peer test | Low |
| 3 | Malicious protocol input | NWTP/1 parser | Bad magic, flags, JSON unknown fields | Crash / logic bug | Header-first validation, `DisallowUnknownFields`, closed enums | Protocol fuzz/vector tests | Low |
| 4 | Unauthorized local proxy use | Loopback SOCKS5 | Other local user connects on shared host | Metered/policy misuse | Strict loopback-only MVP (`PR-06`); external bind rejected; optional local RFC 1929 auth; remote deferred | External bind config reject test | Med (if no local auth) |
| 5 | DNS / dest policy bypass | SOCKS5 / DNS | Self-dial loop (`127.0.0.1:10801`) or app DNS leak | Loop DoS / policy gap | Self-dial block (`0x02`), scoped DNS label, honest non-app scope | Loop & DNS tests | Med (OS DNS) |
| 6 | Credential exposure | Keys / tokens / logs | Secrets committed or logged | Peer impersonation | Keys `0600` outside Git/DB; redaction filter; `peer_trust` hashes only | Log/DB/Git scan | Low |
| 7 | File traversal | Receiver FS | `../etc/passwd`, `C:\`, `CON.txt`, `a:ads` | Arbitrary write | Basename allowlist, reserved/ADS filter, Go `os.Root` | Traversal neg tests | Low |
| 8 | Symlink / reparse race | Receiver FS | Pre-placed symlink or Windows junction | Escape root | `O_NOFOLLOW`, `FILE_ATTRIBUTE_REPARSE_POINT`, `os.Root` handle ops | Symlink/junction test | Low (same-user) |
| 9 | Replay / duplicate req | Transfer state | Replayed `SEGMENT_DATA` / conflicting init | Corrupt / double-count | `SessionTicketsDisabled`, unique `(tx,role,peer)`, digest check | Conflict & duplicate tests | Low |
| 10 | Oversized frames | Memory / parser | `meta_len=2 GiB` or `payload_len=4 GiB` | OOM DoS | Strict header cap (`64 KiB` meta, `4 MiB` payload) **before alloc** | Oversized vector test | Low |
| 11 | Resource exhaustion | Goroutines / FD | Flood of SOCKS5 or TLS workers | Hang / OOM | Semaphores (`128` proxy, `12` workers), timeouts, bounded queues | Burst load test | Low–Med |
| 12 | Storage exhaustion | Receiver disk | Huge file / concurrent fills | Disk full | Quota reservation + free-space check + max file cap (`16 GiB`) | Disk-full fault test | Low |
| 13 | Corrupted segment | File integrity | Bit-flip in transit or disk | Silent corruption | Per-segment + full-file SHA-256 before atomic publish | Bit-flip test | Very Low |
| 14 | Stale / late ACK | Progress state | Delayed ACK from dead `AttemptID` | Regress / double-count | `(tx, seg, sha256)` idempotent commit; no regress | Late-ACK unit test | Very Low |
| 15 | Unauthorized fallback | Metered / policy | Dial failure leaks to denied/metered link | Cost / policy violation | `strict_bind` fails cleanly; fallback respects deny & metered flags | Strict-bind neg test | Low |
| 16 | Sensitive diag leakage | Exports / logs | Diagnostic JSON leaks paths/tokens | Privacy loss | Mandatory redaction + explicit user warning before export | Export scan test | Low |
