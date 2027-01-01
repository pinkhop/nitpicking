package core

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

type staticReadSession struct {
	tickets  map[string]StoredTicket
	labels   map[string]map[string]string
	comments map[string][]StoredComment
	rels     map[string]TicketRelationships
	claims   map[string]ClaimRecord
}

// newStaticReadSession serves the rows that a workspace with this reduced state
// and these claims would store. It omits labels, comments, and every text field
// except the title.
func newStaticReadSession(reduced crdt.ReducedState, claims map[string]ClaimRecord) *staticReadSession {
	s := &staticReadSession{
		tickets: make(map[string]StoredTicket, len(reduced.Tickets)),
		labels:  make(map[string]map[string]string),
		rels:    make(map[string]TicketRelationships, len(reduced.Tickets)),
		claims:  claims,
	}
	for tid, mt := range reduced.Tickets {
		var parentCopy *string
		if mt.Parent != nil {
			parentCopy = new(*mt.Parent)
		}
		s.tickets[tid] = StoredTicket{
			TicketID:    mt.TicketID,
			Title:       mt.Title,
			Priority:    mt.Priority,
			State:       mt.State,
			Author:      mt.Author,
			Parent:      parentCopy,
			CreatedAtMS: mt.CreatedAtMS,
		}
		s.rels[tid] = TicketRelationships{
			BlockedBy: slices.Clone(mt.BlockedBy),
			Blocks:    slices.Clone(mt.Blocks),
			RelatedTo: slices.Clone(mt.RelatedTo),
		}
	}
	return s
}

func (s *staticReadSession) Metadata() WorkspaceInfo { return WorkspaceInfo{Prefix: "APP"} }
func (s *staticReadSession) GetTickets(ids []string) (map[string]StoredTicket, error) {
	out := make(map[string]StoredTicket, len(ids))
	for _, id := range ids {
		if st, ok := s.tickets[id]; ok {
			out[id] = st
		}
	}
	return out, nil
}
func (s *staticReadSession) HasTicketIDInHistory(string) (bool, error) { return false, nil }

// QueryTickets applies only the state filter of q.
func (s *staticReadSession) QueryTickets(q TicketQuery) ([]StoredTicket, error) {
	var out []StoredTicket
	for _, id := range slices.Sorted(maps.Keys(s.tickets)) {
		if st := s.tickets[id]; len(q.States) == 0 || slices.Contains(q.States, st.State) {
			out = append(out, st)
		}
	}
	return out, nil
}

func (s *staticReadSession) LoadAncestors(ids []string) (map[string]StoredTicket, error) {
	out := make(map[string]StoredTicket)
	queue := slices.Clone(ids)
	seen := make(map[string]bool)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		st, ok := s.tickets[cur]
		if !ok {
			continue
		}
		out[cur] = st
		if st.Parent != nil && !seen[*st.Parent] {
			queue = append(queue, *st.Parent)
		}
	}
	return out, nil
}

func (s *staticReadSession) LoadSubtrees(rootIDs []string, maxDepth int) (map[string]StoredTicket, error) {
	children := make(map[string][]string)
	for _, st := range s.tickets {
		if st.Parent != nil {
			children[*st.Parent] = append(children[*st.Parent], st.TicketID)
		}
	}
	out := make(map[string]StoredTicket)
	seen := make(map[string]bool)
	var frontier []string
	for _, id := range rootIDs {
		if st, ok := s.tickets[id]; ok && !seen[id] {
			seen[id] = true
			out[id] = st
			frontier = append(frontier, id)
		}
	}
	depth := 0
	for len(frontier) > 0 {
		if maxDepth > 0 && depth >= maxDepth {
			break
		}
		var next []string
		for _, pid := range frontier {
			for _, cid := range children[pid] {
				if seen[cid] {
					continue
				}
				seen[cid] = true
				if st, ok := s.tickets[cid]; ok {
					out[cid] = st
					next = append(next, cid)
				}
			}
		}
		frontier = next
		depth++
	}
	return out, nil
}

func (s *staticReadSession) LoadRelationships(ids []string) (map[string]TicketRelationships, error) {
	out := make(map[string]TicketRelationships, len(ids))
	for _, id := range ids {
		if tr, ok := s.rels[id]; ok {
			out[id] = tr
		}
	}
	return out, nil
}

func (s *staticReadSession) LoadActiveGraph() (ActiveGraph, error) {
	graph := ActiveGraph{Tickets: maps.Clone(s.tickets)}
	for _, id := range slices.Sorted(maps.Keys(s.rels)) {
		for _, blockerID := range slices.Sorted(slices.Values(s.rels[id].BlockedBy)) {
			graph.BlockedBy = append(graph.BlockedBy, [2]string{id, blockerID})
		}
		for _, peerID := range slices.Sorted(slices.Values(s.rels[id].RelatedTo)) {
			if id < peerID {
				graph.Related = append(graph.Related, [2]string{id, peerID})
			}
		}
	}
	return graph, nil
}

func (s *staticReadSession) LoadLabels(ids []string) (map[string]map[string]string, error) {
	out := make(map[string]map[string]string, len(ids))
	for _, id := range ids {
		if lbls, ok := s.labels[id]; ok {
			out[id] = lbls
		}
	}
	return out, nil
}

func (s *staticReadSession) ListLabels(PresenceFilter, PresenceFilter) ([]StoredLabelCount, error) {
	return nil, nil
}

func (s *staticReadSession) GetComment(string) (StoredComment, bool, error) {
	return StoredComment{}, false, nil
}

func (s *staticReadSession) LoadComments(ids []string) (map[string][]StoredComment, error) {
	out := make(map[string][]StoredComment, len(ids))
	for _, id := range ids {
		if comments, ok := s.comments[id]; ok {
			out[id] = comments
		}
	}
	return out, nil
}

func (s *staticReadSession) SearchComments(CommentQuery) ([]StoredComment, error) { return nil, nil }

func (s *staticReadSession) GetClaim(id string) (ClaimRecord, bool, error) {
	cl, ok := s.claims[id]
	return cl, ok, nil
}

func (s *staticReadSession) LoadClaims(ids []string) (map[string]ClaimRecord, error) {
	out := make(map[string]ClaimRecord)
	for _, id := range ids {
		if cl, ok := s.claims[id]; ok {
			out[id] = cl
		}
	}
	return out, nil
}

func (s *staticReadSession) ListClaims() ([]ClaimRecord, error) {
	return slices.Collect(maps.Values(s.claims)), nil
}

func (s *staticReadSession) ReadTallies() (WorkspaceTallies, error) {
	return WorkspaceTallies{}, nil
}

func (s *staticReadSession) OperationsForTickets([]string) ([]crdt.Operation, error) {
	return nil, nil
}
func (s *staticReadSession) AllOperations() ([]crdt.Operation, error) { return nil, nil }

func TestHydrateTicketViews_ParityAndFieldGating(t *testing.T) {
	t.Parallel()

	// Given: a mixed open/deferred/closed graph with direct + inherited blockers, closed blocker,
	// closed/deferred ancestors terminating blocker inheritance, dangling parent, parent cycle,
	// claimed open ticket, and non-open parents with children.
	ts := uint64(1700000000000)
	mkCreate := func(id string, st crdt.State, parent *string, seq uint64) crdt.Operation {
		return crdt.Operation{
			OpID: "op-c-" + id, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: ts + seq}, WallTimeMS: ts + seq,
			Author: "alice", TicketID: id, OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Title " + id, Priority: crdt.PriorityP2, State: st, Parent: parent},
		}
	}
	mkBlock := func(opID, a, b string, dir crdt.BlockingDirection, seq uint64) crdt.Operation {
		return crdt.Operation{
			OpID: opID, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: ts + seq}, WallTimeMS: ts + seq,
			Author: "alice", Endpoints: [2]string{a, b}, OpType: crdt.OpBlockingSet,
			Payload: crdt.Payload{BlockingDirection: dir},
		}
	}

	ops := []crdt.Operation{
		mkCreate("APP-blk001", crdt.StateOpen, nil, 1),
		mkCreate("APP-blk002", crdt.StateClosed, nil, 2),
		mkCreate("APP-blk003", crdt.StateDeferred, nil, 3),
		// Open ancestor blocked by APP-blk001 -> open child blocked directly by APP-blk003 and APP-blk002 (closed).
		mkCreate("APP-par001", crdt.StateOpen, nil, 4),
		mkCreate("APP-kyd001", crdt.StateOpen, new("APP-par001"), 5),
		// Blocked open grandparent -> deferred parent -> open grandchild (deferred stops inheritance).
		mkCreate("APP-gp0001", crdt.StateOpen, nil, 6),
		mkCreate("APP-def001", crdt.StateDeferred, new("APP-gp0001"), 7),
		mkCreate("APP-gc0001", crdt.StateOpen, new("APP-def001"), 8),
		// Blocked open grandparent -> closed parent -> open grandchild (closed stops inheritance).
		mkCreate("APP-gp0002", crdt.StateOpen, nil, 9),
		mkCreate("APP-cls001", crdt.StateClosed, new("APP-gp0002"), 10),
		mkCreate("APP-gc0002", crdt.StateOpen, new("APP-cls001"), 11),
		// Dangling parent & parent cycle.
		mkCreate("APP-dng001", crdt.StateOpen, new("APP-gone00"), 12),
		mkCreate("APP-cyc001", crdt.StateOpen, new("APP-cyc002"), 13),
		mkCreate("APP-cyc002", crdt.StateOpen, new("APP-cyc001"), 14),
		// Claimed open leaf & ready open leaf.
		mkCreate("APP-clm001", crdt.StateOpen, nil, 15),
		mkCreate("APP-rdy001", crdt.StateOpen, nil, 16),
		// Blocking relationships.
		mkBlock("op-b-1", "APP-par001", "APP-blk001", crdt.BlockingABlockedByB, 20),
		mkBlock("op-b-2", "APP-blk003", "APP-kyd001", crdt.BlockingBBlockedByA, 21),
		mkBlock("op-b-3", "APP-blk002", "APP-kyd001", crdt.BlockingBBlockedByA, 22),
		mkBlock("op-b-4", "APP-blk001", "APP-gp0001", crdt.BlockingBBlockedByA, 23),
		mkBlock("op-b-5", "APP-blk001", "APP-gp0002", crdt.BlockingBBlockedByA, 24),
	}
	claims := map[string]ClaimRecord{
		"APP-clm001": {TicketID: "APP-clm001", ClaimAuthor: "bob", ClaimedAtMS: int64(ts + 50)},
		"APP-def001": {TicketID: "APP-def001", ClaimAuthor: "carol", ClaimedAtMS: int64(ts + 51)},
	}

	reduced := crdt.Reduce(ops)
	rm := BuildReadModel(reduced, claims)

	sess := newStaticReadSession(reduced, claims)
	allStored := make([]StoredTicket, 0, len(reduced.Tickets))
	for _, tid := range rm.OrderedIDs {
		allStored = append(allStored, sess.tickets[tid])
	}

	// When: hydrate with all options enabled AND with only includeReadiness enabled.
	fullViews, err := hydrateTicketViews(sess, allStored, hydrateOptions{
		includeLabels:        true,
		includeComments:      true,
		includeRelationships: true,
		includeChildren:      true,
		includeClaims:        true,
		includeReadiness:     true,
	})
	if err != nil {
		t.Fatalf("hydrateTicketViews(full): %v", err)
	}

	readinessOnlyViews, err := hydrateTicketViews(sess, allStored, hydrateOptions{
		includeReadiness: true,
	})
	if err != nil {
		t.Fatalf("hydrateTicketViews(readinessOnly): %v", err)
	}

	// Then: full hydration matches BuildReadModel identically; readiness-only preserves readiness
	// without leaking BlockedBy/Blocks/RelatedTo, ChildCount/Children, or Claimed metadata.
	for _, tid := range rm.OrderedIDs {
		want := rm.Tickets[tid]
		if diff := cmp.Diff(want, fullViews[tid]); diff != "" {
			t.Fatalf("full hydration mismatch for %s (-want +got):\n%s", tid, diff)
		}

		ro := readinessOnlyViews[tid]
		if ro.Ready != want.Ready {
			t.Errorf("%s Ready mismatch: want %v, got %v", tid, want.Ready, ro.Ready)
		}
		if diff := cmp.Diff(want.ReasonsNotReady, ro.ReasonsNotReady); diff != "" {
			t.Errorf("%s ReasonsNotReady mismatch:\n%s", tid, diff)
		}
		if diff := cmp.Diff(want.DirectBlockerIDs, ro.DirectBlockerIDs); diff != "" {
			t.Errorf("%s DirectBlockerIDs mismatch:\n%s", tid, diff)
		}
		if diff := cmp.Diff(want.InheritedBlockerIDs, ro.InheritedBlockerIDs); diff != "" {
			t.Errorf("%s InheritedBlockerIDs mismatch:\n%s", tid, diff)
		}
		if len(ro.BlockedBy) != 0 || len(ro.Blocks) != 0 || len(ro.RelatedTo) != 0 {
			t.Errorf("%s leaked relationships when includeRelationships=false: %+v %+v %+v", tid, ro.BlockedBy, ro.Blocks, ro.RelatedTo)
		}
		if ro.ChildCount != 0 || len(ro.Children) != 0 {
			t.Errorf("%s leaked children when includeChildren=false: count=%d children=%v", tid, ro.ChildCount, ro.Children)
		}
		if ro.Claimed || ro.ClaimAuthor != nil || ro.ClaimedAtMS != nil {
			t.Errorf("%s leaked claim metadata when includeClaims=false: claimed=%v author=%v", tid, ro.Claimed, ro.ClaimAuthor)
		}
	}
}

// TestHydrateTicketViews_TicketWithEveryField_CopiesEachFromItsRow states the view as a literal.
// Every value differs from the others, so a field filled from the wrong column is caught.
func TestHydrateTicketViews_TicketWithEveryField_CopiesEachFromItsRow(t *testing.T) {
	t.Parallel()

	// Given
	target := StoredTicket{
		TicketID: "APP-target", Title: "A title", Description: "A description", AcceptanceCriteria: "Some criteria",
		Priority: crdt.PriorityP1, State: crdt.StateOpen, Author: "alice", Parent: new("APP-par001"), CreatedAtMS: 1_001,
	}
	session := &staticReadSession{
		tickets: map[string]StoredTicket{
			"APP-target": target,
			"APP-par001": {TicketID: "APP-par001", State: crdt.StateOpen},
			"APP-kyd001": {TicketID: "APP-kyd001", State: crdt.StateOpen, Parent: new("APP-target")},
			"APP-blk001": {TicketID: "APP-blk001", State: crdt.StateOpen},
			"APP-blk002": {TicketID: "APP-blk002", State: crdt.StateOpen},
		},
		labels: map[string]map[string]string{"APP-target": {"Area": "core"}},
		comments: map[string][]StoredComment{"APP-target": {
			{CommentID: "APP-target-c000001", Author: "carol", Body: "First", CreatedAtMS: 1_002, PossiblyDivergedSlots: []string{"title"}},
			{CommentID: "APP-target-c000002", Author: "dave", Body: "Second", CreatedAtMS: 1_003},
		}},
		rels: map[string]TicketRelationships{
			"APP-target": {BlockedBy: []string{"APP-blk001"}, Blocks: []string{"APP-blkd01"}, RelatedTo: []string{"APP-rel001"}},
			"APP-par001": {BlockedBy: []string{"APP-blk002"}},
		},
		claims: map[string]ClaimRecord{"APP-target": {TicketID: "APP-target", ClaimAuthor: "bob", ClaimedAtMS: 1_004}},
	}

	// When
	views, err := hydrateTicketViews(session, []StoredTicket{target}, hydrateOptions{
		includeLabels:        true,
		includeComments:      true,
		includeRelationships: true,
		includeChildren:      true,
		includeClaims:        true,
		includeReadiness:     true,
	})
	// Then
	if err != nil {
		t.Fatalf("hydrateTicketViews: %v", err)
	}
	want := &TicketView{
		TicketID:            "APP-target",
		Title:               "A title",
		Description:         "A description",
		AcceptanceCriteria:  "Some criteria",
		Priority:            crdt.PriorityP1,
		State:               crdt.StateOpen,
		Author:              "alice",
		Parent:              new("APP-par001"),
		Labels:              map[string]string{"Area": "core"},
		LabelKeysLower:      map[string]string{"area": "Area"},
		CreatedAtMS:         1_001,
		ReasonsNotReady:     []string{"claimed", "blocked", "ancestor_blocked", "descendants_open"},
		DirectBlockerIDs:    []string{"APP-blk001"},
		InheritedBlockerIDs: []string{"APP-blk002"},
		Claimed:             true,
		ClaimAuthor:         new("bob"),
		ClaimedAtMS:         new(int64(1_004)),
		BlockedBy:           []string{"APP-blk001"},
		Blocks:              []string{"APP-blkd01"},
		RelatedTo:           []string{"APP-rel001"},
		Comments: []CommentView{
			{CommentID: "APP-target-c000001", Author: "carol", Body: "First", CreatedAtMS: 1_002, PossiblyDivergedSlots: []string{"title"}},
			{CommentID: "APP-target-c000002", Author: "dave", Body: "Second", CreatedAtMS: 1_003, PossiblyDivergedSlots: []string{}},
		},
		ChildCount: 1,
		Children:   []string{"APP-kyd001"},
	}
	if diff := cmp.Diff(want, views["APP-target"]); diff != "" {
		t.Errorf("view (-want +got):\n%s", diff)
	}
}

// TestBuildReadModel_TicketWithEveryField_CopiesEachFromTheReducedState does the same for the
// rows that BuildReadModel makes from a reduced state.
func TestBuildReadModel_TicketWithEveryField_CopiesEachFromTheReducedState(t *testing.T) {
	t.Parallel()

	// Given
	reduced := crdt.ReducedState{Tickets: map[string]*crdt.MaterializedTicket{
		"APP-target": {
			TicketID: "APP-target", Title: "A title", Description: "A description", AcceptanceCriteria: "Some criteria",
			Priority: crdt.PriorityP1, State: crdt.StateOpen, Author: "alice", Parent: new("APP-par001"), CreatedAtMS: 1_001,
			Labels: map[string]string{"Area": "core"}, LabelKeysLower: map[string]string{"area": "Area"},
			BlockedBy: []string{"APP-blk001"}, Blocks: []string{"APP-blkd01"}, RelatedTo: []string{"APP-rel001"},
			Comments: []crdt.ReducedComment{
				{CommentID: "APP-target-c000001", Author: "carol", Body: "First", CreatedAtMS: 1_002, PossiblyDivergedSlots: []string{"title"}},
				{CommentID: "APP-target-c000002", Author: "dave", Body: "Second", CreatedAtMS: 1_003},
			},
		},
		"APP-par001": {TicketID: "APP-par001", State: crdt.StateOpen, BlockedBy: []string{"APP-blk002"}},
		"APP-kyd001": {TicketID: "APP-kyd001", State: crdt.StateOpen, Parent: new("APP-target")},
		"APP-blk001": {TicketID: "APP-blk001", State: crdt.StateOpen},
		"APP-blk002": {TicketID: "APP-blk002", State: crdt.StateOpen},
	}}
	claims := map[string]ClaimRecord{"APP-target": {TicketID: "APP-target", ClaimAuthor: "bob", ClaimedAtMS: 1_004}}

	// When
	got := BuildReadModel(reduced, claims).Tickets["APP-target"]

	// Then
	want := &TicketView{
		TicketID:            "APP-target",
		Title:               "A title",
		Description:         "A description",
		AcceptanceCriteria:  "Some criteria",
		Priority:            crdt.PriorityP1,
		State:               crdt.StateOpen,
		Author:              "alice",
		Parent:              new("APP-par001"),
		Labels:              map[string]string{"Area": "core"},
		LabelKeysLower:      map[string]string{"area": "Area"},
		CreatedAtMS:         1_001,
		ReasonsNotReady:     []string{"claimed", "blocked", "ancestor_blocked", "descendants_open"},
		DirectBlockerIDs:    []string{"APP-blk001"},
		InheritedBlockerIDs: []string{"APP-blk002"},
		Claimed:             true,
		ClaimAuthor:         new("bob"),
		ClaimedAtMS:         new(int64(1_004)),
		BlockedBy:           []string{"APP-blk001"},
		Blocks:              []string{"APP-blkd01"},
		RelatedTo:           []string{"APP-rel001"},
		Comments: []CommentView{
			{CommentID: "APP-target-c000001", Author: "carol", Body: "First", CreatedAtMS: 1_002, PossiblyDivergedSlots: []string{"title"}},
			{CommentID: "APP-target-c000002", Author: "dave", Body: "Second", CreatedAtMS: 1_003, PossiblyDivergedSlots: []string{}},
		},
		ChildCount: 1,
		Children:   []string{"APP-kyd001"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("view (-want +got):\n%s", diff)
	}
}

// readinessResult is everything the readiness rules decide about one ticket.
type readinessResult struct {
	Ready               bool
	ReasonsNotReady     []string
	DirectBlockerIDs    []string
	InheritedBlockerIDs []string
}

func readinessOf(tv *TicketView) readinessResult {
	return readinessResult{
		Ready:               tv.Ready,
		ReasonsNotReady:     tv.ReasonsNotReady,
		DirectBlockerIDs:    tv.DirectBlockerIDs,
		InheritedBlockerIDs: tv.InheritedBlockerIDs,
	}
}

// TestReadinessRules_TicketNeighborhoods_ReportSpecifiedReasons states what
// NP-READINESS-002 through NP-READINESS-005 require as literal results. BuildReadModel and
// hydrateTicketViews share the rules, the rows that the rules look things up in, and the
// conversion of rows to views, so comparing them with each other cannot reveal a mistake in
// any of those.
func TestReadinessRules_TicketNeighborhoods_ReportSpecifiedReasons(t *testing.T) {
	t.Parallel()

	const target = "APP-target"
	open, deferred, closed := crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed
	tests := []struct {
		name    string
		tickets []crdt.MaterializedTicket
		claimed []string
		want    readinessResult
	}{
		{
			name:    "open leaf is ready",
			tickets: []crdt.MaterializedTicket{{TicketID: target, State: open}},
			want:    readinessResult{Ready: true, ReasonsNotReady: []string{}},
		},
		{
			name: "deferred ticket reports only deferred",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: deferred, Parent: new("APP-gone00"), BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-blk001", State: open},
				{TicketID: "APP-kyd001", State: open, Parent: new(target)},
			},
			claimed: []string{target},
			want:    readinessResult{ReasonsNotReady: []string{"deferred"}},
		},
		{
			name: "closed ticket reports only closed",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: closed, Parent: new("APP-gone00"), BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-blk001", State: open},
				{TicketID: "APP-kyd001", State: open, Parent: new(target)},
			},
			claimed: []string{target},
			want:    readinessResult{ReasonsNotReady: []string{"closed"}},
		},
		{
			name:    "claimed ticket",
			tickets: []crdt.MaterializedTicket{{TicketID: target, State: open}},
			claimed: []string{target},
			want:    readinessResult{ReasonsNotReady: []string{"claimed"}},
		},
		{
			name: "claims on the parent and blocker do not count as claims on the ticket",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-par001"), BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-par001", State: open},
				{TicketID: "APP-blk001", State: closed},
			},
			claimed: []string{"APP-par001", "APP-blk001"},
			want:    readinessResult{Ready: true, ReasonsNotReady: []string{}},
		},
		{
			name: "open and deferred blockers block, closed and missing ones do not",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, BlockedBy: []string{"APP-gone00", "APP-blk003", "APP-blk002", "APP-blk001"}},
				{TicketID: "APP-blk001", State: open},
				{TicketID: "APP-blk002", State: closed},
				{TicketID: "APP-blk003", State: deferred},
			},
			want: readinessResult{
				ReasonsNotReady:  []string{"blocked"},
				DirectBlockerIDs: []string{"APP-blk001", "APP-blk003"},
			},
		},
		{
			name: "closed and missing blockers of the ticket and its parent leave it ready",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-par001"), BlockedBy: []string{"APP-blk001", "APP-gone00"}},
				{TicketID: "APP-par001", State: open, BlockedBy: []string{"APP-blk001", "APP-gone00"}},
				{TicketID: "APP-blk001", State: closed},
			},
			want: readinessResult{Ready: true, ReasonsNotReady: []string{}},
		},
		{
			name: "blockers of every open ancestor are inherited once, without the direct ones",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-par001"), BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-par001", State: open, Parent: new("APP-gp0001"), BlockedBy: []string{"APP-blk003", "APP-blk001"}},
				{TicketID: "APP-gp0001", State: open, BlockedBy: []string{"APP-blk003", "APP-blk002"}},
				{TicketID: "APP-blk001", State: open},
				{TicketID: "APP-blk002", State: deferred},
				{TicketID: "APP-blk003", State: open},
			},
			want: readinessResult{
				ReasonsNotReady:     []string{"blocked", "ancestor_blocked"},
				DirectBlockerIDs:    []string{"APP-blk001"},
				InheritedBlockerIDs: []string{"APP-blk002", "APP-blk003"},
			},
		},
		{
			name: "an ancestor sharing the direct blocker is still ancestor_blocked",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-par001"), BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-par001", State: open, BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-blk001", State: open},
			},
			want: readinessResult{
				ReasonsNotReady:  []string{"blocked", "ancestor_blocked"},
				DirectBlockerIDs: []string{"APP-blk001"},
			},
		},
		{
			name: "a closed ancestor ends the walk before its own and higher blockers",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-par001")},
				{TicketID: "APP-par001", State: open, Parent: new("APP-gp0001"), BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-gp0001", State: closed, Parent: new("APP-gp0002"), BlockedBy: []string{"APP-blk002"}},
				{TicketID: "APP-gp0002", State: deferred, BlockedBy: []string{"APP-blk002"}},
				{TicketID: "APP-blk001", State: open},
				{TicketID: "APP-blk002", State: open},
			},
			want: readinessResult{
				ReasonsNotReady:     []string{"ancestor_blocked", "ancestor_closed"},
				InheritedBlockerIDs: []string{"APP-blk001"},
			},
		},
		{
			name: "a deferred ancestor ends the walk before its own and higher blockers",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-par001")},
				{TicketID: "APP-par001", State: deferred, Parent: new("APP-gp0001"), BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-gp0001", State: closed, BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-blk001", State: open},
			},
			want: readinessResult{ReasonsNotReady: []string{"ancestor_deferred"}},
		},
		{
			name: "missing ancestor above an open parent",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-par001")},
				{TicketID: "APP-par001", State: open, Parent: new("APP-gone00")},
			},
			want: readinessResult{ReasonsNotReady: []string{"ancestor_missing"}},
		},
		{
			name: "parent cycle above the ticket",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-cyc001")},
				{TicketID: "APP-cyc001", State: open, Parent: new("APP-cyc002")},
				{TicketID: "APP-cyc002", State: open, Parent: new("APP-cyc001")},
			},
			want: readinessResult{ReasonsNotReady: []string{"ancestor_cycle"}},
		},
		{
			name: "parent cycle through the ticket makes the other member a descendant",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-cyc001")},
				{TicketID: "APP-cyc001", State: open, Parent: new(target)},
			},
			want: readinessResult{ReasonsNotReady: []string{"ancestor_cycle", "descendants_open"}},
		},
		{
			name: "a blocked ticket in a parent cycle is not its own blocked ancestor",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open, Parent: new("APP-cyc001"), BlockedBy: []string{"APP-blk001"}},
				{TicketID: "APP-cyc001", State: open, Parent: new(target)},
				{TicketID: "APP-blk001", State: open},
			},
			want: readinessResult{
				ReasonsNotReady:  []string{"blocked", "ancestor_cycle", "descendants_open"},
				DirectBlockerIDs: []string{"APP-blk001"},
			},
		},
		{
			name: "open and deferred descendants at any depth are both reported",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open},
				{TicketID: "APP-kyd001", State: closed, Parent: new(target)},
				{TicketID: "APP-gc0001", State: deferred, Parent: new("APP-kyd001")},
				{TicketID: "APP-gc0002", State: open, Parent: new("APP-gc0001")},
			},
			want: readinessResult{ReasonsNotReady: []string{"descendants_open", "descendants_deferred"}},
		},
		{
			name: "deferred and closed descendants without an open one",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open},
				{TicketID: "APP-kyd001", State: closed, Parent: new(target)},
				{TicketID: "APP-kyd002", State: deferred, Parent: new(target)},
			},
			want: readinessResult{ReasonsNotReady: []string{"descendants_deferred"}},
		},
		{
			name: "descendants that are all closed",
			tickets: []crdt.MaterializedTicket{
				{TicketID: target, State: open},
				{TicketID: "APP-kyd001", State: closed, Parent: new(target)},
				{TicketID: "APP-gc0001", State: closed, Parent: new("APP-kyd001")},
			},
			want: readinessResult{ReasonsNotReady: []string{"descendants_closed"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			reduced := crdt.ReducedState{Tickets: make(map[string]*crdt.MaterializedTicket)}
			for _, mt := range tc.tickets {
				reduced.Tickets[mt.TicketID] = &mt
			}
			claims := make(map[string]ClaimRecord)
			for _, tid := range tc.claimed {
				claims[tid] = ClaimRecord{TicketID: tid, ClaimAuthor: "bob", ClaimedAtMS: 1}
			}
			session := newStaticReadSession(reduced, claims)

			// When
			fullView := BuildReadModel(reduced, claims).Tickets[target]
			boundedViews, err := hydrateTicketViews(session, []StoredTicket{session.tickets[target]}, hydrateOptions{includeReadiness: true})
			if err != nil {
				t.Fatalf("hydrateTicketViews: %v", err)
			}

			// Then
			if diff := cmp.Diff(tc.want, readinessOf(fullView)); diff != "" {
				t.Errorf("BuildReadModel readiness (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.want, readinessOf(boundedViews[target])); diff != "" {
				t.Errorf("hydrateTicketViews readiness (-want +got):\n%s", diff)
			}
		})
	}
}

// TestHydrateTicketViews_GeneratedWorkspaces_BoundedLoadMatchesFullLoad checks loading only:
// that hydrateTicketViews loads every row that readiness depends on. It compares readiness from
// that bounded load with readiness from every row of the workspace, which BuildReadModel has.
// Both sides use the same rules, lookup, and view builder, so a mistake in those can change both
// alike and leave this test passing. TestReadinessRules_TicketNeighborhoods_ReportSpecifiedReasons
// tests them against literal results.
func TestHydrateTicketViews_GeneratedWorkspaces_BoundedLoadMatchesFullLoad(t *testing.T) {
	t.Parallel()

	// Every reason must occur in the generated workspaces, and so must every pair
	// of reasons that one ticket can report together, because only such a ticket
	// needs the rows for both. Otherwise a load that one reason depends on could be
	// missing without failing the test.
	exercised := make(map[string]int)

	for seed := range uint64(generatedHistories) {
		// Given: each replica's workspace, and the workspace that merges them all.
		replicas := generateReplicaHistories(seed, historyShape{tickets: 6, steps: 60, writeParents: true})
		workspaces := append(slices.Clone(replicas), requireValidUnion(t, replicas...))
		rng := rand.New(rand.NewPCG(seed, 1))

		for i, ops := range workspaces {
			reduced := crdt.Reduce(ops)
			claims := make(map[string]ClaimRecord)
			for _, tid := range slices.Sorted(maps.Keys(reduced.Tickets)) {
				if rng.IntN(3) == 0 {
					claims[tid] = ClaimRecord{TicketID: tid, ClaimAuthor: "dave", ClaimedAtMS: 1}
				}
			}
			sess := newStaticReadSession(reduced, claims)
			for _, tr := range sess.rels {
				slices.Reverse(tr.BlockedBy) // ReadSession promises no order.
			}
			var stored []StoredTicket
			for _, tid := range slices.Sorted(maps.Keys(sess.tickets)) {
				stored = append(stored, sess.tickets[tid])
			}

			// When: hydrateTicketViews gets every ticket at once, and then one
			// ticket at a time with only the neighborhood loaded for that ticket.
			want := make(map[string]readinessResult)
			for tid, tv := range BuildReadModel(reduced, claims).Tickets {
				want[tid] = readinessOf(tv)
			}
			together := make(map[string]readinessResult)
			views, err := hydrateTicketViews(sess, stored, hydrateOptions{includeReadiness: true})
			if err != nil {
				t.Fatalf("seed %d, workspace %d: hydrateTicketViews(all tickets): %v", seed, i, err)
			}
			for tid, tv := range views {
				together[tid] = readinessOf(tv)
			}
			alone := make(map[string]readinessResult)
			for _, st := range stored {
				views, err := hydrateTicketViews(sess, []StoredTicket{st}, hydrateOptions{includeReadiness: true})
				if err != nil {
					t.Fatalf("seed %d, workspace %d: hydrateTicketViews(%s): %v", seed, i, st.TicketID, err)
				}
				for tid, tv := range views {
					alone[tid] = readinessOf(tv)
				}
			}

			// Then
			if diff := cmp.Diff(want, together); diff != "" {
				t.Fatalf("seed %d, workspace %d: tickets hydrated together (-full load +bounded load):\n%s", seed, i, diff)
			}
			if diff := cmp.Diff(want, alone); diff != "" {
				t.Fatalf("seed %d, workspace %d: tickets hydrated alone (-full load +bounded load):\n%s", seed, i, diff)
			}
			for _, result := range want {
				for first, reason := range result.ReasonsNotReady {
					exercised[reason]++
					for _, later := range result.ReasonsNotReady[first+1:] {
						exercised[reason+" before "+later]++
					}
				}
				if result.Ready {
					exercised["ready"]++
				}
				if len(result.DirectBlockerIDs) > 1 {
					exercised["several direct blockers"]++
				}
				if len(result.InheritedBlockerIDs) > 1 {
					exercised["several inherited blockers"]++
				}
			}
		}
	}

	wantExercised := []string{"ready", "closed", "deferred", "several direct blockers", "several inherited blockers"}
	// The canonical order of NP-READINESS-003.
	openReasons := []string{
		"claimed", "blocked", "ancestor_blocked",
		"ancestor_closed", "ancestor_deferred", "ancestor_missing", "ancestor_cycle",
		"descendants_open", "descendants_deferred", "descendants_closed",
	}
	// The ancestor walk stops for only one reason, and descendants_closed means
	// that no descendant is open or deferred.
	exclusive := [][]string{
		{"ancestor_closed", "ancestor_deferred", "ancestor_missing", "ancestor_cycle"},
		{"descendants_open", "descendants_closed"},
		{"descendants_deferred", "descendants_closed"},
	}
	for first, reason := range openReasons {
		wantExercised = append(wantExercised, reason)
		for _, later := range openReasons[first+1:] {
			if !slices.ContainsFunc(exclusive, func(group []string) bool {
				return slices.Contains(group, reason) && slices.Contains(group, later)
			}) {
				wantExercised = append(wantExercised, reason+" before "+later)
			}
		}
	}
	slices.Sort(wantExercised)
	if diff := cmp.Diff(wantExercised, slices.Sorted(maps.Keys(exercised))); diff != "" {
		t.Errorf("readiness results exercised (-want +got):\n%s", diff)
	}
}

// staticReader serves one staticReadSession as the only workspace.
type staticReader struct{ session *staticReadSession }

func (r staticReader) OpenRead(_ context.Context, _ DiscoveryOptions, fn func(ReadSession) error) error {
	return fn(r.session)
}

// TestService_RelSummaryAndGraph_GeneratedWorkspaces_MatchWholeGraphWithoutClosedTickets
// compares the default result, built from the few closed tickets it loads, with the
// result of building the same views from every ticket and then dropping the closed ones.
func TestService_RelSummaryAndGraph_GeneratedWorkspaces_MatchWholeGraphWithoutClosedTickets(t *testing.T) {
	t.Parallel()

	exercised := make(map[string]bool)
	for seed := range uint64(generatedHistories) {
		// Given
		replicas := generateReplicaHistories(seed, historyShape{tickets: 6, steps: 60, writeParents: true})
		reduced := crdt.Reduce(requireValidUnion(t, replicas...))
		rng := rand.New(rand.NewPCG(seed, 1))
		claims := make(map[string]ClaimRecord)
		for _, tid := range slices.Sorted(maps.Keys(reduced.Tickets)) {
			if rng.IntN(3) == 0 {
				claims[tid] = ClaimRecord{TicketID: tid, ClaimAuthor: "dave", ClaimedAtMS: 1}
			}
		}
		session := newStaticReadSession(reduced, claims)
		svc := &Service{reader: staticReader{session}}

		model := BuildReadModel(reduced, claims)
		included := make(map[string]*TicketView)
		var wantNodes []*TicketView
		for _, tid := range model.OrderedIDs {
			if tv := model.Tickets[tid]; tv.State != crdt.StateClosed {
				included[tid] = tv
				wantNodes = append(wantNodes, tv)
			}
		}
		wantSummary := RelSummaryResult{
			Hierarchies:     buildHierarchyComponents(included, model.Tickets),
			BlockingChains:  buildBlockingChainComponents(included, model.ActiveBlockedBy),
			RelatedClusters: buildRelatedClusters(included, model.ActiveRelated),
		}
		wholeGraph, err := svc.RelGraph(t.Context(), SharedOptions{}, true)
		if err != nil {
			t.Fatalf("seed %d: given RelGraph of every ticket: %v", seed, err)
		}
		var wantEdges []GraphEdge
		for _, edge := range wholeGraph.Edges {
			if included[edge.SourceID] != nil && (edge.Dangling || included[edge.TargetID] != nil) {
				wantEdges = append(wantEdges, edge)
				exercised[edge.EdgeType] = true
				exercised["dangling"] = exercised["dangling"] || edge.Dangling
			} else {
				exercised["edge to a closed ticket"] = true
			}
		}

		// When
		gotSummary, summaryErr := svc.RelSummary(t.Context(), SharedOptions{}, false)
		gotGraph, graphErr := svc.RelGraph(t.Context(), SharedOptions{}, false)

		// Then
		if summaryErr != nil || graphErr != nil {
			t.Fatalf("seed %d: RelSummary: %v; RelGraph: %v", seed, summaryErr, graphErr)
		}
		if diff := cmp.Diff(wantSummary, gotSummary); diff != "" {
			t.Fatalf("seed %d: RelSummary (-want +got):\n%s", seed, diff)
		}
		// The stored session holds no labels or comments.
		ignoreUnstored := cmpopts.IgnoreFields(TicketView{}, "Labels", "LabelKeysLower", "Comments", "Description", "AcceptanceCriteria")
		if diff := cmp.Diff(wantNodes, gotGraph.Nodes, ignoreUnstored, cmpopts.EquateEmpty()); diff != "" {
			t.Fatalf("seed %d: RelGraph nodes (-want +got):\n%s", seed, diff)
		}
		if diff := cmp.Diff(wantEdges, gotGraph.Edges); diff != "" {
			t.Fatalf("seed %d: RelGraph edges (-want +got):\n%s", seed, diff)
		}
	}

	for _, kind := range []string{"parent", "blocked_by", "related_to", "dangling", "edge to a closed ticket"} {
		if !exercised[kind] {
			t.Errorf("no generated workspace has this kind of edge: %s", kind)
		}
	}
}

// recordingReadSession records the IDs passed to the loads whose size depends on the
// neighborhood that hydrateTicketViews selects.
type recordingReadSession struct {
	*staticReadSession
	relationshipIDs []string
	ticketIDs       []string
}

func (s *recordingReadSession) LoadRelationships(ids []string) (map[string]TicketRelationships, error) {
	s.relationshipIDs = append(s.relationshipIDs, ids...)
	return s.staticReadSession.LoadRelationships(ids)
}

func (s *recordingReadSession) GetTickets(ids []string) (map[string]StoredTicket, error) {
	s.ticketIDs = append(s.ticketIDs, ids...)
	return s.staticReadSession.GetTickets(ids)
}

func TestHydrateTicketViews_ReadinessOnly_LoadsOnlyRowsTheRulesRead(t *testing.T) {
	t.Parallel()

	// Given: a ticket with a child, below an open parent and a closed grandparent, where
	// each has its own blocker and the child also blocks the ticket
	reduced := crdt.ReducedState{Tickets: make(map[string]*crdt.MaterializedTicket)}
	for _, mt := range []crdt.MaterializedTicket{
		{TicketID: "APP-target", State: crdt.StateOpen, Parent: new("APP-par001"), BlockedBy: []string{"APP-blk001", "APP-kyd001"}},
		{TicketID: "APP-par001", State: crdt.StateOpen, Parent: new("APP-gp0001"), BlockedBy: []string{"APP-blk002"}},
		{TicketID: "APP-gp0001", State: crdt.StateClosed, BlockedBy: []string{"APP-blk003"}},
		{TicketID: "APP-kyd001", State: crdt.StateOpen, Parent: new("APP-target"), BlockedBy: []string{"APP-blk004"}},
		{TicketID: "APP-blk001", State: crdt.StateOpen, BlockedBy: []string{"APP-blk004"}},
		{TicketID: "APP-blk002", State: crdt.StateOpen},
		{TicketID: "APP-blk003", State: crdt.StateOpen},
		{TicketID: "APP-blk004", State: crdt.StateOpen},
	} {
		reduced.Tickets[mt.TicketID] = &mt
	}
	session := &recordingReadSession{staticReadSession: newStaticReadSession(reduced, nil)}
	target := session.tickets["APP-target"]

	// When
	_, err := hydrateTicketViews(session, []StoredTicket{target}, hydrateOptions{includeReadiness: true})
	// Then: relationships come only from the ticket and its open ancestors, and tickets only
	// from the blockers that those relationships name and that are not loaded yet
	if err != nil {
		t.Fatalf("hydrateTicketViews: %v", err)
	}
	slices.Sort(session.relationshipIDs)
	if diff := cmp.Diff([]string{"APP-par001", "APP-target"}, session.relationshipIDs); diff != "" {
		t.Errorf("IDs passed to LoadRelationships (-want +got):\n%s", diff)
	}
	slices.Sort(session.ticketIDs)
	if diff := cmp.Diff([]string{"APP-blk001", "APP-blk002"}, session.ticketIDs); diff != "" {
		t.Errorf("IDs passed to GetTickets (-want +got):\n%s", diff)
	}
}

// BenchmarkReadiness measures the two ways to compute readiness for every ticket of a
// workspace of 341 tickets: a five-level hierarchy with four children per parent, in
// which every ticket has blockers.
func BenchmarkReadiness(b *testing.B) {
	reduced := crdt.ReducedState{Tickets: make(map[string]*crdt.MaterializedTicket)}
	const ticketCount = 1 + 4 + 16 + 64 + 256
	ticketID := func(i int) string { return fmt.Sprintf("APP-%06d", i) }
	states := []crdt.State{crdt.StateOpen, crdt.StateOpen, crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed}
	for i := range ticketCount {
		mt := &crdt.MaterializedTicket{TicketID: ticketID(i), State: crdt.StateOpen}
		if i > 0 {
			mt.Parent = new(ticketID((i - 1) / 4))
		}
		if 4*i+1 >= ticketCount { // Only leaves vary in state, so that every ancestor walk reaches the root.
			mt.State = states[i%len(states)]
		}
		for offset := range 3 {
			mt.BlockedBy = append(mt.BlockedBy, ticketID((i+7*(offset+1))%ticketCount))
		}
		reduced.Tickets[mt.TicketID] = mt
	}
	claims := map[string]ClaimRecord{ticketID(ticketCount - 1): {TicketID: ticketID(ticketCount - 1), ClaimAuthor: "bob", ClaimedAtMS: 1}}
	session := newStaticReadSession(reduced, claims)
	stored := slices.Collect(maps.Values(session.tickets))

	b.Run("BuildReadModel", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			BuildReadModel(reduced, claims)
		}
	})
	b.Run("hydrateTicketViews", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := hydrateTicketViews(session, stored, hydrateOptions{includeReadiness: true}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
