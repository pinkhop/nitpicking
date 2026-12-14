package core

import (
	"context"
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

// Service is the API-first application core implementing all 45 Nitpicking commands.
type Service struct {
	workspaces ForStoringWorkspace
	bundles    ForAccessingBundleFiles
	clock      ForTellingTime
	rng        ForGeneratingRandomness
}

// NewService constructs a Service wired to its driven ports.
func NewService(
	workspaces ForStoringWorkspace,
	bundles ForAccessingBundleFiles,
	clock ForTellingTime,
	rng ForGeneratingRandomness,
) *Service {
	return &Service{
		workspaces: workspaces,
		bundles:    bundles,
		clock:      clock,
		rng:        rng,
	}
}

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
	return err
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

// checkIDPrefixes validates that all supplied IDs share a single prefix and match
// explicitPrefix (if non-empty). Returns the common inferred prefix (if any).
func checkIDPrefixes(explicitPrefix string, idPrefixes ...string) (string, error) {
	var inferred string
	for _, p := range idPrefixes {
		if p == "" {
			continue
		}
		if explicitPrefix != "" && p != explicitPrefix {
			err := NewError(CategoryPrefixMismatch, "id_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("ID prefix %q does not match expected prefix %q", p, explicitPrefix))
			err.Context = &ErrorContext{ExpectedPrefix: explicitPrefix, ActualPrefix: p}
			return "", err
		}
		if inferred == "" {
			inferred = p
		} else if p != inferred {
			err := NewError(CategoryPrefixMismatch, "mixed_id_prefixes", "Mixed ID prefixes",
				fmt.Sprintf("supplied IDs mix prefixes %q and %q", inferred, p))
			err.Context = &ErrorContext{ExpectedPrefix: inferred, ActualPrefix: p}
			return "", err
		}
	}
	if explicitPrefix != "" {
		return explicitPrefix, nil
	}
	return inferred, nil
}

func (s *Service) discoverWorkspace(ctx context.Context, shared SharedOptions, idPrefixes ...string) (WorkspaceLocation, error) {
	expPrefix, err := validateSharedPrefixAndWorkspace(shared)
	if err != nil {
		return WorkspaceLocation{}, err
	}
	inferred, err := checkIDPrefixes(expPrefix, idPrefixes...)
	if err != nil && shared.ExplicitWorkspace == "" {
		// When --workspace is unset, ID prefix mismatch is reported directly (NP-FLAGS-004..005).
		return WorkspaceLocation{}, err
	}
	loc, dErr := s.workspaces.DiscoverWorkspace(ctx, DiscoveryOptions{
		ExplicitWorkspace: shared.ExplicitWorkspace,
		ExplicitPrefix:    expPrefix,
		InferredPrefix:    inferred,
		CWD:               shared.CWD,
	})
	if dErr != nil {
		return WorkspaceLocation{}, s.translateErr(shared.Mode, dErr)
	}
	// Once workspace is opened, check ID prefixes against workspace.Prefix (NP-ERRORS-004).
	for _, p := range idPrefixes {
		if p != "" && p != loc.Prefix {
			pErr := NewError(CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("ID prefix %q does not match workspace prefix %q", p, loc.Prefix))
			pErr.Context = &ErrorContext{ExpectedPrefix: loc.Prefix, ActualPrefix: p}
			return WorkspaceLocation{}, pErr
		}
	}
	return loc, nil
}

func (s *Service) openRead(ctx context.Context, shared SharedOptions, idPrefixes []string, fn func(WorkspaceInfo, ReadModel, WorkspaceReader) error) error {
	loc, err := s.discoverWorkspace(ctx, shared, idPrefixes...)
	if err != nil {
		return err
	}
	err = s.workspaces.Read(ctx, loc.Path, func(r WorkspaceReader) error {
		info := r.Metadata()
		if shared.ExplicitPrefix != "" && info.Prefix != shared.ExplicitPrefix {
			pErr := NewError(CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("workspace prefix %q does not match expected prefix %q", info.Prefix, shared.ExplicitPrefix))
			pErr.Context = &ErrorContext{ExpectedPrefix: shared.ExplicitPrefix, ActualPrefix: info.Prefix}
			return pErr
		}
		ops, err := r.AllOperations()
		if err != nil {
			return err
		}
		claims, err := r.ListClaims()
		if err != nil {
			return err
		}
		claimMap := make(map[string]ClaimRecord, len(claims))
		for _, cl := range claims {
			claimMap[cl.TicketID] = cl
		}
		rm := BuildReadModel(crdt.Reduce(ops), claimMap)
		return fn(info, rm, r)
	})
	return s.translateErr(shared.Mode, err)
}

func (s *Service) openWrite(ctx context.Context, shared SharedOptions, idPrefixes []string, fn func(WorkspaceInfo, ReadModel, map[string]ClaimRecord, WorkspaceWriter) error) error {
	loc, err := s.discoverWorkspace(ctx, shared, idPrefixes...)
	if err != nil {
		return err
	}
	err = s.workspaces.Write(ctx, loc.Path, func(w WorkspaceWriter) error {
		info := w.Metadata()
		if shared.ExplicitPrefix != "" && info.Prefix != shared.ExplicitPrefix {
			pErr := NewError(CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("workspace prefix %q does not match expected prefix %q", info.Prefix, shared.ExplicitPrefix))
			pErr.Context = &ErrorContext{ExpectedPrefix: shared.ExplicitPrefix, ActualPrefix: info.Prefix}
			return pErr
		}
		ops, err := w.AllOperations()
		if err != nil {
			return err
		}
		claims, err := w.ListClaims()
		if err != nil {
			return err
		}
		claimMap := make(map[string]ClaimRecord, len(claims))
		for _, cl := range claims {
			claimMap[cl.TicketID] = cl
		}
		rm := BuildReadModel(crdt.Reduce(ops), claimMap)
		return fn(info, rm, claimMap, w)
	})
	return s.translateErr(shared.Mode, err)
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
