# ADR-007: Versioned Immutable Snapshots Over Universal Event Bus

- **Status:** Accepted | **Validation:** Design decision
- **Context:** Early architecture proposals used a generic in-process async event bus for all module communication, risking hidden ordering bugs, dropped critical notifications, deadlocks, and cyclic dependencies.
- **Decision:** Use direct synchronous Go calls, consumer-owned interfaces wired at the composition root, typed commands for mutations, **domain-owned deeply immutable versioned snapshots** (one authoritative owner per domain — no universal `StateStore`), coalesced non-blocking notifications with reconciliation-on-read for UI/telemetry, and ordered durable DB commits for transfer state. Do **not** introduce a universal event bus.
- **Alternatives:** Global pub/sub event bus; actor framework.
- **Consequences:** Compiler-checked dependencies, race-free lock-free reads, zero lost state when a slow UI drops notifications, and simple solo-developer mental model. Trade-off: snapshot structs must be treated strictly as read-only (enforced by copy-on-publish discipline).
- **Risk:** Low.
