package nitpicking

import (
	"strings"
	"testing"
	"time"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestReady_OrderingFilteringAndEmptyQueue(t *testing.T) {
	t.Parallel()

	// Given:
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	app := newMemApp(t, func() time.Time { return now })
	wsPath := initMemWorkspace(t, app, "/", "APP")
	ws := openMemWorkspace(t, app, wsPath)

	r1, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:    "Low urgency ready",
		Priority: domain.PriorityP2,
		Labels:   []domain.Label{{Key: "area", Value: "api"}},
		Author:   "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket r1: %v", err)
	}
	now = now.Add(time.Second)
	r0, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:    "Urgent API fix",
		Priority: domain.PriorityP0,
		Labels:   []domain.Label{{Key: "area", Value: "api"}},
		Author:   "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket r0: %v", err)
	}
	claimed, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:    "Claimed task",
		Priority: domain.PriorityP0,
		Labels:   []domain.Label{{Key: "area", Value: "api"}},
		Claim:    true,
		Author:   "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket claimed: %v", err)
	}

	// When:
	res := runCLI(t, runOpts{
		App:         memAppBridge{app: app},
		CWD:         "/",
		StdoutIsTTY: true,
	}, "ready", "--label", "AREA:*")

	// Then:
	if res.Code != ExitSuccess || res.Stderr != "" {
		t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
	}
	idx0 := strings.Index(res.Stdout, r0.Ticket.ID)
	idx1 := strings.Index(res.Stdout, r1.Ticket.ID)
	if idx0 < 0 || idx1 < 0 || idx0 >= idx1 {
		t.Errorf("expected %s before %s in:\n%s", r0.Ticket.ID, r1.Ticket.ID, res.Stdout)
	}
	if strings.Contains(res.Stdout, claimed.Ticket.ID) || strings.Contains(res.Stdout, claimed.ClaimToken) {
		t.Errorf("claimed ticket or token leaked in ready output:\n%s", res.Stdout)
	}
}

func TestTicketShowHistoryAndProgress(t *testing.T) {
	t.Parallel()

	// Given:
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	app := newMemApp(t, func() time.Time { return now })
	wsPath := initMemWorkspace(t, app, "/", "APP")
	ws := openMemWorkspace(t, app, wsPath)

	parent, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:       "Parent feature",
		Description: "Parent details",
		Priority:    domain.PriorityP1,
		Labels:      []domain.Label{{Key: "z", Value: "1"}, {Key: "a", Value: "2"}},
		Claim:       true,
		Author:      "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket parent: %v", err)
	}
	child, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:  "Child leaf",
		Parent: &parent.Ticket.ID,
		Author: "bob",
	})
	if err != nil {
		t.Fatalf("CreateTicket child: %v", err)
	}
	cmt, err := ws.AddComment(t.Context(), parent.Ticket.ID, "Secret-free body", "alice")
	if err != nil {
		t.Fatalf("AddComment: %v", err)
	}

	t.Run("ticket show omits claim_token and honors --include-comments", func(t *testing.T) {
		t.Parallel()
		// When:
		resDefault := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "ticket", "show", parent.Ticket.ID)
		resWithCmt := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "ticket", "show", parent.Ticket.ID, "--include-comments")

		// Then:
		if resDefault.Code != ExitSuccess || resWithCmt.Code != ExitSuccess {
			t.Fatalf("codes: default=%d (%s) with=%d (%s)", resDefault.Code, resDefault.Stderr, resWithCmt.Code, resWithCmt.Stderr)
		}
		if strings.Contains(resDefault.Stdout, "Secret-free body") {
			t.Errorf("default ticket show should omit comment body")
		}
		if !strings.Contains(resWithCmt.Stdout, "Secret-free body") || !strings.Contains(resWithCmt.Stdout, cmt.ID) {
			t.Errorf("expected comment body and ID in --include-comments output:\n%s", resWithCmt.Stdout)
		}
		if strings.Contains(resWithCmt.Stdout, parent.ClaimToken) {
			t.Errorf("claim_token leaked in ticket show")
		}
		if !strings.Contains(resWithCmt.Stdout, "descendants_open") || !strings.Contains(resWithCmt.Stdout, "claimed") {
			t.Errorf("expected simultaneous reasons_not_ready in:\n%s", resWithCmt.Stdout)
		}
	})

	t.Run("ticket history excludes local claims", func(t *testing.T) {
		t.Parallel()
		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "ticket", "history", parent.Ticket.ID)

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "ticket_create") || !strings.Contains(res.Stdout, "comment_add") {
			t.Errorf("missing history ops:\n%s", res.Stdout)
		}
		if strings.Contains(res.Stdout, parent.ClaimToken) {
			t.Errorf("claim_token leaked in history")
		}
	})

	t.Run("ticket progress reports descendant counts", func(t *testing.T) {
		t.Parallel()
		// When:
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "ticket", "progress", parent.Ticket.ID)

		// Then:
		if res.Code != ExitSuccess || res.Stderr != "" {
			t.Fatalf("code=%d stderr=%q", res.Code, res.Stderr)
		}
		if !strings.Contains(res.Stdout, child.Ticket.ID[:0]) && !strings.Contains(res.Stdout, parent.Ticket.ID) {
			t.Errorf("unexpected progress output:\n%s", res.Stdout)
		}
		if !strings.Contains(res.Stdout, "false") || !strings.Contains(res.Stdout, "1 total") {
			t.Errorf("expected 1 total and false in:\n%s", res.Stdout)
		}
	})
}

func TestQueryRelLabelAndCommentReadCommands(t *testing.T) {
	t.Parallel()

	// Given:
	app := newMemApp(t, nil)
	wsPath := initMemWorkspace(t, app, "/", "APP")
	ws := openMemWorkspace(t, app, wsPath)

	a, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:  "Alpha blocker",
		Labels: []domain.Label{{Key: "area", Value: "core"}},
		Claim:  true,
		Author: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket a: %v", err)
	}
	b, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:  "Beta blocked",
		Labels: []domain.Label{{Key: "area", Value: "core"}},
		Author: "bob",
	})
	if err != nil {
		t.Fatalf("CreateTicket b: %v", err)
	}
	if err := ws.AddRelationship(t.Context(), b.Ticket.ID, domain.RelBlockedBy, a.Ticket.ID, "alice"); err != nil {
		t.Fatalf("AddRelationship: %v", err)
	}
	cmt, err := ws.AddComment(t.Context(), b.Ticket.ID, "Waiting on rotation fix", "bob")
	if err != nil {
		t.Fatalf("AddComment: %v", err)
	}

	t.Run("query list mutual exclusions exit 2", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"query", "list", "--parent", a.Ticket.ID, "--root"},
			{"query", "list", "--claimed", "--unclaimed"},
			{"query", "list", "--ready", "--not-ready"},
		} {
			res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, args...)
			if res.Code != ExitValidation || res.Stdout != "" {
				t.Errorf("%v: code=%d stdout=%q stderr=%q", args, res.Code, res.Stdout, res.Stderr)
			}
		}
	})

	t.Run("query blocked shows direct blocker", func(t *testing.T) {
		t.Parallel()
		res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: true}, "query", "blocked")
		if res.Code != ExitSuccess || !strings.Contains(res.Stdout, b.Ticket.ID) || !strings.Contains(res.Stdout, a.Ticket.ID) {
			t.Fatalf("code=%d out=%q err=%q", res.Code, res.Stdout, res.Stderr)
		}
	})

	t.Run("query search and comment search", func(t *testing.T) {
		t.Parallel()
		qRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "query", "search", "rotation", "--include-comments")
		cRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "comment", "search", "rotation", "--comment-author", "bob")
		pfx, sfx, _ := strings.Cut(cmt.ID, "-")
		sRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "comment", "show", pfx+"-"+strings.ToUpper(sfx))
		if qRes.Code != ExitSuccess || !strings.Contains(qRes.Stdout, b.Ticket.ID) {
			t.Errorf("query search: code=%d out=%q err=%q", qRes.Code, qRes.Stdout, qRes.Stderr)
		}
		if cRes.Code != ExitSuccess || !strings.Contains(cRes.Stdout, cmt.ID) {
			t.Errorf("comment search: code=%d out=%q err=%q", cRes.Code, cRes.Stdout, cRes.Stderr)
		}
		if sRes.Code != ExitSuccess || !strings.Contains(sRes.Stdout, "Waiting on rotation fix") {
			t.Errorf("comment show: code=%d out=%q err=%q", sRes.Code, sRes.Stdout, sRes.Stderr)
		}
	})

	t.Run("rel summary graph tree and label list and claim list", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"rel", "summary"},
			{"rel", "graph"},
			{"rel", "tree", "--ticket", a.Ticket.ID},
			{"label", "list"},
			{"claim", "list"},
			{"query", "tally"},
			{"query", "closable"},
		} {
			res := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: true}, args...)
			if res.Code != ExitSuccess || res.Stderr != "" {
				t.Errorf("%v: code=%d stderr=%q", args, res.Code, res.Stderr)
			}
			if strings.Contains(res.Stdout, a.ClaimToken) {
				t.Errorf("%v leaked claim_token", args)
			}
		}
	})
}

func TestTicketHistory_GFMTTYvsPipedAndOnelineCRLF(t *testing.T) {
	t.Parallel()

	// Given:
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	app := newMemApp(t, func() time.Time { return now })
	wsPath := initMemWorkspace(t, app, "/", "APP")
	ws := openMemWorkspace(t, app, wsPath)

	created, err := ws.CreateTicket(t.Context(), domain.CreateTicketInput{
		Title:              "History GFM",
		Description:        "### Why\n\nInitial **bold** paragraph.\n\n- First bullet",
		AcceptanceCriteria: "- [ ] Pending check",
		Author:             "alice",
	})
	if err != nil {
		t.Fatalf("CreateTicket: %v", err)
	}
	now = now.Add(time.Minute)
	if _, err := ws.UpdateTicket(t.Context(), created.Ticket.ID, domain.UpdateTicketPatch{
		Description:        domain.SetField("Single-line `code_span` update"),
		AcceptanceCriteria: domain.ClearField[string](),
	}, "bob"); err != nil {
		t.Fatalf("UpdateTicket: %v", err)
	}
	now = now.Add(time.Minute)
	if _, err := ws.TransitionState(t.Context(), created.Ticket.ID, domain.StateClosed, "carol", domain.TransitionOptions{
		ClosingReason: "Done:\r\nVerified **fix**.\r\n\r\n- Checked",
	}); err != nil {
		t.Fatalf("TransitionState close: %v", err)
	}

	t.Run("TTY renders wrapped GFM and cleared prose without trailing spaces", func(t *testing.T) {
		t.Parallel()
		// When:
		ttyRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: true, TermWidth: 80}, "ticket", "history", created.Ticket.ID)

		// Then:
		if ttyRes.Code != ExitSuccess || ttyRes.Stderr != "" {
			t.Fatalf("tty: code=%d stderr=%q", ttyRes.Code, ttyRes.Stderr)
		}
		for _, want := range []string{
			"\x1b[1mbold\x1b[0m",
			"\x1b[38;5;80mcode_span\x1b[0m",
			"\x1b[1mfix\x1b[0m",
			"acceptance_criteria: <cleared>",
			"• First bullet",
			"• Checked",
			"\x1b[2m│\x1b[0m\n",
		} {
			if !strings.Contains(ttyRes.Stdout, want) {
				t.Errorf("tty history missing %q in:\n%q", want, ttyRes.Stdout)
			}
		}
		if strings.Contains(ttyRes.Stdout, "\x1b[2m│\x1b[0m \n") || strings.Contains(ttyRes.Stdout, "\x1b[2m│\x1b[0m   \n") {
			t.Errorf("tty history emitted trailing whitespace on blank rail line:\n%q", ttyRes.Stdout)
		}
	})

	t.Run("piped emits verbatim UTF-8 without ANSI escapes", func(t *testing.T) {
		t.Parallel()
		// When:
		pipedRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: false}, "ticket", "history", created.Ticket.ID)

		// Then:
		if pipedRes.Code != ExitSuccess || pipedRes.Stderr != "" {
			t.Fatalf("piped: code=%d stderr=%q", pipedRes.Code, pipedRes.Stderr)
		}
		if strings.Contains(pipedRes.Stdout, "\x1b[") {
			t.Errorf("piped history emitted ANSI escapes:\n%q", pipedRes.Stdout)
		}
		for _, want := range []string{
			"│   ### Why\n",
			"│   - First bullet\n",
			"│   Single-line `code_span` update\n",
			"│ Done:\n",
			"│ Verified **fix**.\n",
		} {
			if !strings.Contains(pipedRes.Stdout, want) {
				t.Errorf("piped history missing verbatim %q in:\n%s", want, pipedRes.Stdout)
			}
		}
	})

	t.Run("oneline normalizes CRLF and shows cleared prose", func(t *testing.T) {
		t.Parallel()
		// When:
		onelineRes := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/", StdoutIsTTY: true, Env: map[string]string{"NO_COLOR": "1"}}, "ticket", "history", created.Ticket.ID, "--oneline")

		// Then:
		if onelineRes.Code != ExitSuccess || onelineRes.Stderr != "" {
			t.Fatalf("oneline: code=%d stderr=%q", onelineRes.Code, onelineRes.Stderr)
		}
		if strings.Contains(onelineRes.Stdout, "\r") {
			t.Errorf("oneline history emitted raw carriage return:\n%q", onelineRes.Stdout)
		}
		if !strings.Contains(onelineRes.Stdout, "acceptance_criteria=<cleared>") || !strings.Contains(onelineRes.Stdout, "Done: Verified **fix**.") {
			t.Errorf("oneline history missing expected summaries:\n%s", onelineRes.Stdout)
		}
	})
}

func TestDefaultTicketOrder_IgnoresCreatedAtAcrossCommands(t *testing.T) {
	t.Parallel()

	// Given: a workspace restored with controlled IDs whose created_at opposes canonical ticket_id order (NTPK-IO-009)
	now := time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)
	app := newMemApp(t, func() time.Time { return now })
	wsPath := initMemWorkspace(t, app, "/", "APP")
	ws := openMemWorkspace(t, app, wsPath)

	mkCreate := func(opID string, ms int64, id, title string, prio domain.Priority, state domain.State, parent *string) domain.Operation {
		return domain.Operation{
			OpID:      opID,
			ReplicaID: "rep-seed",
			HLC:       domain.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTime:  time.UnixMilli(ms).UTC(),
			Author:    "alice",
			TicketID:  id,
			OpType:    domain.OpTicketCreate,
			Payload: domain.TicketCreatePayload{
				Title:    title,
				Priority: prio,
				State:    state,
				Parent:   parent,
			},
		}
	}
	mkBlock := func(opID, parentOp string, ms int64, id, targetID string) domain.Operation {
		return domain.Operation{
			OpID:         opID,
			CausalParent: &parentOp,
			ReplicaID:    "rep-seed",
			HLC:          domain.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTime:     time.UnixMilli(ms).UTC(),
			Author:       "alice",
			TicketID:     id,
			OpType:       domain.OpRelAdd,
			Payload:      domain.RelAddPayload{RelType: domain.RelBlockedBy, TargetID: targetID},
		}
	}

	baseMS := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC).UnixMilli()
	step := int64(60_000)
	treeRoot := "APP-r0001"
	treeFocus := "APP-t1001"
	closeP9 := "APP-p9001"
	closeP1 := "APP-p1001"

	bundle := domain.Bundle{
		Version: 1,
		Prefix:  "APP",
		Operations: []domain.Operation{
			// Ready leaves (P1): higher ID created earlier, lower ID created later
			mkCreate("op-01", baseMS+1*step, "APP-a9001", "Older ready P1", domain.PriorityP1, domain.StateOpen, nil),
			mkCreate("op-02", baseMS+2*step, "APP-a1001", "Newer ready P1", domain.PriorityP1, domain.StateOpen, nil),
			// Blocked leaves (P1): higher ID created earlier, lower ID created later
			mkCreate("op-03", baseMS+3*step, "APP-b0001", "Deferred blocker", domain.PriorityP3, domain.StateDeferred, nil),
			mkCreate("op-04", baseMS+4*step, "APP-k9001", "Older blocked P1", domain.PriorityP1, domain.StateOpen, nil),
			mkCreate("op-05", baseMS+5*step, "APP-k1001", "Newer blocked P1", domain.PriorityP1, domain.StateOpen, nil),
			mkBlock("op-06", "op-04", baseMS+6*step, "APP-k9001", "APP-b0001"),
			mkBlock("op-07", "op-05", baseMS+7*step, "APP-k1001", "APP-b0001"),
			// Closable parents (P1): higher ID created earlier, lower ID created later
			mkCreate("op-08", baseMS+8*step, closeP9, "Older closable P1", domain.PriorityP1, domain.StateOpen, nil),
			mkCreate("op-09", baseMS+9*step, "APP-d9001", "Closed child 9", domain.PriorityP2, domain.StateOpen, &closeP9),
			mkCreate("op-10", baseMS+10*step, closeP1, "Newer closable P1", domain.PriorityP1, domain.StateOpen, nil),
			mkCreate("op-11", baseMS+11*step, "APP-d1001", "Closed child 1", domain.PriorityP2, domain.StateOpen, &closeP1),
			// Claimed tickets (P1): higher ID created earlier, lower ID created later
			mkCreate("op-12", baseMS+12*step, "APP-m9001", "Older claimed P1", domain.PriorityP1, domain.StateOpen, nil),
			mkCreate("op-13", baseMS+13*step, "APP-m1001", "Newer claimed P1", domain.PriorityP1, domain.StateOpen, nil),
			// Tree hierarchy: siblings and children (P1) with higher ID created earlier
			mkCreate("op-14", baseMS+14*step, treeRoot, "Tree root", domain.PriorityP2, domain.StateOpen, nil),
			mkCreate("op-15", baseMS+15*step, "APP-t9001", "Older sibling P1", domain.PriorityP1, domain.StateOpen, &treeRoot),
			mkCreate("op-16", baseMS+16*step, treeFocus, "Newer sibling focus P1", domain.PriorityP1, domain.StateOpen, &treeRoot),
			mkCreate("op-17", baseMS+17*step, "APP-c9001", "Older child P1", domain.PriorityP1, domain.StateOpen, &treeFocus),
			mkCreate("op-18", baseMS+18*step, "APP-c1001", "Newer child P1", domain.PriorityP1, domain.StateOpen, &treeFocus),
		},
	}
	if err := ws.RestoreBundle(t.Context(), bundle); err != nil {
		t.Fatalf("RestoreBundle: %v", err)
	}
	for _, closedID := range []string{"APP-d9001", "APP-d1001"} {
		if _, err := ws.TransitionState(t.Context(), closedID, domain.StateClosed, "alice", domain.TransitionOptions{ClosingReason: "done"}); err != nil {
			t.Fatalf("TransitionState(%s): %v", closedID, err)
		}
	}
	for _, cid := range []string{"APP-m9001", "APP-m1001"} {
		if _, err := ws.ClaimByID(t.Context(), cid, "agent-1", nil); err != nil {
			t.Fatalf("ClaimByID(%s): %v", cid, err)
		}
	}

	assertOrdered := func(t *testing.T, label, out string, want ...string) {
		t.Helper()
		pos := -1
		for _, token := range want {
			idx := strings.Index(out, token)
			if idx < 0 {
				t.Fatalf("%s: missing %q in:\n%s", label, token, out)
			}
			if idx <= pos {
				t.Fatalf("%s: expected %q after prior token in:\n%s", label, token, out)
			}
			pos = idx
		}
	}

	// When / Then: query list
	ql := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "query", "list", "--priority", "P1")
	if ql.Code != ExitSuccess || ql.Stderr != "" {
		t.Fatalf("query list: code=%d stderr=%q", ql.Code, ql.Stderr)
	}
	assertOrdered(t, "query list", ql.Stdout, "APP-a1001", "APP-a9001", "APP-c1001", "APP-c9001", "APP-k1001", "APP-k9001", "APP-m1001", "APP-m9001", "APP-p1001", "APP-p9001", "APP-t1001", "APP-t9001")

	// When / Then: ready
	rd := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "ready")
	if rd.Code != ExitSuccess || rd.Stderr != "" {
		t.Fatalf("ready: code=%d stderr=%q", rd.Code, rd.Stderr)
	}
	assertOrdered(t, "ready", rd.Stdout, "APP-a1001", "APP-a9001", "APP-c1001", "APP-c9001", "APP-t9001")

	// When / Then: query blocked
	qb := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "query", "blocked")
	if qb.Code != ExitSuccess || qb.Stderr != "" {
		t.Fatalf("query blocked: code=%d stderr=%q", qb.Code, qb.Stderr)
	}
	assertOrdered(t, "query blocked", qb.Stdout, "APP-k1001", "APP-k9001")

	// When / Then: query closable
	qc := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "query", "closable")
	if qc.Code != ExitSuccess || qc.Stderr != "" {
		t.Fatalf("query closable: code=%d stderr=%q", qc.Code, qc.Stderr)
	}
	assertOrdered(t, "query closable", qc.Stdout, "APP-p1001", "APP-p9001")

	// When / Then: claim list
	cl := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "claim", "list")
	if cl.Code != ExitSuccess || cl.Stderr != "" {
		t.Fatalf("claim list: code=%d stderr=%q", cl.Code, cl.Stderr)
	}
	assertOrdered(t, "claim list", cl.Stdout, "APP-m1001", "APP-m9001")

	// When / Then: rel tree (children and siblings)
	rt := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "rel", "tree", "--ticket", treeFocus, "--expand", "all")
	if rt.Code != ExitSuccess || rt.Stderr != "" {
		t.Fatalf("rel tree: code=%d stderr=%q", rt.Code, rt.Stderr)
	}
	assertOrdered(t, "rel tree", rt.Stdout, "APP-r0001", "APP-t1001", "APP-c1001", "APP-c9001", "APP-t9001")

	// When / Then: claim next (must pick APP-a1001 over older APP-a9001)
	cn := runCLI(t, runOpts{App: memAppBridge{app: app}, CWD: "/"}, "claim", "next", "--author", "worker-1")
	if cn.Code != ExitSuccess || cn.Stderr != "" {
		t.Fatalf("claim next: code=%d stderr=%q", cn.Code, cn.Stderr)
	}
	if !strings.Contains(cn.Stdout, "APP-a1001") {
		t.Fatalf("claim next: expected APP-a1001, got:\n%s", cn.Stdout)
	}
}
