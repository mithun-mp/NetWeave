//go:build !windows && !linux

package platform

import (
	"context"
	"time"

	"netweave.local/netweave/internal/domain"
)

type unsupportedCounterReader struct{}

// NewCounterReader returns an honest unsupported stub on non-Windows/non-Linux platforms.
func NewCounterReader() CounterReader {
	return &unsupportedCounterReader{}
}

func (r *unsupportedCounterReader) ReadCounters(context.Context, []CounterTarget) CounterBatch {
	return CounterBatch{
		Platform:    "unsupported",
		ObservedAt:  time.Now().UTC(),
		MonotonicNs: monotonicNowNs(),
		Complete:    false,
		Err:         domain.NewError(domain.ErrUnsupportedCapability, "COUNTERS_UNSUPPORTED_OS", "native interface counters unsupported on this platform", nil),
	}
}
