package core

import (
	"context"
	"time"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// DiscoveryOptions configures workspace discovery per NP-FLAGS-003..006.
type DiscoveryOptions struct {
	ExplicitWorkspace string // --workspace / NP_WORKSPACE
	ExplicitPrefix    string // --prefix / NP_PREFIX
	InferredPrefix    string // From supplied ticket/comment IDs
	CWD               string
}

// WorkspaceLocation identifies a resolved .np/ directory.
type WorkspaceLocation struct {
	Path   string // Canonical absolute path to .np/
	Prefix string
}

// WorkspaceInfo holds local workspace metadata.
type WorkspaceInfo struct {
	Path      string
	Prefix    string
	ReplicaID string
	HLC       crdt.HLC
}

// ClaimRecord holds stored local claim metadata (never the plaintext claim_token).
type ClaimRecord struct {
	TicketID    string
	TokenDigest [32]byte
	ClaimAuthor string
	ClaimedAtMS int64
}

// IntegrityTableFailure describes a tampered or corrupted protected table.
type IntegrityTableFailure struct {
	TableName      string
	FailingRows    int
	FailingBuckets int
}

// IntegrityReport is returned by InspectIntegrity for workspace doctor.
type IntegrityReport struct {
	OpenError      *StorageError
	MetadataFailed bool
	TableFailures  []IntegrityTableFailure
	FTSDrifted     bool
}

// FileStat describes an existing filesystem path.
type FileStat struct {
	Exists bool
	IsDir  bool
}

// WorkspaceReader provides consistent read access inside a transaction.
type WorkspaceReader interface {
	Metadata() WorkspaceInfo
	AllOperations() ([]crdt.Operation, error)
	ListClaims() ([]ClaimRecord, error)
	SearchTickets(query string, includeComments bool) ([]string, error)
	SearchComments(query string) ([]string, error)
}

// WorkspaceWriter provides atomic read-write access inside a BEGIN IMMEDIATE transaction.
type WorkspaceWriter interface {
	WorkspaceReader
	AppendOperations(ops []crdt.Operation, newHLC crdt.HLC) error
	ReplaceAllOperations(ops []crdt.Operation, newReplicaID string, newHLC crdt.HLC) error
	PutClaim(claim ClaimRecord) error
	DeleteClaim(ticketID string) error
	ClearAllClaims() error
}

// ForStoringWorkspace is the driven port for .np/ workspace persistence.
type ForStoringWorkspace interface {
	DiscoverWorkspace(ctx context.Context, opts DiscoveryOptions) (WorkspaceLocation, error)
	DiscoverForDoctor(ctx context.Context, opts DiscoveryOptions) (targetPath string, unreadableErr *StorageError, err error)
	InitWorkspace(ctx context.Context, rootDir, prefix, replicaID string, salt []byte) (WorkspaceInfo, error)
	Read(ctx context.Context, wsPath string, fn func(WorkspaceReader) error) error
	Write(ctx context.Context, wsPath string, fn func(WorkspaceWriter) error) error
	ResetWorkspace(ctx context.Context, wsPath, newReplicaID string, newSalt []byte) (WorkspaceInfo, error)
	InspectIntegrity(ctx context.Context, wsPath string) (IntegrityReport, error)
	RebuildSearchIndex(ctx context.Context, wsPath string) error
}

// ForAccessingBundleFiles is the driven port for reading and atomically writing .npb files.
type ForAccessingBundleFiles interface {
	ReadFile(path string) ([]byte, error)
	Stat(path string) (FileStat, error)
	WriteFileAtomic(path string, data []byte) error
}

// ForTellingTime provides the current UTC wall clock.
type ForTellingTime interface {
	NowUTC() time.Time
}

// ForGeneratingRandomness provides cryptographic random bytes.
type ForGeneratingRandomness interface {
	Read(p []byte) error
}
