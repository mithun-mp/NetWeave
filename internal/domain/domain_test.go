package domain

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

const testEmptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func ptr[T any](v T) *T { return &v }

func TestGeneratedIDsAndValidation(t *testing.T) {
	procID, err := NewProcessInstanceID()
	if err != nil || procID.Validate() != nil || !strings.HasPrefix(string(procID), "proc_") {
		t.Fatalf("NewProcessInstanceID() = %q, %v", procID, err)
	}
	wlID, err := NewWorkloadID()
	if err != nil || wlID.Validate() != nil || !strings.HasPrefix(string(wlID), "wl_") {
		t.Fatalf("NewWorkloadID() = %q, %v", wlID, err)
	}
	resID, err := NewReservationID()
	if err != nil || resID.Validate() != nil || !strings.HasPrefix(string(resID), "res_") {
		t.Fatalf("NewReservationID() = %q, %v", resID, err)
	}
	txID, err := NewTransferID()
	if err != nil || txID.Validate() != nil || !strings.HasPrefix(string(txID), "tx_") {
		t.Fatalf("NewTransferID() = %q, %v", txID, err)
	}

	// Ensure two generated IDs differ.
	txID2, err := NewTransferID()
	if err != nil || txID == txID2 {
		t.Fatalf("expected distinct transfer IDs, got %q and %q (%v)", txID, txID2, err)
	}

	if err := InterfaceID("iface-1").Validate(); err != nil {
		t.Errorf("valid InterfaceID rejected: %v", err)
	}
	if err := NetworkProfileID("").Validate(); err != nil {
		t.Errorf("empty optional NetworkProfileID rejected: %v", err)
	}
	if err := NetworkProfileID("net-home").Validate(); err != nil {
		t.Errorf("valid NetworkProfileID rejected: %v", err)
	}
	if err := PeerID("peer_0123456789abcdef").Validate(); err != nil {
		t.Errorf("valid PeerID rejected: %v", err)
	}

	badIDs := []struct {
		name string
		err  error
	}{
		{"empty InterfaceID", InterfaceID("").Validate()},
		{"oversized InterfaceID", InterfaceID(strings.Repeat("a", MaxIDLen128+1)).Validate()},
		{"whitespace PeerID", PeerID(" peer_1").Validate()},
		{"control char TransferID", TransferID("tx_\x00bad").Validate()},
		{"zero ProcessInstanceID", ProcessInstanceID("").Validate()},
		{"empty WorkloadID", WorkloadID("").Validate()},
		{"empty ReservationID", ReservationID("").Validate()},
		{"empty PeerID", PeerID("").Validate()},
		{"oversized ProfileID", NetworkProfileID(strings.Repeat("p", MaxIDLen128+1)).Validate()},
	}
	for _, tc := range badIDs {
		if tc.err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
		if !errors.Is(tc.err, ErrInvalidConfig) {
			t.Errorf("%s: expected ErrInvalidConfig, got %v", tc.name, tc.err)
		}
	}
}

func TestMonotonicCountersAndOverflow(t *testing.T) {
	if err := InterfaceGeneration(0).Validate(); err == nil {
		t.Error("generation 0 must be invalid")
	}
	if g, err := InterfaceGeneration(1).Next(); err != nil || g != 2 {
		t.Errorf("gen.Next() = %d, %v", g, err)
	}
	if _, err := InterfaceGeneration(math.MaxUint64).Next(); err == nil {
		t.Error("expected overflow error on max InterfaceGeneration")
	}

	if err := PolicyRevision(0).Validate(); err == nil {
		t.Error("policy revision 0 must be invalid")
	}
	if r, err := PolicyRevision(1).Next(); err != nil || r != 2 {
		t.Errorf("rev.Next() = %d, %v", r, err)
	}
	if _, err := PolicyRevision(math.MaxUint64).Next(); err == nil {
		t.Error("expected overflow error on max PolicyRevision")
	}

	if err := AttemptID(0).Validate(); err == nil {
		t.Error("attempt 0 must be invalid")
	}
	if a, err := AttemptID(1).Next(); err != nil || a != 2 {
		t.Errorf("attempt.Next() = %d, %v", a, err)
	}
	if _, err := AttemptID(math.MaxUint64).Next(); err == nil {
		t.Error("expected overflow error on max AttemptID")
	}
}

func TestValidateSHA256Hex(t *testing.T) {
	if err := ValidateSHA256Hex(testEmptySHA256); err != nil {
		t.Fatalf("valid sha256 rejected: %v", err)
	}
	bad := []string{
		"",
		"abc",
		strings.ToUpper(testEmptySHA256),
		strings.Repeat("z", 64),
		testEmptySHA256 + "0",
	}
	for _, s := range bad {
		if err := ValidateSHA256Hex(s); !errors.Is(err, ErrIntegrityFailure) {
			t.Errorf("ValidateSHA256Hex(%q) = %v, want ErrIntegrityFailure", s, err)
		}
	}
}

func TestErrorsAllCategoriesAndWrapping(t *testing.T) {
	all := []ErrorCategory{
		ErrInvalidConfig, ErrUnsupportedCapability, ErrStaleInterface, ErrNoEligiblePath,
		ErrPolicyRejected, ErrBindFailed, ErrDNSFailure, ErrTimeout, ErrAuthFailure,
		ErrIntegrityFailure, ErrStorageExhausted, ErrDatabase, ErrResourceExhausted,
		ErrCanceled, ErrInternal,
	}
	if len(all) != 15 {
		t.Fatalf("expected 15 error categories, got %d", len(all))
	}
	for _, c := range all {
		if !c.Valid() || c.Error() == "" {
			t.Errorf("invalid category %q", c)
		}
		_ = c.DefaultRetryable()
		_ = c.FallbackEligible()
		_ = c.SecuritySensitive()
		_ = c.Terminal()
	}
	if ErrorCategory("Nope").Valid() {
		t.Error("unknown error category reported valid")
	}

	root := errors.New("secret-internal-token-do-not-print")
	info := NewError(ErrAuthFailure, "BAD_PIN", "peer rejected", root)
	if strings.Contains(info.Error(), "secret-internal-token") {
		t.Fatalf("Error() leaked wrapped cause: %q", info.Error())
	}
	if !errors.Is(info, ErrAuthFailure) || !errors.Is(info, root) {
		t.Fatalf("errors.Is failed for ErrorInfo: %v", info)
	}
	if !errors.Is(info, &ErrorInfo{Category: ErrAuthFailure, Code: "BAD_PIN"}) {
		t.Error("expected matching ErrorInfo by category+code")
	}
	if errors.Is(info, &ErrorInfo{Category: ErrAuthFailure, Code: "OTHER"}) {
		t.Error("unexpected match on mismatched code")
	}
	if cat, ok := CategoryOf(info); !ok || cat != ErrAuthFailure {
		t.Errorf("CategoryOf(info) = %q, %v", cat, ok)
	}
	if cat, ok := CategoryOf(ErrTimeout); !ok || cat != ErrTimeout {
		t.Errorf("CategoryOf(ErrTimeout) = %q, %v", cat, ok)
	}
	if _, ok := CategoryOf(root); ok {
		t.Error("plain error should not report a domain category")
	}
	if _, ok := CategoryOf(nil); ok {
		t.Error("nil error should not report a domain category")
	}

	// Non-retryable categories cannot be overridden to retryable.
	forced := NewErrorWithRetry(ErrAuthFailure, "BAD", "nope", true, nil)
	if forced.Retryable {
		t.Error("ErrAuthFailure must stay non-retryable")
	}
	// Context-dependent override works for retryable categories (e.g. full-file integrity).
	fullFile := NewErrorWithRetry(ErrIntegrityFailure, "FULL_HASH", "mismatch", false, nil)
	if fullFile.Retryable {
		t.Error("expected Retryable=false override on full-file ErrIntegrityFailure")
	}
	// Unknown category falls back to ErrInternal.
	unknown := NewError(ErrorCategory("Unknown"), "", "oops", nil)
	if unknown.Category != ErrInternal || !strings.Contains(unknown.Error(), "ErrInternal: oops") {
		t.Errorf("unexpected fallback error: %#v %q", unknown, unknown.Error())
	}
	if (*ErrorInfo)(nil).Error() != "" || (*ErrorInfo)(nil).Unwrap() != nil || (*ErrorInfo)(nil).Is(ErrInternal) {
		t.Error("nil ErrorInfo methods misbehaved")
	}
	cp := info.Clone()
	cp.Message = "mutated"
	if info.Message == "mutated" {
		t.Error("ErrorInfo.Clone did not decouple copy")
	}
}

func TestEnums(t *testing.T) {
	if !InterfaceClassWiFi.Valid() || !InterfaceClassUSBTether.Valid() || InterfaceClass("modem").Valid() {
		t.Error("InterfaceClass.Valid mismatch")
	}
	if !OperStateUp.Valid() || OperState("sleep").Valid() {
		t.Error("OperState.Valid mismatch")
	}
	if !AddressFamilyIPv4.Valid() || !AddressFamilyIPv6.Valid() || AddressFamily("udp4").Valid() {
		t.Error("AddressFamily.Valid mismatch")
	}
	if !ProfileInteractive.Valid() || !ProfileBalanced.Valid() || !ProfileBulkTransfer.Valid() || WorkloadProfile("vip").Valid() {
		t.Error("WorkloadProfile.Valid mismatch")
	}
	if !DurabilityReceived.Valid() || !DurabilityDurableComplete.Valid() || DurabilityState("lost").Valid() {
		t.Error("DurabilityState.Valid mismatch")
	}
	if DurabilityReceived.CanAcceptACK() || DurabilityVerified.CanAcceptACK() || DurabilityPersisted.CanAcceptACK() {
		t.Error("received/verified/persisted must not accept ACK (CORE-01)")
	}
	if !DurabilityDurableComplete.CanAcceptACK() || !DurabilityAcked.CanAcceptACK() {
		t.Error("durable-complete/acked must accept ACK")
	}
	if !DNSMode("").Valid() || !DNSModeBound.Valid() || !DNSModeOSFallback.Valid() || DNSMode("doh").Valid() {
		t.Error("DNSMode.Valid mismatch")
	}
	if !ConfidenceHigh.Valid() || !ConfidenceUnknown.Valid() || ConfidenceLevel("guess").Valid() {
		t.Error("ConfidenceLevel.Valid mismatch")
	}
}

func TestNormalizeMTUAndNetworkInterface(t *testing.T) {
	if NormalizeMTU(0) != nil || NormalizeMTU(SentinelMTUUint32) != nil {
		t.Error("zero and sentinel MTU must normalize to nil")
	}
	if mtu := NormalizeMTU(1500); mtu == nil || *mtu != 1500 {
		t.Fatalf("expected MTU 1500, got %v", mtu)
	}
	// Preserve actual non-sentinel reported MTUs such as Linux loopback 65536 or small MTUs.
	if mtu := NormalizeMTU(65536); mtu == nil || *mtu != 65536 {
		t.Fatalf("expected loopback MTU 65536 preserved, got %v", mtu)
	}
	if mtu := NormalizeMTU(500); mtu == nil || *mtu != 500 {
		t.Fatalf("expected reported MTU 500 preserved, got %v", mtu)
	}
	// Protocol-specific eligibility treats unknown (nil) as not automatically excluded.
	if !SupportsIPv4MTU(nil) || !SupportsIPv6MTU(nil) {
		t.Error("unknown MTU must not automatically exclude interface")
	}
	if SupportsIPv4MTU(ptr(uint32(575))) || !SupportsIPv4MTU(ptr(uint32(576))) {
		t.Error("IPv4 MTU eligibility boundary mismatch")
	}
	if SupportsIPv6MTU(ptr(uint32(1279))) || !SupportsIPv6MTU(ptr(uint32(1280))) {
		t.Error("IPv6 MTU eligibility boundary mismatch")
	}

	ni := NetworkInterface{
		ID:            "iface-wifi",
		Generation:    1,
		ProfileID:     "prof-1",
		HW:            HardwareIdentity{HostKey: "hk-1", MAC: ptr("aa:bb:cc:dd:ee:ff")},
		FriendlyName:  "Wi-Fi",
		Class:         InterfaceClassWiFi,
		OperState:     OperStateUp,
		AdminUp:       true,
		EffectiveMTU:  NormalizeMTU(1500),
		RawMTU:        1500,
		HasGateway:    ptr(true),
		Addrs:         []AddressInfo{{IP: "198.51.100.10", PrefixLen: 24, Family: AddressFamilyIPv4}},
		Eligible:      true,
		RejectReasons: []string{"none"},
	}
	if err := ni.Validate(); err != nil {
		t.Fatalf("valid NetworkInterface rejected: %v", err)
	}

	// Verify deep immutability on Clone.
	cp := ni.Clone()
	*cp.HW.MAC = "00:00:00:00:00:00"
	*cp.EffectiveMTU = 9000
	*cp.HasGateway = false
	cp.Addrs[0].IP = "203.0.113.1"
	cp.RejectReasons[0] = "changed"
	if *ni.HW.MAC != "aa:bb:cc:dd:ee:ff" || *ni.EffectiveMTU != 1500 || !*ni.HasGateway ||
		ni.Addrs[0].IP != "198.51.100.10" || ni.RejectReasons[0] != "none" {
		t.Fatal("mutating cloned NetworkInterface affected original")
	}

	// Uncertain interface cannot be Eligible.
	bad := ni.Clone()
	bad.Uncertain = true
	bad.Eligible = true
	if err := bad.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("expected error for uncertain+eligible interface, got %v", err)
	}

	// Address validation edge cases.
	badAddrs := []AddressInfo{
		{IP: "not-an-ip", PrefixLen: 24, Family: AddressFamilyIPv4},
		{IP: "2001:db8::1", PrefixLen: 64, Family: AddressFamilyIPv4},
		{IP: "198.51.100.1", PrefixLen: 24, Family: AddressFamilyIPv6},
		{IP: "198.51.100.1", PrefixLen: 33, Family: AddressFamilyIPv4},
		{IP: "2001:db8::1", PrefixLen: 129, Family: AddressFamilyIPv6},
		{IP: "198.51.100.1", PrefixLen: 24, Family: "bad"},
	}
	for _, a := range badAddrs {
		if err := a.Validate(); err == nil {
			t.Errorf("AddressInfo %+v should fail validation", a)
		}
	}
}

func TestEndpointsAndMetricSample(t *testing.T) {
	validEndpoints := []Endpoint{
		{Host: "example.com", Port: 443, Family: AddressFamilyIPv4},
		{Host: "198.51.100.42", Port: 8443, IsLiteralIP: true, Family: AddressFamilyIPv4},
		{Host: "2001:db8::1", Port: 8443, IsLiteralIP: true, Family: AddressFamilyIPv6},
	}
	for _, ep := range validEndpoints {
		if err := ep.Validate(); err != nil {
			t.Errorf("valid endpoint %+v rejected: %v", ep, err)
		}
	}
	invalidEndpoints := []Endpoint{
		{Host: "example.com", Port: 0},
		{Host: "", Port: 443},
		{Host: strings.Repeat("a", MaxEndpointHostLen+1), Port: 443},
		{Host: "bad host", Port: 443},
		{Host: "https://example.com", Port: 443},
		{Host: "198.51.100.1", Port: 443, IsLiteralIP: false},
		{Host: "example.com", Port: 443, IsLiteralIP: true},
		{Host: "198.51.100.1", Port: 443, IsLiteralIP: true, Family: AddressFamilyIPv6},
		{Host: "2001:db8::1", Port: 443, IsLiteralIP: true, Family: AddressFamilyIPv4},
	}
	for _, ep := range invalidEndpoints {
		if err := ep.Validate(); err == nil {
			t.Errorf("invalid endpoint %+v accepted", ep)
		}
	}

	path := PathRef{InterfaceID: "iface-1", Generation: 1, Family: AddressFamilyIPv4}
	target := Endpoint{Host: "198.51.100.5", Port: 443, IsLiteralIP: true, Family: AddressFamilyIPv4}
	now := time.Now().UTC()

	// Valid zero values distinct from nil.
	zeroSample := MetricSample{
		Path:      path,
		Target:    target,
		Timestamp: now,
		RxBps:     ptr(0.0),
		RTTMs:     ptr(0.0),
		LossPct:   ptr(0.0),
		DNSMode:   DNSModeBound,
		EgressIP:  ptr("198.51.100.99"),
		Reachable: ptr(true),
	}
	if err := zeroSample.Validate(); err != nil {
		t.Fatalf("valid zero MetricSample rejected: %v", err)
	}
	cp := zeroSample.Clone()
	*cp.RxBps = 999
	*cp.EgressIP = "203.0.113.1"
	*cp.Reachable = false
	if *zeroSample.RxBps != 0 || *zeroSample.EgressIP != "198.51.100.99" || !*zeroSample.Reachable {
		t.Fatal("mutating cloned MetricSample affected original")
	}

	badMetrics := []MetricSample{
		{Path: path, Target: target, Timestamp: time.Now().In(time.FixedZone("IST", 5*3600+1800))},
		{Path: path, Target: target, Timestamp: now, RxBps: ptr(math.NaN())},
		{Path: path, Target: target, Timestamp: now, TxBps: ptr(math.Inf(1))},
		{Path: path, Target: target, Timestamp: now, RTTMs: ptr(-1.0)},
		{Path: path, Target: target, Timestamp: now, JitterMs: ptr(-0.1)},
		{Path: path, Target: target, Timestamp: now, LossPct: ptr(100.1)},
		{Path: path, Target: target, Timestamp: now, LossPct: ptr(math.NaN())},
		{Path: path, Target: target, Timestamp: now, DNSMode: "bad"},
		{Path: path, Target: target, Timestamp: now, EgressIP: ptr("bad-ip")},
	}
	for i, ms := range badMetrics {
		if err := ms.Validate(); err == nil {
			t.Errorf("badMetrics[%d] unexpectedly accepted", i)
		}
	}
}

func TestSnapshotsRequestsLeasesAndTransfers(t *testing.T) {
	path := PathRef{InterfaceID: "iface-1", Generation: 1, Family: AddressFamilyIPv4}
	now := time.Now().UTC()

	hs := HealthSnapshot{
		Version:   1,
		UpdatedAt: now,
		Paths: map[PathRef]PathHealth{
			path: {State: PathHealthHealthy, Score: ptr(95), Confidence: ConfidenceHigh, Reasons: []string{"ok"}, LastValidAt: now},
		},
	}
	if err := hs.Paths[path].Validate(); err != nil {
		t.Fatalf("valid PathHealth rejected: %v", err)
	}
	hsCopy := hs.Clone()
	ph := hsCopy.Paths[path]
	*ph.Score = 10
	ph.Reasons[0] = "mutated"
	hsCopy.Paths[path] = ph
	if *hs.Paths[path].Score != 95 || hs.Paths[path].Reasons[0] != "ok" {
		t.Fatal("mutating cloned HealthSnapshot affected original")
	}

	req := WorkloadRequest{
		ID:              "wl_1",
		Profile:         ProfileInteractive,
		Source:          "socks5:10801",
		Target:          Endpoint{Host: "example.com", Port: 443},
		StrictBind:      true,
		PinnedInterface: ptr(InterfaceID("iface-1")),
		AllowFallback:   false,
		PolicyRev:       1,
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("valid WorkloadRequest rejected: %v", err)
	}
	badReq := req.Clone()
	badReq.AllowFallback = true
	if err := badReq.Validate(); !errors.Is(err, ErrPolicyRejected) {
		t.Errorf("strictBind+allowFallback should return ErrPolicyRejected, got %v", err)
	}

	dec := SchedulingDecision{
		Seq:       1,
		Workload:  "wl_1",
		PolicyRev: 1,
		Selected:  &path,
		Fallbacks: []PathRef{path},
		Rejected:  []PathRejection{{Path: path, Code: "METERED", Reason: "blocked"}},
		DecidedAt: now,
	}
	decCopy := dec.Clone()
	decCopy.Selected.InterfaceID = "other"
	decCopy.Fallbacks[0].InterfaceID = "other"
	decCopy.Rejected[0].Code = "OTHER"
	if dec.Selected.InterfaceID != "iface-1" || dec.Fallbacks[0].InterfaceID != "iface-1" || dec.Rejected[0].Code != "METERED" {
		t.Fatal("mutating cloned SchedulingDecision affected original")
	}

	lease := ReservationLease{
		ID:        "res_1",
		Path:      path,
		Workload:  "wl_1",
		PolicyRev: 1,
		CreatedAt: now,
		ExpiresAt: now.Add(15 * time.Second),
	}
	if err := lease.Validate(); err != nil {
		t.Fatalf("valid ReservationLease rejected: %v", err)
	}
	lease.ExpiresAt = lease.CreatedAt
	if err := lease.Validate(); err == nil {
		t.Error("lease with ExpiresAt == CreatedAt must fail")
	}

	ts := TransferSession{
		ID:            "tx_1",
		Peer:          "peer_0123456789abcdef",
		State:         TransferStateCompleted,
		SourceSize:    0,
		TotalSHA256:   testEmptySHA256,
		SegmentCount:  0,
		AckedSegments: 0,
		Version:       1,
		Error:         NewError(ErrTimeout, "T", "msg", nil),
	}
	if err := ts.Validate(); err != nil {
		t.Fatalf("valid empty completed TransferSession rejected: %v", err)
	}
	tsCopy := ts.Clone()
	tsCopy.Error.Code = "MUTATED"
	if ts.Error.Code != "T" {
		t.Fatal("mutating cloned TransferSession error affected original")
	}
	badTS := ts
	badTS.SourceSize = 1024
	badTS.SegmentCount = 2
	badTS.AckedSegments = 1
	if err := badTS.Validate(); err == nil {
		t.Error("completed transfer with AckedSegments < SegmentCount must fail")
	}

	seg := SegmentDescriptor{Transfer: "tx_1", ID: 0, Offset: 0, Length: 1024, SHA256: testEmptySHA256}
	if err := seg.Validate(); err != nil {
		t.Fatalf("valid SegmentDescriptor rejected: %v", err)
	}
	segOverflow := seg
	segOverflow.Offset = math.MaxInt64
	if err := segOverflow.Validate(); err == nil {
		t.Error("overflowing SegmentDescriptor must fail")
	}

	ackOK := SegmentAcknowledgement{Transfer: "tx_1", Segment: 0, Attempt: 1, Durability: DurabilityDurableComplete, Accepted: true}
	if err := ackOK.Validate(); err != nil {
		t.Fatalf("valid durable ACK rejected: %v", err)
	}
	ackDup := SegmentAcknowledgement{Transfer: "tx_1", Segment: 0, Attempt: 1, Durability: DurabilityAcked, Accepted: true, Duplicate: true}
	if err := ackDup.Validate(); err != nil {
		t.Fatalf("valid duplicate ACK rejected: %v", err)
	}
	ackIntermediate := SegmentAcknowledgement{Transfer: "tx_1", Segment: 0, Attempt: 1, Durability: DurabilityPersisted, Accepted: false}
	if err := ackIntermediate.Validate(); err != nil {
		t.Fatalf("non-accepted intermediate persisted receipt should be valid: %v", err)
	}
	for _, premature := range []DurabilityState{DurabilityReceived, DurabilityVerified, DurabilityPersisted} {
		ackBad := SegmentAcknowledgement{Transfer: "tx_1", Segment: 0, Attempt: 1, Durability: premature, Accepted: true}
		if err := ackBad.Validate(); !errors.Is(err, ErrIntegrityFailure) {
			t.Errorf("premature accepted ACK (%s) should fail with ErrIntegrityFailure, got %v", premature, err)
		}
	}
	ackBadDup := SegmentAcknowledgement{Transfer: "tx_1", Segment: 0, Attempt: 1, Durability: DurabilityDurableComplete, Accepted: false, Duplicate: true}
	if err := ackBadDup.Validate(); !errors.Is(err, ErrIntegrityFailure) {
		t.Errorf("unaccepted duplicate ACK should fail with ErrIntegrityFailure, got %v", err)
	}
}

func TestValidationErrorBoundaries(t *testing.T) {
	now := time.Now().UTC()
	validPath := PathRef{InterfaceID: "iface-1", Generation: 1, Family: AddressFamilyIPv4}
	validTarget := Endpoint{Host: "198.51.100.5", Port: 443, IsLiteralIP: true, Family: AddressFamilyIPv4}

	// ErrorInfo edge cases.
	if unknownRetry := NewErrorWithRetry(ErrorCategory("Bad"), "C", "m", true, nil); unknownRetry.Category != ErrInternal {
		t.Error("unknown category in NewErrorWithRetry should become ErrInternal")
	}
	if (*ErrorInfo)(nil).Clone() != nil {
		t.Error("nil ErrorInfo.Clone must return nil")
	}

	// NetworkInterface invalid branches.
	mtuSentinel := SentinelMTUUint32
	badIfaces := []NetworkInterface{
		{Generation: 1, Class: InterfaceClassWiFi, OperState: OperStateUp},
		{ID: "i", Generation: 0, Class: InterfaceClassWiFi, OperState: OperStateUp},
		{ID: "i", Generation: 1, ProfileID: " bad", Class: InterfaceClassWiFi, OperState: OperStateUp},
		{ID: "i", Generation: 1, Class: "bad", OperState: OperStateUp},
		{ID: "i", Generation: 1, Class: InterfaceClassWiFi, OperState: "bad"},
		{ID: "i", Generation: 1, Class: InterfaceClassWiFi, OperState: OperStateUp, EffectiveMTU: &mtuSentinel},
		{ID: "i", Generation: 1, Class: InterfaceClassWiFi, OperState: OperStateUp, Addrs: []AddressInfo{{IP: "bad", PrefixLen: 24, Family: AddressFamilyIPv4}}},
	}
	for i, ni := range badIfaces {
		if err := ni.Validate(); err == nil {
			t.Errorf("badIfaces[%d] unexpectedly accepted", i)
		}
	}

	// PathRef invalid branches.
	badPaths := []PathRef{
		{InterfaceID: "", Generation: 1, Family: AddressFamilyIPv4},
		{InterfaceID: "i", Generation: 0, Family: AddressFamilyIPv4},
		{InterfaceID: "i", Generation: 1, Family: "bad"},
	}
	for i, p := range badPaths {
		if err := p.Validate(); err == nil {
			t.Errorf("badPaths[%d] unexpectedly accepted", i)
		}
	}

	// MetricSample invalid path/target.
	if err := (MetricSample{Path: PathRef{}, Target: validTarget, Timestamp: now}).Validate(); err == nil {
		t.Error("invalid MetricSample path must fail")
	}
	if err := (MetricSample{Path: validPath, Target: Endpoint{}, Timestamp: now}).Validate(); err == nil {
		t.Error("invalid MetricSample target must fail")
	}

	// PathHealth invalid branches.
	scoreBad := 101
	badPH := []PathHealth{
		{State: "BAD", Confidence: ConfidenceHigh},
		{State: PathHealthHealthy, Confidence: "BAD"},
		{State: PathHealthHealthy, Confidence: ConfidenceHigh, Score: &scoreBad},
		{State: PathHealthHealthy, Confidence: ConfidenceHigh, LastValidAt: time.Now().In(time.FixedZone("X", 3600))},
	}
	for i, ph := range badPH {
		if err := ph.Validate(); err == nil {
			t.Errorf("badPH[%d] unexpectedly accepted", i)
		}
	}

	// WorkloadRequest invalid branches.
	badPinned := InterfaceID("")
	badReqs := []WorkloadRequest{
		{ID: "", Profile: ProfileBalanced, Source: "s", Target: validTarget, PolicyRev: 1},
		{ID: "w", Profile: "bad", Source: "s", Target: validTarget, PolicyRev: 1},
		{ID: "w", Profile: ProfileBalanced, Source: " ", Target: validTarget, PolicyRev: 1},
		{ID: "w", Profile: ProfileBalanced, Source: "s", Target: Endpoint{}, PolicyRev: 1},
		{ID: "w", Profile: ProfileBalanced, Source: "s", Target: validTarget, PinnedInterface: &badPinned, PolicyRev: 1},
	}
	for i, r := range badReqs {
		if err := r.Validate(); err == nil {
			t.Errorf("badReqs[%d] unexpectedly accepted", i)
		}
	}

	// ReservationLease invalid branches.
	badLeases := []ReservationLease{
		{ID: "", Path: validPath, Workload: "w", PolicyRev: 1, CreatedAt: now, ExpiresAt: now.Add(time.Second)},
		{ID: "r", Path: PathRef{}, Workload: "w", PolicyRev: 1, CreatedAt: now, ExpiresAt: now.Add(time.Second)},
		{ID: "r", Path: validPath, Workload: "", PolicyRev: 1, CreatedAt: now, ExpiresAt: now.Add(time.Second)},
		{ID: "r", Path: validPath, Workload: "w", PolicyRev: 0, CreatedAt: now, ExpiresAt: now.Add(time.Second)},
		{ID: "r", Path: validPath, Workload: "w", PolicyRev: 1, CreatedAt: time.Time{}, ExpiresAt: now},
		{ID: "r", Path: validPath, Workload: "w", PolicyRev: 1, CreatedAt: now, ExpiresAt: time.Time{}},
	}
	for i, l := range badLeases {
		if err := l.Validate(); err == nil {
			t.Errorf("badLeases[%d] unexpectedly accepted", i)
		}
	}

	// TransferSession, SegmentDescriptor, SegmentAcknowledgement invalid branches.
	badTS := []TransferSession{
		{ID: "", Peer: "p", State: TransferStatePending, TotalSHA256: testEmptySHA256},
		{ID: "t", Peer: "", State: TransferStatePending, TotalSHA256: testEmptySHA256},
		{ID: "t", Peer: "p", State: "BAD", TotalSHA256: testEmptySHA256},
		{ID: "t", Peer: "p", State: TransferStatePending, SourceSize: -1, TotalSHA256: testEmptySHA256},
		{ID: "t", Peer: "p", State: TransferStatePending, SourceSize: 0, TotalSHA256: "bad"},
		{ID: "t", Peer: "p", State: TransferStatePending, SegmentCount: -1, TotalSHA256: testEmptySHA256},
		{ID: "t", Peer: "p", State: TransferStatePending, SourceSize: 10, SegmentCount: 1, AckedSegments: 2, TotalSHA256: testEmptySHA256},
		{ID: "t", Peer: "p", State: TransferStatePending, SourceSize: 0, SegmentCount: 1, TotalSHA256: testEmptySHA256},
	}
	for i, s := range badTS {
		if err := s.Validate(); err == nil {
			t.Errorf("badTS[%d] unexpectedly accepted", i)
		}
	}
	badSegs := []SegmentDescriptor{
		{Transfer: "", Offset: 0, Length: 1},
		{Transfer: "t", Offset: -1, Length: 1},
		{Transfer: "t", Offset: 0, Length: 0},
		{Transfer: "t", Offset: 0, Length: 1, SHA256: "bad"},
	}
	for i, seg := range badSegs {
		if err := seg.Validate(); err == nil {
			t.Errorf("badSegs[%d] unexpectedly accepted", i)
		}
	}
	badAcks := []SegmentAcknowledgement{
		{Transfer: "", Attempt: 1, Durability: DurabilityReceived},
		{Transfer: "t", Attempt: 0, Durability: DurabilityReceived},
		{Transfer: "t", Attempt: 1, Durability: "BAD"},
	}
	for i, ack := range badAcks {
		if err := ack.Validate(); err == nil {
			t.Errorf("badAcks[%d] unexpectedly accepted", i)
		}
	}
}
