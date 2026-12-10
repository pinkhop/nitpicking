// Package core implements the Nitpicking domain behavior, Causal Tree CRDT
// orchestration, readiness evaluation, local claim mechanics, diagnostics, and
// consumer-defined driven ports.
package core

import (
	"context"
	"fmt"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// ForReadingTime provides the current UTC wall-clock instant (CORE-DET-001).
type ForReadingTime interface {
	Now() time.Time
}

// ForGeneratingIDs generates unpredictable identifiers, tokens, and session authors.
type ForGeneratingIDs interface {
	NewReplicaID() (string, error)
	NewClaimToken() (string, error)
	NewTicketSuffix() (string, error)
	NewOpID() (string, error)
	NewCommentSuffix() (string, error)
	NewSessionAuthor(seed *string) (string, error)
}

// StoreErrorKind classifies driven-port storage failures so core can translate
// them into normative nitpicking.ErrorCategory values without exposing adapter details.
type StoreErrorKind int

const (
	StoreErrUnknown StoreErrorKind = iota
	StoreErrNotFound
	StoreErrAlreadyExists
	StoreErrCorrupted
	StoreErrIncompatibleVersion
	StoreErrLockTimeout
	StoreErrIO
	StoreErrClosed
)

// StoreError is returned by ForStoringWorkspaces and WorkspaceStore implementations.
type StoreError struct {
	Kind    StoreErrorKind
	Message string
	Cause   error
}

// Error returns the storage failure message.
func (e *StoreError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	return e.Message
}

// Unwrap returns the underlying adapter error cause.
func (e *StoreError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// WorkspaceMeta holds workspace-level persistent metadata.
type WorkspaceMeta struct {
	Path        string
	Prefix      string
	ReplicaID   string
	HLC         nitpicking.HLC
	MutationSeq int64
}

// ClaimRecord stores a strictly local, non-reversible claim token digest (CORE-CLAIM-008).
type ClaimRecord struct {
	TicketID    string
	TokenSHA256 [32]byte
	Author      string
	ClaimedAt   time.Time
}

// MaterializedLabel stores a ticket's surviving label along with canonical comparison keys.
type MaterializedLabel struct {
	Key       string
	KeyFold   string
	Value     string
	ValueNorm string
}

// MaterializedTicket stores the reduced current state of a non-deleted ticket.
type MaterializedTicket struct {
	ID                  string
	Title               string
	Description         string
	AcceptanceCriteria  string
	Priority            nitpicking.Priority
	State               nitpicking.State
	Author              string
	AuthorKey           string
	Parent              *string
	CreatedAt           time.Time
	Labels              []MaterializedLabel
	BlockedBy           []string
	RelatedTo           []string
	Comments            []nitpicking.Comment
	CanonicalCreateOpID string
	WinningFieldOpIDs   map[nitpicking.FieldName]string
	WinningStateOpID    string
	SurvivingLabelOpIDs map[string][]string
	SurvivingBlockedOps map[string][]string
	SurvivingRelatedOps map[string][]string
	LeafOpIDs           []string
	MaxOwnWallTime      time.Time
}

// DiagnosticSnapshot holds all materialized state needed by Diagnose.
type DiagnosticSnapshot struct {
	Meta    WorkspaceMeta
	Tickets []MaterializedTicket
	Claims  []ClaimRecord
}

// ForStoringWorkspaces defines workspace discovery, initialization, opening, and
// read-only path diagnostics.
type ForStoringWorkspaces interface {
	Init(ctx context.Context, rootDir, prefix, replicaID string) error
	DiscoverWorkspace(ctx context.Context, startDir, prefix, overridePath string) (string, error)
	Open(ctx context.Context, workspacePath string, lockTimeout time.Duration) (WorkspaceStore, error)
	LoadDiagnosticSnapshot(ctx context.Context, workspacePath string) (DiagnosticSnapshot, error)
}

// WorkspaceStore represents an open handle to a workspace's persistent storage.
type WorkspaceStore interface {
	Close() error
	InReadTx(ctx context.Context, fn func(tx ReadTx) error) error
	InWriteTx(ctx context.Context, fn func(tx WriteTx) error) error
}

// ReadTx provides consistent read-only access to workspace metadata, durable
// operations, materialized projections, and local claims.
type ReadTx interface {
	GetMeta() (WorkspaceMeta, error)
	ListOperations() ([]nitpicking.Operation, error)
	ListTicketOperations(ticketID string) ([]nitpicking.Operation, error)
	HasTicketID(ticketID string) (bool, error) // includes non-deleted and tombstoned IDs
	GetTicket(ticketID string) (MaterializedTicket, bool, error)
	ListTickets() ([]MaterializedTicket, error)
	GetClaim(ticketID string) (ClaimRecord, bool, error)
	ListClaims() ([]ClaimRecord, error)
}

// WriteTx extends ReadTx with atomic durable and local state mutations.
type WriteTx interface {
	ReadTx
	SetMeta(meta WorkspaceMeta) error
	AppendOperations(ops []nitpicking.Operation) error
	UpsertTicket(ticket MaterializedTicket) error
	MarkTicketDeleted(ticketID string) error
	ReplaceAllState(tickets []MaterializedTicket, deletedIDs []string, ops []nitpicking.Operation) error
	PutClaim(claim ClaimRecord) error
	DeleteClaim(ticketID string) error
	ClearAllClaims() error
}

// SearchDocument represents one non-deleted ticket's searchable text and metadata.
type SearchDocument struct {
	TicketID           string
	Title              string
	Description        string
	AcceptanceCriteria string
	State              nitpicking.State
	Labels             []MaterializedLabel
	Comments           []nitpicking.Comment
}

// SearchTicketsQuery specifies parameters for ForSearchingTickets.SearchTickets.
type SearchTicketsQuery struct {
	WorkspacePath   string
	Query           string
	States          []nitpicking.State
	Labels          []nitpicking.LabelFilter
	IncludeComments bool
}

// SearchCommentsQuery specifies parameters for ForSearchingTickets.SearchComments.
type SearchCommentsQuery struct {
	WorkspacePath    string
	Query            string
	AuthorKey        string
	Labels           []nitpicking.LabelFilter
	AllowedTicketIDs map[string]struct{} // nil means unfiltered by ticket set
}

// ForSearchingTickets defines ticket and comment text search and index maintenance.
type ForSearchingTickets interface {
	GetGeneration(ctx context.Context, workspacePath string) (int64, error)
	RebuildIndex(ctx context.Context, workspacePath string, generation int64, docs []SearchDocument) error
	UpsertDocument(ctx context.Context, workspacePath string, generation int64, doc SearchDocument) error
	DeleteDocument(ctx context.Context, workspacePath string, generation int64, ticketID string) error
	SearchTickets(ctx context.Context, q SearchTicketsQuery) ([]string, error)
	SearchComments(ctx context.Context, q SearchCommentsQuery) ([]nitpicking.CommentSearchResult, error)
}

// WorkspaceBundleSource is the minimal consumer-defined interface accepted by MergeWorkspace (CORE-CRDT-011).
type WorkspaceBundleSource interface {
	WorkspaceInfo(ctx context.Context) (nitpicking.WorkspaceInfo, error)
	CreateBundle(ctx context.Context) (nitpicking.Bundle, error)
}
