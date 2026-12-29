package app

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/diag"
	"netweave.local/netweave/internal/domain"
)

// CheckpointInfo mirrors store.CheckpointResult without coupling internal/app to internal/store.
type CheckpointInfo struct {
	Busy               int
	LogFrames          int
	CheckpointedFrames int
}

// RetentionParams defines bounded cleanup cutoffs computed by MaintenanceWorker.
type RetentionParams struct {
	MetricCutoffUTC   string
	DiagCutoffUTC     string
	TransferCutoffUTC string
	BatchLimit        int
}

// RetentionResult summarizes deleted expired records (never recoverable transfers).
type RetentionResult struct {
	MetricsDeleted   int64
	DiagDeleted      int64
	TransfersDeleted int64
}

// MaintenanceDB is the minimal consumer-owned database boundary for MaintenanceWorker.
type MaintenanceDB interface {
	CheckpointPassive(ctx context.Context) (CheckpointInfo, error)
	PruneRetention(ctx context.Context, p RetentionParams) (RetentionResult, error)
}

// MaintenanceWorker runs bounded, non-overlapping PASSIVE WAL checkpoints and retention cleanup.
type MaintenanceWorker struct {
	db       MaintenanceDB
	logger   *diag.Logger
	interval time.Duration
	cfg      RetentionConfig
	now      func() time.Time
	onStatus func(MaintenanceStatus)

	running atomic.Bool
	mu      sync.Mutex
	status  MaintenanceStatus
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func newMaintenanceWorker(
	db MaintenanceDB,
	logger *diag.Logger,
	cfg RetentionConfig,
	now func() time.Time,
	onStatus func(MaintenanceStatus),
) *MaintenanceWorker {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	interval := time.Duration(cfg.WALCheckpointIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = 60 * time.Second
	}
	return &MaintenanceWorker{
		db:       db,
		logger:   logger,
		interval: interval,
		cfg:      cfg,
		now:      now,
		onStatus: onStatus,
	}
}

// Start launches the single bounded maintenance goroutine. Duplicate Start calls are ignored.
func (mw *MaintenanceWorker) Start(parentCtx context.Context) {
	if mw == nil || !mw.running.CompareAndSwap(false, true) {
		return
	}
	ctx, cancel := context.WithCancel(parentCtx)
	mw.mu.Lock()
	mw.cancel = cancel
	mw.mu.Unlock()
	mw.wg.Add(1)
	go mw.loop(ctx)
}

// Stop cancels the maintenance loop and waits for any active run to exit cleanly.
func (mw *MaintenanceWorker) Stop(ctx context.Context) error {
	if mw == nil || !mw.running.Load() {
		return nil
	}
	mw.mu.Lock()
	cancel := mw.cancel
	mw.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		mw.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return domain.NewError(domain.ErrTimeout, "MAINT_STOP_TIMEOUT", "maintenance worker did not stop before deadline", ctx.Err())
	}
}

// Status returns a value copy of the latest MaintenanceStatus.
func (mw *MaintenanceWorker) Status() MaintenanceStatus {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	return mw.status
}

func (mw *MaintenanceWorker) loop(ctx context.Context) {
	defer mw.wg.Done()
	defer mw.running.Store(false)

	ticker := time.NewTicker(mw.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			mw.RunOnce(ctx)
		}
	}
}

// RunOnce executes one serialized checkpoint + bounded retention pass.
func (mw *MaintenanceWorker) RunOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	now := mw.now().UTC()
	st := mw.Status()
	st.Runs++
	st.LastRunAt = now
	st.LastErrorCode = ""

	ck, err := mw.db.CheckpointPassive(runCtx)
	if err != nil {
		st.LastErrorCode = "CHECKPOINT_FAILED"
		st.LastCheckpointComplete = false
		if mw.logger != nil {
			mw.logger.LogError(diag.LevelWarn, "maintenance_checkpoint", "PASSIVE WAL checkpoint failed", err)
		}
	} else {
		st.LastCheckpointBusy = ck.Busy
		rem := ck.LogFrames - ck.CheckpointedFrames
		if rem < 0 {
			rem = 0
		}
		st.LastCheckpointRemain = rem
		st.LastCheckpointComplete = ck.Busy == 0 && rem == 0
		if !st.LastCheckpointComplete && mw.logger != nil {
			mw.logger.Warn("maintenance_checkpoint", "WAL checkpoint incomplete")
		}
	}

	if runCtx.Err() == nil {
		params := RetentionParams{
			MetricCutoffUTC:   now.Add(-time.Duration(mw.cfg.Metric300sDays) * 24 * time.Hour).Format(time.RFC3339Nano),
			DiagCutoffUTC:     now.Add(-time.Duration(mw.cfg.TerminalTransferDays) * 24 * time.Hour).Format(time.RFC3339Nano),
			TransferCutoffUTC: now.Add(-time.Duration(mw.cfg.TerminalTransferDays) * 24 * time.Hour).Format(time.RFC3339Nano),
			BatchLimit:        500,
		}
		res, pErr := mw.db.PruneRetention(runCtx, params)
		if pErr != nil {
			st.LastErrorCode = "RETENTION_FAILED"
			if mw.logger != nil {
				mw.logger.LogError(diag.LevelWarn, "maintenance_retention", "retention cleanup failed", pErr)
			}
		} else {
			st.LastMetricsDeleted = res.MetricsDeleted
			st.LastDiagDeleted = res.DiagDeleted
			st.LastTransfersDeleted = res.TransfersDeleted
		}
	}

	mw.mu.Lock()
	mw.status = st
	mw.mu.Unlock()
	if mw.onStatus != nil {
		mw.onStatus(st)
	}
}
