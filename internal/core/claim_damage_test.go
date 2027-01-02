package core_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// serviceReporting returns a service for which every inspection of store gives report.
func serviceReporting(store *memory.Store, report core.IntegrityReport) *core.Service {
	stub := &integrityStubStore{
		Store:            store,
		inspectIntegrity: func(context.Context, string) (core.IntegrityReport, error) { return report, nil },
	}
	return core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})
}

func checkIDsOf(findings []core.DoctorFinding) []string {
	var ids []string
	for _, finding := range findings {
		ids = append(ids, finding.CheckID)
	}
	return ids
}

func TestService_WorkspaceDoctor_OnlyClaimsDamaged_ReportsThemAndRunsOtherChecks(t *testing.T) {
	t.Parallel()

	cases := []struct {
		mode            core.ClientMode
		wantFixable     bool
		wantRemediation string
	}{
		{
			mode:        core.ModeNitpicking,
			wantFixable: true,
			wantRemediation: "Run nitpicking workspace fix local_claims --author <name> --workspace /repo " +
				"to remove the claims that cannot be trusted and keep the others. Add --dry-run to list them first.",
		},
		{
			mode:            core.ModeNit,
			wantRemediation: "Damaged claims cannot be repaired via nit; escalate to a human operator to repair them.",
		},
	}
	for _, tc := range cases {
		t.Run(modeNameForTest(tc.mode), func(t *testing.T) {
			t.Parallel()

			// Given: a claim whose author no valid workspace could hold, and a ticket whose parent does not exist
			_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", Parent: "APP-zzzzzz"}, seedTicket{ID: "APP-bbbbbb"})
			forgeClaim(t, store, "APP-bbbbbb", "mal\x1blory")
			shared := human()
			shared.Mode = tc.mode

			// When
			report, err := newTestService(store).WorkspaceDoctor(t.Context(), shared)
			// Then
			if err != nil {
				t.Fatalf("WorkspaceDoctor: %v", err)
			}
			if report.Healthy {
				t.Error("expected an unhealthy report")
			}
			if diff := cmp.Diff([]string{"dangling_parent", "local_claims"}, checkIDsOf(report.Findings)); diff != "" {
				t.Fatalf("checks (-want +got):\n%s", diff)
			}
			want := core.DoctorFinding{
				CheckID:      "local_claims",
				Category:     "integrity",
				Severity:     "error",
				TicketIDs:    []string{"APP-bbbbbb"},
				Message:      "1 stored claim(s) cannot be trusted",
				WhyItMatters: "Commands that read claims fail until the damage is repaired.",
				Remediation:  tc.wantRemediation,
				Fixable:      tc.wantFixable,
			}
			if diff := cmp.Diff(want, report.Findings[1]); diff != "" {
				t.Errorf("finding (-want +got):\n%s", diff)
			}
		})
	}
}

func TestService_WorkspaceDoctor_ClaimDamage_MessageStatesEachFact(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		damage      core.ClaimDamage
		wantTickets []string
		wantMessage string
	}{
		{
			name:        "claims of existing tickets",
			damage:      core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa", "APP-bbbbbb"}},
			wantTickets: []string{"APP-aaaaaa", "APP-bbbbbb"},
			wantMessage: "2 stored claim(s) cannot be trusted",
		},
		{
			name:        "some claims name no ticket",
			damage:      core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa"}, UnidentifiedClaims: 2},
			wantTickets: []string{"APP-aaaaaa"},
			wantMessage: "3 stored claim(s) cannot be trusted, including 2 for no existing ticket",
		},
		{
			name:        "claims untrusted, and a claim may be missing",
			damage:      core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa"}, ClaimsMayBeMissing: true},
			wantTickets: []string{"APP-aaaaaa"},
			wantMessage: "1 stored claim(s) cannot be trusted; a claim may also have been deleted outside this program",
		},
		{
			name:        "a claim may be missing",
			damage:      core.ClaimDamage{ClaimsMayBeMissing: true},
			wantTickets: []string{},
			wantMessage: "a claim may have been deleted outside this program",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			_, store := newSeededWorkspace(t)
			svc := serviceReporting(store, core.IntegrityReport{ClaimDamage: tc.damage})

			// When
			report, err := svc.WorkspaceDoctor(t.Context(), human())

			// Then
			if err != nil || report.Healthy || len(report.Findings) != 1 {
				t.Fatalf("expected an unhealthy report with one finding, got %+v, %v", report, err)
			}
			if diff := cmp.Diff(tc.wantMessage, report.Findings[0].Message); diff != "" {
				t.Errorf("message (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantTickets, report.Findings[0].TicketIDs); diff != "" {
				t.Errorf("tickets (-want +got):\n%s", diff)
			}
		})
	}
}

// TestService_WorkspaceDoctor_ClaimsBesideOtherDamage_AdvisesOneRecovery checks that doctor does not
// offer to repair claims in a workspace that must be replaced, because that removes them anyway.
func TestService_WorkspaceDoctor_ClaimsBesideOtherDamage_AdvisesOneRecovery(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		forge  func(*testing.T, *memory.Store)
		report core.IntegrityReport
	}{
		{
			name:   "another table",
			report: core.IntegrityReport{TableFailures: []core.IntegrityTableFailure{{TableName: "tickets", FailingRows: 1}}},
		},
		{
			name:   "the storage of the claims table itself",
			report: core.IntegrityReport{ClaimsUnreadable: true},
		},
		{
			name:   "a table that disagrees with the operations",
			report: core.IntegrityReport{MaterializedDrift: []core.MaterializedTableDrift{{TableName: "tickets", ExtraRows: 1}}},
		},
		{
			name:   "tallies",
			report: core.IntegrityReport{TallyDrift: []core.StateTallyDrift{{State: "open", Stored: &core.StateTally{}, Actual: &core.StateTally{Tickets: 1}}}},
		},
		{
			name: "illegal text in a ticket",
			forge: func(t *testing.T, store *memory.Store) {
				forgeOperations(t, store, operationAfterSeed("op-forged", "mallory", "APP-ffffff", crdt.OpTicketCreate,
					crdt.Payload{Title: "a\x1bb", Priority: crdt.PriorityP2, State: crdt.StateOpen}))
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			if tc.forge != nil {
				tc.forge(t, store)
			}
			tc.report.ClaimDamage = core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa"}}
			svc := serviceReporting(store, tc.report)

			// When
			report, err := svc.WorkspaceDoctor(t.Context(), human())
			// Then
			if err != nil {
				t.Fatalf("WorkspaceDoctor: %v", err)
			}
			if len(report.Findings) != 2 {
				t.Fatalf("expected two findings, got %+v", report.Findings)
			}
			for _, finding := range report.Findings {
				if finding.CheckID != "workspace_integrity" || finding.Fixable || finding.TicketIDs == nil || len(finding.TicketIDs) != 0 {
					t.Errorf("unexpected finding: %+v", finding)
				}
				if finding.Remediation != report.Findings[0].Remediation || !strings.Contains(finding.Remediation, "bundle restore") {
					t.Errorf("findings advise different recoveries: %q", finding.Remediation)
				}
			}
			namesClaims := slices.ContainsFunc(report.Findings, func(finding core.DoctorFinding) bool {
				return finding.Message == "1 stored claim(s) cannot be trusted"
			})
			if !namesClaims {
				t.Errorf("no finding reports the claims: %+v", report.Findings)
			}
		})
	}
}

func TestService_WorkspaceDoctor_UnreadableClaims_OtherChecksStillRun(t *testing.T) {
	t.Parallel()

	// Given: claims that the storage cannot read, and a ticket whose parent does not exist
	_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", Parent: "APP-zzzzzz"})
	svc := serviceReporting(store, core.IntegrityReport{ClaimsUnreadable: true, SearchIndexDrifted: true})

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), human())
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	if diff := cmp.Diff([]string{"dangling_parent", "search_index", "workspace_integrity"}, checkIDsOf(report.Findings)); diff != "" {
		t.Errorf("checks (-want +got):\n%s", diff)
	}
}

func TestService_WorkspaceDoctor_ClaimsAndSearchIndexDamaged_OffersBothFixes(t *testing.T) {
	t.Parallel()

	// Given
	_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	forgeClaim(t, store, "APP-aaaaaa", "mal\x1blory")
	store.SetFTSDrifted(workspacePath, true)

	// When
	report, err := newTestService(store).WorkspaceDoctor(t.Context(), human())

	// Then
	if err != nil || len(report.Findings) != 2 {
		t.Fatalf("expected two findings, got %+v, %v", report.Findings, err)
	}
	if diff := cmp.Diff([]string{"local_claims", "search_index"}, checkIDsOf(report.Findings)); diff != "" {
		t.Errorf("checks (-want +got):\n%s", diff)
	}
	if !report.Findings[0].Fixable || !report.Findings[1].Fixable {
		t.Errorf("expected both findings to be fixable: %+v", report.Findings)
	}
}

func TestService_WorkspaceFix_LocalClaims_RemovesOnlyUntrustedClaims(t *testing.T) {
	t.Parallel()

	for _, dryRun := range []bool{true, false} {
		t.Run(map[bool]string{true: "dry run", false: "applied"}[dryRun], func(t *testing.T) {
			t.Parallel()

			// Given: two claims that no command can read, one of them for no existing ticket, beside a valid claim
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb", ClaimToken: "tok-b"})
			forgeClaim(t, store, "APP-aaaaaa", "mal\x1blory")
			forgeClaim(t, store, "APP-zzzzzz", "mal\x1blory")
			before := takeSnapshot(t, store)

			// When
			result, err := svc.WorkspaceFix(t.Context(), human(), "local_claims", dryRun)
			after := takeSnapshot(t, store)
			// Then
			if err != nil {
				t.Fatalf("WorkspaceFix: %v", err)
			}
			want := core.FixResult{
				CheckID:         "local_claims",
				DryRun:          dryRun,
				ModifiedTickets: []core.ModifiedTicket{},
				ClaimDamage:     core.ClaimDamage{TicketIDs: []string{"APP-aaaaaa"}, UnidentifiedClaims: 1},
			}
			wantAfter := before
			if !dryRun {
				want.AppliedCount = 2
				wantAfter.Claims = slices.DeleteFunc(slices.Clone(before.Claims), func(claim core.ClaimRecord) bool {
					return claim.TicketID != "APP-bbbbbb"
				})
			}
			if diff := cmp.Diff(want, result); diff != "" {
				t.Errorf("result (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(wantAfter, after); diff != "" {
				t.Errorf("workspace (-want +got):\n%s", diff)
			}
		})
	}
}

func TestService_WorkspaceFix_LocalClaims_UndamagedClaims_ChangesNothing(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"})
	before := takeSnapshot(t, store)

	// When
	result, err := svc.WorkspaceFix(t.Context(), human(), "local_claims", false)
	after := takeSnapshot(t, store)
	// Then
	if err != nil {
		t.Fatalf("WorkspaceFix: %v", err)
	}
	if diff := cmp.Diff(core.FixResult{CheckID: "local_claims", ModifiedTickets: []core.ModifiedTicket{}}, result); diff != "" {
		t.Errorf("result (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(before, after); diff != "" {
		t.Errorf("workspace (-want +got):\n%s", diff)
	}
}

// failingClaimRepair is a store whose claims cannot be repaired.
type failingClaimRepair struct {
	*memory.Store
}

func (failingClaimRepair) RepairClaims(context.Context, core.DiscoveryOptions, bool) (core.ClaimDamage, error) {
	return core.ClaimDamage{}, &core.StorageError{Kind: core.StorageWorkspaceTampered, Message: "table tickets failed integrity verification"}
}

func TestService_WorkspaceFix_LocalClaims_OtherDamage_HintReplacesTheWorkspace(t *testing.T) {
	t.Parallel()

	// Given
	_, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	stub := failingClaimRepair{Store: store}
	svc := core.NewService(stub, stub, stub, stub, store, fixedClock{}, cryptoRNG{})

	// When
	_, err := svc.WorkspaceFix(t.Context(), human(), "local_claims", false)

	// Then
	refusal := asRefusal(t, err)
	if refusal.Reason != "workspace_tampered" || !strings.Contains(refusal.Hint, "nitpicking bundle restore <bundle> --workspace /repo") {
		t.Errorf("expected the steps that replace the workspace, got %q: %q", refusal.Reason, refusal.Hint)
	}
}
