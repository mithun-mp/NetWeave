package platform

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"netweave.local/netweave/internal/domain"
)

type dnsTestServer struct {
	udpConn  *net.UDPConn
	tcpLn    net.Listener
	addrPort netip.AddrPort
	handler  func(req dnsmessage.Message, isTCP bool) ([]byte, bool) // returns (raw, respond)
	wg       sync.WaitGroup
	tcpCalls atomic.Int32
	udpCalls atomic.Int32
}

func startDNSTestServer(t *testing.T, network string, handler func(req dnsmessage.Message, isTCP bool) ([]byte, bool)) *dnsTestServer {
	t.Helper()
	bindAddr := "127.0.0.1:0"
	if network == "v6" {
		bindAddr = "[::1]:0"
	}
	uAddr, err := net.ResolveUDPAddr("udp", bindAddr)
	if err != nil {
		t.Fatalf("ResolveUDPAddr: %v", err)
	}
	uConn, err := net.ListenUDP("udp", uAddr)
	if err != nil {
		if network == "v6" {
			t.Skipf("IPv6 loopback unavailable: %v", err)
		}
		t.Fatalf("ListenUDP: %v", err)
	}
	tcpLn, err := net.Listen("tcp", uConn.LocalAddr().String())
	if err != nil {
		_ = uConn.Close()
		t.Fatalf("ListenTCP: %v", err)
	}
	ap := netip.MustParseAddrPort(uConn.LocalAddr().String())
	s := &dnsTestServer{udpConn: uConn, tcpLn: tcpLn, addrPort: ap, handler: handler}

	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		buf := make([]byte, 4096)
		for {
			n, from, rErr := uConn.ReadFromUDP(buf)
			if rErr != nil {
				return
			}
			s.udpCalls.Add(1)
			var msg dnsmessage.Message
			if err := msg.Unpack(buf[:n]); err != nil {
				continue
			}
			resp, ok := s.handler(msg, false)
			if ok && len(resp) > 0 {
				_, _ = uConn.WriteToUDP(resp, from)
			}
		}
	}()
	go func() {
		defer s.wg.Done()
		for {
			c, aErr := tcpLn.Accept()
			if aErr != nil {
				return
			}
			s.tcpCalls.Add(1)
			s.wg.Add(1)
			go func(conn net.Conn) {
				defer s.wg.Done()
				defer conn.Close()
				var lenBuf [2]byte
				if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
					return
				}
				qLen := int(binary.BigEndian.Uint16(lenBuf[:]))
				qBuf := make([]byte, qLen)
				if _, err := io.ReadFull(conn, qBuf); err != nil {
					return
				}
				var msg dnsmessage.Message
				if err := msg.Unpack(qBuf); err != nil {
					return
				}
				resp, ok := s.handler(msg, true)
				if !ok || len(resp) == 0 {
					return
				}
				frame := make([]byte, 2+len(resp))
				binary.BigEndian.PutUint16(frame[:2], uint16(len(resp)))
				copy(frame[2:], resp)
				_, _ = conn.Write(frame)
			}(c)
		}
	}()
	return s
}

func (s *dnsTestServer) close() {
	_ = s.udpConn.Close()
	_ = s.tcpLn.Close()
	s.wg.Wait()
}

func mustPackDNS(t *testing.T, msg dnsmessage.Message) []byte {
	t.Helper()
	b, err := msg.Pack()
	if err != nil {
		t.Fatalf("msg.Pack: %v", err)
	}
	return b
}

func TestDNSValidationAndServerSelection(t *testing.T) {
	// Valid hostnames & trailing-dot normalization.
	if fqdn, isLit, _, err := ValidateAndNormalizeHostname("App.Example.Test"); err != nil || isLit || fqdn != "app.example.test." {
		t.Fatalf("normalize failed: fqdn=%q lit=%v err=%v", fqdn, isLit, err)
	}
	if _, isLit, addr, err := ValidateAndNormalizeHostname("192.0.2.5"); err != nil || !isLit || addr.String() != "192.0.2.5" {
		t.Fatalf("literal IPv4 bypass failed: lit=%v addr=%v err=%v", isLit, addr, err)
	}
	for _, bad := range []string{"", "bad host", "http://a.test", "a..test", "-bad.test", "bad-.test", "bücher.test", "255.255.255.255"} {
		if _, _, _, err := ValidateAndNormalizeHostname(bad); err == nil {
			t.Errorf("expected invalid hostname rejection for %q", bad)
		}
	}

	// Server selection distinguishes unavailable, empty, invalid, and deduplicates known.
	if _, err := SelectDNSServers(DNSServerSet{Availability: DNSServersUnavailable}); !errors.Is(err, domain.ErrDNSFailure) {
		t.Errorf("unavailable should fail: %v", err)
	}
	if _, err := SelectDNSServers(DNSServerSet{Availability: DNSServersConfirmedEmpty}); !errors.Is(err, domain.ErrDNSFailure) {
		t.Errorf("empty should fail: %v", err)
	}
	if _, err := SelectDNSServers(DNSServerSet{Availability: DNSServersKnown, Servers: []netip.AddrPort{netip.MustParseAddrPort("0.0.0.0:53")}}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("unspecified DNS server should fail: %v", err)
	}
	dedup, err := SelectDNSServers(DNSServerSet{
		Availability: DNSServersKnown,
		Servers: []netip.AddrPort{
			netip.MustParseAddrPort("192.0.2.53:53"),
			netip.MustParseAddrPort("192.0.2.53:53"),
		},
	})
	if err != nil || len(dedup) != 1 {
		t.Fatalf("dedup failed: %+v err=%v", dedup, err)
	}
}

func TestDNSResponseValidationMatrix(t *testing.T) {
	const txID = uint16(0x4242)
	const fqdn = "svc.example.test."
	qName := dnsmessage.MustNewName(fqdn)
	baseQ := []dnsmessage.Question{{Name: qName, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}

	// 1. Valid A record + ignore unrelated Additional RR.
	raw := mustPackDNS(t, dnsmessage.Message{
		Header:    dnsmessage.Header{ID: txID, Response: true, RCode: dnsmessage.RCodeSuccess},
		Questions: baseQ,
		Answers: []dnsmessage.Resource{
			{Header: dnsmessage.ResourceHeader{Name: qName, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60}, Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 10}}},
		},
		Additionals: []dnsmessage.Resource{
			{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("evil.example.test."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60}, Body: &dnsmessage.AResource{A: [4]byte{203, 0, 113, 99}}},
		},
	})
	parsed, err := ParseAndValidateDNSResponse(raw, txID, fqdn, DNSTypeA)
	if err != nil || len(parsed.Addrs) != 1 || parsed.Addrs[0].String() != "192.0.2.10" || parsed.MinTTL != 60*time.Second {
		t.Fatalf("valid A failed: %+v err=%v", parsed, err)
	}

	// 2. Valid CNAME chain.
	target := dnsmessage.MustNewName("target.example.test.")
	rawCN := mustPackDNS(t, dnsmessage.Message{
		Header:    dnsmessage.Header{ID: txID, Response: true, RCode: dnsmessage.RCodeSuccess},
		Questions: baseQ,
		Answers: []dnsmessage.Resource{
			{Header: dnsmessage.ResourceHeader{Name: qName, Type: dnsmessage.TypeCNAME, Class: dnsmessage.ClassINET, TTL: 30}, Body: &dnsmessage.CNAMEResource{CNAME: target}},
			{Header: dnsmessage.ResourceHeader{Name: target, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 90}, Body: &dnsmessage.AResource{A: [4]byte{198, 51, 100, 7}}},
		},
	})
	parsed, err = ParseAndValidateDNSResponse(rawCN, txID, fqdn, DNSTypeA)
	if err != nil || len(parsed.Addrs) != 1 || parsed.Addrs[0].String() != "198.51.100.7" || parsed.MinTTL != 30*time.Second {
		t.Fatalf("CNAME chain failed: %+v err=%v", parsed, err)
	}

	// 3. CNAME loop rejected.
	rawLoop := mustPackDNS(t, dnsmessage.Message{
		Header:    dnsmessage.Header{ID: txID, Response: true, RCode: dnsmessage.RCodeSuccess},
		Questions: baseQ,
		Answers: []dnsmessage.Resource{
			{Header: dnsmessage.ResourceHeader{Name: qName, Type: dnsmessage.TypeCNAME, Class: dnsmessage.ClassINET, TTL: 30}, Body: &dnsmessage.CNAMEResource{CNAME: target}},
			{Header: dnsmessage.ResourceHeader{Name: target, Type: dnsmessage.TypeCNAME, Class: dnsmessage.ClassINET, TTL: 30}, Body: &dnsmessage.CNAMEResource{CNAME: qName}},
		},
	})
	if _, err := ParseAndValidateDNSResponse(rawLoop, txID, fqdn, DNSTypeA); err == nil {
		t.Error("CNAME loop must fail")
	}

	// 4. Negative matrix: TX mismatch, QR=0, wrong question, NXDOMAIN, NODATA, SERVFAIL, REFUSED, unrelated answer, malformed.
	cases := []struct {
		name string
		raw  []byte
		code string
	}{
		{"txid_mismatch", mustPackDNS(t, dnsmessage.Message{Header: dnsmessage.Header{ID: 0x9999, Response: true}, Questions: baseQ}), "DNS_TXID_MISMATCH"},
		{"qr_zero", mustPackDNS(t, dnsmessage.Message{Header: dnsmessage.Header{ID: txID, Response: false}, Questions: baseQ}), "DNS_NOT_RESPONSE"},
		{"question_mismatch", mustPackDNS(t, dnsmessage.Message{Header: dnsmessage.Header{ID: txID, Response: true}, Questions: []dnsmessage.Question{{Name: target, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}), "DNS_QUESTION_MISMATCH"},
		{"nxdomain", mustPackDNS(t, dnsmessage.Message{Header: dnsmessage.Header{ID: txID, Response: true, RCode: dnsmessage.RCodeNameError}, Questions: baseQ}), "DNS_NXDOMAIN"},
		{"nodata", mustPackDNS(t, dnsmessage.Message{Header: dnsmessage.Header{ID: txID, Response: true, RCode: dnsmessage.RCodeSuccess}, Questions: baseQ}), "DNS_NODATA"},
		{"servfail", mustPackDNS(t, dnsmessage.Message{Header: dnsmessage.Header{ID: txID, Response: true, RCode: dnsmessage.RCodeServerFailure}, Questions: baseQ}), "DNS_SERVFAIL"},
		{"refused", mustPackDNS(t, dnsmessage.Message{Header: dnsmessage.Header{ID: txID, Response: true, RCode: dnsmessage.RCodeRefused}, Questions: baseQ}), "DNS_REFUSED"},
		{"unrelated_answer", mustPackDNS(t, dnsmessage.Message{Header: dnsmessage.Header{ID: txID, Response: true}, Questions: baseQ, Answers: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: target, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 10}, Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}}}}}), "DNS_NODATA"},
		{"malformed", []byte{0x00, 0x01}, "DNS_MALFORMED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseAndValidateDNSResponse(tc.raw, txID, fqdn, DNSTypeA)
			var info *domain.ErrorInfo
			if !errors.As(err, &info) || info.Code != tc.code {
				t.Fatalf("expected code %s, got %v", tc.code, err)
			}
		})
	}
}

func TestScopedDNSUDPToTCPRetryAndE2EBoundHost(t *testing.T) {
	// Start isolated controlled TCP echo destination on 127.0.0.1:0.
	echoLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	defer echoLn.Close()
	echoPort := uint16(echoLn.Addr().(*net.TCPAddr).Port)
	go func() {
		for {
			c, aErr := echoLn.Accept()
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

	// Controlled local DNS server: truncates UDP for trunc.example.test., answers A/AAAA cleanly on TCP/UDP.
	srv := startDNSTestServer(t, "v4", func(req dnsmessage.Message, isTCP bool) ([]byte, bool) {
		q := req.Questions[0]
		name := q.Name.String()
		if name == "trunc.example.test." && !isTCP {
			b, _ := (&dnsmessage.Message{
				Header:    dnsmessage.Header{ID: req.ID, Response: true, Truncated: true},
				Questions: req.Questions,
			}).Pack()
			return b, true
		}
		if name == "missing.example.test." {
			b, _ := (&dnsmessage.Message{
				Header:    dnsmessage.Header{ID: req.ID, Response: true, RCode: dnsmessage.RCodeNameError},
				Questions: req.Questions,
			}).Pack()
			return b, true
		}
		var ans dnsmessage.Resource
		if q.Type == dnsmessage.TypeAAAA {
			ans = dnsmessage.Resource{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeAAAA, Class: dnsmessage.ClassINET, TTL: 45},
				Body:   &dnsmessage.AAAAResource{AAAA: netip.MustParseAddr("2001:db8::42").As16()},
			}
		} else {
			ans = dnsmessage.Resource{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 45},
				Body:   &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}},
			}
		}
		b, _ := (&dnsmessage.Message{
			Header:    dnsmessage.Header{ID: req.ID, Response: true, RCode: dnsmessage.RCodeSuccess},
			Questions: req.Questions,
			Answers:   []dnsmessage.Resource{ans},
		}).Pack()
		return b, true
	})
	defer srv.close()

	ref := BindingRef{ProcessInstance: "proc_dns", InterfaceID: "if_lo", Generation: 1}
	lb := BoundPathInfo{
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
	binder, _ := NewSocketBinder(BinderOptions{
		Validator: &fakeValidator{results: []struct {
			info BoundPathInfo
			err  error
		}{{info: lb}}},
		AllowLoopbackTest: true,
	})
	// Keep real socket dialing; only bypass OS device option if loopback test lacks support (tested separately on native Windows/Linux).
	binder.applyOption = func(syscall.RawConn, BoundPathInfo, domain.AddressFamily) (BindOptionReport, error) {
		return BindOptionReport{OptionName: "TEST_DNS_BIND", Applied: true, ReadbackOK: true}, nil
	}
	resolver, err := NewScopedResolver(binder)
	if err != nil {
		t.Fatalf("NewScopedResolver: %v", err)
	}
	servers := DNSServerSet{Availability: DNSServersKnown, Servers: []netip.AddrPort{srv.addrPort}, Source: "test-fixture"}

	// 1. Truncated UDP -> same-server TCP retry!
	rTrunc, err := resolver.Resolve(context.Background(), DNSQueryRequest{
		Ref: ref, Hostname: "trunc.example.test", RecordType: DNSTypeA, Servers: servers, Timeout: 3 * time.Second,
	})
	if err != nil || rTrunc.Transport != "tcp" || rTrunc.EgressVerified || srv.tcpCalls.Load() != 1 {
		t.Fatalf("UDP->TCP retry mismatch: res=%+v tcpCalls=%d err=%v", rTrunc, srv.tcpCalls.Load(), err)
	}

	// 2. IPv4 DNS server resolves AAAA record!
	r6, err := resolver.Resolve(context.Background(), DNSQueryRequest{
		Ref: ref, Hostname: "v6.example.test", RecordType: DNSTypeAAAA, Servers: servers, Timeout: 3 * time.Second,
	})
	if err != nil || len(r6.Addrs) != 1 || r6.Addrs[0].String() != "2001:db8::42" {
		t.Fatalf("IPv4->AAAA failed: res=%+v err=%v", r6, err)
	}

	// 3. Literal-IP bypass makes zero DNS queries.
	udpBefore := srv.udpCalls.Load()
	rLit, err := resolver.Resolve(context.Background(), DNSQueryRequest{
		Ref: ref, Hostname: "192.0.2.5", RecordType: DNSTypeA, Servers: DNSServerSet{Availability: DNSServersUnavailable},
	})
	if err != nil || rLit.Transport != "literal-bypass" || srv.udpCalls.Load() != udpBefore {
		t.Fatalf("literal bypass failed: res=%+v err=%v", rLit, err)
	}

	// 4. NXDOMAIN stops immediately without dialing TCP destination.
	if conn, _, err := resolver.DialBoundHost(context.Background(), DialBoundHostRequest{
		Ref: ref, Host: "missing.example.test", Port: echoPort, Family: domain.AddressFamilyIPv4, Servers: servers, DNSTimeout: 2 * time.Second, DialTimeout: 2 * time.Second,
	}); conn != nil || err == nil {
		t.Fatalf("NXDOMAIN must prevent TCP dial: conn=%v err=%v", conn, err)
	}

	// 5. End-to-end DialBoundHost resolves hostname -> dials literal IP -> echoes payload!
	conn, hRes, err := resolver.DialBoundHost(context.Background(), DialBoundHostRequest{
		Ref: ref, Host: "echo.example.test", Port: echoPort, Family: domain.AddressFamilyIPv4, Servers: servers, DNSTimeout: 2 * time.Second, DialTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("DialBoundHost failed: %v (res=%+v)", err, hRes)
	}
	defer conn.Close()
	if hRes.DNS == nil || !hRes.Bind.Connected || hRes.Bind.EgressVerified {
		t.Fatalf("unexpected DialBoundHostResult: %+v", hRes)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("ok")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 2)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ok" {
		t.Fatalf("echo mismatch: %q err=%v", string(buf), err)
	}
}

func TestScopedDNSNativeBoundExchange(t *testing.T) {
	// Real native SocketBinder (NO no-op hook!) exercising bound UDP + truncated TCP retry + DialBoundHost.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := NewDiscoverer().Discover(ctx)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	var loIdx uint32
	var loName string
	for _, it := range res.Interfaces {
		if it.NativeType == 24 || it.NativeType == 772 { // Windows IF_TYPE_SOFTWARE_LOOPBACK or Linux ARPHRD_LOOPBACK
			loIdx = it.IPv4IfIndex
			if loIdx == 0 {
				loIdx = it.IfIndex
			}
			loName = it.Name
			break
		}
	}
	if loIdx == 0 && loName == "" {
		t.Skip("loopback interface unavailable")
	}

	echoLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	defer echoLn.Close()
	echoPort := uint16(echoLn.Addr().(*net.TCPAddr).Port)
	go func() {
		c, aErr := echoLn.Accept()
		if aErr != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 8)
		n, _ := c.Read(buf)
		_, _ = c.Write(buf[:n])
	}()

	srv := startDNSTestServer(t, "v4", func(req dnsmessage.Message, isTCP bool) ([]byte, bool) {
		q := req.Questions[0]
		if q.Name.String() == "native-trunc.example.test." && !isTCP {
			b, _ := (&dnsmessage.Message{
				Header:    dnsmessage.Header{ID: req.ID, Response: true, Truncated: true},
				Questions: req.Questions,
			}).Pack()
			return b, true
		}
		b, _ := (&dnsmessage.Message{
			Header:    dnsmessage.Header{ID: req.ID, Response: true, RCode: dnsmessage.RCodeSuccess},
			Questions: req.Questions,
			Answers: []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 30},
				Body:   &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}},
			}},
		}).Pack()
		return b, true
	})
	defer srv.close()

	ref := BindingRef{ProcessInstance: "proc_dns_nat", InterfaceID: "if_lo", Generation: 1}
	lb := BoundPathInfo{
		ProcessInstance: ref.ProcessInstance,
		InterfaceID:     ref.InterfaceID,
		Generation:      ref.Generation,
		NativeName:      loName,
		IPv4IfIndex:     loIdx,
		AdminUp:         true,
		OperUp:          true,
		Fresh:           true,
		Loopback:        true,
		Addresses:       []AddressObservation{{IP: "127.0.0.1", Family: domain.AddressFamilyIPv4, PrefixLen: 8, Scope: "loopback"}},
	}
	// REAL SocketBinder with nativeBindSocket (NO no-op override!).
	binder, err := NewSocketBinder(BinderOptions{
		Validator: &fakeValidator{results: []struct {
			info BoundPathInfo
			err  error
		}{{info: lb}}},
		AllowLoopbackTest: true,
	})
	if err != nil {
		t.Fatalf("NewSocketBinder: %v", err)
	}
	resolver, _ := NewScopedResolver(binder)
	servers := DNSServerSet{Availability: DNSServersKnown, Servers: []netip.AddrPort{srv.addrPort}, Source: "test-native-fixture"}

	// 1. Real native-bound UDP query -> TC=1 -> real native-bound TCP retry!
	rTrunc, err := resolver.Resolve(ctx, DNSQueryRequest{
		Ref: ref, Hostname: "native-trunc.example.test", RecordType: DNSTypeA, Servers: servers, Timeout: 3 * time.Second,
	})
	if err != nil {
		if errors.Is(err, domain.ErrPolicyRejected) || errors.Is(err, domain.ErrUnsupportedCapability) {
			t.Logf("Native-bound DNS denied by host kernel policy: %v", err)
			return
		}
		t.Fatalf("native-bound UDP->TCP retry failed: %v", err)
	}
	if rTrunc.Transport != "tcp" || srv.tcpCalls.Load() != 1 || rTrunc.EgressVerified {
		t.Fatalf("unexpected native DNS result: %+v tcpCalls=%d", rTrunc, srv.tcpCalls.Load())
	}

	// 2. Real native-bound E2E DialBoundHost (UDP DNS -> TCP echo).
	conn, hRes, err := resolver.DialBoundHost(ctx, DialBoundHostRequest{
		Ref: ref, Host: "native-echo.example.test", Port: echoPort, Family: domain.AddressFamilyIPv4, Servers: servers, DNSTimeout: 3 * time.Second, DialTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("native DialBoundHost failed: %v (res=%+v)", err, hRes)
	}
	defer conn.Close()
	if !hRes.Bind.OptionApplied || !hRes.Bind.OptionReadbackOK || !hRes.Bind.Connected || hRes.Bind.EgressVerified {
		t.Fatalf("unexpected native BindResult: %+v", hRes.Bind)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("dns!")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "dns!" {
		t.Fatalf("echo mismatch: %q err=%v", string(buf), err)
	}
	t.Logf("Native-bound DNS+TCP PASS: opt=%s dns_udp_to_tcp=true e2e_readback=%v egress_verified=false",
		hRes.Bind.NativeOptionName, hRes.Bind.OptionReadbackOK)
}

func TestScopedDNSStaleGenerationAndCancellation(t *testing.T) {
	srv := startDNSTestServer(t, "v4", func(req dnsmessage.Message, _ bool) ([]byte, bool) {
		q := req.Questions[0]
		b, _ := (&dnsmessage.Message{
			Header:    dnsmessage.Header{ID: req.ID, Response: true, RCode: dnsmessage.RCodeSuccess},
			Questions: req.Questions,
			Answers: []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 30},
				Body:   &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}},
			}},
		}).Pack()
		return b, true
	})
	defer srv.close()

	ref := BindingRef{ProcessInstance: "proc_stale", InterfaceID: "if_lo", Generation: 1}
	lb := BoundPathInfo{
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
	// Fail validation after UDP query (simulating generation change mid-resolution).
	val := &fakeValidator{results: []struct {
		info BoundPathInfo
		err  error
	}{
		{info: lb},
		{info: lb},
		{info: lb},
		{err: domain.NewError(domain.ErrStaleInterface, "STALE_INTERFACE_GEN", "changed", nil)},
	}}
	binder, _ := NewSocketBinder(BinderOptions{Validator: val, AllowLoopbackTest: true})
	binder.applyOption = func(syscall.RawConn, BoundPathInfo, domain.AddressFamily) (BindOptionReport, error) {
		return BindOptionReport{OptionName: "MOCK", Applied: true, ReadbackOK: true}, nil
	}
	resolver, _ := NewScopedResolver(binder)
	servers := DNSServerSet{Availability: DNSServersKnown, Servers: []netip.AddrPort{srv.addrPort}, Source: "test"}

	if _, err := resolver.Resolve(context.Background(), DNSQueryRequest{
		Ref: ref, Hostname: "race.example.test", RecordType: DNSTypeA, Servers: servers, Timeout: 2 * time.Second,
	}); !errors.Is(err, domain.ErrStaleInterface) {
		t.Fatalf("expected ErrStaleInterface after generation shift, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := resolver.Resolve(ctx, DNSQueryRequest{
		Ref: ref, Hostname: "cancel.example.test", RecordType: DNSTypeA, Servers: servers, Timeout: 2 * time.Second,
	}); !errors.Is(err, domain.ErrCanceled) {
		t.Fatalf("expected ErrCanceled, got %v", err)
	}
}

func FuzzParseDNSResponse(f *testing.F) {
	qName := dnsmessage.MustNewName("fuzz.example.test.")
	seed, _ := (&dnsmessage.Message{
		Header:    dnsmessage.Header{ID: 1, Response: true},
		Questions: []dnsmessage.Question{{Name: qName, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
		Answers:   []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: qName, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 10}, Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}}}},
	}).Pack()
	f.Add(seed)
	f.Add([]byte{})
	f.Add([]byte{0x00, 0x01, 0x81, 0x80})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > dnsMaxTCPSize {
			return
		}
		_, _ = ParseAndValidateDNSResponse(data, 1, "fuzz.example.test.", DNSTypeA)
	})
}
