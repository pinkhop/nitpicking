package sqlite

import (
	"fmt"
	"slices"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// claimVerification is the outcome of verifying every stored claim.
type claimVerification struct {
	damage          core.ClaimDamage
	untrustedRowIDs []int64
}

// verifyClaims decides which stored claims can be trusted. A claim can be trusted only if its own
// row, its bucket MAC, and the table MAC all verify. Signing the table again makes every row in it
// look genuine, so a repair must not keep a claim on the strength of its row MAC alone: an older
// copy of a claim has a valid one.
//
// prefix is the workspace's prefix. The caller decides whether to trust the tickets table, which
// supplies the ticket IDs in the result.
func verifyClaims(conn *sqlite.Conn, key []byte, prefix string) (claimVerification, error) {
	layout, err := layoutForTable("local_claims")
	if err != nil {
		return claimVerification{}, err
	}
	rowIDCol := layout.columnCount()

	type storedClaim struct {
		rowID    int64
		ticketID string
		bucketID int
		isIntact bool // The row verifies, and commands can read it.
	}
	var claims []storedClaim
	table, err := verifyTable(conn, key, layout.name, func(stmt *sqlite.Stmt, row storedRow) error {
		claims = append(claims, storedClaim{
			rowID:    stmt.ColumnInt64(rowIDCol),
			ticketID: row.pk,
			bucketID: row.bucketID,
			isIntact: row.authentic && isReadableClaim(stmt),
		})
		return nil
	})
	if err != nil {
		return claimVerification{}, err
	}

	var untrustedRowIDs []int64
	var untrustedTicketIDs []string
	for _, claim := range claims {
		isBucketValid := !table.failingBuckets[claim.bucketID]
		if claim.isIntact && isBucketValid && table.isTableMACValid {
			continue
		}
		untrustedRowIDs = append(untrustedRowIDs, claim.rowID)
		untrustedTicketIDs = append(untrustedTicketIDs, claim.ticketID)
	}
	existingTicketIDs, err := findExistingTickets(conn, prefix, untrustedTicketIDs)
	if err != nil {
		return claimVerification{}, err
	}
	return claimVerification{
		damage: core.ClaimDamage{
			TicketIDs:          existingTicketIDs,
			UnidentifiedClaims: len(untrustedRowIDs) - len(existingTicketIDs),
			ClaimsMayBeMissing: !table.areBucketsAndTableValid(),
		},
		untrustedRowIDs: untrustedRowIDs,
	}, nil
}

// inspectClaims verifies the claims for doctor. areReadable is false if SQLite cannot read them,
// which no repair can fix.
//
// Call it after every other check. Once a read has found a damaged page, SQLite refuses to create
// the temporary table that findSearchIndexDamage needs, which would look like a damaged search index.
func inspectClaims(conn *sqlite.Conn, key []byte, prefix string) (damage core.ClaimDamage, areReadable bool, err error) {
	verification, err := verifyClaims(conn, key, prefix)
	if err != nil {
		if classifySQLiteErr(err, "").Kind == core.StorageWorkspaceCorrupt {
			return core.ClaimDamage{}, false, nil
		}
		return core.ClaimDamage{}, false, err
	}
	return verification.damage, true, nil
}

// isReadableClaim reports whether commands accept the claim in the layout columns of stmt. A row
// with valid MACs can still hold a claim that they reject, because whoever can edit the database
// can also compute MACs.
func isReadableClaim(stmt *sqlite.Stmt) bool {
	claim, err := scanClaim(stmt)
	return err == nil && core.RequireLegalClaimText(claim) == nil
}

// findExistingTickets returns those of ticketIDs that belong to a ticket, sorted ascending. The IDs
// come from untrusted rows and the result is displayed, so an ID must also have the canonical form.
func findExistingTickets(conn *sqlite.Conn, prefix string, ticketIDs []string) ([]string, error) {
	canonicalIDs := slices.DeleteFunc(slices.Clone(ticketIDs), func(id string) bool {
		return crdt.ValidateTicketID(id, prefix) != nil
	})
	var existing []string
	for chunk := range slices.Chunk(canonicalIDs, bucketQueryChunkLen) {
		query := fmt.Sprintf(`SELECT ticket_id FROM tickets WHERE ticket_id IN (%s);`, placeholders(len(chunk)))
		if err := sqlitex.ExecuteTransient(conn, query, &sqlitex.ExecOptions{
			Args: stringSliceArgs(chunk),
			ResultFunc: func(stmt *sqlite.Stmt) error {
				existing = append(existing, stmt.ColumnText(0))
				return nil
			},
		}); err != nil {
			return nil, err
		}
	}
	slices.Sort(existing)
	return existing, nil
}

// removeUntrustedClaims deletes the claims that verification rejected, and signs the rest again.
func removeUntrustedClaims(conn *sqlite.Conn, key []byte, verification claimVerification) error {
	for _, rowID := range verification.untrustedRowIDs {
		if err := sqlitex.ExecuteTransient(conn, `DELETE FROM local_claims WHERE rowid = ?;`, &sqlitex.ExecOptions{
			Args: []any{rowID},
		}); err != nil {
			return err
		}
	}
	return recomputeTableIntegrity(conn, key, "local_claims", nil)
}

// requireWritableClaims fails if a repair of the claims could do something other than it reports.
//
// Triggers could keep rows that the repair deletes, which it would then sign, or change other
// tables. This program creates none.
func requireWritableClaims(conn *sqlite.Conn) error {
	hasTrigger, err := queryCondition(conn, `SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'trigger');`)
	if err != nil {
		return classifySQLiteErr(err, "look for triggers")
	}
	if hasTrigger {
		return &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "the database has a trigger that was added outside this program"}
	}
	return nil
}
