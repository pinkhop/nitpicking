package ui

import (
	"fmt"
	"slices"
	"strings"

	renderdag "github.com/pinkhop/renderdag-go"

	"github.com/pinkhop/nitpicking/internal/core"
)

const (
	blockingChainMinRowHeight = 2
	blockingChainCycleSuffix  = " [cycle]"
	blockingChainMaxSepWidth  = 32
	blockingChainMinSepWidth  = 16
)

type visitState uint8

const (
	visitStateUnspecified visitState = iota
	visitStateVisiting
	visitStateVisited
)

type dagNodeKey struct {
	id           string
	isCycleGhost bool
}

type blockingChainBackEdge struct {
	from string
	to   string
}

type preparedBlockingChain struct {
	order []dagNodeKey
	links map[dagNodeKey][]renderdag.Link[dagNodeKey]
}

type treeGlyphs struct {
	branch    string
	last      string
	pipe      string
	space     string
	focus     string
	legendSep string
}

func useASCIITree(cfg DisplayConfig, theme Theme) bool {
	return !cfg.IsTTY || !theme.Enabled || cfg.Accessible
}

func selectTreeGlyphs(ascii bool) treeGlyphs {
	if ascii {
		return treeGlyphs{
			branch:    "|- ",
			last:      "\\- ",
			pipe:      "|  ",
			space:     "   ",
			focus:     ">",
			legendSep: "|",
		}
	}
	return treeGlyphs{
		branch:    "├─ ",
		last:      "└─ ",
		pipe:      "│  ",
		space:     "   ",
		focus:     "▶",
		legendSep: "·",
	}
}

func renderHierarchies(hierarchies []core.HierarchyComponent, ruleW int, cfg DisplayConfig, theme Theme) string {
	ascii := useASCIITree(cfg, theme)
	glyphs := selectTreeGlyphs(ascii)
	renderTheme := theme
	if ascii {
		renderTheme = NewTheme(false)
	}

	var sb strings.Builder
	header := fmt.Sprintf("Hierarchies (%d)", len(hierarchies))
	if ascii {
		sb.WriteString(plainSectionHeader(header, ruleW) + "\n")
	} else {
		sb.WriteString(renderTheme.SectionHeader(header, ruleW) + "\n")
	}

	for i, h := range hierarchies {
		if i > 0 {
			_ = sb.WriteByte('\n')
		}
		childrenOf := make(map[string][]string)
		parentOf := make(map[string]string, len(h.Edges))
		danglingParentOf := make(map[string]string)
		for _, e := range h.Edges {
			if e.Dangling {
				danglingParentOf[e.ChildID] = e.ParentID
				continue
			}
			childrenOf[e.ParentID] = append(childrenOf[e.ParentID], e.ChildID)
			parentOf[e.ChildID] = e.ParentID
		}
		for pid := range childrenOf {
			slices.Sort(childrenOf[pid])
		}

		roots := slices.Clone(h.RootIDs)
		if len(roots) == 0 && len(h.MemberIDs) > 0 {
			if start := smallestCycleMember(h.MemberIDs, parentOf); start != "" {
				roots = []string{start}
			} else {
				roots = []string{h.MemberIDs[0]}
			}
		}

		idxLabel := fmt.Sprintf("#%d", i+1)
		prefix := "  " + renderTheme.S(renderTheme.Dim, idxLabel) + "  "
		contIndent := strings.Repeat(" ", 2+len(idxLabel)+2)
		visited := make(map[string]bool, len(h.MemberIDs))

		for rootIdx, rootID := range roots {
			linePrefix := contIndent
			if rootIdx == 0 {
				linePrefix = prefix
			}
			countStr := renderTheme.S(renderTheme.Dim, fmt.Sprintf("(%d tickets)", len(h.MemberIDs)))
			if dp, ok := danglingParentOf[rootID]; ok {
				fmt.Fprintf(&sb, "%s%s %s %s %s %s\n",
					linePrefix,
					renderTheme.S(renderTheme.Cyan, rootID),
					renderTheme.S(renderTheme.Dim, "->"),
					renderTheme.S(renderTheme.Cyan, dp),
					renderTheme.S(renderTheme.YellowBold, "[dangling_parent]"),
					countStr)
			} else {
				fmt.Fprintf(&sb, "%s%s %s\n",
					linePrefix,
					renderTheme.S(renderTheme.Cyan, rootID),
					countStr)
			}
			visited[rootID] = true

			var walk func(nodeID, childPrefix string)
			walk = func(nodeID, childPrefix string) {
				var realChildren []string
				var cycleChildren []string
				for _, cid := range childrenOf[nodeID] {
					if visited[cid] {
						cycleChildren = append(cycleChildren, cid)
					} else {
						realChildren = append(realChildren, cid)
					}
				}
				total := len(realChildren) + len(cycleChildren)
				pos := 0
				for _, cid := range realChildren {
					pos++
					last := pos == total
					branch := glyphs.branch
					nextPrefix := childPrefix + glyphs.pipe
					if last {
						branch = glyphs.last
						nextPrefix = childPrefix + glyphs.space
					}
					fmt.Fprintf(&sb, "%s%s%s\n",
						contIndent,
						renderTheme.S(renderTheme.Dim, childPrefix+branch),
						renderTheme.S(renderTheme.Cyan, cid))
					visited[cid] = true
					walk(cid, nextPrefix)
				}
				for _, cid := range cycleChildren {
					pos++
					last := pos == total
					branch := glyphs.branch
					if last {
						branch = glyphs.last
					}
					fmt.Fprintf(&sb, "%s%s%s %s\n",
						contIndent,
						renderTheme.S(renderTheme.Dim, childPrefix+branch),
						renderTheme.S(renderTheme.Cyan, cid),
						renderTheme.S(renderTheme.RedBold, "[cycle]"))
				}
			}
			walk(rootID, "")
		}
	}
	return sb.String()
}

func smallestCycleMember(members []string, parentOf map[string]string) string {
	sorted := slices.Clone(members)
	slices.Sort(sorted)
	seenIdx := make(map[string]int, len(sorted))
	var path []string
	cur := sorted[0]
	for cur != "" {
		if idx, ok := seenIdx[cur]; ok {
			cycle := path[idx:]
			best := cycle[0]
			for _, id := range cycle[1:] {
				if id < best {
					best = id
				}
			}
			return best
		}
		seenIdx[cur] = len(path)
		path = append(path, cur)
		cur = parentOf[cur]
	}
	return sorted[0]
}

func renderBlockingChains(chains []core.BlockingChainComponent, ruleW int, cfg DisplayConfig, theme Theme) string {
	useASCIILarge := useASCIITree(cfg, theme)
	headerArrow := "▼"
	sepChar := "┄"
	if useASCIILarge {
		headerArrow = "v"
		sepChar = "-"
	}

	var sb strings.Builder
	header := fmt.Sprintf("Blocking Chains (%d) [blocker %s blocked]", len(chains), headerArrow)
	if useASCIILarge {
		sb.WriteString(plainSectionHeader(header, ruleW) + "\n")
	} else {
		sb.WriteString(theme.SectionHeader(header, ruleW) + "\n")
	}

	sepWidth := min(blockingChainMaxSepWidth, max(blockingChainMinSepWidth, ruleW-2))
	separator := "  " + strings.Repeat(sepChar, sepWidth)
	if !useASCIILarge {
		separator = "  " + theme.S(theme.Dim, strings.Repeat(sepChar, sepWidth))
	}

	for i, chain := range chains {
		if i > 0 {
			sb.WriteString(separator + "\n")
		}
		idxLabel := fmt.Sprintf("#%d", i+1)
		prefix := "  " + idxLabel + "  "
		if !useASCIILarge {
			prefix = "  " + theme.S(theme.Dim, idxLabel) + "  "
		}
		contIndent := strings.Repeat(" ", 2+len(idxLabel)+2)

		lines := renderBlockingChainLines(chain, useASCIILarge, theme)
		for lineIdx, line := range lines {
			if lineIdx == 0 {
				sb.WriteString(prefix + line + "\n")
			} else {
				sb.WriteString(contIndent + line + "\n")
			}
		}
	}
	return sb.String()
}

func plainSectionHeader(title string, width int) string {
	w := max(40, min(width, 100))
	rem := max(3, w-len(title)-1)
	return title + " " + strings.Repeat("─", rem)
}

func prepareBlockingChainDAG(chain core.BlockingChainComponent) preparedBlockingChain {
	nodeSet := make(map[string]struct{}, len(chain.MemberIDs))
	for _, id := range chain.MemberIDs {
		nodeSet[id] = struct{}{}
	}
	for _, edge := range chain.Edges {
		nodeSet[edge.BlockerID] = struct{}{}
		nodeSet[edge.BlockedID] = struct{}{}
	}

	nodes := make([]string, 0, len(nodeSet))
	for id := range nodeSet {
		nodes = append(nodes, id)
	}
	slices.Sort(nodes)

	adj := make(map[string][]string, len(nodes))
	inDegree := make(map[string]int, len(nodes))
	edgeSeen := make(map[[2]string]struct{}, len(chain.Edges))
	for _, id := range nodes {
		inDegree[id] = 0
	}
	for _, edge := range chain.Edges {
		pair := [2]string{edge.BlockerID, edge.BlockedID}
		if _, dup := edgeSeen[pair]; dup {
			continue
		}
		edgeSeen[pair] = struct{}{}
		adj[edge.BlockerID] = append(adj[edge.BlockerID], edge.BlockedID)
		inDegree[edge.BlockedID]++
	}
	for id := range adj {
		slices.Sort(adj[id])
	}

	starts := make([]string, 0, len(nodes))
	for _, id := range nodes {
		if inDegree[id] == 0 {
			starts = append(starts, id)
		}
	}
	for _, id := range nodes {
		if inDegree[id] > 0 {
			starts = append(starts, id)
		}
	}

	state := make(map[string]visitState, len(nodes))
	forwardAdj := make(map[string][]string, len(nodes))
	var backEdges []blockingChainBackEdge
	postOrder := make([]string, 0, len(nodes))

	var visit func(current string)
	visit = func(current string) {
		state[current] = visitStateVisiting
		for _, target := range adj[current] {
			switch state[target] {
			case visitStateVisiting:
				backEdges = append(backEdges, blockingChainBackEdge{from: current, to: target})
			case visitStateUnspecified:
				forwardAdj[current] = append(forwardAdj[current], target)
				visit(target)
			case visitStateVisited:
				forwardAdj[current] = append(forwardAdj[current], target)
			}
		}
		state[current] = visitStateVisited
		postOrder = append(postOrder, current)
	}

	for _, start := range starts {
		if state[start] == visitStateUnspecified {
			visit(start)
		}
	}
	slices.Reverse(postOrder)

	order := make([]dagNodeKey, 0, len(postOrder)+len(backEdges))
	links := make(map[dagNodeKey][]renderdag.Link[dagNodeKey], len(postOrder))
	topoPos := make(map[string]int, len(postOrder))
	for i, id := range postOrder {
		topoPos[id] = i
		key := dagNodeKey{id: id}
		order = append(order, key)
		for _, target := range forwardAdj[id] {
			links[key] = append(links[key], renderdag.Direct(dagNodeKey{id: target}))
		}
	}

	if len(backEdges) > 0 {
		ghostSet := make(map[string]struct{}, len(backEdges))
		for _, be := range backEdges {
			ghostSet[be.to] = struct{}{}
		}
		ghostTargets := make([]string, 0, len(ghostSet))
		for target := range ghostSet {
			ghostTargets = append(ghostTargets, target)
		}
		slices.SortFunc(ghostTargets, func(a, b string) int {
			if pa, pb := topoPos[a], topoPos[b]; pa != pb {
				return pa - pb
			}
			return strings.Compare(a, b)
		})
		for _, target := range ghostTargets {
			order = append(order, dagNodeKey{id: target, isCycleGhost: true})
		}

		ghostLinkSeen := make(map[blockingChainBackEdge]struct{}, len(backEdges))
		for _, be := range backEdges {
			if _, dup := ghostLinkSeen[be]; dup {
				continue
			}
			ghostLinkSeen[be] = struct{}{}
			fromKey := dagNodeKey{id: be.from}
			ghostKey := dagNodeKey{id: be.to, isCycleGhost: true}
			links[fromKey] = append(links[fromKey], renderdag.Direct(ghostKey))
		}
	}

	// Order outgoing links furthest-downstream-first so long-running spine
	// edges keep the left column and shorter branches peel off to the right.
	renderPos := make(map[dagNodeKey]int, len(order))
	for i, key := range order {
		renderPos[key] = i
	}
	for key := range links {
		slices.SortFunc(links[key], func(a, b renderdag.Link[dagNodeKey]) int {
			if pa, pb := renderPos[a.Target], renderPos[b.Target]; pa != pb {
				return pb - pa
			}
			return strings.Compare(a.Target.id, b.Target.id)
		})
	}

	return preparedBlockingChain{
		order: order,
		links: links,
	}
}

func renderBlockingChainLines(chain core.BlockingChainComponent, useASCIILarge bool, theme Theme) []string {
	prepared := prepareBlockingChainDAG(chain)
	if len(prepared.order) == 0 {
		return nil
	}

	opts := renderdag.DefaultOptions()
	opts.MinRowHeight = blockingChainMinRowHeight
	shaper := renderdag.NewRowShaperWithOptions[dagNodeKey](opts)

	var prefixRenderer renderdag.PrefixLineRenderer[dagNodeKey]
	nodeGlyph := "■"
	ghostGlyph := "↻"
	if useASCIILarge {
		prefixRenderer = renderdag.NewASCIILargeRenderer[dagNodeKey]()
		nodeGlyph = "o"
		ghostGlyph = "@"
	} else {
		prefixRenderer = renderdag.NewBoxDrawingRenderer[dagNodeKey]()
	}

	formatter := renderdag.NewTextFormatter()
	rendered := make([]string, 0, len(prepared.order)*3)
	hasContent := make([]bool, 0, len(prepared.order)*3)

	for _, key := range prepared.order {
		shape := shaper.NextRowShape(key, prepared.links[key])
		prefixLines := prefixRenderer.NextPrefixLines(&shape)

		if !shape.IsEntry {
			arrowLine := formatArrivalArrowLine(&shape, useASCIILarge)
			if arrowLine != "" {
				if useASCIILarge {
					rendered = append(rendered, arrowLine)
				} else {
					rendered = append(rendered, theme.S(theme.Dim, arrowLine))
				}
				hasContent = append(hasContent, true)
			}
		}

		glyph := nodeGlyph
		message := key.id
		if key.isCycleGhost {
			glyph = ghostGlyph
			message = key.id + blockingChainCycleSuffix
		}

		lines := formatter.NextLines(prefixLines, shape.SeparatorLine, glyph, message, opts.MinRowHeight)
		for _, line := range lines {
			var sb strings.Builder
			nonEmpty := false
			for _, frag := range line {
				if strings.TrimSpace(frag.Text) != "" {
					nonEmpty = true
				}
				if useASCIILarge {
					sb.WriteString(frag.Text)
				} else {
					sb.WriteString(styleBlockingChainFragment(frag, key, theme))
				}
			}
			rendered = append(rendered, sb.String())
			hasContent = append(hasContent, nonEmpty)
		}
	}

	// Trim trailing blank padding lines emitted by MinRowHeight on the final terminal row.
	for len(rendered) > 0 && !hasContent[len(hasContent)-1] {
		rendered = rendered[:len(rendered)-1]
		hasContent = hasContent[:len(hasContent)-1]
	}
	return rendered
}

func formatArrivalArrowLine(shape *renderdag.RowShape[dagNodeKey], useASCIILarge bool) string {
	preLine := shape.PreNodeLine()
	arrowChar := "▼"
	directRail := "│"
	indirectRail := "╷"
	gapLen := shape.Style.ColumnSpacing
	if useASCIILarge {
		arrowChar = "v"
		directRail = "|"
		indirectRail = ":"
		gapLen = max(gapLen, 2)
	}
	gap := strings.Repeat(" ", gapLen)

	var sb strings.Builder
	for col, cell := range preLine {
		switch {
		case col == shape.NodeColumn:
			sb.WriteString(arrowChar)
		case cell == renderdag.PadCellDirect:
			sb.WriteString(directRail)
		case cell == renderdag.PadCellIndirect:
			sb.WriteString(indirectRail)
		case cell == renderdag.PadCellUnspecified, cell == renderdag.PadCellBlank:
			sb.WriteByte(' ')
		}
		sb.WriteString(gap)
	}
	return strings.TrimRight(sb.String(), " ")
}

func styleBlockingChainFragment(frag renderdag.TextFragment, key dagNodeKey, theme Theme) string {
	switch frag.Kind {
	case renderdag.FragmentKindGraph:
		return theme.S(theme.Dim, frag.Text)
	case renderdag.FragmentKindNodeGlyph:
		if key.isCycleGhost {
			return theme.S(theme.RedBold, frag.Text)
		}
		return theme.S(theme.Cyan, frag.Text)
	case renderdag.FragmentKindMessage:
		if key.isCycleGhost {
			return theme.S(theme.Cyan, key.id) + theme.S(theme.RedBold, blockingChainCycleSuffix)
		}
		return theme.S(theme.Cyan, frag.Text)
	case renderdag.FragmentKindUnspecified, renderdag.FragmentKindPadding, renderdag.FragmentKindNewline:
		return frag.Text
	default:
		return frag.Text
	}
}
