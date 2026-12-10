package nitpicking

import (
	"errors"
	"fmt"
)

// ErrorCategory classifies every failure produced by the core library (CORE-ERR-001).
type ErrorCategory string

const (
	ErrCategoryNotFound       ErrorCategory = "not_found"
	ErrCategoryClaimConflict  ErrorCategory = "claim_conflict"
	ErrCategoryValidation     ErrorCategory = "validation_error"
	ErrCategoryPrefixMismatch ErrorCategory = "prefix_mismatch"
	ErrCategoryAlreadyExists  ErrorCategory = "already_exists"
	ErrCategoryStorage        ErrorCategory = "storage_error"
)

// Error is the structured error returned by core operations (CORE-ERR-002).
// It never includes secret claim_token values.
type Error struct {
	Category       ErrorCategory
	Message        string
	Field          string
	TicketIDs      []string
	ExpectedPrefix string
	ActualPrefix   string
	Cause          error
}

// Error returns the human-readable error description without exposing secret tokens.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message == "" {
		return string(e.Category)
	}
	return fmt.Sprintf("%s: %s", e.Category, e.Message)
}

// Unwrap returns the underlying diagnostic cause, if any.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// CategoryOf extracts the structured ErrorCategory from err if it is or wraps *Error.
func CategoryOf(err error) (ErrorCategory, bool) {
	domainErr, ok := errors.AsType[*Error](err)
	if !ok {
		return "", false
	}
	return domainErr.Category, true
}

// HasCategory reports whether err is or wraps a *Error with the given category.
func HasCategory(err error, category ErrorCategory) bool {
	got, ok := CategoryOf(err)
	return ok && got == category
}
