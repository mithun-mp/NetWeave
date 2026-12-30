package netintel

import (
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/domain"
)

// ProbeType distinguishes strict bound TCP connect probes from optional scoped DNS probes.
type ProbeType string

const (
	ProbeTypeTCP ProbeType = "tcp-connect"
	ProbeTypeDNS ProbeType = "dns-resolve"
)

// ProbeOutcomeKind classifies every probe result honestly without conflating local rejects with outages.
type ProbeOutcomeKind string

const (
	OutcomeOK                  ProbeOutcomeKind = "ok"
	OutcomeRefused             ProbeOutcomeKind = "connection_refused"
	OutcomeUnreachable         ProbeOutcomeKind = "network_unreachable"
	OutcomeTimeout             ProbeOutcomeKind = "timeout"
	OutcomeDNSFailed           ProbeOutcomeKind = "dns_failed"
	OutcomeBindUnsupported     ProbeOutcomeKind = "bind_unsupported"
	OutcomePermissionDenied    ProbeOutcomeKind = "permission_denied"
	OutcomePolicyRejected      ProbeOutcomeKind = "policy_rejected"
	OutcomeStaleInterface      ProbeOutcomeKind = "stale_interface"
	OutcomeCanceled            ProbeOutcomeKind = "canceled"
	OutcomeBudgetSkipped       ProbeOutcomeKind = "budget_skipped"
	OutcomeEndpointUnavailable ProbeOutcomeKind = "endpoint_unavailable"
)

// Attributable reports whether this outcome counts toward the endpoint probe failure window.
// Canceled, skipped, stale, policy-rejected, and unsupported-binding results are NEVER counted as outages.
func (k ProbeOutcomeKind) Attributable() bool {
	switch k {
	case OutcomeOK, OutcomeRefused, OutcomeUnreachable, OutcomeTimeout, OutcomeEndpointUnavailable:
		return true
	default:
		return false
	}
}

// ProbeEndpoint defines one explicitly authorized controlled probe target.
type ProbeEndpoint struct {
	ID        string               `json:"id"`
	Host      string               `json:"host"`
	Port      uint16               `json:"port"`
	Family    domain.AddressFamily `json:"family"`
	IsLiteral bool                 `json:"is_literal"`
}

const maxConfiguredEndpoints = 8

// Validate checks endpoint host/port/family without inventing defaults or running DNS.
func (e *ProbeEndpoint) Validate() error {
	if strings.TrimSpace(e.ID) == "" {
		return domain.NewError(domain.ErrInvalidConfig, "EMPTY_ENDPOINT_ID", "probe endpoint ID must not be empty", nil)
	}
	e.Host = strings.TrimSpace(e.Host)
	if e.Host == "" {
		return domain.NewError(domain.ErrInvalidConfig, "EMPTY_ENDPOINT_HOST", "probe endpoint host must not be empty", nil)
	}
	if e.Port == 0 {
		return domain.NewError(domain.ErrInvalidConfig, "INVALID_ENDPOINT_PORT", "probe endpoint port must be in 1..65535", nil)
	}
	if !e.Family.Valid() {
		return domain.NewError(domain.ErrInvalidConfig, "INVALID_ENDPOINT_FAMILY", "probe endpoint family must be tcp4 or tcp6", nil)
	}
	if addr, err := netip.ParseAddr(e.Host); err == nil {
		if addr.Is4In6() || addr.IsUnspecified() || addr.IsMulticast() {
			return domain.NewError(domain.ErrInvalidConfig, "INVALID_ENDPOINT_IP", "endpoint literal IP is invalid, mapped, unspecified, or multicast", nil)
		}
		if (e.Family == domain.AddressFamilyIPv4 && !addr.Is4()) || (e.Family == domain.AddressFamilyIPv6 && !addr.Is6()) {
			return domain.NewError(domain.ErrInvalidConfig, "ENDPOINT_FAMILY_MISMATCH", "literal IP family mismatches endpoint family", nil)
		}
		e.IsLiteral = true
	} else {
		e.IsLiteral = false
		if strings.ContainsAny(e.Host, " \t\r\n/?#@:\\") {
			return domain.NewError(domain.ErrInvalidConfig, "INVALID_ENDPOINT_HOST", "endpoint hostname contains invalid characters", nil)
		}
	}
	return nil
}

// ProbeSample represents one completed, attributed probe measurement submitted to ProbeStore.
type ProbeSample struct {
	ProcessInstance domain.ProcessInstanceID
	InterfaceID     domain.InterfaceID
	Generation      domain.InterfaceGeneration
	EndpointID      string
	ProbeType       ProbeType
	PolicyRevision  domain.PolicyRevision
	Seq             uint64
	StartedAt       time.Time
	CompletedAt     time.Time
	Outcome         ProbeOutcomeKind
	LatencyMs       *float64 // valid ONLY when Outcome == OutcomeOK
	Evidence        string
}

// ProbePathSummary holds bounded active measurement state for one (path, endpoint, type) scope.
// It deliberately does NOT compute MOD-07 health scores or states.
type ProbePathSummary struct {
	ProcessInstance  domain.ProcessInstanceID   `json:"process_instance_id"`
	InterfaceID      domain.InterfaceID         `json:"interface_id"`
	Generation       domain.InterfaceGeneration `json:"generation"`
	EndpointID       string                     `json:"endpoint_id"`
	ProbeType        ProbeType                  `json:"probe_type"`
	PolicyRevision   domain.PolicyRevision      `json:"policy_revision"`
	LatestLatencyMs  *float64                   `json:"latest_latency_ms,omitempty"`
	SmoothedRTTMs    *float64                   `json:"smoothed_rtt_ms,omitempty"`
	DelayVariationMs *float64                   `json:"delay_variation_ms,omitempty"`
	OKCount          int                        `json:"ok_count"`
	FailCount        int                        `json:"fail_count"`
	FailureRatePct   *float64                   `json:"failure_rate_pct,omitempty"`
	ConsecutiveFail  int                        `json:"consecutive_fail"`
	ConsecutiveOK    int                        `json:"consecutive_ok"`
	SkippedCount     uint64                     `json:"skipped_count"`
	LastOutcome      ProbeOutcomeKind           `json:"last_outcome"`
	LastSuccessAt    time.Time                  `json:"last_success_at,omitempty"`
	LastCompletedAt  time.Time                  `json:"last_completed_at,omitempty"`
	Freshness        FreshnessState             `json:"freshness"`
	LatencyFreshness FreshnessState             `json:"latency_freshness"`
	LastEvidence     string                     `json:"last_evidence,omitempty"`
}

// Clone returns a deep independent copy of ProbePathSummary.
func (s ProbePathSummary) Clone() ProbePathSummary {
	cp := s
	cp.LatestLatencyMs = cloneF64(s.LatestLatencyMs)
	cp.SmoothedRTTMs = cloneF64(s.SmoothedRTTMs)
	cp.DelayVariationMs = cloneF64(s.DelayVariationMs)
	cp.FailureRatePct = cloneF64(s.FailureRatePct)
	return cp
}

// ProbeSnapshot is an immutable, versioned view of all active probe windows.
type ProbeSnapshot struct {
	ProcessInstance domain.ProcessInstanceID `json:"process_instance_id"`
	Version         uint64                   `json:"version"`
	ObservedAt      time.Time                `json:"observed_at,omitempty"`
	Paths           []ProbePathSummary       `json:"paths"`
}

// Clone returns a deep independent copy of ProbeSnapshot.
func (s ProbeSnapshot) Clone() ProbeSnapshot {
	cp := s
	if s.Paths != nil {
		cp.Paths = make([]ProbePathSummary, len(s.Paths))
		for i, p := range s.Paths {
			cp.Paths[i] = p.Clone()
		}
	}
	return cp
}

type probeKey struct {
	id         domain.InterfaceID
	endpointID string
	probeType  ProbeType
}

type probeEntry struct {
	proc           domain.ProcessInstanceID
	gen            domain.InterfaceGeneration
	policyRev      domain.PolicyRevision
	window         outcomeWindow
	lastLatencySeq uint64
	lastRTTMs      *float64
	srttMs         *float64
	jitterMs       *float64
	skipped        uint64
	lastOutcome    ProbeOutcomeKind
	lastOutcomeSeq uint64
	lastSuccessAt  time.Time
	lastCompleteAt time.Time
	lastEvidence   string
}

// ProbeStoreOptions configures bounded probe windows and freshness thresholds.
type ProbeStoreOptions struct {
	ProcessInstance domain.ProcessInstanceID
	WindowSize      int
	Freshness       time.Duration
	MaxEntries      int
	Now             func() time.Time
}

const (
	defaultProbeWindowSize = 20
	defaultProbeFreshness  = 6 * time.Second
	defaultMaxProbeEntries = 256
)

// ProbeStore is the single authoritative owner of mutable MOD-06 probe windows.
type ProbeStore struct {
	processID  domain.ProcessInstanceID
	windowSize int
	freshness  time.Duration
	maxEntries int
	now        func() time.Time

	mu      sync.Mutex
	version uint64
	entries map[probeKey]*probeEntry
	snap    atomic.Pointer[ProbeSnapshot]
}

// NewProbeStore initializes an empty bounded ProbeStore.
func NewProbeStore(opts ProbeStoreOptions) (*ProbeStore, error) {
	if err := opts.ProcessInstance.Validate(); err != nil {
		return nil, err
	}
	if opts.WindowSize <= 0 {
		opts.WindowSize = defaultProbeWindowSize
	}
	if opts.Freshness <= 0 {
		opts.Freshness = defaultProbeFreshness
	}
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = defaultMaxProbeEntries
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	ps := &ProbeStore{
		processID:  opts.ProcessInstance,
		windowSize: opts.WindowSize,
		freshness:  opts.Freshness,
		maxEntries: opts.MaxEntries,
		now:        opts.Now,
		entries:    make(map[probeKey]*probeEntry),
	}
	ps.publishLocked(time.Time{})
	return ps, nil
}

// Record ingests one completed ProbeSample, rejecting stale process/generation/policy samples.
// Returns true if the sample was accepted into the active window.
func (ps *ProbeStore) Record(s ProbeSample, currentGen domain.InterfaceGeneration, currentPolicyRev domain.PolicyRevision) bool {
	if s.ProcessInstance != ps.processID || s.Generation != currentGen || s.PolicyRevision != currentPolicyRev {
		return false
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	k := probeKey{id: s.InterfaceID, endpointID: s.EndpointID, probeType: s.ProbeType}
	e, ok := ps.entries[k]
	if !ok || e.gen != s.Generation || e.policyRev != s.PolicyRevision {
		if !ok && len(ps.entries) >= ps.maxEntries {
			ps.evictOldestLocked()
		}
		e = &probeEntry{
			proc:      s.ProcessInstance,
			gen:       s.Generation,
			policyRev: s.PolicyRevision,
			window:    newOutcomeWindow(ps.windowSize),
		}
		ps.entries[k] = e
	}

	if s.Outcome == OutcomeBudgetSkipped {
		e.skipped++
		ps.version++
		ps.publishLocked(s.CompletedAt)
		return true
	}
	if !s.Outcome.Attributable() && s.Outcome != OutcomeDNSFailed {
		return false
	}

	completed := s.CompletedAt.UTC()
	if completed.IsZero() {
		completed = ps.now().UTC()
	}
	if s.Seq >= e.lastOutcomeSeq {
		e.lastOutcomeSeq = s.Seq
		e.lastOutcome = s.Outcome
		e.lastEvidence = s.Evidence
		e.lastCompleteAt = completed
	}

	if s.Outcome == OutcomeOK {
		e.window.add(s.Seq, true, completed)
		if completed.After(e.lastSuccessAt) {
			e.lastSuccessAt = completed
		}
		// Only update SRTT / RFC 3550 delay variation for valid latency samples at or newer than the latest outcome sequence!
		if s.LatencyMs != nil && s.Seq >= e.lastOutcomeSeq {
			if newSRTT, ok := UpdateSRTT(e.srttMs, *s.LatencyMs); ok {
				if e.lastRTTMs != nil {
					if newJ, jOK := UpdateJitterRFC3550(e.jitterMs, *e.lastRTTMs, *s.LatencyMs); jOK {
						e.jitterMs = &newJ
					}
				}
				v := *s.LatencyMs
				e.lastRTTMs = &v
				e.srttMs = &newSRTT
				e.lastLatencySeq = s.Seq
			}
		}
	} else if s.Outcome.Attributable() {
		e.window.add(s.Seq, false, completed)
	}

	ps.version++
	ps.publishLocked(completed)
	return true
}

// Prune removes obsolete entries whose generation or endpoint is no longer active.
func (ps *ProbeStore) Prune(activeRefs map[domain.InterfaceID]domain.InterfaceGeneration, activeEndpoints map[string]bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	changed := false
	for k, e := range ps.entries {
		curGen, ifaceOK := activeRefs[k.id]
		if !ifaceOK || curGen != e.gen || (len(activeEndpoints) > 0 && !activeEndpoints[k.endpointID]) {
			delete(ps.entries, k)
			changed = true
		}
	}
	if changed {
		ps.version++
		ps.publishLocked(ps.now().UTC())
	}
}

// Snapshot returns a deeply immutable copy of the latest ProbeSnapshot.
func (ps *ProbeStore) Snapshot() ProbeSnapshot {
	return ps.snap.Load().Clone()
}

// SnapshotAt returns a deep copy with outcome Freshness and LatencyFreshness evaluated independently at now (PRB-03).
func (ps *ProbeStore) SnapshotAt(now time.Time) ProbeSnapshot {
	cp := ps.snap.Load().Clone()
	for i := range cp.Paths {
		cp.Paths[i].Freshness = evalAgeFreshness(cp.Paths[i].LastCompletedAt, now, ps.freshness)
		cp.Paths[i].LatencyFreshness = evalAgeFreshness(cp.Paths[i].LastSuccessAt, now, ps.freshness)
	}
	return cp
}

func evalAgeFreshness(ts, now time.Time, threshold time.Duration) FreshnessState {
	if ts.IsZero() {
		return FreshnessUnavailable
	}
	if !now.IsZero() && now.Sub(ts) > threshold {
		return FreshnessStale
	}
	return FreshnessFresh
}

func (ps *ProbeStore) evictOldestLocked() {
	var oldestKey probeKey
	var oldestTime time.Time
	first := true
	for k, e := range ps.entries {
		if first || e.lastCompleteAt.Before(oldestTime) {
			oldestKey = k
			oldestTime = e.lastCompleteAt
			first = false
		}
	}
	delete(ps.entries, oldestKey)
}

func (ps *ProbeStore) publishLocked(obsAt time.Time) {
	list := make([]ProbePathSummary, 0, len(ps.entries))
	for k, e := range ps.entries {
		okCnt, failCnt, cFail, cOK := e.window.stats()
		fresh := evalAgeFreshness(e.lastCompleteAt, obsAt, ps.freshness)
		latFresh := evalAgeFreshness(e.lastSuccessAt, obsAt, ps.freshness)
		list = append(list, ProbePathSummary{
			ProcessInstance:  e.proc,
			InterfaceID:      k.id,
			Generation:       e.gen,
			EndpointID:       k.endpointID,
			ProbeType:        k.probeType,
			PolicyRevision:   e.policyRev,
			LatestLatencyMs:  cloneF64(e.lastRTTMs),
			SmoothedRTTMs:    cloneF64(e.srttMs),
			DelayVariationMs: cloneF64(e.jitterMs),
			OKCount:          okCnt,
			FailCount:        failCnt,
			FailureRatePct:   CalculateFailureRatePct(okCnt, failCnt),
			ConsecutiveFail:  cFail,
			ConsecutiveOK:    cOK,
			SkippedCount:     e.skipped,
			LastOutcome:      e.lastOutcome,
			LastSuccessAt:    e.lastSuccessAt,
			LastCompletedAt:  e.lastCompleteAt,
			Freshness:        fresh,
			LatencyFreshness: latFresh,
			LastEvidence:     e.lastEvidence,
		})
	}
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			a := fmt.Sprintf("%s|%s|%s", list[i].InterfaceID, list[i].EndpointID, list[i].ProbeType)
			b := fmt.Sprintf("%s|%s|%s", list[j].InterfaceID, list[j].EndpointID, list[j].ProbeType)
			if b < a {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	ps.snap.Store(&ProbeSnapshot{
		ProcessInstance: ps.processID,
		Version:         ps.version,
		ObservedAt:      obsAt,
		Paths:           list,
	})
}
