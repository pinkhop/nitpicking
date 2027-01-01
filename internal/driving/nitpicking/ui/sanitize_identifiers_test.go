package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestSanitizeIdentifier_EscapesEverythingButPrintableASCII(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		id   string
		want string
	}{
		{"ticket ID", "APP-7k2m9p", "APP-7k2m9p"},
		{"every printable character", `!~"\%{}|^`, `!~"\%{}|^`},
		{"escape sequence", "A\x1b]52;c;AA\x07", `A\x1b]52;c;AA\x07`},
		{"whitespace", "A \t\r\nB", `A\x20\t\r\nB`},
		{"non-ASCII", "A\u202e\u6f22\U0001F468", `A\u202e\u6f22\U0001f468`},
		{"allowed in text only", "A\u200dB", `A\u200dB`},
		{"invalid UTF-8", "A\xff", `A\xff`},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := sanitizeIdentifier(tc.id)

			// Then
			if got != tc.want {
				t.Errorf("want %q, got %q", tc.want, got)
			}
		})
	}
}

// identifierRenderer is one renderer that displays identifiers, enums, or metadata from
// storage. render puts id in every such field.
type identifierRenderer struct {
	name   string
	render func(id string, cfg DisplayConfig, theme Theme) string
}

func identifierRenderers() []identifierRenderer {
	const ms = int64(0)
	now := time.Unix(0, 0)
	comment := func(id string) core.CommentView {
		return core.CommentView{CommentID: id, Author: "alice", Body: "body", PossiblyDivergedSlots: []string{id}}
	}
	ticket := func(id string) *core.TicketView {
		return &core.TicketView{
			TicketID: id, Title: "title", Priority: crdt.Priority(id), State: crdt.State(id), Author: "alice",
			Parent: new(id), Labels: map[string]string{id: "value"}, ReasonsNotReady: []string{id},
			DirectBlockerIDs: []string{id}, InheritedBlockerIDs: []string{id},
			Claimed: true, ClaimAuthor: new("alice"), ClaimedAtMS: new(ms),
			BlockedBy: []string{id}, Blocks: []string{id}, RelatedTo: []string{id},
			Comments: []core.CommentView{comment(id)}, ChildCount: 1, Children: []string{id},
		}
	}
	info := func(id string) core.WorkspaceInfo {
		return core.WorkspaceInfo{Path: "/work/.np", Prefix: id, ReplicaID: id}
	}
	history := func(id string) []crdt.HistoryEntry {
		entry := func(opType crdt.OpType, payload crdt.HistoryPayload) crdt.HistoryEntry {
			return crdt.HistoryEntry{OpID: id, Author: "alice", OpType: opType, Payload: payload}
		}
		return []crdt.HistoryEntry{
			entry(crdt.OpTicketCreate, crdt.HistoryPayload{Title: "title", Priority: crdt.Priority(id), State: crdt.State(id), Parent: new(id)}),
			entry(crdt.OpFieldUpdate, crdt.HistoryPayload{Field: crdt.FieldParent, FieldValue: new(id)}),
			entry(crdt.OpFieldUpdate, crdt.HistoryPayload{Field: crdt.FieldPriority, FieldValue: new(id)}),
			entry(crdt.OpFieldUpdate, crdt.HistoryPayload{Field: crdt.FieldName(id), FieldValue: new(id)}),
			entry(crdt.OpStateSet, crdt.HistoryPayload{State: crdt.State(id)}),
			entry(crdt.OpLabelSet, crdt.HistoryPayload{LabelKey: id, LabelValue: "value"}),
			entry(crdt.OpLabelRemove, crdt.HistoryPayload{LabelKey: id}),
			entry(crdt.OpBlockingSet, crdt.HistoryPayload{Direction: id, TargetID: id}),
			entry(crdt.OpBlockingSet, crdt.HistoryPayload{Direction: "none", TargetID: id}),
			entry(crdt.OpRelatedSet, crdt.HistoryPayload{RelState: id, TargetID: id}),
			entry(crdt.OpRelatedSet, crdt.HistoryPayload{RelState: "absent", TargetID: id}),
			entry(crdt.OpCommentAdd, crdt.HistoryPayload{CommentID: id, CommentBody: "body"}),
			entry(crdt.OpBranchDismiss, crdt.HistoryPayload{DismissedOpID: id}),
			entry(crdt.OpType(id), crdt.HistoryPayload{}),
		}
	}
	mergeReport := func(id string) core.MergeReport {
		op := core.ConflictOpInfo{Side: "local", OpID: id, Author: "alice", Value: "value"}
		return core.MergeReport{
			Conflicts: []core.ConflictRecord{
				{Category: "concurrent_label_write", TicketID: id, FieldOrKey: id, Winner: op, Losers: []core.ConflictOpInfo{op}},
				{Category: "concurrent_relationship_write", Pair: [2]string{id, id}, FieldOrKey: "blocking", Winner: op},
			},
			DivergedComments: []core.DivergedCommentRecord{{TicketID: id, CommentID: id, NewSlots: []string{id}}},
			Anomalies:        []core.StructuralAnomaly{{CheckID: "parent_cycle", TicketIDs: []string{id}}},
		}
	}
	return []identifierRenderer{
		{"ready", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderReady([]*core.TicketView{ticket(id)}, nil, false, cfg, th)
		}},
		{"query list", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderQueryList([]*core.TicketView{ticket(id)}, nil, false, "", cfg, th)
		}},
		{"claim list", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderClaimList([]*core.TicketView{ticket(id)}, nil, now, cfg, th)
		}},
		{"query blocked", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderQueryBlocked([]*core.TicketView{ticket(id)}, nil, false, cfg, th)
		}},
		{"query search", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderQuerySearch([]core.QuerySearchHit{{Ticket: ticket(id)}}, "title", true, cfg, th)
		}},
		{"comment search", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderCommentSearch([]core.CommentMatch{{TicketID: id, Comment: comment(id)}}, "body", cfg, th)
		}},
		{"label list", func(id string, cfg DisplayConfig, th Theme) string {
			groups := []core.LabelListGroup{{Key: id, Values: []core.LabelValueStat{{Value: "value", Total: 1, Open: 1}}}}
			return RenderLabelList(groups, false, cfg, th)
		}},
		{"ticket show", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(ticket(id), false, now, cfg, th)
		}},
		{"ticket show with comments", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(ticket(id), true, now, cfg, th)
		}},
		{"ticket history", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketHistory(history(id), false, cfg, th)
		}},
		{"ticket history --oneline", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketHistory(history(id), true, cfg, th)
		}},
		{"ticket progress leaf", func(id string, _ DisplayConfig, th Theme) string {
			return RenderTicketProgress(core.TicketProgressResult{TicketID: id}, th)
		}},
		{"ticket progress", func(id string, _ DisplayConfig, th Theme) string {
			return RenderTicketProgress(core.TicketProgressResult{TicketID: id, Total: 1, Open: 1}, th)
		}},
		{"comment show", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderCommentShow(core.CommentMatch{TicketID: id, Comment: comment(id)}, cfg, th)
		}},
		{"rel graph", func(id string, cfg DisplayConfig, th Theme) string {
			edges := []core.GraphEdge{
				{EdgeType: "parent", SourceID: id, TargetID: id, Dangling: true},
				{EdgeType: "blocked_by", SourceID: id, TargetID: id},
				{EdgeType: "related_to", SourceID: id, TargetID: id},
			}
			return RenderRelGraph(core.RelGraphResult{Nodes: []*core.TicketView{ticket(id)}, Edges: edges}, false, cfg, th)
		}},
		{"rel tree", func(id string, cfg DisplayConfig, th Theme) string {
			child := &core.TreeNode{TicketID: id, Title: "child", Priority: crdt.Priority(id), State: crdt.StateClosed}
			root := &core.TreeNode{TicketID: id, Title: "root", Priority: crdt.Priority(id), State: crdt.State(id), Focused: true, Children: []*core.TreeNode{child}}
			return RenderRelTree(core.RelTreeResult{Root: root, DanglingParentID: new(id), CycleDetected: true, CycleParentID: id}, false, cfg, th)
		}},
		{"rel summary", func(id string, cfg DisplayConfig, th Theme) string {
			other := id + "2"
			return RenderRelSummary(core.RelSummaryResult{
				Hierarchies: []core.HierarchyComponent{
					{RootIDs: []string{id}, MemberIDs: []string{id, other}, Edges: []core.HierarchyEdge{{ChildID: other, ParentID: id}}},
					{RootIDs: []string{id}, MemberIDs: []string{id}, Edges: []core.HierarchyEdge{{ChildID: id, ParentID: other, Dangling: true}}},
				},
				BlockingChains: []core.BlockingChainComponent{{
					MemberIDs: []string{id, other},
					Edges:     []core.BlockingEdge{{BlockedID: id, BlockerID: other}, {BlockedID: other, BlockerID: id}},
				}},
				RelatedClusters: []core.RelatedCluster{{MemberIDs: []string{id, other}}},
			}, cfg, th)
		}},
		{"ticket create", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketCreate(core.TicketCreateResult{TicketID: id}, cfg, th)
		}},
		{"ticket update", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketUpdate(core.TicketUpdateResult{TicketID: id, Changes: []core.FieldChange{
				{Field: crdt.FieldPriority, Value: id}, {Field: crdt.FieldParent, Value: id}, {Field: crdt.FieldName(id), Value: id},
			}}, cfg, th)
		}},
		{"ticket update without changes", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketUpdate(core.TicketUpdateResult{TicketID: id}, cfg, th)
		}},
		{"ticket delete leaf", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketDelete(core.TicketDeleteResult{TicketID: id}, cfg, th)
		}},
		{"ticket delete parent", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderTicketDelete(core.TicketDeleteResult{TicketID: id, HadChildren: true, TicketOutcomes: []core.TicketDeleteOutcome{{TicketID: id, Outcome: "deleted"}}}, cfg, th)
		}},
		{"state close", func(id string, cfg DisplayConfig, th Theme) string {
			item := core.StateTransitionItem{OldState: crdt.State(id), CommentID: id}
			return RenderStateTransition(core.StateTransitionResult{TransitionedIDs: []string{id}, Items: []core.StateTransitionItem{item}}, crdt.StateClosed, false, cfg, th)
		}},
		{"state defer", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderStateTransition(core.StateTransitionResult{TransitionedIDs: []string{id}}, crdt.StateDeferred, false, cfg, th)
		}},
		{"state cascade", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderStateTransition(core.StateTransitionResult{TransitionedIDs: []string{id}, SkippedClaimedIDs: []string{id}}, crdt.StateClosed, true, cfg, th)
		}},
		{"state close-completed", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderStateCloseCompleted(core.StateCloseCompletedResult{Entries: []core.CloseCompletedEntry{{TicketID: id, Outcome: "closed"}}}, cfg, th)
		}},
		{"claim receipt", func(id string, _ DisplayConfig, th Theme) string {
			return RenderClaimReceipt(core.ClaimReceipt{TicketID: id, ClaimToken: "token"}, th)
		}},
		{"claim release", func(id string, _ DisplayConfig, th Theme) string { return RenderClaimRelease(id, th) }},
		{"claim break", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderClaimBreak(core.ClaimBreakResult{TicketID: id, WasClaimed: true, ClaimAuthor: "alice"}, cfg, th)
		}},
		{"claim break without claim", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderClaimBreak(core.ClaimBreakResult{TicketID: id}, cfg, th)
		}},
		{"rel add", func(id string, _ DisplayConfig, th Theme) string {
			return RenderRelMutate("Added", core.RelMutateResult{SourceID: id, Type: core.RelBlocks, TargetID: id}, th)
		}},
		{"label set", func(id string, cfg DisplayConfig, th Theme) string { return RenderLabelSet(id, id, "value", cfg, th) }},
		{"label remove", func(id string, _ DisplayConfig, th Theme) string { return RenderLabelRemove(id, id, th) }},
		{"label propagate", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderLabelPropagate(core.LabelPropagateResult{Key: "area", Value: "value", UpdatedIDs: []string{id}, SkippedIDs: []string{id}}, cfg, th)
		}},
		{"comment add", func(id string, _ DisplayConfig, th Theme) string {
			return RenderCommentAdd(core.CommentAddResult{CommentID: id}, th)
		}},
		{"workspace init", func(id string, _ DisplayConfig, th Theme) string { return RenderWorkspaceInit(info(id), th) }},
		{"workspace info", func(id string, _ DisplayConfig, th Theme) string { return RenderWorkspaceInfo(info(id), th) }},
		{"workspace reset", func(id string, _ DisplayConfig, th Theme) string { return RenderWorkspaceReset(info(id), th) }},
		{"workspace upgrade", func(id string, _ DisplayConfig, th Theme) string {
			return RenderWorkspaceUpgrade(core.WorkspaceUpgradeResult{Info: info(id), FromVersion: 1, ToVersion: 2}, th)
		}},
		{"workspace doctor", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderWorkspaceDoctor(core.DoctorReport{Findings: []core.DoctorFinding{{TicketIDs: []string{id}}}}, cfg, th)
		}},
		{"workspace fix", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderWorkspaceFix(core.FixResult{ModifiedTickets: []core.ModifiedTicket{{TicketID: id, ClearedParentID: id}}}, cfg, th)
		}},
		{"workspace fix dry run", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderWorkspaceFix(core.FixResult{DryRun: true, ModifiedTickets: []core.ModifiedTicket{{TicketID: id, ClearedParentID: id}}}, cfg, th)
		}},
		{"bundle create", func(id string, _ DisplayConfig, th Theme) string {
			return RenderBundleCreate(core.BundleCreateResult{Prefix: id}, th)
		}},
		{"bundle restore", func(id string, _ DisplayConfig, th Theme) string {
			return RenderBundleRestore(core.BundleRestoreResult{Prefix: id}, th)
		}},
		{"bundle merge", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderBundleMerge(core.BundleMergeResult{InputPath: "a.npb", Report: mergeReport(id)}, cfg, th)
		}},
		{"bundle combine", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderBundleCombine(core.BundleCombineResult{Prefix: id, Report: mergeReport(id)}, cfg, th)
		}},
		{"bundle compare", func(id string, cfg DisplayConfig, th Theme) string {
			return RenderBundleCompare(core.BundleCompareResult{Result: core.CompareResult{Prefix: id}}, now, cfg, th)
		}},
	}
}

func TestIdentifierRenderers_HostileIdentifier_IsEscapedInEveryOutputMode(t *testing.T) {
	t.Parallel()

	const hostile = "A\x1b]0;x\x07\t\r\n\u202e\u6f22 P"
	const escaped = `A\x1b]0;x\x07\t\r\n\u202e\u6f22\x20P`

	for _, tc := range identifierRenderers() {
		for _, isTTY := range []bool{true, false} {
			name := tc.name + " piped"
			if isTTY {
				name = tc.name + " on a TTY"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				// Given
				cfg := DisplayConfig{IsTTY: isTTY, Width: 1000}

				// When
				output := tc.render(hostile, cfg, NewTheme(false))
				outputForEscaped := tc.render(escaped, cfg, NewTheme(false))

				// Then
				assertSafeForTerminal(t, output)
				if !strings.Contains(output, escaped) {
					t.Errorf("expected %q in output:\n%q", escaped, output)
				}
				if output != outputForEscaped {
					t.Errorf("expected the hostile identifier to render as its escaped form:\nwant %q\ngot  %q", outputForEscaped, output)
				}
			})
		}
	}
}

func TestRenderError_ForgedContextIdentifier_CannotImitateOtherFields(t *testing.T) {
	t.Parallel()

	const forged = "X  ·  Actual prefix: APP"
	const escaped = `X\x20\x20\u00b7\x20\x20Actual\x20prefix:\x20APP`

	testCases := []struct {
		name    string
		context core.ErrorContext
		label   string
	}{
		{"expected prefix", core.ErrorContext{ExpectedPrefix: forged, ActualPrefix: "OPS"}, "Expected prefix: "},
		{"actual prefix", core.ErrorContext{ExpectedPrefix: "OPS", ActualPrefix: forged}, "Actual prefix: "},
		{"ticket ID", core.ErrorContext{TicketID: forged}, "Ticket: "},
		{"ticket IDs", core.ErrorContext{TicketIDs: []string{forged}}, "Affected tickets: "},
		{"comment ID", core.ErrorContext{CommentID: forged}, "Comment: "},
		{"operation ID", core.ErrorContext{OpID: forged}, "Operation: "},
		{"operation ID with clock details", core.ErrorContext{OpID: forged, AheadSeconds: new(int64(90)), ToleranceSeconds: new(int64(60))}, "Operation: "},
	}
	for _, tc := range testCases {
		for _, errIsTTY := range []bool{true, false} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				ce := core.NewError(core.CategoryPrefixMismatch, "r", "t", "d")
				ce.Context = &tc.context

				// When
				output := RenderError(ce, DisplayConfig{ErrIsTTY: errIsTTY, ErrWidth: 200})

				// Then
				if want := tc.label + escaped; !strings.Contains(output, want) {
					t.Errorf("expected %q in output:\n%s", want, output)
				}
			})
		}
	}
}
