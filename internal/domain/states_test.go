package domain

import (
	"errors"
	"testing"
)

func TestAppLifecycleStateMachine(t *testing.T) {
	if !CanTransitionAppState(AppStateInit, AppStateStarting) ||
		!CanTransitionAppState(AppStateStarting, AppStateRunning) ||
		!CanTransitionAppState(AppStateStarting, AppStateFailed) ||
		!CanTransitionAppState(AppStateRunning, AppStateDraining) ||
		!CanTransitionAppState(AppStateDraining, AppStateStopped) ||
		!CanTransitionAppState(AppStateFailed, AppStateStopped) {
		t.Error("valid AppState transitions rejected")
	}
	if CanTransitionAppState(AppStateStopped, AppStateRunning) ||
		CanTransitionAppState(AppStateInit, AppStateDraining) ||
		CanTransitionAppState(AppStateRunning, AppStateInit) {
		t.Error("illegal AppState transitions accepted")
	}
}

func TestInterfaceAvailabilityAndFencing(t *testing.T) {
	if !CanTransitionInterfaceState(IfaceStateDetected, IfaceStateEligible) ||
		!CanTransitionInterfaceState(IfaceStateDetected, IfaceStateIneligible) ||
		!CanTransitionInterfaceState(IfaceStateIneligible, IfaceStateEligible) ||
		!CanTransitionInterfaceState(IfaceStateEligible, IfaceStateDisconnected) ||
		!CanTransitionInterfaceState(IfaceStateEligible, IfaceStateRemoved) ||
		!CanTransitionInterfaceState(IfaceStateDisconnected, IfaceStateEligible) ||
		!CanTransitionInterfaceState(IfaceStateRemoved, IfaceStateDetected) {
		t.Error("valid interface state transitions rejected")
	}
	if CanTransitionInterfaceState(IfaceStateRemoved, IfaceStateEligible) {
		t.Error("re-inserted adapter must start at Detected, not Eligible")
	}
	if err := ValidateInterfaceEvent(2, 1, IfaceStateEligible, IfaceStateDisconnected); !errors.Is(err, ErrStaleInterface) {
		t.Errorf("expected ErrStaleInterface for stale event, got %v", err)
	}
	if err := ValidateInterfaceEvent(2, 3, IfaceStateEligible, IfaceStateDisconnected); err != nil {
		t.Errorf("valid fenced interface event rejected: %v", err)
	}
	if err := ValidateInterfaceEvent(2, 2, IfaceStateRemoved, IfaceStateEligible); !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("expected ErrInvalidConfig for illegal transition, got %v", err)
	}
}

func TestPathHealthStateMachine(t *testing.T) {
	if !CanTransitionPathHealth(PathHealthUnknown, PathHealthHealthy) ||
		!CanTransitionPathHealth(PathHealthHealthy, PathHealthDegraded) ||
		!CanTransitionPathHealth(PathHealthDegraded, PathHealthHealthy) ||
		!CanTransitionPathHealth(PathHealthDown, PathHealthHealthy) ||
		!CanTransitionPathHealth(PathHealthHealthy, PathHealthHealthy) {
		t.Error("valid PathHealth transitions rejected")
	}
	if CanTransitionPathHealth(PathHealthState("INVALID"), PathHealthHealthy) {
		t.Error("invalid PathHealthState transition accepted")
	}
}

func TestProxyConnStateMachine(t *testing.T) {
	seq := []ProxyConnState{
		ProxyStateAccepted, ProxyStateHandshaking, ProxyStateAuthorizing,
		ProxyStateAllocating, ProxyStateDialing, ProxyStateRelaying,
		ProxyStateClosing, ProxyStateClosed,
	}
	for i := 0; i < len(seq)-1; i++ {
		if !CanTransitionProxyConn(seq[i], seq[i+1]) {
			t.Errorf("valid proxy transition %s -> %s rejected", seq[i], seq[i+1])
		}
	}
	if !CanTransitionProxyConn(ProxyStateDialing, ProxyStateRejected) ||
		!CanTransitionProxyConn(ProxyStateRejected, ProxyStateClosing) {
		t.Error("valid reject path rejected")
	}
	if CanTransitionProxyConn(ProxyStateRelaying, ProxyStateDialing) {
		t.Error("RELAYING -> DIALING must be forbidden (no established TCP migration)")
	}
	if CanTransitionProxyConn(ProxyStateClosed, ProxyStateAccepted) {
		t.Error("CLOSED must be terminal")
	}
}

func TestWorkloadAllocationStateMachine(t *testing.T) {
	if !CanTransitionWorkloadAllocation(AllocStateSubmitted, AllocStateClassified) ||
		!CanTransitionWorkloadAllocation(AllocStateClassified, AllocStatePolicyChecked) ||
		!CanTransitionWorkloadAllocation(AllocStatePolicyChecked, AllocStateAdmitted) ||
		!CanTransitionWorkloadAllocation(AllocStatePolicyChecked, AllocStateRejected) ||
		!CanTransitionWorkloadAllocation(AllocStateAdmitted, AllocStateActive) ||
		!CanTransitionWorkloadAllocation(AllocStateAdmitted, AllocStateExpired) ||
		!CanTransitionWorkloadAllocation(AllocStateActive, AllocStateReleased) {
		t.Error("valid workload allocation transition rejected")
	}
	if CanTransitionWorkloadAllocation(AllocStateActive, AllocStateExpired) ||
		CanTransitionWorkloadAllocation(AllocStateRejected, AllocStateActive) {
		t.Error("illegal workload allocation transition accepted")
	}
}

func TestReservationStateMachine(t *testing.T) {
	if !CanTransitionReservation(ResStateRequested, ResStatePending) ||
		!CanTransitionReservation(ResStatePending, ResStateActive) ||
		!CanTransitionReservation(ResStatePending, ResStateExpired) ||
		!CanTransitionReservation(ResStatePending, ResStateRevoked) ||
		!CanTransitionReservation(ResStateActive, ResStateReleased) ||
		!CanTransitionReservation(ResStateActive, ResStateRevoked) {
		t.Error("valid reservation transition rejected")
	}
	// MC-01: TTL expiry must NEVER evict an active established connection.
	if CanTransitionReservation(ResStateActive, ResStateExpired) {
		t.Error("ACTIVE -> EXPIRED must be forbidden (MC-01)")
	}
	if !IsReservationTerminal(ResStateExpired) || !IsReservationTerminal(ResStateRevoked) || !IsReservationTerminal(ResStateReleased) {
		t.Error("terminal reservation states not recognized")
	}
	if IsReservationTerminal(ResStateActive) || IsReservationTerminal(ResStatePending) {
		t.Error("active/pending reservations must not be terminal")
	}
}

func TestTransferSessionStateMachine(t *testing.T) {
	if !CanTransitionTransfer(TransferStatePending, TransferStateActive) ||
		!CanTransitionTransfer(TransferStateActive, TransferStatePaused) ||
		!CanTransitionTransfer(TransferStatePaused, TransferStateActive) ||
		!CanTransitionTransfer(TransferStateActive, TransferStateVerifying) ||
		!CanTransitionTransfer(TransferStateVerifying, TransferStateCompleted) ||
		!CanTransitionTransfer(TransferStateActive, TransferStateInterrupted) ||
		!CanTransitionTransfer(TransferStateInterrupted, TransferStatePaused) {
		t.Error("valid transfer transition rejected")
	}
	if CanTransitionTransfer(TransferStateCompleted, TransferStateActive) ||
		CanTransitionTransfer(TransferStateCancelled, TransferStateActive) ||
		CanTransitionTransfer(TransferStateFailed, TransferStateCompleted) {
		t.Error("terminal transfer resurrection must be forbidden")
	}
}

func TestSegmentStateMachine(t *testing.T) {
	seq := []SegmentState{
		SegStatePending, SegStateDispatched, SegStateReceivedBytes,
		SegStateVerified, SegStatePersisted, SegStateDurableComplete, SegStateAcked,
	}
	for i := 0; i < len(seq)-1; i++ {
		if !CanTransitionSegment(seq[i], seq[i+1]) {
			t.Errorf("valid segment transition %s -> %s rejected", seq[i], seq[i+1])
		}
	}
	if !CanTransitionSegment(SegStateAcked, SegStateAcked) {
		t.Error("duplicate ACKED -> ACKED must be permitted as idempotent no-op")
	}
	if !CanTransitionSegment(SegStateVerified, SegStateFailedAttempt) ||
		!CanTransitionSegment(SegStateFailedAttempt, SegStatePending) {
		t.Error("retry path via FAILED_ATTEMPT -> PENDING rejected")
	}
	if CanTransitionSegment(SegStateVerified, SegStateAcked) ||
		CanTransitionSegment(SegStateReceivedBytes, SegStateAcked) ||
		CanTransitionSegment(SegStatePending, SegStateAcked) {
		t.Error("skipping durability before ACKED must be forbidden (MC-06)")
	}
}

func TestPeerConnStateMachine(t *testing.T) {
	seq := []PeerConnState{
		PeerStateConnecting, PeerStateTLSHandshake, PeerStateAuthenticating,
		PeerStateAuthorized, PeerStateActive, PeerStateDraining, PeerStateClosed,
	}
	for i := 0; i < len(seq)-1; i++ {
		if !CanTransitionPeerConn(seq[i], seq[i+1]) {
			t.Errorf("valid peer conn transition %s -> %s rejected", seq[i], seq[i+1])
		}
	}
	if CanTransitionPeerConn(PeerStateClosed, PeerStateActive) ||
		CanTransitionPeerConn(PeerStateRejected, PeerStateActive) {
		t.Error("closed/rejected peer connection must not become active")
	}
}

func TestAllStateEnumsValid(t *testing.T) {
	if !AppStateInit.Valid() || !AppStateStopped.Valid() || AppState("BOGUS").Valid() {
		t.Error("AppState.Valid mismatch")
	}
	if !IfaceStateDetected.Valid() || !IfaceStateRemoved.Valid() || InterfaceAvailabilityState("BOGUS").Valid() {
		t.Error("InterfaceAvailabilityState.Valid mismatch")
	}
	if !PathHealthUnknown.Valid() || !PathHealthDown.Valid() || PathHealthState("BOGUS").Valid() {
		t.Error("PathHealthState.Valid mismatch")
	}
	if !ProxyStateAccepted.Valid() || !ProxyStateClosed.Valid() || ProxyConnState("BOGUS").Valid() {
		t.Error("ProxyConnState.Valid mismatch")
	}
	if !AllocStateSubmitted.Valid() || !AllocStateReleased.Valid() || WorkloadAllocationState("BOGUS").Valid() {
		t.Error("WorkloadAllocationState.Valid mismatch")
	}
	if !ResStateRequested.Valid() || !ResStateReleased.Valid() || ReservationState("BOGUS").Valid() {
		t.Error("ReservationState.Valid mismatch")
	}
	if !TransferStatePending.Valid() || !TransferStateCancelled.Valid() || TransferState("BOGUS").Valid() {
		t.Error("TransferState.Valid mismatch")
	}
	if !SegStatePending.Valid() || !SegStateFailedAttempt.Valid() || SegmentState("BOGUS").Valid() {
		t.Error("SegmentState.Valid mismatch")
	}
	if !PeerStateConnecting.Valid() || !PeerStateClosed.Valid() || PeerConnState("BOGUS").Valid() {
		t.Error("PeerConnState.Valid mismatch")
	}

	if CanTransitionInterfaceState("BOGUS", IfaceStateEligible) {
		t.Error("invalid interface state transition accepted")
	}
	if err := ValidateInterfaceEvent(1, 0, IfaceStateEligible, IfaceStateDisconnected); !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("zero eventGen should fail, got %v", err)
	}
	if CanTransitionPathHealth(PathHealthDegraded, PathHealthDown) == false ||
		CanTransitionPathHealth(PathHealthState("X"), PathHealthState("Y")) {
		t.Error("PathHealth edge mismatch")
	}
	if CanTransitionReservation("BOGUS", ResStatePending) ||
		CanTransitionSegment("BOGUS", SegStatePending) ||
		CanTransitionTransfer("BOGUS", TransferStateActive) {
		t.Error("invalid default branch returned true")
	}
}
