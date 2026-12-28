package main

import "fmt"

const (
	// Native Windows IP Helper sentinel for unavailable/invalid MTU (e.g., Loopback Pseudo-Interface 1).
	invalidMTUSentinelUint32 uint32 = 0xffffffff
	// Go net.Interfaces() signed int32-wrapped sentinel corresponding to 0xffffffff.
	invalidMTUSentinelInt int = -1
)

func boolPtr(v bool) *bool { return &v }

// normalizeStdMTU distinguishes valid positive MTUs from Go's unavailable/sentinel values (e.g. -1 or 0).
func normalizeStdMTU(raw int) (*int, string) {
	if raw == invalidMTUSentinelInt {
		return nil, fmt.Sprintf("unavailable (raw sentinel %d)", raw)
	}
	if raw <= 0 {
		return nil, fmt.Sprintf("unavailable (raw %d)", raw)
	}
	v := raw
	return &v, fmt.Sprintf("%d", v)
}

// normalizeNativeMTU distinguishes valid MTUs from Windows sentinel 4294967295 (0xffffffff) or 0.
func normalizeNativeMTU(raw uint32) (*uint32, string) {
	if raw == invalidMTUSentinelUint32 {
		return nil, fmt.Sprintf("unavailable (raw sentinel %d)", raw)
	}
	if raw == 0 {
		return nil, "unavailable (raw 0)"
	}
	v := raw
	return &v, fmt.Sprintf("%d", v)
}

// fmtGatewayState renders the tri-state HasGateway pointer without conflating unavailable with absent.
func fmtGatewayState(hasGateway *bool) string {
	if hasGateway == nil {
		return "unavailable"
	}
	if *hasGateway {
		return "present"
	}
	return "none"
}

// AddressInfo represents a single assigned IP address with simple tags
// so a reader can immediately distinguish routable vs loopback vs APIPA addresses.
type AddressInfo struct {
	IP           string `json:"ip"`
	Family       string `json:"family"` // "ipv4" | "ipv6" | "unknown"
	PrefixLength int    `json:"prefixLength"`
	ScopeTag     string `json:"scopeTag"` // "unicast" | "loopback" | "apipa" | "link-local" | "unknown"
}

// StdInterfaceRecord holds portable data gathered from Go's standard net package (Stage 1).
type StdInterfaceRecord struct {
	Index        int           `json:"index"`
	Name         string        `json:"name"`
	MAC          string        `json:"mac"` // empty if unavailable
	MTU          int           `json:"mtu"`
	EffectiveMTU *int          `json:"effectiveMtu"` // nil when raw MTU is sentinel (-1) or <= 0
	Flags        string        `json:"flags"`
	IsUp         bool          `json:"isUp"`
	IsRunning    bool          `json:"isRunning"`
	IsLoopback   bool          `json:"isLoopback"`
	Addresses    []AddressInfo `json:"addresses"`
}

// NativeAdapterRecord holds extended Windows IP Helper metadata (Stages 2 & 5).
type NativeAdapterRecord struct {
	IfIndex            uint32        `json:"ifIndex"`
	Ipv6IfIndex        uint32        `json:"ipv6IfIndex"`
	LUID               uint64        `json:"luid"`
	AdapterGUID        string        `json:"adapterGuid"` // AdapterName string on Windows (e.g., "{...}")
	InterfaceGUID      string        `json:"interfaceGuid"`
	NetworkGUID        string        `json:"networkGuid"`
	FriendlyName       string        `json:"friendlyName"`
	Description        string        `json:"description"`
	MAC                string        `json:"mac"`
	MTU                uint32        `json:"mtu"`
	EffectiveMTU       *uint32       `json:"effectiveMtu"` // nil when raw MTU is sentinel (4294967295) or 0
	IfType             uint32        `json:"ifType"`
	IfTypeName         string        `json:"ifTypeName"`
	TunnelType         uint32        `json:"tunnelType"`
	OperStatus         uint32        `json:"operStatus"`
	OperStatusName     string        `json:"operStatusName"`
	AdminStatus        string        `json:"adminStatus"`       // from GetIfEntry2Ex, or "unavailable"
	MediaConnectState  string        `json:"mediaConnectState"` // from GetIfEntry2Ex, or "unavailable"
	HardwareInterface  *bool         `json:"hardwareInterface"` // nil if GetIfEntry2Ex unavailable
	FilterInterface    *bool         `json:"filterInterface"`
	ConnectorPresent   *bool         `json:"connectorPresent"`
	PhysicalMediumType *uint32       `json:"physicalMediumType"`
	Ipv4Metric         uint32        `json:"ipv4Metric"`
	Ipv6Metric         uint32        `json:"ipv6Metric"`
	TransmitLinkSpeed  *uint64       `json:"transmitLinkSpeedBps"` // negotiated PHY/driver rate (NOT throughput)
	ReceiveLinkSpeed   *uint64       `json:"receiveLinkSpeedBps"`
	InOctets           *uint64       `json:"inOctets"`
	OutOctets          *uint64       `json:"outOctets"`
	Addresses          []AddressInfo `json:"addresses"`
	Gateways           []string      `json:"gateways"`
	MibStatsError      string        `json:"mibStatsError,omitempty"`
}

// CorrelationStatus tracks how Go net.Interface and native Windows records matched (Stage 3).
type CorrelationStatus string

const (
	CorrelationMatched    CorrelationStatus = "matched"
	CorrelationStdOnly    CorrelationStatus = "go-only"
	CorrelationNativeOnly CorrelationStatus = "native-only"
	CorrelationConflict   CorrelationStatus = "conflict"
)

// InterfaceClass is a provisional Phase 0B classification (NOT final production schema).
type InterfaceClass string

const (
	ClassPhysicalWiFi     InterfaceClass = "physical-wifi"
	ClassPhysicalEthernet InterfaceClass = "physical-ethernet"
	ClassLoopback         InterfaceClass = "loopback"
	ClassVirtual          InterfaceClass = "virtual-adapter"
	ClassTunnel           InterfaceClass = "tunnel"
	ClassUnknown          InterfaceClass = "unknown"
)

// CorrelatedInterface joins Go standard metadata with native Windows metadata without
// silently merging conflicting records.
type CorrelatedInterface struct {
	CorrelationStatus   CorrelationStatus    `json:"correlationStatus"`
	CorrelationNotes    []string             `json:"correlationNotes,omitempty"`
	Classification      InterfaceClass       `json:"classification"`
	ClassificationBasis []string             `json:"classificationBasis"`
	Uncertain           bool                 `json:"uncertain"`
	HasExternalIP       bool                 `json:"hasExternalNonAPIPAIP"`
	HasGateway          *bool                `json:"hasGateway"` // true=present, false=confirmed absent, nil=source unavailable
	Std                 *StdInterfaceRecord  `json:"std,omitempty"`
	Native              *NativeAdapterRecord `json:"native,omitempty"`
}

// SnapshotReport is the top-level JSON structure emitted by P01.
type SnapshotReport struct {
	TimestampUTC    string                `json:"timestampUtc"`
	GOOS            string                `json:"goos"`
	GOARCH          string                `json:"goarch"`
	NativeSupported bool                  `json:"nativeSupported"`
	StdCount        int                   `json:"stdCount"`
	NativeCount     int                   `json:"nativeCount"`
	Warnings        []string              `json:"warnings,omitempty"`
	Interfaces      []CorrelatedInterface `json:"interfaces"`
	Notes           []string              `json:"notes"`
}
