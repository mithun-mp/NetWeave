# ADR-004: TCP and TLS 1.3 for Multipath Transfer

- **Status:** Accepted | **Validation:** Design decision (Go stdlib `crypto/tls`)
- **Context:** Multipath file transfers need reliable ordered segment delivery, confidentiality, integrity, and mutual/token peer authentication with zero extra protocol-stack dependencies.
- **Decision:** Use standard **TCP** secured with **TLS 1.3 minimum** (`MinVersion: tls.VersionTLS13`) for all NetWeave sender↔receiver control and segment traffic, paired with per-segment and full-file **SHA-256** verification.
- **Alternatives:** Plain TCP + custom HMAC; independent QUIC connections (moved to Stretch); HTTP/2.
- **Consequences:** Leverages Go's audited stdlib TLS 1.3, avoids head-of-line issues across paths because each interface runs independent TCP connections, and works cleanly with Windows `IP_UNICAST_IF` and Linux `SO_BINDTODEVICE`. Trade-off: separate TLS handshake per worker connection; NAT/firewall traversal still requires reachable receiver port.
- **Risk:** Low.
