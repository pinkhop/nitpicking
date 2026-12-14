//go:build blackbox

package blackbox_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func binPath(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "dist", name))
	if err != nil {
		t.Fatalf("resolve %s: %v", name, err)
	}
	if _, err := os.Stat(abs); err != nil {
		t.Fatalf("binary %s missing (run build first): %v", abs, err)
	}
	return abs
}

func runCLI(t *testing.T, bin, cwd, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...) // #nosec G204 -- test invokes built dist binaries
	cmd.Dir = cwd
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

func TestBlackbox_EndToEndWorkflow_AndBundles(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	dirA := t.TempDir()
	dirB := t.TempDir()

	// 1. workspace init + already_exists (exit 7)
	code, out, errOut := runCLI(t, nitpickingBin, dirA, "", "workspace", "init", "APP")
	if code != 0 || !strings.Contains(out, "APP") {
		t.Fatalf("init failed: code=%d out=%q err=%q", code, out, errOut)
	}
	code, _, _ = runCLI(t, nitpickingBin, dirA, "", "workspace", "init", "APP")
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
	code, _, errOut = runCLI(t, nitpickingBin, dirB, "", "workspace", "init", "APP")
	if code != 0 {
		t.Fatalf("init dirB: code=%d err=%q", code, errOut)
	}
	code, _, errOut = runCLI(t, nitpickingBin, dirB, "", "bundle", "restore", bundlePath)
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

	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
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

	if code, _, errOut := runCLI(t, nitpickingBin, dirA, "", "workspace", "init", "APP"); code != 0 {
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
	if code, _, errOut := runCLI(t, nitpickingBin, dirB, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("init B: %d %s", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitpickingBin, dirB, "", "bundle", "restore", baseBundle); code != 0 {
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
	code, out, errOut = runCLI(t, nitpickingBin, dirA, "", "bundle", "merge", bundleB, "--dry-run")
	if code != 0 || !strings.Contains(out, "concurrent_field_write") || !strings.Contains(out, "[DRY RUN]") {
		t.Fatalf("merge dry-run: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(t, nitpickingBin, dirA, "", "bundle", "merge", bundleB)
	if code != 0 || !strings.Contains(out, "[MERGED]") {
		t.Fatalf("merge commit: code=%d out=%q err=%q", code, out, errOut)
	}

	// nitpicking workspace fix search_index
	code, out, errOut = runCLI(t, nitpickingBin, dirA, "", "workspace", "fix", "search_index", "--author", "alice")
	if code != 0 || !strings.Contains(out, "Rebuilt FTS5") {
		t.Fatalf("fix search_index: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestBlackbox_BrokenStdoutPipePostCommit(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	dir := t.TempDir()

	if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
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
