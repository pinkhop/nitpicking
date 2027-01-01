package core_test

import (
	"errors"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
)

func TestInferPrefixFromIDs(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		explicitPrefix string
		idPrefixes     []string
		want           string
		wantErr        *core.Error
	}{
		{name: "no IDs"},
		{name: "blank prefixes are skipped", idPrefixes: []string{"", "APP", ""}, want: "APP"},
		{name: "IDs that agree", explicitPrefix: "APP", idPrefixes: []string{"APP", "APP"}, want: "APP"},
		{
			name:           "ID that disagrees with the explicit prefix",
			explicitPrefix: "APP",
			idPrefixes:     []string{"APP", "OTHER"},
			wantErr: &core.Error{
				Category: core.CategoryPrefixMismatch,
				Reason:   "id_prefix_mismatch",
				Title:    "Prefix mismatch",
				Detail:   `ID prefix "OTHER" does not match expected prefix "APP"`,
				Context:  &core.ErrorContext{ExpectedPrefix: "APP", ActualPrefix: "OTHER"},
			},
		},
		{
			name:       "IDs that disagree with each other",
			idPrefixes: []string{"APP", "OTHER"},
			wantErr: &core.Error{
				Category: core.CategoryPrefixMismatch,
				Reason:   "mixed_id_prefixes",
				Title:    "Mixed ID prefixes",
				Detail:   `supplied IDs mix prefixes "APP" and "OTHER"`,
				Context:  &core.ErrorContext{ExpectedPrefix: "APP", ActualPrefix: "OTHER"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.InferPrefixFromIDs(tc.explicitPrefix, tc.idPrefixes)

			// Then
			requireError(t, tc.wantErr, err)
			if got != tc.want {
				t.Fatalf("expected prefix %q, got %q", tc.want, got)
			}
		})
	}
}

func TestCheckWorkspacePrefix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		opts    core.DiscoveryOptions
		wantErr *core.Error
	}{
		{name: "nothing to compare"},
		{name: "everything agrees", opts: core.DiscoveryOptions{ExplicitPrefix: "APP", IDPrefixes: []string{"", "APP"}}},
		{
			name: "explicit prefix disagrees, and is reported before the IDs",
			opts: core.DiscoveryOptions{ExplicitPrefix: "OTHER", IDPrefixes: []string{"THIRD"}},
			wantErr: &core.Error{
				Category: core.CategoryPrefixMismatch,
				Reason:   "workspace_prefix_mismatch",
				Title:    "Prefix mismatch",
				Detail:   `workspace prefix "APP" does not match expected prefix "OTHER"`,
				Context:  &core.ErrorContext{ExpectedPrefix: "OTHER", ActualPrefix: "APP"},
			},
		},
		{
			name: "ID disagrees",
			opts: core.DiscoveryOptions{IDPrefixes: []string{"APP", "OTHER"}},
			wantErr: &core.Error{
				Category: core.CategoryPrefixMismatch,
				Reason:   "workspace_prefix_mismatch",
				Title:    "Prefix mismatch",
				Detail:   `ID prefix "OTHER" does not match workspace prefix "APP"`,
				Context:  &core.ErrorContext{ExpectedPrefix: "APP", ActualPrefix: "OTHER"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			err := core.CheckWorkspacePrefix(tc.opts, "APP")

			// Then
			requireError(t, tc.wantErr, err)
		})
	}
}

func TestSharedErrors_DescribeTheFailure(t *testing.T) {
	t.Parallel()

	cause := errors.New("device not ready")
	cases := []struct {
		name string
		got  error
		want *core.Error
	}{
		{"workspace not found at a path", core.NewWorkspaceNotFoundError("/repo/.np"), &core.Error{
			Category: core.CategoryNotFound,
			Reason:   "workspace_not_found",
			Title:    "Workspace not found",
			Detail:   "no .np workspace found at /repo/.np",
		}},
		{"no matching workspace", core.NewNoMatchingWorkspaceError(), &core.Error{
			Category: core.CategoryNotFound,
			Reason:   "workspace_not_found",
			Title:    "Workspace not found",
			Detail:   "no matching .np workspace found",
		}},
		{"workspace already exists", core.NewWorkspaceAlreadyExistsError("/repo/.np"), &core.Error{
			Category: core.CategoryAlreadyExists,
			Reason:   "workspace_already_exists",
			Title:    "Workspace already exists",
			Detail:   "workspace already initialized at /repo/.np",
		}},
		{"bundle file not found", core.NewBundleFileNotFoundError("/repo/a.npb"), &core.Error{
			Category: core.CategoryNotFound,
			Reason:   "file_not_found",
			Title:    "Bundle file not found",
			Detail:   `bundle file "/repo/a.npb" does not exist`,
		}},
		{"I/O error", core.NewIOError("read stdin", cause), &core.Error{
			Category:    core.CategoryStorageError,
			Reason:      "io_error",
			Title:       "I/O error",
			Detail:      "read stdin: device not ready",
			StorageKind: core.StorageIOError,
			Cause:       cause,
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireError(t, tc.want, tc.got)
		})
	}
}

// requireError fails the test unless err is exactly want, or is nil when want is nil.
func requireError(t *testing.T, want *core.Error, err error) {
	t.Helper()
	if want == nil {
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		return
	}
	got := *asRefusal(t, err)
	if !errors.Is(got.Cause, want.Cause) {
		t.Fatalf("expected cause %v, got %v", want.Cause, got.Cause)
	}
	wantWithoutCause := *want
	got.Cause, wantWithoutCause.Cause = nil, nil
	requireSame(t, "error without its cause", wantWithoutCause, got)
}
