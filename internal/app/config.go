package app

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/domain"
)

// Config is the validated, strongly typed runtime configuration owned by ConfigManager (MOD-02).
// Durations use explicit unit suffixes (Ms, Seconds) so JSON files are unambiguous and self-documenting.
type Config struct {
	App        AppConfig        `json:"app"`
	Monitoring MonitoringConfig `json:"monitoring"`
	Probe      ProbeConfig      `json:"probe"`
	Health     HealthConfig     `json:"health"`
	Network    NetworkConfig    `json:"network"`
	Proxy      ProxyConfig      `json:"proxy"`
	Transfer   TransferConfig   `json:"transfer"`
	Receiver   ReceiverConfig   `json:"receiver"`
	Trust      TrustConfig      `json:"trust"`
	Logging    LoggingConfig    `json:"logging"`
	Retention  RetentionConfig  `json:"retention"`
}

// AppConfig holds application metadata and graceful shutdown deadlines.
type AppConfig struct {
	Name                       string `json:"name"`
	Environment                string `json:"environment"`
	ShutdownTimeoutSeconds     int    `json:"shutdown_timeout_seconds"`
	DBCheckpointTimeoutSeconds int    `json:"db_checkpoint_timeout_seconds"`
}

// MonitoringConfig controls passive sampling and hot-plug fallback polling cadence.
type MonitoringConfig struct {
	PassiveSampleIntervalMs int `json:"passive_sample_interval_ms"`
	HotPlugPollIntervalMs   int `json:"hot_plug_poll_interval_ms"`
}

// ProbeConfig controls bounded active path reachability and RTT probing.
type ProbeConfig struct {
	Enabled        bool     `json:"enabled"`
	Endpoints      []string `json:"endpoints"`
	IntervalMs     int      `json:"interval_ms"`
	TimeoutMs      int      `json:"timeout_ms"`
	MaxOverlapping int      `json:"max_overlapping"`
	LossWindowSize int      `json:"loss_window_size"`
}

// HealthConfig controls path health score thresholds and hysteresis deadbands.
type HealthConfig struct {
	HealthyThreshold  int     `json:"healthy_threshold"`
	DegradedThreshold int     `json:"degraded_threshold"`
	RTTMaxMs          float64 `json:"rtt_max_ms"`
	JitterMaxMs       float64 `json:"jitter_max_ms"`
	LossMaxPct        float64 `json:"loss_max_pct"`
	StaleAfterSeconds int     `json:"stale_after_seconds"`
}

// NetworkConfig defines interface preferences, binding strictness, and metered policies.
type NetworkConfig struct {
	AllowInterfaces    []string `json:"allow_interfaces"`
	DenyInterfaces     []string `json:"deny_interfaces"`
	PriorityOrder      []string `json:"priority_order"`
	StrictBind         bool     `json:"strict_bind"`
	AllowFallback      bool     `json:"allow_fallback"`
	MeteredInterfaces  []string `json:"metered_interfaces"`
	AllowBulkOnMetered bool     `json:"allow_bulk_on_metered"`
}

// ProxyConfig configures the three loopback-only SOCKS5 TCP CONNECT listeners (PR-06).
type ProxyConfig struct {
	Enabled                bool   `json:"enabled"`
	BindHost               string `json:"bind_host"`
	InteractivePort        uint16 `json:"interactive_port"`
	BalancedPort           uint16 `json:"balanced_port"`
	BulkPort               uint16 `json:"bulk_port"`
	MaxSessions            int    `json:"max_sessions"`
	InteractiveHeadroomPct int    `json:"interactive_headroom_pct"`
	HandshakeTimeoutMs     int    `json:"handshake_timeout_ms"`
	ConnectTimeoutMs       int    `json:"connect_timeout_ms"`
	IdleTimeoutSeconds     int    `json:"idle_timeout_seconds"`
	RelayBufferBytes       int    `json:"relay_buffer_bytes"`
}

// TransferConfig controls multipath transfer concurrency, framing, and segment limits.
type TransferConfig struct {
	MaxConcurrentTransfers int    `json:"max_concurrent_transfers"`
	MaxWorkersPerPath      int    `json:"max_workers_per_path"`
	MaxTotalWorkers        int    `json:"max_total_workers"`
	PendingLeaseTTLSeconds int    `json:"pending_lease_ttl_seconds"`
	MaxRetries             int    `json:"max_retries"`
	RetryBaseBackoffMs     int    `json:"retry_base_backoff_ms"`
	SegmentSizeBytes       int64  `json:"segment_size_bytes"`
	MaxFileSizeBytes       int64  `json:"max_file_size_bytes"`
	MaxSegmentCount        int    `json:"max_segment_count"`
	MaxFrameMetaBytes      int    `json:"max_frame_meta_bytes"`
	MaxFramePayloadBytes   int    `json:"max_frame_payload_bytes"`
	SegmentDeadlineSeconds int    `json:"segment_deadline_seconds"`
	SyncMode               string `json:"sync_mode"`
}

// ReceiverConfig controls headless receiver storage confinement and quotas.
type ReceiverConfig struct {
	StorageRoot        string `json:"storage_root"`
	StagingSubdir      string `json:"staging_subdir"`
	CollisionPolicy    string `json:"collision_policy"`
	MaxTransferBytes   int64  `json:"max_transfer_bytes"`
	MaxTotalQuotaBytes int64  `json:"max_total_quota_bytes"`
}

// TrustConfig holds file paths/references for peer identity (never inline private keys or tokens).
type TrustConfig struct {
	CertPath     string `json:"cert_path"`
	KeyPath      string `json:"key_path"`
	PeerTrustRef string `json:"peer_trust_ref"`
}

// LoggingConfig configures structured diagnostic output.
type LoggingConfig struct {
	Level            string `json:"level"`
	Format           string `json:"format"`
	MaxFileSizeBytes int64  `json:"max_file_size_bytes"`
}

// RetentionConfig caps database rollup retention, event rings, and WAL checkpoint cadence.
type RetentionConfig struct {
	Metric10sHours               int `json:"metric_10s_hours"`
	Metric60sDays                int `json:"metric_60s_days"`
	Metric300sDays               int `json:"metric_300s_days"`
	TerminalTransferDays         int `json:"terminal_transfer_days"`
	MaxDiagEvents                int `json:"max_diag_events"`
	DecisionRingSize             int `json:"decision_ring_size"`
	WALCheckpointIntervalSeconds int `json:"wal_checkpoint_interval_seconds"`
}

// Clone returns a deep copy of c so callers cannot mutate shared slice backing arrays.
func (c Config) Clone() Config {
	cp := c
	cp.Probe.Endpoints = cloneStrings(c.Probe.Endpoints)
	cp.Network.AllowInterfaces = cloneStrings(c.Network.AllowInterfaces)
	cp.Network.DenyInterfaces = cloneStrings(c.Network.DenyInterfaces)
	cp.Network.PriorityOrder = cloneStrings(c.Network.PriorityOrder)
	cp.Network.MeteredInterfaces = cloneStrings(c.Network.MeteredInterfaces)
	return cp
}

// ShutdownTimeout returns the configured graceful drain deadline as time.Duration.
func (c Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.App.ShutdownTimeoutSeconds) * time.Second
}

// ProbeInterval returns the active probe cadence as time.Duration.
func (c Config) ProbeInterval() time.Duration {
	return time.Duration(c.Probe.IntervalMs) * time.Millisecond
}

// ProbeTimeout returns the per-probe deadline as time.Duration.
func (c Config) ProbeTimeout() time.Duration {
	return time.Duration(c.Probe.TimeoutMs) * time.Millisecond
}

// SafeSummary returns a redacted view suitable for CLI --check-config output without leaking
// trust paths or potentially sensitive local filesystem locations.
func (c Config) SafeSummary() map[string]any {
	return map[string]any{
		"app_name":                  c.App.Name,
		"environment":               c.App.Environment,
		"monitoring_sample_ms":      c.Monitoring.PassiveSampleIntervalMs,
		"probe_enabled":             c.Probe.Enabled,
		"probe_endpoint_count":      len(c.Probe.Endpoints),
		"proxy_enabled":             c.Proxy.Enabled,
		"proxy_bind_host":           c.Proxy.BindHost,
		"proxy_ports":               []uint16{c.Proxy.InteractivePort, c.Proxy.BalancedPort, c.Proxy.BulkPort},
		"proxy_max_sessions":        c.Proxy.MaxSessions,
		"transfer_max_concurrent":   c.Transfer.MaxConcurrentTransfers,
		"transfer_max_workers":      c.Transfer.MaxTotalWorkers,
		"transfer_segment_bytes":    c.Transfer.SegmentSizeBytes,
		"transfer_max_file_bytes":   c.Transfer.MaxFileSizeBytes,
		"receiver_collision_policy": c.Receiver.CollisionPolicy,
		"receiver_storage_set":      c.Receiver.StorageRoot != "",
		"trust_cert_configured":     c.Trust.CertPath != "",
		"trust_key_configured":      c.Trust.KeyPath != "",
		"trust_store_configured":    c.Trust.PeerTrustRef != "",
		"log_level":                 c.Logging.Level,
		"log_format":                c.Logging.Format,
		"strict_bind":               c.Network.StrictBind,
		"allow_bulk_on_metered":     c.Network.AllowBulkOnMetered,
	}
}

// ConfigPatch holds pointer-backed partial overrides so an absent field (nil) is strictly
// distinguished from an explicit zero, false, or empty string value.
// It also defines the typed input boundary for future Phase 02.4 SQLite persisted preferences.
type ConfigPatch struct {
	App        *AppConfigPatch        `json:"app,omitempty"`
	Monitoring *MonitoringConfigPatch `json:"monitoring,omitempty"`
	Probe      *ProbeConfigPatch      `json:"probe,omitempty"`
	Health     *HealthConfigPatch     `json:"health,omitempty"`
	Network    *NetworkConfigPatch    `json:"network,omitempty"`
	Proxy      *ProxyConfigPatch      `json:"proxy,omitempty"`
	Transfer   *TransferConfigPatch   `json:"transfer,omitempty"`
	Receiver   *ReceiverConfigPatch   `json:"receiver,omitempty"`
	Trust      *TrustConfigPatch      `json:"trust,omitempty"`
	Logging    *LoggingConfigPatch    `json:"logging,omitempty"`
	Retention  *RetentionConfigPatch  `json:"retention,omitempty"`
}

type AppConfigPatch struct {
	Name                       *string `json:"name,omitempty"`
	Environment                *string `json:"environment,omitempty"`
	ShutdownTimeoutSeconds     *int    `json:"shutdown_timeout_seconds,omitempty"`
	DBCheckpointTimeoutSeconds *int    `json:"db_checkpoint_timeout_seconds,omitempty"`
}

type MonitoringConfigPatch struct {
	PassiveSampleIntervalMs *int `json:"passive_sample_interval_ms,omitempty"`
	HotPlugPollIntervalMs   *int `json:"hot_plug_poll_interval_ms,omitempty"`
}

type ProbeConfigPatch struct {
	Enabled        *bool     `json:"enabled,omitempty"`
	Endpoints      *[]string `json:"endpoints,omitempty"`
	IntervalMs     *int      `json:"interval_ms,omitempty"`
	TimeoutMs      *int      `json:"timeout_ms,omitempty"`
	MaxOverlapping *int      `json:"max_overlapping,omitempty"`
	LossWindowSize *int      `json:"loss_window_size,omitempty"`
}

type HealthConfigPatch struct {
	HealthyThreshold  *int     `json:"healthy_threshold,omitempty"`
	DegradedThreshold *int     `json:"degraded_threshold,omitempty"`
	RTTMaxMs          *float64 `json:"rtt_max_ms,omitempty"`
	JitterMaxMs       *float64 `json:"jitter_max_ms,omitempty"`
	LossMaxPct        *float64 `json:"loss_max_pct,omitempty"`
	StaleAfterSeconds *int     `json:"stale_after_seconds,omitempty"`
}

type NetworkConfigPatch struct {
	AllowInterfaces    *[]string `json:"allow_interfaces,omitempty"`
	DenyInterfaces     *[]string `json:"deny_interfaces,omitempty"`
	PriorityOrder      *[]string `json:"priority_order,omitempty"`
	StrictBind         *bool     `json:"strict_bind,omitempty"`
	AllowFallback      *bool     `json:"allow_fallback,omitempty"`
	MeteredInterfaces  *[]string `json:"metered_interfaces,omitempty"`
	AllowBulkOnMetered *bool     `json:"allow_bulk_on_metered,omitempty"`
}

type ProxyConfigPatch struct {
	Enabled                *bool   `json:"enabled,omitempty"`
	BindHost               *string `json:"bind_host,omitempty"`
	InteractivePort        *uint16 `json:"interactive_port,omitempty"`
	BalancedPort           *uint16 `json:"balanced_port,omitempty"`
	BulkPort               *uint16 `json:"bulk_port,omitempty"`
	MaxSessions            *int    `json:"max_sessions,omitempty"`
	InteractiveHeadroomPct *int    `json:"interactive_headroom_pct,omitempty"`
	HandshakeTimeoutMs     *int    `json:"handshake_timeout_ms,omitempty"`
	ConnectTimeoutMs       *int    `json:"connect_timeout_ms,omitempty"`
	IdleTimeoutSeconds     *int    `json:"idle_timeout_seconds,omitempty"`
	RelayBufferBytes       *int    `json:"relay_buffer_bytes,omitempty"`
}

type TransferConfigPatch struct {
	MaxConcurrentTransfers *int    `json:"max_concurrent_transfers,omitempty"`
	MaxWorkersPerPath      *int    `json:"max_workers_per_path,omitempty"`
	MaxTotalWorkers        *int    `json:"max_total_workers,omitempty"`
	PendingLeaseTTLSeconds *int    `json:"pending_lease_ttl_seconds,omitempty"`
	MaxRetries             *int    `json:"max_retries,omitempty"`
	RetryBaseBackoffMs     *int    `json:"retry_base_backoff_ms,omitempty"`
	SegmentSizeBytes       *int64  `json:"segment_size_bytes,omitempty"`
	MaxFileSizeBytes       *int64  `json:"max_file_size_bytes,omitempty"`
	MaxSegmentCount        *int    `json:"max_segment_count,omitempty"`
	MaxFrameMetaBytes      *int    `json:"max_frame_meta_bytes,omitempty"`
	MaxFramePayloadBytes   *int    `json:"max_frame_payload_bytes,omitempty"`
	SegmentDeadlineSeconds *int    `json:"segment_deadline_seconds,omitempty"`
	SyncMode               *string `json:"sync_mode,omitempty"`
}

type ReceiverConfigPatch struct {
	StorageRoot        *string `json:"storage_root,omitempty"`
	StagingSubdir      *string `json:"staging_subdir,omitempty"`
	CollisionPolicy    *string `json:"collision_policy,omitempty"`
	MaxTransferBytes   *int64  `json:"max_transfer_bytes,omitempty"`
	MaxTotalQuotaBytes *int64  `json:"max_total_quota_bytes,omitempty"`
}

type TrustConfigPatch struct {
	CertPath     *string `json:"cert_path,omitempty"`
	KeyPath      *string `json:"key_path,omitempty"`
	PeerTrustRef *string `json:"peer_trust_ref,omitempty"`
}

type LoggingConfigPatch struct {
	Level            *string `json:"level,omitempty"`
	Format           *string `json:"format,omitempty"`
	MaxFileSizeBytes *int64  `json:"max_file_size_bytes,omitempty"`
}

type RetentionConfigPatch struct {
	Metric10sHours               *int `json:"metric_10s_hours,omitempty"`
	Metric60sDays                *int `json:"metric_60s_days,omitempty"`
	Metric300sDays               *int `json:"metric_300s_days,omitempty"`
	TerminalTransferDays         *int `json:"terminal_transfer_days,omitempty"`
	MaxDiagEvents                *int `json:"max_diag_events,omitempty"`
	DecisionRingSize             *int `json:"decision_ring_size,omitempty"`
	WALCheckpointIntervalSeconds *int `json:"wal_checkpoint_interval_seconds,omitempty"`
}

// ConfigSnapshot pairs the currently effective configuration, latest desired validated configuration,
// any pending restart-required sections, and the monotonic PolicyRevision (CFG-01).
// Callers reading Config receive the currently effective values (restart-required updates are held
// in Desired and listed in PendingRestart until process restart).
type ConfigSnapshot struct {
	Config         Config
	Desired        Config
	PendingRestart []string
	Revision       domain.PolicyRevision
}

// UpdateClassification identifies which changed sections may apply live versus require restart
// (CONFIGURATION_CONTRACTS.md §1.3).
type UpdateClassification struct {
	LiveSections            []string
	RestartRequiredSections []string
	NoOp                    bool
}

// ConfigManager is the single authoritative owner of validated runtime configuration (MOD-02).
// Readers get lock-free deep-copied snapshots; invalid updates preserve the previous snapshot.
type ConfigManager struct {
	mu  sync.Mutex
	cur atomic.Pointer[ConfigSnapshot]
}

// NewConfigManager validates initial and publishes it as both Effective and Desired at PolicyRevision 1.
func NewConfigManager(initial Config) (*ConfigManager, error) {
	if err := initial.Validate(); err != nil {
		return nil, err
	}
	base := initial.Clone()
	cm := &ConfigManager{}
	cm.cur.Store(&ConfigSnapshot{
		Config:   base,
		Desired:  base.Clone(),
		Revision: 1,
	})
	return cm, nil
}

// Current returns an immutable deep copy of the active ConfigSnapshot.
// Concurrent readers never observe partially applied updates.
func (cm *ConfigManager) Current() ConfigSnapshot {
	snap := cm.cur.Load()
	return ConfigSnapshot{
		Config:         snap.Config.Clone(),
		Desired:        snap.Desired.Clone(),
		PendingRestart: cloneStrings(snap.PendingRestart),
		Revision:       snap.Revision,
	}
}

// Update atomically validates patch applied atop the current Desired Config.
//   - Identical (no-op) updates leave Revision unchanged and set cls.NoOp=true.
//   - Live sections apply immediately into Config (effective) and Desired.
//   - Restart-required sections update Desired and PendingRestart ONLY; Config stays at the
//     currently effective startup values so callers never misread pending changes as active.
//   - Any validation or revision-overflow error leaves the previous snapshot completely intact.
func (cm *ConfigManager) Update(patch ConfigPatch) (domain.PolicyRevision, UpdateClassification, error) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	cur := cm.cur.Load()
	nextDesired := cur.Desired.Clone()
	ApplyPatch(&nextDesired, &patch)
	if err := nextDesired.Validate(); err != nil {
		return cur.Revision, UpdateClassification{}, err
	}

	diff := ClassifyChanges(cur.Desired, nextDesired)
	if len(diff.LiveSections) == 0 && len(diff.RestartRequiredSections) == 0 {
		diff.NoOp = true
		return cur.Revision, diff, nil
	}

	nextRev, err := cur.Revision.Next()
	if err != nil {
		return cur.Revision, UpdateClassification{}, err
	}

	nextEffective := applyLiveSections(cur.Config, nextDesired)
	pending := ClassifyChanges(nextEffective, nextDesired).RestartRequiredSections
	cm.cur.Store(&ConfigSnapshot{
		Config:         nextEffective,
		Desired:        nextDesired,
		PendingRestart: pending,
		Revision:       nextRev,
	})
	return nextRev, diff, nil
}

// applyLiveSections overlays only live-reconfigurable fields from desired onto effective,
// keeping restart-required sections pinned at their active startup values.
func applyLiveSections(effective, desired Config) Config {
	out := effective.Clone()
	out.Monitoring = desired.Monitoring
	out.Probe = desired.Probe
	out.Probe.Endpoints = cloneStrings(desired.Probe.Endpoints)
	out.Health = desired.Health
	out.Network = desired.Network
	out.Network.AllowInterfaces = cloneStrings(desired.Network.AllowInterfaces)
	out.Network.DenyInterfaces = cloneStrings(desired.Network.DenyInterfaces)
	out.Network.PriorityOrder = cloneStrings(desired.Network.PriorityOrder)
	out.Network.MeteredInterfaces = cloneStrings(desired.Network.MeteredInterfaces)
	out.Logging.Level = desired.Logging.Level
	out.Retention = desired.Retention
	return out
}

// ClassifyChanges categorizes modified top-level sections as live-reconfigurable or restart-required.
func ClassifyChanges(prev, next Config) UpdateClassification {
	var cls UpdateClassification
	if prev.Monitoring != next.Monitoring {
		cls.LiveSections = append(cls.LiveSections, "monitoring")
	}
	if prev.Probe.Enabled != next.Probe.Enabled ||
		prev.Probe.IntervalMs != next.Probe.IntervalMs ||
		prev.Probe.TimeoutMs != next.Probe.TimeoutMs ||
		prev.Probe.MaxOverlapping != next.Probe.MaxOverlapping ||
		prev.Probe.LossWindowSize != next.Probe.LossWindowSize ||
		!slices.Equal(prev.Probe.Endpoints, next.Probe.Endpoints) {
		cls.LiveSections = append(cls.LiveSections, "probe")
	}
	if prev.Health != next.Health {
		cls.LiveSections = append(cls.LiveSections, "health")
	}
	if prev.Network.StrictBind != next.Network.StrictBind ||
		prev.Network.AllowFallback != next.Network.AllowFallback ||
		prev.Network.AllowBulkOnMetered != next.Network.AllowBulkOnMetered ||
		!slices.Equal(prev.Network.AllowInterfaces, next.Network.AllowInterfaces) ||
		!slices.Equal(prev.Network.DenyInterfaces, next.Network.DenyInterfaces) ||
		!slices.Equal(prev.Network.PriorityOrder, next.Network.PriorityOrder) ||
		!slices.Equal(prev.Network.MeteredInterfaces, next.Network.MeteredInterfaces) {
		cls.LiveSections = append(cls.LiveSections, "network")
	}
	if prev.Logging.Level != next.Logging.Level {
		cls.LiveSections = append(cls.LiveSections, "logging.level")
	}
	if prev.Retention != next.Retention {
		cls.LiveSections = append(cls.LiveSections, "retention")
	}

	if prev.App != next.App {
		cls.RestartRequiredSections = append(cls.RestartRequiredSections, "app")
	}
	if prev.Proxy != next.Proxy {
		cls.RestartRequiredSections = append(cls.RestartRequiredSections, "proxy")
	}
	if prev.Transfer != next.Transfer {
		cls.RestartRequiredSections = append(cls.RestartRequiredSections, "transfer")
	}
	if prev.Receiver != next.Receiver {
		cls.RestartRequiredSections = append(cls.RestartRequiredSections, "receiver")
	}
	if prev.Trust != next.Trust {
		cls.RestartRequiredSections = append(cls.RestartRequiredSections, "trust")
	}
	if prev.Logging.Format != next.Logging.Format || prev.Logging.MaxFileSizeBytes != next.Logging.MaxFileSizeBytes {
		cls.RestartRequiredSections = append(cls.RestartRequiredSections, "logging.sink")
	}
	return cls
}

func cloneStrings(src []string) []string {
	if src == nil {
		return nil
	}
	cp := make([]string, len(src))
	copy(cp, src)
	return cp
}
