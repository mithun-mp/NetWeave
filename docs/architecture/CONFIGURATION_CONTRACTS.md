# NetWeave Orchestration — Configuration Contracts

**Document ID:** `NW-ARCH-CFG-01`<br>
**Phase:** 01.3 — Module Contract Design<br>
**Owner:** `MOD-02` (`ConfigManager` in `internal/app` for desktop; CLI/config loader in `cmd/netweave-receiver` for receiver).

## 1. Precedence, Ownership & Reconfiguration (`MC-05`)
1. **Single authoritative owner (`MOD-02`):** Zero dual-writable configuration files with undefined conflict resolution.
2. **Precedence (lowest → highest):** Compiled safe defaults → optional non-secret config file → persisted DB preferences → environment variables → explicit CLI flags.
3. **Live vs. restart-required:** Policy, `metered` flags, allow/deny, and probe targets apply live (bumping `PolicyRevision`, atomic rollback on validation/persist failure). Proxy bind host/ports, DB path, TLS cert paths, and receiver root require restart.
4. **Confidential vs. public separation:** TLS private keys, bearer tokens, and trust-store credentials **never** live inside Git-tracked defaults, diagnostic exports, or plaintext log lines. Public defaults contain zero secrets or personal paths.
3. **No unverified magic numbers:** Concrete numeric defaults below are **provisional configurable starting points** pending Phase 02 benchmarking (`P02`–`P04` and soak tests) — not claimed optimal production parameters.

## 2. Configuration Contract Catalogue

| Group | Key Settings | Ownership | Validation Rules | Confidential? |
|---|---|---|---|---|
| **Monitoring intervals** | Passive sample interval, hot-plug fallback poll interval | `MOD-02` → `MOD-04`/`05` | Positive duration; bounded min/max to avoid busy-spin | No |
| **Probe settings** | Enabled flag, controlled endpoint(s), probe interval, timeout, loss window size | `MOD-02` → `MOD-06`/`07` | Valid host:port; timeout `<` interval; window `>= 2` | No |
| **Metered-network policy** | Per-profile/interface `metered` flag, allow-bulk-on-metered bool | `MOD-02` → `MOD-09` | Explicit boolean; default blocks bulk on metered | No |
| **Network preferences** | Allow/deny interface IDs, priority order, strict vs. authorized fallback, hard pin | `MOD-02` → `MOD-09`/`10` | No conflicting allow+deny; bumps `PolicyRevision` | No |
| **Proxy listener ports** | Bind host (default `127.0.0.1`), 3 profile ports (examples: `10801`/`10802`/`10803`), optional auth | `MOD-02` → `MOD-11` | Unique ports `1024–65535`; non-loopback requires auth | Auth creds: **Yes** |
| **Connection limits** | Max proxy sessions, handshake timeout, idle timeout, relay buffer size | `MOD-02` → `MOD-11` | Strictly positive bounded caps | No |
| **Transfer concurrency** | Global max transfers, max workers per path, lease TTL, retry cap | `MOD-02` → `MOD-10`/`14`/`18` | Strictly positive bounded caps | No |
| **Transfer segment limits** | Target segment size, max frame size, per-segment deadline, sync mode | `MOD-02` → `MOD-15`/`17` | Segment size bounded (`>= 64 KiB`); frame `>=` segment | No |
| **Receiver storage root** | Output root directory, temp staging subdir, collision policy (`fail`/`rename`/`overwrite`) | Receiver config → `MOD-19` | Existing writable dir; cannot be filesystem root | No |
| **Peer trust configuration** | TLS cert/key paths, trusted `PeerID` / CA / token hash store, revocation list | `MOD-02`/rx → `MOD-21` | Readable TLS 1.3 cert/key; zero plaintext token logs | **Yes** |
| **Storage quotas** | Max bytes per transfer, max total staging/output quota | Receiver config → `MOD-19` | Positive int64; `per-transfer <= total` | No |
| **Logging** | Level (`debug`/`info`/`warn`/`error`), JSON/text format, log file rotation size | `MOD-02` → `MOD-22` | Valid level enum; bounded log size | No |
| **Data retention** | Max telemetry summary age/rows, decision ring size, event ring size | `MOD-02` → `MOD-20`/`22` | Strictly positive finite caps | No |
| **Shutdown deadlines** | Graceful drain timeout, DB checkpoint timeout | `MOD-01`/`02` | Strictly positive bounded duration | No |
