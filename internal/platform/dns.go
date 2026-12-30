package platform

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"netweave.local/netweave/internal/domain"
)

// DNSServerAvailability distinguishes known server lists from confirmed-empty or unavailable metadata.
type DNSServerAvailability string

const (
	DNSServersKnown          DNSServerAvailability = "known"
	DNSServersConfirmedEmpty DNSServerAvailability = "confirmed_empty"
	DNSServersUnavailable    DNSServerAvailability = "unavailable"
)

// DNSServerSet represents explicitly authorized DNS servers scoped to one interface.
type DNSServerSet struct {
	Availability DNSServerAvailability
	Servers      []netip.AddrPort
	Source       string // e.g. "interface-metadata" | "explicit-path-config"
}

// DNSQueryRequest asks ScopedResolver to resolve a hostname strictly through one runtime path.
type DNSQueryRequest struct {
	Ref         BindingRef
	Hostname    string
	RecordType  DNSRecordType
	Servers     DNSServerSet
	Timeout     time.Duration
	MaxAttempts int
}

// DNSResult reports scoped DNS evidence without claiming physical packet egress proof.
type DNSResult struct {
	RequestedPath  BindingRef    `json:"requested_path"`
	Hostname       string        `json:"hostname"`
	RecordType     DNSRecordType `json:"record_type"`
	Addrs          []netip.Addr  `json:"addrs"`
	MinTTL         time.Duration `json:"min_ttl"`
	Transport      string        `json:"transport"` // "udp" | "tcp" | "literal-bypass"
	ServerUsed     string        `json:"server_used,omitempty"`
	EgressVerified bool          `json:"egress_verified"`
	ObservedAt     time.Time     `json:"observed_at"`
}

const (
	defaultDNSTimeout = 3 * time.Second
	maxDNSTimeout     = 15 * time.Second
	defaultDNSMaxTry  = 3
)

// ScopedResolver performs explicit interface-bound DNS resolution (MOD-12) using SocketBinder.
// It NEVER invokes Go's system resolver, hosts file, search suffixes, or public fallback DNS.
type ScopedResolver struct {
	binder *SocketBinder
	now    func() time.Time
}

// NewScopedResolver constructs a ScopedResolver backed by an initialized strict SocketBinder.
func NewScopedResolver(binder *SocketBinder) (*ScopedResolver, error) {
	if binder == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_SOCKET_BINDER", "scoped resolver requires non-nil SocketBinder", nil)
	}
	return &ScopedResolver{
		binder: binder,
		now:    binder.now,
	}, nil
}

// Resolve executes bounded, strictly interface-scoped A or AAAA resolution.
// Truncated UDP responses retry over TCP using the SAME server and SAME runtime interface.
func (r *ScopedResolver) Resolve(ctx context.Context, req DNSQueryRequest) (DNSResult, error) {
	out := DNSResult{
		RequestedPath:  req.Ref,
		Hostname:       req.Hostname,
		RecordType:     req.RecordType,
		EgressVerified: false,
		ObservedAt:     r.now().UTC(),
	}
	if err := ctx.Err(); err != nil {
		return out, domain.NewError(domain.ErrCanceled, "DNS_CANCELED", "context canceled before DNS resolution", err)
	}
	fqdn, isLit, litAddr, err := ValidateAndNormalizeHostname(req.Hostname)
	if err != nil {
		return out, err
	}
	if isLit {
		// Literal IP bypasses DNS completely.
		if (req.RecordType == DNSTypeA && !litAddr.Is4()) || (req.RecordType == DNSTypeAAAA && !litAddr.Is6()) {
			return out, domain.NewError(domain.ErrInvalidConfig, "DNS_FAMILY_MISMATCH", "literal IP does not match requested record type", nil)
		}
		out.Addrs = []netip.Addr{litAddr}
		out.Transport = "literal-bypass"
		return out, nil
	}
	out.Hostname = fqdn

	servers, err := SelectDNSServers(req.Servers)
	if err != nil {
		return out, err
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultDNSTimeout
	}
	if timeout > maxDNSTimeout {
		timeout = maxDNSTimeout
	}
	maxTry := req.MaxAttempts
	if maxTry <= 0 {
		maxTry = defaultDNSMaxTry
	}
	if maxTry > len(servers) {
		maxTry = len(servers)
	}

	resCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Ensure runtime path is valid before issuing any query.
	if _, err := r.binder.validator.Validate(resCtx, req.Ref); err != nil {
		return out, err
	}

	var lastErr error
	for i := 0; i < maxTry; i++ {
		if resCtx.Err() != nil {
			if ctx.Err() != nil {
				return out, domain.NewError(domain.ErrCanceled, "DNS_CANCELED", "DNS resolution canceled", ctx.Err())
			}
			return out, domain.NewError(domain.ErrTimeout, "DNS_TIMEOUT", "DNS resolution exceeded total deadline", resCtx.Err())
		}
		srv := servers[i]
		txID, idErr := newDNSTxID()
		if idErr != nil {
			return out, idErr
		}
		query, qErr := buildDNSQueryPacket(txID, fqdn, req.RecordType)
		if qErr != nil {
			return out, qErr
		}

		srvFam := domain.AddressFamilyIPv4
		if srv.Addr().Is6() {
			srvFam = domain.AddressFamilyIPv6
		}
		bindReq := BindRequest{
			Ref:      req.Ref,
			DestIP:   srv.Addr(),
			DestPort: srv.Port(),
			Family:   srvFam,
			Timeout:  remaining(resCtx, timeout),
			Policy:   BindStrict,
		}

		// Step 1: Bound UDP query.
		udpConn, _, uErr := r.binder.DialBoundUDP(resCtx, bindReq)
		if uErr != nil {
			lastErr = uErr
			if errors.Is(uErr, domain.ErrStaleInterface) || errors.Is(uErr, domain.ErrPolicyRejected) || errors.Is(uErr, domain.ErrUnsupportedCapability) {
				return out, uErr
			}
			continue
		}
		dl, _ := resCtx.Deadline()
		rawResp, exErr := exchangeDNSUDP(udpConn, query, dl)
		_ = udpConn.Close()
		if exErr != nil {
			lastErr = exErr
			continue
		}

		// Verify generation still valid before accepting UDP response.
		if _, vErr := r.binder.validator.Validate(resCtx, req.Ref); vErr != nil {
			return out, domain.NewError(domain.ErrStaleInterface, "DNS_STALE_AFTER_UDP", "interface generation changed during DNS UDP query", vErr)
		}

		parsed, pErr := ParseAndValidateDNSResponse(rawResp, txID, fqdn, req.RecordType)
		if pErr != nil {
			// Definitive domain errors (NXDOMAIN/NODATA/REFUSED/CNAME loop) never fall back to another server.
			var domErr *domain.ErrorInfo
			if errors.As(pErr, &domErr) && !domErr.Retryable {
				return out, pErr
			}
			lastErr = pErr
			continue
		}

		transport := "udp"
		if parsed.Truncated {
			// Step 2: Same-server, same-interface RFC 7766 TCP retry!
			tcpConn, _, tErr := r.binder.DialBoundTCP(resCtx, bindReq)
			if tErr != nil {
				return out, tErr
			}
			dl2, _ := resCtx.Deadline()
			tcpResp, tExErr := exchangeDNSTCP(tcpConn, query, dl2)
			_ = tcpConn.Close()
			if tExErr != nil {
				return out, tExErr
			}
			if _, vErr := r.binder.validator.Validate(resCtx, req.Ref); vErr != nil {
				return out, domain.NewError(domain.ErrStaleInterface, "DNS_STALE_AFTER_TCP", "interface generation changed during DNS TCP retry", vErr)
			}
			parsed, pErr = ParseAndValidateDNSResponse(tcpResp, txID, fqdn, req.RecordType)
			if pErr != nil {
				return out, pErr
			}
			if parsed.Truncated {
				return out, domain.NewError(domain.ErrDNSFailure, "DNS_TCP_TRUNCATED", "DNS TCP response unexpectedly truncated", nil)
			}
			transport = "tcp"
		}

		out.Addrs = parsed.Addrs
		out.MinTTL = parsed.MinTTL
		out.Transport = transport
		out.ServerUsed = srv.String()
		out.ObservedAt = r.now().UTC()
		return out, nil
	}

	if lastErr == nil {
		lastErr = domain.NewError(domain.ErrDNSFailure, "DNS_ALL_SERVERS_FAILED", "all authorized DNS servers failed", nil)
	}
	return out, lastErr
}

// DialBoundHostRequest combines scoped DNS resolution with strict interface-bound TCP dialing.
type DialBoundHostRequest struct {
	Ref         BindingRef
	Host        string
	Port        uint16
	Family      domain.AddressFamily // tcp4 or tcp6
	Servers     DNSServerSet
	DNSTimeout  time.Duration
	DialTimeout time.Duration
}

// DialBoundHostResult returns both DNS and TCP binding evidence honestly.
type DialBoundHostResult struct {
	OriginalHost string     `json:"original_host"`
	DNS          *DNSResult `json:"dns,omitempty"`
	Bind         BindResult `json:"bind"`
}

// DialBoundHost resolves Host (unless literal IP) strictly through req.Ref, then dials a literal
// IP via SocketBinder.DialBoundTCP with zero second implicit DNS lookup or cross-interface fallback.
func (r *ScopedResolver) DialBoundHost(ctx context.Context, req DialBoundHostRequest) (net.Conn, DialBoundHostResult, error) {
	out := DialBoundHostResult{OriginalHost: req.Host}
	if !req.Family.Valid() {
		return nil, out, domain.NewError(domain.ErrInvalidConfig, "INVALID_FAMILY", "family must be tcp4 or tcp6", nil)
	}
	if req.Port == 0 {
		return nil, out, domain.NewError(domain.ErrInvalidConfig, "INVALID_DEST_PORT", "port must be in 1..65535", nil)
	}

	_, isLit, litAddr, err := ValidateAndNormalizeHostname(req.Host)
	if err != nil {
		return nil, out, err
	}

	var targets []netip.Addr
	if isLit {
		if (req.Family == domain.AddressFamilyIPv4 && !litAddr.Is4()) || (req.Family == domain.AddressFamilyIPv6 && !litAddr.Is6()) {
			return nil, out, domain.NewError(domain.ErrInvalidConfig, "FAMILY_MISMATCH", "literal IP does not match requested TCP family", nil)
		}
		targets = []netip.Addr{litAddr}
	} else {
		recType := DNSTypeA
		if req.Family == domain.AddressFamilyIPv6 {
			recType = DNSTypeAAAA
		}
		dnsRes, dErr := r.Resolve(ctx, DNSQueryRequest{
			Ref:        req.Ref,
			Hostname:   req.Host,
			RecordType: recType,
			Servers:    req.Servers,
			Timeout:    req.DNSTimeout,
		})
		out.DNS = &dnsRes
		if dErr != nil {
			return nil, out, dErr
		}
		targets = dnsRes.Addrs
	}

	var lastErr error
	maxDial := len(targets)
	if maxDial > 3 {
		maxDial = 3
	}
	for i := 0; i < maxDial; i++ {
		conn, bRes, bErr := r.binder.DialBoundTCP(ctx, BindRequest{
			Ref:      req.Ref,
			DestIP:   targets[i],
			DestPort: req.Port,
			Family:   req.Family,
			Timeout:  req.DialTimeout,
			Policy:   BindStrict,
		})
		out.Bind = bRes
		if bErr == nil {
			return conn, out, nil
		}
		lastErr = bErr
		// Stop immediately on stale/policy/unsupported/canceled errors (no hidden fallback).
		if errors.Is(bErr, domain.ErrStaleInterface) || errors.Is(bErr, domain.ErrPolicyRejected) ||
			errors.Is(bErr, domain.ErrUnsupportedCapability) || errors.Is(bErr, domain.ErrCanceled) {
			return nil, out, bErr
		}
	}
	return nil, out, lastErr
}

func remaining(ctx context.Context, fallback time.Duration) time.Duration {
	if dl, ok := ctx.Deadline(); ok {
		rem := time.Until(dl)
		if rem > 0 {
			return rem
		}
	}
	return fallback
}
