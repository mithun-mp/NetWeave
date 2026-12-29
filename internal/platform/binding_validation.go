package platform

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"

	"netweave.local/netweave/internal/domain"
)

const (
	// linuxIfNameMax matches IFNAMSIZ-1 (15 bytes excluding terminating NUL).
	linuxIfNameMax = 15
)

var ipv4BroadcastAddr = netip.MustParseAddr("255.255.255.255")

// ValidateDestLiteral strictly parses a literal IPv4 or IPv6 destination (zero DNS resolution).
func ValidateDestLiteral(raw string) (netip.Addr, domain.AddressFamily, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, "", domain.NewError(domain.ErrInvalidConfig, "EMPTY_DEST_IP", "destination IP must not be empty", nil)
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, "", domain.NewError(domain.ErrInvalidConfig, "DEST_NOT_LITERAL_IP", "destination must be a literal IP address (hostnames rejected; no DNS)", err)
	}
	if addr.Is4In6() {
		return netip.Addr{}, "", domain.NewError(domain.ErrInvalidConfig, "AMBIGUOUS_V4_MAPPED_V6", "IPv4-mapped IPv6 destination is ambiguous; supply explicit IPv4 or native IPv6", nil)
	}
	if addr.IsUnspecified() || addr.IsMulticast() || addr == ipv4BroadcastAddr {
		return netip.Addr{}, "", domain.NewError(domain.ErrInvalidConfig, "INVALID_DEST_IP", "unspecified, multicast, or broadcast destination IP rejected", nil)
	}
	if addr.Is4() {
		return addr, domain.AddressFamilyIPv4, nil
	}
	return addr, domain.AddressFamilyIPv6, nil
}

// ValidateBindRequest enforces literal-IP destination, valid port, matching family, and strict policy.
func ValidateBindRequest(req *BindRequest) error {
	if req == nil {
		return domain.NewError(domain.ErrInvalidConfig, "NIL_BIND_REQ", "bind request must not be nil", nil)
	}
	if err := req.Ref.ProcessInstance.Validate(); err != nil {
		return err
	}
	if err := req.Ref.InterfaceID.Validate(); err != nil {
		return err
	}
	if err := req.Ref.Generation.Validate(); err != nil {
		return err
	}
	if req.Policy == "" {
		req.Policy = BindStrict
	}
	if req.Policy != BindStrict {
		return domain.NewError(domain.ErrPolicyRejected, "UNSUPPORTED_BIND_POLICY", "native binder supports strict policy only (no hidden fallback)", nil)
	}
	if !req.DestIP.IsValid() {
		return domain.NewError(domain.ErrInvalidConfig, "INVALID_DEST_IP", "destination IP is invalid", nil)
	}
	if req.DestIP.Is4In6() {
		return domain.NewError(domain.ErrInvalidConfig, "AMBIGUOUS_V4_MAPPED_V6", "IPv4-mapped IPv6 destination rejected", nil)
	}
	if req.DestIP.IsUnspecified() || req.DestIP.IsMulticast() || req.DestIP == ipv4BroadcastAddr {
		return domain.NewError(domain.ErrInvalidConfig, "INVALID_DEST_IP", "unspecified, multicast, or broadcast destination rejected", nil)
	}
	if req.DestPort == 0 {
		return domain.NewError(domain.ErrInvalidConfig, "INVALID_DEST_PORT", "destination port must be in 1..65535", nil)
	}
	if !req.Family.Valid() {
		return domain.NewError(domain.ErrInvalidConfig, "INVALID_FAMILY", "address family must be tcp4 or tcp6", nil)
	}
	if req.Family == domain.AddressFamilyIPv4 && !req.DestIP.Is4() {
		return domain.NewError(domain.ErrInvalidConfig, "FAMILY_MISMATCH", "tcp4 requires IPv4 destination", nil)
	}
	if req.Family == domain.AddressFamilyIPv6 && !req.DestIP.Is6() {
		return domain.NewError(domain.ErrInvalidConfig, "FAMILY_MISMATCH", "tcp6 requires IPv6 destination", nil)
	}
	if req.SourceIP != nil {
		s := *req.SourceIP
		if !s.IsValid() || s.Is4In6() || s.IsUnspecified() || s.IsMulticast() {
			return domain.NewError(domain.ErrInvalidConfig, "INVALID_SOURCE_IP", "explicit source IP is invalid, mapped, unspecified, or multicast", nil)
		}
		if (req.Family == domain.AddressFamilyIPv4 && !s.Is4()) || (req.Family == domain.AddressFamilyIPv6 && !s.Is6()) {
			return domain.NewError(domain.ErrInvalidConfig, "SOURCE_FAMILY_MISMATCH", "source IP family does not match requested family", nil)
		}
	}
	return nil
}

// ValidatePathState verifies runtime identity currency, operational readiness, and non-uncertainty.
func ValidatePathState(info BoundPathInfo, ref BindingRef, allowLoopbackTest bool) error {
	if info.ProcessInstance != ref.ProcessInstance || info.InterfaceID != ref.InterfaceID || info.Generation != ref.Generation {
		return domain.NewError(domain.ErrStaleInterface, "STALE_PATH_IDENTITY", "validated path identity does not match requested BindingRef", nil)
	}
	if !info.Fresh {
		return domain.NewError(domain.ErrStaleInterface, "STALE_PATH_OBS", "interface observation is stale", nil)
	}
	if info.Uncertain {
		return domain.NewError(domain.ErrStaleInterface, "UNCERTAIN_PATH_IDENTITY", "interface identity is uncertain", nil)
	}
	if info.Loopback && !allowLoopbackTest {
		return domain.NewError(domain.ErrNoEligiblePath, "LOOPBACK_NOT_ELIGIBLE", "loopback interface is excluded from strict production binding", nil)
	}
	if !info.AdminUp || !info.OperUp {
		return domain.NewError(domain.ErrNoEligiblePath, "INTERFACE_NOT_UP", "interface is not administratively and operationally up", nil)
	}
	return nil
}

// SelectSourceAddress deterministically picks a valid source IP belonging strictly to info.
// Note: source-address selection alone never constitutes verified interface binding.
func SelectSourceAddress(info BoundPathInfo, dest netip.Addr, fam domain.AddressFamily, explicit *netip.Addr) (netip.Addr, error) {
	var valid []netip.Addr
	for _, a := range info.Addresses {
		if a.Family != fam {
			continue
		}
		addr, err := netip.ParseAddr(a.IP)
		if err != nil || addr.Is4In6() || addr.IsUnspecified() || addr.IsMulticast() {
			continue
		}
		if addr.IsLoopback() && !dest.IsLoopback() {
			continue
		}
		if a.Zone != "" && addr.Is6() {
			addr = addr.WithZone(a.Zone)
		}
		valid = append(valid, addr)
	}
	if len(valid) == 0 {
		return netip.Addr{}, domain.NewError(domain.ErrBindFailed, "NO_SOURCE_ADDR", fmt.Sprintf("interface has no usable %s source address", fam), nil)
	}

	if explicit != nil {
		want := explicit.WithZone("")
		for _, cand := range valid {
			if cand.WithZone("") == want {
				return cand, nil
			}
		}
		return netip.Addr{}, domain.NewError(domain.ErrPolicyRejected, "SOURCE_NOT_ON_INTERFACE", "explicit source IP does not belong to target interface", nil)
	}

	// Deterministic selection matching destination scope.
	destLL := dest.IsLinkLocalUnicast()
	destLoop := dest.IsLoopback()
	sort.SliceStable(valid, func(i, j int) bool {
		pi := sourceRank(valid[i], destLL, destLoop)
		pj := sourceRank(valid[j], destLL, destLoop)
		if pi != pj {
			return pi < pj
		}
		return valid[i].String() < valid[j].String()
	})
	chosen := valid[0]
	if destLL && dest.Is6() && chosen.Zone() == "" && info.IPv6IfIndex == 0 && info.NativeName == "" {
		return netip.Addr{}, domain.NewError(domain.ErrBindFailed, "MISSING_IPV6_ZONE", "link-local IPv6 destination requires interface zone", nil)
	}
	return chosen, nil
}

func sourceRank(addr netip.Addr, destLL, destLoop bool) int {
	if destLoop && addr.IsLoopback() {
		return 0
	}
	if destLL && addr.IsLinkLocalUnicast() {
		return 0
	}
	if !destLL && addr.IsGlobalUnicast() && !addr.IsPrivate() {
		return 1
	}
	if !destLL && addr.IsPrivate() {
		return 2
	}
	if addr.IsLinkLocalUnicast() {
		return 3
	}
	return 4
}

// VerifyLocalAddr checks that the established socket's local IP matches the intended source IP.
func VerifyLocalAddr(actual net.Addr, expected netip.Addr) error {
	if actual == nil {
		return domain.NewError(domain.ErrBindFailed, "MISSING_LOCAL_ADDR", "connected socket reported nil LocalAddr", nil)
	}
	tcpAddr, ok := actual.(*net.TCPAddr)
	if !ok {
		return domain.NewError(domain.ErrBindFailed, "UNEXPECTED_LOCAL_ADDR", "connected socket LocalAddr is not TCP", nil)
	}
	got, ok := netip.AddrFromSlice(tcpAddr.IP)
	if !ok {
		return domain.NewError(domain.ErrBindFailed, "INVALID_LOCAL_ADDR", "failed parsing socket LocalAddr IP", nil)
	}
	got = got.Unmap()
	if got != expected.Unmap().WithZone("") {
		return domain.NewError(domain.ErrBindFailed, "LOCAL_ADDR_MISMATCH", "connected socket local IP diverged from selected interface address", nil)
	}
	return nil
}

// EncodeWinIPv4UnicastIF encodes an IPv4 interface index in network byte order (Microsoft Learn IP_UNICAST_IF).
func EncodeWinIPv4UnicastIF(ifIndex uint32) (uint32, error) {
	if ifIndex == 0 {
		return 0, domain.NewError(domain.ErrInvalidConfig, "INVALID_IFINDEX", "IPv4 interface index must be > 0", nil)
	}
	var be [4]byte
	binary.BigEndian.PutUint32(be[:], ifIndex)
	return binary.NativeEndian.Uint32(be[:]), nil
}

// DecodeWinIPv4UnicastIF converts a network-byte-order IP_UNICAST_IF readback back to host order.
func DecodeWinIPv4UnicastIF(raw uint32) uint32 {
	var buf [4]byte
	binary.NativeEndian.PutUint32(buf[:], raw)
	return binary.BigEndian.Uint32(buf[:])
}

// EncodeWinIPv6UnicastIF preserves an IPv6 interface index in host byte order (Microsoft Learn IPV6_UNICAST_IF).
func EncodeWinIPv6UnicastIF(ifIndex uint32) (uint32, error) {
	if ifIndex == 0 {
		return 0, domain.NewError(domain.ErrInvalidConfig, "INVALID_IFINDEX", "IPv6 interface index must be > 0", nil)
	}
	return ifIndex, nil
}

// ValidateLinuxDeviceName validates SO_BINDTODEVICE interface names against IFNAMSIZ-1 and control chars.
func ValidateLinuxDeviceName(name string) error {
	if name == "" {
		return domain.NewError(domain.ErrInvalidConfig, "EMPTY_DEVICE_NAME", "Linux device name must not be empty", nil)
	}
	if len(name) > linuxIfNameMax {
		return domain.NewError(domain.ErrInvalidConfig, "DEVICE_NAME_TOO_LONG", "Linux device name exceeds IFNAMSIZ-1 (15 bytes)", nil)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == 0 || c == '/' || c <= 0x20 || c >= 0x7f {
			return domain.NewError(domain.ErrInvalidConfig, "INVALID_DEVICE_NAME", "Linux device name contains forbidden character", nil)
		}
	}
	return nil
}
