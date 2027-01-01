//go:build blackbox && !windows

package blackbox_test

import (
	"bytes"
	"encoding/json/v2"
	"os/exec"
	"strings"
	"testing"
)

const ptyRunnerScript = `
import json
import os
import pty
import re
import select
import subprocess
import sys
import time

req = json.loads(sys.argv[1])
bin_path = req["bin"]
cwd = req["cwd"]
args = req["args"]
piped_stdin = req["stdin"].encode("utf-8")
mode = req["mode"]
timeout_s = 15.0

def make_reply(code, mode):
    if mode == "exact":
        return (code + "\n").encode("utf-8")
    if mode == "lower_no_hyphen":
        return ("  " + code.lower().replace("-", "") + "\t\n").encode("utf-8")
    if mode == "subst_i_o":
        s = code.replace("1", "I").replace("0", "O")
        return (s + "\n").encode("utf-8")
    if mode == "mismatch":
        bad = "0000" if code.lower() != "0000" else "1111"
        return (bad + "\n").encode("utf-8")
    if mode == "empty":
        return b"\n"
    if mode == "eof":
        return b"\x04"
    if mode == "ctrl_c":
        return b"\x03"
    raise ValueError("unknown mode: " + mode)

if mode == "no_ctty":
    proc = subprocess.Popen(
        [bin_path] + args,
        cwd=cwd,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        preexec_fn=os.setsid,
    )
    out_b, err_b = proc.communicate(input=piped_stdin, timeout=timeout_s)
    print(json.dumps({
        "code": proc.returncode,
        "stdout": out_b.decode("utf-8", errors="replace"),
        "stderr": err_b.decode("utf-8", errors="replace"),
        "tty": "",
        "prompted": False,
        "challenge_code": "",
    }))
    sys.exit(0)

in_r, in_w = os.pipe()
out_r, out_w = os.pipe()
err_r, err_w = os.pipe()

pid, master_fd = pty.fork()
if pid == 0:
    try:
        # Keep one inheritable fd to the slave PTY so Darwin does not revoke
        # /dev/tty when stdin, stdout, and stderr are all redirected to pipes.
        keep_fd = os.dup(0)
        os.set_inheritable(keep_fd, True)
        os.dup2(in_r, 0)
        os.dup2(out_w, 1)
        os.dup2(err_w, 2)
        for fd in (in_r, in_w, out_r, out_w, err_r, err_w):
            os.close(fd)
        os.chdir(cwd)
        os.execv(bin_path, [bin_path] + args)
    except Exception as exc:
        os.write(2, (str(exc) + "\n").encode("utf-8"))
        os._exit(127)

os.close(in_r)
os.close(out_w)
os.close(err_w)

if piped_stdin:
    os.write(in_w, piped_stdin)
os.close(in_w)

out_chunks = []
err_chunks = []
tty_buf = bytearray()
replied = False
prompted = False
challenge_code = ""

open_fds = {
    master_fd: "tty",
    out_r: "out",
    err_r: "err",
}

deadline = time.monotonic() + timeout_s
try:
    while open_fds:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            os.kill(pid, 9)
            raise TimeoutError("timed out waiting for subprocess")
        readable, _, _ = select.select(list(open_fds.keys()), [], [], min(0.2, remaining))
        for fd in readable:
            kind = open_fds[fd]
            try:
                chunk = os.read(fd, 4096)
            except OSError:
                chunk = b""
            if not chunk:
                del open_fds[fd]
                continue
            if kind == "out":
                out_chunks.append(chunk)
            elif kind == "err":
                err_chunks.append(chunk)
            elif kind == "tty":
                tty_buf.extend(chunk)
                if not replied:
                    text = tty_buf.decode("utf-8", errors="replace")
                    clean_text = re.sub(r"\x1b\[[0-9;]*[A-Za-z]", "", text)
                    m = re.search(r"Type ([0-9A-Za-z]+) to confirm[^:]*: ", clean_text)
                    if m:
                        prompted = True
                        challenge_code = m.group(1)
                        os.write(master_fd, make_reply(challenge_code, mode))
                        replied = True
    _, status = os.waitpid(pid, 0)
    rc = os.waitstatus_to_exitcode(status)
finally:
    for fd in (master_fd, out_r, err_r):
        try:
            os.close(fd)
        except OSError:
            pass

print(json.dumps({
    "code": rc,
    "stdout": b"".join(out_chunks).decode("utf-8", errors="replace"),
    "stderr": b"".join(err_chunks).decode("utf-8", errors="replace"),
    "tty": tty_buf.decode("utf-8", errors="replace"),
    "prompted": prompted,
    "challenge_code": challenge_code,
}))
`

type ptyResult struct {
	Code          int    `json:"code"`
	Stdout        string `json:"stdout"`
	Stderr        string `json:"stderr"`
	TTY           string `json:"tty"`
	Prompted      bool   `json:"prompted"`
	ChallengeCode string `json:"challenge_code"`
}

func runCLIWithPTYMode(t *testing.T, bin, cwd, pipedStdin, mode string, args ...string) ptyResult {
	t.Helper()
	reqBytes, err := json.Marshal(map[string]any{
		"bin":   bin,
		"cwd":   cwd,
		"stdin": pipedStdin,
		"mode":  mode,
		"args":  args,
	})
	if err != nil {
		t.Fatalf("marshal PTY request: %v", err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatalf("this test needs python3 on PATH to run the CLI in a pseudoterminal: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), python, "-c", ptyRunnerScript, string(reqBytes)) // #nosec G204 -- test helper executes built dist binary via Python stdlib pty
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("pty runner failed (%s %v mode=%s): %v\nstdout: %s\nstderr: %s",
			bin, args, mode, err, outBuf.String(), errBuf.String())
	}
	var res ptyResult
	if err := json.Unmarshal(outBuf.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal PTY result: %v (raw: %q stderr: %q)", err, outBuf.String(), errBuf.String())
	}
	return res
}

func runCLIWithoutTTY(t *testing.T, bin, cwd, pipedStdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	res := runCLIWithPTYMode(t, bin, cwd, pipedStdin, "no_ctty", args...)
	return res.Code, res.Stdout, res.Stderr
}

func runCLIConfirmed(t *testing.T, bin, cwd, pipedStdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	res := runCLIWithPTYMode(t, bin, cwd, pipedStdin, "exact", args...)
	if !res.Prompted && res.Code == 0 {
		t.Fatalf("expected %v to prompt controlling terminal before succeeding, tty=%q", args, res.TTY)
	}
	if !strings.Contains(res.TTY, "Type ") && res.Code == 0 {
		t.Fatalf("expected challenge prompt on controlling terminal for %v", args)
	}
	return res.Code, res.Stdout, res.Stderr
}
