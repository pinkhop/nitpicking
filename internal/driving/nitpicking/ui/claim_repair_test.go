package ui_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

func TestRenderWorkspaceFix_LocalClaims_StatesWhatWasRemoved(t *testing.T) {
	t.Parallel()

	const dryRunBanner = "[DRY RUN] No workspace state or local claims were modified.\n"
	const missingNotice = "A claim may be missing: one may have been deleted outside nitpicking.\n"
	cases := []struct {
		name       string
		damage     core.ClaimDamage
		wantTTY    string
		wantDryTTY string
		wantTSV    string
		wantDryTSV string
	}{
		{
			name:   "claims of existing tickets",
			damage: core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa", "APP-bbbbbb"}},
			wantTTY: "ID           OUTCOME\n" +
				"APP-aaaaaa   → removed claim\n" +
				"APP-bbbbbb   → removed claim\n" +
				"\n2 claim(s) removed\n",
			wantDryTTY: "ID           OUTCOME\n" +
				"APP-aaaaaa   → would remove claim\n" +
				"APP-bbbbbb   → would remove claim\n" +
				"\n2 planned removal(s)\n" + dryRunBanner,
			wantTSV:    "APP-aaaaaa\tremoved_claim\nAPP-bbbbbb\tremoved_claim\n",
			wantDryTSV: "APP-aaaaaa\twould_remove_claim\nAPP-bbbbbb\twould_remove_claim\n",
		},
		{
			name:   "every kind of damage",
			damage: core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa"}, UnidentifiedClaims: 2, ClaimsMayBeMissing: true},
			wantTTY: "ID           OUTCOME\n" +
				"APP-aaaaaa   → removed claim\n" +
				"\n3 claim(s) removed, including 2 for no existing ticket\n" + missingNotice,
			wantDryTTY: "ID           OUTCOME\n" +
				"APP-aaaaaa   → would remove claim\n" +
				"\n3 planned removal(s), including 2 for no existing ticket\n" + missingNotice + dryRunBanner,
			wantTSV:    "APP-aaaaaa\tremoved_claim\n-\tremoved_claims_without_ticket:2\n-\tclaim_may_be_missing\n",
			wantDryTSV: "APP-aaaaaa\twould_remove_claim\n-\twould_remove_claims_without_ticket:2\n-\tclaim_may_be_missing\n",
		},
		{
			name:       "ticket IDs wider than the column",
			damage:     core.ClaimDamage{TicketIDs: []string{"ABCDEFGHIJ-aaaaaa"}},
			wantTTY:    "ID                 OUTCOME\nABCDEFGHIJ-aaaaaa  → removed claim\n\n1 claim(s) removed\n",
			wantDryTTY: "ID                 OUTCOME\nABCDEFGHIJ-aaaaaa  → would remove claim\n\n1 planned removal(s)\n" + dryRunBanner,
			wantTSV:    "ABCDEFGHIJ-aaaaaa\tremoved_claim\n",
			wantDryTSV: "ABCDEFGHIJ-aaaaaa\twould_remove_claim\n",
		},
		{
			name:       "only claims without a ticket",
			damage:     core.ClaimDamage{UnidentifiedClaims: 1},
			wantTTY:    "1 claim(s) removed, including 1 for no existing ticket\n",
			wantDryTTY: "1 planned removal(s), including 1 for no existing ticket\n" + dryRunBanner,
			wantTSV:    "-\tremoved_claims_without_ticket:1\n",
			wantDryTSV: "-\twould_remove_claims_without_ticket:1\n",
		},
		{
			name:       "only a missing claim",
			damage:     core.ClaimDamage{ClaimsMayBeMissing: true},
			wantTTY:    "No claim was removed; the stored claims were signed again.\n" + missingNotice,
			wantDryTTY: "No claim would be removed; the stored claims would be signed again.\n" + missingNotice + dryRunBanner,
			wantTSV:    "-\tsigned_claims_again\n-\tclaim_may_be_missing\n",
			wantDryTSV: "-\twould_sign_claims_again\n-\tclaim_may_be_missing\n",
		},
		{
			name:       "no damage",
			wantTTY:    "No local_claims anomalies found; zero repairs needed.\n",
			wantDryTTY: "No local_claims anomalies found; zero repairs needed.\n" + dryRunBanner,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			applied := core.FixResult{CheckID: "local_claims", AppliedCount: tc.damage.UntrustedClaims(), ClaimDamage: tc.damage}
			planned := core.FixResult{CheckID: "local_claims", DryRun: true, ClaimDamage: tc.damage}
			tty := ui.DisplayConfig{IsTTY: true, Width: 80}
			piped := ui.DisplayConfig{Width: 80}
			theme := ui.NewTheme(false)

			// When
			got := []string{
				ui.RenderWorkspaceFix(applied, tty, theme), ui.RenderWorkspaceFix(planned, tty, theme),
				ui.RenderWorkspaceFix(applied, piped, theme), ui.RenderWorkspaceFix(planned, piped, theme),
			}

			// Then
			want := []string{tc.wantTTY, tc.wantDryTTY, tc.wantTSV, tc.wantDryTSV}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("TTY, TTY dry run, piped, and piped dry run (-want +got):\n%s", diff)
			}
		})
	}
}
