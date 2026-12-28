package store

import (
	"context"
	"sync"
	"sync/atomic"

	"netweave.local/netweave/internal/domain"
)

type writeTask struct {
	ctx  context.Context
	fn   func(context.Context) error
	done chan error // buffered(1): writer never blocks if caller cancels early
}

// writer serializes all mutating database operations and checkpoints on a single goroutine
// with separate bounded queues for correctness-critical vs. lossy telemetry writes.
type writer struct {
	criticalCh  chan writeTask
	telemetryCh chan writeTask
	stopCh      chan struct{}

	mu         sync.RWMutex
	accepting  bool
	stopOnce   sync.Once
	wg         sync.WaitGroup
	droppedTel atomic.Uint64
	admitted   atomic.Uint64
	completed  atomic.Uint64
}

func newWriter(criticalCap, telemetryCap int) *writer {
	w := &writer{
		criticalCh:  make(chan writeTask, criticalCap),
		telemetryCh: make(chan writeTask, telemetryCap),
		stopCh:      make(chan struct{}),
		accepting:   true,
	}
	w.wg.Add(1)
	go w.loop()
	return w
}

// submitCritical enqueues a correctness-critical write with context-aware backpressure.
// Once admitted to the queue, a caller cancellation returns a context error noting that
// commit outcome may be uncertain if execution had already begun (reconcile via read-back).
func (w *writer) submitCritical(ctx context.Context, fn func(context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	task := writeTask{
		ctx:  ctx,
		fn:   fn,
		done: make(chan error, 1),
	}

	w.mu.RLock()
	if !w.accepting {
		w.mu.RUnlock()
		return errStoreClosed()
	}
	select {
	case w.criticalCh <- task:
		w.admitted.Add(1)
		w.mu.RUnlock()
	case <-ctx.Done():
		w.mu.RUnlock()
		return translateError("DB_QUEUE_CANCEL", "canceled waiting for critical write queue", ctx.Err())
	case <-w.stopCh:
		w.mu.RUnlock()
		return errStoreClosed()
	}

	select {
	case err := <-task.done:
		return err
	case <-ctx.Done():
		return domain.NewErrorWithRetry(
			domain.ErrTimeout,
			"DB_UNCERTAIN_COMMIT",
			"caller context ended after write admission; commit outcome uncertain",
			false,
			ctx.Err(),
		)
	}
}

// trySubmitTelemetry enqueues a lossy telemetry batch without blocking.
// Returns false and increments DroppedTelemetry when saturated or closed.
func (w *writer) trySubmitTelemetry(fn func(context.Context) error) bool {
	task := writeTask{
		ctx:  context.Background(),
		fn:   fn,
		done: nil, // fire-and-forget lossy queue
	}
	w.mu.RLock()
	if !w.accepting {
		w.mu.RUnlock()
		return false
	}
	select {
	case w.telemetryCh <- task:
		w.admitted.Add(1)
		w.mu.RUnlock()
		return true
	default:
		w.mu.RUnlock()
		w.droppedTel.Add(1)
		return false
	}
}

// close stops accepting new work and waits for queued tasks to drain, bounded by ctx.
// If ctx expires before the writer goroutine exits, close returns ErrTimeout explicitly so
// callers know shutdown drain is incomplete (do not drop ownership prematurely!).
func (w *writer) close(ctx context.Context) error {
	w.stopOnce.Do(func() {
		w.mu.Lock()
		w.accepting = false
		close(w.stopCh)
		w.mu.Unlock()
	})
	if ctx == nil {
		w.wg.Wait()
		return nil
	}
	done := make(chan struct{})
	go func() {
		w.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return translateError("DB_DRAIN_TIMEOUT", "writer drain exceeded shutdown deadline", ctx.Err())
	}
}

// loop enforces bounded-bias fair scheduling: prioritizes critical writes while checking
// one telemetry task after every 4 consecutive critical tasks so neither class starves.
func (w *writer) loop() {
	defer w.wg.Done()
	criticalStreak := 0
	for {
		// Fair turn for telemetry after 4 consecutive critical tasks.
		if criticalStreak >= 4 {
			select {
			case t := <-w.telemetryCh:
				w.execTask(t)
				criticalStreak = 0
				continue
			default:
				criticalStreak = 0
			}
		}

		// Prefer critical tasks whenever ready.
		select {
		case t := <-w.criticalCh:
			w.execTask(t)
			criticalStreak++
			continue
		default:
		}

		select {
		case t := <-w.criticalCh:
			w.execTask(t)
			criticalStreak++
		case t := <-w.telemetryCh:
			w.execTask(t)
			criticalStreak = 0
		case <-w.stopCh:
			w.drain()
			return
		}
	}
}

func (w *writer) drain() {
	for {
		select {
		case t := <-w.criticalCh:
			w.execTask(t)
		default:
			for {
				select {
				case t := <-w.telemetryCh:
					w.execTask(t)
				default:
					return
				}
			}
		}
	}
}

func (w *writer) execTask(t writeTask) {
	// Skip tasks whose caller already canceled before execution began (critical only).
	if t.done != nil && t.ctx.Err() != nil {
		t.done <- translateError("DB_TASK_CANCELED", "write canceled before execution", t.ctx.Err())
		return
	}
	err := t.fn(t.ctx)
	w.completed.Add(1)
	if t.done != nil {
		t.done <- err
	}
}
