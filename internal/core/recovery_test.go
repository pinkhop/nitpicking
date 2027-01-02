package core_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
)

// requireSafeToDisplay fails the test if text holds anything that a terminal would
// interpret or hide instead of showing it.
func requireSafeToDisplay(t *testing.T, what, text string) {
	t.Helper()
	if !utf8.ValidString(text) {
		t.Fatalf("%s is not valid UTF-8: %q", what, text)
	}
	for _, r := range text {
		if !unicode.IsPrint(r) {
			t.Fatalf("%s contains %U, which is not printable: %q", what, r, text)
		}
	}
}

// requireAdviceUsesPlaceholder fails the test unless advice names the project directory by
// a placeholder in its commands, and identifies it by escapedDir.
func requireAdviceUsesPlaceholder(t *testing.T, advice, escapedDir string) {
	t.Helper()
	requireSafeToDisplay(t, "advice", advice)
	if !strings.Contains(advice, "--workspace <project_dir>") {
		t.Fatalf("expected the commands to name --workspace <project_dir>, got %q", advice)
	}
	if !strings.Contains(advice, escapedDir) {
		t.Fatalf("expected the advice to identify the directory as %s, got %q", escapedDir, advice)
	}
}

func TestService_WorkspaceDoctor_ProjectDirWithEscapeSequence_EveryAdviceUsesPlaceholder(t *testing.T) {
	t.Parallel()

	const (
		unprintableDir = "/repo\x1b[2J"
		unprintableNP  = "/repo\x1b[2J/.np"
		escapedDir     = `"/repo\x1b[2J"`
	)

	damages := []struct {
		name string
		// newService returns a service whose workspace in unprintableDir has the damage.
		newService func(t *testing.T) *core.Service
		checkID    string
	}{
		{
			name: "corrupt workspace",
			newService: func(t *testing.T) *core.Service {
				t.Helper()
				store := newWorkspaceIn(t, unprintableDir)
				store.MarkCorrupt(unprintableNP, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "corrupt replica"})
				return newTestService(store)
			},
			checkID: "workspace_integrity",
		},
		{
			name: "inaccessible workspace",
			newService: func(t *testing.T) *core.Service {
				t.Helper()
				store := newWorkspaceIn(t, unprintableDir)
				store.MarkCorrupt(unprintableNP, &core.StorageError{Kind: core.StorageIOError, Message: "permission denied"})
				return newTestService(store)
			},
			checkID: "workspace_integrity",
		},
		{
			name: "prior schema",
			newService: func(t *testing.T) *core.Service {
				t.Helper()
				store := newWorkspaceIn(t, unprintableDir)
				store.SetSchemaVersion(unprintableNP, 1)
				return newTestService(store)
			},
			checkID: "workspace_integrity",
		},
		{
			name: "missing workspace",
			newService: func(t *testing.T) *core.Service {
				t.Helper()
				store := memory.NewStore()
				store.SeedDir(unprintableDir)
				return newTestService(store)
			},
			checkID: "workspace_integrity",
		},
		{
			name: "damaged search index",
			newService: func(t *testing.T) *core.Service {
				t.Helper()
				store := newWorkspaceIn(t, unprintableDir)
				store.SetFTSDrifted(unprintableNP, true)
				return newTestService(store)
			},
			checkID: "search_index",
		},
		{
			name: "damaged claims",
			newService: func(t *testing.T) *core.Service {
				t.Helper()
				store := newWorkspaceIn(t, unprintableDir)
				stub := &integrityStubStore{
					Store: store,
					inspectIntegrity: func(context.Context, string) (core.IntegrityReport, error) {
						return core.IntegrityReport{WorkspacePath: unprintableNP, ClaimDamage: core.ClaimDamage{ClaimsMayBeMissing: true}}, nil
					},
				}
				return core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})
			},
			checkID: "local_claims",
		},
		{
			name: "table that disagrees with the operations",
			newService: func(t *testing.T) *core.Service {
				t.Helper()
				store := newWorkspaceIn(t, unprintableDir)
				stub := &integrityStubStore{
					Store: store,
					inspectIntegrity: func(context.Context, string) (core.IntegrityReport, error) {
						return core.IntegrityReport{
							WorkspacePath: unprintableNP,
							TableFailures: []core.IntegrityTableFailure{{TableName: "tickets", FailingRows: 1, FailingBuckets: 1}},
							MaterializedDrift: []core.MaterializedTableDrift{{
								TableName:   "ticket_labels",
								MissingRows: 1,
								TicketIDs:   []string{"APP-aaaaaa"},
							}},
						}, nil
					},
				}
				return core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})
			},
			checkID: "workspace_integrity",
		},
	}

	for _, damage := range damages {
		t.Run(damage.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc := damage.newService(t)
			shared := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: unprintableDir}

			// When
			report, err := svc.WorkspaceDoctor(t.Context(), shared)
			// Then
			if err != nil {
				t.Fatalf("WorkspaceDoctor: %v", err)
			}
			checked := 0
			for _, finding := range report.Findings {
				if finding.CheckID != damage.checkID {
					continue
				}
				checked++
				requireAdviceUsesPlaceholder(t, finding.Remediation, escapedDir)
			}
			if checked == 0 {
				t.Fatalf("expected a %s finding, got %+v", damage.checkID, report.Findings)
			}
		})
	}
}

func TestService_WorkspaceDoctor_ProjectDirThatCannotBeDisplayed_AdviceShowsItEscaped(t *testing.T) {
	t.Parallel()

	dirs := []struct {
		name       string
		projectDir string
		escapedDir string
	}{
		{name: "line break", projectDir: "/re\npo", escapedDir: `"/re\npo"`},
		{name: "carriage return", projectDir: "/re\rpo", escapedDir: `"/re\rpo"`},
		{name: "C1 control", projectDir: "/re\u009bpo", escapedDir: `"/re\u009bpo"`},
		{name: "right-to-left override", projectDir: "/re\u202epo", escapedDir: `"/re\u202epo"`},
		{name: "zero-width space", projectDir: "/re\u200bpo", escapedDir: `"/re\u200bpo"`},
		{name: "no-break space", projectDir: "/re\u00a0po", escapedDir: `"/re\u00a0po"`},
		{name: "invalid UTF-8", projectDir: "/re\xffpo", escapedDir: `"/re\xffpo"`},
	}

	for _, dir := range dirs {
		t.Run(dir.name, func(t *testing.T) {
			t.Parallel()

			// Given
			npPath := dir.projectDir + "/.np"
			store := newWorkspaceIn(t, dir.projectDir)
			store.MarkCorrupt(npPath, &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "corrupt replica"})
			svc := newTestService(store)
			shared := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: dir.projectDir}

			// When
			report, err := svc.WorkspaceDoctor(t.Context(), shared)
			// Then
			if err != nil {
				t.Fatalf("WorkspaceDoctor: %v", err)
			}
			if len(report.Findings) != 1 {
				t.Fatalf("expected 1 finding, got %+v", report.Findings)
			}
			requireAdviceUsesPlaceholder(t, report.Findings[0].Remediation, dir.escapedDir)
		})
	}
}

func TestService_WorkspaceDoctor_ProjectDirWithShellCharacters_AdviceQuotesThePath(t *testing.T) {
	t.Parallel()

	// Given
	const (
		projectDirWithQuote = "/my repo/it's"
		quotedDir           = `'/my repo/it'\''s'`
		quotedNP            = `'/my repo/it'\''s/.np'`
	)
	store := newWorkspaceIn(t, projectDirWithQuote)
	store.MarkCorrupt(projectDirWithQuote+"/.np", &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "corrupt replica"})
	svc := newTestService(store)
	shared := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDirWithQuote}

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), shared)
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %+v", report.Findings)
	}
	advice := report.Findings[0].Remediation
	if !strings.Contains(advice, "--workspace "+quotedDir+" ") {
		t.Fatalf("expected the commands to name --workspace %s, got %q", quotedDir, advice)
	}
	if !strings.Contains(advice, "Move "+quotedNP+" ") {
		t.Fatalf("expected the advice to move %s, got %q", quotedNP, advice)
	}
	if strings.Contains(advice, "<project_dir>") {
		t.Fatalf("expected no placeholder for a path that can be displayed, got %q", advice)
	}
}

func TestService_WorkspaceReset_DamagedWorkspaceInUnprintableDir_HintUsesPlaceholder(t *testing.T) {
	t.Parallel()

	// Given
	const (
		unprintableDir = "/repo\x1b]52;c;ZXZpbA==\x07"
		escapedDir     = `"/repo\x1b]52;c;ZXZpbA==\a"`
	)
	store := newWorkspaceIn(t, unprintableDir)
	store.MarkCorrupt(unprintableDir+"/.np", &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "corrupt replica"})
	svc := newTestService(store)
	shared := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: unprintableDir}

	// When
	_, err := svc.WorkspaceReset(t.Context(), shared)

	// Then
	refusal, isCoreErr := errors.AsType[*core.Error](err)
	if !isCoreErr {
		t.Fatalf("expected a core error, got %v", err)
	}
	requireAdviceUsesPlaceholder(t, refusal.Hint, escapedDir)
}

// newWorkspaceIn returns a store that holds an empty APP workspace in dir.
func newWorkspaceIn(t *testing.T, dir string) *memory.Store {
	t.Helper()
	store := memory.NewStore()
	store.SeedDir(dir)
	if _, err := store.InitWorkspace(t.Context(), dir, "APP", "replica-before", make([]byte, 32)); err != nil {
		t.Fatalf("precondition failed: init workspace in %q: %v", dir, err)
	}
	return store
}
