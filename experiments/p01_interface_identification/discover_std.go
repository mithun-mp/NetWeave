package main

import (
	"fmt"
	"net"
)

// classifyIP tags an IP address so APIPA and loopback addresses are never
// mistaken for routable external addresses.
func classifyIP(ip net.IP) (family string, scope string) {
	if ip == nil {
		return "unknown", "unknown"
	}
	if v4 := ip.To4(); v4 != nil {
		family = "ipv4"
		switch {
		case v4.IsLoopback():
			scope = "loopback"
		case v4.IsLinkLocalUnicast():
			scope = "apipa" // 169.254.0.0/16
		default:
			scope = "unicast"
		}
		return family, scope
	}
	if ip.To16() != nil {
		family = "ipv6"
		switch {
		case ip.IsLoopback():
			scope = "loopback"
		case ip.IsLinkLocalUnicast():
			scope = "link-local" // fe80::/10
		default:
			scope = "unicast"
		}
		return family, scope
	}
	return "unknown", "unknown"
}

// discoverStdInterfaces implements Stage 1 using only Go's portable standard library.
func discoverStdInterfaces() ([]StdInterfaceRecord, []string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil, fmt.Errorf("net.Interfaces failed: %w", err)
	}

	var warnings []string
	out := make([]StdInterfaceRecord, 0, len(ifaces))

	for _, iface := range ifaces {
		effMTU, _ := normalizeStdMTU(iface.MTU)
		rec := StdInterfaceRecord{
			Index:        iface.Index,
			Name:         iface.Name,
			MAC:          iface.HardwareAddr.String(),
			MTU:          iface.MTU,
			EffectiveMTU: effMTU,
			Flags:        iface.Flags.String(),
			IsUp:         iface.Flags&net.FlagUp != 0,
			IsRunning:    iface.Flags&net.FlagRunning != 0,
			IsLoopback:   iface.Flags&net.FlagLoopback != 0,
			Addresses:    []AddressInfo{},
		}

		addrs, err := iface.Addrs()
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("iface %q (idx %d): failed to read addresses: %v", iface.Name, iface.Index, err))
			out = append(out, rec)
			continue
		}

		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				warnings = append(warnings, fmt.Sprintf("iface %q: unexpected addr type %T", iface.Name, addr))
				continue
			}
			ones, _ := ipNet.Mask.Size()
			fam, scope := classifyIP(ipNet.IP)
			rec.Addresses = append(rec.Addresses, AddressInfo{
				IP:           ipNet.IP.String(),
				Family:       fam,
				PrefixLength: ones,
				ScopeTag:     scope,
			})
		}
		out = append(out, rec)
	}

	return out, warnings, nil
}
