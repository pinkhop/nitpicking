package core_test

import (
	"context"
	"testing"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
)

// TestService_PrivilegedCommand_UnspecifiedMode_IsRefused covers a caller that builds
// SharedOptions by hand and forgets the mode. Every request is one that nitpicking accepts,
// so only the mode can be the reason for a refusal.
func TestService_PrivilegedCommand_UnspecifiedMode_IsRefused(t *testing.T) {
	t.Parallel()

	const bundlePath = projectDir + "/incoming.npb"
	const outputPath = projectDir + "/output.npb"

	cases := []struct {
		name       string
		wantReason string
		run        func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error
	}{
		{
			"ticket delete", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.TicketDelete(ctx, core.TicketDeleteRequest{Shared: shared, TicketID: "APP-aaaaaa"})
				return err
			},
		},
		{
			"state close-completed", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.StateCloseCompleted(ctx, core.StateCloseCompletedRequest{Shared: shared})
				return err
			},
		},
		{
			"claim break", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.ClaimBreak(ctx, shared, "APP-bbbbbb")
				return err
			},
		},
		{
			"workspace init", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				shared.CWD = "/elsewhere"
				_, err := svc.WorkspaceInit(ctx, shared, "NEW")
				return err
			},
		},
		{
			"workspace fix search_index", "disallowed_fix_check",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.WorkspaceFix(ctx, shared, "search_index", false)
				return err
			},
		},
		{
			"workspace fix local_claims", "disallowed_fix_check",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.WorkspaceFix(ctx, shared, "local_claims", false)
				return err
			},
		},
		{
			"workspace reset", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.WorkspaceReset(ctx, shared)
				return err
			},
		},
		{
			"bundle create", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.BundleCreate(ctx, shared, outputPath, true, false)
				return err
			},
		},
		{
			"bundle restore", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.BundleRestore(ctx, shared, bundlePath, 60)
				return err
			},
		},
		{
			"bundle merge", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.BundleMerge(ctx, shared, bundlePath, false, 60)
				return err
			},
		},
		{
			"bundle combine", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.BundleCombine(ctx, shared, []string{bundlePath}, outputPath, false)
				return err
			},
		},
		{
			"bundle compare", "unsupported_command",
			func(ctx context.Context, svc *core.Service, shared core.SharedOptions) error {
				_, err := svc.BundleCompare(ctx, shared, bundlePath, "", false)
				return err
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			newWorkspace := func() (*core.Service, *memory.Store) {
				svc, store := newSeededWorkspace(t,
					seedTicket{ID: "APP-aaaaaa"},
					seedTicket{ID: "APP-bbbbbb", ClaimToken: "npt_claimed"},
				)
				store.SeedDir("/elsewhere")
				writeBundleAt(t, store, bundlePath, "APP", seedOperations(seedTicket{ID: "APP-cccccc"})...)
				return svc, store
			}
			acceptingSvc, _ := newWorkspace()
			if err := tc.run(t.Context(), acceptingSvc, human()); err != nil {
				t.Fatalf("precondition failed: nitpicking must accept the request: %v", err)
			}
			svc, store := newWorkspace()
			before := takeSnapshot(t, store)
			shared := human()
			shared.Mode = core.ModeUnspecified

			// When
			err := tc.run(t.Context(), svc, shared)

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			if refusal := asRefusal(t, err); refusal.Reason != tc.wantReason {
				t.Fatalf("expected reason %s, got %v", tc.wantReason, refusal)
			}
			if output, statErr := store.Stat(outputPath); statErr != nil || output.Exists {
				t.Fatalf("expected no bundle at %s, got %+v err=%v", outputPath, output, statErr)
			}
			if created, statErr := newTestService(store).WorkspaceInfo(t.Context(), core.SharedOptions{Mode: core.ModeNitpicking, CWD: "/elsewhere"}); statErr == nil {
				t.Fatalf("expected no workspace in /elsewhere, got %+v", created)
			}
		})
	}
}
