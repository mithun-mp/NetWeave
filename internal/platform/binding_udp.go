package platform

import (
	"context"
	"net"
	"strconv"
	"syscall"

	"netweave.local/netweave/internal/domain"
)

// DialBoundUDP establishes a connected, strictly interface-bound UDP socket for internal
// scoped DNS transport only (NOT SOCKS5 UDP ASSOCIATE).
// It reuses SocketBinder's PathValidator, nativeBindSocket, and source-address rules.
func (b *SocketBinder) DialBoundUDP(ctx context.Context, req BindRequest) (net.Conn, BindResult, error) {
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
		return nil, res, domain.NewError(domain.ErrCanceled, "BIND_UDP_CANCELED", "context canceled before UDP bind", err)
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
	localUDP := &net.UDPAddr{
		IP:   srcIP.AsSlice(),
		Port: 0,
		Zone: zone,
	}
	udpNet := "udp4"
	if req.Family == domain.AddressFamilyIPv6 {
		udpNet = "udp6"
	}
	destStr := net.JoinHostPort(formatDestIP(req.DestIP, info, zone), strconv.Itoa(int(req.DestPort)))
	res.DestAddr = destStr

	var optReport BindOptionReport
	var optErr error
	ctrl := func(_, _ string, rc syscall.RawConn) error {
		rep, err := b.applyOption(rc, info, req.Family)
		optReport = rep
		optErr = err
		return err
	}

	conn, dialErr := b.dialFn(dialCtx, udpNet, destStr, localUDP, ctrl)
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

	if conn.LocalAddr() != nil {
		res.ActualLocalAddr = conn.LocalAddr().String()
	}
	udpLocal, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		_ = conn.Close()
		return nil, res, domain.NewError(domain.ErrBindFailed, "UNEXPECTED_UDP_LOCAL_ADDR", "connected UDP socket LocalAddr is not UDP", nil)
	}
	if err := VerifyLocalAddr(&net.TCPAddr{IP: udpLocal.IP, Port: udpLocal.Port, Zone: udpLocal.Zone}, srcIP); err != nil {
		_ = conn.Close()
		return nil, res, err
	}
	res.Evidence = EvidenceSourceConfirmed

	postInfo, err := b.validator.Validate(dialCtx, req.Ref)
	if err != nil {
		_ = conn.Close()
		return nil, res, domain.NewError(domain.ErrStaleInterface, "POST_CONNECT_STALE_PATH", "interface generation invalidated during UDP bind", err)
	}
	if err := ValidatePathState(postInfo, req.Ref, b.allowLoopbackTest); err != nil {
		_ = conn.Close()
		return nil, res, domain.NewError(domain.ErrStaleInterface, "POST_CONNECT_INVALID_STATE", "interface state changed during UDP bind", err)
	}

	res.PostConnectValid = true
	res.Evidence = EvidenceConnected
	res.ObservedAt = b.now().UTC()
	return conn, res, nil
}
