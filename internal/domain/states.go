package domain

// This file implements the pure, hardware-independent transition guards for all 9
// runtime state machines specified in docs/architecture/STATE_MACHINES.md.
// External invariants requiring locks, storage, or network state remain the responsibility
// of each state machine's owning service.

// --- 1. Application Lifecycle (MOD-01) ---

// AppState represents the process lifecycle state.
type AppState string

const (
	AppStateInit     AppState = "INIT"
	AppStateStarting AppState = "STARTING"
	AppStateRunning  AppState = "RUNNING"
	AppStateDraining AppState = "DRAINING"
	AppStateFailed   AppState = "FAILED"
	AppStateStopped  AppState = "STOPPED"
)

// Valid reports whether s is a defined AppState.
func (s AppState) Valid() bool {
	switch s {
	case AppStateInit, AppStateStarting, AppStateRunning, AppStateDraining, AppStateFailed, AppStateStopped:
		return true
	default:
		return false
	}
}

// CanTransitionAppState validates MOD-01 lifecycle transitions.
// STOPPED is terminal (restart requires a fresh process); INIT -> DRAINING is illegal.
func CanTransitionAppState(from, to AppState) bool {
	switch from {
	case AppStateInit:
		return to == AppStateStarting
	case AppStateStarting:
		return to == AppStateRunning || to == AppStateFailed || to == AppStateDraining
	case AppStateRunning:
		return to == AppStateDraining
	case AppStateDraining:
		return to == AppStateStopped
	case AppStateFailed:
		return to == AppStateStopped
	default:
		return false
	}
}

// --- 2. Network Interface Availability (MOD-04) ---

// InterfaceAvailabilityState represents an adapter slot's runtime availability.
type InterfaceAvailabilityState string

const (
	IfaceStateDetected     InterfaceAvailabilityState = "Detected"
	IfaceStateEligible     InterfaceAvailabilityState = "Eligible"
	IfaceStateIneligible   InterfaceAvailabilityState = "Ineligible"
	IfaceStateDisconnected InterfaceAvailabilityState = "Disconnected"
	IfaceStateRemoved      InterfaceAvailabilityState = "Removed"
)

// Valid reports whether s is a defined InterfaceAvailabilityState.
func (s InterfaceAvailabilityState) Valid() bool {
	switch s {
	case IfaceStateDetected, IfaceStateEligible, IfaceStateIneligible, IfaceStateDisconnected, IfaceStateRemoved:
		return true
	default:
		return false
	}
}

// CanTransitionInterfaceState validates MOD-04 interface state transitions.
func CanTransitionInterfaceState(from, to InterfaceAvailabilityState) bool {
	switch from {
	case IfaceStateDetected:
		return to == IfaceStateEligible || to == IfaceStateIneligible
	case IfaceStateIneligible:
		return to == IfaceStateEligible || to == IfaceStateRemoved
	case IfaceStateEligible:
		return to == IfaceStateDisconnected || to == IfaceStateRemoved || to == IfaceStateIneligible
	case IfaceStateDisconnected:
		return to == IfaceStateEligible || to == IfaceStateRemoved
	case IfaceStateRemoved:
		return to == IfaceStateDetected
	default:
		return false
	}
}

// ValidateInterfaceEvent enforces generation monotonicity alongside state transition validity.
// Events carrying eventGen < currentGen are stale and rejected with ErrStaleInterface.
func ValidateInterfaceEvent(currentGen, eventGen InterfaceGeneration, from, to InterfaceAvailabilityState) error {
	if err := eventGen.Validate(); err != nil {
		return err
	}
	if eventGen < currentGen {
		return NewError(ErrStaleInterface, "STALE_IFACE_EVENT", "event generation precedes current generation", nil)
	}
	if !CanTransitionInterfaceState(from, to) {
		return NewError(ErrInvalidConfig, "ILLEGAL_IFACE_TRANSITION", "illegal interface state transition", nil)
	}
	return nil
}

// --- 3. Path Health (MOD-07) ---

// PathHealthState represents scored reachability/health state for one PathRef.
type PathHealthState string

const (
	PathHealthUnknown  PathHealthState = "UNKNOWN"
	PathHealthHealthy  PathHealthState = "HEALTHY"
	PathHealthDegraded PathHealthState = "DEGRADED"
	PathHealthDown     PathHealthState = "DOWN"
)

// Valid reports whether s is a defined PathHealthState.
func (s PathHealthState) Valid() bool {
	switch s {
	case PathHealthUnknown, PathHealthHealthy, PathHealthDegraded, PathHealthDown:
		return true
	default:
		return false
	}
}

// CanTransitionPathHealth validates MOD-07 path health transitions.
// Same-state updates are allowed so evaluators may refresh scores without flapping.
func CanTransitionPathHealth(from, to PathHealthState) bool {
	if !from.Valid() || !to.Valid() {
		return false
	}
	if from == to {
		return true
	}
	switch from {
	case PathHealthUnknown:
		return to == PathHealthHealthy || to == PathHealthDegraded || to == PathHealthDown
	case PathHealthHealthy:
		return to == PathHealthDegraded || to == PathHealthDown || to == PathHealthUnknown
	case PathHealthDegraded:
		return to == PathHealthHealthy || to == PathHealthDown || to == PathHealthUnknown
	case PathHealthDown:
		return to == PathHealthHealthy || to == PathHealthDegraded || to == PathHealthUnknown
	default:
		return false
	}
}

// --- 4. Proxy Connection Lifecycle (MOD-11) ---

// ProxyConnState represents one SOCKS5 TCP CONNECT session's lifecycle state.
type ProxyConnState string

const (
	ProxyStateAccepted    ProxyConnState = "ACCEPTED"
	ProxyStateHandshaking ProxyConnState = "HANDSHAKING"
	ProxyStateAuthorizing ProxyConnState = "AUTHORIZING"
	ProxyStateAllocating  ProxyConnState = "ALLOCATING"
	ProxyStateDialing     ProxyConnState = "DIALING"
	ProxyStateRelaying    ProxyConnState = "RELAYING"
	ProxyStateRejected    ProxyConnState = "REJECTED"
	ProxyStateClosing     ProxyConnState = "CLOSING"
	ProxyStateClosed      ProxyConnState = "CLOSED"
)

// Valid reports whether s is a defined ProxyConnState.
func (s ProxyConnState) Valid() bool {
	switch s {
	case ProxyStateAccepted, ProxyStateHandshaking, ProxyStateAuthorizing, ProxyStateAllocating,
		ProxyStateDialing, ProxyStateRelaying, ProxyStateRejected, ProxyStateClosing, ProxyStateClosed:
		return true
	default:
		return false
	}
}

// CanTransitionProxyConn validates MOD-11 SOCKS5 connection transitions.
// RELAYING -> DIALING is forbidden because established TCP connections never migrate mid-stream.
func CanTransitionProxyConn(from, to ProxyConnState) bool {
	switch from {
	case ProxyStateAccepted:
		return to == ProxyStateHandshaking || to == ProxyStateRejected || to == ProxyStateClosing
	case ProxyStateHandshaking:
		return to == ProxyStateAuthorizing || to == ProxyStateRejected || to == ProxyStateClosing
	case ProxyStateAuthorizing:
		return to == ProxyStateAllocating || to == ProxyStateRejected || to == ProxyStateClosing
	case ProxyStateAllocating:
		return to == ProxyStateDialing || to == ProxyStateRejected || to == ProxyStateClosing
	case ProxyStateDialing:
		return to == ProxyStateRelaying || to == ProxyStateRejected || to == ProxyStateClosing
	case ProxyStateRelaying:
		return to == ProxyStateClosing
	case ProxyStateRejected:
		return to == ProxyStateClosing
	case ProxyStateClosing:
		return to == ProxyStateClosed
	default:
		return false
	}
}

// --- 5. Workload Allocation (MOD-09) ---

// WorkloadAllocationState tracks a workload's admission lifecycle in MOD-09.
type WorkloadAllocationState string

const (
	AllocStateSubmitted     WorkloadAllocationState = "SUBMITTED"
	AllocStateClassified    WorkloadAllocationState = "CLASSIFIED"
	AllocStatePolicyChecked WorkloadAllocationState = "POLICY_CHECKED"
	AllocStateAdmitted      WorkloadAllocationState = "ADMITTED"
	AllocStateActive        WorkloadAllocationState = "ACTIVE"
	AllocStateRejected      WorkloadAllocationState = "REJECTED"
	AllocStateExpired       WorkloadAllocationState = "EXPIRED"
	AllocStateReleased      WorkloadAllocationState = "RELEASED"
)

// Valid reports whether s is a defined WorkloadAllocationState.
func (s WorkloadAllocationState) Valid() bool {
	switch s {
	case AllocStateSubmitted, AllocStateClassified, AllocStatePolicyChecked, AllocStateAdmitted,
		AllocStateActive, AllocStateRejected, AllocStateExpired, AllocStateReleased:
		return true
	default:
		return false
	}
}

// CanTransitionWorkloadAllocation validates MOD-09 workload allocation transitions.
func CanTransitionWorkloadAllocation(from, to WorkloadAllocationState) bool {
	switch from {
	case AllocStateSubmitted:
		return to == AllocStateClassified
	case AllocStateClassified:
		return to == AllocStatePolicyChecked
	case AllocStatePolicyChecked:
		return to == AllocStateAdmitted || to == AllocStateRejected
	case AllocStateAdmitted:
		return to == AllocStateActive || to == AllocStateExpired || to == AllocStateReleased
	case AllocStateActive:
		return to == AllocStateReleased
	default:
		return false
	}
}

// --- 6. Resource Reservation (MOD-10, MC-01) ---

// ReservationState tracks a path capacity lease in ReservationLedger.
type ReservationState string

const (
	ResStateRequested ReservationState = "REQUESTED"
	ResStatePending   ReservationState = "PENDING"
	ResStateActive    ReservationState = "ACTIVE"
	ResStateExpired   ReservationState = "EXPIRED"
	ResStateRevoked   ReservationState = "REVOKED"
	ResStateReleased  ReservationState = "RELEASED"
)

// Valid reports whether s is a defined ReservationState.
func (s ReservationState) Valid() bool {
	switch s {
	case ResStateRequested, ResStatePending, ResStateActive, ResStateExpired, ResStateRevoked, ResStateReleased:
		return true
	default:
		return false
	}
}

// CanTransitionReservation validates MOD-10 reservation transitions.
// Crucially, ACTIVE -> EXPIRED is forbidden (MC-01): TTL expiry only reclaims PENDING reservations.
func CanTransitionReservation(from, to ReservationState) bool {
	switch from {
	case ResStateRequested:
		return to == ResStatePending || to == ResStateRevoked
	case ResStatePending:
		return to == ResStateActive || to == ResStateExpired || to == ResStateRevoked || to == ResStateReleased
	case ResStateActive:
		return to == ResStateReleased || to == ResStateRevoked
	default:
		return false
	}
}

// IsReservationTerminal reports whether s is a terminal reservation state where duplicate Release is a no-op.
func IsReservationTerminal(s ReservationState) bool {
	return s == ResStateExpired || s == ResStateRevoked || s == ResStateReleased
}

// --- 7. Transfer Session (MOD-14) ---

// TransferState tracks a multipath transfer session's lifecycle.
type TransferState string

const (
	TransferStatePending     TransferState = "PENDING"
	TransferStateActive      TransferState = "ACTIVE"
	TransferStatePaused      TransferState = "PAUSED"
	TransferStateVerifying   TransferState = "VERIFYING"
	TransferStateInterrupted TransferState = "INTERRUPTED"
	TransferStateCompleted   TransferState = "COMPLETED"
	TransferStateFailed      TransferState = "FAILED"
	TransferStateCancelled   TransferState = "CANCELLED"
)

// Valid reports whether s is a defined TransferState.
func (s TransferState) Valid() bool {
	switch s {
	case TransferStatePending, TransferStateActive, TransferStatePaused, TransferStateVerifying,
		TransferStateInterrupted, TransferStateCompleted, TransferStateFailed, TransferStateCancelled:
		return true
	default:
		return false
	}
}

// CanTransitionTransfer validates MOD-14 transfer session transitions.
// COMPLETED, CANCELLED, and FAILED are terminal (no resurrection without a new transfer).
func CanTransitionTransfer(from, to TransferState) bool {
	switch from {
	case TransferStatePending:
		return to == TransferStateActive || to == TransferStateInterrupted || to == TransferStateCancelled || to == TransferStateFailed
	case TransferStateActive:
		return to == TransferStatePaused || to == TransferStateVerifying || to == TransferStateInterrupted ||
			to == TransferStateFailed || to == TransferStateCancelled
	case TransferStatePaused:
		return to == TransferStateActive || to == TransferStateCancelled
	case TransferStateVerifying:
		return to == TransferStateCompleted || to == TransferStateFailed || to == TransferStateCancelled
	case TransferStateInterrupted:
		return to == TransferStatePaused || to == TransferStateFailed || to == TransferStateCancelled
	default:
		return false
	}
}

// --- 8. Individual Segment (MOD-15/17/18) ---

// SegmentState tracks one segment attempt through receiver durability and ACK.
type SegmentState string

const (
	SegStatePending         SegmentState = "PENDING"
	SegStateDispatched      SegmentState = "DISPATCHED"
	SegStateReceivedBytes   SegmentState = "RECEIVED_BYTES"
	SegStateVerified        SegmentState = "VERIFIED"
	SegStatePersisted       SegmentState = "PERSISTED"
	SegStateDurableComplete SegmentState = "DURABLE_COMPLETE"
	SegStateAcked           SegmentState = "ACKED"
	SegStateFailedAttempt   SegmentState = "FAILED_ATTEMPT"
)

// Valid reports whether s is a defined SegmentState.
func (s SegmentState) Valid() bool {
	switch s {
	case SegStatePending, SegStateDispatched, SegStateReceivedBytes, SegStateVerified,
		SegStatePersisted, SegStateDurableComplete, SegStateAcked, SegStateFailedAttempt:
		return true
	default:
		return false
	}
}

// CanTransitionSegment validates segment lifecycle transitions.
// Skipping directly to ACKED before DURABLE_COMPLETE is forbidden (MC-06).
// Duplicate ACKED -> ACKED is permitted as an idempotent no-op (MC-04).
func CanTransitionSegment(from, to SegmentState) bool {
	switch from {
	case SegStatePending:
		return to == SegStateDispatched
	case SegStateDispatched:
		return to == SegStateReceivedBytes || to == SegStateFailedAttempt
	case SegStateReceivedBytes:
		return to == SegStateVerified || to == SegStateFailedAttempt
	case SegStateVerified:
		return to == SegStatePersisted || to == SegStateFailedAttempt
	case SegStatePersisted:
		return to == SegStateDurableComplete || to == SegStateFailedAttempt
	case SegStateDurableComplete:
		return to == SegStateAcked
	case SegStateAcked:
		return to == SegStateAcked // idempotent duplicate ACK
	case SegStateFailedAttempt:
		return to == SegStatePending
	default:
		return false
	}
}

// --- 9. Peer Connection (MOD-16/21) ---

// PeerConnState tracks an NWTP/1 TLS 1.3 peer worker connection.
type PeerConnState string

const (
	PeerStateConnecting     PeerConnState = "CONNECTING"
	PeerStateTLSHandshake   PeerConnState = "TLS_HANDSHAKE"
	PeerStateAuthenticating PeerConnState = "AUTHENTICATING"
	PeerStateAuthorized     PeerConnState = "AUTHORIZED"
	PeerStateActive         PeerConnState = "ACTIVE"
	PeerStateDraining       PeerConnState = "DRAINING"
	PeerStateRejected       PeerConnState = "REJECTED"
	PeerStateClosed         PeerConnState = "CLOSED"
)

// Valid reports whether s is a defined PeerConnState.
func (s PeerConnState) Valid() bool {
	switch s {
	case PeerStateConnecting, PeerStateTLSHandshake, PeerStateAuthenticating, PeerStateAuthorized,
		PeerStateActive, PeerStateDraining, PeerStateRejected, PeerStateClosed:
		return true
	default:
		return false
	}
}

// CanTransitionPeerConn validates MOD-16/21 peer connection transitions.
func CanTransitionPeerConn(from, to PeerConnState) bool {
	switch from {
	case PeerStateConnecting:
		return to == PeerStateTLSHandshake || to == PeerStateRejected || to == PeerStateClosed
	case PeerStateTLSHandshake:
		return to == PeerStateAuthenticating || to == PeerStateRejected || to == PeerStateClosed
	case PeerStateAuthenticating:
		return to == PeerStateAuthorized || to == PeerStateRejected || to == PeerStateClosed
	case PeerStateAuthorized:
		return to == PeerStateActive || to == PeerStateRejected || to == PeerStateDraining || to == PeerStateClosed
	case PeerStateActive:
		return to == PeerStateDraining || to == PeerStateClosed
	case PeerStateDraining:
		return to == PeerStateClosed
	case PeerStateRejected:
		return to == PeerStateClosed
	default:
		return false
	}
}
