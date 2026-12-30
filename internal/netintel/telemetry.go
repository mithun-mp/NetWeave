package netintel

import (
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/domain"
)

// CounterSample is the consumer-owned observation adapted from platform.InterfaceCounters
// (preserves DEPENDENCY_ARCHITECTURE.md: internal/netintel never imports internal/platform).
type CounterSample struct {
	ProcessInstance domain.ProcessInstanceID
	InterfaceID     domain.InterfaceID
	Generation      domain.InterfaceGeneration
	PersistentHWID  string
	ProfileID       string
	CounterSource   string
	CounterWidth    string
	ObservedAt      time.Time
	MonotonicNs     int64
	RxBytes         *uint64
	TxBytes         *uint64
	RxPackets       *uint64
	TxPackets       *uint64
	RxErrors        *uint64
	TxErrors        *uint64
	RxDiscards      *uint64
	TxDiscards      *uint64
	RxLinkSpeedBps  *uint64
	TxLinkSpeedBps  *uint64
}

// InterfaceTelemetry holds honestly separated host-wide traffic, link speed, and error counters.
// Available bandwidth, managed goodput, RTT, jitter, loss, and health remain intentionally absent
// (unknown) until later phases measure them.
type InterfaceTelemetry struct {
	ProcessInstance    domain.ProcessInstanceID   `json:"process_instance_id"`
	InterfaceID        domain.InterfaceID         `json:"interface_id"`
	Generation         domain.InterfaceGeneration `json:"generation"`
	CounterSource      string                     `json:"counter_source"`
	CounterWidth       string                     `json:"counter_width"`
	ObservedAt         time.Time                  `json:"observed_at"`
	Freshness          FreshnessState             `json:"freshness"`
	ObservedRxBps      *float64                   `json:"observed_rx_bps,omitempty"`
	ObservedTxBps      *float64                   `json:"observed_tx_bps,omitempty"`
	ReportedRxLinkBps  *uint64                    `json:"reported_rx_link_bps,omitempty"`
	ReportedTxLinkBps  *uint64                    `json:"reported_tx_link_bps,omitempty"`
	RxErrors           *uint64                    `json:"rx_errors,omitempty"`
	TxErrors           *uint64                    `json:"tx_errors,omitempty"`
	RxDiscards         *uint64                    `json:"rx_discards,omitempty"`
	TxDiscards         *uint64                    `json:"tx_discards,omitempty"`
	ResetCount         uint64                     `json:"reset_count"`
	LastElapsedSeconds float64                    `json:"last_elapsed_seconds,omitempty"`
}

// Clone returns a deeply independent copy of InterfaceTelemetry.
func (t InterfaceTelemetry) Clone() InterfaceTelemetry {
	cp := t
	cp.ObservedRxBps = cloneF64(t.ObservedRxBps)
	cp.ObservedTxBps = cloneF64(t.ObservedTxBps)
	cp.ReportedRxLinkBps = cloneU64(t.ReportedRxLinkBps)
	cp.ReportedTxLinkBps = cloneU64(t.ReportedTxLinkBps)
	cp.RxErrors = cloneU64(t.RxErrors)
	cp.TxErrors = cloneU64(t.TxErrors)
	cp.RxDiscards = cloneU64(t.RxDiscards)
	cp.TxDiscards = cloneU64(t.TxDiscards)
	return cp
}

// TelemetrySnapshot is an immutable, versioned view of all passive interface telemetry.
type TelemetrySnapshot struct {
	ProcessInstance domain.ProcessInstanceID `json:"process_instance_id"`
	Version         uint64                   `json:"version"`
	ObservedAt      time.Time                `json:"observed_at,omitempty"`
	Interfaces      []InterfaceTelemetry     `json:"interfaces"`
}

// Clone returns a deeply independent copy of TelemetrySnapshot.
func (s TelemetrySnapshot) Clone() TelemetrySnapshot {
	cp := s
	if s.Interfaces != nil {
		cp.Interfaces = make([]InterfaceTelemetry, len(s.Interfaces))
		for i, it := range s.Interfaces {
			cp.Interfaces[i] = it.Clone()
		}
	}
	return cp
}

// MetricRollup carries bounded 10s aggregated counter deltas for optional SQLite persistence.
// Nil RxBytesSum/TxBytesSum preserve SQL NULL for unavailable counters.
type MetricRollup struct {
	HWID           string
	ProfileID      *string
	BucketStartUTC time.Time
	WindowSeconds  int
	RxBytesSum     *int64
	TxBytesSum     *int64
	CounterCount   int
}

type baselineKey struct {
	proc domain.ProcessInstanceID
	id   domain.InterfaceID
	gen  domain.InterfaceGeneration
}

type counterBaseline struct {
	source      string
	width       string
	observedAt  time.Time
	monotonicNs int64
	rxBytes     *uint64
	txBytes     *uint64
	resetCount  uint64
}

// TelemetryStoreOptions configures staleness, max gap, and bounded baseline storage.
type TelemetryStoreOptions struct {
	ProcessInstance domain.ProcessInstanceID
	StaleAfter      time.Duration
	MaxSampleGap    time.Duration
	MaxBaselines    int
	Now             func() time.Time
}

const (
	defaultTelemetryStaleAfter = 3 * time.Second
	defaultTelemetryMaxGap     = 30 * time.Second
	defaultMaxBaselines        = 512
)

// TelemetryStore is the single authoritative owner of passive counter baselines and snapshots (MOD-05).
type TelemetryStore struct {
	processID    domain.ProcessInstanceID
	staleAfter   time.Duration
	maxSampleGap time.Duration
	maxBaselines int
	now          func() time.Time

	mu        sync.Mutex
	version   uint64
	baselines map[baselineKey]counterBaseline
	latest    map[domain.InterfaceID]InterfaceTelemetry

	snap atomic.Pointer[TelemetrySnapshot]
}

// NewTelemetryStore initializes a bounded, generation-fenced TelemetryStore.
func NewTelemetryStore(opts TelemetryStoreOptions) (*TelemetryStore, error) {
	if err := opts.ProcessInstance.Validate(); err != nil {
		return nil, err
	}
	if opts.StaleAfter <= 0 {
		opts.StaleAfter = defaultTelemetryStaleAfter
	}
	if opts.MaxSampleGap <= 0 {
		opts.MaxSampleGap = defaultTelemetryMaxGap
	}
	if opts.MaxBaselines <= 0 {
		opts.MaxBaselines = defaultMaxBaselines
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	ts := &TelemetryStore{
		processID:    opts.ProcessInstance,
		staleAfter:   opts.StaleAfter,
		maxSampleGap: opts.MaxSampleGap,
		maxBaselines: opts.MaxBaselines,
		now:          opts.Now,
		baselines:    make(map[baselineKey]counterBaseline),
		latest:       make(map[domain.InterfaceID]InterfaceTelemetry),
	}
	ts.publishLocked(time.Time{})
	return ts, nil
}

// Ingest processes a batch of generation-fenced CounterSamples and returns any valid
// byte deltas suitable for aggregated metric_samples persistence.
func (ts *TelemetryStore) Ingest(samples []CounterSample, activeRefs map[domain.InterfaceID]domain.InterfaceGeneration) []MetricRollup {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	var rollups []MetricRollup
	var latestTime time.Time

	for _, s := range samples {
		if s.ProcessInstance != ts.processID {
			continue
		}
		if curGen, ok := activeRefs[s.InterfaceID]; !ok || curGen != s.Generation {
			// Discard stale-generation or removed-interface counter samples safely.
			continue
		}
		obsAt := s.ObservedAt.UTC()
		if obsAt.After(latestTime) {
			latestTime = obsAt
		}
		key := baselineKey{proc: s.ProcessInstance, id: s.InterfaceID, gen: s.Generation}
		prev, hasPrev := ts.baselines[key]

		tel := InterfaceTelemetry{
			ProcessInstance:   s.ProcessInstance,
			InterfaceID:       s.InterfaceID,
			Generation:        s.Generation,
			CounterSource:     s.CounterSource,
			CounterWidth:      s.CounterWidth,
			ObservedAt:        obsAt,
			Freshness:         FreshnessFresh,
			ReportedRxLinkBps: cloneU64(s.RxLinkSpeedBps),
			ReportedTxLinkBps: cloneU64(s.TxLinkSpeedBps),
			RxErrors:          cloneU64(s.RxErrors),
			TxErrors:          cloneU64(s.TxErrors),
			RxDiscards:        cloneU64(s.RxDiscards),
			TxDiscards:        cloneU64(s.TxDiscards),
		}

		// TEL-01: Never let an older or duplicate monotonic sample overwrite a newer baseline!
		sameSource := hasPrev && prev.source == s.CounterSource && prev.width == s.CounterWidth
		if sameSource && s.MonotonicNs <= prev.monotonicNs {
			continue
		}
		var elapsed time.Duration
		validElapsed := false
		if sameSource {
			elapsed = time.Duration(s.MonotonicNs - prev.monotonicNs)
			if elapsed > 0 && elapsed <= ts.maxSampleGap {
				validElapsed = true
				tel.LastElapsedSeconds = elapsed.Seconds()
			}
		}

		var rxDelta, txDelta *int64
		resetCount := uint64(0)
		if hasPrev {
			resetCount = prev.resetCount
		}
		if validElapsed {
			if prev.rxBytes != nil && s.RxBytes != nil {
				bps, d, rst := CalculateRateBps(*prev.rxBytes, *s.RxBytes, elapsed)
				if rst {
					resetCount++
				} else if bps != nil {
					tel.ObservedRxBps = bps
					if d <= (1<<63 - 1) {
						v := int64(d)
						rxDelta = &v
					}
				}
			}
			if prev.txBytes != nil && s.TxBytes != nil {
				bps, d, rst := CalculateRateBps(*prev.txBytes, *s.TxBytes, elapsed)
				if rst {
					resetCount++
				} else if bps != nil {
					tel.ObservedTxBps = bps
					if d <= (1<<63 - 1) {
						v := int64(d)
						txDelta = &v
					}
				}
			}
		}
		tel.ResetCount = resetCount

		ts.baselines[key] = counterBaseline{
			source:      s.CounterSource,
			width:       s.CounterWidth,
			observedAt:  obsAt,
			monotonicNs: s.MonotonicNs,
			rxBytes:     cloneU64(s.RxBytes),
			txBytes:     cloneU64(s.TxBytes),
			resetCount:  resetCount,
		}
		ts.latest[s.InterfaceID] = tel

		// Persist rollup ONLY when a real persistent HWID exists AND at least one valid delta was computed.
		if s.PersistentHWID != "" && (rxDelta != nil || txDelta != nil) {
			var prof *string
			if s.ProfileID != "" {
				p := s.ProfileID
				prof = &p
			}
			bucket := obsAt.Truncate(10 * time.Second)
			rollups = append(rollups, MetricRollup{
				HWID:           s.PersistentHWID,
				ProfileID:      prof,
				BucketStartUTC: bucket,
				WindowSeconds:  10,
				RxBytesSum:     rxDelta,
				TxBytesSum:     txDelta,
				CounterCount:   1,
			})
		}
	}

	// Prune retired baselines & enforce bounded baseline table size.
	for k := range ts.baselines {
		if curGen, ok := activeRefs[k.id]; !ok || curGen != k.gen {
			delete(ts.baselines, k)
		}
	}
	for id, t := range ts.latest {
		if curGen, ok := activeRefs[id]; !ok || curGen != t.Generation {
			delete(ts.latest, id)
		}
	}
	for len(ts.baselines) > ts.maxBaselines {
		var oldestKey baselineKey
		var oldestTime time.Time
		first := true
		for k, b := range ts.baselines {
			if first || b.observedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = b.observedAt
				first = false
			}
		}
		delete(ts.baselines, oldestKey)
	}

	ts.version++
	ts.publishLocked(latestTime)
	return rollups
}

// Snapshot returns a deeply immutable copy of the latest passive telemetry snapshot.
func (ts *TelemetryStore) Snapshot() TelemetrySnapshot {
	return ts.snap.Load().Clone()
}

// SnapshotAt returns a deep copy with Freshness evaluated honestly at now.
func (ts *TelemetryStore) SnapshotAt(now time.Time) TelemetrySnapshot {
	cp := ts.snap.Load().Clone()
	for i := range cp.Interfaces {
		if cp.Interfaces[i].ObservedAt.IsZero() {
			cp.Interfaces[i].Freshness = FreshnessUnavailable
		} else if !now.IsZero() && now.Sub(cp.Interfaces[i].ObservedAt) > ts.staleAfter {
			cp.Interfaces[i].Freshness = FreshnessStale
		} else {
			cp.Interfaces[i].Freshness = FreshnessFresh
		}
	}
	return cp
}

func (ts *TelemetryStore) publishLocked(obsAt time.Time) {
	list := make([]InterfaceTelemetry, 0, len(ts.latest))
	for _, it := range ts.latest {
		list = append(list, it.Clone())
	}
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if list[j].InterfaceID < list[i].InterfaceID {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	ts.snap.Store(&TelemetrySnapshot{
		ProcessInstance: ts.processID,
		Version:         ts.version,
		ObservedAt:      obsAt,
		Interfaces:      list,
	})
}

func cloneU64(p *uint64) *uint64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneF64(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
