package platform

import (
	"context"
	"net/netip"
	"sort"
	"strings"
	"time"

	"netweave.local/netweave/internal/domain"
)

// EnumerationStatus distinguishes complete inventories from degraded/incomplete results
// so the future InterfaceRegistry never mistakes a failed dump for all adapters disappearing.
type EnumerationStatus string

const (
	StatusComplete   EnumerationStatus = "complete"
	StatusPartial    EnumerationStatus = "partial"
	StatusIncomplete EnumerationStatus = "incomplete"
	StatusFailed     EnumerationStatus = "failed"
)

// TypeHint is a preliminary, non-authoritative classification hint collected at discovery time.
// Final classification and scheduling eligibility belong to Phase 03.2+.
type TypeHint string

const (
	TypeHintWiFi             TypeHint = "wifi"
	TypeHintEthernet         TypeHint = "ethernet"
	TypeHintUSBAdapter       TypeHint = "usb-adapter"
	TypeHintCellularOrTether TypeHint = "cellular-or-tether"
	TypeHintLoopback         TypeHint = "loopback"
	TypeHintVirtual          TypeHint = "virtual"
	TypeHintTunnel           TypeHint = "tunnel"
	TypeHintUnknown          TypeHint = "unknown"
)

// Warning carries structured diagnostic context without failing an entire enumeration.
type Warning struct {
	Code      string `json:"code"`
	Interface string `json:"interface,omitempty"`
	Message   string `json:"message"`
}

// AddressObservation describes one normalized IP address observed on an interface.
type AddressObservation struct {
	IP        string               `json:"ip"`
	Family    domain.AddressFamily `json:"family"`
	PrefixLen int                  `json:"prefix_len"`
	Scope     string               `json:"scope"`
	Zone      string               `json:"zone,omitempty"`
}

// HardwareHints preserves best-effort OS metadata without declaring authoritative hardware identity.
type HardwareHints struct {
	MAC                *string `json:"mac,omitempty"`
	PermanentMAC       *string `json:"permanent_mac,omitempty"`
	BusHint            string  `json:"bus_hint,omitempty"`
	LinkKind           string  `json:"link_kind,omitempty"`
	Driver             string  `json:"driver,omitempty"`
	HardwareFlag       *bool   `json:"hardware_flag,omitempty"`
	FilterFlag         *bool   `json:"filter_flag,omitempty"`
	ConnectorPresent   *bool   `json:"connector_present,omitempty"`
	PhysicalMediumType *uint32 `json:"physical_medium_type,omitempty"`
}

// InterfaceObservation is a Go-owned, read-only platform-boundary snapshot of one OS interface.
// No unsafe pointers or OS-owned buffers cross this boundary.
type InterfaceObservation struct {
	IfIndex           uint32               `json:"if_index"`
	IPv4IfIndex       uint32               `json:"ipv4_if_index,omitempty"`
	IPv6IfIndex       uint32               `json:"ipv6_if_index,omitempty"`
	LUID              *uint64              `json:"luid,omitempty"`
	AdapterGUID       string               `json:"adapter_guid,omitempty"`
	InterfaceGUID     string               `json:"interface_guid,omitempty"`
	NetworkGUID       string               `json:"network_guid,omitempty"`
	Name              string               `json:"name"`
	FriendlyName      string               `json:"friendly_name,omitempty"`
	Description       string               `json:"description,omitempty"`
	NativeType        uint32               `json:"native_type"`
	NativeTypeName    string               `json:"native_type_name,omitempty"`
	TunnelType        uint32               `json:"tunnel_type,omitempty"`
	AdminState        domain.OperState     `json:"admin_state"`
	OperState         domain.OperState     `json:"oper_state"`
	Carrier           *bool                `json:"carrier,omitempty"`
	MediaConnectState string               `json:"media_connect_state,omitempty"`
	RawMTU            uint32               `json:"raw_mtu"`
	EffectiveMTU      *uint32              `json:"effective_mtu,omitempty"`
	TxLinkSpeedBps    *uint64              `json:"tx_link_speed_bps,omitempty"`
	RxLinkSpeedBps    *uint64              `json:"rx_link_speed_bps,omitempty"`
	HasGateway        *bool                `json:"has_gateway,omitempty"`
	Gateways          []string             `json:"gateways,omitempty"`
	DNSServers        []string             `json:"dns_servers,omitempty"`
	IPv4Metric        *uint32              `json:"ipv4_metric,omitempty"`
	IPv6Metric        *uint32              `json:"ipv6_metric,omitempty"`
	Addresses         []AddressObservation `json:"addresses,omitempty"`
	Hints             HardwareHints        `json:"hints"`
	PreliminaryType   TypeHint             `json:"preliminary_type"`
	Uncertain         bool                 `json:"uncertain"`
	Notes             []string             `json:"notes,omitempty"`
}

// RedactedInterfaceSummary omits IP addresses, MACs, GUIDs, LUIDs, gateways, and DNS servers
// so default CLI/log diagnostics never expose private network or hardware identifiers.
type RedactedInterfaceSummary struct {
	Alias           string           `json:"alias"`
	NativeTypeName  string           `json:"native_type_name,omitempty"`
	PreliminaryType TypeHint         `json:"preliminary_type"`
	AdminState      domain.OperState `json:"admin_state"`
	OperState       domain.OperState `json:"oper_state"`
	HasIPv4         bool             `json:"has_ipv4"`
	HasIPv6         bool             `json:"has_ipv6"`
	EffectiveMTU    *uint32          `json:"effective_mtu,omitempty"`
	TxLinkSpeedBps  *uint64          `json:"tx_link_speed_bps,omitempty"`
	RxLinkSpeedBps  *uint64          `json:"rx_link_speed_bps,omitempty"`
	HasGateway      *bool            `json:"has_gateway,omitempty"`
	Uncertain       bool             `json:"uncertain"`
	NoteCount       int              `json:"note_count,omitempty"`
}

// DiscoveryResult is the immutable output of one read-only Discover call.
type DiscoveryResult struct {
	Platform   string                 `json:"platform"`
	ObservedAt time.Time              `json:"observed_at"`
	Status     EnumerationStatus      `json:"status"`
	Interfaces []InterfaceObservation `json:"interfaces"`
	Warnings   []Warning              `json:"warnings,omitempty"`
}

// RedactedDiscoverySummary is safe to emit by default in CLI diagnostics.
type RedactedDiscoverySummary struct {
	Platform   string                     `json:"platform"`
	ObservedAt time.Time                  `json:"observed_at"`
	Status     EnumerationStatus          `json:"status"`
	Count      int                        `json:"count"`
	Interfaces []RedactedInterfaceSummary `json:"interfaces"`
	Warnings   []Warning                  `json:"warnings,omitempty"`
}

// Discoverer defines the read-only OS interface discovery boundary (MOD-03).
type Discoverer interface {
	Discover(ctx context.Context) (DiscoveryResult, error)
}

// Clone returns a deep copy of r so callers cannot mutate provider-owned state.
func (r DiscoveryResult) Clone() DiscoveryResult {
	cp := DiscoveryResult{
		Platform:   r.Platform,
		ObservedAt: r.ObservedAt,
		Status:     r.Status,
	}
	if r.Interfaces != nil {
		cp.Interfaces = make([]InterfaceObservation, len(r.Interfaces))
		for i, item := range r.Interfaces {
			cp.Interfaces[i] = item.Clone()
		}
	}
	if r.Warnings != nil {
		cp.Warnings = make([]Warning, len(r.Warnings))
		copy(cp.Warnings, r.Warnings)
	}
	return cp
}

// RedactedSummary builds a privacy-safe inventory omitting IPs, MACs, GUIDs, LUIDs, and gateways.
func (r DiscoveryResult) RedactedSummary() RedactedDiscoverySummary {
	out := RedactedDiscoverySummary{
		Platform:   r.Platform,
		ObservedAt: r.ObservedAt,
		Status:     r.Status,
		Count:      len(r.Interfaces),
		Interfaces: make([]RedactedInterfaceSummary, len(r.Interfaces)),
	}
	for i, iface := range r.Interfaces {
		var hasV4, hasV6 bool
		for _, a := range iface.Addresses {
			if a.Family == domain.AddressFamilyIPv4 {
				hasV4 = true
			} else if a.Family == domain.AddressFamilyIPv6 {
				hasV6 = true
			}
		}
		alias := iface.FriendlyName
		if alias == "" {
			alias = iface.Name
		}
		out.Interfaces[i] = RedactedInterfaceSummary{
			Alias:           alias,
			NativeTypeName:  iface.NativeTypeName,
			PreliminaryType: iface.PreliminaryType,
			AdminState:      iface.AdminState,
			OperState:       iface.OperState,
			HasIPv4:         hasV4,
			HasIPv6:         hasV6,
			EffectiveMTU:    cloneU32(iface.EffectiveMTU),
			TxLinkSpeedBps:  cloneU64(iface.TxLinkSpeedBps),
			RxLinkSpeedBps:  cloneU64(iface.RxLinkSpeedBps),
			HasGateway:      cloneBool(iface.HasGateway),
			Uncertain:       iface.Uncertain,
			NoteCount:       len(iface.Notes),
		}
	}
	if len(r.Warnings) > 0 {
		out.Warnings = make([]Warning, len(r.Warnings))
		copy(out.Warnings, r.Warnings)
	}
	return out
}

// Clone returns a deep copy of obs.
func (obs InterfaceObservation) Clone() InterfaceObservation {
	cp := obs
	cp.LUID = cloneU64(obs.LUID)
	cp.Carrier = cloneBool(obs.Carrier)
	cp.EffectiveMTU = cloneU32(obs.EffectiveMTU)
	cp.TxLinkSpeedBps = cloneU64(obs.TxLinkSpeedBps)
	cp.RxLinkSpeedBps = cloneU64(obs.RxLinkSpeedBps)
	cp.HasGateway = cloneBool(obs.HasGateway)
	cp.IPv4Metric = cloneU32(obs.IPv4Metric)
	cp.IPv6Metric = cloneU32(obs.IPv6Metric)
	cp.Hints = HardwareHints{
		MAC:                cloneStr(obs.Hints.MAC),
		PermanentMAC:       cloneStr(obs.Hints.PermanentMAC),
		BusHint:            obs.Hints.BusHint,
		LinkKind:           obs.Hints.LinkKind,
		Driver:             obs.Hints.Driver,
		HardwareFlag:       cloneBool(obs.Hints.HardwareFlag),
		FilterFlag:         cloneBool(obs.Hints.FilterFlag),
		ConnectorPresent:   cloneBool(obs.Hints.ConnectorPresent),
		PhysicalMediumType: cloneU32(obs.Hints.PhysicalMediumType),
	}
	cp.Gateways = cloneStrSlice(obs.Gateways)
	cp.DNSServers = cloneStrSlice(obs.DNSServers)
	cp.Notes = cloneStrSlice(obs.Notes)
	if obs.Addresses != nil {
		cp.Addresses = make([]AddressObservation, len(obs.Addresses))
		copy(cp.Addresses, obs.Addresses)
	}
	return cp
}

// NormalizeResult applies deterministic sorting, address deduplication, MTU normalization,
// and label sanitization to a DiscoveryResult.
func NormalizeResult(r *DiscoveryResult) {
	if r == nil {
		return
	}
	if r.ObservedAt.IsZero() {
		r.ObservedAt = time.Now().UTC()
	} else {
		r.ObservedAt = r.ObservedAt.UTC()
	}
	if r.Interfaces == nil {
		r.Interfaces = []InterfaceObservation{}
	}
	for i := range r.Interfaces {
		obs := &r.Interfaces[i]
		obs.Name = sanitizeLabel(obs.Name)
		obs.FriendlyName = sanitizeLabel(obs.FriendlyName)
		obs.Description = sanitizeLabel(obs.Description)
		obs.EffectiveMTU = domain.NormalizeMTU(obs.RawMTU)
		if obs.AdminState == "" {
			obs.AdminState = domain.OperStateUnknown
		}
		if obs.OperState == "" {
			obs.OperState = domain.OperStateUnknown
		}
		obs.Addresses = dedupAddresses(obs.Addresses)
		obs.Gateways = dedupStrings(obs.Gateways)
		obs.DNSServers = dedupStrings(obs.DNSServers)
		if obs.PreliminaryType == "" {
			obs.PreliminaryType = TypeHintUnknown
		}
	}
	sort.SliceStable(r.Interfaces, func(i, j int) bool {
		a, b := r.Interfaces[i], r.Interfaces[j]
		if a.IfIndex != b.IfIndex {
			return a.IfIndex < b.IfIndex
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.FriendlyName < b.FriendlyName
	})
}

func classifyIPScope(addr netip.Addr, zone string) (domain.AddressFamily, string) {
	fam := domain.AddressFamilyIPv4
	if addr.Is6() {
		fam = domain.AddressFamilyIPv6
	}
	switch {
	case addr.IsLoopback():
		return fam, "loopback"
	case addr.IsLinkLocalUnicast():
		if addr.Is6() && zone != "" {
			return fam, "link-local"
		}
		return fam, "link-local"
	case addr.IsPrivate():
		return fam, "private"
	case addr.IsGlobalUnicast():
		return fam, "global"
	default:
		return fam, "other"
	}
}

func dedupAddresses(in []AddressObservation) []AddressObservation {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]AddressObservation, 0, len(in))
	for _, a := range in {
		key := a.IP + "|" + string(a.Family) + "|" + a.Zone
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Family != out[j].Family {
			return out[i].Family < out[j].Family
		}
		if out[i].IP != out[j].IP {
			return out[i].IP < out[j].IP
		}
		return out[i].PrefixLen < out[j].PrefixLen
	})
	return out
}

func dedupStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// sanitizeLabel treats OS-reported interface names and descriptions as untrusted data,
// stripping ASCII control characters.
func sanitizeLabel(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// safeSysfsName reports whether name is safe to append to /sys/class/net/ without traversal.
func safeSysfsName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == '/' || c == '\\' || c <= 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}

func cloneStr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func cloneBool(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func cloneU32(p *uint32) *uint32 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func cloneU64(p *uint64) *uint64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func cloneStrSlice(src []string) []string {
	if src == nil {
		return nil
	}
	cp := make([]string, len(src))
	copy(cp, src)
	return cp
}
