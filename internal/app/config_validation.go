package app

import (
	"fmt"
	"math"
	"net"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"

	"netweave.local/netweave/internal/diag"
	"netweave.local/netweave/internal/domain"
)

// Validate checks every section and cross-field invariant without performing network or disk I/O.
func (c Config) Validate() error {
	if err := c.validateAppAndMonitoring(); err != nil {
		return err
	}
	if err := c.validateProbeAndHealth(); err != nil {
		return err
	}
	if err := c.validateNetwork(); err != nil {
		return err
	}
	if err := c.validateProxy(); err != nil {
		return err
	}
	if err := c.validateTransfer(); err != nil {
		return err
	}
	if err := c.validateReceiver(); err != nil {
		return err
	}
	return c.validateLoggingAndRetention()
}

func (c Config) validateAppAndMonitoring() error {
	if strings.TrimSpace(c.App.Name) == "" {
		return invalidCfg("EMPTY_APP_NAME", "app.name must not be empty")
	}
	if c.App.ShutdownTimeoutSeconds < 1 || c.App.ShutdownTimeoutSeconds > 300 {
		return invalidCfg("INVALID_SHUTDOWN_TIMEOUT", "app.shutdown_timeout_seconds must be in 1..300")
	}
	if c.App.DBCheckpointTimeoutSeconds < 1 || c.App.DBCheckpointTimeoutSeconds > 120 {
		return invalidCfg("INVALID_CHECKPOINT_TIMEOUT", "app.db_checkpoint_timeout_seconds must be in 1..120")
	}
	if c.Monitoring.PassiveSampleIntervalMs < 100 || c.Monitoring.PassiveSampleIntervalMs > 60000 {
		return invalidCfg("INVALID_SAMPLE_INTERVAL", "monitoring.passive_sample_interval_ms must be in 100..60000")
	}
	if c.Monitoring.HotPlugPollIntervalMs < c.Monitoring.PassiveSampleIntervalMs || c.Monitoring.HotPlugPollIntervalMs > 300000 {
		return invalidCfg("INVALID_POLL_INTERVAL", "monitoring.hot_plug_poll_interval_ms must be >= passive sample interval and <= 300000")
	}
	return nil
}

func (c Config) validateProbeAndHealth() error {
	if c.Probe.IntervalMs < 200 || c.Probe.IntervalMs > 60000 {
		return invalidCfg("INVALID_PROBE_INTERVAL", "probe.interval_ms must be in 200..60000")
	}
	if c.Probe.TimeoutMs < 100 || c.Probe.TimeoutMs > 30000 {
		return invalidCfg("INVALID_PROBE_TIMEOUT", "probe.timeout_ms must be in 100..30000")
	}
	if c.Probe.MaxOverlapping < 1 || c.Probe.MaxOverlapping > 4 {
		return invalidCfg("INVALID_PROBE_OVERLAP", "probe.max_overlapping must be in 1..4")
	}
	// Ensure a single probe timeout does not exceed the concurrency window allowed by MaxOverlapping.
	if c.Probe.TimeoutMs > c.Probe.IntervalMs*c.Probe.MaxOverlapping {
		return invalidCfg("PROBE_TIMEOUT_EXCEEDS_WINDOW", "probe.timeout_ms exceeds probe.interval_ms * probe.max_overlapping")
	}
	if c.Probe.LossWindowSize < 2 || c.Probe.LossWindowSize > 500 {
		return invalidCfg("INVALID_LOSS_WINDOW", "probe.loss_window_size must be in 2..500")
	}
	if c.Probe.Enabled && len(c.Probe.Endpoints) == 0 {
		return invalidCfg("MISSING_PROBE_ENDPOINTS", "probe.enabled requires at least one endpoint")
	}
	for _, ep := range c.Probe.Endpoints {
		host, portStr, err := net.SplitHostPort(ep)
		if err != nil {
			return invalidCfg("INVALID_PROBE_ENDPOINT", "probe endpoint must be host:port")
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return invalidCfg("INVALID_PROBE_PORT", "probe endpoint port must be in 1..65535")
		}
		_, parseErr := netip.ParseAddr(host)
		domEP := domain.Endpoint{
			Host:        host,
			Port:        uint16(port),
			IsLiteralIP: parseErr == nil,
		}
		if err := domEP.Validate(); err != nil {
			return err
		}
	}

	if c.Health.DegradedThreshold < 0 || c.Health.HealthyThreshold > 100 || c.Health.DegradedThreshold >= c.Health.HealthyThreshold {
		return invalidCfg("INVALID_HEALTH_THRESHOLDS", "health requires 0 <= degraded_threshold < healthy_threshold <= 100")
	}
	if !isFinitePos(c.Health.RTTMaxMs) || !isFinitePos(c.Health.JitterMaxMs) {
		return invalidCfg("INVALID_HEALTH_CEILING", "health RTT/jitter ceilings must be finite and > 0")
	}
	if math.IsNaN(c.Health.LossMaxPct) || math.IsInf(c.Health.LossMaxPct, 0) || c.Health.LossMaxPct <= 0 || c.Health.LossMaxPct > 100 {
		return invalidCfg("INVALID_LOSS_CEILING", "health.loss_max_pct must be finite and in (0, 100]")
	}
	if c.Health.StaleAfterSeconds < 1 || c.Health.StaleAfterSeconds > 300 {
		return invalidCfg("INVALID_STALE_SECONDS", "health.stale_after_seconds must be in 1..300")
	}
	return nil
}

func (c Config) validateNetwork() error {
	if c.Network.StrictBind && c.Network.AllowFallback {
		return domain.NewError(domain.ErrPolicyRejected, "STRICT_BIND_FALLBACK", "network.strict_bind=true forbids network.allow_fallback=true", nil)
	}
	allowSet := make(map[string]struct{}, len(c.Network.AllowInterfaces))
	for _, id := range c.Network.AllowInterfaces {
		if err := domain.InterfaceID(id).Validate(); err != nil {
			return err
		}
		allowSet[id] = struct{}{}
	}
	for _, id := range c.Network.DenyInterfaces {
		if err := domain.InterfaceID(id).Validate(); err != nil {
			return err
		}
		if _, conflict := allowSet[id]; conflict {
			return invalidCfg("ALLOW_DENY_CONFLICT", "interface cannot appear in both allow_interfaces and deny_interfaces")
		}
	}
	for _, id := range c.Network.PriorityOrder {
		if err := domain.InterfaceID(id).Validate(); err != nil {
			return err
		}
	}
	for _, id := range c.Network.MeteredInterfaces {
		if err := domain.InterfaceID(id).Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) validateProxy() error {
	// PR-06: strict loopback-only MVP. Reject 0.0.0.0, ::, hostnames, or LAN IPs.
	addr, err := netip.ParseAddr(strings.TrimSpace(c.Proxy.BindHost))
	if err != nil || !addr.IsLoopback() {
		return invalidCfg("NON_LOOPBACK_PROXY", "proxy.bind_host must be a loopback IP literal (127.0.0.1 or ::1)")
	}
	ports := []uint16{c.Proxy.InteractivePort, c.Proxy.BalancedPort, c.Proxy.BulkPort}
	seen := make(map[uint16]struct{}, 3)
	for _, p := range ports {
		if p < 1024 {
			return invalidCfg("INVALID_PROXY_PORT", "proxy ports must be in 1024..65535")
		}
		if _, dup := seen[p]; dup {
			return invalidCfg("DUPLICATE_PROXY_PORT", "proxy listener ports must be unique")
		}
		seen[p] = struct{}{}
	}
	if c.Proxy.MaxSessions < 1 || c.Proxy.MaxSessions > 1024 {
		return invalidCfg("INVALID_MAX_SESSIONS", "proxy.max_sessions must be in 1..1024")
	}
	if c.Proxy.InteractiveHeadroomPct < 0 || c.Proxy.InteractiveHeadroomPct > 80 {
		return invalidCfg("INVALID_HEADROOM", "proxy.interactive_headroom_pct must be in 0..80")
	}
	if c.Proxy.HandshakeTimeoutMs < 500 || c.Proxy.HandshakeTimeoutMs > 60000 {
		return invalidCfg("INVALID_HANDSHAKE_TIMEOUT", "proxy.handshake_timeout_ms must be in 500..60000")
	}
	if c.Proxy.ConnectTimeoutMs < 500 || c.Proxy.ConnectTimeoutMs > 60000 {
		return invalidCfg("INVALID_CONNECT_TIMEOUT", "proxy.connect_timeout_ms must be in 500..60000")
	}
	if c.Proxy.IdleTimeoutSeconds < 5 || c.Proxy.IdleTimeoutSeconds > 3600 {
		return invalidCfg("INVALID_IDLE_TIMEOUT", "proxy.idle_timeout_seconds must be in 5..3600")
	}
	if c.Proxy.RelayBufferBytes < 4096 || c.Proxy.RelayBufferBytes > (1<<20) {
		return invalidCfg("INVALID_RELAY_BUFFER", "proxy.relay_buffer_bytes must be in 4096..1048576")
	}
	return nil
}

func (c Config) validateTransfer() error {
	if c.Transfer.MaxConcurrentTransfers < 1 || c.Transfer.MaxConcurrentTransfers > 32 {
		return invalidCfg("INVALID_MAX_TRANSFERS", "transfer.max_concurrent_transfers must be in 1..32")
	}
	if c.Transfer.MaxWorkersPerPath < 1 || c.Transfer.MaxWorkersPerPath > 8 {
		return invalidCfg("INVALID_WORKERS_PER_PATH", "transfer.max_workers_per_path must be in 1..8")
	}
	if c.Transfer.MaxTotalWorkers < c.Transfer.MaxWorkersPerPath || c.Transfer.MaxTotalWorkers > 64 {
		return invalidCfg("INVALID_TOTAL_WORKERS", "transfer.max_total_workers must be >= max_workers_per_path and <= 64")
	}
	if c.Transfer.PendingLeaseTTLSeconds < 1 || c.Transfer.PendingLeaseTTLSeconds > 300 {
		return invalidCfg("INVALID_LEASE_TTL", "transfer.pending_lease_ttl_seconds must be in 1..300")
	}
	if c.Transfer.MaxRetries < 0 || c.Transfer.MaxRetries > 10 {
		return invalidCfg("INVALID_MAX_RETRIES", "transfer.max_retries must be in 0..10")
	}
	if c.Transfer.RetryBaseBackoffMs < 50 || c.Transfer.RetryBaseBackoffMs > 60000 {
		return invalidCfg("INVALID_RETRY_BACKOFF", "transfer.retry_base_backoff_ms must be in 50..60000")
	}
	if c.Transfer.SegmentSizeBytes < minSegmentSizeBytes || c.Transfer.SegmentSizeBytes > maxSegmentSizeBytes {
		return invalidCfg("INVALID_SEGMENT_SIZE", "transfer.segment_size_bytes must be in 65536..4194304")
	}
	if c.Transfer.MaxFileSizeBytes < 1 || c.Transfer.MaxFileSizeBytes > maxFileSizeBytes {
		return invalidCfg("INVALID_MAX_FILE_SIZE", "transfer.max_file_size_bytes must be in 1..17179869184")
	}
	if c.Transfer.MaxSegmentCount < 1 || c.Transfer.MaxSegmentCount > maxSegmentCount {
		return invalidCfg("INVALID_MAX_SEG_COUNT", "transfer.max_segment_count must be in 1..65536")
	}
	if c.Transfer.MaxFrameMetaBytes < 1024 || c.Transfer.MaxFrameMetaBytes > maxFrameMetaBytes {
		return invalidCfg("INVALID_META_FRAME_CAP", "transfer.max_frame_meta_bytes must be in 1024..65536")
	}
	if int64(c.Transfer.MaxFramePayloadBytes) < c.Transfer.SegmentSizeBytes || c.Transfer.MaxFramePayloadBytes > maxFramePayloadBytes {
		return invalidCfg("INVALID_PAYLOAD_FRAME_CAP", "transfer.max_frame_payload_bytes must be >= segment_size_bytes and <= 4194304")
	}
	if c.Transfer.SegmentDeadlineSeconds < 5 || c.Transfer.SegmentDeadlineSeconds > 600 {
		return invalidCfg("INVALID_SEGMENT_DEADLINE", "transfer.segment_deadline_seconds must be in 5..600")
	}
	switch c.Transfer.SyncMode {
	case "full", "normal":
	default:
		return invalidCfg("INVALID_SYNC_MODE", "transfer.sync_mode must be full or normal")
	}
	return nil
}

func (c Config) validateReceiver() error {
	switch c.Receiver.CollisionPolicy {
	case "fail", "rename", "overwrite":
	default:
		return invalidCfg("INVALID_COLLISION_POLICY", "receiver.collision_policy must be fail, rename, or overwrite")
	}
	if sub := c.Receiver.StagingSubdir; sub == "" || sub == "." || sub == ".." || strings.ContainsAny(sub, `/\`) {
		return invalidCfg("INVALID_STAGING_SUBDIR", "receiver.staging_subdir must be a single relative directory name")
	}
	if root := strings.TrimSpace(c.Receiver.StorageRoot); root != "" {
		clean := filepath.Clean(root)
		if clean == filepath.Dir(clean) {
			return invalidCfg("ROOT_STORAGE_FORBIDDEN", "receiver.storage_root must not be a filesystem root")
		}
	}
	if c.Receiver.MaxTransferBytes <= 0 || c.Receiver.MaxTotalQuotaBytes <= 0 {
		return invalidCfg("INVALID_STORAGE_QUOTA", "receiver storage quotas must be > 0")
	}
	if c.Receiver.MaxTransferBytes > c.Receiver.MaxTotalQuotaBytes {
		return invalidCfg("QUOTA_CONFLICT", "receiver.max_transfer_bytes must be <= receiver.max_total_quota_bytes")
	}
	return nil
}

func (c Config) validateLoggingAndRetention() error {
	if _, err := diag.ParseLevel(c.Logging.Level); err != nil {
		return err
	}
	switch c.Logging.Format {
	case "json", "text":
	default:
		return invalidCfg("INVALID_LOG_FORMAT", "logging.format must be json or text")
	}
	if c.Logging.MaxFileSizeBytes < (1<<10) || c.Logging.MaxFileSizeBytes > (512<<20) {
		return invalidCfg("INVALID_LOG_SIZE", "logging.max_file_size_bytes must be in 1024..536870912")
	}
	if c.Retention.Metric10sHours < 1 || c.Retention.Metric60sDays < 1 || c.Retention.Metric300sDays < 1 ||
		c.Retention.TerminalTransferDays < 1 || c.Retention.MaxDiagEvents < 1 || c.Retention.DecisionRingSize < 1 ||
		c.Retention.WALCheckpointIntervalSeconds < 5 {
		return invalidCfg("INVALID_RETENTION", fmt.Sprintf("retention caps must be positive (wal_checkpoint_interval_seconds >= 5)"))
	}
	return nil
}

func isFinitePos(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

func invalidCfg(code, msg string) error {
	return domain.NewError(domain.ErrInvalidConfig, code, msg, nil)
}
