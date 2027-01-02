package core

import (
	"context"
	"time"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// DiscoveryOptions configures workspace discovery per NP-FLAGS-003..006.
type DiscoveryOptions struct {
	ExplicitWorkspace string   // --workspace / NP_WORKSPACE
	ExplicitPrefix    string   // --prefix / NP_PREFIX
	IDPrefixes        []string // Supplied ticket/comment ID prefixes checked per NP-FLAGS-004..005 & NP-ERRORS-004
	CWD               string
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

// ClaimDamage describes stored claims that cannot be trusted. Repairing the damage removes those
// claims and keeps the others. The zero value means that every claim can be trusted.
//
// It never includes what an untrusted claim says, such as its author, because anyone could have
// written that.
type ClaimDamage struct {
	TicketIDs          []string // Existing tickets whose claim cannot be trusted, sorted ascending.
	UnidentifiedClaims int      // Untrusted claims that name no existing ticket.
	ClaimsMayBeMissing bool     // A claim may have been deleted outside the program.
}

// UntrustedClaims returns the number of stored claims that cannot be trusted.
func (d ClaimDamage) UntrustedClaims() int {
	return len(d.TicketIDs) + d.UnidentifiedClaims
}

// IsPresent reports whether there is any damage. Without an untrusted claim, the damage is only
// that a claim may be missing.
func (d ClaimDamage) IsPresent() bool {
	return d.UntrustedClaims() > 0 || d.ClaimsMayBeMissing
}

// MaterializedTableDrift describes a materialized table that passes verification but
// differs from the reduction of the verified operations.
type MaterializedTableDrift struct {
	TableName   string
	MissingRows int      // Required by the operations but not stored.
	ExtraRows   int      // Stored but not required by the operations.
	ChangedRows int      // Stored with other values than the operations require.
	TicketIDs   []string // Tickets that the differing rows belong to, sorted ascending.
}

// StateTallyDrift describes a state whose counts in the verified workspace_tallies table
// differ from the tickets and comments that the verified tables hold.
type StateTallyDrift struct {
	State  string
	Stored *StateTally // Nil if the state has no stored row.
	Actual *StateTally // Nil if State is not a ticket state, so no row should exist.
}

// IntegrityReport is returned by InspectWorkspace for workspace doctor.
type IntegrityReport struct {
	WorkspacePath      string
	OpenError          *StorageError
	WorkspaceMissing   bool // OpenError is set because there is no workspace.
	MetadataFailed     bool
	TableFailures      []IntegrityTableFailure  // Protected tables, except local_claims, that failed verification.
	ClaimDamage        ClaimDamage              // Claims that failed verification.
	ClaimsUnreadable   bool                     // SQLite cannot read local_claims, which no repair can fix.
	MaterializedDrift  []MaterializedTableDrift // Sorted by table name.
	TallyDrift         []StateTallyDrift        // Open, deferred, closed, then unknown states by name.
	SearchIndexDrifted bool                     // A search index is missing, damaged, or out of date.
}

// WorkspaceUpgradePlan summarizes a read-only pre-flight schema upgrade inspection.
type WorkspaceUpgradePlan struct {
	WorkspacePath  string
	Prefix         string
	FromVersion    int
	ToVersion      int
	OperationCount int
	ActiveClaims   int
	AlreadyCurrent bool
}

// WorkspaceUpgradeResult reports the outcome of a workspace schema upgrade.
type WorkspaceUpgradeResult struct {
	Info           WorkspaceInfo
	FromVersion    int
	ToVersion      int
	OperationCount int
	BrokenClaims   int
	AlreadyCurrent bool
}

// StoredTicket is a materialized, non-deleted ticket record from workspace storage.
type StoredTicket struct {
	TicketID           string
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           crdt.Priority
	State              crdt.State
	Author             string
	Parent             *string
	CreatedAtMS        uint64
}

// StoredComment is a materialized comment belonging to a non-deleted ticket.
type StoredComment struct {
	CommentID             string
	TicketID              string
	Ord                   int
	Author                string
	Body                  string
	CreatedAtMS           uint64
	PossiblyDivergedSlots []string
}

// TicketRelationships holds sorted incident relationship peer IDs for one ticket.
type TicketRelationships struct {
	BlockedBy []string
	Blocks    []string
	RelatedTo []string
}

// ActiveGraph holds all non-deleted tickets and active relationships in a workspace.
type ActiveGraph struct {
	Tickets   map[string]StoredTicket
	BlockedBy [][2]string
	Related   [][2]string
}

// StateTally holds non-deleted ticket and comment counts for one lifecycle state.
type StateTally struct {
	Tickets  int
	Comments int
}

// WorkspaceTallies holds non-deleted ticket and comment counts keyed by lifecycle state.
type WorkspaceTallies struct {
	ByState map[crdt.State]StateTally
}

// StoredLabelCount holds aggregate label usage counts for one lowercase key and value.
type StoredLabelCount struct {
	KeyLower string
	Value    string
	Total    int
	Open     int
	Deferred int
	Closed   int
}

// PresenceFilter filters tickets by structural ancestor or descendant presence.
type PresenceFilter int

const (
	// PresenceAny imposes no presence restriction.
	PresenceAny PresenceFilter = iota
	// PresenceNone matches tickets with zero ancestors or zero descendants.
	PresenceNone
	// PresenceSome matches tickets with one or more ancestors or descendants.
	PresenceSome
)

// LabelPredicate matches one ticket label by lowercase key and optional exact value.
type LabelPredicate struct {
	KeyLower string
	Value    *string // nil matches any value for KeyLower (key:*)
}

// TicketQuery specifies structural and full-text predicates over non-deleted tickets.
type TicketQuery struct {
	States          []crdt.State
	Priorities      []crdt.Priority
	Labels          []LabelPredicate
	ParentID        *string
	Ancestors       PresenceFilter
	Descendants     PresenceFilter
	Claimed         *bool
	CreatedByLower  *string
	SearchQuery     *string
	IncludeComments bool
}

// CommentQuery specifies full-text and structural predicates over comments of non-deleted tickets.
type CommentQuery struct {
	SearchQuery        string
	TicketIDs          []string // nil means unfiltered; non-nil empty matches no comments
	CommentAuthorLower *string
	TicketFilter       TicketQuery
}

// ReadSession provides consistent, selective read access inside one workspace snapshot.
type ReadSession interface {
	Metadata() WorkspaceInfo
	GetTickets(ticketIDs []string) (map[string]StoredTicket, error)
	HasTicketIDInHistory(ticketID string) (bool, error)
	QueryTickets(q TicketQuery) ([]StoredTicket, error)
	LoadAncestors(ticketIDs []string) (map[string]StoredTicket, error)
	LoadSubtrees(rootIDs []string, maxDepth int) (map[string]StoredTicket, error)
	LoadRelationships(ticketIDs []string) (map[string]TicketRelationships, error)
	LoadActiveGraph() (ActiveGraph, error)
	LoadLabels(ticketIDs []string) (map[string]map[string]string, error)
	ListLabels(ancestors, descendants PresenceFilter) ([]StoredLabelCount, error)
	GetComment(commentID string) (StoredComment, bool, error)
	LoadComments(ticketIDs []string) (map[string][]StoredComment, error)
	SearchComments(q CommentQuery) ([]StoredComment, error)
	GetClaim(ticketID string) (ClaimRecord, bool, error)
	LoadClaims(ticketIDs []string) (map[string]ClaimRecord, error)
	ListClaims() ([]ClaimRecord, error)
	ReadTallies() (WorkspaceTallies, error)
	OperationsForTickets(ticketIDs []string) ([]crdt.Operation, error)
	AllOperations() ([]crdt.Operation, error)
}

// WriteSession provides atomic read-write access inside one exclusive write transaction.
type WriteSession interface {
	ReadSession
	AppendOperations(ops []crdt.Operation, newHLC crdt.HLC) error
	ReplaceAllOperations(ops []crdt.Operation, newReplicaID string, newHLC crdt.HLC) error
	PutClaim(claim ClaimRecord) error
	DeleteClaim(ticketID string) error
	ClearAllClaims() error
}

// ForManagingWorkspaces is the driven port for workspace lifecycle and administrative storage operations.
// Its writes treat locks on other workspaces as ForWritingWorkspaces does.
type ForManagingWorkspaces interface {
	InitWorkspace(ctx context.Context, rootDir, prefix, replicaID string, salt []byte) (WorkspaceInfo, error)
	Reset(ctx context.Context, opts DiscoveryOptions, newReplicaID string, newSalt []byte) (WorkspaceInfo, error)
	PlanWorkspaceUpgrade(ctx context.Context, opts DiscoveryOptions) (WorkspaceUpgradePlan, error)
	Upgrade(ctx context.Context, opts DiscoveryOptions, newReplicaID string, newSalt []byte, minHLCPhysicalMS uint64) (WorkspaceUpgradeResult, error)
	RepairSearchIndex(ctx context.Context, opts DiscoveryOptions, dryRun bool) (WorkspaceInfo, error)
	// RepairClaims removes every claim that cannot be trusted, and returns the damage that it
	// repaired. A dry run returns the same damage and changes nothing.
	RepairClaims(ctx context.Context, opts DiscoveryOptions, dryRun bool) (ClaimDamage, error)
}

// ForInspectingWorkspaces is the driven port for single-snapshot workspace integrity inspection.
type ForInspectingWorkspaces interface {
	InspectWorkspace(ctx context.Context, opts DiscoveryOptions, fn func(IntegrityReport, ReadSession) error) error
}

// ForReadingWorkspaces is the driven port for single-open read-only workspace sessions.
type ForReadingWorkspaces interface {
	OpenRead(ctx context.Context, opts DiscoveryOptions, fn func(ReadSession) error) error
}

// ForWritingWorkspaces is the driven port for read-write workspace sessions. A write
// lock held on a workspace whose prefix does not match opts must not delay or fail discovery.
type ForWritingWorkspaces interface {
	OpenWrite(ctx context.Context, opts DiscoveryOptions, fn func(WriteSession) error) error
}

// FileStat describes an existing filesystem path.
type FileStat struct {
	Exists bool
	IsDir  bool
}

// ForAccessingBundleFiles is the driven port for reading and atomically writing .npb files.
type ForAccessingBundleFiles interface {
	ReadFile(path string) ([]byte, error)
	Stat(path string) (FileStat, error)
	// WriteFileAtomic replaces the file at path with data. If it fails, or ctx is done before the
	// replacement, the file stays as it was and no temporary file remains.
	WriteFileAtomic(ctx context.Context, path string, data []byte) error
}

// ForTellingTime provides the current UTC wall clock.
type ForTellingTime interface {
	NowUTC() time.Time
}

// ForGeneratingRandomness provides cryptographic random bytes.
type ForGeneratingRandomness interface {
	Read(p []byte) error
}
