package core_test

import (
	"errors"
	"math"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestAdvanceLocal_WallClockBounds(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		cur     crdt.HLC
		nowMS   int64
		want    crdt.HLC
		wantErr bool
	}{
		{
			name:  "at_epoch_zero_same_physical_increments_counter",
			cur:   crdt.HLC{PhysicalMS: 0, LogicalCounter: 0},
			nowMS: 0,
			want:  crdt.HLC{PhysicalMS: 0, LogicalCounter: 1},
		},
		{
			name:    "below_epoch_zero_rejected",
			cur:     crdt.HLC{PhysicalMS: 0, LogicalCounter: 0},
			nowMS:   -1,
			wantErr: true,
		},
		{
			name:  "at_supported_ceiling_accepted",
			cur:   crdt.HLC{PhysicalMS: 0, LogicalCounter: 0},
			nowMS: core.MaxSupportedTimestampMS,
			want:  crdt.HLC{PhysicalMS: uint64(core.MaxSupportedTimestampMS), LogicalCounter: 0},
		},
		{
			name:    "one_ms_past_supported_ceiling_rejected",
			cur:     crdt.HLC{PhysicalMS: 0, LogicalCounter: 0},
			nowMS:   core.MaxSupportedTimestampMS + 1,
			wantErr: true,
		},
		{
			name:  "prior_hlc_at_supported_ceiling_increments_counter",
			cur:   crdt.HLC{PhysicalMS: uint64(core.MaxSupportedTimestampMS), LogicalCounter: 0},
			nowMS: core.MaxSupportedTimestampMS,
			want:  crdt.HLC{PhysicalMS: uint64(core.MaxSupportedTimestampMS), LogicalCounter: 1},
		},
		{
			name:    "prior_hlc_one_ms_past_supported_ceiling_rejected",
			cur:     crdt.HLC{PhysicalMS: uint64(core.MaxSupportedTimestampMS) + 1, LogicalCounter: 0},
			nowMS:   1000,
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.AdvanceLocal(tc.cur, tc.nowMS)

			// Then
			if tc.wantErr {
				ce, ok := errors.AsType[*core.Error](err)
				if !ok {
					t.Fatalf("expected *core.Error, got %v", err)
				}
				if ce.Category != core.CategoryStorageError {
					t.Fatalf("Category = %v, want %v", ce.Category, core.CategoryStorageError)
				}
				if ce.StorageKind != core.StorageIOError {
					t.Fatalf("StorageKind = %v, want %v", ce.StorageKind, core.StorageIOError)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("HLC = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestAdvanceLocal_MonotonicityAndLogicalCounterBounds(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		cur     crdt.HLC
		nowMS   int64
		want    crdt.HLC
		wantErr bool
	}{
		{
			name:  "wall_clock_advances_resets_logical_counter",
			cur:   crdt.HLC{PhysicalMS: 5000, LogicalCounter: 7},
			nowMS: 5001,
			want:  crdt.HLC{PhysicalMS: 5001, LogicalCounter: 0},
		},
		{
			name:  "wall_clock_equal_increments_logical_counter",
			cur:   crdt.HLC{PhysicalMS: 5000, LogicalCounter: 7},
			nowMS: 5000,
			want:  crdt.HLC{PhysicalMS: 5000, LogicalCounter: 8},
		},
		{
			name:  "wall_clock_regressed_preserves_physical_and_increments_counter",
			cur:   crdt.HLC{PhysicalMS: 5000, LogicalCounter: 7},
			nowMS: 4000,
			want:  crdt.HLC{PhysicalMS: 5000, LogicalCounter: 8},
		},
		{
			name:  "logical_counter_one_below_max_advances_to_max",
			cur:   crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint - 1},
			nowMS: 5000,
			want:  crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint},
		},
		{
			name:    "logical_counter_at_max_with_same_wall_clock_overflows",
			cur:     crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint},
			nowMS:   5000,
			wantErr: true,
		},
		{
			name:    "logical_counter_at_max_with_regressed_wall_clock_overflows",
			cur:     crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint},
			nowMS:   4999,
			wantErr: true,
		},
		{
			name:  "logical_counter_at_max_resets_when_wall_clock_advances",
			cur:   crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint},
			nowMS: 5001,
			want:  crdt.HLC{PhysicalMS: 5001, LogicalCounter: 0},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.AdvanceLocal(tc.cur, tc.nowMS)

			// Then
			if tc.wantErr {
				ce, ok := errors.AsType[*core.Error](err)
				if !ok {
					t.Fatalf("expected *core.Error, got %v", err)
				}
				if ce.Category != core.CategoryStorageError {
					t.Fatalf("Category = %v, want %v", ce.Category, core.CategoryStorageError)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("HLC = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestValidateAndAdvanceRemote_LocalClockAndToleranceValidation(t *testing.T) {
	t.Parallel()

	cur := crdt.HLC{PhysicalMS: 1000, LogicalCounter: 2}

	cases := []struct {
		name             string
		nowMS            int64
		toleranceSeconds int64
		wantCat          core.Category
		wantReason       string
	}{
		{
			name:             "negative_local_clock_rejected_as_storage_error",
			nowMS:            -1,
			toleranceSeconds: 60,
			wantCat:          core.CategoryStorageError,
			wantReason:       "io_error",
		},
		{
			name:             "local_clock_past_ceiling_rejected_as_storage_error",
			nowMS:            core.MaxSupportedTimestampMS + 1,
			toleranceSeconds: 60,
			wantCat:          core.CategoryStorageError,
			wantReason:       "io_error",
		},
		{
			name:             "negative_tolerance_rejected_as_validation_error",
			nowMS:            2000,
			toleranceSeconds: -1,
			wantCat:          core.CategoryValidationError,
			wantReason:       "invalid_value",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.ValidateAndAdvanceRemote(cur, tc.nowMS, nil, tc.toleranceSeconds)

			// Then
			ce, ok := errors.AsType[*core.Error](err)
			if !ok {
				t.Fatalf("expected *core.Error, got %v", err)
			}
			if ce.Category != tc.wantCat {
				t.Fatalf("Category = %v, want %v", ce.Category, tc.wantCat)
			}
			if ce.Reason != tc.wantReason {
				t.Fatalf("Reason = %q, want %q", ce.Reason, tc.wantReason)
			}
			if got != cur {
				t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
			}
		})
	}
}

func TestValidateAndAdvanceRemote_ClockSkewBoundaries(t *testing.T) {
	t.Parallel()

	const nowMS int64 = 1_700_000_000_000
	cur := crdt.HLC{PhysicalMS: uint64(nowMS - 5000), LogicalCounter: 3}

	t.Run("zero_tolerance_at_now_accepted", func(t *testing.T) {
		t.Parallel()
		// Given
		incoming := []crdt.Operation{{
			OpID:       "op-at-now",
			HLC:        crdt.HLC{PhysicalMS: uint64(nowMS), LogicalCounter: 4},
			WallTimeMS: uint64(nowMS),
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 0)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: uint64(nowMS), LogicalCounter: 4}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})

	t.Run("zero_tolerance_one_ms_ahead_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		incoming := []crdt.Operation{{
			OpID:       "op-1ms-ahead",
			HLC:        crdt.HLC{PhysicalMS: uint64(nowMS) + 1, LogicalCounter: 0},
			WallTimeMS: uint64(nowMS),
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 0)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Category != core.CategoryValidationError || ce.Reason != "clock_skew_exceeded" {
			t.Fatalf("got (%v, %q), want (validation_error, clock_skew_exceeded)", ce.Category, ce.Reason)
		}
		if ce.Context == nil || ce.Context.OpID != "op-1ms-ahead" {
			t.Fatalf("Context = %+v, want OpID %q", ce.Context, "op-1ms-ahead")
		}
		if ce.Context.AheadSeconds == nil || *ce.Context.AheadSeconds != 1 {
			t.Fatalf("AheadSeconds = %v, want 1", ce.Context.AheadSeconds)
		}
		if ce.Context.ToleranceSeconds == nil || *ce.Context.ToleranceSeconds != 0 {
			t.Fatalf("ToleranceSeconds = %v, want 0", ce.Context.ToleranceSeconds)
		}
		if got != cur {
			t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
		}
	})

	t.Run("furthest_operation_reported_in_any_order", func(t *testing.T) {
		t.Parallel()
		// Given
		incoming := []crdt.Operation{
			{OpID: "op-near", HLC: crdt.HLC{PhysicalMS: uint64(nowMS) + 120_000}, WallTimeMS: uint64(nowMS)},
			{OpID: "op-furthest", HLC: crdt.HLC{PhysicalMS: uint64(nowMS) + 7_200_000}, WallTimeMS: uint64(nowMS)},
			{OpID: "op-middle", HLC: crdt.HLC{PhysicalMS: uint64(nowMS) + 600_000}, WallTimeMS: uint64(nowMS)},
		}

		// When
		_, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 60)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Context == nil || ce.Context.OpID != "op-furthest" {
			t.Fatalf("Context = %+v, want OpID %q", ce.Context, "op-furthest")
		}
		if ce.Context.AheadSeconds == nil || *ce.Context.AheadSeconds != 7200 {
			t.Fatalf("AheadSeconds = %v, want 7200", ce.Context.AheadSeconds)
		}
	})

	t.Run("positive_tolerance_exact_limit_accepted", func(t *testing.T) {
		t.Parallel()
		// Given
		const tol int64 = 60
		incoming := []crdt.Operation{{
			OpID:       "op-at-limit",
			HLC:        crdt.HLC{PhysicalMS: uint64(nowMS) + 60_000, LogicalCounter: 2},
			WallTimeMS: uint64(nowMS),
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, tol)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: uint64(nowMS) + 60_000, LogicalCounter: 2}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})

	t.Run("positive_tolerance_one_ms_past_limit_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		const tol int64 = 60
		incoming := []crdt.Operation{{
			OpID:       "op-past-limit",
			HLC:        crdt.HLC{PhysicalMS: uint64(nowMS) + 60_001, LogicalCounter: 0},
			WallTimeMS: uint64(nowMS),
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, tol)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Category != core.CategoryValidationError || ce.Reason != "clock_skew_exceeded" {
			t.Fatalf("got (%v, %q), want (validation_error, clock_skew_exceeded)", ce.Category, ce.Reason)
		}
		if ce.Context == nil || ce.Context.OpID != "op-past-limit" {
			t.Fatalf("Context = %+v, want OpID %q", ce.Context, "op-past-limit")
		}
		if ce.Context.AheadSeconds == nil || *ce.Context.AheadSeconds != 61 {
			t.Fatalf("AheadSeconds = %v, want 61", ce.Context.AheadSeconds)
		}
		if ce.Context.ToleranceSeconds == nil || *ce.Context.ToleranceSeconds != tol {
			t.Fatalf("ToleranceSeconds = %v, want %d", ce.Context.ToleranceSeconds, tol)
		}
		if got != cur {
			t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
		}
	})

	t.Run("wall_time_ahead_of_skew_tolerance_but_within_ceiling_accepted", func(t *testing.T) {
		t.Parallel()
		// Given: NP-CMD-BUNDLE-004/005 checks clock skew against hlc.physical_ms, not wall_time_ms.
		incoming := []crdt.Operation{{
			OpID:       "op-future-wall-time",
			HLC:        crdt.HLC{PhysicalMS: uint64(nowMS), LogicalCounter: 0},
			WallTimeMS: uint64(nowMS) + 300_000,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 60)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: uint64(nowMS), LogicalCounter: 0}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})
}

func TestValidateAndAdvanceRemote_TimestampCeilingBoundaries(t *testing.T) {
	t.Parallel()

	const ceiling = uint64(core.MaxSupportedTimestampMS)
	cur := crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0}

	t.Run("at_ceiling_accepted", func(t *testing.T) {
		t.Parallel()
		// Given
		incoming := []crdt.Operation{{
			OpID:       "op-at-ceiling",
			HLC:        crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 1},
			WallTimeMS: ceiling,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, core.MaxSupportedTimestampMS, incoming, 0)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 1}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})

	t.Run("tolerance_window_clamped_at_ceiling_accepts_ceiling", func(t *testing.T) {
		t.Parallel()
		// Given: nowMS + 60_000 exceeds MaxSupportedTimestampMS, so limit clamps to MaxSupportedTimestampMS.
		nowMS := core.MaxSupportedTimestampMS - 10_000
		incoming := []crdt.Operation{{
			OpID:       "op-clamped-ceiling",
			HLC:        crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0},
			WallTimeMS: ceiling,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 60)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})

	t.Run("wall_time_one_ms_past_ceiling_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		incoming := []crdt.Operation{{
			OpID:       "op-wall-past-ceiling",
			HLC:        crdt.HLC{PhysicalMS: 2000, LogicalCounter: 0},
			WallTimeMS: ceiling + 1,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, 2000, incoming, 60)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Category != core.CategoryValidationError || ce.Reason != "timestamp_out_of_range" {
			t.Fatalf("got (%v, %q), want (validation_error, timestamp_out_of_range)", ce.Category, ce.Reason)
		}
		if got != cur {
			t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
		}
	})

	t.Run("physical_ms_one_ms_past_ceiling_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		nowMS := core.MaxSupportedTimestampMS - 10_000
		incoming := []crdt.Operation{{
			OpID:       "op-hlc-past-ceiling",
			HLC:        crdt.HLC{PhysicalMS: ceiling + 1, LogicalCounter: 0},
			WallTimeMS: uint64(nowMS),
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 60)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Category != core.CategoryValidationError || ce.Reason != "timestamp_out_of_range" {
			t.Fatalf("got (%v, %q), want (validation_error, timestamp_out_of_range)", ce.Category, ce.Reason)
		}
		if got != cur {
			t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
		}
	})

	for name, pastCeiling := range map[string]crdt.Operation{
		"wall_time_ms": {OpID: "op-past-ceiling", HLC: crdt.HLC{PhysicalMS: 700_000}, WallTimeMS: ceiling + 1},
		"physical_ms":  {OpID: "op-past-ceiling", HLC: crdt.HLC{PhysicalMS: ceiling + 1}, WallTimeMS: 1000},
	} {
		t.Run(name+"_past_ceiling_reported_over_earlier_clock_skew", func(t *testing.T) {
			t.Parallel()
			// Given
			incoming := []crdt.Operation{
				{OpID: "op-past-tolerance", HLC: crdt.HLC{PhysicalMS: 600_000}, WallTimeMS: 1000},
				pastCeiling,
			}

			// When
			_, err := core.ValidateAndAdvanceRemote(cur, 1000, incoming, 60)

			// Then
			ce, ok := errors.AsType[*core.Error](err)
			if !ok {
				t.Fatalf("expected *core.Error, got %v", err)
			}
			if ce.Category != core.CategoryValidationError || ce.Reason != "timestamp_out_of_range" {
				t.Fatalf("got (%v, %q), want (validation_error, timestamp_out_of_range)", ce.Category, ce.Reason)
			}
		})
	}

	t.Run("prior_hlc_one_ms_past_ceiling_with_nonempty_incoming_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		badCur := crdt.HLC{PhysicalMS: ceiling + 1, LogicalCounter: 0}
		incoming := []crdt.Operation{{
			OpID:       "op-normal",
			HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
			WallTimeMS: 1000,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(badCur, 1000, incoming, 60)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Category != core.CategoryValidationError || ce.Reason != "timestamp_out_of_range" {
			t.Fatalf("got (%v, %q), want (validation_error, timestamp_out_of_range)", ce.Category, ce.Reason)
		}
		if got != badCur {
			t.Fatalf("returned HLC = %+v, want unchanged %+v", got, badCur)
		}
	})

	t.Run("tolerance_at_exact_remaining_headroom_boundary_is_exact", func(t *testing.T) {
		t.Parallel()
		// Given: 1001 ms before ceiling, 1 second of tolerance reaches ceiling - 1 ms.
		nowMS := core.MaxSupportedTimestampMS - 1_001
		incoming := []crdt.Operation{{
			OpID:       "op-at-ceiling",
			HLC:        crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0},
			WallTimeMS: uint64(nowMS),
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 1)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Category != core.CategoryValidationError || ce.Reason != "clock_skew_exceeded" {
			t.Fatalf("got (%v, %q), want (validation_error, clock_skew_exceeded)", ce.Category, ce.Reason)
		}
		if got != cur {
			t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
		}
	})

	t.Run("tolerance_reaching_exact_ceiling_headroom_accepts_ceiling", func(t *testing.T) {
		t.Parallel()
		// Given: exactly 1000 ms before ceiling, 1 second of tolerance reaches ceiling.
		nowMS := core.MaxSupportedTimestampMS - 1_000
		incoming := []crdt.Operation{{
			OpID:       "op-at-ceiling",
			HLC:        crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0},
			WallTimeMS: uint64(nowMS),
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 1)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})

	t.Run("tolerance_one_second_past_remaining_headroom_clamps_to_ceiling", func(t *testing.T) {
		t.Parallel()
		// Given: 1999 ms before ceiling, whole-second headroom is 1, so tolerance 2 exceeds ceiling.
		nowMS := core.MaxSupportedTimestampMS - 1_999
		incoming := []crdt.Operation{{
			OpID:       "op-at-ceiling",
			HLC:        crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0},
			WallTimeMS: uint64(nowMS),
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, 2)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})

	largeTolerances := []struct {
		name      string
		tolerance int64
	}{
		{name: "last_mul_non_wrapping_18446744073709551", tolerance: 18446744073709551},
		{name: "first_mul_wrapping_18446744073709552", tolerance: 18446744073709552},
		{name: "max_int64_9223372036854775807", tolerance: math.MaxInt64},
	}

	for _, tc := range largeTolerances {
		t.Run("large_tolerance_accepts_future_operation/"+tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			const nowMS int64 = 1_700_000_000_000
			futureMS := uint64(nowMS) + 5_000
			incoming := []crdt.Operation{{
				OpID:       "op-5s-ahead",
				HLC:        crdt.HLC{PhysicalMS: futureMS, LogicalCounter: 1},
				WallTimeMS: uint64(nowMS),
			}}

			// When
			got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, tc.tolerance)
			// Then
			if err != nil {
				t.Fatalf("unexpected error for tolerance %d: %v", tc.tolerance, err)
			}
			want := crdt.HLC{PhysicalMS: futureMS, LogicalCounter: 1}
			if got != want {
				t.Fatalf("HLC = %+v, want %+v", got, want)
			}
		})

		t.Run("large_tolerance_accepts_operation_at_ceiling/"+tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			const nowMS int64 = 1_700_000_000_000
			incoming := []crdt.Operation{{
				OpID:       "op-at-ceiling",
				HLC:        crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0},
				WallTimeMS: ceiling,
			}}

			// When
			got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, tc.tolerance)
			// Then
			if err != nil {
				t.Fatalf("unexpected error for tolerance %d: %v", tc.tolerance, err)
			}
			want := crdt.HLC{PhysicalMS: ceiling, LogicalCounter: 0}
			if got != want {
				t.Fatalf("HLC = %+v, want %+v", got, want)
			}
		})

		t.Run("large_tolerance_rejects_physical_ms_past_ceiling/"+tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			const nowMS int64 = 1_700_000_000_000
			incoming := []crdt.Operation{{
				OpID:       "op-hlc-past-ceiling",
				HLC:        crdt.HLC{PhysicalMS: ceiling + 1, LogicalCounter: 0},
				WallTimeMS: uint64(nowMS),
			}}

			// When
			got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, tc.tolerance)

			// Then
			ce, ok := errors.AsType[*core.Error](err)
			if !ok {
				t.Fatalf("expected *core.Error, got %v", err)
			}
			if ce.Category != core.CategoryValidationError || ce.Reason != "timestamp_out_of_range" {
				t.Fatalf("got (%v, %q), want (validation_error, timestamp_out_of_range)", ce.Category, ce.Reason)
			}
			if got != cur {
				t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
			}
		})

		t.Run("large_tolerance_rejects_wall_time_past_ceiling/"+tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			const nowMS int64 = 1_700_000_000_000
			incoming := []crdt.Operation{{
				OpID:       "op-wall-past-ceiling",
				HLC:        crdt.HLC{PhysicalMS: uint64(nowMS), LogicalCounter: 0},
				WallTimeMS: ceiling + 1,
			}}

			// When
			got, err := core.ValidateAndAdvanceRemote(cur, nowMS, incoming, tc.tolerance)

			// Then
			ce, ok := errors.AsType[*core.Error](err)
			if !ok {
				t.Fatalf("expected *core.Error, got %v", err)
			}
			if ce.Category != core.CategoryValidationError || ce.Reason != "timestamp_out_of_range" {
				t.Fatalf("got (%v, %q), want (validation_error, timestamp_out_of_range)", ce.Category, ce.Reason)
			}
			if got != cur {
				t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
			}
		})
	}
}

func TestValidateAndAdvanceRemote_EmptyIncomingAndLogicalCounterBounds(t *testing.T) {
	t.Parallel()

	t.Run("empty_incoming_leaves_hlc_unchanged_even_at_max_counter", func(t *testing.T) {
		t.Parallel()
		// Given
		cur := crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, 9000, nil, 60)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != cur {
			t.Fatalf("HLC = %+v, want unchanged %+v", got, cur)
		}
	})

	t.Run("wall_clock_ahead_of_max_hlc_resets_counter_even_when_incoming_at_max", func(t *testing.T) {
		t.Parallel()
		// Given
		cur := crdt.HLC{PhysicalMS: 4000, LogicalCounter: 10}
		incoming := []crdt.Operation{{
			OpID:       "op-max-counter-old-ms",
			HLC:        crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint},
			WallTimeMS: 5000,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, 5001, incoming, 60)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: 5001, LogicalCounter: 0}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})

	t.Run("incoming_counter_one_below_max_at_now_accepted", func(t *testing.T) {
		t.Parallel()
		// Given
		cur := crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0}
		incoming := []crdt.Operation{{
			OpID:       "op-near-max",
			HLC:        crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint - 1},
			WallTimeMS: 5000,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, 5000, incoming, 60)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint - 1}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})

	t.Run("incoming_counter_at_max_with_physical_at_now_rejected_as_overflow", func(t *testing.T) {
		t.Parallel()
		// Given
		cur := crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0}
		incoming := []crdt.Operation{{
			OpID:       "op-at-max",
			HLC:        crdt.HLC{PhysicalMS: 5000, LogicalCounter: crdt.MaxSafeUint},
			WallTimeMS: 5000,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, 5000, incoming, 60)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Category != core.CategoryValidationError || ce.Reason != "hlc_overflow" {
			t.Fatalf("got (%v, %q), want (validation_error, hlc_overflow)", ce.Category, ce.Reason)
		}
		if got != cur {
			t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
		}
	})

	t.Run("local_hlc_counter_at_max_with_smaller_nonempty_incoming_rejected_as_overflow", func(t *testing.T) {
		t.Parallel()
		// Given
		cur := crdt.HLC{PhysicalMS: 6000, LogicalCounter: crdt.MaxSafeUint}
		incoming := []crdt.Operation{{
			OpID:       "op-older",
			HLC:        crdt.HLC{PhysicalMS: 4000, LogicalCounter: 1},
			WallTimeMS: 4000,
		}}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, 5000, incoming, 60)

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			t.Fatalf("expected *core.Error, got %v", err)
		}
		if ce.Category != core.CategoryValidationError || ce.Reason != "hlc_overflow" {
			t.Fatalf("got (%v, %q), want (validation_error, hlc_overflow)", ce.Category, ce.Reason)
		}
		if got != cur {
			t.Fatalf("returned HLC = %+v, want unchanged %+v", got, cur)
		}
	})

	t.Run("selects_maximum_hlc_across_cur_and_multiple_incoming_ops", func(t *testing.T) {
		t.Parallel()
		// Given
		cur := crdt.HLC{PhysicalMS: 6000, LogicalCounter: 2}
		incoming := []crdt.Operation{
			{OpID: "op-1", HLC: crdt.HLC{PhysicalMS: 6000, LogicalCounter: 5}, WallTimeMS: 5000},
			{OpID: "op-2", HLC: crdt.HLC{PhysicalMS: 6000, LogicalCounter: 3}, WallTimeMS: 5000},
			{OpID: "op-3", HLC: crdt.HLC{PhysicalMS: 5999, LogicalCounter: 99}, WallTimeMS: 5000},
		}

		// When
		got, err := core.ValidateAndAdvanceRemote(cur, 5000, incoming, 60)
		// Then
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := crdt.HLC{PhysicalMS: 6000, LogicalCounter: 5}
		if got != want {
			t.Fatalf("HLC = %+v, want %+v", got, want)
		}
	})
}
