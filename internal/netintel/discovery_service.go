package netintel

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/domain"
)

// BatchProvider is the consumer-owned interface adapted from platform.Discoverer.
type BatchProvider interface {
	Discover(ctx context.Context) DiscoveryBatch
}

// HardwareStore is the optional consumer-owned persistence boundary adapted from internal/store.
type HardwareStore interface {
	ListHardware(ctx context.Context) ([]KnownHardwareRecord, error)
	UpsertHardware(ctx context.Context, cand PersistCandidate) error
	RetireHardware(ctx context.Context, hwID string, retiredAt time.Time) error
}

// DiscoveryServiceConfig controls bounded polling, timeouts, and backoff.
type DiscoveryServiceConfig struct {
	PollInterval    time.Duration
	DiscoverTimeout time.Duration
	MaxBackoff      time.Duration
	Now             func() time.Time
}

// DiscoveryService owns the single bounded continuous discovery loop (hot-plug via polling).
// It guarantees zero overlapping enumerations, backoff on failure, and clean cancellation.
type DiscoveryService struct {
	provider BatchProvider
	registry *Registry
	store    HardwareStore
	poll     time.Duration
	timeout  time.Duration
	maxBack  time.Duration
	now      func() time.Time

	running   atomic.Bool
	cycleMu   sync.Mutex // guarantees zero overlapping Discover/Reconcile calls
	mu        sync.Mutex
	cancel    context.CancelFunc
	lastErr   string
	persistOK uint64
	persistEr uint64
	wg        sync.WaitGroup
}

// NewDiscoveryService validates dependencies and constructs a bounded DiscoveryService.
func NewDiscoveryService(provider BatchProvider, registry *Registry, hwStore HardwareStore, cfg DiscoveryServiceConfig) (*DiscoveryService, error) {
	if provider == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_PROVIDER", "discovery service requires non-nil BatchProvider", nil)
	}
	if registry == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_REGISTRY", "discovery service requires non-nil Registry", nil)
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 5 * time.Second
	}
	if cfg.DiscoverTimeout <= 0 {
		cfg.DiscoverTimeout = 4 * time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 30 * time.Second
	}
	if cfg.MaxBackoff < cfg.PollInterval {
		cfg.MaxBackoff = cfg.PollInterval
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	return &DiscoveryService{
		provider: provider,
		registry: registry,
		store:    hwStore,
		poll:     cfg.PollInterval,
		timeout:  cfg.DiscoverTimeout,
		maxBack:  cfg.MaxBackoff,
		now:      cfg.Now,
	}, nil
}

// Registry returns the underlying authoritative Registry.
func (s *DiscoveryService) Registry() *Registry {
	return s.registry
}

// Start loads optional known hardware records, runs an initial discovery cycle, and launches
// the single bounded polling loop. Temporary discovery failures degrade status honestly rather
// than aborting startup.
func (s *DiscoveryService) Start(parentCtx context.Context) error {
	if !s.running.CompareAndSwap(false, true) {
		return nil
	}
	if s.store != nil {
		loadCtx, loadCancel := context.WithTimeout(parentCtx, s.timeout)
		known, err := s.store.ListHardware(loadCtx)
		loadCancel()
		if err != nil {
			s.mu.Lock()
			s.lastErr = "hardware_load_failed"
			s.mu.Unlock()
		} else {
			s.registry.SetKnownHardware(known)
		}
	}

	ctx, cancel := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()

	// Initial discovery executes before returning so callers immediately observe live state.
	_ = s.RunOnce(ctx)

	s.wg.Add(1)
	go s.loop(ctx)
	return nil
}

// Stop cancels discovery, waits for any in-flight cycle to finish, and closes notifications.
func (s *DiscoveryService) Stop(ctx context.Context) error {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		s.registry.Close()
		s.running.Store(false)
		return nil
	case <-ctx.Done():
		return domain.NewError(domain.ErrTimeout, "DISCOVERY_STOP_TIMEOUT", "discovery service did not stop before deadline", ctx.Err())
	}
}

// RunOnce executes one bounded, non-overlapping discovery + reconciliation + optional persistence pass.
func (s *DiscoveryService) RunOnce(ctx context.Context) ReconcileOutcome {
	s.cycleMu.Lock()
	defer s.cycleMu.Unlock()

	if ctx.Err() != nil {
		out, _ := s.registry.Reconcile(DiscoveryBatch{
			ObservedAt: s.now().UTC(),
			Status:     DiscoveryCanceled,
			Err:        ctx.Err(),
		})
		return out
	}

	dCtx, cancel := context.WithTimeout(ctx, s.timeout)
	batch := s.provider.Discover(dCtx)
	cancel()
	if batch.ObservedAt.IsZero() {
		batch.ObservedAt = s.now().UTC()
	}
	if batch.Err != nil && batch.Status == "" {
		if ctx.Err() != nil {
			batch.Status = DiscoveryCanceled
		} else {
			batch.Status = DiscoveryFailed
		}
	}

	out, err := s.registry.Reconcile(batch)
	if err != nil {
		s.mu.Lock()
		s.lastErr = "reconcile_failed"
		s.mu.Unlock()
		return out
	}

	if s.store != nil && len(out.PersistCandidates) > 0 {
		s.applyPersistence(ctx, out.PersistCandidates)
	}
	return out
}

func (s *DiscoveryService) applyPersistence(ctx context.Context, cands []PersistCandidate) {
	for _, c := range cands {
		if ctx.Err() != nil {
			return
		}
		pCtx, pCancel := context.WithTimeout(ctx, s.timeout)
		var err error
		if c.Action == PersistRetire {
			err = s.store.RetireHardware(pCtx, c.HWID, c.ObservedAt)
		} else {
			err = s.store.UpsertHardware(pCtx, c)
		}
		pCancel()

		s.mu.Lock()
		if err != nil {
			s.persistEr++
			s.lastErr = "hardware_persist_failed"
			s.mu.Unlock()
			continue
		}
		s.persistOK++
		s.mu.Unlock()

		if c.Action == PersistUpsert {
			// Apply ONLY if runtime generation has not moved on since reconciliation.
			s.registry.ApplyPersistenceResult(c.InterfaceID, c.Generation, c.HWID, c.Confidence)
		}
	}
}

// PersistenceCounts returns (succeeded, failed) hardware persistence operation counters.
func (s *DiscoveryService) PersistenceCounts() (okCount, errCount uint64, lastErr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persistOK, s.persistEr, s.lastErr
}

func (s *DiscoveryService) loop(ctx context.Context) {
	defer s.wg.Done()
	defer s.running.Store(false)

	delay := s.poll
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.RunOnce(ctx)
			snap := s.registry.Snapshot()
			if snap.ConsecutiveFailures > 0 {
				delay *= 2
				if delay > s.maxBack {
					delay = s.maxBack
				}
			} else {
				delay = s.poll
			}
			timer.Reset(delay)
		}
	}
}
