-- NetWeave Orchestration — Combined Reference Schema v001 (Design Artifact)
-- Authoritative role-split files:
--   schema_v001_core.sql    (6 shared tables — desktop & receiver)
--   schema_v001_desktop.sql (4 desktop-only tables — desktop ONLY)
-- NOT an installed production migration. Requires patched SQLite >= 3.51.3 (DB-01).
-- Apply per-connection PRAGMAs on writer pool (synchronous=FULL, _txlock=immediate)
-- and read pool (query_only=1, _txlock=deferred).

PRAGMA foreign_keys = ON;

-- ============================================================================
-- SHARED CORE TABLES (Both desktop & receiver — separate DB files per host)
-- ============================================================================

CREATE TABLE IF NOT EXISTS schema_migrations (
    version         INTEGER PRIMARY KEY CHECK (version >= 1),
    role            TEXT    NOT NULL CHECK (role IN ('core', 'desktop')),
    name            TEXT    NOT NULL UNIQUE CHECK (length(name) > 0 AND length(name) <= 128),
    checksum_sha256 TEXT    NOT NULL CHECK (length(checksum_sha256) = 64),
    applied_at_utc  TEXT    NOT NULL CHECK (length(applied_at_utc) >= 20)
) STRICT;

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

-- Scoped uniquely by (transfer_id, role) so sender and receiver share unambiguous records in separate DBs.
-- No file payloads are stored as BLOBs. Signed INTEGER holds up to 9.22 EiB (checked in Go against uint64).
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

-- Compact segment table absorbs retry/attempt tracking (avoids separate unbounded transfer_attempts table).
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

-- ============================================================================
-- DESKTOP-ONLY TABLES (Role migration v001-desktop; absent on headless receiver)
-- ============================================================================

-- Best-effort persistent hardware hint; NEVER uses ephemeral ifIndex or MAC alone as PK.
CREATE TABLE IF NOT EXISTS hardware_identities (
    hw_id           TEXT    PRIMARY KEY CHECK (length(hw_id) > 0 AND length(hw_id) <= 128),
    host_key        TEXT    NOT NULL UNIQUE CHECK (length(host_key) > 0 AND length(host_key) <= 256),
    mac_hint        TEXT    CHECK (mac_hint IS NULL OR length(mac_hint) <= 32),
    bus_hint        TEXT    CHECK (bus_hint IS NULL OR length(bus_hint) <= 128),
    adapter_class   TEXT    NOT NULL CHECK (adapter_class IN ('physical-wifi','physical-ethernet','usb-tether','loopback','virtual-adapter','tunnel','vpn','unknown')),
    user_alias      TEXT    CHECK (user_alias IS NULL OR length(user_alias) <= 128),
    is_uncertain    INTEGER NOT NULL DEFAULT 0 CHECK (is_uncertain IN (0, 1)),
    first_seen_utc  TEXT    NOT NULL CHECK (length(first_seen_utc) >= 20),
    last_seen_utc   TEXT    NOT NULL CHECK (length(last_seen_utc) >= 20),
    retired_at_utc  TEXT    CHECK (retired_at_utc IS NULL OR length(retired_at_utc) >= 20)
) STRICT;

CREATE TABLE IF NOT EXISTS network_profiles (
    profile_id       TEXT    PRIMARY KEY CHECK (length(profile_id) > 0 AND length(profile_id) <= 128),
    hw_id            TEXT,
    display_name     TEXT    NOT NULL CHECK (length(display_name) > 0 AND length(display_name) <= 128),
    network_guid_hint TEXT   CHECK (network_guid_hint IS NULL OR length(network_guid_hint) <= 128),
    is_metered       INTEGER NOT NULL DEFAULT 0 CHECK (is_metered IN (0, 1)),
    is_trusted       INTEGER NOT NULL DEFAULT 1 CHECK (is_trusted IN (0, 1)),
    created_at_utc   TEXT    NOT NULL CHECK (length(created_at_utc) >= 20),
    updated_at_utc   TEXT    NOT NULL CHECK (length(updated_at_utc) >= 20),
    FOREIGN KEY (hw_id) REFERENCES hardware_identities (hw_id) ON DELETE SET NULL ON UPDATE RESTRICT
) STRICT;

CREATE INDEX IF NOT EXISTS idx_profiles_hw_id ON network_profiles (hw_id);

CREATE TABLE IF NOT EXISTS network_policies (
    policy_id             TEXT    PRIMARY KEY CHECK (length(policy_id) > 0 AND length(policy_id) <= 64),
    policy_revision       INTEGER NOT NULL CHECK (policy_revision >= 1),
    profile_id            TEXT,
    hw_id                 TEXT,
    mode                  TEXT    NOT NULL CHECK (mode IN ('allow','deny','prefer','pin')),
    priority_rank         INTEGER NOT NULL DEFAULT 100 CHECK (priority_rank >= 0 AND priority_rank <= 10000),
    strict_bind           INTEGER NOT NULL DEFAULT 0 CHECK (strict_bind IN (0, 1)),
    allow_fallback        INTEGER NOT NULL DEFAULT 1 CHECK (allow_fallback IN (0, 1)),
    allow_bulk_on_metered INTEGER NOT NULL DEFAULT 0 CHECK (allow_bulk_on_metered IN (0, 1)),
    updated_at_utc        TEXT    NOT NULL CHECK (length(updated_at_utc) >= 20),
    CHECK (profile_id IS NOT NULL OR hw_id IS NOT NULL),
    CHECK (NOT (strict_bind = 1 AND allow_fallback = 1)),
    FOREIGN KEY (profile_id) REFERENCES network_profiles (profile_id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    FOREIGN KEY (hw_id) REFERENCES hardware_identities (hw_id) ON DELETE RESTRICT ON UPDATE RESTRICT
) STRICT;

CREATE INDEX IF NOT EXISTS idx_policies_revision ON network_policies (policy_revision);

-- DB-08: Sums, valid counts, and min/max prevent incorrect average-of-averages rollups.
CREATE TABLE IF NOT EXISTS metric_samples (
    sample_id        INTEGER PRIMARY KEY AUTOINCREMENT,
    hw_id            TEXT    NOT NULL,
    profile_id       TEXT,
    bucket_start_utc TEXT    NOT NULL CHECK (length(bucket_start_utc) >= 20),
    window_seconds   INTEGER NOT NULL CHECK (window_seconds IN (10, 60, 300, 3600)),
    rx_bytes_sum     INTEGER CHECK (rx_bytes_sum IS NULL OR rx_bytes_sum >= 0),
    tx_bytes_sum     INTEGER CHECK (tx_bytes_sum IS NULL OR tx_bytes_sum >= 0),
    counter_count    INTEGER NOT NULL DEFAULT 0 CHECK (counter_count >= 0),
    rtt_ms_sum       REAL    CHECK (rtt_ms_sum IS NULL OR rtt_ms_sum >= 0),
    rtt_ms_min       REAL    CHECK (rtt_ms_min IS NULL OR rtt_ms_min >= 0),
    rtt_ms_max       REAL    CHECK (rtt_ms_max IS NULL OR rtt_ms_max >= 0),
    rtt_count        INTEGER NOT NULL DEFAULT 0 CHECK (rtt_count >= 0),
    jitter_ms_sum    REAL    CHECK (jitter_ms_sum IS NULL OR jitter_ms_sum >= 0),
    jitter_count     INTEGER NOT NULL DEFAULT 0 CHECK (jitter_count >= 0),
    probe_ok_count   INTEGER NOT NULL DEFAULT 0 CHECK (probe_ok_count >= 0),
    probe_fail_count INTEGER NOT NULL DEFAULT 0 CHECK (probe_fail_count >= 0),
    health_score_sum REAL    CHECK (health_score_sum IS NULL OR health_score_sum >= 0),
    health_count     INTEGER NOT NULL DEFAULT 0 CHECK (health_count >= 0),
    UNIQUE (hw_id, bucket_start_utc, window_seconds),
    FOREIGN KEY (hw_id) REFERENCES hardware_identities (hw_id) ON DELETE CASCADE ON UPDATE RESTRICT,
    FOREIGN KEY (profile_id) REFERENCES network_profiles (profile_id) ON DELETE SET NULL ON UPDATE RESTRICT
) STRICT;

CREATE INDEX IF NOT EXISTS idx_metrics_hw_time ON metric_samples (hw_id, window_seconds, bucket_start_utc);
