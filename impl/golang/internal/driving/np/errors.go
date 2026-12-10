package np

import (
	"errors"
	"io"
	"maps"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// Exit codes defined by NP-IO-006.
const (
	ExitSuccess        = 0
	ExitStorage        = 1
	ExitValidation     = 2
	ExitNotFound       = 3
	ExitClaimConflict  = 4
	ExitPrefixMismatch = 5
	ExitNoReadyTicket  = 6
)

const (
	catStorage        = "storage_error"
	catValidation     = "validation_error"
	catNotFound       = "not_found"
	catClaimConflict  = "claim_conflict"
	catPrefixMismatch = "prefix_mismatch"
	catNoReadyTicket  = "no_ready_ticket"
)

type cliError struct {
	Category string
	Title    string
	Detail   string
	ExitCode int
	Context  map[string]any
	Hint     string
}

func (e *cliError) Error() string {
	return e.Detail
}

type errorResponse struct {
	Category string         `json:"category"`
	Title    string         `json:"title"`
	Detail   string         `json:"detail"`
	ExitCode int            `json:"exit_code"`
	Context  map[string]any `json:"context,omitempty"`
	Hint     string         `json:"hint,omitempty"`
}

func categoryTitle(cat string) string {
	switch cat {
	case catStorage:
		return "Storage Error"
	case catValidation:
		return "Validation Error"
	case catNotFound:
		return "Not Found"
	case catClaimConflict:
		return "Claim Conflict"
	case catPrefixMismatch:
		return "Prefix Mismatch"
	case catNoReadyTicket:
		return "No Ready Ticket"
	default:
		return "Error"
	}
}

func validationErr(detail, field, flag, command string) *cliError {
	ctx := buildContext(field, flag, command)
	return &cliError{
		Category: catValidation,
		Title:    categoryTitle(catValidation),
		Detail:   detail,
		ExitCode: ExitValidation,
		Context:  ctx,
	}
}

func validationErrWithHint(detail, hint, field, flag, command string) *cliError {
	err := validationErr(detail, field, flag, command)
	err.Hint = hint
	return err
}

func storageErr(detail, command string) *cliError {
	return &cliError{
		Category: catStorage,
		Title:    categoryTitle(catStorage),
		Detail:   detail,
		ExitCode: ExitStorage,
		Context:  buildContext("", "", command),
	}
}

func prefixMismatchErr(detail, expected, actual, field, flag, command string) *cliError {
	ctx := buildContext(field, flag, command)
	if expected != "" && actual != "" {
		if ctx == nil {
			ctx = make(map[string]any, 2)
		}
		ctx["expected_prefix"] = expected
		ctx["actual_prefix"] = actual
	}
	return &cliError{
		Category: catPrefixMismatch,
		Title:    categoryTitle(catPrefixMismatch),
		Detail:   detail,
		ExitCode: ExitPrefixMismatch,
		Context:  ctx,
	}
}

func buildContext(field, flag, command string) map[string]any {
	if field == "" && flag == "" && command == "" {
		return nil
	}
	ctx := make(map[string]any, 3)
	if field != "" {
		ctx["field"] = field
	}
	if flag != "" {
		ctx["flag"] = flag
	}
	if command != "" {
		ctx["command"] = command
	}
	return ctx
}

func toCLIError(err error, command string) *cliError {
	if err == nil {
		return nil
	}
	if ce, ok := errors.AsType[*cliError](err); ok {
		if command != "" {
			if ce.Context == nil {
				ce.Context = map[string]any{"command": command}
			} else if _, exists := ce.Context["command"]; !exists {
				ce.Context["command"] = command
			}
		}
		return ce
	}
	if ne, ok := errors.AsType[*nitpicking.Error](err); ok {
		return mapNitpickingError(ne, command)
	}
	return storageErr(err.Error(), command)
}

func mapNitpickingError(ne *nitpicking.Error, command string) *cliError {
	var cat string
	var code int
	switch ne.Category {
	case nitpicking.ErrCategoryValidation:
		cat, code = catValidation, ExitValidation
	case nitpicking.ErrCategoryNotFound:
		cat, code = catNotFound, ExitNotFound
	case nitpicking.ErrCategoryClaimConflict:
		cat, code = catClaimConflict, ExitClaimConflict
	case nitpicking.ErrCategoryPrefixMismatch:
		cat, code = catPrefixMismatch, ExitPrefixMismatch
	case nitpicking.ErrCategoryStorage, nitpicking.ErrCategoryAlreadyExists:
		cat, code = catStorage, ExitStorage
	default:
		cat, code = catStorage, ExitStorage
	}

	ctx := buildContext(ne.Field, "", command)
	if len(ne.TicketIDs) > 0 {
		if ctx == nil {
			ctx = make(map[string]any, 1)
		}
		ids := slices.Clone(ne.TicketIDs)
		slices.Sort(ids)
		ctx["ticket_ids"] = ids
	}
	if ne.ExpectedPrefix != "" && ne.ActualPrefix != "" {
		if ctx == nil {
			ctx = make(map[string]any, 2)
		}
		ctx["expected_prefix"] = ne.ExpectedPrefix
		ctx["actual_prefix"] = ne.ActualPrefix
	}

	detail := ne.Message
	if detail == "" {
		detail = cat
	}
	return &cliError{
		Category: cat,
		Title:    categoryTitle(cat),
		Detail:   detail,
		ExitCode: code,
		Context:  ctx,
	}
}

func mapClaimNextError(err error, command string) *cliError {
	if nitpicking.HasCategory(err, nitpicking.ErrCategoryNotFound) {
		return &cliError{
			Category: catNoReadyTicket,
			Title:    categoryTitle(catNoReadyTicket),
			Detail:   "No ready leaf ticket matched the supplied filters.",
			ExitCode: ExitNoReadyTicket,
			Context:  buildContext("", "", command),
		}
	}
	return toCLIError(err, command)
}

func writeError(stderr io.Writer, ce *cliError) int {
	if ce == nil {
		return ExitSuccess
	}
	var ctxOut map[string]any
	if len(ce.Context) > 0 {
		ctxOut = maps.Clone(ce.Context)
	}
	payload := errorResponse{
		Category: ce.Category,
		Title:    ce.Title,
		Detail:   ce.Detail,
		ExitCode: ce.ExitCode,
		Context:  ctxOut,
		Hint:     ce.Hint,
	}
	// Writing to stderr is best-effort on error exit; there is no secondary
	// channel if stderr itself is broken.
	_ = writeJSON(stderr, payload)
	return ce.ExitCode
}
