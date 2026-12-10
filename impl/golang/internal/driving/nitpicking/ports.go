// Package nitpicking implements the human-oriented driving adapter for the
// Nitpicking issue tracker (`specs/nitpicking/SPEC.md` and `NITPICKING_UI_DESIGN.html`).
package nitpicking

import (
	"context"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// App declares the workspace-free driving-port operations used by the nitpicking CLI.
type App interface {
	Init(ctx context.Context, rootDir, prefix string) error
	DiscoverWorkspace(ctx context.Context, startDir string, opts domain.DiscoverOptions) (string, error)
	Open(ctx context.Context, workspacePath string, opts domain.OpenOptions) (Workspace, error)
	Diagnose(ctx context.Context, workspacePath string, opts domain.DiagnoseOptions) (domain.DiagnosticReport, error)
	CombineBundles(bundles []domain.Bundle) (domain.CombineBundlesResult, error)
	GenerateSessionAuthor(optionalSeed *string) (string, error)
}

// Workspace composes all workspace-scoped driving-port operations used by the
// nitpicking CLI across all 44 leaf commands. MergeWorkspace is permanently
// omitted at compile time per NTPK-CLI-010.
type Workspace interface {
	Close() error
	WorkspaceInfo(ctx context.Context) (domain.WorkspaceInfo, error)
	Reset(ctx context.Context) error

	// Ticket lifecycle and inspection
	CreateTicket(ctx context.Context, input domain.CreateTicketInput) (domain.CreateTicketResult, error)
	UpdateTicket(ctx context.Context, ticketID string, patch domain.UpdateTicketPatch, author string) (domain.Ticket, error)
	DeleteTicket(ctx context.Context, ticketID, author string, opts domain.DeleteTicketOptions) (domain.DeleteTicketResult, error)
	GetTicket(ctx context.Context, ticketID string) (domain.Ticket, error)
	GetHistory(ctx context.Context, ticketID string) ([]domain.HistoryEntry, error)
	GetDescendantProgress(ctx context.Context, ticketID string) (domain.DescendantProgress, error)

	// State transitions
	TransitionState(ctx context.Context, ticketID string, targetState domain.State, author string, opts domain.TransitionOptions) (domain.TransitionResult, error)
	CloseCompleted(ctx context.Context, author string, opts domain.CloseCompletedOptions) (domain.CloseCompletedResult, error)
	BatchUndefer(ctx context.Context, input domain.BatchUndeferInput) (domain.BatchUndeferResult, error)

	// Local claims
	ClaimByID(ctx context.Context, ticketID, author string, labelFilters []domain.LabelFilter) (domain.ClaimResult, error)
	ClaimNextReady(ctx context.Context, author string, labelFilters []domain.LabelFilter) (domain.ClaimResult, error)
	ReleaseClaim(ctx context.Context, ticketID, claimToken string) error
	BreakClaim(ctx context.Context, ticketID string) (domain.BreakClaimResult, error)

	// Queries and views
	ListTickets(ctx context.Context, filter domain.ListTicketsFilter) ([]domain.Ticket, error)
	ListReady(ctx context.Context, labelFilters []domain.LabelFilter) ([]domain.Ticket, error)
	ListBlocked(ctx context.Context, labelFilters []domain.LabelFilter) ([]domain.BlockedTicket, error)
	SearchTickets(ctx context.Context, query string, opts domain.SearchTicketsOptions) ([]domain.Ticket, error)
	GetTally(ctx context.Context) (domain.Tally, error)

	// Relationships and hierarchy
	AddRelationship(ctx context.Context, sourceID string, relType domain.RelationshipType, targetID string, author string) error
	RemoveRelationship(ctx context.Context, sourceID string, relType domain.RelationshipType, targetID string, author string) error
	GetRelationshipSummary(ctx context.Context) (domain.RelationshipSummary, error)
	GetGraph(ctx context.Context) (domain.Graph, error)
	GetTicketTree(ctx context.Context, ticketID string, expandSiblings bool) (domain.TicketTree, error)

	// Labels
	SetLabel(ctx context.Context, ticketID, key, value, author string) error
	RemoveLabel(ctx context.Context, ticketID, key, author string) error
	PropagateLabel(ctx context.Context, parentID, key, author string) (domain.PropagateLabelResult, error)
	ListLabels(ctx context.Context) ([]domain.LabelSummary, error)

	// Comments
	AddComment(ctx context.Context, ticketID, body, author string) (domain.Comment, error)
	GetComment(ctx context.Context, commentID string) (domain.CommentRecord, error)
	SearchComments(ctx context.Context, query string, scope domain.SearchCommentsScope) ([]domain.CommentSearchResult, error)

	// CRDT Bundles
	CreateBundle(ctx context.Context) (domain.Bundle, error)
	RestoreBundle(ctx context.Context, bundle domain.Bundle) error
	MergeBundle(ctx context.Context, bundle domain.Bundle, opts domain.MergeOptions) (domain.MergeReport, error)

	// Allowlisted structural fixes
	ApplyFix(ctx context.Context, checkID domain.DiagnosticCheckID, author string, dryRun bool) (domain.ApplyFixResult, error)
}

// PromptCreateInput carries initial values and workspace labels for interactive ticket creation.
type PromptCreateInput struct {
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           domain.Priority
	State              domain.State
	Parent             string
	Labels             []domain.Label
	AvailableLabels    []string
}

// PromptUpdateInput carries current ticket values and CLI flag overrides for interactive updates.
type PromptUpdateInput struct {
	Current            domain.Ticket
	Title              *string
	Description        domain.NullableField[string]
	AcceptanceCriteria domain.NullableField[string]
	Priority           *domain.Priority
	Parent             domain.NullableField[string]
}

// AuthoringPrompter isolates interactive terminal form entry (charm.land/huh/v2)
// from the core CLI adapter.
type AuthoringPrompter interface {
	PromptCreate(ctx context.Context, in PromptCreateInput) (domain.CreateTicketInput, error)
	PromptUpdate(ctx context.Context, in PromptUpdateInput) (domain.UpdateTicketPatch, error)
	PromptCommentAdd(ctx context.Context, ticketID, initialBody string) (string, error)
	PromptStateClose(ctx context.Context, ticketID, initialReason string) (string, error)
}
