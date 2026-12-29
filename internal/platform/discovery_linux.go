//go:build linux

package platform

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"netweave.local/netweave/internal/domain"
)

const (
	linuxSysNetDir   = "/sys/class/net"
	nlReadBufSize    = 64 * 1024
	nlMaxDumpReads   = 256
	nlMaxTotalBytes  = 16 * 1024 * 1024
	nlDumpTimeoutSec = 2
	nlOverallTimeout = 5 * time.Second
)

type linuxDiscoverer struct{}

// NewDiscoverer returns the native read-only Linux NETLINK_ROUTE + sysfs discoverer.
func NewDiscoverer() Discoverer {
	return &linuxDiscoverer{}
}

func (d *linuxDiscoverer) Discover(ctx context.Context) (DiscoveryResult, error) {
	if err := ctx.Err(); err != nil {
		return DiscoveryResult{Platform: "linux", ObservedAt: time.Now().UTC(), Status: StatusFailed}, domain.NewError(domain.ErrCanceled, "DISCOVER_CANCELED", "interface discovery canceled", err)
	}

	res := DiscoveryResult{
		Platform:   "linux",
		ObservedAt: time.Now().UTC(),
		Status:     StatusComplete,
		Interfaces: []InterfaceObservation{},
	}

	links, lWarns, lIntr, err := dumpNetlinkLinks(ctx)
	res.Warnings = append(res.Warnings, lWarns...)
	if err != nil {
		res.Status = StatusFailed
		return res, err
	}

	addrs, aWarns, aIntr, aErr := dumpNetlinkAddrs(ctx)
	res.Warnings = append(res.Warnings, aWarns...)
	if aErr != nil {
		res.Status = StatusPartial
		res.Warnings = append(res.Warnings, Warning{Code: "NL_ADDR_PARTIAL", Message: aErr.Error()})
	}
	if lIntr || aIntr {
		res.Status = StatusIncomplete
		res.Warnings = append(res.Warnings, Warning{Code: "NL_DUMP_INTR", Message: "kernel reported interrupted netlink dump; inventory must not be treated as authoritative removal"})
	}

	knownIdx := make(map[uint32]struct{}, len(links))
	for _, lk := range links {
		knownIdx[lk.Index] = struct{}{}
	}
	addrByIdx := make(map[uint32][]AddressObservation, len(addrs))
	for _, a := range addrs {
		if _, ok := knownIdx[a.Index]; !ok {
			if res.Status == StatusComplete {
				res.Status = StatusPartial
			}
			res.Warnings = append(res.Warnings, Warning{Code: "NL_ORPHAN_ADDR", Message: fmt.Sprintf("address observed for ifIndex %d missing from link dump", a.Index)})
			continue
		}
		parsed, pErr := netip.ParseAddr(a.IP)
		if pErr != nil {
			continue
		}
		zone := ""
		if parsed.Is6() && parsed.IsLinkLocalUnicast() {
			zone = a.Label
		}
		fam, scope := classifyIPScope(parsed, zone)
		addrByIdx[a.Index] = append(addrByIdx[a.Index], AddressObservation{
			IP:        parsed.String(),
			Family:    fam,
			PrefixLen: int(a.PrefixLen),
			Scope:     scope,
			Zone:      zone,
		})
	}

	for _, lk := range links {
		admin := domain.OperStateDown
		if lk.Flags&unix.IFF_UP != 0 {
			admin = domain.OperStateUp
		}
		obs := InterfaceObservation{
			IfIndex:        lk.Index,
			Name:           lk.Name,
			FriendlyName:   lk.Name,
			NativeType:     uint32(lk.ARPHrdType),
			NativeTypeName: fmt.Sprintf("ARPHRD_%d", lk.ARPHrdType),
			AdminState:     admin,
			OperState:      lk.OperState,
			Carrier:        lk.Carrier,
			RawMTU:         lk.MTU,
			Addresses:      addrByIdx[lk.Index],
			Hints: HardwareHints{
				MAC:          lk.MAC,
				PermanentMAC: lk.PermanentMAC,
				LinkKind:     lk.LinkKind,
			},
			PreliminaryType: linuxPreliminaryHint(lk),
		}
		if lk.Name != "" {
			if eWarn := enrichFromSysfs(linuxSysNetDir, &obs); eWarn != nil {
				res.Warnings = append(res.Warnings, *eWarn)
			}
		}
		res.Interfaces = append(res.Interfaces, obs)
	}

	NormalizeResult(&res)
	return res, nil
}

func dumpNetlinkLinks(ctx context.Context) ([]rawLinkMsg, []Warning, bool, error) {
	req := buildNetlinkDumpRequest(unix.RTM_GETLINK, 1, ifInfoMsgLen)
	data, err := execNetlinkDump(ctx, req, 1)
	if err != nil {
		return nil, nil, false, err
	}
	var allLinks []rawLinkMsg
	var allWarns []Warning
	var intr bool
	for _, chunk := range data {
		links, _, _, ci, warns, pErr := parseNetlinkStream(chunk, binary.NativeEndian, 1)
		allLinks = append(allLinks, links...)
		allWarns = append(allWarns, warns...)
		if ci {
			intr = true
		}
		if pErr != nil {
			return allLinks, allWarns, true, pErr
		}
	}
	return allLinks, allWarns, intr, nil
}

func dumpNetlinkAddrs(ctx context.Context) ([]rawAddrMsg, []Warning, bool, error) {
	req := buildNetlinkDumpRequest(unix.RTM_GETADDR, 2, ifAddrMsgLen)
	data, err := execNetlinkDump(ctx, req, 2)
	if err != nil {
		return nil, nil, false, err
	}
	var allAddrs []rawAddrMsg
	var allWarns []Warning
	var intr bool
	for _, chunk := range data {
		_, addrs, _, ci, warns, pErr := parseNetlinkStream(chunk, binary.NativeEndian, 2)
		allAddrs = append(allAddrs, addrs...)
		allWarns = append(allWarns, warns...)
		if ci {
			intr = true
		}
		if pErr != nil {
			return allAddrs, allWarns, true, pErr
		}
	}
	return allAddrs, allWarns, intr, nil
}

func buildNetlinkDumpRequest(msgType uint16, seq uint32, payloadLen int) []byte {
	total := nlMsgHdrLen + payloadLen
	buf := make([]byte, total)
	binary.NativeEndian.PutUint32(buf[0:4], uint32(total))
	binary.NativeEndian.PutUint16(buf[4:6], msgType)
	binary.NativeEndian.PutUint16(buf[6:8], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	binary.NativeEndian.PutUint32(buf[8:12], seq)
	return buf
}

func execNetlinkDump(ctx context.Context, req []byte, expectedSeq uint32) ([][]byte, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, domain.NewError(domain.ErrUnsupportedCapability, "NL_SOCKET_OPEN", "failed opening NETLINK_ROUTE socket", err)
	}
	defer unix.Close(fd)

	tv := unix.Timeval{Sec: nlDumpTimeoutSec}
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv)
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, domain.NewError(domain.ErrInternal, "NL_SOCKET_BIND", "failed binding NETLINK_ROUTE socket", err)
	}
	if err := unix.Sendto(fd, req, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, domain.NewError(domain.ErrInternal, "NL_SEND", "failed sending netlink dump request", err)
	}

	var chunks [][]byte
	totalBytes := 0
	deadline := time.Now().Add(nlOverallTimeout)
	buf := make([]byte, nlReadBufSize)
	for i := 0; i < nlMaxDumpReads; i++ {
		if err := ctx.Err(); err != nil {
			return nil, domain.NewError(domain.ErrCanceled, "DISCOVER_CANCELED", "netlink dump canceled", err)
		}
		if time.Now().After(deadline) {
			return chunks, domain.NewError(domain.ErrTimeout, "NL_DEADLINE", "netlink dump exceeded overall deadline", nil)
		}
		n, _, recvFlags, from, err := unix.Recvmsg(fd, buf, nil, 0)
		if err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			if errors.Is(err, unix.ENOBUFS) {
				return chunks, domain.NewError(domain.ErrResourceExhausted, "NL_ENOBUFS", "kernel netlink receive buffer overflowed (ENOBUFS)", err)
			}
			return nil, domain.NewError(domain.ErrInternal, "NL_RECV", "failed receiving netlink dump response", err)
		}
		if recvFlags&unix.MSG_TRUNC != 0 {
			return chunks, domain.NewError(domain.ErrResourceExhausted, "NL_MSG_TRUNC", "netlink message truncated (MSG_TRUNC)", nil)
		}
		if nlFrom, ok := from.(*unix.SockaddrNetlink); !ok || nlFrom.Pid != 0 {
			// Ignore packets not originating from the kernel (PID 0).
			continue
		}
		totalBytes += n
		if totalBytes > nlMaxTotalBytes {
			return chunks, domain.NewError(domain.ErrResourceExhausted, "NL_BYTE_LIMIT", "netlink dump exceeded 16 MiB safety cap", nil)
		}
		cp := make([]byte, n)
		copy(cp, buf[:n])
		chunks = append(chunks, cp)

		_, _, done, _, _, _ := parseNetlinkStream(cp, binary.NativeEndian, expectedSeq)
		if done {
			return chunks, nil
		}
	}
	return chunks, domain.NewError(domain.ErrResourceExhausted, "NL_DUMP_LIMIT", "netlink dump exceeded bounded read limit", nil)
}

func enrichFromSysfs(root string, obs *InterfaceObservation) *Warning {
	if !safeSysfsName(obs.Name) {
		return &Warning{Code: "SYSFS_UNSAFE_NAME", Message: "skipped sysfs enrichment for unsafe interface name"}
	}
	base := filepath.Join(root, obs.Name)
	if _, err := os.Stat(base); err != nil {
		obs.Uncertain = true
		return &Warning{Code: "IFACE_DISAPPEARED", Interface: obs.Name, Message: "interface disappeared during sysfs enrichment"}
	}
	if speedStr, err := os.ReadFile(filepath.Join(base, "speed")); err == nil {
		if mbps, parseErr := strconv.ParseInt(strings.TrimSpace(string(speedStr)), 10, 64); parseErr == nil && mbps > 0 {
			bps := uint64(mbps) * 1_000_000
			obs.TxLinkSpeedBps = &bps
			obs.RxLinkSpeedBps = &bps
		}
	}
	if _, err := os.Stat(filepath.Join(base, "wireless")); err == nil {
		obs.PreliminaryType = TypeHintWiFi
	}
	if link, err := os.Readlink(filepath.Join(base, "device", "driver")); err == nil {
		obs.Hints.Driver = sanitizeLabel(filepath.Base(link))
	}
	if link, err := os.Readlink(filepath.Join(base, "device", "subsystem")); err == nil {
		sub := sanitizeLabel(filepath.Base(link))
		obs.Hints.BusHint = sub
		if sub == "usb" && obs.PreliminaryType == TypeHintUnknown {
			obs.PreliminaryType = TypeHintUSBAdapter
			obs.Notes = append(obs.Notes, "usb-subsystem-hint (not assumed smartphone tether)")
		}
	}
	return nil
}

func linuxPreliminaryHint(lk rawLinkMsg) TypeHint {
	if lk.Flags&unix.IFF_LOOPBACK != 0 || lk.ARPHrdType == 772 {
		return TypeHintLoopback
	}
	switch strings.ToLower(lk.LinkKind) {
	case "tun", "tap", "wireguard", "ipip", "gre", "sit", "vti":
		return TypeHintTunnel
	case "veth", "bridge", "dummy", "bond", "macvlan", "ipvlan":
		return TypeHintVirtual
	}
	if lk.ARPHrdType == 801 || lk.ARPHrdType == 802 {
		return TypeHintWiFi
	}
	// Note: ARPHRD_ETHER(1) alone is insufficient to distinguish physical Ethernet, USB adapter, or virtual NIC.
	return TypeHintUnknown
}
