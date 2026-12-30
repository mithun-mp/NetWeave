package platform

import (
	"context"
	"time"
)

// CounterWidth records the actual bit width of OS-reported interface byte/packet counters.
type CounterWidth string

const (
	CounterWidth64      CounterWidth = "64-bit"
	CounterWidth32      CounterWidth = "32-bit"
	CounterWidthUnknown CounterWidth = "unknown"
)

// CounterTarget identifies which live OS interface counters should be sampled.
type CounterTarget struct {
	IfIndex       uint32
	LUID          *uint64
	InterfaceGUID string
	NativeName    string
}

// InterfaceCounters holds Go-owned, immutable raw OS interface statistics.
// Nil pointer fields explicitly represent unavailable metrics (NEVER coerced to zero).
type InterfaceCounters struct {
	IfIndex        uint32       `json:"if_index"`
	LUID           *uint64      `json:"luid,omitempty"`
	InterfaceGUID  string       `json:"interface_guid,omitempty"`
	NativeName     string       `json:"native_name,omitempty"`
	CounterSource  string       `json:"counter_source"`
	Width          CounterWidth `json:"width"`
	ObservedAt     time.Time    `json:"observed_at"`
	MonotonicNs    int64        `json:"monotonic_ns"`
	RxBytes        *uint64      `json:"rx_bytes,omitempty"`
	TxBytes        *uint64      `json:"tx_bytes,omitempty"`
	RxPackets      *uint64      `json:"rx_packets,omitempty"`
	TxPackets      *uint64      `json:"tx_packets,omitempty"`
	RxErrors       *uint64      `json:"rx_errors,omitempty"`
	TxErrors       *uint64      `json:"tx_errors,omitempty"`
	RxDiscards     *uint64      `json:"rx_discards,omitempty"`
	TxDiscards     *uint64      `json:"tx_discards,omitempty"`
	RxLinkSpeedBps *uint64      `json:"rx_link_speed_bps,omitempty"`
	TxLinkSpeedBps *uint64      `json:"tx_link_speed_bps,omitempty"`
	Complete       bool         `json:"complete"`
	Warnings       []Warning    `json:"warnings,omitempty"`
}

// CounterBatch is the immutable result of one read-only counter collection pass.
type CounterBatch struct {
	Platform    string              `json:"platform"`
	ObservedAt  time.Time           `json:"observed_at"`
	MonotonicNs int64               `json:"monotonic_ns"`
	Complete    bool                `json:"complete"`
	Counters    []InterfaceCounters `json:"counters"`
	Warnings    []Warning           `json:"warnings,omitempty"`
	Err         error               `json:"-"`
}

// CounterReader collects read-only host-wide interface counters without active network probes.
type CounterReader interface {
	ReadCounters(ctx context.Context, targets []CounterTarget) CounterBatch
}

var counterMonoEpoch = time.Now()

func monotonicNowNs() int64 {
	return time.Since(counterMonoEpoch).Nanoseconds()
}
