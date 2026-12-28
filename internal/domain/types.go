package domain

import (
	"fmt"
	"math"
	"net/netip"
	"strings"
	"time"
)

const (
	// MaxEndpointHostLen is the DNS hostname limit (RFC 1035 / DOMAIN_MODEL.md).
	MaxEndpointHostLen = 253
)

// NormalizeMTU converts a raw OS-reported MTU into an EffectiveMTU pointer.
// Only 0 (unreported/unknown) and SentinelMTUUint32 (4294967295 / wrapped -1) normalize to nil (P01-F05).
// All other reported values (e.g., 65536 on Linux loopback) are preserved; protocol minimums are
// evaluated separately by SupportsIPv4MTU / SupportsIPv6MTU so unknown or non-standard MTUs are not lost.
func NormalizeMTU(raw uint32) *uint32 {
	if raw == 0 || raw == SentinelMTUUint32 {
		return nil
	}
	v := raw
	return &v
}

// SupportsIPv4MTU reports protocol-specific IPv4 MTU eligibility (RFC 791 >= 576).
// An unknown MTU (nil) does not automatically exclude an interface.
func SupportsIPv4MTU(mtu *uint32) bool {
	return mtu == nil || *mtu >= MinValidIPv4MTU
}

// SupportsIPv6MTU reports protocol-specific IPv6 MTU eligibility (RFC 8200 >= 1280).
// An unknown MTU (nil) does not automatically exclude an interface.
func SupportsIPv6MTU(mtu *uint32) bool {
	return mtu == nil || *mtu >= MinValidIPv6MTU
}

// HardwareIdentity is a best-effort durable adapter hint (never authoritative from MAC alone).
type HardwareIdentity struct {
	HostKey   string  `json:"hostKey"`
	MAC       *string `json:"mac,omitempty"`
	BusHint   string  `json:"busHint,omitempty"`
	Uncertain bool    `json:"uncertain"`
}

// Clone returns an independent deep copy of HardwareIdentity.
func (h HardwareIdentity) Clone() HardwareIdentity {
	cp := h
	if h.MAC != nil {
		m := *h.MAC
		cp.MAC = &m
	}
	return cp
}

// AddressInfo represents one IP prefix assigned to a NetworkInterface.
type AddressInfo struct {
	IP        string        `json:"ip"`
	PrefixLen int           `json:"prefixLen"`
	Family    AddressFamily `json:"family"`
}

// Validate checks that IP parses cleanly and PrefixLen matches its address family.
func (a AddressInfo) Validate() error {
	if !a.Family.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_FAMILY", "address family must be tcp4 or tcp6", nil)
	}
	addr, err := netip.ParseAddr(a.IP)
	if err != nil {
		return NewError(ErrInvalidConfig, "INVALID_IP", "invalid IP address", err)
	}
	if a.Family == AddressFamilyIPv4 && !addr.Is4() {
		return NewError(ErrInvalidConfig, "FAMILY_MISMATCH", "IPv4 family requires IPv4 address", nil)
	}
	if a.Family == AddressFamilyIPv6 && !addr.Is6() {
		return NewError(ErrInvalidConfig, "FAMILY_MISMATCH", "IPv6 family requires IPv6 address", nil)
	}
	maxBits := 32
	if a.Family == AddressFamilyIPv6 {
		maxBits = 128
	}
	if a.PrefixLen < 0 || a.PrefixLen > maxBits {
		return NewError(ErrInvalidConfig, "INVALID_PREFIX_LEN", fmt.Sprintf("prefix length must be in 0..%d", maxBits), nil)
	}
	return nil
}

// NetworkInterface is an immutable snapshot record owned by InterfaceRegistry.
// HasGateway uses a tri-state *bool: true (present), false (absent), nil (unavailable).
type NetworkInterface struct {
	ID            InterfaceID         `json:"id"`
	Generation    InterfaceGeneration `json:"generation"`
	ProfileID     NetworkProfileID    `json:"profileId,omitempty"`
	HW            HardwareIdentity    `json:"hw"`
	FriendlyName  string              `json:"friendlyName"`
	Description   string              `json:"description,omitempty"`
	Class         InterfaceClass      `json:"class"`
	OperState     OperState           `json:"operState"`
	AdminUp       bool                `json:"adminUp"`
	EffectiveMTU  *uint32             `json:"effectiveMtu,omitempty"`
	RawMTU        uint32              `json:"rawMtu"`
	HasGateway    *bool               `json:"hasGateway,omitempty"`
	Metered       bool                `json:"metered"`
	Addrs         []AddressInfo       `json:"addrs,omitempty"`
	Eligible      bool                `json:"eligible"`
	RejectReasons []string            `json:"rejectReasons,omitempty"`
	Uncertain     bool                `json:"uncertain"`
}

// Validate checks core domain invariants, including sentinel MTU rules and uncertainty exclusion.
func (ni NetworkInterface) Validate() error {
	if err := ni.ID.Validate(); err != nil {
		return err
	}
	if err := ni.Generation.Validate(); err != nil {
		return err
	}
	if err := ni.ProfileID.Validate(); err != nil {
		return err
	}
	if !ni.Class.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_INTERFACE_CLASS", "unknown interface class", nil)
	}
	if !ni.OperState.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_OPER_STATE", "unknown operational state", nil)
	}
	if ni.EffectiveMTU != nil && (*ni.EffectiveMTU == 0 || *ni.EffectiveMTU == SentinelMTUUint32) {
		return NewError(ErrInvalidConfig, "INVALID_MTU", "effective MTU must not be zero or sentinel 4294967295", nil)
	}
	if ni.Uncertain && ni.Eligible {
		return NewError(ErrInvalidConfig, "UNCERTAIN_ELIGIBLE", "uncertain interface must not be eligible", nil)
	}
	for _, a := range ni.Addrs {
		if err := a.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Clone produces a deep immutable copy of ni.
func (ni NetworkInterface) Clone() NetworkInterface {
	cp := ni
	cp.HW = ni.HW.Clone()
	if ni.EffectiveMTU != nil {
		m := *ni.EffectiveMTU
		cp.EffectiveMTU = &m
	}
	if ni.HasGateway != nil {
		g := *ni.HasGateway
		cp.HasGateway = &g
	}
	if ni.Addrs != nil {
		cp.Addrs = make([]AddressInfo, len(ni.Addrs))
		copy(cp.Addrs, ni.Addrs)
	}
	if ni.RejectReasons != nil {
		cp.RejectReasons = make([]string, len(ni.RejectReasons))
		copy(cp.RejectReasons, ni.RejectReasons)
	}
	return cp
}

// InterfaceCapabilities honestly reports platform/runtime capabilities per interface.
type InterfaceCapabilities struct {
	SupportsIPv4          bool `json:"supportsIpv4"`
	SupportsIPv6          bool `json:"supportsIpv6"`
	SupportsBoundDial     bool `json:"supportsBoundDial"`
	SupportsScopedDNS     bool `json:"supportsScopedDns"`
	SupportsHotPlugEvents bool `json:"supportsHotPlugEvents"`
	UnprivilegedBind      bool `json:"unprivilegedBind"`
}

// PathRef is the immutable fencing key used across probes, reservations, and dials.
type PathRef struct {
	InterfaceID InterfaceID         `json:"interfaceId"`
	Generation  InterfaceGeneration `json:"generation"`
	Family      AddressFamily       `json:"family"`
	ProfileID   NetworkProfileID    `json:"profileId,omitempty"`
}

// Validate checks interface ID, generation (>= 1), address family, and optional profile ID.
func (p PathRef) Validate() error {
	if err := p.InterfaceID.Validate(); err != nil {
		return err
	}
	if err := p.Generation.Validate(); err != nil {
		return err
	}
	if !p.Family.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_FAMILY", "path family must be tcp4 or tcp6", nil)
	}
	return p.ProfileID.Validate()
}

// Endpoint identifies a network destination host and port.
type Endpoint struct {
	Host        string        `json:"host"`
	Port        uint16        `json:"port"`
	IsLiteralIP bool          `json:"isLiteralIp"`
	Family      AddressFamily `json:"family"`
}

// Validate checks port range (1..65535), host bounds/characters, and literal IP consistency.
func (e Endpoint) Validate() error {
	if e.Port == 0 {
		return NewError(ErrInvalidConfig, "INVALID_PORT", "endpoint port must be in 1..65535", nil)
	}
	if e.Host == "" {
		return NewError(ErrInvalidConfig, "EMPTY_HOST", "endpoint host must not be empty", nil)
	}
	if len(e.Host) > MaxEndpointHostLen {
		return NewError(ErrInvalidConfig, "HOST_TOO_LONG", "endpoint host exceeds 253 bytes", nil)
	}
	for i := 0; i < len(e.Host); i++ {
		c := e.Host[i]
		if c <= 0x20 || c >= 0x7f {
			return NewError(ErrInvalidConfig, "INVALID_HOST_CHAR", "endpoint host contains invalid character", nil)
		}
	}
	if e.Family != "" && !e.Family.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_FAMILY", "endpoint family must be tcp4 or tcp6", nil)
	}
	addr, err := netip.ParseAddr(e.Host)
	if e.IsLiteralIP {
		if err != nil {
			return NewError(ErrInvalidConfig, "INVALID_LITERAL_IP", "endpoint marked literal IP does not parse", err)
		}
		if e.Family == AddressFamilyIPv4 && !addr.Is4() {
			return NewError(ErrInvalidConfig, "FAMILY_MISMATCH", "endpoint tcp4 requires IPv4 literal", nil)
		}
		if e.Family == AddressFamilyIPv6 && !addr.Is6() {
			return NewError(ErrInvalidConfig, "FAMILY_MISMATCH", "endpoint tcp6 requires IPv6 literal", nil)
		}
	} else if err == nil {
		return NewError(ErrInvalidConfig, "LITERAL_IP_FLAG", "literal IP endpoint must set IsLiteralIP=true", nil)
	} else if strings.ContainsAny(e.Host, "/\\?#@") {
		return NewError(ErrInvalidConfig, "INVALID_HOST", "endpoint host must not contain URL delimiters", nil)
	}
	return nil
}

// MetricSample records one passive/active measurement snapshot.
// All numeric metric pointers distinguish unknown (nil) from a valid zero measurement.
// Units: RxBps/TxBps in bits/sec; RTTMs/JitterMs/DNSLatencyMs in milliseconds; LossPct in 0..100%.
// Timestamp must be in UTC.
type MetricSample struct {
	Path         PathRef   `json:"path"`
	Target       Endpoint  `json:"target"`
	Timestamp    time.Time `json:"timestamp"`
	RxBps        *float64  `json:"rxBps,omitempty"`
	TxBps        *float64  `json:"txBps,omitempty"`
	RTTMs        *float64  `json:"rttMs,omitempty"`
	JitterMs     *float64  `json:"jitterMs,omitempty"`
	LossPct      *float64  `json:"lossPct,omitempty"`
	DNSMode      DNSMode   `json:"dnsMode,omitempty"`
	DNSLatencyMs *float64  `json:"dnsLatencyMs,omitempty"`
	EgressIP     *string   `json:"egressIp,omitempty"`
	Reachable    *bool     `json:"reachable,omitempty"`
}

// Validate checks path, target, UTC timestamp, finite non-negative rates/latencies, and 0..100 loss.
func (m MetricSample) Validate() error {
	if err := m.Path.Validate(); err != nil {
		return err
	}
	if err := m.Target.Validate(); err != nil {
		return err
	}
	if m.Timestamp.IsZero() || m.Timestamp.Location() != time.UTC {
		return NewError(ErrInvalidConfig, "INVALID_TIMESTAMP", "metric timestamp must be non-zero UTC", nil)
	}
	if err := validateFiniteNonNeg("rxBps", m.RxBps); err != nil {
		return err
	}
	if err := validateFiniteNonNeg("txBps", m.TxBps); err != nil {
		return err
	}
	if err := validateFiniteNonNeg("rttMs", m.RTTMs); err != nil {
		return err
	}
	if err := validateFiniteNonNeg("jitterMs", m.JitterMs); err != nil {
		return err
	}
	if err := validateFiniteNonNeg("dnsLatencyMs", m.DNSLatencyMs); err != nil {
		return err
	}
	if m.LossPct != nil {
		if math.IsNaN(*m.LossPct) || math.IsInf(*m.LossPct, 0) || *m.LossPct < 0 || *m.LossPct > 100 {
			return NewError(ErrInvalidConfig, "INVALID_LOSS_PCT", "lossPct must be finite and in 0..100", nil)
		}
	}
	if !m.DNSMode.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_DNS_MODE", "unknown dnsMode", nil)
	}
	if m.EgressIP != nil {
		if _, err := netip.ParseAddr(*m.EgressIP); err != nil {
			return NewError(ErrInvalidConfig, "INVALID_EGRESS_IP", "egressIp must be a valid IP literal", err)
		}
	}
	return nil
}

// Clone returns a deep immutable copy of MetricSample.
func (m MetricSample) Clone() MetricSample {
	cp := m
	cp.RxBps = cloneFloat64Ptr(m.RxBps)
	cp.TxBps = cloneFloat64Ptr(m.TxBps)
	cp.RTTMs = cloneFloat64Ptr(m.RTTMs)
	cp.JitterMs = cloneFloat64Ptr(m.JitterMs)
	cp.LossPct = cloneFloat64Ptr(m.LossPct)
	cp.DNSLatencyMs = cloneFloat64Ptr(m.DNSLatencyMs)
	if m.EgressIP != nil {
		s := *m.EgressIP
		cp.EgressIP = &s
	}
	if m.Reachable != nil {
		b := *m.Reachable
		cp.Reachable = &b
	}
	return cp
}

// PathHealth captures one path's scored health state inside HealthSnapshot.
// Score is 0..100 or nil when State is UNKNOWN.
type PathHealth struct {
	State       PathHealthState `json:"state"`
	Score       *int            `json:"score,omitempty"`
	Confidence  ConfidenceLevel `json:"confidence"`
	Reasons     []string        `json:"reasons,omitempty"`
	LastValidAt time.Time       `json:"lastValidAt"`
}

// Validate checks health state, score range (0..100), confidence, and UTC timestamp.
func (ph PathHealth) Validate() error {
	if !ph.State.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_HEALTH_STATE", "unknown path health state", nil)
	}
	if !ph.Confidence.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_CONFIDENCE", "unknown confidence level", nil)
	}
	if ph.Score != nil && (*ph.Score < 0 || *ph.Score > 100) {
		return NewError(ErrInvalidConfig, "INVALID_HEALTH_SCORE", "health score must be in 0..100", nil)
	}
	if !ph.LastValidAt.IsZero() && ph.LastValidAt.Location() != time.UTC {
		return NewError(ErrInvalidConfig, "INVALID_TIMESTAMP", "lastValidAt must be UTC", nil)
	}
	return nil
}

// Clone returns a deep immutable copy of PathHealth.
func (ph PathHealth) Clone() PathHealth {
	cp := ph
	if ph.Score != nil {
		s := *ph.Score
		cp.Score = &s
	}
	if ph.Reasons != nil {
		cp.Reasons = make([]string, len(ph.Reasons))
		copy(cp.Reasons, ph.Reasons)
	}
	return cp
}

// HealthSnapshot is the versioned immutable map published by HealthEvaluator.
type HealthSnapshot struct {
	Version   uint64                 `json:"version"`
	UpdatedAt time.Time              `json:"updatedAt"`
	Paths     map[PathRef]PathHealth `json:"paths,omitempty"`
}

// Clone returns a deep copy of the snapshot so callers cannot mutate published maps/slices.
func (hs HealthSnapshot) Clone() HealthSnapshot {
	cp := HealthSnapshot{
		Version:   hs.Version,
		UpdatedAt: hs.UpdatedAt,
	}
	if hs.Paths != nil {
		cp.Paths = make(map[PathRef]PathHealth, len(hs.Paths))
		for k, v := range hs.Paths {
			cp.Paths[k] = v.Clone()
		}
	}
	return cp
}

// WorkloadRequest describes an explicit path-allocation request submitted to MOD-09.
// StrictBind=true forbids AllowFallback=true.
type WorkloadRequest struct {
	ID              WorkloadID      `json:"id"`
	Profile         WorkloadProfile `json:"profile"`
	Source          string          `json:"source"`
	Target          Endpoint        `json:"target"`
	StrictBind      bool            `json:"strictBind"`
	PinnedInterface *InterfaceID    `json:"pinnedInterface,omitempty"`
	AllowFallback   bool            `json:"allowFallback"`
	PolicyRev       PolicyRevision  `json:"policyRev"`
}

// Validate checks request identifiers, profile, target, policy revision, and strict-bind invariant.
func (r WorkloadRequest) Validate() error {
	if err := r.ID.Validate(); err != nil {
		return err
	}
	if !r.Profile.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_PROFILE", "unknown workload profile", nil)
	}
	if strings.TrimSpace(r.Source) == "" {
		return NewError(ErrInvalidConfig, "EMPTY_SOURCE", "workload source must not be empty", nil)
	}
	if err := r.Target.Validate(); err != nil {
		return err
	}
	if r.StrictBind && r.AllowFallback {
		return NewError(ErrPolicyRejected, "STRICT_BIND_FALLBACK", "strictBind=true forbids allowFallback=true", nil)
	}
	if r.PinnedInterface != nil {
		if err := r.PinnedInterface.Validate(); err != nil {
			return err
		}
	}
	return r.PolicyRev.Validate()
}

// Clone returns a deep copy of WorkloadRequest.
func (r WorkloadRequest) Clone() WorkloadRequest {
	cp := r
	if r.PinnedInterface != nil {
		id := *r.PinnedInterface
		cp.PinnedInterface = &id
	}
	return cp
}

// PathRejection records why a candidate path was excluded from a SchedulingDecision.
type PathRejection struct {
	Path   PathRef `json:"path"`
	Code   string  `json:"code"`
	Reason string  `json:"reason"`
}

// SchedulingDecision is an immutable explainable decision record produced by MOD-09.
type SchedulingDecision struct {
	Seq       uint64          `json:"seq"`
	Workload  WorkloadID      `json:"workload"`
	PolicyRev PolicyRevision  `json:"policyRev"`
	Selected  *PathRef        `json:"selected,omitempty"`
	Fallbacks []PathRef       `json:"fallbacks,omitempty"`
	Rejected  []PathRejection `json:"rejected,omitempty"`
	DecidedAt time.Time       `json:"decidedAt"`
}

// Clone returns a deep immutable copy of SchedulingDecision.
func (d SchedulingDecision) Clone() SchedulingDecision {
	cp := d
	if d.Selected != nil {
		s := *d.Selected
		cp.Selected = &s
	}
	if d.Fallbacks != nil {
		cp.Fallbacks = make([]PathRef, len(d.Fallbacks))
		copy(cp.Fallbacks, d.Fallbacks)
	}
	if d.Rejected != nil {
		cp.Rejected = make([]PathRejection, len(d.Rejected))
		copy(cp.Rejected, d.Rejected)
	}
	return cp
}

// ReservationLease represents one issued path capacity lease owned by ReservationLedger.
type ReservationLease struct {
	ID        ReservationID  `json:"id"`
	Path      PathRef        `json:"path"`
	Workload  WorkloadID     `json:"workload"`
	PolicyRev PolicyRevision `json:"policyRev"`
	CreatedAt time.Time      `json:"createdAt"`
	ExpiresAt time.Time      `json:"expiresAt"`
}

// Validate checks IDs, path, policy revision, UTC timestamps, and ExpiresAt > CreatedAt.
func (l ReservationLease) Validate() error {
	if err := l.ID.Validate(); err != nil {
		return err
	}
	if err := l.Path.Validate(); err != nil {
		return err
	}
	if err := l.Workload.Validate(); err != nil {
		return err
	}
	if err := l.PolicyRev.Validate(); err != nil {
		return err
	}
	if l.CreatedAt.IsZero() || l.CreatedAt.Location() != time.UTC {
		return NewError(ErrInvalidConfig, "INVALID_TIMESTAMP", "createdAt must be non-zero UTC", nil)
	}
	if l.ExpiresAt.IsZero() || l.ExpiresAt.Location() != time.UTC {
		return NewError(ErrInvalidConfig, "INVALID_TIMESTAMP", "expiresAt must be non-zero UTC", nil)
	}
	if !l.ExpiresAt.After(l.CreatedAt) {
		return NewError(ErrInvalidConfig, "INVALID_LEASE_TTL", "expiresAt must be strictly after createdAt", nil)
	}
	return nil
}

// TransferSession is an immutable snapshot of a managed multipath transfer owned by TransferManager.
type TransferSession struct {
	ID            TransferID    `json:"id"`
	Peer          PeerID        `json:"peer"`
	State         TransferState `json:"state"`
	SourceSize    int64         `json:"sourceSize"`
	TotalSHA256   string        `json:"totalSha256"`
	SegmentCount  int           `json:"segmentCount"`
	AckedSegments int           `json:"ackedSegments"`
	Version       uint64        `json:"version"`
	Error         *ErrorInfo    `json:"error,omitempty"`
}

// Validate checks session identifiers, state, sizes, SHA-256 format, and completion invariants.
func (ts TransferSession) Validate() error {
	if err := ts.ID.Validate(); err != nil {
		return err
	}
	if err := ts.Peer.Validate(); err != nil {
		return err
	}
	if !ts.State.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_TRANSFER_STATE", "unknown transfer state", nil)
	}
	if ts.SourceSize < 0 {
		return NewError(ErrInvalidConfig, "NEGATIVE_SOURCE_SIZE", "sourceSize must be >= 0", nil)
	}
	if err := ValidateSHA256Hex(ts.TotalSHA256); err != nil {
		return err
	}
	if ts.SegmentCount < 0 {
		return NewError(ErrInvalidConfig, "NEGATIVE_SEGMENT_COUNT", "segmentCount must be >= 0", nil)
	}
	if ts.AckedSegments < 0 || ts.AckedSegments > ts.SegmentCount {
		return NewError(ErrInvalidConfig, "INVALID_ACKED_COUNT", "ackedSegments must be in 0..segmentCount", nil)
	}
	if ts.SourceSize == 0 && ts.SegmentCount != 0 {
		return NewError(ErrInvalidConfig, "INVALID_EMPTY_SEGMENTS", "zero-length file must have 0 segments", nil)
	}
	if ts.State == TransferStateCompleted && ts.AckedSegments != ts.SegmentCount {
		return NewError(ErrInvalidConfig, "INCOMPLETE_TRANSFER", "completed transfer requires all segments acked", nil)
	}
	return nil
}

// Clone returns a deep immutable copy of TransferSession.
func (ts TransferSession) Clone() TransferSession {
	cp := ts
	cp.Error = ts.Error.Clone()
	return cp
}

// SegmentDescriptor describes one contiguous byte slice [Offset, Offset+Length) of a transfer.
type SegmentDescriptor struct {
	Transfer TransferID `json:"transfer"`
	ID       SegmentID  `json:"id"`
	Offset   int64      `json:"offset"`
	Length   int64      `json:"length"`
	SHA256   string     `json:"sha256,omitempty"`
}

// Validate checks TransferID, non-negative Offset, positive Length, int64 overflow safety,
// and optional SHA-256 format (required if non-empty).
func (sd SegmentDescriptor) Validate() error {
	if err := sd.Transfer.Validate(); err != nil {
		return err
	}
	if sd.Offset < 0 {
		return NewError(ErrInvalidConfig, "NEGATIVE_OFFSET", "segment offset must be >= 0", nil)
	}
	if sd.Length <= 0 {
		return NewError(ErrInvalidConfig, "INVALID_LENGTH", "segment length must be > 0", nil)
	}
	if sd.Offset > math.MaxInt64-sd.Length {
		return NewError(ErrInvalidConfig, "OFFSET_OVERFLOW", "segment offset + length overflows int64", nil)
	}
	if sd.SHA256 != "" {
		if err := ValidateSHA256Hex(sd.SHA256); err != nil {
			return err
		}
	}
	return nil
}

// SegmentAcknowledgement reports receiver durability status for one segment attempt.
// Accepted=true is valid ONLY when Durability is durable-complete or acked (CORE-01 / MC-06 / TRANSFER_RECOVERY.md).
type SegmentAcknowledgement struct {
	Transfer   TransferID      `json:"transfer"`
	Segment    SegmentID       `json:"segment"`
	Attempt    AttemptID       `json:"attempt"`
	Durability DurabilityState `json:"durability"`
	Accepted   bool            `json:"accepted"`
	Duplicate  bool            `json:"duplicate"`
	Reason     string          `json:"reason,omitempty"`
}

// Validate enforces identifier validity, durability enum validity, durability-before-ACK,
// and duplicate-ACK consistency.
func (sa SegmentAcknowledgement) Validate() error {
	if err := sa.Transfer.Validate(); err != nil {
		return err
	}
	if err := sa.Attempt.Validate(); err != nil {
		return err
	}
	if !sa.Durability.Valid() {
		return NewError(ErrInvalidConfig, "INVALID_DURABILITY", "unknown durability state", nil)
	}
	if sa.Accepted && !sa.Durability.CanAcceptACK() {
		return NewError(ErrIntegrityFailure, "PREMATURE_ACK", "accepted ACK requires durable-complete or acked state", nil)
	}
	if sa.Duplicate && (!sa.Accepted || !sa.Durability.CanAcceptACK()) {
		return NewError(ErrIntegrityFailure, "INVALID_DUPLICATE_ACK", "duplicate ACK requires accepted durable-complete or acked state", nil)
	}
	return nil
}

func validateFiniteNonNeg(name string, v *float64) error {
	if v == nil {
		return nil
	}
	if math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
		return NewError(ErrInvalidConfig, "INVALID_METRIC", fmt.Sprintf("%s must be finite and >= 0", name), nil)
	}
	return nil
}

func cloneFloat64Ptr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	cp := *v
	return &cp
}
