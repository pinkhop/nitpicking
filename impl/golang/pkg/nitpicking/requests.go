package nitpicking

import "time"

// DiscoverOptions configures prefix-aware or override workspace discovery.
type DiscoverOptions struct {
	Prefix       string
	OverridePath string
}

// OpenOptions configures an open workspace handle.
type OpenOptions struct {
	FixedTime   *time.Time
	Clock       func() time.Time
	LockTimeout *time.Duration
}

// WorkspaceInfo describes an open workspace's identity and contract versions.
type WorkspaceInfo struct {
	Path            string
	Prefix          string
	ReplicaID       string
	ContractVersion string
	BundleVersion   int
}

// CreateTicketInput specifies parameters for creating a new ticket.
type CreateTicketInput struct {
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           Priority
	InitialState       State
	Parent             *string
	Labels             []Label
	Claim              bool
	Author             string
}

// CreateTicketResult is returned by CreateTicket.
type CreateTicketResult struct {
	Ticket     Ticket
	ClaimToken string
}

// UpdateTicketPatch specifies partial updates to a ticket's scalar fields.
type UpdateTicketPatch struct {
	Title              NullableField[string]
	Description        NullableField[string]
	AcceptanceCriteria NullableField[string]
	Priority           NullableField[Priority]
	Parent             NullableField[string]
}

// TransitionOptions configures TransitionState.
type TransitionOptions struct {
	ClosingReason string
	ClaimToken    *string
	RetainClaim   bool
	Cascade       bool
	ClaimMode     ClaimMode
}

// TransitionResult is returned by TransitionState.
type TransitionResult struct {
	TransitionedIDs   []string
	SkippedClaimedIDs []string
}

// CloseCompletedOptions configures CloseCompleted.
type CloseCompletedOptions struct {
	ClosingReason string
	LabelFilters  []LabelFilter
	ClaimMode     ClaimMode
	DryRun        bool
}

// CloseCompletedResult is returned by CloseCompleted.
type CloseCompletedResult struct {
	CandidateIDs      []string
	ClaimedIDs        []string
	ClosedIDs         []string
	SkippedClaimedIDs []string
}

// BatchUndeferInput specifies parameters for BatchUndefer.
type BatchUndeferInput struct {
	Author       string
	TicketIDs    []string
	LabelFilters []LabelFilter
	Cascade      bool
	ClaimMode    ClaimMode
}

// BatchUndeferResult is returned by BatchUndefer.
type BatchUndeferResult struct {
	UndeferredIDs     []string
	SkippedClaimedIDs []string
}

// DeleteTicketOptions configures DeleteTicket.
type DeleteTicketOptions struct {
	ClaimToken *string
	ChildMode  ChildMode
}

// DeleteTicketResult is returned by DeleteTicket.
type DeleteTicketResult struct {
	TicketID         string
	DeletedIDs       []string
	DetachedIDs      []string
	DanglingIDs      []string
	AppliedChildMode ChildMode
}

// PropagateLabelResult is returned by PropagateLabel.
type PropagateLabelResult struct {
	UpdatedIDs []string
	SkippedIDs []string
}

// ClaimResult is returned by ClaimByID and ClaimNextReady.
type ClaimResult struct {
	ClaimToken string
	Ticket     Ticket
	Author     string
	ClaimedAt  time.Time
}

// BreakClaimResult is returned by BreakClaim.
type BreakClaimResult struct {
	Broken         bool
	PriorAuthor    string
	PriorClaimedAt *time.Time
}

// ListTicketsFilter specifies composable AND-semantics filters for ListTickets.
type ListTicketsFilter struct {
	States     []State
	Labels     []LabelFilter
	Priorities []Priority
	Parent     *string
	RootOnly   bool
	Claimed    *bool
	Ready      *bool
	Author     string
}

// BlockedTicket pairs an open blocked ticket with its direct and inherited unresolved blockers.
type BlockedTicket struct {
	Ticket              Ticket
	DirectBlockerIDs    []string
	InheritedBlockerIDs []string
}

// SearchTicketsOptions configures SearchTickets.
type SearchTicketsOptions struct {
	States          []State
	Labels          []LabelFilter
	IncludeComments bool
}

// SearchCommentsScope configures SearchComments.
type SearchCommentsScope struct {
	TicketID    string
	Author      string
	Labels      []LabelFilter
	ParentID    string
	TreeRootID  string
	RelatedToID string
}

// CommentSearchResult pairs a matched comment with its parent ticket ID.
type CommentSearchResult struct {
	TicketID string
	Comment  Comment
}

// CommentRecord pairs a single retrieved comment with its owning canonical ticket ID.
type CommentRecord struct {
	TicketID string
	Comment  Comment
}

// LabelValueCount pairs a distinct label value with its usage counts partitioned by ticket state.
type LabelValueCount struct {
	Value    string
	Open     int
	Deferred int
	Closed   int
}

// LabelSummary pairs a lowercase ASCII label key with its values and per-state usage counts.
type LabelSummary struct {
	Key    string
	Values []LabelValueCount
}

// GraphEdgeType classifies edges in Graph and RelationshipSummary.
type GraphEdgeType string

const (
	EdgeParent    GraphEdgeType = "parent"
	EdgeBlockedBy GraphEdgeType = "blocked_by"
	EdgeRelatedTo GraphEdgeType = "related_to"
)

// GraphEdge represents a directed or canonicalized relationship edge.
type GraphEdge struct {
	Type     GraphEdgeType
	SourceID string
	TargetID string
	Dangling bool
}

// GraphNode represents a non-deleted ticket in the workspace graph.
type GraphNode struct {
	ID       string
	Title    string
	Priority Priority
	State    State
	Ready    bool
	Claimed  bool
}

// Graph represents the complete active relationship graph of non-deleted tickets.
type Graph struct {
	Nodes []GraphNode
	Edges []GraphEdge
}

// HierarchyComponent represents a connected parent-child component.
type HierarchyComponent struct {
	RootIDs           []string
	MemberIDs         []string
	Edges             []GraphEdge
	HasCycle          bool
	HasDanglingParent bool
}

// BlockingChainComponent represents a weakly connected component of active blocked_by edges.
type BlockingChainComponent struct {
	MemberIDs    []string
	Edges        []GraphEdge
	BlockerCycle bool
}

// RelatedCluster represents a connected component of active related_to edges.
type RelatedCluster struct {
	MemberIDs []string
}

// RelationshipSummary groups active relationships into hierarchies, blocking chains, and related clusters.
type RelationshipSummary struct {
	Hierarchies     []HierarchyComponent
	BlockingChains  []BlockingChainComponent
	RelatedClusters []RelatedCluster
}

// TicketTreeNode represents a node in GetTicketTree's focused tree.
type TicketTreeNode struct {
	Ticket              Ticket
	IsFocus             bool
	OnAncestryPath      bool
	DescendantsExpanded bool
	Children            []TicketTreeNode
}

// TicketTree represents the focused ancestry-and-descendant tree returned by GetTicketTree.
type TicketTree struct {
	Root             TicketTreeNode
	FocusTicketID    string
	AncestryPathIDs  []string
	CycleTerminated  bool
	CycleTargetID    string
	DanglingParent   bool
	DanglingParentID string
}

// DescendantProgress summarizes descendant counts by state for a ticket.
type DescendantProgress struct {
	Open              int
	Deferred          int
	Closed            int
	Total             int
	DescendantsClosed bool
}

// Tally summarizes aggregate counts across all non-deleted tickets in a workspace.
type Tally struct {
	Total           int
	Open            int
	Deferred        int
	Closed          int
	Ready           int
	Claimed         int
	ReasonsNotReady map[ReasonNotReady]int
}

// MergeOptions configures MergeBundle and MergeWorkspace.
type MergeOptions struct {
	DryRun bool
}

// AnomalyType identifies a post-merge structural hierarchy anomaly.
type AnomalyType string

const (
	AnomalyParentCycle    AnomalyType = "parent_cycle"
	AnomalyDepthExceeded  AnomalyType = "depth_exceeded"
	AnomalyDanglingParent AnomalyType = "dangling_parent"
)

// StructuralAnomaly reports a persistent post-merge hierarchy anomaly.
type StructuralAnomaly struct {
	Type      AnomalyType
	TicketIDs []string
}

// ConflictCategory identifies a concurrent CRDT conflict category.
type ConflictCategory string

const (
	ConflictTicketIDCollision    ConflictCategory = "ticket_id_collision"
	ConflictSupersededByDelete   ConflictCategory = "superseded_by_delete"
	ConflictSupersededByClose    ConflictCategory = "superseded_by_close"
	ConflictConcurrentFieldWrite ConflictCategory = "concurrent_field_write"
	ConflictConcurrentStateWrite ConflictCategory = "concurrent_state_write"
	ConflictConcurrentLabelWrite ConflictCategory = "concurrent_label_write"
)

// ConflictWinner identifies which side won CRDT conflict resolution.
type ConflictWinner string

const (
	ConflictWinnerLocal    ConflictWinner = "local"
	ConflictWinnerIncoming ConflictWinner = "incoming"
)

// ConflictOpRef identifies an operation involved in a MergeConflict.
type ConflictOpRef struct {
	OpID     string
	Author   string
	WallTime time.Time
}

// MergeConflict reports a concurrent conflict detected during merge.
type MergeConflict struct {
	TicketID   string
	Category   ConflictCategory
	FieldOrKey *string
	LocalOp    ConflictOpRef
	IncomingOp ConflictOpRef
	Winner     ConflictWinner
}

// MergeReport summarizes the outcome of MergeBundle, MergeWorkspace, or CombineBundles.
type MergeReport struct {
	OperationsAdded          int
	OperationsAlreadyPresent int
	OperationsLocalOnly      int
	StructuralAnomalies      []StructuralAnomaly
	Conflicts                []MergeConflict
}

// CombineBundlesResult is returned by CombineBundles.
type CombineBundlesResult struct {
	Bundle Bundle
	Report MergeReport
}

// DiagnoseOptions configures Diagnose.
type DiagnoseOptions struct {
	StaleDeferredDays *int
	ReferenceTime     *time.Time
}

// DiagnosticCategory classifies a diagnostic finding.
type DiagnosticCategory string

const (
	DiagCategoryIntegrity        DiagnosticCategory = "integrity"
	DiagCategoryGraphHealth      DiagnosticCategory = "graph_health"
	DiagCategoryLifecycleHygiene DiagnosticCategory = "lifecycle_hygiene"
)

// DiagnosticSeverity classifies the severity of a diagnostic finding.
type DiagnosticSeverity string

const (
	DiagSeverityError   DiagnosticSeverity = "error"
	DiagSeverityWarning DiagnosticSeverity = "warning"
	DiagSeverityInfo    DiagnosticSeverity = "info"
)

// DiagnosticCheckID identifies one of the workspace diagnostic checks.
type DiagnosticCheckID string

const (
	CheckWorkspaceIntegrity              DiagnosticCheckID = "workspace_integrity"
	CheckNonOpenParentWithOpenDescendant DiagnosticCheckID = "non_open_parent_with_open_descendant"
	CheckDanglingParent                  DiagnosticCheckID = "dangling_parent"
	CheckParentCycle                     DiagnosticCheckID = "parent_cycle"
	CheckDepthExceeded                   DiagnosticCheckID = "depth_exceeded"
	CheckBlockerCycle                    DiagnosticCheckID = "blocker_cycle"
	CheckAncestorBlock                   DiagnosticCheckID = "ancestor_block"
	CheckDeferredBlocker                 DiagnosticCheckID = "deferred_blocker"
	CheckClosableBlocker                 DiagnosticCheckID = "closable_blocker"
	CheckPriorityInversion               DiagnosticCheckID = "priority_inversion"
	CheckClosableParent                  DiagnosticCheckID = "closable_parent"
	CheckStaleDeferred                   DiagnosticCheckID = "stale_deferred"
)

// DiagnosticFinding reports one diagnostic issue or anomaly in a workspace.
type DiagnosticFinding struct {
	CheckID      DiagnosticCheckID
	Category     DiagnosticCategory
	Severity     DiagnosticSeverity
	TicketIDs    []string
	Message      string
	WhyItMatters string
	Remediation  string
	Fixable      bool
}

// DiagnosticReport is returned by Diagnose.
type DiagnosticReport struct {
	Findings []DiagnosticFinding
}

// ModifiedTicket records one ticket modified by ApplyFix.
type ModifiedTicket struct {
	TicketID        string
	ClearedParentID string
}

// ApplyFixResult is returned by ApplyFix.
type ApplyFixResult struct {
	AppliedCount    int
	ModifiedTickets []ModifiedTicket
}
