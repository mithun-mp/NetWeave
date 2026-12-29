package netintel

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"netweave.local/netweave/internal/domain"
)

// DiscoveryStatus reports the completeness/health of the latest discovery cycle.
type DiscoveryStatus string

const (
	DiscoveryInit       DiscoveryStatus = "init"
	DiscoveryComplete   DiscoveryStatus = "complete"
	DiscoveryPartial    DiscoveryStatus = "partial"
	DiscoveryIncomplete DiscoveryStatus = "incomplete"
	DiscoveryFailed     DiscoveryStatus = "failed"
	DiscoveryCanceled   DiscoveryStatus = "canceled"
)

// FreshnessState distinguishes timely observations from stale or missing data.
type FreshnessState string

const (
	FreshnessFresh       FreshnessState = "fresh"
	FreshnessStale       FreshnessState = "stale"
	FreshnessUnavailable FreshnessState = "unavailable"
)

// PathRef fences runtime path references by process instance, interface ID, and generation.
type PathRef struct {
	ProcessInstance domain.ProcessInstanceID   `json:"process_instance_id"`
	InterfaceID     domain.InterfaceID         `json:"interface_id"`
	Generation      domain.InterfaceGeneration `json:"generation"`
}

// RuntimeInterface is an immutable registry entry snapshot for one runtime interface slot.
type RuntimeInterface struct {
	ProcessInstance    domain.ProcessInstanceID          `json:"process_instance_id"`
	ID                 domain.InterfaceID                `json:"id"`
	Generation         domain.InterfaceGeneration        `json:"generation"`
	RuntimeKey         RuntimeIdentityKey                `json:"runtime_key"`
	Observation        Observation                       `json:"-"`
	Classification     ClassificationResult              `json:"classification"`
	Capabilities       CapabilitySummary                 `json:"capabilities"`
	State              domain.InterfaceAvailabilityState `json:"state"`
	PersistentHWID     string                            `json:"persistent_hw_id,omitempty"`
	HWMatchConfidence  IdentityConfidence                `json:"hw_match_confidence"`
	NetworkProfileID   domain.NetworkProfileID           `json:"network_profile_id,omitempty"`
	LastObservedAt     time.Time                         `json:"last_observed_at"`
	Freshness          FreshnessState                    `json:"freshness"`
	Uncertain          bool                              `json:"uncertain"`
	UncertaintyReasons []string                          `json:"uncertainty_reasons,omitempty"`
	RemovedAt          *time.Time                        `json:"removed_at,omitempty"`
}

// Clone returns a deeply independent copy of RuntimeInterface.
func (ri RuntimeInterface) Clone() RuntimeInterface {
	cp := ri
	cp.RuntimeKey = cloneRuntimeKey(ri.RuntimeKey)
	cp.Observation = cloneObservation(ri.Observation)
	cp.Classification = ri.Classification.Clone()
	cp.Capabilities = cloneCapabilities(ri.Capabilities)
	if ri.UncertaintyReasons != nil {
		cp.UncertaintyReasons = make([]string, len(ri.UncertaintyReasons))
		copy(cp.UncertaintyReasons, ri.UncertaintyReasons)
	}
	if ri.RemovedAt != nil {
		t := *ri.RemovedAt
		cp.RemovedAt = &t
	}
	return cp
}

// RedactedInterfaceEntry omits IPs, MACs, GUIDs, LUIDs, and raw descriptions for safe health output.
type RedactedInterfaceEntry struct {
	ID              domain.InterfaceID                `json:"id"`
	Generation      domain.InterfaceGeneration        `json:"generation"`
	Category        Category                          `json:"category"`
	Nature          DeviceNature                      `json:"nature"`
	State           domain.InterfaceAvailabilityState `json:"state"`
	Freshness       FreshnessState                    `json:"freshness"`
	HWConfidence    IdentityConfidence                `json:"hw_confidence"`
	Uncertain       bool                              `json:"uncertain"`
	BindingVerified bool                              `json:"binding_verified"`
}

// RegistryRedactedSummary is safe to emit in logs, health snapshots, and public CI.
type RegistryRedactedSummary struct {
	ProcessInstance     domain.ProcessInstanceID `json:"process_instance_id"`
	Version             uint64                   `json:"version"`
	DiscoveryStatus     DiscoveryStatus          `json:"discovery_status"`
	ConsecutiveFailures int                      `json:"consecutive_failures"`
	TotalActive         int                      `json:"total_active"`
	PhysicalCount       int                      `json:"physical_count"`
	LogicalCount        int                      `json:"logical_count"`
	StaleCount          int                      `json:"stale_count"`
	TombstoneCount      int                      `json:"tombstone_count"`
	DuplicateCount      int                      `json:"duplicate_count"`
	LastCompleteAt      time.Time                `json:"last_complete_at,omitempty"`
	ObservedAt          time.Time                `json:"observed_at,omitempty"`
	Interfaces          []RedactedInterfaceEntry `json:"interfaces,omitempty"`
}

// RegistrySnapshot is a versioned, deeply immutable point-in-time view of all runtime interfaces.
// Version increments ONLY on semantic changes; ObservationSeq increments on every accepted observation refresh.
type RegistrySnapshot struct {
	ProcessInstance     domain.ProcessInstanceID `json:"process_instance_id"`
	Version             uint64                   `json:"version"`
	ObservationSeq      uint64                   `json:"observation_seq"`
	ObservedAt          time.Time                `json:"observed_at,omitempty"`
	LastCompleteAt      time.Time                `json:"last_complete_at,omitempty"`
	DiscoveryStatus     DiscoveryStatus          `json:"discovery_status"`
	ConsecutiveFailures int                      `json:"consecutive_failures"`
	Interfaces          []RuntimeInterface       `json:"interfaces"`
	TombstoneCount      int                      `json:"tombstone_count"`
	DuplicateCount      int                      `json:"duplicate_count"`
}

// Clone returns a deeply independent copy of RegistrySnapshot.
func (s RegistrySnapshot) Clone() RegistrySnapshot {
	cp := s
	if s.Interfaces != nil {
		cp.Interfaces = make([]RuntimeInterface, len(s.Interfaces))
		for i, it := range s.Interfaces {
			cp.Interfaces[i] = it.Clone()
		}
	}
	return cp
}

// RedactedSummary builds a privacy-safe summary with zero private network or hardware IDs.
func (s RegistrySnapshot) RedactedSummary() RegistryRedactedSummary {
	out := RegistryRedactedSummary{
		ProcessInstance:     s.ProcessInstance,
		Version:             s.Version,
		DiscoveryStatus:     s.DiscoveryStatus,
		ConsecutiveFailures: s.ConsecutiveFailures,
		TombstoneCount:      s.TombstoneCount,
		DuplicateCount:      s.DuplicateCount,
		LastCompleteAt:      s.LastCompleteAt,
		ObservedAt:          s.ObservedAt,
	}
	for _, it := range s.Interfaces {
		if it.State == domain.IfaceStateRemoved {
			continue
		}
		out.TotalActive++
		if it.Classification.Nature == NaturePhysical {
			out.PhysicalCount++
		} else {
			out.LogicalCount++
		}
		if it.Freshness == FreshnessStale {
			out.StaleCount++
		}
		out.Interfaces = append(out.Interfaces, RedactedInterfaceEntry{
			ID:              it.ID,
			Generation:      it.Generation,
			Category:        it.Classification.Category,
			Nature:          it.Classification.Nature,
			State:           it.State,
			Freshness:       it.Freshness,
			HWConfidence:    it.HWMatchConfidence,
			Uncertain:       it.Uncertain,
			BindingVerified: it.Capabilities.BindingVerified,
		})
	}
	return out
}

// RegistryOptions configures bounded retention, freshness, and notification limits for Registry.
type RegistryOptions struct {
	ProcessInstance domain.ProcessInstanceID
	HostScope       string
	StaleAfter      time.Duration
	MaxTombstones   int
	TombstoneTTL    time.Duration
	MaxSubscribers  int
	SubscriberBuf   int
	Now             func() time.Time
}

const (
	defaultStaleAfter    = 15 * time.Second
	defaultMaxTombstones = 256
	defaultTombstoneTTL  = 30 * time.Minute
)

// Registry is the single authoritative owner of mutable runtime interface state (MOD-04).
// Concurrent readers receive lock-free deep-copied snapshots via atomic.Pointer.
// Registry.mu is never held across discovery, persistence, or blocking notification delivery.
type Registry struct {
	processID     domain.ProcessInstanceID
	hostScope     string
	staleAfter    time.Duration
	maxTombstones int
	tombstoneTTL  time.Duration
	now           func() time.Time
	hub           *eventHub

	mu                  sync.Mutex
	nextIfSeq           uint64
	version             uint64
	observationSeq      uint64
	discoveryStatus     DiscoveryStatus
	consecutiveFailures int
	lastObservedAt      time.Time
	lastCompleteAt      time.Time
	duplicateCount      int
	entries             map[domain.InterfaceID]*RuntimeInterface
	knownHW             []KnownHardwareRecord
	knownProfiles       []KnownProfileRecord

	snap atomic.Pointer[RegistrySnapshot]
}

// NewRegistry creates an empty, initialized Registry scoped to procID.
func NewRegistry(opts RegistryOptions) (*Registry, error) {
	if err := opts.ProcessInstance.Validate(); err != nil {
		return nil, err
	}
	if opts.StaleAfter <= 0 {
		opts.StaleAfter = defaultStaleAfter
	}
	if opts.MaxTombstones <= 0 {
		opts.MaxTombstones = defaultMaxTombstones
	}
	if opts.TombstoneTTL <= 0 {
		opts.TombstoneTTL = defaultTombstoneTTL
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	r := &Registry{
		processID:       opts.ProcessInstance,
		hostScope:       opts.HostScope,
		staleAfter:      opts.StaleAfter,
		maxTombstones:   opts.MaxTombstones,
		tombstoneTTL:    opts.TombstoneTTL,
		now:             opts.Now,
		hub:             newEventHub(opts.MaxSubscribers, opts.SubscriberBuf),
		discoveryStatus: DiscoveryInit,
		entries:         make(map[domain.InterfaceID]*RuntimeInterface),
	}
	r.publishSnapshotLocked(r.now().UTC())
	return r, nil
}

// ProcessInstance returns the owning process run identifier.
func (r *Registry) ProcessInstance() domain.ProcessInstanceID {
	return r.processID
}

// SetKnownHardware replaces the in-memory read-only hardware reference table used for matching.
func (r *Registry) SetKnownHardware(records []KnownHardwareRecord) {
	r.mu.Lock()
	r.knownHW = make([]KnownHardwareRecord, len(records))
	copy(r.knownHW, records)
	r.mu.Unlock()
}

// SetKnownProfiles replaces the in-memory read-only profile reference table used for hint matching.
func (r *Registry) SetKnownProfiles(records []KnownProfileRecord) {
	r.mu.Lock()
	r.knownProfiles = make([]KnownProfileRecord, len(records))
	copy(r.knownProfiles, records)
	r.mu.Unlock()
}

// Snapshot returns a deeply immutable copy of the latest published RegistrySnapshot.
func (r *Registry) Snapshot() RegistrySnapshot {
	return r.snap.Load().Clone()
}

// SnapshotAt returns a deep copy with Freshness evaluated honestly at now.
func (r *Registry) SnapshotAt(now time.Time) RegistrySnapshot {
	cp := r.snap.Load().Clone()
	for i := range cp.Interfaces {
		cp.Interfaces[i].Freshness = computeFreshness(cp.Interfaces[i], now, r.staleAfter)
	}
	return cp
}

// Lookup returns the current interface record if id exists and matches gen (not removed).
func (r *Registry) Lookup(id domain.InterfaceID, gen domain.InterfaceGeneration) (RuntimeInterface, error) {
	return r.ValidatePathRef(PathRef{
		ProcessInstance: r.processID,
		InterfaceID:     id,
		Generation:      gen,
	})
}

// ValidatePathRef fences future socket binding and scheduling calls against stale process
// instances, retired generations, or removed interfaces.
func (r *Registry) ValidatePathRef(ref PathRef) (RuntimeInterface, error) {
	if ref.ProcessInstance != r.processID {
		return RuntimeInterface{}, domain.NewError(domain.ErrStaleInterface, "STALE_PROCESS_INSTANCE", "path reference belongs to a different process instance", nil)
	}
	if err := ref.InterfaceID.Validate(); err != nil {
		return RuntimeInterface{}, err
	}
	if err := ref.Generation.Validate(); err != nil {
		return RuntimeInterface{}, err
	}
	snap := r.snap.Load()
	for _, it := range snap.Interfaces {
		if it.ID != ref.InterfaceID {
			continue
		}
		if it.State == domain.IfaceStateRemoved {
			return RuntimeInterface{}, domain.NewError(domain.ErrStaleInterface, "INTERFACE_REMOVED", "interface has been removed", nil)
		}
		if it.Generation != ref.Generation {
			return RuntimeInterface{}, domain.NewError(domain.ErrStaleInterface, "STALE_INTERFACE_GEN", fmt.Sprintf("generation mismatch: ref=%d current=%d", ref.Generation, it.Generation), nil)
		}
		return it.Clone(), nil
	}
	return RuntimeInterface{}, domain.NewError(domain.ErrStaleInterface, "INTERFACE_NOT_FOUND", "interface not present in registry", nil)
}

// ValidateStrictPathRef verifies structural validity, current runtime identity, operational
// availability, non-uncertainty, and freshness at now (REG-01). It does NOT prove destination
// reachability or physical packet egress.
func (r *Registry) ValidateStrictPathRef(ref PathRef, now time.Time) (RuntimeInterface, error) {
	ri, err := r.ValidatePathRef(ref)
	if err != nil {
		return RuntimeInterface{}, err
	}
	if now.IsZero() {
		now = r.now().UTC()
	}
	if ri.Uncertain {
		return RuntimeInterface{}, domain.NewError(domain.ErrStaleInterface, "INTERFACE_UNCERTAIN", "interface identity or classification is uncertain", nil)
	}
	if ri.State != domain.IfaceStateEligible {
		return RuntimeInterface{}, domain.NewError(domain.ErrNoEligiblePath, "INTERFACE_NOT_ELIGIBLE", fmt.Sprintf("interface state is %s", ri.State), nil)
	}
	if f := computeFreshness(ri, now, r.staleAfter); f != FreshnessFresh {
		return RuntimeInterface{}, domain.NewError(domain.ErrStaleInterface, "INTERFACE_STALE", fmt.Sprintf("interface observation is %s", f), nil)
	}
	return ri, nil
}

// ApplyPersistenceResult attaches a persisted hardware ID ONLY if the runtime interface is
// still active at the exact generation for which persistence was requested.
// Stale async persistence results are explicitly rejected (returns false).
func (r *Registry) ApplyPersistenceResult(id domain.InterfaceID, gen domain.InterfaceGeneration, hwID string, conf IdentityConfidence) bool {
	r.mu.Lock()
	entry, ok := r.entries[id]
	if !ok || entry.State == domain.IfaceStateRemoved || entry.Generation != gen {
		r.mu.Unlock()
		return false
	}
	if entry.PersistentHWID == hwID && entry.HWMatchConfidence == conf {
		r.mu.Unlock()
		return true
	}
	entry.PersistentHWID = hwID
	entry.HWMatchConfidence = conf
	r.version++
	ev := RegistryEvent{
		Kind:            EventUpdated,
		SnapshotVersion: r.version,
		InterfaceID:     id,
		Generation:      gen,
		OccurredAt:      r.now().UTC(),
		Summary:         "hardware identity persistence confirmed",
	}
	r.publishSnapshotLocked(r.lastObservedAt)
	r.mu.Unlock()

	r.hub.publish([]RegistryEvent{ev})
	return true
}

// Subscribe creates a bounded, non-blocking event subscription.
func (r *Registry) Subscribe() (*Subscription, error) {
	return r.hub.subscribe()
}

// Watch returns a coalesced buf=1 wake channel matching MOD-04.
func (r *Registry) Watch() <-chan struct{} {
	return r.hub.watch()
}

// Close closes notification channels cleanly on shutdown.
func (r *Registry) Close() {
	r.hub.closeAll()
}

func (r *Registry) publishSnapshotLocked(now time.Time) {
	list := make([]RuntimeInterface, 0, len(r.entries))
	tombstones := 0
	for _, e := range r.entries {
		if e.State == domain.IfaceStateRemoved {
			tombstones++
		}
		cp := e.Clone()
		cp.Freshness = computeFreshness(cp, now, r.staleAfter)
		list = append(list, cp)
	}
	// Deterministic ordering by InterfaceID.
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if list[j].ID < list[i].ID {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	r.snap.Store(&RegistrySnapshot{
		ProcessInstance:     r.processID,
		Version:             r.version,
		ObservationSeq:      r.observationSeq,
		ObservedAt:          r.lastObservedAt,
		LastCompleteAt:      r.lastCompleteAt,
		DiscoveryStatus:     r.discoveryStatus,
		ConsecutiveFailures: r.consecutiveFailures,
		Interfaces:          list,
		TombstoneCount:      tombstones,
		DuplicateCount:      r.duplicateCount,
	})
}

func (r *Registry) pruneTombstonesLocked(now time.Time) {
	var removedIDs []domain.InterfaceID
	for id, e := range r.entries {
		if e.State == domain.IfaceStateRemoved && e.RemovedAt != nil && now.Sub(*e.RemovedAt) > r.tombstoneTTL {
			removedIDs = append(removedIDs, id)
		}
	}
	for _, id := range removedIDs {
		delete(r.entries, id)
	}
	// Enforce hard cap by evicting oldest removed tombstones.
	for {
		var oldestID domain.InterfaceID
		var oldestTime time.Time
		count := 0
		for id, e := range r.entries {
			if e.State != domain.IfaceStateRemoved {
				continue
			}
			count++
			t := time.Time{}
			if e.RemovedAt != nil {
				t = *e.RemovedAt
			}
			if oldestID == "" || t.Before(oldestTime) {
				oldestID = id
				oldestTime = t
			}
		}
		if count <= r.maxTombstones || oldestID == "" {
			break
		}
		delete(r.entries, oldestID)
	}
}

func computeFreshness(ri RuntimeInterface, now time.Time, staleAfter time.Duration) FreshnessState {
	if ri.LastObservedAt.IsZero() {
		return FreshnessUnavailable
	}
	if ri.State == domain.IfaceStateRemoved {
		return FreshnessUnavailable
	}
	if !now.IsZero() && now.Sub(ri.LastObservedAt) > staleAfter {
		return FreshnessStale
	}
	return FreshnessFresh
}

func cloneRuntimeKey(k RuntimeIdentityKey) RuntimeIdentityKey {
	cp := k
	if k.LUID != nil {
		v := *k.LUID
		cp.LUID = &v
	}
	return cp
}

func cloneCapabilities(c CapabilitySummary) CapabilitySummary {
	cp := c
	if c.Carrier != nil {
		v := *c.Carrier
		cp.Carrier = &v
	}
	if c.EffectiveMTU != nil {
		v := *c.EffectiveMTU
		cp.EffectiveMTU = &v
	}
	if c.ReportedTxLinkBps != nil {
		v := *c.ReportedTxLinkBps
		cp.ReportedTxLinkBps = &v
	}
	if c.ReportedRxLinkBps != nil {
		v := *c.ReportedRxLinkBps
		cp.ReportedRxLinkBps = &v
	}
	if c.HasGateway != nil {
		v := *c.HasGateway
		cp.HasGateway = &v
	}
	return cp
}

func cloneObservation(obs Observation) Observation {
	cp := obs
	if obs.LUID != nil {
		v := *obs.LUID
		cp.LUID = &v
	}
	if obs.Carrier != nil {
		v := *obs.Carrier
		cp.Carrier = &v
	}
	if obs.EffectiveMTU != nil {
		v := *obs.EffectiveMTU
		cp.EffectiveMTU = &v
	}
	if obs.TxLinkSpeedBps != nil {
		v := *obs.TxLinkSpeedBps
		cp.TxLinkSpeedBps = &v
	}
	if obs.RxLinkSpeedBps != nil {
		v := *obs.RxLinkSpeedBps
		cp.RxLinkSpeedBps = &v
	}
	if obs.HasGateway != nil {
		v := *obs.HasGateway
		cp.HasGateway = &v
	}
	if obs.MAC != nil {
		v := *obs.MAC
		cp.MAC = &v
	}
	if obs.PermanentMAC != nil {
		v := *obs.PermanentMAC
		cp.PermanentMAC = &v
	}
	if obs.HardwareFlag != nil {
		v := *obs.HardwareFlag
		cp.HardwareFlag = &v
	}
	if obs.FilterFlag != nil {
		v := *obs.FilterFlag
		cp.FilterFlag = &v
	}
	if obs.ConnectorPresent != nil {
		v := *obs.ConnectorPresent
		cp.ConnectorPresent = &v
	}
	if obs.PhysicalMediumType != nil {
		v := *obs.PhysicalMediumType
		cp.PhysicalMediumType = &v
	}
	if obs.Addresses != nil {
		cp.Addresses = make([]AddressInfo, len(obs.Addresses))
		copy(cp.Addresses, obs.Addresses)
	}
	if obs.Notes != nil {
		cp.Notes = make([]string, len(obs.Notes))
		copy(cp.Notes, obs.Notes)
	}
	return cp
}
