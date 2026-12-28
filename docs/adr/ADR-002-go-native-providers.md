# ADR-002: Go Backend with Native Platform Providers

- **Status:** Accepted | **Validation:** Windows `P01` verified (`go1.27.5`, `golang.org/x/sys v0.49.0`); Linux runtime unverified
- **Context:** NetWeave requires concurrent socket orchestration, cross-platform builds (`windows/amd64`, `linux/amd64`), and access to OS-specific adapter metadata and socket binding options without fragile Python runtime dependencies or external daemons.
- **Decision:** Implement the backend in **Go** with build-tagged native providers inside `internal/platform` (`//go:build windows` using IP Helper / Winsock via `golang.org/x/sys/windows`, and `//go:build linux` using `rtnetlink` / `sysfs` / `SO_BINDTODEVICE`).
- **Alternatives:** Python `asyncio` + helper binary; Rust; C++.
- **Consequences:** Fast static binaries, first-class goroutines/`context`, mature stdlib networking & TLS 1.3, built-in `-race` detector, and low learning curve for an MCA developer starting Go. Trade-off: Linux desktop builds with Wails v3 require CGO + GTK4/WebKitGTK 6.0.
- **Risk:** Medium (native Linux provider and binding parity remain unverified until executed on Linux/Kali).
