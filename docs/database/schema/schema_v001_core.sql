-- NetWeave Orchestration — Draft Core Schema v001 (Shared: Desktop & Receiver)
-- Design artifact only; NOT an installed production migration.
-- Apply to BOTH netweave-desktop.db and netweave-receiver.db (separate DB files!).
-- Requires patched SQLite engine (see DB-01: WAL-reset bug fixed in >= 3.51.3 / 3.50.7 / 3.44.6).
-- Per-connection PRAGMAs via modernc.org/sqlite DSN (applied to EVERY pooled conn):
--   Writer pool (SetMaxOpenConns(1)): _pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_txlock=immediate
--   Read pool (optional, read-only):  _pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=query_only(1)&_txlock=deferred

PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version         INTEGER PRIMARY KEY CHECK (version >= 1),
    role            TEXT    NOT NULL CHECK (role IN ('core', 'desktop')),
    name            TEXT    NOT NULL UNIQUE CHECK (length(name) > 0 AND length(name) <= 128),
    checksum_sha256 TEXT    NOT NULL CHECK (length(checksum_sha256) = 64),
    applied_at_utc  TEXT    NOT NULL CHECK (length(applied_at_utc) >= 20)
) STRICT;

-- Non-secret preferences & schema.role marker ('desktop' | 'receiver'). Zero plaintext secrets!
CREATE TABLE IF NOT EXISTS app_settings (
    setting_key     TEXT    PRIMARY KEY CHECK (length(setting_key) > 0 AND length(setting_key) <= 128),
    value_json      TEXT    NOT NULL CHECK (json_valid(value_json)),
    policy_revision INTEGER NOT NULL DEFAULT 1 CHECK (policy_revision >= 1),
    updated_at_utc  TEXT    NOT NULL CHECK (length(updated_at_utc) >= 20)
) STRICT;

-- Stores ONLY public fingerprints / key IDs / salted token hashes (NEVER plaintext secrets or private keys).
CREATE TABLE IF NOT EXISTS peer_trust (
    peer_id             TEXT    PRIMARY KEY CHECK (length(peer_id) > 0 AND length(peer_id) <= 128),
    display_name        TEXT    NOT NULL CHECK (length(display_name) > 0 AND length(display_name) <= 128),
    role                TEXT    NOT NULL CHECK (role IN ('sender', 'receiver', 'both')),
    auth_method         TEXT    NOT NULL CHECK (auth_method IN ('mtls-pin', 'bearer-token-hash')),
    credential_ref      TEXT    NOT NULL CHECK (length(credential_ref) > 0 AND length(credential_ref) <= 256),
    max_transfer_bytes  INTEGER NOT NULL DEFAULT 2147483648 CHECK (max_transfer_bytes > 0),
    allowed_root_rel    TEXT    CHECK (allowed_root_rel IS NULL OR (length(allowed_root_rel) > 0 AND allowed_root_rel NOT LIKE '%..%')),
    enrolled_at_utc     TEXT    NOT NULL CHECK (length(enrolled_at_utc) >= 20),
    revoked_at_utc      TEXT    CHECK (revoked_at_utc IS NULL OR length(revoked_at_utc) >= 20)
) STRICT;

-- DB-04: Scoped uniquely by (transfer_id, role) + UNIQUE(transfer_id, role, peer_id) so authenticated peer
-- identity cannot be swapped or merged across unrelated transfers.
-- Zero-length files: total_size_bytes = 0, segment_count = 0, total_sha256 = e3b0c442... (empty SHA-256).
-- source_mtime_utc detects sender-side source modification during transfer/restart.
CREATE TABLE IF NOT EXISTS transfers (
    transfer_id          TEXT    NOT NULL CHECK (length(transfer_id) > 0 AND length(transfer_id) <= 64),
    role                 TEXT    NOT NULL CHECK (role IN ('sender', 'receiver')),
    peer_id              TEXT    NOT NULL,
    file_name            TEXT    NOT NULL CHECK (length(file_name) > 0 AND length(file_name) <= 255),
    source_or_target_rel TEXT    NOT NULL CHECK (length(source_or_target_rel) > 0 AND length(source_or_target_rel) <= 1024),
    source_mtime_utc     TEXT    CHECK (source_mtime_utc IS NULL OR length(source_mtime_utc) >= 20),
    staged_temp_rel      TEXT    CHECK (staged_temp_rel IS NULL OR length(staged_temp_rel) <= 1024),
    collision_policy     TEXT    NOT NULL DEFAULT 'fail' CHECK (collision_policy IN ('fail', 'rename', 'overwrite')),
    total_size_bytes     INTEGER NOT NULL CHECK (total_size_bytes >= 0),
    reserved_quota_bytes INTEGER NOT NULL DEFAULT 0 CHECK (reserved_quota_bytes >= 0),
    segment_size_bytes   INTEGER NOT NULL CHECK (segment_size_bytes >= 65536),
    segment_count        INTEGER NOT NULL CHECK (segment_count >= 0),
    acked_segment_count  INTEGER NOT NULL DEFAULT 0 CHECK (acked_segment_count >= 0 AND acked_segment_count <= segment_count),
    acked_bytes          INTEGER NOT NULL DEFAULT 0 CHECK (acked_bytes >= 0 AND acked_bytes <= total_size_bytes),
    total_sha256         TEXT    NOT NULL CHECK (length(total_sha256) = 64),
    state                TEXT    NOT NULL CHECK (state IN ('PENDING','ACTIVE','PAUSED','INTERRUPTED','VERIFYING','COMPLETED','FAILED','CANCELLED')),
    durable_complete_at  TEXT    CHECK (durable_complete_at IS NULL OR length(durable_complete_at) >= 20),
    last_error_code      TEXT    CHECK (last_error_code IS NULL OR length(last_error_code) <= 64),
    last_error_msg       TEXT    CHECK (last_error_msg IS NULL OR length(last_error_msg) <= 512),
    version              INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at_utc       TEXT    NOT NULL CHECK (length(created_at_utc) >= 20),
    updated_at_utc       TEXT    NOT NULL CHECK (length(updated_at_utc) >= 20),
    CHECK (NOT (total_size_bytes = 0 AND segment_count != 0)),
    PRIMARY KEY (transfer_id, role),
    UNIQUE (transfer_id, role, peer_id),
    FOREIGN KEY (peer_id) REFERENCES peer_trust (peer_id) ON DELETE RESTRICT ON UPDATE RESTRICT
) STRICT;

CREATE INDEX IF NOT EXISTS idx_transfers_state_updated ON transfers (state, updated_at_utc);
CREATE INDEX IF NOT EXISTS idx_transfers_peer_id ON transfers (peer_id);

-- Cross-row segment invariants (non-overlap, offset+length <= total_size, full contiguous coverage)
-- are enforced by Go repository transactions, NOT single-row SQL CHECK constraints.
CREATE TABLE IF NOT EXISTS transfer_segments (
    transfer_id      TEXT    NOT NULL,
    role             TEXT    NOT NULL,
    segment_index    INTEGER NOT NULL CHECK (segment_index >= 0),
    offset_bytes     INTEGER NOT NULL CHECK (offset_bytes >= 0),
    length_bytes     INTEGER NOT NULL CHECK (length_bytes > 0),
    expected_sha256  TEXT    NOT NULL CHECK (length(expected_sha256) = 64),
    state            TEXT    NOT NULL CHECK (state IN ('pending','verified','persisted','durable_complete','acked','failed')),
    last_attempt_id  INTEGER NOT NULL DEFAULT 0 CHECK (last_attempt_id >= 0),
    retry_count      INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    last_error_code  TEXT    CHECK (last_error_code IS NULL OR length(last_error_code) <= 64),
    verified_at_utc  TEXT    CHECK (verified_at_utc IS NULL OR length(verified_at_utc) >= 20),
    persisted_at_utc TEXT    CHECK (persisted_at_utc IS NULL OR length(persisted_at_utc) >= 20),
    acked_at_utc     TEXT    CHECK (acked_at_utc IS NULL OR length(acked_at_utc) >= 20),
    PRIMARY KEY (transfer_id, role, segment_index),
    FOREIGN KEY (transfer_id, role) REFERENCES transfers (transfer_id, role) ON DELETE CASCADE ON UPDATE RESTRICT
) STRICT;

CREATE INDEX IF NOT EXISTS idx_segments_pending ON transfer_segments (transfer_id, role, state);

CREATE TABLE IF NOT EXISTS diagnostic_events (
    event_id        INTEGER PRIMARY KEY AUTOINCREMENT,
    occurred_at_utc TEXT    NOT NULL CHECK (length(occurred_at_utc) >= 20),
    severity        TEXT    NOT NULL CHECK (severity IN ('debug','info','warn','error')),
    component       TEXT    NOT NULL CHECK (length(component) > 0 AND length(component) <= 64),
    event_code      TEXT    NOT NULL CHECK (length(event_code) > 0 AND length(event_code) <= 64),
    message         TEXT    NOT NULL CHECK (length(message) <= 1024),
    transfer_id     TEXT    CHECK (transfer_id IS NULL OR length(transfer_id) <= 64),
    details_json    TEXT    CHECK (details_json IS NULL OR json_valid(details_json))
) STRICT;

CREATE INDEX IF NOT EXISTS idx_diag_events_time ON diagnostic_events (occurred_at_utc);
CREATE INDEX IF NOT EXISTS idx_diag_events_sev ON diagnostic_events (severity, occurred_at_utc);
