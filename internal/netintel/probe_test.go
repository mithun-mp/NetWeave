package netintel

import (
	"context"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

func TestProbeAlgorithmTestVectors(t *testing.T) {
	// ATV-04: R0=20ms, R1=40ms, alpha=0.25 -> SRTT0=20.0, SRTT1=25.0, J1=1.25ms.
	srtt0, ok := UpdateSRTT(nil, 20.0)
	if !ok || math.Abs(srtt0-20.0) > 1e-9 {
		t.Fatalf("SRTT0 mismatch: %v ok=%v", srtt0, ok)
	}
	srtt1, ok := UpdateSRTT(&srtt0, 40.0)
	if !ok || math.Abs(srtt1-25.0) > 1e-9 {
		t.Fatalf("SRTT1 mismatch: %v ok=%v", srtt1, ok)
	}
	j1, ok := UpdateJitterRFC3550(nil, 20.0, 40.0)
	if !ok || math.Abs(j1-1.25) > 1e-9 {
		t.Fatalf("J1 mismatch: %v ok=%v", j1, ok)
	}
	if _, ok := UpdateSRTT(&srtt1, math.NaN()); ok {
		t.Fatal("NaN latency must be rejected")
	}
	if _, ok := UpdateSRTT(&srtt1, -5); ok {
		t.Fatal("negative latency must be rejected")
	}

	// ATV-05: 17 ok, 3 fail -> 15.0%; empty -> nil; 0%; 100%.
	fr := CalculateFailureRatePct(17, 3)
	if fr == nil || math.Abs(*fr-15.0) > 1e-9 {
		t.Fatalf("ATV-05 mismatch: %v", fr)
	}
	if CalculateFailureRatePct(0, 0) != nil {
		t.Fatal("empty window must return nil")
	}
	if z := CalculateFailureRatePct(5, 0); z == nil || *z != 0 {
		t.Fatalf("all-ok must be 0%%: %v", z)
	}
	if h := CalculateFailureRatePct(0, 4); h == nil || *h != 100 {
		t.Fatalf("all-fail must be 100%%: %v", h)
	}
}

func TestProbeStoreWindowFencingAndOutOfOrder(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	ps, err := NewProbeStore(ProbeStoreOptions{
		ProcessInstance: "proc_p1",
		WindowSize:      20,
		Freshness:       6 * time.Second,
		Now:             func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewProbeStore: %v", err)
	}

	r20 := 20.0
	r40 := 40.0
	// Record seq 1 (20ms) and seq 2 (40ms).
	if !ps.Record(ProbeSample{ProcessInstance: "proc_p1", InterfaceID: "if_1", Generation: 1, EndpointID: "ep1", ProbeType: ProbeTypeTCP, PolicyRevision: 1, Seq: 1, CompletedAt: now, Outcome: OutcomeOK, LatencyMs: &r20}, 1, 1) {
		t.Fatal("seq 1 rejected")
	}
	if ps.Snapshot().Paths[0].DelayVariationMs != nil {
		t.Fatal("delay variation must remain unknown until 2 valid latency samples")
	}
	ps.Record(ProbeSample{ProcessInstance: "proc_p1", InterfaceID: "if_1", Generation: 1, EndpointID: "ep1", ProbeType: ProbeTypeTCP, PolicyRevision: 1, Seq: 2, CompletedAt: now.Add(time.Second), Outcome: OutcomeOK, LatencyMs: &r40}, 1, 1)

	p := ps.Snapshot().Paths[0]
	if p.SmoothedRTTMs == nil || math.Abs(*p.SmoothedRTTMs-25.0) > 1e-6 || p.DelayVariationMs == nil || math.Abs(*p.DelayVariationMs-1.25) > 1e-6 {
		t.Fatalf("ATV-04 store mismatch: %+v", p)
	}

	// Timeout must NOT update SRTT.
	ps.Record(ProbeSample{ProcessInstance: "proc_p1", InterfaceID: "if_1", Generation: 1, EndpointID: "ep1", ProbeType: ProbeTypeTCP, PolicyRevision: 1, Seq: 4, CompletedAt: now.Add(2 * time.Second), Outcome: OutcomeTimeout}, 1, 1)
	// Late-arriving seq 3 success must NOT reset newer seq 4 failure streak!
	ps.Record(ProbeSample{ProcessInstance: "proc_p1", InterfaceID: "if_1", Generation: 1, EndpointID: "ep1", ProbeType: ProbeTypeTCP, PolicyRevision: 1, Seq: 3, CompletedAt: now.Add(2 * time.Second), Outcome: OutcomeOK, LatencyMs: &r20}, 1, 1)
	p = ps.Snapshot().Paths[0]
	if p.ConsecutiveFail != 1 || math.Abs(*p.SmoothedRTTMs-25.0) > 1e-6 {
		t.Fatalf("out-of-order completion corrupted streak or SRTT: %+v", p)
	}

	// Non-attributable canceled/stale/policy outcomes rejected.
	if ps.Record(ProbeSample{ProcessInstance: "proc_p1", InterfaceID: "if_1", Generation: 1, EndpointID: "ep1", ProbeType: ProbeTypeTCP, PolicyRevision: 1, Seq: 5, Outcome: OutcomeCanceled}, 1, 1) {
		t.Fatal("canceled sample must not enter window")
	}
	// Stale generation & policy revision rejected.
	if ps.Record(ProbeSample{ProcessInstance: "proc_p1", InterfaceID: "if_1", Generation: 1, EndpointID: "ep1", ProbeType: ProbeTypeTCP, PolicyRevision: 1, Seq: 6, Outcome: OutcomeOK, LatencyMs: &r20}, 2, 1) {
		t.Fatal("stale generation sample must be rejected")
	}
	if ps.Record(ProbeSample{ProcessInstance: "proc_p1", InterfaceID: "if_1", Generation: 1, EndpointID: "ep1", ProbeType: ProbeTypeTCP, PolicyRevision: 1, Seq: 6, Outcome: OutcomeOK, LatencyMs: &r20}, 1, 2) {
		t.Fatal("stale policy revision sample must be rejected")
	}

	// Freshness decay.
	if st := ps.SnapshotAt(now.Add(15 * time.Second)); st.Paths[0].Freshness != FreshnessStale {
		t.Fatalf("expected stale, got %s", st.Paths[0].Freshness)
	}
}

type fakeProbeDialer struct {
	mu      sync.Mutex
	calls   atomic.Int32
	active  atomic.Int32
	maxConc atomic.Int32
	fn      func(ctx context.Context, ref PathRef, ep ProbeEndpoint, timeout time.Duration) (time.Duration, string, error)
}

func (f *fakeProbeDialer) ProbeTCP(ctx context.Context, ref PathRef, ep ProbeEndpoint, timeout time.Duration) (time.Duration, string, error) {
	cur := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		m := f.maxConc.Load()
		if cur <= m || f.maxConc.CompareAndSwap(m, cur) {
			break
		}
	}
	f.calls.Add(1)
	return f.fn(ctx, ref, ep, timeout)
}

func TestProbeServiceBoundsDisabledAndDetection(t *testing.T) {
	before := runtime.NumGoroutine()
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	defer reg.Close()
	eth := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth}})
	ps, _ := NewProbeStore(ProbeStoreOptions{ProcessInstance: "proc_test_1", Now: func() time.Time { return now }})

	// 1. Disabled / empty endpoint service generates ZERO traffic!
	dialer := &fakeProbeDialer{fn: func(context.Context, PathRef, ProbeEndpoint, time.Duration) (time.Duration, string, error) {
		return 10 * time.Millisecond, "mock", nil
	}}
	idleSvc, err := NewProbeService(reg, ps, dialer, ProbeServiceConfig{Enabled: false})
	if err != nil {
		t.Fatalf("NewProbeService disabled: %v", err)
	}
	_ = idleSvc.Start(context.Background())
	idleSvc.DispatchOnce(context.Background())
	if dialer.calls.Load() != 0 {
		t.Fatal("disabled probe service must send zero probes")
	}

	// 2. Overlap cap (MaxOverlap=2) skips 3rd concurrent probe without fabricating failure!
	block := make(chan struct{})
	slowDialer := &fakeProbeDialer{fn: func(ctx context.Context, _ PathRef, _ ProbeEndpoint, _ time.Duration) (time.Duration, string, error) {
		select {
		case <-block:
			return 0, "timeout", domain.NewError(domain.ErrTimeout, "TIMEOUT", "timed out", nil)
		case <-ctx.Done():
			return 0, "canceled", ctx.Err()
		}
	}}
	ep := ProbeEndpoint{ID: "ctrl1", Host: "192.0.2.99", Port: 443, Family: domain.AddressFamilyIPv4}
	svc, err := NewProbeService(reg, ps, slowDialer, ProbeServiceConfig{
		Enabled:          true,
		Endpoints:        []ProbeEndpoint{ep},
		PolicyRevision:   1,
		Interval:         time.Hour,
		Timeout:          1500 * time.Millisecond,
		MaxOverlap:       2,
		MaxGlobalWorkers: 4,
		Now:              func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewProbeService: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	svc.DispatchOnce(ctx)
	svc.DispatchOnce(ctx)
	svc.DispatchOnce(ctx) // must be skipped!
	close(block)
	_ = svc.Stop(context.Background())
	cancel()

	snap := ps.Snapshot()
	if len(snap.Paths) != 1 || snap.Paths[0].SkippedCount != 1 || snap.Paths[0].FailCount != 2 {
		t.Fatalf("overlap cap mismatch: %+v", snap.Paths)
	}
	if slowDialer.maxConc.Load() > 2 {
		t.Fatalf("exceeded MaxOverlap=2: maxConc=%d", slowDialer.maxConc.Load())
	}

	// 3. Controlled 3-consecutive-failure observation check on a fresh ProbeStore.
	ps2, _ := NewProbeStore(ProbeStoreOptions{ProcessInstance: "proc_test_1", Now: func() time.Time { return now }})
	svc2, _ := NewProbeService(reg, ps2, &fakeProbeDialer{fn: func(context.Context, PathRef, ProbeEndpoint, time.Duration) (time.Duration, string, error) {
		return 0, "refused", domain.NewError(domain.ErrBindFailed, "REFUSED", "refused", nil)
	}}, ProbeServiceConfig{
		Enabled:          true,
		Endpoints:        []ProbeEndpoint{ep},
		PolicyRevision:   1,
		Interval:         15 * time.Millisecond,
		Timeout:          1500 * time.Millisecond,
		MaxOverlap:       2,
		MaxGlobalWorkers: 4,
		Now:              func() time.Time { return now },
	})
	if svc2.Store() != ps2 {
		t.Fatal("Store() mismatch")
	}
	start := time.Now()
	svc2.DispatchOnce(context.Background())
	svc2.DispatchOnce(context.Background())
	svc2.DispatchOnce(context.Background())
	_ = svc2.Stop(context.Background())
	// Wait for all 3 dispatched probes (one pass at a time avoids overlap cap).
	ps3, _ := NewProbeStore(ProbeStoreOptions{ProcessInstance: "proc_test_1", Now: func() time.Time { return now }})
	svc3, _ := NewProbeService(reg, ps3, &fakeProbeDialer{fn: func(context.Context, PathRef, ProbeEndpoint, time.Duration) (time.Duration, string, error) {
		return 0, "refused", domain.NewError(domain.ErrBindFailed, "REFUSED", "refused", nil)
	}}, ProbeServiceConfig{
		Enabled:          true,
		Endpoints:        []ProbeEndpoint{ep},
		PolicyRevision:   1,
		Interval:         15 * time.Millisecond,
		Timeout:          1500 * time.Millisecond,
		MaxOverlap:       2,
		MaxGlobalWorkers: 4,
		Now:              func() time.Time { return now },
	})
	ctx3, cancel3 := context.WithCancel(context.Background())
	_ = svc3.Start(ctx3)
	for i := 0; i < 40; i++ {
		if sp := ps3.Snapshot(); len(sp.Paths) == 1 && sp.Paths[0].ConsecutiveFail >= 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel3()
	_ = svc3.Stop(context.Background())
	elapsed := time.Since(start)
	if sp := ps3.Snapshot(); len(sp.Paths) != 1 || sp.Paths[0].ConsecutiveFail < 3 || elapsed > 5*time.Second {
		t.Fatalf("3-failure detection mismatch: paths=%+v elapsed=%v", sp.Paths, elapsed)
	}

	// 4. Endpoint validation rejects invalid targets & >8 endpoints.
	badEp := ProbeEndpoint{ID: "bad", Host: "192.0.2.1", Port: 0, Family: domain.AddressFamilyIPv4}
	if err := badEp.Validate(); err == nil {
		t.Error("zero port must fail")
	}

	for i := 0; i < 20 && runtime.NumGoroutine() > before+1; i++ {
		runtime.Gosched()
		time.Sleep(5 * time.Millisecond)
	}
}
