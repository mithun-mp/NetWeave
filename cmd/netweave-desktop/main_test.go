package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"netweave.local/netweave/internal/app"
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
		Version:   version,
		Bootstrap: app.BootstrapConfig{Role: app.RoleDesktop, DBPath: dbPath, CreateIfMissing: false},
		LogWriter: &logBuf,
		OpenDB:    openStoreAdapter,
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
	if err := runner.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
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
