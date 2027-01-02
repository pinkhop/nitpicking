package core

import (
	"fmt"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// validateWallClock returns a local clock reading as an unsigned timestamp. It rejects a
// reading that cannot be stored as one (NP-TYPES-005).
func validateWallClock(nowMS int64) (uint64, error) {
	if nowMS < 0 || nowMS > MaxSupportedTimestampMS {
		return 0, TranslateStorageError(&StorageError{
			Kind:    StorageIOError,
			Message: fmt.Sprintf("local wall clock %d ms is outside supported range 0..%d", nowMS, MaxSupportedTimestampMS),
		})
	}
	return uint64(nowMS), nil
}

// AdvanceLocal advances the workspace HLC for a local write operation (NP-WRITES-001, 37_IMPLEMENTATION_APPROACHES).
func AdvanceLocal(cur crdt.HLC, nowMS int64) (crdt.HLC, error) {
	nowU, err := validateWallClock(nowMS)
	if err != nil {
		return crdt.HLC{}, err
	}
	if cur.PhysicalMS > uint64(MaxSupportedTimestampMS) {
		return crdt.HLC{}, TranslateStorageError(&StorageError{
			Kind:    StorageIOError,
			Message: fmt.Sprintf("workspace HLC physical_ms %d exceeds supported ceiling %d", cur.PhysicalMS, MaxSupportedTimestampMS),
		})
	}
	if nowU > cur.PhysicalMS {
		return crdt.HLC{PhysicalMS: nowU, LogicalCounter: 0}, nil
	}
	if cur.LogicalCounter >= crdt.MaxSafeUint {
		return crdt.HLC{}, TranslateStorageError(&StorageError{
			Kind:    StorageIOError,
			Message: "local HLC logical_counter overflow",
		})
	}
	return crdt.HLC{PhysicalMS: cur.PhysicalMS, LogicalCounter: cur.LogicalCounter + 1}, nil
}

// ValidateAndAdvanceRemote validates incoming bundle timestamps/HLC against toleranceSeconds
// and supported timestamp ceiling, and computes the new workspace HLC (NP-WRITES-001 item 2).
func ValidateAndAdvanceRemote(cur crdt.HLC, nowMS int64, incoming []crdt.Operation, toleranceSeconds int64) (crdt.HLC, error) {
	if err := validateRemoteTimestamps(nowMS, incoming, toleranceSeconds); err != nil {
		return cur, err
	}

	maxHLC := cur
	for _, op := range incoming {
		if crdt.CompareHLC(op.HLC, maxHLC) > 0 {
			maxHLC = op.HLC
		}
	}

	if len(incoming) == 0 {
		return cur, nil
	}

	nowU := uint64(nowMS) // #nosec G115 -- validateRemoteTimestamps checked nowMS
	if nowU > maxHLC.PhysicalMS {
		return crdt.HLC{PhysicalMS: nowU, LogicalCounter: 0}, nil
	}
	if maxHLC.PhysicalMS > uint64(MaxSupportedTimestampMS) {
		return cur, NewError(CategoryValidationError, "timestamp_out_of_range", "Timestamp exceeds supported ceiling",
			fmt.Sprintf("workspace HLC physical_ms %d exceeds supported ceiling %d", maxHLC.PhysicalMS, MaxSupportedTimestampMS))
	}
	if maxHLC.LogicalCounter >= crdt.MaxSafeUint {
		return cur, NewError(CategoryValidationError, "hlc_overflow", "HLC logical_counter overflow",
			"integrating remote operations would overflow HLC logical_counter")
	}
	return crdt.HLC{PhysicalMS: maxHLC.PhysicalMS, LogicalCounter: maxHLC.LogicalCounter}, nil
}

// validateRemoteTimestamps rejects incoming operations that are past the supported
// timestamp ceiling or further ahead of the local clock than toleranceSeconds. An
// operation past the ceiling is reported first, because no tolerance can accept it.
// Otherwise, the error names the operation furthest ahead, so that a tolerance equal
// to its AheadSeconds accepts all of them.
func validateRemoteTimestamps(nowMS int64, incoming []crdt.Operation, toleranceSeconds int64) error {
	if nowMS < 0 || nowMS > MaxSupportedTimestampMS {
		return NewError(CategoryStorageError, "io_error", "Clock out of range", "local wall clock exceeds supported timestamp ceiling")
	}
	if toleranceSeconds < 0 {
		return NewError(CategoryValidationError, "invalid_value", "Invalid tolerance", "--tolerance-seconds must be non-negative")
	}

	const ceiling = uint64(MaxSupportedTimestampMS)
	nowU := uint64(nowMS) // #nosec G115 -- checked above
	maxAllowedMS := ceiling
	if remainingSec := (ceiling - nowU) / 1000; uint64(toleranceSeconds) <= remainingSec {
		maxAllowedMS = nowU + uint64(toleranceSeconds)*1000
	}

	var furthest crdt.Operation
	for _, op := range incoming {
		if op.WallTimeMS > ceiling || op.HLC.PhysicalMS > ceiling {
			return NewError(CategoryValidationError, "timestamp_out_of_range", "Timestamp exceeds supported ceiling",
				fmt.Sprintf("operation %s has timestamp exceeding 9999-12-31T23:59:59.999Z", op.OpID))
		}
		if op.HLC.PhysicalMS > furthest.HLC.PhysicalMS {
			furthest = op
		}
	}
	if furthest.HLC.PhysicalMS <= maxAllowedMS {
		return nil
	}

	// Rounded up, so that a tolerance of this many seconds reaches the operation.
	ahead := int64((furthest.HLC.PhysicalMS - nowU + 999) / 1000) // #nosec G115 -- bounded by MaxSupportedTimestampMS
	err := NewError(CategoryValidationError, "clock_skew_exceeded", "Bundle HLC exceeds clock skew tolerance",
		fmt.Sprintf("operation %s HLC physical_ms is %ds ahead of local clock (tolerance %ds)", furthest.OpID, ahead, toleranceSeconds))
	err.Context = &ErrorContext{
		OpID:             furthest.OpID,
		AheadSeconds:     new(ahead),
		ToleranceSeconds: new(toleranceSeconds),
	}
	err.Hint = "If this machine's clock is behind, correct it. Otherwise, pass --tolerance-seconds with a larger value to accept the bundle."
	return err
}
