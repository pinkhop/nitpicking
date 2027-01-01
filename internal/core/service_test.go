package core_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

type fixedClock struct {
	t time.Time
}

func (f fixedClock) NowUTC() time.Time { return f.t }

type cryptoRNG struct{}

func (cryptoRNG) Read(p []byte) error {
	_, err := io.ReadFull(rand.Reader, p)
	return err
}

func newTestService(mem *memory.Store) *core.Service {
	return core.NewService(mem, mem, mem, mem, mem, fixedClock{t: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}, cryptoRNG{})
}

func TestService_WorkspaceInitAndTicketLifecycle(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := newTestService(mem)
	shHuman := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
	if _, err := svc.WorkspaceInit(t.Context(), shHuman, "APP"); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	// When: create a claimed ticket
	created, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
		Shared: shHuman,
		Title:  "Implement storage",
		Claim:  true,
	})
	// Then
	if err != nil {
		t.Fatalf("TicketCreate failed: %v", err)
	}
	if !created.Claimed || created.ClaimToken == "" || created.ClaimAuthor != "alice" {
		t.Fatalf("expected claim metadata and token, got %+v", created)
	}

	shown, err := svc.TicketShow(t.Context(), shHuman, created.TicketID)
	if err != nil {
		t.Fatalf("TicketShow failed: %v", err)
	}
	if shown.Ready || !slicesContains(shown.ReasonsNotReady, "claimed") {
		t.Fatalf("expected claimed ticket not ready, got ready=%v reasons=%v", shown.Ready, shown.ReasonsNotReady)
	}
}

func TestService_ClaimAuthorization_FourCases(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := newTestService(mem)
	sh := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
	if _, err := svc.WorkspaceInit(t.Context(), sh, "APP"); err != nil {
		t.Fatalf("init: %v", err)
	}
	unclaimed, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Unclaimed"})
	if err != nil {
		t.Fatalf("create unclaimed: %v", err)
	}
	claimed, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Claimed", Claim: true})
	if err != nil {
		t.Fatalf("create claimed: %v", err)
	}

	// When / Then: unclaimed + empty token -> claim_conflict
	_, err = svc.StateDefer(t.Context(), core.StateDeferRequest{
		Shared:   sh,
		TicketID: unclaimed.TicketID,
		Token:    core.OptionalToken{Present: true, Value: ""},
	})
	var ce *core.Error
	if !errors.As(err, &ce) || ce.Category != core.CategoryClaimConflict {
		t.Fatalf("expected claim_conflict on unclaimed with token, got %v", err)
	}

	// Claimed + no token -> claim_conflict with claim_author
	_, err = svc.StateDefer(t.Context(), core.StateDeferRequest{
		Shared:   sh,
		TicketID: claimed.TicketID,
	})
	if !errors.As(err, &ce) || ce.Category != core.CategoryClaimConflict || ce.Context == nil || ce.Context.ClaimAuthor != "alice" {
		t.Fatalf("expected claim_conflict with claim_author=alice, got %v", err)
	}

	// Claimed + wrong token -> claim_conflict
	_, err = svc.StateDefer(t.Context(), core.StateDeferRequest{
		Shared:   sh,
		TicketID: claimed.TicketID,
		Token:    core.OptionalToken{Present: true, Value: "wrong"},
	})
	if !errors.As(err, &ce) || ce.Category != core.CategoryClaimConflict {
		t.Fatalf("expected claim_conflict on wrong token, got %v", err)
	}

	// Claimed + correct token -> succeeds
	res, err := svc.StateDefer(t.Context(), core.StateDeferRequest{
		Shared:   sh,
		TicketID: claimed.TicketID,
		Token:    core.OptionalToken{Present: true, Value: claimed.ClaimToken},
	})
	if err != nil {
		t.Fatalf("expected defer with valid token to succeed, got %v", err)
	}
	if diff := cmp.Diff([]string{claimed.TicketID}, res.TransitionedIDs); diff != "" {
		t.Fatalf("transitioned mismatch (-want +got):\n%s", diff)
	}
}

func TestService_HierarchyMaxDepthAndCyclePrevention(t *testing.T) {
	t.Parallel()

	// Given: 5-level chain t1 -> t2 -> t3 -> t4 -> t5
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := newTestService(mem)
	sh := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
	if _, err := svc.WorkspaceInit(t.Context(), sh, "APP"); err != nil {
		t.Fatalf("init: %v", err)
	}

	var prev *string
	var ids []string
	for i := range 5 {
		res, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
			Shared: sh,
			Title:  "Level",
			Parent: prev,
		})
		if err != nil {
			t.Fatalf("create level %d: %v", i+1, err)
		}
		ids = append(ids, res.TicketID)
		p := res.TicketID
		prev = &p
	}

	// When: creating 6th level under t5
	_, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
		Shared: sh,
		Title:  "Level 6",
		Parent: prev,
	})

	// Then: validation_error
	var ce *core.Error
	if !errors.As(err, &ce) || ce.Category != core.CategoryValidationError {
		t.Fatalf("expected validation_error for depth > 5, got %v", err)
	}

	// When: setting t1's parent to descendant t3
	_, err = svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
		Shared:    sh,
		TicketID:  ids[0],
		ParentSet: true,
		Parent:    &ids[2],
	})
	if !errors.As(err, &ce) || ce.Category != core.CategoryValidationError {
		t.Fatalf("expected validation_error for parent cycle, got %v", err)
	}
}

func TestService_ReadinessSimultaneousReasons(t *testing.T) {
	t.Parallel()

	// Given: parent (blocked by blocker) -> child (claimed, open, also directly blocked by blocker2, and has closed grandchild)
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := newTestService(mem)
	sh := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
	if _, err := svc.WorkspaceInit(t.Context(), sh, "APP"); err != nil {
		t.Fatalf("init: %v", err)
	}
	blk1, _ := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Blocker 1"})
	blk2, _ := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Blocker 2"})
	parent, _ := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Parent"})
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{Shared: sh, Source: parent.TicketID, Type: core.RelBlockedBy, Target: blk1.TicketID}); err != nil {
		t.Fatalf("rel add parent: %v", err)
	}
	child, _ := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Child", Parent: &parent.TicketID, Claim: true})
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{Shared: sh, Source: child.TicketID, Type: core.RelBlockedBy, Target: blk2.TicketID}); err != nil {
		t.Fatalf("rel add child: %v", err)
	}
	grandchild, _ := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Grandchild", Parent: &child.TicketID})
	if _, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: sh, TicketID: grandchild.TicketID, ClosingReason: "done"}); err != nil {
		t.Fatalf("close grandchild: %v", err)
	}

	// When
	tv, err := svc.TicketShow(t.Context(), sh, child.TicketID)
	if err != nil {
		t.Fatalf("show: %v", err)
	}

	// Then: all 4 reasons appear simultaneously in canonical order
	want := []string{"claimed", "blocked", "ancestor_blocked", "descendants_closed"}
	if diff := cmp.Diff(want, tv.ReasonsNotReady); diff != "" {
		t.Fatalf("reasons_not_ready mismatch (-want +got):\n%s", diff)
	}
}

func TestService_StateCloseCascadeAtomicOnClaimedDescendant(t *testing.T) {
	t.Parallel()

	// Given
	mem := memory.NewStore()
	mem.SeedDir("/repo")
	svc := newTestService(mem)
	sh := core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/repo"}
	if _, err := svc.WorkspaceInit(t.Context(), sh, "APP"); err != nil {
		t.Fatalf("init: %v", err)
	}
	parent, _ := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "Parent"})
	c1, _ := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "C1", Parent: &parent.TicketID, Claim: true})
	c2, _ := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: sh, Title: "C2", Parent: &c1.TicketID, State: crdt.StateDeferred, Claim: true})

	// When
	_, err := svc.StateClose(t.Context(), core.StateCloseRequest{
		Shared:        sh,
		TicketID:      parent.TicketID,
		ClosingReason: "Done",
		Cascade:       true,
	})

	// Then
	var ce *core.Error
	if !errors.As(err, &ce) || ce.Category != core.CategoryClaimConflict {
		t.Fatalf("expected claim_conflict, got %v", err)
	}
	wantIDs := []string{c1.TicketID, c2.TicketID}
	if c1.TicketID > c2.TicketID {
		wantIDs = []string{c2.TicketID, c1.TicketID}
	}
	if diff := cmp.Diff(wantIDs, ce.Context.TicketIDs); diff != "" {
		t.Fatalf("context.ticket_ids mismatch (-want +got):\n%s", diff)
	}
	// Verify atomic rollback: parent is still open.
	pView, err := svc.TicketShow(t.Context(), sh, parent.TicketID)
	if err != nil {
		t.Fatalf("show parent: %v", err)
	}
	if pView.State != crdt.StateOpen {
		t.Fatalf("expected parent to remain open, got %s", pView.State)
	}
}

func slicesContains(ss []string, target string) bool {
	return slices.Contains(ss, target)
}

func TestTranslateStorageErrorForMode_SeparatesNitAndNitpickingHints(t *testing.T) {
	t.Parallel()

	kinds := []core.StorageFailureKind{
		core.StorageLockTimeout,
		core.StorageWorkspaceTampered,
		core.StorageWorkspaceCorrupt,
		core.StorageWorkspaceUpgradeRequired,
		core.StorageWorkspaceIncompatible,
		core.StorageIOError,
	}

	// When / Then: nit and default modes never mention nitpicking or workspace upgrade
	for _, kind := range kinds {
		se := &core.StorageError{Kind: kind, Message: "storage fault"}
		for _, mode := range []core.ClientMode{core.ModeUnspecified, core.ModeNit} {
			ce := core.TranslateStorageErrorForMode(se, mode)
			combined := strings.ToLower(ce.Title + " " + ce.Detail + " " + ce.Hint)
			if strings.Contains(combined, "nitpicking") {
				t.Fatalf("mode %v kind %v leaked nitpicking: %q", mode, kind, combined)
			}
			if strings.Contains(combined, "workspace upgrade") {
				t.Fatalf("mode %v kind %v leaked workspace upgrade: %q", mode, kind, combined)
			}
		}
	}

	// When / Then: nitpicking mode retains nitpicking doctor and upgrade guidance
	ceHuman := core.TranslateStorageErrorForMode(&core.StorageError{
		Kind:    core.StorageWorkspaceCorrupt,
		Message: "corrupt db",
	}, core.ModeNitpicking)
	if !strings.Contains(ceHuman.Hint, "nitpicking workspace doctor") {
		t.Fatalf("expected nitpicking hint for ModeNitpicking, got %q", ceHuman.Hint)
	}
	ceUpgrade := core.TranslateStorageErrorForMode(&core.StorageError{
		Kind:    core.StorageWorkspaceUpgradeRequired,
		Message: "older schema",
	}, core.ModeNitpicking)
	if ceUpgrade.Reason != "workspace_upgrade_required" || ceUpgrade.Retryable {
		t.Fatalf("unexpected upgrade error metadata: reason=%q retryable=%v", ceUpgrade.Reason, ceUpgrade.Retryable)
	}
	if !strings.Contains(ceUpgrade.Hint, "nitpicking workspace upgrade") {
		t.Fatalf("expected nitpicking upgrade hint for ModeNitpicking, got %q", ceUpgrade.Hint)
	}
}

// failingPorts stands in for driven ports that report an error of no known type.
type failingPorts struct {
	*memory.Store
	err error
}

func (p failingPorts) InitWorkspace(context.Context, string, string, string, []byte) (core.WorkspaceInfo, error) {
	return core.WorkspaceInfo{}, p.err
}

func (p failingPorts) Reset(context.Context, core.DiscoveryOptions, string, []byte) (core.WorkspaceInfo, error) {
	return core.WorkspaceInfo{}, p.err
}

func (p failingPorts) InspectWorkspace(context.Context, core.DiscoveryOptions, func(core.IntegrityReport, core.ReadSession) error) error {
	return p.err
}

func (p failingPorts) OpenRead(context.Context, core.DiscoveryOptions, func(core.ReadSession) error) error {
	return p.err
}

func (p failingPorts) OpenWrite(context.Context, core.DiscoveryOptions, func(core.WriteSession) error) error {
	return p.err
}

func (p failingPorts) ReadFile(string) ([]byte, error) { return nil, p.err }

func TestService_UnrecognizedPortError_BecomesAnIOError(t *testing.T) {
	t.Parallel()

	commands := []struct {
		name string
		run  func(ctx context.Context, svc *core.Service) error
	}{
		{"workspace manager", func(ctx context.Context, svc *core.Service) error {
			_, err := svc.WorkspaceInit(ctx, human(), "APP")
			return err
		}},
		{"workspace manager in a recovery command", func(ctx context.Context, svc *core.Service) error {
			_, err := svc.WorkspaceReset(ctx, human())
			return err
		}},
		{"inspector", func(ctx context.Context, svc *core.Service) error {
			_, err := svc.WorkspaceDoctor(ctx, human())
			return err
		}},
		{"reader", func(ctx context.Context, svc *core.Service) error {
			_, err := svc.WorkspaceInfo(ctx, human())
			return err
		}},
		{"writer", func(ctx context.Context, svc *core.Service) error {
			_, err := svc.ClaimBreak(ctx, human(), "APP-aaaaaa")
			return err
		}},
		{"bundle files", func(ctx context.Context, svc *core.Service) error {
			_, err := svc.BundleCompare(ctx, human(), "first.npb", "second.npb", true)
			return err
		}},
	}
	causes := []struct {
		name string
		err  error
	}{
		{"plain error", errors.New("disk on fire")},
		{"canceled context", context.Canceled},
	}

	for _, command := range commands {
		for _, cause := range causes {
			t.Run(command.name+"/"+cause.name, func(t *testing.T) {
				t.Parallel()

				// Given
				ports := failingPorts{Store: memory.NewStore(), err: cause.err}
				svc := core.NewService(ports, ports, ports, ports, ports, fixedClock{t: time.UnixMilli(1_000)}, cryptoRNG{})

				// When
				err := command.run(t.Context(), svc)

				// Then
				got := asRefusal(t, err)
				want := core.Error{
					Category:    core.CategoryStorageError,
					Reason:      "io_error",
					Title:       "I/O error",
					Detail:      "unexpected storage failure: " + cause.err.Error(),
					StorageKind: core.StorageIOError,
				}
				withoutCause := *got
				withoutCause.Cause = nil
				requireSame(t, "translated error without its cause", want, withoutCause)
				if got.Category.ExitCode() != 1 {
					t.Fatalf("expected exit code 1, got %d", got.Category.ExitCode())
				}
				if !errors.Is(err, cause.err) {
					t.Fatalf("expected errors.Is to reach %v through %v", cause.err, err)
				}
			})
		}
	}
}

func TestService_CommandWithoutAUsableWorkspace_ReturnsNoResultBesideTheError(t *testing.T) {
	t.Parallel()

	commands := []struct {
		name string
		run  func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error)
	}{
		{"label set", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			ticketID, key, value, err := svc.LabelSet(ctx, shared, "area:core", "APP-aaaaaa")
			return []any{ticketID, key, value}, err
		}},
		{"label remove", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			ticketID, key, err := svc.LabelRemove(ctx, shared, "area", "APP-aaaaaa")
			return []any{ticketID, key}, err
		}},
		{"claim release", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			ticketID, err := svc.ClaimRelease(ctx, shared, "APP-aaaaaa", tokenOf("any-token"))
			return []any{ticketID}, err
		}},
		{"query search", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			hits, err := svc.QuerySearch(ctx, core.QuerySearchRequest{Shared: shared, Query: "ticket"})
			return []any{hits}, err
		}},
		{"query tally", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			tally, err := svc.QueryTally(ctx, shared)
			return []any{tally}, err
		}},
		{"rel summary", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			summary, err := svc.RelSummary(ctx, shared, true)
			return []any{summary}, err
		}},
		{"rel graph", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			graph, err := svc.RelGraph(ctx, shared, true)
			return []any{graph}, err
		}},
		{"workspace fix", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			fix, err := svc.WorkspaceFix(ctx, shared, "dangling_parent", false)
			return []any{fix}, err
		}},
		{"workspace fix dry run", func(ctx context.Context, svc *core.Service, shared core.SharedOptions) ([]any, error) {
			fix, err := svc.WorkspaceFix(ctx, shared, "dangling_parent", true)
			return []any{fix}, err
		}},
	}
	problems := []struct {
		name       string
		shared     core.SharedOptions
		wantReason string
	}{
		{
			"empty --workspace",
			core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir, WorkspaceSet: true},
			"invalid_value",
		},
		{
			"no workspace",
			core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: "/elsewhere"},
			"workspace_not_found",
		},
	}

	for _, command := range commands {
		for _, problem := range problems {
			t.Run(command.name+"/"+problem.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})

				// When
				results, err := command.run(t.Context(), svc, problem.shared)

				// Then
				if got := asRefusal(t, err).Reason; got != problem.wantReason {
					t.Fatalf("reason = %q, want %q", got, problem.wantReason)
				}
				for _, result := range results {
					if !reflect.ValueOf(result).IsZero() {
						t.Errorf("result = %+v, want the zero value beside an error", result)
					}
				}
			})
		}
	}
}
