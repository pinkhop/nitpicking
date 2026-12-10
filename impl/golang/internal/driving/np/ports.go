// Package np implements the agent-safe, JSON-only driving adapter for the
// Nitpicking issue tracker (`specs/np/SPEC.md`).
package np

import (
	"context"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// App declares the narrow, non-destructive workspace-free driving-port subset
// used by the np CLI. Init and CombineBundles are excluded at compile time.
type App interface {
	DiscoverWorkspace(ctx context.Context, startDir string, opts nitpicking.DiscoverOptions) (string, error)
	Open(ctx context.Context, workspacePath string, opts nitpicking.OpenOptions) (Workspace, error)
	Diagnose(ctx context.Context, workspacePath string, opts nitpicking.DiagnoseOptions) (nitpicking.DiagnosticReport, error)
	GenerateSessionAuthor(optionalSeed *string) (string, error)
}

// Workspace composes the narrow, non-destructive workspace driving-port
// interfaces invoked by np. Administrative and destructive operations
// (Reset, DeleteTicket, BreakClaim, CloseCompleted,
// CreateBundle, RestoreBundle, MergeBundle, MergeWorkspace) are omitted at
// compile time.
type Workspace interface {
	Close() error
	WorkspaceInfo(ctx context.Context) (nitpicking.WorkspaceInfo, error)

	// Ticket lifecycle and inspection
	CreateTicket(ctx context.Context, input nitpicking.CreateTicketInput) (nitpicking.CreateTicketResult, error)
	UpdateTicket(ctx context.Context, ticketID string, patch nitpicking.UpdateTicketPatch, author string) (nitpicking.Ticket, error)
	GetTicket(ctx context.Context, ticketID string) (nitpicking.Ticket, error)
	GetHistory(ctx context.Context, ticketID string) ([]nitpicking.HistoryEntry, error)
	GetDescendantProgress(ctx context.Context, ticketID string) (nitpicking.DescendantProgress, error)

	// State transitions
	TransitionState(ctx context.Context, ticketID string, targetState nitpicking.State, author string, opts nitpicking.TransitionOptions) (nitpicking.TransitionResult, error)
	BatchUndefer(ctx context.Context, input nitpicking.BatchUndeferInput) (nitpicking.BatchUndeferResult, error)

	// Local claims
	ClaimByID(ctx context.Context, ticketID, author string, labelFilters []nitpicking.LabelFilter) (nitpicking.ClaimResult, error)
	ClaimNextReady(ctx context.Context, author string, labelFilters []nitpicking.LabelFilter) (nitpicking.ClaimResult, error)
	ReleaseClaim(ctx context.Context, ticketID, claimToken string) error

	// Queries and views
	ListTickets(ctx context.Context, filter nitpicking.ListTicketsFilter) ([]nitpicking.Ticket, error)
	ListReady(ctx context.Context, labelFilters []nitpicking.LabelFilter) ([]nitpicking.Ticket, error)
	ListBlocked(ctx context.Context, labelFilters []nitpicking.LabelFilter) ([]nitpicking.BlockedTicket, error)
	SearchTickets(ctx context.Context, query string, opts nitpicking.SearchTicketsOptions) ([]nitpicking.Ticket, error)
	GetTally(ctx context.Context) (nitpicking.Tally, error)

	// Relationships and hierarchy
	AddRelationship(ctx context.Context, sourceID string, relType nitpicking.RelationshipType, targetID string, author string) error
	RemoveRelationship(ctx context.Context, sourceID string, relType nitpicking.RelationshipType, targetID string, author string) error
	GetRelationshipSummary(ctx context.Context) (nitpicking.RelationshipSummary, error)
	GetGraph(ctx context.Context) (nitpicking.Graph, error)
	GetTicketTree(ctx context.Context, ticketID string, expandSiblings bool) (nitpicking.TicketTree, error)

	// Labels
	SetLabel(ctx context.Context, ticketID, key, value, author string) error
	RemoveLabel(ctx context.Context, ticketID, key, author string) error
	PropagateLabel(ctx context.Context, parentID, key, author string) (nitpicking.PropagateLabelResult, error)
	ListLabels(ctx context.Context) ([]nitpicking.LabelSummary, error)

	// Comments
	AddComment(ctx context.Context, ticketID, body, author string) (nitpicking.Comment, error)
	GetComment(ctx context.Context, commentID string) (nitpicking.CommentRecord, error)
	SearchComments(ctx context.Context, query string, scope nitpicking.SearchCommentsScope) ([]nitpicking.CommentSearchResult, error)

	// Allowlisted structural fixes
	ApplyFix(ctx context.Context, checkID nitpicking.DiagnosticCheckID, author string, dryRun bool) (nitpicking.ApplyFixResult, error)
}
