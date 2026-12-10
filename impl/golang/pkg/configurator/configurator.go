// Package configurator assembles the Nitpicking core application with concrete
// driven adapters and exposes the public driving-side API without leaking internal/ types.
package configurator

import (
	"context"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/bbolt"
	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/idgen"
	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/memsearch"
	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/memstore"
	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/wallclock"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// PersistenceBackend selects the workspace persistence adapter.
type PersistenceBackend string

const (
	BackendBBolt  PersistenceBackend = "bbolt"
	BackendMemory PersistenceBackend = "memory"
)

// SearchBackend selects the ticket and comment search adapter.
type SearchBackend string

const (
	SearchBBolt  SearchBackend = "bbolt"
	SearchMemory SearchBackend = "memory"
)

// Settings configures dependency assembly for New.
type Settings struct {
	Persistence PersistenceBackend
	Search      SearchBackend
	Clock       func() time.Time
}

// BundleSource is the minimal interface accepted by Workspace.MergeWorkspace.
type BundleSource interface {
	WorkspaceInfo(ctx context.Context) (nitpicking.WorkspaceInfo, error)
	CreateBundle(ctx context.Context) (nitpicking.Bundle, error)
}

type funcClock struct {
	fn func() time.Time
}

func (c funcClock) Now() time.Time {
	return c.fn()
}

// App is the assembled public driving-side handle for workspace-free operations.
type App struct {
	coreApp *core.App
}

// Workspace is the assembled public driving-side handle for an open .np/ workspace.
type Workspace struct {
	coreWS *core.Workspace
}

// New validates settings, assembles the core application with its driven adapters,
// and returns the public App handle.
func New(settings Settings) (*App, error) {
	persistence := settings.Persistence
	if persistence == "" {
		persistence = BackendBBolt
	}
	searchBackend := settings.Search
	if searchBackend == "" {
		if persistence == BackendMemory {
			searchBackend = SearchMemory
		} else {
			searchBackend = SearchBBolt
		}
	}

	var store core.ForStoringWorkspaces
	var bboltAdapter *bbolt.Adapter
	switch persistence {
	case BackendBBolt:
		bboltAdapter = bbolt.New()
		store = bboltAdapter
	case BackendMemory:
		store = memstore.New()
	default:
		return nil, &nitpicking.Error{
			Category: nitpicking.ErrCategoryValidation,
			Message:  "unsupported persistence backend",
			Field:    "persistence",
		}
	}

	var search core.ForSearchingTickets
	switch searchBackend {
	case SearchBBolt:
		if bboltAdapter == nil {
			return nil, &nitpicking.Error{
				Category: nitpicking.ErrCategoryValidation,
				Message:  "bbolt search backend requires bbolt persistence backend",
				Field:    "search",
			}
		}
		search = bboltAdapter
	case SearchMemory:
		search = memsearch.New()
	default:
		return nil, &nitpicking.Error{
			Category: nitpicking.ErrCategoryValidation,
			Message:  "unsupported search backend",
			Field:    "search",
		}
	}

	var clk core.ForReadingTime = wallclock.Clock{}
	if settings.Clock != nil {
		clk = funcClock{fn: settings.Clock}
	}

	return &App{
		coreApp: core.NewApp(store, search, clk, idgen.Generator{}),
	}, nil
}

// Init initializes a new .np/ workspace in rootDir with permanent prefix.
func (a *App) Init(ctx context.Context, rootDir, prefix string) error {
	return a.coreApp.Init(ctx, rootDir, prefix)
}

// DiscoverWorkspace resolves the canonical .np/ directory path.
func (a *App) DiscoverWorkspace(ctx context.Context, startDir string, opts nitpicking.DiscoverOptions) (string, error) {
	return a.coreApp.DiscoverWorkspace(ctx, startDir, opts)
}

// Open opens an initialized workspace handle.
func (a *App) Open(ctx context.Context, workspacePath string, opts nitpicking.OpenOptions) (*Workspace, error) {
	ws, err := a.coreApp.Open(ctx, workspacePath, opts)
	if err != nil {
		return nil, err
	}
	return &Workspace{coreWS: ws}, nil
}

// Diagnose runs read-only workspace health checks directly on workspacePath.
func (a *App) Diagnose(ctx context.Context, workspacePath string, opts nitpicking.DiagnoseOptions) (nitpicking.DiagnosticReport, error) {
	return a.coreApp.Diagnose(ctx, workspacePath, opts)
}

// CombineBundles performs a workspace-free pure merge of one or more same-prefix bundles.
func (a *App) CombineBundles(bundles []nitpicking.Bundle) (nitpicking.CombineBundlesResult, error) {
	return a.coreApp.CombineBundles(bundles)
}

// GenerateSessionAuthor generates a valid Author string, deterministic when optionalSeed != nil.
func (a *App) GenerateSessionAuthor(optionalSeed *string) (string, error) {
	return a.coreApp.GenerateSessionAuthor(optionalSeed)
}

// Close releases all resources and locks held by this handle idempotently.
func (w *Workspace) Close() error {
	return w.coreWS.Close()
}

// WorkspaceInfo returns the workspace's canonical path, prefix, replica ID, and contract versions.
func (w *Workspace) WorkspaceInfo(ctx context.Context) (nitpicking.WorkspaceInfo, error) {
	return w.coreWS.WorkspaceInfo(ctx)
}

// Reset atomically clears all tickets, operations, tombstones, and claims while
// rotating replica_id, resetting HLC to (0, 0), and preserving the prefix.
func (w *Workspace) Reset(ctx context.Context) error {
	return w.coreWS.Reset(ctx)
}

// CreateTicket creates a new open or deferred ticket with optional labels and atomic claim.
func (w *Workspace) CreateTicket(ctx context.Context, input nitpicking.CreateTicketInput) (nitpicking.CreateTicketResult, error) {
	return w.coreWS.CreateTicket(ctx, input)
}

// UpdateTicket applies partial-update semantics to a non-deleted ticket.
func (w *Workspace) UpdateTicket(ctx context.Context, ticketID string, patch nitpicking.UpdateTicketPatch, author string) (nitpicking.Ticket, error) {
	return w.coreWS.UpdateTicket(ctx, ticketID, patch, author)
}

// TransitionState transitions a ticket (and optionally same-state descendants) across states.
func (w *Workspace) TransitionState(ctx context.Context, ticketID string, targetState nitpicking.State, author string, opts nitpicking.TransitionOptions) (nitpicking.TransitionResult, error) {
	return w.coreWS.TransitionState(ctx, ticketID, targetState, author, opts)
}

// CloseCompleted previews or batch-closes open parent tickets whose descendants are all closed.
func (w *Workspace) CloseCompleted(ctx context.Context, author string, opts nitpicking.CloseCompletedOptions) (nitpicking.CloseCompletedResult, error) {
	return w.coreWS.CloseCompleted(ctx, author, opts)
}

// BatchUndefer transitions multiple deferred tickets to open.
func (w *Workspace) BatchUndefer(ctx context.Context, input nitpicking.BatchUndeferInput) (nitpicking.BatchUndeferResult, error) {
	return w.coreWS.BatchUndefer(ctx, input)
}

// DeleteTicket permanently deletes a ticket in any state with explicit child handling.
func (w *Workspace) DeleteTicket(ctx context.Context, ticketID, author string, opts nitpicking.DeleteTicketOptions) (nitpicking.DeleteTicketResult, error) {
	return w.coreWS.DeleteTicket(ctx, ticketID, author, opts)
}

// AddRelationship adds a directional blocked_by/blocks or symmetric related_to link.
func (w *Workspace) AddRelationship(ctx context.Context, sourceID string, relType nitpicking.RelationshipType, targetID string, author string) error {
	return w.coreWS.AddRelationship(ctx, sourceID, relType, targetID, author)
}

// RemoveRelationship removes a directional blocked_by/blocks or symmetric related_to link.
func (w *Workspace) RemoveRelationship(ctx context.Context, sourceID string, relType nitpicking.RelationshipType, targetID string, author string) error {
	return w.coreWS.RemoveRelationship(ctx, sourceID, relType, targetID, author)
}

// SetLabel attaches or replaces a key:value label on a ticket.
func (w *Workspace) SetLabel(ctx context.Context, ticketID, key, value, author string) error {
	return w.coreWS.SetLabel(ctx, ticketID, key, value, author)
}

// RemoveLabel removes the label matching key ASCII case-insensitively.
func (w *Workspace) RemoveLabel(ctx context.Context, ticketID, key, author string) error {
	return w.coreWS.RemoveLabel(ctx, ticketID, key, author)
}

// PropagateLabel copies one label key:value from parentID down to non-matching descendants.
func (w *Workspace) PropagateLabel(ctx context.Context, parentID, key, author string) (nitpicking.PropagateLabelResult, error) {
	return w.coreWS.PropagateLabel(ctx, parentID, key, author)
}

// AddComment appends an immutable comment to any non-deleted ticket.
func (w *Workspace) AddComment(ctx context.Context, ticketID, body, author string) (nitpicking.Comment, error) {
	return w.coreWS.AddComment(ctx, ticketID, body, author)
}

// GetComment returns a single immutable comment and its owning canonical ticket ID.
func (w *Workspace) GetComment(ctx context.Context, commentID string) (nitpicking.CommentRecord, error) {
	return w.coreWS.GetComment(ctx, commentID)
}

// GetHistory returns the immutable chronological audit history for a non-deleted ticket.
func (w *Workspace) GetHistory(ctx context.Context, ticketID string) ([]nitpicking.HistoryEntry, error) {
	return w.coreWS.GetHistory(ctx, ticketID)
}

// ClaimByID acquires an exclusive local claim on ticketID.
func (w *Workspace) ClaimByID(ctx context.Context, ticketID, author string, labelFilters []nitpicking.LabelFilter) (nitpicking.ClaimResult, error) {
	return w.coreWS.ClaimByID(ctx, ticketID, author, labelFilters)
}

// ClaimNextReady atomically claims the first ready ticket in default ticket order matching labelFilters.
func (w *Workspace) ClaimNextReady(ctx context.Context, author string, labelFilters []nitpicking.LabelFilter) (nitpicking.ClaimResult, error) {
	return w.coreWS.ClaimNextReady(ctx, author, labelFilters)
}

// ReleaseClaim explicitly releases an active local claim using its secret claim_token.
func (w *Workspace) ReleaseClaim(ctx context.Context, ticketID, claimToken string) error {
	return w.coreWS.ReleaseClaim(ctx, ticketID, claimToken)
}

// BreakClaim force-releases any active local claim on ticketID without a claim_token.
func (w *Workspace) BreakClaim(ctx context.Context, ticketID string) (nitpicking.BreakClaimResult, error) {
	return w.coreWS.BreakClaim(ctx, ticketID)
}

// GetTicket returns the full current state of a non-deleted ticket.
func (w *Workspace) GetTicket(ctx context.Context, ticketID string) (nitpicking.Ticket, error) {
	return w.coreWS.GetTicket(ctx, ticketID)
}

// ListTickets returns all non-deleted tickets matching filter in deterministic default order.
func (w *Workspace) ListTickets(ctx context.Context, filter nitpicking.ListTicketsFilter) ([]nitpicking.Ticket, error) {
	return w.coreWS.ListTickets(ctx, filter)
}

// ListReady returns all non-deleted ready tickets matching labelFilters.
func (w *Workspace) ListReady(ctx context.Context, labelFilters []nitpicking.LabelFilter) ([]nitpicking.Ticket, error) {
	return w.coreWS.ListReady(ctx, labelFilters)
}

// ListBlocked returns open tickets blocked directly or through an open ancestor.
func (w *Workspace) ListBlocked(ctx context.Context, labelFilters []nitpicking.LabelFilter) ([]nitpicking.BlockedTicket, error) {
	return w.coreWS.ListBlocked(ctx, labelFilters)
}

// SearchTickets searches non-deleted tickets matching query and options.
func (w *Workspace) SearchTickets(ctx context.Context, query string, opts nitpicking.SearchTicketsOptions) ([]nitpicking.Ticket, error) {
	return w.coreWS.SearchTickets(ctx, query, opts)
}

// SearchComments searches comments across non-deleted tickets matching scope.
func (w *Workspace) SearchComments(ctx context.Context, query string, scope nitpicking.SearchCommentsScope) ([]nitpicking.CommentSearchResult, error) {
	return w.coreWS.SearchComments(ctx, query, scope)
}

// ListLabels discovers all in-use lowercase label keys and value usage counts partitioned by ticket state.
func (w *Workspace) ListLabels(ctx context.Context) ([]nitpicking.LabelSummary, error) {
	return w.coreWS.ListLabels(ctx)
}

// GetRelationshipSummary returns grouped hierarchies, blocking chains, and related clusters.
func (w *Workspace) GetRelationshipSummary(ctx context.Context) (nitpicking.RelationshipSummary, error) {
	return w.coreWS.GetRelationshipSummary(ctx)
}

// GetTicketTree returns a cycle-safe focused ancestry-and-descendant tree.
func (w *Workspace) GetTicketTree(ctx context.Context, ticketID string, expandSiblings bool) (nitpicking.TicketTree, error) {
	return w.coreWS.GetTicketTree(ctx, ticketID, expandSiblings)
}

// GetDescendantProgress counts non-deleted descendants of ticketID by state.
func (w *Workspace) GetDescendantProgress(ctx context.Context, ticketID string) (nitpicking.DescendantProgress, error) {
	return w.coreWS.GetDescendantProgress(ctx, ticketID)
}

// GetGraph returns the complete active relationship graph of non-deleted tickets.
func (w *Workspace) GetGraph(ctx context.Context) (nitpicking.Graph, error) {
	return w.coreWS.GetGraph(ctx)
}

// GetTally returns aggregate workspace counts across all non-deleted tickets.
func (w *Workspace) GetTally(ctx context.Context) (nitpicking.Tally, error) {
	return w.coreWS.GetTally(ctx)
}

// CreateBundle captures the complete durable Causal Tree bundle excluding local claims.
func (w *Workspace) CreateBundle(ctx context.Context) (nitpicking.Bundle, error) {
	return w.coreWS.CreateBundle(ctx)
}

// RestoreBundle atomically replaces the workspace's durable state with bundle.
func (w *Workspace) RestoreBundle(ctx context.Context, bundle nitpicking.Bundle) error {
	return w.coreWS.RestoreBundle(ctx, bundle)
}

// MergeBundle deterministically merges bundle into the target workspace (or previews with dry_run).
func (w *Workspace) MergeBundle(ctx context.Context, bundle nitpicking.Bundle, opts nitpicking.MergeOptions) (nitpicking.MergeReport, error) {
	return w.coreWS.MergeBundle(ctx, bundle, opts)
}

// MergeWorkspace performs a one-way deterministic merge from source into w.
func (w *Workspace) MergeWorkspace(ctx context.Context, source BundleSource, opts nitpicking.MergeOptions) (nitpicking.MergeReport, error) {
	return w.coreWS.MergeWorkspace(ctx, source, opts)
}

// ApplyFix executes one named, idempotent automated remediation.
func (w *Workspace) ApplyFix(ctx context.Context, checkID nitpicking.DiagnosticCheckID, author string, dryRun bool) (nitpicking.ApplyFixResult, error) {
	return w.coreWS.ApplyFix(ctx, checkID, author, dryRun)
}
