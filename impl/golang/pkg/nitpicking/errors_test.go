package nitpicking

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestError_CategoryAndFormatting_PreservesContext(t *testing.T) {
	t.Parallel()

	// Given
	cause := errors.New("underlying io error")
	err := &Error{
		Category:       ErrCategoryPrefixMismatch,
		Message:        "ticket prefix does not match workspace",
		Field:          "ticket_id",
		TicketIDs:      []string{"OTHER-00001"},
		ExpectedPrefix: "PRJ",
		ActualPrefix:   "OTHER",
		Cause:          cause,
	}

	// When
	gotCat, ok := CategoryOf(err)
	gotMatch := HasCategory(err, ErrCategoryPrefixMismatch)
	gotMismatch := HasCategory(err, ErrCategoryNotFound)
	gotUnwrap := errors.Unwrap(err)
	gotStr := err.Error()

	// Then
	if !ok || gotCat != ErrCategoryPrefixMismatch {
		t.Fatalf("CategoryOf() = (%q, %v), want (%q, true)", gotCat, ok, ErrCategoryPrefixMismatch)
	}
	if !gotMatch {
		t.Fatalf("HasCategory(prefix_mismatch) = false, want true")
	}
	if gotMismatch {
		t.Fatalf("HasCategory(not_found) = true, want false")
	}
	if !errors.Is(gotUnwrap, cause) {
		t.Fatalf("Unwrap() = %v, want %v", gotUnwrap, cause)
	}
	if diff := cmp.Diff("prefix_mismatch: ticket prefix does not match workspace", gotStr); diff != "" {
		t.Fatalf("Error() mismatch (-want +got):\n%s", diff)
	}
}

func TestCategoryOf_NonDomainError_ReturnsFalse(t *testing.T) {
	t.Parallel()

	// Given
	err := errors.New("plain error")

	// When
	gotCat, ok := CategoryOf(err)

	// Then
	if ok || gotCat != "" {
		t.Fatalf("CategoryOf() = (%q, %v), want (\"\", false)", gotCat, ok)
	}
}
