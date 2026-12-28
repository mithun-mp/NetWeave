# ADR-006: SQLite (`modernc.org/sqlite`) with Owned Serialized Writes

- **Status:** Accepted | **Validation:** Historical single-thread PASS in retired `EXP03`; concurrent stress test pending `Ph2-A`
- **Context:** Desktop app and headless receiver need zero-config local persistence for config, policies, migrations, telemetry summaries, and crash-recoverable transfer checkpoints without installing a separate DB server.
- **Decision:** Use pure-Go **`modernc.org/sqlite`** (`CGO_ENABLED=0`) strictly owned by `internal/store`, using WAL mode, `busy_timeout`, `BEGIN IMMEDIATE`, **serialized single-writer ownership**, short transactions, **no nested DB connection acquisition while holding a transaction**, bounded persistence queues (drop conflatable telemetry, never checkpoints), `context` timeouts, and WAL checkpoint/retention management.
- **Alternatives:** CGO `mattn/go-sqlite3`; JSON flat files; embedded Bolt/bbolt.
- **Consequences:** Pure-Go builds on Windows/Linux without C dependencies for storage; relational queries simplify migrations & transfer checkpoints. Explicitly notes that WAL or `SetMaxOpenConns(1)` **alone** does not guarantee correctness without transaction discipline.
- **Risk:** Medium (must pass concurrent write/cancel/WAL-growth stress test in `AC-16`).
