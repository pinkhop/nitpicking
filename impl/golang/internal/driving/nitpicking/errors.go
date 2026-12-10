package nitpicking

import (
	"errors"
	"io"
	"slices"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/codecs/bundlev1"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// Exit codes defined by NTPK-IO-004.
const (
	ExitSuccess        = 0
	ExitStorage        = 1
	ExitValidation     = 2
	ExitNotFound       = 3
	ExitClaimConflict  = 4
	ExitPrefixMismatch = 5
	ExitNoReadyTicket  = 6
	ExitAlreadyExists  = 7
)

const (
	catStorage        = "storage_error"
	catValidation     = "validation_error"
	catNotFound       = "not_found"
	catClaimConflict  = "claim_conflict"
	catPrefixMismatch = "prefix_mismatch"
	catNoReadyTicket  = "no_ready_ticket"
	catAlreadyExists  = "already_exists"
)

type cliError struct {
	Category       string
	Detail         string
	ExitCode       int
	ExpectedPrefix string
	ActualPrefix   string
	TicketIDs      []string
	Hint           string
	Command        string
}

func (e *cliError) Error() string {
	return e.Detail
}

func validationErr(detail, _, _, command string) *cliError {
	return &cliError{
		Category: catValidation,
		Detail:   detail,
		ExitCode: ExitValidation,
		Command:  command,
	}
}

func validationErrWithHint(detail, hint, command string) *cliError {
	return &cliError{
		Category: catValidation,
		Detail:   detail,
		ExitCode: ExitValidation,
		Hint:     hint,
		Command:  command,
	}
}

func storageErr(detail, command string) *cliError {
	return &cliError{
		Category: catStorage,
		Detail:   detail,
		ExitCode: ExitStorage,
		Command:  command,
	}
}

func notFoundErr(detail, command string) *cliError {
	return &cliError{
		Category: catNotFound,
		Detail:   detail,
		ExitCode: ExitNotFound,
		Command:  command,
	}
}

func alreadyExistsErr(detail, hint, command string) *cliError {
	return &cliError{
		Category: catAlreadyExists,
		Detail:   detail,
		ExitCode: ExitAlreadyExists,
		Hint:     hint,
		Command:  command,
	}
}

func prefixMismatchErr(detail, expected, actual, command string) *cliError {
	return &cliError{
		Category:       catPrefixMismatch,
		Detail:         detail,
		ExitCode:       ExitPrefixMismatch,
		ExpectedPrefix: expected,
		ActualPrefix:   actual,
		Command:        command,
	}
}

func toCLIError(err error, command string) *cliError {
	if err == nil {
		return nil
	}
	if ce, ok := errors.AsType[*cliError](err); ok {
		if ce.Command == "" {
			ce.Command = command
		}
		return ce
	}
	if be, ok := errors.AsType[*bundlev1.Error](err); ok {
		switch be.Category {
		case bundlev1.RejectionUnsupportedVersion:
			return storageErr(be.Error(), command)
		case bundlev1.RejectionInvalidBundle:
			return validationErr(be.Error(), "", "", command)
		default:
			return storageErr(be.Error(), command)
		}
	}
	if ne, ok := errors.AsType[*domain.Error](err); ok {
		return mapDomainError(ne, command)
	}
	return storageErr(err.Error(), command)
}

func mapDomainError(ne *domain.Error, command string) *cliError {
	var cat string
	var code int
	switch ne.Category {
	case domain.ErrCategoryValidation:
		cat, code = catValidation, ExitValidation
	case domain.ErrCategoryNotFound:
		cat, code = catNotFound, ExitNotFound
	case domain.ErrCategoryClaimConflict:
		cat, code = catClaimConflict, ExitClaimConflict
	case domain.ErrCategoryPrefixMismatch:
		cat, code = catPrefixMismatch, ExitPrefixMismatch
	case domain.ErrCategoryAlreadyExists:
		cat, code = catAlreadyExists, ExitAlreadyExists
	case domain.ErrCategoryStorage:
		cat, code = catStorage, ExitStorage
	default:
		cat, code = catStorage, ExitStorage
	}

	var ids []string
	if len(ne.TicketIDs) > 0 {
		ids = slices.Clone(ne.TicketIDs)
		slices.Sort(ids)
	}

	detail := ne.Message
	if detail == "" {
		detail = cat
	}

	return &cliError{
		Category:       cat,
		Detail:         detail,
		ExitCode:       code,
		ExpectedPrefix: ne.ExpectedPrefix,
		ActualPrefix:   ne.ActualPrefix,
		TicketIDs:      ids,
		Command:        command,
	}
}

func mapClaimNextError(err error, command string) *cliError {
	if domain.HasCategory(err, domain.ErrCategoryNotFound) {
		return &cliError{
			Category: catNoReadyTicket,
			Detail:   "no ready leaf ticket matched the supplied filters",
			ExitCode: ExitNoReadyTicket,
			Hint:     "Run nitpicking query blocked to inspect blocked open tickets.",
			Command:  command,
		}
	}
	return toCLIError(err, command)
}

func writeError(stderr io.Writer, cfg render.Config, ce *cliError) int {
	if ce == nil {
		return ExitSuccess
	}
	// Best-effort diagnostic on error exit; there is no secondary channel if
	// stderr itself is broken.
	_ = render.RenderError(stderr, cfg, render.ErrorDetail{
		Category:       ce.Category,
		Detail:         ce.Detail,
		ExitCode:       ce.ExitCode,
		ExpectedPrefix: ce.ExpectedPrefix,
		ActualPrefix:   ce.ActualPrefix,
		TicketIDs:      ce.TicketIDs,
		Hint:           ce.Hint,
	})
	return ce.ExitCode
}
