package nitpicking

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/codecs/bundlev1"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestBundleCreateAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("bundle create writes canonical v1 bundle excluding local claims", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		wsPath := initMemWorkspace(t, app, "/", "APP")
		ws := openMemWorkspace(t, app, wsPath)
		created, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Claimed ticket",
			Claim:  true,
			Author: "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		outDir := t.TempDir()
		outFile := filepath.Join(outDir, "backup.npb")

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: outDir},
			"bundle", "create", "--workspace", "/", "backup.npb")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		raw, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if bytes.Contains(raw, []byte(created.ClaimToken)) {
			t.Errorf("bundle bytes leaked claim_token")
		}
		decoded, err := bundlev1.Decode(raw)
		if err != nil {
			t.Fatalf("bundlev1.Decode: %v", err)
		}
		if decoded.Prefix != "APP" || decoded.Version != 1 || len(decoded.Operations) == 0 {
			t.Errorf("unexpected decoded bundle: %+v", decoded)
		}
	})

	t.Run("bundle create output guards exit 7 on existing file and exit 1 on missing parent or directory", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")
		dir := t.TempDir()
		existing := filepath.Join(dir, "exist.npb")
		if err := os.WriteFile(existing, []byte("keep-me"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		subDir := filepath.Join(dir, "subdir")
		if err := os.MkdirAll(subDir, 0o750); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}

		// When:
		existRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: dir},
			"bundle", "create", "--workspace", "/", existing)
		dirRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: dir},
			"bundle", "create", "--workspace", "/", subDir, "--overwrite")
		missingParentRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: dir},
			"bundle", "create", "--workspace", "/", filepath.Join(dir, "nope", "out.npb"))

		// Then:
		if existRes.Code != ExitAlreadyExists || existRes.Stdout != "" {
			t.Errorf("existing file: code=%d stdout=%q stderr=%q", existRes.Code, existRes.Stdout, existRes.Stderr)
		}
		if got, _ := os.ReadFile(existing); string(got) != "keep-me" {
			t.Errorf("existing file was modified: %q", string(got))
		}
		if dirRes.Code != ExitStorage || dirRes.Stdout != "" {
			t.Errorf("dir output: code=%d stdout=%q stderr=%q", dirRes.Code, dirRes.Stdout, dirRes.Stderr)
		}
		if missingParentRes.Code != ExitStorage || missingParentRes.Stdout != "" {
			t.Errorf("missing parent: code=%d stdout=%q stderr=%q", missingParentRes.Code, missingParentRes.Stdout, missingParentRes.Stderr)
		}
	})

	t.Run("bundle create without output path defaults to <prefix>.npb in current directory", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newBBoltApp(t, nil)
		outDir := t.TempDir()
		wsPath := initMemWorkspace(t, app, outDir, "FOO")
		ws := openMemWorkspace(t, app, wsPath)
		created, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Claimed ticket",
			Claim:  true,
			Author: "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		outFile := filepath.Join(outDir, "FOO.npb")

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: outDir}, "bundle", "create")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		for _, want := range []string{"FOO.npb", "FOO", "1"} {
			if !strings.Contains(res.Stdout, want) {
				t.Errorf("stdout missing %q in:\n%s", want, res.Stdout)
			}
		}
		raw, err := os.ReadFile(outFile) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if bytes.Contains(raw, []byte(created.ClaimToken)) {
			t.Errorf("bundle bytes leaked claim_token")
		}
		decoded, err := bundlev1.Decode(raw)
		if err != nil {
			t.Fatalf("bundlev1.Decode: %v", err)
		}
		if decoded.Prefix != "FOO" || decoded.Version != 1 || len(decoded.Operations) == 0 {
			t.Errorf("unexpected decoded bundle: %+v", decoded)
		}
	})

	t.Run("bundle create without output path from another working directory with --workspace writes <prefix>.npb in CWD", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newBBoltApp(t, nil)
		wsRoot := t.TempDir()
		wsPath := initMemWorkspace(t, app, wsRoot, "FOO")
		ws := openMemWorkspace(t, app, wsPath)
		if _, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Cross-dir ticket",
			Author: "alice",
		}); err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		exportDir := t.TempDir()

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: exportDir},
			"bundle", "create", "--workspace", wsRoot)

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		raw, err := os.ReadFile(filepath.Join(exportDir, "FOO.npb")) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatalf("ReadFile exportDir/FOO.npb: %v", err)
		}
		decoded, err := bundlev1.Decode(raw)
		if err != nil {
			t.Fatalf("bundlev1.Decode: %v", err)
		}
		if decoded.Prefix != "FOO" {
			t.Errorf("unexpected prefix: %q", decoded.Prefix)
		}
		if _, err := os.Stat(filepath.Join(wsRoot, "FOO.npb")); !os.IsNotExist(err) {
			t.Errorf("expected wsRoot/FOO.npb not to exist; stat err=%v", err)
		}
	})

	t.Run("bundle create without output path from another working directory with NP_WORKSPACE writes <prefix>.npb in CWD", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newBBoltApp(t, nil)
		wsRoot := t.TempDir()
		wsPath := initMemWorkspace(t, app, wsRoot, "FOO")
		ws := openMemWorkspace(t, app, wsPath)
		if _, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
			Title:  "Env workspace ticket",
			Author: "alice",
		}); err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		exportDir := t.TempDir()

		// When:
		res := runCLI(t, runOpts{
			App: memAppBridge{app: app},
			CWD: exportDir,
			Env: map[string]string{"NP_WORKSPACE": wsRoot},
		}, "bundle", "create")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if _, err := os.Stat(filepath.Join(exportDir, "FOO.npb")); err != nil {
			t.Errorf("expected exportDir/FOO.npb to exist: %v", err)
		}
		if _, err := os.Stat(filepath.Join(wsRoot, "FOO.npb")); !os.IsNotExist(err) {
			t.Errorf("expected wsRoot/FOO.npb not to exist; stat err=%v", err)
		}
	})

	t.Run("bundle create default output path fails with exit 7 when <prefix>.npb exists without --overwrite", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newBBoltApp(t, nil)
		dir := t.TempDir()
		initMemWorkspace(t, app, dir, "FOO")
		existing := filepath.Join(dir, "FOO.npb")
		if err := os.WriteFile(existing, []byte("keep-me"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: dir}, "bundle", "create")

		// Then:
		if res.Code != ExitAlreadyExists || res.Stdout != "" {
			t.Errorf("existing default file: code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
		got, err := os.ReadFile(existing) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(got) != "keep-me" {
			t.Errorf("existing file was modified: %q", string(got))
		}
	})

	t.Run("bundle create default output path with --overwrite replaces existing <prefix>.npb", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newBBoltApp(t, nil)
		dir := t.TempDir()
		initMemWorkspace(t, app, dir, "FOO")
		existing := filepath.Join(dir, "FOO.npb")
		if err := os.WriteFile(existing, []byte("stale-bytes"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: dir}, "bundle", "create", "--overwrite")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		raw, err := os.ReadFile(existing) // #nosec G304 -- test temp path
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if _, err := bundlev1.Decode(raw); err != nil {
			t.Fatalf("bundlev1.Decode: %v", err)
		}
	})

	t.Run("bundle create default output path fails with exit 1 when <prefix>.npb is a directory", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newBBoltApp(t, nil)
		dir := t.TempDir()
		initMemWorkspace(t, app, dir, "FOO")
		if err := os.MkdirAll(filepath.Join(dir, "FOO.npb"), 0o750); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: dir}, "bundle", "create", "--overwrite")

		// Then:
		if res.Code != ExitStorage || res.Stdout != "" {
			t.Errorf("dir default output: code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
	})

	t.Run("bundle create explicit empty output path fails with validation_error before workspace discovery", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		dir := t.TempDir()

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: dir}, "bundle", "create", "")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
		if !strings.Contains(res.Stderr, "validation_error") {
			t.Errorf("expected validation_error in stderr; got %q", res.Stderr)
		}
	})

	t.Run("bundle create excess positional arguments fails with validation_error", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		dir := t.TempDir()

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: dir}, "bundle", "create", "a.npb", "b.npb")

		// Then:
		if res.Code != ExitValidation || res.Stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", res.Code, res.Stdout, res.Stderr)
		}
		if !strings.Contains(res.Stderr, "validation_error") {
			t.Errorf("expected validation_error in stderr; got %q", res.Stderr)
		}
	})
}

func TestBundleRestoreMergeAndCombine(t *testing.T) {
	t.Parallel()

	t.Run("bundle restore replaces workspace state and clears local claims", func(t *testing.T) {
		t.Parallel()
		// Given:
		srcApp := newMemApp(t, nil)
		srcWSPath := initMemWorkspace(t, srcApp, "/", "APP")
		srcWS := openMemWorkspace(t, srcApp, srcWSPath)
		t1, err := srcWS.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Restored item", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		b, err := srcWS.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle: %v", err)
		}
		encoded, err := bundlev1.Encode(b)
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		bundleFile := filepath.Join(t.TempDir(), "snap.npb")
		if err := os.WriteFile(bundleFile, encoded, 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		dstApp := newMemApp(t, nil)
		dstWSPath := initMemWorkspace(t, dstApp, "/", "APP")
		dstWS := openMemWorkspace(t, dstApp, dstWSPath)
		if _, err := dstWS.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Old claimed", Claim: true, Author: "bob"}); err != nil {
			t.Fatalf("CreateTicket old: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: dstApp}, CWD: "/"},
			"bundle", "restore", bundleFile)

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "cleared") {
			t.Errorf("expected claims cleared message in:\n%s", res.Stdout)
		}
		got, err := dstWS.GetTicket(t.Context(), t1.Ticket.ID)
		if err != nil {
			t.Fatalf("GetTicket restored: %v", err)
		}
		if got.Title != "Restored item" {
			t.Errorf("unexpected restored title: %q", got.Title)
		}
	})

	t.Run("bundle merge dry-run reports conflicts and anomalies without mutating", func(t *testing.T) {
		t.Parallel()
		// Given:
		now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		localApp := newMemApp(t, func() time.Time { return now })
		localWSPath := initMemWorkspace(t, localApp, "/", "APP")
		localWS := openMemWorkspace(t, localApp, localWSPath)
		a, err := localWS.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "A", Claim: true, Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket a: %v", err)
		}
		b, err := localWS.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "B", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket b: %v", err)
		}
		baseBundle, err := localWS.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle base: %v", err)
		}

		// Local edits: A.title = "Local", A.parent = B
		now = now.Add(time.Minute)
		if _, err := localWS.UpdateTicket(t.Context(), a.Ticket.ID, domain.UpdateTicketPatch{
			Title:  domain.SetField("Local"),
			Parent: domain.SetField(b.Ticket.ID),
		}, "alice"); err != nil {
			t.Fatalf("local UpdateTicket: %v", err)
		}

		// Peer workspace restored from base, then B.parent = A and A.title = "Remote"
		peerApp := newMemApp(t, func() time.Time { return now })
		peerWSPath := initMemWorkspace(t, peerApp, "/", "APP")
		peerWS := openMemWorkspace(t, peerApp, peerWSPath)
		if err := peerWS.RestoreBundle(t.Context(), baseBundle); err != nil {
			t.Fatalf("peer RestoreBundle: %v", err)
		}
		now = now.Add(time.Minute)
		if _, err := peerWS.UpdateTicket(t.Context(), a.Ticket.ID, domain.UpdateTicketPatch{Title: domain.SetField("Remote")}, "bob"); err != nil {
			t.Fatalf("peer UpdateTicket a: %v", err)
		}
		if _, err := peerWS.UpdateTicket(t.Context(), b.Ticket.ID, domain.UpdateTicketPatch{Parent: domain.SetField(a.Ticket.ID)}, "bob"); err != nil {
			t.Fatalf("peer UpdateTicket b: %v", err)
		}
		peerBundle, err := peerWS.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("peer CreateBundle: %v", err)
		}
		encoded, err := bundlev1.Encode(peerBundle)
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		peerFile := filepath.Join(t.TempDir(), "peer.npb")
		if err := os.WriteFile(peerFile, encoded, 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: localApp}, CWD: "/"},
			"bundle", "merge", peerFile, "--dry-run")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		for _, want := range []string{
			"[DRY RUN]",
			a.Ticket.ID,
			b.Ticket.ID,
			"concurrent_field_write",
			"parent_cycle",
			"Summary",
			"already in workspace (shared with peer.npb)",
			"in workspace only (not in peer.npb)",
		} {
			if !strings.Contains(res.Stdout, want) {
				t.Errorf("merge dry-run output missing %q in:\n%s", want, res.Stdout)
			}
		}
		if strings.Contains(res.Stdout, a.ClaimToken) {
			t.Errorf("claim_token leaked in merge report")
		}
		afterA, err := localWS.GetTicket(t.Context(), a.Ticket.ID)
		if err != nil {
			t.Fatalf("GetTicket: %v", err)
		}
		if afterA.Title != "Local" {
			t.Errorf("dry-run mutated title to %q", afterA.Title)
		}
	})

	t.Run("bundle merge dry-run against stale backup reports +0 added and exact in workspace only count", func(t *testing.T) {
		t.Parallel()

		// Given:
		app := newMemApp(t, nil)
		ws := openMemWorkspace(t, app, initMemWorkspace(t, app, "/", "APP"))
		if _, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Backed up", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket 1: %v", err)
		}
		staleBundle, err := ws.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle: %v", err)
		}
		encoded, err := bundlev1.Encode(staleBundle)
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		staleFile := filepath.Join(t.TempDir(), "stale-backup.npb")
		if err := os.WriteFile(staleFile, encoded, 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Local only", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket 2: %v", err)
		}

		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"bundle", "merge", staleFile, "--dry-run")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		for _, want := range []string{
			"Summary",
			"+0  added from stale-backup.npb",
			"1  already in workspace (shared with stale-backup.npb)",
			"1  in workspace only (not in stale-backup.npb)",
			"[DRY RUN]",
		} {
			if !strings.Contains(res.Stdout, want) {
				t.Errorf("stale backup dry-run output missing %q in:\n%s", want, res.Stdout)
			}
		}
	})

	t.Run("bundle combine is workspace-free and supports safe self-overwrite", func(t *testing.T) {
		t.Parallel()
		// Given:
		app1 := newMemApp(t, nil)
		ws1 := openMemWorkspace(t, app1, initMemWorkspace(t, app1, "/", "APP"))
		if _, err := ws1.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "One", Author: "alice"}); err != nil {
			t.Fatalf("CreateTicket 1: %v", err)
		}
		b1, err := ws1.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle 1: %v", err)
		}

		app2 := newMemApp(t, nil)
		ws2 := openMemWorkspace(t, app2, initMemWorkspace(t, app2, "/", "APP"))
		if _, err := ws2.CreateTicket(t.Context(), domain.CreateTicketInput{Title: "Two", Author: "bob"}); err != nil {
			t.Fatalf("CreateTicket 2: %v", err)
		}
		b2, err := ws2.CreateBundle(t.Context())
		if err != nil {
			t.Fatalf("CreateBundle 2: %v", err)
		}

		dir := t.TempDir()
		f1 := filepath.Join(dir, "b1.npb")
		f2 := filepath.Join(dir, "b2.npb")
		e1, _ := bundlev1.Encode(b1)
		e2, _ := bundlev1.Encode(b2)
		if err := os.WriteFile(f1, e1, 0o600); err != nil {
			t.Fatalf("WriteFile f1: %v", err)
		}
		if err := os.WriteFile(f2, e2, 0o600); err != nil {
			t.Fatalf("WriteFile f2: %v", err)
		}

		// When: combine ignoring invalid shared flags & overwriting f1 safely
		res := runCLI(t, runOpts{
			App: memAppBridge{app: newMemApp(t, nil)},
			CWD: dir,
			Env: map[string]string{"NP_PREFIX": "bad", "NP_AUTHOR": "bad\x00"},
		}, "bundle", "combine", "--workspace", "", "--input", "b1.npb", "--input", "b2.npb", "--output", "b1.npb", "--overwrite")

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		raw, err := os.ReadFile(f1)
		if err != nil {
			t.Fatalf("ReadFile combined: %v", err)
		}
		decoded, err := bundlev1.Decode(raw)
		if err != nil {
			t.Fatalf("Decode combined: %v", err)
		}
		if len(decoded.Operations) != len(b1.Operations)+len(b2.Operations) {
			t.Errorf("expected %d ops; got %d", len(b1.Operations)+len(b2.Operations), len(decoded.Operations))
		}
		for _, want := range []string{
			"Summary",
			"added from other inputs",
			"already in b1.npb (shared with other inputs)",
			"in b1.npb only (not in other inputs)",
			"[COMBINED]",
		} {
			if !strings.Contains(res.Stdout, want) {
				t.Errorf("bundle combine output missing %q in:\n%s", want, res.Stdout)
			}
		}
	})

	t.Run("bundle decode errors map unsupported_version to exit 1 and invalid_bundle to exit 2", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		initMemWorkspace(t, app, "/", "APP")
		dir := t.TempDir()
		badBytes := filepath.Join(dir, "corrupt.npb")
		if err := os.WriteFile(badBytes, []byte("not-cbor"), 0o600); err != nil {
			t.Fatalf("WriteFile corrupt: %v", err)
		}
		// Header with tag 55799, map{0: "NPB\0", 1: 2} -> unsupported_version.
		v2File := filepath.Join(dir, "v2.npb")
		v2Bytes := []byte{0xD9, 0xD9, 0xF7, 0xA2, 0x00, 0x44, 'N', 'P', 'B', 0x00, 0x01, 0x02}
		if err := os.WriteFile(v2File, v2Bytes, 0o600); err != nil {
			t.Fatalf("WriteFile v2: %v", err)
		}

		// When:
		corruptRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"bundle", "merge", badBytes)
		v2Res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"},
			"bundle", "merge", v2File)

		// Then:
		if corruptRes.Code != ExitValidation || corruptRes.Stdout != "" {
			t.Errorf("corrupt bundle: code=%d stdout=%q stderr=%q", corruptRes.Code, corruptRes.Stdout, corruptRes.Stderr)
		}
		if v2Res.Code != ExitStorage || v2Res.Stdout != "" {
			t.Errorf("v2 bundle: code=%d stdout=%q stderr=%q", v2Res.Code, v2Res.Stdout, v2Res.Stderr)
		}
	})
}
