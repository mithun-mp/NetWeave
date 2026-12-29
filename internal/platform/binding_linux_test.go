//go:build linux

package platform

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"netweave.local/netweave/internal/domain"
)

func TestLinuxNativeBindToDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := NewDiscoverer().Discover(ctx)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	var devName string
	for _, it := range res.Interfaces {
		if it.Name != "" && it.OperState == domain.OperStateUp {
			devName = it.Name
			break
		}
	}
	if devName == "" && len(res.Interfaces) > 0 {
		devName = res.Interfaces[0].Name
	}
	if devName == "" {
		t.Fatal("no Linux network interface discovered")
	}

	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, unix.IPPROTO_TCP)
	if err != nil {
		t.Fatalf("socket: %v", err)
	}
	defer unix.Close(fd)

	rep, err := applyLinuxBindToDevice(fd, devName)
	if err != nil {
		// Unprivileged kernels may deny SO_BINDTODEVICE with EPERM/EACCES -> must translate cleanly!
		if errors.Is(err, domain.ErrPolicyRejected) || errors.Is(err, domain.ErrUnsupportedCapability) {
			t.Logf("Linux SO_BINDTODEVICE honestly denied in this environment (expected without CAP_NET_RAW on restricted kernels): %v", err)
			return
		}
		t.Fatalf("unexpected SO_BINDTODEVICE error: %v", err)
	}
	t.Logf("Linux native SO_BINDTODEVICE PASS: applied=%v readback_ok=%v note=%s", rep.Applied, rep.ReadbackOK, rep.ReadbackNote)
}

func TestLinuxNativeBoundTCPEcho(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := NewDiscoverer().Discover(ctx)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	var loName string
	for _, it := range res.Interfaces {
		if it.NativeType == 772 && it.Name != "" { // ARPHRD_LOOPBACK
			loName = it.Name
			break
		}
	}
	if loName == "" {
		t.Skip("loopback interface name unavailable")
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

	ref := BindingRef{ProcessInstance: "proc_lnx_nat", InterfaceID: "if_lo", Generation: 1}
	lb := BoundPathInfo{
		ProcessInstance: ref.ProcessInstance,
		InterfaceID:     ref.InterfaceID,
		Generation:      ref.Generation,
		NativeName:      loName,
		AdminUp:         true,
		OperUp:          true,
		Fresh:           true,
		Loopback:        true,
		Addresses:       []AddressObservation{{IP: "127.0.0.1", Family: domain.AddressFamilyIPv4, PrefixLen: 8, Scope: "loopback"}},
	}
	b, _ := NewSocketBinder(BinderOptions{
		Validator: &fakeValidator{results: []struct {
			info BoundPathInfo
			err  error
		}{{info: lb}}},
		AllowLoopbackTest: true,
	})
	conn, bRes, err := b.DialBoundTCP(ctx, BindRequest{
		Ref: ref, DestIP: netip.MustParseAddr("127.0.0.1"), DestPort: port, Family: domain.AddressFamilyIPv4, Timeout: 3 * time.Second, Policy: BindStrict,
	})
	if err != nil {
		if errors.Is(err, domain.ErrPolicyRejected) || errors.Is(err, domain.ErrUnsupportedCapability) {
			t.Logf("Linux native-bound TCP honestly denied by kernel policy: %v", err)
			return
		}
		t.Fatalf("Linux native-bound DialBoundTCP failed: %v (res=%+v)", err, bRes)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("echo")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "echo" {
		t.Fatalf("echo mismatch: %q err=%v", string(buf), err)
	}
	t.Logf("Linux native-bound TCP echo PASS: opt=%s applied=%v readback=%v connected=%v egress_verified=%v",
		bRes.NativeOptionName, bRes.OptionApplied, bRes.OptionReadbackOK, bRes.Connected, bRes.EgressVerified)
}
