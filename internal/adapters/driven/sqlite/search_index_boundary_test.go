//go:build boundary

package sqlite_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// indexedWordCount makes each search index span many blocks, so that damage to one block
// does not affect every search.
const indexedWordCount = 3000

// searchedWordInterval spaces the words that searchEverything looks for.
const searchedWordInterval = 300

func numberedWords(prefix string) string {
	var words strings.Builder
	for i := range indexedWordCount {
		fmt.Fprintf(&words, "%s%04d ", prefix, i)
	}
	return words.String()
}

func operatorIn(dir string) core.SharedOptions {
	return core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: dir}
}

// seedSearchableWorkspace creates two commented tickets through svc, with thousands of
// distinct words in one ticket and one comment.
func seedSearchableWorkspace(t *testing.T, svc *core.Service) (dir string) {
	t.Helper()
	dir = t.TempDir()
	shared := operatorIn(dir)
	if _, err := svc.WorkspaceInit(t.Context(), shared, "APP"); err != nil {
		t.Fatalf("given WorkspaceInit: %v", err)
	}
	for _, text := range []struct{ title, description, comment string }{
		{"Long", numberedWords("d"), numberedWords("c")},
		{"Short", "brief", "remark"},
	} {
		created, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: shared, Title: text.title, Description: text.description})
		if err != nil {
			t.Fatalf("given TicketCreate: %v", err)
		}
		if _, err := svc.CommentAdd(t.Context(), shared, created.TicketID, text.comment); err != nil {
			t.Fatalf("given CommentAdd: %v", err)
		}
	}
	return dir
}

// searchEverything returns the matches for words from every part of both search indexes.
func searchEverything(t *testing.T, svc *core.Service, dir string) map[string][]string {
	t.Helper()
	ticketWords := []string{"long", "short", "brief", "absent"}
	commentWords := []string{"remark", "absent"}
	for i := 0; i < indexedWordCount; i += searchedWordInterval {
		ticketWords = append(ticketWords, fmt.Sprintf("d%04d", i))
		commentWords = append(commentWords, fmt.Sprintf("c%04d", i))
	}
	found := make(map[string][]string)
	for _, word := range ticketWords {
		hits, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{Shared: operatorIn(dir), Query: word})
		if err != nil {
			t.Fatalf("QuerySearch(%q): %v", word, err)
		}
		for _, hit := range hits {
			found["ticket "+word] = append(found["ticket "+word], hit.Ticket.TicketID)
		}
	}
	for _, word := range commentWords {
		matches, err := svc.CommentSearch(t.Context(), core.CommentSearchRequest{Shared: operatorIn(dir), Query: word})
		if err != nil {
			t.Fatalf("CommentSearch(%q): %v", word, err)
		}
		for _, match := range matches {
			found["comment "+word] = append(found["comment "+word], match.Comment.CommentID)
		}
	}
	return found
}

func diagnose(t *testing.T, svc *core.Service, dir string) (healthy bool, checkIDs []string) {
	t.Helper()
	report, err := svc.WorkspaceDoctor(t.Context(), operatorIn(dir))
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	for _, finding := range report.Findings {
		checkIDs = append(checkIDs, finding.CheckID)
	}
	return report.Healthy, checkIDs
}

// execRawScript runs statements on one connection, so that a PRAGMA affects those after it.
func execRawScript(t *testing.T, dbPath string, statements []string) {
	t.Helper()
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open %s: %v", dbPath, err)
	}
	defer func() {
		// The connection only prepared the test's precondition.
		_ = conn.Close()
	}()
	for _, statement := range statements {
		if err := sqlitex.ExecuteTransient(conn, statement, nil); err != nil {
			t.Fatalf("given exec %q: %v", statement, err)
		}
	}
}

// searchIndexDamage lists ways to break a search index while leaving every protected table
// intact. INDEX stands for the search table's name and SOURCE for the table it indexes.
var searchIndexDamage = []struct {
	name       string
	statements []string
}{
	{"index blocks deleted", []string{`DELETE FROM INDEX_data WHERE id > 10;`}},
	{"all blocks deleted", []string{`DELETE FROM INDEX_data;`}},
	{"index blocks altered", []string{`UPDATE INDEX_data SET block = zeroblob(length(block)) WHERE id > 10;`}},
	{"structure block altered", []string{`UPDATE INDEX_data SET block = x'00' WHERE id = 10;`}},
	{"block lookup emptied", []string{`DELETE FROM INDEX_idx;`}},
	{"last block lookup row deleted", []string{`DELETE FROM INDEX_idx WHERE (segid, term) IN (SELECT segid, max(term) FROM INDEX_idx GROUP BY segid);`}},
	{"document sizes deleted", []string{`DELETE FROM INDEX_docsize;`}},
	{"configuration deleted", []string{`DELETE FROM INDEX_config;`}},
	{"unknown format version", []string{`UPDATE INDEX_config SET v = 99 WHERE k = 'version';`}},
	{"rows moved", []string{`UPDATE INDEX SET rowid = rowid + 100;`}},
	{"search table missing", []string{`DROP TABLE INDEX;`}},
	{"search table missing but its shadow tables present", []string{`PRAGMA writable_schema = ON;`, `DELETE FROM sqlite_schema WHERE name = 'INDEX';`}},
	{"search table replaced by an ordinary table", []string{`DROP TABLE INDEX;`, `CREATE TABLE INDEX AS SELECT * FROM SOURCE;`}},
	{"data table missing", []string{`DROP TABLE INDEX_data;`}},
	{"block lookup table missing", []string{`DROP TABLE INDEX_idx;`}},
	{"content table missing", []string{`DROP TABLE INDEX_content;`}},
	{"document size table missing", []string{`DROP TABLE INDEX_docsize;`}},
	{"configuration table missing", []string{`DROP TABLE INDEX_config;`}},
}

func damageSearchIndex(t *testing.T, dbPath, index, source string, statements []string) {
	t.Helper()
	replacer := strings.NewReplacer("INDEX", index, "SOURCE", source)
	script := make([]string, len(statements))
	for i, statement := range statements {
		script[i] = replacer.Replace(statement)
	}
	execRawScript(t, dbPath, script)
}

func TestService_SQLite_DamagedSearchIndex_IsReportedAndRepaired(t *testing.T) {
	svc := newSQLiteService(sqlite.NewStore(), 1)
	seedDir := seedSearchableWorkspace(t, svc)
	bundlePath := filepath.Join(t.TempDir(), "intact.npb")
	if _, err := svc.BundleCreate(t.Context(), operatorIn(seedDir), bundlePath, true, false); err != nil {
		t.Fatalf("given BundleCreate: %v", err)
	}
	wantFound := searchEverything(t, svc, seedDir)
	if len(wantFound) != 3+1+2*indexedWordCount/searchedWordInterval {
		t.Fatalf("given every present word to be found, got matches for %d words", len(wantFound))
	}
	if healthy, checkIDs := diagnose(t, svc, seedDir); !healthy {
		t.Fatalf("given a healthy workspace, got %v", checkIDs)
	}

	restore := func(t *testing.T, dir string) error {
		_, err := svc.BundleRestore(t.Context(), operatorIn(dir), bundlePath, 1<<20)
		return err
	}
	repairs := []struct {
		name string
		run  func(t *testing.T, dir string) error
	}{
		{"fix", func(t *testing.T, dir string) error {
			_, err := svc.WorkspaceFix(t.Context(), operatorIn(dir), "search_index", false)
			return err
		}},
		{"restore", restore},
		{"reset and restore", func(t *testing.T, dir string) error {
			if _, err := svc.WorkspaceReset(t.Context(), operatorIn(dir)); err != nil {
				return err
			}
			return restore(t, dir)
		}},
	}
	for _, index := range []struct{ name, source string }{{"tickets_fts", "tickets"}, {"comments_fts", "ticket_comments"}} {
		for _, damage := range searchIndexDamage {
			t.Run(index.name+"/"+damage.name, func(t *testing.T) {
				// Given
				damagedDir, dbPath := copyWorkspace(t, seedDir)
				damageSearchIndex(t, dbPath, index.name, index.source, damage.statements)

				// When
				healthy, checkIDs := diagnose(t, svc, damagedDir)

				// Then
				if healthy || !slices.Equal(checkIDs, []string{"search_index"}) {
					t.Errorf("expected only a search_index finding, got healthy=%v findings=%v", healthy, checkIDs)
				}

				for _, repair := range repairs {
					t.Run(repair.name, func(t *testing.T) {
						// Given
						dir, _ := copyWorkspace(t, damagedDir)

						// When
						err := repair.run(t, dir)
						// Then
						if err != nil {
							t.Fatalf("repair: %v", err)
						}
						if diff := cmp.Diff(wantFound, searchEverything(t, svc, dir)); diff != "" {
							t.Errorf("search results after repair (-want +got):\n%s", diff)
						}
						if healthy, checkIDs := diagnose(t, svc, dir); !healthy {
							t.Errorf("expected a healthy workspace after repair, got %v", checkIDs)
						}
					})
				}
			})
		}
	}
}

// TestService_SQLite_UnusualText_SearchIndexIsHealthy guards the check that searches for
// each indexed word: a word must be found by searching for its indexed form.
func TestService_SQLite_UnusualText_SearchIndexIsHealthy(t *testing.T) {
	// Given
	svc := newSQLiteService(sqlite.NewStore(), 2)
	dir := t.TempDir()
	shared := operatorIn(dir)
	if _, err := svc.WorkspaceInit(t.Context(), shared, "APP"); err != nil {
		t.Fatalf("given WorkspaceInit: %v", err)
	}
	for _, text := range []string{
		`"quoted" OR NOT (near* AND col:umn) ^start - + {brace}`,
		"İstanbul ıslak STRASSE straße ǅungla ﬃ Ⅷ ộ Ộ e\u0301 a\u0301\u0323b",
		"日本語テキスト 한국어 العربية हिन्दी 🧪 \u200d\u200b \U0001D400",
		strings.Repeat("x", 40000),
		strings.Repeat("日", 11000), // Longer than an indexed word can be, so FTS5 cuts it inside a character.
	} {
		created, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: shared, Title: "Text", Description: text})
		if err != nil {
			t.Fatalf("given TicketCreate(%.40q): %v", text, err)
		}
		if _, err := svc.CommentAdd(t.Context(), shared, created.TicketID, text); err != nil {
			t.Fatalf("given CommentAdd(%.40q): %v", text, err)
		}
	}

	// When
	healthy, checkIDs := diagnose(t, svc, dir)

	// Then
	if !healthy {
		t.Errorf("expected a healthy workspace, got %v", checkIDs)
	}
}

// TestStore_ResetOrUpgradeOfV1Workspace_ReplacesDamagedSearchIndex covers workspaces that
// still have the previous schema, which take a different path through reset.
func TestStore_ResetOrUpgradeOfV1Workspace_ReplacesDamagedSearchIndex(t *testing.T) {
	store := sqlite.NewStore()
	replacements := []struct {
		name string
		run  func(t *testing.T, opts core.DiscoveryOptions) error
	}{
		{"reset", func(t *testing.T, opts core.DiscoveryOptions) error {
			_, err := store.Reset(t.Context(), opts, "rep-2", randBytes(t, 32))
			return err
		}},
		{"upgrade", func(t *testing.T, opts core.DiscoveryOptions) error {
			_, err := store.Upgrade(t.Context(), opts, "rep-2", randBytes(t, 32), 0)
			return err
		}},
	}
	for _, replacement := range replacements {
		for _, damage := range searchIndexDamage {
			t.Run(replacement.name+"/"+damage.name, func(t *testing.T) {
				// Given
				ops, _ := sampleLegacyV1OpsAndClaims()
				npPath := buildFrozenV1Workspace(t, t.TempDir(), "APP", "rep-1", randBytes(t, 32), crdt.HLC{PhysicalMS: 9000}, ops, nil)
				dbPath := filepath.Join(npPath, "replica.npdb")
				damageSearchIndex(t, dbPath, "tickets_fts", "tickets", damage.statements)
				damageSearchIndex(t, dbPath, "comments_fts", "ticket_comments", damage.statements)

				// When
				err := replacement.run(t, core.DiscoveryOptions{ExplicitWorkspace: npPath})
				// Then
				if err != nil {
					t.Fatalf("%s: %v", replacement.name, err)
				}
				report, err := inspectPath(t, store, npPath)
				if err != nil {
					t.Fatalf("InspectWorkspace: %v", err)
				}
				if diff := cmp.Diff(core.IntegrityReport{WorkspacePath: report.WorkspacePath}, report); diff != "" {
					t.Errorf("integrity report (-want +got):\n%s", diff)
				}
			})
		}
	}
}

// TestService_SQLite_LeftoverSearchIndexRow_DoesNotBlockNewRecords leaves an index row at
// the rowid that the next ticket or comment will use.
func TestService_SQLite_LeftoverSearchIndexRow_DoesNotBlockNewRecords(t *testing.T) {
	// Given
	svc := newSQLiteService(sqlite.NewStore(), 3)
	dir := seedSearchableWorkspace(t, svc)
	dbPath := filepath.Join(dir, ".np", "replica.npdb")
	execRawSQL(t, dbPath, `INSERT INTO tickets_fts(rowid, ticket_id, title, description, acceptance_criteria, author) SELECT max(rowid) + 1, 'APP-999999', 'leftover', '', '', 'bob' FROM tickets;`)
	execRawSQL(t, dbPath, `INSERT INTO comments_fts(rowid, comment_id, ticket_id, author, body) SELECT max(rowid) + 1, 'APP-999999-c999999', 'APP-999999', 'bob', 'leftover' FROM ticket_comments;`)
	if healthy, _ := diagnose(t, svc, dir); healthy {
		t.Fatal("given leftover rows, expected doctor to report them")
	}

	// When
	created, createErr := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: operatorIn(dir), Title: "Newcomer"})
	if createErr != nil {
		t.Fatalf("TicketCreate: %v", createErr)
	}
	_, commentErr := svc.CommentAdd(t.Context(), operatorIn(dir), created.TicketID, "Newest")

	// Then
	if commentErr != nil {
		t.Fatalf("CommentAdd: %v", commentErr)
	}
	hits, err := svc.QuerySearch(t.Context(), core.QuerySearchRequest{Shared: operatorIn(dir), Query: "newcomer"})
	if err != nil || len(hits) != 1 {
		t.Errorf("expected the new ticket to be found, got %d hits, err=%v", len(hits), err)
	}
	if healthy, checkIDs := diagnose(t, svc, dir); !healthy {
		t.Errorf("expected the new rows to replace the leftover ones, got %v", checkIDs)
	}
}

// TestService_SQLite_DoctorDuringAnotherWrite_ChecksSearchIndex shows that the temporary
// tables behind the check need no write lock on the workspace.
func TestService_SQLite_DoctorDuringAnotherWrite_ChecksSearchIndex(t *testing.T) {
	// Given
	svc := newSQLiteService(sqlite.NewStoreWithTimeout(50*time.Millisecond), 4)
	dir := seedSearchableWorkspace(t, svc)
	dbPath := filepath.Join(dir, ".np", "replica.npdb")
	execRawSQL(t, dbPath, `DELETE FROM comments_fts_idx;`)
	writer, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("given open writer: %v", err)
	}
	defer func() {
		// Closing also rolls back the writer's empty transaction.
		_ = writer.Close()
	}()
	if err := sqlitex.ExecuteTransient(writer, `BEGIN IMMEDIATE;`, nil); err != nil {
		t.Fatalf("given write lock: %v", err)
	}

	// When
	_, checkIDs := diagnose(t, svc, dir)

	// Then
	if !slices.Equal(checkIDs, []string{"search_index"}) {
		t.Errorf("expected a search_index finding, got %v", checkIDs)
	}
}

// TestService_SQLite_RedefinedSearchIndex_IsReportedAndRepaired recreates an index that is
// consistent with its own definition, but whose definition hides a column from searches.
func TestService_SQLite_RedefinedSearchIndex_IsReportedAndRepaired(t *testing.T) {
	// Given
	svc := newSQLiteService(sqlite.NewStore(), 5)
	dir := seedSearchableWorkspace(t, svc)
	wantFound := searchEverything(t, svc, dir)
	execRawScript(t, filepath.Join(dir, ".np", "replica.npdb"), []string{
		`DROP TABLE tickets_fts;`,
		`CREATE VIRTUAL TABLE tickets_fts USING fts5(ticket_id UNINDEXED, title, description UNINDEXED, acceptance_criteria, author, tokenize = 'unicode61');`,
		`INSERT INTO tickets_fts(rowid, ticket_id, title, description, acceptance_criteria, author) SELECT rowid, ticket_id, title, description, acceptance_criteria, author FROM tickets;`,
	})

	// When
	_, damagedCheckIDs := diagnose(t, svc, dir)
	_, fixErr := svc.WorkspaceFix(t.Context(), operatorIn(dir), "search_index", false)

	// Then
	if !slices.Equal(damagedCheckIDs, []string{"search_index"}) {
		t.Errorf("expected a search_index finding, got %v", damagedCheckIDs)
	}
	if fixErr != nil {
		t.Fatalf("WorkspaceFix: %v", fixErr)
	}
	if diff := cmp.Diff(wantFound, searchEverything(t, svc, dir)); diff != "" {
		t.Errorf("search results after repair (-want +got):\n%s", diff)
	}
	if healthy, checkIDs := diagnose(t, svc, dir); !healthy {
		t.Errorf("expected a healthy workspace after repair, got %v", checkIDs)
	}
}
