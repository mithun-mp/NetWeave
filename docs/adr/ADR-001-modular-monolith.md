# ADR-001: Modular Monolith Instead of Microservices

- **Status:** Accepted | **Validation:** Design baseline (`5cc93cf`)
- **Context:** One primary developer has 60 calendar days to deliver monitoring, adaptive traffic orchestration, multipath file transfer, SQLite persistence, and a desktop UI on Windows and Linux.
- **Decision:** Build the local application as a single Go **modular monolith** organized into **9 cohesive internal packages** (`domain`, `security`, `diag`, `store`, `platform`, `netintel`, `orchestrator`, `transfer`, `app`) plus two independent composition roots (`cmd/netweave-desktop`, `cmd/netweave-receiver`).
- **Alternatives:** Multi-process daemon + IPC (Unix socket / Named Pipe) + desktop UI; microservices with message broker.
- **Consequences:** Eliminates local IPC serialization overhead, simplifies debugging, testing, and packaging, and preserves clean upgrade seams (package interfaces) if a privileged helper is ever added post-MVP. Trade-off: an unhandled panic in one engine could take down the host process unless isolated.
- **Risk:** Low–Medium (mitigated via clear DAG boundaries, context cancellation, and strict package ownership).
