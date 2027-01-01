package ui

import (
	"strings"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// The functions in this file return copies of values from the service in which every
// identifier, enum, and metadata value is sanitized. A renderer that displays one of these
// values calls the function first, and then uses only the copy, so that no field can reach the
// output unescaped. They leave free text alone, because its treatment depends on the output
// mode; see DisplayConfig.storedLine.

func sanitizeIdentifiers[T ~string](ids []T) []T {
	if ids == nil {
		return nil
	}
	sanitized := make([]T, len(ids))
	for i, id := range ids {
		sanitized[i] = sanitizeIdentifier(id)
	}
	return sanitized
}

func sanitizeOptionalIdentifier(id *string) *string {
	if id == nil {
		return nil
	}
	return new(sanitizeIdentifier(*id))
}

func sanitizeTicket(ticket *core.TicketView) *core.TicketView {
	sanitized := *ticket
	sanitized.TicketID = sanitizeIdentifier(ticket.TicketID)
	sanitized.Priority = sanitizeIdentifier(ticket.Priority)
	sanitized.State = sanitizeIdentifier(ticket.State)
	sanitized.Parent = sanitizeOptionalIdentifier(ticket.Parent)
	sanitized.ReasonsNotReady = sanitizeIdentifiers(ticket.ReasonsNotReady)
	sanitized.DirectBlockerIDs = sanitizeIdentifiers(ticket.DirectBlockerIDs)
	sanitized.InheritedBlockerIDs = sanitizeIdentifiers(ticket.InheritedBlockerIDs)
	sanitized.BlockedBy = sanitizeIdentifiers(ticket.BlockedBy)
	sanitized.Blocks = sanitizeIdentifiers(ticket.Blocks)
	sanitized.RelatedTo = sanitizeIdentifiers(ticket.RelatedTo)
	sanitized.Children = sanitizeIdentifiers(ticket.Children)
	if ticket.Labels != nil {
		sanitized.Labels = make(map[string]string, len(ticket.Labels))
		for key, value := range ticket.Labels {
			sanitized.Labels[sanitizeIdentifier(key)] = value
		}
	}
	if ticket.Comments != nil {
		sanitized.Comments = make([]core.CommentView, len(ticket.Comments))
		for i, comment := range ticket.Comments {
			sanitized.Comments[i] = sanitizeComment(comment)
		}
	}
	return &sanitized
}

func sanitizeTickets(tickets []*core.TicketView) []*core.TicketView {
	sanitized := make([]*core.TicketView, len(tickets))
	for i, ticket := range tickets {
		sanitized[i] = sanitizeTicket(ticket)
	}
	return sanitized
}

func sanitizeSearchHits(hits []core.QuerySearchHit) []core.QuerySearchHit {
	sanitized := make([]core.QuerySearchHit, len(hits))
	for i, hit := range hits {
		hit.Ticket = sanitizeTicket(hit.Ticket)
		sanitized[i] = hit
	}
	return sanitized
}

func sanitizeComment(comment core.CommentView) core.CommentView {
	comment.CommentID = sanitizeIdentifier(comment.CommentID)
	comment.PossiblyDivergedSlots = sanitizeIdentifiers(comment.PossiblyDivergedSlots)
	return comment
}

func sanitizeCommentMatch(match core.CommentMatch) core.CommentMatch {
	match.TicketID = sanitizeIdentifier(match.TicketID)
	match.Comment = sanitizeComment(match.Comment)
	return match
}

func sanitizeCommentMatches(matches []core.CommentMatch) []core.CommentMatch {
	sanitized := make([]core.CommentMatch, len(matches))
	for i, match := range matches {
		sanitized[i] = sanitizeCommentMatch(match)
	}
	return sanitized
}

func sanitizeHistory(entries []crdt.HistoryEntry) []crdt.HistoryEntry {
	sanitized := make([]crdt.HistoryEntry, len(entries))
	for i, entry := range entries {
		entry.OpID = sanitizeIdentifier(entry.OpID)
		entry.OpType = sanitizeIdentifier(entry.OpType)
		payload := &entry.Payload
		payload.Priority = sanitizeIdentifier(payload.Priority)
		payload.State = sanitizeIdentifier(payload.State)
		payload.Parent = sanitizeOptionalIdentifier(payload.Parent)
		payload.Field = sanitizeIdentifier(payload.Field)
		if !isFreeTextField(payload.Field) {
			payload.FieldValue = sanitizeOptionalIdentifier(payload.FieldValue)
		}
		payload.LabelKey = sanitizeIdentifier(payload.LabelKey)
		payload.TargetID = sanitizeIdentifier(payload.TargetID)
		payload.Direction = sanitizeIdentifier(payload.Direction)
		payload.RelState = sanitizeIdentifier(payload.RelState)
		payload.CommentID = sanitizeIdentifier(payload.CommentID)
		payload.ObservedSlotOps = sanitizeIdentifiers(payload.ObservedSlotOps)
		payload.DismissedOpID = sanitizeIdentifier(payload.DismissedOpID)
		sanitized[i] = entry
	}
	return sanitized
}

// isFreeTextField reports whether a ticket field holds free text. Every other field holds an
// identifier or an enum value.
func isFreeTextField(field crdt.FieldName) bool {
	return field == crdt.FieldTitle || field == crdt.FieldDescription || field == crdt.FieldAcceptanceCriteria
}

func sanitizeFieldChanges(changes []core.FieldChange) []core.FieldChange {
	sanitized := make([]core.FieldChange, len(changes))
	for i, change := range changes {
		change.Field = sanitizeIdentifier(change.Field)
		if !isFreeTextField(change.Field) {
			change.Value = sanitizeIdentifier(change.Value)
		}
		sanitized[i] = change
	}
	return sanitized
}

func sanitizeWorkspaceInfo(info core.WorkspaceInfo) core.WorkspaceInfo {
	info.Prefix = sanitizeIdentifier(info.Prefix)
	info.ReplicaID = sanitizeIdentifier(info.ReplicaID)
	return info
}

func sanitizeMergeReport(report core.MergeReport) core.MergeReport {
	conflicts := make([]core.ConflictRecord, len(report.Conflicts))
	for i, conflict := range report.Conflicts {
		// The values need the unescaped key to find where it ends, so sanitize them first.
		conflict.Winner = sanitizeConflictOp(conflict.Winner, conflict)
		losers := make([]core.ConflictOpInfo, len(conflict.Losers))
		for j, loser := range conflict.Losers {
			losers[j] = sanitizeConflictOp(loser, conflict)
		}
		conflict.Losers = losers
		conflict.Category = sanitizeIdentifier(conflict.Category)
		conflict.TicketID = sanitizeIdentifier(conflict.TicketID)
		conflict.Pair[0] = sanitizeIdentifier(conflict.Pair[0])
		conflict.Pair[1] = sanitizeIdentifier(conflict.Pair[1])
		conflict.FieldOrKey = sanitizeIdentifier(conflict.FieldOrKey)
		conflicts[i] = conflict
	}
	report.Conflicts = conflicts

	diverged := make([]core.DivergedCommentRecord, len(report.DivergedComments))
	for i, record := range report.DivergedComments {
		record.TicketID = sanitizeIdentifier(record.TicketID)
		record.CommentID = sanitizeIdentifier(record.CommentID)
		record.NewSlots = sanitizeIdentifiers(record.NewSlots)
		diverged[i] = record
	}
	report.DivergedComments = diverged

	anomalies := make([]core.StructuralAnomaly, len(report.Anomalies))
	for i, anomaly := range report.Anomalies {
		anomaly.CheckID = sanitizeIdentifier(anomaly.CheckID)
		anomaly.TicketIDs = sanitizeIdentifiers(anomaly.TicketIDs)
		anomalies[i] = anomaly
	}
	report.Anomalies = anomalies
	return report
}

// sanitizeConflictOp sanitizes the identifiers in op, including any in its value. It leaves free
// text in the value alone.
func sanitizeConflictOp(op core.ConflictOpInfo, conflict core.ConflictRecord) core.ConflictOpInfo {
	op.OpID = sanitizeIdentifier(op.OpID)
	switch {
	case conflict.Category == "concurrent_label_write":
		op.Value = sanitizeLabelWrite(op.Value, conflict.FieldOrKey)
	case isFreeTextField(crdt.FieldName(conflict.FieldOrKey)):
		// The renderer applies DisplayConfig.storedLine.
	case conflict.FieldOrKey == "" && crdt.ValidateAssignables(op.Value) == nil:
		// The record does not name the field, as when a deletion wins, so the value can be free
		// text. Valid text must stay verbatim when piped, and it cannot contain ESC.
	default:
		op.Value = sanitizeLine(op.Value)
	}
	return op
}

// sanitizeLabelWrite sanitizes the label key in value, which is "key:value" or "removed key".
// The label value is free text, so it stays as it is. lowercasedKey tells where the key ends,
// because a forged key can itself contain a colon.
func sanitizeLabelWrite(value, lowercasedKey string) string {
	const removal = "removed "

	keyLength := len(lowercasedKey) // ASCII lowercasing keeps the length.
	hasKnownKey := len(value) > keyLength && value[keyLength] == ':' &&
		crdt.ASCIILower(value[:keyLength]) == lowercasedKey
	if hasKnownKey {
		return sanitizeIdentifier(value[:keyLength]) + value[keyLength:]
	}
	if key, isRemoval := strings.CutPrefix(value, removal); isRemoval {
		return removal + sanitizeIdentifier(key)
	}
	key, labelValue, hasLabelValue := strings.Cut(value, ":")
	if !hasLabelValue {
		return sanitizeIdentifier(value)
	}
	return sanitizeIdentifier(key) + ":" + labelValue
}

func sanitizeTreeNode(node *core.TreeNode) *core.TreeNode {
	sanitized := *node
	sanitized.TicketID = sanitizeIdentifier(node.TicketID)
	sanitized.Priority = sanitizeIdentifier(node.Priority)
	sanitized.State = sanitizeIdentifier(node.State)
	sanitized.Children = make([]*core.TreeNode, len(node.Children))
	for i, child := range node.Children {
		sanitized.Children[i] = sanitizeTreeNode(child)
	}
	return &sanitized
}

func sanitizeRelTree(tree core.RelTreeResult) core.RelTreeResult {
	tree.Root = sanitizeTreeNode(tree.Root)
	tree.FocusedID = sanitizeIdentifier(tree.FocusedID)
	tree.DanglingParentID = sanitizeOptionalIdentifier(tree.DanglingParentID)
	tree.CycleParentID = sanitizeIdentifier(tree.CycleParentID)
	return tree
}

func sanitizeRelGraph(graph core.RelGraphResult) core.RelGraphResult {
	graph.Nodes = sanitizeTickets(graph.Nodes)
	edges := make([]core.GraphEdge, len(graph.Edges))
	for i, edge := range graph.Edges {
		edge.SourceID = sanitizeIdentifier(edge.SourceID)
		edge.TargetID = sanitizeIdentifier(edge.TargetID)
		edges[i] = edge
	}
	graph.Edges = edges
	return graph
}

func sanitizeRelSummary(summary core.RelSummaryResult) core.RelSummaryResult {
	hierarchies := make([]core.HierarchyComponent, len(summary.Hierarchies))
	for i, hierarchy := range summary.Hierarchies {
		hierarchy.RootIDs = sanitizeIdentifiers(hierarchy.RootIDs)
		hierarchy.MemberIDs = sanitizeIdentifiers(hierarchy.MemberIDs)
		edges := make([]core.HierarchyEdge, len(hierarchy.Edges))
		for j, edge := range hierarchy.Edges {
			edge.ChildID = sanitizeIdentifier(edge.ChildID)
			edge.ParentID = sanitizeIdentifier(edge.ParentID)
			edges[j] = edge
		}
		hierarchy.Edges = edges
		hierarchies[i] = hierarchy
	}
	summary.Hierarchies = hierarchies

	chains := make([]core.BlockingChainComponent, len(summary.BlockingChains))
	for i, chain := range summary.BlockingChains {
		chain.MemberIDs = sanitizeIdentifiers(chain.MemberIDs)
		edges := make([]core.BlockingEdge, len(chain.Edges))
		for j, edge := range chain.Edges {
			edge.BlockedID = sanitizeIdentifier(edge.BlockedID)
			edge.BlockerID = sanitizeIdentifier(edge.BlockerID)
			edges[j] = edge
		}
		chain.Edges = edges
		chains[i] = chain
	}
	summary.BlockingChains = chains

	clusters := make([]core.RelatedCluster, len(summary.RelatedClusters))
	for i, cluster := range summary.RelatedClusters {
		cluster.MemberIDs = sanitizeIdentifiers(cluster.MemberIDs)
		clusters[i] = cluster
	}
	summary.RelatedClusters = clusters
	return summary
}
