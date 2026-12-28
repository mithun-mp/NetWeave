package diag

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"netweave.local/netweave/internal/domain"
)

const redactedValue = "[REDACTED]"

// Level represents the minimum structured logging severity.
type Level string

const (
	LevelDebug Level = "debug"
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

// Valid reports whether l is one of debug, info, warn, or error.
func (l Level) Valid() bool {
	switch l {
	case LevelDebug, LevelInfo, LevelWarn, LevelError:
		return true
	default:
		return false
	}
}

// ParseLevel parses a case-insensitive log level string.
func ParseLevel(raw string) (Level, error) {
	l := Level(strings.ToLower(strings.TrimSpace(raw)))
	if !l.Valid() {
		return "", domain.NewError(domain.ErrInvalidConfig, "INVALID_LOG_LEVEL", "log level must be debug, info, warn, or error", nil)
	}
	return l, nil
}

func (l Level) toSlogLevel() slog.Level {
	switch l {
	case LevelDebug:
		return slog.LevelDebug
	case LevelInfo:
		return slog.LevelInfo
	case LevelWarn:
		return slog.LevelWarn
	case LevelError:
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// Correlation holds optional identifiers attached to structured log records.
type Correlation struct {
	WorkloadID  domain.WorkloadID
	TransferID  domain.TransferID
	InterfaceID domain.InterfaceID
	PeerID      domain.PeerID
}

// Config configures a structured Logger instance without relying on global mutable state.
type Config struct {
	Writer       io.Writer
	Level        Level
	Component    string
	OnWriteError func(error)
}

// Logger emits concurrency-safe structured JSON logs with UTC timestamps and key-based redaction.
//
// Redaction limitation: structured redaction matches sensitive attribute keys recursively and
// avoids logging raw wrapped error causes, but it cannot detect arbitrary secret values placed
// by callers under innocuous keys (such as "msg" or "detail"). Callers must never pass raw
// secrets or complete configuration objects into log messages.
type Logger struct {
	slog   *slog.Logger
	level  slog.Level
	writer *safeWriter
}

type safeWriter struct {
	mu      sync.Mutex
	dst     io.Writer
	onError func(error)
}

func (w *safeWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.dst.Write(p)
	cb := w.onError
	w.mu.Unlock()
	// Invoke callback outside w.mu so a callback logging to the same Logger cannot deadlock (CFG-03).
	if err != nil && cb != nil {
		cb(err)
	}
	return n, err
}

// New constructs a new JSON Logger using Go's standard-library log/slog.
func New(cfg Config) (*Logger, error) {
	if cfg.Writer == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_LOG_WRITER", "logger writer must not be nil", nil)
	}
	lvl := cfg.Level
	if lvl == "" {
		lvl = LevelInfo
	}
	if !lvl.Valid() {
		return nil, domain.NewError(domain.ErrInvalidConfig, "INVALID_LOG_LEVEL", "log level must be debug, info, warn, or error", nil)
	}
	sw := &safeWriter{
		dst:     cfg.Writer,
		onError: cfg.OnWriteError,
	}
	slogLvl := lvl.toSlogLevel()
	handler := slog.NewJSONHandler(sw, &slog.HandlerOptions{
		Level:       slogLvl,
		ReplaceAttr: replaceAttr,
	})
	sl := slog.New(handler)
	if strings.TrimSpace(cfg.Component) != "" {
		sl = sl.With(slog.String("component", strings.TrimSpace(cfg.Component)))
	}
	return &Logger{
		slog:   sl,
		level:  slogLvl,
		writer: sw,
	}, nil
}

// WithComponent returns a child Logger tagged with the given component name.
func (l *Logger) WithComponent(component string) *Logger {
	if l == nil || strings.TrimSpace(component) == "" {
		return l
	}
	return &Logger{
		slog:   l.slog.With(slog.String("component", strings.TrimSpace(component))),
		level:  l.level,
		writer: l.writer,
	}
}

// WithCorrelation returns a child Logger carrying non-empty correlation IDs.
func (l *Logger) WithCorrelation(c Correlation) *Logger {
	if l == nil {
		return nil
	}
	args := make([]any, 0, 4)
	if c.WorkloadID != "" {
		args = append(args, slog.String("workload_id", string(c.WorkloadID)))
	}
	if c.TransferID != "" {
		args = append(args, slog.String("transfer_id", string(c.TransferID)))
	}
	if c.InterfaceID != "" {
		args = append(args, slog.String("interface_id", string(c.InterfaceID)))
	}
	if c.PeerID != "" {
		args = append(args, slog.String("peer_id", string(c.PeerID)))
	}
	if len(args) == 0 {
		return l
	}
	return &Logger{
		slog:   l.slog.With(args...),
		level:  l.level,
		writer: l.writer,
	}
}

// Enabled reports whether level is emitted by this Logger.
func (l *Logger) Enabled(level Level) bool {
	if l == nil || !level.Valid() {
		return false
	}
	return level.toSlogLevel() >= l.level
}

// Debug emits a debug-level structured log event for operation op.
func (l *Logger) Debug(op, msg string, attrs ...slog.Attr) {
	l.log(slog.LevelDebug, op, msg, attrs)
}

// Info emits an info-level structured log event for operation op.
func (l *Logger) Info(op, msg string, attrs ...slog.Attr) {
	l.log(slog.LevelInfo, op, msg, attrs)
}

// Warn emits a warn-level structured log event for operation op.
func (l *Logger) Warn(op, msg string, attrs ...slog.Attr) {
	l.log(slog.LevelWarn, op, msg, attrs)
}

// Error emits an error-level structured log event for operation op.
func (l *Logger) Error(op, msg string, attrs ...slog.Attr) {
	l.log(slog.LevelError, op, msg, attrs)
}

// LogError emits a structured log event including safe domain error metadata
// without leaking untrusted underlying error messages or wrapped causes.
func (l *Logger) LogError(level Level, op, msg string, err error, attrs ...slog.Attr) {
	if l == nil || !level.Valid() {
		return
	}
	combined := make([]slog.Attr, 0, len(attrs)+4)
	combined = append(combined, SafeErrorAttrs(err)...)
	combined = append(combined, attrs...)
	l.log(level.toSlogLevel(), op, msg, combined)
}

func (l *Logger) log(level slog.Level, op, msg string, attrs []slog.Attr) {
	if l == nil {
		return
	}
	all := make([]slog.Attr, 0, len(attrs)+1)
	if op != "" {
		all = append(all, slog.String("op", op))
	}
	all = append(all, attrs...)
	l.slog.LogAttrs(nil, level, msg, all...)
}

// SafeErrorAttrs converts err into explicit redacted structured attributes.
// For *domain.ErrorInfo it exposes Category, Code, safe Message, and Retryable (never cause).
// For plain/untrusted errors it redacts the raw error string to avoid accidental secret exposure.
func SafeErrorAttrs(err error) []slog.Attr {
	if err == nil {
		return nil
	}
	var info *domain.ErrorInfo
	if errors.As(err, &info) && info != nil {
		attrs := []slog.Attr{
			slog.String("error_category", string(info.Category)),
			slog.String("error_message", info.Message),
			slog.Bool("error_retryable", info.Retryable),
		}
		if info.Code != "" {
			attrs = append(attrs, slog.String("error_code", info.Code))
		}
		return attrs
	}
	var cat domain.ErrorCategory
	if errors.As(err, &cat) && cat.Valid() {
		return []slog.Attr{
			slog.String("error_category", string(cat)),
			slog.String("error_message", string(cat)),
			slog.Bool("error_retryable", cat.DefaultRetryable()),
		}
	}
	return []slog.Attr{
		slog.String("error_category", string(domain.ErrInternal)),
		slog.String("error_message", "internal error (cause redacted)"),
		slog.Bool("error_retryable", false),
	}
}

func replaceAttr(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
		return slog.String(slog.TimeKey, a.Value.Time().UTC().Format(time.RFC3339Nano))
	}
	return redactAttr(a)
}

func redactAttr(a slog.Attr) slog.Attr {
	if isSensitiveKey(a.Key) {
		return slog.String(a.Key, redactedValue)
	}
	val := a.Value
	// Resolve LogValuer before inspecting groups/errors so custom LogValuers cannot bypass redaction (CFG-03).
	if val.Kind() == slog.KindLogValuer {
		val = val.Resolve()
	}
	switch val.Kind() {
	case slog.KindGroup:
		members := val.Group()
		cleaned := make([]slog.Attr, len(members))
		for i, m := range members {
			cleaned[i] = redactAttr(m)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(cleaned...)}
	case slog.KindAny:
		if err, ok := val.Any().(error); ok && err != nil {
			attrs := SafeErrorAttrs(err)
			return slog.Attr{Key: a.Key, Value: slog.GroupValue(attrs...)}
		}
	}
	return slog.Attr{Key: a.Key, Value: val}
}

func isSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	for _, marker := range []string{
		"password",
		"passwd",
		"secret",
		"token",
		"apikey",
		"api_key",
		"authorization",
		"credential",
		"private_key",
		"privatekey",
		"cert_key",
		"cookie",
		"bearer",
		"pem",
	} {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}
