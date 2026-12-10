//go:build boundary

package wallclock_test

import (
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/wallclock"
)

func TestClock_Now_ReturnsUTCWithinTolerance(t *testing.T) {
	// Given
	clk := wallclock.Clock{}
	before := time.Now().UTC()

	// When
	got := clk.Now()

	// Then
	after := time.Now().UTC()
	if got.Location() != time.UTC {
		t.Fatalf("Now().Location() = %v, want UTC", got.Location())
	}
	if got.Before(before.Add(-time.Second)) || got.After(after.Add(time.Second)) {
		t.Fatalf("Now() = %v outside [%v, %v]", got, before, after)
	}
}
