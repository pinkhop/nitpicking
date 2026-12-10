package np_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/np"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestIO_StdinTTYAndWhitespaceErrorsWithHint(t *testing.T) {
	t.Parallel()

	app := newMemApp(t, nil)
	if err := app.Init(t.Context(), "/", "APP"); err != nil {
		t.Fatalf("Init: %v", err)
	}

	t.Run("tty_fails_immediately_with_hint", func(t *testing.T) {
		t.Parallel()
		// Given:
		var stdout, stderr bytes.Buffer
		rt := np.Runtime{
			App:        memAppBridge{app: app},
			Stdin:      strings.NewReader(`{"title":"Ignored"}`),
			StdinIsTTY: true,
			Stdout:     &stdout,
			Stderr:     &stderr,
			Getenv:     func(k string) string { return map[string]string{"NP_AUTHOR": "agent-1"}[k] },
			Getwd:      func() (string, error) { return "/", nil },
		}
		// When:
		code := np.Run(t.Context(), rt, []string{"np", "ticket", "create"})
		// Then:
		if code != 2 || stdout.Len() != 0 {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		errObj := decodeJSONObject(t, stderr.String())
		if errObj["category"] != "validation_error" || errObj["hint"] == "" {
			t.Fatalf("expected validation_error with hint, got: %v", errObj)
		}
	})

	t.Run("whitespace_only_stdin_fails_with_hint", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/",
			map[string]string{"NP_AUTHOR": "agent-1"}, "  \n\t ", "ticket", "create")
		// Then:
		if code != 2 || stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		errObj := decodeJSONObject(t, stderr)
		if errObj["category"] != "validation_error" || errObj["hint"] == "" {
			t.Fatalf("expected validation_error with hint, got: %v", errObj)
		}
	})
}

func TestIO_StdinSchemaAndUTF8ValidationBeforeDiscovery(t *testing.T) {
	t.Parallel()

	// Given: no workspace exists at /empty
	app := newMemApp(t, nil)
	env := map[string]string{"NP_AUTHOR": "agent-1"}

	cases := []struct {
		name  string
		stdin string
		args  []string
	}{
		{name: "unknown_field", stdin: `{"title":"Valid","assignee":"alice"}`, args: []string{"ticket", "create"}},
		{name: "non_object_array", stdin: `[{"title":"Valid"}]`, args: []string{"ticket", "create"}},
		{name: "invalid_utf8", stdin: "{\"title\":\"bad\xff\"}", args: []string{"ticket", "create"}},
		{name: "trailing_json", stdin: `{"title":"Valid"}{"extra":1}`, args: []string{"ticket", "create"}},
		{name: "duplicate_case_insensitive_labels", stdin: `{"title":"Valid","labels":{"Env":"a","env":"b"}}`, args: []string{"ticket", "create"}},
		{name: "null_title_on_create", stdin: `{"title":null}`, args: []string{"ticket", "create"}},
		{name: "closed_state_on_create", stdin: `{"title":"Valid","state":"closed"}`, args: []string{"ticket", "create"}},
		{name: "empty_patch_on_update", stdin: `{}`, args: []string{"ticket", "update", "APP-a1b2c"}},
		{name: "null_priority_on_update", stdin: `{"priority":null}`, args: []string{"ticket", "update", "APP-a1b2c"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given/When:
			code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", env, tc.stdin, tc.args...)
			// Then: validation_error (exit 2) before workspace discovery (which would exit 3)
			if code != 2 || stdout != "" {
				t.Fatalf("got code=%d stdout=%q stderr=%q, want 2", code, stdout, stderr)
			}
			errObj := decodeJSONObject(t, stderr)
			if errObj["category"] != "validation_error" {
				t.Fatalf("unexpected error: %v", errObj)
			}
		})
	}

	t.Run("invalid_utf8_in_cli_args", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		code, _, stderr := runCLI(t, memAppBridge{app: app}, "/empty", nil, "", "author", "--seed", "bad\xff")
		// Then:
		if code != 2 {
			t.Fatalf("got code=%d, want 2 (stderr=%s)", code, stderr)
		}
	})
}

func TestIO_PostCommitStdoutFailureExitsOne(t *testing.T) {
	t.Parallel()

	// Given: real memory workspace initialized at /
	app := newMemApp(t, nil)
	if err := app.Init(t.Context(), "/", "APP"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	var stderr bytes.Buffer
	rt := np.Runtime{
		App:    memAppBridge{app: app},
		Stdin:  strings.NewReader(`{"title":"Persisted despite broken stdout"}`),
		Stdout: failingWriter{},
		Stderr: &stderr,
		Getenv: func(k string) string { return map[string]string{"NP_AUTHOR": "agent-1"}[k] },
		Getwd:  func() (string, error) { return "/", nil },
	}

	// When:
	code := np.Run(t.Context(), rt, []string{"np", "ticket", "create"})

	// Then: exit 1 with storage_error on stderr, and ticket was persisted
	if code != 1 {
		t.Fatalf("got code=%d, want 1", code)
	}
	errObj := decodeJSONObject(t, stderr.String())
	if errObj["category"] != "storage_error" {
		t.Fatalf("unexpected stderr: %v", errObj)
	}
	ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = ws.Close() }()
	list, err := ws.ListTickets(context.Background(), nitpicking.ListTicketsFilter{})
	if err != nil || len(list) != 1 || list[0].Title != "Persisted despite broken stdout" {
		t.Fatalf("expected committed ticket, got list=%v err=%v", list, err)
	}
}

func TestIO_HTMLCharactersNotEscaped(t *testing.T) {
	t.Parallel()

	// Given:
	app := newMemApp(t, nil)
	if err := app.Init(t.Context(), "/", "APP"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = ws.Close() }()
	created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title:  "Check a < b && c > d",
		Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket: %v", err)
	}

	// When:
	code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "", "ticket", "show", created.Ticket.ID)

	// Then:
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	if strings.Contains(stdout, `\u003c`) || strings.Contains(stdout, `\u0026`) {
		t.Fatalf("stdout escaped HTML characters: %s", stdout)
	}
}
