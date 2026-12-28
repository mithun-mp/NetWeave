//go:build windows

package main

import (
	"errors"
	"fmt"
	"net"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Constants from Windows netioapi.h (MIB_IF_ROW2.InterfaceAndOperStatusFlags bitfields).
// Official reference: https://learn.microsoft.com/en-us/windows/win32/api/netioapi/ns-netioapi-mib_if_row2
const (
	mibFlagHardwareInterface uint8 = 1 << 0
	mibFlagFilterInterface   uint8 = 1 << 1
	mibFlagConnectorPresent  uint8 = 1 << 2
)

// Maximum buffer limit & retries for GetAdaptersAddresses so a runaway resize loop
// cannot exhaust memory.
const (
	initialAdaptersBufSize = 16 * 1024
	maxAdaptersBufSize     = 16 * 1024 * 1024
	maxAdaptersRetries     = 6
)

func ifTypeToName(t uint32) string {
	switch t {
	case windows.IF_TYPE_OTHER:
		return "IF_TYPE_OTHER(1)"
	case windows.IF_TYPE_ETHERNET_CSMACD:
		return "IF_TYPE_ETHERNET_CSMACD(6)"
	case windows.IF_TYPE_ISO88025_TOKENRING:
		return "IF_TYPE_ISO88025_TOKENRING(9)"
	case windows.IF_TYPE_PPP:
		return "IF_TYPE_PPP(23)"
	case windows.IF_TYPE_SOFTWARE_LOOPBACK:
		return "IF_TYPE_SOFTWARE_LOOPBACK(24)"
	case windows.IF_TYPE_ATM:
		return "IF_TYPE_ATM(37)"
	case windows.IF_TYPE_IEEE80211:
		return "IF_TYPE_IEEE80211(71)"
	case windows.IF_TYPE_TUNNEL:
		return "IF_TYPE_TUNNEL(131)"
	case windows.IF_TYPE_IEEE1394:
		return "IF_TYPE_IEEE1394(144)"
	default:
		return fmt.Sprintf("IF_TYPE_%d", t)
	}
}

func operStatusToName(s uint32) string {
	switch s {
	case windows.IfOperStatusUp:
		return "Up"
	case windows.IfOperStatusDown:
		return "Down"
	case windows.IfOperStatusTesting:
		return "Testing"
	case windows.IfOperStatusUnknown:
		return "Unknown"
	case windows.IfOperStatusDormant:
		return "Dormant"
	case windows.IfOperStatusNotPresent:
		return "NotPresent"
	case windows.IfOperStatusLowerLayerDown:
		return "LowerLayerDown"
	default:
		return fmt.Sprintf("Unknown(%d)", s)
	}
}

func adminStatusToName(s uint32) string {
	switch s {
	case 1:
		return "Up"
	case 2:
		return "Down"
	case 3:
		return "Testing"
	default:
		return fmt.Sprintf("Unknown(%d)", s)
	}
}

func mediaConnectStateToName(s uint32) string {
	switch s {
	case 0:
		return "Unknown"
	case 1:
		return "Connected"
	case 2:
		return "Disconnected"
	default:
		return fmt.Sprintf("Unknown(%d)", s)
	}
}

// ansiPtrToString safely reads a null-terminated ANSI C string pointer returned
// by Windows (used for IpAdapterAddresses.AdapterName).
func ansiPtrToString(p *byte) string {
	if p == nil {
		return ""
	}
	const maxLen = 256
	buf := make([]byte, 0, 64)
	for i := 0; i < maxLen; i++ {
		// Unavoidable unsafe pointer walk over OS-allocated null-terminated AdapterName.
		b := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if b == 0 {
			break
		}
		buf = append(buf, b)
	}
	return string(buf)
}

func uint32Ptr(v uint32) *uint32 { return &v }

func uint64Ptr(v uint64) *uint64 { return &v }

// fetchAdaptersAddresses executes GetAdaptersAddresses with bounded ERROR_BUFFER_OVERFLOW retries.
// It returns a non-nil pointer ONLY when the underlying call succeeded, and returns the backing
// byte slice so callers keep it alive while traversing the OS-populated linked list.
func fetchAdaptersAddresses(
	call func(first *windows.IpAdapterAddresses, size *uint32) error,
	initialSize, maxSize uint32,
	maxRetries int,
) ([]byte, *windows.IpAdapterAddresses, error) {
	if maxRetries <= 0 {
		return nil, nil, fmt.Errorf("GetAdaptersAddresses invalid maxRetries=%d", maxRetries)
	}
	minBufSize := uint32(unsafe.Sizeof(windows.IpAdapterAddresses{}))
	if initialSize < minBufSize {
		return nil, nil, fmt.Errorf("GetAdaptersAddresses initialSize=%d smaller than struct header %d", initialSize, minBufSize)
	}
	if maxSize < minBufSize {
		return nil, nil, fmt.Errorf("GetAdaptersAddresses maxSize=%d smaller than struct header %d", maxSize, minBufSize)
	}

	size := initialSize
	for attempt := 0; attempt < maxRetries; attempt++ {
		if size > maxSize {
			return nil, nil, fmt.Errorf("GetAdaptersAddresses required buffer %d exceeds safety cap %d", size, maxSize)
		}
		if size < minBufSize {
			size = minBufSize
		}
		buf := make([]byte, size)
		// Unavoidable unsafe cast required by golang.org/x/sys/windows.GetAdaptersAddresses
		// to pass our Go-managed backing slice to the Win32 linked-list output buffer.
		// buf is returned on success and held alive via defer runtime.KeepAlive(buf) in the caller.
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := call(first, &size)
		if err == nil {
			return buf, first, nil
		}
		if errors.Is(err, windows.ERROR_NO_DATA) {
			return nil, nil, nil
		}
		if errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			// Guard against both zero and non-growing size responses on overflow.
			if size <= uint32(len(buf)) {
				nextSize := uint64(len(buf)) * 2
				if nextSize > uint64(maxSize) {
					return nil, nil, fmt.Errorf("GetAdaptersAddresses fallback buffer %d exceeds safety cap %d", nextSize, maxSize)
				}
				size = uint32(nextSize)
			}
			continue
		}
		return nil, nil, fmt.Errorf("GetAdaptersAddresses failed: %w", err)
	}

	return nil, nil, fmt.Errorf("GetAdaptersAddresses failed: exhausted %d retries due to ERROR_BUFFER_OVERFLOW (last requested size %d)", maxRetries, size)
}

// discoverNativeAdapters implements Stages 2 & 5 using golang.org/x/sys/windows:
//   - GetAdaptersAddresses (bounded retry on ERROR_BUFFER_OVERFLOW)
//   - GetIfEntry2Ex (MibIfEntryNormal) for AdminStatus, MediaConnectState,
//     HardwareInterface flags, InterfaceGuid, and InOctets/OutOctets counters.
func discoverNativeAdapters() ([]NativeAdapterRecord, []string, bool, error) {
	// Include prefixes and gateway addresses; skip unused anycast/multicast lists.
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
		return nil, nil, true, err
	}
	if first == nil {
		return []NativeAdapterRecord{}, nil, true, nil
	}
	// Keep the backing slice alive until all pointers into it are completely read.
	defer runtime.KeepAlive(buf)

	var warnings []string
	var results []NativeAdapterRecord

	for aa := first; aa != nil; aa = aa.Next {
		mac := ""
		if aa.PhysicalAddressLength > 0 && int(aa.PhysicalAddressLength) <= len(aa.PhysicalAddress) {
			mac = net.HardwareAddr(aa.PhysicalAddress[:aa.PhysicalAddressLength]).String()
		}
		effMTU, _ := normalizeNativeMTU(aa.Mtu)

		rec := NativeAdapterRecord{
			IfIndex:           aa.IfIndex,
			Ipv6IfIndex:       aa.Ipv6IfIndex,
			LUID:              aa.Luid,
			AdapterGUID:       ansiPtrToString(aa.AdapterName),
			NetworkGUID:       aa.NetworkGuid.String(),
			FriendlyName:      windows.UTF16PtrToString(aa.FriendlyName),
			Description:       windows.UTF16PtrToString(aa.Description),
			MAC:               mac,
			MTU:               aa.Mtu,
			EffectiveMTU:      effMTU,
			IfType:            aa.IfType,
			IfTypeName:        ifTypeToName(aa.IfType),
			TunnelType:        aa.TunnelType,
			OperStatus:        aa.OperStatus,
			OperStatusName:    operStatusToName(aa.OperStatus),
			AdminStatus:       "unavailable",
			MediaConnectState: "unavailable",
			Ipv4Metric:        aa.Ipv4Metric,
			Ipv6Metric:        aa.Ipv6Metric,
			Addresses:         []AddressInfo{},
			Gateways:          []string{},
		}

		// Collect unicast addresses and prefix lengths.
		for ua := aa.FirstUnicastAddress; ua != nil; ua = ua.Next {
			ip := ua.Address.IP()
			if ip == nil {
				continue
			}
			fam, scope := classifyIP(ip)
			rec.Addresses = append(rec.Addresses, AddressInfo{
				IP:           ip.String(),
				Family:       fam,
				PrefixLength: int(ua.OnLinkPrefixLength),
				ScopeTag:     scope,
			})
		}

		// Collect gateway addresses.
		for gw := aa.FirstGatewayAddress; gw != nil; gw = gw.Next {
			ip := gw.Address.IP()
			if ip != nil {
				rec.Gateways = append(rec.Gateways, ip.String())
			}
		}

		// Query MIB_IF_ROW2 via GetIfEntry2Ex (keyed by LUID, more specific than name/index).
		row := windows.MibIfRow2{
			InterfaceLuid: aa.Luid,
		}
		if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row); err != nil {
			rec.MibStatsError = fmt.Sprintf("GetIfEntry2Ex failed: %v", err)
			warnings = append(warnings, fmt.Sprintf("adapter %q (LUID %d): %s", rec.FriendlyName, rec.LUID, rec.MibStatsError))
		} else {
			rec.InterfaceGUID = row.InterfaceGuid.String()
			rec.AdminStatus = adminStatusToName(row.AdminStatus)
			rec.MediaConnectState = mediaConnectStateToName(row.MediaConnectState)
			rec.HardwareInterface = boolPtr(row.InterfaceAndOperStatusFlags&mibFlagHardwareInterface != 0)
			rec.FilterInterface = boolPtr(row.InterfaceAndOperStatusFlags&mibFlagFilterInterface != 0)
			rec.ConnectorPresent = boolPtr(row.InterfaceAndOperStatusFlags&mibFlagConnectorPresent != 0)
			rec.PhysicalMediumType = uint32Ptr(row.PhysicalMediumType)
			rec.TransmitLinkSpeed = uint64Ptr(row.TransmitLinkSpeed)
			rec.ReceiveLinkSpeed = uint64Ptr(row.ReceiveLinkSpeed)
			rec.InOctets = uint64Ptr(row.InOctets)
			rec.OutOctets = uint64Ptr(row.OutOctets)
		}

		results = append(results, rec)
	}

	return results, warnings, true, nil
}
