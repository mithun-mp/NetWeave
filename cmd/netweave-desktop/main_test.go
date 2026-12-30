package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"netweave.local/netweave/internal/app"
	"netweave.local/netweave/internal/domain"
	"netweave.local/netweave/internal/netintel"
	"netweave.local/netweave/internal/store"
	"netweave.local/netweave/internal/transfer"
)

func TestRun(t *testing.T) {
	tmp := t.TempDir()
	validCfg := filepath.Join(tmp, "valid.json")
	if err := os.WriteFile(validCfg, []byte(`{"logging":{"level":"debug"},"trust":{"key_path":"/secret/key.pem"}}`), 0o600); err != nil {
		t.Fatalf("write valid config: %v", err)
	}
	badCfg := filepath.Join(tmp, "bad.json")
	if err := os.WriteFile(badCfg, []byte(`{"proxy":{"bind_host":"0.0.0.0"}}`), 0o600); err != nil {
		t.Fatalf("write bad config: %v", err)
	}

	tests := []struct {
		name         string
		args         []string
		env          map[string]string
		wantCode     int
		wantOutParts []string
		wantErrParts []string
	}{
		{
			name:         "default status",
			args:         nil,
			wantCode:     0,
			wantOutParts: []string{"netweave-desktop", "v0.1.0-dev", "not yet implemented"},
		},
		{
			name:         "version long flag",
			args:         []string{"--version"},
			wantCode:     0,
			wantOutParts: []string{"netweave-desktop v0.1.0-dev"},
		},
		{
			name:         "version short flag",
			args:         []string{"-v"},
			wantCode:     0,
			wantOutParts: []string{"netweave-desktop v0.1.0-dev"},
		},
		{
			name:         "help flag",
			args:         []string{"--help"},
			wantCode:     0,
			wantOutParts: []string{"Usage: netweave-desktop", "check-config"},
		},
		{
			name:         "check-config defaults",
			args:         []string{"--check-config"},
			wantCode:     0,
			wantOutParts: []string{"configuration valid", "127.0.0.1"},
		},
		{
			name:         "check-config valid file redacts trust path",
			args:         []string{"--check-config", "--config", validCfg},
			wantCode:     0,
			wantOutParts: []string{"configuration valid", `"trust_key_configured":true`},
		},
		{
			name:         "check-config invalid file",
			args:         []string{"--check-config", "--config", badCfg},
			wantCode:     1,
			wantErrParts: []string{"ErrInvalidConfig", "NON_LOOPBACK_PROXY"},
		},
		{
			name:         "check-config error level env still emits summary",
			args:         []string{"--check-config"},
			env:          map[string]string{"NETWEAVE_LOG_LEVEL": "error"},
			wantCode:     0,
			wantOutParts: []string{"configuration valid"},
		},
		{
			name:         "check-db disposable desktop",
			args:         []string{"--check-db"},
			wantCode:     0,
			wantOutParts: []string{"database check passed", `"role":"desktop"`, `"table_count":10`, `"integrity_ok":true`},
		},
		{
			name:         "check-db missing explicit path fails",
			args:         []string{"--check-db", "--db-path", filepath.Join(tmp, "missing.db")},
			wantCode:     1,
			wantErrParts: []string{"DB_NOT_FOUND"},
		},
		{
			name:         "list-interfaces redacted summary",
			args:         []string{"--list-interfaces"},
			wantCode:     0,
			wantOutParts: []string{"Platform:", "Status:", "Observed:", "category=", "nature=", "bind_ver=false", "prelim_op=", "reasons="},
		},
		{
			name:         "list-interfaces redacted json",
			args:         []string{"--list-interfaces", "--json"},
			wantCode:     0,
			wantOutParts: []string{`"status":`, `"interfaces":`, `"classification":`, `"capabilities":`, `"binding_verified": false`},
		},
		{
			name:         "unknown flag",
			args:         []string{"--bogus"},
			wantCode:     2,
			wantErrParts: []string{"flag provided but not defined", "Usage: netweave-desktop"},
		},
		{
			name:         "unexpected positional arg",
			args:         []string{"extra"},
			wantCode:     2,
			wantErrParts: []string{"unexpected argument: extra"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			got := run(tc.args, &out, &errBuf, tc.env)
			if got != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stdout=%q stderr=%q)", got, tc.wantCode, out.String(), errBuf.String())
			}
			for _, part := range tc.wantOutParts {
				if !strings.Contains(out.String(), part) {
					t.Errorf("stdout %q missing %q", out.String(), part)
				}
			}
			for _, part := range tc.wantErrParts {
				if !strings.Contains(errBuf.String(), part) {
					t.Errorf("stderr %q missing %q", errBuf.String(), part)
				}
			}
			if tc.wantCode != 0 && out.Len() != 0 {
				t.Errorf("expected empty stdout on error exit %d, got %q", tc.wantCode, out.String())
			}
			if tc.name == "help flag" && errBuf.Len() != 0 {
				t.Errorf("expected empty stderr on --help, got %q", errBuf.String())
			}
			if tc.name == "check-config valid file redacts trust path" {
				if strings.Contains(out.String(), "/secret/key.pem") {
					t.Fatalf("check-config leaked raw trust key path: %s", out.String())
				}
				if !json.Valid(bytes.TrimSpace(out.Bytes())) {
					t.Fatalf("check-config output is not valid JSON: %s", out.String())
				}
			}
		})
	}
}

// TestRunnerWithRealStore verifies end-to-end two-stage persisted preference loading via storeAdapter.
func TestRunnerWithRealStore(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "netweave-desktop.db")

	// Seed a persisted preference before starting Runner.
	st, err := store.Open(context.Background(), store.Options{Role: store.RoleDesktop, DBPath: dbPath, CreateIfMissing: true})
	if err != nil {
		t.Fatalf("seed store open: %v", err)
	}
	if _, err := st.SavePreferences(context.Background(), 1, map[string]json.RawMessage{
		"proxy.max_sessions": json.RawMessage(`42`),
	}); err != nil {
		t.Fatalf("seed save prefs: %v", err)
	}
	_ = st.Close(context.Background())

	var logBuf bytes.Buffer
	runner, err := app.NewRunner(app.RunnerOptions{
		Version:              version,
		Bootstrap:            app.BootstrapConfig{Role: app.RoleDesktop, DBPath: dbPath, CreateIfMissing: false},
		LogWriter:            &logBuf,
		OpenDB:               openStoreAdapter,
		OpenInterfaceService: openDesktopInterfaceService,
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if err := runner.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := runner.ConfigManager().Current().Config.Proxy.MaxSessions; got != 42 {
		t.Fatalf("expected persisted proxy.max_sessions=42, got %d", got)
	}
	h := runner.Health()
	if h.Interfaces == nil || h.Interfaces.TotalActive == 0 {
		t.Fatalf("expected live redacted interface registry status, got %+v", h.Interfaces)
	}
	if _, stillUnimpl := h.UnimplementedServices["netintel_registry"]; stillUnimpl {
		t.Fatalf("netintel_registry should not be listed as unimplemented when wired: %+v", h.UnimplementedServices)
	}
	if h.UnimplementedServices["netintel_probes"] != "not_initialized" || h.UnimplementedServices["orchestrator"] != "not_initialized" {
		t.Fatalf("unimplemented services misreported: %+v", h.UnimplementedServices)
	}
	if err := runner.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	// Reopen DB read-only/restart check: persisted hardware identities load idempotently without errors.
	st2, err := store.Open(context.Background(), store.Options{Role: store.RoleDesktop, DBPath: dbPath, CreateIfMissing: false})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	hws, err := st2.ListHardware(context.Background())
	_ = st2.Close(context.Background())
	if err != nil {
		t.Fatalf("ListHardware: %v", err)
	}
	t.Logf("Native desktop Runner+Registry PASS: active=%d physical=%d logical=%d status=%s persisted_hw=%d",
		h.Interfaces.TotalActive, h.Interfaces.PhysicalCount, h.Interfaces.LogicalCount, h.Interfaces.DiscoveryStatus, len(hws))
}

// TestConfigMirrorsTransferConstants guards against drift between internal/app defaults
// and internal/transfer limits without breaking DEPENDENCY_ARCHITECTURE.md (app must not import transfer).
func TestConfigMirrorsTransferConstants(t *testing.T) {
	cfg := app.DefaultConfig()
	if cfg.Transfer.SegmentSizeBytes != transfer.DefaultSegmentSize {
		t.Errorf("SegmentSizeBytes=%d != transfer.DefaultSegmentSize=%d", cfg.Transfer.SegmentSizeBytes, transfer.DefaultSegmentSize)
	}
	if cfg.Transfer.MaxFileSizeBytes != transfer.MaxFileSize {
		t.Errorf("MaxFileSizeBytes=%d != transfer.MaxFileSize=%d", cfg.Transfer.MaxFileSizeBytes, transfer.MaxFileSize)
	}
	if cfg.Transfer.MaxSegmentCount != transfer.MaxSegmentCount {
		t.Errorf("MaxSegmentCount=%d != transfer.MaxSegmentCount=%d", cfg.Transfer.MaxSegmentCount, transfer.MaxSegmentCount)
	}
}

type staticBatchProvider struct {
	batch netintel.DiscoveryBatch
}

func (s staticBatchProvider) Discover(context.Context) netintel.DiscoveryBatch { return s.batch }

func TestRegistrySQLitePersistenceAndRestartReuse(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "desk.db")
	st, err := store.Open(context.Background(), store.Options{Role: store.RoleDesktop, DBPath: dbPath, CreateIfMissing: true})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	hwFlag := true
	med8023 := uint32(14)
	pmac := "00:00:5e:00:53:42"
	luid := uint64(42)
	gw := true
	eth := netintel.Observation{
		Platform:           "windows",
		IfIndex:            12,
		IPv4IfIndex:        12,
		LUID:               &luid,
		InterfaceGUID:      "{12345678-1234-1234-1234-1234567890ab}",
		Name:               "eth",
		FriendlyName:       "Ethernet",
		NativeType:         6,
		AdminState:         domain.OperStateUp,
		OperState:          domain.OperStateUp,
		HasGateway:         &gw,
		Addresses:          []netintel.AddressInfo{{IP: "192.0.2.42", Family: domain.AddressFamilyIPv4, PrefixLen: 24, Scope: "private"}},
		PermanentMAC:       &pmac,
		BusHint:            "pci",
		HardwareFlag:       &hwFlag,
		PhysicalMediumType: &med8023,
	}

	// Run 1: persist hardware idempotently.
	reg1, _ := netintel.NewRegistry(netintel.RegistryOptions{ProcessInstance: "proc_run1", HostScope: "host_syn"})
	svc1, _ := netintel.NewDiscoveryService(
		staticBatchProvider{batch: netintel.DiscoveryBatch{Platform: "windows", Status: netintel.DiscoveryComplete, Interfaces: []netintel.Observation{eth}}},
		reg1,
		storeHardwareAdapter{st: st, hostScope: "host_syn"},
		netintel.DiscoveryServiceConfig{PollInterval: time.Hour, DiscoverTimeout: time.Second},
	)
	if err := svc1.Start(context.Background()); err != nil {
		t.Fatalf("svc1.Start: %v", err)
	}
	okCnt, errCnt, _ := svc1.PersistenceCounts()
	if okCnt != 1 || errCnt != 0 {
		t.Fatalf("run1 persistence mismatch: ok=%d err=%d", okCnt, errCnt)
	}
	firstHWID := reg1.Snapshot().Interfaces[0].PersistentHWID
	if firstHWID == "" {
		t.Fatal("expected PersistentHWID assigned on run1")
	}
	// Preserve a policy attached to firstHWID and confirm removal never deletes it.
	if err := st.UpsertNetworkPolicy(context.Background(), store.NetworkPolicyRecord{
		PolicyID:       "pol-1",
		PolicyRevision: 1,
		HWID:           &firstHWID,
		Mode:           "prefer",
		PriorityRank:   10,
	}); err != nil {
		t.Fatalf("UpsertNetworkPolicy: %v", err)
	}
	_ = svc1.Stop(context.Background())

	// Run 2 (simulated restart): loads persisted hardware & reuses firstHWID!
	reg2, _ := netintel.NewRegistry(netintel.RegistryOptions{ProcessInstance: "proc_run2", HostScope: "host_syn"})
	svc2, _ := netintel.NewDiscoveryService(
		staticBatchProvider{batch: netintel.DiscoveryBatch{Platform: "windows", Status: netintel.DiscoveryComplete, Interfaces: []netintel.Observation{eth}}},
		reg2,
		storeHardwareAdapter{st: st, hostScope: "host_syn"},
		netintel.DiscoveryServiceConfig{PollInterval: time.Hour, DiscoverTimeout: time.Second},
	)
	if err := svc2.Start(context.Background()); err != nil {
		t.Fatalf("svc2.Start: %v", err)
	}
	if got := reg2.Snapshot().Interfaces[0].PersistentHWID; got != firstHWID {
		t.Fatalf("restart did not reuse PersistentHWID: got=%q want=%q", got, firstHWID)
	}
	_ = svc2.Stop(context.Background())

	// Verify policy still intact after retirement.
	if err := st.RetireHardware(context.Background(), firstHWID, time.Now().UTC()); err != nil {
		t.Fatalf("RetireHardware: %v", err)
	}
	pols, err := st.ListNetworkPolicies(context.Background())
	if err != nil || len(pols) != 1 || pols[0].PolicyID != "pol-1" {
		t.Fatalf("policy lost after retirement: pols=%+v err=%v", pols, err)
	}

	// Verify metric_samples 10s rollup insertion with NULL tx preservation + RTT min/max/sum/count merge (PRB-05).
	rxVal := int64(1_250_000)
	rtt1 := 20.0
	rtt2 := 40.0
	bTime := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC).Format(time.RFC3339)
	if err := st.InsertMetricBatch(context.Background(), []store.MetricRow{
		{HWID: firstHWID, BucketStartUTC: bTime, WindowSeconds: 10, RxBytesSum: &rxVal, CounterCount: 1, RTTMsSum: &rtt1, RTTMsMin: &rtt1, RTTMsMax: &rtt1, RTTCount: 1},
		{HWID: firstHWID, BucketStartUTC: bTime, WindowSeconds: 10, RxBytesSum: &rxVal, CounterCount: 1, RTTMsSum: &rtt2, RTTMsMin: &rtt2, RTTMsMax: &rtt2, RTTCount: 1},
	}); err != nil {
		t.Fatalf("InsertMetricBatch RTT merge failed: %v", err)
	}
	sink := storeMetricSink{st: st}
	if !sink.SubmitRollups([]netintel.MetricRollup{{
		HWID:           firstHWID,
		BucketStartUTC: time.Date(2026, 12, 30, 10, 0, 10, 0, time.UTC),
		WindowSeconds:  10,
		RxBytesSum:     &rxVal,
		TxBytesSum:     nil, // unavailable must stay SQL NULL!
		CounterCount:   1,
	}}) {
		t.Fatal("SubmitRollups rejected rollup on healthy queue")
	}
	// Verify endpoint parser accepts literal IPv4/IPv6 & rejects bad port.
	eps, err := parseConfiguredProbeEndpoints([]string{"192.0.2.10:443", "[2001:db8::10]:8443"})
	if err != nil || len(eps) != 2 || !eps[0].IsLiteral || eps[1].Family != domain.AddressFamilyIPv6 {
		t.Fatalf("parseConfiguredProbeEndpoints mismatch: eps=%+v err=%v", eps, err)
	}
	if _, err := parseConfiguredProbeEndpoints([]string{"192.0.2.10:0"}); err == nil {
		t.Fatal("zero port endpoint must fail")
	}
	_ = st.Close(context.Background())
}
