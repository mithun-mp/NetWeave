//go:build windows

package platform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"netweave.local/netweave/internal/domain"
)

const (
	initialAdaptersBufSize = 16 * 1024
	maxAdaptersBufSize     = 16 * 1024 * 1024
	maxAdaptersRetries     = 6
	maxWinLinkedListNodes  = 1024

	// MIB_IF_ROW2.InterfaceAndOperStatusFlags bit positions (netioapi.h).
	mibFlagHardwareInterface uint8 = 1 << 0
	mibFlagFilterInterface   uint8 = 1 << 1
	mibFlagConnectorPresent  uint8 = 1 << 2
)

type windowsDiscoverer struct{}

// NewDiscoverer returns the native read-only Windows IP Helper discoverer.
func NewDiscoverer() Discoverer {
	return &windowsDiscoverer{}
}

func (d *windowsDiscoverer) Discover(ctx context.Context) (DiscoveryResult, error) {
	if err := ctx.Err(); err != nil {
		return DiscoveryResult{Platform: "windows", ObservedAt: time.Now().UTC(), Status: StatusFailed}, domain.NewError(domain.ErrCanceled, "DISCOVER_CANCELED", "interface discovery canceled", err)
	}

	flags := uint32(windows.GAA_FLAG_INCLUDE_PREFIX |
		windows.GAA_FLAG_INCLUDE_GATEWAYS |
		windows.GAA_FLAG_SKIP_ANYCAST |
		windows.GAA_FLAG_SKIP_MULTICAST)

	buf, first, err := fetchAdaptersAddresses(
		func(f *windows.IpAdapterAddresses, s *uint32) error {
			return windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, f, s)
		},
		initialAdaptersBufSize,
		maxAdaptersBufSize,
		maxAdaptersRetries,
	)
	if err != nil {
		return DiscoveryResult{Platform: "windows", ObservedAt: time.Now().UTC(), Status: StatusFailed}, err
	}

	res := DiscoveryResult{
		Platform:   "windows",
		ObservedAt: time.Now().UTC(),
		Status:     StatusComplete,
		Interfaces: []InterfaceObservation{},
	}
	if first == nil {
		return res, nil
	}
	// Keep backing slice alive until all OS-populated pointers inside it are copied to Go memory.
	defer runtime.KeepAlive(buf)

	stdByIdx, stdWarn := indexStdInterfaces()
	if stdWarn != nil {
		res.Warnings = append(res.Warnings, *stdWarn)
	}

	seenAA := make(map[uintptr]struct{})
	nodeCount := 0
	bufStart := uintptr(unsafe.Pointer(&buf[0]))
	bufEnd := bufStart + uintptr(len(buf))
	minStruct := unsafe.Sizeof(windows.IpAdapterAddresses{})
	for aa := first; aa != nil; aa = aa.Next {
		ptr := uintptr(unsafe.Pointer(aa))
		if bufEnd < bufStart || ptr < bufStart || ptr > bufEnd-minStruct {
			res.Status = StatusIncomplete
			res.Warnings = append(res.Warnings, Warning{Code: "WIN_PTR_OUT_OF_BOUNDS", Message: "adapter pointer fell outside allocated buffer"})
			break
		}
		if _, dup := seenAA[ptr]; dup {
			res.Status = StatusIncomplete
			res.Warnings = append(res.Warnings, Warning{Code: "WIN_CYCLE_DETECTED", Message: "detected cycle in adapter linked list"})
			break
		}
		seenAA[ptr] = struct{}{}
		nodeCount++
		if nodeCount > maxWinLinkedListNodes {
			res.Status = StatusIncomplete
			res.Warnings = append(res.Warnings, Warning{Code: "WIN_NODE_LIMIT", Message: "adapter linked list exceeded safety limit"})
			break
		}
		if aa.Length < uint32(minStruct) {
			res.Status = StatusPartial
			res.Warnings = append(res.Warnings, Warning{Code: "WIN_SHORT_STRUCT", Message: "skipped adapter with shorter-than-expected Length"})
			continue
		}

		obs, warns := buildWinObservation(aa, bufStart, bufEnd, stdByIdx)
		res.Interfaces = append(res.Interfaces, obs)
		res.Warnings = append(res.Warnings, warns...)
	}

	if err := ctx.Err(); err != nil {
		res.Status = StatusIncomplete
		return res, domain.NewError(domain.ErrCanceled, "DISCOVER_CANCELED", "interface discovery canceled during enrichment", err)
	}

	NormalizeResult(&res)
	return res, nil
}

// fetchAdaptersAddresses executes GetAdaptersAddresses with bounded ERROR_BUFFER_OVERFLOW retries.
// Returns non-nil (buf, first) ONLY when the underlying call succeeded.
func fetchAdaptersAddresses(
	call func(first *windows.IpAdapterAddresses, size *uint32) error,
	initialSize, maxSize uint32,
	maxRetries int,
) ([]byte, *windows.IpAdapterAddresses, error) {
	if maxRetries <= 0 {
		return nil, nil, domain.NewError(domain.ErrInvalidConfig, "WIN_BAD_RETRIES", "maxRetries must be > 0", nil)
	}
	minBufSize := uint32(unsafe.Sizeof(windows.IpAdapterAddresses{}))
	if initialSize < minBufSize || maxSize < minBufSize {
		return nil, nil, domain.NewError(domain.ErrInvalidConfig, "WIN_BAD_BUFSIZE", "buffer size smaller than IpAdapterAddresses header", nil)
	}

	size := initialSize
	for attempt := 0; attempt < maxRetries; attempt++ {
		if size > maxSize {
			return nil, nil, domain.NewError(domain.ErrResourceExhausted, "WIN_BUF_CAP", fmt.Sprintf("requested buffer %d exceeds cap %d", size, maxSize), nil)
		}
		if size < minBufSize {
			size = minBufSize
		}
		buf := make([]byte, size)
		// Unavoidable unsafe cast required by Win32 GetAdaptersAddresses API.
		// Backing slice is returned and kept alive via runtime.KeepAlive(buf) until traversal ends.
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := call(first, &size)
		if err == nil {
			return buf, first, nil
		}
		if errors.Is(err, windows.ERROR_NO_DATA) {
			return nil, nil, nil
		}
		if errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			if size <= uint32(len(buf)) {
				nextSize := uint64(len(buf)) * 2
				if nextSize > uint64(maxSize) {
					return nil, nil, domain.NewError(domain.ErrResourceExhausted, "WIN_BUF_CAP", fmt.Sprintf("fallback buffer %d exceeds cap %d", nextSize, maxSize), nil)
				}
				size = uint32(nextSize)
			}
			continue
		}
		return nil, nil, domain.NewError(domain.ErrInternal, "WIN_GAA_FAILED", "GetAdaptersAddresses failed", err)
	}
	return nil, nil, domain.NewError(domain.ErrResourceExhausted, "WIN_RETRY_EXHAUSTED", fmt.Sprintf("GetAdaptersAddresses exhausted %d retries", maxRetries), nil)
}

func buildWinObservation(aa *windows.IpAdapterAddresses, bufStart, bufEnd uintptr, stdByIdx map[uint32]net.Interface) (InterfaceObservation, []Warning) {
	var warnings []Warning
	luid := aa.Luid
	v4Metric := aa.Ipv4Metric
	v6Metric := aa.Ipv6Metric
	friendly := windows.UTF16PtrToString(aa.FriendlyName)
	desc := windows.UTF16PtrToString(aa.Description)
	adapterGUID := ansiPtrToString(aa.AdapterName)

	var mac *string
	if aa.PhysicalAddressLength > 0 && int(aa.PhysicalAddressLength) <= len(aa.PhysicalAddress) {
		s := net.HardwareAddr(aa.PhysicalAddress[:aa.PhysicalAddressLength]).String()
		mac = &s
	}

	obs := InterfaceObservation{
		IfIndex:        aa.IfIndex,
		IPv4IfIndex:    aa.IfIndex,
		IPv6IfIndex:    aa.Ipv6IfIndex,
		LUID:           &luid,
		AdapterGUID:    adapterGUID,
		NetworkGUID:    aa.NetworkGuid.String(),
		Name:           friendly,
		FriendlyName:   friendly,
		Description:    desc,
		NativeType:     aa.IfType,
		NativeTypeName: winIfTypeName(aa.IfType),
		TunnelType:     aa.TunnelType,
		AdminState:     domain.OperStateUnknown,
		OperState:      winOperState(aa.OperStatus),
		RawMTU:         aa.Mtu,
		IPv4Metric:     &v4Metric,
		IPv6Metric:     &v6Metric,
		Hints: HardwareHints{
			MAC: mac,
		},
	}

	// If IPv4 and IPv6 indexes diverge, note explicitly rather than assuming equality.
	if aa.IfIndex != 0 && aa.Ipv6IfIndex != 0 && aa.IfIndex != aa.Ipv6IfIndex {
		obs.Notes = append(obs.Notes, fmt.Sprintf("ipv4_index(%d)!=ipv6_index(%d)", aa.IfIndex, aa.Ipv6IfIndex))
	}

	// Correlate cautiously with net.Interfaces() by index only (never name/MAC alone).
	if stdIf, ok := stdByIdx[aa.IfIndex]; ok {
		if stdIf.HardwareAddr.String() != "" && mac != nil && !strings.EqualFold(stdIf.HardwareAddr.String(), *mac) {
			obs.Uncertain = true
			obs.Notes = append(obs.Notes, "mac_conflict_std_vs_native")
		}
		if stdIf.Name != "" && friendly != "" && stdIf.Name != friendly {
			obs.Uncertain = true
			obs.Notes = append(obs.Notes, "name_conflict_std_vs_native")
		}
	}

	// Unicast addresses (buffer-bounded, cycle-safe, family-specific sockaddr-validated traversal).
	seenUA := make(map[uintptr]struct{})
	uaSize := unsafe.Sizeof(windows.IpAdapterUnicastAddress{})
	for ua, n := aa.FirstUnicastAddress, 0; ua != nil && n < maxWinLinkedListNodes; ua, n = ua.Next, n+1 {
		p := uintptr(unsafe.Pointer(ua))
		if p < bufStart || p > bufEnd-uaSize {
			warnings = append(warnings, Warning{Code: "WIN_UA_OOB", Interface: friendly, Message: "unicast pointer outside buffer"})
			break
		}
		if _, dup := seenUA[p]; dup {
			break
		}
		seenUA[p] = struct{}{}
		ip, saWarn := safeSocketIP(ua.Address, bufStart, bufEnd, friendly)
		if saWarn != nil {
			warnings = append(warnings, *saWarn)
			continue
		}
		if ip == nil {
			continue
		}
		addr, ok := netip.AddrFromSlice(ip)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		zone := ""
		if addr.Is6() && addr.IsLinkLocalUnicast() && aa.Ipv6IfIndex != 0 {
			zone = fmt.Sprintf("%d", aa.Ipv6IfIndex)
		}
		fam, scope := classifyIPScope(addr, zone)
		obs.Addresses = append(obs.Addresses, AddressObservation{
			IP:        addr.String(),
			Family:    fam,
			PrefixLen: int(ua.OnLinkPrefixLength),
			Scope:     scope,
			Zone:      zone,
		})
	}

	// Gateway addresses (distinguish present=true vs absent=false vs unavailable=nil).
	// Note: gateway presence on an operationally down interface does NOT override OperState=down.
	seenGW := make(map[uintptr]struct{})
	gwSize := unsafe.Sizeof(windows.IpAdapterGatewayAddress{})
	for gw, n := aa.FirstGatewayAddress, 0; gw != nil && n < maxWinLinkedListNodes; gw, n = gw.Next, n+1 {
		p := uintptr(unsafe.Pointer(gw))
		if p < bufStart || p > bufEnd-gwSize {
			warnings = append(warnings, Warning{Code: "WIN_GW_OOB", Interface: friendly, Message: "gateway pointer outside buffer"})
			break
		}
		if _, dup := seenGW[p]; dup {
			break
		}
		seenGW[p] = struct{}{}
		ip, saWarn := safeSocketIP(gw.Address, bufStart, bufEnd, friendly)
		if saWarn != nil {
			warnings = append(warnings, *saWarn)
			continue
		}
		if ip != nil {
			obs.Gateways = append(obs.Gateways, ip.String())
		}
	}
	hasGW := len(obs.Gateways) > 0
	obs.HasGateway = &hasGW

	// DNS server metadata.
	seenDNS := make(map[uintptr]struct{})
	dnsSize := unsafe.Sizeof(windows.IpAdapterDnsServerAdapter{})
	for dns, n := aa.FirstDnsServerAddress, 0; dns != nil && n < maxWinLinkedListNodes; dns, n = dns.Next, n+1 {
		p := uintptr(unsafe.Pointer(dns))
		if p < bufStart || p > bufEnd-dnsSize {
			warnings = append(warnings, Warning{Code: "WIN_DNS_OOB", Interface: friendly, Message: "DNS pointer outside buffer"})
			break
		}
		if _, dup := seenDNS[p]; dup {
			break
		}
		seenDNS[p] = struct{}{}
		ip, saWarn := safeSocketIP(dns.Address, bufStart, bufEnd, friendly)
		if saWarn != nil {
			warnings = append(warnings, *saWarn)
			continue
		}
		if ip != nil {
			obs.DNSServers = append(obs.DNSServers, ip.String())
		}
	}

	// Supplementary metadata via GetIfEntry2Ex (keyed by LUID).
	row := windows.MibIfRow2{InterfaceLuid: luid}
	if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row); err != nil {
		warnings = append(warnings, Warning{Code: "WIN_MIB_UNAVAILABLE", Interface: friendly, Message: "GetIfEntry2Ex unavailable"})
		obs.Notes = append(obs.Notes, "mib_if_row2_unavailable")
	} else {
		obs.InterfaceGUID = row.InterfaceGuid.String()
		obs.AdminState = winAdminState(row.AdminStatus)
		obs.MediaConnectState = winMediaState(row.MediaConnectState)
		hwFlag := row.InterfaceAndOperStatusFlags&mibFlagHardwareInterface != 0
		filtFlag := row.InterfaceAndOperStatusFlags&mibFlagFilterInterface != 0
		connFlag := row.InterfaceAndOperStatusFlags&mibFlagConnectorPresent != 0
		pm := row.PhysicalMediumType
		obs.Hints.HardwareFlag = &hwFlag
		obs.Hints.FilterFlag = &filtFlag
		obs.Hints.ConnectorPresent = &connFlag
		obs.Hints.PhysicalMediumType = &pm
		if row.TransmitLinkSpeed != 0 && row.TransmitLinkSpeed != math.MaxUint64 {
			v := row.TransmitLinkSpeed
			obs.TxLinkSpeedBps = &v
		}
		if row.ReceiveLinkSpeed != 0 && row.ReceiveLinkSpeed != math.MaxUint64 {
			v := row.ReceiveLinkSpeed
			obs.RxLinkSpeedBps = &v
		}
	}

	obs.PreliminaryType = winPreliminaryHint(&obs)
	return obs, warnings
}

const (
	minSockaddrHeaderBytes = 2
	minSockaddrInet4Bytes  = int32(unsafe.Sizeof(windows.RawSockaddrInet4{}))
	minSockaddrInet6Bytes  = int32(unsafe.Sizeof(windows.RawSockaddrInet6{}))
)

// validateSockaddrHeader checks that a SocketAddress pointer and its full SockaddrLength
// lie strictly within [bufStart, bufEnd) before reading Family (IDN-05).
func validateSockaddrHeader(saPtr uintptr, saLen int32, bufStart, bufEnd uintptr) error {
	if saPtr == 0 {
		return errors.New("nil sockaddr pointer")
	}
	if saLen < minSockaddrHeaderBytes {
		return errors.New("sockaddr length shorter than family header")
	}
	if bufEnd < bufStart || saPtr < bufStart || saPtr > bufEnd-uintptr(minSockaddrHeaderBytes) {
		return errors.New("sockaddr header outside buffer")
	}
	if uintptr(saLen) > bufEnd-saPtr {
		return errors.New("sockaddr length extends past buffer")
	}
	return nil
}

// validateSockaddrFamilyLen verifies complete family-specific struct bounds (16 for AF_INET,
// 28 for AF_INET6) before calling windows.SocketAddress.IP() (IDN-05).
func validateSockaddrFamilyLen(family uint16, saLen int32) (bool, error) {
	switch family {
	case windows.AF_INET:
		if saLen < minSockaddrInet4Bytes {
			return false, fmt.Errorf("AF_INET sockaddr truncated: %d < %d", saLen, minSockaddrInet4Bytes)
		}
		return true, nil
	case windows.AF_INET6:
		if saLen < minSockaddrInet6Bytes {
			return false, fmt.Errorf("AF_INET6 sockaddr truncated: %d < %d", saLen, minSockaddrInet6Bytes)
		}
		return true, nil
	default:
		return false, nil
	}
}

func safeSocketIP(sa windows.SocketAddress, bufStart, bufEnd uintptr, friendly string) (net.IP, *Warning) {
	if sa.Sockaddr == nil {
		return nil, nil
	}
	saPtr := uintptr(unsafe.Pointer(sa.Sockaddr))
	if err := validateSockaddrHeader(saPtr, sa.SockaddrLength, bufStart, bufEnd); err != nil {
		return nil, &Warning{Code: "WIN_SA_OOB", Interface: friendly, Message: err.Error()}
	}
	supported, err := validateSockaddrFamilyLen(sa.Sockaddr.Addr.Family, sa.SockaddrLength)
	if err != nil {
		return nil, &Warning{Code: "WIN_SA_TRUNC", Interface: friendly, Message: err.Error()}
	}
	if !supported {
		return nil, nil
	}
	return sa.IP(), nil
}

func winPreliminaryHint(obs *InterfaceObservation) TypeHint {
	if obs.NativeType == windows.IF_TYPE_SOFTWARE_LOOPBACK {
		return TypeHintLoopback
	}
	if obs.NativeType == windows.IF_TYPE_TUNNEL {
		return TypeHintTunnel
	}
	// Preserve uncertainty: Npcap loopback can report IF_TYPE_6 + HardwareInterface=true.
	descLower := strings.ToLower(obs.Description)
	if strings.Contains(descLower, "loopback") {
		obs.Uncertain = true
		obs.Notes = append(obs.Notes, "loopback_description_with_non_loopback_type")
		return TypeHintLoopback
	}
	if obs.Hints.FilterFlag != nil && *obs.Hints.FilterFlag {
		return TypeHintVirtual
	}
	if obs.NativeType == windows.IF_TYPE_IEEE80211 {
		return TypeHintWiFi
	}
	if obs.Hints.HardwareFlag != nil && !*obs.Hints.HardwareFlag {
		return TypeHintVirtual
	}
	// Note: IF_TYPE_ETHERNET_CSMACD(6) alone does NOT uniquely prove physical Ethernet.
	return TypeHintUnknown
}

func indexStdInterfaces() (map[uint32]net.Interface, *Warning) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return map[uint32]net.Interface{}, &Warning{Code: "STD_IFACES_UNAVAILABLE", Message: "net.Interfaces fallback unavailable"}
	}
	out := make(map[uint32]net.Interface, len(ifaces))
	for _, inf := range ifaces {
		if inf.Index > 0 {
			out[uint32(inf.Index)] = inf
		}
	}
	return out, nil
}

func ansiPtrToString(p *byte) string {
	if p == nil {
		return ""
	}
	const maxLen = 256
	buf := make([]byte, 0, 64)
	for i := 0; i < maxLen; i++ {
		b := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if b == 0 {
			break
		}
		buf = append(buf, b)
	}
	return string(buf)
}

func winIfTypeName(t uint32) string {
	switch t {
	case windows.IF_TYPE_ETHERNET_CSMACD:
		return "IF_TYPE_ETHERNET_CSMACD(6)"
	case windows.IF_TYPE_SOFTWARE_LOOPBACK:
		return "IF_TYPE_SOFTWARE_LOOPBACK(24)"
	case windows.IF_TYPE_IEEE80211:
		return "IF_TYPE_IEEE80211(71)"
	case windows.IF_TYPE_TUNNEL:
		return "IF_TYPE_TUNNEL(131)"
	case windows.IF_TYPE_PPP:
		return "IF_TYPE_PPP(23)"
	default:
		return fmt.Sprintf("IF_TYPE_%d", t)
	}
}

func winOperState(s uint32) domain.OperState {
	switch s {
	case windows.IfOperStatusUp:
		return domain.OperStateUp
	case windows.IfOperStatusDown, windows.IfOperStatusNotPresent, windows.IfOperStatusLowerLayerDown, windows.IfOperStatusDormant:
		return domain.OperStateDown
	default:
		return domain.OperStateUnknown
	}
}

func winAdminState(s uint32) domain.OperState {
	switch s {
	case 1:
		return domain.OperStateUp
	case 2:
		return domain.OperStateDown
	default:
		return domain.OperStateUnknown
	}
}

func winMediaState(s uint32) string {
	switch s {
	case 1:
		return "connected"
	case 2:
		return "disconnected"
	default:
		return "unknown"
	}
}
