//go:build boundary

package sqlite

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
)

// TestStore_OpenMatching_WorkspaceChangedBeforeTheLock_ReturnsTheNewState changes the workspace
// inside the first prefix comparison, which runs after the probe and before the write lock.
func TestStore_OpenMatching_WorkspaceChangedBeforeTheLock_ReturnsTheNewState(t *testing.T) {
	removeWorkspace := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Rename(filepath.Join(dir, ".np"), filepath.Join(dir, "moved")); err != nil {
			t.Fatalf("given move workspace: %v", err)
		}
	}
	cases := []struct {
		name   string
		change func(t *testing.T, store *Store, dir string)
		want   *core.WorkspaceInfo // nil if no workspace is left

		wantMatched bool
	}{
		{
			name: "reset",
			change: func(t *testing.T, store *Store, dir string) {
				t.Helper()
				if _, err := store.Reset(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, "rep-reset", bytes.Repeat([]byte{2}, saltByteLength)); err != nil {
					t.Fatalf("given reset: %v", err)
				}
			},
			want: &core.WorkspaceInfo{Prefix: "APP", ReplicaID: "rep-reset"},

			wantMatched: true,
		},
		{
			name: "replaced by a workspace with another prefix",
			change: func(t *testing.T, store *Store, dir string) {
				t.Helper()
				removeWorkspace(t, dir)
				if _, err := store.InitWorkspace(t.Context(), dir, "OTHER", "rep-other", bytes.Repeat([]byte{3}, saltByteLength)); err != nil {
					t.Fatalf("given replacement workspace: %v", err)
				}
			},
			want: &core.WorkspaceInfo{Prefix: "OTHER", ReplicaID: "rep-other"},
		},
		{
			name: "removed",
			change: func(t *testing.T, _ *Store, dir string) {
				t.Helper()
				removeWorkspace(t, dir)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			dir := t.TempDir()
			store := NewStore()
			info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", bytes.Repeat([]byte{1}, saltByteLength))
			if err != nil {
				t.Fatalf("given InitWorkspace: %v", err)
			}
			changed := false
			matches := func(prefix string) bool {
				if !changed {
					changed = true
					tc.change(t, store, dir)
				}
				return prefix == "APP"
			}

			// When
			ow, gotMatched, gotErr := store.openMatching(t.Context(), info.Path, false, false, matches)
			defer ow.rollbackAndClose()

			// Then
			if gotErr != nil {
				t.Fatalf("expected no error, got %v", gotErr)
			}
			if gotMatched != tc.wantMatched {
				t.Errorf("expected matched=%t, got %t", tc.wantMatched, gotMatched)
			}
			if tc.want == nil {
				if ow != nil {
					t.Fatalf("expected no workspace, got %+v", ow.info)
				}
				return
			}
			if ow == nil {
				t.Fatal("expected a workspace, got none")
			}
			if ow.info.Prefix != tc.want.Prefix || ow.info.ReplicaID != tc.want.ReplicaID {
				t.Errorf("expected prefix %q and replica %q, got %+v", tc.want.Prefix, tc.want.ReplicaID, ow.info)
			}
		})
	}
}
