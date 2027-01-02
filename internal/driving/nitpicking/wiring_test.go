package nitpicking_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) NowUTC() time.Time { return f.t }

type cryptoRNG struct{}

func (cryptoRNG) Read(p []byte) error {
	_, err := io.ReadFull(rand.Reader, p)
	return err
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}

type stubService struct {
	calledMethod string
	shared       core.SharedOptions
	rawID        string
	expandMode   core.ExpandMode
	includeBool  bool
	dryRun       bool
	checkID      string
	token        core.OptionalToken
	labelArg     string
	bodyArg      string
	posPrefix    string
	outputPath   string
	outputSet    bool
	overwrite    bool
	inputPath    string
	inputs       []string
	toBundlePath string
	toBundleSet  bool
	toleranceSec int64

	ticketCreateReq        core.TicketCreateRequest
	ticketUpdateReq        core.TicketUpdateRequest
	ticketDeleteReq        core.TicketDeleteRequest
	stateCloseReq          core.StateCloseRequest
	stateCloseCompletedReq core.StateCloseCompletedRequest
	stateDeferReq          core.StateDeferRequest
	stateUndeferReq        core.StateUndeferRequest
	claimListReq           core.ClaimListRequest
	claimAcquireReq        core.ClaimAcquireRequest
	claimNextReq           core.ClaimNextRequest
	readyReq               core.ReadyRequest
	queryListReq           core.QueryListRequest
	queryBlockedReq        core.QueryBlockedRequest
	queryClosableReq       core.QueryClosableRequest
	labelListReq           core.LabelListRequest
	querySearchReq         core.QuerySearchRequest
	relMutateReq           core.RelMutateRequest
	commentSearchReq       core.CommentSearchRequest

	err                    error
	ticketViews            []*core.TicketView
	ticketView             *core.TicketView
	ticketCreateRes        core.TicketCreateResult
	ticketUpdateRes        core.TicketUpdateResult
	ticketDeleteRes        core.TicketDeleteResult
	historyEntries         []crdt.HistoryEntry
	progressRes            core.TicketProgressResult
	stateRes               core.StateTransitionResult
	stateCloseCompletedRes core.StateCloseCompletedResult
	claimReceipt           core.ClaimReceipt
	claimReleaseID         string
	claimBreakRes          core.ClaimBreakResult
	upgradePlan            core.WorkspaceUpgradePlan
	upgradePlanErr         error
	upgradeRes             core.WorkspaceUpgradeResult
	planCalled             bool
	upgradeCalled          bool
	querySearchHits        []core.QuerySearchHit
	tallyRes               core.TallyResult
	relMutateRes           core.RelMutateResult
	relSummaryRes          core.RelSummaryResult
	relGraphRes            core.RelGraphResult
	relTreeRes             core.RelTreeResult
	labelPropagateRes      core.LabelPropagateResult
	labelGroups            []core.LabelListGroup
	commentAddRes          core.CommentAddResult
	commentMatch           core.CommentMatch
	commentMatches         []core.CommentMatch
	workspaceInfo          core.WorkspaceInfo
	doctorReport           core.DoctorReport
	fixResult              core.FixResult
	fixPreview             *core.FixResult // The result of a dry run, if it differs from fixResult.
	fixDryRuns             []bool          // The dryRun argument of every call.
	bundleCreateRes        core.BundleCreateResult
	bundleRestoreRes       core.BundleRestoreResult
	bundleMergeRes         core.BundleMergeResult
	bundleCombineRes       core.BundleCombineResult
	bundleCompareRes       core.BundleCompareResult
}

func (s *stubService) Ready(_ context.Context, req core.ReadyRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.readyReq = "Ready", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubService) TicketCreate(_ context.Context, req core.TicketCreateRequest) (core.TicketCreateResult, error) {
	s.calledMethod, s.shared, s.ticketCreateReq = "TicketCreate", req.Shared, req
	return s.ticketCreateRes, s.err
}

func (s *stubService) TicketShow(_ context.Context, sh core.SharedOptions, rawTicketID string) (*core.TicketView, error) {
	s.calledMethod, s.shared, s.rawID = "TicketShow", sh, rawTicketID
	return s.ticketView, s.err
}

func (s *stubService) TicketUpdate(_ context.Context, req core.TicketUpdateRequest) (core.TicketUpdateResult, error) {
	s.calledMethod, s.shared, s.ticketUpdateReq = "TicketUpdate", req.Shared, req
	return s.ticketUpdateRes, s.err
}

func (s *stubService) TicketDelete(_ context.Context, req core.TicketDeleteRequest) (core.TicketDeleteResult, error) {
	s.calledMethod, s.shared, s.ticketDeleteReq = "TicketDelete", req.Shared, req
	return s.ticketDeleteRes, s.err
}

func (s *stubService) TicketHistory(_ context.Context, sh core.SharedOptions, rawTicketID string) ([]crdt.HistoryEntry, error) {
	s.calledMethod, s.shared, s.rawID = "TicketHistory", sh, rawTicketID
	return s.historyEntries, s.err
}

func (s *stubService) TicketProgress(_ context.Context, sh core.SharedOptions, rawTicketID string) (core.TicketProgressResult, error) {
	s.calledMethod, s.shared, s.rawID = "TicketProgress", sh, rawTicketID
	return s.progressRes, s.err
}

func (s *stubService) StateClose(_ context.Context, req core.StateCloseRequest) (core.StateTransitionResult, error) {
	s.calledMethod, s.shared, s.stateCloseReq = "StateClose", req.Shared, req
	return s.stateRes, s.err
}

func (s *stubService) StateCloseCompleted(_ context.Context, req core.StateCloseCompletedRequest) (core.StateCloseCompletedResult, error) {
	s.calledMethod, s.shared, s.stateCloseCompletedReq = "StateCloseCompleted", req.Shared, req
	return s.stateCloseCompletedRes, s.err
}

func (s *stubService) StateDefer(_ context.Context, req core.StateDeferRequest) (core.StateTransitionResult, error) {
	s.calledMethod, s.shared, s.stateDeferReq = "StateDefer", req.Shared, req
	return s.stateRes, s.err
}

func (s *stubService) StateUndefer(_ context.Context, req core.StateUndeferRequest) (core.StateTransitionResult, error) {
	s.calledMethod, s.shared, s.stateUndeferReq = "StateUndefer", req.Shared, req
	return s.stateRes, s.err
}

func (s *stubService) ClaimList(_ context.Context, req core.ClaimListRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.claimListReq = "ClaimList", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubService) ClaimAcquire(_ context.Context, req core.ClaimAcquireRequest) (core.ClaimReceipt, error) {
	s.calledMethod, s.shared, s.claimAcquireReq = "ClaimAcquire", req.Shared, req
	return s.claimReceipt, s.err
}

func (s *stubService) ClaimNext(_ context.Context, req core.ClaimNextRequest) (core.ClaimReceipt, error) {
	s.calledMethod, s.shared, s.claimNextReq = "ClaimNext", req.Shared, req
	return s.claimReceipt, s.err
}

func (s *stubService) ClaimRelease(_ context.Context, sh core.SharedOptions, rawTicketID string, token core.OptionalToken) (string, error) {
	s.calledMethod, s.shared, s.rawID, s.token = "ClaimRelease", sh, rawTicketID, token
	return s.claimReleaseID, s.err
}

func (s *stubService) ClaimBreak(_ context.Context, sh core.SharedOptions, rawTicketID string) (core.ClaimBreakResult, error) {
	s.calledMethod, s.shared, s.rawID = "ClaimBreak", sh, rawTicketID
	return s.claimBreakRes, s.err
}

func (s *stubService) QueryList(_ context.Context, req core.QueryListRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.queryListReq = "QueryList", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubService) QueryBlocked(_ context.Context, req core.QueryBlockedRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.queryBlockedReq = "QueryBlocked", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubService) QueryClosable(_ context.Context, req core.QueryClosableRequest) ([]*core.TicketView, error) {
	s.calledMethod, s.shared, s.queryClosableReq = "QueryClosable", req.Shared, req
	return s.ticketViews, s.err
}

func (s *stubService) QuerySearch(_ context.Context, req core.QuerySearchRequest) ([]core.QuerySearchHit, error) {
	s.calledMethod, s.shared, s.querySearchReq = "QuerySearch", req.Shared, req
	return s.querySearchHits, s.err
}

func (s *stubService) QueryTally(_ context.Context, sh core.SharedOptions) (core.TallyResult, error) {
	s.calledMethod, s.shared = "QueryTally", sh
	return s.tallyRes, s.err
}

func (s *stubService) RelAdd(_ context.Context, req core.RelMutateRequest) (core.RelMutateResult, error) {
	s.calledMethod, s.shared, s.relMutateReq = "RelAdd", req.Shared, req
	return s.relMutateRes, s.err
}

func (s *stubService) RelRemove(_ context.Context, req core.RelMutateRequest) (core.RelMutateResult, error) {
	s.calledMethod, s.shared, s.relMutateReq = "RelRemove", req.Shared, req
	return s.relMutateRes, s.err
}

func (s *stubService) RelSummary(_ context.Context, sh core.SharedOptions, includeClosed bool) (core.RelSummaryResult, error) {
	s.calledMethod, s.shared, s.includeBool = "RelSummary", sh, includeClosed
	return s.relSummaryRes, s.err
}

func (s *stubService) RelGraph(_ context.Context, sh core.SharedOptions, includeClosed bool) (core.RelGraphResult, error) {
	s.calledMethod, s.shared, s.includeBool = "RelGraph", sh, includeClosed
	return s.relGraphRes, s.err
}

func (s *stubService) RelTree(_ context.Context, sh core.SharedOptions, rawTicketID string, expand core.ExpandMode) (core.RelTreeResult, error) {
	s.calledMethod, s.shared, s.rawID, s.expandMode = "RelTree", sh, rawTicketID, expand
	return s.relTreeRes, s.err
}

func (s *stubService) LabelSet(_ context.Context, sh core.SharedOptions, rawLabel, rawTicketID string) (string, string, string, error) {
	s.calledMethod, s.shared, s.labelArg, s.rawID = "LabelSet", sh, rawLabel, rawTicketID
	return rawTicketID, "k", "v", s.err
}

func (s *stubService) LabelRemove(_ context.Context, sh core.SharedOptions, rawKey, rawTicketID string) (string, string, error) {
	s.calledMethod, s.shared, s.labelArg, s.rawID = "LabelRemove", sh, rawKey, rawTicketID
	return rawTicketID, rawKey, s.err
}

func (s *stubService) LabelPropagate(_ context.Context, sh core.SharedOptions, rawKey, rawTicketID string) (core.LabelPropagateResult, error) {
	s.calledMethod, s.shared, s.labelArg, s.rawID = "LabelPropagate", sh, rawKey, rawTicketID
	return s.labelPropagateRes, s.err
}

func (s *stubService) LabelList(_ context.Context, req core.LabelListRequest) ([]core.LabelListGroup, error) {
	s.calledMethod, s.shared, s.labelListReq = "LabelList", req.Shared, req
	return s.labelGroups, s.err
}

func (s *stubService) CommentAdd(_ context.Context, sh core.SharedOptions, rawTicketID, body string) (core.CommentAddResult, error) {
	s.calledMethod, s.shared, s.rawID, s.bodyArg = "CommentAdd", sh, rawTicketID, body
	return s.commentAddRes, s.err
}

func (s *stubService) CommentShow(_ context.Context, sh core.SharedOptions, rawCommentID string) (core.CommentMatch, error) {
	s.calledMethod, s.shared, s.rawID = "CommentShow", sh, rawCommentID
	return s.commentMatch, s.err
}

func (s *stubService) CommentSearch(_ context.Context, req core.CommentSearchRequest) ([]core.CommentMatch, error) {
	s.calledMethod, s.shared, s.commentSearchReq = "CommentSearch", req.Shared, req
	return s.commentMatches, s.err
}

func (s *stubService) WorkspaceInit(_ context.Context, sh core.SharedOptions, posPrefix string) (core.WorkspaceInfo, error) {
	s.calledMethod, s.shared, s.posPrefix = "WorkspaceInit", sh, posPrefix
	return s.workspaceInfo, s.err
}

func (s *stubService) WorkspaceInfo(_ context.Context, sh core.SharedOptions) (core.WorkspaceInfo, error) {
	s.calledMethod, s.shared = "WorkspaceInfo", sh
	return s.workspaceInfo, s.err
}

func (s *stubService) WorkspaceDoctor(_ context.Context, sh core.SharedOptions) (core.DoctorReport, error) {
	s.calledMethod, s.shared = "WorkspaceDoctor", sh
	return s.doctorReport, s.err
}

func (s *stubService) WorkspaceFix(_ context.Context, sh core.SharedOptions, checkID string, dryRun bool) (core.FixResult, error) {
	s.calledMethod, s.shared, s.checkID, s.dryRun = "WorkspaceFix", sh, checkID, dryRun
	s.fixDryRuns = append(s.fixDryRuns, dryRun)
	if dryRun && s.fixPreview != nil {
		return *s.fixPreview, s.err
	}
	return s.fixResult, s.err
}

func (s *stubService) WorkspaceReset(_ context.Context, sh core.SharedOptions) (core.WorkspaceInfo, error) {
	s.calledMethod, s.shared = "WorkspaceReset", sh
	return s.workspaceInfo, s.err
}

func (s *stubService) PlanWorkspaceUpgrade(_ context.Context, sh core.SharedOptions) (core.WorkspaceUpgradePlan, error) {
	s.planCalled = true
	s.calledMethod, s.shared = "PlanWorkspaceUpgrade", sh
	if s.upgradePlanErr != nil {
		return core.WorkspaceUpgradePlan{}, s.upgradePlanErr
	}
	return s.upgradePlan, s.err
}

func (s *stubService) WorkspaceUpgrade(_ context.Context, sh core.SharedOptions) (core.WorkspaceUpgradeResult, error) {
	s.upgradeCalled = true
	s.calledMethod, s.shared = "WorkspaceUpgrade", sh
	return s.upgradeRes, s.err
}

func (s *stubService) BundleCreate(_ context.Context, sh core.SharedOptions, outputPath string, outputSet, overwrite bool) (core.BundleCreateResult, error) {
	s.calledMethod, s.shared, s.outputPath, s.outputSet, s.overwrite = "BundleCreate", sh, outputPath, outputSet, overwrite
	return s.bundleCreateRes, s.err
}

func (s *stubService) BundleRestore(_ context.Context, sh core.SharedOptions, inputPath string, toleranceSeconds int64) (core.BundleRestoreResult, error) {
	s.calledMethod, s.shared, s.inputPath, s.toleranceSec = "BundleRestore", sh, inputPath, toleranceSeconds
	return s.bundleRestoreRes, s.err
}

func (s *stubService) BundleMerge(_ context.Context, sh core.SharedOptions, inputPath string, dryRun bool, toleranceSeconds int64) (core.BundleMergeResult, error) {
	s.calledMethod, s.shared, s.inputPath, s.dryRun, s.toleranceSec = "BundleMerge", sh, inputPath, dryRun, toleranceSeconds
	return s.bundleMergeRes, s.err
}

func (s *stubService) BundleCombine(_ context.Context, sh core.SharedOptions, inputs []string, outputPath string, overwrite bool) (core.BundleCombineResult, error) {
	s.calledMethod, s.shared, s.inputs, s.outputPath, s.overwrite = "BundleCombine", sh, inputs, outputPath, overwrite
	return s.bundleCombineRes, s.err
}

func (s *stubService) BundleCompare(_ context.Context, sh core.SharedOptions, inputPath, toBundlePath string, toBundleSet bool) (core.BundleCompareResult, error) {
	s.calledMethod, s.shared, s.inputPath, s.toBundlePath, s.toBundleSet = "BundleCompare", sh, inputPath, toBundlePath, toBundleSet
	return s.bundleCompareRes, s.err
}

func noTTYOpener(t *testing.T) nitpicking.TerminalOpener {
	t.Helper()
	return func() (io.Reader, io.Writer, func() error, error) {
		return nil, nil, nil, errors.New("no controlling terminal")
	}
}

type autoConfirmTTY struct {
	replyTransform func(displayCode string) string
	promptBuf      bytes.Buffer
	reader         *bytes.Reader
	opened         bool
}

func (a *autoConfirmTTY) Write(p []byte) (int, error) {
	n, err := a.promptBuf.Write(p)
	if a.reader == nil {
		if idx := strings.Index(a.promptBuf.String(), "Type "); idx >= 0 {
			rest := a.promptBuf.String()[idx+len("Type "):]
			if code, _, ok := strings.Cut(rest, " "); ok {
				reply := code + "\n"
				if a.replyTransform != nil {
					reply = a.replyTransform(code)
				}
				a.reader = bytes.NewReader([]byte(reply))
			}
		}
	}
	return n, err
}

func (a *autoConfirmTTY) Read(p []byte) (int, error) {
	if a.reader == nil {
		return 0, io.EOF
	}
	return a.reader.Read(p)
}

func (a *autoConfirmTTY) opener() nitpicking.TerminalOpener {
	return func() (io.Reader, io.Writer, func() error, error) {
		a.opened = true
		return a, a, func() error { return nil }, nil
	}
}

func runNP(t *testing.T, svc nitpicking.Service, env shared.EnvLookup, args ...string) (int, string, string) {
	t.Helper()
	return runNPWithOpener(t, svc, env, noTTYOpener(t), args...)
}

func runNPConfirmed(t *testing.T, svc nitpicking.Service, env shared.EnvLookup, args ...string) (int, string, string) {
	t.Helper()
	tty := &autoConfirmTTY{}
	code, out, errOut := runNPWithOpener(t, svc, env, tty.opener(), args...)
	if !tty.opened {
		t.Fatalf("expected %v to prompt controlling terminal", args)
	}
	return code, out, errOut
}

func runNPWithOpener(t *testing.T, svc nitpicking.Service, env shared.EnvLookup, opener nitpicking.TerminalOpener, args ...string) (int, string, string) {
	t.Helper()
	if env == nil {
		env = func(k string) string {
			if k == "NO_COLOR" {
				return "1"
			}
			return ""
		}
	}
	var outBuf, errBuf bytes.Buffer
	streams := shared.IOStreams{
		Stdin:  strings.NewReader(""),
		Stdout: &outBuf,
		Stderr: &errBuf,
	}
	now := fixedClock{time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}
	code := nitpicking.RunWithTerminalOpener(t.Context(), svc, now, cryptoRNG{}, streams, env, "/work", append([]string{"nitpicking"}, args...), opener)
	return code, outBuf.String(), errBuf.String()
}

func sampleTicket() *core.TicketView {
	ts := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC).UnixMilli()
	return &core.TicketView{
		TicketID:    "APP-aaaaaa",
		Title:       "Sample ticket",
		Priority:    crdt.PriorityP1,
		State:       crdt.StateOpen,
		Author:      "alice",
		Labels:      map[string]string{"env": "prod"},
		CreatedAtMS: ts,
		Ready:       true,
		Claimed:     true,
		ClaimAuthor: new("alice"),
		ClaimedAtMS: new(ts),
	}
}

func TestNitpicking_All45LeafCommands_Wiring(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC).UnixMilli()
	npShared := func(author string) core.SharedOptions {
		return core.SharedOptions{Mode: core.ModeNitpicking, Author: author, CWD: "/work"}
	}

	t.Run("ready", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketViews: []*core.TicketView{sampleTicket()}}

		// When
		code, out, errOut := runNP(t, stub, nil,
			"ready", "--label", "env:prod", "--parent", "APP-000000", "--ancestors", "some",
			"--priority", "P1", "--created-by", "alice", "--order-by", "priority:asc", "--no-trunc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "Ready" || !strings.Contains(out, "APP-aaaaaa") {
			t.Fatalf("code=%d err=%q out=%q", code, errOut, out)
		}
		want := core.ReadyRequest{
			Shared:       npShared(""),
			Labels:       []string{"env:prod"},
			Parent:       "APP-000000",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Priorities:   []string{"P1"},
			CreatedBy:    "alice",
			CreatedBySet: true,
			OrderBy:      []string{"priority:asc"},
		}
		if diff := cmp.Diff(want, stub.readyReq); diff != "" {
			t.Fatalf("ReadyRequest mismatch:\n%s", diff)
		}
	})

	t.Run("ticket create", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketCreateRes: core.TicketCreateResult{
			TicketID: "APP-111111", CreatedAtMS: ts, Claimed: true, ClaimToken: "npt_tok", ClaimAuthor: "alice", ClaimedAtMS: ts,
		}}

		// When
		code, out, errOut := runNP(t, stub, nil, "ticket", "create",
			"--title", "T", "--description", "D", "--acceptance-criteria", "AC",
			"--priority", "P1", "--state", "deferred", "--parent", "APP-000000",
			"--label", "env:prod", "--claim", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketCreate" || !strings.Contains(out, "npt_tok") {
			t.Fatalf("code=%d err=%q out=%q", code, errOut, out)
		}
		want := core.TicketCreateRequest{
			Shared:             npShared("alice"),
			Title:              "T",
			Description:        "D",
			AcceptanceCriteria: "AC",
			Priority:           crdt.PriorityP1,
			State:              crdt.StateDeferred,
			Parent:             new("APP-000000"),
			Labels:             []core.LabelPair{{Key: "env", Value: "prod"}},
			Claim:              true,
		}
		if diff := cmp.Diff(want, stub.ticketCreateReq); diff != "" {
			t.Fatalf("TicketCreateRequest mismatch:\n%s", diff)
		}
	})

	t.Run("ticket show", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketView: sampleTicket()}

		// When
		code, out, errOut := runNP(t, stub, nil, "ticket", "show", "APP-aaaaaa", "--include-comments")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketShow" || stub.rawID != "APP-aaaaaa" || !strings.Contains(out, "APP-aaaaaa") {
			t.Fatalf("code=%d err=%q id=%q", code, errOut, stub.rawID)
		}
	})

	t.Run("ticket update setters", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketUpdateRes: core.TicketUpdateResult{TicketID: "APP-aaaaaa"}}

		// When
		code, _, errOut := runNP(t, stub, nil, "ticket", "update", "APP-aaaaaa",
			"--title", "New", "--description", "D2", "--acceptance-criteria", "AC2", "--priority", "P0", "--parent", "APP-000000", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketUpdate" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.TicketUpdateRequest{
			Shared:             npShared("alice"),
			TicketID:           "APP-aaaaaa",
			Title:              new("New"),
			Description:        new("D2"),
			AcceptanceCriteria: new("AC2"),
			Priority:           new(crdt.PriorityP0),
			ParentSet:          true,
			Parent:             new("APP-000000"),
		}
		if diff := cmp.Diff(want, stub.ticketUpdateReq); diff != "" {
			t.Fatalf("TicketUpdateRequest mismatch:\n%s", diff)
		}
	})

	t.Run("ticket update clear flags", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketUpdateRes: core.TicketUpdateResult{TicketID: "APP-aaaaaa"}}

		// When
		code, _, errOut := runNP(t, stub, nil, "ticket", "update", "APP-aaaaaa",
			"--clear-description", "--clear-acceptance-criteria", "--clear-parent", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketUpdate" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.TicketUpdateRequest{
			Shared:             npShared("alice"),
			TicketID:           "APP-aaaaaa",
			Description:        new(""),
			AcceptanceCriteria: new(""),
			ParentSet:          true,
			Parent:             nil,
		}
		if diff := cmp.Diff(want, stub.ticketUpdateReq); diff != "" {
			t.Fatalf("TicketUpdateRequest mismatch:\n%s", diff)
		}
	})

	t.Run("ticket delete", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketDeleteRes: core.TicketDeleteResult{
			TicketID: "APP-aaaaaa", HadChildren: true, ChildrenMode: core.ChildrenDetach, DeletedCount: 1, DetachedCount: 1,
			TicketOutcomes: []core.TicketDeleteOutcome{{TicketID: "APP-aaaaaa", Outcome: "deleted"}},
		}}

		// When
		code, out, errOut := runNPConfirmed(t, stub, nil, "ticket", "delete", "APP-aaaaaa", "--children", "detach", "--claim-token", "tok", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketDelete" || !strings.Contains(out, "APP-aaaaaa") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.TicketDeleteRequest{
			Shared:   npShared("alice"),
			TicketID: "APP-aaaaaa",
			Children: core.ChildrenDetach,
			Token:    core.OptionalToken{Present: true, Value: "tok"},
		}
		if diff := cmp.Diff(want, stub.ticketDeleteReq); diff != "" {
			t.Fatalf("TicketDeleteRequest mismatch:\n%s", diff)
		}
	})

	t.Run("ticket history", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{historyEntries: []crdt.HistoryEntry{{OpID: "1", OpType: crdt.OpTicketCreate, Author: "alice", WallTimeMS: uint64(ts), Payload: crdt.HistoryPayload{Title: "Sample", Priority: crdt.PriorityP2, State: crdt.StateOpen}}}} // #nosec G115 -- fixed test timestamp

		// When
		code, out, errOut := runNP(t, stub, nil, "ticket", "history", "APP-aaaaaa", "--oneline")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketHistory" || stub.rawID != "APP-aaaaaa" || !strings.Contains(out, "ticket_create") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("ticket progress", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{progressRes: core.TicketProgressResult{TicketID: "APP-aaaaaa", Closed: 1, Total: 1, DescendantsClosed: true}}

		// When
		code, out, errOut := runNP(t, stub, nil, "ticket", "progress", "APP-aaaaaa")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "TicketProgress" || stub.rawID != "APP-aaaaaa" || !strings.Contains(out, "APP-aaaaaa") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("state close", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{stateRes: core.StateTransitionResult{TransitionedIDs: []string{"APP-aaaaaa"}}}

		// When
		code, _, errOut := runNP(t, stub, nil, "state", "close", "APP-aaaaaa", "--reason", "Done", "--claim-token", "tok", "--retain-claim", "--cascade", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateClose" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.StateCloseRequest{
			Shared:        npShared("alice"),
			TicketID:      "APP-aaaaaa",
			ClosingReason: "Done",
			Token:         core.OptionalToken{Present: true, Value: "tok"},
			RetainClaim:   true,
			Cascade:       true,
		}
		if diff := cmp.Diff(want, stub.stateCloseReq); diff != "" {
			t.Fatalf("StateCloseRequest mismatch:\n%s", diff)
		}
	})

	t.Run("state close-completed", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{stateCloseCompletedRes: core.StateCloseCompletedResult{DryRun: true, Entries: []core.CloseCompletedEntry{{TicketID: "APP-000000", Outcome: "would_close"}}}}

		// When
		code, out, errOut := runNP(t, stub, nil, "state", "close-completed", "--reason", "All done", "--label", "env:prod", "--on-claimed", "skip", "--dry-run", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateCloseCompleted" || !strings.Contains(out, "APP-000000") {
			t.Fatalf("code=%d err=%q out=%q", code, errOut, out)
		}
		want := core.StateCloseCompletedRequest{
			Shared:           npShared("alice"),
			ClosingReason:    "All done",
			ClosingReasonSet: true,
			Labels:           []string{"env:prod"},
			Priorities:       []string{},
			OnClaimed:        core.OnClaimedSkip,
			DryRun:           true,
		}
		if diff := cmp.Diff(want, stub.stateCloseCompletedReq); diff != "" {
			t.Fatalf("StateCloseCompletedRequest mismatch:\n%s", diff)
		}
	})

	t.Run("state close-completed omitted reason dry-run", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{stateCloseCompletedRes: core.StateCloseCompletedResult{DryRun: true, Entries: []core.CloseCompletedEntry{{TicketID: "APP-000000", Outcome: "would_close"}}}}

		// When
		code, out, errOut := runNP(t, stub, nil, "state", "close-completed", "--dry-run", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateCloseCompleted" || !strings.Contains(out, "APP-000000") {
			t.Fatalf("code=%d err=%q out=%q", code, errOut, out)
		}
		want := core.StateCloseCompletedRequest{
			Shared:           npShared("alice"),
			ClosingReason:    "",
			ClosingReasonSet: false,
			Labels:           []string{},
			Priorities:       []string{},
			OnClaimed:        core.OnClaimedFail,
			DryRun:           true,
		}
		if diff := cmp.Diff(want, stub.stateCloseCompletedReq); diff != "" {
			t.Fatalf("StateCloseCompletedRequest mismatch:\n%s", diff)
		}
	})

	t.Run("state close-completed explicit empty reason dry-run forwards flag as set", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, _, errOut := runNP(t, stub, nil, "state", "close-completed", "--reason", "", "--dry-run", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateCloseCompleted" {
			t.Fatalf("code=%d err=%q called=%q", code, errOut, stub.calledMethod)
		}
		want := core.StateCloseCompletedRequest{
			Shared:           npShared("alice"),
			ClosingReason:    "",
			ClosingReasonSet: true,
			Labels:           []string{},
			Priorities:       []string{},
			OnClaimed:        core.OnClaimedFail,
			DryRun:           true,
		}
		if diff := cmp.Diff(want, stub.stateCloseCompletedReq); diff != "" {
			t.Fatalf("StateCloseCompletedRequest mismatch:\n%s", diff)
		}
	})

	t.Run("state defer", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{stateRes: core.StateTransitionResult{TransitionedIDs: []string{"APP-aaaaaa"}}}

		// When
		code, _, errOut := runNP(t, stub, nil, "state", "defer", "APP-aaaaaa", "--claim-token", "tok", "--retain-claim", "--cascade", "--on-claimed", "skip", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateDefer" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.StateDeferRequest{
			Shared:       npShared("alice"),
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
	})

	t.Run("state undefer", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{stateRes: core.StateTransitionResult{TransitionedIDs: []string{"APP-aaaaaa"}}}

		// When
		code, _, errOut := runNP(t, stub, nil, "state", "undefer", "--label", "env:prod", "--cascade", "--on-claimed", "skip", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateUndefer" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.StateUndeferRequest{
			Shared:       npShared("alice"),
			Labels:       []string{"env:prod"},
			Priorities:   []string{},
			Cascade:      true,
			OnClaimed:    core.OnClaimedSkip,
			OnClaimedSet: true,
		}
		if diff := cmp.Diff(want, stub.stateUndeferReq); diff != "" {
			t.Fatalf("StateUndeferRequest mismatch:\n%s", diff)
		}
	})

	t.Run("claim list", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketViews: []*core.TicketView{sampleTicket()}}

		// When
		code, _, errOut := runNP(t, stub, nil, "claim", "list",
			"--state", "open", "--label", "k:v", "--priority", "P1",
			"--parent", "APP-pppppp", "--ancestors", "some", "--descendants", "none",
			"--not-ready", "--created-by", "alice", "--order-by", "priority:asc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimList" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.ClaimListRequest{
			Shared:       npShared(""),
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
	})

	t.Run("claim acquire", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{claimReceipt: core.ClaimReceipt{TicketID: "APP-aaaaaa", ClaimToken: "npt_tok", ClaimAuthor: "alice", ClaimedAtMS: ts}}

		// When
		code, out, errOut := runNP(t, stub, nil, "claim", "acquire", "APP-aaaaaa",
			"--label", "k:v", "--parent", "APP-pppppp", "--ancestors", "some", "--descendants", "none",
			"--state", "open", "--priority", "P1", "--ready", "--created-by", "alice", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimAcquire" || !strings.Contains(out, "npt_tok") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.ClaimAcquireRequest{
			Shared:       npShared("alice"),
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
	})

	t.Run("claim next", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{claimReceipt: core.ClaimReceipt{TicketID: "APP-aaaaaa", ClaimToken: "npt_tok", ClaimAuthor: "alice", ClaimedAtMS: ts}}

		// When
		code, out, errOut := runNP(t, stub, nil, "claim", "next",
			"--label", "k:v", "--parent", "APP-pppppp", "--ancestors", "some",
			"--priority", "P1", "--created-by", "alice", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimNext" || !strings.Contains(out, "npt_tok") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.ClaimNextRequest{
			Shared:       npShared("alice"),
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
	})

	t.Run("claim release", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{claimReleaseID: "APP-aaaaaa"}

		// When
		code, out, errOut := runNP(t, stub, nil, "claim", "release", "APP-aaaaaa", "--claim-token", "npt_tok")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimRelease" || stub.rawID != "APP-aaaaaa" || !stub.token.Present || stub.token.Value != "npt_tok" || !strings.Contains(out, "APP-aaaaaa") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("claim break claimed and unclaimed", func(t *testing.T) {
		t.Parallel()

		// Given
		stubClaimed := &stubService{claimBreakRes: core.ClaimBreakResult{TicketID: "APP-aaaaaa", WasClaimed: true, ClaimAuthor: "bob", ClaimedAtMS: ts}}
		stubUnclaimed := &stubService{claimBreakRes: core.ClaimBreakResult{TicketID: "APP-aaaaaa", WasClaimed: false}}

		// When
		code1, out1, err1 := runNPConfirmed(t, stubClaimed, nil, "claim", "break", "APP-aaaaaa")
		code2, out2, err2 := runNPConfirmed(t, stubUnclaimed, nil, "claim", "break", "APP-aaaaaa")

		// Then
		if code1 != 0 || err1 != "" || !strings.Contains(out1, "Claim broken") {
			t.Fatalf("claimed break: code=%d err=%q out=%q", code1, err1, out1)
		}
		if code2 != 0 || err2 != "" || !strings.Contains(out2, "No active claim") {
			t.Fatalf("unclaimed break: code=%d err=%q out=%q", code2, err2, out2)
		}
	})

	t.Run("query list", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketViews: []*core.TicketView{sampleTicket()}}

		// When
		code, _, errOut := runNP(t, stub, nil, "query", "list", "--state", "open", "--label", "k:v", "--priority", "P1", "--parent", "APP-000000", "--ancestors", "some", "--descendants", "none", "--claimed", "--unclaimed", "--ready", "--not-ready", "--created-by", "alice", "--order-by", "priority:asc", "--no-trunc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryList" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.QueryListRequest{
			Shared:       npShared(""),
			States:       []string{"open"},
			Labels:       []string{"k:v"},
			Priorities:   []string{"P1"},
			Parent:       "APP-000000",
			ParentSet:    true,
			Ancestors:    []string{"some"},
			Descendants:  []string{"none"},
			Claimed:      true,
			Unclaimed:    true,
			Ready:        true,
			NotReady:     true,
			CreatedBy:    "alice",
			CreatedBySet: true,
			OrderBy:      []string{"priority:asc"},
		}
		if diff := cmp.Diff(want, stub.queryListReq); diff != "" {
			t.Fatalf("QueryListRequest mismatch:\n%s", diff)
		}
	})

	t.Run("query list --root emits deprecation warning on stderr and keeps stdout clean", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketViews: []*core.TicketView{sampleTicket()}}

		// When
		code, out, errOut := runNP(t, stub, nil, "query", "list", "--root")

		// Then
		if code != 0 || stub.calledMethod != "QueryList" || !stub.queryListReq.Root {
			t.Fatalf("code=%d method=%q root=%v err=%q", code, stub.calledMethod, stub.queryListReq.Root, errOut)
		}
		if !strings.Contains(errOut, "--root") || !strings.Contains(errOut, "--ancestors=none") {
			t.Fatalf("expected deprecation warning mentioning --root and --ancestors=none on stderr, got %q", errOut)
		}
		if strings.Contains(out, "deprecated") {
			t.Fatalf("deprecation warning leaked into stdout: %q", out)
		}
	})

	t.Run("query list --root does not emit deprecation warning on error", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{err: core.NewError(core.CategoryValidationError, "duplicate_flag", "Conflicting flags", "conflict")}

		// When
		code, out, errOut := runNP(t, stub, nil, "query", "list", "--root", "--ancestors", "none")

		// Then
		if code != 2 || out != "" {
			t.Fatalf("expected exit 2 and empty stdout, got code=%d out=%q err=%q", code, out, errOut)
		}
		if strings.Contains(errOut, "Warning: --root is deprecated") {
			t.Fatalf("unexpected deprecation warning on failed invocation: %q", errOut)
		}
	})

	t.Run("query list help shows ancestors and descendants and hides root", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, out, errOut := runNP(t, stub, nil, "query", "list", "--help")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, "--ancestors") || !strings.Contains(out, "--descendants") {
			t.Fatalf("expected --ancestors and --descendants in query list --help, got:\n%s", out)
		}
		if strings.Contains(out, "[ --ancestors") || strings.Contains(out, "[ --descendants") {
			t.Fatalf("single-occurrence flags must not render as repeatable in query list --help, got:\n%s", out)
		}
		if strings.Contains(out, "--root") {
			t.Fatalf("deprecated --root must be hidden from query list --help, got:\n%s", out)
		}
	})

	t.Run("query blocked", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketViews: []*core.TicketView{sampleTicket()}}

		// When
		code, _, errOut := runNP(t, stub, nil,
			"query", "blocked", "--label", "k:v", "--parent", "APP-000000",
			"--ancestors", "some", "--descendants", "none", "--priority", "P1",
			"--claimed", "--unclaimed", "--created-by", "alice", "--order-by", "priority:asc", "--no-trunc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryBlocked" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.QueryBlockedRequest{
			Shared:       npShared(""),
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
	})

	t.Run("query closable", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{ticketViews: []*core.TicketView{sampleTicket()}}

		// When
		code, _, errOut := runNP(t, stub, nil,
			"query", "closable", "--label", "k:v", "--parent", "APP-000000",
			"--ancestors", "some", "--priority", "P1", "--claimed", "--unclaimed",
			"--created-by", "alice", "--order-by", "priority:asc", "--no-trunc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryClosable" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.QueryClosableRequest{
			Shared:       npShared(""),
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
	})

	t.Run("query search", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{querySearchHits: []core.QuerySearchHit{{Ticket: sampleTicket()}}}

		// When
		code, _, errOut := runNP(t, stub, nil,
			"query", "search", "needle", "--include-comments", "--state", "open",
			"--label", "k:v", "--priority", "P1", "--parent", "APP-000000",
			"--ancestors", "some", "--descendants", "none",
			"--claimed", "--unclaimed", "--ready", "--not-ready", "--created-by", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QuerySearch" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.QuerySearchRequest{
			Shared:          npShared(""),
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
	})

	t.Run("query tally", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{tallyRes: core.TallyResult{
			Total:           1,
			Open:            1,
			Ready:           1,
			Comments:        core.TallyComments{Total: 3, Open: 2, Deferred: 1, Closed: 0},
			ReasonsNotReady: map[string]int{},
		}}

		// When
		code, out, errOut := runNP(t, stub, nil, "query", "tally")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "QueryTally" || !strings.Contains(out, "Workspace Tally") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		for _, want := range []string{"Comments (3 total)", "open: 2", "deferred: 1", "closed: 0"} {
			if !strings.Contains(out, want) {
				t.Fatalf("expected %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("rel add", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, _, errOut := runNP(t, stub, nil, "rel", "add", "--source", "APP-aaaaaa", "--type", "blocks", "--target", "APP-bbbbbb", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelAdd" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.RelMutateRequest{Shared: npShared("alice"), Source: "APP-aaaaaa", Type: core.RelBlocks, Target: "APP-bbbbbb"}
		if diff := cmp.Diff(want, stub.relMutateReq); diff != "" {
			t.Fatalf("RelMutateRequest mismatch:\n%s", diff)
		}
	})

	t.Run("rel remove", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, _, errOut := runNP(t, stub, nil, "rel", "remove", "--source", "APP-aaaaaa", "--type", "blocks", "--target", "APP-bbbbbb", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelRemove" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.RelMutateRequest{Shared: npShared("alice"), Source: "APP-aaaaaa", Type: core.RelBlocks, Target: "APP-bbbbbb"}
		if diff := cmp.Diff(want, stub.relMutateReq); diff != "" {
			t.Fatalf("RelMutateRequest mismatch:\n%s", diff)
		}
	})

	t.Run("rel summary", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, _, errOut := runNP(t, stub, nil, "rel", "summary", "--include-closed")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelSummary" || !stub.includeBool {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("rel graph", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, _, errOut := runNP(t, stub, nil, "rel", "graph", "--include-closed", "--no-trunc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelGraph" || !stub.includeBool {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("rel tree", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{relTreeRes: core.RelTreeResult{Root: &core.TreeNode{TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, State: crdt.StateOpen}, FocusedID: "APP-aaaaaa", Expand: core.ExpandSiblings}}

		// When
		code, _, errOut := runNP(t, stub, nil, "rel", "tree", "APP-aaaaaa", "--expand", "siblings", "--no-trunc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "RelTree" || stub.rawID != "APP-aaaaaa" || stub.expandMode != core.ExpandSiblings {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("rel tree deprecated --ticket emits warning on success only", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{relTreeRes: core.RelTreeResult{Root: &core.TreeNode{TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, State: crdt.StateOpen}, FocusedID: "APP-aaaaaa", Expand: core.ExpandTarget}}

		// When
		code, out, errOut := runNP(t, stub, nil, "rel", "tree", "--ticket", "APP-aaaaaa")

		// Then
		if code != 0 || stub.calledMethod != "RelTree" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("code=%d out=%q err=%q method=%q id=%q", code, out, errOut, stub.calledMethod, stub.rawID)
		}
		if !strings.Contains(errOut, "--ticket") || !strings.Contains(errOut, "positional") {
			t.Fatalf("expected deprecation warning mentioning --ticket and positional on stderr, got %q", errOut)
		}
		if strings.Contains(out, "Warning:") {
			t.Fatalf("stdout must stay clean of deprecation warning, got %q", out)
		}
	})

	t.Run("rel tree deprecated --ticket does not emit warning on error", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{err: core.NewError(core.CategoryNotFound, "ticket_not_found", "Not found", "missing")}

		// When
		code, out, errOut := runNP(t, stub, nil, "rel", "tree", "--ticket", "APP-aaaaaa")

		// Then
		if code != 3 || out != "" {
			t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
		}
		if strings.Contains(errOut, "Warning: --ticket is deprecated") {
			t.Fatalf("must not emit deprecation warning on error, got %q", errOut)
		}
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
				stub := &stubService{}

				// When
				code, out, errOut := runNP(t, stub, nil, tc.args...)

				// Then
				if code != 2 || out != "" || errOut == "" || stub.calledMethod != "" {
					t.Fatalf("expected exit 2 without calling service, got code=%d out=%q err=%q method=%q", code, out, errOut, stub.calledMethod)
				}
			})
		}
	})

	t.Run("rel tree --help shows positional <ticket_id> and omits deprecated --ticket", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, out, errOut := runNP(t, stub, nil, "rel", "tree", "--help")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, "<ticket_id>") {
			t.Fatalf("expected <ticket_id> in rel tree --help, got:\n%s", out)
		}
		if strings.Contains(out, "--ticket") {
			t.Fatalf("deprecated --ticket must be omitted from rel tree --help, got:\n%s", out)
		}
	})

	t.Run("label set", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, _, errOut := runNP(t, stub, nil, "label", "set", "env:prod", "--ticket", "APP-aaaaaa", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "LabelSet" || stub.labelArg != "env:prod" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("label remove", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, _, errOut := runNP(t, stub, nil, "label", "remove", "env", "--ticket", "APP-aaaaaa", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "LabelRemove" || stub.labelArg != "env" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("label propagate", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{labelPropagateRes: core.LabelPropagateResult{Key: "env", Value: "prod", UpdatedIDs: []string{"APP-bbbbbb"}}}

		// When
		code, _, errOut := runNP(t, stub, nil, "label", "propagate", "env", "--ticket", "APP-aaaaaa", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "LabelPropagate" || stub.labelArg != "env" || stub.rawID != "APP-aaaaaa" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("label list", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{labelGroups: []core.LabelListGroup{{Key: "env", Values: []core.LabelValueStat{{Value: "prod", Total: 1, Open: 1}}}}}

		// When
		code, _, errOut := runNP(t, stub, nil, "label", "list", "--ancestors", "some", "--descendants", "none", "--no-trunc")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "LabelList" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.LabelListRequest{
			Shared:      npShared(""),
			Ancestors:   []string{"some"},
			Descendants: []string{"none"},
		}
		if diff := cmp.Diff(want, stub.labelListReq); diff != "" {
			t.Fatalf("LabelListRequest mismatch:\n%s", diff)
		}
	})

	t.Run("label list rejects --root", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, out, errOut := runNP(t, stub, nil, "label", "list", "--root")

		// Then
		if code != 2 || out != "" || errOut == "" || stub.calledMethod != "" {
			t.Fatalf("expected validation error exit 2, got code=%d out=%q err=%q called=%q", code, out, errOut, stub.calledMethod)
		}
	})

	t.Run("label list help shows ancestors and descendants and omits root", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, out, errOut := runNP(t, stub, nil, "label", "list", "--help")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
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
		stub := &stubService{commentAddRes: core.CommentAddResult{CommentID: "APP-aaaaaa-c000001", CreatedAtMS: ts}}

		// When
		code, _, errOut := runNP(t, stub, nil, "comment", "add", "APP-aaaaaa", "--body", "hi", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "CommentAdd" || stub.rawID != "APP-aaaaaa" || stub.bodyArg != "hi" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("comment add deprecated --ticket emits warning on success only", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{commentAddRes: core.CommentAddResult{CommentID: "APP-aaaaaa-c000001", CreatedAtMS: ts}}

		// When
		code, out, errOut := runNP(t, stub, nil, "comment", "add", "--ticket", "APP-aaaaaa", "--body", "hi", "--author", "alice")

		// Then
		if code != 0 || stub.calledMethod != "CommentAdd" || stub.rawID != "APP-aaaaaa" || stub.bodyArg != "hi" {
			t.Fatalf("code=%d out=%q err=%q method=%q id=%q", code, out, errOut, stub.calledMethod, stub.rawID)
		}
		if !strings.Contains(errOut, "--ticket") || !strings.Contains(errOut, "positional") {
			t.Fatalf("expected deprecation warning mentioning --ticket and positional on stderr, got %q", errOut)
		}
		if strings.Contains(out, "Warning:") {
			t.Fatalf("stdout must stay clean of deprecation warning, got %q", out)
		}
	})

	t.Run("comment add deprecated --ticket does not emit warning on error", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{err: core.NewError(core.CategoryNotFound, "ticket_not_found", "Not found", "missing")}

		// When
		code, out, errOut := runNP(t, stub, nil, "comment", "add", "--ticket", "APP-aaaaaa", "--body", "hi", "--author", "alice")

		// Then
		if code != 3 || out != "" {
			t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
		}
		if strings.Contains(errOut, "Warning: --ticket is deprecated") {
			t.Fatalf("must not emit deprecation warning on error, got %q", errOut)
		}
	})

	t.Run("comment add rejects combined positional and --ticket, missing ID, and extra args", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			args []string
		}{
			{name: "same ID", args: []string{"comment", "add", "APP-aaaaaa", "--ticket", "APP-aaaaaa", "--body", "hi", "--author", "alice"}},
			{name: "same ID differing case", args: []string{"comment", "add", "APP-aaaaaa", "--ticket", "app-AAAAAA", "--body", "hi", "--author", "alice"}},
			{name: "different IDs", args: []string{"comment", "add", "APP-aaaaaa", "--ticket", "APP-bbbbbb", "--body", "hi", "--author", "alice"}},
			{name: "missing ticket ID", args: []string{"comment", "add", "--body", "hi", "--author", "alice"}},
			{name: "extra positional arg", args: []string{"comment", "add", "APP-aaaaaa", "APP-bbbbbb", "--body", "hi", "--author", "alice"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubService{}

				// When
				code, out, errOut := runNP(t, stub, nil, tc.args...)

				// Then
				if code != 2 || out != "" || errOut == "" || stub.calledMethod != "" {
					t.Fatalf("expected exit 2 without calling service, got code=%d out=%q err=%q method=%q", code, out, errOut, stub.calledMethod)
				}
			})
		}
	})

	t.Run("comment add --help shows positional <ticket_id> and omits deprecated --ticket", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, out, errOut := runNP(t, stub, nil, "comment", "add", "--help")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, "<ticket_id>") {
			t.Fatalf("expected <ticket_id> in comment add --help, got:\n%s", out)
		}
		if strings.Contains(out, "--ticket") {
			t.Fatalf("deprecated --ticket must be omitted from comment add --help, got:\n%s", out)
		}
	})

	t.Run("comment show", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{commentMatch: core.CommentMatch{TicketID: "APP-aaaaaa", Comment: core.CommentView{CommentID: "APP-aaaaaa-c000001", Author: "alice", Body: "hi", CreatedAtMS: ts}}}

		// When
		code, _, errOut := runNP(t, stub, nil, "comment", "show", "APP-aaaaaa-c000001")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "CommentShow" || stub.rawID != "APP-aaaaaa-c000001" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("comment search", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{commentMatches: []core.CommentMatch{{TicketID: "APP-aaaaaa", Comment: core.CommentView{CommentID: "APP-aaaaaa-c000001", Author: "alice", Body: "hi", CreatedAtMS: ts}}}}

		// When
		code, _, errOut := runNP(t, stub, nil,
			"comment", "search", "hi", "--ticket", "APP-aaaaaa", "--comment-author", "alice",
			"--label", "k:v", "--parent", "APP-000000", "--ancestors", "some", "--descendants", "none",
			"--state", "open", "--priority", "P1", "--claimed", "--unclaimed", "--ready", "--not-ready",
			"--created-by", "bob", "--tree", "APP-000000", "--related-to", "APP-bbbbbb")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "CommentSearch" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		want := core.CommentSearchRequest{
			Shared:           npShared(""),
			Query:            "hi",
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
	})

	t.Run("workspace init with and without positional prefix", func(t *testing.T) {
		t.Parallel()

		// Given
		stubPos := &stubService{workspaceInfo: core.WorkspaceInfo{Path: "/work/.np", Prefix: "APP", ReplicaID: "rep-1"}}
		stubFlag := &stubService{workspaceInfo: core.WorkspaceInfo{Path: "/work/.np", Prefix: "FLAG", ReplicaID: "rep-1"}}

		// When
		code1, _, err1 := runNPConfirmed(t, stubPos, nil, "workspace", "init", "APP")
		code2, _, err2 := runNPConfirmed(t, stubFlag, nil, "workspace", "init", "--prefix", "FLAG")

		// Then
		if code1 != 0 || err1 != "" || stubPos.posPrefix != "APP" {
			t.Fatalf("positional init: code=%d err=%q pos=%q", code1, err1, stubPos.posPrefix)
		}
		if code2 != 0 || err2 != "" || stubFlag.posPrefix != "" || stubFlag.shared.ExplicitPrefix != "FLAG" {
			t.Fatalf("flag init: code=%d err=%q pos=%q pref=%q", code2, err2, stubFlag.posPrefix, stubFlag.shared.ExplicitPrefix)
		}
	})

	t.Run("workspace info", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{workspaceInfo: core.WorkspaceInfo{Path: "/work/.np", Prefix: "APP", ReplicaID: "rep-1"}}

		// When
		code, _, errOut := runNP(t, stub, nil, "workspace", "info")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "WorkspaceInfo" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("workspace doctor", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{doctorReport: core.DoctorReport{WorkspacePath: "/work/.np", Healthy: true}}

		// When
		code, _, errOut := runNP(t, stub, nil, "workspace", "doctor")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "WorkspaceDoctor" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("workspace fix", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{fixResult: core.FixResult{CheckID: "search_index", DryRun: true, IndexRebuilt: true}}

		// When
		code, out, errOut := runNP(t, stub, nil, "workspace", "fix", "search_index", "--dry-run", "--author", "alice")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "WorkspaceFix" || stub.checkID != "search_index" || !stub.dryRun || !strings.Contains(out, "DRY RUN") {
			t.Fatalf("code=%d err=%q out=%q", code, errOut, out)
		}
	})

	t.Run("workspace reset", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{workspaceInfo: core.WorkspaceInfo{Path: "/work/.np", Prefix: "APP", ReplicaID: "rep-2"}}

		// When
		code, _, errOut := runNPConfirmed(t, stub, nil, "workspace", "reset")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "WorkspaceReset" {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("bundle create with and without output path", func(t *testing.T) {
		t.Parallel()

		// Given
		stubWith := &stubService{bundleCreateRes: core.BundleCreateResult{OutputPath: "out.npb", Prefix: "APP", BundleVersion: 1}}
		stubDefault := &stubService{bundleCreateRes: core.BundleCreateResult{OutputPath: "APP.npb", Prefix: "APP", BundleVersion: 1}}

		// When
		code1, _, err1 := runNP(t, stubWith, nil, "bundle", "create", "out.npb", "--overwrite")
		code2, _, err2 := runNP(t, stubDefault, nil, "bundle", "create")

		// Then
		if code1 != 0 || err1 != "" || !stubWith.outputSet || stubWith.outputPath != "out.npb" || !stubWith.overwrite {
			t.Fatalf("with path: code=%d err=%q set=%v path=%q ow=%v", code1, err1, stubWith.outputSet, stubWith.outputPath, stubWith.overwrite)
		}
		if code2 != 0 || err2 != "" || stubDefault.outputSet || stubDefault.outputPath != "" || stubDefault.overwrite {
			t.Fatalf("default path: code=%d err=%q set=%v path=%q ow=%v", code2, err2, stubDefault.outputSet, stubDefault.outputPath, stubDefault.overwrite)
		}
	})

	t.Run("bundle restore", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{bundleRestoreRes: core.BundleRestoreResult{WorkspacePath: "/work/.np", Prefix: "APP"}}

		// When
		code, _, errOut := runNPConfirmed(t, stub, nil, "bundle", "restore", "in.npb", "--tolerance-seconds", "120")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "BundleRestore" || stub.inputPath != "in.npb" || stub.toleranceSec != 120 {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("bundle merge", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{bundleMergeRes: core.BundleMergeResult{InputPath: "in.npb", WorkspacePath: "/work/.np", DryRun: true}}

		// When
		code, _, errOut := runNP(t, stub, nil, "bundle", "merge", "in.npb", "--dry-run", "--tolerance-seconds", "90")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "BundleMerge" || stub.inputPath != "in.npb" || !stub.dryRun || stub.toleranceSec != 90 {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	t.Run("bundle combine", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{bundleCombineRes: core.BundleCombineResult{OutputPath: "comb.npb", FirstInput: "a.npb", Prefix: "APP", BundleVersion: 1}}

		// When
		code, _, errOut := runNP(t, stub, nil, "bundle", "combine", "--input", "a.npb", "--input", "b.npb", "--output", "comb.npb", "--overwrite")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "BundleCombine" || !cmp.Equal(stub.inputs, []string{"a.npb", "b.npb"}) || stub.outputPath != "comb.npb" || !stub.overwrite {
			t.Fatalf("code=%d err=%q inputs=%v", code, errOut, stub.inputs)
		}
	})

	t.Run("bundle compare workspace and --to-bundle modes", func(t *testing.T) {
		t.Parallel()

		// Given
		stubWS := &stubService{bundleCompareRes: core.BundleCompareResult{FirstLabel: ".np", SecondLabel: "a.npb", FirstIsWS: true, Result: core.CompareResult{Prefix: "APP"}}}
		stubTwo := &stubService{bundleCompareRes: core.BundleCompareResult{FirstLabel: "a.npb", SecondLabel: "b.npb", Result: core.CompareResult{Prefix: "APP"}}}

		// When
		code1, _, err1 := runNP(t, stubWS, nil, "bundle", "compare", "a.npb")
		code2, _, err2 := runNP(t, stubTwo, nil, "bundle", "compare", "a.npb", "--to-bundle", "b.npb")

		// Then
		if code1 != 0 || err1 != "" || stubWS.inputPath != "a.npb" || stubWS.toBundleSet {
			t.Fatalf("ws compare: code=%d err=%q toBundleSet=%v", code1, err1, stubWS.toBundleSet)
		}
		if code2 != 0 || err2 != "" || stubTwo.inputPath != "a.npb" || !stubTwo.toBundleSet || stubTwo.toBundlePath != "b.npb" {
			t.Fatalf("two-bundle compare: code=%d err=%q toBundleSet=%v path=%q", code2, err2, stubTwo.toBundleSet, stubTwo.toBundlePath)
		}
	})

	t.Run("author", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, out, errOut := runNP(t, stub, nil, "author", "--seed", "s1")

		// Then
		if code != 0 || errOut != "" || strings.TrimSpace(out) == "" {
			t.Fatalf("code=%d err=%q out=%q", code, errOut, out)
		}
	})

	t.Run("version", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}

		// When
		code, out, errOut := runNP(t, stub, nil, "version")

		// Then
		if code != 0 || errOut != "" || !strings.Contains(out, "nitpicking") {
			t.Fatalf("code=%d err=%q out=%q", code, errOut, out)
		}
	})
}

func TestNitpicking_OrientationHelpFlagConflictsAndExitCodes(t *testing.T) {
	t.Parallel()

	t.Run("bare orientation, --help, and all 9 group bare invocations", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}
		invocations := [][]string{
			{},
			{"--help"},
			{"ticket"},
			{"state"},
			{"claim"},
			{"query"},
			{"rel"},
			{"rel", "--help"},
			{"rel", "add", "--help"},
			{"label"},
			{"comment"},
			{"workspace"},
			{"bundle"},
		}

		// When / Then
		for _, argv := range invocations {
			code, out, errOut := runNP(t, stub, nil, argv...)
			if code != 0 || errOut != "" || out == "" {
				t.Fatalf("nitpicking %v: code=%d err=%q out=%q", argv, code, errOut, out)
			}
			if len(argv) > 0 {
				for _, flag := range []string{"--workspace", "--prefix", "--author"} {
					if n := strings.Count(out, flag); n != 1 {
						t.Fatalf("nitpicking %v: expected %s exactly once in help output, got %d:\n%s", argv, flag, n, out)
					}
				}
			}
		}
	})

	t.Run("rejects conflicting flags and invalid flag values with exit 2", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			args []string
		}{
			{name: "create empty parent", args: []string{"ticket", "create", "--title", "T", "--parent", "", "--author", "alice"}},
			{name: "create invalid priority", args: []string{"ticket", "create", "--title", "T", "--priority", "P9", "--author", "alice"}},
			{name: "create invalid label", args: []string{"ticket", "create", "--title", "T", "--label", "badlabel", "--author", "alice"}},
			{name: "update description + clear-description", args: []string{"ticket", "update", "APP-aaaaaa", "--description", "d", "--clear-description", "--author", "alice"}},
			{name: "update acceptance-criteria + clear", args: []string{"ticket", "update", "APP-aaaaaa", "--acceptance-criteria", "a", "--clear-acceptance-criteria", "--author", "alice"}},
			{name: "update parent + clear-parent", args: []string{"ticket", "update", "APP-aaaaaa", "--parent", "APP-000000", "--clear-parent", "--author", "alice"}},
			{name: "update invalid priority", args: []string{"ticket", "update", "APP-aaaaaa", "--priority", "P9", "--author", "alice"}},
			{name: "claim + no-claim", args: []string{"ticket", "create", "--title", "T", "--claim", "--no-claim", "--author", "alice"}},
			{name: "missing positional arg", args: []string{"ticket", "show"}},
			{name: "extra positional arg", args: []string{"ready", "extra"}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubService{}

				// When
				code, out, errOut := runNP(t, stub, nil, tc.args...)

				// Then
				if code != 2 || out != "" || !strings.Contains(errOut, "error[validation_error]:") {
					t.Fatalf("expected exit 2 validation_error, got code=%d out=%q err=%q", code, out, errOut)
				}
			})
		}
	})

	t.Run("maps all specified error categories to exit codes 1..7", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name     string
			cat      core.Category
			wantCode int
		}{
			{name: "storage_error", cat: core.CategoryStorageError, wantCode: 1},
			{name: "validation_error", cat: core.CategoryValidationError, wantCode: 2},
			{name: "not_found", cat: core.CategoryNotFound, wantCode: 3},
			{name: "claim_conflict", cat: core.CategoryClaimConflict, wantCode: 4},
			{name: "prefix_mismatch", cat: core.CategoryPrefixMismatch, wantCode: 5},
			{name: "no_ready_ticket", cat: core.CategoryNoReadyTicket, wantCode: 6},
			{name: "already_exists", cat: core.CategoryAlreadyExists, wantCode: 7},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubService{err: &core.Error{
					Category: tc.cat,
					Reason:   "test_reason",
					Title:    "Test",
					Detail:   "detail",
					Context:  &core.ErrorContext{ExpectedPrefix: "APP", ActualPrefix: "OTHER", TicketIDs: []string{"APP-aaaaaa"}},
				}}

				// When
				code, out, errOut := runNPConfirmed(t, stub, nil, "workspace", "init", "APP")

				// Then
				if code != tc.wantCode || out != "" || !strings.Contains(errOut, "error["+tc.cat.String()+"]:") {
					t.Fatalf("expected exit %d %s, got code=%d out=%q err=%q", tc.wantCode, tc.cat, code, out, errOut)
				}
			})
		}
	})

	t.Run("broken stdout pipe after ticket create --claim reports TicketID without claim_token", func(t *testing.T) {
		t.Parallel()

		// Given
		ts := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC).UnixMilli()
		stub := &stubService{
			ticketCreateRes: core.TicketCreateResult{TicketID: "APP-aaaaaa", CreatedAtMS: ts, Claimed: true, ClaimToken: "npt_secret", ClaimAuthor: "alice", ClaimedAtMS: ts},
		}
		var errBuf bytes.Buffer
		streams := shared.IOStreams{Stdin: strings.NewReader(""), Stdout: failWriter{}, Stderr: &errBuf}
		now := fixedClock{time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}

		// When
		code := nitpicking.Run(t.Context(), stub, now, cryptoRNG{}, streams, func(string) string { return "1" }, "/work",
			[]string{"nitpicking", "ticket", "create", "--title", "T", "--claim", "--author", "alice"})

		// Then
		if code != 1 || !strings.Contains(errBuf.String(), "APP-aaaaaa") || strings.Contains(errBuf.String(), "npt_secret") {
			t.Fatalf("expected exit 1 with TicketID and no claim_token, got code=%d err=%q", code, errBuf.String())
		}
	})
}

func TestRun_WorkspaceUpgrade_PreFlightIdempotencyPromptAndReceipt(t *testing.T) {
	t.Parallel()

	t.Run("already current exits 0 without prompting even without TTY", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{
			upgradePlan: core.WorkspaceUpgradePlan{
				WorkspacePath:  "/work/.np",
				Prefix:         "APP",
				FromVersion:    2,
				ToVersion:      2,
				AlreadyCurrent: true,
			},
		}

		// When
		code, out, errOut := runNP(t, stub, nil, "workspace", "upgrade")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("expected exit 0 without TTY when already current, got code=%d out=%q err=%q", code, out, errOut)
		}
		if stub.upgradeCalled {
			t.Fatalf("expected WorkspaceUpgrade not called when already current")
		}
		if want := "Already at schema v2: /work/.np (no upgrade needed)\n"; out != want {
			t.Fatalf("output mismatch: want %q, got %q", want, out)
		}
	})

	t.Run("pre-flight error fails before opening TTY", func(t *testing.T) {
		t.Parallel()

		// Given
		tty := &autoConfirmTTY{}
		stub := &stubService{
			upgradePlanErr: core.NewError(core.CategoryNotFound, "workspace_not_found", "Workspace not found", "no .np workspace"),
		}

		// When
		code, out, errOut := runNPWithOpener(t, stub, nil, tty.opener(), "workspace", "upgrade")

		// Then
		if code != 3 || out != "" || !strings.Contains(errOut, "error[not_found]:") {
			t.Fatalf("expected exit 3 not_found, got code=%d out=%q err=%q", code, out, errOut)
		}
		if tty.opened || stub.upgradeCalled {
			t.Fatalf("expected TTY not opened and upgrade not called on pre-flight error")
		}
	})

	t.Run("v1 workspace with active claims warns in TTY prompt and renders receipt", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{
			upgradePlan: core.WorkspaceUpgradePlan{
				WorkspacePath:  "/work/.np",
				Prefix:         "AUTH",
				FromVersion:    1,
				ToVersion:      2,
				OperationCount: 53,
				ActiveClaims:   2,
				AlreadyCurrent: false,
			},
			upgradeRes: core.WorkspaceUpgradeResult{
				Info: core.WorkspaceInfo{
					Path:      "/work/.np",
					Prefix:    "AUTH",
					ReplicaID: "rpl_new",
				},
				FromVersion:    1,
				ToVersion:      2,
				OperationCount: 53,
				BrokenClaims:   2,
				AlreadyCurrent: false,
			},
		}
		tty := &autoConfirmTTY{}

		// When
		code, out, errOut := runNPWithOpener(t, stub, nil, tty.opener(), "workspace", "upgrade")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("expected exit 0, got code=%d out=%q err=%q tty=%q", code, out, errOut, tty.promptBuf.String())
		}
		if !tty.opened || !strings.Contains(tty.promptBuf.String(), "Confirm workspace upgrade (schema v1 → v2; breaks 2 active claim(s))") {
			t.Fatalf("expected active claim warning in TTY prompt, got opened=%v tty=%q", tty.opened, tty.promptBuf.String())
		}
		wantOut := "Upgraded     /work/.np\nPrefix:      AUTH  ·  Schema: v1 → v2  ·  Operations: 53\nReplica ID:  rpl_new\nLocal claims: cleared (2 broken)\n"
		if diff := cmp.Diff(wantOut, out); diff != "" {
			t.Fatalf("upgrade receipt mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("v1 workspace with zero active claims omits broken count and ignores invalid --author", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{
			upgradePlan: core.WorkspaceUpgradePlan{
				WorkspacePath:  "/work/.np",
				Prefix:         "AUTH",
				FromVersion:    1,
				ToVersion:      2,
				OperationCount: 7,
				ActiveClaims:   0,
				AlreadyCurrent: false,
			},
			upgradeRes: core.WorkspaceUpgradeResult{
				Info: core.WorkspaceInfo{
					Path:      "/work/.np",
					Prefix:    "AUTH",
					ReplicaID: "rpl_zero",
				},
				FromVersion:    1,
				ToVersion:      2,
				OperationCount: 7,
				BrokenClaims:   0,
				AlreadyCurrent: false,
			},
		}
		tty := &autoConfirmTTY{}

		// When
		code, out, errOut := runNPWithOpener(t, stub, nil, tty.opener(), "workspace", "upgrade", "--author", "bad\x01author")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("expected exit 0, got code=%d out=%q err=%q tty=%q", code, out, errOut, tty.promptBuf.String())
		}
		prompt := tty.promptBuf.String()
		if !tty.opened || !strings.Contains(prompt, "Confirm workspace upgrade (schema v1 → v2)") || strings.Contains(prompt, "breaks ") {
			t.Fatalf("expected shorter prompt without broken claims warning, got opened=%v tty=%q", tty.opened, prompt)
		}
		wantOut := "Upgraded     /work/.np\nPrefix:      AUTH  ·  Schema: v1 → v2  ·  Operations: 7\nReplica ID:  rpl_zero\nLocal claims: cleared\n"
		if diff := cmp.Diff(wantOut, out); diff != "" {
			t.Fatalf("0-claim upgrade receipt mismatch (-want +got):\n%s", diff)
		}
	})
}
