//go:build linux

package platform

import (
	"context"
	"time"

	"netweave.local/netweave/internal/domain"
)

type linuxCounterReader struct{}

// NewCounterReader returns the native unprivileged Linux NETLINK_ROUTE counter reader.
func NewCounterReader() CounterReader {
	return &linuxCounterReader{}
}

func (r *linuxCounterReader) ReadCounters(ctx context.Context, targets []CounterTarget) CounterBatch {
	now := time.Now().UTC()
	mono := monotonicNowNs()
	batch := CounterBatch{
		Platform:    "linux",
		ObservedAt:  now,
		MonotonicNs: mono,
		Complete:    true,
		Counters:    make([]InterfaceCounters, 0, len(targets)),
	}
	if err := ctx.Err(); err != nil {
		batch.Complete = false
		batch.Err = domain.NewError(domain.ErrCanceled, "COUNTER_CANCELED", "counter collection canceled", err)
		return batch
	}

	links, warns, intr, err := dumpNetlinkLinks(ctx)
	batch.Warnings = append(batch.Warnings, warns...)
	if err != nil {
		batch.Complete = false
		batch.Err = err
		return batch
	}
	if intr {
		batch.Complete = false
		batch.Warnings = append(batch.Warnings, Warning{Code: "NL_DUMP_INTR", Message: "interrupted netlink counter dump"})
	}

	filter := make(map[uint32]bool, len(targets))
	for _, t := range targets {
		if t.IfIndex != 0 {
			filter[t.IfIndex] = true
		}
	}

	for _, lk := range links {
		if len(filter) > 0 && !filter[lk.Index] {
			continue
		}
		if lk.Stats == nil {
			continue
		}
		st := lk.Stats
		c := InterfaceCounters{
			IfIndex:       lk.Index,
			NativeName:    lk.Name,
			CounterSource: st.Source,
			Width:         st.Width,
			ObservedAt:    now,
			MonotonicNs:   mono,
			RxBytes:       cloneU64(st.RxBytes),
			TxBytes:       cloneU64(st.TxBytes),
			RxPackets:     cloneU64(st.RxPackets),
			TxPackets:     cloneU64(st.TxPackets),
			RxErrors:      cloneU64(st.RxErrors),
			TxErrors:      cloneU64(st.TxErrors),
			RxDiscards:    cloneU64(st.RxDiscards),
			TxDiscards:    cloneU64(st.TxDiscards),
			Complete:      true,
		}
		batch.Counters = append(batch.Counters, c)
	}
	return batch
}
