# ADR-003: Application-Layer Multipath Instead of Native MPTCP

- **Status:** Accepted | **Validation:** Design decision; physical dual-uplink pending `P02`–`P04`
- **Context:** Product targets both Windows 10/11 and native Linux/Kali. Native MPTCP (`IPPROTO_MPTCP`) is Linux-only (`>= 5.6`), absent from Windows Winsock, and often dropped by NATs/middleboxes. Multipath QUIC implementations lack cross-platform maturity for a 60-day solo schedule.
- **Decision:** Implement **application-layer multipath** using segmented files transmitted over multiple independent interface-bound TCP connections to a cooperative NetWeave receiver. Defer native MPTCP and Multipath QUIC.
- **Alternatives:** Native MPTCP; Multipath QUIC; custom virtual TUN bonding.
- **Consequences:** Works identically on Windows and Linux, provides deterministic segment scheduling/recovery/SHA-256 integrity, and supports explicit thesis benchmarking. Trade-off: requires a compatible NetWeave receiver (cannot transparently bond arbitrary third-party TCP flows).
- **Risk:** Medium (receiver reachability across NAT/CGNAT and shared upstream bottlenecks must be evaluated in `P02`–`P04`).
