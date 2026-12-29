package platform

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"netweave.local/netweave/internal/domain"
)

type fakeValidator struct {
	mu      sync.Mutex
	calls   int
	results []struct {
		info BoundPathInfo
		err  error
	}
}

func (f *fakeValidator) Validate(_ context.Context, _ BindingRef) (BoundPathInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	idx := f.calls
	f.calls++
	if idx >= len(f.results) {
		idx = len(f.results) - 1
	}
	return f.results[idx].info, f.results[idx].err
}

func validV4Path(ref BindingRef) BoundPathInfo {
	return BoundPathInfo{
		ProcessInstance: ref.ProcessInstance,
		InterfaceID:     ref.InterfaceID,
		Generation:      ref.Generation,
		NativeName:      "eth0",
		IPv4IfIndex:     7,
		IPv6IfIndex:     9,
		AdminUp:         true,
		OperUp:          true,
		Fresh:           true,
		Addresses: []AddressObservation{
			{IP: "192.0.2.10", Family: domain.AddressFamilyIPv4, PrefixLen: 24, Scope: "private"},
			{IP: "2001:db8::10", Family: domain.AddressFamilyIPv6, PrefixLen: 64, Scope: "global"},
			{IP: "fe80::10", Family: domain.AddressFamilyIPv6, PrefixLen: 64, Scope: "link-local", Zone: "9"},
		},
	}
}

func TestBindingValidationAndEncoding(t *testing.T) {
	// Literal IP validation rejects hostnames (no DNS), mapped IPv6, unspecified, multicast.
	for _, bad := range []string{"", "example.com", "::ffff:192.0.2.1", "0.0.0.0", "224.0.0.1"} {
		if _, _, err := ValidateDestLiteral(bad); err == nil {
			t.Errorf("ValidateDestLiteral(%q) must fail", bad)
		}
	}
	if ip, fam, err := ValidateDestLiteral("192.0.2.5"); err != nil || fam != domain.AddressFamilyIPv4 || !ip.Is4() {
		t.Fatalf("valid IPv4 literal failed: ip=%v fam=%s err=%v", ip, fam, err)
	}
	if ip, fam, err := ValidateDestLiteral("2001:db8::5"); err != nil || fam != domain.AddressFamilyIPv6 || !ip.Is6() {
		t.Fatalf("valid IPv6 literal failed: ip=%v fam=%s err=%v", ip, fam, err)
	}

	// Request validation.
	ref := BindingRef{ProcessInstance: "proc_1", InterfaceID: "if_1", Generation: 1}
	v4 := netip.MustParseAddr("192.0.2.5")
	v6 := netip.MustParseAddr("2001:db8::5")
	if err := ValidateBindRequest(nil); err == nil {
		t.Error("nil req must fail")
	}
	badReqs := []BindRequest{
		{Ref: ref, DestIP: v4, DestPort: 0, Family: domain.AddressFamilyIPv4},
		{Ref: ref, DestIP: v4, DestPort: 80, Family: domain.AddressFamilyIPv6},
		{Ref: ref, DestIP: v6, DestPort: 80, Family: domain.AddressFamilyIPv4},
		{Ref: ref, DestIP: v4, DestPort: 80, Family: domain.AddressFamilyIPv4, Policy: "fallback"},
		{Ref: ref, DestIP: v4, DestPort: 80, Family: domain.AddressFamilyIPv4, SourceIP: &v6},
	}
	for i, r := range badReqs {
		rr := r
		if err := ValidateBindRequest(&rr); err == nil {
			t.Errorf("badReqs[%d] must fail", i)
		}
	}

	// Windows IPv4 network byte order vs IPv6 host byte order encoding.
	enc4, err := EncodeWinIPv4UnicastIF(0x01020304)
	if err != nil {
		t.Fatalf("EncodeWinIPv4UnicastIF: %v", err)
	}
	var be [4]byte
	binary.BigEndian.PutUint32(be[:], 0x01020304)
	if enc4 != binary.NativeEndian.Uint32(be[:]) {
		t.Fatalf("IPv4 network byte order mismatch: got 0x%x", enc4)
	}
	if DecodeWinIPv4UnicastIF(enc4) != 0x01020304 {
		t.Fatal("DecodeWinIPv4UnicastIF roundtrip mismatch")
	}
	if _, err := EncodeWinIPv4UnicastIF(0); err == nil {
		t.Error("zero IPv4 index must fail")
	}
	if enc6, err := EncodeWinIPv6UnicastIF(0x01020304); err != nil || enc6 != 0x01020304 {
		t.Fatalf("IPv6 host byte order mismatch: got=0x%x err=%v", enc6, err)
	}
	if _, err := EncodeWinIPv6UnicastIF(0); err == nil {
		t.Error("zero IPv6 index must fail")
	}

	// Linux device names.
	for _, bad := range []string{"", "toolonginterfacename123", "eth/0", "eth 0", "eth\x00"} {
		if err := ValidateLinuxDeviceName(bad); err == nil {
			t.Errorf("ValidateLinuxDeviceName(%q) must fail", bad)
		}
	}
	if err := ValidateLinuxDeviceName("wlan0"); err != nil {
		t.Errorf("valid device name rejected: %v", err)
	}
}

func TestSourceSelectionAndPathState(t *testing.T) {
	ref := BindingRef{ProcessInstance: "proc_1", InterfaceID: "if_1", Generation: 2}
	info := validV4Path(ref)

	// IPv4 deterministic selection.
	src, err := SelectSourceAddress(info, netip.MustParseAddr("198.51.100.1"), domain.AddressFamilyIPv4, nil)
	if err != nil || src.String() != "192.0.2.10" {
		t.Fatalf("IPv4 source mismatch: src=%v err=%v", src, err)
	}
	// IPv6 global vs link-local zone selection.
	src6, err := SelectSourceAddress(info, netip.MustParseAddr("2001:db8::99"), domain.AddressFamilyIPv6, nil)
	if err != nil || src6.String() != "2001:db8::10" {
		t.Fatalf("IPv6 global source mismatch: src=%v err=%v", src6, err)
	}
	srcLL, err := SelectSourceAddress(info, netip.MustParseAddr("fe80::99"), domain.AddressFamilyIPv6, nil)
	if err != nil || !srcLL.IsLinkLocalUnicast() || srcLL.Zone() != "9" {
		t.Fatalf("IPv6 link-local source mismatch: src=%v err=%v", srcLL, err)
	}
	// Reject explicit source IP belonging to another interface.
	other := netip.MustParseAddr("203.0.113.55")
	if _, err := SelectSourceAddress(info, netip.MustParseAddr("198.51.100.1"), domain.AddressFamilyIPv4, &other); !errors.Is(err, domain.ErrPolicyRejected) {
		t.Fatalf("foreign source IP must return ErrPolicyRejected, got %v", err)
	}

	// Path state guards.
	stale := info
	stale.Fresh = false
	if err := ValidatePathState(stale, ref, false); !errors.Is(err, domain.ErrStaleInterface) {
		t.Errorf("stale path must fail: %v", err)
	}
	unc := info
	unc.Uncertain = true
	if err := ValidatePathState(unc, ref, false); !errors.Is(err, domain.ErrStaleInterface) {
		t.Errorf("uncertain path must fail: %v", err)
	}
	down := info
	down.OperUp = false
	if err := ValidatePathState(down, ref, false); !errors.Is(err, domain.ErrNoEligiblePath) {
		t.Errorf("down path must fail: %v", err)
	}
	lb := info
	lb.Loopback = true
	if err := ValidatePathState(lb, ref, false); !errors.Is(err, domain.ErrNoEligiblePath) {
		t.Errorf("loopback must fail in production strict mode: %v", err)
	}
	wrongGen := info
	wrongGen.Generation = 99
	if err := ValidatePathState(wrongGen, ref, false); !errors.Is(err, domain.ErrStaleInterface) {
		t.Errorf("generation mismatch must fail: %v", err)
	}
}

func TestSocketBinderStrictNoFallbackAndPostConnectGuards(t *testing.T) {
	ref := BindingRef{ProcessInstance: "proc_1", InterfaceID: "if_1", Generation: 1}
	info := validV4Path(ref)

	// 1. Pre-connect native option failure MUST NOT dial!
	dialCalled := false
	b, _ := NewSocketBinder(BinderOptions{Validator: &fakeValidator{results: []struct {
		info BoundPathInfo
		err  error
	}{{info: info}}}})
	b.applyOption = func(syscall.RawConn, BoundPathInfo, domain.AddressFamily) (BindOptionReport, error) {
		return BindOptionReport{OptionName: "MOCK_OPT"}, domain.NewError(domain.ErrPolicyRejected, "BIND_PERMISSION_DENIED", "denied", nil)
	}
	b.dialFn = func(_ context.Context, _, _ string, _ net.Addr, ctrl func(string, string, syscall.RawConn) error) (net.Conn, error) {
		if err := ctrl("tcp4", "198.51.100.1:443", nil); err != nil {
			return nil, err
		}
		dialCalled = true
		return nil, errors.New("should not connect")
	}
	_, _, err := b.DialBoundTCP(context.Background(), BindRequest{
		Ref: ref, DestIP: netip.MustParseAddr("198.51.100.1"), DestPort: 443, Family: domain.AddressFamilyIPv4, Policy: BindStrict,
	})
	if !errors.Is(err, domain.ErrPolicyRejected) || dialCalled {
		t.Fatalf("strict bind failure must abort without dialing: called=%v err=%v", dialCalled, err)
	}

	// 2. Post-connect generation change closes connection and returns ErrStaleInterface!
	cClient, cServer := net.Pipe()
	defer cServer.Close()
	val := &fakeValidator{results: []struct {
		info BoundPathInfo
		err  error
	}{
		{info: info},
		{err: domain.NewError(domain.ErrStaleInterface, "STALE_INTERFACE_GEN", "changed", nil)},
	}}
	b2, _ := NewSocketBinder(BinderOptions{Validator: val})
	b2.applyOption = func(syscall.RawConn, BoundPathInfo, domain.AddressFamily) (BindOptionReport, error) {
		return BindOptionReport{OptionName: "MOCK_OPT", Applied: true, ReadbackOK: true}, nil
	}
	b2.dialFn = func(context.Context, string, string, net.Addr, func(string, string, syscall.RawConn) error) (net.Conn, error) {
		return &fakeTCPConn{Conn: cClient, local: &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 50000}}, nil
	}
	conn, res, err := b2.DialBoundTCP(context.Background(), BindRequest{
		Ref: ref, DestIP: netip.MustParseAddr("198.51.100.1"), DestPort: 443, Family: domain.AddressFamilyIPv4, Policy: BindStrict,
	})
	if conn != nil || !errors.Is(err, domain.ErrStaleInterface) || res.EgressVerified {
		t.Fatalf("generation change during dial must close & reject: conn=%v res=%+v err=%v", conn, res, err)
	}

	// 3. Post-connect local IP mismatch closes connection and returns ErrBindFailed!
	cClient2, cServer2 := net.Pipe()
	defer cServer2.Close()
	b3, _ := NewSocketBinder(BinderOptions{Validator: &fakeValidator{results: []struct {
		info BoundPathInfo
		err  error
	}{{info: info}}}})
	b3.applyOption = func(syscall.RawConn, BoundPathInfo, domain.AddressFamily) (BindOptionReport, error) {
		return BindOptionReport{OptionName: "MOCK_OPT", Applied: true}, nil
	}
	b3.dialFn = func(context.Context, string, string, net.Addr, func(string, string, syscall.RawConn) error) (net.Conn, error) {
		return &fakeTCPConn{Conn: cClient2, local: &net.TCPAddr{IP: net.ParseIP("203.0.113.99"), Port: 50001}}, nil
	}
	conn, _, err = b3.DialBoundTCP(context.Background(), BindRequest{
		Ref: ref, DestIP: netip.MustParseAddr("198.51.100.1"), DestPort: 443, Family: domain.AddressFamilyIPv4, Policy: BindStrict,
	})
	if conn != nil || !errors.Is(err, domain.ErrBindFailed) {
		t.Fatalf("local IP mismatch must close & reject: conn=%v err=%v", conn, err)
	}

	// 4. Context already canceled returns ErrCanceled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := b3.DialBoundTCP(ctx, BindRequest{
		Ref: ref, DestIP: netip.MustParseAddr("198.51.100.1"), DestPort: 443, Family: domain.AddressFamilyIPv4, Policy: BindStrict,
	}); !errors.Is(err, domain.ErrCanceled) {
		t.Fatalf("canceled ctx must return ErrCanceled, got %v", err)
	}
}

type fakeTCPConn struct {
	net.Conn
	local net.Addr
}

func (f *fakeTCPConn) LocalAddr() net.Addr { return f.local }

func TestControlledLoopbackTCPIntegration(t *testing.T) {
	before := runtime.NumGoroutine()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)

	go func() {
		for {
			c, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 16)
				n, _ := conn.Read(buf)
				_, _ = conn.Write(buf[:n])
			}(c)
		}
	}()

	ref := BindingRef{ProcessInstance: "proc_loop", InterfaceID: "if_loop", Generation: 1}
	lbInfo := BoundPathInfo{
		ProcessInstance: ref.ProcessInstance,
		InterfaceID:     ref.InterfaceID,
		Generation:      ref.Generation,
		NativeName:      "lo",
		IPv4IfIndex:     1,
		AdminUp:         true,
		OperUp:          true,
		Fresh:           true,
		Loopback:        true,
		Addresses:       []AddressObservation{{IP: "127.0.0.1", Family: domain.AddressFamilyIPv4, PrefixLen: 8, Scope: "loopback"}},
	}

	b, err := NewSocketBinder(BinderOptions{
		Validator: &fakeValidator{results: []struct {
			info BoundPathInfo
			err  error
		}{{info: lbInfo}}},
		AllowLoopbackTest: true,
	})
	if err != nil {
		t.Fatalf("NewSocketBinder: %v", err)
	}
	// Use no-op option hook for cross-platform controlled loopback TCP exchange (native socket options are tested separately).
	b.applyOption = func(syscall.RawConn, BoundPathInfo, domain.AddressFamily) (BindOptionReport, error) {
		return BindOptionReport{OptionName: "TEST_LOOPBACK_NOOP", Applied: true, ReadbackOK: true}, nil
	}

	conn, res, err := b.DialBoundTCP(context.Background(), BindRequest{
		Ref:      ref,
		DestIP:   netip.MustParseAddr("127.0.0.1"),
		DestPort: port,
		Family:   domain.AddressFamilyIPv4,
		Timeout:  2 * time.Second,
		Policy:   BindStrict,
	})
	if err != nil {
		t.Fatalf("DialBoundTCP loopback: %v", err)
	}
	if !res.Connected || !res.PostConnectValid || res.EgressVerified || res.Evidence != EvidenceConnected {
		t.Fatalf("unexpected BindResult: %+v", res)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo mismatch: %q err=%v", string(buf), err)
	}
	_ = conn.Close()

	// Concurrent dials under -race.
	var wg sync.WaitGroup
	var okCnt atomic.Int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _, dErr := b.DialBoundTCP(context.Background(), BindRequest{
				Ref: ref, DestIP: netip.MustParseAddr("127.0.0.1"), DestPort: port, Family: domain.AddressFamilyIPv4, Timeout: 2 * time.Second, Policy: BindStrict,
			})
			if dErr == nil {
				okCnt.Add(1)
				_ = c.Close()
			}
		}()
	}
	wg.Wait()
	if okCnt.Load() != 6 {
		t.Fatalf("expected 6 concurrent dials, got %d", okCnt.Load())
	}

	// Verify connection refused on closed ephemeral port.
	tmpLn, _ := net.Listen("tcp4", "127.0.0.1:0")
	closedPort := uint16(tmpLn.Addr().(*net.TCPAddr).Port)
	_ = tmpLn.Close()
	if _, _, err := b.DialBoundTCP(context.Background(), BindRequest{
		Ref: ref, DestIP: netip.MustParseAddr("127.0.0.1"), DestPort: closedPort, Family: domain.AddressFamilyIPv4, Timeout: time.Second, Policy: BindStrict,
	}); !errors.Is(err, domain.ErrBindFailed) {
		t.Fatalf("closed port expected ErrBindFailed, got %v", err)
	}

	_ = ln.Close()
	for i := 0; i < 20 && runtime.NumGoroutine() > before+2; i++ {
		runtime.Gosched()
		time.Sleep(5 * time.Millisecond)
	}
}
