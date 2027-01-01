package sqlite

import (
	"fmt"
	"slices"
	"strings"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// searchIndex describes an FTS5 table and the materialized table that it indexes. Rows
// correspond by rowid.
type searchIndex struct {
	table       string
	sourceTable string
	columns     string // Present in both tables.
	ddl         string
}

var searchIndexes = []searchIndex{
	{
		table:       "tickets_fts",
		sourceTable: "tickets",
		columns:     "ticket_id, title, description, acceptance_criteria, author",
		ddl: `CREATE VIRTUAL TABLE tickets_fts USING fts5(
			ticket_id UNINDEXED,
			title,
			description,
			acceptance_criteria,
			author,
			tokenize = 'unicode61'
		);`,
	},
	{
		table:       "comments_fts",
		sourceTable: "ticket_comments",
		columns:     "comment_id, ticket_id, author, body",
		ddl: `CREATE VIRTUAL TABLE comments_fts USING fts5(
			comment_id UNINDEXED,
			ticket_id UNINDEXED,
			author,
			body,
			tokenize = 'unicode61'
		);`,
	},
}

// maxIndexedWordBytes is the length at which FTS5 cuts off a longer word.
const maxIndexedWordBytes = 32768

// ftsShadowTableSuffixes name the ordinary tables in which FTS5 stores a search index.
var ftsShadowTableSuffixes = []string{"_data", "_idx", "_content", "_docsize", "_config"}

func createSearchIndexes(conn *sqlite.Conn) error {
	for _, index := range searchIndexes {
		if err := sqlitex.ExecuteTransient(conn, index.ddl, nil); err != nil {
			return fmt.Errorf("create %s: %w", index.table, err)
		}
	}
	return nil
}

// dropSearchIndexes removes the search indexes, even if rows or whole tables of an index are
// missing or wrong. Emptying an index instead would edit its blocks in place and keep any
// damage. It fails if SQLite cannot read the database pages that hold an index.
func dropSearchIndexes(conn *sqlite.Conn) error {
	for _, index := range searchIndexes {
		// SQLite loads a virtual table before dropping it, and FTS5 refuses to load without
		// a configuration table that names a format version it knows.
		statements := []string{
			fmt.Sprintf(`DROP TABLE IF EXISTS %s_config;`, index.table),
			fmt.Sprintf(`CREATE TABLE %s_config(k PRIMARY KEY, v) WITHOUT ROWID;`, index.table),
			fmt.Sprintf(`INSERT INTO %s_config(k, v) VALUES ('version', 4);`, index.table), // #nosec G201 -- constant table name
			fmt.Sprintf(`DROP TABLE IF EXISTS %s;`, index.table),
		}
		// Shadow tables outlive a search table that was missing or was an ordinary table.
		for _, suffix := range ftsShadowTableSuffixes {
			statements = append(statements, fmt.Sprintf(`DROP TABLE IF EXISTS %s%s;`, index.table, suffix))
		}
		for _, statement := range statements {
			if err := sqlitex.ExecuteTransient(conn, statement, nil); err != nil {
				return fmt.Errorf("drop %s: %w", index.table, err)
			}
		}
	}
	return nil
}

// recreateSearchIndexes replaces the search indexes with empty ones.
func recreateSearchIndexes(conn *sqlite.Conn) error {
	if err := dropSearchIndexes(conn); err != nil {
		return err
	}
	return createSearchIndexes(conn)
}

// rebuildSearchIndexes replaces the search indexes with ones built from the materialized
// tables, which the caller must have verified.
func rebuildSearchIndexes(conn *sqlite.Conn) error {
	if err := recreateSearchIndexes(conn); err != nil {
		return err
	}
	for _, index := range searchIndexes {
		populate := fmt.Sprintf(`INSERT INTO %s(rowid, %s) SELECT rowid, %s FROM %s;`, index.table, index.columns, index.columns, index.sourceTable) // #nosec G201 -- constant names
		if err := sqlitex.ExecuteTransient(conn, populate, nil); err != nil {
			return fmt.Errorf("populate %s: %w", index.table, err)
		}
	}
	return nil
}

// findSearchIndexDamage reports whether any search index is missing, is unreadable, is
// defined differently, differs from its materialized table, or cannot find a word that it
// contains. The caller must have
// verified the materialized tables. It writes nothing to the workspace, but it creates
// temporary tables, which last until the caller's transaction is rolled back.
func findSearchIndexDamage(conn *sqlite.Conn) (bool, error) {
	checks := []func(*sqlite.Conn, searchIndex) (bool, error){
		searchIndexIsMissingOrRedefined,
		searchIndexDiffersFromSource,
		searchIndexFailsIntegrityCheck,
		searchIndexMissesItsOwnWords,
	}
	for _, index := range searchIndexes {
		for _, check := range checks {
			damaged, err := check(conn, index)
			if err != nil && !meansSearchIndexIsUnreadable(err) {
				return false, fmt.Errorf("check %s: %w", index.table, err)
			}
			if damaged || err != nil {
				return true, nil
			}
		}
	}
	return false, nil
}

// meansSearchIndexIsUnreadable separates damage from passing conditions such as a lock
// timeout. SQLite reports a missing table and an unknown FTS5 format only as a general error.
func meansSearchIndexIsUnreadable(err error) bool {
	code := sqlite.ErrCode(err).ToPrimary()
	return code == sqlite.ResultCorrupt || code == sqlite.ResultError
}

// searchIndexIsMissingOrRedefined compares definitions without regard to white space. An
// index that leaves out a column or splits words differently can be consistent in itself.
func searchIndexIsMissingOrRedefined(conn *sqlite.Conn, index searchIndex) (bool, error) {
	definition := ""
	err := sqlitex.ExecuteTransient(conn, `SELECT sql FROM sqlite_schema WHERE name = ?;`, &sqlitex.ExecOptions{
		Args: []any{index.table},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			definition = stmt.ColumnText(0)
			return nil
		},
	})
	want := strings.TrimSuffix(index.ddl, ";") // SQLite stores the statement without it.
	return !slices.Equal(strings.Fields(definition), strings.Fields(want)), err
}

// searchIndexDiffersFromSource compares the text stored with the index, including rowids,
// because a write finds the index row to replace by its rowid.
func searchIndexDiffersFromSource(conn *sqlite.Conn, index searchIndex) (bool, error) {
	inSource := fmt.Sprintf(`SELECT rowid, %s FROM %s`, index.columns, index.sourceTable) // #nosec G201 -- constant names
	inIndex := fmt.Sprintf(`SELECT rowid, %s FROM %s`, index.columns, index.table)        // #nosec G201 -- constant names
	return queryCondition(conn, fmt.Sprintf(`SELECT EXISTS (%s EXCEPT %s) OR EXISTS (%s EXCEPT %s);`, inSource, inIndex, inIndex, inSource))
}

// searchIndexFailsIntegrityCheck checks the indexed words against the text stored with the
// index.
func searchIndexFailsIntegrityCheck(conn *sqlite.Conn, index searchIndex) (bool, error) {
	passed := false
	err := sqlitex.ExecuteTransient(conn, fmt.Sprintf(`PRAGMA integrity_check(%s);`, index.table), &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			passed = stmt.ColumnText(0) == "ok"
			return nil
		},
	})
	return !passed, err
}

// searchIndexMissesItsOwnWords searches for every indexed word and compares the number of
// matches with the number that the index records. SQLite's integrity check reads the index
// blocks in order, so it does not notice when the table that locates a word's block has
// lost rows. Words of the maximum length are left out, because FTS5 can cut one inside a
// character, and the remainder is then not valid text to search for.
func searchIndexMissesItsOwnWords(conn *sqlite.Conn, index searchIndex) (bool, error) {
	createVocabulary := fmt.Sprintf(`CREATE VIRTUAL TABLE temp.%s_vocabulary USING fts5vocab(main, %s, row);`, index.table, index.table)
	if err := sqlitex.ExecuteTransient(conn, createVocabulary, nil); err != nil {
		return false, err
	}
	return queryCondition(conn, fmt.Sprintf( // #nosec G201 -- constant table name
		`SELECT EXISTS (
			SELECT 1 FROM temp.%[1]s_vocabulary AS word
			WHERE length(CAST(word.term AS BLOB)) < %[2]d
			AND word.doc <> (SELECT count(*) FROM %[1]s WHERE %[1]s MATCH '"' || word.term || '"')
		);`, index.table, maxIndexedWordBytes))
}

// queryCondition runs a query that returns one Boolean value.
func queryCondition(conn *sqlite.Conn, query string) (bool, error) {
	condition := false
	err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			condition = stmt.ColumnBool(0)
			return nil
		},
	})
	return condition, err
}
