package sqlite

import (
	"context"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
)

// beginTransaction starts a transaction on conn and returns the schema version it sees. It waits
// for a lock until the store's lock timeout expires or ctx is done, whichever comes first. From
// then on, statements on conn fail once ctx is done.
//
// The wait uses SQLite's interrupt instead of its busy timeout, because an interrupt does not end
// a busy timeout early. A deferred transaction takes no lock until its first read, so that read
// is part of the wait.
func (s *Store) beginTransaction(ctx context.Context, conn *sqlite.Conn, readOnly bool) (version int64, err error) {
	lockCtx, cancel := context.WithTimeout(ctx, s.lockTimeout)
	defer cancel()

	conn.SetBlockOnBusy()
	conn.SetInterrupt(lockCtx.Done())
	defer func() {
		// This must run before cancel, which would otherwise interrupt conn.
		conn.SetInterrupt(ctx.Done())
		// The transaction now holds every lock it needs in WAL mode. The timeout only keeps
		// an unexpected wait finite.
		conn.SetBusyTimeout(s.lockTimeout)
	}()

	beginSQL := `BEGIN IMMEDIATE;`
	if readOnly {
		beginSQL = `BEGIN DEFERRED;`
	}
	err = sqlitex.ExecuteTransient(conn, beginSQL, nil)
	if err == nil {
		version, err = readSchemaVersion(conn)
	}
	if err == nil {
		return version, nil
	}
	if canceled := core.CanceledError(ctx); canceled != nil {
		return 0, canceled
	}
	if sqlite.ErrCode(err).ToPrimary() == sqlite.ResultInterrupt {
		return 0, &core.StorageError{Kind: core.StorageLockTimeout, Message: "begin transaction", Cause: err}
	}
	return 0, classifySQLiteErr(err, "begin transaction")
}

// commitTransaction commits the transaction on conn unless ctx is already done. A commit that has
// started is not interrupted, so a caller that sees an error knows that nothing was committed.
func commitTransaction(ctx context.Context, conn *sqlite.Conn, description string) error {
	if err := core.CanceledError(ctx); err != nil {
		return err
	}
	conn.SetInterrupt(nil)
	if err := sqlitex.ExecuteTransient(conn, `COMMIT;`, nil); err != nil {
		return classifySQLiteErr(err, description)
	}
	return nil
}

// rollbackTransaction rolls back the transaction on conn, even if conn has been interrupted.
func rollbackTransaction(conn *sqlite.Conn) {
	conn.SetInterrupt(nil)
	// Best-effort: closing the connection also rolls back.
	_ = sqlitex.ExecuteTransient(conn, `ROLLBACK;`, nil)
}
