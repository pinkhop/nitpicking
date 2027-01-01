package core

import (
	"errors"
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// SharedOptions carries the three shared CLI options resolved from flags and env vars.
type SharedOptions struct {
	Mode              ClientMode
	ExplicitWorkspace string
	WorkspaceSet      bool // true when --workspace flag was explicitly passed (even if "")
	ExplicitPrefix    string
	Author            string
	CWD               string
}

// Service is the API-first application core implementing all Nitpicking commands.
type Service struct {
	workspaceManager ForManagingWorkspaces
	inspector        ForInspectingWorkspaces
	reader           ForReadingWorkspaces
	writer           ForWritingWorkspaces
	bundles          ForAccessingBundleFiles
	clock            ForTellingTime
	rng              ForGeneratingRandomness
}

// NewService constructs a Service wired directly to its driven ports.
func NewService(
	workspaceManager ForManagingWorkspaces,
	inspector ForInspectingWorkspaces,
	reader ForReadingWorkspaces,
	writer ForWritingWorkspaces,
	bundles ForAccessingBundleFiles,
	clock ForTellingTime,
	rng ForGeneratingRandomness,
) *Service {
	return &Service{
		workspaceManager: workspaceManager,
		inspector:        inspector,
		reader:           reader,
		writer:           writer,
		bundles:          bundles,
		clock:            clock,
		rng:              rng,
	}
}

func buildDiscoveryOptions(shared SharedOptions, idPrefixes ...string) (DiscoveryOptions, error) {
	expPrefix, err := validateSharedPrefixAndWorkspace(shared)
	if err != nil {
		return DiscoveryOptions{}, err
	}
	return DiscoveryOptions{
		ExplicitWorkspace: shared.ExplicitWorkspace,
		ExplicitPrefix:    expPrefix,
		IDPrefixes:        idPrefixes,
		CWD:               shared.CWD,
	}, nil
}

// translateErr converts an error from a driven port into a *Error. A port should report only
// *Error and *StorageError. Any other error is still a storage failure, and is translated as
// one because the CLI adapters treat an error of unknown type as a mistake in the arguments.
func (s *Service) translateErr(mode ClientMode, err error) error {
	if err == nil {
		return nil
	}
	if ce, ok := errors.AsType[*Error](err); ok {
		return ce
	}
	if se, ok := errors.AsType[*StorageError](err); ok {
		return TranslateStorageErrorForMode(se, mode)
	}
	unrecognized := &StorageError{Kind: StorageIOError, Message: "unexpected storage failure", Cause: err}
	return TranslateStorageErrorForMode(unrecognized, mode)
}

// nowMS returns the current time in Unix milliseconds. It fails if the clock is outside the
// range that a stored timestamp may have (NP-TYPES-005).
func (s *Service) nowMS() (int64, error) {
	nowMS := s.clock.NowUTC().UTC().UnixMilli()
	if _, err := validateWallClock(nowMS); err != nil {
		return 0, err
	}
	return nowMS, nil
}

func validateSharedPrefixAndWorkspace(shared SharedOptions) (string, error) {
	if shared.WorkspaceSet && shared.ExplicitWorkspace == "" {
		return "", NewError(CategoryValidationError, "invalid_value", "Invalid workspace path", "--workspace must not be empty")
	}
	if shared.ExplicitPrefix != "" {
		if err := crdt.ValidatePrefix(shared.ExplicitPrefix); err != nil {
			return "", NewError(CategoryValidationError, "invalid_value", "Invalid prefix",
				fmt.Sprintf("invalid --prefix %q: %v", shared.ExplicitPrefix, err))
		}
	}
	return shared.ExplicitPrefix, nil
}

func requireAuthor(shared SharedOptions) (string, error) {
	if shared.Author == "" {
		return "", NewError(CategoryValidationError, "missing_author", "Author is required",
			"specify an acting caller identity with --author or NP_AUTHOR")
	}
	if err := crdt.ValidateAuthor(shared.Author); err != nil {
		return "", NewError(CategoryValidationError, "invalid_value", "Invalid author",
			fmt.Sprintf("invalid author %q: %v", shared.Author, err))
	}
	return shared.Author, nil
}

func ticketNotFoundErr(tid string) *Error {
	err := NewError(CategoryNotFound, "ticket_not_found", "Ticket not found",
		fmt.Sprintf("ticket %s does not exist", tid))
	err.Context = &ErrorContext{TicketID: tid}
	return err
}

func commentNotFoundErr(cid string) *Error {
	err := NewError(CategoryNotFound, "comment_not_found", "Comment not found",
		fmt.Sprintf("comment %s does not exist", cid))
	err.Context = &ErrorContext{CommentID: cid}
	return err
}

func matchesLabelFilters(tv *TicketView, filters []LabelFilter) bool {
	for _, f := range filters {
		origKey, ok := tv.LabelKeysLower[f.KeyLower]
		if !ok {
			return false
		}
		if !f.Wildcard && tv.Labels[origKey] != f.Value {
			return false
		}
	}
	return true
}

func parseLabelFilters(raws []string) ([]LabelFilter, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	out := make([]LabelFilter, 0, len(raws))
	for _, raw := range raws {
		f, err := ParseLabelFilter(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func parseSortSpecs(raws []string) ([]SortSpec, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	out := make([]SortSpec, 0, len(raws))
	for _, raw := range raws {
		sp, err := ParseSortSpec(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
