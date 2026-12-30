package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"time"

	"netweave.local/netweave/internal/domain"
	"netweave.local/netweave/internal/netintel"
	"netweave.local/netweave/internal/platform"
)

// registryPathValidator bridges netintel.Registry + live platform revalidation to platform.SocketBinder
// without violating DEPENDENCY_ARCHITECTURE.md (internal/platform never imports internal/netintel).
// Registry locks are never held across native discovery or socket operations (BIND-02).
type registryPathValidator struct {
	registry *netintel.Registry
	disc     platform.Discoverer
	now      func() time.Time
}

func (v *registryPathValidator) Validate(ctx context.Context, ref platform.BindingRef) (platform.BoundPathInfo, error) {
	now := v.now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	niRef := netintel.PathRef{
		ProcessInstance: ref.ProcessInstance,
		InterfaceID:     ref.InterfaceID,
		Generation:      ref.Generation,
	}
	ri, err := v.registry.ValidateStrictPathRef(niRef, now())
	if err != nil {
		return platform.BoundPathInfo{}, err
	}

	// Perform bounded live OS revalidation so binding never trusts a stale poll cache alone.
	liveRes, dErr := v.disc.Discover(ctx)
	if dErr != nil {
		return platform.BoundPathInfo{}, domain.NewError(domain.ErrStaleInterface, "LIVE_REVALIDATE_FAILED", "live interface revalidation failed before bind", dErr)
	}
	matched, ok := matchLiveObservation(ri, liveRes.Interfaces)
	if !ok {
		return platform.BoundPathInfo{}, domain.NewError(domain.ErrStaleInterface, "LIVE_INTERFACE_MISSING", "interface missing from live revalidation", nil)
	}
	if matched.Uncertain || matched.OperState != domain.OperStateUp || matched.AdminState != domain.OperStateUp {
		return platform.BoundPathInfo{}, domain.NewError(domain.ErrStaleInterface, "LIVE_INTERFACE_UNAVAILABLE", "interface state changed or became uncertain during revalidation", nil)
	}

	return platform.BoundPathInfo{
		ProcessInstance: ref.ProcessInstance,
		InterfaceID:     ref.InterfaceID,
		Generation:      ref.Generation,
		NativeName:      matched.Name,
		IPv4IfIndex:     matched.IPv4IfIndex,
		IPv6IfIndex:     matched.IPv6IfIndex,
		AdminUp:         matched.AdminState == domain.OperStateUp,
		OperUp:          matched.OperState == domain.OperStateUp,
		Fresh:           true,
		Uncertain:       matched.Uncertain,
		Loopback:        ri.Classification.Category == netintel.CategoryLoopback,
		Addresses:       matched.Addresses,
	}, nil
}

func matchLiveObservation(ri netintel.RuntimeInterface, list []platform.InterfaceObservation) (platform.InterfaceObservation, bool) {
	for _, it := range list {
		if ri.RuntimeKey.LUID != nil && *ri.RuntimeKey.LUID != 0 && it.LUID != nil && *it.LUID == *ri.RuntimeKey.LUID {
			return it, true
		}
	}
	if ri.RuntimeKey.InterfaceGUID != "" {
		for _, it := range list {
			if it.InterfaceGUID != "" && it.InterfaceGUID == ri.RuntimeKey.InterfaceGUID {
				return it, true
			}
		}
	}
	if ri.RuntimeKey.IfIndex != 0 {
		for _, it := range list {
			if it.IfIndex == ri.RuntimeKey.IfIndex {
				return it, true
			}
		}
	}
	return platform.InterfaceObservation{}, false
}

// platformProbeDialer adapts platform.SocketBinder (backed by registryPathValidator)
// to netintel.ProbeDialer (PRB-01). Measures TCP connect duration separately from DNS,
// closes every probe socket immediately, and refuses hostname probing when no scoped DNS
// servers are explicitly authorized (zero OS resolver or public DNS fallback).
type platformProbeDialer struct {
	binder *platform.SocketBinder
}

func (d platformProbeDialer) ProbeTCP(ctx context.Context, ref netintel.PathRef, ep netintel.ProbeEndpoint, timeout time.Duration) (time.Duration, string, error) {
	if !ep.IsLiteral {
		return 0, "hostname_requires_scoped_dns", domain.NewError(domain.ErrUnsupportedCapability, "PROBE_DNS_NOT_CONFIGURED", "hostname probe rejected without authorized scoped DNS servers", nil)
	}
	destIP, fam, err := platform.ValidateDestLiteral(ep.Host)
	if err != nil {
		return 0, "invalid_dest", err
	}
	if fam != ep.Family {
		return 0, "family_mismatch", domain.NewError(domain.ErrInvalidConfig, "ENDPOINT_FAMILY_MISMATCH", "endpoint family disagrees with literal IP", nil)
	}
	start := time.Now()
	conn, bRes, dialErr := d.binder.DialBoundTCP(ctx, platform.BindRequest{
		Ref: platform.BindingRef{
			ProcessInstance: ref.ProcessInstance,
			InterfaceID:     ref.InterfaceID,
			Generation:      ref.Generation,
		},
		DestIP:   destIP,
		DestPort: ep.Port,
		Family:   fam,
		Timeout:  timeout,
		Policy:   platform.BindStrict,
	})
	elapsed := time.Since(start)
	if conn != nil {
		_ = conn.Close()
	}
	ev := fmt.Sprintf("opt=%s,evidence=%s,readback=%v,egress_verified=%v", bRes.NativeOptionName, bRes.Evidence, bRes.OptionReadbackOK, bRes.EgressVerified)
	if dialErr != nil {
		return 0, ev, dialErr
	}
	return elapsed, ev, nil
}

// parseConfiguredProbeEndpoints parses authorized "host:port" strings into typed netintel.ProbeEndpoint values.
func parseConfiguredProbeEndpoints(raw []string) ([]netintel.ProbeEndpoint, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]netintel.ProbeEndpoint, 0, len(raw))
	for i, s := range raw {
		host, portStr, err := net.SplitHostPort(s)
		if err != nil {
			return nil, domain.NewError(domain.ErrInvalidConfig, "INVALID_PROBE_ENDPOINT", "probe endpoint must be host:port", err)
		}
		portNum, err := strconv.Atoi(portStr)
		if err != nil || portNum <= 0 || portNum > 65535 {
			return nil, domain.NewError(domain.ErrInvalidConfig, "INVALID_PROBE_PORT", "probe endpoint port must be in 1..65535", nil)
		}
		fam := domain.AddressFamilyIPv4
		isLit := false
		if addr, pErr := netip.ParseAddr(host); pErr == nil {
			isLit = true
			if addr.Is6() {
				fam = domain.AddressFamilyIPv6
			}
		}
		ep := netintel.ProbeEndpoint{
			ID:        fmt.Sprintf("ep_%d", i+1),
			Host:      host,
			Port:      uint16(portNum),
			Family:    fam,
			IsLiteral: isLit,
		}
		if err := ep.Validate(); err != nil {
			return nil, err
		}
		out = append(out, ep)
	}
	return out, nil
}
