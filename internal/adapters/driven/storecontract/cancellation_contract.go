package storecontract

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
)

// canceledContext returns a context that is already canceled.
func canceledContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	return ctx
}

// workspaceContent is what a canceled operation must leave unchanged.
type workspaceContent struct {
	Info   core.WorkspaceInfo
	Claims []core.ClaimRecord
}

func readWorkspaceContent(t *testing.T, h SplitHarness, opts core.DiscoveryOptions) workspaceContent {
	t.Helper()
	var content workspaceContent
	err := h.Reader.OpenRead(t.Context(), opts, func(r core.ReadSession) error {
		claims, err := r.ListClaims()
		content = workspaceContent{Info: r.Metadata(), Claims: claims}
		return err
	})
	if err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	return content
}

func testCanceledBeforeInit(t *testing.T, h SplitHarness) {
	// Given
	dir := h.MakeDir("project")

	// When
	_, initErr := h.Manager.InitWorkspace(canceledContext(t), dir, "APP", "rep-1", randomSalt(t))
	readErr := h.Reader.OpenRead(t.Context(), core.DiscoveryOptions{CWD: dir}, func(core.ReadSession) error { return nil })

	// Then
	if !errors.Is(initErr, context.Canceled) {
		t.Errorf("InitWorkspace error = %v, want %v", initErr, context.Canceled)
	}
	if ce, ok := errors.AsType[*core.Error](readErr); !ok || ce.Category != core.CategoryNotFound {
		t.Errorf("expected no workspace to exist, got %v", readErr)
	}
}

func testCanceledBeforeOperation(t *testing.T, h SplitHarness) {
	claim := core.ClaimRecord{TicketID: "APP-000001", ClaimAuthor: "alice", ClaimedAtMS: 1}
	callbackRan := false
	operations := map[string]func(context.Context, core.DiscoveryOptions) error{
		"OpenRead": func(ctx context.Context, opts core.DiscoveryOptions) error {
			return h.Reader.OpenRead(ctx, opts, func(core.ReadSession) error {
				callbackRan = true
				return nil
			})
		},
		"OpenWrite": func(ctx context.Context, opts core.DiscoveryOptions) error {
			return h.Writer.OpenWrite(ctx, opts, func(w core.WriteSession) error {
				callbackRan = true
				return w.ClearAllClaims()
			})
		},
		"InspectWorkspace": func(ctx context.Context, opts core.DiscoveryOptions) error {
			return h.Inspector.InspectWorkspace(ctx, opts, func(core.IntegrityReport, core.ReadSession) error {
				callbackRan = true
				return nil
			})
		},
		"Reset": func(ctx context.Context, opts core.DiscoveryOptions) error {
			_, err := h.Manager.Reset(ctx, opts, "rep-2", randomSalt(t))
			return err
		},
		"PlanWorkspaceUpgrade": func(ctx context.Context, opts core.DiscoveryOptions) error {
			_, err := h.Manager.PlanWorkspaceUpgrade(ctx, opts)
			return err
		},
		"Upgrade": func(ctx context.Context, opts core.DiscoveryOptions) error {
			_, err := h.Manager.Upgrade(ctx, opts, "rep-2", randomSalt(t), 0)
			return err
		},
		"RepairSearchIndex": func(ctx context.Context, opts core.DiscoveryOptions) error {
			_, err := h.Manager.RepairSearchIndex(ctx, opts, false)
			return err
		},
		"RepairClaims": func(ctx context.Context, opts core.DiscoveryOptions) error {
			_, err := h.Manager.RepairClaims(ctx, opts, false)
			return err
		},
	}
	// Given
	dir := h.MakeDir("project")
	initTestWorkspace(t, h, dir, "APP", "rep-1")
	opts := core.DiscoveryOptions{CWD: dir}
	err := h.Writer.OpenWrite(t.Context(), opts, func(w core.WriteSession) error { return w.PutClaim(claim) })
	if err != nil {
		t.Fatalf("given claim: %v", err)
	}
	before := readWorkspaceContent(t, h, opts)
	for name, operation := range operations {
		// When
		callbackRan = false
		err := operation(canceledContext(t), opts)

		// Then
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s error = %v, want %v", name, err, context.Canceled)
		}
		if callbackRan {
			t.Errorf("%s ran its callback", name)
		}
		if diff := cmp.Diff(before, readWorkspaceContent(t, h, opts)); diff != "" {
			t.Errorf("%s changed the workspace (-before +after):\n%s", name, diff)
		}
	}
}

func testCanceledDuringWrite(t *testing.T, h SplitHarness) {
	errCallback := errors.New("callback failed")
	for name, callbackErr := range map[string]error{"callback succeeds": nil, "callback fails": errCallback} {
		// Given
		dir := h.MakeDir(filepath.Join("project", name))
		initTestWorkspace(t, h, dir, "APP", "rep-1")
		opts := core.DiscoveryOptions{CWD: dir}
		before := readWorkspaceContent(t, h, opts)
		ctx, cancel := context.WithCancel(t.Context())

		// When
		writeErr := h.Writer.OpenWrite(ctx, opts, func(w core.WriteSession) error {
			defer cancel()
			if err := w.PutClaim(core.ClaimRecord{TicketID: "APP-000001", ClaimAuthor: "alice", ClaimedAtMS: 1}); err != nil {
				return err
			}
			return callbackErr
		})

		// Then
		if !errors.Is(writeErr, context.Canceled) {
			t.Errorf("%s: OpenWrite error = %v, want %v", name, writeErr, context.Canceled)
		}
		if diff := cmp.Diff(before, readWorkspaceContent(t, h, opts)); diff != "" {
			t.Errorf("%s: canceled write changed the workspace (-before +after):\n%s", name, diff)
		}
	}
}

func testCanceledDuringInspection(t *testing.T, h SplitHarness) {
	// Given
	dir := h.MakeDir("project")
	initTestWorkspace(t, h, dir, "APP", "rep-1")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// When
	err := h.Inspector.InspectWorkspace(ctx, core.DiscoveryOptions{CWD: dir}, func(core.IntegrityReport, core.ReadSession) error {
		cancel()
		return nil
	})

	// Then
	if !errors.Is(err, context.Canceled) {
		t.Errorf("InspectWorkspace error = %v, want %v", err, context.Canceled)
	}
}

func testBundleWriteCanceled(t *testing.T, h BundleFilesHarness) {
	// Given
	path := filepath.Join(h.Dir, "bundle.npb")
	if err := h.Files.WriteFileAtomic(t.Context(), path, []byte("old")); err != nil {
		t.Fatalf("given bundle: %v", err)
	}

	// When
	writeErr := h.Files.WriteFileAtomic(canceledContext(t), path, []byte("new"))
	content, readErr := h.Files.ReadFile(path)

	// Then
	if !errors.Is(writeErr, context.Canceled) {
		t.Errorf("error = %v, want %v", writeErr, context.Canceled)
	}
	if readErr != nil || string(content) != "old" {
		t.Errorf("content = %q, %v; want %q", content, readErr, "old")
	}
}

func testBundleWriteCanceledAndImpossible(t *testing.T, h BundleFilesHarness) {
	// Given
	path := filepath.Join(h.Dir, "missing", "bundle.npb")

	// When
	writeErr := h.Files.WriteFileAtomic(canceledContext(t), path, []byte("new"))

	// Then
	if !errors.Is(writeErr, context.Canceled) {
		t.Errorf("error = %v, want %v", writeErr, context.Canceled)
	}
}
