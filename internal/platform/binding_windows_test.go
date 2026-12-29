//go:build windows

package platform

import (
	"context"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"netweave.local/netweave/internal/domain"
)

func TestWindowsNativeUnicastIFReadback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := NewDiscoverer().Discover(ctx)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	var v4Idx, v6Idx uint32
	// Prefer a non-loopback operationally up interface first; fall back to loopback only if none exists.
	for _, wantNonLoop := range []bool{true, false} {
		for _, it := range res.Interfaces {
			if it.OperState != domain.OperStateUp {
				continue
			}
			isLoop := it.NativeType == windows.IF_TYPE_SOFTWARE_LOOPBACK
			if wantNonLoop && isLoop {
				continue
			}
			if v4Idx == 0 && it.IPv4IfIndex != 0 {
				v4Idx = it.IPv4IfIndex
			}
			if v6Idx == 0 && it.IPv6IfIndex != 0 {
				v6Idx = it.IPv6IfIndex
			}
		}
		if v4Idx != 0 && v6Idx != 0 {
			break
		}
	}
	if v4Idx == 0 {
		t.Fatal("no operationally up IPv4 interface available")
	}

	// Test real IPPROTO_IP / IP_UNICAST_IF setsockopt + getsockopt readback on isolated TCP socket.
	fd4, err := windows.Socket(windows.AF_INET, windows.SOCK_STREAM, windows.IPPROTO_TCP)
	if err != nil {
		t.Fatalf("IPv4 socket: %v", err)
	}
	defer windows.CloseHandle(fd4)

	rep4, err := applyWindowsUnicastIF(fd4, BoundPathInfo{IPv4IfIndex: v4Idx}, domain.AddressFamilyIPv4)
	if err != nil {
		t.Fatalf("IP_UNICAST_IF failed: %v", err)
	}
	if !rep4.Applied || !rep4.ReadbackOK {
		t.Fatalf("IP_UNICAST_IF unexpected report: %+v", rep4)
	}
	t.Logf("Windows native IP_UNICAST_IF PASS: applied=%v readback_ok=%v note=%s", rep4.Applied, rep4.ReadbackOK, rep4.ReadbackNote)

	// Test real IPPROTO_IPV6 / IPV6_UNICAST_IF setsockopt + getsockopt readback on isolated TCP socket.
	if v6Idx == 0 {
		t.Log("Windows IPv6 interface index unavailable on active interfaces; skipping IPV6_UNICAST_IF socket test")
		return
	}
	fd6, err := windows.Socket(windows.AF_INET6, windows.SOCK_STREAM, windows.IPPROTO_TCP)
	if err != nil {
		t.Fatalf("IPv6 socket: %v", err)
	}
	defer windows.CloseHandle(fd6)

	rep6, err := applyWindowsUnicastIF(fd6, BoundPathInfo{IPv6IfIndex: v6Idx}, domain.AddressFamilyIPv6)
	if err != nil {
		t.Fatalf("IPV6_UNICAST_IF failed: %v", err)
	}
	if !rep6.Applied || !rep6.ReadbackOK {
		t.Fatalf("IPV6_UNICAST_IF unexpected report: %+v", rep6)
	}
	t.Logf("Windows native IPV6_UNICAST_IF PASS: applied=%v readback_ok=%v note=%s", rep6.Applied, rep6.ReadbackOK, rep6.ReadbackNote)

	// Verify loopback IPv4 DialBoundTCP with real Windows IP_UNICAST_IF rejected in production strict mode.
	ref := BindingRef{ProcessInstance: "proc_win", InterfaceID: "if_lo", Generation: 1}
	lb := BoundPathInfo{
		ProcessInstance: ref.ProcessInstance,
		InterfaceID:     ref.InterfaceID,
		Generation:      ref.Generation,
		IPv4IfIndex:     v4Idx,
		AdminUp:         true,
		OperUp:          true,
		Fresh:           true,
		Loopback:        true,
		Addresses:       []AddressObservation{{IP: "127.0.0.1", Family: domain.AddressFamilyIPv4, PrefixLen: 8, Scope: "loopback"}},
	}
	b, _ := NewSocketBinder(BinderOptions{Validator: &fakeValidator{results: []struct {
		info BoundPathInfo
		err  error
	}{{info: lb}}}})
	if _, _, err := b.DialBoundTCP(ctx, BindRequest{
		Ref: ref, DestIP: netip.MustParseAddr("127.0.0.1"), DestPort: 80, Family: domain.AddressFamilyIPv4, Policy: BindStrict,
	}); err == nil {
		t.Fatal("production strict binder must reject loopback")
	}
}

func TestWindowsNativeBoundTCPEcho(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Find loopback IPv4 interface index dynamically.
	res, err := NewDiscoverer().Discover(ctx)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	var loIdx uint32
	for _, it := range res.Interfaces {
		if it.NativeType == windows.IF_TYPE_SOFTWARE_LOOPBACK && it.IPv4IfIndex != 0 {
			loIdx = it.IPv4IfIndex
			break
		}
	}
	if loIdx == 0 {
		t.Fatal("loopback IPv4 interface index not found")
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	go func() {
		c, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 8)
		n, _ := c.Read(buf)
		_, _ = c.Write(buf[:n])
	}()

	ref := BindingRef{ProcessInstance: "proc_win_nat", InterfaceID: "if_lo", Generation: 1}
	lb := BoundPathInfo{
		ProcessInstance: ref.ProcessInstance,
		InterfaceID:     ref.InterfaceID,
		Generation:      ref.Generation,
		IPv4IfIndex:     loIdx,
		AdminUp:         true,
		OperUp:          true,
		Fresh:           true,
		Loopback:        true,
		Addresses:       []AddressObservation{{IP: "127.0.0.1", Family: domain.AddressFamilyIPv4, PrefixLen: 8, Scope: "loopback"}},
	}
	// Exercises the REAL production nativeBindSocket (NO no-op hook!) end-to-end with TCP exchange.
	b, err := NewSocketBinder(BinderOptions{
		Validator: &fakeValidator{results: []struct {
			info BoundPathInfo
			err  error
		}{{info: lb}}},
		AllowLoopbackTest: true,
	})
	if err != nil {
		t.Fatalf("NewSocketBinder: %v", err)
	}
	conn, bRes, err := b.DialBoundTCP(ctx, BindRequest{
		Ref: ref, DestIP: netip.MustParseAddr("127.0.0.1"), DestPort: port, Family: domain.AddressFamilyIPv4, Timeout: 3 * time.Second, Policy: BindStrict,
	})
	if err != nil {
		t.Fatalf("native-bound DialBoundTCP failed: %v (res=%+v)", err, bRes)
	}
	defer conn.Close()
	if !bRes.OptionApplied || !bRes.OptionReadbackOK || !bRes.Connected || !bRes.PostConnectValid || bRes.EgressVerified {
		t.Fatalf("unexpected native BindResult: %+v", bRes)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("echo")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "echo" {
		t.Fatalf("echo mismatch: %q err=%v", string(buf), err)
	}
	t.Logf("Windows native-bound TCP echo PASS: opt=%s applied=%v readback=%v connected=%v egress_verified=%v",
		bRes.NativeOptionName, bRes.OptionApplied, bRes.OptionReadbackOK, bRes.Connected, bRes.EgressVerified)
}
