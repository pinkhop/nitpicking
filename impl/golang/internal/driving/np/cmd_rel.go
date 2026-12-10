package np

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildRelGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"rel",
		"Manage and inspect ticket relationships and hierarchies",
		buildRelAddCommand(state),
		buildRelRemoveCommand(state),
		buildRelSummaryCommand(state),
		buildRelGraphCommand(state),
		buildRelTreeCommand(state),
	)
}

func parseRelationshipType(raw, command string) (nitpicking.RelationshipType, error) {
	switch nitpicking.RelationshipType(raw) {
	case nitpicking.RelBlockedBy, nitpicking.RelBlocks, nitpicking.RelRelatedTo:
		return nitpicking.RelationshipType(raw), nil
	default:
		return "", validationErr(
			fmt.Sprintf("invalid --type %q; must be blocked_by, blocks, or related_to", raw),
			"rel_type",
			"--type",
			command,
		)
	}
}

func relMutationFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "source", Required: true, Usage: "Source ticket ID"},
		&cli.StringFlag{Name: "type", Required: true, Usage: "Relationship type: blocked_by, blocks, or related_to"},
		&cli.StringFlag{Name: "target", Required: true, Usage: "Target ticket ID"},
	}
}

func buildRelAddCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"add",
		"Add a blocked_by, blocks, or related_to relationship",
		true,
		relMutationFlags(),
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "rel add"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			relType, err := parseRelationshipType(cmd.String("type"), command)
			if err != nil {
				return err
			}
			sourceID := cmd.String("source")
			targetID := cmd.String("target")

			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{
				{Raw: sourceID, Field: "source_id"},
				{Raw: targetID, Field: "target_id"},
			}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			if err := ws.AddRelationship(ctx, sourceID, relType, targetID, sf.Author); err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, emptyObject{})
		},
	)
}

func buildRelRemoveCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"remove",
		"Remove a blocked_by, blocks, or related_to relationship",
		true,
		relMutationFlags(),
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "rel remove"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			relType, err := parseRelationshipType(cmd.String("type"), command)
			if err != nil {
				return err
			}
			sourceID := cmd.String("source")
			targetID := cmd.String("target")

			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{
				{Raw: sourceID, Field: "source_id"},
				{Raw: targetID, Field: "target_id"},
			}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			if err := ws.RemoveRelationship(ctx, sourceID, relType, targetID, sf.Author); err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, emptyObject{})
		},
	)
}

func includeClosedFlags() []cli.Flag {
	return pairedBoolFlags(
		"include-closed",
		"Include closed tickets and their incident edges",
		"Exclude closed tickets and their incident edges (default)",
	)
}

func buildRelSummaryCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"summary",
		"Show grouped hierarchies, blocking chains, and related_to clusters",
		false,
		includeClosedFlags(),
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "rel summary"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			includeClosed, err := resolvePairedBool(cmd, "include-closed", false, command)
			if err != nil {
				return err
			}
			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			g, err := ws.GetGraph(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			filtered := filterGraph(g, includeClosed)
			return writeStdout(st.rt, command, buildRelSummaryFromGraph(filtered))
		},
	)
}

func buildRelGraphCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"graph",
		"Show the active relationship graph (nodes and edges)",
		false,
		includeClosedFlags(),
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "rel graph"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			includeClosed, err := resolvePairedBool(cmd, "include-closed", false, command)
			if err != nil {
				return err
			}
			ws, err := openWorkspace(ctx, st.rt, sf, nil, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			g, err := ws.GetGraph(ctx)
			if err != nil {
				return toCLIError(err, command)
			}
			filtered := filterGraph(g, includeClosed)

			nodes := make([]ticketSummaryDTO, len(filtered.Nodes))
			for i, n := range filtered.Nodes {
				nodes[i] = ticketSummaryDTO{
					TicketID: n.ID,
					Title:    n.Title,
					Priority: n.Priority,
					State:    n.State,
					Ready:    n.Ready,
					Claimed:  n.Claimed,
				}
			}
			edges := make([]graphEdgeDTO, len(filtered.Edges))
			for i, e := range filtered.Edges {
				edges[i] = graphEdgeDTO{
					EdgeType: e.Type,
					SourceID: e.SourceID,
					TargetID: e.TargetID,
					Dangling: e.Dangling,
				}
			}
			return writeStdout(st.rt, command, graphResponse{Nodes: nodes, Edges: edges})
		},
	)
}

func filterGraph(g nitpicking.Graph, includeClosed bool) nitpicking.Graph {
	if includeClosed {
		return g
	}
	visible := make(map[string]struct{}, len(g.Nodes))
	nodes := make([]nitpicking.GraphNode, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if n.State == nitpicking.StateClosed {
			continue
		}
		visible[n.ID] = struct{}{}
		nodes = append(nodes, n)
	}
	edges := make([]nitpicking.GraphEdge, 0, len(g.Edges))
	for _, e := range g.Edges {
		if _, ok := visible[e.SourceID]; !ok {
			continue
		}
		if e.Type == nitpicking.EdgeParent && e.Dangling {
			edges = append(edges, e)
			continue
		}
		if _, ok := visible[e.TargetID]; ok {
			edges = append(edges, e)
		}
	}
	return nitpicking.Graph{Nodes: nodes, Edges: edges}
}

func buildRelSummaryFromGraph(g nitpicking.Graph) relSummaryResponse {
	return relSummaryResponse{
		Hierarchies:     buildHierarchyComponents(g),
		BlockingChains:  buildBlockingChainComponents(g),
		RelatedClusters: buildRelatedClusterComponents(g),
	}
}

func buildHierarchyComponents(g nitpicking.Graph) []hierarchyComponentDTO {
	parentEdge := make(map[string]nitpicking.GraphEdge)
	adj := make(map[string][]string)
	hasEdge := make(map[string]bool)
	for _, e := range g.Edges {
		if e.Type != nitpicking.EdgeParent {
			continue
		}
		parentEdge[e.SourceID] = e
		hasEdge[e.SourceID] = true
		if !e.Dangling {
			adj[e.SourceID] = append(adj[e.SourceID], e.TargetID)
			adj[e.TargetID] = append(adj[e.TargetID], e.SourceID)
			hasEdge[e.TargetID] = true
		}
	}

	visited := make(map[string]bool)
	comps := make([]hierarchyComponentDTO, 0)
	for _, n := range g.Nodes {
		if !hasEdge[n.ID] || visited[n.ID] {
			continue
		}
		members := collectConnectedComponent(n.ID, adj, visited)
		rootIDs := make([]string, 0)
		edges := make([]hierarchyEdgeDTO, 0)
		hasDangling := false
		for _, m := range members {
			e, ok := parentEdge[m]
			if !ok {
				rootIDs = append(rootIDs, m)
				continue
			}
			if e.Dangling {
				hasDangling = true
				rootIDs = append(rootIDs, m)
			}
			edges = append(edges, hierarchyEdgeDTO{
				ChildID:  e.SourceID,
				ParentID: e.TargetID,
				Dangling: e.Dangling,
			})
		}
		slices.SortFunc(edges, func(a, b hierarchyEdgeDTO) int {
			return cmp.Or(
				strings.Compare(a.ChildID, b.ChildID),
				strings.Compare(a.ParentID, b.ParentID),
			)
		})
		comps = append(comps, hierarchyComponentDTO{
			RootIDs:           rootIDs,
			MemberIDs:         members,
			Edges:             edges,
			HasCycle:          len(rootIDs) == 0,
			HasDanglingParent: hasDangling,
		})
	}
	slices.SortFunc(comps, func(a, b hierarchyComponentDTO) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return comps
}

func buildBlockingChainComponents(g nitpicking.Graph) []blockingChainDTO {
	undirected := make(map[string][]string)
	directed := make(map[string][]string)
	hasEdge := make(map[string]bool)
	for _, e := range g.Edges {
		if e.Type != nitpicking.EdgeBlockedBy {
			continue
		}
		hasEdge[e.SourceID] = true
		hasEdge[e.TargetID] = true
		undirected[e.SourceID] = append(undirected[e.SourceID], e.TargetID)
		undirected[e.TargetID] = append(undirected[e.TargetID], e.SourceID)
		directed[e.SourceID] = append(directed[e.SourceID], e.TargetID)
	}

	visited := make(map[string]bool)
	chains := make([]blockingChainDTO, 0)
	for _, n := range g.Nodes {
		if !hasEdge[n.ID] || visited[n.ID] {
			continue
		}
		members := collectConnectedComponent(n.ID, undirected, visited)
		edges := make([]blockingEdgeDTO, 0)
		for _, m := range members {
			for _, blockerID := range directed[m] {
				edges = append(edges, blockingEdgeDTO{
					BlockedID: m,
					BlockerID: blockerID,
				})
			}
		}
		slices.SortFunc(edges, func(a, b blockingEdgeDTO) int {
			return cmp.Or(
				strings.Compare(a.BlockedID, b.BlockedID),
				strings.Compare(a.BlockerID, b.BlockerID),
			)
		})
		chains = append(chains, blockingChainDTO{
			MemberIDs:    members,
			Edges:        edges,
			BlockerCycle: hasDirectedCycle(members, directed),
		})
	}
	slices.SortFunc(chains, func(a, b blockingChainDTO) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return chains
}

func buildRelatedClusterComponents(g nitpicking.Graph) []relatedClusterDTO {
	adj := make(map[string][]string)
	hasEdge := make(map[string]bool)
	for _, e := range g.Edges {
		if e.Type != nitpicking.EdgeRelatedTo {
			continue
		}
		hasEdge[e.SourceID] = true
		hasEdge[e.TargetID] = true
		adj[e.SourceID] = append(adj[e.SourceID], e.TargetID)
		adj[e.TargetID] = append(adj[e.TargetID], e.SourceID)
	}

	visited := make(map[string]bool)
	clusters := make([]relatedClusterDTO, 0)
	for _, n := range g.Nodes {
		if !hasEdge[n.ID] || visited[n.ID] {
			continue
		}
		members := collectConnectedComponent(n.ID, adj, visited)
		clusters = append(clusters, relatedClusterDTO{MemberIDs: members})
	}
	slices.SortFunc(clusters, func(a, b relatedClusterDTO) int {
		return strings.Compare(a.MemberIDs[0], b.MemberIDs[0])
	})
	return clusters
}

func collectConnectedComponent(start string, adj map[string][]string, visited map[string]bool) []string {
	queue := []string{start}
	visited[start] = true
	members := make([]string, 0)
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		members = append(members, curr)
		for _, next := range adj[curr] {
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	slices.Sort(members)
	return members
}

func hasDirectedCycle(members []string, directed map[string][]string) bool {
	const (
		unvisited = 0
		visiting  = 1
		done      = 2
	)
	color := make(map[string]int, len(members))
	var dfs func(id string) bool
	dfs = func(id string) bool {
		color[id] = visiting
		for _, next := range directed[id] {
			switch color[next] {
			case visiting:
				return true
			case unvisited:
				if dfs(next) {
					return true
				}
			}
		}
		color[id] = done
		return false
	}
	for _, m := range members {
		if color[m] == unvisited && dfs(m) {
			return true
		}
	}
	return false
}

type treeExpandMode string

const (
	treeExpandTarget   treeExpandMode = "target"
	treeExpandSiblings treeExpandMode = "siblings"
	treeExpandAll      treeExpandMode = "all"
)

func parseTreeExpandMode(cmd *cli.Command, command string) (treeExpandMode, error) {
	if !cmd.IsSet("expand") {
		return treeExpandTarget, nil
	}
	raw := cmd.String("expand")
	switch treeExpandMode(raw) {
	case treeExpandTarget, treeExpandSiblings, treeExpandAll:
		return treeExpandMode(raw), nil
	default:
		return "", validationErr(
			fmt.Sprintf("invalid --expand %q; must be target, siblings, or all", raw),
			"expand",
			"--expand",
			command,
		)
	}
}

func buildRelTreeCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{
			Name:     "ticket",
			Required: true,
			Usage:    "Focused ticket ID",
		},
		&cli.StringFlag{
			Name:  "expand",
			Usage: "Branch expansion mode: target (default), siblings, or all",
		},
	}

	return newLeafCommand(
		state,
		"tree",
		"Show cycle-safe focused ancestry and descendant tree",
		false,
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "rel tree"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			expandMode, err := parseTreeExpandMode(cmd, command)
			if err != nil {
				return err
			}
			ticketID := cmd.String("ticket")
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			tree, err := ws.GetTicketTree(ctx, ticketID, expandMode != treeExpandTarget)
			if err != nil {
				return toCLIError(err, command)
			}
			var danglingParentID *string
			if tree.DanglingParent {
				danglingParentID = new(tree.DanglingParentID)
			}
			collapseAboveParentID := ""
			if expandMode == treeExpandSiblings && len(tree.AncestryPathIDs) >= 2 {
				collapseAboveParentID = tree.AncestryPathIDs[len(tree.AncestryPathIDs)-2]
			}
			return writeStdout(st.rt, command, treeResponse{
				Root:             toTreeNodeDTO(tree.Root, collapseAboveParentID),
				FocusedID:        tree.FocusTicketID,
				DanglingParentID: danglingParentID,
				CycleDetected:    tree.CycleTerminated,
				Expand:           string(expandMode),
			})
		},
	)
}

func toTreeNodeDTO(n nitpicking.TicketTreeNode, collapseAboveParentID string) treeNodeDTO {
	collapseChildren := collapseAboveParentID != "" && n.OnAncestryPath && !n.IsFocus && n.Ticket.ID != collapseAboveParentID
	children := make([]treeNodeDTO, len(n.Children))
	for i, ch := range n.Children {
		if collapseChildren && !ch.OnAncestryPath {
			children[i] = compactTreeNodeDTO(ch)
			continue
		}
		nextCollapse := ""
		if collapseChildren && ch.OnAncestryPath {
			nextCollapse = collapseAboveParentID
		}
		children[i] = toTreeNodeDTO(ch, nextCollapse)
	}
	return treeNodeDTO{
		TicketID:   n.Ticket.ID,
		Title:      n.Ticket.Title,
		Priority:   n.Ticket.Priority,
		State:      n.Ticket.State,
		Ready:      n.Ticket.Ready,
		Claimed:    n.Ticket.Claimed,
		ChildCount: n.Ticket.ChildCount,
		Focused:    n.IsFocus,
		Expanded:   n.DescendantsExpanded,
		Children:   children,
	}
}

func compactTreeNodeDTO(n nitpicking.TicketTreeNode) treeNodeDTO {
	return treeNodeDTO{
		TicketID:   n.Ticket.ID,
		Title:      n.Ticket.Title,
		Priority:   n.Ticket.Priority,
		State:      n.Ticket.State,
		Ready:      n.Ticket.Ready,
		Claimed:    n.Ticket.Claimed,
		ChildCount: n.Ticket.ChildCount,
		Focused:    false,
		Expanded:   false,
		Children:   []treeNodeDTO{},
	}
}
