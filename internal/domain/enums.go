package domain

const (
	// MinValidIPv4MTU is the minimum IPv4 MTU (RFC 791), used for protocol-specific eligibility.
	MinValidIPv4MTU uint32 = 576
	// MinValidIPv6MTU is the minimum IPv6 MTU (RFC 8200), used for protocol-specific eligibility.
	MinValidIPv6MTU uint32 = 1280
	// SentinelMTUUint32 is the native unavailable sentinel (4294967295 / wrapped -1).
	SentinelMTUUint32 uint32 = 0xFFFFFFFF
)

// InterfaceClass classifies an OS-exposed network interface conservatively.
type InterfaceClass string

const (
	InterfaceClassWiFi      InterfaceClass = "wifi"
	InterfaceClassEthernet  InterfaceClass = "ethernet"
	InterfaceClassUSBTether InterfaceClass = "usb-tether"
	InterfaceClassCellular  InterfaceClass = "cellular"
	InterfaceClassLoopback  InterfaceClass = "loopback"
	InterfaceClassVirtual   InterfaceClass = "virtual"
	InterfaceClassTunnel    InterfaceClass = "tunnel"
	InterfaceClassUnknown   InterfaceClass = "unknown"
)

// Valid reports whether c is a defined InterfaceClass.
func (c InterfaceClass) Valid() bool {
	switch c {
	case InterfaceClassWiFi,
		InterfaceClassEthernet,
		InterfaceClassUSBTether,
		InterfaceClassCellular,
		InterfaceClassLoopback,
		InterfaceClassVirtual,
		InterfaceClassTunnel,
		InterfaceClassUnknown:
		return true
	default:
		return false
	}
}

// OperState represents an adapter's operational link status.
type OperState string

const (
	OperStateUp      OperState = "up"
	OperStateDown    OperState = "down"
	OperStateUnknown OperState = "unknown"
)

// Valid reports whether s is a defined OperState.
func (s OperState) Valid() bool {
	switch s {
	case OperStateUp, OperStateDown, OperStateUnknown:
		return true
	default:
		return false
	}
}

// AddressFamily identifies the IP transport family used in PathRef and Endpoint.
type AddressFamily string

const (
	AddressFamilyIPv4 AddressFamily = "tcp4"
	AddressFamilyIPv6 AddressFamily = "tcp6"
)

// Valid reports whether f is "tcp4" or "tcp6".
func (f AddressFamily) Valid() bool {
	return f == AddressFamilyIPv4 || f == AddressFamilyIPv6
}

// WorkloadProfile is the closed set of explicit workload classification profiles.
type WorkloadProfile string

const (
	ProfileInteractive  WorkloadProfile = "interactive"
	ProfileBalanced     WorkloadProfile = "balanced"
	ProfileBulkTransfer WorkloadProfile = "bulk-transfer"
)

// Valid reports whether p is a defined WorkloadProfile.
func (p WorkloadProfile) Valid() bool {
	switch p {
	case ProfileInteractive, ProfileBalanced, ProfileBulkTransfer:
		return true
	default:
		return false
	}
}

// DurabilityState tracks segment persistence progression on the receiver side.
type DurabilityState string

const (
	DurabilityReceived        DurabilityState = "received"
	DurabilityVerified        DurabilityState = "verified"
	DurabilityPersisted       DurabilityState = "persisted"
	DurabilityDurableComplete DurabilityState = "durable-complete"
	DurabilityAcked           DurabilityState = "acked"
)

// Valid reports whether d is a defined DurabilityState.
func (d DurabilityState) Valid() bool {
	switch d {
	case DurabilityReceived,
		DurabilityVerified,
		DurabilityPersisted,
		DurabilityDurableComplete,
		DurabilityAcked:
		return true
	default:
		return false
	}
}

// CanAcceptACK reports whether this durability level satisfies the contract allowing Accepted=true.
// Per TRANSFER_RECOVERY.md §2 and STATE_MACHINES.md §8, persisted file bytes precede the required
// SQLite synchronous=FULL commit; only durable-complete and acked segments may emit Accepted=true.
func (d DurabilityState) CanAcceptACK() bool {
	switch d {
	case DurabilityDurableComplete, DurabilityAcked:
		return true
	default:
		return false
	}
}

// DNSMode distinguishes interface-bound DNS resolution from OS fallback.
type DNSMode string

const (
	DNSModeBound       DNSMode = "bound"
	DNSModeOSFallback  DNSMode = "os-resolver-fallback"
	DNSModeUnavailable DNSMode = "unavailable"
)

// Valid reports whether m is empty (unprobed) or a defined DNSMode.
func (m DNSMode) Valid() bool {
	switch m {
	case "", DNSModeBound, DNSModeOSFallback, DNSModeUnavailable:
		return true
	default:
		return false
	}
}

// ConfidenceLevel communicates measurement/health certainty.
type ConfidenceLevel string

const (
	ConfidenceHigh    ConfidenceLevel = "high"
	ConfidenceMedium  ConfidenceLevel = "medium"
	ConfidenceLow     ConfidenceLevel = "low"
	ConfidenceUnknown ConfidenceLevel = "unknown"
)

// Valid reports whether c is a defined ConfidenceLevel.
func (c ConfidenceLevel) Valid() bool {
	switch c {
	case ConfidenceHigh, ConfidenceMedium, ConfidenceLow, ConfidenceUnknown:
		return true
	default:
		return false
	}
}
