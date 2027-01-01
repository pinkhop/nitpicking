//go:build boundary

package sqlite_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// The history workspace holds two closed tickets that nothing unclosed refers to, and
// closed tickets that open or deferred tickets do refer to. Every title and comment
// contains "common". No ticket shares a bucket with another, and the same holds for labels,
// relationships, and comments.
const (
	historyOpenID       = "APP-000001" // Labeled area:storage and claimed.
	historyChildID      = "APP-000002" // Closed child of the open ticket.
	historyGrandchildID = "APP-000003" // Closed child of that child.
	historyDeferredID   = "APP-000004" // Labeled area:storage. Child of the closed parent.
	historyParentID     = "APP-000005" // Closed.
	historyBlockerID    = "APP-000006" // Closed. Blocks the open ticket.
	historyLabeledID    = "APP-000007" // Closed. Labeled area:storage.
	historyArchiveID    = "APP-000008" // Closed. Not referred to.
	historyArchivedID   = "APP-000009" // Closed child of the archive, and related to it.
	historyBlockedID    = "APP-00000a" // Closed. Blocked by the open ticket.
	historyRelatedID    = "APP-00000c" // Closed. Related to the open ticket.
)

func seedHistoryWorkspace(t *testing.T) (store *sqlite.Store, dir, dbPath string) {
	t.Helper()
	tickets := []struct {
		id     string
		state  crdt.State
		parent *string
	}{
		{historyOpenID, crdt.StateOpen, nil},
		{historyChildID, crdt.StateClosed, new(historyOpenID)},
		{historyGrandchildID, crdt.StateClosed, new(historyChildID)},
		{historyParentID, crdt.StateClosed, nil},
		{historyDeferredID, crdt.StateDeferred, new(historyParentID)},
		{historyBlockerID, crdt.StateClosed, nil},
		{historyLabeledID, crdt.StateClosed, nil},
		{historyArchiveID, crdt.StateClosed, nil},
		{historyArchivedID, crdt.StateClosed, new(historyArchiveID)},
		{historyBlockedID, crdt.StateClosed, nil},
		{historyRelatedID, crdt.StateClosed, nil},
	}
	bucketOwners := make(map[string]map[int]string)
	requireOwnBucket := func(table, pk string) {
		if bucketOwners[table] == nil {
			bucketOwners[table] = make(map[int]string)
		}
		if other, taken := bucketOwners[table][testBucketOf(pk)]; taken {
			t.Fatalf("given %s rows in separate buckets, but %q and %q share one", table, pk, other)
		}
		bucketOwners[table][testBucketOf(pk)] = pk
	}

	var ops []crdt.Operation
	for _, ticket := range tickets {
		commentID := ticket.id + "-c000001"
		requireOwnBucket("tickets", ticket.id)
		requireOwnBucket("ticket_comments", commentID)
		ops = append(ops,
			crdt.Operation{
				OpID: "op-create-" + ticket.id, TicketID: ticket.id, OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Common work", Priority: crdt.PriorityP2, State: ticket.state, Parent: ticket.parent},
			},
			crdt.Operation{
				OpID: "op-comment-" + ticket.id, CausalParent: new("op-create-" + ticket.id), TicketID: ticket.id, OpType: crdt.OpCommentAdd,
				Payload: crdt.Payload{CommentID: commentID, CommentBody: "Common remark"},
			},
		)
	}
	for _, id := range []string{historyOpenID, historyDeferredID, historyLabeledID} {
		requireOwnBucket("ticket_labels", id+"\x00area")
		ops = append(ops, crdt.Operation{
			OpID: "op-label-" + id, CausalParent: new("op-create-" + id), TicketID: id, OpType: crdt.OpLabelSet,
			Payload: crdt.Payload{LabelKey: "area", LabelValue: "storage"},
		})
	}
	requireOwnBucket("ticket_relationships", "blk\x00"+historyOpenID+"\x00"+historyBlockerID)
	requireOwnBucket("ticket_relationships", "blk\x00"+historyBlockedID+"\x00"+historyOpenID)
	requireOwnBucket("ticket_relationships", "rel\x00"+historyOpenID+"\x00"+historyRelatedID)
	requireOwnBucket("ticket_relationships", "rel\x00"+historyArchiveID+"\x00"+historyArchivedID)
	ops = append(ops,
		crdt.Operation{
			OpID: "op-blocking", Endpoints: [2]string{historyOpenID, historyBlockerID}, OpType: crdt.OpBlockingSet,
			Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
		},
		crdt.Operation{
			OpID: "op-blocked", Endpoints: [2]string{historyOpenID, historyBlockedID}, OpType: crdt.OpBlockingSet,
			Payload: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
		},
		crdt.Operation{
			OpID: "op-related-open", Endpoints: [2]string{historyOpenID, historyRelatedID}, OpType: crdt.OpRelatedSet,
			Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
		},
		crdt.Operation{
			OpID: "op-related", Endpoints: [2]string{historyArchiveID, historyArchivedID}, OpType: crdt.OpRelatedSet,
			Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
		},
	)

	store = sqlite.NewStore()
	dir = seedOperations(t, store, ops)
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, func(w core.WriteSession) error {
		return w.PutClaim(core.ClaimRecord{TicketID: historyOpenID, ClaimAuthor: "bob", ClaimedAtMS: 1})
	}); err != nil {
		t.Fatalf("given a claim: %v", err)
	}
	return store, dir, filepath.Join(dir, ".np", "replica.npdb")
}

// historyCommand runs one read command and returns its result.
type historyCommand func(*core.Service, core.SharedOptions) (any, error)

func historyCommands(t *testing.T) map[string]historyCommand {
	open := []string{"open"}
	search := func(req core.QuerySearchRequest) historyCommand {
		return func(svc *core.Service, shared core.SharedOptions) (any, error) {
			req.Shared = shared
			if req.Query == "" {
				req.Query = "common"
			}
			return svc.QuerySearch(t.Context(), req)
		}
	}
	searchComments := func(req core.CommentSearchRequest) historyCommand {
		return func(svc *core.Service, shared core.SharedOptions) (any, error) {
			req.Shared, req.Query = shared, "common"
			return svc.CommentSearch(t.Context(), req)
		}
	}
	listLabels := func(req core.LabelListRequest) historyCommand {
		return func(svc *core.Service, shared core.SharedOptions) (any, error) {
			req.Shared = shared
			return svc.LabelList(t.Context(), req)
		}
	}
	return map[string]historyCommand{
		"rel summary": func(svc *core.Service, shared core.SharedOptions) (any, error) {
			return svc.RelSummary(t.Context(), shared, false)
		},
		"rel summary --include-closed": func(svc *core.Service, shared core.SharedOptions) (any, error) {
			return svc.RelSummary(t.Context(), shared, true)
		},
		"rel graph": func(svc *core.Service, shared core.SharedOptions) (any, error) {
			return svc.RelGraph(t.Context(), shared, false)
		},
		"rel graph --include-closed": func(svc *core.Service, shared core.SharedOptions) (any, error) {
			return svc.RelGraph(t.Context(), shared, true)
		},
		"label list":                             listLabels(core.LabelListRequest{}),
		"label list --ancestors none":            listLabels(core.LabelListRequest{Ancestors: []string{"none"}}),
		"label list --ancestors some":            listLabels(core.LabelListRequest{Ancestors: []string{"some"}}),
		"label list --descendants some":          listLabels(core.LabelListRequest{Descendants: []string{"some"}}),
		"query search":                           search(core.QuerySearchRequest{}),
		"query search --state open":              search(core.QuerySearchRequest{States: open}),
		"query search --claimed":                 search(core.QuerySearchRequest{Claimed: true}),
		"query search --label":                   search(core.QuerySearchRequest{States: open, Labels: []string{"area:storage"}}),
		"query search --include-comments":        search(core.QuerySearchRequest{IncludeComments: true, States: open}),
		"query search remark --include-comments": search(core.QuerySearchRequest{Query: "remark", IncludeComments: true}),
		"comment search --claimed":               searchComments(core.CommentSearchRequest{Claimed: true}),
		"comment search":                         searchComments(core.CommentSearchRequest{}),
		"comment search --state open":            searchComments(core.CommentSearchRequest{States: open}),
		"comment search --state open --author":   searchComments(core.CommentSearchRequest{States: open, CommentAuthor: "alice", CommentAuthorSet: true}),
		"claim list": func(svc *core.Service, shared core.SharedOptions) (any, error) {
			return svc.ClaimList(t.Context(), core.ClaimListRequest{Shared: shared})
		},
	}
}

func TestService_SQLite_AlteredUnrelatedClosedTicket_DoesNotChangeOrFailTheRead(t *testing.T) {
	alterations := map[string]string{
		"closed ticket retitled":             `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000008';`,
		"closed child retitled":              `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000009';`,
		"comment on a closed ticket altered": `UPDATE ticket_comments SET body = 'Forged' WHERE ticket_id = 'APP-000008';`,
		"relationship of two closed tickets": `UPDATE ticket_relationships SET value = 'forged' WHERE a_id = 'APP-000008';`,
	}
	commands := historyCommands(t)
	for _, name := range []string{
		"rel summary",
		"rel graph",
		"label list",
		"label list --ancestors none",
		"label list --ancestors some",
		"label list --descendants some",
		"query search --state open",
		"query search --claimed",
		"query search --label",
		"query search --include-comments",
		"comment search --state open",
		"comment search --state open --author",
		"claim list",
	} {
		for alteration, query := range alterations {
			t.Run(name+"/"+alteration, func(t *testing.T) {
				// Given
				store, dir, dbPath := seedHistoryWorkspace(t)
				shared := core.SharedOptions{Mode: core.ModeNitpicking, CWD: dir}
				want, err := commands[name](newSQLiteService(store, 1), shared)
				if err != nil {
					t.Fatalf("given a command that succeeds before the alteration: %v", err)
				}
				execRawSQL(t, dbPath, query)

				// When
				got, err := commands[name](newSQLiteService(store, 1), shared)
				// Then
				if err != nil {
					t.Fatalf("expected success, got %v", err)
				}
				if diff := cmp.Diff(want, got); diff != "" {
					t.Errorf("result changed (-unaltered +altered):\n%s", diff)
				}
			})
		}
	}
}

// TestService_SQLite_AlteredRowTheResultNeeds_FailsAsTampered guards against loading too
// little: each altered row decides something in the command's result.
func TestService_SQLite_AlteredRowTheResultNeeds_FailsAsTampered(t *testing.T) {
	const (
		retitleOpen       = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000001';`
		reopenChild       = `UPDATE tickets SET state = 'open' WHERE ticket_id = 'APP-000002';`
		retitleChild      = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000002';`
		retitleGrandchild = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000003';`
		retitleDeferred   = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000004';`
		retitleParent     = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000005';`
		deleteParent      = `DELETE FROM tickets WHERE ticket_id = 'APP-000005';`
		retitleBlocker    = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000006';`
		retitleBlocked    = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-00000a';`
		retitleRelated    = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-00000c';`
		reopenLabeled     = `UPDATE tickets SET state = 'open' WHERE ticket_id = 'APP-000007';`
		deleteLabeled     = `DELETE FROM tickets WHERE ticket_id = 'APP-000007';`
		retitleArchive    = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000008';`
		alterBlocking     = `UPDATE ticket_relationships SET value = 'forged' WHERE a_id = 'APP-000001';`
		alterLabel        = `UPDATE ticket_labels SET value = 'forged' WHERE ticket_id = 'APP-000007';`
		deleteLabel       = `DELETE FROM ticket_labels WHERE ticket_id = 'APP-000007';`
		disownLabel       = `UPDATE ticket_labels SET ticket_id = 'APP-999999' WHERE ticket_id = 'APP-000007';`
		alterOpenComment  = `UPDATE ticket_comments SET body = 'Forged' WHERE ticket_id = 'APP-000001';`
		deleteOpenComment = `DELETE FROM ticket_comments WHERE ticket_id = 'APP-000001';`
		deleteDeferred    = `DELETE FROM tickets WHERE ticket_id = 'APP-000004';`
		renameAuthor      = `UPDATE ticket_comments SET author = 'zed', author_lower = 'zed' WHERE ticket_id = 'APP-000001';`
		moveComment       = `UPDATE ticket_comments SET ticket_id = 'APP-000008' WHERE ticket_id = 'APP-000001';`
		alterClaim        = `UPDATE local_claims SET claim_author = 'zed' WHERE ticket_id = 'APP-000001';`
		deleteOpen        = `DELETE FROM tickets WHERE ticket_id = 'APP-000001';`
		disownComment     = `UPDATE ticket_comments SET ticket_id = 'APP-999999' WHERE ticket_id = 'APP-000001';`
	)
	cases := map[string][]string{
		"rel summary":                            {retitleOpen, reopenChild, retitleDeferred, retitleParent, deleteParent, retitleBlocker, retitleBlocked, retitleRelated, alterBlocking},
		"rel summary --include-closed":           {retitleArchive, retitleGrandchild},
		"rel graph":                              {retitleOpen, retitleChild, retitleGrandchild, retitleDeferred, retitleParent, deleteParent, retitleBlocker, retitleBlocked, retitleRelated, alterBlocking},
		"rel graph --include-closed":             {retitleArchive, retitleGrandchild},
		"label list":                             {retitleOpen, reopenLabeled, deleteLabeled, alterLabel, deleteLabel, disownLabel},
		"label list --ancestors none":            {reopenLabeled, alterLabel, deleteLabeled, disownLabel},
		"label list --ancestors some":            {retitleDeferred, retitleParent, deleteParent, deleteDeferred},
		"label list --descendants some":          {retitleOpen, retitleChild, deleteOpen, disownLabel},
		"query search":                           {retitleArchive, deleteOpen},
		"query search --state open":              {retitleOpen, deleteOpen},
		"query search --include-comments":        {alterOpenComment, deleteOpenComment, deleteOpen},
		"comment search":                         {retitleArchive},
		"comment search --state open":            {retitleOpen, alterOpenComment, deleteOpenComment, deleteOpen, disownComment, moveComment},
		"comment search --state open --author":   {alterOpenComment, deleteOpenComment, disownComment, renameAuthor, moveComment},
		"query search --claimed":                 {alterClaim},
		"query search remark --include-comments": {deleteOpen},
		"comment search --claimed":               {alterClaim},
		"claim list":                             {retitleOpen, alterClaim, deleteOpen},
	}
	commands := historyCommands(t)
	for name, queries := range cases {
		for _, query := range queries {
			t.Run(name+"/"+query, func(t *testing.T) {
				// Given
				store, dir, dbPath := seedHistoryWorkspace(t)
				execRawSQL(t, dbPath, query)

				// When
				got, err := commands[name](newSQLiteService(store, 1), core.SharedOptions{Mode: core.ModeNitpicking, CWD: dir})

				// Then
				ce, ok := errors.AsType[*core.Error](err)
				if !ok || ce.Category != core.CategoryStorageError || ce.Reason != "workspace_tampered" {
					t.Errorf("expected storage_error/workspace_tampered, got result %+v and error %v", got, err)
				}
			})
		}
	}
}
