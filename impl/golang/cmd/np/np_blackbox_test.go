//go:build blackbox

package main_test

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/configurator"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func npBinaryPath(t *testing.T) string {
	t.Helper()
	bin, err := filepath.Abs(filepath.Join("..", "..", "dist", "np"))
	if err != nil {
		t.Fatalf("resolve binary path: %v", err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("compiled binary %q not found (run make build): %v", bin, err)
	}
	return bin
}

func initBBoltWorkspace(t *testing.T, dir, prefix string) *configurator.App {
	t.Helper()
	app, err := configurator.New(configurator.Settings{
		Persistence: configurator.BackendBBolt,
		Search:      configurator.SearchBBolt,
	})
	if err != nil {
		t.Fatalf("configurator.New: %v", err)
	}
	if err := app.Init(t.Context(), dir, prefix); err != nil {
		t.Fatalf("Init(%q, %q): %v", dir, prefix, err)
	}
	return app
}

func runNPBinary(t *testing.T, bin, cwd string, env []string, stdin string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...) // #nosec G204 -- test invokes compiled dist/np binary
	cmd.Dir = cwd
	if env != nil {
		cmd.Env = env
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	} else {
		cmd.Stdin = strings.NewReader("")
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("exec %v failed: %v", args, err)
	return -1, "", ""
}

func decodeJSONObj(t *testing.T, raw string) map[string]any {
	t.Helper()
	var obj map[string]any
	if err := jsonv2.Unmarshal([]byte(raw), &obj); err != nil {
		t.Fatalf("decode JSON %q: %v", raw, err)
	}
	return obj
}

func TestBlackbox_EndToEndBBoltWorkflow(t *testing.T) {
	// Given:
	bin := npBinaryPath(t)
	dir := t.TempDir()
	initBBoltWorkspace(t, dir, "APP")
	if _, err := os.Stat(filepath.Join(dir, ".np", "local-v1.npdb")); err != nil {
		t.Fatalf("expected local-v1.npdb in .np/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".np", "nitpicking.sqlite")); !os.IsNotExist(err) {
		t.Fatalf("expected no nitpicking.sqlite in .np/, got err=%v", err)
	}
	env := append(os.Environ(), "NP_AUTHOR=agent-bb")

	// When: create -> show -> comment -> close -> tally
	code, out, errOut := runNPBinary(t, bin, dir, env, `{"title":"Blackbox smoke","priority":"P1"}`, "ticket", "create", "--claim")
	if code != 0 || errOut != "" {
		t.Fatalf("create: code=%d stderr=%s", code, errOut)
	}
	created := decodeJSONObj(t, out)
	id, ok := created["ticket_id"].(string)
	if !ok {
		t.Fatalf("missing ticket_id in %v", created)
	}
	token, ok := created["claim_token"].(string)
	if !ok {
		t.Fatalf("missing claim_token in %v", created)
	}

	code, out, errOut = runNPBinary(t, bin, dir, env, "", "ticket", "show", id)
	if code != 0 || errOut != "" {
		t.Fatalf("show: code=%d stderr=%s", code, errOut)
	}
	if decodeJSONObj(t, out)["claimed"] != true {
		t.Fatalf("expected claimed=true in %s", out)
	}

	code, out, errOut = runNPBinary(t, bin, dir, env, `{"body":"Verified binary"}`, "comment", "add", "--ticket", id)
	if code != 0 || errOut != "" {
		t.Fatalf("comment add: code=%d stderr=%s", code, errOut)
	}
	cmtID, ok := decodeJSONObj(t, out)["comment_id"].(string)
	if !ok {
		t.Fatalf("missing comment_id in %s", out)
	}

	code, out, errOut = runNPBinary(t, bin, dir, env, "", "ticket", "show", id)
	if code != 0 || errOut != "" {
		t.Fatalf("ticket show default: code=%d stderr=%s", code, errOut)
	}
	defaultComments, ok := decodeJSONObj(t, out)["comments"].([]any)
	if !ok || len(defaultComments) != 1 {
		t.Fatalf("expected 1 comment summary, got %v", defaultComments)
	}
	defaultFirst, ok := defaultComments[0].(map[string]any)
	if !ok {
		t.Fatalf("expected map for default comment summary, got %T", defaultComments[0])
	}
	if _, hasBody := defaultFirst["body"]; hasBody {
		t.Fatalf("expected body omitted by default in ticket show, got %v", defaultFirst)
	}

	code, out, errOut = runNPBinary(t, bin, dir, env, "", "ticket", "show", id, "--include-comments")
	if code != 0 || errOut != "" {
		t.Fatalf("ticket show --include-comments: code=%d stderr=%s", code, errOut)
	}
	fullComments, ok := decodeJSONObj(t, out)["comments"].([]any)
	if !ok || len(fullComments) != 1 {
		t.Fatalf("expected 1 full comment, got %v", fullComments)
	}
	fullFirst, ok := fullComments[0].(map[string]any)
	if !ok || fullFirst["body"] != "Verified binary" {
		t.Fatalf("expected full comment body with --include-comments, got %v", fullComments[0])
	}

	code, out, errOut = runNPBinary(t, bin, dir, env, "", "comment", "show", cmtID)
	if code != 0 || errOut != "" {
		t.Fatalf("comment show: code=%d stderr=%s", code, errOut)
	}
	cmtShow := decodeJSONObj(t, out)
	cmtObj, ok := cmtShow["comment"].(map[string]any)
	if cmtShow["ticket_id"] != id || !ok || cmtObj["body"] != "Verified binary" {
		t.Fatalf("unexpected comment show output: %v", cmtShow)
	}

	code, _, errOut = runNPBinary(t, bin, dir, env, `{"closing_reason":"Complete"}`, "state", "close", id, "--claim-token", token)
	if code != 0 || errOut != "" {
		t.Fatalf("state close: code=%d stderr=%s", code, errOut)
	}

	code, out, errOut = runNPBinary(t, bin, dir, env, "", "query", "tally")
	if code != 0 || errOut != "" {
		t.Fatalf("tally: code=%d stderr=%s", code, errOut)
	}
	tally := decodeJSONObj(t, out)
	if tally["total"] != float64(1) {
		t.Fatalf("expected total=1, got %v", tally)
	}
}

func TestBlackbox_VersionBuildVCSMetadata(t *testing.T) {
	// Given:
	bin := npBinaryPath(t)
	dir := t.TempDir()

	// When:
	code, out, errOut := runNPBinary(t, bin, dir, nil, "", "version")

	// Then:
	if code != 0 || errOut != "" {
		t.Fatalf("version: code=%d stderr=%s", code, errOut)
	}
	v := decodeJSONObj(t, out)
	if v["version"] != "0.8.0" || v["core_contract_version"] != "0.8.0" || v["bundle_version"] != float64(1) {
		t.Fatalf("unexpected version fields: %v", v)
	}
	if rev, ok := v["vcs_revision"].(string); !ok || rev == "" {
		t.Fatalf("expected non-empty vcs_revision from -buildvcs=true, got %v", v)
	}
}

func TestBlackbox_OpenPipeStdinIgnored(t *testing.T) {
	// Given: an open pipe whose write end is never closed while np ready runs
	bin := npBinaryPath(t)
	dir := t.TempDir()
	initBBoltWorkspace(t, dir, "APP")

	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer func() {
		// Best-effort pipe cleanup.
		_ = pr.Close()
		_ = pw.Close()
	}()

	cmd := exec.CommandContext(t.Context(), bin, "ready") // #nosec G204 -- test invokes compiled dist/np binary
	cmd.Dir = dir
	cmd.Stdin = pr
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	done := make(chan error, 1)
	go func() { done <- cmd.Run() }()

	// Then: finishes quickly without waiting for stdin EOF
	select {
	case runErr := <-done:
		if runErr != nil {
			t.Fatalf("np ready failed with open pipe: %v (stderr=%s)", runErr, stderr.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("np ready blocked on open stdin pipe")
	}
	if stdout.String() != "[]\n" {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}
}

func TestBlackbox_TTYStdinRejectedImmediately(t *testing.T) {
	// Given: a real PTY slave attached to np ticket create stdin via python3 pty
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available for PTY allocation")
	}
	bin := npBinaryPath(t)
	dir := t.TempDir()
	initBBoltWorkspace(t, dir, "APP")

	pyScript := `
import os, pty, subprocess, sys
master, slave = pty.openpty()
p = subprocess.Popen([sys.argv[1], "ticket", "create", "--author", "agent-1"], cwd=sys.argv[2], stdin=slave, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
os.close(slave)
out, err = p.communicate(timeout=5)
os.close(master)
sys.stdout.buffer.write(out)
sys.stderr.buffer.write(err)
sys.exit(p.returncode)
`
	cmd := exec.CommandContext(t.Context(), "python3", "-c", pyScript, bin, dir) // #nosec G204 -- test invokes python3 with compiled dist/np path
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	// Then: exits 2 with validation_error and non-empty hint
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exitErr.ExitCode() != 2 {
		t.Fatalf("expected exit 2, got err=%v stdout=%q stderr=%q", err, stdout.String(), stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout, got %q", stdout.String())
	}
	errObj := decodeJSONObj(t, stderr.String())
	if errObj["category"] != "validation_error" || errObj["hint"] == "" {
		t.Fatalf("expected validation_error with hint, got %v", errObj)
	}
}

func TestBlackbox_SymlinkedWorkspaceDiscovery(t *testing.T) {
	// Given: workspace at realDir/.np and a symlink linkDir -> realDir
	bin := npBinaryPath(t)
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	initBBoltWorkspace(t, realDir, "SYM")
	linkDir := filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	canonRealNP, err := filepath.EvalSymlinks(filepath.Join(realDir, ".np"))
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	// When:
	code, out, errOut := runNPBinary(t, bin, linkDir, nil, "", "workspace", "info")

	// Then:
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d stderr=%s", code, errOut)
	}
	if got := decodeJSONObj(t, out)["workspace_path"]; got != canonRealNP {
		t.Fatalf("got workspace_path=%v, want %q", got, canonRealNP)
	}
}

func TestBlackbox_BrokenStdoutPostCommitExitsOne(t *testing.T) {
	// Given: a closed stdout pipe passed to np ticket create
	bin := npBinaryPath(t)
	dir := t.TempDir()
	app := initBBoltWorkspace(t, dir, "APP")

	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	// Close read end immediately so writing to stdout produces EPIPE.
	_ = pr.Close()

	cmd := exec.CommandContext(t.Context(), bin, "ticket", "create", "--author", "agent-1") // #nosec G204 -- test invokes compiled dist/np binary
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(`{"title":"Committed before EPIPE"}`)
	cmd.Stdout = pw
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	_ = pw.Close()

	// Then: exits 1 and ticket is persisted in workspace
	exitErr, ok := errors.AsType[*exec.ExitError](runErr)
	if !ok || exitErr.ExitCode() != 1 {
		t.Fatalf("expected exit 1, got err=%v stderr=%s", runErr, stderr.String())
	}

	ws, err := app.Open(t.Context(), dir, nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = ws.Close() }()
	list, err := ws.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})
	if err != nil || len(list) != 1 || list[0].Title != "Committed before EPIPE" {
		t.Fatalf("expected committed ticket, got list=%v err=%v", list, err)
	}
}

func TestBlackbox_ConcurrentClaimRaces(t *testing.T) {
	// Given: 1 ready ticket and 6 concurrent np claim acquire processes
	bin := npBinaryPath(t)
	dir := t.TempDir()
	app := initBBoltWorkspace(t, dir, "APP")
	ws, err := app.Open(t.Context(), dir, nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Race target", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket: %v", err)
	}
	_ = ws.Close()

	const workers = 6
	codes := make([]int, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			c, _, _ := runNPBinary(t, bin, dir, nil, "", "claim", "acquire", created.Ticket.ID, "--author", "worker")
			codes[i] = c
		})
	}
	wg.Wait()

	// Then: exactly 1 succeeds (exit 0) and the remaining 5 get claim_conflict (exit 4)
	wins := 0
	conflicts := 0
	for _, c := range codes {
		switch c {
		case 0:
			wins++
		case 4:
			conflicts++
		default:
			t.Fatalf("unexpected exit code %d in race results %v", c, codes)
		}
	}
	if wins != 1 || conflicts != workers-1 {
		t.Fatalf("expected 1 win and %d conflicts, got %v", workers-1, codes)
	}
}
