//go:build windows

package platform

import (
	"fmt"
	"syscall"

	"golang.org/x/sys/windows"

	"netweave.local/netweave/internal/domain"
)

// Microsoft Learn ws2ipdef.h constants (absent from golang.org/x/sys/windows v0.49.0):
//   - IP_UNICAST_IF   = 31 under IPPROTO_IP   (4-byte ifIndex in NETWORK byte order)
//   - IPV6_UNICAST_IF = 31 under IPPROTO_IPV6 (4-byte ifIndex in HOST byte order)
const (
	winIPUnicastIF   = 31
	winIPv6UnicastIF = 31
)

func nativeBindSocket(rc syscall.RawConn, info BoundPathInfo, fam domain.AddressFamily) (BindOptionReport, error) {
	var rep BindOptionReport
	var innerErr error

	ctrlErr := rc.Control(func(fd uintptr) {
		rep, innerErr = applyWindowsUnicastIF(windows.Handle(fd), info, fam)
	})
	if ctrlErr != nil {
		if innerErr != nil {
			return rep, innerErr
		}
		return rep, domain.NewError(domain.ErrBindFailed, "RAWCONN_CONTROL_FAILED", "RawConn.Control failed during Windows socket binding", ctrlErr)
	}
	return rep, innerErr
}

func applyWindowsUnicastIF(fd windows.Handle, info BoundPathInfo, fam domain.AddressFamily) (BindOptionReport, error) {
	switch fam {
	case domain.AddressFamilyIPv4:
		rep := BindOptionReport{OptionName: "IP_UNICAST_IF"}
		encoded, err := EncodeWinIPv4UnicastIF(info.IPv4IfIndex)
		if err != nil {
			return rep, err
		}
		if err := windows.SetsockoptInt(fd, windows.IPPROTO_IP, winIPUnicastIF, int(encoded)); err != nil {
			return rep, translateWinSockError("WIN_IP_UNICAST_IF_FAILED", "IP_UNICAST_IF setsockopt failed", err)
		}
		rep.Applied = true
		rawBack, gErr := windows.GetsockoptInt(fd, windows.IPPROTO_IP, winIPUnicastIF)
		if gErr != nil {
			rep.ReadbackNote = "readback_unavailable"
			return rep, nil
		}
		// Documented Winsock asymmetry verified live on Windows 11:
		// setsockopt(IP_UNICAST_IF) takes network byte order, whereas getsockopt returns host byte order.
		// Strict exact match only — no permissive swapped-order fallback (BIND-03).
		gotIdx := uint32(rawBack)
		if gotIdx == info.IPv4IfIndex {
			rep.ReadbackOK = true
			rep.ReadbackNote = "verified_match_host_order_readback"
		} else {
			rep.ReadbackNote = fmt.Sprintf("readback_mismatch:%d!=%d", gotIdx, info.IPv4IfIndex)
		}
		return rep, nil

	case domain.AddressFamilyIPv6:
		rep := BindOptionReport{OptionName: "IPV6_UNICAST_IF"}
		encoded, err := EncodeWinIPv6UnicastIF(info.IPv6IfIndex)
		if err != nil {
			return rep, err
		}
		if err := windows.SetsockoptInt(fd, windows.IPPROTO_IPV6, winIPv6UnicastIF, int(encoded)); err != nil {
			return rep, translateWinSockError("WIN_IPV6_UNICAST_IF_FAILED", "IPV6_UNICAST_IF setsockopt failed", err)
		}
		rep.Applied = true
		rawBack, gErr := windows.GetsockoptInt(fd, windows.IPPROTO_IPV6, winIPv6UnicastIF)
		if gErr != nil {
			rep.ReadbackNote = "readback_unavailable"
			return rep, nil
		}
		if uint32(rawBack) == info.IPv6IfIndex {
			rep.ReadbackOK = true
			rep.ReadbackNote = "verified_match"
		} else {
			rep.ReadbackNote = fmt.Sprintf("readback_mismatch:%d!=%d", uint32(rawBack), info.IPv6IfIndex)
		}
		return rep, nil

	default:
		return BindOptionReport{}, domain.NewError(domain.ErrInvalidConfig, "INVALID_FAMILY", "unsupported socket address family", nil)
	}
}

func translateWinSockError(code, msg string, err error) error {
	switch err {
	case windows.WSAEACCES:
		return domain.NewError(domain.ErrPolicyRejected, "BIND_PERMISSION_DENIED", msg, err)
	case windows.WSAENOPROTOOPT, windows.WSAEOPNOTSUPP:
		return domain.NewError(domain.ErrUnsupportedCapability, code, msg, err)
	default:
		return domain.NewError(domain.ErrBindFailed, code, msg, err)
	}
}
