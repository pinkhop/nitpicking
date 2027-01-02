//go:build boundary

package sqlite_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// recoveryStep matches each step that recovery advice can name. The submatches are the path
// to move, its new name, the command, and the value of --workspace.
var recoveryStep = regexp.MustCompile(`Check that you have permission` +
	`|Move (\S+) out of the project and rename it \(for example, to ([a-z-]+)\)` +
	`|nitpicking ((?:workspace|bundle) [a-z]+(?: search_index --author <name>| <[a-z_]+>)?)(?: --workspace (\S+[^\s.,;:]))?`)

const (
	saveStep    = "bundle create <new_bundle>"
	restoreStep = "bundle restore <bundle>"
	upgradeStep = "workspace upgrade"
	fixStep     = "workspace fix search_index --author <name>"
)

// recovery follows recovery advice as an operator would.
type recovery struct {
	svc        *core.Service
	currentDir string // Where the operator runs commands.
	damagedDir string
	prefix     string
	bundlePath string // The operator's latest bundle.
}

func (r *recovery) runCommand(t *testing.T, command, workspace string) error {
	t.Helper()
	shared := operatorIn(r.currentDir)
	shared.ExplicitWorkspace, shared.WorkspaceSet = workspace, workspace != ""
	var err error
	switch command {
	case "workspace init <prefix>":
		_, err = r.svc.WorkspaceInit(t.Context(), shared, r.prefix)
	case "workspace reset":
		_, err = r.svc.WorkspaceReset(t.Context(), shared)
	case upgradeStep:
		_, err = r.svc.WorkspaceUpgrade(t.Context(), shared)
	case fixStep:
		_, err = r.svc.WorkspaceFix(t.Context(), shared, "search_index", false)
	case restoreStep:
		_, err = r.svc.BundleRestore(t.Context(), shared, r.bundlePath, 60)
	case "bundle merge <earlier_bundle>":
		_, err = r.svc.BundleMerge(t.Context(), shared, r.bundlePath, false, 60)
	default:
		t.Fatalf("advice names a command that this test cannot run: %q", command)
	}
	return err
}

// follow performs the steps that advice names, in order. When a command fails, it follows
// the hint of the error instead. It returns the commands that failed and the last advice.
func (r *recovery) follow(t *testing.T, advice string) (failed []string, lastAdvice string) {
	t.Helper()
	const maxFailures = 3 // Enough to show that advice leads in a circle.
	earlierBundle := r.bundlePath
	for len(failed) < maxFailures {
		steps := recoveryStep.FindAllStringSubmatch(advice, -1)
		if len(steps) == 0 {
			t.Fatalf("advice names no step to take after %q failed: %q", failed, advice)
		}
		hint := ""
		for _, step := range steps {
			pathToMove, newName, command, workspace := step[1], step[2], step[3], step[4]
			switch {
			case strings.HasPrefix(step[0], "Check"):
				r.grantAccess(t)
				continue
			case pathToMove != "":
				parentDir := filepath.Dir(r.damagedDir)
				if err := os.Rename(pathToMove, filepath.Join(parentDir, newName)); err != nil {
					t.Fatalf("%s: %v", step[0], err)
				}
				if _, err := r.svc.WorkspaceInfo(t.Context(), operatorIn(parentDir)); err == nil {
					t.Errorf("commands run in %s now use the damaged workspace", parentDir)
				}
				continue
			case command == "workspace doctor":
				if healthy, _ := diagnose(t, r.svc, workspace); healthy {
					return failed, advice
				}
				continue
			case command == saveStep:
				newBundle := filepath.Join(t.TempDir(), "saved.npb")
				shared := operatorIn(r.currentDir)
				shared.ExplicitWorkspace, shared.WorkspaceSet = workspace, workspace != ""
				if _, err := r.svc.BundleCreate(t.Context(), shared, newBundle, true, false); err == nil {
					r.bundlePath = newBundle
				}
				continue
			case strings.HasPrefix(command, "bundle merge"):
				r.bundlePath = earlierBundle
			}
			err := r.runCommand(t, command, workspace)
			if err == nil {
				continue
			}
			coreErr, ok := errors.AsType[*core.Error](err)
			if !ok {
				t.Fatalf("%s: %v", command, err)
			}
			t.Logf("%s failed: %v", command, coreErr)
			failed = append(failed, command)
			hint = coreErr.Hint
			break
		}
		if hint == "" {
			return failed, advice
		}
		advice = hint
	}
	return failed, advice
}

func (r *recovery) grantAccess(t *testing.T) {
	t.Helper()
	npPath := filepath.Join(r.damagedDir, ".np")
	if err := errors.Join(os.Chmod(npPath, 0o700), os.Chmod(filepath.Join(npPath, "replica.npdb"), 0o600)); err != nil {
		t.Fatalf("grant access: %v", err)
	}
}

func remediations(t *testing.T, svc *core.Service, shared core.SharedOptions) []string {
	t.Helper()
	report, err := svc.WorkspaceDoctor(t.Context(), shared)
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	var found []string
	for _, finding := range report.Findings {
		if finding.Severity == "error" {
			found = append(found, finding.Remediation)
		}
	}
	return found
}

func createBundle(t *testing.T, svc *core.Service, dir, path string) {
	t.Helper()
	if _, err := svc.BundleCreate(t.Context(), operatorIn(dir), path, true, true); err != nil {
		t.Fatalf("BundleCreate: %v", err)
	}
}

func addTicket(t *testing.T, svc *core.Service, dir, title string) {
	t.Helper()
	if _, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: operatorIn(dir), Title: title}); err != nil {
		t.Fatalf("given TicketCreate: %v", err)
	}
}

func requireSameBundle(t *testing.T, svc *core.Service, dir, wantPath string) {
	t.Helper()
	gotPath := filepath.Join(t.TempDir(), "got.npb")
	createBundle(t, svc, dir, gotPath)
	want, wantErr := os.ReadFile(wantPath)
	got, gotErr := os.ReadFile(gotPath)
	if wantErr != nil || gotErr != nil {
		t.Fatalf("read bundles: %v, %v", wantErr, gotErr)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s does not hold the expected operations", dir)
	}
}

// overwriteTablePage makes the first database page of table unreadable to SQLite.
func overwriteTablePage(t *testing.T, dbPath, table string) {
	t.Helper()
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open: %v", err)
	}
	var rootPage, pageSize int64
	queryErr := sqlitex.ExecuteTransient(conn, `SELECT rootpage, (SELECT page_size FROM pragma_page_size) FROM sqlite_schema WHERE name = ?;`, &sqlitex.ExecOptions{
		Args: []any{table},
		ResultFunc: func(stmt *zsqlite.Stmt) error {
			rootPage, pageSize = stmt.ColumnInt64(0), stmt.ColumnInt64(1)
			return nil
		},
	})
	if closeErr := conn.Close(); queryErr != nil || closeErr != nil || rootPage == 0 {
		t.Fatalf("given root page of %s: page=%d query=%v close=%v", table, rootPage, queryErr, closeErr)
	}
	content, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("given read database: %v", err)
	}
	copy(content[(rootPage-1)*pageSize:rootPage*pageSize], bytes.Repeat([]byte{0xFF}, int(pageSize)))
	if err := os.WriteFile(dbPath, content, 0o600); err != nil {
		t.Fatalf("given write database: %v", err)
	}
}

// damagedWorkspace is what a test case damages. The case may replace the bundles if it also
// changes the content.
type damagedWorkspace struct {
	dir, dbPath   string
	latestBundle  string // The operator's latest bundle, which lacks the newest ticket.
	currentBundle string // Everything the workspace held before the damage.
}

// TestService_SQLite_RecoveryAdvice_LeadsToAHealthyWorkspace damages a workspace, then does
// exactly what the advice says from the directory of another workspace.
func TestService_SQLite_RecoveryAdvice_LeadsToAHealthyWorkspace(t *testing.T) {
	const (
		nitTables      = "Workspace storage integrity cannot be repaired via nit; escalate to a human operator."
		nitMetadata    = "Workspace metadata cannot be repaired via nit; escalate to a human operator to restore the workspace."
		nitUnopenable  = "Workspace storage cannot be opened or repaired via nit; escalate to a human operator."
		nitUpgrade     = "Ask the person who initialized or administers this workspace to upgrade its storage schema."
		nitSearchIndex = "The search index cannot be rebuilt via nit; escalate to a human operator to rebuild it."
	)
	svc := newSQLiteService(sqlite.NewStore(), 1)

	seedDir := seedSearchableWorkspace(t, svc)
	seedBundle := filepath.Join(t.TempDir(), "latest.npb")
	createBundle(t, svc, seedDir, seedBundle)
	addTicket(t, svc, seedDir, "Newer than the bundle")
	if _, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{Shared: operatorIn(seedDir)}); err != nil {
		t.Fatalf("given a claim: %v", err)
	}
	legacyDir := t.TempDir()
	legacyOps, legacyClaims := sampleLegacyV1OpsAndClaims()
	legacyOps[1].Payload.State = crdt.StateOpen // A bundle cannot hold a ticket created closed.
	buildFrozenV1Workspace(t, legacyDir, "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 6000}, legacyOps, legacyClaims)

	execSQL := func(query string) func(*testing.T, damagedWorkspace) {
		return func(t *testing.T, w damagedWorkspace) { execRawSQL(t, w.dbPath, query) }
	}
	unreadablePage := func(table string) func(*testing.T, damagedWorkspace) {
		return func(t *testing.T, w damagedWorkspace) { overwriteTablePage(t, w.dbPath, table) }
	}
	setMode := func(relativePath string, mode os.FileMode) func(*testing.T, damagedWorkspace) {
		return func(t *testing.T, w damagedWorkspace) {
			if os.Getuid() == 0 {
				t.Skip("permissions do not restrict root")
			}
			path := filepath.Join(w.dir, relativePath)
			if err := os.Chmod(path, mode); err != nil {
				t.Fatalf("given Chmod: %v", err)
			}
		}
	}
	tamperTicket := execSQL(`UPDATE tickets SET title = 'forged';`)
	tamperClaim := execSQL(`UPDATE local_claims SET claim_author = 'forged';`)
	tamperPrefix := execSQL(`UPDATE workspace_meta SET val_text = 'FORGED' WHERE key = 'prefix';`)
	shortenSalt := execSQL(`UPDATE workspace_meta SET val_blob = x'00' WHERE key = 'salt';`)
	dropTable := execSQL(`DROP TABLE ticket_labels;`)

	const (
		keepsAll    = true  // The operations are intact, so nothing may be lost.
		needsBundle = false // Only the operator's latest bundle is left.
	)
	tests := []struct {
		name       string
		seedDir    string
		damage     func(t *testing.T, w damagedWorkspace)
		keepsAll   bool
		wantFailed []string // Commands that must fail before their own hint leads to recovery.
		wantNit    string
	}{
		{"tampered ticket", seedDir, tamperTicket, keepsAll, nil, nitTables},
		{"tampered operation", seedDir, execSQL(`UPDATE operations SET op_blob = x'00';`), needsBundle, nil, nitTables},
		{"claims page unreadable", seedDir, unreadablePage("local_claims"), keepsAll, nil, nitTables},
		{"tickets older than the operations", seedDir, func(t *testing.T, w damagedWorkspace) {
			rollBackTable(t, w.dbPath, "tickets", func() {
				addTicket(t, svc, w.dir, "Later")
				createBundle(t, svc, w.dir, w.currentBundle)
			})
		}, keepsAll, nil, nitTables},
		{"tallies older than the operations", seedDir, func(t *testing.T, w damagedWorkspace) {
			rollBackTable(t, w.dbPath, "workspace_tallies", func() {
				addTicket(t, svc, w.dir, "Later")
				createBundle(t, svc, w.dir, w.currentBundle)
			})
		}, keepsAll, nil, nitTables},
		{"operations and tickets older than the tallies", seedDir, func(t *testing.T, w damagedWorkspace) {
			rollBackTable(t, w.dbPath, "operations", func() {
				rollBackTable(t, w.dbPath, "tickets", func() {
					addTicket(t, svc, w.dir, "Later")
					createBundle(t, svc, w.dir, w.currentBundle)
					createBundle(t, svc, w.dir, w.latestBundle)
				})
			})
		}, keepsAll, nil, nitTables},
		{"operations older than the latest bundle", seedDir, func(t *testing.T, w damagedWorkspace) {
			rollBackTable(t, w.dbPath, "operations", func() {
				addTicket(t, svc, w.dir, "Later")
				createBundle(t, svc, w.dir, w.currentBundle)
				createBundle(t, svc, w.dir, w.latestBundle)
			})
		}, keepsAll, nil, nitTables},
		{"operations older than the latest bundle, tampered claim", seedDir, func(t *testing.T, w damagedWorkspace) {
			rollBackTable(t, w.dbPath, "operations", func() {
				addTicket(t, svc, w.dir, "Later")
				createBundle(t, svc, w.dir, w.currentBundle)
				createBundle(t, svc, w.dir, w.latestBundle)
			})
			tamperClaim(t, w)
		}, keepsAll, nil, nitTables},
		{"tampered metadata", seedDir, tamperPrefix, needsBundle, nil, nitMetadata},
		{"salt of the wrong length", seedDir, shortenSalt, needsBundle, nil, nitMetadata},
		{"not a database", seedDir, func(t *testing.T, w damagedWorkspace) {
			if err := os.WriteFile(w.dbPath, []byte(strings.Repeat("garbage ", 1000)), 0o600); err != nil {
				t.Fatalf("given garbage: %v", err)
			}
		}, needsBundle, nil, nitUnopenable},
		{"database missing", seedDir, func(t *testing.T, w damagedWorkspace) {
			if err := os.Remove(w.dbPath); err != nil {
				t.Fatalf("given removal: %v", err)
			}
		}, needsBundle, nil, nitUnopenable},
		{"workspace is a file", seedDir, func(t *testing.T, w damagedWorkspace) {
			npPath := filepath.Join(w.dir, ".np")
			if err := errors.Join(os.RemoveAll(npPath), os.WriteFile(npPath, nil, 0o600)); err != nil {
				t.Fatalf("given a file: %v", err)
			}
		}, needsBundle, nil, nitUnopenable},
		{"database not permitted", seedDir, setMode(".np/replica.npdb", 0), keepsAll, nil, nitUnopenable},
		{"workspace directory not permitted", seedDir, setMode(".np", 0), keepsAll, nil, nitUnopenable},
		{"table missing", seedDir, dropTable, keepsAll, nil, nitUnopenable},
		{"ticket page unreadable", seedDir, unreadablePage("tickets"), keepsAll, nil, nitUnopenable},
		{"search index page unreadable", seedDir, unreadablePage("tickets_fts_data"), keepsAll, []string{fixStep}, nitSearchIndex},
		{"tampered ticket and search index page unreadable", seedDir, func(t *testing.T, w damagedWorkspace) {
			tamperTicket(t, w)
			overwriteTablePage(t, w.dbPath, "tickets_fts_data")
		}, keepsAll, nil, nitTables},
		{"old schema, tampered ticket", legacyDir, tamperTicket, needsBundle, []string{upgradeStep}, nitUpgrade},
		{"old schema, tampered claim", legacyDir, tamperClaim, needsBundle, []string{upgradeStep}, nitUpgrade},
		{"old schema, tampered metadata", legacyDir, tamperPrefix, needsBundle, []string{upgradeStep}, nitUpgrade},
		{"old schema, salt of the wrong length", legacyDir, shortenSalt, needsBundle, []string{upgradeStep}, nitUpgrade},
		{"old schema, table missing", legacyDir, dropTable, needsBundle, []string{upgradeStep}, nitUpgrade},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Given: a damaged workspace, its bundles, and a healthy workspace elsewhere.
			var w damagedWorkspace
			w.dir, w.dbPath = copyWorkspace(t, tt.seedDir)
			w.latestBundle = filepath.Join(t.TempDir(), "latest.npb")
			w.currentBundle = filepath.Join(t.TempDir(), "current.npb")
			prefix := "APP"
			if tt.seedDir == legacyDir {
				prefix = "LEG"
				upgradedDir, _ := copyWorkspace(t, legacyDir)
				if _, err := svc.WorkspaceUpgrade(t.Context(), operatorIn(upgradedDir)); err != nil {
					t.Fatalf("given WorkspaceUpgrade: %v", err)
				}
				createBundle(t, svc, upgradedDir, w.latestBundle)
			} else {
				content, err := os.ReadFile(seedBundle)
				if err := errors.Join(err, os.WriteFile(w.latestBundle, content, 0o600)); err != nil {
					t.Fatalf("given latest bundle: %v", err)
				}
				createBundle(t, svc, w.dir, w.currentBundle)
			}
			tt.damage(t, w)
			otherDir, _ := copyWorkspace(t, seedDir)
			otherBundle := filepath.Join(t.TempDir(), "other.npb")
			createBundle(t, svc, otherDir, otherBundle)
			operator := operatorIn(otherDir)
			operator.ExplicitWorkspace, operator.WorkspaceSet = w.dir, true
			agent := operator
			agent.Mode = core.ModeNit

			// When
			nitAdvice := remediations(t, svc, agent)
			advice := remediations(t, svc, operator)
			if len(advice) == 0 || len(nitAdvice) == 0 {
				t.Fatalf("expected doctor to report the damage, got %q and %q", advice, nitAdvice)
			}
			r := &recovery{svc: svc, currentDir: otherDir, damagedDir: w.dir, prefix: prefix, bundlePath: w.latestBundle}
			var failed []string
			lastAdvice := ""
			const maxRounds = 2 // A damaged search index has its own fix, which leaves other findings.
			for round := 0; round < maxRounds && len(advice) > 0; round++ {
				var failedInRound []string
				failedInRound, lastAdvice = r.follow(t, advice[0])
				failed = append(failed, failedInRound...)
				advice = remediations(t, svc, operator)
			}

			// Then
			if !slices.Equal(failed, tt.wantFailed) {
				t.Errorf("commands that failed: got %q, want %q", failed, tt.wantFailed)
			}
			if !strings.Contains(lastAdvice, "Local claims and any operations missing from the bundle will be lost.") {
				t.Errorf("advice does not say what is lost: %q", lastAdvice)
			}
			if !slices.Contains(nitAdvice, tt.wantNit) {
				t.Errorf("nit remediation: got %q, want %q", nitAdvice, tt.wantNit)
			}
			for _, got := range nitAdvice {
				if got != tt.wantNit && got != nitSearchIndex {
					t.Errorf("unexpected nit remediation %q", got)
				}
			}
			if healthy, checkIDs := diagnose(t, svc, w.dir); !healthy {
				t.Fatalf("expected a healthy workspace, got %v", checkIDs)
			}
			want := w.latestBundle
			if tt.keepsAll {
				want = w.currentBundle
			}
			requireSameBundle(t, svc, w.dir, want)
			requireSameBundle(t, svc, otherDir, otherBundle)
		})
	}
}

// TestService_SQLite_AdviceForAnOuterWorkspace_LeavesTheNearestOneAlone runs doctor with a
// prefix that skips the nearest workspace.
func TestService_SQLite_AdviceForAnOuterWorkspace_LeavesTheNearestOneAlone(t *testing.T) {
	// Given: a healthy INNER workspace inside a damaged APP workspace.
	svc := newSQLiteService(sqlite.NewStore(), 1)
	outerDir := seedSearchableWorkspace(t, svc)
	outerBundle := filepath.Join(t.TempDir(), "outer.npb")
	createBundle(t, svc, outerDir, outerBundle)
	innerDir := filepath.Join(outerDir, "inner")
	if err := os.Mkdir(innerDir, 0o700); err != nil {
		t.Fatalf("given Mkdir: %v", err)
	}
	if _, err := svc.WorkspaceInit(t.Context(), operatorIn(innerDir), "INNER"); err != nil {
		t.Fatalf("given WorkspaceInit: %v", err)
	}
	addTicket(t, svc, innerDir, "Unrelated")
	innerBundle := filepath.Join(t.TempDir(), "inner.npb")
	createBundle(t, svc, innerDir, innerBundle)
	execRawSQL(t, filepath.Join(outerDir, ".np", "replica.npdb"), `UPDATE tickets SET title = 'forged';`)
	operator := operatorIn(innerDir)
	operator.ExplicitPrefix = "APP"

	// When
	advice := remediations(t, svc, operator)
	if len(advice) == 0 {
		t.Fatal("expected doctor to report the damage")
	}
	r := &recovery{svc: svc, currentDir: innerDir, damagedDir: outerDir, prefix: "APP", bundlePath: outerBundle}
	failed, _ := r.follow(t, advice[0])

	// Then
	if len(failed) != 0 {
		t.Errorf("expected every command to work, got failures %q", failed)
	}
	requireSameBundle(t, svc, outerDir, outerBundle)
	requireSameBundle(t, svc, innerDir, innerBundle)
}

// TestService_SQLite_CommandOnDamagedWorkspace_HintLeadsToAHealthyWorkspace covers an
// operator who runs a command without asking doctor first.
func TestService_SQLite_CommandOnDamagedWorkspace_HintLeadsToAHealthyWorkspace(t *testing.T) {
	svc := newSQLiteService(sqlite.NewStore(), 1)
	seedDir := seedSearchableWorkspace(t, svc)
	bundlePath := filepath.Join(t.TempDir(), "current.npb")
	createBundle(t, svc, seedDir, bundlePath)
	for _, tt := range []struct{ name, command, damage string }{
		{"restore, tampered ticket", restoreStep, `UPDATE tickets SET title = 'forged';`},
		{"restore, tampered metadata", restoreStep, `UPDATE workspace_meta SET val_text = 'FORGED' WHERE key = 'prefix';`},
		{"reset, tampered metadata", "workspace reset", `UPDATE workspace_meta SET val_text = 'FORGED' WHERE key = 'prefix';`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Given
			dir, dbPath := copyWorkspace(t, seedDir)
			execRawSQL(t, dbPath, tt.damage)
			r := &recovery{svc: svc, currentDir: dir, damagedDir: dir, prefix: "APP", bundlePath: bundlePath}

			// When
			failed, _ := r.follow(t, "nitpicking "+tt.command)

			// Then
			if !slices.Equal(failed, []string{tt.command}) {
				t.Errorf("commands that failed: got %q, want only the first", failed)
			}
			requireSameBundle(t, svc, dir, bundlePath)
			if healthy, checkIDs := diagnose(t, svc, dir); !healthy {
				t.Errorf("expected a healthy workspace, got %v", checkIDs)
			}
		})
	}
}

// TestService_SQLite_MissingWorkspace_AdviceCreatesOne covers a directory that has nothing
// to save or move.
func TestService_SQLite_MissingWorkspace_AdviceCreatesOne(t *testing.T) {
	// Given: an operator whose current directory may hold a healthy workspace that is newer
	// than the bundle and has the same prefix.
	svc := newSQLiteService(sqlite.NewStore(), 1)
	healthyDir := seedSearchableWorkspace(t, svc)
	bundlePath := filepath.Join(t.TempDir(), "older.npb")
	createBundle(t, svc, healthyDir, bundlePath)
	addTicket(t, svc, healthyDir, "Newer than the bundle")
	healthyBundle := filepath.Join(t.TempDir(), "healthy.npb")
	createBundle(t, svc, healthyDir, healthyBundle)

	for _, tt := range []struct {
		name     string
		explicit bool
	}{{"discovered", false}, {"named with --workspace", true}} {
		t.Run(tt.name, func(t *testing.T) {
			// Given
			missingDir := t.TempDir()
			operator := operatorIn(missingDir)
			if tt.explicit {
				operator = operatorIn(healthyDir)
				operator.ExplicitWorkspace, operator.WorkspaceSet = missingDir, true
			}

			// When
			advice := remediations(t, svc, operator)
			if len(advice) != 1 {
				t.Fatalf("expected one finding, got %q", advice)
			}
			r := &recovery{svc: svc, currentDir: operator.CWD, damagedDir: missingDir, prefix: "APP", bundlePath: bundlePath}
			failed, _ := r.follow(t, advice[0])

			// Then
			if len(failed) != 0 || strings.Contains(advice[0], "Move ") {
				t.Errorf("advice for a missing workspace: failed commands %q in %q", failed, advice[0])
			}
			requireSameBundle(t, svc, missingDir, bundlePath)
			requireSameBundle(t, svc, healthyDir, healthyBundle)
		})
	}
}
