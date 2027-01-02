package nit_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nit"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

type stubTicketService struct {
	calledMethod string
	shared       core.SharedOptions
	rawID        string
	includeBool  bool
	expandMode   core.ExpandMode
	dryRun       bool
	checkID      string
	token        core.OptionalToken
	labelArg     string
	bodyArg      string

	ticketCreateReq  core.TicketCreateRequest
	ticketUpdateReq  core.TicketUpdateRequest
	stateCloseReq    core.StateCloseRequest
	stateDeferReq    core.StateDeferRequest
	stateUndeferReq  core.StateUndeferRequest
	claimListReq     core.ClaimListRequest
	claimAcquireReq  core.ClaimAcquireRequest
	claimNextReq     core.ClaimNextRequest
	readyReq         core.ReadyRequest
	queryListReq     core.QueryListRequest
	queryBlockedReq  core.QueryBlockedRequest
	queryClosableReq core.QueryClosableRequest
	labelListReq     core.LabelListRequest
	querySearchReq   core.QuerySearchRequest
	relMutateReq     core.RelMutateRequest
	commentSearchReq core.CommentSearchRequest

	err               error
	ticketViews       []*core.TicketView
	ticketView        *core.TicketView
	ticketCreateRes   core.TicketCreateResult
	ticketUpdateRes   core.TicketUpdateResult
	historyEntries    []crdt.HistoryEntry
	progressRes       core.TicketProgressResult
	stateRes          core.StateTransitionResult
	claimReceipt      core.ClaimReceipt
	claimReleaseID    string
	querySearchHits   []core.QuerySearchHit
	tallyRes          core.TallyResult
	relMutateRes      core.RelMutateResult
	relSummaryRes     core.RelSummaryResult
	relGraphRes       core.RelGraphResult
	relTreeRes        core.RelTreeResult
	labelPropagateRes core.LabelPropagateResult
	labelGroups       []core.LabelListGroup
	commentAddRes     core.CommentAddResult
	commentMatch      core.CommentMatch
	commentMatches    []core.CommentMatch
	workspaceInfo     core.WorkspaceInfo
	doctorReport      core.DoctorReport
	fixResult         core.FixResult
}

func (s *stubTicketService) Ready(_ context.Context, req core.ReadyRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.readyReq = "Ready", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubTicketService) TicketCreate(_ context.Context, req core.TicketCreateRequest) (core.TicketCreateResult, error) {
	s.calledMethod, s.shared, s.ticketCreateReq = "TicketCreate", req.Shared, req
	return s.ticketCreateRes, s.err
}

func (s *stubTicketService) TicketShow(_ context.Context, sh core.SharedOptions, rawTicketID string) (*core.TicketView, error) {
	s.calledMethod, s.shared, s.rawID = "TicketShow", sh, rawTicketID
	return s.ticketView, s.err
}

func (s *stubTicketService) TicketUpdate(_ context.Context, req core.TicketUpdateRequest) (core.TicketUpdateResult, error) {
	s.calledMethod, s.shared, s.ticketUpdateReq = "TicketUpdate", req.Shared, req
	return s.ticketUpdateRes, s.err
}

func (s *stubTicketService) TicketHistory(_ context.Context, sh core.SharedOptions, rawTicketID string) ([]crdt.HistoryEntry, error) {
	s.calledMethod, s.shared, s.rawID = "TicketHistory", sh, rawTicketID
	return s.historyEntries, s.err
}

func (s *stubTicketService) TicketProgress(_ context.Context, sh core.SharedOptions, rawTicketID string) (core.TicketProgressResult, error) {
	s.calledMethod, s.shared, s.rawID = "TicketProgress", sh, rawTicketID
	return s.progressRes, s.err
}

func (s *stubTicketService) StateClose(_ context.Context, req core.StateCloseRequest) (core.StateTransitionResult, error) {
	s.calledMethod, s.shared, s.stateCloseReq = "StateClose", req.Shared, req
	return s.stateRes, s.err
}

func (s *stubTicketService) StateDefer(_ context.Context, req core.StateDeferRequest) (core.StateTransitionResult, error) {
	s.calledMethod, s.shared, s.stateDeferReq = "StateDefer", req.Shared, req
	return s.stateRes, s.err
}

func (s *stubTicketService) StateUndefer(_ context.Context, req core.StateUndeferRequest) (core.StateTransitionResult, error) {
	s.calledMethod, s.shared, s.stateUndeferReq = "StateUndefer", req.Shared, req
	return s.stateRes, s.err
}

func (s *stubTicketService) ClaimList(_ context.Context, req core.ClaimListRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.claimListReq = "ClaimList", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubTicketService) ClaimAcquire(_ context.Context, req core.ClaimAcquireRequest) (core.ClaimReceipt, error) {
	s.calledMethod, s.shared, s.claimAcquireReq = "ClaimAcquire", req.Shared, req
	return s.claimReceipt, s.err
}

func (s *stubTicketService) ClaimNext(_ context.Context, req core.ClaimNextRequest) (core.ClaimReceipt, error) {
	s.calledMethod, s.shared, s.claimNextReq = "ClaimNext", req.Shared, req
	return s.claimReceipt, s.err
}

func (s *stubTicketService) ClaimRelease(_ context.Context, sh core.SharedOptions, rawTicketID string, token core.OptionalToken) (string, error) {
	s.calledMethod, s.shared, s.rawID, s.token = "ClaimRelease", sh, rawTicketID, token
	return s.claimReleaseID, s.err
}

func (s *stubTicketService) QueryList(_ context.Context, req core.QueryListRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.queryListReq = "QueryList", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubTicketService) QueryBlocked(_ context.Context, req core.QueryBlockedRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.queryBlockedReq = "QueryBlocked", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubTicketService) QueryClosable(_ context.Context, req core.QueryClosableRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.queryClosableReq = "QueryClosable", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubTicketService) QuerySearch(_ context.Context, req core.QuerySearchRequest) ([]core.QuerySearchHit, error) {
	s.calledMethod, s.shared, s.querySearchReq = "QuerySearch", req.Shared, req
	return s.querySearchHits, s.err
}

func (s *stubTicketService) QueryTally(_ context.Context, sh core.SharedOptions) (core.TallyResult, error) {
	s.calledMethod, s.shared = "QueryTally", sh
	return s.tallyRes, s.err
}

func (s *stubTicketService) RelAdd(_ context.Context, req core.RelMutateRequest) (core.RelMutateResult, error) {
	s.calledMethod, s.shared, s.relMutateReq = "RelAdd", req.Shared, req
	return s.relMutateRes, s.err
}

func (s *stubTicketService) RelRemove(_ context.Context, req core.RelMutateRequest) (core.RelMutateResult, error) {
	s.calledMethod, s.shared, s.relMutateReq = "RelRemove", req.Shared, req
	return s.relMutateRes, s.err
}

func (s *stubTicketService) RelSummary(_ context.Context, sh core.SharedOptions, includeClosed bool) (core.RelSummaryResult, error) {
	s.calledMethod, s.shared, s.includeBool = "RelSummary", sh, includeClosed
	return s.relSummaryRes, s.err
}

func (s *stubTicketService) RelGraph(_ context.Context, sh core.SharedOptions, includeClosed bool) (core.RelGraphResult, error) {
	s.calledMethod, s.shared, s.includeBool = "RelGraph", sh, includeClosed
	return s.relGraphRes, s.err
}

func (s *stubTicketService) RelTree(_ context.Context, sh core.SharedOptions, rawTicketID string, expand core.ExpandMode) (core.RelTreeResult, error) {
	s.calledMethod, s.shared, s.rawID, s.expandMode = "RelTree", sh, rawTicketID, expand
	return s.relTreeRes, s.err
}

func (s *stubTicketService) LabelSet(_ context.Context, sh core.SharedOptions, rawLabel, rawTicketID string) (string, string, string, error) {
	s.calledMethod, s.shared, s.labelArg, s.rawID = "LabelSet", sh, rawLabel, rawTicketID
	return rawTicketID, "k", "v", s.err
}

func (s *stubTicketService) LabelRemove(_ context.Context, sh core.SharedOptions, rawKey, rawTicketID string) (string, string, error) {
	s.calledMethod, s.shared, s.labelArg, s.rawID = "LabelRemove", sh, rawKey, rawTicketID
	return rawTicketID, rawKey, s.err
}

func (s *stubTicketService) LabelPropagate(_ context.Context, sh core.SharedOptions, rawKey, rawTicketID string) (core.LabelPropagateResult, error) {
	s.calledMethod, s.shared, s.labelArg, s.rawID = "LabelPropagate", sh, rawKey, rawTicketID
	return s.labelPropagateRes, s.err
}

func (s *stubTicketService) LabelList(_ context.Context, req core.LabelListRequest) ([]core.LabelListGroup, error) {
	s.calledMethod, s.shared, s.labelListReq = "LabelList", req.Shared, req
	return s.labelGroups, s.err
}

func (s *stubTicketService) CommentAdd(_ context.Context, sh core.SharedOptions, rawTicketID, body string) (core.CommentAddResult, error) {
	s.calledMethod, s.shared, s.rawID, s.bodyArg = "CommentAdd", sh, rawTicketID, body
	return s.commentAddRes, s.err
}

func (s *stubTicketService) CommentShow(_ context.Context, sh core.SharedOptions, rawCommentID string) (core.CommentMatch, error) {
	s.calledMethod, s.shared, s.rawID = "CommentShow", sh, rawCommentID
	return s.commentMatch, s.err
}

func (s *stubTicketService) CommentSearch(_ context.Context, req core.CommentSearchRequest) ([]core.CommentMatch, error) {
	s.calledMethod, s.shared, s.commentSearchReq = "CommentSearch", req.Shared, req
	return s.commentMatches, s.err
}

func (s *stubTicketService) WorkspaceInfo(_ context.Context, sh core.SharedOptions) (core.WorkspaceInfo, error) {
	s.calledMethod, s.shared = "WorkspaceInfo", sh
	return s.workspaceInfo, s.err
}

func (s *stubTicketService) WorkspaceDoctor(_ context.Context, sh core.SharedOptions) (core.DoctorReport, error) {
	s.calledMethod, s.shared = "WorkspaceDoctor", sh
	return s.doctorReport, s.err
}

func (s *stubTicketService) WorkspaceFix(_ context.Context, sh core.SharedOptions, checkID string, dryRun bool) (core.FixResult, error) {
	s.calledMethod, s.shared, s.checkID, s.dryRun = "WorkspaceFix", sh, checkID, dryRun
	return s.fixResult, s.err
}

func runNitStub(t *testing.T, svc nit.TicketService, stdin string, stdinTTY bool, env shared.EnvLookup, args ...string) (int, string, string) {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	if env == nil {
		env = func(string) string { return "" }
	}
	streams := shared.IOStreams{
		Stdin:      strings.NewReader(stdin),
		Stdout:     &outBuf,
		Stderr:     &errBuf,
		StdinIsTTY: stdinTTY,
	}
	code := nit.Run(t.Context(), svc, cryptoRNG{}, streams, env, "/work", append([]string{"nit"}, args...))
	return code, outBuf.String(), errBuf.String()
}

func assertNitIsolation(t *testing.T, text string) {
	t.Helper()
	lower := strings.ToLower(text)
	forbidden := []string{
		"nitpicking",
		"ticket delete",
		"claim break",
		"workspace init",
		"workspace reset",
		"close-completed",
		"bundle create",
		"bundle restore",
		"bundle merge",
		"bundle combine",
		"bundle compare",
	}
	for _, tok := range forbidden {
		if strings.Contains(lower, tok) {
			t.Fatalf("NP-NIT-011 violation: output contains forbidden %q:\n%s", tok, text)
		}
	}
}

func assertNitError(t *testing.T, code int, stdout, stderr string, wantCode int, wantCategory string) map[string]any {
	t.Helper()
	if code != wantCode {
		t.Fatalf("expected exit code %d, got %d (stdout=%q stderr=%q)", wantCode, code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout on error, got %q", stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stderr), &env); err != nil {
		t.Fatalf("stderr is not valid JSON (%v): %q", err, stderr)
	}
	if env["category"] != wantCategory {
		t.Fatalf("expected category %q, got %v", wantCategory, env["category"])
	}
	exitFloat, ok := env["exit_code"].(float64)
	if !ok || int(exitFloat) != wantCode {
		t.Fatalf("expected exit_code %d, got %v", wantCode, env["exit_code"])
	}
	for _, field := range []string{"reason", "title", "detail"} {
		s, ok := env[field].(string)
		if !ok || s == "" {
			t.Fatalf("expected non-empty string %q in error envelope: %v", field, env)
		}
	}
	assertNitIsolation(t, stderr)
	return env
}

func assertHasKeys(t *testing.T, m map[string]any, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing required JSON key %q in %v", k, m)
		}
	}
}

func assertTicketSummaryFloor(t *testing.T, m map[string]any) {
	t.Helper()
	assertHasKeys(t, m, "ticket_id", "title", "priority", "state", "ready", "claimed", "child_count")
}

func unmarshalJSONObject(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("expected JSON object (%v): %q", err, s)
	}
	return m
}

func unmarshalJSONArray(t *testing.T, s string) []map[string]any {
	t.Helper()
	var arr []map[string]any
	if err := json.Unmarshal([]byte(s), &arr); err != nil {
		t.Fatalf("expected JSON array (%v): %q", err, s)
	}
	return arr
}

func sampleTicketView() *core.TicketView {
	ts := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).UnixMilli()
	return &core.TicketView{
		TicketID:           "APP-aaaaaa",
		Title:              "Sample",
		Description:        "Desc",
		AcceptanceCriteria: "AC",
		Priority:           crdt.PriorityP1,
		State:              crdt.StateOpen,
		Author:             "alice",
		Parent:             new("APP-000000"),
		Labels:             map[string]string{"env": "prod"},
		CreatedAtMS:        ts,
		Ready:              false,
		ReasonsNotReady:    []string{"claimed"},
		Claimed:            true,
		ClaimAuthor:        new("agent-1"),
		ClaimedAtMS:        new(ts),
		BlockedBy:          []string{"APP-bbbbbb"},
		Blocks:             []string{"APP-cccccc"},
		RelatedTo:          []string{"APP-dddddd"},
		Comments: []core.CommentView{{
			CommentID:             "APP-aaaaaa-c000001",
			Author:                "alice",
			Body:                  "Full body",
			CreatedAtMS:           ts,
			PossiblyDivergedSlots: []string{"title"},
		}},
		ChildCount:          1,
		DirectBlockerIDs:    []string{"APP-bbbbbb"},
		InheritedBlockerIDs: []string{},
	}
}

type failAfterWriter struct{}

func (failAfterWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}

func TestNit_TicketSummaries_CarryEachTicketsChildCount(t *testing.T) {
	t.Parallel()

	commands := []struct {
		name string
		args []string
	}{
		{"ready", []string{"ready"}},
		{"query list", []string{"query", "list"}},
		{"query closable", []string{"query", "closable"}},
		{"query search", []string{"query", "search", "needle"}},
		{"rel graph", []string{"rel", "graph"}},
	}
	for _, command := range commands {
		t.Run(command.name, func(t *testing.T) {
			t.Parallel()

			// Given
			parent := &core.TicketView{TicketID: "APP-aaaaaa", ChildCount: 3}
			leaf := &core.TicketView{TicketID: "APP-bbbbbb", ChildCount: 0}
			stub := &stubTicketService{
				ticketViews:     []*core.TicketView{parent, leaf},
				querySearchHits: []core.QuerySearchHit{{Ticket: parent}, {Ticket: leaf}},
				relGraphRes:     core.RelGraphResult{Nodes: []*core.TicketView{parent, leaf}},
			}

			// When
			code, out, errOut := runNitStub(t, stub, "", false, nil, command.args...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("unexpected: code=%d err=%q", code, errOut)
			}
			if command.name == "rel graph" {
				nodes, err := json.Marshal(unmarshalJSONObject(t, out)["nodes"])
				if err != nil {
					t.Fatalf("marshal nodes: %v", err)
				}
				out = string(nodes)
			}
			got := make(map[any]any)
			for _, summary := range unmarshalJSONArray(t, out) {
				got[summary["ticket_id"]] = summary["child_count"]
			}
			want := map[any]any{"APP-aaaaaa": 3.0, "APP-bbbbbb": 0.0}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("child_count mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestNit_All35LeafCommands_WiringAndJSONFloor(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).UnixMilli()
	nitShared := func(author string) core.SharedOptions {
		return core.SharedOptions{Mode: core.ModeNit, Author: author, CWD: "/work"}
	}

	t.Run("ready", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketViews: []*core.TicketView{sampleTicketView()}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"ready", "--label", "env:prod", "--label", "area:*",
			"--parent", "APP-000000", "--ancestors", "some",
			"--priority", "P1", "--priority", "P2", "--created-by", "alice",
			"--order-by", "priority:asc", "--order-by", "created_at:desc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "Ready" {
			t.Fatalf("unexpected: code=%d err=%q method=%s", code, errOut, stub.calledMethod)
		}
		want := core.ReadyRequest{
			Shared:       nitShared(""),
			Labels:       []string{"env:prod", "area:*"},
			Parent:       "APP-000000",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Priorities:   []string{"P1", "P2"},
			CreatedBy:    "alice",
			CreatedBySet: true,
			OrderBy:      []string{"priority:asc", "created_at:desc"},
		}
		if diff := cmp.Diff(want, stub.readyReq); diff != "" {
			t.Fatalf("ReadyRequest mismatch:\n%s", diff)
		}
		arr := unmarshalJSONArray(t, out)
		if len(arr) != 1 {
			t.Fatalf("expected 1 element, got %d", len(arr))
		}
		assertTicketSummaryFloor(t, arr[0])
	})

	t.Run("ticket create without claim", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketCreateRes: core.TicketCreateResult{TicketID: "APP-111111", CreatedAtMS: ts}}

		// When
		code, out, errOut := runNitStub(t, stub, `{"title":"T","description":"D","acceptance_criteria":"AC","priority":"P1","state":"deferred","parent":"APP-000000","labels":{"env":"prod"}}`,
			false, nil, "ticket", "create", "--author", "agent-1", "--no-claim")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketCreate" {
			t.Fatalf("unexpected: code=%d err=%q method=%s", code, errOut, stub.calledMethod)
		}
		want := core.TicketCreateRequest{
			Shared:             nitShared("agent-1"),
			Title:              "T",
			Description:        "D",
			AcceptanceCriteria: "AC",
			Priority:           crdt.PriorityP1,
			State:              crdt.StateDeferred,
			Parent:             new("APP-000000"),
			Labels:             []core.LabelPair{{Key: "env", Value: "prod"}},
			Claim:              false,
		}
		if diff := cmp.Diff(want, stub.ticketCreateReq); diff != "" {
			t.Fatalf("TicketCreateRequest mismatch:\n%s", diff)
		}
		m := unmarshalJSONObject(t, out)
		assertHasKeys(t, m, "ticket_id", "created_at")
		if m["claim_token"] != nil {
			t.Fatalf("unexpected claim_token: %v", m)
		}
	})

	t.Run("ticket create with claim", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketCreateRes: core.TicketCreateResult{
			TicketID: "APP-111111", CreatedAtMS: ts, Claimed: true, ClaimToken: "npt_tok", ClaimAuthor: "agent-1", ClaimedAtMS: ts,
		}}

		// When
		code, out, errOut := runNitStub(t, stub, `{"title":"T"}`, false, nil, "ticket", "create", "--author", "agent-1", "--claim")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketCreate" || !stub.ticketCreateReq.Claim {
			t.Fatalf("unexpected: code=%d err=%q req=%+v", code, errOut, stub.ticketCreateReq)
		}
		m := unmarshalJSONObject(t, out)
		assertHasKeys(t, m, "ticket_id", "created_at", "claim_token", "claim_author", "claimed_at")
	})

	t.Run("ticket show default omits comment body and exposes 20 fields", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketView: sampleTicketView()}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "ticket", "show", "APP-aaaaaa")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketShow" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("unexpected: code=%d err=%q rawID=%q", code, errOut, stub.rawID)
		}
		m := unmarshalJSONObject(t, out)
		assertHasKeys(t, m,
			"ticket_id", "title", "description", "acceptance_criteria", "priority", "state",
			"author", "parent", "labels", "created_at", "ready", "reasons_not_ready",
			"claimed", "claim_author", "claimed_at", "blocked_by", "blocks", "related_to",
			"comments", "child_count",
		)
		if m["claim_token"] != nil {
			t.Fatalf("ticket show must omit claim_token")
		}
		cmts, ok := m["comments"].([]any)
		if !ok || len(cmts) != 1 {
			t.Fatalf("expected 1 comment summary, got %v", m["comments"])
		}
		c0, ok := cmts[0].(map[string]any)
		if !ok || c0["body"] != nil {
			t.Fatalf("expected body omitted by default, got %v", cmts[0])
		}
		assertHasKeys(t, c0, "comment_id", "author", "created_at", "possibly_diverged_slots")
	})

	t.Run("ticket show --include-comments includes comment body", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketView: sampleTicketView()}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "ticket", "show", "APP-aaaaaa", "--include-comments")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketShow" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		m := unmarshalJSONObject(t, out)
		cmts, ok := m["comments"].([]any)
		if !ok || len(cmts) != 1 {
			t.Fatalf("expected 1 full comment, got %v", m["comments"])
		}
		c0, ok := cmts[0].(map[string]any)
		if !ok || c0["body"] != "Full body" {
			t.Fatalf("expected full body, got %v", cmts[0])
		}
	})

	t.Run("ticket update", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, `{"title":"New","priority":"P0"}`, false, nil, "ticket", "update", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketUpdate" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.TicketUpdateRequest{
			Shared:   nitShared("agent-1"),
			TicketID: "APP-aaaaaa",
			Title:    new("New"),
			Priority: new(crdt.PriorityP0),
		}
		if diff := cmp.Diff(want, stub.ticketUpdateReq); diff != "" {
			t.Fatalf("TicketUpdateRequest mismatch:\n%s", diff)
		}
		_ = unmarshalJSONObject(t, out)
	})

	t.Run("ticket history all op types", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			historyEntries: []crdt.HistoryEntry{
				{OpID: "1", OpType: crdt.OpTicketCreate, Author: "a", WallTimeMS: 1000, Payload: crdt.HistoryPayload{Title: "T", Priority: crdt.PriorityP2, State: crdt.StateOpen}},
				{OpID: "2", OpType: crdt.OpFieldUpdate, Author: "a", WallTimeMS: 1001, Payload: crdt.HistoryPayload{Field: crdt.FieldTitle, FieldValue: new("T2")}},
				{OpID: "3", OpType: crdt.OpStateSet, Author: "a", WallTimeMS: 1002, Payload: crdt.HistoryPayload{State: crdt.StateDeferred}},
				{OpID: "4", OpType: crdt.OpLabelSet, Author: "a", WallTimeMS: 1003, Payload: crdt.HistoryPayload{LabelKey: "k", LabelValue: "v"}},
				{OpID: "5", OpType: crdt.OpLabelRemove, Author: "a", WallTimeMS: 1004, Payload: crdt.HistoryPayload{LabelKey: "k"}},
				{OpID: "6", OpType: crdt.OpBlockingSet, Author: "a", WallTimeMS: 1005, Payload: crdt.HistoryPayload{TargetID: "APP-bbbbbb", Direction: "blocked_by"}},
				{OpID: "7", OpType: crdt.OpRelatedSet, Author: "a", WallTimeMS: 1006, Payload: crdt.HistoryPayload{TargetID: "APP-cccccc", RelState: "present"}},
				{OpID: "8", OpType: crdt.OpCommentAdd, Author: "a", WallTimeMS: 1007, Payload: crdt.HistoryPayload{CommentID: "APP-aaaaaa-c000001", CommentBody: "hi"}},
				{OpID: "9", OpType: crdt.OpBranchDismiss, Author: "a", WallTimeMS: 1008, Payload: crdt.HistoryPayload{DismissedOpID: "2"}},
			},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "ticket", "history", "APP-aaaaaa")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketHistory" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		arr := unmarshalJSONArray(t, out)
		if len(arr) != 9 {
			t.Fatalf("expected 9 entries, got %d", len(arr))
		}
		for _, entry := range arr {
			assertHasKeys(t, entry, "op_id", "op_type", "author", "wall_time", "payload")
		}
		p, ok := arr[7]["payload"].(map[string]any)
		if !ok {
			t.Fatalf("expected payload object, got %T", arr[7]["payload"])
		}
		obs, ok := p["observed_slot_ops"].([]any)
		if !ok || len(obs) != 0 {
			t.Fatalf("expected empty non-nil observed_slot_ops array, got %v", p["observed_slot_ops"])
		}
	})

	t.Run("ticket progress", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{progressRes: core.TicketProgressResult{TicketID: "APP-aaaaaa", Open: 1, Deferred: 2, Closed: 3, Total: 6, DescendantsClosed: false}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "ticket", "progress", "APP-aaaaaa")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketProgress" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		m := unmarshalJSONObject(t, out)
		assertHasKeys(t, m, "ticket_id", "open", "deferred", "closed", "total", "descendants_closed")
	})

	t.Run("state close", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{stateRes: core.StateTransitionResult{TransitionedIDs: []string{"APP-aaaaaa"}, SkippedClaimedIDs: []string{}}}

		// When
		code, out, errOut := runNitStub(t, stub, `{"closing_reason":"done"}`, false, nil,
			"state", "close", "APP-aaaaaa", "--author", "agent-1", "--claim-token", "tok", "--retain-claim", "--cascade")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateClose" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.StateCloseRequest{
			Shared:        nitShared("agent-1"),
			TicketID:      "APP-aaaaaa",
			ClosingReason: "done",
			Token:         core.OptionalToken{Present: true, Value: "tok"},
			RetainClaim:   true,
			Cascade:       true,
		}
		if diff := cmp.Diff(want, stub.stateCloseReq); diff != "" {
			t.Fatalf("StateCloseRequest mismatch:\n%s", diff)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "transitioned_ids", "skipped_claimed_ids")
	})

	t.Run("state defer", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{stateRes: core.StateTransitionResult{TransitionedIDs: []string{"APP-aaaaaa"}, SkippedClaimedIDs: []string{}}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"state", "defer", "APP-aaaaaa", "--author", "agent-1", "--claim-token", "tok", "--retain-claim", "--cascade", "--on-claimed", "skip")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateDefer" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.StateDeferRequest{
			Shared:       nitShared("agent-1"),
			TicketID:     "APP-aaaaaa",
			Token:        core.OptionalToken{Present: true, Value: "tok"},
			RetainClaim:  true,
			Cascade:      true,
			OnClaimed:    core.OnClaimedSkip,
			OnClaimedSet: true,
		}
		if diff := cmp.Diff(want, stub.stateDeferReq); diff != "" {
			t.Fatalf("StateDeferRequest mismatch:\n%s", diff)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "transitioned_ids", "skipped_claimed_ids")
	})

	t.Run("state undefer single ticket", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{stateRes: core.StateTransitionResult{TransitionedIDs: []string{"APP-aaaaaa"}, SkippedClaimedIDs: []string{}}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"state", "undefer", "APP-aaaaaa", "--author", "agent-1", "--claim-token", "tok", "--retain-claim", "--cascade", "--on-claimed", "skip")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateUndefer" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.StateUndeferRequest{
			Shared:         nitShared("agent-1"),
			TicketID:       "APP-aaaaaa",
			TicketIDSet:    true,
			Labels:         []string{},
			Priorities:     []string{},
			Token:          core.OptionalToken{Present: true, Value: "tok"},
			RetainClaim:    true,
			RetainClaimSet: true,
			Cascade:        true,
			OnClaimed:      core.OnClaimedSkip,
			OnClaimedSet:   true,
		}
		if diff := cmp.Diff(want, stub.stateUndeferReq); diff != "" {
			t.Fatalf("StateUndeferRequest mismatch:\n%s", diff)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "transitioned_ids", "skipped_claimed_ids")
	})

	t.Run("state undefer label batch", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{stateRes: core.StateTransitionResult{TransitionedIDs: []string{"APP-aaaaaa"}, SkippedClaimedIDs: []string{}}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"state", "undefer", "--label", "env:prod", "--author", "agent-1", "--cascade", "--on-claimed", "skip")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateUndefer" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.StateUndeferRequest{
			Shared:       nitShared("agent-1"),
			Labels:       []string{"env:prod"},
			Priorities:   []string{},
			Cascade:      true,
			OnClaimed:    core.OnClaimedSkip,
			OnClaimedSet: true,
		}
		if diff := cmp.Diff(want, stub.stateUndeferReq); diff != "" {
			t.Fatalf("StateUndeferRequest mismatch:\n%s", diff)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "transitioned_ids", "skipped_claimed_ids")
	})

	t.Run("claim list", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketViews: []*core.TicketView{sampleTicketView()}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "claim", "list",
			"--state", "open", "--label", "k:v", "--priority", "P1",
			"--parent", "APP-pppppp", "--ancestors", "some", "--descendants", "none",
			"--not-ready", "--created-by", "alice", "--order-by", "priority:asc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimList" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.ClaimListRequest{
			Shared:       nitShared(""),
			States:       []string{"open"},
			Labels:       []string{"k:v"},
			Priorities:   []string{"P1"},
			Parent:       "APP-pppppp",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Descendants:  []string{"none"},
			NotReady:     true,
			CreatedBy:    "alice",
			CreatedBySet: true,
			OrderBy:      []string{"priority:asc"},
		}
		if diff := cmp.Diff(want, stub.claimListReq); diff != "" {
			t.Fatalf("ClaimListRequest mismatch:\n%s", diff)
		}
		arr := unmarshalJSONArray(t, out)
		if len(arr) != 1 || strings.Contains(out, "claim_token") {
			t.Fatalf("unexpected claim list output: %s", out)
		}
		assertHasKeys(t, arr[0], "ticket_id", "title", "priority", "state", "claim_author", "claimed_at")
	})

	t.Run("claim acquire", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{claimReceipt: core.ClaimReceipt{TicketID: "APP-aaaaaa", ClaimToken: "npt_sec", ClaimAuthor: "agent-1", ClaimedAtMS: ts}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "claim", "acquire", "APP-aaaaaa",
			"--label", "k:v", "--parent", "APP-pppppp", "--ancestors", "some", "--descendants", "none",
			"--state", "open", "--priority", "P1", "--ready", "--created-by", "alice", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimAcquire" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.ClaimAcquireRequest{
			Shared:       nitShared("agent-1"),
			TicketID:     "APP-aaaaaa",
			States:       []string{"open"},
			Labels:       []string{"k:v"},
			Priorities:   []string{"P1"},
			Parent:       "APP-pppppp",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Descendants:  []string{"none"},
			Ready:        true,
			CreatedBy:    "alice",
			CreatedBySet: true,
		}
		if diff := cmp.Diff(want, stub.claimAcquireReq); diff != "" {
			t.Fatalf("ClaimAcquireRequest mismatch:\n%s", diff)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "ticket_id", "claim_token", "claim_author", "claimed_at")
	})

	t.Run("claim next", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{claimReceipt: core.ClaimReceipt{TicketID: "APP-aaaaaa", ClaimToken: "npt_sec", ClaimAuthor: "agent-1", ClaimedAtMS: ts}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "claim", "next",
			"--label", "k:v", "--parent", "APP-pppppp", "--ancestors", "some",
			"--priority", "P1", "--created-by", "alice", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimNext" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.ClaimNextRequest{
			Shared:       nitShared("agent-1"),
			Labels:       []string{"k:v"},
			Parent:       "APP-pppppp",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Priorities:   []string{"P1"},
			CreatedBy:    "alice",
			CreatedBySet: true,
		}
		if diff := cmp.Diff(want, stub.claimNextReq); diff != "" {
			t.Fatalf("ClaimNextRequest mismatch:\n%s", diff)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "ticket_id", "claim_token", "claim_author", "claimed_at")
	})

	t.Run("claim release", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "claim", "release", "APP-aaaaaa", "--claim-token", "npt_sec")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimRelease" || stub.rawID != "APP-aaaaaa" || !stub.token.Present || stub.token.Value != "npt_sec" {
			t.Fatalf("unexpected: code=%d err=%q rawID=%q tok=%+v", code, errOut, stub.rawID, stub.token)
		}
		_ = unmarshalJSONObject(t, out)
	})

	t.Run("query list", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketViews: []*core.TicketView{sampleTicketView()}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"query", "list", "--state", "open", "--label", "k:v", "--priority", "P1",
			"--parent", "APP-000000", "--ancestors", "some", "--descendants", "none",
			"--root", "--claimed", "--unclaimed", "--ready", "--not-ready",
			"--created-by", "alice", "--order-by", "ticket_id:asc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryList" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.QueryListRequest{
			Shared:       nitShared(""),
			States:       []string{"open"},
			Labels:       []string{"k:v"},
			Priorities:   []string{"P1"},
			Parent:       "APP-000000",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Descendants:  []string{"none"},
			Root:         true,
			Claimed:      true,
			Unclaimed:    true,
			Ready:        true,
			NotReady:     true,
			CreatedBy:    "alice",
			CreatedBySet: true,
			OrderBy:      []string{"ticket_id:asc"},
		}
		if diff := cmp.Diff(want, stub.queryListReq); diff != "" {
			t.Fatalf("QueryListRequest mismatch:\n%s", diff)
		}
		arr := unmarshalJSONArray(t, out)
		assertTicketSummaryFloor(t, arr[0])
	})

	t.Run("query list rejects repeated ancestors at parse time", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketViews: []*core.TicketView{sampleTicketView()}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"query", "list", "--ancestors", "none", "--ancestors", "some")

		// Then
		if code != 2 || out != "" || errOut == "" || stub.calledMethod != "" {
			t.Fatalf("expected validation error exit 2 at parse time, got code=%d out=%q err=%q called=%q", code, out, errOut, stub.calledMethod)
		}
	})

	t.Run("query list preserves comma-containing ancestors value without splitting", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketViews: []*core.TicketView{sampleTicketView()}}

		// When
		code, _, errOut := runNitStub(t, stub, "", false, nil,
			"query", "list", "--ancestors=none,some")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryList" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		if diff := cmp.Diff([]string{"none,some"}, stub.queryListReq.Ancestors); diff != "" {
			t.Fatalf("Ancestors mismatch:\n%s", diff)
		}
	})

	t.Run("query list help shows single-occurrence ancestors and descendants and hides root", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "query", "list", "--help")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, "--ancestors") || !strings.Contains(out, "--descendants") {
			t.Fatalf("expected --ancestors and --descendants in query list --help, got:\n%s", out)
		}
		if strings.Contains(out, "[ --ancestors") || strings.Contains(out, "[ --descendants") {
			t.Fatalf("single-occurrence flags must not render as repeatable in --help, got:\n%s", out)
		}
		if strings.Contains(out, "--root") {
			t.Fatalf("deprecated --root must be hidden from query list --help, got:\n%s", out)
		}
	})

	t.Run("query blocked", func(t *testing.T) {
		t.Parallel()

		// Given
		tv := sampleTicketView()
		tv.DirectBlockerIDs = nil
		tv.InheritedBlockerIDs = nil
		stub := &stubTicketService{ticketViews: []*core.TicketView{tv}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"query", "blocked", "--label", "k:v", "--parent", "APP-000000",
			"--ancestors", "some", "--descendants", "none", "--priority", "P1",
			"--claimed", "--unclaimed", "--created-by", "alice", "--order-by", "priority:asc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryBlocked" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.QueryBlockedRequest{
			Shared:       nitShared(""),
			Labels:       []string{"k:v"},
			Parent:       "APP-000000",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Descendants:  []string{"none"},
			Priorities:   []string{"P1"},
			Claimed:      true,
			Unclaimed:    true,
			CreatedBy:    "alice",
			CreatedBySet: true,
			OrderBy:      []string{"priority:asc"},
		}
		if diff := cmp.Diff(want, stub.queryBlockedReq); diff != "" {
			t.Fatalf("QueryBlockedRequest mismatch:\n%s", diff)
		}
		arr := unmarshalJSONArray(t, out)
		assertHasKeys(t, arr[0], "ticket_id", "title", "priority", "claimed", "direct_blocker_ids", "inherited_blocker_ids")
		if _, ok := arr[0]["direct_blocker_ids"].([]any); !ok {
			t.Fatalf("expected non-null direct_blocker_ids array: %v", arr[0])
		}
	})

	t.Run("query closable", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketViews: []*core.TicketView{sampleTicketView()}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"query", "closable", "--label", "k:v", "--parent", "APP-000000",
			"--ancestors", "some", "--priority", "P1", "--claimed", "--unclaimed",
			"--created-by", "alice", "--order-by", "priority:asc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryClosable" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.QueryClosableRequest{
			Shared:       nitShared(""),
			Labels:       []string{"k:v"},
			Parent:       "APP-000000",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Priorities:   []string{"P1"},
			Claimed:      true,
			Unclaimed:    true,
			CreatedBy:    "alice",
			CreatedBySet: true,
			OrderBy:      []string{"priority:asc"},
		}
		if diff := cmp.Diff(want, stub.queryClosableReq); diff != "" {
			t.Fatalf("QueryClosableRequest mismatch:\n%s", diff)
		}
		arr := unmarshalJSONArray(t, out)
		assertTicketSummaryFloor(t, arr[0])
	})

	t.Run("query search", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{querySearchHits: []core.QuerySearchHit{{Ticket: sampleTicketView()}}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"query", "search", "needle", "--include-comments", "--state", "open",
			"--label", "k:v", "--priority", "P1", "--parent", "APP-000000",
			"--ancestors", "some", "--descendants", "none",
			"--claimed", "--unclaimed", "--ready", "--not-ready", "--created-by", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QuerySearch" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.QuerySearchRequest{
			Shared:          nitShared(""),
			Query:           "needle",
			IncludeComments: true,
			States:          []string{"open"},
			Labels:          []string{"k:v"},
			Priorities:      []string{"P1"},
			Parent:          "APP-000000",
			ParentSet:       true,
			Ancestors:       []string{"some"},
			Descendants:     []string{"none"},
			Claimed:         true,
			Unclaimed:       true,
			Ready:           true,
			NotReady:        true,
			CreatedBy:       "alice",
			CreatedBySet:    true,
		}
		if diff := cmp.Diff(want, stub.querySearchReq); diff != "" {
			t.Fatalf("QuerySearchRequest mismatch:\n%s", diff)
		}
		arr := unmarshalJSONArray(t, out)
		assertTicketSummaryFloor(t, arr[0])
	})

	t.Run("query tally", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{tallyRes: core.TallyResult{
			Total:           3,
			Open:            1,
			Deferred:        1,
			Closed:          1,
			Ready:           1,
			Claimed:         1,
			Comments:        core.TallyComments{Total: 5, Open: 2, Deferred: 1, Closed: 2},
			ReasonsNotReady: map[string]int{"claimed": 1},
		}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "query", "tally")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryTally" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		obj := unmarshalJSONObject(t, out)
		assertHasKeys(t, obj, "total", "by_state", "ready", "claimed", "comments", "reasons_not_ready")
		comments, ok := obj["comments"].(map[string]any)
		if !ok {
			t.Fatalf("comments field missing or not object: %#v", obj["comments"])
		}
		assertHasKeys(t, comments, "total", "by_state")
		if comments["total"] != float64(5) {
			t.Fatalf("comments.total = %v, want 5", comments["total"])
		}
		byState, ok := comments["by_state"].(map[string]any)
		if !ok {
			t.Fatalf("comments.by_state missing or not object: %#v", comments["by_state"])
		}
		if byState["open"] != float64(2) || byState["deferred"] != float64(1) || byState["closed"] != float64(2) {
			t.Fatalf("comments.by_state = %#v, want open:2 deferred:1 closed:2", byState)
		}
	})

	t.Run("query tally serializes zero comment counts", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{tallyRes: core.TallyResult{ReasonsNotReady: map[string]int{}}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "query", "tally")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryTally" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		obj := unmarshalJSONObject(t, out)
		comments, ok := obj["comments"].(map[string]any)
		if !ok {
			t.Fatalf("comments field missing or not object: %#v", obj["comments"])
		}
		byState, ok := comments["by_state"].(map[string]any)
		if !ok {
			t.Fatalf("comments.by_state missing or not object: %#v", comments["by_state"])
		}
		if comments["total"] != float64(0) || byState["open"] != float64(0) || byState["deferred"] != float64(0) || byState["closed"] != float64(0) {
			t.Fatalf("zero comments = %#v, want all 0", comments)
		}
	})

	t.Run("rel add", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "rel", "add", "--source", "APP-aaaaaa", "--type", "blocked_by", "--target", "APP-bbbbbb", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelAdd" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.RelMutateRequest{Shared: nitShared("agent-1"), Source: "APP-aaaaaa", Type: core.RelBlockedBy, Target: "APP-bbbbbb"}
		if diff := cmp.Diff(want, stub.relMutateReq); diff != "" {
			t.Fatalf("RelMutateRequest mismatch:\n%s", diff)
		}
		_ = unmarshalJSONObject(t, out)
	})

	t.Run("rel remove", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "rel", "remove", "--source", "APP-aaaaaa", "--type", "related_to", "--target", "APP-bbbbbb", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelRemove" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.RelMutateRequest{Shared: nitShared("agent-1"), Source: "APP-aaaaaa", Type: core.RelRelatedTo, Target: "APP-bbbbbb"}
		if diff := cmp.Diff(want, stub.relMutateReq); diff != "" {
			t.Fatalf("RelMutateRequest mismatch:\n%s", diff)
		}
		_ = unmarshalJSONObject(t, out)
	})

	t.Run("rel summary", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			relSummaryRes: core.RelSummaryResult{
				Hierarchies:     []core.HierarchyComponent{{RootIDs: []string{"APP-aaaaaa"}, MemberIDs: []string{"APP-aaaaaa"}, Edges: []core.HierarchyEdge{{ChildID: "APP-bbbbbb", ParentID: "APP-aaaaaa"}}}},
				BlockingChains:  []core.BlockingChainComponent{{MemberIDs: []string{"APP-aaaaaa"}, Edges: []core.BlockingEdge{{BlockedID: "APP-bbbbbb", BlockerID: "APP-aaaaaa"}}}},
				RelatedClusters: []core.RelatedCluster{{MemberIDs: []string{"APP-aaaaaa", "APP-cccccc"}}},
			},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "rel", "summary", "--include-closed")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelSummary" || !stub.includeBool {
			t.Fatalf("unexpected: code=%d err=%q include=%v", code, errOut, stub.includeBool)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "hierarchies", "blocking_chains", "related_clusters")
	})

	t.Run("rel graph", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			relGraphRes: core.RelGraphResult{
				Nodes: []*core.TicketView{sampleTicketView()},
				Edges: []core.GraphEdge{{EdgeType: "parent", SourceID: "APP-bbbbbb", TargetID: "APP-aaaaaa"}},
			},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "rel", "graph", "--include-closed")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelGraph" || !stub.includeBool {
			t.Fatalf("unexpected: code=%d err=%q include=%v", code, errOut, stub.includeBool)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "nodes", "edges")
	})

	t.Run("rel tree", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			relTreeRes: core.RelTreeResult{
				Root:      &core.TreeNode{TicketID: "APP-aaaaaa", Title: "Root", Priority: crdt.PriorityP1, State: crdt.StateOpen, Children: []*core.TreeNode{}},
				FocusedID: "APP-aaaaaa",
				Expand:    core.ExpandAll,
			},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "rel", "tree", "APP-aaaaaa", "--expand", "all")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelTree" || stub.rawID != "APP-aaaaaa" || stub.expandMode != core.ExpandAll {
			t.Fatalf("unexpected: code=%d err=%q rawID=%q expand=%q", code, errOut, stub.rawID, stub.expandMode)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "root", "focused_id", "dangling_parent_id", "cycle_detected", "expand")
	})

	t.Run("rel tree deprecated --ticket succeeds with silent stderr", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			relTreeRes: core.RelTreeResult{
				Root:      &core.TreeNode{TicketID: "APP-aaaaaa", Title: "Root", Priority: crdt.PriorityP1, State: crdt.StateOpen, Children: []*core.TreeNode{}},
				FocusedID: "APP-aaaaaa",
				Expand:    core.ExpandTarget,
			},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "rel", "tree", "--ticket", "APP-aaaaaa")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelTree" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("unexpected: code=%d err=%q method=%q id=%q", code, errOut, stub.calledMethod, stub.rawID)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "root", "focused_id", "dangling_parent_id", "cycle_detected", "expand")
	})

	t.Run("rel tree rejects combined positional and --ticket, missing ID, and extra args", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			args []string
		}{
			{name: "same ID", args: []string{"rel", "tree", "APP-aaaaaa", "--ticket", "APP-aaaaaa"}},
			{name: "same ID differing case", args: []string{"rel", "tree", "APP-aaaaaa", "--ticket", "app-AAAAAA"}},
			{name: "different IDs", args: []string{"rel", "tree", "APP-aaaaaa", "--ticket", "APP-bbbbbb"}},
			{name: "missing ticket ID", args: []string{"rel", "tree"}},
			{name: "extra positional arg", args: []string{"rel", "tree", "APP-aaaaaa", "APP-bbbbbb"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubTicketService{}

				// When
				code, out, errOut := runNitStub(t, stub, "", false, nil, tc.args...)

				// Then
				assertNitError(t, code, out, errOut, 2, "validation_error")
				if stub.calledMethod != "" {
					t.Fatalf("service must not be called, called %s", stub.calledMethod)
				}
			})
		}
	})

	t.Run("rel tree --help shows positional <ticket_id>, omits --ticket, and isolates nitpicking", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "rel", "tree", "--help")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, "<ticket_id>") {
			t.Fatalf("expected <ticket_id> in nit rel tree --help, got:\n%s", out)
		}
		if strings.Contains(out, "--ticket") {
			t.Fatalf("deprecated --ticket must be omitted from nit rel tree --help, got:\n%s", out)
		}
		if strings.Contains(strings.ToLower(out), "nitpicking") {
			t.Fatalf("nit rel tree --help must not mention nitpicking, got:\n%s", out)
		}
	})

	t.Run("label set", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "label", "set", "env:prod", "--ticket", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "LabelSet" || stub.labelArg != "env:prod" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("unexpected: code=%d err=%q label=%q id=%q", code, errOut, stub.labelArg, stub.rawID)
		}
		_ = unmarshalJSONObject(t, out)
	})

	t.Run("label remove", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "label", "remove", "env", "--ticket", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "LabelRemove" || stub.labelArg != "env" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("unexpected: code=%d err=%q label=%q id=%q", code, errOut, stub.labelArg, stub.rawID)
		}
		_ = unmarshalJSONObject(t, out)
	})

	t.Run("label propagate", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{labelPropagateRes: core.LabelPropagateResult{UpdatedIDs: []string{"APP-bbbbbb"}, SkippedIDs: []string{}}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "label", "propagate", "env", "--ticket", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "LabelPropagate" || stub.labelArg != "env" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "updated_ids", "skipped_ids")
	})

	t.Run("label list", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{labelGroups: []core.LabelListGroup{{Key: "env", Values: []core.LabelValueStat{{Value: "prod", Total: 1, Open: 1}}}}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "label", "list", "--ancestors", "none", "--descendants", "some")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "LabelList" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.LabelListRequest{
			Shared:      nitShared(""),
			Ancestors:   []string{"none"},
			Descendants: []string{"some"},
		}
		if diff := cmp.Diff(want, stub.labelListReq); diff != "" {
			t.Fatalf("LabelListRequest mismatch:\n%s", diff)
		}
		arr := unmarshalJSONArray(t, out)
		if len(arr) != 1 {
			t.Fatalf("expected 1 group, got %d", len(arr))
		}
		assertHasKeys(t, arr[0], "key", "values")
	})

	t.Run("label list rejects --root", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "label", "list", "--root")

		// Then
		if code != 2 || out != "" || errOut == "" || stub.calledMethod != "" {
			t.Fatalf("expected validation error exit 2, got code=%d out=%q err=%q called=%q", code, out, errOut, stub.calledMethod)
		}
	})

	t.Run("label list help shows ancestors and descendants and omits root", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "label", "list", "--help")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, "--ancestors") || !strings.Contains(out, "--descendants") {
			t.Fatalf("expected --ancestors and --descendants in label list --help, got:\n%s", out)
		}
		if strings.Contains(out, "[ --ancestors") || strings.Contains(out, "[ --descendants") {
			t.Fatalf("single-occurrence flags must not render as repeatable in label list --help, got:\n%s", out)
		}
		if strings.Contains(out, "--root") {
			t.Fatalf("--root must not appear in label list --help, got:\n%s", out)
		}
	})

	t.Run("comment add", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{commentAddRes: core.CommentAddResult{CommentID: "APP-aaaaaa-c000001", CreatedAtMS: ts}}

		// When
		code, out, errOut := runNitStub(t, stub, `{"body":"Note"}`, false, nil, "comment", "add", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "CommentAdd" || stub.rawID != "APP-aaaaaa" || stub.bodyArg != "Note" {
			t.Fatalf("unexpected: code=%d err=%q id=%q body=%q", code, errOut, stub.rawID, stub.bodyArg)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "comment_id", "created_at")
	})

	t.Run("comment add deprecated --ticket succeeds with silent stderr", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{commentAddRes: core.CommentAddResult{CommentID: "APP-aaaaaa-c000001", CreatedAtMS: ts}}

		// When
		code, out, errOut := runNitStub(t, stub, `{"body":"Note"}`, false, nil, "comment", "add", "--ticket", "APP-aaaaaa", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "CommentAdd" || stub.rawID != "APP-aaaaaa" || stub.bodyArg != "Note" {
			t.Fatalf("unexpected: code=%d err=%q id=%q body=%q", code, errOut, stub.rawID, stub.bodyArg)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "comment_id", "created_at")
	})

	t.Run("comment add rejects combined positional and --ticket, missing ID, and extra args", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			args []string
		}{
			{name: "same ID", args: []string{"comment", "add", "APP-aaaaaa", "--ticket", "APP-aaaaaa", "--author", "agent-1"}},
			{name: "same ID differing case", args: []string{"comment", "add", "APP-aaaaaa", "--ticket", "app-AAAAAA", "--author", "agent-1"}},
			{name: "different IDs", args: []string{"comment", "add", "APP-aaaaaa", "--ticket", "APP-bbbbbb", "--author", "agent-1"}},
			{name: "missing ticket ID", args: []string{"comment", "add", "--author", "agent-1"}},
			{name: "extra positional arg", args: []string{"comment", "add", "APP-aaaaaa", "APP-bbbbbb", "--author", "agent-1"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubTicketService{}

				// When
				code, out, errOut := runNitStub(t, stub, `{"body":"Note"}`, false, nil, tc.args...)

				// Then
				assertNitError(t, code, out, errOut, 2, "validation_error")
				if stub.calledMethod != "" {
					t.Fatalf("service must not be called, called %s", stub.calledMethod)
				}
			})
		}
	})

	t.Run("comment add --help shows positional <ticket_id>, omits --ticket, and isolates nitpicking", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "comment", "add", "--help")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, "<ticket_id>") {
			t.Fatalf("expected <ticket_id> in nit comment add --help, got:\n%s", out)
		}
		if strings.Contains(out, "--ticket") {
			t.Fatalf("deprecated --ticket must be omitted from nit comment add --help, got:\n%s", out)
		}
		if strings.Contains(strings.ToLower(out), "nitpicking") {
			t.Fatalf("nit comment add --help must not mention nitpicking, got:\n%s", out)
		}
	})

	t.Run("comment show", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			commentMatch: core.CommentMatch{
				TicketID: "APP-aaaaaa",
				Comment:  core.CommentView{CommentID: "APP-aaaaaa-c000001", Author: "alice", Body: "Note", CreatedAtMS: ts, PossiblyDivergedSlots: []string{}},
			},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "comment", "show", "APP-aaaaaa-c000001")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "CommentShow" || stub.rawID != "APP-aaaaaa-c000001" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "ticket_id", "comment")
	})

	t.Run("comment search", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			commentMatches: []core.CommentMatch{{
				TicketID: "APP-aaaaaa",
				Comment:  core.CommentView{CommentID: "APP-aaaaaa-c000001", Author: "alice", Body: "Note", CreatedAtMS: ts, PossiblyDivergedSlots: []string{}},
			}},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil,
			"comment", "search", "Note", "--ticket", "APP-aaaaaa", "--comment-author", "alice",
			"--label", "k:v", "--parent", "APP-000000", "--ancestors", "some", "--descendants", "none",
			"--state", "open", "--priority", "P1", "--claimed", "--unclaimed", "--ready", "--not-ready",
			"--created-by", "bob", "--tree", "APP-000000", "--related-to", "APP-bbbbbb")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "CommentSearch" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		want := core.CommentSearchRequest{
			Shared:           nitShared(""),
			Query:            "Note",
			TicketID:         "APP-aaaaaa",
			TicketIDSet:      true,
			CommentAuthor:    "alice",
			CommentAuthorSet: true,
			Labels:           []string{"k:v"},
			Parent:           "APP-000000",
			ParentSet:        true,
			Ancestors:        []string{"some"},
			Descendants:      []string{"none"},
			States:           []string{"open"},
			Priorities:       []string{"P1"},
			Claimed:          true,
			Unclaimed:        true,
			Ready:            true,
			NotReady:         true,
			CreatedBy:        "bob",
			CreatedBySet:     true,
			Tree:             "APP-000000",
			TreeSet:          true,
			RelatedTo:        "APP-bbbbbb",
			RelatedToSet:     true,
		}
		if diff := cmp.Diff(want, stub.commentSearchReq); diff != "" {
			t.Fatalf("CommentSearchRequest mismatch:\n%s", diff)
		}
		arr := unmarshalJSONArray(t, out)
		assertHasKeys(t, arr[0], "ticket_id", "comment")
	})

	t.Run("workspace info", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{workspaceInfo: core.WorkspaceInfo{Path: "/work/.np", Prefix: "APP", ReplicaID: "rep-1"}}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "workspace", "info")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "WorkspaceInfo" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "workspace_path", "prefix", "replica_id")
	})

	t.Run("workspace doctor", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			doctorReport: core.DoctorReport{
				WorkspacePath: "/work/.np",
				Healthy:       true,
				Findings:      []core.DoctorFinding{{CheckID: "stale_claim", Category: "lifecycle_hygiene", Severity: "info", TicketIDs: nil, Message: "m", WhyItMatters: "w", Remediation: "r", Fixable: false}},
			},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "workspace", "doctor")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "WorkspaceDoctor" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		dObj := unmarshalJSONObject(t, out)
		assertHasKeys(t, dObj, "workspace_path", "healthy", "findings")
		findings, ok := dObj["findings"].([]any)
		if !ok || len(findings) != 1 {
			t.Fatalf("expected 1 finding: %v", dObj)
		}
		f0, ok := findings[0].(map[string]any)
		if !ok {
			t.Fatalf("expected finding map, got %T", findings[0])
		}
		if _, ok := f0["ticket_ids"].([]any); !ok {
			t.Fatalf("expected non-null ticket_ids array: %v", f0)
		}
	})

	t.Run("workspace fix", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{
			fixResult: core.FixResult{
				CheckID:         "dangling_parent",
				DryRun:          true,
				AppliedCount:    0,
				ModifiedTickets: []core.ModifiedTicket{{TicketID: "APP-aaaaaa", ClearedParentID: "APP-999999"}},
			},
		}

		// When
		code, out, errOut := runNitStub(t, stub, "", false, nil, "workspace", "fix", "dangling_parent", "--dry-run", "--author", "agent-1")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "WorkspaceFix" || stub.checkID != "dangling_parent" || !stub.dryRun {
			t.Fatalf("unexpected: code=%d err=%q check=%q dry=%v", code, errOut, stub.checkID, stub.dryRun)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "dry_run", "applied_count", "modified_tickets")
	})

	t.Run("author with and without seed ignoring invalid env", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}
		badEnv := func(string) string { return "INVALID!!!" }

		// When
		code1, out1, err1 := runNitStub(t, stub, "", false, badEnv, "author", "--seed", "s1")
		code2, out2, err2 := runNitStub(t, stub, "", false, badEnv, "author")

		// Then
		if code1 != 0 || err1 != "" || code2 != 0 || err2 != "" {
			t.Fatalf("unexpected: code1=%d err1=%q code2=%d err2=%q", code1, err1, code2, err2)
		}
		a1 := unmarshalJSONObject(t, out1)
		a2 := unmarshalJSONObject(t, out2)
		assertHasKeys(t, a1, "author")
		assertHasKeys(t, a2, "author")
	})

	t.Run("version ignoring invalid env", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}
		badEnv := func(string) string { return "INVALID!!!" }

		// When
		code, out, errOut := runNitStub(t, stub, "", false, badEnv, "version")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("unexpected: code=%d err=%q", code, errOut)
		}
		assertHasKeys(t, unmarshalJSONObject(t, out), "version", "spec_version", "bundle_versions", "os", "arch")
	})
}

func TestNit_SharedFlagsAndExitCodes_ErrorEnvelopesAndIsolation(t *testing.T) {
	t.Parallel()

	t.Run("shared flag overrides env vars", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}
		env := func(k string) string {
			return map[string]string{"NP_WORKSPACE": "/env", "NP_PREFIX": "ENV", "NP_AUTHOR": "env-a"}[k]
		}

		// When
		code, _, errOut := runNitStub(t, stub, "", false, env, "ready", "--workspace", "/cli", "--prefix", "CLI", "--author", "cli-a")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("unexpected error: code=%d err=%q", code, errOut)
		}
		want := core.SharedOptions{Mode: core.ModeNit, ExplicitWorkspace: "/cli", WorkspaceSet: true, ExplicitPrefix: "CLI", Author: "cli-a", CWD: "/work"}
		if diff := cmp.Diff(want, stub.shared); diff != "" {
			t.Fatalf("SharedOptions mismatch:\n%s", diff)
		}
	})

	t.Run("rejects --claim and --no-claim together with exit 2", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, `{"title":"T"}`, false, nil, "ticket", "create", "--author", "a", "--claim", "--no-claim")

		// Then
		assertNitError(t, code, out, errOut, 2, "validation_error")
	})

	t.Run("rejects --claim-token on disallowed command with exit 2", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, out, errOut := runNitStub(t, stub, `{"title":"T"}`, false, nil, "ticket", "update", "APP-aaaaaa", "--author", "a", "--claim-token", "tok")

		// Then
		assertNitError(t, code, out, errOut, 2, "validation_error")
	})

	t.Run("maps all specified error categories to exit codes 1..6 with context", func(t *testing.T) {
		t.Parallel()

		ts := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).UnixMilli()
		cases := []struct {
			name     string
			err      error
			wantCode int
			wantCat  string
		}{
			{
				name:     "storage_error lock timeout retryable",
				err:      core.TranslateStorageErrorForMode(&core.StorageError{Kind: core.StorageLockTimeout, Message: "busy"}, core.ModeNit),
				wantCode: 1,
				wantCat:  "storage_error",
			},
			{
				name:     "validation_error",
				err:      core.NewError(core.CategoryValidationError, "invalid_value", "Invalid", "bad value"),
				wantCode: 2,
				wantCat:  "validation_error",
			},
			{
				name: "not_found with ticket_id and comment_id",
				err: &core.Error{
					Category: core.CategoryNotFound,
					Reason:   "comment_not_found",
					Title:    "Not found",
					Detail:   "missing",
					Context:  &core.ErrorContext{TicketID: "APP-aaaaaa", CommentID: "APP-aaaaaa-c000001"},
				},
				wantCode: 3,
				wantCat:  "not_found",
			},
			{
				name: "claim_conflict with ticket_ids and metadata",
				err: &core.Error{
					Category: core.CategoryClaimConflict,
					Reason:   "already_claimed",
					Title:    "Claimed",
					Detail:   "held by another caller",
					Context:  &core.ErrorContext{TicketIDs: []string{"APP-aaaaaa"}, ClaimAuthor: "bob", ClaimedAtMS: &ts},
				},
				wantCode: 4,
				wantCat:  "claim_conflict",
			},
			{
				name: "prefix_mismatch",
				err: &core.Error{
					Category: core.CategoryPrefixMismatch,
					Reason:   "workspace_prefix_mismatch",
					Title:    "Prefix mismatch",
					Detail:   "mismatch",
					Context:  &core.ErrorContext{ExpectedPrefix: "APP", ActualPrefix: "OTHER"},
				},
				wantCode: 5,
				wantCat:  "prefix_mismatch",
			},
			{
				name:     "no_ready_ticket",
				err:      core.NewError(core.CategoryNoReadyTicket, "no_ready_ticket", "No ready ticket", "none ready"),
				wantCode: 6,
				wantCat:  "no_ready_ticket",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubTicketService{err: tc.err}

				// When
				code, out, errOut := runNitStub(t, stub, "", false, nil, "ready")

				// Then
				env := assertNitError(t, code, out, errOut, tc.wantCode, tc.wantCat)
				if tc.wantCat == "storage_error" && env["retryable"] != true {
					t.Fatalf("expected retryable=true on storage_error, got %v", env)
				}
			})
		}
	})

	t.Run("broken stdout pipe after claim-creating commit reports ticket_id without claim_token", func(t *testing.T) {
		t.Parallel()

		ts := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).UnixMilli()
		cases := []struct {
			name  string
			stdin string
			args  []string
		}{
			{name: "ticket create --claim", stdin: `{"title":"T"}`, args: []string{"nit", "ticket", "create", "--author", "a", "--claim"}},
			{name: "claim acquire", stdin: "", args: []string{"nit", "claim", "acquire", "APP-aaaaaa", "--author", "a"}},
			{name: "claim next", stdin: "", args: []string{"nit", "claim", "next", "--author", "a"}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubTicketService{
					ticketCreateRes: core.TicketCreateResult{TicketID: "APP-aaaaaa", CreatedAtMS: ts, Claimed: true, ClaimToken: "npt_secret", ClaimAuthor: "a", ClaimedAtMS: ts},
					claimReceipt:    core.ClaimReceipt{TicketID: "APP-aaaaaa", ClaimToken: "npt_secret", ClaimAuthor: "a", ClaimedAtMS: ts},
				}
				var errBuf bytes.Buffer
				streams := shared.IOStreams{
					Stdin:  strings.NewReader(tc.stdin),
					Stdout: failAfterWriter{},
					Stderr: &errBuf,
				}

				// When
				code := nit.Run(t.Context(), stub, cryptoRNG{}, streams, func(string) string { return "" }, "/work", tc.args)

				// Then
				env := assertNitError(t, code, "", errBuf.String(), 1, "storage_error")
				ctxMap, ok := env["context"].(map[string]any)
				if !ok || ctxMap["ticket_id"] != "APP-aaaaaa" || strings.Contains(errBuf.String(), "npt_secret") {
					t.Fatalf("expected ticket_id without claim_token, got %s", errBuf.String())
				}
			})
		}
	})
}
