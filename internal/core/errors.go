package core

import (
	"context"
	"fmt"
)

// Category identifies one of the seven canonical CLI error categories (NP-ERRORS-001).
type Category int

const (
	CategoryUnknown Category = iota
	CategoryStorageError
	CategoryValidationError
	CategoryNotFound
	CategoryClaimConflict
	CategoryPrefixMismatch
	CategoryNoReadyTicket
	CategoryAlreadyExists
)

// ExitCode returns the fixed process exit code (1..7) for the category.
func (c Category) ExitCode() int {
	switch c {
	case CategoryStorageError:
		return 1
	case CategoryValidationError:
		return 2
	case CategoryNotFound:
		return 3
	case CategoryClaimConflict:
		return 4
	case CategoryPrefixMismatch:
		return 5
	case CategoryNoReadyTicket:
		return 6
	case CategoryAlreadyExists:
		return 7
	default:
		return 1
	}
}

// String returns the canonical snake_case category token.
func (c Category) String() string {
	switch c {
	case CategoryStorageError:
		return "storage_error"
	case CategoryValidationError:
		return "validation_error"
	case CategoryNotFound:
		return "not_found"
	case CategoryClaimConflict:
		return "claim_conflict"
	case CategoryPrefixMismatch:
		return "prefix_mismatch"
	case CategoryNoReadyTicket:
		return "no_ready_ticket"
	case CategoryAlreadyExists:
		return "already_exists"
	default:
		return "storage_error"
	}
}

// StorageFailureKind classifies storage_error sub-causes per docs/DESIGN.md.
type StorageFailureKind int

const (
	StorageFailureUnknown StorageFailureKind = iota
	StorageLockTimeout
	StorageWorkspaceTampered
	StorageWorkspaceCorrupt
	StorageWorkspaceUpgradeRequired
	StorageWorkspaceIncompatible
	StorageIOError
)

// Reason returns the canonical nit error reason token for the storage failure kind.
func (k StorageFailureKind) Reason() string {
	switch k {
	case StorageLockTimeout:
		return "lock_timeout"
	case StorageWorkspaceTampered:
		return "workspace_tampered"
	case StorageWorkspaceCorrupt:
		return "workspace_corrupt"
	case StorageWorkspaceUpgradeRequired:
		return "workspace_upgrade_required"
	case StorageWorkspaceIncompatible:
		return "workspace_incompatible"
	case StorageIOError:
		return "io_error"
	default:
		return "io_error"
	}
}

// StorageError is returned by driven storage/filesystem adapters and translated
// by the core into a driving-port *Error.
type StorageError struct {
	Kind    StorageFailureKind
	Message string
	Cause   error
}

func (e *StorageError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	return e.Message
}

func (e *StorageError) Unwrap() error {
	return e.Cause
}

// CanceledError returns a StorageError that wraps ctx's error if ctx is done, and nil otherwise.
func CanceledError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return &StorageError{Kind: StorageIOError, Message: "storage operation canceled", Cause: err}
	}
	return nil
}

// ReplaceErrorIfCanceled replaces an error in err by CanceledError if ctx is done, and leaves nil
// alone. Every driven port method that takes a context defers it. Cancellation can make any step of
// an operation fail, and the error of that step could be taken for damage to the workspace.
func ReplaceErrorIfCanceled(ctx context.Context, err *error) {
	if *err == nil {
		return
	}
	if canceled := CanceledError(ctx); canceled != nil {
		*err = canceled
	}
}

// ErrorContext holds optional structured context for a core Error.
// It must never contain a secret claim_token.
type ErrorContext struct {
	TicketID         string
	CommentID        string
	TicketIDs        []string
	ExpectedPrefix   string
	ActualPrefix     string
	OpID             string
	ClaimAuthor      string
	ClaimedAtMS      *int64
	AheadSeconds     *int64
	ToleranceSeconds *int64
	Field            string
	Flag             string
	Path             string
}

// Error is the driving-port failure type returned by core operations.
type Error struct {
	Category    Category
	Reason      string
	Title       string
	Detail      string
	Hint        string
	Retryable   bool
	StorageKind StorageFailureKind
	Context     *ErrorContext
	Cause       error
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s (%s): %s", e.Category, e.Reason, e.Detail)
}

func (e *Error) Unwrap() error {
	return e.Cause
}

// NewError constructs a *Error with the given category, reason, title, and detail.
func NewError(cat Category, reason, title, detail string) *Error {
	return &Error{
		Category: cat,
		Reason:   reason,
		Title:    title,
		Detail:   detail,
	}
}

// NewWorkspaceNotFoundError reports that there is no workspace at npPath.
func NewWorkspaceNotFoundError(npPath string) *Error {
	return NewError(CategoryNotFound, "workspace_not_found", "Workspace not found",
		fmt.Sprintf("no .np workspace found at %s", npPath))
}

// NewNoMatchingWorkspaceError reports that neither the current directory nor any directory
// above it holds a workspace that the caller asked for.
func NewNoMatchingWorkspaceError() *Error {
	return NewError(CategoryNotFound, "workspace_not_found", "Workspace not found",
		"no matching .np workspace found")
}

// NewWorkspaceAlreadyExistsError reports that npPath already holds a workspace.
func NewWorkspaceAlreadyExistsError(npPath string) *Error {
	return NewError(CategoryAlreadyExists, "workspace_already_exists", "Workspace already exists",
		fmt.Sprintf("workspace already initialized at %s", npPath))
}

// NewBundleFileNotFoundError reports that there is no bundle file at path.
func NewBundleFileNotFoundError(path string) *Error {
	return NewError(CategoryNotFound, "file_not_found", "Bundle file not found",
		fmt.Sprintf("bundle file %q does not exist", path))
}

// NewIOError reports that the operation described by message failed because of cause.
func NewIOError(message string, cause error) *Error {
	return TranslateStorageError(&StorageError{Kind: StorageIOError, Message: message, Cause: cause})
}

// TranslateStorageError converts a driven-port StorageError into a *core.Error
// using mode-safe hints that do not reference nitpicking.
func TranslateStorageError(se *StorageError) *Error {
	return TranslateStorageErrorForMode(se, ModeNit)
}

// TranslateStorageErrorForMode converts a driven-port StorageError into a *core.Error
// with hints appropriate for the invoking CLI mode.
func TranslateStorageErrorForMode(se *StorageError, mode ClientMode) *Error {
	retryable := se.Kind == StorageLockTimeout
	title := "Storage failure"
	hint := "Run nit workspace doctor to inspect workspace integrity."
	if mode == ModeNitpicking {
		hint = "Run nitpicking workspace doctor to inspect workspace integrity."
	}
	switch se.Kind {
	case StorageLockTimeout:
		title = "Workspace is busy"
		hint = "Another process holds the workspace lock; retry the command."
	case StorageWorkspaceTampered:
		title = "Workspace integrity check failed"
	case StorageWorkspaceCorrupt:
		title = "Workspace storage is corrupted"
	case StorageWorkspaceUpgradeRequired:
		title = "Workspace schema upgrade required"
		if mode == ModeNitpicking {
			hint = "Run nitpicking workspace upgrade to upgrade this workspace to the current schema."
		} else {
			hint = "Ask the person who initialized or administers this workspace to upgrade its storage schema."
		}
	case StorageWorkspaceIncompatible:
		title = "Workspace schema version is unsupported"
		if mode == ModeNitpicking {
			hint = "Upgrade nitpicking and nit to a version supporting this workspace."
		} else {
			hint = "Upgrade nit to a version supporting this workspace."
		}
	case StorageIOError:
		title = "I/O error"
		hint = ""
	default:
	}
	return &Error{
		Category:    CategoryStorageError,
		Reason:      se.Kind.Reason(),
		Title:       title,
		Detail:      se.Error(),
		Hint:        hint,
		Retryable:   retryable,
		StorageKind: se.Kind,
		Cause:       se.Cause,
	}
}
