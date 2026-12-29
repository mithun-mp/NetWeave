package netintel

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"netweave.local/netweave/internal/domain"
)

// DiscoveryBatch is the OS-neutral input handed to Registry.Reconcile.
type DiscoveryBatch struct {
	Platform   string
	ObservedAt time.Time
	Status     DiscoveryStatus
	Interfaces []Observation
	Warnings   []string
	Err        error
}

// PersistAction describes a meaningful, authorized hardware persistence update triggered by reconciliation.
type PersistAction string

const (
	PersistUpsert PersistAction = "upsert"
	PersistRetire PersistAction = "retire"
)

// PersistCandidate conveys a meaningful change to be persisted outside Registry.mu.
type PersistCandidate struct {
	Action      PersistAction
	InterfaceID domain.InterfaceID
	Generation  domain.InterfaceGeneration
	HWID        string
	HostKey     string
	MACHint     *string
	BusHint     *string
	Category    Category
	IsUncertain bool
	Confidence  IdentityConfidence
	ObservedAt  time.Time
}

// ReconcileOutcome summarizes the result of one deterministic reconciliation cycle.
type ReconcileOutcome struct {
	SnapshotVersion   uint64
	Events            []RegistryEvent
	PersistCandidates []PersistCandidate
	RemovedAllowed    bool
	DuplicateCount    int
}

// Reconcile atomically reconciles batch against current runtime state.
// Incomplete, partial, canceled, or failed discovery batches NEVER trigger interface removal.
// Registry.mu is released before delivering notifications to subscribers.
func (r *Registry) Reconcile(batch DiscoveryBatch) (ReconcileOutcome, error) {
	now := batch.ObservedAt.UTC()
	if now.IsZero() {
		now = r.now().UTC()
	}

	r.mu.Lock()
	var events []RegistryEvent
	var persists []PersistCandidate

	// REG-03: Ignore superseded out-of-order observations so older batches never overwrite newer state.
	if !batch.ObservedAt.IsZero() && !r.lastObservedAt.IsZero() && batch.ObservedAt.UTC().Before(r.lastObservedAt) {
		ver := r.version
		r.mu.Unlock()
		return ReconcileOutcome{SnapshotVersion: ver, RemovedAllowed: false}, nil
	}

	// Step 1: Handle failed, canceled, or incomplete discovery conservatively (NO mass removal).
	if batch.Err != nil || batch.Status == DiscoveryFailed || batch.Status == DiscoveryCanceled || batch.Status == DiscoveryIncomplete {
		prevStatus := r.discoveryStatus
		r.consecutiveFailures++
		if batch.Err != nil && batch.Status == "" {
			r.discoveryStatus = DiscoveryFailed
		} else {
			r.discoveryStatus = batch.Status
		}
		if prevStatus == DiscoveryComplete || prevStatus == DiscoveryInit || prevStatus == DiscoveryPartial {
			r.version++
			events = append(events, RegistryEvent{
				Kind:            EventDiscoveryDegraded,
				SnapshotVersion: r.version,
				OccurredAt:      now,
				Summary:         "discovery " + string(r.discoveryStatus),
			})
		}
		r.publishSnapshotLocked(now)
		ver := r.version
		r.mu.Unlock()
		r.hub.publish(events)
		return ReconcileOutcome{SnapshotVersion: ver, Events: events, RemovedAllowed: false}, nil
	}

	status := batch.Status
	if status == "" {
		status = DiscoveryComplete
	}
	wasDegraded := r.discoveryStatus == DiscoveryFailed || r.discoveryStatus == DiscoveryCanceled || r.discoveryStatus == DiscoveryIncomplete
	r.consecutiveFailures = 0
	r.discoveryStatus = status
	r.observationSeq++
	r.lastObservedAt = now
	allowRemoval := status == DiscoveryComplete
	if allowRemoval {
		r.lastCompleteAt = now
	}

	// Step 2: Detect duplicate native identities and mark conflicting indices uncertain.
	dups := DetectDuplicateObservations(batch.Interfaces)
	r.duplicateCount = len(dups)
	conflictIdx := make(map[int]bool)
	for _, d := range dups {
		if d.ConflictingAttributes {
			for _, idx := range d.Indices {
				conflictIdx[idx] = true
			}
			// Never retire existing records when duplicate attribute conflicts make identity ambiguous.
			allowRemoval = false
		}
	}

	// Step 3: Sort observation indices deterministically so input order never alters outcomes.
	type preparedObs struct {
		origIdx int
		obs     Observation
		key     RuntimeIdentityKey
		cls     ClassificationResult
		caps    CapabilitySummary
		sortKey string
	}
	prepared := make([]preparedObs, len(batch.Interfaces))
	for i, raw := range batch.Interfaces {
		obs := cloneObservation(raw)
		if obs.Platform == "" {
			obs.Platform = batch.Platform
		}
		if conflictIdx[i] {
			obs.Uncertain = true
			obs.Notes = append(obs.Notes, "conflicting_duplicate_observation")
		}
		cls := Classify(obs)
		caps := EvaluateCapabilities(obs, cls)
		key := BuildRuntimeIdentityKey(r.processID, obs)
		prepared[i] = preparedObs{
			origIdx: i,
			obs:     obs,
			key:     key,
			cls:     cls,
			caps:    caps,
			sortKey: canonicalObsSortKey(key, obs),
		}
	}
	for i := 0; i < len(prepared); i++ {
		for j := i + 1; j < len(prepared); j++ {
			if prepared[j].sortKey < prepared[i].sortKey {
				prepared[i], prepared[j] = prepared[j], prepared[i]
			}
		}
	}

	matchedIDs := make(map[domain.InterfaceID]bool, len(prepared))
	semanticallyChanged := false
	if wasDegraded {
		semanticallyChanged = true
		events = append(events, RegistryEvent{
			Kind:       EventDiscoveryRecovered,
			OccurredAt: now,
			Summary:    "discovery recovered to " + string(status),
		})
	}

	// Step 4: Match each observation conservatively against existing active/tombstoned entries.
	for _, p := range prepared {
		if conflictIdx[p.origIdx] {
			// Skip merging conflicting duplicate rows; leave existing entries untouched.
			continue
		}
		existing, replaced := r.matchExistingEntryLocked(p.key, p.obs, matchedIDs)
		if replaced != nil && replaced.State != domain.IfaceStateRemoved && !matchedIDs[replaced.ID] {
			// Active hardware/index reuse detected: retire the old runtime entry so stale path refs fail!
			matchedIDs[replaced.ID] = true
			if r.retireEntryLocked(replaced, now, &events, &persists) {
				semanticallyChanged = true
			}
		}

		hwMatch := MatchHardware(r.hostScope, p.obs, r.knownHW)
		var profID domain.NetworkProfileID
		if pm := ProposeProfileMatch(p.obs, r.knownProfiles); pm.Status == MatchMatched {
			profID = domain.NetworkProfileID(pm.ProposedProfile)
		}
		targetState := deriveAvailabilityState(p.cls, p.caps, p.obs)

		if existing == nil {
			// New interface discovered.
			id, err := r.newInterfaceIDLocked()
			if err != nil {
				r.mu.Unlock()
				return ReconcileOutcome{}, err
			}
			entry := &RuntimeInterface{
				ProcessInstance:    r.processID,
				ID:                 id,
				Generation:         1,
				RuntimeKey:         cloneRuntimeKey(p.key),
				Observation:        cloneObservation(p.obs),
				Classification:     p.cls.Clone(),
				Capabilities:       cloneCapabilities(p.caps),
				State:              targetState,
				PersistentHWID:     hwMatch.MatchedHWID,
				HWMatchConfidence:  hwMatch.Confidence,
				NetworkProfileID:   profID,
				LastObservedAt:     now,
				Freshness:          FreshnessFresh,
				Uncertain:          p.cls.Uncertain || hwMatch.Status == MatchConflict || hwMatch.Status == MatchAmbiguous,
				UncertaintyReasons: buildUncertaintyReasons(p.cls, hwMatch),
			}
			r.entries[id] = entry
			matchedIDs[id] = true
			semanticallyChanged = true
			events = append(events, RegistryEvent{
				Kind:        EventDiscovered,
				InterfaceID: id,
				Generation:  1,
				OccurredAt:  now,
				Summary:     string(p.cls.Category),
			})
			if cand, ok := buildPersistCandidate(entry, hwMatch, r.hostScope, now); ok {
				persists = append(persists, cand)
			}
			continue
		}

		matchedIDs[existing.ID] = true
		wasRemoved := existing.State == domain.IfaceStateRemoved
		bumpGen, changed, reason := classifyDelta(existing, p.obs, p.cls, p.caps, targetState, hwMatch, profID)

		if wasRemoved {
			// Reappearance MUST bump generation and never restore prior binding verification!
			nextGen, err := existing.Generation.Next()
			if err != nil {
				r.mu.Unlock()
				return ReconcileOutcome{}, err
			}
			existing.Generation = nextGen
			existing.RemovedAt = nil
			existing.State = targetState
			existing.RuntimeKey = cloneRuntimeKey(p.key)
			existing.Observation = cloneObservation(p.obs)
			existing.Classification = p.cls.Clone()
			existing.Capabilities = cloneCapabilities(p.caps)
			existing.Capabilities.BindingVerified = false
			existing.PersistentHWID = hwMatch.MatchedHWID
			existing.HWMatchConfidence = hwMatch.Confidence
			existing.NetworkProfileID = profID
			existing.LastObservedAt = now
			existing.Freshness = FreshnessFresh
			existing.Uncertain = p.cls.Uncertain || hwMatch.Status == MatchConflict || hwMatch.Status == MatchAmbiguous
			existing.UncertaintyReasons = buildUncertaintyReasons(p.cls, hwMatch)
			semanticallyChanged = true
			events = append(events, RegistryEvent{
				Kind:        EventReappeared,
				InterfaceID: existing.ID,
				Generation:  nextGen,
				OccurredAt:  now,
				Summary:     "reappeared as " + string(p.cls.Category),
			})
			if cand, ok := buildPersistCandidate(existing, hwMatch, r.hostScope, now); ok {
				persists = append(persists, cand)
			}
			continue
		}

		// Always refresh observation timestamp internally without bumping semantic version.
		existing.LastObservedAt = now
		if !changed {
			continue
		}

		if bumpGen {
			nextGen, err := existing.Generation.Next()
			if err != nil {
				r.mu.Unlock()
				return ReconcileOutcome{}, err
			}
			existing.Generation = nextGen
			events = append(events, RegistryEvent{
				Kind:        EventGenerationChanged,
				InterfaceID: existing.ID,
				Generation:  nextGen,
				OccurredAt:  now,
				Summary:     reason,
			})
		} else {
			events = append(events, RegistryEvent{
				Kind:        EventUpdated,
				InterfaceID: existing.ID,
				Generation:  existing.Generation,
				OccurredAt:  now,
				Summary:     reason,
			})
		}

		prevHW := existing.PersistentHWID
		existing.RuntimeKey = cloneRuntimeKey(p.key)
		existing.Observation = cloneObservation(p.obs)
		existing.Classification = p.cls.Clone()
		existing.Capabilities = cloneCapabilities(p.caps)
		existing.Capabilities.BindingVerified = false
		existing.State = targetState
		existing.PersistentHWID = hwMatch.MatchedHWID
		existing.HWMatchConfidence = hwMatch.Confidence
		existing.NetworkProfileID = profID
		existing.Freshness = FreshnessFresh
		existing.Uncertain = p.cls.Uncertain || hwMatch.Status == MatchConflict || hwMatch.Status == MatchAmbiguous
		existing.UncertaintyReasons = buildUncertaintyReasons(p.cls, hwMatch)
		semanticallyChanged = true

		if bumpGen || existing.PersistentHWID != prevHW {
			if cand, ok := buildPersistCandidate(existing, hwMatch, r.hostScope, now); ok {
				persists = append(persists, cand)
			}
		}
	}

	// Step 5: Retire missing entries ONLY when authoritative complete discovery confirmed removal.
	if allowRemoval {
		for _, entry := range r.entries {
			if entry.State == domain.IfaceStateRemoved || matchedIDs[entry.ID] {
				continue
			}
			if r.retireEntryLocked(entry, now, &events, &persists) {
				semanticallyChanged = true
			}
		}
	}

	r.pruneTombstonesLocked(now)

	if semanticallyChanged {
		r.version++
		for i := range events {
			events[i].SnapshotVersion = r.version
		}
		r.publishSnapshotLocked(now)
	} else {
		// Refresh freshness in published snapshot without incrementing semantic Version.
		r.publishSnapshotLocked(now)
	}
	ver := r.version
	r.mu.Unlock()

	r.hub.publish(events)
	return ReconcileOutcome{
		SnapshotVersion:   ver,
		Events:            events,
		PersistCandidates: persists,
		RemovedAllowed:    allowRemoval,
		DuplicateCount:    len(dups),
	}, nil
}

func (r *Registry) retireEntryLocked(entry *RuntimeInterface, now time.Time, events *[]RegistryEvent, persists *[]PersistCandidate) bool {
	nextGen, err := entry.Generation.Next()
	if err != nil {
		return false
	}
	ts := now
	entry.Generation = nextGen
	entry.State = domain.IfaceStateRemoved
	entry.Capabilities.BindingVerified = false
	entry.RemovedAt = &ts
	entry.Freshness = FreshnessUnavailable
	*events = append(*events, RegistryEvent{
		Kind:        EventRemoved,
		InterfaceID: entry.ID,
		Generation:  nextGen,
		OccurredAt:  now,
		Summary:     "interface removed from complete enumeration",
	})
	// REG-02: Soft-retire only when no other active runtime entry shares this persistent HWID.
	if entry.PersistentHWID != "" && !r.hasOtherActiveHWIDLocked(entry.ID, entry.PersistentHWID) {
		*persists = append(*persists, PersistCandidate{
			Action:      PersistRetire,
			InterfaceID: entry.ID,
			Generation:  nextGen,
			HWID:        entry.PersistentHWID,
			ObservedAt:  now,
		})
	}
	return true
}

func (r *Registry) hasOtherActiveHWIDLocked(excludeID domain.InterfaceID, hwID string) bool {
	for id, other := range r.entries {
		if id == excludeID || other.State == domain.IfaceStateRemoved {
			continue
		}
		if other.PersistentHWID == hwID {
			return true
		}
	}
	return false
}

func (r *Registry) matchExistingEntryLocked(key RuntimeIdentityKey, obs Observation, alreadyMatched map[domain.InterfaceID]bool) (matched *RuntimeInterface, replaced *RuntimeInterface) {
	// Collect sorted candidate IDs for deterministic selection.
	ids := make([]domain.InterfaceID, 0, len(r.entries))
	for id := range r.entries {
		if !alreadyMatched[id] {
			ids = append(ids, id)
		}
	}
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}

	// Pass 1: Match by LUID (Windows).
	if key.LUID != nil && *key.LUID != 0 {
		for _, id := range ids {
			e := r.entries[id]
			if e.RuntimeKey.LUID != nil && *e.RuntimeKey.LUID == *key.LUID {
				if identityConflicts(e.Observation, obs) {
					return nil, e
				}
				return e, nil
			}
		}
	}

	// Pass 2: Match by valid InterfaceGUID.
	if key.InterfaceGUID != "" {
		for _, id := range ids {
			e := r.entries[id]
			if e.RuntimeKey.InterfaceGUID != "" && e.RuntimeKey.InterfaceGUID == key.InterfaceGUID {
				if identityConflicts(e.Observation, obs) {
					return nil, e
				}
				return e, nil
			}
		}
	}

	// Pass 3: Match by IfIndex (Linux/fallback), detecting index reuse by different hardware!
	if key.IfIndex != 0 {
		for _, id := range ids {
			e := r.entries[id]
			if e.RuntimeKey.IfIndex == key.IfIndex {
				if identityConflicts(e.Observation, obs) {
					return nil, e
				}
				return e, nil
			}
		}
	}
	return nil, nil
}

// identityConflicts detects when a reused OS index/LUID/GUID now carries demonstrably different hardware.
func identityConflicts(prev, cur Observation) bool {
	// Different globally-unique permanent MACs prove hardware replacement/index reuse!
	if prev.PermanentMAC != nil && cur.PermanentMAC != nil {
		p := normalizeGloballyUniqueMAC(*prev.PermanentMAC)
		c := normalizeGloballyUniqueMAC(*cur.PermanentMAC)
		if p != "" && c != "" && p != c {
			return true
		}
	}
	// Different valid InterfaceGUIDs on the same index/LUID prove replacement.
	pg := normalizeValidGUID(prev.InterfaceGUID)
	cg := normalizeValidGUID(cur.InterfaceGUID)
	if pg != "" && cg != "" && pg != cg {
		return true
	}
	// Different native link types on the same ifIndex indicate reuse.
	if prev.NativeType != 0 && cur.NativeType != 0 && prev.NativeType != cur.NativeType {
		return true
	}
	return false
}

func classifyDelta(
	existing *RuntimeInterface,
	obs Observation,
	cls ClassificationResult,
	caps CapabilitySummary,
	targetState domain.InterfaceAvailabilityState,
	hwMatch HardwareMatchResult,
	profID domain.NetworkProfileID,
) (bumpGen, changed bool, reason string) {
	// Changes that invalidate runtime path references (always bump generation):
	if existing.State != targetState {
		return true, true, fmt.Sprintf("state:%s->%s", existing.State, targetState)
	}
	if existing.Observation.AdminState != obs.AdminState {
		return true, true, "admin_state_changed"
	}
	if existing.Observation.OperState != obs.OperState {
		return true, true, "oper_state_changed"
	}
	if existing.Observation.IPv4IfIndex != obs.IPv4IfIndex || existing.Observation.IPv6IfIndex != obs.IPv6IfIndex {
		return true, true, "family_ifindex_changed"
	}
	if !equalAddresses(existing.Observation.Addresses, obs.Addresses) {
		return true, true, "address_changed"
	}
	if existing.NetworkProfileID != profID || normalizeValidGUID(existing.Observation.NetworkGUID) != normalizeValidGUID(obs.NetworkGUID) {
		return true, true, "network_attachment_changed"
	}
	if existing.Capabilities.BindingPotential != caps.BindingPotential ||
		existing.Capabilities.SupportsIPv4MTU != caps.SupportsIPv4MTU ||
		existing.Capabilities.SupportsIPv6MTU != caps.SupportsIPv6MTU ||
		!equalBoolPtr(existing.Capabilities.HasGateway, caps.HasGateway) {
		return true, true, "capability_changed"
	}
	if existing.Classification.Category != cls.Category || existing.Classification.Uncertain != cls.Uncertain {
		return true, true, "classification_changed"
	}
	if existing.PersistentHWID != hwMatch.MatchedHWID || existing.HWMatchConfidence != hwMatch.Confidence {
		return true, true, "hardware_match_changed"
	}
	// Harmless metadata updates (do NOT bump generation!):
	if existing.Observation.FriendlyName != obs.FriendlyName || existing.Observation.Name != obs.Name {
		return false, true, "display_name_updated"
	}
	if existing.Observation.Description != obs.Description {
		return false, true, "description_updated"
	}
	return false, false, ""
}

func deriveAvailabilityState(cls ClassificationResult, caps CapabilitySummary, obs Observation) domain.InterfaceAvailabilityState {
	if obs.OperState == domain.OperStateDown && obs.AdminState == domain.OperStateUp {
		return domain.IfaceStateDisconnected
	}
	if caps.PreliminaryOperational {
		return domain.IfaceStateEligible
	}
	if cls.Category == CategoryUnknown || cls.Nature != NaturePhysical || cls.Uncertain {
		return domain.IfaceStateIneligible
	}
	if obs.AdminState == domain.OperStateDown {
		return domain.IfaceStateIneligible
	}
	return domain.IfaceStateDisconnected
}

func buildUncertaintyReasons(cls ClassificationResult, hw HardwareMatchResult) []string {
	var out []string
	if cls.Uncertain {
		out = append(out, cls.Reasons...)
	}
	if hw.Status == MatchConflict || hw.Status == MatchAmbiguous {
		out = append(out, hw.EvidenceBasis...)
	}
	return out
}

func buildPersistCandidate(entry *RuntimeInterface, hw HardwareMatchResult, hostScope string, now time.Time) (PersistCandidate, bool) {
	if strings.TrimSpace(hostScope) == "" {
		return PersistCandidate{}, false
	}
	// Conservative rule: NEVER fabricate persistent hardware IDs for virtual/loopback/unknown
	// or conflicting/ambiguous records, or without a valid globally-unique MAC or valid GUID!
	if entry.Classification.Nature != NaturePhysical || hw.Status == MatchConflict || hw.Status == MatchAmbiguous {
		return PersistCandidate{}, false
	}
	var hostKey string
	var macHint *string
	if entry.Observation.PermanentMAC != nil {
		if pm := normalizeGloballyUniqueMAC(*entry.Observation.PermanentMAC); pm != "" && entry.Observation.BusHint != "" {
			hostKey = hostScope + "|pmac:" + pm + "|bus:" + strings.ToLower(strings.TrimSpace(entry.Observation.BusHint))
			macHint = &pm
		}
	}
	if hostKey == "" {
		if g := normalizeValidGUID(entry.Observation.InterfaceGUID); g != "" {
			hostKey = hostScope + "|iguid:" + g
		}
	}
	if hostKey == "" {
		return PersistCandidate{}, false
	}
	hwID := hw.MatchedHWID
	if hwID == "" {
		hwID = "hw_" + sanitizeIDToken(hostKey)
	}
	var busHint *string
	if b := strings.ToLower(strings.TrimSpace(entry.Observation.BusHint)); b != "" {
		busHint = &b
	}
	return PersistCandidate{
		Action:      PersistUpsert,
		InterfaceID: entry.ID,
		Generation:  entry.Generation,
		HWID:        hwID,
		HostKey:     hostKey,
		MACHint:     macHint,
		BusHint:     busHint,
		Category:    entry.Classification.Category,
		IsUncertain: entry.Uncertain,
		Confidence:  hw.Confidence,
		ObservedAt:  now,
	}, true
}

func sanitizeIDToken(s string) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < 96; i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func (r *Registry) newInterfaceIDLocked() (domain.InterfaceID, error) {
	r.nextIfSeq++
	id := domain.InterfaceID(fmt.Sprintf("if_%d", r.nextIfSeq))
	if err := id.Validate(); err != nil {
		return "", err
	}
	return id, nil
}

func canonicalObsSortKey(key RuntimeIdentityKey, obs Observation) string {
	var luid uint64
	if key.LUID != nil {
		luid = *key.LUID
	}
	return fmt.Sprintf("%020d|%s|%s|%010d|%010d|%010d|%s",
		luid, key.InterfaceGUID, key.AdapterGUID, key.IfIndex, key.IPv4IfIndex, key.IPv6IfIndex, obs.Name)
}

func equalAddresses(a, b []AddressInfo) bool {
	if len(a) != len(b) {
		return false
	}
	sa := make([]string, len(a))
	sb := make([]string, len(b))
	for i := range a {
		sa[i] = fmt.Sprintf("%s|%s|%d|%s", a[i].Family, a[i].IP, a[i].PrefixLen, a[i].Scope)
		sb[i] = fmt.Sprintf("%s|%s|%d|%s", b[i].Family, b[i].IP, b[i].PrefixLen, b[i].Scope)
	}
	sortStrings(sa)
	sortStrings(sb)
	return slices.Equal(sa, sb)
}

func equalBoolPtr(a, b *bool) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
