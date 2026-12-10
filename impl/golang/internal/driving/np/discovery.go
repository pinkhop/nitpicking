package np

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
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
			if _, _, err := nitpicking.ParseCommentID(ref.Raw, "", ref.Field); err != nil {
				return nil, toCLIError(err, command)
			}
			continue
		}
		if _, err := nitpicking.ParseTicketID(ref.Raw, "", ref.Field); err != nil {
			return nil, toCLIError(err, command)
		}
	}

	cwd, err := currentWorkingDir(rt, command)
	if err != nil {
		return nil, err
	}

	var discoverOpts nitpicking.DiscoverOptions
	if sf.HasWorkspace {
		override := sf.Workspace
		if !filepath.IsAbs(override) {
			override = filepath.Join(cwd, override)
		}
		discoverOpts = nitpicking.DiscoverOptions{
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
						ref.Field,
						"",
						command,
					)
				}
				return nil, prefixMismatchErr(
					fmt.Sprintf("supplied IDs carry conflicting prefixes %q and %q", targetPrefix, idPrefix),
					"",
					"",
					ref.Field,
					"",
					command,
				)
			}
		}
		discoverOpts = nitpicking.DiscoverOptions{
			Prefix: targetPrefix,
		}
	}

	// Stage 3: workspace discovery and open.
	wsPath, err := rt.App.DiscoverWorkspace(ctx, cwd, discoverOpts)
	if err != nil {
		return nil, toCLIError(err, command)
	}
	ws, err := rt.App.Open(ctx, wsPath, nitpicking.OpenOptions{})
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
	base := filepath.Base(cleaned)
	if base == ".np" {
		parent := canonicalDirOrClean(filepath.Dir(cleaned))
		return filepath.Join(parent, ".np")
	}
	return filepath.Join(canonicalDirOrClean(cleaned), ".np")
}

func runDoctor(ctx context.Context, rt Runtime, sf sharedFlags, opts nitpicking.DiagnoseOptions, command string) (doctorReportResponse, error) {
	cwd, err := currentWorkingDir(rt, command)
	if err != nil {
		return doctorReportResponse{}, err
	}

	if sf.HasWorkspace {
		override := sf.Workspace
		if !filepath.IsAbs(override) {
			override = filepath.Join(cwd, override)
		}
		wsPath, err := rt.App.DiscoverWorkspace(ctx, cwd, nitpicking.DiscoverOptions{
			OverridePath: override,
			Prefix:       sf.Prefix,
		})
		if err == nil {
			report, diagErr := rt.App.Diagnose(ctx, wsPath, opts)
			if diagErr != nil {
				return doctorReportResponse{}, toCLIError(diagErr, command)
			}
			return toDoctorReportResponse(wsPath, report), nil
		}
		if nitpicking.HasCategory(err, nitpicking.ErrCategoryPrefixMismatch) {
			return doctorReportResponse{}, toCLIError(err, command)
		}
		targetPath := normalizeExplicitDoctorPath(cwd, sf.Workspace)
		report, diagErr := rt.App.Diagnose(ctx, targetPath, opts)
		if diagErr != nil {
			return doctorReportResponse{}, toCLIError(diagErr, command)
		}
		return toDoctorReportResponse(targetPath, report), nil
	}

	dir := canonicalDirOrClean(cwd)
	for {
		candNP := filepath.Join(dir, ".np")
		wsPath, err := rt.App.DiscoverWorkspace(ctx, cwd, nitpicking.DiscoverOptions{
			OverridePath: candNP,
			Prefix:       sf.Prefix,
		})
		if err == nil {
			report, diagErr := rt.App.Diagnose(ctx, wsPath, opts)
			if diagErr != nil {
				return doctorReportResponse{}, toCLIError(diagErr, command)
			}
			return toDoctorReportResponse(wsPath, report), nil
		}
		switch {
		case nitpicking.HasCategory(err, nitpicking.ErrCategoryPrefixMismatch):
			// Skip readable workspaces with a non-matching prefix.
		case nitpicking.HasCategory(err, nitpicking.ErrCategoryNotFound):
			// No .np entry at this directory; continue upward.
		case nitpicking.HasCategory(err, nitpicking.ErrCategoryStorage):
			// Encountered non-directory or corrupted/uninitialized .np entry: diagnose it directly.
			diagTarget := canonicalDirOrClean(candNP)
			report, diagErr := rt.App.Diagnose(ctx, diagTarget, opts)
			if diagErr != nil {
				return doctorReportResponse{}, toCLIError(diagErr, command)
			}
			return toDoctorReportResponse(diagTarget, report), nil
		default:
			return doctorReportResponse{}, toCLIError(err, command)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	// Reached filesystem root without finding a matching workspace.
	return doctorReportResponse{
		WorkspacePath: canonicalDirOrClean(cwd),
		Healthy:       false,
		Findings: []diagnosticFindingDTO{
			{
				CheckID:      nitpicking.CheckWorkspaceIntegrity,
				Category:     nitpicking.DiagCategoryIntegrity,
				Severity:     nitpicking.DiagSeverityError,
				TicketIDs:    []string{},
				Message:      "No matching .np workspace was found.",
				WhyItMatters: "Ticket operations require an initialized .np/ workspace.",
				Remediation:  "Initialize a workspace or check --workspace / --prefix.",
				Fixable:      false,
			},
		},
	}, nil
}

func isAllowlistedFixCheck(id nitpicking.DiagnosticCheckID) bool {
	switch id {
	case nitpicking.CheckDanglingParent, nitpicking.CheckParentCycle, nitpicking.CheckDepthExceeded:
		return true
	default:
		return false
	}
}

func toDoctorReportResponse(wsPath string, report nitpicking.DiagnosticReport) doctorReportResponse {
	findings := make([]diagnosticFindingDTO, len(report.Findings))
	for i, f := range report.Findings {
		findings[i] = diagnosticFindingDTO{
			CheckID:      f.CheckID,
			Category:     f.Category,
			Severity:     f.Severity,
			TicketIDs:    nonNilStrings(f.TicketIDs),
			Message:      f.Message,
			WhyItMatters: f.WhyItMatters,
			Remediation:  f.Remediation,
			Fixable:      f.Fixable && isAllowlistedFixCheck(f.CheckID),
		}
	}
	return doctorReportResponse{
		WorkspacePath: wsPath,
		Healthy:       len(findings) == 0,
		Findings:      findings,
	}
}
