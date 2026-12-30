package netintel

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/domain"
)

// ProbeDialer is the narrow consumer-owned boundary adapted from platform.SocketBinder / ScopedResolver.
type ProbeDialer interface {
	ProbeTCP(ctx context.Context, ref PathRef, ep ProbeEndpoint, timeout time.Duration) (latency time.Duration, evidence string, err error)
}

// ProbeServiceConfig defines bounded active probe scheduling (MOD-06).
// Controlled reachability defaults: 1s interval, 1.5s timeout, max 2 overlapping per path/endpoint.
type ProbeServiceConfig struct {
	Enabled          bool
	Endpoints        []ProbeEndpoint
	PolicyRevision   domain.PolicyRevision
	Interval         time.Duration
	MeteredInterval  time.Duration
	Timeout          time.Duration
	MaxOverlap       int
	MaxGlobalWorkers int
	Now              func() time.Time
}

// ProbeService schedules bounded, generation-fenced active TCP probes across eligible paths.
// When disabled or lacking authorized endpoints, zero probes are sent (zero external traffic!).
type ProbeService struct {
	registry *Registry
	store    *ProbeStore
	dialer   ProbeDialer
	cfg      ProbeServiceConfig
	now      func() time.Time

	sem      chan struct{}
	seq      atomic.Uint64
	running  atomic.Bool
	mu       sync.Mutex
	inFlight map[probeKey]int
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// NewProbeService validates authorized endpoints and bounds before creating ProbeService.
func NewProbeService(reg *Registry, store *ProbeStore, dialer ProbeDialer, cfg ProbeServiceConfig) (*ProbeService, error) {
	if reg == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_REGISTRY", "probe service requires non-nil Registry", nil)
	}
	if store == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_PROBE_STORE", "probe service requires non-nil ProbeStore", nil)
	}
	if cfg.Enabled && dialer == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_PROBE_DIALER", "enabled probe service requires non-nil ProbeDialer", nil)
	}
	if len(cfg.Endpoints) > maxConfiguredEndpoints {
		return nil, domain.NewError(domain.ErrInvalidConfig, "TOO_MANY_ENDPOINTS", "configured probe endpoints exceed maximum cap (8)", nil)
	}
	validated := make([]ProbeEndpoint, len(cfg.Endpoints))
	seenID := make(map[string]bool, len(cfg.Endpoints))
	for i, ep := range cfg.Endpoints {
		cp := ep
		if err := cp.Validate(); err != nil {
			return nil, err
		}
		if seenID[cp.ID] {
			return nil, domain.NewError(domain.ErrInvalidConfig, "DUP_ENDPOINT_ID", "duplicate probe endpoint ID", nil)
		}
		seenID[cp.ID] = true
		validated[i] = cp
	}
	cfg.Endpoints = validated
	if cfg.PolicyRevision == 0 {
		cfg.PolicyRevision = 1
	}
	if cfg.Interval <= 0 {
		cfg.Interval = time.Second
	}
	if cfg.MeteredInterval <= 0 {
		cfg.MeteredInterval = 5 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 1500 * time.Millisecond
	}
	if cfg.MaxOverlap <= 0 {
		cfg.MaxOverlap = 2
	}
	if cfg.MaxGlobalWorkers <= 0 {
		cfg.MaxGlobalWorkers = 8
	}
	now := cfg.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &ProbeService{
		registry: reg,
		store:    store,
		dialer:   dialer,
		cfg:      cfg,
		now:      now,
		sem:      make(chan struct{}, cfg.MaxGlobalWorkers),
		inFlight: make(map[probeKey]int),
	}, nil
}

// Store returns the authoritative ProbeStore.
func (s *ProbeService) Store() *ProbeStore { return s.store }

// Start launches the single bounded probe scheduler loop if Enabled && len(Endpoints) > 0.
func (s *ProbeService) Start(parentCtx context.Context) error {
	if !s.cfg.Enabled || len(s.cfg.Endpoints) == 0 {
		return nil // honest idle/waiting-for-configuration state; zero network traffic
	}
	if !s.running.CompareAndSwap(false, true) {
		return nil
	}
	ctx, cancel := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()

	s.wg.Add(1)
	go s.loop(ctx)
	return nil
}

// Stop stops scheduling new probes and drains all active workers up to ctx's deadline.
func (s *ProbeService) Stop(ctx context.Context) error {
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
		return domain.NewError(domain.ErrTimeout, "PROBE_STOP_TIMEOUT", "probe service did not drain before deadline", ctx.Err())
	}
}

// DispatchOnce triggers one bounded non-overlapping scheduling pass across eligible paths.
func (s *ProbeService) DispatchOnce(ctx context.Context) {
	if !s.cfg.Enabled || len(s.cfg.Endpoints) == 0 || ctx.Err() != nil {
		return
	}
	snap := s.registry.SnapshotAt(s.now().UTC())
	activeRefs := make(map[domain.InterfaceID]domain.InterfaceGeneration, len(snap.Interfaces))
	activeEPs := make(map[string]bool, len(s.cfg.Endpoints))
	for _, ep := range s.cfg.Endpoints {
		activeEPs[ep.ID] = true
	}

	for _, ri := range snap.Interfaces {
		if ri.State == domain.IfaceStateRemoved {
			continue
		}
		activeRefs[ri.ID] = ri.Generation
		// Preliminary probe eligibility: fresh, eligible state, non-uncertain (does NOT require prior health!).
		if ri.State != domain.IfaceStateEligible || ri.Uncertain || ri.Freshness != FreshnessFresh {
			continue
		}
		for _, ep := range s.cfg.Endpoints {
			s.tryLaunch(ctx, ri, ep)
		}
	}
	s.store.Prune(activeRefs, activeEPs)
}

func (s *ProbeService) tryLaunch(ctx context.Context, ri RuntimeInterface, ep ProbeEndpoint) {
	k := probeKey{id: ri.ID, endpointID: ep.ID, probeType: ProbeTypeTCP}
	seq := s.seq.Add(1)
	now := s.now().UTC()

	s.mu.Lock()
	if s.inFlight[k] >= s.cfg.MaxOverlap {
		s.mu.Unlock()
		s.store.Record(ProbeSample{
			ProcessInstance: ri.ProcessInstance,
			InterfaceID:     ri.ID,
			Generation:      ri.Generation,
			EndpointID:      ep.ID,
			ProbeType:       ProbeTypeTCP,
			PolicyRevision:  s.cfg.PolicyRevision,
			Seq:             seq,
			StartedAt:       now,
			CompletedAt:     now,
			Outcome:         OutcomeBudgetSkipped,
			Evidence:        "max_overlap_reached",
		}, ri.Generation, s.cfg.PolicyRevision)
		return
	}
	select {
	case s.sem <- struct{}{}:
		s.inFlight[k]++
		s.mu.Unlock()
	default:
		s.mu.Unlock()
		s.store.Record(ProbeSample{
			ProcessInstance: ri.ProcessInstance,
			InterfaceID:     ri.ID,
			Generation:      ri.Generation,
			EndpointID:      ep.ID,
			ProbeType:       ProbeTypeTCP,
			PolicyRevision:  s.cfg.PolicyRevision,
			Seq:             seq,
			StartedAt:       now,
			CompletedAt:     now,
			Outcome:         OutcomeBudgetSkipped,
			Evidence:        "global_worker_cap_reached",
		}, ri.Generation, s.cfg.PolicyRevision)
		return
	}

	ref := PathRef{
		ProcessInstance: ri.ProcessInstance,
		InterfaceID:     ri.ID,
		Generation:      ri.Generation,
	}
	policyRev := s.cfg.PolicyRevision

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			s.inFlight[k]--
			if s.inFlight[k] <= 0 {
				delete(s.inFlight, k)
			}
			s.mu.Unlock()
			<-s.sem
		}()

		pCtx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
		started := s.now().UTC()
		lat, ev, err := s.dialer.ProbeTCP(pCtx, ref, ep, s.cfg.Timeout)
		completed := s.now().UTC()
		cancel()

		kind := classifyProbeError(ctx, err)
		var latMs *float64
		if kind == OutcomeOK {
			ms := float64(lat.Microseconds()) / 1000.0
			latMs = &ms
		}

		// Revalidate current runtime generation before accepting result!
		curRI, vErr := s.registry.Lookup(ref.InterfaceID, ref.Generation)
		if vErr != nil {
			return // stale generation — discard silently!
		}
		s.store.Record(ProbeSample{
			ProcessInstance: ref.ProcessInstance,
			InterfaceID:     ref.InterfaceID,
			Generation:      ref.Generation,
			EndpointID:      ep.ID,
			ProbeType:       ProbeTypeTCP,
			PolicyRevision:  policyRev,
			Seq:             seq,
			StartedAt:       started,
			CompletedAt:     completed,
			Outcome:         kind,
			LatencyMs:       latMs,
			Evidence:        ev,
		}, curRI.Generation, policyRev)
	}()
}

func (s *ProbeService) loop(ctx context.Context) {
	defer s.wg.Done()
	defer s.running.Store(false)

	s.DispatchOnce(ctx)
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.DispatchOnce(ctx)
		}
	}
}

func classifyProbeError(parentCtx context.Context, err error) ProbeOutcomeKind {
	if err == nil {
		return OutcomeOK
	}
	if parentCtx.Err() != nil || errors.Is(err, domain.ErrCanceled) {
		return OutcomeCanceled
	}
	switch {
	case errors.Is(err, domain.ErrTimeout):
		return OutcomeTimeout
	case errors.Is(err, domain.ErrStaleInterface):
		return OutcomeStaleInterface
	case errors.Is(err, domain.ErrPolicyRejected):
		return OutcomePolicyRejected
	case errors.Is(err, domain.ErrUnsupportedCapability):
		return OutcomeBindUnsupported
	case errors.Is(err, domain.ErrDNSFailure):
		return OutcomeDNSFailed
	case errors.Is(err, domain.ErrBindFailed):
		return OutcomeRefused
	default:
		return OutcomeEndpointUnavailable
	}
}
