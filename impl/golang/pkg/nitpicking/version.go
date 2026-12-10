// Package nitpicking defines the public domain, logical CRDT bundle,
// request/result, and structured error types for the Nitpicking issue tracker.
package nitpicking

import "time"

const (
	// ContractVersion is the Semantic Versioning 2.0.0 version of the core contract.
	ContractVersion = "0.8.0"
	// BundleVersion is the supported logical bundle contract version.
	BundleVersion = 1
	// MaxHierarchyDepth is the maximum parent-child hierarchy depth enforced on local mutations.
	MaxHierarchyDepth = 5
	// DefaultStaleDeferredDays is the default inactivity threshold for stale_deferred diagnostics.
	DefaultStaleDeferredDays = 30
	// DefaultLockTimeout is the default lock-contention timeout for workspace operations.
	DefaultLockTimeout = 5 * time.Second
)
