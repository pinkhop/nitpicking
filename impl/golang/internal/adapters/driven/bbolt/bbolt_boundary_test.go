//go:build boundary

package bbolt_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/google/go-cmp/cmp"
	drivenbbolt "github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/bbolt"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/codecs/bundlev1"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/configurator"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	bolt "go.etcd.io/bbolt"
	bolterrors "go.etcd.io/bbolt/errors"
)

func newBBoltApp(t *testing.T) *configurator.App {
	t.Helper()
	app, err := configurator.New(configurator.Settings{
		Persistence: configurator.BackendBBolt,
		Search:      configurator.SearchBBolt,
	})
	if err != nil {
		t.Fatalf("configurator.New() failed: %v", err)
	}
	return app
}

func openRawBolt(t *testing.T, dbPath string, readOnly bool) *bolt.DB {
	t.Helper()
	db, err := bolt.Open(dbPath, 0o600, &bolt.Options{ReadOnly: readOnly, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("bolt.Open(%q) failed: %v", dbPath, err)
	}
	return db
}

func TestBBolt_InitAndDiscoverWorkspace_RealFilesystem(t *testing.T) {
	t.Run("duplicate Init returns already_exists", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := app.Init(t.Context(), root, "OUT"); err != nil {
			t.Fatalf("Init() failed: %v", err)
		}

		// When
		dupErr := app.Init(t.Context(), root, "OUT")

		// Then
		if !nitpicking.HasCategory(dupErr, nitpicking.ErrCategoryAlreadyExists) {
			t.Fatalf("duplicate Init() error = %v, want already_exists", dupErr)
		}
	})

	t.Run("existing empty .np directory initializes cleanly", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".np"), 0o750); err != nil {
			t.Fatalf("Mkdir failed: %v", err)
		}

		// When
		err := app.Init(t.Context(), root, "EMP")
		// Then
		if err != nil {
			t.Fatalf("Init() on empty .np failed: %v", err)
		}
	})

	t.Run("concurrent Init on empty .np directory succeeds once and returns already_exists for losers", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".np"), 0o750); err != nil {
			t.Fatalf("Mkdir failed: %v", err)
		}

		// When
		const workers = 4
		errs := make([]error, workers)
		var wg sync.WaitGroup
		for i := range workers {
			wg.Go(func() {
				errs[i] = app.Init(t.Context(), root, "CON")
			})
		}
		wg.Wait()

		// Then
		var successes, alreadyExists int
		for i, err := range errs {
			switch {
			case err == nil:
				successes++
			case nitpicking.HasCategory(err, nitpicking.ErrCategoryAlreadyExists):
				alreadyExists++
			default:
				t.Fatalf("worker %d unexpected error: %v", i, err)
			}
		}
		if successes != 1 || alreadyExists != workers-1 {
			t.Fatalf("concurrent Init: successes=%d alreadyExists=%d, want 1 and %d", successes, alreadyExists, workers-1)
		}
		ws, err := app.Open(t.Context(), root, nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open after concurrent Init failed: %v", err)
		}
		// Best-effort cleanup in test verification.
		_ = ws.Close()
	})

	t.Run("non-empty uninitialized .np directory fails Init with storage_error", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		npDir := filepath.Join(root, ".np")
		if err := os.Mkdir(npDir, 0o750); err != nil {
			t.Fatalf("Mkdir failed: %v", err)
		}
		if err := os.WriteFile(filepath.Join(npDir, "nitpicking.sqlite"), []byte("SQLite format 3\x00"), 0o600); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}

		// When
		err := app.Init(t.Context(), root, "LEG")

		// Then
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryStorage) {
			t.Fatalf("Init() error = %v, want storage_error", err)
		}
	})

	t.Run("default discovery resolves nearest .np directory", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		outer := filepath.Join(root, "outer")
		inner := filepath.Join(outer, "inner")
		deep := filepath.Join(inner, "src", "pkg")
		if err := os.MkdirAll(deep, 0o750); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := app.Init(t.Context(), outer, "OUT"); err != nil {
			t.Fatalf("Init(outer) failed: %v", err)
		}
		if err := app.Init(t.Context(), inner, "INN"); err != nil {
			t.Fatalf("Init(inner) failed: %v", err)
		}

		// When
		found, err := app.DiscoverWorkspace(t.Context(), deep, nitpicking.DiscoverOptions{})

		// Then
		if err != nil || filepath.Base(found) != ".np" || filepath.Base(filepath.Dir(found)) != "inner" {
			t.Fatalf("default discover = (%q, %v), want .../inner/.np", found, err)
		}
	})

	t.Run("prefix-aware discovery resolves matching outer .np directory", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		outer := filepath.Join(root, "outer")
		inner := filepath.Join(outer, "inner")
		deep := filepath.Join(inner, "src", "pkg")
		if err := os.MkdirAll(deep, 0o750); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := app.Init(t.Context(), outer, "OUT"); err != nil {
			t.Fatalf("Init(outer) failed: %v", err)
		}
		if err := app.Init(t.Context(), inner, "INN"); err != nil {
			t.Fatalf("Init(inner) failed: %v", err)
		}

		// When
		found, err := app.DiscoverWorkspace(t.Context(), deep, nitpicking.DiscoverOptions{Prefix: "OUT"})

		// Then
		if err != nil || filepath.Base(found) != ".np" || filepath.Base(filepath.Dir(found)) != "outer" {
			t.Fatalf("prefix-aware discover = (%q, %v), want .../outer/.np", found, err)
		}
	})

	t.Run("override path with mismatched prefix returns prefix_mismatch", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		inner := filepath.Join(root, "inner")
		deep := filepath.Join(inner, "src", "pkg")
		if err := os.MkdirAll(deep, 0o750); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := app.Init(t.Context(), inner, "INN"); err != nil {
			t.Fatalf("Init(inner) failed: %v", err)
		}

		// When
		_, err := app.DiscoverWorkspace(t.Context(), deep, nitpicking.DiscoverOptions{OverridePath: inner, Prefix: "OUT"})

		// Then
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryPrefixMismatch) {
			t.Fatalf("override prefix mismatch error = %v, want prefix_mismatch", err)
		}
	})
}

func TestBBolt_WorkspaceFileIsNotSQLite(t *testing.T) {
	// Given
	app := newBBoltApp(t)
	root := t.TempDir()

	// When
	if err := app.Init(t.Context(), root, "APP"); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	// Then
	npDir := filepath.Join(root, ".np")
	entries, err := os.ReadDir(npDir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	var foundBBolt bool
	for _, entry := range entries {
		if strings.Contains(entry.Name(), "sqlite") {
			t.Fatalf("unexpected sqlite file %q in .np/", entry.Name())
		}
		if entry.Name() == "local-v1.npdb" {
			foundBBolt = true
		}
	}
	if !foundBBolt {
		t.Fatalf("expected local-v1.npdb in .np/, got %v", entries)
	}
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(npDir, "local-v1.npdb")))
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if bytes.HasPrefix(raw, []byte("SQLite format 3\x00")) {
		t.Fatalf("local-v1.npdb unexpectedly has SQLite header")
	}
}

func TestBBolt_TokenStorageIsNonReversibleSHA256(t *testing.T) {
	// Given
	app := newBBoltApp(t)
	root := t.TempDir()
	if err := app.Init(t.Context(), root, "APP"); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	ws, err := app.Open(t.Context(), root, nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() {
		// Best-effort cleanup in test teardown.
		_ = ws.Close()
	}()

	// When
	created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Secret claim",
		Author: "alice",
		Claim:  true,
	})
	if err != nil {
		t.Fatalf("CreateTicket failed: %v", err)
	}
	if err := ws.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Then: verify raw DB file and claims bucket store SHA-256 digests, never plaintext tokens.
	dbPath := filepath.Join(root, ".np", "local-v1.npdb")
	rawBytes, err := os.ReadFile(filepath.Clean(dbPath))
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if bytes.Contains(rawBytes, []byte(created.ClaimToken)) {
		t.Fatalf("plaintext claim_token found in bbolt file")
	}

	db := openRawBolt(t, dbPath, true)
	defer func() {
		// Best-effort close of read-only inspection DB.
		_ = db.Close()
	}()

	var storedDigest []byte
	if err := db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("claims"))
		if b == nil {
			return errors.New("claims bucket missing")
		}
		raw := b.Get([]byte(created.Ticket.ID))
		if raw == nil {
			return errors.New("claim record missing")
		}
		var sc struct {
			TicketID    string `cbor:"1,keyasint"`
			TokenSHA256 []byte `cbor:"2,keyasint"`
		}
		if err := cbor.Unmarshal(raw, &sc); err != nil {
			return err
		}
		storedDigest = sc.TokenSHA256
		return nil
	}); err != nil {
		t.Fatalf("inspect claims bucket failed: %v", err)
	}

	wantSum := sha256.Sum256([]byte(created.ClaimToken))
	if !bytes.Equal(storedDigest, wantSum[:]) {
		t.Fatalf("stored claim digest = %x, want %x", storedDigest, wantSum)
	}
}

func TestBBolt_TamperDetection(t *testing.T) {
	cases := []struct {
		name   string
		tamper func(tx *bolt.Tx, ticketID string) error
	}{
		{
			name: "tampered ticket record",
			tamper: func(tx *bolt.Tx, ticketID string) error {
				b := tx.Bucket([]byte("tickets"))
				if b == nil {
					return errors.New("tickets bucket missing")
				}
				return b.Put([]byte(ticketID), []byte{0xa0})
			},
		},
		{
			name: "deleted claim record out-of-band",
			tamper: func(tx *bolt.Tx, ticketID string) error {
				b := tx.Bucket([]byte("claims"))
				if b == nil {
					return errors.New("claims bucket missing")
				}
				return b.Delete([]byte(ticketID))
			},
		},
		{
			name: "tampered operations bucket",
			tamper: func(tx *bolt.Tx, _ string) error {
				b := tx.Bucket([]byte("operations"))
				if b == nil {
					return errors.New("operations bucket missing")
				}
				k, _ := b.Cursor().First()
				if k == nil {
					return errors.New("expected at least one operation")
				}
				return b.Put(k, []byte{0xa0})
			},
		},
		{
			name: "tampered integrity_mac",
			tamper: func(tx *bolt.Tx, _ string) error {
				b := tx.Bucket([]byte("meta"))
				if b == nil {
					return errors.New("meta bucket missing")
				}
				mac := bytes.Clone(b.Get([]byte("integrity_mac")))
				if len(mac) == 0 {
					return errors.New("integrity_mac missing")
				}
				mac[0] ^= 0xff
				return b.Put([]byte("integrity_mac"), mac)
			},
		},
		{
			name: "unexpected top-level bucket",
			tamper: func(tx *bolt.Tx, _ string) error {
				_, err := tx.CreateBucket([]byte("rogue_bucket"))
				return err
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			app := newBBoltApp(t)
			root := t.TempDir()
			if err := app.Init(t.Context(), root, "APP"); err != nil {
				t.Fatalf("Init failed: %v", err)
			}
			openWS, err := app.Open(t.Context(), root, nitpicking.OpenOptions{})
			if err != nil {
				t.Fatalf("Open failed: %v", err)
			}
			defer func() {
				// Best-effort cleanup in test teardown.
				_ = openWS.Close()
			}()
			created, err := openWS.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
				Title:  "Tamper target",
				Author: "alice",
				Claim:  true,
			})
			if err != nil {
				t.Fatalf("CreateTicket failed: %v", err)
			}

			dbPath := filepath.Join(root, ".np", "local-v1.npdb")
			rawDB := openRawBolt(t, dbPath, false)
			if err := rawDB.Update(func(tx *bolt.Tx) error {
				return tc.tamper(tx, created.Ticket.ID)
			}); err != nil {
				t.Fatalf("tamper Update failed: %v", err)
			}
			if err := rawDB.Close(); err != nil {
				t.Fatalf("rawDB.Close failed: %v", err)
			}

			// When
			_, freshOpenErr := app.Open(t.Context(), root, nitpicking.OpenOptions{})
			_, readErr := openWS.GetTicket(t.Context(), created.Ticket.ID)
			_, writeErr := openWS.AddComment(t.Context(), created.Ticket.ID, "After tamper", "alice")
			report, diagErr := app.Diagnose(t.Context(), root, nitpicking.DiagnoseOptions{})

			// Then
			if !nitpicking.HasCategory(freshOpenErr, nitpicking.ErrCategoryStorage) {
				t.Fatalf("fresh Open() error = %v, want storage_error", freshOpenErr)
			}
			if !nitpicking.HasCategory(readErr, nitpicking.ErrCategoryStorage) {
				t.Fatalf("open handle GetTicket() error = %v, want storage_error", readErr)
			}
			if !nitpicking.HasCategory(writeErr, nitpicking.ErrCategoryStorage) {
				t.Fatalf("open handle AddComment() error = %v, want storage_error", writeErr)
			}
			if diagErr != nil || len(report.Findings) != 1 || report.Findings[0].CheckID != nitpicking.CheckWorkspaceIntegrity || report.Findings[0].Fixable {
				t.Fatalf("Diagnose() = (%+v, %v), want single non-fixable workspace_integrity finding", report, diagErr)
			}
		})
	}
}

func TestBBolt_ResetClearsStateAndIsVisibleAcrossHandles(t *testing.T) {
	// Given
	app := newBBoltApp(t)
	root := t.TempDir()
	if err := app.Init(t.Context(), root, "APP"); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	ws1, err := app.Open(t.Context(), root, nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open ws1 failed: %v", err)
	}
	defer func() {
		// Best-effort cleanup in test teardown.
		_ = ws1.Close()
	}()
	ws2, err := app.Open(t.Context(), root, nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open ws2 failed: %v", err)
	}
	defer func() {
		// Best-effort cleanup in test teardown.
		_ = ws2.Close()
	}()
	infoBefore, err := ws1.WorkspaceInfo(t.Context())
	if err != nil {
		t.Fatalf("WorkspaceInfo failed: %v", err)
	}
	t1, err := ws2.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "bbolt reset target",
		Author: "alice",
		Claim:  true,
	})
	if err != nil {
		t.Fatalf("CreateTicket t1 failed: %v", err)
	}
	if _, err := ws2.AddComment(t.Context(), t1.Ticket.ID, "Resettable comment", "alice"); err != nil {
		t.Fatalf("AddComment failed: %v", err)
	}
	t2, err := ws2.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "bbolt deleted target",
		Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket t2 failed: %v", err)
	}
	if _, err := ws2.DeleteTicket(t.Context(), t2.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{}); err != nil {
		t.Fatalf("DeleteTicket t2 failed: %v", err)
	}

	// When
	errReset := ws2.Reset(t.Context())
	info1After, errInfo1 := ws1.WorkspaceInfo(t.Context())
	ticketsAfter, errList := ws1.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
	_, errGet1 := ws1.GetTicket(t.Context(), t1.Ticket.ID)
	_, errGet2 := ws1.GetTicket(t.Context(), t2.Ticket.ID)
	bundleAfter, errBundle := ws1.CreateBundle(t.Context())
	searchAfter, errSearch := ws1.SearchTickets(t.Context(), "Resettable", nitpicking.SearchTicketsOptions{IncludeComments: true})

	// Then
	if errReset != nil {
		t.Fatalf("ws2.Reset() unexpected error: %v", errReset)
	}
	if errInfo1 != nil || info1After.Prefix != "APP" || info1After.ReplicaID == infoBefore.ReplicaID {
		t.Fatalf("ws1.WorkspaceInfo after reset = (%+v, %v), before=%q", info1After, errInfo1, infoBefore.ReplicaID)
	}
	if errList != nil || len(ticketsAfter) != 0 {
		t.Fatalf("ws1.ListTickets after reset = (%v, %v), want empty", ticketsAfter, errList)
	}
	if !nitpicking.HasCategory(errGet1, nitpicking.ErrCategoryNotFound) || !nitpicking.HasCategory(errGet2, nitpicking.ErrCategoryNotFound) {
		t.Fatalf("GetTicket after reset = (%v, %v), want not_found", errGet1, errGet2)
	}
	if errBundle != nil || len(bundleAfter.Operations) != 0 {
		t.Fatalf("ws1.CreateBundle after reset = (%+v, %v), want empty", bundleAfter, errBundle)
	}
	if errSearch != nil || len(searchAfter) != 0 {
		t.Fatalf("ws1.SearchTickets after reset = (%v, %v), want empty", searchAfter, errSearch)
	}
}

func TestBBolt_CorruptionAndIncompatibleVersion(t *testing.T) {
	t.Run("corrupted bbolt file fails Open and surfaces workspace_integrity", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := app.Init(t.Context(), root, "APP"); err != nil {
			t.Fatalf("Init failed: %v", err)
		}
		dbPath := filepath.Join(root, ".np", "local-v1.npdb")
		if err := os.WriteFile(filepath.Clean(dbPath), []byte("not a valid bbolt database"), 0o600); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}

		// When
		_, openErr := app.Open(t.Context(), root, nitpicking.OpenOptions{})
		report, diagErr := app.Diagnose(t.Context(), root, nitpicking.DiagnoseOptions{})

		// Then
		if !nitpicking.HasCategory(openErr, nitpicking.ErrCategoryStorage) {
			t.Fatalf("Open() error = %v, want storage_error", openErr)
		}
		if diagErr != nil || len(report.Findings) != 1 || report.Findings[0].CheckID != nitpicking.CheckWorkspaceIntegrity {
			t.Fatalf("Diagnose() = (%+v, %v), want single workspace_integrity finding", report, diagErr)
		}
	})

	t.Run("empty 0-byte bbolt file fails Open and surfaces workspace_integrity", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := app.Init(t.Context(), root, "APP"); err != nil {
			t.Fatalf("Init failed: %v", err)
		}
		dbPath := filepath.Join(root, ".np", "local-v1.npdb")
		if err := os.WriteFile(filepath.Clean(dbPath), nil, 0o600); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}

		// When
		_, openErr := app.Open(t.Context(), root, nitpicking.OpenOptions{})
		report, diagErr := app.Diagnose(t.Context(), root, nitpicking.DiagnoseOptions{})

		// Then
		if !nitpicking.HasCategory(openErr, nitpicking.ErrCategoryStorage) {
			t.Fatalf("Open() error = %v, want storage_error", openErr)
		}
		if diagErr != nil || len(report.Findings) != 1 || report.Findings[0].CheckID != nitpicking.CheckWorkspaceIntegrity {
			t.Fatalf("Diagnose() = (%+v, %v), want single workspace_integrity finding", report, diagErr)
		}
	})

	t.Run("unsupported format_version fails Open and surfaces workspace_integrity", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := app.Init(t.Context(), root, "APP"); err != nil {
			t.Fatalf("Init failed: %v", err)
		}
		dbPath := filepath.Join(root, ".np", "local-v1.npdb")
		db := openRawBolt(t, dbPath, false)
		if err := db.Update(func(tx *bolt.Tx) error {
			b := tx.Bucket([]byte("meta"))
			if b == nil {
				return errors.New("meta bucket missing")
			}
			var metaMap map[int]any
			if err := cbor.Unmarshal(b.Get([]byte("workspace")), &metaMap); err != nil {
				return err
			}
			metaMap[1] = uint64(99)
			encoded, err := cbor.Marshal(metaMap)
			if err != nil {
				return err
			}
			return b.Put([]byte("workspace"), encoded)
		}); err != nil {
			t.Fatalf("Update failed: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}

		// When
		_, openErr := app.Open(t.Context(), root, nitpicking.OpenOptions{})
		report, diagErr := app.Diagnose(t.Context(), root, nitpicking.DiagnoseOptions{})

		// Then
		if !nitpicking.HasCategory(openErr, nitpicking.ErrCategoryStorage) {
			t.Fatalf("Open() error = %v, want storage_error", openErr)
		}
		if diagErr != nil || len(report.Findings) != 1 || report.Findings[0].CheckID != nitpicking.CheckWorkspaceIntegrity {
			t.Fatalf("Diagnose() = (%+v, %v), want single workspace_integrity finding", report, diagErr)
		}
	})
}

func TestBBolt_SearchRecallAndDriftRecovery(t *testing.T) {
	// Given
	app := newBBoltApp(t)
	root := t.TempDir()
	if err := app.Init(t.Context(), root, "APP"); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	ws, err := app.Open(t.Context(), root, nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() {
		// Best-effort cleanup in test teardown.
		_ = ws.Close()
	}()

	t1, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:       "Handle foo_bar and OR operator",
		Description: "C++ parser edge case --- marker",
		Author:      "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket #1 failed: %v", err)
	}
	t2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Secondary ticket",
		Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket #2 failed: %v", err)
	}
	if _, err := ws.AddComment(t.Context(), t2.Ticket.ID, "Check foo_bar in comments", "bob"); err != nil {
		t.Fatalf("AddComment failed: %v", err)
	}

	// Simulate stale search index drift directly in bbolt search buckets without touching authoritative buckets.
	dbPath := filepath.Join(root, ".np", "local-v1.npdb")
	db := openRawBolt(t, dbPath, false)
	if err := db.Update(func(tx *bolt.Tx) error {
		for _, name := range [][]byte{[]byte("search_docs"), []byte("search_terms")} {
			if err := tx.DeleteBucket(name); err != nil && !errors.Is(err, bolterrors.ErrBucketNotFound) {
				return err
			}
			if _, err := tx.CreateBucket(name); err != nil {
				return err
			}
		}
		sm := tx.Bucket([]byte("search_meta"))
		if sm == nil {
			return errors.New("search_meta missing")
		}
		negOne, err := cbor.Marshal(int64(-1))
		if err != nil {
			return err
		}
		return sm.Put([]byte("generation"), negOne)
	}); err != nil {
		t.Fatalf("corrupt search index failed: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// When
	hitsNoComments, err1 := ws.SearchTickets(t.Context(), "foo_bar", nitpicking.SearchTicketsOptions{IncludeComments: false})
	hitsWithComments, err2 := ws.SearchTickets(t.Context(), "foo_bar", nitpicking.SearchTicketsOptions{IncludeComments: true})
	hitsOrKeyword, err3 := ws.SearchTickets(t.Context(), "OR", nitpicking.SearchTicketsOptions{})
	hitsPunctuation, err4 := ws.SearchTickets(t.Context(), "---", nitpicking.SearchTicketsOptions{})
	commentHits, err5 := ws.SearchComments(t.Context(), "foo_bar", nitpicking.SearchCommentsScope{Author: "BOB"})

	// Then
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil {
		t.Fatalf("unexpected search errors: %v %v %v %v %v", err1, err2, err3, err4, err5)
	}
	if len(hitsNoComments) != 1 || hitsNoComments[0].ID != t1.Ticket.ID {
		t.Fatalf("expected only %s without comments, got %+v", t1.Ticket.ID, hitsNoComments)
	}
	if len(hitsWithComments) != 2 {
		t.Fatalf("expected 2 tickets with comments after drift rebuild, got %d", len(hitsWithComments))
	}
	if len(hitsOrKeyword) != 1 || hitsOrKeyword[0].ID != t1.Ticket.ID {
		t.Fatalf("expected 'OR' to match %s, got %+v", t1.Ticket.ID, hitsOrKeyword)
	}
	if len(hitsPunctuation) != 1 || hitsPunctuation[0].ID != t1.Ticket.ID {
		t.Fatalf("expected pure punctuation '---' to match %s, got %+v", t1.Ticket.ID, hitsPunctuation)
	}
	if len(commentHits) != 1 || commentHits[0].TicketID != t2.Ticket.ID {
		t.Fatalf("expected 1 comment hit on %s, got %+v", t2.Ticket.ID, commentHits)
	}
}

func TestBoundaryHelperProcess(t *testing.T) {
	mode := os.Getenv("NP_BBOLT_HELPER_MODE")
	if mode == "" {
		return
	}
	root := os.Getenv("NP_BBOLT_HELPER_ROOT")

	switch mode {
	case "hold_write_lock":
		dbPath := filepath.Join(root, ".np", "local-v1.npdb")
		db, err := bolt.Open(dbPath, 0o600, &bolt.Options{Timeout: 2 * time.Second})
		if err != nil {
			t.Fatalf("helper bolt.Open failed: %v", err)
		}
		defer func() {
			// Best-effort close on helper exit.
			_ = db.Close()
		}()
		_, _ = fmt.Fprintln(os.Stdout, "LOCKED")
		// Wait until parent closes stdin.
		buf := make([]byte, 1)
		_, _ = os.Stdin.Read(buf)

	case "claim_next_ready":
		app := newBBoltApp(t)
		ws, err := app.Open(t.Context(), root, nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("helper Open failed: %v", err)
		}
		defer func() {
			// Best-effort close on helper exit.
			_ = ws.Close()
		}()
		res, err := ws.ClaimNextReady(t.Context(), "proc-worker", nil)
		if err != nil {
			if nitpicking.HasCategory(err, nitpicking.ErrCategoryNotFound) {
				_, _ = fmt.Fprintln(os.Stdout, "NOT_FOUND")
				return
			}
			t.Fatalf("helper ClaimNextReady unexpected error: %v", err)
		}
		_, _ = fmt.Fprintf(os.Stdout, "CLAIMED:%s\n", res.Ticket.ID)
	}
}

func TestBBolt_MultiProcessConcurrencyAndLockTimeout(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}

	t.Run("lock timeout on open handle against external process writer returns storage_error", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := app.Init(t.Context(), root, "APP"); err != nil {
			t.Fatalf("Init failed: %v", err)
		}
		timeout := 60 * time.Millisecond
		ws, err := app.Open(t.Context(), root, nitpicking.OpenOptions{LockTimeout: &timeout})
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		defer func() {
			// Best-effort cleanup in test teardown.
			_ = ws.Close()
		}()

		// #nosec G204 -- re-invoking own test binary for multi-process lock contention boundary test.
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestBoundaryHelperProcess$")
		cmd.Env = append(os.Environ(), "NP_BBOLT_HELPER_MODE=hold_write_lock", "NP_BBOLT_HELPER_ROOT="+root)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatalf("StdinPipe failed: %v", err)
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatalf("StdoutPipe failed: %v", err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatalf("cmd.Start failed: %v", err)
		}
		defer func() {
			// Best-effort cleanup of helper subprocess.
			_ = stdin.Close()
			_ = cmd.Wait()
		}()

		scanner := bufio.NewScanner(stdout)
		if !scanner.Scan() || !strings.Contains(scanner.Text(), "LOCKED") {
			t.Fatalf("helper failed to acquire write lock: %q", scanner.Text())
		}

		// When
		_, createErr := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Contended", Author: "alice"})

		// Then
		if !nitpicking.HasCategory(createErr, nitpicking.ErrCategoryStorage) {
			t.Fatalf("CreateTicket() under lock contention = %v, want storage_error", createErr)
		}
	})

	t.Run("lock timeout on Open against external process writer returns storage_error", func(t *testing.T) {
		// Given
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := app.Init(t.Context(), root, "APP"); err != nil {
			t.Fatalf("Init failed: %v", err)
		}

		// #nosec G204 -- re-invoking own test binary for multi-process lock contention boundary test.
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestBoundaryHelperProcess$")
		cmd.Env = append(os.Environ(), "NP_BBOLT_HELPER_MODE=hold_write_lock", "NP_BBOLT_HELPER_ROOT="+root)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatalf("StdinPipe failed: %v", err)
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatalf("StdoutPipe failed: %v", err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatalf("cmd.Start failed: %v", err)
		}
		defer func() {
			// Best-effort cleanup of helper subprocess.
			_ = stdin.Close()
			_ = cmd.Wait()
		}()

		scanner := bufio.NewScanner(stdout)
		if !scanner.Scan() || !strings.Contains(scanner.Text(), "LOCKED") {
			t.Fatalf("helper failed to acquire write lock: %q", scanner.Text())
		}

		timeout := 60 * time.Millisecond

		// When
		_, openErr := app.Open(t.Context(), root, nitpicking.OpenOptions{LockTimeout: &timeout})

		// Then
		if !nitpicking.HasCategory(openErr, nitpicking.ErrCategoryStorage) {
			t.Fatalf("Open() under lock contention = %v, want storage_error", openErr)
		}
	})

	t.Run("concurrent OS processes ClaimNextReady atomically without duplicate claims", func(t *testing.T) {
		// Given: 3 ready tickets, 5 independent OS processes racing ClaimNextReady
		app := newBBoltApp(t)
		root := t.TempDir()
		if err := app.Init(t.Context(), root, "APP"); err != nil {
			t.Fatalf("Init failed: %v", err)
		}
		ws, err := app.Open(t.Context(), root, nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		for range 3 {
			if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Race task", Author: "alice"}); err != nil {
				t.Fatalf("CreateTicket failed: %v", err)
			}
		}
		if err := ws.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}

		// When
		const procs = 5
		outputs := make([]string, procs)
		errs := make([]error, procs)
		var wg sync.WaitGroup
		for i := range procs {
			wg.Go(func() {
				// #nosec G204 -- re-invoking own test binary for multi-process ClaimNextReady boundary test.
				cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestBoundaryHelperProcess$")
				cmd.Env = append(os.Environ(), "NP_BBOLT_HELPER_MODE=claim_next_ready", "NP_BBOLT_HELPER_ROOT="+root)
				out, err := cmd.CombinedOutput()
				outputs[i] = string(out)
				errs[i] = err
			})
		}
		wg.Wait()

		// Then
		claimed := make(map[string]struct{})
		notFound := 0
		for i := range procs {
			if errs[i] != nil {
				t.Fatalf("process %d failed: %v\noutput:\n%s", i, errs[i], outputs[i])
			}
			for line := range strings.Lines(outputs[i]) {
				line = strings.TrimSpace(line)
				if id, ok := strings.CutPrefix(line, "CLAIMED:"); ok {
					if _, dup := claimed[id]; dup {
						t.Fatalf("duplicate claim across processes for %s", id)
					}
					claimed[id] = struct{}{}
				} else if line == "NOT_FOUND" {
					notFound++
				}
			}
		}
		if len(claimed) != 3 || notFound != 2 {
			t.Fatalf("expected 3 claimed and 2 NOT_FOUND, got claimed=%d notFound=%d", len(claimed), notFound)
		}

		report, diagErr := app.Diagnose(t.Context(), root, nitpicking.DiagnoseOptions{})
		if diagErr != nil || len(report.Findings) != 0 {
			t.Fatalf("Diagnose after concurrent claims = (%+v, %v), want 0 findings", report, diagErr)
		}
	})
}

func TestBBolt_EndToEndConfiguratorAndBundleV1RoundTrip(t *testing.T) {
	// Given
	app := newBBoltApp(t)
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	if err := app.Init(t.Context(), srcDir, "PRJ"); err != nil {
		t.Fatalf("Init(src) failed: %v", err)
	}
	if err := app.Init(t.Context(), dstDir, "PRJ"); err != nil {
		t.Fatalf("Init(dst) failed: %v", err)
	}
	src, err := app.Open(t.Context(), srcDir, nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open(src) failed: %v", err)
	}
	defer func() {
		// Best-effort cleanup in test teardown.
		_ = src.Close()
	}()
	dst, err := app.Open(t.Context(), dstDir, nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open(dst) failed: %v", err)
	}
	defer func() {
		// Best-effort cleanup in test teardown.
		_ = dst.Close()
	}()

	parent, err := src.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Parent",
		Author: "alice",
		Labels: []nitpicking.Label{{Key: "area", Value: "core"}},
		Claim:  true,
	})
	if err != nil {
		t.Fatalf("CreateTicket(parent) failed: %v", err)
	}
	child, err := src.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Child",
		Author: "alice",
		Parent: &parent.Ticket.ID,
	})
	if err != nil {
		t.Fatalf("CreateTicket(child) failed: %v", err)
	}
	if _, err := src.AddComment(t.Context(), child.Ticket.ID, "Ready to work", "alice"); err != nil {
		t.Fatalf("AddComment failed: %v", err)
	}

	// When
	bundle, err := src.CreateBundle(t.Context())
	if err != nil {
		t.Fatalf("CreateBundle failed: %v", err)
	}
	wireBytes, err := bundlev1.Encode(bundle)
	if err != nil {
		t.Fatalf("bundlev1.Encode failed: %v", err)
	}
	decoded, err := bundlev1.Decode(wireBytes)
	if err != nil {
		t.Fatalf("bundlev1.Decode failed: %v", err)
	}
	if err := dst.RestoreBundle(t.Context(), decoded); err != nil {
		t.Fatalf("RestoreBundle failed: %v", err)
	}
	dstTickets, err := dst.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
	if err != nil {
		t.Fatalf("dst.ListTickets failed: %v", err)
	}
	dstParent, err := dst.GetTicket(t.Context(), parent.Ticket.ID)
	if err != nil {
		t.Fatalf("dst.GetTicket(parent) failed: %v", err)
	}

	// Then
	if len(dstTickets) != 2 {
		t.Fatalf("expected 2 restored tickets, got %d", len(dstTickets))
	}
	if dstParent.Claimed {
		t.Fatalf("RestoreBundle must not restore local claims")
	}
	if diff := cmp.Diff([]nitpicking.Label{{Key: "area", Value: "core"}}, dstParent.Labels); diff != "" {
		t.Fatalf("restored labels mismatch (-want +got):\n%s", diff)
	}
}

func TestBBolt_WriteTxAtomicRollback(t *testing.T) {
	// Given
	adapter := drivenbbolt.New()
	root := t.TempDir()
	if err := adapter.Init(t.Context(), root, "APP", "rep-1"); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	store, err := adapter.Open(t.Context(), root, 2*time.Second)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() {
		// Best-effort cleanup in test teardown.
		_ = store.Close()
	}()

	sentinel := errors.New("simulated write failure")
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	// When
	txErr := store.InWriteTx(t.Context(), func(tx core.WriteTx) error {
		if err := tx.AppendOperations([]nitpicking.Operation{
			{
				OpID:      "op-rollback",
				ReplicaID: "rep-1",
				HLC:       nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTime:  now,
				Author:    "alice",
				TicketID:  "APP-00001",
				OpType:    nitpicking.OpTicketCreate,
				Payload: nitpicking.TicketCreatePayload{
					Title:    "Should roll back",
					Priority: nitpicking.PriorityP2,
					State:    nitpicking.StateOpen,
				},
			},
		}); err != nil {
			return err
		}
		if err := tx.UpsertTicket(core.MaterializedTicket{
			ID:        "APP-00001",
			Title:     "Should roll back",
			Priority:  nitpicking.PriorityP2,
			State:     nitpicking.StateOpen,
			Author:    "alice",
			AuthorKey: "alice",
			CreatedAt: now,
		}); err != nil {
			return err
		}
		if err := tx.PutClaim(core.ClaimRecord{
			TicketID:    "APP-00001",
			TokenSHA256: sha256.Sum256([]byte("secret")),
			Author:      "alice",
			ClaimedAt:   now,
		}); err != nil {
			return err
		}
		return sentinel
	})

	// Then
	if !errors.Is(txErr, sentinel) {
		t.Fatalf("InWriteTx error = %v, want %v", txErr, sentinel)
	}
	var ops []nitpicking.Operation
	var tickets []core.MaterializedTicket
	var claims []core.ClaimRecord
	if err := store.InReadTx(t.Context(), func(tx core.ReadTx) error {
		var err error
		ops, err = tx.ListOperations()
		if err != nil {
			return err
		}
		tickets, err = tx.ListTickets()
		if err != nil {
			return err
		}
		claims, err = tx.ListClaims()
		return err
	}); err != nil {
		t.Fatalf("InReadTx after rollback failed: %v", err)
	}
	if len(ops) != 0 || len(tickets) != 0 || len(claims) != 0 {
		t.Fatalf("rollback leaked state: ops=%d tickets=%d claims=%d", len(ops), len(tickets), len(claims))
	}
}
