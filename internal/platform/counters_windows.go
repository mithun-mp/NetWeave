//go:build windows

package platform

import (
	"context"
	"math"
	"time"

	"golang.org/x/sys/windows"

	"netweave.local/netweave/internal/domain"
)

type windowsCounterReader struct{}

// NewCounterReader returns the native non-elevated Windows MIB_IF_ROW2 counter reader.
func NewCounterReader() CounterReader {
	return &windowsCounterReader{}
}

func (r *windowsCounterReader) ReadCounters(ctx context.Context, targets []CounterTarget) CounterBatch {
	now := time.Now().UTC()
	mono := monotonicNowNs()
	batch := CounterBatch{
		Platform:    "windows",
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

	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			batch.Complete = false
			batch.Err = domain.NewError(domain.ErrCanceled, "COUNTER_CANCELED", "counter collection canceled mid-pass", err)
			return batch
		}
		var row windows.MibIfRow2
		if t.LUID != nil && *t.LUID != 0 {
			row.InterfaceLuid = *t.LUID
		} else if t.IfIndex != 0 {
			row.InterfaceIndex = t.IfIndex
		} else {
			batch.Complete = false
			batch.Warnings = append(batch.Warnings, Warning{Code: "WIN_COUNTER_NO_KEY", Message: "skipped target without LUID or InterfaceIndex"})
			continue
		}
		if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row); err != nil {
			batch.Complete = false
			batch.Warnings = append(batch.Warnings, Warning{Code: "WIN_COUNTER_UNAVAILABLE", Message: "GetIfEntry2Ex failed"})
			continue
		}
		// TEL-01: Validate LUID/index correspondence when caller supplied both.
		if t.LUID != nil && *t.LUID != 0 && t.IfIndex != 0 && row.InterfaceIndex != t.IfIndex {
			batch.Complete = false
			batch.Warnings = append(batch.Warnings, Warning{Code: "WIN_COUNTER_KEY_MISMATCH", Message: "MIB_IF_ROW2 InterfaceIndex diverged from requested IfIndex"})
			continue
		}
		c := mibRowToCounters(row, now, mono)
		batch.Counters = append(batch.Counters, c)
	}
	return batch
}

func mibRowToCounters(row windows.MibIfRow2, now time.Time, mono int64) InterfaceCounters {
	luid := row.InterfaceLuid
	rxB := row.InOctets
	txB := row.OutOctets
	var rxP, txP *uint64
	if row.InUcastPkts <= math.MaxUint64-row.InNUcastPkts {
		v := row.InUcastPkts + row.InNUcastPkts
		rxP = &v
	}
	if row.OutUcastPkts <= math.MaxUint64-row.OutNUcastPkts {
		v := row.OutUcastPkts + row.OutNUcastPkts
		txP = &v
	}
	rxE := row.InErrors
	txE := row.OutErrors
	rxD := row.InDiscards
	txD := row.OutDiscards

	var rxSpd, txSpd *uint64
	if row.ReceiveLinkSpeed != 0 && row.ReceiveLinkSpeed != math.MaxUint64 {
		v := row.ReceiveLinkSpeed
		rxSpd = &v
	}
	if row.TransmitLinkSpeed != 0 && row.TransmitLinkSpeed != math.MaxUint64 {
		v := row.TransmitLinkSpeed
		txSpd = &v
	}
	return InterfaceCounters{
		IfIndex:        row.InterfaceIndex,
		LUID:           &luid,
		InterfaceGUID:  row.InterfaceGuid.String(),
		CounterSource:  "windows-mib-if-row2",
		Width:          CounterWidth64,
		ObservedAt:     now,
		MonotonicNs:    mono,
		RxBytes:        &rxB,
		TxBytes:        &txB,
		RxPackets:      rxP,
		TxPackets:      txP,
		RxErrors:       &rxE,
		TxErrors:       &txE,
		RxDiscards:     &rxD,
		TxDiscards:     &txD,
		RxLinkSpeedBps: rxSpd,
		TxLinkSpeedBps: txSpd,
		Complete:       true,
	}
}
