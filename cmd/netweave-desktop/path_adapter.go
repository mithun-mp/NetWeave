package main

import (
	"context"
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
