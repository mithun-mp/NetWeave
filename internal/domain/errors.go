package domain

import (
	"errors"
	"fmt"
)

// ErrorCategory is the closed set of 15 error categories defined in ERROR_CONTRACTS.md.
// Implementing error allows callers to match categories directly with errors.Is(err, domain.ErrTimeout).
type ErrorCategory string

const (
	ErrInvalidConfig         ErrorCategory = "ErrInvalidConfig"
	ErrUnsupportedCapability ErrorCategory = "ErrUnsupportedCapability"
	ErrStaleInterface        ErrorCategory = "ErrStaleInterface"
	ErrNoEligiblePath        ErrorCategory = "ErrNoEligiblePath"
	ErrPolicyRejected        ErrorCategory = "ErrPolicyRejected"
	ErrBindFailed            ErrorCategory = "ErrBindFailed"
	ErrDNSFailure            ErrorCategory = "ErrDNSFailure"
	ErrTimeout               ErrorCategory = "ErrTimeout"
	ErrAuthFailure           ErrorCategory = "ErrAuthFailure"
	ErrIntegrityFailure      ErrorCategory = "ErrIntegrityFailure"
	ErrStorageExhausted      ErrorCategory = "ErrStorageExhausted"
	ErrDatabase              ErrorCategory = "ErrDatabase"
	ErrResourceExhausted     ErrorCategory = "ErrResourceExhausted"
	ErrCanceled              ErrorCategory = "ErrCanceled"
	ErrInternal              ErrorCategory = "ErrInternal"
)

// Error implements the error interface for category sentinels.
func (c ErrorCategory) Error() string {
	return string(c)
}

// Valid reports whether c is one of the 15 closed error categories.
func (c ErrorCategory) Valid() bool {
	switch c {
	case ErrInvalidConfig,
		ErrUnsupportedCapability,
		ErrStaleInterface,
		ErrNoEligiblePath,
		ErrPolicyRejected,
		ErrBindFailed,
		ErrDNSFailure,
		ErrTimeout,
		ErrAuthFailure,
		ErrIntegrityFailure,
		ErrStorageExhausted,
		ErrDatabase,
		ErrResourceExhausted,
		ErrCanceled,
		ErrInternal:
		return true
	default:
		return false
	}
}

// DefaultRetryable returns the static baseline retry classification from ERROR_CONTRACTS.md.
// Context-dependent decisions (e.g., full-file vs. single-segment integrity failure, retry budget)
// are stored per instance on ErrorInfo.Retryable.
func (c ErrorCategory) DefaultRetryable() bool {
	switch c {
	case ErrStaleInterface,
		ErrBindFailed,
		ErrDNSFailure,
		ErrTimeout,
		ErrIntegrityFailure,
		ErrDatabase,
		ErrResourceExhausted:
		return true
	default:
		// Never automatically retry ErrAuthFailure, ErrPolicyRejected, ErrInvalidConfig,
		// ErrStorageExhausted, ErrCanceled, ErrUnsupportedCapability, ErrNoEligiblePath, or ErrInternal.
		return false
	}
}

// FallbackEligible reports whether a pre-connect error may fall back to another allowed path
// when the caller's policy explicitly permits fallback.
func (c ErrorCategory) FallbackEligible() bool {
	switch c {
	case ErrUnsupportedCapability,
		ErrStaleInterface,
		ErrBindFailed,
		ErrDNSFailure,
		ErrTimeout,
		ErrIntegrityFailure:
		return true
	default:
		return false
	}
}

// SecuritySensitive reports whether occurrences should be treated as security-audit events
// with extra redaction care.
func (c ErrorCategory) SecuritySensitive() bool {
	switch c {
	case ErrPolicyRejected, ErrAuthFailure, ErrIntegrityFailure:
		return true
	default:
		return false
	}
}

// Terminal reports whether this category typically terminates the current operation.
func (c ErrorCategory) Terminal() bool {
	switch c {
	case ErrInvalidConfig,
		ErrPolicyRejected,
		ErrAuthFailure,
		ErrStorageExhausted,
		ErrCanceled,
		ErrInternal:
		return true
	default:
		return false
	}
}

// ErrorInfo is the structured domain error carried across module boundaries and snapshots.
// The wrapped cause is unexported so default serialization never exposes raw OS/secret details.
type ErrorInfo struct {
	Category  ErrorCategory `json:"category"`
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	Retryable bool          `json:"retryable"`
	cause     error
}

// NewError creates a structured ErrorInfo with the category's default retryability.
func NewError(cat ErrorCategory, code, message string, cause error) *ErrorInfo {
	if !cat.Valid() {
		cat = ErrInternal
	}
	return &ErrorInfo{
		Category:  cat,
		Code:      code,
		Message:   message,
		Retryable: cat.DefaultRetryable(),
		cause:     cause,
	}
}

// NewErrorWithRetry creates a structured ErrorInfo with an explicit context-dependent retry flag.
// Non-retryable security/terminal categories (ErrAuthFailure, ErrPolicyRejected, ErrInvalidConfig,
// ErrStorageExhausted, ErrCanceled) are forced to false to prevent retry storms.
func NewErrorWithRetry(cat ErrorCategory, code, message string, retryable bool, cause error) *ErrorInfo {
	if !cat.Valid() {
		cat = ErrInternal
	}
	switch cat {
	case ErrAuthFailure, ErrPolicyRejected, ErrInvalidConfig, ErrStorageExhausted, ErrCanceled:
		retryable = false
	}
	return &ErrorInfo{
		Category:  cat,
		Code:      code,
		Message:   message,
		Retryable: retryable,
		cause:     cause,
	}
}

// Error formats the safe, redacted error message without dumping the underlying cause.
func (e *ErrorInfo) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != "" {
		return fmt.Sprintf("%s [%s]: %s", e.Category, e.Code, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Category, e.Message)
}

// Unwrap exposes the underlying cause to errors.Is and errors.As.
func (e *ErrorInfo) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Is allows matching ErrorInfo by ErrorCategory sentinel or by another *ErrorInfo with the same category.
func (e *ErrorInfo) Is(target error) bool {
	if e == nil {
		return false
	}
	switch t := target.(type) {
	case ErrorCategory:
		return e.Category == t
	case *ErrorInfo:
		if t == nil {
			return false
		}
		return e.Category == t.Category && (t.Code == "" || e.Code == t.Code)
	default:
		return false
	}
}

// Clone returns an independent copy of e (preserving the unexported cause).
func (e *ErrorInfo) Clone() *ErrorInfo {
	if e == nil {
		return nil
	}
	cp := *e
	return &cp
}

// CategoryOf extracts the domain ErrorCategory from err if one is present in its unwrap chain.
func CategoryOf(err error) (ErrorCategory, bool) {
	if err == nil {
		return "", false
	}
	var info *ErrorInfo
	if errors.As(err, &info) && info != nil && info.Category.Valid() {
		return info.Category, true
	}
	var cat ErrorCategory
	if errors.As(err, &cat) && cat.Valid() {
		return cat, true
	}
	return "", false
}
