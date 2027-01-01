package core

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// damagedInspector reports a workspace whose damage has recovery steps.
type damagedInspector struct{}

func (damagedInspector) InspectWorkspace(_ context.Context, _ DiscoveryOptions, fn func(IntegrityReport, ReadSession) error) error {
	return fn(IntegrityReport{WorkspacePath: "/repo/.np", MetadataFailed: true}, nil)
}

// No command reaches translateRecoveryErr in these modes, so the test calls it directly.
func TestService_TranslateRecoveryErr_GivesRecoveryStepsOnlyInNitpicking(t *testing.T) {
	t.Parallel()

	const nitHint = "Run nit workspace doctor to inspect workspace integrity."

	for _, tc := range []struct {
		name              string
		mode              ClientMode
		wantRecoverySteps bool
	}{
		{"nitpicking", ModeNitpicking, true},
		{"nit", ModeNit, false},
		{"unspecified", ModeUnspecified, false},
	} {
		for _, kind := range []StorageFailureKind{StorageWorkspaceTampered, StorageWorkspaceCorrupt} {
			t.Run(tc.name+"/"+kind.Reason(), func(t *testing.T) {
				t.Parallel()

				// Given
				svc := &Service{inspector: damagedInspector{}}
				damage := &StorageError{Kind: kind, Message: "damaged replica"}

				// When
				err := svc.translateRecoveryErr(t.Context(), tc.mode, DiscoveryOptions{}, damage)

				// Then
				got, ok := errors.AsType[*Error](err)
				if !ok || got.StorageKind != kind {
					t.Fatalf("expected a %s error, got %v", kind.Reason(), err)
				}
				if tc.wantRecoverySteps {
					if !strings.Contains(got.Hint, "nitpicking bundle restore") {
						t.Fatalf("expected recovery steps, got hint %q", got.Hint)
					}
					return
				}
				if got.Hint != nitHint {
					t.Fatalf("expected hint %q, got %q", nitHint, got.Hint)
				}
				if text := strings.ToLower(got.Title + " " + got.Detail); strings.Contains(text, "nitpicking") {
					t.Fatalf("the error must not name nitpicking: %q", text)
				}
			})
		}
	}
}
