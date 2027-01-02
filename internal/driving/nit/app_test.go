package nit_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/nit"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) NowUTC() time.Time { return f.t }

type cryptoRNG struct{}

func (cryptoRNG) Read(p []byte) error {
	_, err := io.ReadFull(rand.Reader, p)
	return err
}

func runNit(
	t *testing.T,
	svc *core.Service,
	stdin string,
	stdinTTY bool,
	args ...string,
) (code int, stdout, stderr string) {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	streams := shared.IOStreams{
		Stdin:      strings.NewReader(stdin),
		Stdout:     &outBuf,
		Stderr:     &errBuf,
		StdinIsTTY: stdinTTY,
	}
	code = nit.Run(t.Context(), svc, cryptoRNG{}, streams, func(string) string { return "" }, "/repo", append([]string{"nit"}, args...))
	return code, outBuf.String(), errBuf.String()
}

func TestNit_BareInvocation_PrintsMarkdownOrientation(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Now()}, cryptoRNG{})

	// When
	code, out, errOut := runNit(t, svc, "", false)

	// Then
	if code != 0 || errOut != "" {
		t.Fatalf("expected exit 0 and empty stderr, got code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "no_ready_ticket") || !strings.Contains(out, "claim_token") || !strings.Contains(out, "nit --help") {
		t.Fatalf("orientation missing required guidance: %q", out)
	}
	if strings.Contains(strings.ToLower(out), "nitpicking") {
		t.Fatalf("bare nit orientation must not mention nitpicking: %q", out)
	}
	if !strings.Contains(out, "nit comment add <ticket_id>") {
		t.Fatalf("orientation must show positional nit comment add <ticket_id>: %q", out)
	}
	if strings.Contains(out, "comment add --ticket") {
		t.Fatalf("orientation must not show deprecated comment add --ticket: %q", out)
	}
}

func TestNit_TicketCreateAndShow_JSONFloorContract(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}, cryptoRNG{})
	if _, err := svc.WorkspaceInit(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, CWD: "/repo"}, "APP"); err != nil {
		t.Fatalf("init: %v", err)
	}

	// When: create via stdin JSON
	code, out, errOut := runNit(t, svc, `{"title":"Hello","priority":"1","labels":{"env":"prod"}}`, false,
		"ticket", "create", "--author", "agent-1", "--claim")

	// Then
	if code != 0 || errOut != "" {
		t.Fatalf("create failed: code=%d stderr=%q", code, errOut)
	}
	var created map[string]any
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	tid, _ := created["ticket_id"].(string)
	tok, _ := created["claim_token"].(string)
	if tid == "" || tok == "" || created["claim_author"] != "agent-1" {
		t.Fatalf("unexpected create payload: %v", created)
	}

	// Verify ticket show omits claim_token and has 20 fields
	code, showOut, errOut := runNit(t, svc, "", false, "ticket", "show", tid)
	if code != 0 || errOut != "" {
		t.Fatalf("show failed: code=%d stderr=%q", code, errOut)
	}
	if strings.Contains(showOut, tok) {
		t.Fatalf("ticket show leaked claim_token")
	}
	var shown map[string]any
	if err := json.Unmarshal([]byte(showOut), &shown); err != nil {
		t.Fatalf("unmarshal show: %v", err)
	}
	if len(shown) < 20 || shown["priority"] != "P1" || shown["claimed"] != true {
		t.Fatalf("unexpected show payload: %v", shown)
	}
}

func TestNit_TTYStdin_FailsWithHint(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Now()}, cryptoRNG{})
	if _, err := svc.WorkspaceInit(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, CWD: "/repo"}, "APP"); err != nil {
		t.Fatalf("init: %v", err)
	}

	// When
	code, out, errOut := runNit(t, svc, "", true, "ticket", "create", "--author", "agent-1")

	// Then
	if code != 2 || out != "" {
		t.Fatalf("expected exit 2 and empty stdout, got code=%d stdout=%q", code, out)
	}
	var errEnv map[string]any
	if err := json.Unmarshal([]byte(errOut), &errEnv); err != nil {
		t.Fatalf("invalid error json: %v", err)
	}
	if errEnv["category"] != "validation_error" || errEnv["hint"] == nil || errEnv["hint"] == "" {
		t.Fatalf("expected validation_error with non-empty hint, got %v", errEnv)
	}
}

func TestNit_ExcludedCommandAndFixAllowlist(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Now()}, cryptoRNG{})
	if _, err := svc.WorkspaceInit(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, CWD: "/repo"}, "APP"); err != nil {
		t.Fatalf("init: %v", err)
	}

	// When: nit workspace fix search_index -> validation_error
	code, _, errOut := runNit(t, svc, "", false, "workspace", "fix", "search_index", "--author", "agent-1")

	// Then
	if code != 2 {
		t.Fatalf("expected exit 2 for disallowed fix check, got %d (%s)", code, errOut)
	}

	// When: nit ticket delete -> validation_error (unknown subcommand)
	code2, _, errOut2 := runNit(t, svc, "", false, "ticket", "delete", "APP-000001", "--author", "agent-1")
	if code2 != 2 {
		t.Fatalf("expected exit 2 for excluded command, got %d", code2)
	}
	if strings.Contains(strings.ToLower(errOut), "nitpicking") || strings.Contains(strings.ToLower(errOut2), "nitpicking") {
		t.Fatalf("error output must not mention nitpicking: %q / %q", errOut, errOut2)
	}
}

func TestNit_DamagedClaim_IsReportedButCannotBeRepaired(t *testing.T) {
	t.Parallel()

	// Given: a claim whose author no valid workspace could hold
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}, cryptoRNG{})
	shared := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
	info, err := svc.WorkspaceInit(t.Context(), shared, "APP")
	if err != nil {
		t.Fatalf("given WorkspaceInit: %v", err)
	}
	ticket, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: shared, Title: "Claimed"})
	if err != nil {
		t.Fatalf("given TicketCreate: %v", err)
	}
	opts := core.DiscoveryOptions{ExplicitWorkspace: info.Path}
	if err := mem.OpenWrite(t.Context(), opts, func(w core.WriteSession) error {
		return w.PutClaim(core.ClaimRecord{TicketID: ticket.TicketID, ClaimAuthor: "mal\x1blory", ClaimedAtMS: 1})
	}); err != nil {
		t.Fatalf("given PutClaim: %v", err)
	}

	// When
	doctorCode, doctorOut, doctorErr := runNit(t, svc, "", false, "workspace", "doctor")
	fixCode, fixOut, fixErr := runNit(t, svc, "", false, "workspace", "fix", "local_claims", "--author", "agent-1")
	dryRunCode, dryRunOut, dryRunErr := runNit(t, svc, "", false, "workspace", "fix", "local_claims", "--dry-run", "--author", "agent-1")
	var remaining []core.ClaimRecord
	readErr := mem.OpenRead(t.Context(), opts, func(r core.ReadSession) (err error) {
		remaining, err = r.ListClaims()
		return err
	})

	// Then
	var report struct {
		Findings []struct {
			CheckID   string   `json:"check_id"`
			TicketIDs []string `json:"ticket_ids"`
			Fixable   bool     `json:"fixable"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(doctorOut), &report); err != nil || doctorCode != 0 || doctorErr != "" {
		t.Fatalf("doctor: code=%d err=%q decode=%v", doctorCode, doctorErr, err)
	}
	if len(report.Findings) != 1 || report.Findings[0].CheckID != "local_claims" || report.Findings[0].Fixable ||
		len(report.Findings[0].TicketIDs) != 1 || report.Findings[0].TicketIDs[0] != ticket.TicketID {
		t.Errorf("unexpected findings: %s", doctorOut)
	}
	if fixCode != 2 || fixOut != "" || dryRunCode != 2 || dryRunOut != "" {
		t.Errorf("fix: code=%d out=%q; dry run: code=%d out=%q; want exit 2", fixCode, fixOut, dryRunCode, dryRunOut)
	}
	for _, output := range []string{doctorOut, fixErr, dryRunErr} {
		if strings.Contains(strings.ToLower(output), "nitpicking") || strings.Contains(output, "lory") {
			t.Errorf("output names nitpicking or shows the claim's author: %s", output)
		}
	}
	if readErr != nil || len(remaining) != 1 {
		t.Errorf("expected the claim to remain, got %+v, %v", remaining, readErr)
	}
}

func TestNit_HelpAndGroupHelp_OmitNitpicking(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Now()}, cryptoRNG{})

	invocations := [][]string{
		{"--help"},
		{"-h"},
		{"ready", "--help"},
		{"ticket"},
		{"ticket", "--help"},
		{"ticket", "create", "--help"},
		{"ticket", "show", "--help"},
		{"ticket", "update", "--help"},
		{"ticket", "history", "--help"},
		{"ticket", "progress", "--help"},
		{"state"},
		{"state", "close", "--help"},
		{"state", "defer", "--help"},
		{"state", "undefer", "--help"},
		{"claim"},
		{"claim", "list", "--help"},
		{"claim", "acquire", "--help"},
		{"claim", "next", "--help"},
		{"claim", "release", "--help"},
		{"query"},
		{"query", "list", "--help"},
		{"query", "blocked", "--help"},
		{"query", "closable", "--help"},
		{"query", "search", "--help"},
		{"query", "tally", "--help"},
		{"rel"},
		{"rel", "add", "--help"},
		{"rel", "remove", "--help"},
		{"rel", "summary", "--help"},
		{"rel", "graph", "--help"},
		{"rel", "tree", "--help"},
		{"label"},
		{"label", "set", "--help"},
		{"label", "remove", "--help"},
		{"label", "propagate", "--help"},
		{"label", "list", "--help"},
		{"comment"},
		{"comment", "add", "--help"},
		{"comment", "show", "--help"},
		{"comment", "search", "--help"},
		{"workspace"},
		{"workspace", "info", "--help"},
		{"workspace", "doctor", "--help"},
		{"workspace", "fix", "--help"},
		{"author", "--help"},
		{"version", "--help"},
	}

	// When / Then
	for _, argv := range invocations {
		code, out, errOut := runNit(t, svc, "", false, argv...)
		if code != 0 || errOut != "" {
			t.Fatalf("nit %v: expected exit 0 and empty stderr, got code=%d stderr=%q", argv, code, errOut)
		}
		if strings.Contains(strings.ToLower(out), "nitpicking") {
			t.Fatalf("nit %v: help output must not mention nitpicking:\n%s", argv, out)
		}
		for _, flag := range []string{"--workspace", "--prefix", "--author"} {
			if n := strings.Count(out, flag); n != 1 {
				t.Fatalf("nit %v: expected %s exactly once in help output, got %d:\n%s", argv, flag, n, out)
			}
		}
	}
}

func TestNit_DoctorAndStorageErrors_OmitNitpicking(t *testing.T) {
	t.Parallel()

	// Given: workspace with closable_parent, closable_blocker, and drifted search_index
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}, cryptoRNG{})
	sh := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
	wsInfo, err := svc.WorkspaceInit(t.Context(), sh, "APP")
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	parent, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Parent"})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	child, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Child", Parent: &parent.TicketID})
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	if _, err := svc.StateClose(t.Context(), core.StateCloseRequest{
		Shared:        sh,
		TicketID:      child.TicketID,
		ClosingReason: "Done",
	}); err != nil {
		t.Fatalf("close child: %v", err)
	}
	blocked, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Blocked"})
	if err != nil {
		t.Fatalf("create blocked: %v", err)
	}
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
		Shared: sh,
		Source: blocked.TicketID,
		Type:   core.RelBlockedBy,
		Target: parent.TicketID,
	}); err != nil {
		t.Fatalf("rel add: %v", err)
	}
	mem.SetFTSDrifted(wsInfo.Path, true)

	// When: nit workspace doctor
	code, out, errOut := runNit(t, svc, "", false, "workspace", "doctor")

	// Then
	if code != 0 || errOut != "" {
		t.Fatalf("doctor failed: code=%d stderr=%q", code, errOut)
	}
	lowerOut := strings.ToLower(out)
	if strings.Contains(lowerOut, "nitpicking") {
		t.Fatalf("doctor output must not mention nitpicking: %s", out)
	}
	if strings.Contains(lowerOut, "close-completed") {
		t.Fatalf("doctor output must not mention close-completed: %s", out)
	}
	if !strings.Contains(out, `"search_index"`) || !strings.Contains(out, `"closable_parent"`) || !strings.Contains(out, `"closable_blocker"`) {
		t.Fatalf("expected search_index, closable_parent, and closable_blocker findings in: %s", out)
	}

	// When: workspace fails with corrupt, tampered, upgrade-required, and incompatible storage errors
	for _, kind := range []core.StorageFailureKind{
		core.StorageWorkspaceCorrupt,
		core.StorageWorkspaceTampered,
		core.StorageWorkspaceUpgradeRequired,
		core.StorageWorkspaceIncompatible,
	} {
		mem.MarkCorrupt(wsInfo.Path, &core.StorageError{Kind: kind, Message: "simulated failure"})
		eCode, eOut, eErr := runNit(t, svc, "", false, "ready")
		if eCode != 1 || eOut != "" {
			t.Fatalf("kind %v: expected exit 1 and empty stdout, got code=%d stdout=%q", kind, eCode, eOut)
		}
		lowerErr := strings.ToLower(eErr)
		if strings.Contains(lowerErr, "nitpicking") {
			t.Fatalf("kind %v: nit storage error must not mention nitpicking: %s", kind, eErr)
		}
		if strings.Contains(lowerErr, "workspace upgrade") {
			t.Fatalf("kind %v: nit storage error must not mention workspace upgrade: %s", kind, eErr)
		}
	}
}

func TestNit_SchemaV1Workspace_RejectsUpgradeCommandAndPreservesIsolation(t *testing.T) {
	t.Parallel()

	// Given: a Schema v1 workspace.
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}, cryptoRNG{})
	wsInfo, err := svc.WorkspaceInit(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}, "APP")
	if err != nil {
		t.Fatalf("given init: %v", err)
	}
	mem.SetSchemaVersion(wsInfo.Path, 1)

	// When: invoke nit workspace upgrade, nit workspace info, and nit workspace doctor.
	upgCode, upgOut, upgErr := runNit(t, svc, "", false, "workspace", "upgrade")
	infoCode, infoOut, infoErr := runNit(t, svc, "", false, "workspace", "info")
	docCode, docOut, docErr := runNit(t, svc, "", false, "workspace", "doctor")

	// Then: upgrade is absent (exit 2), info fails exit 1 workspace_upgrade_required (retryable:false),
	// doctor exits 0 with non-fixable workspace_integrity, and none mention nitpicking or workspace upgrade.
	if upgCode != 2 || upgOut != "" {
		t.Fatalf("expected exit 2 for disallowed nit workspace upgrade, got code=%d out=%q err=%q", upgCode, upgOut, upgErr)
	}
	if infoCode != 1 || infoOut != "" || !strings.Contains(infoErr, `"reason":"workspace_upgrade_required"`) || !strings.Contains(infoErr, `"retryable":false`) {
		t.Fatalf("expected exit 1 workspace_upgrade_required retryable:false, got code=%d out=%q err=%q", infoCode, infoOut, infoErr)
	}
	if docCode != 0 || docErr != "" || !strings.Contains(docOut, `"healthy":false`) || !strings.Contains(docOut, `"check_id":"workspace_integrity"`) || !strings.Contains(docOut, `"fixable":false`) {
		t.Fatalf("expected exit 0 unhealthy workspace_integrity doctor report, got code=%d out=%q err=%q", docCode, docOut, docErr)
	}
	for name, payload := range map[string]string{"upgrade_err": upgErr, "info_err": infoErr, "doctor_out": docOut} {
		lower := strings.ToLower(payload)
		if strings.Contains(lower, "nitpicking") || strings.Contains(lower, "workspace upgrade") {
			t.Fatalf("%s leaked forbidden NP-NIT-011 wording: %s", name, payload)
		}
	}
}

// brokenReader is a workspace reader that reports an error of no known type.
type brokenReader struct{}

func (brokenReader) OpenRead(context.Context, core.DiscoveryOptions, func(core.ReadSession) error) error {
	return errors.New("disk on fire")
}

func TestNit_UnrecognizedStorageError_ExitsAsStorageError(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	svc := core.NewService(mem, mem, brokenReader{}, mem, mem, fixedClock{time.Now()}, cryptoRNG{})

	// When
	code, out, errOut := runNit(t, svc, "", false, "workspace", "info")

	// Then
	if code != 1 || out != "" {
		t.Fatalf("expected exit 1 and empty stdout, got code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	var envelope struct {
		Category string `json:"category"`
		Reason   string `json:"reason"`
		Detail   string `json:"detail"`
	}
	if err := json.Unmarshal([]byte(errOut), &envelope); err != nil {
		t.Fatalf("expected a JSON error envelope, got %q: %v", errOut, err)
	}
	if envelope.Category != "storage_error" || envelope.Reason != "io_error" || !strings.Contains(envelope.Detail, "disk on fire") {
		t.Fatalf("unexpected error envelope: %+v", envelope)
	}
}

func TestNit_TicketShow_EscapesInvisibleCharactersAndPreservesStoredValues(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := core.NewService(mem, mem, mem, mem, mem, fixedClock{time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}, cryptoRNG{})
	if _, err := svc.WorkspaceInit(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, CWD: "/repo"}, "APP"); err != nil {
		t.Fatalf("init: %v", err)
	}
	wantTitle := "Fix \u202ereversed\u2028line\u2029para\u200btag\U000E0041 family 👨‍👩‍👧‍👦 \u06001"
	wantDesc := "Body \u00adsoft\ufeffbom \U0001BCA0shorthand \u200E\u200F\u061C\U000110BD"
	created, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
		Shared:      core.SharedOptions{Mode: core.ModeNit, CWD: "/repo", Author: "agent-1"},
		Title:       wantTitle,
		Description: wantDesc,
		Priority:    "P2",
	})
	if err != nil {
		t.Fatalf("create ticket: %v", err)
	}

	// When
	code, out, errOut := runNit(t, svc, "", false, "ticket", "show", created.TicketID)

	// Then
	if code != 0 || errOut != "" {
		t.Fatalf("expected exit 0 and empty stderr, got code=%d stderr=%q", code, errOut)
	}
	for _, r := range []rune{'\u202e', '\u2028', '\u2029', '\u200b', '\U000E0041', '\u00ad', '\ufeff', '\U0001BCA0'} {
		if strings.ContainsRune(out, r) {
			t.Errorf("raw unsafe rune %U reached stdout: %q", r, out)
		}
	}
	for _, wantEscape := range []string{`\u202e`, `\u2028`, `\u2029`, `\u200b`, `\udb40\udc41`, `\u00ad`, `\ufeff`, `\ud82f\udca0`} {
		if !strings.Contains(out, wantEscape) {
			t.Errorf("expected escape %s in stdout: %s", wantEscape, out)
		}
	}
	for _, allowed := range []rune{'\u200D', '\u0600', '\u200E', '\u200F', '\u061C', '\U000110BD'} {
		if !strings.ContainsRune(out, allowed) {
			t.Errorf("allowed rune %U was unexpectedly escaped in stdout: %q", allowed, out)
		}
	}
	var shown struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(out), &shown); err != nil {
		t.Fatalf("unmarshal stdout: %v", err)
	}
	if shown.Title != wantTitle {
		t.Errorf("title round-trip mismatch: want %+q, got %+q", wantTitle, shown.Title)
	}
	if shown.Description != wantDesc {
		t.Errorf("description round-trip mismatch: want %+q, got %+q", wantDesc, shown.Description)
	}
}

type messageReader struct {
	err error
}

func (r messageReader) OpenRead(context.Context, core.DiscoveryOptions, func(core.ReadSession) error) error {
	return r.err
}

func TestNit_ErrorOutput_EscapesUnsafeCharactersAndPreservesErrorDetail(t *testing.T) {
	t.Parallel()

	// Given
	wantCause := "bad\x7fdel\u009bcsi\u202erlo\u2028ls\u2029ps\U000E0041tag 👨‍👩‍👧‍👦"
	mem := memory.NewStore()
	svc := core.NewService(mem, mem, messageReader{err: errors.New(wantCause)}, mem, mem, fixedClock{time.Now()}, cryptoRNG{})

	// When
	code, out, errOut := runNit(t, svc, "", false, "workspace", "info")

	// Then
	if code != 1 || out != "" {
		t.Fatalf("expected exit 1 and empty stdout, got code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	for _, r := range []rune{'\x7f', '\u009b', '\u202e', '\u2028', '\u2029', '\U000E0041'} {
		if strings.ContainsRune(errOut, r) {
			t.Errorf("raw unsafe rune %U reached stderr: %q", r, errOut)
		}
	}
	for _, wantEscape := range []string{`\u007f`, `\u009b`, `\u202e`, `\u2028`, `\u2029`, `\udb40\udc41`} {
		if !strings.Contains(errOut, wantEscape) {
			t.Errorf("expected escape %s in stderr: %s", wantEscape, errOut)
		}
	}
	if !strings.ContainsRune(errOut, '\u200D') {
		t.Errorf("emoji joiner U+200D was unexpectedly escaped in stderr: %q", errOut)
	}
	var envelope struct {
		Category string `json:"category"`
		Detail   string `json:"detail"`
	}
	if err := json.Unmarshal([]byte(errOut), &envelope); err != nil {
		t.Fatalf("unmarshal stderr: %v", err)
	}
	if envelope.Category != "storage_error" || !strings.Contains(envelope.Detail, wantCause) {
		t.Errorf("decoded error detail did not preserve original text: %+v", envelope)
	}
}
