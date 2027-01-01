package nitpicking_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/driving/nitpicking"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// runNPInAccessibleForm runs args with stdin and stderr reported as terminals and with forms in
// accessible mode, which prompts line by line and reads answers from stdin.
func runNPInAccessibleForm(t *testing.T, svc nitpicking.Service, answers string, args ...string) (int, string, string) {
	t.Helper()
	env := func(k string) string {
		if k == "ACCESSIBLE" {
			return "1"
		}
		return ""
	}
	var outBuf, errBuf bytes.Buffer
	streams := shared.IOStreams{
		Stdin:       strings.NewReader(answers),
		Stdout:      &outBuf,
		Stderr:      &errBuf,
		StdinIsTTY:  true,
		StderrIsTTY: true,
	}
	now := fixedClock{time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}
	code := nitpicking.RunWithTerminalOpener(t.Context(), svc, now, cryptoRNG{}, streams, env, "/work", append([]string{"nitpicking"}, args...), noTTYOpener(t))
	return code, outBuf.String(), errBuf.String()
}

func TestInteractiveForms_HostileTicketID_FailBeforePrompting(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		command []string
	}{
		{"state close", []string{"state", "close"}},
		{"comment add", []string{"comment", "add"}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			hostileID := "APP-aaaaaa\x1b]52;c;AAAA\x07\u202E"
			stub := &stubService{}
			args := append(tc.command, hostileID, "--interactive", "--author", "alice")

			// When
			code, out, errOut := runNPInAccessibleForm(t, stub, "text\ny\n", args...)

			// Then
			if code != 2 || out != "" {
				t.Errorf("expected validation_error with empty stdout, got code=%d out=%q", code, out)
			}
			if stub.calledMethod != "" {
				t.Errorf("expected no service call, got %s", stub.calledMethod)
			}
			if !strings.HasPrefix(errOut, "error[validation_error]: ticket ID ") {
				t.Errorf("expected the ticket ID error and no prompt, got %q", errOut)
			}
			if strings.ContainsAny(errOut, "\x1b\x07\u202E") {
				t.Errorf("expected no raw control characters on stderr, got %q", errOut)
			}
		})
	}
}

func TestInteractiveForms_LenientTicketID_PromptShowsCanonicalID(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		command    []string
		wantPrompt string
	}{
		{"state close", []string{"state", "close"}, "Closing reason for APP-aaaa10"},
		{"comment add", []string{"comment", "add"}, "Comment for APP-aaaa10"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			args := append(tc.command, "APP-AAAAIO", "--interactive", "--author", "alice")

			// When
			_, _, errOut := runNPInAccessibleForm(t, &stubService{}, "text\ny\n", args...)

			// Then
			if !strings.Contains(errOut, tc.wantPrompt) {
				t.Errorf("expected prompt %q, got %q", tc.wantPrompt, errOut)
			}
		})
	}
}

func TestTicketUpdateForm_AccessibleModeWithHiddenCharacters_PromptShowsNote(t *testing.T) {
	t.Parallel()

	// Given
	ticket := sampleTicket()
	ticket.Title = "title \u202Eone"
	ticket.Description = "plain\ndescription \u202Etwo"
	stub := &stubService{ticketView: ticket}

	// When
	_, _, errOut := runNPInAccessibleForm(t, stub, "new title\n", "ticket", "update", "APP-aaaaaa", "--interactive", "--author", "alice")

	// Then
	for _, want := range []string{
		`Contains hidden control characters: title \u202eone`,
		`Contains hidden control characters: line 2: description \u202etwo`,
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("expected %q in prompts, got %q", want, errOut)
		}
	}
	if strings.ContainsRune(errOut, '\u202E') {
		t.Errorf("expected no raw override in prompts, got %q", errOut)
	}
	if got := stub.ticketUpdateReq.Description; got == nil || *got != ticket.Description {
		t.Errorf("expected the stored description to be submitted unchanged, got %v", got)
	}
}
