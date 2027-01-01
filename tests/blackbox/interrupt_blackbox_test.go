//go:build blackbox && !windows

package blackbox_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// endedBySignal returns the signal that ended a process, or 0 if it exited by itself.
func endedBySignal(t *testing.T, waitErr error) syscall.Signal {
	t.Helper()
	if waitErr == nil {
		return 0
	}
	exitErr, ok := errors.AsType[*exec.ExitError](waitErr)
	if !ok {
		t.Fatalf("wait for process: %v", waitErr)
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok {
		t.Fatalf("unexpected process status %T", exitErr.Sys())
	}
	if !status.Signaled() {
		return 0
	}
	return status.Signal()
}

// waitUntilOpen returns when the process has opened a file with the given name. A command opens the
// workspace database after it has started to handle signals, and then waits for the lock.
func waitUntilOpen(t *testing.T, pid int, name string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if slices.ContainsFunc(openFiles(t, pid), func(path string) bool { return filepath.Base(path) == name }) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("process %d did not open %s", pid, name)
}

func openFiles(t *testing.T, pid int) (paths []string) {
	t.Helper()
	if runtime.GOOS == "linux" {
		links, err := filepath.Glob(fmt.Sprintf("/proc/%d/fd/*", pid))
		if err != nil {
			t.Fatalf("list open files: %v", err)
		}
		for _, link := range links {
			// A file can be closed before its link is read.
			if path, err := os.Readlink(link); err == nil {
				paths = append(paths, path)
			}
		}
		return paths
	}
	// lsof fails if any file cannot be examined, but still lists the others.
	output, err := exec.CommandContext(t.Context(), "lsof", "-Fn", "-p", strconv.Itoa(pid)).Output() // #nosec G204 -- fixed command and a process ID
	if errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("this test needs lsof: %v", err)
	}
	for line := range strings.Lines(string(output)) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "n"); ok {
			paths = append(paths, path)
		}
	}
	return paths
}

func TestBlackbox_InterruptedWhileWaitingForLock_EndsBySignalWithoutOutput(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	commands := []struct {
		name string
		bin  string
		args []string
	}{
		{name: "nit", bin: nitBin, args: []string{"claim", "next", "--author", "alice"}},
		{name: "nitpicking", bin: nitpickingBin, args: []string{"claim", "next", "--author", "alice"}},
	}
	for _, command := range commands {
		for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
			t.Run(command.name+" "+sig.String(), func(t *testing.T) {
				// Given: a workspace whose write lock another process holds
				dir := t.TempDir()
				if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
					t.Fatalf("given workspace: code=%d err=%q", code, errOut)
				}
				holder, err := sqlite.OpenConn(filepath.Join(dir, ".np", "replica.npdb"), sqlite.OpenReadWrite)
				if err != nil {
					t.Fatalf("given lock holder: %v", err)
				}
				defer func() { _ = holder.Close() }()
				if err := sqlitex.ExecuteTransient(holder, `BEGIN IMMEDIATE;`, nil); err != nil {
					t.Fatalf("given write lock: %v", err)
				}
				cmd := exec.CommandContext(t.Context(), command.bin, command.args...) // #nosec G204 -- test invokes built dist binaries
				cmd.Dir = dir
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr

				// When: the signal arrives while the command waits
				if err := cmd.Start(); err != nil {
					t.Fatalf("start: %v", err)
				}
				waitUntilOpen(t, cmd.Process.Pid, "replica.npdb")
				signaled := time.Now()
				if err := cmd.Process.Signal(sig); err != nil {
					t.Fatalf("send %v: %v", sig, err)
				}
				waitErr := cmd.Wait()
				elapsed := time.Since(signaled)

				// Then: a command that had to be ended after the 2-second grace period takes longer
				if got := endedBySignal(t, waitErr); got != sig {
					t.Errorf("ended by signal %v (%v), want %v", got, waitErr, sig)
				}
				if limit := 1900 * time.Millisecond; elapsed > limit {
					t.Errorf("ended %v after the signal, want less than %v", elapsed, limit)
				}
				if stdout.Len() != 0 || stderr.Len() != 0 {
					t.Errorf("expected no output, got stdout=%q stderr=%q", stdout.String(), stderr.String())
				}
			})
		}
	}
}

func TestBlackbox_NitInterruptedWhilePrinting_FinishesItsOutput(t *testing.T) {
	// Given: a ticket that is much larger than a pipe can hold
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("given workspace: code=%d err=%q", code, errOut)
	}
	description := strings.Repeat("0123456789", 100_000)
	code, created, errOut := runCLI(t, nitBin, dir, `{"title":"Large","description":"`+description+`"}`, "ticket", "create", "--author", "alice")
	if code != 0 {
		t.Fatalf("given ticket: code=%d err=%q", code, errOut)
	}
	var ticket struct {
		TicketID string `json:"ticket_id"`
	}
	if err := json.Unmarshal([]byte(created), &ticket); err != nil {
		t.Fatalf("given ticket: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), nitBin, "ticket", "show", ticket.TicketID) // #nosec G204 -- test invokes built dist binaries
	cmd.Dir = dir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("given pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}

	// When: the signal arrives after the first byte of output, while the command waits for a reader.
	// Without a handler, the signal would end the command there.
	first := make([]byte, 1)
	if _, err := io.ReadFull(stdout, first); err != nil {
		t.Fatalf("read the first byte: %v", err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}
	rest, readErr := io.ReadAll(stdout)
	waitErr := cmd.Wait()

	// Then: the work was already done, so the command succeeds
	if readErr != nil || waitErr != nil {
		t.Errorf("read error = %v, exit = %v; want success", readErr, waitErr)
	}
	var shown struct {
		Description string `json:"description"`
	}
	if err := json.Unmarshal(slices.Concat(first, rest), &shown); err != nil {
		t.Fatalf("output of %d bytes is not complete: %v", len(rest)+1, err)
	}
	if shown.Description != description {
		t.Errorf("description has %d bytes, want %d", len(shown.Description), len(description))
	}
}

func TestBlackbox_InterruptedBundleCreate_LeavesNoTemporaryFile(t *testing.T) {
	// Given: a workspace, and an empty directory for the bundle
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	workspaceDir, _, _, _ := seedBlackboxWorkspace(t, nitpickingBin, nitBin)
	outputDir := t.TempDir()
	bundlePath := filepath.Join(outputDir, "out.npb")
	entries := func() (names []string) {
		found, err := os.ReadDir(outputDir)
		if err != nil {
			t.Fatalf("list output directory: %v", err)
		}
		for _, entry := range found {
			names = append(names, entry.Name())
		}
		return names
	}

	// When: SIGINT arrives while the temporary file exists. The file exists only briefly, so the
	// command can finish first. It is repeated until a signal has ended it.
	const maxAttempts = 100
	for range maxAttempts {
		cmd := exec.CommandContext(t.Context(), nitpickingBin, "bundle", "create", bundlePath) // #nosec G204 -- test invokes built dist binaries
		cmd.Dir = workspaceDir
		if err := cmd.Start(); err != nil {
			t.Fatalf("start: %v", err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if names := entries(); len(names) > 0 {
				break
			}
		}
		// The process can be gone already.
		_ = cmd.Process.Signal(syscall.SIGINT)
		waitErr := cmd.Wait()
		names := entries()

		// Then
		if got := endedBySignal(t, waitErr); got == syscall.SIGINT {
			if len(names) != 0 {
				t.Fatalf("interrupted command left %v", names)
			}
			return
		}
		if waitErr != nil || len(names) != 1 || names[0] != "out.npb" {
			t.Fatalf("command that finished despite the signal: err=%v files=%v", waitErr, names)
		}
		if err := os.Remove(bundlePath); err != nil {
			t.Fatalf("remove bundle: %v", err)
		}
	}
	t.Fatalf("no signal ended the command in %d attempts", maxAttempts)
}

func TestBlackbox_ControlCAtConfirmation_EndsBySignalWithoutChanges(t *testing.T) {
	// Given
	nitpickingBin := binPath(t, "nitpicking")
	dir := t.TempDir()

	// When
	result := runCLIWithPTYMode(t, nitpickingBin, dir, "", "ctrl_c", "workspace", "init", "APP")

	// Then: Python reports a process ended by signal N as -N
	if !result.Prompted {
		t.Fatalf("expected a confirmation prompt, got terminal output %q", result.TTY)
	}
	if want := -int(syscall.SIGINT); result.Code != want {
		t.Errorf("exit status = %d, want %d", result.Code, want)
	}
	if result.Stdout != "" || result.Stderr != "" {
		t.Errorf("expected no output, got stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
	if strings.Contains(strings.ToLower(result.TTY), "error") {
		t.Errorf("expected no error on the terminal, got %q", result.TTY)
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("list directory: %v", err)
	}
	if len(left) != 0 {
		t.Errorf("expected an empty directory, got %v", left)
	}
}

// formRunnerScript opens a form on a pseudo-terminal, ends the process with two signals in quick
// succession, and reports the state of the terminal afterward.
const formRunnerScript = `
import fcntl, json, os, pty, signal, struct, subprocess, sys, termios, time

req = json.loads(sys.argv[1])
ready_r, ready_w = os.pipe()
result_r, result_w = os.pipe()

def terminal_state():
    state = termios.tcgetattr(0)
    if sys.platform == "darwin":
        state[3] &= ~0x20000000  # PENDIN, which the kernel sets by itself after raw mode
    return state

leader, master = pty.fork()
if leader == 0:
    # This process leads the terminal's session, as a shell does. It has to outlive the command,
    # because macOS revokes the terminal when the leader exits.
    os.close(ready_w)
    result = {"opened": False, "code": 0, "restored": False}
    try:
        fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
        before = terminal_state()
        proc = subprocess.Popen(req["args"], cwd=req["cwd"], env=dict(os.environ, TERM="xterm-256color"))
        result["opened"] = os.read(ready_r, 1) == b"1"
        raw = not termios.tcgetattr(0)[3] & termios.ECHO
        result["opened"] = result["opened"] and raw
        # The pause keeps the system from merging the signals, and is too short for the form to close.
        proc.send_signal(signal.SIGTERM)
        time.sleep(0.005)
        proc.send_signal(signal.SIGTERM)
        result["code"] = proc.wait(timeout=20)
        result["restored"] = terminal_state() == before
    except Exception as exc:
        result["error"] = repr(exc)
    os.write(result_w, json.dumps(result).encode())
    os._exit(0)

os.close(ready_r)
os.close(result_w)
output = bytearray()
told = False
answered = False
os.set_blocking(master, False)
deadline = time.monotonic() + 40
while time.monotonic() < deadline:
    try:
        chunk = os.read(master, 4096)
    except BlockingIOError:
        time.sleep(0.01)
        continue
    except OSError:
        break
    if not chunk:
        break
    output.extend(chunk)
    if not answered and b"\x1b[?2027$p" in output:
        # Tell the form that the terminal supports the Unicode mode, so that the form sets it.
        answered = True
        os.write(master, b"\x1b[?2027;2$y")
    if not told and req["wait_for"].encode() in output and b"\x1b[?2027h" in output:
        told = True
        os.write(ready_w, b"1")
os.close(ready_w)
result = json.loads(os.read(result_r, 65536))
os.waitpid(leader, 0)
result["output"] = output.decode("utf-8", errors="replace")
print(json.dumps(result))
`

// formResult is what formRunnerScript reports.
type formResult struct {
	Opened   bool   `json:"opened"`
	Code     int    `json:"code"`
	Restored bool   `json:"restored"`
	Output   string `json:"output"`
	Error    string `json:"error"`
}

func runFormAndSignalTwice(t *testing.T, request []byte) (result formResult) {
	t.Helper()
	runner := exec.CommandContext(t.Context(), "python3", "-c", formRunnerScript, string(request)) // #nosec G204 -- test helper executes built dist binary via Python stdlib pty
	var runnerErrors bytes.Buffer
	runner.Stderr = &runnerErrors
	raw, err := runner.Output()
	if err != nil {
		t.Fatalf("run form: %v\n%s", err, runnerErrors.String())
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	return result
}

func TestBlackbox_FormEndedBySecondSignal_RestoresTheTerminalAndSavesNothing(t *testing.T) {
	// Given: a comment form with a draft
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	dir, ticketID, _, _ := seedBlackboxWorkspace(t, nitpickingBin, nitBin)
	request, err := json.Marshal(map[string]any{
		"args":     []string{nitpickingBin, "comment", "add", ticketID, "--interactive", "--body", "unfinished draft", "--author", "alice"},
		"cwd":      dir,
		"wait_for": "unfinished",
	})
	if err != nil {
		t.Fatalf("given request: %v", err)
	}

	// When: a second signal arrives before the form has closed. The form can be faster, so this is
	// repeated until the output shows that the process restored the terminal itself. It resets the
	// keyboard modes in the opposite order from the form.
	const forcedReset = "\x1b[<1u\x1b[>4m"
	const maxAttempts = 20
	var result formResult
	for range maxAttempts {
		result = runFormAndSignalTwice(t, request)
		if !result.Opened || result.Error != "" || strings.Contains(result.Output, forcedReset) {
			break
		}
	}
	_, shown, _ := runCLI(t, nitBin, dir, "", "ticket", "show", ticketID, "--include-comments")

	// Then: Python reports a process ended by signal N as -N
	if !result.Opened || result.Error != "" {
		t.Fatalf("expected the form to open, got error %q and output %q", result.Error, result.Output)
	}
	if !strings.Contains(result.Output, forcedReset) {
		t.Fatalf("the process did not restore the terminal itself in %d attempts, last output %q", maxAttempts, result.Output)
	}
	if want := -int(syscall.SIGTERM); result.Code != want {
		t.Errorf("exit status = %d, want %d", result.Code, want)
	}
	if !result.Restored {
		t.Error("the terminal was left in raw mode")
	}
	// The form may have reset some modes as well, but it cannot be relied on to finish.
	ownReset := result.Output[strings.LastIndex(result.Output, forcedReset):]
	for _, mode := range []struct{ name, set, reset string }{
		{name: "hidden cursor", set: "\x1b[?25l", reset: "\x1b[?25h"},
		{name: "bracketed paste", set: "\x1b[?2004h", reset: "\x1b[?2004l"},
		{name: "focus events", set: "\x1b[?1004h", reset: "\x1b[?1004l"},
		{name: "Unicode widths", set: "\x1b[?2027h", reset: "\x1b[?2027l"},
	} {
		if !strings.Contains(result.Output, mode.set) {
			t.Errorf("the form did not set %s, so its reset is untested", mode.name)
		}
		if !strings.Contains(ownReset, mode.reset) {
			t.Errorf("the process did not reset %s", mode.name)
		}
	}
	if !strings.Contains(shown, ticketID) || strings.Contains(shown, "unfinished draft") {
		t.Errorf("expected the ticket without the draft, got %s", shown)
	}
}
