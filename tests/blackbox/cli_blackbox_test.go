//go:build blackbox && !windows

package blackbox_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// styledClaimToken matches claim_token directly after an ANSI sequence that sets a
// color or text style. A sequence of only zeros resets the style, so it does not match.
var styledClaimToken = regexp.MustCompile(`\x1b\[[0-9;]*[1-9][0-9;]*mclaim_token`)

func TestBlackbox_EndToEndWorkflow_AndBundles(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	dirA := t.TempDir()
	dirB := t.TempDir()

	// 1. workspace init + already_exists (exit 7)
	code, out, errOut := runCLIConfirmed(t, nitpickingBin, dirA, "", "workspace", "init", "APP")
	if code != 0 || !strings.Contains(out, "APP") {
		t.Fatalf("init failed: code=%d out=%q err=%q", code, out, errOut)
	}
	code, _, _ = runCLIConfirmed(t, nitpickingBin, dirA, "", "workspace", "init", "APP")
	if code != 7 {
		t.Fatalf("expected exit 7 on duplicate init, got %d", code)
	}

	// 2. nit claim next on empty queue -> exit 6 (no_ready_ticket)
	code, _, errOut = runCLI(t, nitBin, dirA, "", "claim", "next", "--author", "agent-1")
	if code != 6 {
		t.Fatalf("expected exit 6 on empty queue, got %d (%s)", code, errOut)
	}

	// 3. Create 2 tickets via nit, wire blocked_by, claim next, comment, close
	code, out, errOut = runCLI(t, nitBin, dirA, `{"title":"Schema","priority":"P1"}`, "ticket", "create", "--author", "agent-1")
	if code != 0 {
		t.Fatalf("create 1: code=%d err=%q", code, errOut)
	}
	var c1 map[string]any
	if err := json.Unmarshal([]byte(out), &c1); err != nil {
		t.Fatalf("unmarshal c1: %v", err)
	}
	id1, ok := c1["ticket_id"].(string)
	if !ok {
		t.Fatalf("missing ticket_id in %v", c1)
	}

	code, out, errOut = runCLI(t, nitBin, dirA, `{"title":"Endpoint","priority":"P2"}`, "ticket", "create", "--author", "agent-1")
	if code != 0 {
		t.Fatalf("create 2: code=%d err=%q", code, errOut)
	}
	var c2 map[string]any
	if err := json.Unmarshal([]byte(out), &c2); err != nil {
		t.Fatalf("unmarshal c2: %v", err)
	}
	id2, ok := c2["ticket_id"].(string)
	if !ok {
		t.Fatalf("missing ticket_id in %v", c2)
	}

	code, _, errOut = runCLI(t, nitBin, dirA, "", "rel", "add", "--source", id2, "--type", "blocked_by", "--target", id1, "--author", "agent-1")
	if code != 0 {
		t.Fatalf("rel add: code=%d err=%q", code, errOut)
	}

	// Claim next must pick id1 (only ready ticket)
	code, out, errOut = runCLI(t, nitBin, dirA, "", "claim", "next", "--author", "agent-1")
	if code != 0 {
		t.Fatalf("claim next: code=%d err=%q", code, errOut)
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(out), &rec); err != nil {
		t.Fatalf("unmarshal claim: %v", err)
	}
	if rec["ticket_id"] != id1 {
		t.Fatalf("expected claim next to pick %s, got %v", id1, rec["ticket_id"])
	}
	tok, ok := rec["claim_token"].(string)
	if !ok {
		t.Fatalf("missing claim_token in %v", rec)
	}

	// Close id1 with claim token
	code, _, errOut = runCLI(t, nitBin, dirA, `{"closing_reason":"Schema merged"}`, "state", "close", id1, "--author", "agent-1", "--claim-token", tok)
	if code != 0 {
		t.Fatalf("state close: code=%d err=%q", code, errOut)
	}

	// Ready queue now has id2
	code, out, errOut = runCLI(t, nitBin, dirA, "", "ready")
	if code != 0 || !strings.Contains(out, id2) {
		t.Fatalf("ready: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. Bundle create in dirA, init + restore in dirB, compare == equal
	bundlePath := filepath.Join(dirA, "export.npb")
	code, _, errOut = runCLI(t, nitpickingBin, dirA, "", "bundle", "create", bundlePath)
	if code != 0 {
		t.Fatalf("bundle create: code=%d err=%q", code, errOut)
	}
	code, _, errOut = runCLIConfirmed(t, nitpickingBin, dirB, "", "workspace", "init", "APP")
	if code != 0 {
		t.Fatalf("init dirB: code=%d err=%q", code, errOut)
	}
	code, _, errOut = runCLIConfirmed(t, nitpickingBin, dirB, "", "bundle", "restore", bundlePath)
	if code != 0 {
		t.Fatalf("bundle restore: code=%d err=%q", code, errOut)
	}
	code, out, errOut = runCLI(t, nitpickingBin, dirB, "", "bundle", "compare", bundlePath)
	if code != 0 || !strings.Contains(out, "equal") {
		t.Fatalf("bundle compare: code=%d out=%q err=%q", code, out, errOut)
	}

	// 5. Doctor reports healthy
	code, out, errOut = runCLI(t, nitBin, dirB, "", "workspace", "doctor")
	if code != 0 {
		t.Fatalf("doctor: code=%d err=%q", code, errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal doctor: %v", err)
	}
	if doc["healthy"] != true {
		t.Fatalf("expected healthy=true, got %v", doc)
	}
}

func TestBlackbox_ConcurrentClaimAcquire_OnlyOneWinner(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	dir := t.TempDir()

	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init: %d %s", code, errOut)
	}
	code, out, errOut := runCLI(t, nitBin, dir, `{"title":"Contended"}`, "ticket", "create", "--author", "seed")
	if code != 0 {
		t.Fatalf("create: %d %s", code, errOut)
	}
	var c map[string]any
	_ = json.Unmarshal([]byte(out), &c)
	tid, ok := c["ticket_id"].(string)
	if !ok {
		t.Fatalf("missing ticket_id in %v", c)
	}

	const workers = 6
	codes := make([]int, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			cmd := exec.CommandContext(t.Context(), nitBin, "claim", "acquire", tid, "--author", "worker") // #nosec G204
			cmd.Dir = dir
			err := cmd.Run()
			if err != nil {
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					codes[i] = ee.ExitCode()
					return
				}
				codes[i] = -1
			}
		})
	}
	wg.Wait()

	winners := 0
	conflicts := 0
	for _, c := range codes {
		if c == 0 {
			winners++
		} else if c == 4 {
			conflicts++
		}
	}
	if winners != 1 || conflicts != workers-1 {
		t.Fatalf("expected 1 winner and %d claim_conflict(4), got codes=%v", workers-1, codes)
	}
}

func TestBlackbox_OrientationHelpGroupAndUnknownFlag(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	dir := t.TempDir()

	// Bare nit & nitpicking
	if code, out, errOut := runCLI(t, nitBin, dir, ""); code != 0 || errOut != "" || !strings.Contains(out, "no_ready_ticket") || strings.Contains(strings.ToLower(out), "nitpicking") {
		t.Fatalf("bare nit: code=%d err=%q out=%q", code, errOut, out)
	}
	if code, out, errOut := runCLI(t, nitBin, dir, "", "--help"); code != 0 || errOut != "" || strings.Contains(strings.ToLower(out), "nitpicking") {
		t.Fatalf("nit --help: code=%d err=%q out=%q", code, errOut, out)
	}
	if code, out, errOut := runCLI(t, nitpickingBin, dir, ""); code != 0 || errOut != "" || !strings.Contains(out, "nitpicking") {
		t.Fatalf("bare nitpicking: code=%d err=%q out=%q", code, errOut, out)
	}

	// --help and bare group help
	if code, out, errOut := runCLI(t, nitpickingBin, dir, "", "--help"); code != 0 || errOut != "" || !strings.Contains(out, "COMMON COMMANDS") {
		t.Fatalf("nitpicking --help: code=%d err=%q", code, errOut)
	}
	if code, out, errOut := runCLI(t, nitBin, dir, "", "ticket"); code != 0 || errOut != "" || !strings.Contains(out, "create") {
		t.Fatalf("nit ticket group help: code=%d err=%q out=%q", code, errOut, out)
	}
	if code, out, errOut := runCLI(t, nitpickingBin, dir, "", "rel"); code != 0 || errOut != "" || !strings.Contains(out, "summary") {
		t.Fatalf("nitpicking rel group help: code=%d err=%q out=%q", code, errOut, out)
	}

	// Unknown flag -> exit 2, empty stdout, structured JSON stderr
	code, out, errOut := runCLI(t, nitBin, dir, "", "version", "--nonexistent-flag")
	if code != 2 || out != "" {
		t.Fatalf("unknown flag: code=%d out=%q", code, out)
	}
	var errEnv map[string]any
	if err := json.Unmarshal([]byte(errOut), &errEnv); err != nil || errEnv["category"] != "validation_error" {
		t.Fatalf("expected validation_error JSON, got %q (%v)", errOut, err)
	}
}

func TestBlackbox_BundleMergeConflictAndSearchIndexFix(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	dirA := t.TempDir()
	dirB := t.TempDir()

	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dirA, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init A: %d %s", code, errOut)
	}
	code, out, errOut := runCLI(t, nitBin, dirA, `{"title":"Base"}`, "ticket", "create", "--author", "alice")
	if code != 0 {
		t.Fatalf("create: %d %s", code, errOut)
	}
	var created map[string]any
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	tid, ok := created["ticket_id"].(string)
	if !ok {
		t.Fatalf("missing ticket_id in %v", created)
	}

	baseBundle := filepath.Join(dirA, "base.npb")
	if code, _, errOut := runCLI(t, nitpickingBin, dirA, "", "bundle", "create", baseBundle); code != 0 {
		t.Fatalf("bundle create base: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dirB, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init B: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dirB, "", "bundle", "restore", baseBundle); code != 0 {
		t.Fatalf("restore B: %d %s", code, errOut)
	}

	// Concurrent edits on both A and B
	if code, _, errOut := runCLI(t, nitpickingBin, dirA, "", "ticket", "update", tid, "--title", "Title from A", "--author", "alice"); code != 0 {
		t.Fatalf("update A: %d %s", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitpickingBin, dirB, "", "ticket", "update", tid, "--title", "Title from B", "--author", "bob"); code != 0 {
		t.Fatalf("update B: %d %s", code, errOut)
	}

	bundleB := filepath.Join(dirB, "b.npb")
	if code, _, errOut := runCLI(t, nitpickingBin, dirB, "", "bundle", "create", bundleB); code != 0 {
		t.Fatalf("bundle create B: %d %s", code, errOut)
	}

	// Merge dry-run and commit on A
	code, out, errOut = runCLIWithoutTTY(t, nitpickingBin, dirA, "", "bundle", "merge", bundleB, "--dry-run")
	if code != 0 || !strings.Contains(out, "concurrent_field_write") || !strings.Contains(out, "[DRY RUN]") {
		t.Fatalf("merge dry-run: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLIConfirmed(t, nitpickingBin, dirA, "", "bundle", "merge", bundleB)
	if code != 0 || !strings.Contains(out, "[MERGED]") {
		t.Fatalf("merge commit: code=%d out=%q err=%q", code, out, errOut)
	}

	// nitpicking workspace fix search_index
	code, out, errOut = runCLIConfirmed(t, nitpickingBin, dirA, "", "workspace", "fix", "search_index", "--author", "alice")
	if code != 0 || !strings.Contains(out, "Rebuilt FTS5") {
		t.Fatalf("fix search_index: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestBlackbox_BrokenStdoutPipePostCommit(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	dir := t.TempDir()

	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init: %d %s", code, errOut)
	}

	// Close read end of stdout pipe before running nit ticket create --claim
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	_ = r.Close()
	defer func() { _ = w.Close() }()

	cmd := exec.CommandContext(t.Context(), nitBin, "ticket", "create", "--author", "agent-1", "--claim") // #nosec G204
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(`{"title":"Broken pipe ticket"}`)
	cmd.Stdout = w
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	var ee *exec.ExitError
	if !errors.As(runErr, &ee) || ee.ExitCode() != 1 {
		t.Fatalf("expected exit 1 on broken stdout pipe, got err=%v stderr=%q", runErr, errBuf.String())
	}

	var errEnv map[string]any
	if err := json.Unmarshal(errBuf.Bytes(), &errEnv); err != nil {
		t.Fatalf("unmarshal stderr: %v (%q)", err, errBuf.String())
	}
	if errEnv["category"] != "storage_error" {
		t.Fatalf("expected storage_error, got %v", errEnv)
	}
	ctxMap, ok := errEnv["context"].(map[string]any)
	if !ok || ctxMap["ticket_id"] == "" || ctxMap["claim_token"] != nil {
		t.Fatalf("expected context.ticket_id without claim_token, got %v", errEnv["context"])
	}
}

func assertBlackboxNitError(t *testing.T, code int, stdout, stderr string, wantCode int, wantCat string) {
	t.Helper()
	if code != wantCode || stdout != "" {
		t.Fatalf("expected exit %d and empty stdout, got code=%d stdout=%q stderr=%q", wantCode, code, stdout, stderr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stderr), &env); err != nil {
		t.Fatalf("stderr not valid JSON (%v): %q", err, stderr)
	}
	if env["category"] != wantCat {
		t.Fatalf("expected category %q, got %v", wantCat, env["category"])
	}
	ec, ok := env["exit_code"].(float64)
	if !ok || int(ec) != wantCode {
		t.Fatalf("expected exit_code %d, got %v", wantCode, env["exit_code"])
	}
	lower := strings.ToLower(stderr)
	for _, forbidden := range []string{"nitpicking", "--clear-parent", "close-completed", "claim break", "ticket delete", "workspace init", "workspace reset"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("NP-NIT-011 violation in nit stderr (%q): %s", forbidden, stderr)
		}
	}
}

func TestBlackbox_ExitCodes_AllSpecifiedCodes(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	dir := t.TempDir()

	// Exit 0 & Exit 7 (already_exists) on nitpicking workspace init
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init: code=%d err=%q", code, errOut)
	}
	if code, out, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 7 || out != "" || errOut == "" {
		t.Fatalf("expected exit 7, got code=%d out=%q err=%q", code, out, errOut)
	}

	// Exit 6 (no_ready_ticket)
	code, out, errOut := runCLI(t, nitBin, dir, "", "claim", "next", "--author", "agent-1")
	assertBlackboxNitError(t, code, out, errOut, 6, "no_ready_ticket")
	code, out, errOut = runCLI(t, nitpickingBin, dir, "", "claim", "next", "--author", "alice")
	if code != 6 || out != "" || errOut == "" {
		t.Fatalf("nitpicking exit 6: code=%d out=%q err=%q", code, out, errOut)
	}

	// Exit 5 (prefix_mismatch)
	code, out, errOut = runCLI(t, nitBin, dir, "", "ready", "--workspace", dir, "--prefix", "OTHER")
	assertBlackboxNitError(t, code, out, errOut, 5, "prefix_mismatch")
	code, out, errOut = runCLI(t, nitpickingBin, dir, "", "ready", "--workspace", dir, "--prefix", "OTHER")
	if code != 5 || out != "" || !strings.Contains(errOut, "OTHER") {
		t.Fatalf("nitpicking exit 5: code=%d out=%q err=%q", code, out, errOut)
	}

	// Exit 3 (not_found)
	code, out, errOut = runCLI(t, nitBin, dir, "", "ticket", "show", "APP-000000")
	assertBlackboxNitError(t, code, out, errOut, 3, "not_found")
	code, out, errOut = runCLI(t, nitpickingBin, dir, "", "ticket", "show", "APP-000000")
	if code != 3 || out != "" || errOut == "" {
		t.Fatalf("nitpicking exit 3: code=%d out=%q err=%q", code, out, errOut)
	}

	// Exit 2 (validation_error)
	code, out, errOut = runCLI(t, nitBin, dir, "   ", "ticket", "create", "--author", "agent-1")
	assertBlackboxNitError(t, code, out, errOut, 2, "validation_error")
	code, out, errOut = runCLIWithoutTTY(t, nitpickingBin, dir, "", "ticket", "delete", "APP-000000", "--children", "bogus", "--author", "alice")
	if code != 2 || out != "" || errOut == "" {
		t.Fatalf("nitpicking exit 2: code=%d out=%q err=%q", code, out, errOut)
	}

	// Exit 4 (claim_conflict)
	code, out, errOut = runCLI(t, nitBin, dir, `{"title":"Contend"}`, "ticket", "create", "--author", "agent-1", "--claim")
	if code != 0 {
		t.Fatalf("create: code=%d err=%q", code, errOut)
	}
	var created map[string]any
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("unmarshal create: %v", err)
	}
	tid, ok := created["ticket_id"].(string)
	if !ok {
		t.Fatalf("missing ticket_id in %v", created)
	}
	code, out, errOut = runCLI(t, nitBin, dir, "", "claim", "acquire", tid, "--author", "agent-2")
	assertBlackboxNitError(t, code, out, errOut, 4, "claim_conflict")
	code, out, errOut = runCLI(t, nitpickingBin, dir, "", "claim", "acquire", tid, "--author", "bob")
	if code != 4 || out != "" || errOut == "" {
		t.Fatalf("nitpicking exit 4: code=%d out=%q err=%q", code, out, errOut)
	}

	// Exit 1 (storage_error) via corrupted replica.npdb
	corruptDir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, corruptDir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init corruptDir: %d %s", code, errOut)
	}
	if err := os.WriteFile(filepath.Join(corruptDir, ".np", "replica.npdb"), []byte("not-sqlite"), 0o600); err != nil {
		t.Fatalf("corrupt db: %v", err)
	}
	code, out, errOut = runCLI(t, nitBin, corruptDir, "", "ready")
	assertBlackboxNitError(t, code, out, errOut, 1, "storage_error")
	code, out, errOut = runCLI(t, nitpickingBin, corruptDir, "", "ready")
	if code != 1 || out != "" || errOut == "" {
		t.Fatalf("nitpicking exit 1: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestBlackbox_Nit_StdinAndCommandWiring(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	dir := t.TempDir()

	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init: %d %s", code, errOut)
	}

	// Create parent + child via nit
	code, out, errOut := runCLI(t, nitBin, dir, `{"title":"Parent","description":"Keep me","acceptance_criteria":"Clear me"}`, "ticket", "create", "--author", "agent-1")
	if code != 0 {
		t.Fatalf("create parent: %d %s", code, errOut)
	}
	var pMap map[string]any
	if err := json.Unmarshal([]byte(out), &pMap); err != nil {
		t.Fatalf("unmarshal parent: %v", err)
	}
	parentID, ok := pMap["ticket_id"].(string)
	if !ok || parentID == "" {
		t.Fatalf("missing parent ticket_id in %v", pMap)
	}

	code, out, errOut = runCLI(t, nitBin, dir, `{"title":"Child","parent":"`+parentID+`"}`, "ticket", "create", "--author", "agent-1")
	if code != 0 {
		t.Fatalf("create child: %d %s", code, errOut)
	}
	var cMap map[string]any
	if err := json.Unmarshal([]byte(out), &cMap); err != nil {
		t.Fatalf("unmarshal child: %v", err)
	}
	childID, ok := cMap["ticket_id"].(string)
	if !ok || childID == "" {
		t.Fatalf("missing child ticket_id in %v", cMap)
	}

	// ticket update: absent description keeps "Keep me", null acceptance_criteria clears it, null parent detaches
	if code, _, errOut := runCLI(t, nitBin, dir, `{"acceptance_criteria":null}`, "ticket", "update", parentID, "--author", "agent-1"); code != 0 {
		t.Fatalf("update parent: %d %s", code, errOut)
	}
	code, out, errOut = runCLI(t, nitBin, dir, "", "ticket", "show", parentID)
	if code != 0 {
		t.Fatalf("show parent: %d %s", code, errOut)
	}
	var shown map[string]any
	if err := json.Unmarshal([]byte(out), &shown); err != nil {
		t.Fatalf("unmarshal show: %v", err)
	}
	if shown["description"] != "Keep me" || shown["acceptance_criteria"] != "" {
		t.Fatalf("unexpected description/AC after partial update: %v", shown)
	}

	// ticket update rejects unknown key and null title
	code, out, errOut = runCLI(t, nitBin, dir, `{"unknown":1}`, "ticket", "update", parentID, "--author", "agent-1")
	assertBlackboxNitError(t, code, out, errOut, 2, "validation_error")
	code, out, errOut = runCLI(t, nitBin, dir, `{"title":null}`, "ticket", "update", parentID, "--author", "agent-1")
	assertBlackboxNitError(t, code, out, errOut, 2, "validation_error")

	// comment add, show, search + ticket history & progress
	code, out, errOut = runCLI(t, nitBin, dir, `{"body":"Investigating"}`, "comment", "add", "--ticket", childID, "--author", "agent-1")
	if code != 0 {
		t.Fatalf("comment add: %d %s", code, errOut)
	}
	var cmMap map[string]any
	if err := json.Unmarshal([]byte(out), &cmMap); err != nil {
		t.Fatalf("unmarshal comment: %v", err)
	}
	commentID, ok := cmMap["comment_id"].(string)
	if !ok || commentID == "" {
		t.Fatalf("missing comment_id in %v", cmMap)
	}

	if code, out, errOut := runCLI(t, nitBin, dir, "", "comment", "show", commentID); code != 0 || !strings.Contains(out, "Investigating") {
		t.Fatalf("comment show: %d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLI(t, nitBin, dir, "", "comment", "search", "Investigating", "--ticket", childID); code != 0 || !strings.Contains(out, commentID) {
		t.Fatalf("comment search: %d out=%q err=%q", code, out, errOut)
	}
	if code, _, errOut := runCLI(t, nitBin, dir, "", "ticket", "history", childID); code != 0 {
		t.Fatalf("ticket history: %d %s", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitBin, dir, "", "ticket", "progress", parentID); code != 0 {
		t.Fatalf("ticket progress: %d %s", code, errOut)
	}

	// labels & relationships & queries & state defer/undefer & claims & workspace/author/version
	for _, argv := range [][]string{
		{"label", "set", "area:cli", "--ticket", parentID, "--author", "agent-1"},
		{"label", "propagate", "area", "--ticket", parentID, "--author", "agent-1"},
		{"label", "list"},
		{"label", "remove", "area", "--ticket", childID, "--author", "agent-1"},
		{"rel", "add", "--source", parentID, "--type", "related_to", "--target", childID, "--author", "agent-1"},
		{"rel", "summary"},
		{"rel", "graph"},
		{"rel", "tree", "--ticket", childID, "--expand", "siblings"},
		{"rel", "remove", "--source", parentID, "--type", "related_to", "--target", childID, "--author", "agent-1"},
		{"query", "list", "--root"},
		{"query", "blocked"},
		{"query", "closable"},
		{"query", "search", "Parent"},
		{"query", "tally"},
		{"state", "defer", childID, "--author", "agent-1"},
		{"state", "undefer", childID, "--author", "agent-1"},
		{"workspace", "info"},
		{"workspace", "fix", "dangling_parent", "--dry-run", "--author", "agent-1"},
		{"author", "--seed", "bb"},
		{"version"},
	} {
		if code, _, errOut := runCLI(t, nitBin, dir, "", argv...); code != 0 {
			t.Fatalf("nit %v failed: code=%d err=%q", argv, code, errOut)
		}
	}

	// claim acquire -> list -> release
	code, out, errOut = runCLI(t, nitBin, dir, "", "claim", "acquire", childID, "--author", "agent-1")
	if code != 0 {
		t.Fatalf("claim acquire: %d %s", code, errOut)
	}
	var clMap map[string]any
	if err := json.Unmarshal([]byte(out), &clMap); err != nil {
		t.Fatalf("unmarshal claim: %v", err)
	}
	tok, ok := clMap["claim_token"].(string)
	if !ok || tok == "" {
		t.Fatalf("missing claim_token in %v", clMap)
	}
	if code, out, errOut := runCLI(t, nitBin, dir, "", "claim", "list"); code != 0 || !strings.Contains(out, childID) {
		t.Fatalf("claim list: %d out=%q err=%q", code, out, errOut)
	}
	if code, _, errOut := runCLI(t, nitBin, dir, "", "claim", "release", childID, "--claim-token", tok); code != 0 {
		t.Fatalf("claim release: %d %s", code, errOut)
	}
}

func TestBlackbox_Nitpicking_AdminCommandWiring(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	dir := t.TempDir()

	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init: %d %s", code, errOut)
	}

	// Create parent + child, close child, dry-run and commit state close-completed
	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "ticket", "create", "--title", "Parent", "--author", "alice"); code != 0 {
		t.Fatalf("create parent: %d %s", code, errOut)
	}
	// Resolve parent ID via nitpicking query list
	code, listOut, errOut := runCLI(t, nitpickingBin, dir, "", "query", "list", "--root")
	if code != 0 {
		t.Fatalf("query list: %d %s", code, errOut)
	}
	parentID := strings.SplitN(strings.TrimSpace(listOut), "\t", 2)[0]

	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "ticket", "create", "--title", "Child", "--parent", parentID, "--claim", "--author", "alice"); code != 0 {
		t.Fatalf("create child: %d %s", code, errOut)
	}
	code, childListOut, errOut := runCLI(t, nitpickingBin, dir, "", "query", "list", "--parent", parentID)
	if code != 0 {
		t.Fatalf("query child: %d %s", code, errOut)
	}
	childID := strings.SplitN(strings.TrimSpace(childListOut), "\t", 2)[0]

	// claim break on child, then close child, then close-completed
	if code, out, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "claim", "break", childID); code != 0 || !strings.Contains(out, childID) {
		t.Fatalf("claim break: %d out=%q err=%q", code, out, errOut)
	}
	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "state", "close", childID, "--reason", "done", "--author", "alice"); code != 0 {
		t.Fatalf("close child: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIWithoutTTY(t, nitpickingBin, dir, "", "state", "close-completed", "--reason", "children done", "--dry-run", "--author", "alice"); code != 0 {
		t.Fatalf("close-completed dry-run: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "state", "close-completed", "--reason", "children done", "--author", "alice"); code != 0 {
		t.Fatalf("close-completed: %d %s", code, errOut)
	}

	// ticket delete --children detach
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "ticket", "delete", parentID, "--children", "detach", "--author", "alice"); code != 0 {
		t.Fatalf("ticket delete detach: %d %s", code, errOut)
	}

	// Second parent + child -> ticket delete --children delete
	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "ticket", "create", "--title", "Parent2", "--author", "alice"); code != 0 {
		t.Fatalf("create parent2: %d %s", code, errOut)
	}
	code, listOut2, errOut := runCLI(t, nitpickingBin, dir, "", "query", "search", "Parent2")
	if code != 0 {
		t.Fatalf("search parent2: %d %s", code, errOut)
	}
	parent2ID := strings.SplitN(strings.TrimSpace(listOut2), "\t", 2)[0]
	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "ticket", "create", "--title", "Child2", "--parent", parent2ID, "--author", "alice"); code != 0 {
		t.Fatalf("create child2: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "ticket", "delete", parent2ID, "--children", "delete", "--author", "alice"); code != 0 {
		t.Fatalf("ticket delete --children delete: %d %s", code, errOut)
	}

	// bundle create -> bundle combine -> bundle compare --to-bundle -> workspace reset
	b1 := filepath.Join(dir, "b1.npb")
	b2 := filepath.Join(dir, "b2.npb")
	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "bundle", "create", b1); code != 0 {
		t.Fatalf("bundle create: %d %s", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "bundle", "combine", "--input", b1, "--output", b2); code != 0 {
		t.Fatalf("bundle combine: %d %s", code, errOut)
	}
	if code, out, errOut := runCLI(t, nitpickingBin, dir, "", "bundle", "compare", b1, "--to-bundle", b2); code != 0 || !strings.Contains(out, "equal") {
		t.Fatalf("bundle compare --to-bundle: %d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "reset"); code != 0 || !strings.Contains(out, "Reset") {
		t.Fatalf("workspace reset: %d out=%q err=%q", code, out, errOut)
	}
}

func TestBlackbox_Nit_NP_NIT_011_EmptyParentAndCorruptDoctor(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	t.Run("ticket update empty parent", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
			t.Fatalf("precondition failed: init: code=%d err=%q", code, errOut)
		}
		code, out, errOut := runCLI(t, nitBin, dir, `{"title":"Target"}`, "ticket", "create", "--author", "agent-1")
		if code != 0 || errOut != "" {
			t.Fatalf("precondition failed: create: code=%d out=%q err=%q", code, out, errOut)
		}
		var created struct {
			TicketID string `json:"ticket_id"`
		}
		if err := json.Unmarshal([]byte(out), &created); err != nil {
			t.Fatalf("precondition failed: unmarshal created ticket: %v (%q)", err, out)
		}

		// When
		code, out, errOut = runCLI(t, nitBin, dir, `{"parent":""}`, "ticket", "update", created.TicketID, "--author", "agent-1")

		// Then
		assertBlackboxNitError(t, code, out, errOut, 2, "validation_error")
	})

	t.Run("workspace doctor when opening fails", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
			t.Fatalf("precondition failed: init: code=%d err=%q", code, errOut)
		}
		dbPath := filepath.Join(dir, ".np", "replica.npdb")
		if err := os.WriteFile(dbPath, []byte("not a sqlite database"), 0o600); err != nil {
			t.Fatalf("precondition failed: corrupt db: %v", err)
		}

		// When
		code, out, errOut := runCLI(t, nitBin, dir, "", "workspace", "doctor")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("expected exit 0 and empty stderr, got code=%d out=%q err=%q", code, out, errOut)
		}
		var rep struct {
			Healthy  bool `json:"healthy"`
			Findings []struct {
				CheckID     string `json:"check_id"`
				Remediation string `json:"remediation"`
			} `json:"findings"`
		}
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("unmarshal doctor output: %v (%q)", err, out)
		}
		if rep.Healthy {
			t.Fatalf("expected unhealthy doctor report, got %s", out)
		}
		foundIntegrity := false
		forbidden := []string{"nitpicking", "bundle", "restore", "re-initialize", "initialize", "workspace init", "workspace reset"}
		for _, f := range rep.Findings {
			if f.CheckID != "workspace_integrity" {
				continue
			}
			foundIntegrity = true
			lower := strings.ToLower(f.Remediation)
			for _, tok := range forbidden {
				if strings.Contains(lower, tok) {
					t.Fatalf("NP-NIT-011 violation in workspace_integrity remediation (%q): %q", tok, f.Remediation)
				}
			}
		}
		if !foundIntegrity {
			t.Fatalf("expected workspace_integrity finding in %s", out)
		}
	})
}

func runCLIWithEnv(t *testing.T, bin, cwd, stdin string, extraEnv []string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...) // #nosec G204 -- test invokes built dist binaries
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), extraEnv...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			t.Fatalf("exec %s %v: %v", bin, args, err)
		}
	}
	return code, outBuf.String(), errBuf.String()
}

func TestBlackbox_NitpickingMarkdownRendering_PipedColorAndNoColor(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	// Given: a workspace with a ticket containing rich GFM Markdown (headings, inline code, lists, table)
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init: code=%d err=%q", code, errOut)
	}
	desc := strings.Join([]string{
		"## Overview",
		"",
		"Use `claim_token` carefully with **bold** rules.",
		"",
		"- First bullet",
		"- Second bullet",
		"",
		"| Criterion | Met? | Notes |",
		"| --- | --- | --- |",
		"| Wrap tables | Yes | Keeps compact columns narrow while wrapping long narrative notes cleanly across lines |",
	}, "\n")
	payload, err := json.Marshal(map[string]any{
		"title":       "Markdown rendering test",
		"priority":    "P2",
		"description": desc,
	})
	if err != nil {
		t.Fatalf("precondition failed: marshal payload: %v", err)
	}
	code, out, errOut := runCLI(t, nitBin, dir, string(payload), "ticket", "create", "--author", "agent-1")
	if code != 0 {
		t.Fatalf("precondition failed: create ticket: code=%d err=%q", code, errOut)
	}
	var created struct {
		TicketID string `json:"ticket_id"`
	}
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("precondition failed: unmarshal ticket: %v", err)
	}

	t.Run("piped output keeps verbatim unwrapped Markdown without ANSI", func(t *testing.T) {
		// When
		code, out, errOut := runCLIWithEnv(t, nitpickingBin, dir, "", []string{"CLICOLOR_FORCE=0"}, "ticket", "show", created.TicketID)

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("ticket show piped failed: code=%d err=%q", code, errOut)
		}
		if strings.Contains(out, "\x1b[") {
			t.Fatalf("expected no ANSI codes in piped output, got:\n%q", out)
		}
		if !strings.Contains(out, "| Wrap tables | Yes | Keeps compact columns narrow while wrapping long narrative notes cleanly across lines |") {
			t.Fatalf("expected verbatim unwrapped Markdown table when piped, got:\n%s", out)
		}
	})

	t.Run("CLICOLOR_FORCE with xterm-256color renders Codex-style Markdown with styling", func(t *testing.T) {
		// When
		code, out, errOut := runCLIWithEnv(t, nitpickingBin, dir, "", []string{"CLICOLOR_FORCE=1", "TERM=xterm-256color", "NO_COLOR="}, "ticket", "show", created.TicketID)

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("ticket show color failed: code=%d err=%q", code, errOut)
		}
		if !styledClaimToken.MatchString(out) || strings.Contains(out, "`claim_token`") {
			t.Fatalf("expected styled inline code with backticks stripped, got:\n%q", out)
		}
		if !strings.Contains(out, "• ") || !strings.Contains(out, "First bullet") || !strings.Contains(out, "━") {
			t.Fatalf("expected bullet list and heavy table header rule, got:\n%s", out)
		}
	})

	t.Run("NO_COLOR=1 overrides CLICOLOR_FORCE and keeps piped verbatim output", func(t *testing.T) {
		// When
		code, out, errOut := runCLIWithEnv(t, nitpickingBin, dir, "", []string{"CLICOLOR_FORCE=1", "NO_COLOR=1"}, "ticket", "show", created.TicketID)

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("ticket show NO_COLOR failed: code=%d err=%q", code, errOut)
		}
		if strings.Contains(out, "\x1b[") {
			t.Fatalf("expected no ANSI codes under NO_COLOR=1, got:\n%q", out)
		}
		if !strings.Contains(out, "`claim_token`") {
			t.Fatalf("expected literal backticks retained under NO_COLOR=1, got:\n%s", out)
		}
	})
}

func TestBlackbox_StateCloseCompleted_OptionalAndBlankReason(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	createTicket := func(t *testing.T, dir, title, parent string) string {
		t.Helper()
		payload := map[string]any{"title": title}
		if parent != "" {
			payload["parent"] = parent
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("precondition failed: marshal ticket: %v", err)
		}
		code, out, errOut := runCLI(t, nitBin, dir, string(raw), "ticket", "create", "--author", "alice")
		if code != 0 {
			t.Fatalf("precondition failed: create ticket %q: code=%d err=%q", title, code, errOut)
		}
		var created struct {
			TicketID string `json:"ticket_id"`
		}
		if err := json.Unmarshal([]byte(out), &created); err != nil {
			t.Fatalf("precondition failed: unmarshal ticket: %v", err)
		}
		return created.TicketID
	}

	closeTicket := func(t *testing.T, dir, ticketID, reason string) {
		t.Helper()
		raw, err := json.Marshal(map[string]string{"closing_reason": reason})
		if err != nil {
			t.Fatalf("precondition failed: marshal close reason: %v", err)
		}
		code, _, errOut := runCLI(t, nitBin, dir, string(raw), "state", "close", ticketID, "--author", "alice")
		if code != 0 {
			t.Fatalf("precondition failed: close ticket %s: code=%d err=%q", ticketID, code, errOut)
		}
	}

	showTicket := func(t *testing.T, dir, ticketID string) (state string, claimed bool, comments []string) {
		t.Helper()
		code, out, errOut := runCLI(t, nitBin, dir, "", "ticket", "show", ticketID, "--include-comments")
		if code != 0 {
			t.Fatalf("ticket show %s failed: code=%d err=%q", ticketID, code, errOut)
		}
		var shown struct {
			State    string `json:"state"`
			Claimed  bool   `json:"claimed"`
			Comments []struct {
				Body string `json:"body"`
			} `json:"comments"`
		}
		if err := json.Unmarshal([]byte(out), &shown); err != nil {
			t.Fatalf("unmarshal ticket show %s: %v", ticketID, err)
		}
		bodies := make([]string, len(shown.Comments))
		for i, c := range shown.Comments {
			bodies[i] = c.Body
		}
		return shown.State, shown.Claimed, bodies
	}

	t.Run("omitted reason succeeds on dry-run without mutating state or claims", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "FOO"); code != 0 {
			t.Fatalf("precondition failed: init: %d %s", code, errOut)
		}
		unclaimedParent := createTicket(t, dir, "Unclaimed completed parent", "")
		childA := createTicket(t, dir, "Closed child A", unclaimedParent)
		closeTicket(t, dir, childA, "done")
		claimedParent := createTicket(t, dir, "Claimed completed parent", "")
		childC := createTicket(t, dir, "Closed child C", claimedParent)
		closeTicket(t, dir, childC, "done")
		if code, _, errOut := runCLI(t, nitBin, dir, "", "claim", "acquire", claimedParent, "--author", "bob"); code != 0 {
			t.Fatalf("precondition failed: claim %s: %d %s", claimedParent, code, errOut)
		}

		// When
		code, out, errOut := runCLIWithoutTTY(t, nitpickingBin, dir, "", "state", "close-completed", "--dry-run", "--author", "alice")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("expected dry-run success without --reason, got code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, unclaimedParent) || !strings.Contains(out, claimedParent) {
			t.Fatalf("expected both candidates %s and %s in dry-run output, got:\n%s", unclaimedParent, claimedParent, out)
		}
		stateU, _, commentsU := showTicket(t, dir, unclaimedParent)
		stateC, claimedC, commentsC := showTicket(t, dir, claimedParent)
		if stateU != "open" || len(commentsU) != 0 || stateC != "open" || !claimedC || len(commentsC) != 0 {
			t.Fatalf("expected dry-run to leave state and claims unchanged: unclaimed=(%s,%v) claimed=(%s,%v,%v)",
				stateU, commentsU, stateC, claimedC, commentsC)
		}
	})

	t.Run("omitted reason committed records exact default closing comment", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "FOO"); code != 0 {
			t.Fatalf("precondition failed: init: %d %s", code, errOut)
		}
		unclaimedParent := createTicket(t, dir, "Unclaimed completed parent", "")
		childA := createTicket(t, dir, "Closed child A", unclaimedParent)
		closeTicket(t, dir, childA, "done")
		claimedParent := createTicket(t, dir, "Claimed completed parent", "")
		childC := createTicket(t, dir, "Closed child C", claimedParent)
		closeTicket(t, dir, childC, "done")
		if code, _, errOut := runCLI(t, nitBin, dir, "", "claim", "acquire", claimedParent, "--author", "bob"); code != 0 {
			t.Fatalf("precondition failed: claim %s: %d %s", claimedParent, code, errOut)
		}

		// When
		code, out, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "state", "close-completed", "--on-claimed", "skip", "--author", "alice")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("expected committed close-completed without --reason to succeed, got code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, unclaimedParent) || !strings.Contains(out, claimedParent) {
			t.Fatalf("expected %s and %s in output, got:\n%s", unclaimedParent, claimedParent, out)
		}
		stateU, _, commentsU := showTicket(t, dir, unclaimedParent)
		if stateU != "closed" || len(commentsU) != 1 || commentsU[0] != "Closed because all descendant tickets are closed." {
			t.Fatalf("expected unclaimed parent closed with default comment, got state=%q comments=%q", stateU, commentsU)
		}
		stateC, claimedC, commentsC := showTicket(t, dir, claimedParent)
		if stateC != "open" || !claimedC || len(commentsC) != 0 {
			t.Fatalf("expected claimed parent untouched, got state=%q claimed=%v comments=%q", stateC, claimedC, commentsC)
		}
	})

	t.Run("custom reason is recorded verbatim", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "FOO"); code != 0 {
			t.Fatalf("precondition failed: init: %d %s", code, errOut)
		}
		parent := createTicket(t, dir, "Completed parent", "")
		child := createTicket(t, dir, "Closed child", parent)
		closeTicket(t, dir, child, "done")

		// When
		code, out, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "state", "close-completed", "--reason", "All children closed", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || !strings.Contains(out, parent) {
			t.Fatalf("expected custom reason close-completed to succeed, got code=%d out=%q err=%q", code, out, errOut)
		}
		state, _, comments := showTicket(t, dir, parent)
		if state != "closed" || len(comments) != 1 || comments[0] != "All children closed" {
			t.Fatalf("expected parent closed with verbatim custom comment, got state=%q comments=%q", state, comments)
		}
	})

	t.Run("explicit empty and whitespace-only reason fail with exit 2 without mutating state or claims", func(t *testing.T) {
		cases := []struct {
			name           string
			args           []string
			withCandidates bool
		}{
			{
				name:           "empty reason dry-run with candidates",
				args:           []string{"state", "close-completed", "--reason", "", "--dry-run", "--author", "alice"},
				withCandidates: true,
			},
			{
				name:           "whitespace reason dry-run with candidates",
				args:           []string{"state", "close-completed", "--reason", "   \t", "--dry-run", "--author", "alice"},
				withCandidates: true,
			},
			{
				name:           "empty reason committed with candidates",
				args:           []string{"state", "close-completed", "--reason", "", "--on-claimed", "skip", "--author", "alice"},
				withCandidates: true,
			},
			{
				name:           "whitespace reason committed with candidates",
				args:           []string{"state", "close-completed", "--reason", "   ", "--on-claimed", "skip", "--author", "alice"},
				withCandidates: true,
			},
			{
				name:           "empty reason dry-run with zero candidates",
				args:           []string{"state", "close-completed", "--reason", "", "--dry-run", "--author", "alice"},
				withCandidates: false,
			},
			{
				name:           "whitespace reason committed with zero candidates",
				args:           []string{"state", "close-completed", "--reason", "   ", "--author", "alice"},
				withCandidates: false,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				// Given
				dir := t.TempDir()
				if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "FOO"); code != 0 {
					t.Fatalf("precondition failed: init: %d %s", code, errOut)
				}
				var parent, claimed string
				if tc.withCandidates {
					parent = createTicket(t, dir, "Unclaimed completed parent", "")
					childA := createTicket(t, dir, "Closed child A", parent)
					closeTicket(t, dir, childA, "done")
					claimed = createTicket(t, dir, "Claimed completed parent", "")
					childC := createTicket(t, dir, "Closed child C", claimed)
					closeTicket(t, dir, childC, "done")
					if code, _, errOut := runCLI(t, nitBin, dir, "", "claim", "acquire", claimed, "--author", "bob"); code != 0 {
						t.Fatalf("precondition failed: claim %s: %d %s", claimed, code, errOut)
					}
				} else {
					claimed = createTicket(t, dir, "Open leaf", "")
					if code, _, errOut := runCLI(t, nitBin, dir, "", "claim", "acquire", claimed, "--author", "bob"); code != 0 {
						t.Fatalf("precondition failed: claim %s: %d %s", claimed, code, errOut)
					}
				}

				// When: run without TTY so pre-prompt validation is also verified on committed runs.
				code, out, errOut := runCLIWithoutTTY(t, nitpickingBin, dir, "", tc.args...)

				// Then
				if code != 2 || out != "" || !strings.Contains(errOut, "validation_error") ||
					!strings.Contains(errOut, "non-whitespace") ||
					strings.Contains(strings.ToLower(errOut), "controlling terminal") {
					t.Fatalf("expected closing-reason validation_error (exit 2) before TTY check for %v, got code=%d out=%q err=%q", tc.args, code, out, errOut)
				}
				if parent != "" {
					stateP, _, commentsP := showTicket(t, dir, parent)
					if stateP != "open" || len(commentsP) != 0 {
						t.Fatalf("expected parent untouched, got state=%q comments=%q", stateP, commentsP)
					}
				}
				stateC, isClaimed, commentsC := showTicket(t, dir, claimed)
				if stateC != "open" || !isClaimed || len(commentsC) != 0 {
					t.Fatalf("expected claimed ticket untouched, got state=%q claimed=%v comments=%q", stateC, isClaimed, commentsC)
				}
			})
		}
	})

	t.Run("state close still requires a closing reason", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "FOO"); code != 0 {
			t.Fatalf("precondition failed: init: %d %s", code, errOut)
		}
		ticketID := createTicket(t, dir, "Leaf ticket", "")

		// When
		codeNP, outNP, errNP := runCLI(t, nitpickingBin, dir, "", "state", "close", ticketID, "--author", "alice")
		codeNit, outNit, errNit := runCLI(t, nitBin, dir, `{"closing_reason":""}`, "state", "close", ticketID, "--author", "alice")

		// Then
		if codeNP != 2 || outNP != "" || !strings.Contains(errNP, "validation_error") {
			t.Fatalf("expected nitpicking state close without --reason to fail with exit 2, got code=%d out=%q err=%q", codeNP, outNP, errNP)
		}
		if codeNit != 2 || outNit != "" || !strings.Contains(errNit, "validation_error") {
			t.Fatalf("expected nit state close with empty closing_reason to fail with exit 2, got code=%d out=%q err=%q", codeNit, outNit, errNit)
		}
		state, _, comments := showTicket(t, dir, ticketID)
		if state != "open" || len(comments) != 0 {
			t.Fatalf("expected ticket to remain open with no comments, got state=%q comments=%q", state, comments)
		}
	})
}
