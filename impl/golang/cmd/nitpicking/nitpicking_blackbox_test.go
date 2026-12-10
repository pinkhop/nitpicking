//go:build blackbox

package main_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/codecs/bundlev1"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/configurator"
)

func nitpickingBinaryPath(t *testing.T) string {
	t.Helper()
	bin, err := filepath.Abs(filepath.Join("..", "..", "dist", "nitpicking"))
	if err != nil {
		t.Fatalf("resolve binary path: %v", err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("compiled binary %q not found (run make build): %v", bin, err)
	}
	return bin
}

func cleanEnv(overrides ...string) []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "NO_COLOR", "CLICOLOR_FORCE", "TERM", "NP_WORKSPACE", "NP_PREFIX", "NP_AUTHOR":
			continue
		}
		env = append(env, entry)
	}
	return append(env, overrides...)
}

func runNitpicking(t *testing.T, bin, cwd string, env []string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...) // #nosec G204 -- test invokes compiled dist/nitpicking binary
	cmd.Dir = cwd
	if env != nil {
		cmd.Env = env
	}
	cmd.Stdin = strings.NewReader("")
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

func initBBoltWS(t *testing.T, dir, prefix string) {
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
}

func TestBlackbox_EndToEndOperatorWorkflowAndVersion(t *testing.T) {
	// Given:
	bin := nitpickingBinaryPath(t)
	dir := t.TempDir()
	env := append(os.Environ(), "NP_AUTHOR=alice")

	// When: init -> create --claim -> show -> comment add -> state close -> tally -> version
	code, out, errOut := runNitpicking(t, bin, dir, env, "workspace", "init", "APP")
	if code != 0 || errOut != "" || !strings.Contains(out, "APP") {
		t.Fatalf("init: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runNitpicking(t, bin, dir, env, "ticket", "create", "--title", "Ship nitpicking", "--priority", "P1", "--claim")
	if code != 0 || errOut != "" || !strings.Contains(out, "Claim token") {
		t.Fatalf("create: code=%d out=%q err=%q", code, out, errOut)
	}
	var ticketID, token string
	for line := range strings.Lines(out) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Created & Claimed ") {
			fields := strings.Fields(trimmed)
			for _, f := range fields {
				if strings.HasPrefix(f, "APP-") {
					ticketID = f
					break
				}
			}
		} else if strings.HasPrefix(line, "  ") && !strings.HasPrefix(trimmed, "Hint:") && !strings.HasPrefix(trimmed, "claim ") {
			token = trimmed
		}
	}
	if ticketID == "" || token == "" {
		t.Fatalf("failed to parse ticketID (%q) and token (%q) from:\n%s", ticketID, token, out)
	}

	code, out, errOut = runNitpicking(t, bin, dir, env, "comment", "add", "--ticket", ticketID, "--body", "Verified")
	if code != 0 || errOut != "" || !strings.Contains(out, ticketID+"-c") {
		t.Fatalf("comment add: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runNitpicking(t, bin, dir, env, "state", "close", ticketID, "--claim-token", token, "--reason", "Done")
	if code != 0 || errOut != "" || !strings.Contains(out, ticketID) {
		t.Fatalf("state close: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runNitpicking(t, bin, dir, env, "version")
	if code != 0 || errOut != "" || !strings.Contains(out, runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("version: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestBlackbox_PipedTSV_ColorPrecedence_AndOpenStdinPipe(t *testing.T) {
	// Given:
	bin := nitpickingBinaryPath(t)
	dir := t.TempDir()
	initBBoltWS(t, dir, "APP")
	code, _, errOut := runNitpicking(t, bin, dir, os.Environ(), "ticket", "create", "--author", "alice", "--title", "Piped item")
	if code != 0 || errOut != "" {
		t.Fatalf("create: code=%d err=%q", code, errOut)
	}

	// When: piped TSV vs CLICOLOR_FORCE=1 vs NO_COLOR=1 (overrides CLICOLOR_FORCE=1)
	pCode, pOut, pErr := runNitpicking(t, bin, dir, cleanEnv("TERM=xterm-256color"), "ready")
	fCode, fOut, fErr := runNitpicking(t, bin, dir, cleanEnv("TERM=xterm-256color", "CLICOLOR_FORCE=1"), "ready")
	nCode, nOut, nErr := runNitpicking(t, bin, dir, cleanEnv("TERM=xterm-256color", "CLICOLOR_FORCE=1", "NO_COLOR=1"), "ready")
	eCode, eOut, eErr := runNitpicking(t, bin, dir, cleanEnv("TERM=xterm-256color"), "ready", "--label", "area:none")

	// Open non-closing stdin pipe on flag-mode command (must not hang) & --interactive on non-TTY (exit 2)
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer func() {
		// Best-effort pipe cleanup.
		_ = pr.Close()
		_ = pw.Close()
	}()
	openCmd := exec.CommandContext(t.Context(), bin, "ready") // #nosec G204
	openCmd.Dir = dir
	openCmd.Stdin = pr
	var openOut bytes.Buffer
	openCmd.Stdout = &openOut
	if err := openCmd.Run(); err != nil {
		t.Fatalf("ready with open stdin pipe failed: %v", err)
	}
	iCode, iOut, iErr := runNitpicking(t, bin, dir, os.Environ(), "ticket", "create", "--author", "alice", "--interactive")

	// Then:
	if pCode != 0 || pErr != "" || !strings.Contains(pOut, "\tP2\tPiped item\n") || strings.Contains(pOut, "\x1b[") {
		t.Errorf("piped TSV unexpected: code=%d out=%q err=%q", pCode, pOut, pErr)
	}
	if fCode != 0 || fErr != "" || !strings.Contains(fOut, "\x1b[") {
		t.Errorf("CLICOLOR_FORCE=1 expected ANSI escapes: code=%d out=%q err=%q", fCode, fOut, fErr)
	}
	if nCode != 0 || nErr != "" || strings.Contains(nOut, "\x1b[") {
		t.Errorf("NO_COLOR=1 should override CLICOLOR_FORCE=1: code=%d out=%q err=%q", nCode, nOut, nErr)
	}
	if eCode != 0 || eErr != "" || eOut != "" {
		t.Errorf("empty piped ready should emit 0 bytes: code=%d out=%q err=%q", eCode, eOut, eErr)
	}
	if !strings.Contains(openOut.String(), "Piped item") {
		t.Errorf("open pipe ready output unexpected: %q", openOut.String())
	}
	if iCode != 2 || iOut != "" || !strings.Contains(iErr, "--interactive") {
		t.Errorf("--interactive non-TTY: code=%d out=%q err=%q", iCode, iOut, iErr)
	}
}

func TestBlackbox_SymlinkDiscovery_Bundles_BrokenStdout_AndConcurrentClaims(t *testing.T) {
	// Given: real workspace + symlinked subdir + another workspace for prefix skipping
	bin := nitpickingBinaryPath(t)
	root := t.TempDir()
	realWS := filepath.Join(root, "real")
	subDir := filepath.Join(realWS, "sub")
	linkDir := filepath.Join(root, "link-sub")
	if err := os.MkdirAll(subDir, 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	initBBoltWS(t, realWS, "APP")
	if err := os.Symlink(subDir, linkDir); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	// Create one claimed and one unclaimed ticket
	code, _, errOut := runNitpicking(t, bin, linkDir, os.Environ(), "ticket", "create", "--author", "alice", "--title", "Race target")
	if code != 0 || errOut != "" {
		t.Fatalf("create via symlink: code=%d err=%q", code, errOut)
	}

	// Atomic bundle create & decode verification + overwrite guard (exit 7) + combine --overwrite
	bundlePath := filepath.Join(root, "out.npb")
	code, _, errOut = runNitpicking(t, bin, linkDir, os.Environ(), "bundle", "create", bundlePath)
	if code != 0 || errOut != "" {
		t.Fatalf("bundle create: code=%d err=%q", code, errOut)
	}
	raw, err := os.ReadFile(bundlePath) // #nosec G304 -- test temp path
	if err != nil {
		t.Fatalf("ReadFile bundle: %v", err)
	}
	if _, err := bundlev1.Decode(raw); err != nil {
		t.Fatalf("bundlev1.Decode: %v", err)
	}
	noOverwriteCode, noOverwriteOut, _ := runNitpicking(t, bin, linkDir, os.Environ(), "bundle", "create", bundlePath)
	if noOverwriteCode != 7 || noOverwriteOut != "" {
		t.Fatalf("expected exit 7 without --overwrite; got code=%d out=%q", noOverwriteCode, noOverwriteOut)
	}
	combCode, _, combErr := runNitpicking(t, bin, root, os.Environ(),
		"bundle", "combine", "--input", bundlePath, "--output", bundlePath, "--overwrite")
	if combCode != 0 || combErr != "" {
		t.Fatalf("bundle combine --overwrite: code=%d err=%q", combCode, combErr)
	}

	// Default output path <prefix>.npb in current working directory (both inside workspace and via --workspace)
	defCode, defOut, defErr := runNitpicking(t, bin, linkDir, os.Environ(), "bundle", "create")
	if defCode != 0 || defErr != "" {
		t.Fatalf("bundle create default path: code=%d err=%q", defCode, defErr)
	}
	if !strings.Contains(defOut, "APP.npb") {
		t.Fatalf("bundle create default path stdout missing APP.npb: %q", defOut)
	}
	defRaw, err := os.ReadFile(filepath.Join(linkDir, "APP.npb")) // #nosec G304 -- test temp path
	if err != nil {
		t.Fatalf("ReadFile default APP.npb: %v", err)
	}
	if _, err := bundlev1.Decode(defRaw); err != nil {
		t.Fatalf("bundlev1.Decode default APP.npb: %v", err)
	}

	exportDir := t.TempDir()
	extCode, _, extErr := runNitpicking(t, bin, exportDir, os.Environ(), "bundle", "create", "--workspace", realWS)
	if extCode != 0 || extErr != "" {
		t.Fatalf("bundle create default path from exportDir: code=%d err=%q", extCode, extErr)
	}
	if _, err := os.Stat(filepath.Join(exportDir, "APP.npb")); err != nil {
		t.Fatalf("expected exportDir/APP.npb to exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(realWS, "APP.npb")); !os.IsNotExist(err) {
		t.Fatalf("expected realWS/APP.npb not to exist; stat err=%v", err)
	}

	// Broken stdout pipe after committed mutation -> exits 1 and mutation stands
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe stdout: %v", err)
	}
	_ = pr.Close()
	brokenCmd := exec.CommandContext(t.Context(), bin, "ticket", "create", "--author", "alice", "--title", "Broken pipe ticket") // #nosec G204
	brokenCmd.Dir = realWS
	brokenCmd.Stdout = pw
	var brokenErr bytes.Buffer
	brokenCmd.Stderr = &brokenErr
	runErr := brokenCmd.Run()
	_ = pw.Close()
	exitErr, ok := errors.AsType[*exec.ExitError](runErr)
	if !ok || exitErr.ExitCode() != 1 {
		t.Fatalf("expected exit 1 on broken stdout pipe; got err=%v stderr=%s", runErr, brokenErr.String())
	}
	_ = syscall.EPIPE

	// Concurrent claim next race: 4 goroutines racing on 1 ready ticket ("Broken pipe ticket" + "Race target" = 2 ready; spawn 5)
	const workers = 5
	var wg sync.WaitGroup
	codes := make([]int, workers)
	for i := range workers {
		wg.Go(func() {
			c, _, _ := runNitpicking(t, bin, realWS, os.Environ(), "claim", "next", "--author", "worker")
			codes[i] = c
		})
	}
	wg.Wait()

	winners := 0
	noReady := 0
	for _, c := range codes {
		switch c {
		case 0:
			winners++
		case 6:
			noReady++
		}
	}
	if winners != 2 || winners+noReady != workers {
		t.Errorf("unexpected concurrent claim next outcomes: codes=%v (want 2 winners, 3 exit 6)", codes)
	}

	// Concurrent claim acquire race on one new unclaimed ticket -> 1 winner (exit 0), 4 conflicts (exit 4)
	cCode, cOut, cErr := runNitpicking(t, bin, realWS, os.Environ(), "ticket", "create", "--author", "alice", "--title", "Acquire race")
	if cCode != 0 || cErr != "" {
		t.Fatalf("create acquire target: code=%d err=%q", cCode, cErr)
	}
	var raceID string
	for f := range strings.FieldsSeq(cOut) {
		if strings.HasPrefix(f, "APP-") {
			raceID = f
			break
		}
	}
	if raceID == "" {
		t.Fatalf("missing ticket ID in %q", cOut)
	}
	acqCodes := make([]int, workers)
	for i := range workers {
		wg.Go(func() {
			c, _, _ := runNitpicking(t, bin, realWS, os.Environ(), "claim", "acquire", "--author", "worker", raceID)
			acqCodes[i] = c
		})
	}
	wg.Wait()
	acqWinners := 0
	acqConflicts := 0
	for _, c := range acqCodes {
		switch c {
		case 0:
			acqWinners++
		case 4:
			acqConflicts++
		}
	}
	if acqWinners != 1 || acqWinners+acqConflicts != workers {
		t.Errorf("unexpected concurrent claim acquire outcomes: codes=%v (want 1 winner, 4 exit 4)", acqCodes)
	}
}

func TestBlackbox_BundleMergeStaleBackupDryRun(t *testing.T) {
	// Given:
	bin := nitpickingBinaryPath(t)
	dir := t.TempDir()
	initBBoltWS(t, dir, "APP")

	code, _, errOut := runNitpicking(t, bin, dir, os.Environ(), "ticket", "create", "--author", "alice", "--title", "Backed up")
	if code != 0 || errOut != "" {
		t.Fatalf("create 1: code=%d err=%q", code, errOut)
	}
	stalePath := filepath.Join(dir, "stale-backup.npb")
	code, _, errOut = runNitpicking(t, bin, dir, os.Environ(), "bundle", "create", stalePath)
	if code != 0 || errOut != "" {
		t.Fatalf("bundle create: code=%d err=%q", code, errOut)
	}
	code, _, errOut = runNitpicking(t, bin, dir, os.Environ(), "ticket", "create", "--author", "alice", "--title", "Local only")
	if code != 0 || errOut != "" {
		t.Fatalf("create 2: code=%d err=%q", code, errOut)
	}

	env := append(os.Environ(), "NO_COLOR=1")

	// When:
	mCode, mOut, mErr := runNitpicking(t, bin, dir, env, "bundle", "merge", stalePath, "--dry-run")

	// Then:
	if mCode != 0 || mErr != "" {
		t.Fatalf("bundle merge --dry-run: code=%d err=%q", mCode, mErr)
	}
	if strings.Contains(mOut, "\x1b[") {
		t.Errorf("NO_COLOR=1 emitted ANSI escape: %q", mOut)
	}
	for _, want := range []string{
		"Summary",
		"+0  added from stale-backup.npb",
		"1  already in workspace (shared with stale-backup.npb)",
		"1  in workspace only (not in stale-backup.npb)",
		"[DRY RUN]",
	} {
		if !strings.Contains(mOut, want) {
			t.Errorf("stale-backup dry-run output missing %q in:\n%s", want, mOut)
		}
	}
}
