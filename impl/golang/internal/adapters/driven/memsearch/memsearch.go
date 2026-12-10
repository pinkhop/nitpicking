// Package memsearch provides the canonical in-memory behavioral adapter for
// core.ForSearchingTickets, enforcing CORE-QUERY-005 and CORE-QUERY-006 recall
// and filter contracts.
package memsearch

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

type workspaceIndex struct {
	generation int64
	docs       map[string]core.SearchDocument
}

// Engine is an in-memory implementation of core.ForSearchingTickets.
type Engine struct {
	mu         sync.RWMutex
	workspaces map[string]*workspaceIndex
}

// New constructs an empty in-memory search engine.
func New() *Engine {
	return &Engine{
		workspaces: make(map[string]*workspaceIndex),
	}
}

func (e *Engine) getOrCreateLocked(workspacePath string) *workspaceIndex {
	ws, ok := e.workspaces[workspacePath]
	if !ok {
		ws = &workspaceIndex{docs: make(map[string]core.SearchDocument)}
		e.workspaces[workspacePath] = ws
	}
	return ws
}

// GetGeneration returns the last indexed mutation generation for workspacePath.
func (e *Engine) GetGeneration(_ context.Context, workspacePath string) (int64, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	ws, ok := e.workspaces[workspacePath]
	if !ok {
		return -1, nil
	}
	return ws.generation, nil
}

// RebuildIndex replaces the search index for workspacePath atomically.
func (e *Engine) RebuildIndex(_ context.Context, workspacePath string, generation int64, docs []core.SearchDocument) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	ws := e.getOrCreateLocked(workspacePath)
	ws.generation = generation
	ws.docs = make(map[string]core.SearchDocument, len(docs))
	for _, doc := range docs {
		ws.docs[doc.TicketID] = cloneDoc(doc)
	}
	return nil
}

// UpsertDocument updates or inserts one ticket's search document.
func (e *Engine) UpsertDocument(_ context.Context, workspacePath string, generation int64, doc core.SearchDocument) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	ws := e.getOrCreateLocked(workspacePath)
	ws.generation = generation
	ws.docs[doc.TicketID] = cloneDoc(doc)
	return nil
}

// DeleteDocument removes a deleted ticket's search document.
func (e *Engine) DeleteDocument(_ context.Context, workspacePath string, generation int64, ticketID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	ws := e.getOrCreateLocked(workspacePath)
	ws.generation = generation
	delete(ws.docs, ticketID)
	return nil
}

// SearchTickets returns matching ticket IDs honoring States, Labels, IncludeComments, and whole-word recall.
func (e *Engine) SearchTickets(_ context.Context, q core.SearchTicketsQuery) ([]string, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	ws, ok := e.workspaces[q.WorkspacePath]
	if !ok {
		return nil, nil
	}

	var matched []string
	for id, doc := range ws.docs {
		if len(q.States) > 0 && !slices.Contains(q.States, doc.State) {
			continue
		}
		if !matchesLabels(doc.Labels, q.Labels) {
			continue
		}
		hit := validation.ContainsWholeWordASCIIFold(doc.Title, q.Query) ||
			validation.ContainsWholeWordASCIIFold(doc.Description, q.Query) ||
			validation.ContainsWholeWordASCIIFold(doc.AcceptanceCriteria, q.Query)
		if !hit && q.IncludeComments {
			for _, c := range doc.Comments {
				if validation.ContainsWholeWordASCIIFold(c.Body, q.Query) {
					hit = true
					break
				}
			}
		}
		if hit {
			matched = append(matched, id)
		}
	}
	slices.Sort(matched)
	return matched, nil
}

// SearchComments returns matching comments ordered by (CreatedAt, TicketID, Comment.ID) ascending.
func (e *Engine) SearchComments(_ context.Context, q core.SearchCommentsQuery) ([]nitpicking.CommentSearchResult, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	ws, ok := e.workspaces[q.WorkspacePath]
	if !ok {
		return nil, nil
	}

	var results []nitpicking.CommentSearchResult
	for id, doc := range ws.docs {
		if q.AllowedTicketIDs != nil {
			if _, allowed := q.AllowedTicketIDs[id]; !allowed {
				continue
			}
		}
		if !matchesLabels(doc.Labels, q.Labels) {
			continue
		}
		for _, c := range doc.Comments {
			if q.AuthorKey != "" && validation.AuthorComparisonKey(c.Author) != q.AuthorKey {
				continue
			}
			if validation.ContainsWholeWordASCIIFold(c.Body, q.Query) {
				results = append(results, nitpicking.CommentSearchResult{
					TicketID: id,
					Comment:  c,
				})
			}
		}
	}

	slices.SortFunc(results, func(a, b nitpicking.CommentSearchResult) int {
		return cmp.Or(
			cmp.Compare(a.Comment.CreatedAt.UnixMilli(), b.Comment.CreatedAt.UnixMilli()),
			strings.Compare(a.TicketID, b.TicketID),
			strings.Compare(a.Comment.ID, b.Comment.ID),
		)
	})
	return results, nil
}

func matchesLabels(labels []core.MaterializedLabel, filters []nitpicking.LabelFilter) bool {
	for _, f := range filters {
		fold := validation.LabelKeyFold(f.Key)
		found := false
		for _, lbl := range labels {
			if lbl.KeyFold != fold {
				continue
			}
			if f.Wildcard || lbl.ValueNorm == validation.LabelValueComparisonKey(f.Value) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func cloneDoc(doc core.SearchDocument) core.SearchDocument {
	out := doc
	out.Labels = slices.Clone(doc.Labels)
	out.Comments = slices.Clone(doc.Comments)
	return out
}
