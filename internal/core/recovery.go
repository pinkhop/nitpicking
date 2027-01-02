package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The advice in this file is for nitpicking only (NP-NIT-011). It must work when followed
// exactly as written, so every command names the damaged workspace: doctor may have found it
// through --workspace or --prefix, and without the path a command could change another one.

// projectDirPlaceholder stands in the commands for a project directory whose path cannot be
// displayed safely.
const projectDirPlaceholder = "<project_dir>"

// workspaceInAdvice is how the advice writes one workspace into the commands that it gives.
type workspaceInAdvice struct {
	// projectDir is the directory that contains .np/, as a --workspace value.
	projectDir string
	// npDir is the .np/ directory itself.
	npDir string
	// explanation says what to put in place of projectDirPlaceholder, and begins with a
	// space. It is empty when the commands show the paths themselves.
	explanation string
}

// nameWorkspaceInAdvice returns how to write the workspace in projectDir into commands.
//
// A path can hold control characters and invisible characters, such as an escape sequence
// or a right-to-left override. Quoting protects the shell from those, but not the terminal
// that displays the advice, so the operator could read and copy something other than the
// path. The commands then name a placeholder, and the explanation shows the path with those
// characters escaped. That form identifies the directory, but is not a path to paste.
func nameWorkspaceInAdvice(projectDir string) workspaceInAdvice {
	if !isSafeToDisplay(projectDir) {
		explanation := fmt.Sprintf(" Replace %s with the project directory. "+
			"Its name contains characters that cannot be displayed safely, so it is shown here with them escaped: %s.",
			projectDirPlaceholder, strconv.Quote(projectDir))
		return workspaceInAdvice{
			projectDir:  projectDirPlaceholder,
			npDir:       projectDirPlaceholder + "/.np",
			explanation: explanation,
		}
	}
	npDir := filepath.Join(projectDir, ".np")
	return workspaceInAdvice{
		projectDir: quoteForShell(projectDir),
		npDir:      quoteForShell(npDir),
	}
}

// isSafeToDisplay reports whether a terminal shows every character of path as itself.
func isSafeToDisplay(path string) bool {
	if !utf8.ValidString(path) {
		return false
	}
	hasUnprintableRune := strings.ContainsFunc(path, func(r rune) bool {
		return !unicode.IsPrint(r)
	})
	return !hasUnprintableRune
}

// missingWorkspaceAdvice covers a directory without a workspace. path is the .np/ directory
// that --workspace names, or the current directory if discovery found nothing.
func missingWorkspaceAdvice(path string) string {
	projectDir := path
	if filepath.Base(path) == ".np" {
		projectDir = filepath.Dir(path)
	}
	workspace := nameWorkspaceInAdvice(projectDir)
	advice := fmt.Sprintf("Check the current directory, or the --workspace and --prefix values if you set them. "+
		"To create a workspace here, run nitpicking workspace init <prefix> --workspace %[1]s. "+
		"If you have a bundle, use its prefix, then run nitpicking bundle restore <bundle> --workspace %[1]s.",
		workspace.projectDir)
	return advice + workspace.explanation
}

// damagedWorkspaceAdvice returns the steps that recover the workspace that integrity
// describes. Every workspace_integrity finding must give the same steps, because the operator
// may follow any one of them.
func damagedWorkspaceAdvice(integrity IntegrityReport) string {
	workspace := nameWorkspaceInAdvice(filepath.Dir(integrity.WorkspacePath))
	steps := replaceWorkspaceSteps(workspace)
	if len(integrity.MaterializedDrift) == 0 && len(integrity.TallyDrift) == 0 {
		return steps + workspace.explanation
	}
	// The operations may be older than the tables that disagree with them, so an earlier
	// bundle can hold some that they lack.
	advice := fmt.Sprintf("%s If you have an earlier bundle, also run nitpicking bundle merge <earlier_bundle> --workspace %s, "+
		"because the damaged workspace may already have lost operations.",
		steps, workspace.projectDir)
	return advice + workspace.explanation
}

// replaceWorkspaceAdvice returns the steps that replace the damaged workspace at npPath with
// one restored from a bundle.
func replaceWorkspaceAdvice(npPath string) string {
	workspace := nameWorkspaceInAdvice(filepath.Dir(npPath))
	return replaceWorkspaceSteps(workspace) + workspace.explanation
}

// replaceWorkspaceSteps returns the steps that replace a damaged workspace with one restored
// from a bundle, without the explanation of a placeholder.
//
// It saves a new bundle first because bundle create needs only the workspace metadata and the
// operations, which are often intact. It moves the damaged workspace instead of suggesting
// workspace reset, which would discard the operations before the bundle is known to be good.
// The moved directory needs a new name, because commands run below its new location would
// otherwise find it and use it.
func replaceWorkspaceSteps(workspace workspaceInAdvice) string {
	return fmt.Sprintf("Run nitpicking bundle create <new_bundle> --workspace %[1]s to save any intact operations. "+
		"If it succeeds, use the new file as <bundle> below; if it fails, use your latest bundle. "+
		"Move %[2]s out of the project and rename it (for example, to np-damaged), and keep it until you have checked the restored tickets. "+
		"Run nitpicking workspace init <prefix> --workspace %[1]s with the bundle's prefix, "+
		"then nitpicking bundle restore <bundle> --workspace %[1]s. "+
		"Local claims and any operations missing from the bundle will be lost.",
		workspace.projectDir, workspace.npDir)
}

func inaccessibleWorkspaceAdvice(npPath string) string {
	workspace := nameWorkspaceInAdvice(filepath.Dir(npPath))
	advice := fmt.Sprintf("Check that you have permission to read and write %s and its files, "+
		"then run nitpicking workspace doctor --workspace %s again. If the workspace still cannot be read: %s",
		workspace.npDir, workspace.projectDir, replaceWorkspaceSteps(workspace))
	return advice + workspace.explanation
}

// upgradeWorkspaceAdvice returns the command that upgrades the prior-schema workspace at npPath.
func upgradeWorkspaceAdvice(npPath string) string {
	workspace := nameWorkspaceInAdvice(filepath.Dir(npPath))
	advice := fmt.Sprintf("Run nitpicking workspace upgrade --workspace %s to upgrade the workspace schema.",
		workspace.projectDir)
	return advice + workspace.explanation
}

// rebuildSearchIndexAdvice returns the command that rebuilds the search index of the
// workspace at npPath.
func rebuildSearchIndexAdvice(npPath string) string {
	workspace := nameWorkspaceInAdvice(filepath.Dir(npPath))
	advice := fmt.Sprintf("Run nitpicking workspace fix search_index --author <name> --workspace %s to rebuild the FTS5 search index.",
		workspace.projectDir)
	return advice + workspace.explanation
}

// repairClaimsAdvice returns the command that removes the damaged claims of the workspace at npPath.
func repairClaimsAdvice(npPath string) string {
	workspace := nameWorkspaceInAdvice(filepath.Dir(npPath))
	advice := fmt.Sprintf("Run nitpicking workspace fix local_claims --author <name> --workspace %s "+
		"to remove the claims that cannot be trusted and keep the others. Add --dry-run to list them first.",
		workspace.projectDir)
	return advice + workspace.explanation
}

var shellSafePath = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// quoteForShell makes path safe to paste into a POSIX shell command. It protects the shell,
// not the terminal, so pass it only a path that isSafeToDisplay accepts.
func quoteForShell(path string) string {
	if shellSafePath.MatchString(path) {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// translateRecoveryErr translates an error from a command that repairs or replaces workspace
// storage. The usual hint is to run doctor, which could send the operator back to the same
// command, so in nitpicking the hint for a damaged workspace gives the recovery steps.
func (s *Service) translateRecoveryErr(ctx context.Context, mode ClientMode, opts DiscoveryOptions, err error) error {
	translated := s.translateErr(mode, err)
	coreErr, isCoreErr := errors.AsType[*Error](translated)
	// The mode check is defensive: every command that calls this refuses other modes first. The
	// recovery steps name nitpicking, so a caller without that guard must not get them in nit
	// (NP-NIT-011).
	if !isCoreErr || mode != ModeNitpicking {
		return translated
	}
	if coreErr.StorageKind != StorageWorkspaceTampered && coreErr.StorageKind != StorageWorkspaceCorrupt {
		return translated
	}

	advice := ""
	inspectErr := s.inspector.InspectWorkspace(ctx, opts, func(integrity IntegrityReport, _ ReadSession) error {
		advice = damagedWorkspaceAdvice(integrity)
		return nil
	})
	if inspectErr != nil {
		return translated // Its hint names doctor, which will report why inspection failed.
	}
	coreErr.Hint = advice
	return coreErr
}
