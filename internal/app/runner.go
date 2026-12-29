package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/diag"
	"netweave.local/netweave/internal/domain"
)

// DBHandle is the small consumer-owned database interface satisfied by composition-root adapters
// wrapping internal/store (keeps internal/app independent of internal/store per DEPENDENCY_ARCHITECTURE.md).
type DBHandle interface {
	MaintenanceDB
	HealthCheck(ctx context.Context) (DBHealthInfo, error)
	LoadPreferences(ctx context.Context) (map[string]json.RawMessage, int64, error)
	Close(ctx context.Context) error
}

// DBOpener opens, locks exclusively, validates, and migrates the role-specific database.
type DBOpener func(ctx context.Context, boot BootstrapConfig) (DBHandle, error)

// InterfaceService is the optional consumer-owned boundary for dynamic interface discovery
// and registry reconciliation (keeps internal/app decoupled from netintel/platform/store).
type InterfaceService interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Status() InterfaceServiceStatus
}

// InterfaceServiceOpener wires the optional desktop interface registry after DB & config init.
type InterfaceServiceOpener func(ctx context.Context, db DBHandle, procID domain.ProcessInstanceID, cfg Config) (InterfaceService, error)

// RunnerOptions configures MOD-01 Runner startup and graceful shutdown.
type RunnerOptions struct {
	Version              string
	Bootstrap            BootstrapConfig
	ConfigFilePath       string
	Env                  map[string]string
	CLIOverrides         *ConfigPatch
	LogWriter            io.Writer
	OpenDB               DBOpener
	OpenInterfaceService InterfaceServiceOpener
	Now                  func() time.Time
}

// Runner owns the process lifecycle state machine (MOD-01), two-stage config initialization,
// database ownership lifetime, periodic maintenance worker, optional interface registry,
// and immutable runtime HealthSnapshot.
type Runner struct {
	opts       RunnerOptions
	instanceID domain.ProcessInstanceID
	now        func() time.Time

	mu                sync.Mutex
	state             domain.AppState
	logger            *diag.Logger
	cfgMgr            *ConfigManager
	db                DBHandle
	maint             *MaintenanceWorker
	ifSvc             InterfaceService
	started           bool
	shutdownRequested bool
	ifSvcStopped      bool
	maintStopped      bool
	dbClosed          bool
	shutdownMu        sync.Mutex
	stopCancel        context.CancelFunc

	health atomic.Pointer[HealthSnapshot]
}

// NewRunner validates bootstrap options and initializes a Runner in INIT state with a fresh ProcessInstanceID.
func NewRunner(opts RunnerOptions) (*Runner, error) {
	if err := opts.Bootstrap.Validate(); err != nil {
		return nil, err
	}
	if opts.OpenDB == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_DB_OPENER", "runner requires a non-nil OpenDB adapter", nil)
	}
	if opts.Version == "" {
		opts.Version = "v0.1.0-dev"
	}
	if opts.LogWriter == nil {
		opts.LogWriter = io.Discard
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	id, err := domain.NewProcessInstanceID()
	if err != nil {
		return nil, err
	}
	bootLog, err := diag.New(diag.Config{
		Writer:    opts.LogWriter,
		Level:     diag.LevelInfo,
		Component: "app-" + string(opts.Bootstrap.Role),
	})
	if err != nil {
		return nil, err
	}
	r := &Runner{
		opts:       opts,
		instanceID: id,
		now:        now,
		state:      domain.AppStateInit,
		logger:     bootLog,
	}
	r.publishHealth("initialized", nil, nil)
	return r, nil
}

// InstanceID returns this process run's fresh opaque identifier (never restored from SQLite).
func (r *Runner) InstanceID() domain.ProcessInstanceID { return r.instanceID }

// State returns the current lifecycle state.
func (r *Runner) State() domain.AppState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// Health returns an immutable deep copy of the latest redacted HealthSnapshot.
func (r *Runner) Health() HealthSnapshot {
	return r.health.Load().Clone()
}

// ConfigManager returns the initialized ConfigManager (nil before Start succeeds).
func (r *Runner) ConfigManager() *ConfigManager {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfgMgr
}

// Start executes the deterministic two-stage startup sequence with reverse-order rollback on error.
func (r *Runner) Start(ctx context.Context) error {
	r.mu.Lock()
	if r.shutdownRequested {
		r.mu.Unlock()
		return domain.NewError(domain.ErrCanceled, "SHUTDOWN_REQUESTED", "cannot start runner after shutdown was requested", nil)
	}
	if r.started {
		r.mu.Unlock()
		return domain.NewError(domain.ErrInvalidConfig, "ALREADY_STARTED", "runner has already started", nil)
	}
	if !r.transitionLocked(domain.AppStateStarting) {
		r.mu.Unlock()
		return domain.NewError(domain.ErrInvalidConfig, "ILLEGAL_APP_TRANSITION", "runner cannot start from current state", nil)
	}
	r.started = true
	runCtx, cancel := context.WithCancel(ctx)
	r.stopCancel = cancel
	r.mu.Unlock()

	rollback := func(db DBHandle, maint *MaintenanceWorker, ifSvc InterfaceService, cause error) error {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer closeCancel()
		if ifSvc != nil {
			_ = ifSvc.Stop(closeCtx)
		}
		if maint != nil {
			_ = maint.Stop(closeCtx)
		}
		if db != nil {
			_ = db.Close(closeCtx)
		}
		r.mu.Lock()
		r.db = nil
		r.maint = nil
		r.ifSvc = nil
		r.transitionLocked(domain.AppStateFailed)
		r.transitionLocked(domain.AppStateStopped)
		r.mu.Unlock()
		var domErr *domain.ErrorInfo
		if !errors.As(cause, &domErr) {
			domErr = domain.NewError(domain.ErrInternal, "STARTUP_FAILED", "application startup failed", cause)
		}
		r.publishHealth("failed", nil, domErr)
		r.logger.LogError(diag.LevelError, "startup", "startup failed; initialized resources rolled back", cause)
		return cause
	}

	// Step 1: Validate & resolve DB path (bootstrap is never overridden by persisted prefs).
	if _, err := r.opts.Bootstrap.ResolveDBPath(); err != nil {
		return rollback(nil, nil, nil, err)
	}
	if err := runCtx.Err(); err != nil {
		return rollback(nil, nil, nil, domain.NewError(domain.ErrCanceled, "STARTUP_CANCELED", "startup canceled before opening database", err))
	}

	// Step 2: Acquire exclusive ownership, open, verify SQLite >= 3.51.3, and migrate.
	db, err := r.opts.OpenDB(runCtx, r.opts.Bootstrap)
	if err != nil {
		return rollback(nil, nil, nil, err)
	}
	dbHealth, err := db.HealthCheck(runCtx)
	if err != nil {
		return rollback(db, nil, nil, err)
	}

	// Step 3: Load persisted preferences from SQLite and convert strictly into *ConfigPatch.
	rawPrefs, _, err := db.LoadPreferences(runCtx)
	if err != nil {
		return rollback(db, nil, nil, err)
	}
	prefsPatch, err := decodePrefsPatch(rawPrefs)
	if err != nil {
		return rollback(db, nil, nil, err)
	}

	// Step 4: Merge defaults -> file -> persisted prefs -> env -> CLI and validate.
	cfg, err := LoadConfig(LoadOptions{
		ConfigFilePath: r.opts.ConfigFilePath,
		PersistedPrefs: prefsPatch,
		Env:            r.opts.Env,
		CLIOverrides:   r.opts.CLIOverrides,
	})
	if err != nil {
		return rollback(db, nil, nil, err)
	}
	cm, err := NewConfigManager(cfg)
	if err != nil {
		return rollback(db, nil, nil, err)
	}

	// Step 5: Apply final logging configuration.
	finalLvl, _ := diag.ParseLevel(cfg.Logging.Level)
	finalLog, err := diag.New(diag.Config{
		Writer:    r.opts.LogWriter,
		Level:     finalLvl,
		Component: "app-" + string(r.opts.Bootstrap.Role),
	})
	if err != nil {
		return rollback(db, nil, nil, err)
	}

	// Step 6: Optional dynamic interface registry (desktop only; receiver stays headless).
	var ifSvc InterfaceService
	if r.opts.OpenInterfaceService != nil {
		svc, svcErr := r.opts.OpenInterfaceService(runCtx, db, r.instanceID, cfg)
		if svcErr != nil {
			return rollback(db, nil, nil, svcErr)
		}
		if svc != nil {
			if startErr := svc.Start(runCtx); startErr != nil {
				return rollback(db, nil, svc, startErr)
			}
			ifSvc = svc
		}
	}

	// Step 7: Start bounded periodic database maintenance worker (only if shutdown not requested mid-start).
	r.mu.Lock()
	if r.shutdownRequested {
		r.mu.Unlock()
		return rollback(db, nil, ifSvc, domain.NewError(domain.ErrCanceled, "SHUTDOWN_REQUESTED", "shutdown requested during startup", nil))
	}
	mw := newMaintenanceWorker(db, finalLog, cfg.Retention, r.now, func(ms MaintenanceStatus) {
		r.publishHealth("running", &dbHealth, nil)
	})
	mw.Start(runCtx)
	r.db = db
	r.cfgMgr = cm
	r.logger = finalLog
	r.maint = mw
	r.ifSvc = ifSvc
	r.transitionLocked(domain.AppStateRunning)
	r.mu.Unlock()

	r.publishHealth("running", &dbHealth, nil)
	finalLog.Info("startup", "backend lifecycle running")
	return nil
}

// Run starts the backend, waits until ctx is canceled (or RequestShutdown is called),
// then executes bounded graceful shutdown using a fresh shutdown context.
func (r *Runner) Run(ctx context.Context) error {
	if err := r.Start(ctx); err != nil {
		return err
	}
	r.mu.Lock()
	cancel := r.stopCancel
	r.mu.Unlock()

	<-ctx.Done()
	if cancel != nil {
		cancel()
	}

	timeout := 10 * time.Second
	if cm := r.ConfigManager(); cm != nil {
		timeout = cm.Current().Config.ShutdownTimeout()
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), timeout)
	defer shutdownCancel()
	return r.Shutdown(shutdownCtx)
}

// RequestShutdown triggers cancellation of the running backend idempotently (safe before Start).
func (r *Runner) RequestShutdown() {
	r.mu.Lock()
	r.shutdownRequested = true
	cancel := r.stopCancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Shutdown drains maintenance, runs a bounded final PASSIVE checkpoint, and closes DB + lockfile.
// Unlike a rigid sync.Once, if stopping maintenance or closing the DB times out, Shutdown leaves
// the runner in DRAINING (not falsely STOPPED) so a subsequent Shutdown(freshCtx) retry can finish
// cleanup cleanly (LIFE-01). Repeated/concurrent calls after completion are idempotent no-ops.
func (r *Runner) Shutdown(ctx context.Context) error {
	r.shutdownMu.Lock()
	defer r.shutdownMu.Unlock()

	r.mu.Lock()
	r.shutdownRequested = true
	if r.state == domain.AppStateStopped {
		r.mu.Unlock()
		return nil
	}
	if r.state == domain.AppStateInit {
		r.state = domain.AppStateStopped
		r.mu.Unlock()
		r.publishHealth("stopped", nil, nil)
		return nil
	}
	if r.state == domain.AppStateRunning || r.state == domain.AppStateStarting {
		r.transitionLocked(domain.AppStateDraining)
	}
	cancel := r.stopCancel
	mw := r.maint
	ifSvc := r.ifSvc
	db := r.db
	log := r.logger
	ifSvcAlreadyDone := r.ifSvcStopped
	maintAlreadyDone := r.maintStopped
	dbAlreadyDone := r.dbClosed
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	if ifSvc != nil && !ifSvcAlreadyDone {
		if err := ifSvc.Stop(ctx); err != nil {
			r.publishIncompleteShutdown(err, log)
			return err
		}
		r.mu.Lock()
		r.ifSvcStopped = true
		r.mu.Unlock()
	}

	if mw != nil && !maintAlreadyDone {
		if err := mw.Stop(ctx); err != nil {
			r.publishIncompleteShutdown(err, log)
			return err
		}
		r.mu.Lock()
		r.maintStopped = true
		r.mu.Unlock()
	}

	if db != nil && !dbAlreadyDone {
		_, _ = db.CheckpointPassive(ctx) // best-effort; Close enforces drain/lock invariants
		if err := db.Close(ctx); err != nil {
			r.publishIncompleteShutdown(err, log)
			return err
		}
		r.mu.Lock()
		r.dbClosed = true
		r.db = nil
		r.mu.Unlock()
	}

	r.mu.Lock()
	r.transitionLocked(domain.AppStateStopped)
	r.mu.Unlock()

	r.publishHealth("stopped", nil, nil)
	if log != nil {
		log.Info("shutdown", "graceful shutdown complete")
	}
	return nil
}

func (r *Runner) publishIncompleteShutdown(err error, log *diag.Logger) {
	var domErr *domain.ErrorInfo
	if !errors.As(err, &domErr) {
		domErr = domain.NewError(domain.ErrInternal, "SHUTDOWN_INCOMPLETE", "graceful shutdown incomplete; retry cleanup", err)
	}
	r.publishHealth("draining_incomplete", nil, domErr)
	if log != nil {
		log.LogError(diag.LevelWarn, "shutdown", "shutdown incomplete; resources remain owned", err)
	}
}

func (r *Runner) transitionLocked(to domain.AppState) bool {
	if !domain.CanTransitionAppState(r.state, to) {
		return false
	}
	r.state = to
	return true
}

func (r *Runner) publishHealth(startupStatus string, dbHealth *DBHealthInfo, lastErr *domain.ErrorInfo) {
	r.mu.Lock()
	st := r.state
	cm := r.cfgMgr
	mw := r.maint
	ifSvc := r.ifSvc
	r.mu.Unlock()

	var rev domain.PolicyRevision
	var pending []string
	if cm != nil {
		cs := cm.Current()
		rev = cs.Revision
		pending = cs.PendingRestart
	}
	var ms MaintenanceStatus
	if mw != nil {
		ms = mw.Status()
	}
	var ifStatus *InterfaceServiceStatus
	if ifSvc != nil {
		is := ifSvc.Status()
		ifStatus = &is
	}
	snap := &HealthSnapshot{
		Role:                  r.opts.Bootstrap.Role,
		Version:               r.opts.Version,
		ProcessInstanceID:     r.instanceID,
		State:                 st,
		StartupStatus:         startupStatus,
		PolicyRevision:        rev,
		PendingRestart:        pending,
		DB:                    dbHealth,
		Interfaces:            ifStatus,
		Maintenance:           ms,
		UnimplementedServices: defaultUnimplementedServices(r.opts.Bootstrap.Role, ifSvc != nil),
		LastError:             lastErr.Clone(),
		UpdatedAt:             r.now().UTC(),
	}
	r.health.Store(snap)
}

// decodePrefsPatch strictly converts flat SQLite app_settings entries (key -> JSON value)
// into a typed ConfigPatch. Unknown or type-mismatched entries fail startup safely.
func decodePrefsPatch(raw map[string]json.RawMessage) (*ConfigPatch, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var p ConfigPatch
	for k, v := range raw {
		switch strings.TrimSpace(k) {
		case "logging.level":
			s, err := decStr(v, k)
			if err != nil {
				return nil, err
			}
			ensureLogging(&p)
			p.Logging.Level = &s
		case "proxy.enabled":
			b, err := decBool(v, k)
			if err != nil {
				return nil, err
			}
			ensureProxy(&p)
			p.Proxy.Enabled = &b
		case "proxy.max_sessions":
			n, err := decInt(v, k)
			if err != nil {
				return nil, err
			}
			ensureProxy(&p)
			p.Proxy.MaxSessions = &n
		case "network.strict_bind":
			b, err := decBool(v, k)
			if err != nil {
				return nil, err
			}
			ensureNetwork(&p)
			p.Network.StrictBind = &b
		case "network.allow_fallback":
			b, err := decBool(v, k)
			if err != nil {
				return nil, err
			}
			ensureNetwork(&p)
			p.Network.AllowFallback = &b
		case "network.allow_bulk_on_metered":
			b, err := decBool(v, k)
			if err != nil {
				return nil, err
			}
			ensureNetwork(&p)
			p.Network.AllowBulkOnMetered = &b
		case "probe.enabled":
			b, err := decBool(v, k)
			if err != nil {
				return nil, err
			}
			if p.Probe == nil {
				p.Probe = &ProbeConfigPatch{}
			}
			p.Probe.Enabled = &b
		case "monitoring.passive_sample_interval_ms":
			n, err := decInt(v, k)
			if err != nil {
				return nil, err
			}
			if p.Monitoring == nil {
				p.Monitoring = &MonitoringConfigPatch{}
			}
			p.Monitoring.PassiveSampleIntervalMs = &n
		case "retention.wal_checkpoint_interval_seconds":
			n, err := decInt(v, k)
			if err != nil {
				return nil, err
			}
			if p.Retention == nil {
				p.Retention = &RetentionConfigPatch{}
			}
			p.Retention.WALCheckpointIntervalSeconds = &n
		default:
			return nil, invalidCfg("UNSUPPORTED_PERSISTED_PREF", "unsupported persisted preference key: "+strconv.Quote(k))
		}
	}
	return &p, nil
}

func decStr(raw json.RawMessage, key string) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", invalidCfg("INVALID_PERSISTED_TYPE", "persisted preference must be string: "+key)
	}
	return s, nil
}

func decBool(raw json.RawMessage, key string) (bool, error) {
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, invalidCfg("INVALID_PERSISTED_TYPE", "persisted preference must be bool: "+key)
	}
	return b, nil
}

func decInt(raw json.RawMessage, key string) (int, error) {
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, invalidCfg("INVALID_PERSISTED_TYPE", "persisted preference must be integer: "+key)
	}
	return n, nil
}
