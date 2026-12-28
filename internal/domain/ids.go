package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
)

const (
	// MaxIDLen128 bounds host-scoped identifiers (InterfaceID, NetworkProfileID, PeerID).
	MaxIDLen128 = 128
	// MaxIDLen64 bounds flow/transfer/reservation identifiers (WorkloadID, ReservationID, TransferID).
	MaxIDLen64 = 64
	// SHA256HexLen is the exact lowercase hex length of a SHA-256 digest.
	SHA256HexLen = 64
)

// ProcessInstanceID identifies one OS process run (MOD-01 / MC-03).
// It is freshly generated on startup and must never be restored from SQLite.
type ProcessInstanceID string

// NewProcessInstanceID generates a random opaque ProcessInstanceID.
func NewProcessInstanceID() (ProcessInstanceID, error) {
	s, err := newOpaqueID("proc", 16)
	return ProcessInstanceID(s), err
}

// Validate checks that id is non-empty, bounded, and free of control/whitespace characters.
func (id ProcessInstanceID) Validate() error {
	return validateOpaqueID("ProcessInstanceID", string(id), MaxIDLen64, true)
}

// InterfaceID is an ephemeral host-scoped key for a live network adapter slot.
// Never treat raw display names or MAC addresses as universally authoritative InterfaceIDs.
type InterfaceID string

// Validate checks that id is non-empty, bounded, and free of control/whitespace characters.
func (id InterfaceID) Validate() error {
	return validateOpaqueID("InterfaceID", string(id), MaxIDLen128, true)
}

// InterfaceGeneration is a monotonic counter (>= 1) fencing stale interface observations.
// Zero is the invalid zero value.
type InterfaceGeneration uint64

// Validate reports whether g is >= 1.
func (g InterfaceGeneration) Validate() error {
	if g < 1 {
		return NewError(ErrInvalidConfig, "INVALID_INTERFACE_GEN", "interface generation must be >= 1", nil)
	}
	return nil
}

// Next returns g+1 or an error on uint64 overflow.
func (g InterfaceGeneration) Next() (InterfaceGeneration, error) {
	if g == math.MaxUint64 {
		return 0, NewError(ErrInternal, "GEN_OVERFLOW", "interface generation overflow", nil)
	}
	return g + 1, nil
}

// NetworkProfileID identifies the attached network (distinct from physical hardware).
// An empty value indicates an unknown/unavailable profile.
type NetworkProfileID string

// Validate checks that id is either empty or a valid bounded identifier.
func (id NetworkProfileID) Validate() error {
	return validateOpaqueID("NetworkProfileID", string(id), MaxIDLen128, false)
}

// WorkloadID uniquely identifies an active proxy flow or transfer workload.
type WorkloadID string

// NewWorkloadID generates a random opaque WorkloadID.
func NewWorkloadID() (WorkloadID, error) {
	s, err := newOpaqueID("wl", 16)
	return WorkloadID(s), err
}

// Validate checks that id is non-empty, bounded, and printable.
func (id WorkloadID) Validate() error {
	return validateOpaqueID("WorkloadID", string(id), MaxIDLen64, true)
}

// PolicyRevision is a monotonic counter (>= 1) bumped on every validated policy/config change.
type PolicyRevision uint64

// Validate reports whether r is >= 1.
func (r PolicyRevision) Validate() error {
	if r < 1 {
		return NewError(ErrInvalidConfig, "INVALID_POLICY_REV", "policy revision must be >= 1", nil)
	}
	return nil
}

// Next returns r+1 or an error on uint64 overflow.
func (r PolicyRevision) Next() (PolicyRevision, error) {
	if r == math.MaxUint64 {
		return 0, NewError(ErrInternal, "POLICY_REV_OVERFLOW", "policy revision overflow", nil)
	}
	return r + 1, nil
}

// ReservationID uniquely identifies a resource reservation lease issued by ReservationLedger.
type ReservationID string

// NewReservationID generates a random opaque ReservationID.
func NewReservationID() (ReservationID, error) {
	s, err := newOpaqueID("res", 16)
	return ReservationID(s), err
}

// Validate checks that id is non-empty, bounded, and printable.
func (id ReservationID) Validate() error {
	return validateOpaqueID("ReservationID", string(id), MaxIDLen64, true)
}

// TransferID correlates a file transfer session across sender and receiver.
type TransferID string

// NewTransferID generates a random opaque TransferID.
func NewTransferID() (TransferID, error) {
	s, err := newOpaqueID("tx", 16)
	return TransferID(s), err
}

// Validate checks that id is non-empty, bounded, and printable.
func (id TransferID) Validate() error {
	return validateOpaqueID("TransferID", string(id), MaxIDLen64, true)
}

// SegmentID is the zero-based segment index within a TransferID.
type SegmentID uint32

// AttemptID is a monotonic counter (>= 1) per segment fencing retries and late ACKs.
type AttemptID uint64

// Validate reports whether a is >= 1.
func (a AttemptID) Validate() error {
	if a < 1 {
		return NewError(ErrInvalidConfig, "INVALID_ATTEMPT_ID", "attempt id must be >= 1", nil)
	}
	return nil
}

// Next returns a+1 or an error on uint64 overflow.
func (a AttemptID) Next() (AttemptID, error) {
	if a == math.MaxUint64 {
		return 0, NewError(ErrInternal, "ATTEMPT_OVERFLOW", "attempt id overflow", nil)
	}
	return a + 1, nil
}

// PeerID identifies an authenticated peer derived from certificate SPKI fingerprint.
// Never derive PeerID from an untrusted IP address or hostname alone.
type PeerID string

// Validate checks that id is non-empty, bounded, and printable.
func (id PeerID) Validate() error {
	return validateOpaqueID("PeerID", string(id), MaxIDLen128, true)
}

// ValidateSHA256Hex validates that s is exactly 64 lowercase hexadecimal characters.
func ValidateSHA256Hex(s string) error {
	if len(s) != SHA256HexLen {
		return NewError(ErrIntegrityFailure, "INVALID_SHA256_LEN", "sha256 hex must be 64 characters", nil)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLowerHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')
		if !isLowerHex {
			return NewError(ErrIntegrityFailure, "INVALID_SHA256_HEX", "sha256 hex must contain lowercase [0-9a-f] only", nil)
		}
	}
	return nil
}

func newOpaqueID(prefix string, randomBytes int) (string, error) {
	buf := make([]byte, randomBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", NewError(ErrInternal, "RAND_FAILURE", "failed to generate opaque identifier", err)
	}
	return prefix + "_" + hex.EncodeToString(buf), nil
}

func validateOpaqueID(kind, val string, maxLen int, required bool) error {
	if val == "" {
		if required {
			return NewError(ErrInvalidConfig, "EMPTY_ID", fmt.Sprintf("%s must not be empty", kind), nil)
		}
		return nil
	}
	if len(val) > maxLen {
		return NewError(ErrInvalidConfig, "ID_TOO_LONG", fmt.Sprintf("%s exceeds max length %d", kind, maxLen), nil)
	}
	if strings.TrimSpace(val) != val {
		return NewError(ErrInvalidConfig, "ID_WHITESPACE", fmt.Sprintf("%s must not have leading or trailing whitespace", kind), nil)
	}
	for i := 0; i < len(val); i++ {
		c := val[i]
		if c <= 0x20 || c >= 0x7f {
			return NewError(ErrInvalidConfig, "ID_INVALID_CHAR", fmt.Sprintf("%s contains invalid character", kind), nil)
		}
	}
	return nil
}
