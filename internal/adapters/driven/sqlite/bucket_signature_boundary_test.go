//go:build boundary

package sqlite_test

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// bucketIDEdits change the bucket_id of one bucket signature of a table to a value that is not an
// integer, but that SQLite converts to the original number when it is read as one.
var bucketIDEdits = map[string]string{
	"fraction": `UPDATE integrity_buckets SET bucket_id = bucket_id + 0.5 WHERE rowid = (SELECT min(rowid) FROM integrity_buckets WHERE table_name = ?);`,
	"text":     `UPDATE integrity_buckets SET bucket_id = bucket_id || 'x' WHERE rowid = (SELECT min(rowid) FROM integrity_buckets WHERE table_name = ?);`,
	"blob":     `UPDATE integrity_buckets SET bucket_id = CAST(bucket_id AS BLOB) WHERE rowid = (SELECT min(rowid) FROM integrity_buckets WHERE table_name = ?);`,
}

// bucketIDForgeries are the edits, and a copy that leaves the correct signature in place, so that
// every other signature still verifies.
func bucketIDForgeries() map[string]string {
	forgeries := maps.Clone(bucketIDEdits)
	forgeries["copy under a fraction"] = `INSERT INTO integrity_buckets SELECT table_name, bucket_id + 0.5, bucket_mac FROM integrity_buckets WHERE rowid = (SELECT min(rowid) FROM integrity_buckets WHERE table_name = ?);`
	return forgeries
}

// forgeBucketID runs one of bucketIDForgeries on table.
func forgeBucketID(t *testing.T, dbPath, table, forgery string) {
	t.Helper()
	execRawSQL(t, dbPath, forgery, table)
	forged := dumpTableRows(t, dbPath, `SELECT table_name FROM integrity_buckets WHERE typeof(bucket_id) <> 'integer';`)
	if len(forged) != 1 || forged[0][0] != "t:"+table {
		t.Fatalf("given one forged signature of %s, got %v", table, forged)
	}
}

// TestStore_BucketSignatureWithNonIntegerBucketID_IsDamage checks that the edit is found as soon as
// the signature is read, and not only after a later write to the same bucket.
func TestStore_BucketSignatureWithNonIntegerBucketID_IsDamage(t *testing.T) {
	listClaims := func(w core.WriteSession) error {
		_, err := w.ListClaims()
		return err
	}
	putClaim := func(w core.WriteSession) error {
		return w.PutClaim(core.ClaimRecord{TicketID: deferredID, ClaimAuthor: "alice", ClaimedAtMS: 2})
	}
	allOperations := func(w core.WriteSession) error {
		_, err := w.AllOperations()
		return err
	}
	getComment := func(w core.WriteSession) error {
		_, _, err := w.GetComment(commentID)
		return err
	}
	readTallies := func(w core.WriteSession) error {
		_, err := w.ReadTallies()
		return err
	}
	loadActiveGraph := func(w core.WriteSession) error {
		_, err := w.LoadActiveGraph()
		return err
	}
	cases := []struct {
		table   string
		prepare func(core.WriteSession) error // May be nil.
		uses    []sessionUse
	}{
		{table: "workspace_meta", uses: []sessionUse{{"open", readMetadataOnly}}},
		{table: "operations", uses: []sessionUse{{"read", allOperations}, {"write", commentOn(openID, "op-create-1")}}},
		{table: "tickets", uses: []sessionUse{{"read", getTickets(openID)}, {"write", setTitle(openID, "op-create-1")}}},
		{table: "ticket_labels", uses: []sessionUse{{"read", queryTickets(labelFilter("area", "storage"))}, {"write", setLabel("op-label-new", "area", "cli")}}},
		{
			// The seeded relationship has no row, because one of its tickets is absent.
			table:   "ticket_relationships",
			prepare: relate("op-related-added", nil, crdt.RelatedPresent),
			uses:    []sessionUse{{"read", loadActiveGraph}, {"write", relate("op-related-removed", new("op-related-added"), crdt.RelatedAbsent)}},
		},
		{table: "ticket_comments", uses: []sessionUse{{"read", getComment}, {"write", commentOn(openID, "op-create-1")}}},
		{table: "local_claims", uses: []sessionUse{{"read", listClaims}, {"write", putClaim}}},
		{table: "workspace_tallies", uses: []sessionUse{{"read", readTallies}, {"write", createTicket(freshID)}}},
	}
	for _, tc := range cases {
		for forgeryName, forgery := range bucketIDForgeries() {
			t.Run(tc.table+"/"+forgeryName, func(t *testing.T) {
				// Given
				store, opts, dbPath, _ := seedVerificationWorkspace(t)
				if tc.prepare != nil {
					if err := store.OpenWrite(t.Context(), opts, tc.prepare); err != nil {
						t.Fatalf("given prepare: %v", err)
					}
				}
				for _, use := range tc.uses {
					requireUseSucceeds(t, store, opts, use)
				}
				forgeBucketID(t, dbPath, tc.table, forgery)
				before := dumpProtectedAndSearchTables(t, dbPath)

				// When
				report, inspectErr := inspectPath(t, store, filepath.Dir(dbPath))
				useErrs := make(map[string]error)
				for _, use := range tc.uses {
					useErrs[use.name] = store.OpenWrite(t.Context(), opts, use.run)
				}
				after := dumpProtectedAndSearchTables(t, dbPath)

				// Then
				if inspectErr != nil {
					t.Fatalf("inspect: %v", inspectErr)
				}
				if tc.table == "workspace_meta" {
					if !report.MetadataFailed {
						t.Errorf("doctor did not report the metadata: %+v", report)
					}
				} else if got := failingTables(report); !slices.Equal(got, []string{tc.table}) {
					t.Errorf("doctor reported tables %v, want only %s", got, tc.table)
				}
				for name, err := range useErrs {
					t.Run(name, func(t *testing.T) { requireTamperedAndUnchanged(t, err, before, after) })
				}
			})
		}
	}
}

// TestService_SQLite_TicketBucketSignatureWithNonIntegerBucketID_DoctorAndCommandsFail covers what a
// user sees for a table that holds ticket data.
func TestService_SQLite_TicketBucketSignatureWithNonIntegerBucketID_DoctorAndCommandsFail(t *testing.T) {
	// Given
	w := seedClaimedWorkspace(t, sharedA, apart)
	forgeBucketID(t, w.dbPath, "tickets", bucketIDEdits["fraction"])
	svc := newSQLiteService(w.store, 1)
	shared := operatorIn(w.dir)

	// When
	report, doctorErr := svc.WorkspaceDoctor(t.Context(), shared)
	_, listErr := svc.QueryList(t.Context(), core.QueryListRequest{Shared: shared})

	// Then
	if doctorErr != nil {
		t.Fatalf("doctor: %v", doctorErr)
	}
	if report.Healthy || len(report.Findings) != 1 || report.Findings[0].CheckID != "workspace_integrity" || report.Findings[0].Severity != "error" {
		t.Errorf("doctor = %+v, want one workspace_integrity error", report)
	} else if !strings.Contains(report.Findings[0].Message, "table tickets ") {
		t.Errorf("message = %q, want it to name the tickets table", report.Findings[0].Message)
	}
	if appErr, ok := errors.AsType[*core.Error](listErr); !ok || appErr.Category != core.CategoryStorageError {
		t.Errorf("query list = %v, want a storage error", listErr)
	}
}

// TestService_SQLite_FixLocalClaims_ForgedBucketID_StaysHealthyAsClaimsChange checks that no edited
// signature is left that a later change to the same bucket would conflict with.
func TestService_SQLite_FixLocalClaims_ForgedBucketID_StaysHealthyAsClaimsChange(t *testing.T) {
	for editName, edit := range bucketIDEdits {
		t.Run(editName, func(t *testing.T) {
			// Given
			w := seedClaimedWorkspace(t, sharedA, sharedB, apart)
			forgeBucketID(t, w.dbPath, "local_claims", edit)
			svc := newSQLiteService(w.store, 1)
			shared := operatorIn(w.dir)
			if healthy, checkIDs := diagnose(t, svc, w.dir); healthy || !slices.Equal(checkIDs, []string{"local_claims"}) {
				t.Fatalf("given a forged signature, doctor reports healthy=%v %v, want only local_claims", healthy, checkIDs)
			}

			// When
			if _, err := svc.WorkspaceFix(t.Context(), shared, "local_claims", false); err != nil {
				t.Fatalf("fix: %v", err)
			}

			// Then
			requireHealthy := func(step string) {
				t.Helper()
				if healthy, checkIDs := diagnose(t, svc, w.dir); !healthy {
					t.Errorf("after %s, doctor reports %v", step, checkIDs)
				}
			}
			requireHealthy("the fix")
			tokens := make(map[string]string)
			for _, id := range []string{sharedA, sharedB, apart} {
				claim, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{Shared: shared, TicketID: id})
				if err != nil {
					t.Fatalf("acquire %s: %v", id, err)
				}
				tokens[id] = claim.ClaimToken
				requireHealthy("acquiring " + id)
			}
			for id, token := range tokens {
				if _, err := svc.ClaimRelease(t.Context(), shared, id, core.OptionalToken{Present: true, Value: token}); err != nil {
					t.Fatalf("release %s: %v", id, err)
				}
				requireHealthy("releasing " + id)
			}
		})
	}
}

// TestStore_LegacyV1_BucketSignatureWithNonIntegerBucketID_UpgradeFails covers the separate reader
// for the retired schema version 1.
func TestStore_LegacyV1_BucketSignatureWithNonIntegerBucketID_UpgradeFails(t *testing.T) {
	dumpV1 := func(t *testing.T, dbPath string) map[string][][]string {
		dump := make(map[string][][]string)
		for _, query := range []string{
			`PRAGMA user_version;`,
			`SELECT * FROM integrity_buckets ORDER BY 1, 2;`,
			`SELECT * FROM integrity_tables ORDER BY 1;`,
			`SELECT * FROM operations ORDER BY 1;`,
			`SELECT * FROM tickets ORDER BY 1;`,
			`SELECT * FROM local_claims ORDER BY 1;`,
		} {
			dump[query] = dumpTableRows(t, dbPath, query)
		}
		return dump
	}
	for forgeryName, forgery := range bucketIDForgeries() {
		t.Run(forgeryName, func(t *testing.T) {
			// Given
			ops, claims := sampleLegacyV1OpsAndClaims()
			npDir := buildFrozenV1Workspace(t, t.TempDir(), "LEG", "rep-v1", randBytes(t, 32), crdt.HLC{PhysicalMS: 6000}, ops, claims)
			dbPath := filepath.Join(npDir, "replica.npdb")
			forgeBucketID(t, dbPath, "tickets", forgery)
			before := dumpV1(t, dbPath)
			store := sqlite.NewStore()
			opts := core.DiscoveryOptions{ExplicitWorkspace: npDir}

			// When
			_, planErr := store.PlanWorkspaceUpgrade(t.Context(), opts)
			_, upgradeErr := store.Upgrade(t.Context(), opts, "rep-v2", randBytes(t, 32), 0)
			after := dumpV1(t, dbPath)

			// Then
			requireTamperedAndUnchanged(t, planErr, before, after)
			requireTamperedAndUnchanged(t, upgradeErr, before, after)
		})
	}
}
