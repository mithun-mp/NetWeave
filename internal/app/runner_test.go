package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

type fakeDB struct {
	mu             sync.Mutex
	prefs          map[string]json.RawMessage
	healthErr      error
	loadPrefsErr   error
	checkpointErr  error
	checkpointInfo CheckpointInfo
	pruneErr       error
	closeErr       error
	closeCalls     int
	checkpointCnt  atomic.Int32
	pruneCnt       atomic.Int32
	order          *[]string
}

func (f *fakeDB) HealthCheck(context.Context) (DBHealthInfo, error) {
	if f.healthErr != nil {
		return DBHealthInfo{}, f.healthErr
	}
	return DBHealthInfo{
		Role:          RoleDesktop,
		SQLiteVersion: "3.54.1",
		SchemaVersion: 2,
		TableCount:    10,
		JournalMode:   "wal",
		Synchronous:   2,
		ForeignKeys:   1,
		IntegrityOK:   true,
		ForeignKeyOK:  true,
	}, nil
}

func (f *fakeDB) LoadPreferences(context.Context) (map[string]json.RawMessage, int64, error) {
	if f.loadPrefsErr != nil {
		return nil, 0, f.loadPrefsErr
	}
	return f.prefs, 1, nil
}

func (f *fakeDB) CheckpointPassive(context.Context) (CheckpointInfo, error) {
	f.checkpointCnt.Add(1)
	if f.checkpointErr != nil {
		return CheckpointInfo{}, f.checkpointErr
	}
	return f.checkpointInfo, nil
}

func (f *fakeDB) PruneRetention(context.Context, RetentionParams) (RetentionResult, error) {
	f.pruneCnt.Add(1)
	if f.pruneErr != nil {
		return RetentionResult{}, f.pruneErr
	}
	return RetentionResult{MetricsDeleted: 2, DiagDeleted: 1, TransfersDeleted: 0}, nil
}

func (f *fakeDB) Close(context.Context) error {
	f.mu.Lock()
	f.closeCalls++
	if f.order != nil {
		*f.order = append(*f.order, "db_close")
	}
	f.mu.Unlock()
	return f.closeErr
}

func TestRunnerLifecycleHealthAndPreferences(t *testing.T) {
	var logBuf bytes.Buffer
	fdb := &fakeDB{
		prefs: map[string]json.RawMessage{
			"logging.level":      json.RawMessage(`"debug"`),
			"proxy.max_sessions": json.RawMessage(`64`),
		},
	}
	r, err := NewRunner(RunnerOptions{
		Version:   "v0.1.0-dev",
		Bootstrap: BootstrapConfig{Role: RoleDesktop, AppDataDir: t.TempDir(), CreateIfMissing: true},
		Env:       map[string]string{"NETWEAVE_LOG_LEVEL": "info"}, // env overrides persisted debug
		LogWriter: &logBuf,
		OpenDB:    func(context.Context, BootstrapConfig) (DBHandle, error) { return fdb, nil },
	})
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}
	if r.State() != domain.AppStateInit || r.InstanceID().Validate() != nil {
		t.Fatalf("unexpected init state: %s id=%q", r.State(), r.InstanceID())
	}

	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if r.State() != domain.AppStateRunning {
		t.Fatalf("expected RUNNING, got %s", r.State())
	}
	// Verify two-stage config precedence: persisted 64 applied, env "info" beat persisted "debug".
	cfg := r.ConfigManager().Current().Config
	if cfg.Proxy.MaxSessions != 64 || cfg.Logging.Level != "info" {
		t.Fatalf("precedence mismatch: max=%d lvl=%q", cfg.Proxy.MaxSessions, cfg.Logging.Level)
	}

	// Health snapshot is deeply immutable and marks unimplemented engines honestly.
	h := r.Health()
	if h.UnimplementedServices["netintel_registry"] != "not_initialized" || h.UnimplementedServices["desktop_ui"] != "not_initialized" {
		t.Fatalf("unimplemented services misreported: %+v", h.UnimplementedServices)
	}
	h.UnimplementedServices["netintel_registry"] = "mutated"
	if r.Health().UnimplementedServices["netintel_registry"] != "not_initialized" {
		t.Fatal("mutating Health snapshot affected Runner")
	}

	// Duplicate Start rejected.
	if err := r.Start(context.Background()); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("duplicate Start should fail, got %v", err)
	}

	// Concurrent/idempotent Shutdown.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if r.State() != domain.AppStateStopped || fdb.closeCalls != 1 {
		t.Fatalf("expected STOPPED with 1 close call, got state=%s closes=%d", r.State(), fdb.closeCalls)
	}
}

func TestRunnerStartupRollbacks(t *testing.T) {
	openErr := domain.NewError(domain.ErrResourceExhausted, "DB_LOCKED", "locked", nil)
	cases := []struct {
		name      string
		cancelCtx bool
		openErr   error
		db        *fakeDB
	}{
		{"canceled ctx", true, nil, &fakeDB{}},
		{"open fail", false, openErr, nil},
		{"health fail", false, nil, &fakeDB{healthErr: errors.New("bad pragma")}},
		{"load prefs fail", false, nil, &fakeDB{loadPrefsErr: errors.New("io")}},
		{"unknown persisted pref", false, nil, &fakeDB{prefs: map[string]json.RawMessage{"bogus.key": json.RawMessage(`1`)}}},
		{"bad persisted type", false, nil, &fakeDB{prefs: map[string]json.RawMessage{"proxy.max_sessions": json.RawMessage(`"nope"`)}}},
		{"invalid merged config", false, nil, &fakeDB{prefs: map[string]json.RawMessage{"network.strict_bind": json.RawMessage(`true`), "network.allow_fallback": json.RawMessage(`true`)}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.cancelCtx {
				var c context.CancelFunc
				ctx, c = context.WithCancel(ctx)
				c()
			}
			r, err := NewRunner(RunnerOptions{
				Bootstrap: BootstrapConfig{Role: RoleReceiver, AppDataDir: t.TempDir(), CreateIfMissing: true},
				OpenDB: func(context.Context, BootstrapConfig) (DBHandle, error) {
					if tc.openErr != nil {
						return nil, tc.openErr
					}
					return tc.db, nil
				},
			})
			if err != nil {
				t.Fatalf("NewRunner: %v", err)
			}
			if err := r.Start(ctx); err == nil {
				t.Fatalf("expected startup failure for %s", tc.name)
			}
			if r.State() != domain.AppStateStopped {
				t.Fatalf("expected STOPPED after rollback, got %s", r.State())
			}
			if tc.db != nil && !tc.cancelCtx && tc.db.closeCalls != 1 {
				t.Fatalf("expected DB rolled back (closed once), got %d", tc.db.closeCalls)
			}
		})
	}
}

func TestRunnerRunAndMaintenanceWorker(t *testing.T) {
	fdb := &fakeDB{
		checkpointInfo: CheckpointInfo{Busy: 1, LogFrames: 10, CheckpointedFrames: 4},
	}
	mw := newMaintenanceWorker(fdb, nil, RetentionConfig{
		Metric300sDays:               30,
		TerminalTransferDays:         30,
		WALCheckpointIntervalSeconds: 60,
	}, nil, nil)
	mw.RunOnce(context.Background())
	st := mw.Status()
	if st.Runs != 1 || st.LastCheckpointComplete || st.LastCheckpointRemain != 6 || st.LastMetricsDeleted != 2 {
		t.Fatalf("unexpected maintenance status: %+v", st)
	}
	// Error branches.
	fdb.checkpointErr = errors.New("busy")
	fdb.pruneErr = errors.New("disk full")
	mw.RunOnce(context.Background())
	if mw.Status().LastErrorCode != "RETENTION_FAILED" {
		t.Fatalf("expected RETENTION_FAILED, got %q", mw.Status().LastErrorCode)
	}

	// End-to-end Run() exits cleanly on context cancellation.
	r, err := NewRunner(RunnerOptions{
		Bootstrap: BootstrapConfig{Role: RoleReceiver, AppDataDir: t.TempDir(), CreateIfMissing: true},
		OpenDB:    func(context.Context, BootstrapConfig) (DBHandle, error) { return &fakeDB{}, nil },
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.Run(runCtx)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("Run returned error on clean cancel: %v", err)
	}
	if r.State() != domain.AppStateStopped {
		t.Fatalf("expected STOPPED, got %s", r.State())
	}
}

func TestRunnerShutdownTimeoutThenRetryAndBeforeStart(t *testing.T) {
	// Shutdown before Start prevents subsequent Start from launching maintenance worker.
	rPre, err := NewRunner(RunnerOptions{
		Bootstrap: BootstrapConfig{Role: RoleDesktop, AppDataDir: t.TempDir(), CreateIfMissing: true},
		OpenDB:    func(context.Context, BootstrapConfig) (DBHandle, error) { return &fakeDB{}, nil },
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if err := rPre.Shutdown(context.Background()); err != nil || rPre.State() != domain.AppStateStopped {
		t.Fatalf("Shutdown before Start failed: state=%s err=%v", rPre.State(), err)
	}
	if err := rPre.Start(context.Background()); !errors.Is(err, domain.ErrCanceled) {
		t.Fatalf("Start after Shutdown must fail with ErrCanceled, got %v", err)
	}

	// LIFE-01: Shutdown timeout leaves state DRAINING and allows retry to finish cleanly.
	fdb := &fakeDB{closeErr: domain.NewError(domain.ErrTimeout, "DB_DRAIN_TIMEOUT", "blocked", nil)}
	r, err := NewRunner(RunnerOptions{
		Bootstrap: BootstrapConfig{Role: RoleDesktop, AppDataDir: t.TempDir(), CreateIfMissing: true},
		OpenDB:    func(context.Context, BootstrapConfig) (DBHandle, error) { return fdb, nil },
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := r.Shutdown(context.Background()); !errors.Is(err, domain.ErrTimeout) {
		t.Fatalf("expected ErrTimeout on blocked close, got %v", err)
	}
	if r.State() != domain.AppStateDraining || r.Health().StartupStatus != "draining_incomplete" {
		t.Fatalf("expected DRAINING/draining_incomplete, got state=%s status=%q", r.State(), r.Health().StartupStatus)
	}
	// Clear blocker and retry Shutdown -> transitions cleanly to STOPPED.
	fdb.mu.Lock()
	fdb.closeErr = nil
	fdb.mu.Unlock()
	if err := r.Shutdown(context.Background()); err != nil {
		t.Fatalf("retry Shutdown failed: %v", err)
	}
	if r.State() != domain.AppStateStopped {
		t.Fatalf("expected STOPPED after retry Shutdown, got %s", r.State())
	}
}

func TestRunnerConcurrentStartAndShutdown(t *testing.T) {
	r, err := NewRunner(RunnerOptions{
		Bootstrap: BootstrapConfig{Role: RoleReceiver, AppDataDir: t.TempDir(), CreateIfMissing: true},
		OpenDB:    func(context.Context, BootstrapConfig) (DBHandle, error) { return &fakeDB{}, nil },
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = r.Start(context.Background())
	}()
	go func() {
		defer wg.Done()
		time.Sleep(time.Millisecond)
		r.RequestShutdown()
		_ = r.Shutdown(context.Background())
	}()
	wg.Wait()
	if r.State() != domain.AppStateStopped {
		// Ensure final cleanup completes deterministically regardless of interleaving.
		if err := r.Shutdown(context.Background()); err != nil {
			t.Fatalf("final Shutdown failed: %v", err)
		}
	}
	if r.State() != domain.AppStateStopped {
		t.Fatalf("expected final STOPPED, got %s", r.State())
	}
}
