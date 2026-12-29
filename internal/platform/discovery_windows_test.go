//go:build windows

package platform

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"netweave.local/netweave/internal/domain"
)

func TestFetchAdaptersAddressesSafety(t *testing.T) {
	// Immediate ERROR_NO_DATA -> empty nil, nil.
	buf, first, err := fetchAdaptersAddresses(func(*windows.IpAdapterAddresses, *uint32) error {
		return windows.ERROR_NO_DATA
	}, 16384, 65536, 3)
	if err != nil || buf != nil || first != nil {
		t.Fatalf("ERROR_NO_DATA mismatch: buf=%v first=%v err=%v", buf, first, err)
	}

	// Overflow with non-growing size -> doubles & succeeds on attempt 2.
	calls := 0
	buf, first, err = fetchAdaptersAddresses(func(_ *windows.IpAdapterAddresses, s *uint32) error {
		calls++
		if calls == 1 {
			*s = 0 // non-growing/zero response
			return windows.ERROR_BUFFER_OVERFLOW
		}
		return nil
	}, 16384, 131072, 4)
	if err != nil || calls != 2 || buf == nil || first == nil {
		t.Fatalf("overflow->success mismatch: calls=%d err=%v", calls, err)
	}

	// Retry exhaustion -> ErrResourceExhausted.
	if _, _, err := fetchAdaptersAddresses(func(_ *windows.IpAdapterAddresses, s *uint32) error {
		*s += 1024
		return windows.ERROR_BUFFER_OVERFLOW
	}, 16384, 131072, 3); !errors.Is(err, domain.ErrResourceExhausted) {
		t.Fatalf("expected ErrResourceExhausted on retry exhaustion, got %v", err)
	}

	// Non-retryable error fails immediately.
	if _, _, err := fetchAdaptersAddresses(func(*windows.IpAdapterAddresses, *uint32) error {
		return windows.ERROR_ACCESS_DENIED
	}, 16384, 65536, 3); !errors.Is(err, domain.ErrInternal) {
		t.Fatalf("expected ErrInternal on non-retryable error, got %v", err)
	}

	// Invalid initial buffer rejected.
	if _, _, err := fetchAdaptersAddresses(func(*windows.IpAdapterAddresses, *uint32) error { return nil }, 8, 65536, 3); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("tiny initialSize must fail")
	}
}

func TestWindowsNativeDiscoveryLive(t *testing.T) {
	d := NewDiscoverer()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Measure 5 runs for local performance evidence (without logging private IPs/MACs!).
	var durations []time.Duration
	var last DiscoveryResult
	for i := 0; i < 5; i++ {
		start := time.Now()
		res, err := d.Discover(ctx)
		if err != nil {
			t.Fatalf("Discover run %d failed: %v", i, err)
		}
		durations = append(durations, time.Since(start))
		last = res
	}
	if len(last.Interfaces) == 0 {
		t.Fatal("expected at least loopback interface on Windows")
	}
	sum := last.RedactedSummary()
	var up, down int
	for _, it := range sum.Interfaces {
		if it.OperState == domain.OperStateUp {
			up++
		} else {
			down++
		}
	}
	t.Logf("Windows live discovery PASS: count=%d up=%d down=%d status=%s warnings=%d runs=%v",
		sum.Count, up, down, sum.Status, len(sum.Warnings), durations)
}

func TestWinPreliminaryHintNpcapLoopback(t *testing.T) {
	hw := true
	obs := InterfaceObservation{
		NativeType:  windows.IF_TYPE_ETHERNET_CSMACD,
		Description: "Npcap Loopback Adapter",
		Hints:       HardwareHints{HardwareFlag: &hw},
	}
	if got := winPreliminaryHint(&obs); got != TypeHintLoopback || !obs.Uncertain {
		t.Fatalf("Npcap loopback must hint loopback + uncertain=true, got %q uncertain=%v", got, obs.Uncertain)
	}
}

func TestSockaddrBoundsValidation(t *testing.T) {
	const base uintptr = 0x1000
	const end uintptr = 0x1040 // 64-byte synthetic range (integers only, never dereferenced)

	if err := validateSockaddrHeader(0, 16, base, end); err == nil {
		t.Error("nil sockaddr must fail")
	}
	if err := validateSockaddrHeader(base, 1, base, end); err == nil {
		t.Error("length < 2 must fail")
	}
	if err := validateSockaddrHeader(base-4, 16, base, end); err == nil {
		t.Error("pointer before buffer must fail")
	}
	if err := validateSockaddrHeader(end-1, 16, base, end); err == nil {
		t.Error("header past buffer must fail")
	}
	if err := validateSockaddrHeader(end-16, 28, base, end); err == nil {
		t.Error("AF_INET6 length extending past buffer must fail")
	}
	if err := validateSockaddrHeader(base+8, 28, base, end); err != nil {
		t.Errorf("valid AF_INET6 bounds rejected: %v", err)
	}

	if ok, err := validateSockaddrFamilyLen(windows.AF_INET, 15); err == nil || ok {
		t.Error("truncated AF_INET (15) must fail")
	}
	if ok, err := validateSockaddrFamilyLen(windows.AF_INET, 16); err != nil || !ok {
		t.Errorf("valid AF_INET (16) failed: ok=%v err=%v", ok, err)
	}
	if ok, err := validateSockaddrFamilyLen(windows.AF_INET6, 16); err == nil || ok {
		t.Error("truncated AF_INET6 (16 < 28) must fail")
	}
	if ok, err := validateSockaddrFamilyLen(windows.AF_INET6, 28); err != nil || !ok {
		t.Errorf("valid AF_INET6 (28) failed: ok=%v err=%v", ok, err)
	}
	if ok, err := validateSockaddrFamilyLen(0xFFFF, 32); err != nil || ok {
		t.Errorf("unsupported family must skip cleanly: ok=%v err=%v", ok, err)
	}
}
