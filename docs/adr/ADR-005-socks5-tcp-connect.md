# ADR-005: SOCKS5 TCP CONNECT as Primary Local Proxy

- **Status:** Accepted | **Validation:** Design decision (pending `Ph2-B`)
- **Context:** Opt-in third-party application traffic steering requires a simple, widely supported local proxy without transparent WFP/TUN interception or kernel drivers.
- **Decision:** Standardize on **SOCKS5 TCP CONNECT (RFC 1928)** across **three configurable loopback listeners** sharing one scheduling engine (example ports: `10801` interactive, `10802` balanced, `10803` bulk-transfer), supporting `ATYP` `0x01`/`0x03`/`0x04` and rejecting `BIND`/`UDP ASSOCIATE` with `0x07`. Move `HTTP CONNECT` to Stretch.
- **Alternatives:** `HTTP CONNECT` primary; dual mandatory proxies; transparent WFP/eBPF redirection.
- **Consequences:** Minimal binary framing (~150–250 LoC), clean proxy-side DNS delegation (`ATYP=0x03`), and broad CLI/browser support (`curl --socks5-hostname`, browsers, `git`, SSH). Trade-off: legacy WinINET-only apps require Stretch `HTTP CONNECT`; loopback multi-user trust boundary must be documented; zero UDP support in MVP.
- **Risk:** Low–Medium (self-referential loop guard and bounded handshakes mitigate misuse).
