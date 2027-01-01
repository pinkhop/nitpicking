package nit_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/nit"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

type errReader struct{}

func (errReader) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func TestNit_Stdin_TicketUpdate_AbsentNullEmptyAndErrors(t *testing.T) {
	t.Parallel()

	t.Run("absent fields leave request pointers nil and ParentSet false", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, _, errOut := runNitStub(t, stub, `{"title":"Updated"}`, false, nil, "ticket", "update", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("unexpected error: code=%d err=%q", code, errOut)
		}
		req := stub.ticketUpdateReq
		if req.Title == nil || *req.Title != "Updated" {
			t.Fatalf("expected Title=Updated, got %v", req.Title)
		}
		if req.Description != nil || req.AcceptanceCriteria != nil || req.Priority != nil || req.ParentSet || req.Parent != nil {
			t.Fatalf("expected all omitted fields to remain nil/unset, got %+v", req)
		}
	})

	t.Run("null description, acceptance_criteria, and parent clear fields", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, _, errOut := runNitStub(t, stub,
			`{"description":null,"acceptance_criteria":null,"parent":null}`,
			false, nil, "ticket", "update", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("unexpected error: code=%d err=%q", code, errOut)
		}
		req := stub.ticketUpdateReq
		if req.Description == nil || *req.Description != "" {
			t.Fatalf("expected non-nil empty Description, got %v", req.Description)
		}
		if req.AcceptanceCriteria == nil || *req.AcceptanceCriteria != "" {
			t.Fatalf("expected non-nil empty AcceptanceCriteria, got %v", req.AcceptanceCriteria)
		}
		if !req.ParentSet || req.Parent != nil {
			t.Fatalf("expected ParentSet=true and Parent=nil, got ParentSet=%v Parent=%v", req.ParentSet, req.Parent)
		}
	})

	t.Run("empty string description and acceptance_criteria are non-nil empty", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, _, errOut := runNitStub(t, stub,
			`{"description":"","acceptance_criteria":""}`,
			false, nil, "ticket", "update", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("unexpected error: code=%d err=%q", code, errOut)
		}
		req := stub.ticketUpdateReq
		if req.Description == nil || *req.Description != "" {
			t.Fatalf("expected non-nil empty Description, got %v", req.Description)
		}
		if req.AcceptanceCriteria == nil || *req.AcceptanceCriteria != "" {
			t.Fatalf("expected non-nil empty AcceptanceCriteria, got %v", req.AcceptanceCriteria)
		}
		if req.ParentSet {
			t.Fatalf("expected ParentSet=false when omitted")
		}
	})

	t.Run("empty string title is forwarded as non-nil empty", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, _, errOut := runNitStub(t, stub, `{"title":""}`, false, nil, "ticket", "update", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.ticketUpdateReq.Title == nil || *stub.ticketUpdateReq.Title != "" {
			t.Fatalf("expected empty title forwarded, got code=%d err=%q req=%+v", code, errOut, stub.ticketUpdateReq)
		}
	})

	t.Run("empty string parent is forwarded as ParentSet with non-nil empty", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, _, errOut := runNitStub(t, stub, `{"parent":""}`, false, nil, "ticket", "update", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || !stub.ticketUpdateReq.ParentSet || stub.ticketUpdateReq.Parent == nil || *stub.ticketUpdateReq.Parent != "" {
			t.Fatalf("expected empty parent forwarded, got code=%d err=%q req=%+v", code, errOut, stub.ticketUpdateReq)
		}
	})

	t.Run("empty string title is rejected by core service with exit 2", func(t *testing.T) {
		t.Parallel()

		// Given
		mem := memory.NewStore()
		mem.SeedDir("/repo")
		svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}, cryptoRNG{})
		sh := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
		if _, err := svc.WorkspaceInit(t.Context(), sh, "APP"); err != nil {
			t.Fatalf("init: %v", err)
		}
		cr, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Base"})
		if err != nil {
			t.Fatalf("create: %v", err)
		}

		// When
		cEmptyTitle, oEmptyTitle, eEmptyTitle := runNit(t, svc, `{"title":""}`, false, "ticket", "update", cr.TicketID, "--author", "agent-1")

		// Then
		assertNitError(t, cEmptyTitle, oEmptyTitle, eEmptyTitle, 2, "validation_error")
	})

	t.Run("rejects invalid ticket update stdin payloads", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name     string
			stdin    string
			stdinTTY bool
			wantHint bool
		}{
			{name: "empty patch", stdin: `{}`},
			{name: "null title", stdin: `{"title":null}`},
			{name: "null priority", stdin: `{"priority":null}`},
			{name: "unknown key", stdin: `{"title":"Ok","extra":1}`},
			{name: "duplicate key", stdin: `{"title":"One","title":"Two"}`},
			{name: "wrong type title int", stdin: `{"title":123}`},
			{name: "wrong type description bool", stdin: `{"description":true}`},
			{name: "wrong type acceptance_criteria array", stdin: `{"acceptance_criteria":[]}`},
			{name: "wrong type parent object", stdin: `{"parent":{}}`},
			{name: "invalid priority", stdin: `{"priority":"P9"}`},
			{name: "invalid JSON syntax", stdin: `{"title":`},
			{name: "non-object array", stdin: `["title"]`},
			{name: "non-object null", stdin: `null`},
			{name: "trailing JSON token", stdin: `{"title":"Ok"}{}`},
			{name: "invalid UTF-8", stdin: "{\"title\":\"bad\xff\"}"},
			{name: "empty stdin", stdin: "", wantHint: true},
			{name: "whitespace stdin", stdin: "  \n\t ", wantHint: true},
			{name: "TTY stdin", stdin: "", stdinTTY: true, wantHint: true},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubTicketService{}

				// When
				code, out, errOut := runNitStub(t, stub, tc.stdin, tc.stdinTTY, nil, "ticket", "update", "APP-aaaaaa", "--author", "agent-1")

				// Then
				env := assertNitError(t, code, out, errOut, 2, "validation_error")
				if stub.calledMethod != "" {
					t.Fatalf("service must not be called on invalid stdin, called %s", stub.calledMethod)
				}
				if tc.wantHint {
					h, ok := env["hint"].(string)
					if !ok || h == "" {
						t.Fatalf("expected non-empty hint, got %v", env)
					}
				}
			})
		}
	})

	t.Run("stdin read error maps to exit 1 storage_error", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}
		var outBuf, errBuf bytes.Buffer
		streams := shared.IOStreams{Stdin: errReader{}, Stdout: &outBuf, Stderr: &errBuf}

		// When
		code := nit.Run(t.Context(), stub, cryptoRNG{}, streams, func(string) string { return "" }, "/work",
			[]string{"nit", "ticket", "update", "APP-aaaaaa", "--author", "agent-1"})

		// Then
		assertNitError(t, code, outBuf.String(), errBuf.String(), 1, "storage_error")
	})
}

func TestNit_Stdin_CommentAdd_AbsentNullEmptyAndErrors(t *testing.T) {
	t.Parallel()

	t.Run("valid body", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{commentAddRes: core.CommentAddResult{CommentID: "APP-aaaaaa-c000001", CreatedAtMS: 1000}}

		// When
		code, _, errOut := runNitStub(t, stub, `{"body":"Progress note"}`, false, nil, "comment", "add", "--ticket", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.bodyArg != "Progress note" {
			t.Fatalf("unexpected: code=%d err=%q body=%q", code, errOut, stub.bodyArg)
		}
	})

	t.Run("empty body is forwarded distinctly from absent or null", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, _, errOut := runNitStub(t, stub, `{"body":""}`, false, nil, "comment", "add", "--ticket", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "CommentAdd" || stub.bodyArg != "" {
			t.Fatalf("unexpected: code=%d err=%q method=%s body=%q", code, errOut, stub.calledMethod, stub.bodyArg)
		}
	})

	t.Run("empty body is rejected by core service with exit 2", func(t *testing.T) {
		t.Parallel()

		// Given
		mem := memory.NewStore()
		mem.SeedDir("/repo")
		svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Now()}, cryptoRNG{})
		sh := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
		if _, err := svc.WorkspaceInit(t.Context(), sh, "APP"); err != nil {
			t.Fatalf("init: %v", err)
		}
		cr, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Base"})
		if err != nil {
			t.Fatalf("create: %v", err)
		}

		// When
		c, o, e := runNit(t, svc, `{"body":""}`, false, "comment", "add", "--ticket", cr.TicketID, "--author", "agent-1")

		// Then
		assertNitError(t, c, o, e, 2, "validation_error")
	})

	t.Run("rejects absent, null, unknown, duplicate, wrong-type, and empty/TTY stdin", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name     string
			stdin    string
			stdinTTY bool
			wantHint bool
		}{
			{name: "absent body", stdin: `{}`},
			{name: "null body", stdin: `{"body":null}`},
			{name: "unknown key", stdin: `{"body":"ok","extra":"x"}`},
			{name: "duplicate key", stdin: `{"body":"a","body":"b"}`},
			{name: "wrong type int", stdin: `{"body":42}`},
			{name: "wrong type object", stdin: `{"body":{}}`},
			{name: "non-object", stdin: `["ok"]`},
			{name: "trailing data", stdin: `{"body":"ok"} 123`},
			{name: "invalid UTF-8", stdin: "{\"body\":\"\xff\"}"},
			{name: "empty stdin", stdin: "", wantHint: true},
			{name: "TTY stdin", stdin: "", stdinTTY: true, wantHint: true},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubTicketService{}

				// When
				code, out, errOut := runNitStub(t, stub, tc.stdin, tc.stdinTTY, nil, "comment", "add", "--ticket", "APP-aaaaaa", "--author", "agent-1")

				// Then
				env := assertNitError(t, code, out, errOut, 2, "validation_error")
				if stub.calledMethod != "" {
					t.Fatalf("service must not be called, called %s", stub.calledMethod)
				}
				if tc.wantHint {
					h, ok := env["hint"].(string)
					if !ok || h == "" {
						t.Fatalf("expected non-empty hint, got %v", env)
					}
					if !strings.Contains(h, "nit comment add PRJ-aaaaaa") || strings.Contains(h, "--ticket") {
						t.Fatalf("expected positional hint without --ticket, got %q", h)
					}
				}
			})
		}
	})
}

func TestNit_Stdin_TicketCreateAndStateClose_AndNonStdinCommands(t *testing.T) {
	t.Parallel()

	t.Run("ticket create distinguishes absent, null, and empty optional fields", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketCreateRes: core.TicketCreateResult{TicketID: "APP-111111", CreatedAtMS: 1000}}

		// When
		code, _, errOut := runNitStub(t, stub,
			`{"title":"T","description":null,"acceptance_criteria":"","parent":null,"labels":{"Env":"prod"}}`,
			false, nil, "ticket", "create", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.ticketCreateReq.Description != "" || stub.ticketCreateReq.AcceptanceCriteria != "" || stub.ticketCreateReq.Parent != nil || len(stub.ticketCreateReq.Labels) != 1 {
			t.Fatalf("unexpected request: code=%d err=%q req=%+v", code, errOut, stub.ticketCreateReq)
		}
	})

	t.Run("ticket create rejects invalid stdin cases", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name  string
			stdin string
		}{
			{name: "missing title", stdin: `{}`},
			{name: "null title", stdin: `{"title":null}`},
			{name: "empty parent", stdin: `{"title":"T","parent":""}`},
			{name: "null labels", stdin: `{"title":"T","labels":null}`},
			{name: "non-object labels", stdin: `{"title":"T","labels":["a"]}`},
			{name: "non-string label value", stdin: `{"title":"T","labels":{"a":1}}`},
			{name: "case-insensitive duplicate label key", stdin: `{"title":"T","labels":{"Env":"a","env":"b"}}`},
			{name: "exact duplicate label key", stdin: `{"title":"T","labels":{"env":"a","env":"b"}}`},
			{name: "unknown key", stdin: `{"title":"T","unknown":true}`},
			{name: "invalid priority", stdin: `{"title":"T","priority":"P9"}`},
			{name: "wrong type state", stdin: `{"title":"T","state":1}`},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubTicketService{}

				// When
				code, out, errOut := runNitStub(t, stub, tc.stdin, false, nil, "ticket", "create", "--author", "agent-1")

				// Then
				assertNitError(t, code, out, errOut, 2, "validation_error")
			})
		}
	})

	t.Run("state close rejects missing, null, unknown, duplicate, and empty stdin", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name     string
			stdin    string
			stdinTTY bool
		}{
			{name: "missing closing_reason", stdin: `{}`},
			{name: "null closing_reason", stdin: `{"closing_reason":null}`},
			{name: "unknown key", stdin: `{"closing_reason":"done","extra":1}`},
			{name: "duplicate key", stdin: `{"closing_reason":"a","closing_reason":"b"}`},
			{name: "wrong type", stdin: `{"closing_reason":123}`},
			{name: "TTY stdin", stdin: "", stdinTTY: true},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubTicketService{}

				// When
				code, out, errOut := runNitStub(t, stub, tc.stdin, tc.stdinTTY, nil, "state", "close", "APP-aaaaaa", "--author", "agent-1")

				// Then
				assertNitError(t, code, out, errOut, 2, "validation_error")
			})
		}
	})

	t.Run("non-stdin command ignores stdin", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}
		var outBuf, errBuf bytes.Buffer
		streams := shared.IOStreams{Stdin: errReader{}, Stdout: &outBuf, Stderr: &errBuf}

		// When
		code := nit.Run(t.Context(), stub, cryptoRNG{}, streams, func(string) string { return "" }, "/work", []string{"nit", "ready"})

		// Then
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("expected ready to ignore stdin, got code=%d stderr=%q", code, errBuf.String())
		}
	})
}
