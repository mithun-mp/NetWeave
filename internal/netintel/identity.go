package netintel

import (
	"fmt"
	"net"
	"strings"

	"netweave.local/netweave/internal/domain"
)

// MatchStatus represents the conservative outcome of hardware or network-profile matching.
type MatchStatus string

const (
	MatchMatched   MatchStatus = "matched"
	MatchUnmatched MatchStatus = "unmatched"
	MatchAmbiguous MatchStatus = "ambiguous"
	MatchConflict  MatchStatus = "conflict"
)

// IdentityConfidence describes the actual strength of persistent hardware evidence (IDN-01).
// Neither InterfaceGUID nor PermanentMAC+Bus guarantees universal immutability across driver
// reinstalls, VM cloning, or firmware MAC spoofing.
type IdentityConfidence string

const (
	IdentityNone        IdentityConfidence = "none"
	IdentityGUIDHint    IdentityConfidence = "guid-hint"
	IdentityPermMACBus  IdentityConfidence = "permanent-mac-and-bus"
	IdentityConflicting IdentityConfidence = "conflicting"
	IdentityAmbiguous   IdentityConfidence = "ambiguous"
)

// RuntimeIdentityKey keeps ephemeral OS runtime identifiers distinct from persistent hardware IDs
// and InterfaceGeneration (IDN-02).
//   - ProcessInstance: fresh per OS process run (never restored from SQLite).
//   - OS / IfIndex: native OS index (Linux may reuse ifIndex; Windows may change across reboots).
//   - IPv4IfIndex / IPv6IfIndex: stored separately because Windows can diverge by address family.
//   - LUID / InterfaceGUID / AdapterGUID: ephemeral or driver-scoped OS identifiers.
//   - Mutable friendly names, current MAC addresses, and IP addresses are excluded as keys.
type RuntimeIdentityKey struct {
	ProcessInstance domain.ProcessInstanceID `json:"process_instance_id"`
	OS              string                   `json:"os"`
	IfIndex         uint32                   `json:"if_index"`
	IPv4IfIndex     uint32                   `json:"ipv4_if_index,omitempty"`
	IPv6IfIndex     uint32                   `json:"ipv6_if_index,omitempty"`
	LUID            *uint64                  `json:"luid,omitempty"`
	InterfaceGUID   string                   `json:"interface_guid,omitempty"`
	AdapterGUID     string                   `json:"adapter_guid,omitempty"`
}

// BuildRuntimeIdentityKey extracts ephemeral runtime identity metadata without fabricating persistence.
func BuildRuntimeIdentityKey(procID domain.ProcessInstanceID, obs Observation) RuntimeIdentityKey {
	var luid *uint64
	if obs.LUID != nil {
		v := *obs.LUID
		luid = &v
	}
	return RuntimeIdentityKey{
		ProcessInstance: procID,
		OS:              obs.Platform,
		IfIndex:         obs.IfIndex,
		IPv4IfIndex:     obs.IPv4IfIndex,
		IPv6IfIndex:     obs.IPv6IfIndex,
		LUID:            luid,
		InterfaceGUID:   normalizeValidGUID(obs.InterfaceGUID),
		AdapterGUID:     normalizeValidGUID(obs.AdapterGUID),
	}
}

// KnownHardwareRecord is a read-only projection of store.HardwareRecord (avoids store import).
type KnownHardwareRecord struct {
	HWID          string
	HostScope     string
	InterfaceGUID string
	AdapterGUID   string
	PermanentMAC  string
	BusHint       string
	AdapterClass  string
}

// HardwareMatchResult conveys deterministic conservative matching without silent merges.
type HardwareMatchResult struct {
	Status               MatchStatus        `json:"status"`
	Confidence           IdentityConfidence `json:"confidence"`
	MatchedHWID          string             `json:"matched_hw_id,omitempty"`
	CandidateIDs         []string           `json:"candidate_ids,omitempty"`
	AllowHWPolicyInherit bool               `json:"allow_hw_policy_inherit"`
	EvidenceBasis        []string           `json:"evidence_basis"`
}

// MatchHardware performs conservative host-scoped hardware identity matching (IDN-01).
// Rules:
//   - Always host-scoped.
//   - Invalid or all-zero GUIDs cannot establish identity.
//   - Locally administered, multicast, all-zero, broadcast, or malformed MACs cannot match.
//   - Never match solely by current (potentially randomized) MAC, friendly name, or ifIndex.
//   - Conflicting or ambiguous signals never silently merge or auto-inherit hardware-specific policies.
func MatchHardware(hostScope string, obs Observation, known []KnownHardwareRecord) HardwareMatchResult {
	if strings.TrimSpace(hostScope) == "" || len(known) == 0 {
		return HardwareMatchResult{Status: MatchUnmatched, Confidence: IdentityNone, EvidenceBasis: []string{"no_host_scope_or_records"}}
	}

	guidMatches := make(map[string]struct{})
	permMatches := make(map[string]struct{})

	obsIfGUID := normalizeValidGUID(obs.InterfaceGUID)
	obsAdGUID := normalizeValidGUID(obs.AdapterGUID)
	obsPermMAC := ""
	if obs.PermanentMAC != nil {
		obsPermMAC = normalizeGloballyUniqueMAC(*obs.PermanentMAC)
	}
	obsBus := strings.ToLower(strings.TrimSpace(obs.BusHint))

	for _, rec := range known {
		if rec.HostScope != hostScope {
			continue
		}
		recIfGUID := normalizeValidGUID(rec.InterfaceGUID)
		recAdGUID := normalizeValidGUID(rec.AdapterGUID)
		if obsIfGUID != "" && recIfGUID != "" && obsIfGUID == recIfGUID {
			guidMatches[rec.HWID] = struct{}{}
		} else if obsAdGUID != "" && recAdGUID != "" && obsAdGUID == recAdGUID {
			guidMatches[rec.HWID] = struct{}{}
		}
		recPermMAC := normalizeGloballyUniqueMAC(rec.PermanentMAC)
		if obsPermMAC != "" && recPermMAC != "" && obsPermMAC == recPermMAC &&
			obsBus != "" && rec.BusHint != "" && strings.EqualFold(rec.BusHint, obsBus) {
			permMatches[rec.HWID] = struct{}{}
		}
	}

	// Detect cross-signal conflict (GUID says A, permanent MAC+bus says B).
	if len(guidMatches) > 0 && len(permMatches) > 0 {
		for g := range guidMatches {
			for p := range permMatches {
				if g != p {
					return HardwareMatchResult{
						Status:               MatchConflict,
						Confidence:           IdentityConflicting,
						CandidateIDs:         sortedKeysUnion(guidMatches, permMatches),
						AllowHWPolicyInherit: false,
						EvidenceBasis:        []string{"conflicting_guid_and_permanent_mac"},
					}
				}
			}
		}
	}

	if len(guidMatches) == 1 {
		for id := range guidMatches {
			basis := []string{"native_guid_hint"}
			conf := IdentityGUIDHint
			allowInherit := false
			if _, alsoPerm := permMatches[id]; alsoPerm {
				basis = append(basis, "corroborated_by_permanent_mac_and_bus")
				conf = IdentityPermMACBus
				allowInherit = true
			}
			return HardwareMatchResult{
				Status:               MatchMatched,
				Confidence:           conf,
				MatchedHWID:          id,
				AllowHWPolicyInherit: allowInherit,
				EvidenceBasis:        basis,
			}
		}
	}
	if len(guidMatches) > 1 {
		return HardwareMatchResult{
			Status:               MatchAmbiguous,
			Confidence:           IdentityAmbiguous,
			CandidateIDs:         sortedKeysUnion(guidMatches, nil),
			AllowHWPolicyInherit: false,
			EvidenceBasis:        []string{"multiple_guid_matches"},
		}
	}
	if len(permMatches) == 1 {
		for id := range permMatches {
			return HardwareMatchResult{
				Status:               MatchMatched,
				Confidence:           IdentityPermMACBus,
				MatchedHWID:          id,
				AllowHWPolicyInherit: true,
				EvidenceBasis:        []string{"permanent_mac_and_bus_match"},
			}
		}
	}
	if len(permMatches) > 1 {
		return HardwareMatchResult{
			Status:               MatchAmbiguous,
			Confidence:           IdentityAmbiguous,
			CandidateIDs:         sortedKeysUnion(permMatches, nil),
			AllowHWPolicyInherit: false,
			EvidenceBasis:        []string{"multiple_permanent_mac_matches"},
		}
	}
	return HardwareMatchResult{
		Status:               MatchUnmatched,
		Confidence:           IdentityNone,
		AllowHWPolicyInherit: false,
		EvidenceBasis:        []string{"no_authoritative_hardware_match"},
	}
}

// KnownProfileRecord is a read-only projection of store.NetworkProfileRecord.
type KnownProfileRecord struct {
	ProfileID       string
	HWID            string
	NetworkGUIDHint string
}

// ProfileMatchResult proposes a network profile match without auto-migrating policies.
type ProfileMatchResult struct {
	Status          MatchStatus `json:"status"`
	ProposedProfile string      `json:"proposed_profile_id,omitempty"`
	CandidateIDs    []string    `json:"candidate_ids,omitempty"`
	EvidenceBasis   []string    `json:"evidence_basis"`
}

// ProposeProfileMatch matches strictly by valid native NetworkGUID hint (never gateway IP, subnet, MAC, or name).
func ProposeProfileMatch(obs Observation, known []KnownProfileRecord) ProfileMatchResult {
	netGUID := normalizeValidGUID(obs.NetworkGUID)
	if netGUID == "" {
		return ProfileMatchResult{Status: MatchUnmatched, EvidenceBasis: []string{"no_valid_network_guid_evidence"}}
	}
	var cands []string
	for _, rec := range known {
		if recGUID := normalizeValidGUID(rec.NetworkGUIDHint); recGUID != "" && recGUID == netGUID {
			cands = append(cands, rec.ProfileID)
		}
	}
	if len(cands) == 1 {
		return ProfileMatchResult{Status: MatchMatched, ProposedProfile: cands[0], EvidenceBasis: []string{"network_guid_hint"}}
	}
	if len(cands) > 1 {
		return ProfileMatchResult{Status: MatchAmbiguous, CandidateIDs: cands, EvidenceBasis: []string{"multiple_network_guid_matches"}}
	}
	return ProfileMatchResult{Status: MatchUnmatched, EvidenceBasis: []string{"network_guid_unmatched"}}
}

// DuplicateFinding identifies observations colliding within one native identifier namespace (IDN-04).
type DuplicateFinding struct {
	Namespace             string `json:"namespace"`
	Key                   string `json:"key"`
	Indices               []int  `json:"indices"`
	ConflictingAttributes bool   `json:"conflicting_attributes"`
}

// DetectDuplicateObservations checks separate native identifier namespaces without conflating
// IPv4/IPv6 indexes, LUIDs, or GUIDs, and flags inconsistent attributes among duplicates.
func DetectDuplicateObservations(list []Observation) []DuplicateFinding {
	type bucket struct {
		ns      string
		indices []int
	}
	buckets := make(map[string]*bucket)
	add := func(ns, rawVal string, idx int) {
		k := ns + ":" + rawVal
		b, ok := buckets[k]
		if !ok {
			b = &bucket{ns: ns}
			buckets[k] = b
		}
		b.indices = append(b.indices, idx)
	}
	for i, obs := range list {
		if obs.LUID != nil && *obs.LUID != 0 {
			add("luid", fmt.Sprintf("%d", *obs.LUID), i)
		}
		if g := normalizeValidGUID(obs.InterfaceGUID); g != "" {
			add("iface_guid", g, i)
		}
		if g := normalizeValidGUID(obs.AdapterGUID); g != "" {
			add("adapter_guid", g, i)
		}
		if obs.IfIndex != 0 {
			add("ifindex", fmt.Sprintf("%d", obs.IfIndex), i)
		}
		if obs.IPv4IfIndex != 0 {
			add("ipv4_index", fmt.Sprintf("%d", obs.IPv4IfIndex), i)
		}
		if obs.IPv6IfIndex != 0 {
			add("ipv6_index", fmt.Sprintf("%d", obs.IPv6IfIndex), i)
		}
	}
	var keys []string
	for k, b := range buckets {
		if len(b.indices) > 1 {
			keys = append(keys, k)
		}
	}
	sortStrings(keys)
	var out []DuplicateFinding
	for _, k := range keys {
		b := buckets[k]
		out = append(out, DuplicateFinding{
			Namespace:             b.ns,
			Key:                   k,
			Indices:               b.indices,
			ConflictingAttributes: observationsConflict(list, b.indices),
		})
	}
	return out
}

func observationsConflict(list []Observation, idxs []int) bool {
	if len(idxs) < 2 {
		return false
	}
	ref := list[idxs[0]]
	refMAC := ""
	if ref.MAC != nil {
		refMAC = strings.ToLower(*ref.MAC)
	}
	for _, i := range idxs[1:] {
		cur := list[i]
		curMAC := ""
		if cur.MAC != nil {
			curMAC = strings.ToLower(*cur.MAC)
		}
		if cur.Name != ref.Name || cur.NativeType != ref.NativeType ||
			cur.Description != ref.Description || cur.OperState != ref.OperState || curMAC != refMAC {
			return true
		}
	}
	return false
}

// normalizeValidGUID accepts braced or unbraced canonical 8-4-4-4-12 hex GUIDs and rejects
// empty, malformed, or all-zero placeholder GUIDs.
func normalizeValidGUID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "{")
	s = strings.TrimSuffix(s, "}")
	if len(s) != 36 {
		return ""
	}
	allZero := true
	for i := 0; i < 36; i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return ""
			}
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return ""
		}
		if c != '0' {
			allZero = false
		}
	}
	if allZero {
		return ""
	}
	return "{" + s + "}"
}

// normalizeGloballyUniqueMAC parses a hardware address and rejects malformed, all-zero,
// broadcast, multicast, or locally administered (randomized/virtual) MACs.
func normalizeGloballyUniqueMAC(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) < 6 {
		return ""
	}
	allZero := true
	allFF := true
	for _, b := range hw {
		if b != 0 {
			allZero = false
		}
		if b != 0xff {
			allFF = false
		}
	}
	if allZero || allFF {
		return ""
	}
	// Reject multicast (LSB 0x01) and locally administered / randomized (LSB 0x02) addresses.
	if hw[0]&0x03 != 0 {
		return ""
	}
	return strings.ToLower(hw.String())
}

func sortedKeysUnion(a, b map[string]struct{}) []string {
	m := make(map[string]struct{}, len(a)+len(b))
	for k := range a {
		m[k] = struct{}{}
	}
	for k := range b {
		m[k] = struct{}{}
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sortStrings(out)
	return out
}

func sortStrings(s []string) {
	for i := 0; i < len(s); i++ {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
}
