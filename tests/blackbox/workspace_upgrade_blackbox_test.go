//go:build blackbox && !windows

package blackbox_test

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha3"
	"encoding/binary"
	"encoding/json/v2"
	"hash"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	zsqlite "zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func v1SHA3() hash.Hash { return sha3.New256() }

type v1Col struct {
	tag  byte
	i64  int64
	text string
	blob []byte
}

func v1RowMAC(key []byte, tbl string, cols []v1Col) []byte {
	mac := hmac.New(v1SHA3, key)
	var b4 [4]byte
	var b8 [8]byte
	binary.BigEndian.PutUint32(b4[:], uint32(len(tbl))) // #nosec G115 -- test constant
	_, _ = mac.Write(b4[:])
	_, _ = mac.Write([]byte(tbl))
	for _, c := range cols {
		_, _ = mac.Write([]byte{c.tag})
		switch c.tag {
		case 0x00:
		case 0x01:
			binary.BigEndian.PutUint64(b8[:], uint64(c.i64)) // #nosec G115 -- test encoding
			_, _ = mac.Write(b8[:])
		case 0x02:
			binary.BigEndian.PutUint32(b4[:], uint32(len(c.text))) // #nosec G115 -- test string
			_, _ = mac.Write(b4[:])
			_, _ = mac.Write([]byte(c.text))
		case 0x03:
			binary.BigEndian.PutUint32(b4[:], uint32(len(c.blob))) // #nosec G115 -- test blob
			_, _ = mac.Write(b4[:])
			_, _ = mac.Write(c.blob)
		}
	}
	return mac.Sum(nil)
}

func v1BucketOf(pk string) int {
	sum := sha3.Sum256([]byte(pk))
	return int(binary.BigEndian.Uint64(sum[:8]) % 1024) // #nosec G115 -- modulo 1024
}

func v1BucketMAC(key []byte, tbl string, bid int, rowMACs [][]byte) []byte {
	mac := hmac.New(v1SHA3, key)
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], uint32(len(tbl))) // #nosec G115 -- test constant
	_, _ = mac.Write(b4[:])
	_, _ = mac.Write([]byte(tbl))
	binary.BigEndian.PutUint32(b4[:], uint32(bid)) // #nosec G115 -- 0..1023
	_, _ = mac.Write(b4[:])
	binary.BigEndian.PutUint32(b4[:], uint32(len(rowMACs))) // #nosec G115 -- test slice
	_, _ = mac.Write(b4[:])
	for _, rm := range rowMACs {
		binary.BigEndian.PutUint32(b4[:], uint32(len(rm))) // #nosec G115 -- 32-byte MAC
		_, _ = mac.Write(b4[:])
		_, _ = mac.Write(rm)
	}
	return mac.Sum(nil)
}

func v1TableMAC(key []byte, tbl string, buckets map[int][]byte) []byte {
	mac := hmac.New(v1SHA3, key)
	var b4 [4]byte
	binary.BigEndian.PutUint32(b4[:], uint32(len(tbl))) // #nosec G115 -- test constant
	_, _ = mac.Write(b4[:])
	_, _ = mac.Write([]byte(tbl))
	binary.BigEndian.PutUint32(b4[:], 1024)
	_, _ = mac.Write(b4[:])
	for b := range 1024 {
		bm, ok := buckets[b]
		if !ok {
			bm = v1BucketMAC(key, tbl, b, nil)
		}
		binary.BigEndian.PutUint32(b4[:], uint32(len(bm))) // #nosec G115 -- 32-byte MAC
		_, _ = mac.Write(b4[:])
		_, _ = mac.Write(bm)
	}
	return mac.Sum(nil)
}

func seedBlackboxV1Workspace(t *testing.T, rootDir, prefix string, claimsCount int) string {
	t.Helper()
	npDir := filepath.Join(rootDir, ".np")
	if err := os.MkdirAll(npDir, 0o750); err != nil {
		t.Fatalf("mkdir .np: %v", err)
	}
	dbPath := filepath.Join(npDir, "replica.npdb")
	conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite|zsqlite.OpenCreate)
	if err != nil {
		t.Fatalf("open v1 db: %v", err)
	}
	defer func() { _ = conn.Close() }()

	salt := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		t.Fatalf("rand salt: %v", err)
	}
	key, err := hkdf.Key(sha3.New256, []byte("nitpicking-local-workspace-integrity-v1-secret"), salt, "nitpicking-integrity-v1", 32)
	if err != nil {
		t.Fatalf("hkdf: %v", err)
	}

	ddls := []string{
		`PRAGMA journal_mode=wal;`,
		`PRAGMA user_version = 1;`,
		`CREATE TABLE workspace_meta (key TEXT PRIMARY KEY, val_text TEXT, val_int INTEGER, val_blob BLOB, row_mac BLOB NOT NULL);`,
		`CREATE TABLE operations (op_id TEXT PRIMARY KEY, seq INTEGER NOT NULL, op_blob BLOB NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE tickets (ticket_id TEXT PRIMARY KEY, title TEXT NOT NULL, description TEXT NOT NULL, acceptance_criteria TEXT NOT NULL, priority TEXT NOT NULL, state TEXT NOT NULL, author TEXT NOT NULL, parent TEXT, created_at_ms INTEGER NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE ticket_labels (pk TEXT PRIMARY KEY, ticket_id TEXT NOT NULL, key_lower TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE ticket_relationships (pk TEXT PRIMARY KEY, kind TEXT NOT NULL, a_id TEXT NOT NULL, b_id TEXT NOT NULL, value TEXT NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE ticket_comments (comment_id TEXT PRIMARY KEY, ticket_id TEXT NOT NULL, author TEXT NOT NULL, body TEXT NOT NULL, created_at_ms INTEGER NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE local_claims (ticket_id TEXT PRIMARY KEY, token_digest BLOB NOT NULL, claim_author TEXT NOT NULL, claimed_at_ms INTEGER NOT NULL, row_mac BLOB NOT NULL);`,
		`CREATE TABLE integrity_buckets (table_name TEXT NOT NULL, bucket_id INTEGER NOT NULL, bucket_mac BLOB NOT NULL, PRIMARY KEY (table_name, bucket_id));`,
		`CREATE TABLE integrity_tables (table_name TEXT PRIMARY KEY, table_mac BLOB NOT NULL);`,
		`CREATE VIRTUAL TABLE tickets_fts USING fts5(ticket_id UNINDEXED, title, description, acceptance_criteria, author, tokenize = 'unicode61');`,
		`CREATE VIRTUAL TABLE comments_fts USING fts5(comment_id UNINDEXED, ticket_id UNINDEXED, author, body, tokenize = 'unicode61');`,
	}
	for _, ddl := range ddls {
		if err := sqlitex.ExecuteTransient(conn, ddl, nil); err != nil {
			t.Fatalf("ddl %s: %v", ddl, err)
		}
	}

	writeIntegrity := func(tbl string, pkMACs map[string][]byte) {
		byB := make(map[int][]struct {
			pk  string
			mac []byte
		})
		for pk, m := range pkMACs {
			b := v1BucketOf(pk)
			byB[b] = append(byB[b], struct {
				pk  string
				mac []byte
			}{pk: pk, mac: m})
		}
		storedB := make(map[int][]byte)
		for b, rows := range byB {
			slices.SortFunc(rows, func(a, b struct {
				pk  string
				mac []byte
			},
			) int {
				return strings.Compare(a.pk, b.pk)
			})
			macs := make([][]byte, len(rows))
			for i, r := range rows {
				macs[i] = r.mac
			}
			bm := v1BucketMAC(key, tbl, b, macs)
			storedB[b] = bm
			if err := sqlitex.ExecuteTransient(conn, `INSERT INTO integrity_buckets(table_name, bucket_id, bucket_mac) VALUES (?, ?, ?);`,
				&sqlitex.ExecOptions{Args: []any{tbl, b, bm}}); err != nil {
				t.Fatalf("insert bucket %s:%d: %v", tbl, b, err)
			}
		}
		tm := v1TableMAC(key, tbl, storedB)
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO integrity_tables(table_name, table_mac) VALUES (?, ?);`,
			&sqlitex.ExecOptions{Args: []any{tbl, tm}}); err != nil {
			t.Fatalf("insert table mac %s: %v", tbl, err)
		}
	}

	// workspace_meta
	metaMACs := make(map[string][]byte)
	insertMeta := func(k string, vt *string, vi *int64, vb []byte) {
		cols := []v1Col{{tag: 0x02, text: k}, {tag: 0x00}, {tag: 0x00}, {tag: 0x00}}
		var ta, ia, blobArg any
		if vt != nil {
			cols[1] = v1Col{tag: 0x02, text: *vt}
			ta = *vt
		}
		if vi != nil {
			cols[2] = v1Col{tag: 0x01, i64: *vi}
			ia = *vi
		}
		if vb != nil {
			cols[3] = v1Col{tag: 0x03, blob: vb}
			blobArg = vb
		}
		m := v1RowMAC(key, "workspace_meta", cols)
		metaMACs[k] = m
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO workspace_meta(key, val_text, val_int, val_blob, row_mac) VALUES (?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{k, ta, ia, blobArg, m}}); err != nil {
			t.Fatalf("insert meta %s: %v", k, err)
		}
	}
	insertMeta("salt", nil, nil, salt)
	insertMeta("prefix", new(prefix), nil, nil)
	insertMeta("replica_id", new("rpl_legacy_v1"), nil, nil)
	insertMeta("hlc_physical_ms", nil, new(int64(1700000000000)), nil)
	insertMeta("hlc_logical_counter", nil, new(int64(0)), nil)
	writeIntegrity("workspace_meta", metaMACs)

	// Two tickets + operations
	ops := []crdt.Operation{
		{
			OpID: "op-v1-a", ReplicaID: "rpl_legacy_v1", HLC: crdt.HLC{PhysicalMS: 1700000000000}, WallTimeMS: 1700000000000,
			Author: "alice", TicketID: prefix + "-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Legacy Ticket One", Priority: crdt.PriorityP1, State: crdt.StateOpen},
		},
		{
			OpID: "op-v1-b", ReplicaID: "rpl_legacy_v1", HLC: crdt.HLC{PhysicalMS: 1700000000001}, WallTimeMS: 1700000000001,
			Author: "bob", TicketID: prefix + "-000002", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Legacy Ticket Two", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
	}
	opMACs := make(map[string][]byte)
	tkMACs := make(map[string][]byte)
	for i, op := range ops {
		blob, err := json.Marshal(op)
		if err != nil {
			t.Fatalf("marshal op: %v", err)
		}
		om := v1RowMAC(key, "operations", []v1Col{{tag: 0x02, text: op.OpID}, {tag: 0x01, i64: int64(i)}, {tag: 0x03, blob: blob}})
		opMACs[op.OpID] = om
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO operations(op_id, seq, op_blob, row_mac) VALUES (?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{op.OpID, i, blob, om}}); err != nil {
			t.Fatalf("insert op: %v", err)
		}

		tm := v1RowMAC(key, "tickets", []v1Col{
			{tag: 0x02, text: op.TicketID},
			{tag: 0x02, text: op.Payload.Title},
			{tag: 0x02, text: ""},
			{tag: 0x02, text: ""},
			{tag: 0x02, text: string(op.Payload.Priority)},
			{tag: 0x02, text: string(op.Payload.State)},
			{tag: 0x02, text: op.Author},
			{tag: 0x00},
			{tag: 0x01, i64: int64(op.WallTimeMS)}, // #nosec G115 -- test timestamp
		})
		tkMACs[op.TicketID] = tm
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO tickets(ticket_id, title, description, acceptance_criteria, priority, state, author, parent, created_at_ms, row_mac) VALUES (?, ?, '', '', ?, ?, ?, NULL, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{op.TicketID, op.Payload.Title, string(op.Payload.Priority), string(op.Payload.State), op.Author, int64(op.WallTimeMS), tm}}); err != nil { // #nosec G115 -- test timestamp
			t.Fatalf("insert ticket: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO tickets_fts(ticket_id, title, description, acceptance_criteria, author) VALUES (?, ?, '', '', ?);`,
			&sqlitex.ExecOptions{Args: []any{op.TicketID, op.Payload.Title, op.Author}}); err != nil {
			t.Fatalf("insert tickets_fts: %v", err)
		}
	}
	writeIntegrity("operations", opMACs)
	writeIntegrity("tickets", tkMACs)
	writeIntegrity("ticket_labels", nil)
	writeIntegrity("ticket_relationships", nil)
	writeIntegrity("ticket_comments", nil)

	claimMACs := make(map[string][]byte)
	for i := range min(claimsCount, len(ops)) {
		tid := ops[i].TicketID
		dig := core.HashClaimToken(tid, "legacy-tok")
		cm := v1RowMAC(key, "local_claims", []v1Col{
			{tag: 0x02, text: tid}, {tag: 0x03, blob: dig[:]}, {tag: 0x02, text: "alice"}, {tag: 0x01, i64: 1700000000010},
		})
		claimMACs[tid] = cm
		if err := sqlitex.ExecuteTransient(conn, `INSERT INTO local_claims(ticket_id, token_digest, claim_author, claimed_at_ms, row_mac) VALUES (?, ?, ?, ?, ?);`,
			&sqlitex.ExecOptions{Args: []any{tid, dig[:], "alice", int64(1700000000010), cm}}); err != nil {
			t.Fatalf("insert claim: %v", err)
		}
	}
	writeIntegrity("local_claims", claimMACs)
	return npDir
}

func TestBlackbox_WorkspaceUpgrade_EndToEndPTYAndNitIsolation(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	t.Run("v1 workspace fails in nit, warns on active claims in PTY, upgrades to v2, and is idempotent", func(t *testing.T) {
		// Given: a real Schema v1 workspace with 2 active claims.
		dir := t.TempDir()
		npPath := seedBlackboxV1Workspace(t, dir, "AUTH", 2)

		// When: nit runs workspace info, workspace doctor, and disallowed workspace upgrade against v1.
		infoCode, infoOut, infoErr := runCLI(t, nitBin, dir, "", "workspace", "info")
		docCode, docOut, docErr := runCLI(t, nitBin, dir, "", "workspace", "doctor")
		nitUpgCode, nitUpgOut, nitUpgErr := runCLI(t, nitBin, dir, "", "workspace", "upgrade")

		// Then: nit enforces workspace_upgrade_required (exit 1, retryable:false), doctor exit 0, and NP-NIT-011.
		if infoCode != 1 || infoOut != "" || !strings.Contains(infoErr, `"reason":"workspace_upgrade_required"`) || !strings.Contains(infoErr, `"retryable":false`) {
			t.Fatalf("expected nit exit 1 workspace_upgrade_required, got code=%d out=%q err=%q", infoCode, infoOut, infoErr)
		}
		if docCode != 0 || docErr != "" || !strings.Contains(docOut, `"healthy":false`) || !strings.Contains(docOut, `"check_id":"workspace_integrity"`) {
			t.Fatalf("expected nit doctor exit 0 unhealthy workspace_integrity, got code=%d out=%q err=%q", docCode, docOut, docErr)
		}
		if nitUpgCode != 2 || nitUpgOut != "" {
			t.Fatalf("expected nit workspace upgrade rejected exit 2, got code=%d out=%q err=%q", nitUpgCode, nitUpgOut, nitUpgErr)
		}
		for name, s := range map[string]string{"info": infoErr, "doctor": docOut, "upgrade": nitUpgErr} {
			low := strings.ToLower(s)
			if strings.Contains(low, "nitpicking") || strings.Contains(low, "workspace upgrade") {
				t.Fatalf("NP-NIT-011 violation in %s: %s", name, s)
			}
		}

		// When: nitpicking workspace upgrade runs without a controlling terminal.
		noTTYCode, noTTYOut, noTTYErr := runCLIWithoutTTY(t, nitpickingBin, dir, "yes\n", "workspace", "upgrade")
		if noTTYCode != 2 || noTTYOut != "" || !strings.Contains(noTTYErr, "controlling terminal") {
			t.Fatalf("expected exit 2 without TTY on v1 workspace, got code=%d out=%q err=%q", noTTYCode, noTTYOut, noTTYErr)
		}

		// When: nitpicking workspace upgrade runs with a real PTY and exact confirmation.
		ptyRes := runCLIWithPTYMode(t, nitpickingBin, dir, "", "exact", "workspace", "upgrade")
		if ptyRes.Code != 0 || ptyRes.Stderr != "" {
			t.Fatalf("expected exit 0 from PTY upgrade, got code=%d out=%q err=%q tty=%q", ptyRes.Code, ptyRes.Stdout, ptyRes.Stderr, ptyRes.TTY)
		}
		if !ptyRes.Prompted || !strings.Contains(ptyRes.TTY, "Confirm workspace upgrade (schema v1 → v2; breaks 2 active claim(s))") {
			t.Fatalf("expected PTY claim-break prompt, got prompted=%v tty=%q", ptyRes.Prompted, ptyRes.TTY)
		}
		if !strings.Contains(ptyRes.Stdout, "Upgraded") || !strings.Contains(ptyRes.Stdout, "Schema: v1 → v2") || !strings.Contains(ptyRes.Stdout, "Local claims: cleared (2 broken)") {
			t.Fatalf("unexpected upgrade receipt stdout: %q", ptyRes.Stdout)
		}

		// Verify upgraded workspace is healthy, claims are cleared, and tickets are preserved.
		docAfterCode, docAfterOut, _ := runCLI(t, nitBin, dir, "", "workspace", "doctor")
		if docAfterCode != 0 || !strings.Contains(docAfterOut, `"healthy":true`) {
			t.Fatalf("expected healthy upgraded workspace, got code=%d out=%q", docAfterCode, docAfterOut)
		}
		claimsCode, claimsOut, _ := runCLI(t, nitBin, dir, "", "claim", "list")
		if claimsCode != 0 || strings.TrimSpace(claimsOut) != "[]" {
			t.Fatalf("expected 0 claims after upgrade, got code=%d out=%q", claimsCode, claimsOut)
		}

		// Acquire a new claim on v2, then re-run nitpicking workspace upgrade WITHOUT TTY.
		acqCode, _, acqErr := runCLI(t, nitBin, dir, "", "claim", "acquire", "AUTH-000001", "--author", "alice")
		if acqCode != 0 {
			t.Fatalf("claim acquire after upgrade failed: code=%d err=%q", acqCode, acqErr)
		}
		resolvedNPPath := npPath
		if realNP, err := filepath.EvalSymlinks(npPath); err == nil {
			resolvedNPPath = realNP
		}
		idemCode, idemOut, idemErr := runCLIWithoutTTY(t, nitpickingBin, dir, "", "workspace", "upgrade")
		if idemCode != 0 || idemErr != "" || !strings.Contains(idemOut, "Already at schema v2: "+resolvedNPPath+" (no upgrade needed)") {
			t.Fatalf("expected idempotent exit 0 without TTY on v2, got code=%d out=%q err=%q", idemCode, idemOut, idemErr)
		}
		claimsAfterIdemCode, claimsAfterIdemOut, _ := runCLI(t, nitBin, dir, "", "claim", "list")
		if claimsAfterIdemCode != 0 || !strings.Contains(claimsAfterIdemOut, "AUTH-000001") {
			t.Fatalf("expected idempotent v2 upgrade to preserve active claim, got code=%d out=%q", claimsAfterIdemCode, claimsAfterIdemOut)
		}
	})

	t.Run("pre-flight fails before prompting on missing and prefix-mismatched workspaces", func(t *testing.T) {
		// Given: an empty dir and a v1 AUTH workspace.
		emptyDir := t.TempDir()
		v1Dir := t.TempDir()
		seedBlackboxV1Workspace(t, v1Dir, "AUTH", 1)

		// When: run nitpicking workspace upgrade inside a PTY with missing dir or explicit workspace + mismatched --prefix.
		missRes := runCLIWithPTYMode(t, nitpickingBin, emptyDir, "", "exact", "workspace", "upgrade")
		prefRes := runCLIWithPTYMode(t, nitpickingBin, v1Dir, "", "exact", "workspace", "upgrade", "--workspace", v1Dir, "--prefix", "OTHER")

		// Then: both fail before prompting (Prompted == false).
		if missRes.Code != 3 || missRes.Prompted {
			t.Fatalf("expected exit 3 without prompting on missing workspace, got %+v", missRes)
		}
		if prefRes.Code != 5 || prefRes.Prompted {
			t.Fatalf("expected exit 5 without prompting on prefix mismatch, got %+v", prefRes)
		}
	})

	t.Run("zero-claim v1 workspace upgrades with shorter prompt, omits zero broken count, and ignores invalid --author", func(t *testing.T) {
		// Given: a Schema v1 workspace with 0 active claims.
		dir := t.TempDir()
		seedBlackboxV1Workspace(t, dir, "AUTH", 0)

		// When: run nitpicking workspace upgrade inside a PTY with an invalid --author value (NP-FLAGS-002 item 2).
		ptyRes := runCLIWithPTYMode(t, nitpickingBin, dir, "", "exact", "workspace", "upgrade", "--author", "bad\x01author")

		// Then: succeeds with shorter prompt and "Local claims: cleared" receipt.
		if ptyRes.Code != 0 || ptyRes.Stderr != "" {
			t.Fatalf("expected exit 0 from 0-claim upgrade, got %+v", ptyRes)
		}
		if !ptyRes.Prompted || !strings.Contains(ptyRes.TTY, "Confirm workspace upgrade (schema v1 → v2)") || strings.Contains(ptyRes.TTY, "breaks ") {
			t.Fatalf("expected shorter prompt without broken-claims warning, got prompted=%v tty=%q", ptyRes.Prompted, ptyRes.TTY)
		}
		if !strings.Contains(ptyRes.Stdout, "Local claims: cleared\n") || strings.Contains(ptyRes.Stdout, "(0 broken)") {
			t.Fatalf("expected 'Local claims: cleared' without (0 broken), got %q", ptyRes.Stdout)
		}
	})

	t.Run("pre-flight fails before prompting on corrupt, tampered v1, and incompatible v3 workspaces", func(t *testing.T) {
		execSQL := func(t *testing.T, dbPath, query string) {
			t.Helper()
			conn, err := zsqlite.OpenConn(dbPath, zsqlite.OpenReadWrite)
			if err != nil {
				t.Fatalf("open db %s: %v", dbPath, err)
			}
			defer func() { _ = conn.Close() }()
			if err := sqlitex.ExecuteTransient(conn, query, nil); err != nil {
				t.Fatalf("exec %q: %v", query, err)
			}
		}

		// Corrupt (user_version = 0).
		corruptDir := t.TempDir()
		corruptNP := seedBlackboxV1Workspace(t, corruptDir, "AUTH", 0)
		execSQL(t, filepath.Join(corruptNP, "replica.npdb"), `PRAGMA user_version = 0;`)
		corruptRes := runCLIWithPTYMode(t, nitpickingBin, corruptDir, "", "exact", "workspace", "upgrade")
		if corruptRes.Code != 1 || corruptRes.Prompted {
			t.Fatalf("expected exit 1 without prompting on user_version=0, got %+v", corruptRes)
		}

		// Tampered v1 ticket row.
		tamperDir := t.TempDir()
		tamperNP := seedBlackboxV1Workspace(t, tamperDir, "AUTH", 0)
		execSQL(t, filepath.Join(tamperNP, "replica.npdb"), `UPDATE tickets SET title = 'tampered' WHERE ticket_id = 'AUTH-000001';`)
		tamperRes := runCLIWithPTYMode(t, nitpickingBin, tamperDir, "", "exact", "workspace", "upgrade")
		if tamperRes.Code != 1 || tamperRes.Prompted {
			t.Fatalf("expected exit 1 without prompting on tampered v1 workspace, got %+v", tamperRes)
		}

		// Future incompatible (user_version = 3).
		v3Dir := t.TempDir()
		v3NP := seedBlackboxV1Workspace(t, v3Dir, "AUTH", 0)
		execSQL(t, filepath.Join(v3NP, "replica.npdb"), `PRAGMA user_version = 3;`)
		v3Res := runCLIWithPTYMode(t, nitpickingBin, v3Dir, "", "exact", "workspace", "upgrade")
		if v3Res.Code != 1 || v3Res.Prompted {
			t.Fatalf("expected exit 1 without prompting on user_version=3, got %+v", v3Res)
		}
	})

	t.Run("PTY challenge mismatch aborts upgrade and leaves v1 workspace and active claims intact", func(t *testing.T) {
		// Given: a Schema v1 workspace with 2 active claims.
		dir := t.TempDir()
		npPath := seedBlackboxV1Workspace(t, dir, "AUTH", 2)

		// When: user enters a mismatched challenge token on the controlling terminal.
		mismatchRes := runCLIWithPTYMode(t, nitpickingBin, dir, "", "mismatch", "workspace", "upgrade")

		// Then: command aborts with exit 2 and leaves the workspace untouched at schema v1 with 2 claims.
		if mismatchRes.Code != 2 || !mismatchRes.Prompted {
			t.Fatalf("expected exit 2 after mismatched prompt, got %+v", mismatchRes)
		}
		conn, err := zsqlite.OpenConn(filepath.Join(npPath, "replica.npdb"), zsqlite.OpenReadOnly)
		if err != nil {
			t.Fatalf("open db after abort: %v", err)
		}
		defer func() { _ = conn.Close() }()
		var ver, claimCount int
		if err := sqlitex.ExecuteTransient(conn, `PRAGMA user_version;`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *zsqlite.Stmt) error {
				ver = stmt.ColumnInt(0)
				return nil
			},
		}); err != nil {
			t.Fatalf("read user_version: %v", err)
		}
		if err := sqlitex.ExecuteTransient(conn, `SELECT COUNT(*) FROM local_claims;`, &sqlitex.ExecOptions{
			ResultFunc: func(stmt *zsqlite.Stmt) error {
				claimCount = stmt.ColumnInt(0)
				return nil
			},
		}); err != nil {
			t.Fatalf("read local_claims count: %v", err)
		}
		if ver != 1 || claimCount != 2 {
			t.Fatalf("expected v1 workspace with 2 claims intact after abort, got ver=%d claims=%d", ver, claimCount)
		}
	})
}
