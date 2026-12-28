package app

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

func pBool(v bool) *bool          { return &v }
func pInt(v int) *int             { return &v }
func pStr(v string) *string       { return &v }
func pU16(v uint16) *uint16       { return &v }
func pI64(v int64) *int64         { return &v }
func pF64(v float64) *float64     { return &v }
func pSlice(v []string) *[]string { return &v }

func TestDefaultConfigValidAndSafe(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig().Validate() failed: %v", err)
	}
	if cfg.ShutdownTimeout() != 10*time.Second || cfg.ProbeInterval() != time.Second || cfg.ProbeTimeout() != 1500*time.Millisecond {
		t.Error("duration helper mismatch")
	}
	sum := cfg.SafeSummary()
	if sum["proxy_bind_host"] != "127.0.0.1" || sum["trust_key_configured"] != false {
		t.Errorf("unexpected SafeSummary: %+v", sum)
	}
	// Mutating Clone must not affect original slices.
	cfg.Probe.Endpoints = []string{"198.51.100.1:443"}
	cp := cfg.Clone()
	cp.Probe.Endpoints[0] = "203.0.113.1:443"
	if cfg.Probe.Endpoints[0] != "198.51.100.1:443" {
		t.Fatal("Clone did not isolate slice backing array")
	}
}

func TestConfigPrecedenceAndExplicitOverrides(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	raw := `{
		"logging": {"level": "debug"},
		"proxy": {"max_sessions": 64, "enabled": true},
		"network": {"allow_bulk_on_metered": true}
	}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	// Persisted preferences layer (typed boundary for future SQLite).
	prefs := &ConfigPatch{
		Logging: &LoggingConfigPatch{Level: pStr("warn")},
		Proxy:   &ProxyConfigPatch{MaxSessions: pInt(96)},
	}
	// Env overrides persisted prefs, including explicit false overriding true!
	env := map[string]string{
		"NETWEAVE_LOG_LEVEL":             "error",
		"NETWEAVE_PROXY_ENABLED":         "false",
		"NETWEAVE_ALLOW_BULK_ON_METERED": "false",
	}
	// CLI overrides env.
	cli := &ConfigPatch{
		Logging: &LoggingConfigPatch{Level: pStr("info")},
	}

	cfg, err := LoadConfig(LoadOptions{
		ConfigFilePath: cfgPath,
		PersistedPrefs: prefs,
		Env:            env,
		CLIOverrides:   cli,
	})
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if cfg.Logging.Level != "info" {
		t.Errorf("log level = %q, want info (CLI wins)", cfg.Logging.Level)
	}
	if cfg.Proxy.MaxSessions != 96 {
		t.Errorf("proxy max_sessions = %d, want 96 (prefs override file)", cfg.Proxy.MaxSessions)
	}
	if cfg.Proxy.Enabled {
		t.Error("explicit env false must override file true for proxy.enabled")
	}
	if cfg.Network.AllowBulkOnMetered {
		t.Error("explicit env false must override file true for allow_bulk_on_metered")
	}
}

func TestConfigFileErrors(t *testing.T) {
	tmp := t.TempDir()

	// Missing file.
	if _, err := ReadConfigPatchFile(filepath.Join(tmp, "missing.json")); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("missing file should fail, got %v", err)
	}
	// Directory path.
	if _, err := ReadConfigPatchFile(tmp); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("directory path should fail, got %v", err)
	}
	// Oversized file (> 256 KiB).
	big := filepath.Join(tmp, "big.json")
	if err := os.WriteFile(big, []byte(strings.Repeat(" ", int(MaxConfigFileBytes)+10)), 0o600); err != nil {
		t.Fatalf("write big file: %v", err)
	}
	if _, err := ReadConfigPatchFile(big); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("oversized file should fail, got %v", err)
	}
	// Unknown field rejected by strict decoder.
	if _, err := DecodeConfigPatchJSON([]byte(`{"unknown_section": {}}`)); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("unknown JSON field should fail, got %v", err)
	}
	// Malformed JSON.
	if _, err := DecodeConfigPatchJSON([]byte(`{bad`)); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("malformed JSON should fail, got %v", err)
	}
	// Trailing JSON token.
	if _, err := DecodeConfigPatchJSON([]byte(`{} {}`)); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("trailing JSON should fail, got %v", err)
	}
}

func TestEnvParsing(t *testing.T) {
	env := map[string]string{
		"NETWEAVE_ENV":                       "testing",
		"NETWEAVE_LOG_FORMAT":                "text",
		"NETWEAVE_PROXY_BIND_HOST":           "::1",
		"NETWEAVE_PROXY_MAX_SESSIONS":        "32",
		"NETWEAVE_STRICT_BIND":               "true",
		"NETWEAVE_RECEIVER_STORAGE_ROOT":     filepath.Join(t.TempDir(), "recv"),
		"NETWEAVE_RECEIVER_COLLISION_POLICY": "rename",
		"NETWEAVE_TRANSFER_MAX_CONCURRENT":   "2",
	}
	p, err := ParseEnvPatch(env)
	if err != nil {
		t.Fatalf("ParseEnvPatch failed: %v", err)
	}
	cfg := DefaultConfig()
	ApplyPatch(&cfg, &p)
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid env patch failed validation: %v", err)
	}

	if _, err := ParseEnvPatch(map[string]string{"NETWEAVE_PROXY_ENABLED": "maybe"}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("invalid bool env should fail")
	}
	if _, err := ParseEnvPatch(map[string]string{"NETWEAVE_PROXY_MAX_SESSIONS": "abc"}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("invalid int env should fail")
	}
	if m := EnvMapFromOS(); m == nil {
		t.Error("EnvMapFromOS returned nil")
	}
}

func TestConfigValidationRules(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Config)
		wantCat domain.ErrorCategory
	}{
		{"empty app name", func(c *Config) { c.App.Name = " " }, domain.ErrInvalidConfig},
		{"bad shutdown timeout", func(c *Config) { c.App.ShutdownTimeoutSeconds = 0 }, domain.ErrInvalidConfig},
		{"bad checkpoint timeout", func(c *Config) { c.App.DBCheckpointTimeoutSeconds = 999 }, domain.ErrInvalidConfig},
		{"bad passive sample interval", func(c *Config) { c.Monitoring.PassiveSampleIntervalMs = 50 }, domain.ErrInvalidConfig},
		{"poll < sample interval", func(c *Config) { c.Monitoring.HotPlugPollIntervalMs = 500 }, domain.ErrInvalidConfig},
		{"probe enabled without endpoints", func(c *Config) { c.Probe.Enabled = true; c.Probe.Endpoints = nil }, domain.ErrInvalidConfig},
		{"probe bad endpoint", func(c *Config) { c.Probe.Endpoints = []string{"not-host-port"} }, domain.ErrInvalidConfig},
		{"probe bad port", func(c *Config) { c.Probe.Endpoints = []string{"198.51.100.1:99999"} }, domain.ErrInvalidConfig},
		{"probe timeout > overlap window", func(c *Config) { c.Probe.IntervalMs = 500; c.Probe.MaxOverlapping = 1; c.Probe.TimeoutMs = 1500 }, domain.ErrInvalidConfig},
		{"probe bad loss window", func(c *Config) { c.Probe.LossWindowSize = 1 }, domain.ErrInvalidConfig},
		{"health degraded >= healthy", func(c *Config) { c.Health.DegradedThreshold = 70; c.Health.HealthyThreshold = 65 }, domain.ErrInvalidConfig},
		{"health NaN RTT", func(c *Config) { c.Health.RTTMaxMs = math.NaN() }, domain.ErrInvalidConfig},
		{"health loss > 100", func(c *Config) { c.Health.LossMaxPct = 101 }, domain.ErrInvalidConfig},
		{"health bad stale seconds", func(c *Config) { c.Health.StaleAfterSeconds = 0 }, domain.ErrInvalidConfig},
		{"strictBind + allowFallback", func(c *Config) { c.Network.StrictBind = true; c.Network.AllowFallback = true }, domain.ErrPolicyRejected},
		{"allow/deny conflict", func(c *Config) { c.Network.AllowInterfaces = []string{"i1"}; c.Network.DenyInterfaces = []string{"i1"} }, domain.ErrInvalidConfig},
		{"non-loopback proxy 0.0.0.0 (PR-06)", func(c *Config) { c.Proxy.BindHost = "0.0.0.0" }, domain.ErrInvalidConfig},
		{"non-loopback proxy LAN IP (PR-06)", func(c *Config) { c.Proxy.BindHost = "198.51.100.1" }, domain.ErrInvalidConfig},
		{"duplicate proxy ports", func(c *Config) { c.Proxy.BalancedPort = c.Proxy.InteractivePort }, domain.ErrInvalidConfig},
		{"privileged proxy port", func(c *Config) { c.Proxy.InteractivePort = 80 }, domain.ErrInvalidConfig},
		{"bad proxy max sessions", func(c *Config) { c.Proxy.MaxSessions = 0 }, domain.ErrInvalidConfig},
		{"bad proxy headroom", func(c *Config) { c.Proxy.InteractiveHeadroomPct = 95 }, domain.ErrInvalidConfig},
		{"bad proxy relay buffer", func(c *Config) { c.Proxy.RelayBufferBytes = 512 }, domain.ErrInvalidConfig},
		{"workers total < per path", func(c *Config) { c.Transfer.MaxWorkersPerPath = 4; c.Transfer.MaxTotalWorkers = 2 }, domain.ErrInvalidConfig},
		{"bad segment size", func(c *Config) { c.Transfer.SegmentSizeBytes = 1024 }, domain.ErrInvalidConfig},
		{"file size > 16 GiB", func(c *Config) { c.Transfer.MaxFileSizeBytes = maxFileSizeBytes + 1 }, domain.ErrInvalidConfig},
		{"seg count > 65536", func(c *Config) { c.Transfer.MaxSegmentCount = maxSegmentCount + 1 }, domain.ErrInvalidConfig},
		{"meta frame > 64 KiB", func(c *Config) { c.Transfer.MaxFrameMetaBytes = maxFrameMetaBytes + 1 }, domain.ErrInvalidConfig},
		{"payload frame < seg size", func(c *Config) { c.Transfer.SegmentSizeBytes = 2 << 20; c.Transfer.MaxFramePayloadBytes = 1 << 20 }, domain.ErrInvalidConfig},
		{"bad sync mode", func(c *Config) { c.Transfer.SyncMode = "off" }, domain.ErrInvalidConfig},
		{"bad collision policy", func(c *Config) { c.Receiver.CollisionPolicy = "merge" }, domain.ErrInvalidConfig},
		{"staging subdir traversal", func(c *Config) { c.Receiver.StagingSubdir = "../evil" }, domain.ErrInvalidConfig},
		{"storage root is fs root", func(c *Config) { c.Receiver.StorageRoot = string(filepath.Separator) }, domain.ErrInvalidConfig},
		{"quota per-tx > total", func(c *Config) { c.Receiver.MaxTransferBytes = 100; c.Receiver.MaxTotalQuotaBytes = 50 }, domain.ErrInvalidConfig},
		{"bad log level", func(c *Config) { c.Logging.Level = "verbose" }, domain.ErrInvalidConfig},
		{"bad log format", func(c *Config) { c.Logging.Format = "xml" }, domain.ErrInvalidConfig},
		{"bad log file size", func(c *Config) { c.Logging.MaxFileSizeBytes = 10 }, domain.ErrInvalidConfig},
		{"bad retention", func(c *Config) { c.Retention.WALCheckpointIntervalSeconds = 1 }, domain.ErrInvalidConfig},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tc.mutate(&cfg)
			err := cfg.Validate()
			if !errors.Is(err, tc.wantCat) {
				t.Fatalf("got err=%v, want category %s", err, tc.wantCat)
			}
		})
	}
}

func TestConfigManagerRollbackClassificationAndConcurrency(t *testing.T) {
	bad := DefaultConfig()
	bad.Proxy.BindHost = "0.0.0.0"
	if _, err := NewConfigManager(bad); err == nil {
		t.Fatal("NewConfigManager accepted invalid config")
	}

	cm, err := NewConfigManager(DefaultConfig())
	if err != nil {
		t.Fatalf("NewConfigManager failed: %v", err)
	}
	if cm.Current().Revision != 1 {
		t.Fatalf("initial revision = %d, want 1", cm.Current().Revision)
	}

	// Mutating snapshot copy must not affect ConfigManager.
	snap := cm.Current()
	snap.Config.App.Name = "hacked"
	if cm.Current().Config.App.Name != "netweave" {
		t.Fatal("snapshot mutation leaked into ConfigManager")
	}

	// Invalid update must preserve previous snapshot and revision.
	rev, _, err := cm.Update(ConfigPatch{
		Proxy: &ProxyConfigPatch{BindHost: pStr("0.0.0.0")},
	})
	if !errors.Is(err, domain.ErrInvalidConfig) || rev != 1 || cm.Current().Config.Proxy.BindHost != "127.0.0.1" {
		t.Fatalf("invalid update did not preserve prior snapshot: rev=%d err=%v", rev, err)
	}

	// Mixed live + restart-required update bumps revision and classifies properly.
	rev, cls, err := cm.Update(ConfigPatch{
		Logging:  &LoggingConfigPatch{Level: pStr("debug"), Format: pStr("text")},
		Probe:    &ProbeConfigPatch{Enabled: pBool(true), Endpoints: pSlice([]string{"198.51.100.10:443"})},
		Health:   &HealthConfigPatch{RTTMaxMs: pF64(250)},
		Network:  &NetworkConfigPatch{PriorityOrder: pSlice([]string{"iface-1"})},
		Proxy:    &ProxyConfigPatch{InteractivePort: pU16(11801)},
		Transfer: &TransferConfigPatch{MaxFileSizeBytes: pI64(8 << 30)},
	})
	if err != nil || rev != 2 {
		t.Fatalf("valid update failed: rev=%d err=%v", rev, err)
	}
	if len(cls.LiveSections) == 0 || len(cls.RestartRequiredSections) == 0 {
		t.Errorf("expected both live and restart-required sections: %+v", cls)
	}
	// CFG-01: restart-required changes stay in Desired/PendingRestart, NOT effective Config.
	s2 := cm.Current()
	if s2.Config.Proxy.InteractivePort != 10801 || s2.Desired.Proxy.InteractivePort != 11801 {
		t.Fatalf("effective vs desired mismatch: eff=%d des=%d", s2.Config.Proxy.InteractivePort, s2.Desired.Proxy.InteractivePort)
	}
	if s2.Config.Logging.Level != "debug" || len(s2.PendingRestart) == 0 {
		t.Fatalf("expected live logging.level applied and PendingRestart set: lvl=%q pending=%v", s2.Config.Logging.Level, s2.PendingRestart)
	}
	// No-op update does not bump revision.
	revNoop, clsNoop, err := cm.Update(ConfigPatch{})
	if err != nil || !clsNoop.NoOp || revNoop != 2 {
		t.Fatalf("expected no-op at rev 2, got rev=%d cls=%+v err=%v", revNoop, clsNoop, err)
	}
	// Reverting restart-required fields clears PendingRestart.
	_, _, err = cm.Update(ConfigPatch{
		Logging:  &LoggingConfigPatch{Format: pStr("json")},
		Proxy:    &ProxyConfigPatch{InteractivePort: pU16(10801)},
		Transfer: &TransferConfigPatch{MaxFileSizeBytes: pI64(maxFileSizeBytes)},
	})
	if err != nil || len(cm.Current().PendingRestart) != 0 {
		t.Fatalf("expected PendingRestart cleared after revert, got pending=%v err=%v", cm.Current().PendingRestart, err)
	}

	// Concurrent reads and updates under -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				s := cm.Current()
				if s.Config.Proxy.BindHost != "127.0.0.1" {
					t.Errorf("reader observed invalid bind host: %s", s.Config.Proxy.BindHost)
				}
				if id%2 == 0 {
					_, _, _ = cm.Update(ConfigPatch{
						Monitoring: &MonitoringConfigPatch{PassiveSampleIntervalMs: pInt(1000 + (j%5)*100)},
					})
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestRemainingConfigBranches(t *testing.T) {
	// LoadConfig error paths.
	if _, err := LoadConfig(LoadOptions{ConfigFilePath: filepath.Join(t.TempDir(), "nope.json")}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("LoadConfig missing file should fail")
	}
	if _, err := LoadConfig(LoadOptions{Env: map[string]string{"NETWEAVE_PROXY_ENABLED": "nope"}}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("LoadConfig bad env should fail")
	}
	if _, err := LoadConfig(LoadOptions{CLIOverrides: &ConfigPatch{Proxy: &ProxyConfigPatch{BindHost: pStr("0.0.0.0")}}}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("LoadConfig invalid CLI override should fail")
	}
	if _, err := ParseEnvPatch(map[string]string{"NETWEAVE_STRICT_BIND": "bad"}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("invalid strict bind env should fail")
	}
	if _, err := ParseEnvPatch(map[string]string{"NETWEAVE_ALLOW_BULK_ON_METERED": "bad"}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("invalid metered env should fail")
	}
	if _, err := ParseEnvPatch(map[string]string{"NETWEAVE_TRANSFER_MAX_CONCURRENT": "bad"}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("invalid transfer max concurrent env should fail")
	}

	// ApplyPatch & ClassifyChanges for App, Receiver, Trust, and Retention.
	base := DefaultConfig()
	next := base.Clone()
	ApplyPatch(&next, &ConfigPatch{
		App:       &AppConfigPatch{Environment: pStr("staging")},
		Receiver:  &ReceiverConfigPatch{CollisionPolicy: pStr("overwrite")},
		Trust:     &TrustConfigPatch{CertPath: pStr("cert.pem")},
		Retention: &RetentionConfigPatch{MaxDiagEvents: pInt(5000)},
	})
	cls := ClassifyChanges(base, next)
	if len(cls.LiveSections) != 1 || cls.LiveSections[0] != "retention" {
		t.Errorf("expected live retention change, got %+v", cls)
	}
	if len(cls.RestartRequiredSections) != 3 {
		t.Errorf("expected 3 restart-required sections (app, receiver, trust), got %+v", cls.RestartRequiredSections)
	}

	// Remaining validation error paths.
	badCases := []func(*Config){
		func(c *Config) { c.Network.AllowInterfaces = []string{""} },
		func(c *Config) { c.Network.DenyInterfaces = []string{""} },
		func(c *Config) { c.Network.PriorityOrder = []string{""} },
		func(c *Config) { c.Network.MeteredInterfaces = []string{""} },
		func(c *Config) { c.Proxy.HandshakeTimeoutMs = 10 },
		func(c *Config) { c.Proxy.ConnectTimeoutMs = 10 },
		func(c *Config) { c.Proxy.IdleTimeoutSeconds = 1 },
		func(c *Config) { c.Transfer.MaxConcurrentTransfers = 0 },
		func(c *Config) { c.Transfer.MaxWorkersPerPath = 0 },
		func(c *Config) { c.Transfer.PendingLeaseTTLSeconds = 0 },
		func(c *Config) { c.Transfer.MaxRetries = 99 },
		func(c *Config) { c.Transfer.RetryBaseBackoffMs = 1 },
		func(c *Config) { c.Transfer.SegmentDeadlineSeconds = 1 },
		func(c *Config) { c.Probe.IntervalMs = 10 },
		func(c *Config) { c.Probe.TimeoutMs = 10 },
		func(c *Config) { c.Probe.MaxOverlapping = 9 },
		func(c *Config) { c.Probe.Endpoints = []string{"bad host:443"} },
		func(c *Config) { c.Receiver.MaxTransferBytes = 0 },
	}
	for i, mutate := range badCases {
		cfg := DefaultConfig()
		mutate(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("badCases[%d] unexpectedly passed validation", i)
		}
	}
}

func TestBootstrapAndTwoStageLoad(t *testing.T) {
	if _, err := (BootstrapConfig{Role: "bad", AppDataDir: t.TempDir()}).ResolveDBPath(); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("invalid role should fail")
	}
	if _, err := (BootstrapConfig{Role: RoleDesktop}).ResolveDBPath(); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("missing db location should fail")
	}
	dataDir := t.TempDir()
	deskPath, err := (BootstrapConfig{Role: RoleDesktop, AppDataDir: dataDir}).ResolveDBPath()
	if err != nil || filepath.Base(deskPath) != "netweave-desktop.db" {
		t.Fatalf("unexpected desktop path: %q (%v)", deskPath, err)
	}
	recvPath, err := (BootstrapConfig{Role: RoleReceiver, AppDataDir: dataDir}).ResolveDBPath()
	if err != nil || filepath.Base(recvPath) != "netweave-receiver.db" {
		t.Fatalf("unexpected receiver path: %q (%v)", recvPath, err)
	}
	custom := filepath.Join(dataDir, "custom.db")
	boot, cfg, err := LoadTwoStageConfig(
		BootstrapConfig{Role: RoleDesktop, DBPath: custom, CreateIfMissing: true},
		"",
		map[string]string{"NETWEAVE_LOG_LEVEL": "debug"},
		nil,
		func(b BootstrapConfig) (*ConfigPatch, error) {
			if b.Role != RoleDesktop || b.DBPath != custom {
				t.Errorf("unexpected bootstrap passed to loadPrefs: %+v", b)
			}
			return &ConfigPatch{Proxy: &ProxyConfigPatch{MaxSessions: pInt(48)}}, nil
		},
	)
	if err != nil || boot.DBPath != custom || cfg.Proxy.MaxSessions != 48 || cfg.Logging.Level != "debug" {
		t.Fatalf("two-stage load failed: boot=%+v max=%d lvl=%q err=%v", boot, cfg.Proxy.MaxSessions, cfg.Logging.Level, err)
	}
	if _, _, err := LoadTwoStageConfig(
		BootstrapConfig{Role: RoleDesktop, DBPath: custom}, "", nil, nil,
		func(BootstrapConfig) (*ConfigPatch, error) { return nil, domain.ErrDatabase },
	); !errors.Is(err, domain.ErrDatabase) {
		t.Errorf("expected ErrDatabase propagation, got %v", err)
	}
}
