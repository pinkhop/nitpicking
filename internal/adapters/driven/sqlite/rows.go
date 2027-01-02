package sqlite

import (
	"fmt"
	"strings"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
)

// rowQuery selects rows from one protected table.
type rowQuery struct {
	table string
	// clauses follows "FROM <table> <alias>" and names columns by the table's layout alias.
	clauses string
	args    []any
	// extraColumns optionally lists more expressions to select. They are not
	// authenticated, so use them only for rowids and for values that are verified separately.
	extraColumns string
}

// authenticatedRow is a protected row that passed its row check. The embedded statement
// holds the table's layout columns in order, followed by any extra columns.
type authenticatedRow struct {
	*sqlite.Stmt
	pk            string
	mac           []byte
	firstExtraCol int
}

// readRows runs q and authenticates each row before passing it to onRow, failing with
// StorageWorkspaceTampered at the first row that does not verify.
//
// It adds each row's bucket to buckets. The caller must then pass buckets to
// verifyBucketsAndTable, because a row check alone cannot detect deleted or replayed rows.
// Every query that uses protected rows without first verifying the whole table must go
// through readRows, readRowsByKey, or verifyBucketsAndReadRows.
func (tx *sqliteTx) readRows(q rowQuery, buckets map[int]bool, onRow func(authenticatedRow) error) error {
	layout, err := layoutForTable(q.table)
	if err != nil {
		return err
	}
	selected := layout.aliasedColumns()
	if q.extraColumns != "" {
		selected += ", " + q.extraColumns
	}
	query := fmt.Sprintf(`SELECT %s FROM %s %s %s;`, selected, layout.name, layout.alias, q.clauses)
	return sqlitex.ExecuteTransient(tx.conn, query, &sqlitex.ExecOptions{
		Args: q.args,
		ResultFunc: func(stmt *sqlite.Stmt) error {
			row := checkStoredRow(tx.key, layout, stmt)
			if !row.authentic {
				return rowTamperedError(layout.name, row.pk)
			}
			buckets[row.bucketID] = true
			if onRow == nil {
				return nil
			}
			return onRow(authenticatedRow{
				Stmt:          stmt,
				pk:            row.pk,
				mac:           row.mac,
				firstExtraCol: layout.columnCount(),
			})
		},
	})
}

// readRowsByKey reads and authenticates the rows with the given primary keys. It adds the
// bucket of every key to buckets, so that verifying buckets also detects a deleted row.
// onRow may be nil when only the check matters.
func (tx *sqliteTx) readRowsByKey(table string, pks []string, buckets map[int]bool, onRow func(authenticatedRow) error) error {
	layout, err := layoutForTable(table)
	if err != nil {
		return err
	}
	for _, pk := range pks {
		buckets[bucketOf(pk)] = true
	}
	for start := 0; start < len(pks); start += bucketQueryChunkLen {
		chunk := pks[start:min(start+bucketQueryChunkLen, len(pks))]
		if err := tx.readRows(rowQuery{
			table:   table,
			clauses: fmt.Sprintf(`WHERE %s.%s IN (%s)`, layout.alias, layout.pkCol, placeholders(len(chunk))),
			args:    stringSliceArgs(chunk),
		}, buckets, onRow); err != nil {
			return err
		}
	}
	return nil
}

// rowTamperedError names the row by its primary key. It leaves out the key of a claim that is not a
// ticket ID, because no output may show text from a claim that cannot be trusted.
func rowTamperedError(tableName, pk string) error {
	message := fmt.Sprintf("row verification failed in %s (%s)", tableName, pk)
	if tableName == "local_claims" && !core.IsCanonicalTicketID(pk) {
		message = "row verification failed in " + tableName
	}
	return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: message}
}

func (l tableLayout) columnCount() int {
	return strings.Count(l.columns, ",") + 1
}

func (l tableLayout) aliasedColumns() string {
	return l.alias + "." + strings.ReplaceAll(l.columns, ", ", ", "+l.alias+".")
}
