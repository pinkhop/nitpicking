package ui

import (
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// firstUnsafeRune returns the first character in rendered output that a terminal would obey or
// hide instead of displaying. Line feeds and tabs are allowed because renderers use them for
// layout.
func firstUnsafeRune(output string) (rune, bool) {
	const allowed = "\n\t\u200C\u200D\u200E\u200F\u061C" +
		"\u0600\u0601\u0602\u0603\u0604\u0605\u06DD\u070F\u0890\u0891\u08E2\U000110BD\U000110CD"
	for _, r := range output {
		if strings.ContainsRune(allowed, r) {
			continue
		}
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return r, true
		}
	}
	return 0, false
}

func assertSafeForTerminal(t *testing.T, output string) {
	t.Helper()
	if r, found := firstUnsafeRune(output); found {
		t.Errorf("output contains unsafe character %U:\n%q", r, output)
	}
}

func TestRenderQueryList_HostileTitleOnTTY_StaysOnOneRow(t *testing.T) {
	t.Parallel()

	// Given
	tickets := []*core.TicketView{{
		TicketID: "APP-aaaaaa",
		Priority: crdt.PriorityP3,
		State:    crdt.StateOpen,
		Title:    "real\rAPP-bbbbbb  P0\r\nAPP-cccccc\tforged \u202Egnp.exe\u202C",
	}}
	cfg := DisplayConfig{IsTTY: true, Width: 200}

	// When
	output := RenderQueryList(tickets, nil, false, "", cfg, NewTheme(false))

	// Then
	assertSafeForTerminal(t, output)
	wantTitle := `real APP-bbbbbb  P0 APP-cccccc forged \u202egnp.exe\u202c` + "\n"
	if !strings.Contains(output, wantTitle) {
		t.Errorf("expected title rendered as %q in output:\n%q", wantTitle, output)
	}
}

func TestRenderQueryList_ControlWhitespaceAndBiDiWhenPiped_EmitsTitleVerbatim(t *testing.T) {
	t.Parallel()

	// Given
	title := "a\r\nb\tc \u202Ed\u202C"
	tickets := []*core.TicketView{{TicketID: "APP-aaaaaa", Priority: crdt.PriorityP3, State: crdt.StateOpen, Title: title}}

	// When
	output := RenderQueryList(tickets, nil, false, "", DisplayConfig{IsTTY: false, Width: 80}, NewTheme(false))

	// Then
	want := "APP-aaaaaa\tP3\topen\tfalse\tfalse\tfalse\t" + title + "\n"
	if output != want {
		t.Errorf("expected stored title verbatim when piped:\nwant %q\ngot  %q", want, output)
	}
}

func TestRenderQueryList_TruncatedHostileTitle_FitsWidth(t *testing.T) {
	t.Parallel()

	// Given
	tickets := []*core.TicketView{{
		TicketID: "APP-aaaaaa",
		Priority: crdt.PriorityP3,
		State:    crdt.StateOpen,
		Title:    strings.Repeat("\u202Ex", 60),
	}}

	// When
	output := RenderQueryList(tickets, nil, true, "", DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

	// Then
	assertSafeForTerminal(t, output)
	row := strings.Split(output, "\n")[1]
	if got := len([]rune(row)); got > 80 {
		t.Errorf("expected escaped title to be truncated to 80 columns, got %d: %q", got, row)
	}
}

func TestRenderError_HostileText_CannotReachTerminal(t *testing.T) {
	t.Parallel()

	// Given
	clipboardWrite := "\x1b]52;c;cm0gLXJmIH4=\x07"
	ce := core.NewError(core.CategoryStorageError, "io_error", "Read failed",
		"open "+clipboardWrite+"\n  Hint: forged\u009b2J \xff: no such file")
	ce.Hint = "check \u202Epath\u202C"
	ce.Context = &core.ErrorContext{
		ExpectedPrefix: "A\x1b[2J",
		ActualPrefix:   "B\x1b[2J",
		TicketID:       "T\x1b[2J",
		TicketIDs:      []string{"L\x1b[2J"},
		CommentID:      "C\x1b[2J",
		OpID:           "O\x1b[2J",
		ClaimAuthor:    "alice\u202E",
	}

	// When
	output := RenderError(ce, DisplayConfig{})

	// Then
	assertSafeForTerminal(t, output)
	wantDetail := `open \x1b]52;c;cm0gLXJmIH4=\x07   Hint: forged\u009b2J \xff: no such file` + "\n"
	if !strings.Contains(output, wantDetail) {
		t.Errorf("expected detail %q in output:\n%q", wantDetail, output)
	}
}

func TestPathRenderers_HostilePath_ShowEscapedPath(t *testing.T) {
	t.Parallel()

	const hostilePath = "/tmp/\x1b]0;x\x07\r\n\u202Enp\xff"
	const wantPath = `"/tmp/\x1b]0;x\a\r\n\u202enp\xff"`
	info := core.WorkspaceInfo{Path: hostilePath, Prefix: "APP", ReplicaID: "r1"}

	testCases := []struct {
		name   string
		render func(cfg DisplayConfig, theme Theme) string
	}{
		{"workspace init", func(_ DisplayConfig, th Theme) string { return RenderWorkspaceInit(info, th) }},
		{"workspace info", func(_ DisplayConfig, th Theme) string { return RenderWorkspaceInfo(info, th) }},
		{"workspace reset", func(_ DisplayConfig, th Theme) string { return RenderWorkspaceReset(info, th) }},
		{"workspace upgrade", func(_ DisplayConfig, th Theme) string {
			return RenderWorkspaceUpgrade(core.WorkspaceUpgradeResult{Info: info, FromVersion: 1, ToVersion: 2}, th)
		}},
		{"workspace upgrade already current", func(_ DisplayConfig, th Theme) string {
			return RenderWorkspaceUpgradeAlreadyCurrent(hostilePath, 2, th)
		}},
		{"workspace doctor", func(cfg DisplayConfig, th Theme) string {
			return RenderWorkspaceDoctor(core.DoctorReport{WorkspacePath: hostilePath, Healthy: true}, cfg, th)
		}},
		{"bundle create", func(_ DisplayConfig, th Theme) string {
			return RenderBundleCreate(core.BundleCreateResult{OutputPath: hostilePath}, th)
		}},
		{"bundle restore", func(_ DisplayConfig, th Theme) string {
			return RenderBundleRestore(core.BundleRestoreResult{WorkspacePath: hostilePath}, th)
		}},
		{"bundle merge", func(cfg DisplayConfig, th Theme) string {
			return RenderBundleMerge(core.BundleMergeResult{InputPath: hostilePath}, cfg, th)
		}},
		{"bundle combine output", func(cfg DisplayConfig, th Theme) string {
			return RenderBundleCombine(core.BundleCombineResult{OutputPath: hostilePath, FirstInput: "a.npb"}, cfg, th)
		}},
		{"bundle combine first input", func(cfg DisplayConfig, th Theme) string {
			return RenderBundleCombine(core.BundleCombineResult{OutputPath: "out.npb", FirstInput: hostilePath}, cfg, th)
		}},
		{"bundle compare first", func(cfg DisplayConfig, th Theme) string {
			return RenderBundleCompare(core.BundleCompareResult{FirstLabel: hostilePath}, time.Unix(0, 0), cfg, th)
		}},
		{"bundle compare second", func(cfg DisplayConfig, th Theme) string {
			return RenderBundleCompare(core.BundleCompareResult{SecondLabel: hostilePath}, time.Unix(0, 0), cfg, th)
		}},
	}
	for _, tc := range testCases {
		for _, isTTY := range []bool{true, false} {
			name := tc.name + " piped"
			if isTTY {
				name = tc.name + " on a TTY"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				// When
				output := tc.render(DisplayConfig{IsTTY: isTTY, Width: 80}, NewTheme(false))

				// Then
				assertSafeForTerminal(t, output)
				if !strings.Contains(output, wantPath) {
					t.Errorf("expected escaped path %q in output:\n%q", wantPath, output)
				}
			})
		}
	}
}

func TestRenderBundleCompare_MergeHint_OffersOnlyPathsSafeToPaste(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		path     string
		wantPath string
	}{
		{"plain path", "/work/peer-2_a.npb", "/work/peer-2_a.npb"},
		{"BiDi override", "/work/a\u202Eb.npb", "<input_path>"},
		{"shell metacharacters", "/work/a;touch x.npb", "<input_path>"},
		{"command substitution", "/work/$(id).npb", "<input_path>"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			res := core.BundleCompareResult{FirstIsWS: true, FirstLabel: "/work/.np", SecondLabel: tc.path}
			res.Result.SecondOnlyCount = 1

			// When
			output := RenderBundleCompare(res, time.Unix(0, 0), DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

			// Then
			want := "bundle merge " + tc.wantPath + " --dry-run"
			if !strings.Contains(output, want) {
				t.Errorf("expected hint to contain %q, got:\n%s", want, output)
			}
		})
	}
}

func TestRenderWorkspaceDoctor_HostileFindingText_IsSanitized(t *testing.T) {
	t.Parallel()

	// Given
	rep := core.DoctorReport{WorkspacePath: "/work/.np", Findings: []core.DoctorFinding{{
		CheckID:      "workspace_integrity",
		Severity:     "error",
		Category:     "integrity",
		TicketIDs:    []string{"APP-\x1b[2J"},
		Message:      "bad \x1b[2J\n    Fix: forged",
		WhyItMatters: "why \x1b[2J",
		Remediation:  "fix \x1b[2J",
	}}}

	// When
	output := RenderWorkspaceDoctor(rep, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

	// Then
	assertSafeForTerminal(t, output)
	if !strings.Contains(output, `Message: bad \x1b[2J     Fix: forged`+"\n") {
		t.Errorf("expected finding message on one line, got:\n%s", output)
	}
}

// renderWithStoredText is one renderer that displays stored text in single-line fields.
type renderWithStoredText struct {
	name   string
	render func(text string, cfg DisplayConfig, theme Theme) string
}

func storedTextRenderers() []renderWithStoredText {
	ticket := func(text string) *core.TicketView {
		return &core.TicketView{
			TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, State: crdt.StateOpen,
			Title: text, Author: text, Labels: map[string]string{"area": text},
			Claimed: true, ClaimAuthor: new(text), ClaimedAtMS: new(int64(0)),
		}
	}
	comment := func(text string) core.CommentMatch {
		return core.CommentMatch{TicketID: "APP-aaaaaa", MatchedAuthor: true, Comment: core.CommentView{
			CommentID: "APP-aaaaaa-cbbbbbb", Author: text, Body: "body",
		}}
	}
	history := func(text string) []crdt.HistoryEntry {
		return []crdt.HistoryEntry{
			{OpType: crdt.OpTicketCreate, OpID: "op1", Author: text, Payload: crdt.HistoryPayload{Title: text}},
			{OpType: crdt.OpFieldUpdate, OpID: "op2", Author: text, Payload: crdt.HistoryPayload{Field: crdt.FieldTitle, FieldValue: new(text)}},
			{OpType: crdt.OpLabelSet, OpID: "op3", Author: text, Payload: crdt.HistoryPayload{LabelKey: "area", LabelValue: text}},
		}
	}
	mergeReport := func(text string) core.MergeReport {
		op := core.ConflictOpInfo{Side: "input", OpID: "op1", Author: text, Value: text}
		return core.MergeReport{Conflicts: []core.ConflictRecord{{
			Category: "concurrent_field_write", TicketID: "APP-aaaaaa", FieldOrKey: "description",
			Winner: op, Losers: []core.ConflictOpInfo{op},
		}}}
	}
	now := time.Unix(0, 0)
	return []renderWithStoredText{
		{"ready", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderReady([]*core.TicketView{ticket(s)}, nil, false, cfg, th)
		}},
		{"query list", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderQueryList([]*core.TicketView{ticket(s)}, nil, false, "", cfg, th)
		}},
		{"claim list", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderClaimList([]*core.TicketView{ticket(s)}, nil, now, cfg, th)
		}},
		{"query blocked", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderQueryBlocked([]*core.TicketView{ticket(s)}, nil, false, cfg, th)
		}},
		{"query search", func(s string, cfg DisplayConfig, th Theme) string {
			hits := []core.QuerySearchHit{{Ticket: ticket(s), MatchedAuthor: true}}
			return RenderQuerySearch(hits, "zzz", false, cfg, th)
		}},
		{"comment search", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderCommentSearch([]core.CommentMatch{comment(s)}, "zzz", cfg, th)
		}},
		{"label list", func(s string, cfg DisplayConfig, th Theme) string {
			groups := []core.LabelListGroup{{Key: "area", Values: []core.LabelValueStat{{Value: s, Total: 1, Open: 1}}}}
			return RenderLabelList(groups, false, cfg, th)
		}},
		{"ticket show", func(s string, cfg DisplayConfig, th Theme) string {
			tv := ticket(s)
			tv.Comments = []core.CommentView{comment(s).Comment}
			return RenderTicketShow(tv, false, now, cfg, th)
		}},
		{"ticket show with comments", func(s string, cfg DisplayConfig, th Theme) string {
			tv := ticket(s)
			tv.Comments = []core.CommentView{comment(s).Comment}
			return RenderTicketShow(tv, true, now, cfg, th)
		}},
		{"ticket history", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketHistory(history(s), false, cfg, th)
		}},
		{"comment show", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderCommentShow(comment(s), cfg, th)
		}},
		{"rel graph", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderRelGraph(core.RelGraphResult{Nodes: []*core.TicketView{ticket(s)}}, false, cfg, th)
		}},
		{"rel tree", func(s string, cfg DisplayConfig, th Theme) string {
			root := &core.TreeNode{TicketID: "APP-aaaaaa", Title: s, Priority: crdt.PriorityP1, State: crdt.StateClosed}
			return RenderRelTree(core.RelTreeResult{Root: root}, false, cfg, th)
		}},
		{"rel tree truncated", func(s string, cfg DisplayConfig, th Theme) string {
			root := &core.TreeNode{TicketID: "APP-aaaaaa", Title: s, Priority: crdt.PriorityP1, State: crdt.StateOpen, Focused: true}
			return RenderRelTree(core.RelTreeResult{Root: root}, true, cfg, th)
		}},
		{"ticket create", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketCreate(core.TicketCreateResult{TicketID: "APP-aaaaaa", Claimed: true, ClaimAuthor: s}, cfg, th)
		}},
		{"ticket update", func(s string, cfg DisplayConfig, th Theme) string {
			changes := []core.FieldChange{{Field: crdt.FieldTitle, Value: s}, {Field: crdt.FieldDescription, Value: s}}
			return RenderTicketUpdate(core.TicketUpdateResult{TicketID: "APP-aaaaaa", Changes: changes}, cfg, th)
		}},
		{"claim break", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderClaimBreak(core.ClaimBreakResult{TicketID: "APP-aaaaaa", WasClaimed: true, ClaimAuthor: s}, cfg, th)
		}},
		{"label set", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderLabelSet("APP-aaaaaa", "area", s, cfg, th)
		}},
		{"bundle merge", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderBundleMerge(core.BundleMergeResult{InputPath: "a.npb", Report: mergeReport(s)}, cfg, th)
		}},
		{"bundle combine", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderBundleCombine(core.BundleCombineResult{OutputPath: "a.npb", FirstInput: "b.npb", Report: mergeReport(s)}, cfg, th)
		}},
	}
}

func TestStoredTextRenderers_HostileTextOnTTY_AddsNoLinesOrControls(t *testing.T) {
	t.Parallel()

	for _, tc := range storedTextRenderers() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			hostile := "a\rb\r\nc\n\td\u202E\u2066e"
			sanitized := `a b c d\u202e\u2066e`
			cfg := DisplayConfig{IsTTY: true, Width: 200}

			// When
			output := tc.render(hostile, cfg, NewTheme(false))
			outputForSanitizedText := tc.render(sanitized, cfg, NewTheme(false))

			// Then
			assertSafeForTerminal(t, output)
			if output != outputForSanitizedText {
				t.Errorf("expected hostile text to render as %q:\nwant %q\ngot  %q", sanitized, outputForSanitizedText, output)
			}
		})
	}
}

func TestStoredTextRenderers_ControlWhitespaceAndBiDiWhenPiped_StayVerbatim(t *testing.T) {
	t.Parallel()

	for _, tc := range storedTextRenderers() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			stored := "a\rb\r\nc\td\u202E\u2066e"

			// When
			output := tc.render(stored, DisplayConfig{IsTTY: false, Width: 80}, NewTheme(false))

			// Then
			if !strings.Contains(output, stored) {
				t.Errorf("expected stored text %q verbatim in piped output:\n%q", stored, output)
			}
		})
	}
}

func TestRenderLabelPropagate_HostileValueOnTTY_IsSanitized(t *testing.T) {
	t.Parallel()

	// Given
	res := core.LabelPropagateResult{Key: "area", Value: "x\u202Ey", UpdatedIDs: []string{"APP-aaaaaa"}}

	// When
	output := RenderLabelPropagate(res, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

	// Then
	assertSafeForTerminal(t, output)
}

func TestRenderTicketHistory_OnelineHostileTextOnTTY_IsSanitized(t *testing.T) {
	t.Parallel()

	// Given
	entries := []crdt.HistoryEntry{{
		OpType: crdt.OpCommentAdd, OpID: "op1", Author: "al\u202Eice",
		Payload: crdt.HistoryPayload{CommentID: "APP-aaaaaa-cbbbbbb", CommentBody: "one\r\ntwo \u202Ethree"},
	}}

	// When
	output := RenderTicketHistory(entries, true, DisplayConfig{IsTTY: true, Width: 200}, NewTheme(false))

	// Then
	assertSafeForTerminal(t, output)
	if !strings.Contains(output, `APP-aaaaaa-cbbbbbb one two \u202ethree`+"\n") {
		t.Errorf("expected sanitized one-line summary, got:\n%q", output)
	}
}

func TestRenderQuerySearch_HostileProseOnTTY_ExcerptIsSanitizedAndHighlighted(t *testing.T) {
	t.Parallel()

	// Given
	hits := []core.QuerySearchHit{{Ticket: &core.TicketView{
		TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, State: crdt.StateOpen,
		Title: "ab\u202Ecd", Description: "ab\u202Ecd",
	}}}
	theme := NewTheme(true)

	// When
	output := RenderQuerySearch(hits, "b\u202Ec", false, DisplayConfig{IsTTY: true, Color: true, Width: 80}, theme)

	// Then
	if strings.ContainsRune(output, '\u202E') {
		t.Errorf("expected BiDi override escaped, got:\n%q", output)
	}
	wantMatch := theme.S(theme.SearchMatch, `b\u202ec`)
	if got := strings.Count(output, wantMatch); got != 2 {
		t.Errorf("expected match highlighted in title and excerpt, got %d highlights:\n%q", got, output)
	}
}

func TestRenderMarkdown_HostileProseOnTTY_KeepsLinesAndIsSafe(t *testing.T) {
	t.Parallel()

	// Given
	src := "first\rsecond\r\nthird \u202Eabc\u202C\n\n- item\n\n```\ncode\rmore\n\tindented\n```\n\n| h |\n| - |\n| \u2066cell |\n"

	// When
	output := RenderMarkdown(src, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false), "  ", "")

	// Then
	assertSafeForTerminal(t, output)
	for _, wantLine := range []string{"  first\n", "  second\n", `  third \u202eabc\u202c` + "\n", "  • item\n", "    code\n", "    more\n", "    \tindented\n"} {
		if !strings.Contains(output, wantLine) {
			t.Errorf("expected line %q in output:\n%q", wantLine, output)
		}
	}
	if !strings.Contains(output, `\u2066cell`) {
		t.Errorf("expected escaped table cell in output:\n%q", output)
	}
}

func TestRenderMarkdown_CharacterReferencesOnTTY_DoNotDecodeToControls(t *testing.T) {
	t.Parallel()

	// Given
	src := "&#27;[2J &#x202e;x [a](<&#27;]52;c;AA&#7;>) `&#27;` ![i](&#x1b;) <http://e.com/&#27;>\n\n[ref]\n\n[ref]: &#27;x \"&#27;\"\n"

	// When
	output := RenderMarkdown(src, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false), "", "")

	// Then
	assertSafeForTerminal(t, output)
}

func TestRenderMarkdown_Piped_EmitsProseVerbatim(t *testing.T) {
	t.Parallel()

	// Given
	src := "a\r\nb\rc \u202Ed\n"

	// When
	output := RenderMarkdown(src, DisplayConfig{IsTTY: false, Width: 80}, NewTheme(false), "", "")

	// Then
	if output != src {
		t.Errorf("expected prose verbatim when piped: want %q, got %q", src, output)
	}
}

func TestNewLabelOption_HostileLabel_DisplaysEscapedAndSelectsVerbatim(t *testing.T) {
	t.Parallel()

	// Given
	label := "area:x\u202Ey"

	// When
	option := newLabelOption(label)

	// Then
	if want := `area:x\u202ey`; option.Key != want {
		t.Errorf("expected displayed label %q, got %q", want, option.Key)
	}
	if option.Value != label {
		t.Errorf("expected selected value %q, got %q", label, option.Value)
	}
}

func TestSanitizers_InvisibleCharacters_AreEscapedExceptScriptSupport(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		text      string
		wantLine  string
		wantPath  string
		wantProse string
	}{
		{"zero-width space", "a\u200Bb", `a\u200bb`, `"a\u200bb"`, `a\u200bb`},
		{"byte order mark", "a\uFEFFb", `a\ufeffb`, `"a\ufeffb"`, `a\ufeffb`},
		{"soft hyphen", "a\u00ADb", `a\u00adb`, `"a\u00adb"`, `a\u00adb`},
		{"tag character", "a\U000E0041b", `a\U000e0041b`, `"a\U000e0041b"`, `a\U000e0041b`},
		{"line separator", "a\u2028b", "a b", `"a\u2028b"`, "a\nb"},
		{"paragraph separator", "a\u2029b", "a b", `"a\u2029b"`, "a\nb"},
		{
			"visible Arabic, Syriac, and Kaithi signs",
			"\u0600\u0605\u06DD\u070F\u0890\u0891\u08E2\U000110BD\U000110CD1",
			"\u0600\u0605\u06DD\u070F\u0890\u0891\u08E2\U000110BD\U000110CD1",
			"\u0600\u0605\u06DD\u070F\u0890\u0891\u08E2\U000110BD\U000110CD1",
			"\u0600\u0605\u06DD\u070F\u0890\u0891\u08E2\U000110BD\U000110CD1",
		},
		{"joiners", "a\u200C\u200Db", "a\u200C\u200Db", "a\u200C\u200Db", "a\u200C\u200Db"},
		{"implicit directional marks", "a\u200E\u200F\u061Cb", "a\u200E\u200F\u061Cb", "a\u200E\u200F\u061Cb", "a\u200E\u200F\u061Cb"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			line, path, prose := sanitizeLine(tc.text), sanitizePath(tc.text), sanitizeProse(tc.text)

			// Then
			if line != tc.wantLine {
				t.Errorf("line: want %+q, got %+q", tc.wantLine, line)
			}
			if path != tc.wantPath {
				t.Errorf("path: want %+q, got %+q", tc.wantPath, path)
			}
			if prose != tc.wantProse {
				t.Errorf("prose: want %+q, got %+q", tc.wantProse, prose)
			}
		})
	}
}

func TestSanitizePath_QuotesOnlyPathsThatNeedEscaping(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		path string
		want string
	}{
		{"Unix path", "/home/dk/a b.npb", "/home/dk/a b.npb"},
		{"Windows path", `C:\Users\dk\new project\.np`, `C:\Users\dk\new project\.np`},
		{"Windows network path", `\\server\share\b.npb`, `\\server\share\b.npb`},
		{"non-ASCII path", "/home/dk/漢字/é.npb", "/home/dk/漢字/é.npb"},
		{"literal backslash and n", `/work/a\nb.npb`, `/work/a\nb.npb`},
		{"line feed", "/work/a\nb.npb", `"/work/a\nb.npb"`},
		{"backslash beside an escape", "C:\\new\u202Ex", `"C:\\new\u202ex"`},
		{"escape sequence", "/work/\x1b]52;c;AA\x07", `"/work/\x1b]52;c;AA\a"`},
		{"invalid UTF-8", "/work/\xff", `"/work/\xff"`},
		{"imitated quoted form", `"a\nb.npb"`, `"\"a\\nb.npb\""`},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := sanitizePath(tc.path)

			// Then
			if got != tc.want {
				t.Errorf("want %s, got %s", tc.want, got)
			}
		})
	}
}

func TestSanitizePath_EveryUnsafeCharacter_IsEscaped(t *testing.T) {
	t.Parallel()

	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !shared.IsUnsafeToDisplay(r) {
			continue
		}

		// When
		got := sanitizePath("/a" + string(r))

		// Then
		if strings.ContainsRune(got, r) {
			t.Errorf("%U reached the output: %q", r, got)
		}
	}
}

func TestSanitizeLine_LiteralBackslash_IsUnchanged(t *testing.T) {
	t.Parallel()

	// Given
	title := `Fix C:\new and \n handling`

	// When
	got := sanitizeLine(title)

	// Then
	if got != title {
		t.Errorf("want %q, got %q", title, got)
	}
}
