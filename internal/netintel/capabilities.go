package netintel

import (
	"net/netip"

	"netweave.local/netweave/internal/domain"
)

// CapabilitySummary separates observed OS capabilities from verified reachability,
// binding proof, and future scheduling eligibility (IDN-03).
// BindingVerified and SchedulingEligible are ALWAYS false in Phases 03.2–03.3.
type CapabilitySummary struct {
	HasIPv4                     bool    `json:"has_ipv4"`
	HasIPv6                     bool    `json:"has_ipv6"`
	HasUsableIPv4               bool    `json:"has_usable_ipv4"`
	HasUsableIPv6               bool    `json:"has_usable_ipv6"`
	HasLinkLocalOnly            bool    `json:"has_link_local_only"`
	AdminUp                     bool    `json:"admin_up"`
	OperUp                      bool    `json:"oper_up"`
	Carrier                     *bool   `json:"carrier,omitempty"`
	EffectiveMTU                *uint32 `json:"effective_mtu,omitempty"`
	SupportsIPv4MTU             bool    `json:"supports_ipv4_mtu"`
	SupportsIPv6MTU             bool    `json:"supports_ipv6_mtu"`
	ReportedTxLinkBps           *uint64 `json:"reported_tx_link_bps,omitempty"`
	ReportedRxLinkBps           *uint64 `json:"reported_rx_link_bps,omitempty"`
	HasGateway                  *bool   `json:"has_gateway,omitempty"`
	GatewayStatus               string  `json:"gateway_status"` // "present" | "absent" | "unknown"
	DNSAvailable                bool    `json:"dns_available"`
	LocalLinkReady              bool    `json:"local_link_ready"`
	DefaultRouteCandidate       bool    `json:"default_route_candidate"`
	IndependentPhysicalCapacity bool    `json:"independent_physical_capacity"`
	BindingPotential            bool    `json:"binding_potential"`
	BindingVerified             bool    `json:"binding_verified"`
	SchedulingEligible          bool    `json:"scheduling_eligible"`
	PreliminaryOperational      bool    `json:"preliminary_operational"`
}

var ipv4LimitedBroadcast = netip.MustParseAddr("255.255.255.255")

// EvaluateCapabilities derives honest, non-overstated capabilities from an observation
// and its classification. It never treats IP/gateway/link-speed as proof of internet reachability.
func EvaluateCapabilities(obs Observation, cls ClassificationResult) CapabilitySummary {
	var capSum CapabilitySummary
	capSum.AdminUp = obs.AdminState == domain.OperStateUp
	capSum.OperUp = obs.OperState == domain.OperStateUp
	if obs.Carrier != nil {
		b := *obs.Carrier
		capSum.Carrier = &b
	}
	if obs.EffectiveMTU != nil {
		m := *obs.EffectiveMTU
		capSum.EffectiveMTU = &m
	}
	capSum.SupportsIPv4MTU = domain.SupportsIPv4MTU(capSum.EffectiveMTU)
	capSum.SupportsIPv6MTU = domain.SupportsIPv6MTU(capSum.EffectiveMTU)
	if obs.TxLinkSpeedBps != nil {
		v := *obs.TxLinkSpeedBps
		capSum.ReportedTxLinkBps = &v
	}
	if obs.RxLinkSpeedBps != nil {
		v := *obs.RxLinkSpeedBps
		capSum.ReportedRxLinkBps = &v
	}
	if obs.HasGateway != nil {
		g := *obs.HasGateway
		capSum.HasGateway = &g
		if g {
			capSum.GatewayStatus = "present"
		} else {
			capSum.GatewayStatus = "absent"
		}
	} else {
		capSum.GatewayStatus = "unknown"
	}
	capSum.DNSAvailable = obs.DNSServerCount > 0

	var sawLinkLocal bool
	for _, a := range obs.Addresses {
		addr, err := netip.ParseAddr(a.IP)
		if err != nil {
			continue
		}
		if a.Family == domain.AddressFamilyIPv4 {
			capSum.HasIPv4 = true
			if !addr.IsLoopback() && !addr.IsLinkLocalUnicast() &&
				!addr.IsUnspecified() && !addr.IsMulticast() && addr != ipv4LimitedBroadcast {
				capSum.HasUsableIPv4 = true
			} else if addr.IsLinkLocalUnicast() {
				sawLinkLocal = true
			}
		} else if a.Family == domain.AddressFamilyIPv6 {
			capSum.HasIPv6 = true
			if addr.IsGlobalUnicast() {
				capSum.HasUsableIPv6 = true
			} else if addr.IsLinkLocalUnicast() {
				sawLinkLocal = true
			}
		}
	}
	capSum.HasLinkLocalOnly = sawLinkLocal && !capSum.HasUsableIPv4 && !capSum.HasUsableIPv6

	capSum.IndependentPhysicalCapacity = cls.Nature == NaturePhysical &&
		cls.Category != CategoryLoopback &&
		cls.Category != CategoryVirtual &&
		cls.Category != CategoryVPNTunnel &&
		cls.Category != CategoryUnknown

	// OS socket binding may be supported even on virtual interfaces (without claiming independent
	// physical capacity). BindingVerified MUST remain false until active egress proof (P03-P04).
	if (obs.Platform == "windows" || obs.Platform == "linux") &&
		cls.Category != CategoryLoopback && cls.Category != CategoryUnknown {
		capSum.BindingPotential = true
	}
	capSum.BindingVerified = false
	capSum.SchedulingEligible = false

	// LocalLinkReady does NOT require a gateway (directly connected / link-local peers need none).
	hasUsableAddr := capSum.HasUsableIPv4 || capSum.HasUsableIPv6
	capSum.LocalLinkReady = capSum.AdminUp &&
		capSum.OperUp &&
		(hasUsableAddr || capSum.HasLinkLocalOnly) &&
		!cls.Uncertain &&
		cls.Category != CategoryLoopback &&
		cls.Category != CategoryUnknown

	// Unknown gateway (nil) is NOT treated as confirmed absence.
	gwNotAbsent := capSum.HasGateway == nil || *capSum.HasGateway
	capSum.DefaultRouteCandidate = capSum.LocalLinkReady &&
		hasUsableAddr &&
		gwNotAbsent &&
		capSum.IndependentPhysicalCapacity

	capSum.PreliminaryOperational = capSum.DefaultRouteCandidate
	return capSum
}
