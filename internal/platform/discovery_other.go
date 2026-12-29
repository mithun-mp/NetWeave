//go:build !windows && !linux

package platform

import (
	"context"
	"runtime"
	"time"

	"netweave.local/netweave/internal/domain"
)

type unsupportedDiscoverer struct{}

// NewDiscoverer returns an honest unsupported-platform discoverer on OS targets other than Windows and Linux.
func NewDiscoverer() Discoverer {
	return unsupportedDiscoverer{}
}

func (unsupportedDiscoverer) Discover(context.Context) (DiscoveryResult, error) {
	return DiscoveryResult{
		Platform:   runtime.GOOS,
		ObservedAt: time.Now().UTC(),
		Status:     StatusFailed,
		Interfaces: []InterfaceObservation{},
	}, domain.NewError(domain.ErrUnsupportedCapability, "PLATFORM_UNSUPPORTED", "native interface discovery is supported only on Windows and Linux", nil)
}
