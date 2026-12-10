package render

import (
	"fmt"
	"io"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// RenderRelTree writes Pattern 3 (`lsblk`-style fixed left columns + right-side tree)
// for `rel tree`.
func RenderRelTree(w io.Writer, cfg Config, tree domain.TicketTree, collapseAboveParentID string, trunc bool) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	if tree.DanglingParent {
		b.WriteString(pal.Red(fmt.Sprintf("[dangling_parent] %s", tree.DanglingParentID)))
		b.WriteByte('\n')
	}
	if tree.CycleTerminated {
		b.WriteString(pal.Red(fmt.Sprintf("[parent_cycle] %s", tree.CycleTargetID)))
		b.WriteByte('\n')
	}

	b.WriteString(pal.Dim(fmt.Sprintf("  %-3s  %-8s  %s", "PRI", "STATE", "HIERARCHY")))
	b.WriteByte('\n')

	anyTrunc := false
	var walk func(n domain.TicketTreeNode, prefix string, isLast bool, isRoot bool, collapseAbove string)
	walk = func(n domain.TicketTreeNode, prefix string, isLast bool, isRoot bool, collapseAbove string) {
		gutter := "  "
		if n.IsFocus {
			gutter = pal.Blue("▶ ")
		}
		branch := ""
		nextPrefix := prefix
		if !isRoot {
			if isLast {
				branch = "└─ "
				nextPrefix = prefix + "   "
			} else {
				branch = "├─ "
				nextPrefix = prefix + "│  "
			}
		}

		collapsedSuffix := ""
		if !n.DescendantsExpanded && n.Ticket.ChildCount > 0 {
			collapsedSuffix = fmt.Sprintf(" (+%d children)", n.Ticket.ChildCount)
		}

		// Fixed left columns: 2 + 3 + 2 + 8 + 2 = 17.
		used := 17 + DisplayWidth(prefix) + DisplayWidth(branch) + DisplayWidth(n.Ticket.ID) + 2 + DisplayWidth(collapsedSuffix)
		title := n.Ticket.Title
		if trunc && res.Mode == ModeTTY {
			budget := max(res.Width-used, 10)
			var wasTrunc bool
			title, wasTrunc = Truncate(title, budget)
			if wasTrunc {
				anyTrunc = true
			}
		}

		b.WriteString(gutter)
		b.WriteString(pal.Priority(n.Ticket.Priority))
		b.WriteString("   ")
		b.WriteString(pal.State(n.Ticket.State))
		if pad := 8 - len(string(n.Ticket.State)); pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString("  ")
		b.WriteString(prefix)
		b.WriteString(branch)
		b.WriteString(pal.Cyan(n.Ticket.ID))
		b.WriteString("  ")
		b.WriteString(title)
		if collapsedSuffix != "" {
			b.WriteString(pal.Dim(collapsedSuffix))
		}
		b.WriteByte('\n')

		collapseChildren := collapseAbove != "" && n.OnAncestryPath && !n.IsFocus && n.Ticket.ID != collapseAbove
		for i, ch := range n.Children {
			childLast := i == len(n.Children)-1
			if collapseChildren && !ch.OnAncestryPath {
				ch.DescendantsExpanded = false
				ch.Children = nil
				walk(ch, nextPrefix, childLast, false, "")
				continue
			}
			nextCollapse := ""
			if collapseChildren && ch.OnAncestryPath {
				nextCollapse = collapseAbove
			}
			walk(ch, nextPrefix, childLast, false, nextCollapse)
		}
	}

	walk(tree.Root, "", true, true, collapseAboveParentID)

	b.WriteString(pal.Dim("▶ focused ticket  ·  (+N children) collapsed branch\n"))
	if anyTrunc {
		b.WriteString(pal.Dim("Hint:") + " Some titles were truncated; pass --no-trunc to show full titles.\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// RelSummaryData holds the filtered components rendered by `rel summary`.
type RelSummaryData struct {
	Hierarchies     []HierarchySummaryComponent
	BlockingChains  []BlockingChainSummary
	RelatedClusters []domain.RelatedCluster
}

// HierarchySummaryComponent describes one connected parent-child component.
type HierarchySummaryComponent struct {
	RootIDs           []string
	MemberIDs         []string
	Edges             []domain.GraphEdge
	HasCycle          bool
	HasDanglingParent bool
}

// BlockingChainSummary describes one connected blocked_by component.
type BlockingChainSummary struct {
	MemberIDs    []string
	Edges        []domain.GraphEdge
	BlockerCycle bool
}

// RenderRelSummary writes `rel summary` topology digest.
func RenderRelSummary(w io.Writer, cfg Config, data RelSummaryData) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(HorizontalRule(fmt.Sprintf("Hierarchies (%d)", len(data.Hierarchies)), res.Width))
	b.WriteByte('\n')
	if len(data.Hierarchies) == 0 {
		b.WriteString("  (none)\n")
	} else {
		for i, h := range data.Hierarchies {
			var tags []string
			if h.HasDanglingParent {
				tags = append(tags, "[dangling_parent]")
			}
			if h.HasCycle {
				tags = append(tags, "[parent_cycle]")
			}
			tagStr := ""
			if len(tags) > 0 {
				tagStr = " " + pal.Red(strings.Join(tags, " "))
			}
			b.WriteString(fmt.Sprintf("  #%-2d (%d tickets)%s: %s\n",
				i+1, len(h.MemberIDs), tagStr, strings.Join(h.MemberIDs, ", ")))
			for _, e := range h.Edges {
				dangling := ""
				if e.Dangling {
					dangling = " " + pal.Red("[dangling_parent]")
				}
				b.WriteString(fmt.Sprintf("      %s ─▶ parent %s%s\n", e.SourceID, e.TargetID, dangling))
			}
		}
	}

	b.WriteByte('\n')
	b.WriteString(HorizontalRule(fmt.Sprintf("Blocking Chains (%d) [blocker ─▶ blocked]", len(data.BlockingChains)), res.Width))
	b.WriteByte('\n')
	if len(data.BlockingChains) == 0 {
		b.WriteString("  (none)\n")
	} else {
		for i, ch := range data.BlockingChains {
			cycle := ""
			if ch.BlockerCycle {
				cycle = pal.Red("[blocker_cycle] ")
			}
			b.WriteString(fmt.Sprintf("  #%-2d %s%s\n", i+1, cycle, strings.Join(ch.MemberIDs, ", ")))
			for _, e := range ch.Edges {
				b.WriteString(fmt.Sprintf("      %s ─▶ %s\n", e.TargetID, e.SourceID))
			}
		}
	}

	b.WriteByte('\n')
	b.WriteString(HorizontalRule(fmt.Sprintf("Related Clusters (%d)", len(data.RelatedClusters)), res.Width))
	b.WriteByte('\n')
	if len(data.RelatedClusters) == 0 {
		b.WriteString("  (none)\n")
	} else {
		for i, cl := range data.RelatedClusters {
			b.WriteString(fmt.Sprintf("  #%-2d %s\n", i+1, strings.Join(cl.MemberIDs, ", ")))
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}

// RenderRelGraph writes `rel graph` node-grouped adjacency list.
func RenderRelGraph(w io.Writer, cfg Config, g domain.Graph) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(HorizontalRule(fmt.Sprintf("Nodes (%d)", len(g.Nodes)), res.Width))
	b.WriteByte('\n')
	if len(g.Nodes) == 0 {
		b.WriteString("  (none)\n")
	} else {
		for _, n := range g.Nodes {
			cGlyph := pal.Dim("-")
			if n.Claimed {
				cGlyph = pal.Orange("●")
			}
			stateCell := pal.State(n.State)
			if pad := 8 - len(string(n.State)); pad > 0 {
				stateCell += strings.Repeat(" ", pad)
			}
			b.WriteString(fmt.Sprintf("  %s  %s  %s  %s  %s\n",
				pal.Cyan(n.ID), pal.Priority(n.Priority), stateCell, cGlyph, n.Title))
		}
	}

	b.WriteByte('\n')
	b.WriteString(HorizontalRule(fmt.Sprintf("Edges (%d)", len(g.Edges)), res.Width))
	b.WriteByte('\n')
	if len(g.Edges) == 0 {
		b.WriteString("  (none)\n")
	} else {
		for _, e := range g.Edges {
			dangling := ""
			if e.Dangling {
				dangling = " " + pal.Red("[dangling]")
			}
			b.WriteString(fmt.Sprintf("  %s  %s ─▶ %s%s\n",
				PadRight(string(e.Type), 10), e.SourceID, e.TargetID, dangling))
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}
