package interrupt

import (
	"context"
	"strings"
	"testing"
)

func TestWriter_AfterCancellation_DiscardsOutputWithoutAnError(t *testing.T) {
	t.Parallel()

	// Given
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var output strings.Builder
	writer := NewWriter(ctx, &output)

	// When
	beforeCount, beforeErr := writer.Write([]byte("before"))
	cancel()
	afterCount, afterErr := writer.Write([]byte("after"))

	// Then
	if beforeCount != len("before") || beforeErr != nil || afterCount != len("after") || afterErr != nil {
		t.Errorf("writes returned (%d, %v) and (%d, %v)", beforeCount, beforeErr, afterCount, afterErr)
	}
	if output.String() != "before" {
		t.Errorf("output = %q, want %q", output.String(), "before")
	}
}
