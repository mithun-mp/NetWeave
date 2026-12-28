package diag

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

type failingWriter struct {
	err error
}

func (f failingWriter) Write([]byte) (int, error) {
	return 0, f.err
}

func TestParseAndValidLevel(t *testing.T) {
	for _, raw := range []string{"debug", "INFO", " Warn ", "error"} {
		lvl, err := ParseLevel(raw)
		if err != nil || !lvl.Valid() {
			t.Errorf("ParseLevel(%q) = %q, %v", raw, lvl, err)
		}
	}
	if _, err := ParseLevel("trace"); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("invalid level should return ErrInvalidConfig, got %v", err)
	}
}

func TestNewLoggerValidation(t *testing.T) {
	if _, err := New(Config{Writer: nil}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("nil writer should fail, got %v", err)
	}
	var buf bytes.Buffer
	if _, err := New(Config{Writer: &buf, Level: "bogus"}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("bad level should fail, got %v", err)
	}
	// Empty level defaults safely to info.
	l, err := New(Config{Writer: &buf})
	if err != nil || !l.Enabled(LevelInfo) || l.Enabled(LevelDebug) {
		t.Fatalf("default logger level unexpected: %v", err)
	}
}

func TestJSONOutputLevelFilterUTCAndCorrelation(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(Config{Writer: &buf, Level: LevelInfo, Component: "config"})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	l.Debug("load", "should be filtered")
	if buf.Len() != 0 {
		t.Fatalf("debug event should be filtered at info level: %s", buf.String())
	}

	child := l.WithComponent("validator").WithCorrelation(Correlation{
		WorkloadID:  "wl_1",
		TransferID:  "tx_1",
		InterfaceID: "iface_1",
		PeerID:      "peer_1",
	})
	child.Warn("check", "sample warning", slog.Int("count", 3))

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("invalid JSON log line %q: %v", buf.String(), err)
	}
	ts, ok := rec["time"].(string)
	if !ok {
		t.Fatalf("missing time string: %+v", rec)
	}
	parsed, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil || parsed.Location() != time.UTC {
		t.Errorf("timestamp not valid UTC RFC3339Nano: %q (%v)", ts, err)
	}
	if rec["op"] != "check" || rec["msg"] != "sample warning" || rec["level"] != "WARN" ||
		rec["workload_id"] != "wl_1" || rec["transfer_id"] != "tx_1" ||
		rec["interface_id"] != "iface_1" || rec["peer_id"] != "peer_1" {
		t.Errorf("unexpected log fields: %+v", rec)
	}

	// Same child returned when empty correlation/component provided.
	if child.WithComponent("  ") != child || child.WithCorrelation(Correlation{}) != child {
		t.Error("empty WithComponent/WithCorrelation should be no-op")
	}
}

func TestRedactionAndSafeErrors(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(Config{Writer: &buf, Level: LevelDebug, Component: "security"})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	rawCause := errors.New("super-secret-db-password-leak")
	domErr := domain.NewError(domain.ErrAuthFailure, "BAD_PIN", "peer pin mismatch", rawCause)
	l.LogError(LevelError, "handshake", "rejected", domErr,
		slog.String("password", "hunter2"),
		slog.String("api_token", "tok_live_abc"),
		slog.String("authorization", "Bearer xyz"),
		slog.Group("nested",
			slog.String("private_key", "-----BEGIN KEY-----"),
			slog.String("safe_field", "ok"),
		),
	)

	out := buf.String()
	for _, secret := range []string{"super-secret-db-password-leak", "hunter2", "tok_live_abc", "Bearer xyz", "BEGIN KEY"} {
		if strings.Contains(out, secret) {
			t.Errorf("log output leaked secret %q: %s", secret, out)
		}
	}

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if rec["error_category"] != "ErrAuthFailure" || rec["error_code"] != "BAD_PIN" ||
		rec["error_message"] != "peer pin mismatch" || rec["error_retryable"] != false ||
		rec["password"] != redactedValue || rec["api_token"] != redactedValue || rec["authorization"] != redactedValue {
		t.Errorf("unexpected redacted record: %+v", rec)
	}
	nested := rec["nested"].(map[string]any)
	if nested["private_key"] != redactedValue || nested["safe_field"] != "ok" {
		t.Errorf("unexpected nested group redaction: %+v", nested)
	}

	// Plain non-domain error cause must be redacted.
	buf.Reset()
	l.LogError(LevelError, "raw", "plain failure", errors.New("secret-raw-err"))
	if strings.Contains(buf.String(), "secret-raw-err") || !strings.Contains(buf.String(), "cause redacted") {
		t.Errorf("plain error not safely redacted: %s", buf.String())
	}

	// Category sentinel error.
	attrs := SafeErrorAttrs(domain.ErrTimeout)
	if len(attrs) != 3 || attrs[0].Value.String() != "ErrTimeout" {
		t.Errorf("unexpected sentinel attrs: %+v", attrs)
	}
	if SafeErrorAttrs(nil) != nil {
		t.Error("SafeErrorAttrs(nil) must return nil")
	}
}

func TestWriterErrorAndConcurrency(t *testing.T) {
	var seen error
	boom := errors.New("disk full")
	l, err := New(Config{
		Writer: failingWriter{err: boom},
		Level:  LevelInfo,
		OnWriteError: func(e error) {
			seen = e
		},
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	l.Info("write", "should trigger callback")
	if !errors.Is(seen, boom) {
		t.Fatalf("expected writer error callback with %v, got %v", boom, seen)
	}

	var buf bytes.Buffer
	concurrentLogger, err := New(Config{Writer: &buf, Level: LevelInfo})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				concurrentLogger.Info("stress", "concurrent event", slog.Int("worker", id), slog.Int("seq", j))
			}
		}(i)
	}
	wg.Wait()
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 320 {
		t.Fatalf("expected 320 JSON lines, got %d", len(lines))
	}
	for i, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatalf("line %d is invalid JSON: %q", i, line)
		}
	}

	// Nil receiver guards do not panic.
	var nilLogger *Logger
	nilLogger.Info("op", "msg")
	nilLogger.LogError(LevelError, "op", "msg", boom)
	if nilLogger.Enabled(LevelInfo) || nilLogger.WithCorrelation(Correlation{}) != nil {
		t.Error("nil logger guards failed")
	}
}

type secretLogValuer struct{}

func (secretLogValuer) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("secret_token", "must-redact-this"),
		slog.String("safe", "visible"),
	)
}

func TestLogValuerAndAnyErrorRedactionAndNoDeadlockCallback(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(Config{Writer: &buf, Level: LevelInfo})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	l.Info("redact", "checking valuer and any error",
		slog.Any("valuer", secretLogValuer{}),
		slog.Any("raw_err", errors.New("secret-dsn-password")),
	)
	out := buf.String()
	if strings.Contains(out, "must-redact-this") || strings.Contains(out, "secret-dsn-password") {
		t.Fatalf("leaked sensitive value via LogValuer/Any error: %s", out)
	}
	if !strings.Contains(out, redactedValue) || !strings.Contains(out, "cause redacted") {
		t.Fatalf("expected redaction markers in output: %s", out)
	}

	// Verify writer failure callback can re-enter the same Logger without deadlocking (CFG-03).
	var reentered bool
	var reenterLogger *Logger
	reenterLogger, err = New(Config{
		Writer: failingWriter{err: errors.New("io fail")},
		Level:  LevelInfo,
		OnWriteError: func(error) {
			if !reentered {
				reentered = true
				_ = reenterLogger.Enabled(LevelError)
			}
		},
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	reenterLogger.Info("deadlock_test", "trigger")
	if !reentered {
		t.Fatal("expected writer callback to execute cleanly without deadlock")
	}
}
