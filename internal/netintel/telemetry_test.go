package netintel

import (
	"context"
	"errors"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

func TestCalculateRateBpsVectors(t *testing.T) {
	// ATV-01: prev=1,000,000 B, cur=2,250,000 B, dt=1.0s -> 10,000,000 bps.
	bps, d, rst := CalculateRateBps(1_000_000, 2_250_000, time.Second)
	if rst || bps == nil || d != 1_250_000 || math.Abs(*bps-10_000_000) > 1e-6 {
		t.Fatalf("ATV-01 mismatch: bps=%v delta=%d reset=%v", bps, d, rst)
	}
	// ATV-02: counter reset (cur < prev) -> nil, reset=true.
	bps, _, rst = CalculateRateBps(5_000_000, 120_000, time.Second)
	if !rst || bps != nil {
		t.Fatalf("ATV-02 mismatch: bps=%v reset=%v", bps, rst)
	}
	// ATV-03: zero/negative elapsed -> nil, no divide-by-zero.
	if bps, _, _ := CalculateRateBps(100, 200, 0); bps != nil {
		t.Fatalf("ATV-03 zero dt must return nil, got %v", *bps)
	}
	if bps, _, _ := CalculateRateBps(100, 200, -time.Second); bps != nil {
		t.Fatalf("negative dt must return nil, got %v", *bps)
	}
	// Zero traffic -> 0.0 bps (NOT nil!).
	bps, d, rst = CalculateRateBps(500, 500, 2*time.Second)
	if rst || bps == nil || *bps != 0 || d != 0 {
		t.Fatalf("zero traffic mismatch: bps=%v d=%d rst=%v", bps, d, rst)
	}
	// Irregular interval (2.5s): 1,250,000 B -> 4,000,000 bps.
	bps, _, _ = CalculateRateBps(0, 1_250_000, 2500*time.Millisecond)
	if bps == nil || math.Abs(*bps-4_000_000) > 1e-6 {
		t.Fatalf("irregular interval mismatch: %v", bps)
	}
}

func TestTelemetryStoreGenerationResetStaleAndBounds(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	ts, err := NewTelemetryStore(TelemetryStoreOptions{
		ProcessInstance: "proc_t1",
		StaleAfter:      3 * time.Second,
		MaxSampleGap:    30 * time.Second,
		MaxBaselines:    2,
		Now:             func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewTelemetryStore: %v", err)
	}

	active := map[domain.InterfaceID]domain.InterfaceGeneration{"if_1": 1}
	s1 := CounterSample{
		ProcessInstance: "proc_t1",
		InterfaceID:     "if_1",
		Generation:      1,
		PersistentHWID:  "hw_1",
		CounterSource:   "windows-mib-if-row2",
		CounterWidth:    "64-bit",
		ObservedAt:      now,
		MonotonicNs:     0,
		RxBytes:         u64Ptr(1_000_000),
		TxBytes:         u64Ptr(500_000),
		RxLinkSpeedBps:  u64Ptr(1_000_000_000),
		TxLinkSpeedBps:  u64Ptr(1_000_000_000),
	}
	// 1. First sample establishes baseline -> throughput is nil (unknown), no rollup yet.
	if rollups := ts.Ingest([]CounterSample{s1}, active); len(rollups) != 0 {
		t.Fatalf("baseline sample must not emit rollup: %+v", rollups)
	}
	if got := ts.Snapshot().Interfaces[0]; got.ObservedRxBps != nil || got.ObservedTxBps != nil {
		t.Fatalf("first sample throughput must be nil: %+v", got)
	}

	// 2. Second sample +1s -> ATV-01 10 Mbps RX & 4 Mbps TX + rollup emitted.
	s2 := s1
	s2.ObservedAt = now.Add(time.Second)
	s2.MonotonicNs = int64(time.Second)
	s2.RxBytes = u64Ptr(2_250_000)
	s2.TxBytes = u64Ptr(1_000_000)
	rollups := ts.Ingest([]CounterSample{s2}, active)
	if len(rollups) != 1 || *rollups[0].RxBytesSum != 1_250_000 || *rollups[0].TxBytesSum != 500_000 {
		t.Fatalf("expected valid rollup, got %+v", rollups)
	}
	it := ts.Snapshot().Interfaces[0]
	if it.ObservedRxBps == nil || math.Abs(*it.ObservedRxBps-10_000_000) > 1e-6 || math.Abs(*it.ObservedTxBps-4_000_000) > 1e-6 {
		t.Fatalf("throughput mismatch: %+v", it)
	}

	// 3. Snapshot deep-copy isolation.
	snap := ts.Snapshot()
	*snap.Interfaces[0].ObservedRxBps = 999
	if *ts.Snapshot().Interfaces[0].ObservedRxBps == 999 {
		t.Fatal("snapshot mutation leaked into TelemetryStore")
	}

	// 4. Counter reset -> nil throughput, ResetCount incremented, re-baselined.
	s3 := s2
	s3.ObservedAt = now.Add(2 * time.Second)
	s3.MonotonicNs = int64(2 * time.Second)
	s3.RxBytes = u64Ptr(100)
	ts.Ingest([]CounterSample{s3}, active)
	if got := ts.Snapshot().Interfaces[0]; got.ObservedRxBps != nil || got.ResetCount != 1 {
		t.Fatalf("counter reset mismatch: %+v", got)
	}

	// 5. Stale evaluation.
	if stSnap := ts.SnapshotAt(now.Add(10 * time.Second)); stSnap.Interfaces[0].Freshness != FreshnessStale {
		t.Fatalf("expected stale freshness, got %s", stSnap.Interfaces[0].Freshness)
	}

	// 6. Generation change discards stale sample & clears old baseline.
	active2 := map[domain.InterfaceID]domain.InterfaceGeneration{"if_1": 2}
	sStale := s3
	sStale.ObservedAt = now.Add(3 * time.Second)
	sStale.MonotonicNs = int64(3 * time.Second)
	ts.Ingest([]CounterSample{sStale}, active2)
	if len(ts.Snapshot().Interfaces) != 0 {
		t.Fatalf("stale generation sample must be discarded and old baseline pruned")
	}

	// 7. Foreign process instance ignored.
	sForeign := s3
	sForeign.ProcessInstance = "proc_other"
	sForeign.Generation = 2
	ts.Ingest([]CounterSample{sForeign}, active2)
	if len(ts.Snapshot().Interfaces) != 0 {
		t.Fatal("foreign process sample must be ignored")
	}

	// 8. Source change prevents cross-source delta calculation.
	sNew := s3
	sNew.Generation = 2
	sNew.ObservedAt = now.Add(4 * time.Second)
	sNew.MonotonicNs = int64(4 * time.Second)
	sNew.RxBytes = u64Ptr(200)
	ts.Ingest([]CounterSample{sNew}, active2)
	sDiffSrc := sNew
	sDiffSrc.CounterSource = "linux-netlink-stats32"
	sDiffSrc.ObservedAt = now.Add(5 * time.Second)
	sDiffSrc.MonotonicNs = int64(5 * time.Second)
	sDiffSrc.RxBytes = u64Ptr(900)
	ts.Ingest([]CounterSample{sDiffSrc}, active2)
	if ts.Snapshot().Interfaces[0].ObservedRxBps != nil {
		t.Fatal("source change must reset baseline without computing delta")
	}

	// 9. Long gap (> MaxSampleGap) does not compute misleading average rate.
	sGap := sDiffSrc
	sGap.ObservedAt = now.Add(60 * time.Second)
	sGap.MonotonicNs = int64(60 * time.Second)
	sGap.RxBytes = u64Ptr(10_000)
	ts.Ingest([]CounterSample{sGap}, active2)
	if ts.Snapshot().Interfaces[0].ObservedRxBps != nil {
		t.Fatal("long gap must not compute throughput")
	}

	// 10. TEL-01: out-of-order / older monotonic timestamp must NOT overwrite newer baseline.
	sOlder := sGap
	sOlder.ObservedAt = now.Add(10 * time.Second)
	sOlder.MonotonicNs = int64(10 * time.Second)
	sOlder.RxBytes = u64Ptr(1)
	ts.Ingest([]CounterSample{sOlder}, active2)
	if ts.Snapshot().Interfaces[0].ObservedAt != sGap.ObservedAt {
		t.Fatal("older monotonic sample overwrote newer telemetry snapshot")
	}
}

type fakeCounterProvider struct {
	mu      sync.Mutex
	active  atomic.Int32
	maxConc atomic.Int32
	fn      func(ctx context.Context, snap RegistrySnapshot) ([]CounterSample, error)
}

func (f *fakeCounterProvider) Collect(ctx context.Context, snap RegistrySnapshot) ([]CounterSample, error) {
	cur := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		m := f.maxConc.Load()
		if cur <= m || f.maxConc.CompareAndSwap(m, cur) {
			break
		}
	}
	return f.fn(ctx, snap)
}

type fullMetricSink struct{}

func (fullMetricSink) SubmitRollups([]MetricRollup) bool { return false }

func TestTelemetryServiceLifecycleAndDropAccounting(t *testing.T) {
	before := runtime.NumGoroutine()
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	defer reg.Close()
	eth := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth}})
	ifID := reg.Snapshot().Interfaces[0].ID
	reg.ApplyPersistenceResult(ifID, 1, "hw_1", IdentityPermMACBus)

	ts, _ := NewTelemetryStore(TelemetryStoreOptions{ProcessInstance: "proc_test_1"})
	var step atomic.Int64
	prov := &fakeCounterProvider{
		fn: func(_ context.Context, snap RegistrySnapshot) ([]CounterSample, error) {
			n := step.Add(1)
			if n == 3 {
				return nil, errors.New("temp counter failure")
			}
			it := snap.Interfaces[0]
			rx := uint64(n * 1_000_000)
			return []CounterSample{{
				ProcessInstance: it.ProcessInstance,
				InterfaceID:     it.ID,
				Generation:      it.Generation,
				PersistentHWID:  it.PersistentHWID,
				CounterSource:   "mock64",
				CounterWidth:    "64-bit",
				ObservedAt:      now.Add(time.Duration(n) * time.Second),
				MonotonicNs:     n * int64(time.Second),
				RxBytes:         &rx,
			}}, nil
		},
	}

	svc, err := NewTelemetryService(reg, prov, ts, fullMetricSink{}, TelemetryServiceConfig{
		SampleInterval: 20 * time.Millisecond,
		SampleTimeout:  500 * time.Millisecond,
		MaxBackoff:     80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewTelemetryService: %v", err)
	}
	if svc.Store() != ts {
		t.Fatal("Store() mismatch")
	}

	ctx, cancel := context.WithCancel(context.Background())
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Run overlapping SampleOnce calls concurrently to verify cycleMu prevents overlap.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.SampleOnce(ctx)
		}()
	}
	wg.Wait()
	if prov.maxConc.Load() != 1 {
		t.Fatalf("overlapping sampling detected: maxConc=%d", prov.maxConc.Load())
	}

	okCnt, errCnt, dropped := svc.Stats()
	if okCnt < 2 || errCnt == 0 || dropped == 0 {
		t.Fatalf("expected ok>=2 err>=1 dropped>=1, got ok=%d err=%d dropped=%d", okCnt, errCnt, dropped)
	}

	cancel()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer stopCancel()
	if err := svc.Stop(stopCtx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	for i := 0; i < 20 && runtime.NumGoroutine() > before+1; i++ {
		runtime.Gosched()
		time.Sleep(5 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > before+1 {
		t.Fatalf("possible goroutine leak: before=%d after=%d", before, got)
	}
}
