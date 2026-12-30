package netintel

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/domain"
)

// CounterBatchProvider is the consumer-owned interface adapted from platform.CounterReader.
type CounterBatchProvider interface {
	Collect(ctx context.Context, snapshot RegistrySnapshot) ([]CounterSample, error)
}

// MetricSink is the optional bounded, lossy telemetry persistence boundary (MOD-20).
type MetricSink interface {
	SubmitRollups(batch []MetricRollup) bool
}

// TelemetryServiceConfig configures bounded periodic passive counter sampling.
type TelemetryServiceConfig struct {
	SampleInterval time.Duration
	SampleTimeout  time.Duration
	MaxBackoff     time.Duration
}

// TelemetryService owns the single bounded passive sampling loop (MOD-05).
// It guarantees zero overlapping collections, backoff on failure, and clean retryable shutdown.
type TelemetryService struct {
	registry *Registry
	provider CounterBatchProvider
	store    *TelemetryStore
	sink     MetricSink
	interval time.Duration
	timeout  time.Duration
	maxBack  time.Duration

	running   atomic.Bool
	cycleMu   sync.Mutex
	mu        sync.Mutex
	cancel    context.CancelFunc
	samplesOK uint64
	samplesEr uint64
	dropped   uint64
	wg        sync.WaitGroup
}

// NewTelemetryService validates dependencies and creates a bounded TelemetryService.
func NewTelemetryService(reg *Registry, prov CounterBatchProvider, ts *TelemetryStore, sink MetricSink, cfg TelemetryServiceConfig) (*TelemetryService, error) {
	if reg == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_REGISTRY", "telemetry service requires non-nil Registry", nil)
	}
	if prov == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_COUNTER_PROVIDER", "telemetry service requires non-nil CounterBatchProvider", nil)
	}
	if ts == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_TELEMETRY_STORE", "telemetry service requires non-nil TelemetryStore", nil)
	}
	if cfg.SampleInterval <= 0 {
		cfg.SampleInterval = time.Second
	}
	if cfg.SampleTimeout <= 0 {
		cfg.SampleTimeout = 2 * time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 15 * time.Second
	}
	if cfg.MaxBackoff < cfg.SampleInterval {
		cfg.MaxBackoff = cfg.SampleInterval
	}
	return &TelemetryService{
		registry: reg,
		provider: prov,
		store:    ts,
		sink:     sink,
		interval: cfg.SampleInterval,
		timeout:  cfg.SampleTimeout,
		maxBack:  cfg.MaxBackoff,
	}, nil
}

// Store returns the owning TelemetryStore.
func (s *TelemetryService) Store() *TelemetryStore { return s.store }

// Start performs an initial baseline collection and launches the bounded periodic loop.
func (s *TelemetryService) Start(parentCtx context.Context) error {
	if !s.running.CompareAndSwap(false, true) {
		return nil
	}
	ctx, cancel := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()

	s.SampleOnce(ctx)

	s.wg.Add(1)
	go s.loop(ctx)
	return nil
}

// Stop cancels sampling and waits up to ctx's deadline for any active pass to finish.
func (s *TelemetryService) Stop(ctx context.Context) error {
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
		s.running.Store(false)
		return nil
	case <-ctx.Done():
		return domain.NewError(domain.ErrTimeout, "TELEMETRY_STOP_TIMEOUT", "telemetry service did not stop before deadline", ctx.Err())
	}
}

// SampleOnce executes one serialized, bounded passive counter sample pass.
func (s *TelemetryService) SampleOnce(ctx context.Context) bool {
	s.cycleMu.Lock()
	defer s.cycleMu.Unlock()

	if ctx.Err() != nil {
		return false
	}
	regSnap := s.registry.Snapshot()
	if len(regSnap.Interfaces) == 0 {
		return true
	}

	cCtx, cancel := context.WithTimeout(ctx, s.timeout)
	samples, err := s.provider.Collect(cCtx, regSnap)
	cancel()
	if err != nil {
		s.mu.Lock()
		s.samplesEr++
		s.mu.Unlock()
		return false
	}

	// Re-read current active generations to discard any sample racing with interface replacement.
	postSnap := s.registry.Snapshot()
	active := make(map[domain.InterfaceID]domain.InterfaceGeneration, len(postSnap.Interfaces))
	for _, it := range postSnap.Interfaces {
		if it.State != domain.IfaceStateRemoved {
			active[it.ID] = it.Generation
		}
	}

	rollups := s.store.Ingest(samples, active)
	s.mu.Lock()
	s.samplesOK++
	s.mu.Unlock()

	if s.sink != nil && len(rollups) > 0 {
		if !s.sink.SubmitRollups(rollups) {
			s.mu.Lock()
			s.dropped += uint64(len(rollups))
			s.mu.Unlock()
		}
	}
	return true
}

// Stats returns (samplesOK, samplesFailed, rollupsDropped).
func (s *TelemetryService) Stats() (okCount, errCount, dropped uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.samplesOK, s.samplesEr, s.dropped
}

func (s *TelemetryService) loop(ctx context.Context) {
	defer s.wg.Done()
	defer s.running.Store(false)

	delay := s.interval
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if s.SampleOnce(ctx) {
				delay = s.interval
			} else {
				delay *= 2
				if delay > s.maxBack {
					delay = s.maxBack
				}
			}
			timer.Reset(delay)
		}
	}
}
