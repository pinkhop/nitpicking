package nitpicking

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

type idRef struct {
	Raw       string
	Field     string
	IsComment bool
}

func openWorkspace(ctx context.Context, rt Runtime, sf sharedFlags, ids []idRef, command string) (Workspace, error) {
	// Stage 1: validate syntax of every supplied ticket or comment ID without prefix matching.
	for _, ref := range ids {
		if ref.IsComment {
			if _, _, err := domain.ParseCommentID(ref.Raw, "", ref.Field); err != nil {
				return nil, toCLIError(err, command)
			}
			continue
		}
		if _, err := domain.ParseTicketID(ref.Raw, "", ref.Field); err != nil {
			return nil, toCLIError(err, command)
		}
	}

	cwd, err := currentWorkingDir(rt, command)
	if err != nil {
		return nil, err
	}

	var discoverOpts domain.DiscoverOptions
	if sf.HasWorkspace {
		override := sf.Workspace
		if !filepath.IsAbs(override) {
			override = filepath.Join(cwd, override)
		}
		discoverOpts = domain.DiscoverOptions{
			OverridePath: override,
			Prefix:       sf.Prefix,
		}
	} else {
		// Stage 2: cross-ID and explicit-prefix consistency when --workspace is unset.
		targetPrefix := sf.Prefix
		for _, ref := range ids {
			idPrefix, _, _ := strings.Cut(ref.Raw, "-")
			if targetPrefix == "" {
				targetPrefix = idPrefix
				continue
			}
			if idPrefix != targetPrefix {
				if sf.HasPrefix {
					kind := "ticket ID"
					if ref.IsComment {
						kind = "comment ID"
					}
					return nil, prefixMismatchErr(
						fmt.Sprintf("%s prefix %q does not match expected prefix %q", kind, idPrefix, targetPrefix),
						targetPrefix,
						idPrefix,
						command,
					)
				}
				return nil, prefixMismatchErr(
					fmt.Sprintf("supplied IDs carry conflicting prefixes %q and %q", targetPrefix, idPrefix),
					"",
					"",
					command,
				)
			}
		}
		discoverOpts = domain.DiscoverOptions{
			Prefix: targetPrefix,
		}
	}

	// Stage 3: workspace discovery and open.
	wsPath, err := rt.App.DiscoverWorkspace(ctx, cwd, discoverOpts)
	if err != nil {
		return nil, toCLIError(err, command)
	}
	ws, err := rt.App.Open(ctx, wsPath, domain.OpenOptions{})
	if err != nil {
		return nil, toCLIError(err, command)
	}
	return ws, nil
}

func currentWorkingDir(rt Runtime, command string) (string, error) {
	if rt.Getwd == nil {
		return "", storageErr("working directory resolver is unavailable", command)
	}
	cwd, err := rt.Getwd()
	if err != nil {
		return "", storageErr(fmt.Sprintf("failed to determine current working directory: %v", err), command)
	}
	return cwd, nil
}

func canonicalDirOrClean(p string) string {
	cleaned := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return resolved
	}
	return cleaned
}

func normalizeExplicitDoctorPath(cwd, raw string) string {
	target := raw
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}
	cleaned := filepath.Clean(target)
	if filepath.Base(cleaned) == ".np" {
		parent := canonicalDirOrClean(filepath.Dir(cleaned))
		return filepath.Join(parent, ".np")
	}
	return filepath.Join(canonicalDirOrClean(cleaned), ".np")
}

func normalizeInitRootDir(cwd, raw string, hasWorkspace bool) string {
	if !hasWorkspace {
		return cwd
	}
	target := raw
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}
	cleaned := filepath.Clean(target)
	if filepath.Base(cleaned) == ".np" {
		return filepath.Dir(cleaned)
	}
	return cleaned
}

type doctorOutcome struct {
	WorkspacePath string
	Report        domain.DiagnosticReport
}

func runDoctor(ctx context.Context, rt Runtime, sf sharedFlags, opts domain.DiagnoseOptions, command string) (doctorOutcome, error) {
	cwd, err := currentWorkingDir(rt, command)
	if err != nil {
		return doctorOutcome{}, err
	}

	if sf.HasWorkspace {
		override := sf.Workspace
		if !filepath.IsAbs(override) {
			override = filepath.Join(cwd, override)
		}
		wsPath, err := rt.App.DiscoverWorkspace(ctx, cwd, domain.DiscoverOptions{
			OverridePath: override,
			Prefix:       sf.Prefix,
		})
		if err == nil {
			report, diagErr := rt.App.Diagnose(ctx, wsPath, opts)
			if diagErr != nil {
				return doctorOutcome{}, toCLIError(diagErr, command)
			}
			return doctorOutcome{WorkspacePath: wsPath, Report: report}, nil
		}
		if domain.HasCategory(err, domain.ErrCategoryPrefixMismatch) {
			return doctorOutcome{}, toCLIError(err, command)
		}
		targetPath := normalizeExplicitDoctorPath(cwd, sf.Workspace)
		report, diagErr := rt.App.Diagnose(ctx, targetPath, opts)
		if diagErr != nil {
			return doctorOutcome{}, toCLIError(diagErr, command)
		}
		return doctorOutcome{WorkspacePath: targetPath, Report: report}, nil
	}

	dir := canonicalDirOrClean(cwd)
	for {
		candNP := filepath.Join(dir, ".np")
		wsPath, err := rt.App.DiscoverWorkspace(ctx, cwd, domain.DiscoverOptions{
			OverridePath: candNP,
			Prefix:       sf.Prefix,
		})
		if err == nil {
			report, diagErr := rt.App.Diagnose(ctx, wsPath, opts)
			if diagErr != nil {
				return doctorOutcome{}, toCLIError(diagErr, command)
			}
			return doctorOutcome{WorkspacePath: wsPath, Report: report}, nil
		}
		switch {
		case domain.HasCategory(err, domain.ErrCategoryPrefixMismatch):
			// Skip readable workspaces with a non-matching prefix.
		case domain.HasCategory(err, domain.ErrCategoryNotFound):
			// No .np entry at this directory; continue upward.
		case domain.HasCategory(err, domain.ErrCategoryStorage):
			diagTarget := canonicalDirOrClean(candNP)
			report, diagErr := rt.App.Diagnose(ctx, diagTarget, opts)
			if diagErr != nil {
				return doctorOutcome{}, toCLIError(diagErr, command)
			}
			return doctorOutcome{WorkspacePath: diagTarget, Report: report}, nil
		default:
			return doctorOutcome{}, toCLIError(err, command)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return doctorOutcome{
		WorkspacePath: canonicalDirOrClean(cwd),
		Report: domain.DiagnosticReport{
			Findings: []domain.DiagnosticFinding{
				{
					CheckID:      domain.CheckWorkspaceIntegrity,
					Category:     domain.DiagCategoryIntegrity,
					Severity:     domain.DiagSeverityError,
					TicketIDs:    nil,
					Message:      "No matching .np workspace was found.",
					WhyItMatters: "Ticket operations require an initialized .np/ workspace.",
					Remediation:  "Initialize a workspace with nitpicking workspace init or check --workspace / --prefix.",
					Fixable:      false,
				},
			},
		},
	}, nil
}

func isAllowlistedFixCheck(id domain.DiagnosticCheckID) bool {
	switch id {
	case domain.CheckDanglingParent, domain.CheckParentCycle, domain.CheckDepthExceeded:
		return true
	default:
		return false
	}
}
