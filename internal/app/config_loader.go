package app

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"

	"netweave.local/netweave/internal/domain"
)

// MaxConfigFileBytes caps JSON configuration file size to prevent oversized input allocation.
// Design note: frozen docs do not mandate a custom format (e.g. TOML/YAML), so standard-library
// JSON with strict DisallowUnknownFields decoding is used to keep dependencies minimal.
const MaxConfigFileBytes int64 = 256 << 10 // 256 KiB

// LoadOptions supplies all layers of the frozen MC-05 precedence order:
// DefaultConfig() -> ConfigFilePath (JSON) -> PersistedPrefs (future SQLite) -> Env -> CLIOverrides.
type LoadOptions struct {
	ConfigFilePath string
	PersistedPrefs *ConfigPatch
	Env            map[string]string
	CLIOverrides   *ConfigPatch
}

// EnvMapFromOS converts os.Environ() into a map for explicit passing into LoadConfig.
func EnvMapFromOS() map[string]string {
	raw := os.Environ()
	env := make(map[string]string, len(raw))
	for _, entry := range raw {
		if k, v, ok := strings.Cut(entry, "="); ok {
			env[k] = v
		}
	}
	return env
}

// LoadConfig resolves, merges, and validates configuration according to MC-05 precedence.
// It never performs networking operations or accesses SQLite.
func LoadConfig(opts LoadOptions) (Config, error) {
	cfg := DefaultConfig()

	if strings.TrimSpace(opts.ConfigFilePath) != "" {
		filePatch, err := ReadConfigPatchFile(opts.ConfigFilePath)
		if err != nil {
			return Config{}, err
		}
		ApplyPatch(&cfg, &filePatch)
	}

	if opts.PersistedPrefs != nil {
		ApplyPatch(&cfg, opts.PersistedPrefs)
	}

	if len(opts.Env) > 0 {
		envPatch, err := ParseEnvPatch(opts.Env)
		if err != nil {
			return Config{}, err
		}
		ApplyPatch(&cfg, &envPatch)
	}

	if opts.CLIOverrides != nil {
		ApplyPatch(&cfg, opts.CLIOverrides)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// ReadConfigPatchFile reads and strictly decodes a bounded JSON ConfigPatch file.
func ReadConfigPatchFile(path string) (ConfigPatch, error) {
	f, err := os.Open(path)
	if err != nil {
		return ConfigPatch{}, domain.NewError(domain.ErrInvalidConfig, "CONFIG_FILE_OPEN", "failed to open config file", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return ConfigPatch{}, domain.NewError(domain.ErrInvalidConfig, "CONFIG_FILE_STAT", "failed to inspect config file", err)
	}
	if info.IsDir() {
		return ConfigPatch{}, domain.NewError(domain.ErrInvalidConfig, "CONFIG_IS_DIR", "config path must be a file, not a directory", nil)
	}
	if info.Size() > MaxConfigFileBytes {
		return ConfigPatch{}, domain.NewError(domain.ErrInvalidConfig, "CONFIG_TOO_LARGE", "config file exceeds 256 KiB limit", nil)
	}

	data, err := io.ReadAll(io.LimitReader(f, MaxConfigFileBytes+1))
	if err != nil {
		return ConfigPatch{}, domain.NewError(domain.ErrInvalidConfig, "CONFIG_FILE_READ", "failed to read config file", err)
	}
	if int64(len(data)) > MaxConfigFileBytes {
		return ConfigPatch{}, domain.NewError(domain.ErrInvalidConfig, "CONFIG_TOO_LARGE", "config file exceeds 256 KiB limit", nil)
	}
	return DecodeConfigPatchJSON(data)
}

// DecodeConfigPatchJSON strictly parses JSON into a ConfigPatch, rejecting unknown fields
// and trailing tokens.
func DecodeConfigPatchJSON(data []byte) (ConfigPatch, error) {
	var patch ConfigPatch
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&patch); err != nil {
		return ConfigPatch{}, domain.NewError(domain.ErrInvalidConfig, "CONFIG_MALFORMED_JSON", "invalid config JSON payload", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return ConfigPatch{}, domain.NewError(domain.ErrInvalidConfig, "CONFIG_TRAILING_DATA", "config JSON must contain a single object", nil)
	}
	return patch, nil
}

// ParseEnvPatch maps supported NETWEAVE_* environment variables into a ConfigPatch.
// Absent keys remain nil; present empty/zero/false values become explicit overrides.
func ParseEnvPatch(env map[string]string) (ConfigPatch, error) {
	var p ConfigPatch
	var err error

	if v, ok := env["NETWEAVE_LOG_LEVEL"]; ok {
		ensureLogging(&p)
		s := strings.TrimSpace(v)
		p.Logging.Level = &s
	}
	if v, ok := env["NETWEAVE_LOG_FORMAT"]; ok {
		ensureLogging(&p)
		s := strings.TrimSpace(v)
		p.Logging.Format = &s
	}
	if v, ok := env["NETWEAVE_ENV"]; ok {
		ensureApp(&p)
		s := strings.TrimSpace(v)
		p.App.Environment = &s
	}
	if v, ok := env["NETWEAVE_PROXY_ENABLED"]; ok {
		b, parseErr := parseStrictBool(v, "NETWEAVE_PROXY_ENABLED")
		if parseErr != nil {
			return ConfigPatch{}, parseErr
		}
		ensureProxy(&p)
		p.Proxy.Enabled = &b
	}
	if v, ok := env["NETWEAVE_PROXY_BIND_HOST"]; ok {
		ensureProxy(&p)
		s := strings.TrimSpace(v)
		p.Proxy.BindHost = &s
	}
	if v, ok := env["NETWEAVE_PROXY_MAX_SESSIONS"]; ok {
		n, parseErr := parseStrictInt(v, "NETWEAVE_PROXY_MAX_SESSIONS")
		if parseErr != nil {
			return ConfigPatch{}, parseErr
		}
		ensureProxy(&p)
		p.Proxy.MaxSessions = &n
	}
	if v, ok := env["NETWEAVE_STRICT_BIND"]; ok {
		b, parseErr := parseStrictBool(v, "NETWEAVE_STRICT_BIND")
		if parseErr != nil {
			return ConfigPatch{}, parseErr
		}
		ensureNetwork(&p)
		p.Network.StrictBind = &b
	}
	if v, ok := env["NETWEAVE_ALLOW_BULK_ON_METERED"]; ok {
		b, parseErr := parseStrictBool(v, "NETWEAVE_ALLOW_BULK_ON_METERED")
		if parseErr != nil {
			return ConfigPatch{}, parseErr
		}
		ensureNetwork(&p)
		p.Network.AllowBulkOnMetered = &b
	}
	if v, ok := env["NETWEAVE_RECEIVER_STORAGE_ROOT"]; ok {
		ensureReceiver(&p)
		s := strings.TrimSpace(v)
		p.Receiver.StorageRoot = &s
	}
	if v, ok := env["NETWEAVE_RECEIVER_COLLISION_POLICY"]; ok {
		ensureReceiver(&p)
		s := strings.TrimSpace(v)
		p.Receiver.CollisionPolicy = &s
	}
	if v, ok := env["NETWEAVE_TRANSFER_MAX_CONCURRENT"]; ok {
		n, parseErr := parseStrictInt(v, "NETWEAVE_TRANSFER_MAX_CONCURRENT")
		if parseErr != nil {
			return ConfigPatch{}, parseErr
		}
		ensureTransfer(&p)
		p.Transfer.MaxConcurrentTransfers = &n
	}
	return p, err
}

// ApplyPatch overlays every non-nil field in p onto cfg, deep-copying slices.
func ApplyPatch(cfg *Config, p *ConfigPatch) {
	if cfg == nil || p == nil {
		return
	}
	if a := p.App; a != nil {
		setStr(&cfg.App.Name, a.Name)
		setStr(&cfg.App.Environment, a.Environment)
		setInt(&cfg.App.ShutdownTimeoutSeconds, a.ShutdownTimeoutSeconds)
		setInt(&cfg.App.DBCheckpointTimeoutSeconds, a.DBCheckpointTimeoutSeconds)
	}
	if m := p.Monitoring; m != nil {
		setInt(&cfg.Monitoring.PassiveSampleIntervalMs, m.PassiveSampleIntervalMs)
		setInt(&cfg.Monitoring.HotPlugPollIntervalMs, m.HotPlugPollIntervalMs)
	}
	if pr := p.Probe; pr != nil {
		setBool(&cfg.Probe.Enabled, pr.Enabled)
		setSlice(&cfg.Probe.Endpoints, pr.Endpoints)
		setInt(&cfg.Probe.IntervalMs, pr.IntervalMs)
		setInt(&cfg.Probe.TimeoutMs, pr.TimeoutMs)
		setInt(&cfg.Probe.MaxOverlapping, pr.MaxOverlapping)
		setInt(&cfg.Probe.LossWindowSize, pr.LossWindowSize)
	}
	if h := p.Health; h != nil {
		setInt(&cfg.Health.HealthyThreshold, h.HealthyThreshold)
		setInt(&cfg.Health.DegradedThreshold, h.DegradedThreshold)
		setF64(&cfg.Health.RTTMaxMs, h.RTTMaxMs)
		setF64(&cfg.Health.JitterMaxMs, h.JitterMaxMs)
		setF64(&cfg.Health.LossMaxPct, h.LossMaxPct)
		setInt(&cfg.Health.StaleAfterSeconds, h.StaleAfterSeconds)
	}
	if n := p.Network; n != nil {
		setSlice(&cfg.Network.AllowInterfaces, n.AllowInterfaces)
		setSlice(&cfg.Network.DenyInterfaces, n.DenyInterfaces)
		setSlice(&cfg.Network.PriorityOrder, n.PriorityOrder)
		setBool(&cfg.Network.StrictBind, n.StrictBind)
		setBool(&cfg.Network.AllowFallback, n.AllowFallback)
		setSlice(&cfg.Network.MeteredInterfaces, n.MeteredInterfaces)
		setBool(&cfg.Network.AllowBulkOnMetered, n.AllowBulkOnMetered)
	}
	if px := p.Proxy; px != nil {
		setBool(&cfg.Proxy.Enabled, px.Enabled)
		setStr(&cfg.Proxy.BindHost, px.BindHost)
		setU16(&cfg.Proxy.InteractivePort, px.InteractivePort)
		setU16(&cfg.Proxy.BalancedPort, px.BalancedPort)
		setU16(&cfg.Proxy.BulkPort, px.BulkPort)
		setInt(&cfg.Proxy.MaxSessions, px.MaxSessions)
		setInt(&cfg.Proxy.InteractiveHeadroomPct, px.InteractiveHeadroomPct)
		setInt(&cfg.Proxy.HandshakeTimeoutMs, px.HandshakeTimeoutMs)
		setInt(&cfg.Proxy.ConnectTimeoutMs, px.ConnectTimeoutMs)
		setInt(&cfg.Proxy.IdleTimeoutSeconds, px.IdleTimeoutSeconds)
		setInt(&cfg.Proxy.RelayBufferBytes, px.RelayBufferBytes)
	}
	if tr := p.Transfer; tr != nil {
		setInt(&cfg.Transfer.MaxConcurrentTransfers, tr.MaxConcurrentTransfers)
		setInt(&cfg.Transfer.MaxWorkersPerPath, tr.MaxWorkersPerPath)
		setInt(&cfg.Transfer.MaxTotalWorkers, tr.MaxTotalWorkers)
		setInt(&cfg.Transfer.PendingLeaseTTLSeconds, tr.PendingLeaseTTLSeconds)
		setInt(&cfg.Transfer.MaxRetries, tr.MaxRetries)
		setInt(&cfg.Transfer.RetryBaseBackoffMs, tr.RetryBaseBackoffMs)
		setI64(&cfg.Transfer.SegmentSizeBytes, tr.SegmentSizeBytes)
		setI64(&cfg.Transfer.MaxFileSizeBytes, tr.MaxFileSizeBytes)
		setInt(&cfg.Transfer.MaxSegmentCount, tr.MaxSegmentCount)
		setInt(&cfg.Transfer.MaxFrameMetaBytes, tr.MaxFrameMetaBytes)
		setInt(&cfg.Transfer.MaxFramePayloadBytes, tr.MaxFramePayloadBytes)
		setInt(&cfg.Transfer.SegmentDeadlineSeconds, tr.SegmentDeadlineSeconds)
		setStr(&cfg.Transfer.SyncMode, tr.SyncMode)
	}
	if rx := p.Receiver; rx != nil {
		setStr(&cfg.Receiver.StorageRoot, rx.StorageRoot)
		setStr(&cfg.Receiver.StagingSubdir, rx.StagingSubdir)
		setStr(&cfg.Receiver.CollisionPolicy, rx.CollisionPolicy)
		setI64(&cfg.Receiver.MaxTransferBytes, rx.MaxTransferBytes)
		setI64(&cfg.Receiver.MaxTotalQuotaBytes, rx.MaxTotalQuotaBytes)
	}
	if t := p.Trust; t != nil {
		setStr(&cfg.Trust.CertPath, t.CertPath)
		setStr(&cfg.Trust.KeyPath, t.KeyPath)
		setStr(&cfg.Trust.PeerTrustRef, t.PeerTrustRef)
	}
	if l := p.Logging; l != nil {
		setStr(&cfg.Logging.Level, l.Level)
		setStr(&cfg.Logging.Format, l.Format)
		setI64(&cfg.Logging.MaxFileSizeBytes, l.MaxFileSizeBytes)
	}
	if r := p.Retention; r != nil {
		setInt(&cfg.Retention.Metric10sHours, r.Metric10sHours)
		setInt(&cfg.Retention.Metric60sDays, r.Metric60sDays)
		setInt(&cfg.Retention.Metric300sDays, r.Metric300sDays)
		setInt(&cfg.Retention.TerminalTransferDays, r.TerminalTransferDays)
		setInt(&cfg.Retention.MaxDiagEvents, r.MaxDiagEvents)
		setInt(&cfg.Retention.DecisionRingSize, r.DecisionRingSize)
		setInt(&cfg.Retention.WALCheckpointIntervalSeconds, r.WALCheckpointIntervalSeconds)
	}
}

func parseStrictBool(raw, key string) (bool, error) {
	b, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, invalidCfg("INVALID_ENV_BOOL", "invalid boolean for "+key)
	}
	return b, nil
}

func parseStrictInt(raw, key string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, invalidCfg("INVALID_ENV_INT", "invalid integer for "+key)
	}
	return n, nil
}

func ensureApp(p *ConfigPatch) {
	if p.App == nil {
		p.App = &AppConfigPatch{}
	}
}
func ensureLogging(p *ConfigPatch) {
	if p.Logging == nil {
		p.Logging = &LoggingConfigPatch{}
	}
}
func ensureProxy(p *ConfigPatch) {
	if p.Proxy == nil {
		p.Proxy = &ProxyConfigPatch{}
	}
}
func ensureNetwork(p *ConfigPatch) {
	if p.Network == nil {
		p.Network = &NetworkConfigPatch{}
	}
}
func ensureReceiver(p *ConfigPatch) {
	if p.Receiver == nil {
		p.Receiver = &ReceiverConfigPatch{}
	}
}
func ensureTransfer(p *ConfigPatch) {
	if p.Transfer == nil {
		p.Transfer = &TransferConfigPatch{}
	}
}

func setStr(dst *string, src *string) {
	if src != nil {
		*dst = *src
	}
}
func setInt(dst *int, src *int) {
	if src != nil {
		*dst = *src
	}
}
func setI64(dst *int64, src *int64) {
	if src != nil {
		*dst = *src
	}
}
func setU16(dst *uint16, src *uint16) {
	if src != nil {
		*dst = *src
	}
}
func setF64(dst *float64, src *float64) {
	if src != nil {
		*dst = *src
	}
}
func setBool(dst *bool, src *bool) {
	if src != nil {
		*dst = *src
	}
}
func setSlice(dst *[]string, src *[]string) {
	if src != nil {
		*dst = cloneStrings(*src)
	}
}
