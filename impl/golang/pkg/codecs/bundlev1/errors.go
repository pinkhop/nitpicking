// Package bundlev1 implements the Nitpicking Bundle v1 (NPB1-*) Core Deterministic
// CBOR Sequence wire format codec over logical nitpicking.Bundle values.
package bundlev1

import (
	"errors"
	"fmt"
)

// RejectionCategory classifies format-level bundle rejections (NPB1-CONF-002).
type RejectionCategory string

const (
	RejectionUnsupportedVersion RejectionCategory = "unsupported_version"
	RejectionInvalidBundle      RejectionCategory = "invalid_bundle"
)

// Error represents a format-level rejection produced while encoding or decoding a bundle.
type Error struct {
	Category RejectionCategory
	Message  string
	Cause    error
}

// Error returns the rejection description.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message == "" {
		return string(e.Category)
	}
	return fmt.Sprintf("%s: %s", e.Category, e.Message)
}

// Unwrap returns the underlying cause, if any.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// CategoryOf extracts the RejectionCategory from err if it is or wraps *Error.
func CategoryOf(err error) (RejectionCategory, bool) {
	codecErr, ok := errors.AsType[*Error](err)
	if !ok {
		return "", false
	}
	return codecErr.Category, true
}

// IsUnsupportedVersion reports whether err is or wraps an unsupported_version rejection.
func IsUnsupportedVersion(err error) bool {
	cat, ok := CategoryOf(err)
	return ok && cat == RejectionUnsupportedVersion
}

// IsInvalidBundle reports whether err is or wraps an invalid_bundle rejection.
func IsInvalidBundle(err error) bool {
	cat, ok := CategoryOf(err)
	return ok && cat == RejectionInvalidBundle
}

func invalidBundle(msg string) error {
	return &Error{Category: RejectionInvalidBundle, Message: msg}
}

func invalidBundleWrap(msg string, cause error) error {
	return &Error{Category: RejectionInvalidBundle, Message: msg, Cause: cause}
}

func unsupportedVersion(version uint64) error {
	return &Error{
		Category: RejectionUnsupportedVersion,
		Message:  fmt.Sprintf("unsupported bundle_version %d", version),
	}
}
