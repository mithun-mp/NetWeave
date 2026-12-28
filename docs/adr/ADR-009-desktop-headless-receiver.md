# ADR-009: Desktop Monolith + Separate Headless Receiver

- **Status:** Accepted | **Validation:** Design decision
- **Context:** Application-layer multipath file transfer requires a cooperating remote endpoint, which may run on a Linux VM, headless LAN machine, or second workstation without a GUI or WebView runtime.
- **Decision:** Ship **two independent composition roots** from the same Go module: `cmd/netweave-desktop` (Wails v3 + Svelte 5 GUI + all desktop engines + desktop DB) and `cmd/netweave-receiver` (lightweight headless CLI wiring only `domain`, `transfer` receiver mode, `store` receiver DB, `security`, and `diag` — zero UI, SOCKS5, probes, or shared SQLite file).
- **Alternatives:** Single GUI-only app required on both ends; separate repository for receiver.
- **Consequences:** Shared protocol, security, confinement, and recovery code with zero drift; receiver deploys cleanly on minimal Linux servers/VMs. Trade-off: operator must manage TLS cert/token and reachable port on the receiver host (no cloud relay).
- **Risk:** Low–Medium (NAT/CGNAT reachability remains an environmental deployment constraint).
