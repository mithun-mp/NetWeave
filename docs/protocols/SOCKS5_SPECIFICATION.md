# NetWeave Orchestration — SOCKS5 TCP CONNECT Specification (RFC 1928 MVP)

**Document ID:** `NW-PROT-S5-01` | **Phase:** 01.6 | **Scope:** `MOD-11` (`internal/orchestrator`).

## 1. Listeners & Workload Mapping
Three configurable **loopback-only** (`127.0.0.1` / optional `::1`) listeners share one `MOD-09`/`MOD-10` allocator:
- Example port `10801` → `interactive`
- Example port `10802` → `balanced`
- Example port `10803` → `bulk-transfer`

Applications opt in explicitly (e.g., `curl --socks5-hostname 127.0.0.1:10803 ...`). **No TLS interception**, no decryption of client traffic, and **no claim** that all application traffic or DNS queries pass through NetWeave.

## 2. RFC 1928 Subset, Strict Loopback & Exact Reply Codes (`PR-06`)
- **Strict loopback-only MVP:** Config validation **rejects** externally bound listener addresses (`0.0.0.0`, `::`, LAN IPs). Remote SOCKS5 exposure is **deferred** because RFC 1929 authentication alone does **not** encrypt credentials on the wire.
- **Version:** Must equal `0x05` (else close immediately).
- **Auth methods:** `0x00` (NO AUTH — loopback default) or optional `0x02` (RFC 1929 constant-time compare for shared-host local isolation). No acceptable method → reply `0xFF` and close.
- **Commands:** Only `0x01` (**TCP CONNECT**). `0x02` (`BIND`) and `0x03` (`UDP ASSOCIATE`) → reply **`0x07`** and close.
- **Address types (`ATYP`):** `0x01` (IPv4, 4 B), `0x04` (IPv6, 16 B), `0x03` (domain, 1 B len `1–253` + normalized ASCII host). Unknown `ATYP` → reply **`0x08`**.
- **Pre- and post-resolution destination checks:** Reject port `0`, empty/malformed host, or any literal **or post-DNS-resolved** IP matching an active NetWeave listener `(ip, port)` (blocks proxy self-dial loops via both IPv4/IPv6 loopback and DNS aliases!) → reply **`0x02`**.
- **Scoped DNS:** For `ATYP=0x03`, invoke `MOD-12` (`DNSResolver`); failure → reply **`0x04` (Host unreachable)**; record `bound` vs. `os-resolver-fallback`.
- **Reply codes:** `0x00` succeeded · `0x01` general failure · `0x02` ruleset/self-dial · `0x03` network unreachable (`ErrNoEligiblePath`) · `0x04` host/DNS unreachable · `0x05` connection refused · `0x07` unsupported cmd · `0x08` unsupported `ATYP`.
- **`BND.ADDR` / `BND.PORT`:** Return actual bound local socket IP/port on `0x00` (or `0.0.0.0:0` / `[::]:0` on error replies).

## 3. Relay, Bounds & Trust Boundary
- Bidirectional `io.Copy` with `CloseWrite()` TCP half-close propagation and bounded `32 KiB` relay buffers per direction.
- Handshake timeout **`5 s`** · connect timeout **`5 s`** · idle timeout **`120 s`** (configurable) · global session cap **`128`**.
- Always calls `lease.Release()` and closes both sockets on any exit path.
- **Local multi-user risk:** On shared OS hosts, other local users/processes can reach unauthenticated loopback ports; recommend RFC 1929 auth (`0x02`) when sharing a machine.
