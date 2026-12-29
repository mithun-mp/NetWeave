package platform

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"syscall"
	"time"

	"netweave.local/netweave/internal/domain"
)

// BindPolicy governs interface-binding strictness.
// Native binding providers ONLY execute BindStrict (fail-closed); policy-authorized fallback
// belongs exclusively to internal/orchestrator prior to establishing a connection.
type BindPolicy string

const (
	BindStrict BindPolicy = "strict"
)

// EvidenceLevel honestly separates socket-option success from physically verified egress (P03-P04).
type EvidenceLevel string

const (
	EvidenceNone                   EvidenceLevel = "none"
	EvidencePotential              EvidenceLevel = "binding_potential"
	EvidenceOptionApplied          EvidenceLevel = "option_applied"
	EvidenceOptionReadbackVerified EvidenceLevel = "option_readback_verified"
	EvidenceSourceConfirmed        EvidenceLevel = "source_confirmed"
	EvidenceConnected              EvidenceLevel = "controlled_connection_established"
	EvidenceEgressObserved         EvidenceLevel = "egress_observed"
	EvidencePhysicalValidated      EvidenceLevel = "physical_path_validated"
)

// BindingRef identifies the exact process run, runtime interface slot, and generation to bind to.
type BindingRef struct {
	ProcessInstance domain.ProcessInstanceID   `json:"process_instance_id"`
	InterfaceID     domain.InterfaceID         `json:"interface_id"`
	Generation      domain.InterfaceGeneration `json:"generation"`
}

// BoundPathInfo is the consumer-owned projection of a validated runtime interface
// (keeps internal/platform independent of internal/netintel per DEPENDENCY_ARCHITECTURE.md).
type BoundPathInfo struct {
	ProcessInstance domain.ProcessInstanceID
	InterfaceID     domain.InterfaceID
	Generation      domain.InterfaceGeneration
	NativeName      string
	IPv4IfIndex     uint32
	IPv6IfIndex     uint32
	AdminUp         bool
	OperUp          bool
	Fresh           bool
	Uncertain       bool
	Loopback        bool
	Addresses       []AddressObservation
}

// PathValidator revalidates runtime path currency immediately before socket creation and after connect.
type PathValidator interface {
	Validate(ctx context.Context, ref BindingRef) (BoundPathInfo, error)
}

// BindRequest specifies a strict, literal-IP TCP dial bound to one explicit runtime interface.
type BindRequest struct {
	Ref      BindingRef
	DestIP   netip.Addr
	DestPort uint16
	Family   domain.AddressFamily
	SourceIP *netip.Addr
	Timeout  time.Duration
	Policy   BindPolicy
}

// BindOptionReport captures native setsockopt + readback evidence before connect.
type BindOptionReport struct {
	OptionName   string `json:"option_name"`
	Applied      bool   `json:"applied"`
	ReadbackOK   bool   `json:"readback_ok"`
	ReadbackNote string `json:"readback_note,omitempty"`
}

// BindResult records every distinct stage honestly — never conflating setsockopt with egress proof.
// EgressVerified is ALWAYS false in Phase 03.4 (requires P03-P04 packet/counter evidence).
type BindResult struct {
	RequestedPath     BindingRef           `json:"requested_path"`
	Family            domain.AddressFamily `json:"family"`
	DestAddr          string               `json:"dest_addr"`
	SelectedLocalAddr string               `json:"selected_local_addr,omitempty"`
	ActualLocalAddr   string               `json:"actual_local_addr,omitempty"`
	NativeOptionName  string               `json:"native_option_name,omitempty"`
	OptionApplied     bool                 `json:"option_applied"`
	OptionReadbackOK  bool                 `json:"option_readback_ok"`
	ReadbackNote      string               `json:"readback_note,omitempty"`
	Connected         bool                 `json:"connected"`
	PostConnectValid  bool                 `json:"post_connect_valid"`
	EgressVerified    bool                 `json:"egress_verified"`
	Evidence          EvidenceLevel        `json:"evidence"`
	ObservedAt        time.Time            `json:"observed_at"`
}

// SocketBinder establishes strict interface-bound TCP connections (MOD-13).
type SocketBinder struct {
	validator         PathValidator
	allowLoopbackTest bool
	now               func() time.Time
	applyOption       func(rc syscall.RawConn, info BoundPathInfo, fam domain.AddressFamily) (BindOptionReport, error)
	dialFn            func(ctx context.Context, network, addr string, localAddr net.Addr, ctrl func(network, address string, c syscall.RawConn) error) (net.Conn, error)
}

// BinderOptions configures a SocketBinder. Production callers leave AllowLoopbackTest=false
// and Leave hooks nil to use native OS binding and net.Dialer.
type BinderOptions struct {
	Validator         PathValidator
	AllowLoopbackTest bool
	Now               func() time.Time
}

// NewSocketBinder constructs a strict MOD-13 TCP binder.
func NewSocketBinder(opts BinderOptions) (*SocketBinder, error) {
	if opts.Validator == nil {
		return nil, domain.NewError(domain.ErrInvalidConfig, "NIL_PATH_VALIDATOR", "socket binder requires a non-nil PathValidator", nil)
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &SocketBinder{
		validator:         opts.Validator,
		allowLoopbackTest: opts.AllowLoopbackTest,
		now:               now,
		applyOption:       nativeBindSocket,
		dialFn:            defaultControlDial,
	}, nil
}

const (
	defaultBindTimeout = 5 * time.Second
	maxBindTimeout     = 30 * time.Second
)

// DialBoundTCP strictly validates req, binds the outgoing socket to the requested runtime interface,
// dials the literal IP destination using explicit tcp4/tcp6 (zero DNS!), and revalidates path
// currency and local address after connect.
//
// Ownership: caller owns the returned net.Conn ONLY when err == nil; canceling ctx after a
// successful return does NOT automatically close the established connection. On any error,
// DialBoundTCP closes any partially established socket before returning.
func (b *SocketBinder) DialBoundTCP(ctx context.Context, req BindRequest) (net.Conn, BindResult, error) {
	res := BindResult{
		RequestedPath:  req.Ref,
		Family:         req.Family,
		EgressVerified: false,
		Evidence:       EvidenceNone,
		ObservedAt:     b.now().UTC(),
	}
	if err := ValidateBindRequest(&req); err != nil {
		return nil, res, err
	}
	if err := ctx.Err(); err != nil {
		return nil, res, domain.NewError(domain.ErrCanceled, "BIND_CANCELED", "context canceled before binding", err)
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultBindTimeout
	}
	if timeout > maxBindTimeout {
		timeout = maxBindTimeout
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Pre-connect path validation (without holding any registry lock across network ops).
	info, err := b.validator.Validate(dialCtx, req.Ref)
	if err != nil {
		return nil, res, err
	}
	if err := ValidatePathState(info, req.Ref, b.allowLoopbackTest); err != nil {
		return nil, res, err
	}
	res.Evidence = EvidencePotential

	srcIP, err := SelectSourceAddress(info, req.DestIP, req.Family, req.SourceIP)
	if err != nil {
		return nil, res, err
	}
	res.SelectedLocalAddr = srcIP.String()

	zone := ""
	if srcIP.Is6() && srcIP.IsLinkLocalUnicast() {
		zone = selectIPv6Zone(info, srcIP)
	}
	localTCP := &net.TCPAddr{
		IP:   srcIP.AsSlice(),
		Port: 0,
		Zone: zone,
	}

	destStr := net.JoinHostPort(formatDestIP(req.DestIP, info, zone), strconv.Itoa(int(req.DestPort)))
	res.DestAddr = destStr

	var optReport BindOptionReport
	var optErr error
	ctrl := func(network, _ string, rc syscall.RawConn) error {
		rep, err := b.applyOption(rc, info, req.Family)
		optReport = rep
		optErr = err
		return err
	}

	conn, dialErr := b.dialFn(dialCtx, string(req.Family), destStr, localTCP, ctrl)
	res.NativeOptionName = optReport.OptionName
	res.OptionApplied = optReport.Applied
	res.OptionReadbackOK = optReport.ReadbackOK
	res.ReadbackNote = optReport.ReadbackNote
	if optReport.Applied {
		res.Evidence = EvidenceOptionApplied
		if optReport.ReadbackOK {
			res.Evidence = EvidenceOptionReadbackVerified
		}
	}

	if optErr != nil {
		if conn != nil {
			_ = conn.Close()
		}
		return nil, res, optErr
	}
	if dialErr != nil {
		if conn != nil {
			_ = conn.Close()
		}
		return nil, res, translateDialError(ctx, dialCtx, dialErr)
	}
	res.Connected = true

	// Post-connect check 1: confirm actual socket source IP matches selected interface address.
	if conn.LocalAddr() != nil {
		res.ActualLocalAddr = conn.LocalAddr().String()
	}
	if err := VerifyLocalAddr(conn.LocalAddr(), srcIP); err != nil {
		_ = conn.Close()
		return nil, res, err
	}
	res.Evidence = EvidenceSourceConfirmed

	// Post-connect check 2: revalidate runtime generation (race window guard).
	postInfo, err := b.validator.Validate(dialCtx, req.Ref)
	if err != nil {
		_ = conn.Close()
		return nil, res, domain.NewError(domain.ErrStaleInterface, "POST_CONNECT_STALE_PATH", "interface generation invalidated during dial", err)
	}
	if err := ValidatePathState(postInfo, req.Ref, b.allowLoopbackTest); err != nil {
		_ = conn.Close()
		return nil, res, domain.NewError(domain.ErrStaleInterface, "POST_CONNECT_INVALID_STATE", "interface state changed during dial", err)
	}

	res.PostConnectValid = true
	res.Evidence = EvidenceConnected
	// EgressVerified remains strictly false (requires P03-P04 packet/counter evidence).
	res.ObservedAt = b.now().UTC()
	return conn, res, nil
}

func defaultControlDial(ctx context.Context, network, addr string, localAddr net.Addr, ctrl func(network, address string, c syscall.RawConn) error) (net.Conn, error) {
	d := net.Dialer{
		LocalAddr: localAddr,
		Control:   ctrl,
		// Disable Go's Happy Eyeballs fallback across address families.
		FallbackDelay: -1,
	}
	return d.DialContext(ctx, network, addr)
}

func formatDestIP(dest netip.Addr, info BoundPathInfo, fallbackZone string) string {
	if dest.Is6() && dest.IsLinkLocalUnicast() && dest.Zone() == "" {
		z := fallbackZone
		if z == "" && info.IPv6IfIndex != 0 {
			z = strconv.FormatUint(uint64(info.IPv6IfIndex), 10)
		} else if z == "" {
			z = info.NativeName
		}
		if z != "" {
			return dest.WithZone(z).String()
		}
	}
	return dest.String()
}

func selectIPv6Zone(info BoundPathInfo, src netip.Addr) string {
	if src.Zone() != "" {
		return src.Zone()
	}
	for _, a := range info.Addresses {
		if a.Zone != "" && a.IP == src.String() {
			return a.Zone
		}
	}
	if info.IPv6IfIndex != 0 {
		return strconv.FormatUint(uint64(info.IPv6IfIndex), 10)
	}
	return info.NativeName
}

func translateDialError(callerCtx, dialCtx context.Context, err error) error {
	var domErr *domain.ErrorInfo
	if errors.As(err, &domErr) {
		return err
	}
	if callerCtx.Err() != nil {
		return domain.NewError(domain.ErrCanceled, "BIND_DIAL_CANCELED", "bound TCP dial canceled", callerCtx.Err())
	}
	if dialCtx.Err() == context.DeadlineExceeded {
		return domain.NewError(domain.ErrTimeout, "BIND_DIAL_TIMEOUT", "bound TCP dial timed out", err)
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return domain.NewError(domain.ErrTimeout, "BIND_DIAL_TIMEOUT", "bound TCP dial timed out", err)
	}
	return domain.NewError(domain.ErrBindFailed, "BIND_DIAL_FAILED", "bound TCP dial failed", err)
}
