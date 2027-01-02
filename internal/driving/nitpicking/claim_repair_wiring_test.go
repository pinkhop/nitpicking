package nitpicking_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
)

func TestRun_WorkspaceFixLocalClaims_UndamagedClaims_DoesNotPrompt(t *testing.T) {
	t.Parallel()

	// Given
	stub := &stubService{fixPreview: &core.FixResult{CheckID: "local_claims", DryRun: true}}
	tty := &autoConfirmTTY{}
	terminalLayout := func(name string) string {
		if name == "CLICOLOR_FORCE" {
			return "1"
		}
		return ""
	}

	// When
	code, out, errOut := runNPWithOpener(t, stub, terminalLayout, tty.opener(), "workspace", "fix", "local_claims", "--author", "alice")

	// Then
	if code != 0 || errOut != "" {
		t.Errorf("code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(out, "No local_claims anomalies found; zero repairs needed.") || strings.Contains(out, "DRY RUN") {
		t.Errorf("unexpected output %q", out)
	}
	if tty.opened {
		t.Error("expected no prompt when there is nothing to repair")
	}
	if diff := cmp.Diff([]bool{true}, stub.fixDryRuns); diff != "" {
		t.Errorf("calls to WorkspaceFix, by dryRun (-want +got):\n%s", diff)
	}
}

func TestRun_WorkspaceFixLocalClaims_Unconfirmed_OnlyPreviews(t *testing.T) {
	t.Parallel()

	mismatch := &autoConfirmTTY{replyTransform: func(string) string { return "UUUU\n" }} // U is never in a code.
	aborted := &autoConfirmTTY{replyTransform: func(string) string { return "\n" }}
	for name, opener := range map[string]func(*testing.T) *autoConfirmTTY{
		"mismatch":    func(*testing.T) *autoConfirmTTY { return mismatch },
		"aborted":     func(*testing.T) *autoConfirmTTY { return aborted },
		"no terminal": func(*testing.T) *autoConfirmTTY { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubService{fixPreview: &core.FixResult{CheckID: "local_claims", DryRun: true, ClaimDamage: core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa"}}}}
			terminal := noTTYOpener(t)
			if tty := opener(t); tty != nil {
				terminal = tty.opener()
			}

			// When
			code, out, errOut := runNPWithOpener(t, stub, nil, terminal, "workspace", "fix", "local_claims", "--author", "alice")

			// Then
			if code != 2 || out != "" || errOut == "" {
				t.Errorf("code=%d out=%q err=%q, want exit 2", code, out, errOut)
			}
			if diff := cmp.Diff([]bool{true}, stub.fixDryRuns); diff != "" {
				t.Errorf("calls to WorkspaceFix, by dryRun (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRun_WorkspaceFixLocalClaims_PreviewFails_DoesNotPrompt(t *testing.T) {
	t.Parallel()

	// Given
	stub := &stubService{err: core.NewError(core.CategoryStorageError, "workspace_tampered", "Workspace is damaged", "table tickets failed integrity verification")}
	tty := &autoConfirmTTY{}

	// When
	code, out, errOut := runNPWithOpener(t, stub, nil, tty.opener(), "workspace", "fix", "local_claims", "--author", "alice")

	// Then
	if code != 1 || out != "" || !strings.Contains(errOut, "error[storage_error]") || tty.opened {
		t.Errorf("code=%d out=%q err=%q opened=%t", code, out, errOut, tty.opened)
	}
}

func TestRun_WorkspaceFixLocalClaims_Confirmed_PromptNamesTicketsAndReceiptGivesActualResult(t *testing.T) {
	t.Parallel()

	// Given: one more claim was damaged after the preview
	stub := &stubService{
		fixPreview: &core.FixResult{CheckID: "local_claims", DryRun: true, ClaimDamage: core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa"}}},
		fixResult:  core.FixResult{CheckID: "local_claims", AppliedCount: 2, ClaimDamage: core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa", "APP-bbbbbb"}}},
	}
	tty := &autoConfirmTTY{}

	// When
	code, out, errOut := runNPWithOpener(t, stub, nil, tty.opener(), "workspace", "fix", "local_claims", "--author", "alice")

	// Then
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if want := "Confirm workspace fix local_claims (removes 1 claim(s): APP-aaaaaa)\n"; !strings.Contains(tty.promptBuf.String(), want) {
		t.Errorf("prompt %q does not contain %q", tty.promptBuf.String(), want)
	}
	if diff := cmp.Diff("APP-aaaaaa\tremoved_claim\nAPP-bbbbbb\tremoved_claim\n", out); diff != "" {
		t.Errorf("output (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]bool{true, false}, stub.fixDryRuns); diff != "" {
		t.Errorf("calls to WorkspaceFix, by dryRun (-want +got):\n%s", diff)
	}
}

func TestRun_WorkspaceFixLocalClaims_Prompt_SummarizesTheRepair(t *testing.T) {
	t.Parallel()

	sevenTickets := []string{"APP-aaaaaa", "APP-bbbbbb", "APP-cccccc", "APP-dddddd", "APP-eeeeee", "APP-ffffff", "APP-gggggg"}
	cases := []struct {
		name   string
		damage core.ClaimDamage
		want   string
	}{
		{"five tickets", core.ClaimDamage{TicketIDs: sevenTickets[:5]}, "(removes 5 claim(s): APP-aaaaaa, APP-bbbbbb, APP-cccccc, APP-dddddd, APP-eeeeee)"},
		{"more tickets than it names", core.ClaimDamage{TicketIDs: sevenTickets, UnidentifiedClaims: 1}, "(removes 8 claim(s): APP-aaaaaa, APP-bbbbbb, APP-cccccc, APP-dddddd, APP-eeeeee, and 3 more)"},
		{"some claims without a ticket", core.ClaimDamage{TicketIDs: sevenTickets[:1], UnidentifiedClaims: 2}, "(removes 3 claim(s): APP-aaaaaa, and 2 more)"},
		{"only claims without a ticket", core.ClaimDamage{UnidentifiedClaims: 2}, "(removes 2 claim(s) for no existing ticket)"},
		{"only a missing claim", core.ClaimDamage{ClaimsMayBeMissing: true}, "(removes no claims; signs the stored claims again; a claim may be missing)"},
		{"untrusted claims and a missing claim", core.ClaimDamage{TicketIDs: sevenTickets[:1], ClaimsMayBeMissing: true}, "(removes 1 claim(s): APP-aaaaaa; another claim may be missing)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubService{fixPreview: &core.FixResult{CheckID: "local_claims", DryRun: true, ClaimDamage: tc.damage}}
			tty := &autoConfirmTTY{}

			// When
			code, _, errOut := runNPWithOpener(t, stub, nil, tty.opener(), "workspace", "fix", "local_claims", "--author", "alice")

			// Then
			if code != 0 || errOut != "" {
				t.Errorf("code=%d err=%q", code, errOut)
			}
			if want := "Confirm workspace fix local_claims " + tc.want + "\n"; !strings.Contains(tty.promptBuf.String(), want) {
				t.Errorf("prompt %q does not contain %q", tty.promptBuf.String(), want)
			}
		})
	}
}
