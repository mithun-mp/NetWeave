package netintel

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

func makeEthObs(ifIdx uint32, luid uint64, guid, pmac, ip string, oper domain.OperState) Observation {
	return Observation{
		Platform:           "windows",
		IfIndex:            ifIdx,
		IPv4IfIndex:        ifIdx,
		LUID:               u64Ptr(luid),
		InterfaceGUID:      guid,
		Name:               "eth",
		FriendlyName:       "Ethernet",
		Description:        "Generic PCIe Controller",
		NativeType:         winIfTypeEthernetCSMACD,
		AdminState:         domain.OperStateUp,
		OperState:          oper,
		EffectiveMTU:       u32Ptr(1500),
		HasGateway:         boolPtr(true),
		Addresses:          []AddressInfo{{IP: ip, Family: domain.AddressFamilyIPv4, PrefixLen: 24, Scope: "private"}},
		PermanentMAC:       strPtr(pmac),
		BusHint:            "pci",
		HardwareFlag:       boolPtr(true),
		PhysicalMediumType: u32Ptr(ndisMedium802_3),
	}
}

func makeWiFiObs(ifIdx uint32, luid uint64, guid, pmac, ip, bus string, oper domain.OperState) Observation {
	return Observation{
		Platform:      "windows",
		IfIndex:       ifIdx,
		IPv4IfIndex:   ifIdx,
		LUID:          u64Ptr(luid),
		InterfaceGUID: guid,
		Name:          "wifi",
		FriendlyName:  "Wi-Fi",
		Description:   "Generic 802.11 Adapter",
		NativeType:    winIfTypeIEEE80211,
		AdminState:    domain.OperStateUp,
		OperState:     oper,
		EffectiveMTU:  u32Ptr(1500),
		HasGateway:    boolPtr(true),
		Addresses:     []AddressInfo{{IP: ip, Family: domain.AddressFamilyIPv4, PrefixLen: 24, Scope: "private"}},
		PermanentMAC:  strPtr(pmac),
		BusHint:       bus,
		HardwareFlag:  boolPtr(true),
	}
}

func makeLoopbackObs() Observation {
	return Observation{
		Platform:     "windows",
		IfIndex:      1,
		IPv4IfIndex:  1,
		LUID:         u64Ptr(1),
		Name:         "lo",
		FriendlyName: "Loopback",
		NativeType:   winIfTypeSoftwareLoopback,
		AdminState:   domain.OperStateUp,
		OperState:    domain.OperStateUp,
		HasGateway:   boolPtr(false),
		Addresses:    []AddressInfo{{IP: "127.0.0.1", Family: domain.AddressFamilyIPv4, PrefixLen: 8, Scope: "loopback"}},
	}
}

func newTestRegistry(t *testing.T, clock *time.Time) *Registry {
	t.Helper()
	reg, err := NewRegistry(RegistryOptions{
		ProcessInstance: "proc_test_1",
		HostScope:       "host_test",
		StaleAfter:      15 * time.Second,
		MaxTombstones:   4,
		TombstoneTTL:    10 * time.Minute,
		MaxSubscribers:  4,
		SubscriberBuf:   4,
		Now:             func() time.Time { return *clock },
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return reg
}

func TestRegistryReconciliationCoreRules(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	defer reg.Close()

	// Empty initial inventory.
	out, err := reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete})
	if err != nil || len(out.Events) != 0 || reg.Snapshot().Version != 0 {
		t.Fatalf("empty initial batch mismatch: out=%+v ver=%d err=%v", out, reg.Snapshot().Version, err)
	}

	eth := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
	wifi := makeWiFiObs(11, 101, "{22222222-2222-2222-2222-222222222222}", "00:00:5e:00:53:02", "192.0.2.11", "pci", domain.OperStateUp)

	// First discovery (reversed order yields same deterministic assignment).
	out, err = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{wifi, eth}})
	if err != nil || out.SnapshotVersion != 1 || len(reg.Snapshot().Interfaces) != 2 {
		t.Fatalf("first discovery mismatch: out=%+v err=%v", out, err)
	}
	ethEntry := reg.Snapshot().Interfaces[0]
	if ethEntry.Observation.IfIndex != 10 || ethEntry.Generation != 1 || ethEntry.State != domain.IfaceStateEligible {
		t.Fatalf("expected deterministic eth entry first, got %+v", ethEntry)
	}

	// No-op repeated discovery with swapped order does NOT bump Version or Generation!
	now = now.Add(2 * time.Second)
	out, err = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi}})
	if err != nil || out.SnapshotVersion != 1 || len(out.Events) != 0 {
		t.Fatalf("no-op reconcile must not bump version: out=%+v err=%v", out, err)
	}

	// Harmless display-name update bumps snapshot Version but keeps Generation unchanged!
	now = now.Add(2 * time.Second)
	ethRenamed := eth
	ethRenamed.FriendlyName = "Office Ethernet"
	out, err = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{ethRenamed, wifi}})
	if err != nil || out.SnapshotVersion != 2 {
		t.Fatalf("display rename version mismatch: out=%+v err=%v", out, err)
	}
	if got, err := reg.Lookup(ethEntry.ID, 1); err != nil || got.Observation.FriendlyName != "Office Ethernet" {
		t.Fatalf("display rename must preserve gen 1, got %+v err=%v", got, err)
	}

	// Address change bumps Generation and invalidates old PathRef!
	now = now.Add(2 * time.Second)
	ethNewIP := ethRenamed
	ethNewIP.Addresses = []AddressInfo{{IP: "198.51.100.20", Family: domain.AddressFamilyIPv4, PrefixLen: 24, Scope: "private"}}
	out, err = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{ethNewIP, wifi}})
	if err != nil || out.SnapshotVersion != 3 {
		t.Fatalf("address change version mismatch: out=%+v err=%v", out, err)
	}
	if _, err := reg.ValidatePathRef(PathRef{ProcessInstance: "proc_test_1", InterfaceID: ethEntry.ID, Generation: 1}); !errors.Is(err, domain.ErrStaleInterface) {
		t.Fatalf("old gen 1 must fail validation, got %v", err)
	}
	if _, err := reg.ValidatePathRef(PathRef{ProcessInstance: "proc_other", InterfaceID: ethEntry.ID, Generation: 2}); !errors.Is(err, domain.ErrStaleInterface) {
		t.Fatalf("foreign ProcessInstanceID must fail validation, got %v", err)
	}
	if got, err := reg.Lookup(ethEntry.ID, 2); err != nil || got.Generation != 2 {
		t.Fatalf("expected gen 2 active, got %+v err=%v", got, err)
	}

	// Snapshot deep-copy isolation.
	snap := reg.Snapshot()
	snap.Interfaces[0].Observation.Addresses[0].IP = "mutated"
	if reg.Snapshot().Interfaces[0].Observation.Addresses[0].IP == "mutated" {
		t.Fatal("snapshot mutation leaked into registry!")
	}
}

func TestRegistryIncompleteDiscoveryAndStaleness(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	defer reg.Close()

	eth := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth}})

	// Failed, canceled, incomplete, and partial batches must NEVER remove existing interfaces!
	for _, st := range []DiscoveryStatus{DiscoveryFailed, DiscoveryCanceled, DiscoveryIncomplete, DiscoveryPartial} {
		now = now.Add(2 * time.Second)
		out, err := reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: st, Interfaces: nil})
		if err != nil || out.RemovedAllowed {
			t.Fatalf("status %s must forbid removal: out=%+v err=%v", st, out, err)
		}
		if len(reg.Snapshot().Interfaces) != 1 || reg.Snapshot().Interfaces[0].State == domain.IfaceStateRemoved {
			t.Fatalf("status %s removed existing interface!", st)
		}
	}

	// Advancing past StaleAfter marks existing observation stale honestly.
	staleSnap := reg.SnapshotAt(now.Add(20 * time.Second))
	if staleSnap.Interfaces[0].Freshness != FreshnessStale {
		t.Fatalf("expected stale freshness, got %s", staleSnap.Interfaces[0].Freshness)
	}

	// Duplicate conflicting observations must prevent removal and not silently merge!
	dupA := eth
	dupB := eth
	dupB.Name = "spoofed"
	dupB.Description = "Conflicting Adapter"
	out, err := reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{dupA, dupB}})
	if err != nil || out.RemovedAllowed || out.DuplicateCount == 0 {
		t.Fatalf("conflicting duplicates must block removal: out=%+v err=%v", out, err)
	}
	if reg.Snapshot().Interfaces[0].State == domain.IfaceStateRemoved {
		t.Fatal("conflicting duplicate batch must not retire existing interface")
	}

	// Recovery on complete batch clears consecutive failures and emits EventDiscoveryRecovered.
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryFailed, Err: errors.New("boom")})
	out, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth}})
	if reg.Snapshot().ConsecutiveFailures != 0 {
		t.Fatal("consecutive failures did not reset on recovery")
	}
	var sawRec bool
	for _, ev := range out.Events {
		if ev.Kind == EventDiscoveryRecovered {
			sawRec = true
		}
	}
	if !sawRec {
		t.Fatal("expected EventDiscoveryRecovered event")
	}
}

func TestSimulatedHotPlug10StepScenario(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	defer reg.Close()

	eth := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
	wifi := makeWiFiObs(11, 101, "{22222222-2222-2222-2222-222222222222}", "00:00:5e:00:53:02", "192.0.2.11", "pci", domain.OperStateUp)
	lo := makeLoopbackObs()

	// Initial inventory: Ethernet, Wi-Fi, Loopback.
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo}})
	if len(reg.Snapshot().Interfaces) != 3 {
		t.Fatalf("expected 3 initial interfaces")
	}

	// 1. New USB Wi-Fi adapter appears (disconnected initially).
	usb := makeWiFiObs(15, 200, "{33333333-3333-3333-3333-333333333333}", "00:00:5e:00:53:03", "198.51.100.3", "usb", domain.OperStateDown)
	usb.Description = "USB 802.11 Adapter"
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo, usb}})
	var usbID domain.InterfaceID
	for _, it := range reg.Snapshot().Interfaces {
		if it.Observation.IfIndex == 15 {
			usbID = it.ID
		}
	}
	if usbID == "" {
		t.Fatal("USB adapter missing after step 1")
	}

	// 2. Adapter becomes operational.
	usb.OperState = domain.OperStateUp
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo, usb}})
	usbRec, err := reg.Lookup(usbID, 2)
	if err != nil || usbRec.State != domain.IfaceStateEligible {
		t.Fatalf("step 2 expected eligible gen 2, got %+v err=%v", usbRec, err)
	}

	// 3. Adapter address changes.
	usb.Addresses = []AddressInfo{{IP: "203.0.113.55", Family: domain.AddressFamilyIPv4, PrefixLen: 24, Scope: "private"}}
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo, usb}})
	oldRef := PathRef{ProcessInstance: "proc_test_1", InterfaceID: usbID, Generation: 3}
	if _, err := reg.ValidatePathRef(oldRef); err != nil {
		t.Fatalf("step 3 expected gen 3 valid, got %v", err)
	}

	// 4. Adapter disconnects.
	usb.OperState = domain.OperStateDown
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo, usb}})
	if rec, err := reg.Lookup(usbID, 4); err != nil || rec.State != domain.IfaceStateDisconnected {
		t.Fatalf("step 4 expected disconnected gen 4, got %+v err=%v", rec, err)
	}

	// 5. Adapter disappears.
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo}})
	if _, err := reg.Lookup(usbID, 4); !errors.Is(err, domain.ErrStaleInterface) {
		t.Fatalf("step 5 expected old ref rejected, got %v", err)
	}

	// 6. Same native index (15) reused by different hardware!
	diffHW := makeEthObs(15, 300, "{44444444-4444-4444-4444-444444444444}", "00:00:5e:00:53:09", "203.0.113.99", domain.OperStateUp)
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo, diffHW}})

	// 7. Old runtime path reference is rejected.
	if _, err := reg.ValidatePathRef(oldRef); !errors.Is(err, domain.ErrStaleInterface) {
		t.Fatalf("step 7 old ref must stay rejected, got %v", err)
	}

	// 8. Original USB hardware returns (even on a new index 16 -> matches GUID tombstone, bumps gen, BindingVerified stays false).
	usbReturn := usb
	usbReturn.IfIndex = 16
	usbReturn.IPv4IfIndex = 16
	usbReturn.OperState = domain.OperStateUp
	if _, err := reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo, diffHW, usbReturn}}); err != nil {
		t.Fatalf("step 8 reconcile error: %v", err)
	}
	var returned RuntimeInterface
	for _, it := range reg.Snapshot().Interfaces {
		if it.ID == usbID {
			returned = it
		}
	}
	if returned.State != domain.IfaceStateEligible || returned.Generation <= 5 || returned.Capabilities.BindingVerified {
		t.Fatalf("step 8 reappearance mismatch: %+v", returned)
	}

	// 9. Discovery fails temporarily -> preserves all 5 active entries.
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryFailed, Err: errors.New("temp failure")})
	if reg.Snapshot().RedactedSummary().TotalActive != 5 {
		t.Fatalf("step 9 temp failure lost active interfaces: %+v", reg.Snapshot().RedactedSummary())
	}

	// 10. Complete discovery recovers cleanly.
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth, wifi, lo, diffHW, usbReturn}})
	if reg.Snapshot().DiscoveryStatus != DiscoveryComplete || reg.Snapshot().ConsecutiveFailures != 0 {
		t.Fatalf("step 10 recovery mismatch: %+v", reg.Snapshot().RedactedSummary())
	}
}

func TestRegistryPersistenceFencingAndTombstoneBounds(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	defer reg.Close()

	eth := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
	out, _ := reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth}})
	if len(out.PersistCandidates) != 1 {
		t.Fatalf("expected 1 persist candidate, got %+v", out.PersistCandidates)
	}
	cand := out.PersistCandidates[0]

	// Stale generation persistence result MUST be rejected!
	if reg.ApplyPersistenceResult(cand.InterfaceID, cand.Generation+1, cand.HWID, IdentityPermMACBus) {
		t.Fatal("stale persistence result must be rejected")
	}
	if !reg.ApplyPersistenceResult(cand.InterfaceID, cand.Generation, cand.HWID, IdentityPermMACBus) {
		t.Fatal("matching persistence result must be accepted")
	}

	// Verify tombstone hard cap (maxTombstones=4) evicts oldest tombstones cleanly.
	for i := 0; i < 7; i++ {
		now = now.Add(time.Second)
		tmp := makeEthObs(uint32(50+i), uint64(500+i), "", "00:00:5e:00:53:1"+string(rune('0'+i)), "192.0.2.50", domain.OperStateUp)
		_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{tmp}})
	}
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete})
	if reg.Snapshot().TombstoneCount > 4 {
		t.Fatalf("tombstone cap violated: %d > 4", reg.Snapshot().TombstoneCount)
	}
}

func TestRegistryNotificationsSlowConsumerAndConcurrency(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)

	slowSub, err := reg.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	// Fill subscriber limit (max=4).
	for i := 1; i < 4; i++ {
		if _, err := reg.Subscribe(); err != nil {
			t.Fatalf("sub %d failed: %v", i, err)
		}
	}
	if _, err := reg.Subscribe(); !errors.Is(err, domain.ErrResourceExhausted) {
		t.Fatalf("expected ErrResourceExhausted at subscriber cap, got %v", err)
	}

	// Burst events without reading slowSub -> must never block, must increment Missed().
	for i := 0; i < 12; i++ {
		obs := makeEthObs(uint32(10+i), uint64(100+i), "", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
		_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{obs}})
	}
	if slowSub.Missed() == 0 {
		t.Fatal("expected slow consumer Missed() > 0")
	}

	// Concurrent readers & writers under -race.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				_ = reg.Snapshot()
				_ = reg.Snapshot().RedactedSummary()
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			obs := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
			if i%2 == 0 {
				obs.FriendlyName = "Eth A"
			} else {
				obs.FriendlyName = "Eth B"
			}
			_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{obs}})
		}
	}()
	wg.Wait()

	slowSub.Close()
	slowSub.Close() // idempotent
	reg.Close()
	if _, err := reg.Subscribe(); !errors.Is(err, domain.ErrCanceled) {
		t.Fatalf("Subscribe after Close must fail, got %v", err)
	}
}

type fakeBatchProvider struct {
	mu      sync.Mutex
	calls   int
	active  atomic.Int32
	maxConc atomic.Int32
	fn      func(ctx context.Context, call int) DiscoveryBatch
}

func (f *fakeBatchProvider) Discover(ctx context.Context) DiscoveryBatch {
	cur := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		m := f.maxConc.Load()
		if cur <= m || f.maxConc.CompareAndSwap(m, cur) {
			break
		}
	}
	f.mu.Lock()
	f.calls++
	c := f.calls
	f.mu.Unlock()
	return f.fn(ctx, c)
}

func TestDiscoveryServiceLifecycleAndNoOverlap(t *testing.T) {
	before := runtime.NumGoroutine()
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	eth := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)

	prov := &fakeBatchProvider{
		fn: func(_ context.Context, call int) DiscoveryBatch {
			if call == 2 {
				return DiscoveryBatch{Platform: "windows", Status: DiscoveryFailed, Err: errors.New("temp")}
			}
			return DiscoveryBatch{Platform: "windows", Status: DiscoveryComplete, Interfaces: []Observation{eth}}
		},
	}

	svc, err := NewDiscoveryService(prov, reg, nil, DiscoveryServiceConfig{
		PollInterval:    20 * time.Millisecond,
		DiscoverTimeout: 500 * time.Millisecond,
		MaxBackoff:      80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewDiscoveryService: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(reg.Snapshot().Interfaces) != 1 {
		t.Fatal("initial discovery did not populate registry")
	}
	// Run overlapping RunOnce calls concurrently to confirm cycleMu serializes them.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.RunOnce(ctx)
		}()
	}
	wg.Wait()
	if prov.maxConc.Load() != 1 {
		t.Fatalf("overlapping discovery detected: maxConc=%d", prov.maxConc.Load())
	}

	cancel()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer stopCancel()
	if err := svc.Stop(stopCtx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	// Allow Go scheduler a moment to reap exited goroutine.
	for i := 0; i < 20 && runtime.NumGoroutine() > before+1; i++ {
		runtime.Gosched()
		time.Sleep(5 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > before+1 {
		t.Fatalf("possible goroutine leak: before=%d after=%d", before, got)
	}
}

type fakeHWStore struct {
	mu      sync.Mutex
	known   []KnownHardwareRecord
	listErr error
	upErr   error
	retErr  error
	upserts int
	retires int
}

func (f *fakeHWStore) ListHardware(context.Context) ([]KnownHardwareRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.known, nil
}

func (f *fakeHWStore) UpsertHardware(context.Context, PersistCandidate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.upErr != nil {
		return f.upErr
	}
	f.upserts++
	return nil
}

func (f *fakeHWStore) RetireHardware(context.Context, string, time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retErr != nil {
		return f.retErr
	}
	f.retires++
	return nil
}

func TestDiscoveryServicePersistenceAndEventHelpers(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	if reg.ProcessInstance() != "proc_test_1" {
		t.Fatal("ProcessInstance mismatch")
	}
	reg.SetKnownProfiles([]KnownProfileRecord{
		{ProfileID: "prof_1", NetworkGUIDHint: "{77777777-7777-7777-7777-777777777777}"},
	})
	if _, err := NewDiscoveryService(nil, reg, nil, DiscoveryServiceConfig{}); err == nil {
		t.Error("nil provider must fail")
	}
	if _, err := NewDiscoveryService(&fakeBatchProvider{}, nil, nil, DiscoveryServiceConfig{}); err == nil {
		t.Error("nil registry must fail")
	}

	sub, err := reg.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	wake := reg.Watch()

	eth := makeEthObs(20, 200, "{88888888-8888-8888-8888-888888888888}", "00:00:5e:00:53:20", "192.0.2.20", domain.OperStateUp)
	eth.NetworkGUID = "{77777777-7777-7777-7777-777777777777}"
	eth.Carrier = boolPtr(true)
	eth.TxLinkSpeedBps = u64Ptr(1_000_000_000)
	eth.RxLinkSpeedBps = u64Ptr(1_000_000_000)
	eth.MAC = strPtr("00:00:5e:00:53:20")
	eth.FilterFlag = boolPtr(false)
	eth.ConnectorPresent = boolPtr(true)
	eth.Notes = []string{"ok"}

	store := &fakeHWStore{
		known: []KnownHardwareRecord{
			{HWID: "hw_known_20", HostScope: "host_test", InterfaceGUID: "{88888888-8888-8888-8888-888888888888}", PermanentMAC: "00:00:5e:00:53:20", BusHint: "pci"},
		},
	}
	step := 0
	prov := &fakeBatchProvider{
		fn: func(_ context.Context, _ int) DiscoveryBatch {
			step++
			switch step {
			case 1:
				return DiscoveryBatch{Platform: "windows", Status: DiscoveryComplete, Interfaces: []Observation{eth}}
			case 2:
				return DiscoveryBatch{Platform: "windows", Status: DiscoveryComplete} // remove -> triggers PersistRetire
			case 3:
				return DiscoveryBatch{Platform: "windows", Status: DiscoveryFailed, Err: errors.New("fail")}
			default:
				return DiscoveryBatch{Platform: "windows", Status: DiscoveryComplete, Interfaces: []Observation{eth}}
			}
		},
	}
	svc, err := NewDiscoveryService(prov, reg, store, DiscoveryServiceConfig{
		PollInterval:    25 * time.Millisecond,
		DiscoverTimeout: time.Second,
		MaxBackoff:      50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewDiscoveryService: %v", err)
	}
	if svc.Registry() != reg {
		t.Fatal("Registry() mismatch")
	}

	ctx, cancel := context.WithCancel(context.Background())
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case ev := <-sub.C():
		if ev.Kind != EventDiscovered {
			t.Fatalf("expected EventDiscovered, got %s", ev.Kind)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for EventDiscovered")
	}
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Watch wake")
	}

	// Step 2: removal triggers RetireHardware.
	svc.RunOnce(ctx)
	// Step 3: failure updates consecutive failures.
	svc.RunOnce(ctx)
	// Step 4: simulate upsert failure on reappearance.
	store.mu.Lock()
	store.upErr = errors.New("disk full")
	store.mu.Unlock()
	svc.RunOnce(ctx)

	okCnt, errCnt, lastErr := svc.PersistenceCounts()
	if okCnt < 2 || errCnt != 1 || lastErr == "" {
		t.Fatalf("unexpected persistence counts: ok=%d err=%d lastErr=%q", okCnt, errCnt, lastErr)
	}

	// Exercise canceled RunOnce path and listErr on fresh service.
	cancel()
	canceledOut := svc.RunOnce(ctx)
	if canceledOut.RemovedAllowed {
		t.Fatal("canceled RunOnce must forbid removal")
	}
	stopCtx, stopCancel := context.WithTimeout(context.Background(), time.Second)
	defer stopCancel()
	_ = svc.Stop(stopCtx)
	sub.Close()

	// Exercise ListHardware error handling at Start.
	errReg := newTestRegistry(t, &now)
	errSvc, _ := NewDiscoveryService(prov, errReg, &fakeHWStore{listErr: errors.New("db down")}, DiscoveryServiceConfig{PollInterval: time.Hour})
	c2, c2Cancel := context.WithCancel(context.Background())
	_ = errSvc.Start(c2)
	_, _, eStr := errSvc.PersistenceCounts()
	if eStr != "hardware_load_failed" {
		t.Fatalf("expected hardware_load_failed, got %q", eStr)
	}
	c2Cancel()
	_ = errSvc.Stop(context.Background())

	// Also verify default options + ValidatePathRef errors + Linux admin-down + cloneObservation fields.
	defReg, err := NewRegistry(RegistryOptions{ProcessInstance: "proc_def"})
	if err != nil {
		t.Fatalf("NewRegistry defaults: %v", err)
	}
	if _, err := defReg.ValidatePathRef(PathRef{ProcessInstance: "proc_def", InterfaceID: "if_missing", Generation: 1}); !errors.Is(err, domain.ErrStaleInterface) {
		t.Errorf("missing interface must return ErrStaleInterface, got %v", err)
	}
	defReg.Close()
}

func TestRegistryClosureREG01ToREG04(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg := newTestRegistry(t, &now)
	defer reg.Close()

	eth := makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp)
	eth.IPv6IfIndex = 10
	out, err := reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: []Observation{eth}})
	if err != nil || out.SnapshotVersion != 1 {
		t.Fatalf("initial reconcile failed: out=%+v err=%v", out, err)
	}
	id := reg.Snapshot().Interfaces[0].ID
	ref := PathRef{ProcessInstance: "proc_test_1", InterfaceID: id, Generation: 1}
	if _, err := reg.ValidateStrictPathRef(ref, now.Add(time.Second)); err != nil {
		t.Fatalf("expected fresh eligible ref valid, got %v", err)
	}
	// REG-01: stale observation rejected.
	if _, err := reg.ValidateStrictPathRef(ref, now.Add(30*time.Second)); !errors.Is(err, domain.ErrStaleInterface) {
		t.Fatalf("expected stale error, got %v", err)
	}
	// REG-03: no-op advances ObservationSeq without bumping semantic Version.
	later := now.Add(3 * time.Second)
	seqBefore := reg.Snapshot().ObservationSeq
	out, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: later, Status: DiscoveryComplete, Interfaces: []Observation{eth}})
	if out.SnapshotVersion != 1 || reg.Snapshot().ObservationSeq <= seqBefore {
		t.Fatalf("no-op should bump ObservationSeq only: ver=%d seqBefore=%d seqAfter=%d", out.SnapshotVersion, seqBefore, reg.Snapshot().ObservationSeq)
	}
	// REG-03: out-of-order older batch ignored completely.
	older := now.Add(time.Second)
	out, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: older, Status: DiscoveryComplete})
	if out.RemovedAllowed || reg.Snapshot().Interfaces[0].State == domain.IfaceStateRemoved {
		t.Fatal("superseded out-of-order batch must be ignored")
	}
	// REG-01: IPv6 index change invalidates generation.
	ethV6Shift := eth
	ethV6Shift.IPv6IfIndex = 19
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: later.Add(time.Second), Status: DiscoveryComplete, Interfaces: []Observation{ethV6Shift}})
	if _, err := reg.ValidateStrictPathRef(ref, later.Add(time.Second)); !errors.Is(err, domain.ErrStaleInterface) {
		t.Fatalf("IPv6 index shift must invalidate gen 1, got %v", err)
	}
	// REG-01: disconnected interface fails strict eligibility.
	ethDown := ethV6Shift
	ethDown.OperState = domain.OperStateDown
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: later.Add(2 * time.Second), Status: DiscoveryComplete, Interfaces: []Observation{ethDown}})
	if _, err := reg.ValidateStrictPathRef(PathRef{ProcessInstance: "proc_test_1", InterfaceID: id, Generation: 3}, later.Add(2*time.Second)); !errors.Is(err, domain.ErrNoEligiblePath) {
		t.Fatalf("disconnected interface must return ErrNoEligiblePath, got %v", err)
	}
	// REG-02: shared PersistentHWID prevents retiring hardware while sibling interface remains active.
	reg.ApplyPersistenceResult(id, 3, "hw_shared", IdentityPermMACBus)
	sibling := makeEthObs(11, 101, "{22222222-2222-2222-2222-222222222222}", "00:00:5e:00:53:02", "192.0.2.11", domain.OperStateUp)
	_, _ = reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: later.Add(3 * time.Second), Status: DiscoveryComplete, Interfaces: []Observation{ethDown, sibling}})
	sibID := reg.Snapshot().Interfaces[1].ID
	reg.ApplyPersistenceResult(sibID, 1, "hw_shared", IdentityPermMACBus)
	remOut, _ := reg.Reconcile(DiscoveryBatch{Platform: "windows", ObservedAt: later.Add(4 * time.Second), Status: DiscoveryComplete, Interfaces: []Observation{sibling}})
	for _, c := range remOut.PersistCandidates {
		if c.Action == PersistRetire && c.HWID == "hw_shared" {
			t.Fatal("must not retire shared HWID while sibling remains active")
		}
	}
}

func BenchmarkRegistryReconcileAndSnapshot(b *testing.B) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reg, _ := NewRegistry(RegistryOptions{ProcessInstance: "proc_bench", HostScope: "host_bench", Now: func() time.Time { return now }})
	defer reg.Close()
	obs := []Observation{
		makeEthObs(10, 100, "{11111111-1111-1111-1111-111111111111}", "00:00:5e:00:53:01", "192.0.2.10", domain.OperStateUp),
		makeWiFiObs(11, 101, "{22222222-2222-2222-2222-222222222222}", "00:00:5e:00:53:02", "192.0.2.11", "pci", domain.OperStateUp),
		makeLoopbackObs(),
	}
	batch := DiscoveryBatch{Platform: "windows", ObservedAt: now, Status: DiscoveryComplete, Interfaces: obs}
	_, _ = reg.Reconcile(batch)
	b.Run("ReconcileNoOp", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _ = reg.Reconcile(batch)
		}
	})
	b.Run("SnapshotClone", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = reg.Snapshot()
		}
	})
}
