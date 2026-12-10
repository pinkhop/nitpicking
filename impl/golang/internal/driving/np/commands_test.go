package np_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/np"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestCommands_TicketLifecycleAndHistory(t *testing.T) {
	t.Parallel()

	fixedNow := time.Date(2026, 12, 1, 10, 0, 0, 123_456_000, time.UTC)
	app := newMemApp(t, func() time.Time { return fixedNow })
	if err := app.Init(t.Context(), "/", "APP"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	env := map[string]string{"NP_AUTHOR": "agent-1"}

	// Create with --claim
	code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", env,
		`{"title":"Parent task","priority":"P1","description":"Initial","labels":{"Area":"core"}}`,
		"ticket", "create", "--claim")
	if code != 0 || stderr != "" {
		t.Fatalf("create failed: code=%d stderr=%q", code, stderr)
	}
	createObj := decodeJSONObject(t, stdout)
	assertExactKeys(t, createObj, "ticket_id", "created_at", "claim_token", "claimed_at")
	if createObj["created_at"] != "2026-12-01T10:00:00.123Z" {
		t.Fatalf("unexpected created_at: %v", createObj["created_at"])
	}
	ticketID := mustString(t, createObj, "ticket_id")
	token := mustString(t, createObj, "claim_token")

	// Show: 20-field closed schema omitting claim_token
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "ticket", "show", ticketID)
	if code != 0 || stderr != "" {
		t.Fatalf("show failed: code=%d stderr=%q", code, stderr)
	}
	showObj := decodeJSONObject(t, stdout)
	assertExactKeys(t, showObj,
		"ticket_id", "title", "description", "acceptance_criteria", "priority", "state",
		"author", "parent", "labels", "created_at", "ready", "reasons_not_ready",
		"claimed", "claim_author", "claimed_at", "blocked_by", "blocks", "related_to",
		"comments", "child_count",
	)
	if showObj["claimed"] != true || showObj["claim_author"] != "agent-1" {
		t.Fatalf("unexpected claim metadata: %v", showObj)
	}

	// Update on claimed ticket without claim_token, clearing description with null
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", env,
		`{"description":null,"priority":"P0"}`,
		"ticket", "update", ticketID)
	if code != 0 || stderr != "" || stdout != "{}\n" {
		t.Fatalf("update failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	// History
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "ticket", "history", ticketID)
	if code != 0 || stderr != "" {
		t.Fatalf("history failed: code=%d stderr=%q", code, stderr)
	}
	hist := decodeJSONArray(t, stdout)
	if len(hist) != 4 {
		t.Fatalf("expected 4 history entries, got %d (%v)", len(hist), hist)
	}
	for _, entry := range hist {
		assertExactKeys(t, entry, "op_id", "op_type", "author", "wall_time", "payload")
	}

	// Progress
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "ticket", "progress", ticketID)
	if code != 0 || stderr != "" {
		t.Fatalf("progress failed: code=%d stderr=%q", code, stderr)
	}
	prog := decodeJSONObject(t, stdout)
	assertExactKeys(t, prog, "ticket_id", "open", "deferred", "closed", "total", "descendants_closed")

	// Close with claim token
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", env,
		`{"closing_reason":"Done"}`,
		"state", "close", ticketID, "--claim-token", token)
	if code != 0 || stderr != "" {
		t.Fatalf("close failed: code=%d stderr=%q", code, stderr)
	}
	closeObj := decodeJSONObject(t, stdout)
	assertExactKeys(t, closeObj, "transitioned_ids", "skipped_claimed_ids")
}

func TestCommands_StateTransitionsAndBatchUndefer(t *testing.T) {
	t.Parallel()

	env := map[string]string{"NP_AUTHOR": "agent-1"}

	t.Run("unclaimed_retain_claim_and_token_precedence", func(t *testing.T) {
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
		parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		// When:
		code, _, stderr := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"state", "defer", parent.Ticket.ID, "--retain-claim", "--claim-token", "bogus")
		// Then: validation_error (2) takes precedence over claim_conflict (4)
		if code != 2 {
			t.Fatalf("got code=%d, want 2 (stderr=%s)", code, stderr)
		}
	})

	t.Run("unclaimed_no_retain_claim_succeeds", func(t *testing.T) {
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
		parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Parent", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"state", "defer", parent.Ticket.ID, "--no-retain-claim")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("cascade_fail_on_claimed_populates_context_ticket_ids", func(t *testing.T) {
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
		p2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "P2", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket p2: %v", err)
		}
		c2, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title: "C2", Author: "alice", Parent: &p2.Ticket.ID, Claim: true,
		})
		if err != nil {
			t.Fatalf("CreateTicket c2: %v", err)
		}

		// When:
		code, _, stderr := runCLI(t, memAppBridge{app: app}, "/", env, `{"closing_reason":"done"}`,
			"state", "close", p2.Ticket.ID, "--cascade")
		// Then:
		if code != 4 {
			t.Fatalf("got code=%d, want 4 (stderr=%s)", code, stderr)
		}
		errObj := decodeJSONObject(t, stderr)
		ctx := mustMap(t, errObj, "context")
		ids := mustSlice(t, ctx, "ticket_ids")
		if len(ids) != 1 || ids[0] != c2.Ticket.ID {
			t.Fatalf("unexpected context.ticket_ids: %v", ids)
		}
	})

	t.Run("undefer_batch_rejects_claim_token_and_no_retain_claim", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}
		// When:
		code, _, _ := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"state", "undefer", "--label", "team:core", "--no-retain-claim")
		if code != 2 {
			t.Fatalf("expected exit 2 for --no-retain-claim in batch mode, got %d", code)
		}

		// When: valid batch undefer matching zero deferred tickets
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"state", "undefer", "--label", "team:none", "--on-claimed", "skip")
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		assertExactKeys(t, obj, "transitioned_ids", "skipped_claimed_ids")
	})

	t.Run("cascade_on_claimed_skip_and_validation", func(t *testing.T) {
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
		p, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "P", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket p: %v", err)
		}
		cClaimed, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title: "Claimed", Author: "alice", Parent: &p.Ticket.ID, Claim: true,
		})
		if err != nil {
			t.Fatalf("CreateTicket claimed: %v", err)
		}

		// When: --on-claimed without --cascade fails with exit 2
		code, _, _ := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"state", "defer", p.Ticket.ID, "--on-claimed", "skip")
		if code != 2 {
			t.Fatalf("expected exit 2 for --on-claimed without --cascade, got %d", code)
		}

		// When: invalid --on-claimed value (including old skip_claimed) fails with exit 2
		code, _, _ = runCLI(t, memAppBridge{app: app}, "/", env, "",
			"state", "defer", p.Ticket.ID, "--cascade", "--on-claimed", "skip_claimed")
		if code != 2 {
			t.Fatalf("expected exit 2 for invalid --on-claimed value, got %d", code)
		}

		// When: --cascade --on-claimed skip skips claimed child
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", env, `{"closing_reason":"done"}`,
			"state", "close", p.Ticket.ID, "--cascade", "--on-claimed", "skip")
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		skipped := mustSlice(t, obj, "skipped_claimed_ids")
		if len(skipped) != 1 || skipped[0] != cClaimed.Ticket.ID {
			t.Fatalf("unexpected skipped_claimed_ids: %v", skipped)
		}
	})
}

func TestCommands_ClaimsReadyQueriesAndViews(t *testing.T) {
	t.Parallel()

	app := newMemApp(t, nil)
	if err := app.Init(t.Context(), "/", "APP"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = ws.Close() }()

	parent, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Closable Parent", Author: "alice", Claim: true,
	})
	if err != nil {
		t.Fatalf("CreateTicket parent: %v", err)
	}
	child, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Done Child", Author: "alice", Parent: &parent.Ticket.ID,
	})
	if err != nil {
		t.Fatalf("CreateTicket child: %v", err)
	}
	if _, err := ws.TransitionState(t.Context(), child.Ticket.ID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{
		ClosingReason: "done",
	}); err != nil {
		t.Fatalf("close child: %v", err)
	}
	leaf, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Ready Leaf", Author: "alice", Priority: nitpicking.PriorityP1,
	})
	if err != nil {
		t.Fatalf("CreateTicket leaf: %v", err)
	}
	blocker, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Blocker", Author: "alice", InitialState: nitpicking.StateDeferred,
	})
	if err != nil {
		t.Fatalf("CreateTicket blocker: %v", err)
	}
	blocked, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
		Title: "Blocked Leaf", Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket blocked: %v", err)
	}
	if err := ws.AddRelationship(t.Context(), blocked.Ticket.ID, nitpicking.RelBlockedBy, blocker.Ticket.ID, "alice"); err != nil {
		t.Fatalf("AddRelationship: %v", err)
	}

	env := map[string]string{"NP_AUTHOR": "agent-1"}

	// np ready
	code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "", "ready")
	if code != 0 || stderr != "" {
		t.Fatalf("ready failed: code=%d stderr=%q", code, stderr)
	}
	readyList := decodeJSONArray(t, stdout)
	if len(readyList) != 1 || readyList[0]["ticket_id"] != leaf.Ticket.ID {
		t.Fatalf("unexpected ready list: %v", readyList)
	}
	assertExactKeys(t, readyList[0], "ticket_id", "title", "priority", "state", "ready", "claimed")

	// np query closable (includes claimed open parent)
	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", nil, "", "query", "closable")
	if code != 0 {
		t.Fatalf("query closable failed: %d", code)
	}
	closable := decodeJSONArray(t, stdout)
	if len(closable) != 1 || closable[0]["ticket_id"] != parent.Ticket.ID {
		t.Fatalf("unexpected closable: %v", closable)
	}

	// np query blocked
	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", nil, "", "query", "blocked")
	if code != 0 {
		t.Fatalf("query blocked failed: %d", code)
	}
	blockedArr := decodeJSONArray(t, stdout)
	if len(blockedArr) != 1 {
		t.Fatalf("expected 1 blocked ticket, got %v", blockedArr)
	}
	assertExactKeys(t, blockedArr[0], "ticket_id", "title", "priority", "claimed", "direct_blocker_ids", "inherited_blocker_ids")

	// np query tally
	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", nil, "", "query", "tally")
	if code != 0 {
		t.Fatalf("query tally failed: %d", code)
	}
	tallyObj := decodeJSONObject(t, stdout)
	assertExactKeys(t, tallyObj, "total", "by_state", "ready", "claimed", "reasons_not_ready")

	// np claim next -> claims leaf
	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", env, "", "claim", "next")
	if code != 0 {
		t.Fatalf("claim next failed: %d", code)
	}
	nextObj := decodeJSONObject(t, stdout)
	assertExactKeys(t, nextObj, "ticket_id", "claim_token", "claimed_at")
	leafToken := mustString(t, nextObj, "claim_token")

	// np claim next again -> empty ready queue exits 6 (no_ready_ticket)
	code, _, stderr = runCLI(t, memAppBridge{app: app}, "/", env, "", "claim", "next")
	if code != 6 {
		t.Fatalf("got code=%d, want 6 (stderr=%s)", code, stderr)
	}
	if decodeJSONObject(t, stderr)["category"] != "no_ready_ticket" {
		t.Fatalf("unexpected stderr: %s", stderr)
	}

	// np claim release with empty --claim-token "" fails with claim_conflict (exit 4)
	code, _, _ = runCLI(t, memAppBridge{app: app}, "/", nil, "",
		"claim", "release", leaf.Ticket.ID, "--claim-token", "")
	if code != 4 {
		t.Fatalf("got code=%d, want 4", code)
	}

	// np claim release without --author succeeds
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "",
		"claim", "release", leaf.Ticket.ID, "--claim-token", leafToken)
	if code != 0 || stderr != "" || stdout != "{}\n" {
		t.Fatalf("claim release failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestCommands_RelationshipsLabelsComments(t *testing.T) {
	t.Parallel()

	app := newMemApp(t, nil)
	if err := app.Init(t.Context(), "/", "APP"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = ws.Close() }()

	root, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Root", Author: "alice"})
	if err != nil {
		t.Fatalf("CreateTicket root: %v", err)
	}
	sib, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Sibling", Author: "alice", Parent: &root.Ticket.ID})
	if err != nil {
		t.Fatalf("CreateTicket sib: %v", err)
	}
	_, err = ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "SiblingChild", Author: "alice", Parent: &sib.Ticket.ID})
	if err != nil {
		t.Fatalf("CreateTicket sibChild: %v", err)
	}
	focus, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "Focus", Author: "alice", Parent: &root.Ticket.ID})
	if err != nil {
		t.Fatalf("CreateTicket focus: %v", err)
	}

	env := map[string]string{"NP_AUTHOR": "agent-1"}

	// label set / propagate / list / remove
	code, _, stderr := runCLI(t, memAppBridge{app: app}, "/", env, "", "label", "set", "Area:Auth", "--ticket", root.Ticket.ID)
	if code != 0 {
		t.Fatalf("label set: %d %s", code, stderr)
	}
	code, stdout, _ := runCLI(t, memAppBridge{app: app}, "/", env, "", "label", "propagate", "area", "--ticket", root.Ticket.ID)
	if code != 0 {
		t.Fatalf("label propagate: %d", code)
	}
	propObj := decodeJSONObject(t, stdout)
	assertExactKeys(t, propObj, "updated_ids", "skipped_ids")
	if len(mustSlice(t, propObj, "updated_ids")) != 3 {
		t.Fatalf("expected 3 updated_ids, got %v", propObj)
	}
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "label", "list")
	if code != 0 || stderr != "" {
		t.Fatalf("label list failed: code=%d stdout=%s stderr=%q", code, stdout, stderr)
	}
	labelList := decodeJSONArray(t, stdout)
	if len(labelList) != 1 {
		t.Fatalf("label list expected 1 key, got %v", labelList)
	}
	assertExactKeys(t, labelList[0], "key", "values")
	if labelList[0]["key"] != "area" {
		t.Fatalf("label list key=%v, want area", labelList[0]["key"])
	}
	labelVals := mustSlice(t, labelList[0], "values")
	if len(labelVals) != 1 {
		t.Fatalf("label list values=%v, want 1 entry", labelVals)
	}
	firstVal, ok := labelVals[0].(map[string]any)
	if !ok {
		t.Fatalf("label list value entry not object: %T", labelVals[0])
	}
	assertExactKeys(t, firstVal, "value", "total", "open", "deferred", "closed")
	if firstVal["value"] != "Auth" || firstVal["total"] != float64(4) || firstVal["open"] != float64(4) || firstVal["deferred"] != float64(0) || firstVal["closed"] != float64(0) {
		t.Fatalf("unexpected label list entry: %v", firstVal)
	}
	code, _, _ = runCLI(t, memAppBridge{app: app}, "/", env, "", "label", "remove", "AREA", "--ticket", focus.Ticket.ID)
	if code != 0 {
		t.Fatalf("label remove failed: %d", code)
	}

	// rel add / summary / graph / tree
	code, _, _ = runCLI(t, memAppBridge{app: app}, "/", env, "",
		"rel", "add", "--source", focus.Ticket.ID, "--type", "related_to", "--target", sib.Ticket.ID)
	if code != 0 {
		t.Fatalf("rel add failed: %d", code)
	}
	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", nil, "", "rel", "summary")
	if code != 0 {
		t.Fatalf("rel summary failed: %d", code)
	}
	assertExactKeys(t, decodeJSONObject(t, stdout), "hierarchies", "blocking_chains", "related_clusters")

	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", nil, "", "rel", "graph")
	if code != 0 {
		t.Fatalf("rel graph failed: %d", code)
	}
	assertExactKeys(t, decodeJSONObject(t, stdout), "nodes", "edges")

	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", nil, "", "rel", "tree", "--ticket", focus.Ticket.ID)
	if code != 0 {
		t.Fatalf("rel tree failed: %d", code)
	}
	treeObj := decodeJSONObject(t, stdout)
	assertExactKeys(t, treeObj, "root", "focused_id", "dangling_parent_id", "cycle_detected", "expand")
	if treeObj["expand"] != "target" {
		t.Fatalf("expected default expand=target, got %v", treeObj["expand"])
	}
	rootNode := mustMap(t, treeObj, "root")
	if rootNode["expanded"] != true {
		t.Fatalf("expected root expanded=true, got %v", rootNode)
	}

	// comment add / show / search
	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", env, `{"body":"Race observed"}`,
		"comment", "add", "--ticket", focus.Ticket.ID)
	if code != 0 {
		t.Fatalf("comment add failed: %d", code)
	}
	cmtReceipt := decodeJSONObject(t, stdout)
	assertExactKeys(t, cmtReceipt, "comment_id", "created_at")
	cmtID := mustString(t, cmtReceipt, "comment_id")

	// ticket show defaults to 3-field comment summaries (no body), while --include-comments includes body.
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "ticket", "show", focus.Ticket.ID)
	if code != 0 || stderr != "" {
		t.Fatalf("ticket show default failed: code=%d stderr=%q", code, stderr)
	}
	showDefault := decodeJSONObject(t, stdout)
	defaultComments, ok := showDefault["comments"].([]any)
	if !ok || len(defaultComments) != 1 {
		t.Fatalf("expected 1 comment summary, got %v", showDefault["comments"])
	}
	cmtSummary, ok := defaultComments[0].(map[string]any)
	if !ok {
		t.Fatalf("expected map for comment summary, got %T", defaultComments[0])
	}
	assertExactKeys(t, cmtSummary, "comment_id", "author", "created_at")

	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "ticket", "show", focus.Ticket.ID, "--include-comments")
	if code != 0 || stderr != "" {
		t.Fatalf("ticket show --include-comments failed: code=%d stderr=%q", code, stderr)
	}
	showFull := decodeJSONObject(t, stdout)
	fullComments, ok := showFull["comments"].([]any)
	if !ok || len(fullComments) != 1 {
		t.Fatalf("expected 1 full comment, got %v", showFull["comments"])
	}
	cmtFull, ok := fullComments[0].(map[string]any)
	if !ok {
		t.Fatalf("expected map for full comment, got %T", fullComments[0])
	}
	assertExactKeys(t, cmtFull, "comment_id", "author", "body", "created_at")
	if cmtFull["body"] != "Race observed" {
		t.Fatalf("unexpected comment body: %v", cmtFull["body"])
	}

	// comment show returns {ticket_id, comment}
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "comment", "show", cmtID)
	if code != 0 || stderr != "" {
		t.Fatalf("comment show failed: code=%d stderr=%q", code, stderr)
	}
	cmtShowObj := decodeJSONObject(t, stdout)
	assertExactKeys(t, cmtShowObj, "ticket_id", "comment")
	if cmtShowObj["ticket_id"] != focus.Ticket.ID {
		t.Fatalf("comment show ticket_id = %v, want %s", cmtShowObj["ticket_id"], focus.Ticket.ID)
	}
	assertExactKeys(t, mustMap(t, cmtShowObj, "comment"), "comment_id", "author", "body", "created_at")

	code, stdout, _ = runCLI(t, memAppBridge{app: app}, "/", nil, "",
		"comment", "search", "race", "--tree", root.Ticket.ID)
	if code != 0 || len(decodeJSONArray(t, stdout)) != 1 {
		t.Fatalf("comment search failed: code=%d stdout=%s", code, stdout)
	}
}

func TestCommands_RelTreeExpandModes(t *testing.T) {
	t.Parallel()

	// Build a 3-level hierarchy:
	//   root
	//     ├── aunt (P0) -> cousin
	//     └── parent (P1)
	//           ├── sibling (P1) -> nephew
	//           └── focused (P2) -> child
	//   peerRoot (unrelated root)
	buildFixture := func(t *testing.T) (bridge memAppBridge, rootID, auntID, cousinID, parentID, siblingID, nephewID, focusedID, childID, peerRootID string) {
		t.Helper()
		app := newMemApp(t, nil)
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}
		ws, err := app.Open(t.Context(), "/.np", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer func() { _ = ws.Close() }()

		create := func(title string, pri nitpicking.Priority, parent string) string {
			t.Helper()
			var parentPtr *string
			if parent != "" {
				parentPtr = &parent
			}
			res, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
				Title:    title,
				Priority: pri,
				Author:   "alice",
				Parent:   parentPtr,
			})
			if err != nil {
				t.Fatalf("CreateTicket(%q): %v", title, err)
			}
			return res.Ticket.ID
		}

		rootID = create("Root", nitpicking.PriorityP1, "")
		peerRootID = create("Peer root", nitpicking.PriorityP0, "")
		auntID = create("Aunt", nitpicking.PriorityP0, rootID)
		cousinID = create("Cousin", nitpicking.PriorityP2, auntID)
		parentID = create("Parent", nitpicking.PriorityP1, rootID)
		siblingID = create("Sibling", nitpicking.PriorityP1, parentID)
		nephewID = create("Nephew", nitpicking.PriorityP2, siblingID)
		focusedID = create("Focused", nitpicking.PriorityP2, parentID)
		childID = create("Child", nitpicking.PriorityP2, focusedID)
		return memAppBridge{app: app}, rootID, auntID, cousinID, parentID, siblingID, nephewID, focusedID, childID, peerRootID
	}

	childByID := func(t *testing.T, node map[string]any, id string) map[string]any {
		t.Helper()
		children, ok := node["children"].([]any)
		if !ok {
			t.Fatalf("node %v children is not a slice: %T", node["ticket_id"], node["children"])
		}
		for _, item := range children {
			m, ok := item.(map[string]any)
			if !ok {
				t.Fatalf("child is not an object: %T", item)
			}
			if m["ticket_id"] == id {
				return m
			}
		}
		t.Fatalf("child %q not found under %v", id, node["ticket_id"])
		return nil
	}

	t.Run("target_mode_keeps_aunt_and_sibling_compact", func(t *testing.T) {
		t.Parallel()
		// Given:
		bridge, _, auntID, _, parentID, siblingID, _, focusedID, childID, _ := buildFixture(t)
		// When:
		code, stdout, stderr := runCLI(t, bridge, "/", nil, "",
			"rel", "tree", "--ticket", focusedID, "--expand", "target")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		if obj["expand"] != "target" {
			t.Fatalf("expand=%v, want target", obj["expand"])
		}
		rootNode := mustMap(t, obj, "root")
		auntNode := childByID(t, rootNode, auntID)
		if auntNode["expanded"] != false || len(mustSlice(t, auntNode, "children")) != 0 || auntNode["child_count"] != float64(1) {
			t.Fatalf("expected compact aunt, got %v", auntNode)
		}
		parentNode := childByID(t, rootNode, parentID)
		siblingNode := childByID(t, parentNode, siblingID)
		if siblingNode["expanded"] != false || len(mustSlice(t, siblingNode, "children")) != 0 || siblingNode["child_count"] != float64(1) {
			t.Fatalf("expected compact sibling, got %v", siblingNode)
		}
		focusedNode := childByID(t, parentNode, focusedID)
		if focusedNode["expanded"] != true {
			t.Fatalf("expected focused expanded=true, got %v", focusedNode)
		}
		_ = childByID(t, focusedNode, childID)
	})

	t.Run("siblings_mode_expands_direct_sibling_but_keeps_aunt_compact", func(t *testing.T) {
		t.Parallel()
		// Given:
		bridge, _, auntID, _, parentID, siblingID, nephewID, focusedID, childID, _ := buildFixture(t)
		// When:
		code, stdout, stderr := runCLI(t, bridge, "/", nil, "",
			"rel", "tree", "--ticket", focusedID, "--expand", "siblings")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		if obj["expand"] != "siblings" {
			t.Fatalf("expand=%v, want siblings", obj["expand"])
		}
		rootNode := mustMap(t, obj, "root")
		auntNode := childByID(t, rootNode, auntID)
		if auntNode["expanded"] != false || len(mustSlice(t, auntNode, "children")) != 0 || auntNode["child_count"] != float64(1) {
			t.Fatalf("expected compact aunt in siblings mode, got %v", auntNode)
		}
		parentNode := childByID(t, rootNode, parentID)
		siblingNode := childByID(t, parentNode, siblingID)
		if siblingNode["expanded"] != true {
			t.Fatalf("expected expanded sibling in siblings mode, got %v", siblingNode)
		}
		_ = childByID(t, siblingNode, nephewID)
		focusedNode := childByID(t, parentNode, focusedID)
		_ = childByID(t, focusedNode, childID)
	})

	t.Run("all_mode_expands_full_tree_and_omits_peer_root", func(t *testing.T) {
		t.Parallel()
		// Given:
		bridge, rootID, auntID, cousinID, parentID, siblingID, nephewID, focusedID, childID, peerRootID := buildFixture(t)
		// When:
		code, stdout, stderr := runCLI(t, bridge, "/", nil, "",
			"rel", "tree", "--ticket", focusedID, "--expand", "all")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		if strings.Contains(stdout, peerRootID) {
			t.Fatalf("peer root %q must not appear in tree output", peerRootID)
		}
		obj := decodeJSONObject(t, stdout)
		if obj["expand"] != "all" {
			t.Fatalf("expand=%v, want all", obj["expand"])
		}
		rootNode := mustMap(t, obj, "root")
		if rootNode["ticket_id"] != rootID {
			t.Fatalf("root=%v, want %s", rootNode["ticket_id"], rootID)
		}
		auntNode := childByID(t, rootNode, auntID)
		if auntNode["expanded"] != true {
			t.Fatalf("expected expanded aunt in all mode, got %v", auntNode)
		}
		_ = childByID(t, auntNode, cousinID)
		parentNode := childByID(t, rootNode, parentID)
		siblingNode := childByID(t, parentNode, siblingID)
		if siblingNode["expanded"] != true {
			t.Fatalf("expected expanded sibling in all mode, got %v", siblingNode)
		}
		_ = childByID(t, siblingNode, nephewID)
		focusedNode := childByID(t, parentNode, focusedID)
		_ = childByID(t, focusedNode, childID)
	})

	t.Run("siblings_mode_on_root_ticket_succeeds", func(t *testing.T) {
		t.Parallel()
		// Given:
		bridge, rootID, auntID, cousinID, _, _, _, _, _, _ := buildFixture(t)
		// When:
		code, stdout, stderr := runCLI(t, bridge, "/", nil, "",
			"rel", "tree", "--ticket", rootID, "--expand", "siblings")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		rootNode := mustMap(t, obj, "root")
		auntNode := childByID(t, rootNode, auntID)
		_ = childByID(t, auntNode, cousinID)
	})

	t.Run("invalid_expand_fails_before_workspace_discovery", func(t *testing.T) {
		t.Parallel()
		// Given: empty filesystem (no workspace)
		app := newMemApp(t, nil)
		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", nil, "",
			"rel", "tree", "--ticket", "APP-a1b2c", "--expand", "bogus")
		// Then:
		if code != 2 || stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		errObj := decodeJSONObject(t, stderr)
		if errObj["category"] != "validation_error" {
			t.Fatalf("category=%v, want validation_error", errObj["category"])
		}
	})
}

type graphStubWorkspace struct {
	np.Workspace
	graph nitpicking.Graph
}

func (graphStubWorkspace) Close() error { return nil }

func (w graphStubWorkspace) GetGraph(context.Context) (nitpicking.Graph, error) {
	return w.graph, nil
}

func TestCommands_RelSummaryAndGraphIncludeClosed(t *testing.T) {
	t.Parallel()

	stubApp := func(g nitpicking.Graph) fakeApp {
		return fakeApp{
			discoverFn: func(context.Context, string, nitpicking.DiscoverOptions) (string, error) {
				return "/work/.np", nil
			},
			openFn: func(context.Context, string, nitpicking.OpenOptions) (np.Workspace, error) {
				return graphStubWorkspace{graph: g}, nil
			},
		}
	}

	// Graph with:
	// - APP-a0001 (open): parent=APP-c0001 (closed), blocked_by=[APP-c0001, APP-d0001], related_to=[APP-c0001, APP-d0001]
	// - APP-b0001 (open): parent=APP-a0001
	// - APP-c0001 (closed): parent=null, blocked_by=[APP-a0001] (forms cycle with APP-a0001 only when closed included)
	// - APP-d0001 (deferred): parent=APP-de101 (genuinely dangling)
	sampleGraph := nitpicking.Graph{
		Nodes: []nitpicking.GraphNode{
			{ID: "APP-a0001", Title: "Open mid", Priority: nitpicking.PriorityP1, State: nitpicking.StateOpen},
			{ID: "APP-b0001", Title: "Open leaf", Priority: nitpicking.PriorityP2, State: nitpicking.StateOpen, Ready: true},
			{ID: "APP-c0001", Title: "Closed root", Priority: nitpicking.PriorityP1, State: nitpicking.StateClosed},
			{ID: "APP-d0001", Title: "Deferred blocker", Priority: nitpicking.PriorityP3, State: nitpicking.StateDeferred},
		},
		Edges: []nitpicking.GraphEdge{
			{Type: nitpicking.EdgeBlockedBy, SourceID: "APP-a0001", TargetID: "APP-c0001"},
			{Type: nitpicking.EdgeBlockedBy, SourceID: "APP-a0001", TargetID: "APP-d0001"},
			{Type: nitpicking.EdgeBlockedBy, SourceID: "APP-c0001", TargetID: "APP-a0001"},
			{Type: nitpicking.EdgeParent, SourceID: "APP-a0001", TargetID: "APP-c0001", Dangling: false},
			{Type: nitpicking.EdgeParent, SourceID: "APP-b0001", TargetID: "APP-a0001", Dangling: false},
			{Type: nitpicking.EdgeParent, SourceID: "APP-d0001", TargetID: "APP-de101", Dangling: true},
			{Type: nitpicking.EdgeRelatedTo, SourceID: "APP-a0001", TargetID: "APP-c0001"},
			{Type: nitpicking.EdgeRelatedTo, SourceID: "APP-a0001", TargetID: "APP-d0001"},
		},
	}

	t.Run("rel_graph_default_excludes_closed_keeps_deferred_and_dangling", func(t *testing.T) {
		t.Parallel()
		// Given: sampleGraph containing open, deferred, closed, and genuinely dangling parent edges
		app := stubApp(sampleGraph)
		// When: running rel graph with default flags
		code, stdout, stderr := runCLI(t, app, "/work", nil, "", "rel", "graph")
		// Then: closed node and its incident edges are omitted without marking APP-a0001->APP-c0001 dangling
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		nodes := mustSlice(t, obj, "nodes")
		if len(nodes) != 3 {
			t.Fatalf("len(nodes)=%d, want 3 (open+deferred): %v", len(nodes), nodes)
		}
		for _, raw := range nodes {
			m, ok := raw.(map[string]any)
			if !ok {
				t.Fatalf("node not object: %T", raw)
			}
			if m["ticket_id"] == "APP-c0001" {
				t.Fatalf("closed ticket APP-c0001 should be excluded by default")
			}
		}
		edges := mustSlice(t, obj, "edges")
		if len(edges) != 4 {
			t.Fatalf("len(edges)=%d, want 4: %v", len(edges), edges)
		}
		for _, raw := range edges {
			m, ok := raw.(map[string]any)
			if !ok {
				t.Fatalf("edge not object: %T", raw)
			}
			if m["source_id"] == "APP-c0001" || m["target_id"] == "APP-c0001" {
				t.Fatalf("edge referencing closed ticket should be omitted: %v", m)
			}
			if m["edge_type"] == "parent" && m["source_id"] == "APP-d0001" {
				if m["dangling"] != true || m["target_id"] != "APP-de101" {
					t.Fatalf("expected genuinely dangling parent edge preserved, got %v", m)
				}
			}
		}
	})

	t.Run("rel_graph_include_closed_restores_closed_nodes_and_edges", func(t *testing.T) {
		t.Parallel()
		// Given: sampleGraph
		app := stubApp(sampleGraph)
		// When: passing --include-closed
		code, stdout, stderr := runCLI(t, app, "/work", nil, "", "rel", "graph", "--include-closed")
		// Then: all 4 nodes and all 8 edges are emitted
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		if len(mustSlice(t, obj, "nodes")) != 4 {
			t.Fatalf("expected 4 nodes with --include-closed, got %v", obj["nodes"])
		}
		if len(mustSlice(t, obj, "edges")) != 8 {
			t.Fatalf("expected 8 edges with --include-closed, got %v", obj["edges"])
		}
	})

	t.Run("rel_summary_default_excludes_closed_and_keeps_deferred_and_dangling", func(t *testing.T) {
		t.Parallel()
		// Given: sampleGraph
		app := stubApp(sampleGraph)
		// When: running rel summary with default flags
		code, stdout, stderr := runCLI(t, app, "/work", nil, "", "rel", "summary")
		// Then: APP-a0001 is root of {APP-a0001, APP-b0001} (not dangling), APP-d0001 has dangling root_ids,
		// blocking chain omits closed cycle, related cluster omits APP-c0001
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		hierarchies := mustSlice(t, obj, "hierarchies")
		if len(hierarchies) != 2 {
			t.Fatalf("len(hierarchies)=%d, want 2: %v", len(hierarchies), hierarchies)
		}
		h0, ok := hierarchies[0].(map[string]any)
		if !ok {
			t.Fatalf("h0 not object")
		}
		if h0["has_dangling_parent"] != false || h0["has_cycle"] != false {
			t.Fatalf("h0 flags=%v", h0)
		}
		if roots := mustSlice(t, h0, "root_ids"); len(roots) != 1 || roots[0] != "APP-a0001" {
			t.Fatalf("h0 root_ids=%v, want [APP-a0001]", roots)
		}
		h1, ok := hierarchies[1].(map[string]any)
		if !ok {
			t.Fatalf("h1 not object")
		}
		if h1["has_dangling_parent"] != true {
			t.Fatalf("h1 should report genuinely dangling parent: %v", h1)
		}
		if roots := mustSlice(t, h1, "root_ids"); len(roots) != 1 || roots[0] != "APP-d0001" {
			t.Fatalf("h1 root_ids=%v, want [APP-d0001]", roots)
		}

		chains := mustSlice(t, obj, "blocking_chains")
		if len(chains) != 1 {
			t.Fatalf("len(chains)=%d, want 1", len(chains))
		}
		c0, ok := chains[0].(map[string]any)
		if !ok {
			t.Fatalf("c0 not object")
		}
		if c0["blocker_cycle"] != false {
			t.Fatalf("closed blocker cycle should be excluded by default: %v", c0)
		}
		if members := mustSlice(t, c0, "member_ids"); len(members) != 2 {
			t.Fatalf("blocking chain members=%v, want 2", members)
		}

		clusters := mustSlice(t, obj, "related_clusters")
		if len(clusters) != 1 {
			t.Fatalf("len(clusters)=%d, want 1", len(clusters))
		}
		cl0, ok := clusters[0].(map[string]any)
		if !ok {
			t.Fatalf("cl0 not object")
		}
		if members := mustSlice(t, cl0, "member_ids"); len(members) != 2 {
			t.Fatalf("related cluster members=%v, want 2 (open+deferred)", members)
		}
	})

	t.Run("rel_summary_include_closed_restores_closed_root_and_cycle", func(t *testing.T) {
		t.Parallel()
		// Given: sampleGraph
		app := stubApp(sampleGraph)
		// When: passing --include-closed
		code, stdout, stderr := runCLI(t, app, "/work", nil, "", "rel", "summary", "--include-closed")
		// Then: APP-c0001 is root of {APP-a0001, APP-b0001, APP-c0001}, blocking_chains reports blocker_cycle=true
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		hierarchies := mustSlice(t, obj, "hierarchies")
		h0, ok := hierarchies[0].(map[string]any)
		if !ok {
			t.Fatalf("h0 not object")
		}
		if roots := mustSlice(t, h0, "root_ids"); len(roots) != 1 || roots[0] != "APP-c0001" {
			t.Fatalf("h0 root_ids=%v, want [APP-c0001]", roots)
		}
		chains := mustSlice(t, obj, "blocking_chains")
		c0, ok := chains[0].(map[string]any)
		if !ok {
			t.Fatalf("c0 not object")
		}
		if c0["blocker_cycle"] != true {
			t.Fatalf("expected blocker_cycle=true with --include-closed, got %v", c0)
		}
		clusters := mustSlice(t, obj, "related_clusters")
		cl0, ok := clusters[0].(map[string]any)
		if !ok {
			t.Fatalf("cl0 not object")
		}
		if members := mustSlice(t, cl0, "member_ids"); len(members) != 3 {
			t.Fatalf("related cluster members=%v, want 3", members)
		}
	})

	t.Run("conflicting_include_closed_flags_fail_before_discovery", func(t *testing.T) {
		t.Parallel()
		// Given: empty filesystem (no workspace)
		app := newMemApp(t, nil)
		for _, sub := range []string{"summary", "graph"} {
			// When: passing both --include-closed and --no-include-closed
			code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/empty", nil, "",
				"rel", sub, "--include-closed", "--no-include-closed")
			// Then: validation_error (exit 2) before workspace discovery
			if code != 2 || stdout != "" {
				t.Fatalf("rel %s: code=%d stdout=%q stderr=%q", sub, code, stdout, stderr)
			}
			errObj := decodeJSONObject(t, stderr)
			if errObj["category"] != "validation_error" {
				t.Fatalf("rel %s: category=%v, want validation_error", sub, errObj["category"])
			}
		}
	})
}

func TestCommands_WorkspaceDoctorFixAndUtilities(t *testing.T) {
	t.Parallel()

	t.Run("doctor_non_allowlisted_forced_unfixable_and_root_fallback", func(t *testing.T) {
		t.Parallel()
		// Given: fakeApp returning no workspace on discovery
		app := fakeApp{
			discoverFn: func(context.Context, string, nitpicking.DiscoverOptions) (string, error) {
				return "", &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "not found"}
			},
		}
		// When:
		code, stdout, stderr := runCLI(t, app, "/no/such/dir", nil, "", "workspace", "doctor")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		if obj["workspace_path"] != "/no/such/dir" || obj["healthy"] != false {
			t.Fatalf("unexpected doctor fallback: %v", obj)
		}
	})

	t.Run("doctor_explicit_missing_normalizes_path", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/work/repo", nil, "",
			"workspace", "doctor", "--workspace", "../empty-dir")
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		if obj["workspace_path"] != "/work/empty-dir/.np" || obj["healthy"] != false {
			t.Fatalf("unexpected explicit missing doctor report: %v", obj)
		}
	})

	t.Run("doctor_invalid_reference_time_fails_before_fs", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		code, _, _ := runCLI(t, memAppBridge{app: app}, "/empty", nil, "",
			"workspace", "doctor", "--reference-time", "2026-12-31T23:59:60Z")
		if code != 2 {
			t.Fatalf("got code=%d, want 2", code)
		}
	})

	t.Run("workspace_fix_allowlist_and_dry_run", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		env := map[string]string{"NP_AUTHOR": "agent-1"}

		// Non-allowlisted check fails with exit 2 before discovery
		code, _, _ := runCLI(t, memAppBridge{app: app}, "/empty", env, "",
			"workspace", "fix", "blocker_cycle")
		if code != 2 {
			t.Fatalf("got code=%d, want 2", code)
		}

		// Allowlisted check on real workspace with dangling parent
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}
		ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer func() { _ = ws.Close() }()
		p, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "P", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket p: %v", err)
		}
		c, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "C", Author: "alice", Parent: &p.Ticket.ID})
		if err != nil {
			t.Fatalf("CreateTicket c: %v", err)
		}
		if _, err := ws.DeleteTicket(t.Context(), p.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{ChildMode: nitpicking.ChildModeDangling}); err != nil {
			t.Fatalf("DeleteTicket: %v", err)
		}

		// Dry run
		code, stdout, _ := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"workspace", "fix", "dangling_parent", "--dry-run")
		if code != 0 {
			t.Fatalf("fix dry-run failed: %d", code)
		}
		dryObj := decodeJSONObject(t, stdout)
		if dryObj["applied_count"] != float64(0) || len(mustSlice(t, dryObj, "modified_tickets")) != 1 {
			t.Fatalf("unexpected dry-run result: %v", dryObj)
		}
		_ = c
	})

	t.Run("author_and_version_workspace_free", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		env := map[string]string{"NP_WORKSPACE": "/broken", "NP_PREFIX": "bad!", "NP_AUTHOR": "   "}

		// Seeded author deterministic
		c1, out1, err1 := runCLI(t, memAppBridge{app: app}, "/empty", env, "", "author", "--seed=")
		c2, out2, err2 := runCLI(t, memAppBridge{app: app}, "/empty", env, "", "author", "--seed", "")
		if c1 != 0 || c2 != 0 || err1 != "" || err2 != "" || out1 != out2 {
			t.Fatalf("seeded author mismatch: c1=%d c2=%d out1=%q out2=%q", c1, c2, out1, out2)
		}

		// Version with fakeBuildInfo
		var stdout, stderr bytes.Buffer
		rt := np.Runtime{
			App:       memAppBridge{app: app},
			Stdout:    &stdout,
			Stderr:    &stderr,
			Getenv:    func(k string) string { return env[k] },
			Getwd:     func() (string, error) { return "/empty", nil },
			BuildInfo: fakeBuildInfo("(devel)"),
		}
		code := np.Run(t.Context(), rt, []string{"np", "version"})
		if code != 0 || stderr.String() != "" {
			t.Fatalf("version failed: code=%d stderr=%q", code, stderr.String())
		}
		vObj := decodeJSONObject(t, stdout.String())
		if vObj["version"] != np.CLIVersion || vObj["vcs_revision"] != "deadbeef" || vObj["bundle_version"] != float64(1) {
			t.Fatalf("unexpected version output: %v", vObj)
		}
	})
}

func TestCommands_QueryListFiltersAndMutualExclusions(t *testing.T) {
	t.Parallel()

	t.Run("composable_filters_and_unknown_parent_returns_empty", func(t *testing.T) {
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
		t1, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:        "Match",
			Author:       "alice",
			Priority:     nitpicking.PriorityP1,
			InitialState: nitpicking.StateDeferred,
			Labels:       []nitpicking.Label{{Key: "team", Value: "core"}, {Key: "kind", Value: "bug"}},
		})
		if err != nil {
			t.Fatalf("CreateTicket t1: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:    "Other author",
			Author:   "bob",
			Priority: nitpicking.PriorityP1,
			Labels:   []nitpicking.Label{{Key: "team", Value: "core"}, {Key: "kind", Value: "bug"}},
		}); err != nil {
			t.Fatalf("CreateTicket t2: %v", err)
		}

		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", map[string]string{"NP_AUTHOR": "bob"}, "",
			"query", "list",
			"--state", "open", "--state", "deferred",
			"--priority", "P0", "--priority", "P1",
			"--label", "team:core", "--label", "kind:*",
			"--created-by", "alice",
		)
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		items := decodeJSONArray(t, stdout)
		if len(items) != 1 || items[0]["ticket_id"] != t1.Ticket.ID {
			t.Fatalf("unexpected query list result: %v", items)
		}

		// When: unknown same-prefix --parent returns []
		code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "",
			"query", "list", "--parent", "APP-zzzzz")
		// Then:
		if code != 0 || stderr != "" || stdout != "[]\n" {
			t.Fatalf("unknown parent: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("mutual_exclusion_flags_rejected", func(t *testing.T) {
		t.Parallel()
		app := newMemApp(t, nil)
		for _, args := range [][]string{
			{"query", "list", "--parent", "APP-a1b2c", "--root"},
			{"query", "list", "--claimed", "--unclaimed"},
			{"query", "list", "--ready", "--not-ready"},
		} {
			code, _, _ := runCLI(t, memAppBridge{app: app}, "/", nil, "", args...)
			if code != 2 {
				t.Fatalf("args %v: got code=%d, want 2", args, code)
			}
		}
	})
}

func TestCommands_ClaimAcquireRelRemoveAndSingleUndefer(t *testing.T) {
	t.Parallel()

	t.Run("claim_acquire_guardrail_and_conflict", func(t *testing.T) {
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
		t1, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title: "Target", Author: "alice", Labels: []nitpicking.Label{{Key: "area", Value: "cli"}},
		})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		env := map[string]string{"NP_AUTHOR": "agent-1"}

		// When: mismatched label guardrail -> exit 2
		code, _, _ := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"claim", "acquire", t1.Ticket.ID, "--label", "area:web")
		if code != 2 {
			t.Fatalf("guardrail mismatch: got %d, want 2", code)
		}

		// When: matching acquire -> exit 0 with claim_token & claimed_at
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"claim", "acquire", t1.Ticket.ID, "--label", "area:cli")
		if code != 0 || stderr != "" {
			t.Fatalf("acquire failed: code=%d stderr=%q", code, stderr)
		}
		assertExactKeys(t, decodeJSONObject(t, stdout), "claim_token", "claimed_at")

		// When: second acquire -> exit 4
		code, _, _ = runCLI(t, memAppBridge{app: app}, "/", env, "",
			"claim", "acquire", t1.Ticket.ID)
		if code != 4 {
			t.Fatalf("already claimed: got %d, want 4", code)
		}
	})

	t.Run("rel_remove_idempotent", func(t *testing.T) {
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
		a, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "A", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket a: %v", err)
		}
		b, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{Title: "B", Author: "alice"})
		if err != nil {
			t.Fatalf("CreateTicket b: %v", err)
		}

		// When: remove absent edge -> idempotent {}
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", map[string]string{"NP_AUTHOR": "agent-1"}, "",
			"rel", "remove", "--source", a.Ticket.ID, "--type", "blocks", "--target", b.Ticket.ID)
		// Then:
		if code != 0 || stderr != "" || stdout != "{}\n" {
			t.Fatalf("rel remove failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("state_undefer_single_ticket", func(t *testing.T) {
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
		def, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title: "Deferred", Author: "alice", InitialState: nitpicking.StateDeferred,
		})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}

		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", map[string]string{"NP_AUTHOR": "agent-1"}, "",
			"state", "undefer", def.Ticket.ID)
		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("undefer failed: code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		if len(mustSlice(t, obj, "transitioned_ids")) != 1 {
			t.Fatalf("unexpected undefer output: %v", obj)
		}
	})

	t.Run("state_undefer_mutual_exclusion_and_neither", func(t *testing.T) {
		t.Parallel()
		localApp := newMemApp(t, nil)
		// Given/When/Then: neither, both, and empty positional + --label all fail with exit 2.
		for _, tc := range []struct {
			name string
			args []string
		}{
			{name: "neither", args: []string{"state", "undefer"}},
			{name: "both", args: []string{"state", "undefer", "APP-a1b2c", "--label", "a:b"}},
			{name: "empty_positional_and_label", args: []string{"state", "undefer", "", "--label", "a:b"}},
		} {
			code, stdout, stderr := runCLI(t, memAppBridge{app: localApp}, "/", map[string]string{"NP_AUTHOR": "agent-1"}, "", tc.args...)
			if code != 2 || stdout != "" || decodeJSONObject(t, stderr)["category"] != "validation_error" {
				t.Fatalf("%s: got code=%d stdout=%q stderr=%q", tc.name, code, stdout, stderr)
			}
		}
	})
}

func TestCommands_DoctorCorruptedEntryReferenceTimeAndAuthorVariety(t *testing.T) {
	t.Parallel()

	t.Run("doctor_corrupted_np_entry_exits_zero_with_integrity_finding", func(t *testing.T) {
		t.Parallel()
		// Given: non-directory .np file on disk
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".np"), []byte("corrupted"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		app := newBBoltApp(t, nil)

		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, dir, nil, "", "workspace", "doctor")

		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		if obj["healthy"] != false {
			t.Fatalf("expected healthy=false, got %v", obj)
		}
		findings := mustSlice(t, obj, "findings")
		if len(findings) != 1 {
			t.Fatalf("expected 1 finding, got %v", findings)
		}
		first, ok := findings[0].(map[string]any)
		if !ok || first["check_id"] != "workspace_integrity" || first["fixable"] != false {
			t.Fatalf("unexpected finding: %v", findings[0])
		}
	})

	t.Run("doctor_reference_time_offset_flooring", func(t *testing.T) {
		t.Parallel()
		// Given: two deferred tickets around the 10-day floored cutoff 2026-12-01T08:00:00.000Z
		dir := t.TempDir()
		curTime := time.Date(2026, 12, 1, 7, 59, 59, 999_000_000, time.UTC)
		app := newBBoltApp(t, func() time.Time { return curTime })
		if err := app.Init(t.Context(), dir, "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}
		ws, err := app.Open(t.Context(), dir, nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		stale, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title: "Stale 1ms", Author: "alice", InitialState: nitpicking.StateDeferred,
		})
		if err != nil {
			t.Fatalf("CreateTicket stale: %v", err)
		}
		curTime = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title: "Exact boundary", Author: "alice", InitialState: nitpicking.StateDeferred,
		}); err != nil {
			t.Fatalf("CreateTicket boundary: %v", err)
		}
		_ = ws.Close()

		// When:
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, dir, nil, "",
			"workspace", "doctor", "--stale-deferred-days", "10", "--reference-time", "2026-12-11T02:00:00.0009-06:00")

		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		findings := mustSlice(t, obj, "findings")
		if len(findings) != 1 {
			t.Fatalf("expected 1 stale_deferred finding, got %v", findings)
		}
		f, ok := findings[0].(map[string]any)
		if !ok {
			t.Fatalf("expected object finding, got %T", findings[0])
		}
		ids := mustSlice(t, f, "ticket_ids")
		if f["check_id"] != "stale_deferred" || len(ids) != 1 || ids[0] != stale.Ticket.ID {
			t.Fatalf("unexpected stale_deferred finding: %v", f)
		}
	})

	t.Run("author_unseeded_variety", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		seen := make(map[string]struct{}, 100)
		// When:
		for range 100 {
			code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "", "author")
			if code != 0 || stderr != "" {
				t.Fatalf("author failed: code=%d stderr=%q", code, stderr)
			}
			a := mustString(t, decodeJSONObject(t, stdout), "author")
			if err := nitpicking.ValidateAuthor(a); err != nil {
				t.Fatalf("invalid generated author %q: %v", a, err)
			}
			seen[a] = struct{}{}
		}
		// Then:
		if len(seen) < 50 {
			t.Fatalf("expected >= 50 distinct unseeded authors, got %d", len(seen))
		}
	})
}

func TestCommands_LabelListByStateAndOrdering(t *testing.T) {
	t.Parallel()

	t.Run("empty_workspace_emits_empty_array", func(t *testing.T) {
		t.Parallel()

		// Given
		app := newMemApp(t, nil)
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}

		// When
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "", "label", "list")

		// Then
		if code != 0 || stderr != "" || stdout != "[]\n" {
			t.Fatalf("label list empty: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("emits_flat_state_counts_and_canonical_ordering", func(t *testing.T) {
		t.Parallel()

		// Given
		app := newMemApp(t, nil)
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}
		ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer func() { _ = ws.Close() }()

		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Open ticket",
			Author: "alice",
			Labels: []nitpicking.Label{
				{Key: "Area", Value: "cli"},
				{Key: "kind", Value: "bug"},
			},
		}); err != nil {
			t.Fatalf("CreateTicket #1: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:        "Deferred ticket",
			Author:       "alice",
			InitialState: nitpicking.StateDeferred,
			Labels: []nitpicking.Label{
				{Key: "area", Value: "api"},
				{Key: "kind", Value: "bug"},
			},
		}); err != nil {
			t.Fatalf("CreateTicket #2: %v", err)
		}
		closedRes, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Closed ticket",
			Author: "alice",
			Labels: []nitpicking.Label{
				{Key: "area", Value: "cli"},
				{Key: "kind", Value: "docs"},
			},
		})
		if err != nil {
			t.Fatalf("CreateTicket #3: %v", err)
		}
		if _, err := ws.TransitionState(t.Context(), closedRes.Ticket.ID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{
			ClosingReason: "done",
		}); err != nil {
			t.Fatalf("TransitionState(closed): %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Tie-break and underscore key",
			Author: "alice",
			Labels: []nitpicking.Label{
				{Key: "AREA", Value: "Beta"},
				{Key: "_Meta", Value: "v1"},
			},
		}); err != nil {
			t.Fatalf("CreateTicket #4: %v", err)
		}
		deletedRes, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Deleted ticket",
			Author: "alice",
			Labels: []nitpicking.Label{
				{Key: "area", Value: "cli"},
				{Key: "legacy", Value: "old"},
			},
		})
		if err != nil {
			t.Fatalf("CreateTicket #5: %v", err)
		}
		if _, err := ws.DeleteTicket(t.Context(), deletedRes.Ticket.ID, "alice", nitpicking.DeleteTicketOptions{
			ChildMode: nitpicking.ChildModeDelete,
		}); err != nil {
			t.Fatalf("DeleteTicket: %v", err)
		}

		// When
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "", "label", "list")

		// Then
		if code != 0 || stderr != "" {
			t.Fatalf("label list failed: code=%d stderr=%q", code, stderr)
		}
		got := decodeJSONArray(t, stdout)
		want := []map[string]any{
			{
				"key": "_meta",
				"values": []any{
					map[string]any{
						"value":    "v1",
						"total":    float64(1),
						"open":     float64(1),
						"deferred": float64(0),
						"closed":   float64(0),
					},
				},
			},
			{
				"key": "area",
				"values": []any{
					map[string]any{
						"value":    "cli",
						"total":    float64(2),
						"open":     float64(1),
						"deferred": float64(0),
						"closed":   float64(1),
					},
					map[string]any{
						"value":    "Beta",
						"total":    float64(1),
						"open":     float64(1),
						"deferred": float64(0),
						"closed":   float64(0),
					},
					map[string]any{
						"value":    "api",
						"total":    float64(1),
						"open":     float64(0),
						"deferred": float64(1),
						"closed":   float64(0),
					},
				},
			},
			{
				"key": "kind",
				"values": []any{
					map[string]any{
						"value":    "bug",
						"total":    float64(2),
						"open":     float64(1),
						"deferred": float64(1),
						"closed":   float64(0),
					},
					map[string]any{
						"value":    "docs",
						"total":    float64(1),
						"open":     float64(0),
						"deferred": float64(0),
						"closed":   float64(1),
					},
				},
			},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("label list output mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestCommands_CommentShowAndTicketShowFlags(t *testing.T) {
	t.Parallel()

	t.Run("comment show infers prefix for upward discovery and normalizes Crockford IDs", func(t *testing.T) {
		t.Parallel()

		// Given: outer APP workspace and nested inner OTHER workspace
		outer := t.TempDir()
		inner := outer + "/inner"
		if err := mkDirAll(inner); err != nil {
			t.Fatalf("mkDirAll: %v", err)
		}
		app := newBBoltApp(t, nil)
		if err := app.Init(t.Context(), outer, "APP"); err != nil {
			t.Fatalf("Init outer: %v", err)
		}
		if err := app.Init(t.Context(), inner, "OTHER"); err != nil {
			t.Fatalf("Init inner: %v", err)
		}
		wsOuter, err := app.Open(t.Context(), outer+"/.np", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open outer: %v", err)
		}
		t.Cleanup(func() {
			// Best-effort cleanup of test workspace handle.
			_ = wsOuter.Close()
		})
		tkt, err := wsOuter.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Outer ticket",
			Author: "alice",
		})
		if err != nil {
			t.Fatalf("CreateTicket: %v", err)
		}
		cmt, err := wsOuter.AddComment(t.Context(), tkt.Ticket.ID, "Discovered from inner cwd", "bob")
		if err != nil {
			t.Fatalf("AddComment: %v", err)
		}

		// When: pass uppercase CommentID from inner cwd
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, inner, nil, "",
			"comment", "show", strings.ToUpper(cmt.ID))

		// Then:
		if code != 0 || stderr != "" {
			t.Fatalf("comment show failed: code=%d stderr=%q", code, stderr)
		}
		obj := decodeJSONObject(t, stdout)
		if obj["ticket_id"] != tkt.Ticket.ID {
			t.Fatalf("ticket_id = %v, want %s", obj["ticket_id"], tkt.Ticket.ID)
		}
		cObj := mustMap(t, obj, "comment")
		if cObj["comment_id"] != cmt.ID || cObj["body"] != "Discovered from inner cwd" {
			t.Fatalf("unexpected comment: %v", cObj)
		}
	})

	t.Run("comment show error exit codes", func(t *testing.T) {
		t.Parallel()

		app := newMemApp(t, nil)
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}

		cases := []struct {
			name     string
			args     []string
			wantCode int
			wantCat  string
		}{
			{
				name:     "malformed_comment_id",
				args:     []string{"comment", "show", "APP-a1b2c-c00000u"},
				wantCode: 2,
				wantCat:  "validation_error",
			},
			{
				name:     "prefix_mismatch_against_flag",
				args:     []string{"comment", "show", "--prefix", "APP", "OTHER-a1b2c-c000001"},
				wantCode: 5,
				wantCat:  "prefix_mismatch",
			},
			{
				name:     "unknown_comment_not_found",
				args:     []string{"comment", "show", "APP-a1b2c-c000001"},
				wantCode: 3,
				wantCat:  "not_found",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "", tc.args...)
				if code != tc.wantCode || stdout != "" {
					t.Fatalf("got code=%d stdout=%q, want code=%d empty stdout; stderr=%q", code, stdout, tc.wantCode, stderr)
				}
				if got := decodeJSONObject(t, stderr)["category"]; got != tc.wantCat {
					t.Fatalf("category=%v, want %q", got, tc.wantCat)
				}
			})
		}
	})

	t.Run("ticket show rejects conflicting --include-comments and --no-include-comments", func(t *testing.T) {
		t.Parallel()

		app := newMemApp(t, nil)
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}
		code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "",
			"ticket", "show", "APP-a1b2c", "--include-comments", "--no-include-comments")
		if code != 2 || stdout != "" {
			t.Fatalf("got code=%d stdout=%q, want code=2; stderr=%q", code, stdout, stderr)
		}
		if got := decodeJSONObject(t, stderr)["category"]; got != "validation_error" {
			t.Fatalf("category=%v, want validation_error", got)
		}
	})

	t.Run("np preserves GFM prose verbatim UTF-8 across create, show, comment, and close", func(t *testing.T) {
		t.Parallel()
		// Given:
		app := newMemApp(t, nil)
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init: %v", err)
		}
		env := map[string]string{"NP_AUTHOR": "agent-1"}
		desc := "### Why\n\n- **Bold** item with `<ticket_id>` and [link](https://example.com)"
		ac := "- [ ] Criteria with ~~strike~~"
		cmtBody := "Comment with `code` and\nsingle line break"
		closeReason := "Closed with **GFM** reason"

		// When:
		cCode, cOut, cErr := runCLI(t, memAppBridge{app: app}, "/", env,
			`{"title":"GFM verbatim","description":"### Why\n\n- **Bold** item with `+"`"+`<ticket_id>`+"`"+` and [link](https://example.com)","acceptance_criteria":"- [ ] Criteria with ~~strike~~"}`,
			"ticket", "create")
		if cCode != 0 || cErr != "" {
			t.Fatalf("create failed: code=%d err=%s", cCode, cErr)
		}
		id := mustString(t, decodeJSONObject(t, cOut), "ticket_id")

		aCode, aOut, aErr := runCLI(t, memAppBridge{app: app}, "/", env,
			`{"body":"Comment with `+"`"+`code`+"`"+` and\nsingle line break"}`,
			"comment", "add", "--ticket", id)
		if aCode != 0 || aErr != "" {
			t.Fatalf("comment add failed: code=%d err=%s", aCode, aErr)
		}
		cid := mustString(t, decodeJSONObject(t, aOut), "comment_id")

		sCode, sOut, sErr := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"ticket", "show", id, "--include-comments")
		csCode, csOut, csErr := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"comment", "show", cid)
		clCode, _, clErr := runCLI(t, memAppBridge{app: app}, "/", env,
			`{"closing_reason":"Closed with **GFM** reason"}`,
			"state", "close", id)
		sAfterCode, sAfterOut, sAfterErr := runCLI(t, memAppBridge{app: app}, "/", env, "",
			"ticket", "show", id, "--include-comments")

		// Then:
		if sCode != 0 || sErr != "" || csCode != 0 || csErr != "" || clCode != 0 || clErr != "" || sAfterCode != 0 || sAfterErr != "" {
			t.Fatalf("unexpected errors: show=%d(%s) cshow=%d(%s) close=%d(%s) after=%d(%s)",
				sCode, sErr, csCode, csErr, clCode, clErr, sAfterCode, sAfterErr)
		}
		showObj := decodeJSONObject(t, sOut)
		if showObj["description"] != desc || showObj["acceptance_criteria"] != ac {
			t.Errorf("ticket show altered GFM: desc=%q ac=%q", showObj["description"], showObj["acceptance_criteria"])
		}
		cshowObj := mustMap(t, decodeJSONObject(t, csOut), "comment")
		if mustString(t, cshowObj, "body") != cmtBody {
			t.Errorf("comment show altered GFM: %v", cshowObj)
		}
		afterComments, ok := decodeJSONObject(t, sAfterOut)["comments"].([]any)
		if !ok || len(afterComments) < 2 {
			t.Fatalf("expected 2 comments in ticket show: %s", sAfterOut)
		}
		secondCmt, ok := afterComments[1].(map[string]any)
		if !ok || mustString(t, secondCmt, "body") != closeReason {
			t.Errorf("closing_reason altered GFM: %v", afterComments[1])
		}
	})
}

func TestCommands_DefaultTicketOrder_IgnoresCreatedAtAcrossCommands(t *testing.T) {
	t.Parallel()

	// Given: a workspace restored with controlled IDs whose created_at opposes canonical ticket_id order (NP-IO-014)
	now := time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)
	app := newMemApp(t, func() time.Time { return now })
	if err := app.Init(t.Context(), "/", "APP"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = ws.Close() }()

	mkCreate := func(opID string, ms int64, id, title string, prio nitpicking.Priority, state nitpicking.State, parent *string) nitpicking.Operation {
		return nitpicking.Operation{
			OpID:      opID,
			ReplicaID: "rep-seed",
			HLC:       nitpicking.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTime:  time.UnixMilli(ms).UTC(),
			Author:    "alice",
			TicketID:  id,
			OpType:    nitpicking.OpTicketCreate,
			Payload: nitpicking.TicketCreatePayload{
				Title:    title,
				Priority: prio,
				State:    state,
				Parent:   parent,
			},
		}
	}
	mkBlock := func(opID, parentOp string, ms int64, id, targetID string) nitpicking.Operation {
		return nitpicking.Operation{
			OpID:         opID,
			CausalParent: &parentOp,
			ReplicaID:    "rep-seed",
			HLC:          nitpicking.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTime:     time.UnixMilli(ms).UTC(),
			Author:       "alice",
			TicketID:     id,
			OpType:       nitpicking.OpRelAdd,
			Payload:      nitpicking.RelAddPayload{RelType: nitpicking.RelBlockedBy, TargetID: targetID},
		}
	}

	baseMS := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC).UnixMilli()
	step := int64(60_000)
	treeRoot := "APP-r0001"
	treeFocus := "APP-t1001"
	closeP9 := "APP-p9001"
	closeP1 := "APP-p1001"

	bundle := nitpicking.Bundle{
		Version: 1,
		Prefix:  "APP",
		Operations: []nitpicking.Operation{
			mkCreate("op-01", baseMS+1*step, "APP-a9001", "Older ready P1", nitpicking.PriorityP1, nitpicking.StateOpen, nil),
			mkCreate("op-02", baseMS+2*step, "APP-a1001", "Newer ready P1", nitpicking.PriorityP1, nitpicking.StateOpen, nil),
			mkCreate("op-03", baseMS+3*step, "APP-b0001", "Deferred blocker", nitpicking.PriorityP3, nitpicking.StateDeferred, nil),
			mkCreate("op-04", baseMS+4*step, "APP-k9001", "Older blocked P1", nitpicking.PriorityP1, nitpicking.StateOpen, nil),
			mkCreate("op-05", baseMS+5*step, "APP-k1001", "Newer blocked P1", nitpicking.PriorityP1, nitpicking.StateOpen, nil),
			mkBlock("op-06", "op-04", baseMS+6*step, "APP-k9001", "APP-b0001"),
			mkBlock("op-07", "op-05", baseMS+7*step, "APP-k1001", "APP-b0001"),
			mkCreate("op-08", baseMS+8*step, closeP9, "Older closable P1", nitpicking.PriorityP1, nitpicking.StateOpen, nil),
			mkCreate("op-09", baseMS+9*step, "APP-d9001", "Closed child 9", nitpicking.PriorityP2, nitpicking.StateOpen, &closeP9),
			mkCreate("op-10", baseMS+10*step, closeP1, "Newer closable P1", nitpicking.PriorityP1, nitpicking.StateOpen, nil),
			mkCreate("op-11", baseMS+11*step, "APP-d1001", "Closed child 1", nitpicking.PriorityP2, nitpicking.StateOpen, &closeP1),
			mkCreate("op-12", baseMS+12*step, treeRoot, "Tree root", nitpicking.PriorityP2, nitpicking.StateOpen, nil),
			mkCreate("op-13", baseMS+13*step, "APP-t9001", "Older sibling P1", nitpicking.PriorityP1, nitpicking.StateOpen, &treeRoot),
			mkCreate("op-14", baseMS+14*step, treeFocus, "Newer sibling focus P1", nitpicking.PriorityP1, nitpicking.StateOpen, &treeRoot),
			mkCreate("op-15", baseMS+15*step, "APP-c9001", "Older child P1", nitpicking.PriorityP1, nitpicking.StateOpen, &treeFocus),
			mkCreate("op-16", baseMS+16*step, "APP-c1001", "Newer child P1", nitpicking.PriorityP1, nitpicking.StateOpen, &treeFocus),
		},
	}
	if err := ws.RestoreBundle(t.Context(), bundle); err != nil {
		t.Fatalf("RestoreBundle: %v", err)
	}
	for _, closedID := range []string{"APP-d9001", "APP-d1001"} {
		if _, err := ws.TransitionState(t.Context(), closedID, nitpicking.StateClosed, "alice", nitpicking.TransitionOptions{ClosingReason: "done"}); err != nil {
			t.Fatalf("TransitionState(%s): %v", closedID, err)
		}
	}

	extractIDs := func(arr []map[string]any) []string {
		ids := make([]string, len(arr))
		for i, item := range arr {
			ids[i] = mustString(t, item, "ticket_id")
		}
		return ids
	}

	// When / Then: np query list
	code, stdout, stderr := runCLI(t, memAppBridge{app: app}, "/", nil, "", "query", "list", "--priority", "P1")
	if code != 0 || stderr != "" {
		t.Fatalf("query list: code=%d stderr=%s", code, stderr)
	}
	wantList := []string{"APP-a1001", "APP-a9001", "APP-c1001", "APP-c9001", "APP-k1001", "APP-k9001", "APP-p1001", "APP-p9001", "APP-t1001", "APP-t9001"}
	if diff := cmp.Diff(wantList, extractIDs(decodeJSONArray(t, stdout))); diff != "" {
		t.Fatalf("query list order mismatch (-want +got):\n%s", diff)
	}

	// When / Then: np ready
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "ready")
	if code != 0 || stderr != "" {
		t.Fatalf("ready: code=%d stderr=%s", code, stderr)
	}
	wantReady := []string{"APP-a1001", "APP-a9001", "APP-c1001", "APP-c9001", "APP-t9001"}
	if diff := cmp.Diff(wantReady, extractIDs(decodeJSONArray(t, stdout))); diff != "" {
		t.Fatalf("ready order mismatch (-want +got):\n%s", diff)
	}

	// When / Then: np query blocked
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "query", "blocked")
	if code != 0 || stderr != "" {
		t.Fatalf("query blocked: code=%d stderr=%s", code, stderr)
	}
	if diff := cmp.Diff([]string{"APP-k1001", "APP-k9001"}, extractIDs(decodeJSONArray(t, stdout))); diff != "" {
		t.Fatalf("query blocked order mismatch (-want +got):\n%s", diff)
	}

	// When / Then: np query closable
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "query", "closable")
	if code != 0 || stderr != "" {
		t.Fatalf("query closable: code=%d stderr=%s", code, stderr)
	}
	if diff := cmp.Diff([]string{"APP-p1001", "APP-p9001"}, extractIDs(decodeJSONArray(t, stdout))); diff != "" {
		t.Fatalf("query closable order mismatch (-want +got):\n%s", diff)
	}

	// When / Then: np rel tree (siblings and children)
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", nil, "", "rel", "tree", "--ticket", treeFocus, "--expand", "all")
	if code != 0 || stderr != "" {
		t.Fatalf("rel tree: code=%d stderr=%s", code, stderr)
	}
	rootNode := mustMap(t, decodeJSONObject(t, stdout), "root")
	rootChildren := mustSlice(t, rootNode, "children")
	if len(rootChildren) != 2 {
		t.Fatalf("rel tree root children len = %d, want 2: %v", len(rootChildren), rootChildren)
	}
	rc0, ok0 := rootChildren[0].(map[string]any)
	rc1, ok1 := rootChildren[1].(map[string]any)
	if !ok0 || !ok1 || mustString(t, rc0, "ticket_id") != "APP-t1001" || mustString(t, rc1, "ticket_id") != "APP-t9001" {
		t.Fatalf("rel tree sibling order mismatch: %v", rootChildren)
	}
	focusChildren := mustSlice(t, rc0, "children")
	if len(focusChildren) != 2 {
		t.Fatalf("rel tree focus children len = %d, want 2: %v", len(focusChildren), focusChildren)
	}
	fc0, ok2 := focusChildren[0].(map[string]any)
	fc1, ok3 := focusChildren[1].(map[string]any)
	if !ok2 || !ok3 || mustString(t, fc0, "ticket_id") != "APP-c1001" || mustString(t, fc1, "ticket_id") != "APP-c9001" {
		t.Fatalf("rel tree child order mismatch: %v", focusChildren)
	}

	// When / Then: np claim next
	code, stdout, stderr = runCLI(t, memAppBridge{app: app}, "/", map[string]string{"NP_AUTHOR": "worker-1"}, "", "claim", "next")
	if code != 0 || stderr != "" {
		t.Fatalf("claim next: code=%d stderr=%s", code, stderr)
	}
	if got := mustString(t, decodeJSONObject(t, stdout), "ticket_id"); got != "APP-a1001" {
		t.Fatalf("claim next ticket_id = %q, want APP-a1001", got)
	}
}
