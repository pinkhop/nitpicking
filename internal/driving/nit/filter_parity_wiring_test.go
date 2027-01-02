package nit_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
)

func TestNit_FilterParity_ExcludedFlagsRejected(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
	}{
		// ready excludes --descendants, --state, --claimed/--unclaimed, --ready/--not-ready, --root, and comment-search flags
		{name: "ready rejects --descendants", args: []string{"ready", "--descendants", "none"}},
		{name: "ready rejects --state", args: []string{"ready", "--state", "open"}},
		{name: "ready rejects --claimed", args: []string{"ready", "--claimed"}},
		{name: "ready rejects --unclaimed", args: []string{"ready", "--unclaimed"}},
		{name: "ready rejects --ready", args: []string{"ready", "--ready"}},
		{name: "ready rejects --not-ready", args: []string{"ready", "--not-ready"}},
		{name: "ready rejects --root", args: []string{"ready", "--root"}},
		{name: "ready rejects --ticket", args: []string{"ready", "--ticket", "APP-aaaaaa"}},
		{name: "ready rejects --comment-author", args: []string{"ready", "--comment-author", "alice"}},
		{name: "ready rejects --tree", args: []string{"ready", "--tree", "APP-aaaaaa"}},
		{name: "ready rejects --related-to", args: []string{"ready", "--related-to", "APP-aaaaaa"}},

		// query list excludes comment-search flags
		{name: "query list rejects --ticket", args: []string{"query", "list", "--ticket", "APP-aaaaaa"}},
		{name: "query list rejects --comment-author", args: []string{"query", "list", "--comment-author", "alice"}},
		{name: "query list rejects --tree", args: []string{"query", "list", "--tree", "APP-aaaaaa"}},
		{name: "query list rejects --related-to", args: []string{"query", "list", "--related-to", "APP-aaaaaa"}},

		// query blocked excludes --state, --ready/--not-ready, --root, and comment-search flags
		{name: "query blocked rejects --state", args: []string{"query", "blocked", "--state", "open"}},
		{name: "query blocked rejects --ready", args: []string{"query", "blocked", "--ready"}},
		{name: "query blocked rejects --not-ready", args: []string{"query", "blocked", "--not-ready"}},
		{name: "query blocked rejects --root", args: []string{"query", "blocked", "--root"}},
		{name: "query blocked rejects --ticket", args: []string{"query", "blocked", "--ticket", "APP-aaaaaa"}},

		// query closable excludes --descendants, --state, --ready/--not-ready, --root, and comment-search flags
		{name: "query closable rejects --descendants", args: []string{"query", "closable", "--descendants", "some"}},
		{name: "query closable rejects --state", args: []string{"query", "closable", "--state", "open"}},
		{name: "query closable rejects --ready", args: []string{"query", "closable", "--ready"}},
		{name: "query closable rejects --not-ready", args: []string{"query", "closable", "--not-ready"}},
		{name: "query closable rejects --root", args: []string{"query", "closable", "--root"}},
		{name: "query closable rejects --tree", args: []string{"query", "closable", "--tree", "APP-aaaaaa"}},

		// query search excludes --root, --order-by, and comment-search flags
		{name: "query search rejects --root", args: []string{"query", "search", "q", "--root"}},
		{name: "query search rejects --order-by", args: []string{"query", "search", "q", "--order-by", "priority:asc"}},
		{name: "query search rejects --ticket", args: []string{"query", "search", "q", "--ticket", "APP-aaaaaa"}},
		{name: "query search rejects --comment-author", args: []string{"query", "search", "q", "--comment-author", "alice"}},
		{name: "query search rejects --tree", args: []string{"query", "search", "q", "--tree", "APP-aaaaaa"}},
		{name: "query search rejects --related-to", args: []string{"query", "search", "q", "--related-to", "APP-aaaaaa"}},

		// comment search excludes --root and --order-by
		{name: "comment search rejects --root", args: []string{"comment", "search", "q", "--root"}},
		{name: "comment search rejects --order-by", args: []string{"comment", "search", "q", "--order-by", "priority:asc"}},

		// claim list excludes --claimed/--unclaimed, --root, and comment-search flags
		{name: "claim list rejects --claimed", args: []string{"claim", "list", "--claimed"}},
		{name: "claim list rejects --unclaimed", args: []string{"claim", "list", "--unclaimed"}},
		{name: "claim list rejects --root", args: []string{"claim", "list", "--root"}},
		{name: "claim list rejects --ticket", args: []string{"claim", "list", "--ticket", "APP-aaaaaa"}},

		// claim acquire excludes --claimed/--unclaimed, --root, --order-by, and comment-search flags
		{name: "claim acquire rejects --claimed", args: []string{"claim", "acquire", "APP-aaaaaa", "--claimed"}},
		{name: "claim acquire rejects --unclaimed", args: []string{"claim", "acquire", "APP-aaaaaa", "--unclaimed"}},
		{name: "claim acquire rejects --root", args: []string{"claim", "acquire", "APP-aaaaaa", "--root"}},
		{name: "claim acquire rejects --order-by", args: []string{"claim", "acquire", "APP-aaaaaa", "--order-by", "priority:asc"}},
		{name: "claim acquire rejects --ticket", args: []string{"claim", "acquire", "APP-aaaaaa", "--ticket", "APP-aaaaaa"}},

		// claim next excludes --descendants, --state, --claimed/--unclaimed, --ready/--not-ready, --root, --order-by, and comment-search flags
		{name: "claim next rejects --descendants", args: []string{"claim", "next", "--descendants", "none"}},
		{name: "claim next rejects --state", args: []string{"claim", "next", "--state", "open"}},
		{name: "claim next rejects --claimed", args: []string{"claim", "next", "--claimed"}},
		{name: "claim next rejects --unclaimed", args: []string{"claim", "next", "--unclaimed"}},
		{name: "claim next rejects --ready", args: []string{"claim", "next", "--ready"}},
		{name: "claim next rejects --not-ready", args: []string{"claim", "next", "--not-ready"}},
		{name: "claim next rejects --root", args: []string{"claim", "next", "--root"}},
		{name: "claim next rejects --order-by", args: []string{"claim", "next", "--order-by", "priority:asc"}},
		{name: "claim next rejects --ticket", args: []string{"claim", "next", "--ticket", "APP-aaaaaa"}},

		// duplicate single-occurrence --ancestors / --descendants rejected at parse time
		{name: "ready rejects repeated --ancestors", args: []string{"ready", "--ancestors", "none", "--ancestors", "some"}},
		{name: "query blocked rejects repeated --descendants", args: []string{"query", "blocked", "--descendants", "none", "--descendants", "some"}},
		{name: "query closable rejects repeated --ancestors", args: []string{"query", "closable", "--ancestors", "none", "--ancestors", "some"}},
		{name: "query search rejects repeated --descendants", args: []string{"query", "search", "q", "--descendants", "none", "--descendants", "some"}},
		{name: "comment search rejects repeated --ancestors", args: []string{"comment", "search", "q", "--ancestors", "none", "--ancestors", "some"}},
		{name: "claim list rejects repeated --ancestors", args: []string{"claim", "list", "--ancestors", "none", "--ancestors", "some"}},
		{name: "claim list rejects repeated --descendants", args: []string{"claim", "list", "--descendants", "none", "--descendants", "some"}},
		{name: "claim acquire rejects repeated --ancestors", args: []string{"claim", "acquire", "APP-aaaaaa", "--ancestors", "none", "--ancestors", "some"}},
		{name: "claim acquire rejects repeated --descendants", args: []string{"claim", "acquire", "APP-aaaaaa", "--descendants", "none", "--descendants", "some"}},
		{name: "claim next rejects repeated --ancestors", args: []string{"claim", "next", "--ancestors", "none", "--ancestors", "some"}},

		// state undefer excludes --state, --claimed, --ready/--not-ready, --root; rejects repeated --ancestors/--descendants
		{name: "state undefer rejects --state", args: []string{"state", "undefer", "--state", "deferred"}},
		{name: "state undefer rejects --claimed", args: []string{"state", "undefer", "--claimed"}},
		{name: "state undefer rejects --ready", args: []string{"state", "undefer", "--ready"}},
		{name: "state undefer rejects --not-ready", args: []string{"state", "undefer", "--not-ready"}},
		{name: "state undefer rejects --root", args: []string{"state", "undefer", "--root"}},
		{name: "state undefer rejects repeated --ancestors", args: []string{"state", "undefer", "--ancestors", "none", "--ancestors", "some"}},
		{name: "state undefer rejects repeated --descendants", args: []string{"state", "undefer", "--descendants", "none", "--descendants", "some"}},

		// state close-completed remains unavailable in nit
		{name: "state close-completed unavailable in nit", args: []string{"state", "close-completed", "--unclaimed"}},

		// label list (beyond --ancestors/--descendants) rejects excluded parity filter flags
		{name: "label list rejects --label", args: []string{"label", "list", "--label", "env:prod"}},
		{name: "label list rejects --parent", args: []string{"label", "list", "--parent", "APP-aaaaaa"}},
		{name: "label list rejects --state", args: []string{"label", "list", "--state", "open"}},
		{name: "label list rejects --priority", args: []string{"label", "list", "--priority", "P1"}},
		{name: "label list rejects --claimed", args: []string{"label", "list", "--claimed"}},
		{name: "label list rejects --unclaimed", args: []string{"label", "list", "--unclaimed"}},
		{name: "label list rejects --ready", args: []string{"label", "list", "--ready"}},
		{name: "label list rejects --not-ready", args: []string{"label", "list", "--not-ready"}},
		{name: "label list rejects --created-by", args: []string{"label", "list", "--created-by", "alice"}},

		// query tally rejects all parity filter flags
		{name: "query tally rejects --label", args: []string{"query", "tally", "--label", "env:prod"}},
		{name: "query tally rejects --parent", args: []string{"query", "tally", "--parent", "APP-aaaaaa"}},
		{name: "query tally rejects --ancestors", args: []string{"query", "tally", "--ancestors", "none"}},
		{name: "query tally rejects --descendants", args: []string{"query", "tally", "--descendants", "none"}},
		{name: "query tally rejects --state", args: []string{"query", "tally", "--state", "open"}},
		{name: "query tally rejects --priority", args: []string{"query", "tally", "--priority", "P1"}},
		{name: "query tally rejects --claimed", args: []string{"query", "tally", "--claimed"}},
		{name: "query tally rejects --unclaimed", args: []string{"query", "tally", "--unclaimed"}},
		{name: "query tally rejects --ready", args: []string{"query", "tally", "--ready"}},
		{name: "query tally rejects --not-ready", args: []string{"query", "tally", "--not-ready"}},
		{name: "query tally rejects --created-by", args: []string{"query", "tally", "--created-by", "alice"}},
		{name: "query tally rejects --root", args: []string{"query", "tally", "--root"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubTicketService{}

			// When
			code, out, errOut := runNitStub(t, stub, "", false, nil, tc.args...)

			// Then
			if code != 2 || out != "" || errOut == "" || stub.calledMethod != "" {
				t.Fatalf("expected validation_error exit 2 without calling service; got code=%d out=%q err=%q called=%q",
					code, out, errOut, stub.calledMethod)
			}
			env := unmarshalJSONObject(t, errOut)
			if env["category"] != core.CategoryValidationError.String() {
				t.Fatalf("expected category %q, got %v", core.CategoryValidationError.String(), env["category"])
			}
		})
	}
}

func TestNit_FilterParity_EmptyStringFlagsPreserveSet(t *testing.T) {
	t.Parallel()

	t.Run("ready forwards empty parent and created-by with set bits", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketViews: []*core.TicketView{}}

		// When
		code, _, errOut := runNitStub(t, stub, "", false, nil, "ready", "--parent", "", "--created-by", "")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "Ready" {
			t.Fatalf("unexpected: code=%d err=%q method=%q", code, errOut, stub.calledMethod)
		}
		if !stub.readyReq.ParentSet || stub.readyReq.Parent != "" {
			t.Fatalf("expected ParentSet=true Parent=\"\", got %+v", stub.readyReq)
		}
		if !stub.readyReq.CreatedBySet || stub.readyReq.CreatedBy != "" {
			t.Fatalf("expected CreatedBySet=true CreatedBy=\"\", got %+v", stub.readyReq)
		}
	})

	t.Run("claim list forwards empty parent and created-by with set bits", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{ticketViews: []*core.TicketView{}}

		// When
		code, _, errOut := runNitStub(t, stub, "", false, nil, "claim", "list", "--parent", "", "--created-by", "")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimList" {
			t.Fatalf("unexpected: code=%d err=%q method=%q", code, errOut, stub.calledMethod)
		}
		if !stub.claimListReq.ParentSet || stub.claimListReq.Parent != "" || !stub.claimListReq.CreatedBySet || stub.claimListReq.CreatedBy != "" {
			t.Fatalf("expected empty set bits preserved, got %+v", stub.claimListReq)
		}
	})

	t.Run("claim acquire forwards empty parent and created-by with set bits", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{claimReceipt: core.ClaimReceipt{TicketID: "APP-aaaaaa", ClaimToken: "npt_sec", ClaimAuthor: "agent-1"}}

		// When
		code, _, errOut := runNitStub(t, stub, "", false, nil, "claim", "acquire", "APP-aaaaaa", "--author", "agent-1", "--parent", "", "--created-by", "")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimAcquire" {
			t.Fatalf("unexpected: code=%d err=%q method=%q", code, errOut, stub.calledMethod)
		}
		if !stub.claimAcquireReq.ParentSet || stub.claimAcquireReq.Parent != "" || !stub.claimAcquireReq.CreatedBySet || stub.claimAcquireReq.CreatedBy != "" {
			t.Fatalf("expected empty set bits preserved, got %+v", stub.claimAcquireReq)
		}
	})

	t.Run("claim next forwards empty parent and created-by with set bits", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{claimReceipt: core.ClaimReceipt{TicketID: "APP-aaaaaa", ClaimToken: "npt_sec", ClaimAuthor: "agent-1"}}

		// When
		code, _, errOut := runNitStub(t, stub, "", false, nil, "claim", "next", "--author", "agent-1", "--parent", "", "--created-by", "")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "ClaimNext" {
			t.Fatalf("unexpected: code=%d err=%q method=%q", code, errOut, stub.calledMethod)
		}
		if !stub.claimNextReq.ParentSet || stub.claimNextReq.Parent != "" || !stub.claimNextReq.CreatedBySet || stub.claimNextReq.CreatedBy != "" {
			t.Fatalf("expected empty set bits preserved, got %+v", stub.claimNextReq)
		}
	})

	t.Run("state undefer forwards empty filter flags and positional arg with set bits", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubTicketService{}

		// When
		code, _, errOut := runNitStub(t, stub, "", false, nil,
			"state", "undefer", "", "--parent", "", "--created-by", "", "--ancestors", "", "--descendants", "", "--priority", "P1", "--unclaimed")

		// Then
		if code != 0 || errOut != "" || stub.calledMethod != "StateUndefer" {
			t.Fatalf("unexpected: code=%d err=%q method=%q", code, errOut, stub.calledMethod)
		}
		if !stub.stateUndeferReq.TicketIDSet || stub.stateUndeferReq.TicketID != "" {
			t.Fatalf("expected TicketIDSet=true TicketID=\"\", got %+v", stub.stateUndeferReq)
		}
		if !stub.stateUndeferReq.ParentSet || stub.stateUndeferReq.Parent != "" {
			t.Fatalf("expected ParentSet=true Parent=\"\", got %+v", stub.stateUndeferReq)
		}
		if !stub.stateUndeferReq.CreatedBySet || stub.stateUndeferReq.CreatedBy != "" {
			t.Fatalf("expected CreatedBySet=true CreatedBy=\"\", got %+v", stub.stateUndeferReq)
		}
		if len(stub.stateUndeferReq.Ancestors) != 1 || stub.stateUndeferReq.Ancestors[0] != "" {
			t.Fatalf("expected Ancestors=[\"\"], got %+v", stub.stateUndeferReq.Ancestors)
		}
		if len(stub.stateUndeferReq.Descendants) != 1 || stub.stateUndeferReq.Descendants[0] != "" {
			t.Fatalf("expected Descendants=[\"\"], got %+v", stub.stateUndeferReq.Descendants)
		}
		if !stub.stateUndeferReq.Unclaimed {
			t.Fatalf("expected Unclaimed=true, got %+v", stub.stateUndeferReq)
		}
	})
}

func TestNit_FilterParity_HelpSurfaces(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		args        []string
		wantFlags   []string
		forbidFlags []string
		singleOccur []string
	}{
		{
			name:        "ready",
			args:        []string{"ready", "--help"},
			wantFlags:   []string{"--label", "--parent", "--ancestors", "--priority", "--created-by", "--order-by"},
			forbidFlags: []string{"--descendants", "--state", "--claimed", "--unclaimed", "--ready", "--not-ready", "--root"},
			singleOccur: []string{"--ancestors"},
		},
		{
			name:        "query list",
			args:        []string{"query", "list", "--help"},
			wantFlags:   []string{"--state", "--label", "--priority", "--parent", "--ancestors", "--descendants", "--claimed", "--unclaimed", "--ready", "--not-ready", "--created-by", "--order-by"},
			forbidFlags: []string{"--root", "--ticket", "--comment-author", "--tree", "--related-to"},
			singleOccur: []string{"--ancestors", "--descendants"},
		},
		{
			name:        "query blocked",
			args:        []string{"query", "blocked", "--help"},
			wantFlags:   []string{"--label", "--parent", "--ancestors", "--descendants", "--priority", "--claimed", "--unclaimed", "--created-by", "--order-by"},
			forbidFlags: []string{"--state", "--ready", "--not-ready", "--root"},
			singleOccur: []string{"--ancestors", "--descendants"},
		},
		{
			name:        "query closable",
			args:        []string{"query", "closable", "--help"},
			wantFlags:   []string{"--label", "--parent", "--ancestors", "--priority", "--claimed", "--unclaimed", "--created-by", "--order-by"},
			forbidFlags: []string{"--descendants", "--state", "--ready", "--not-ready", "--root"},
			singleOccur: []string{"--ancestors"},
		},
		{
			name:        "query search",
			args:        []string{"query", "search", "--help"},
			wantFlags:   []string{"--[no-]include-comments", "--state", "--label", "--priority", "--parent", "--ancestors", "--descendants", "--claimed", "--unclaimed", "--ready", "--not-ready", "--created-by"},
			forbidFlags: []string{"--root", "--order-by", "--ticket", "--comment-author", "--tree", "--related-to"},
			singleOccur: []string{"--ancestors", "--descendants"},
		},
		{
			name:        "comment search",
			args:        []string{"comment", "search", "--help"},
			wantFlags:   []string{"--ticket", "--comment-author", "--label", "--parent", "--ancestors", "--descendants", "--state", "--priority", "--claimed", "--unclaimed", "--ready", "--not-ready", "--created-by", "--tree", "--related-to"},
			forbidFlags: []string{"--root", "--order-by"},
			singleOccur: []string{"--ancestors", "--descendants"},
		},
		{
			name:        "claim list",
			args:        []string{"claim", "list", "--help"},
			wantFlags:   []string{"--state", "--label", "--priority", "--parent", "--ancestors", "--descendants", "--ready", "--not-ready", "--created-by", "--order-by"},
			forbidFlags: []string{"--claimed", "--unclaimed", "--root", "--ticket"},
			singleOccur: []string{"--ancestors", "--descendants"},
		},
		{
			name:        "claim acquire",
			args:        []string{"claim", "acquire", "--help"},
			wantFlags:   []string{"--label", "--parent", "--ancestors", "--descendants", "--state", "--priority", "--ready", "--not-ready", "--created-by"},
			forbidFlags: []string{"--claimed", "--unclaimed", "--root", "--order-by", "--ticket"},
			singleOccur: []string{"--ancestors", "--descendants"},
		},
		{
			name:        "claim next",
			args:        []string{"claim", "next", "--help"},
			wantFlags:   []string{"--label", "--parent", "--ancestors", "--priority", "--created-by"},
			forbidFlags: []string{"--descendants", "--state", "--claimed", "--unclaimed", "--ready", "--not-ready", "--root", "--order-by", "--ticket"},
			singleOccur: []string{"--ancestors"},
		},
		{
			name:        "state undefer",
			args:        []string{"state", "undefer", "--help"},
			wantFlags:   []string{"--label", "--parent", "--ancestors", "--descendants", "--priority", "--unclaimed", "--created-by", "--claim-token", "--[no-]retain-claim", "--[no-]cascade", "--on-claimed"},
			forbidFlags: []string{"--state", "--claimed", "--ready", "--not-ready", "--root"},
			singleOccur: []string{"--ancestors", "--descendants"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubTicketService{}

			// When
			code, out, errOut := runNitStub(t, stub, "", false, nil, tc.args...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("expected help exit 0, got code=%d err=%q", code, errOut)
			}
			for _, f := range tc.wantFlags {
				if !strings.Contains(out, f) {
					t.Errorf("expected %s in help output:\n%s", f, out)
				}
			}
			for _, f := range tc.forbidFlags {
				if strings.Contains(out, f) {
					t.Errorf("forbidden flag %s appeared in help output:\n%s", f, out)
				}
			}
			for _, f := range tc.singleOccur {
				if strings.Contains(out, "[ "+f) {
					t.Errorf("single-occurrence flag %s rendered as repeatable in help output:\n%s", f, out)
				}
			}
		})
	}
}

func extractOrderByHelpEntry(helpOut string) string {
	var b strings.Builder
	collecting := false
	for line := range strings.Lines(helpOut) {
		trimmed := strings.TrimSpace(line)
		if !collecting {
			if strings.HasPrefix(trimmed, "--order-by ") {
				collecting = true
				b.WriteString(trimmed)
			}
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "-") || strings.HasSuffix(trimmed, ":") {
			break
		}
		b.WriteByte(' ')
		b.WriteString(trimmed)
	}
	return b.String()
}

func extractOrderByListedFields(t *testing.T, entry string) []string {
	t.Helper()
	_, after, ok := strings.Cut(entry, "fields:")
	if !ok {
		t.Fatalf("expected 'fields:' list in --order-by help entry:\n%s", entry)
	}
	listPart, _, _ := strings.Cut(after, ")")
	var fields []string
	for item := range strings.SplitSeq(listPart, ",") {
		fields = append(fields, strings.TrimSpace(item))
	}
	return fields
}

func TestNit_OrderBy_HelpDocumentsFieldsAndSyntax(t *testing.T) {
	t.Parallel()

	wantFields := []string{
		"author",
		"child_count",
		"claim_author",
		"claimed",
		"claimed_at",
		"created_at",
		"priority",
		"ready",
		"state",
		"ticket_id",
		"title",
	}

	cases := []struct {
		name string
		args []string
	}{
		{name: "ready", args: []string{"ready", "--help"}},
		{name: "query list", args: []string{"query", "list", "--help"}},
		{name: "query blocked", args: []string{"query", "blocked", "--help"}},
		{name: "query closable", args: []string{"query", "closable", "--help"}},
		{name: "claim list", args: []string{"claim", "list", "--help"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubTicketService{}

			// When
			code, out, errOut := runNitStub(t, stub, "", false, nil, tc.args...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("expected help exit 0 with empty stderr, got code=%d stderr=%q", code, errOut)
			}
			if strings.Contains(strings.ToLower(out), "nitpicking") {
				t.Fatalf("nit %s --help must satisfy NP-NIT-011 output isolation:\n%s", tc.name, out)
			}
			entry := extractOrderByHelpEntry(out)
			if entry == "" {
				t.Fatalf("expected --order-by option in help output:\n%s", out)
			}
			for _, want := range []string{
				"<field>[:asc|desc]",
				"default direction: asc",
			} {
				if !strings.Contains(entry, want) {
					t.Errorf("nit %s --help --order-by entry missing %q:\n%s", tc.name, want, entry)
				}
			}
			gotFields := extractOrderByListedFields(t, entry)
			if !slices.Equal(gotFields, wantFields) {
				t.Errorf("nit %s --help --order-by listed fields %v, want %v:\n%s", tc.name, gotFields, wantFields, entry)
			}
			for _, field := range core.ValidSortFields() {
				if !slices.Contains(gotFields, string(field)) {
					t.Errorf("nit %s --help --order-by entry omits accepted sort field %q:\n%s", tc.name, field, entry)
				}
			}
		})
	}
}
