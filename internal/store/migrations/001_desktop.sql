-- NetWeave Orchestration — Draft Desktop-Only Schema v001 (Design Artifact)
-- Requires schema_v001_core.sql to be applied first on netweave-desktop.db ONLY.
-- NEVER apply to netweave-receiver.db.

PRAGMA foreign_keys = ON;

-- DB-03: Soft-retire via retired_at_utc; hot-unplug NEVER deletes records.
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

-- Replacing hardware sets hw_id=NULL without erasing user profile / is_metered preference.
CREATE TABLE IF NOT EXISTS network_profiles (
    profile_id        TEXT    PRIMARY KEY CHECK (length(profile_id) > 0 AND length(profile_id) <= 128),
    hw_id             TEXT,
    display_name      TEXT    NOT NULL CHECK (length(display_name) > 0 AND length(display_name) <= 128),
    network_guid_hint TEXT    CHECK (network_guid_hint IS NULL OR length(network_guid_hint) <= 128),
    is_metered        INTEGER NOT NULL DEFAULT 0 CHECK (is_metered IN (0, 1)),
    is_trusted        INTEGER NOT NULL DEFAULT 1 CHECK (is_trusted IN (0, 1)),
    created_at_utc    TEXT    NOT NULL CHECK (length(created_at_utc) >= 20),
    updated_at_utc    TEXT    NOT NULL CHECK (length(updated_at_utc) >= 20),
    FOREIGN KEY (hw_id) REFERENCES hardware_identities (hw_id) ON DELETE SET NULL ON UPDATE RESTRICT
) STRICT;

CREATE INDEX IF NOT EXISTS idx_profiles_hw_id ON network_profiles (hw_id);

-- DB-03: ON DELETE RESTRICT prevents accidental cascading removal of user policies or metered blocks!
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

-- DB-08: Store sums, valid counts, and min/max so re-aggregation NEVER computes an invalid average-of-averages.
-- Unknown metrics remain NULL (never coerced to 0).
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
