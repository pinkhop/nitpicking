package ui

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"golang.org/x/term"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/interrupt"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

func checkInteractiveTTY(streams shared.IOStreams) error {
	if !streams.StdinIsTTY || !streams.StderrIsTTY {
		return core.NewError(core.CategoryValidationError, "interactive_requires_tty", "Interactive mode requires a TTY",
			"--interactive requires both stdin and stderr to be connected to a terminal")
	}
	return nil
}

func buildHuhTheme(cfg DisplayConfig) huh.Theme {
	return huh.ThemeFunc(func(isDark bool) *huh.Styles {
		if !cfg.ErrColor {
			t := huh.ThemeBase(isDark)
			t.Focused.Base = lipgloss.NewStyle()
			t.Focused.Title = lipgloss.NewStyle()
			t.Focused.SelectSelector = lipgloss.NewStyle().SetString("> ")
			t.Focused.SelectedOption = lipgloss.NewStyle()
			return t
		}
		t := huh.ThemeCharm(isDark)
		t.Focused.Base = t.Focused.Base.BorderForeground(lipgloss.Color("75"))
		t.Focused.Title = lipgloss.NewStyle().Foreground(lipgloss.Color("75")).Bold(true)
		t.Focused.SelectSelector = t.Focused.SelectSelector.Foreground(lipgloss.Color("75"))
		t.Focused.SelectedOption = lipgloss.NewStyle().Foreground(lipgloss.Color("75")).Bold(true)
		return t
	})
}

// resetFormTerminalModes undoes the terminal modes that a full-screen form sets: Kitty keyboard
// events, modified keys, focus events, bracketed paste, Unicode widths, and a hidden cursor. A form
// does not use the alternate screen.
//
// The first sequence removes the newest entry from the terminal's stack of keyboard modes. For a few
// milliseconds while a form opens or closes, that entry can belong to the program that started this
// one, which then loses its enhanced keys until it sets them again. Bubble Tea does not say whether
// it has added its entry. The other sequences are safe to repeat.
const resetFormTerminalModes = "\x1b[<1u\x1b[>4m\x1b[?1004l\x1b[?2004l\x1b[?2027l\x1b[?25h\r\n"

// terminalRestorer records the state of the terminal, and returns a function that restores it for
// when the process has to end before a form has closed.
func terminalRestorer(streams shared.IOStreams) func() {
	restore := func() {}
	// Windows keeps separate states for input and output.
	for _, fd := range []uintptr{streams.StdinFD, streams.StderrFD} {
		state, err := term.GetState(int(fd)) // #nosec G115 -- valid OS fd
		if err != nil {
			continue // Not a terminal, so there is nothing to restore.
		}
		restoreOthers := restore
		restore = func() {
			restoreOthers()
			// Best-effort: the process is about to end.
			_ = term.Restore(int(fd), state) // #nosec G115 -- valid OS fd
		}
	}
	return func() {
		// Best-effort: the process is about to end. Windows interprets the sequences only until the
		// output state is restored. The states come first on other systems, where a stalled terminal
		// can block the write, but not a change of state.
		if runtime.GOOS == "windows" {
			_, _ = io.WriteString(streams.Stderr, resetFormTerminalModes)
			restore()
			return
		}
		restore()
		_, _ = io.WriteString(streams.Stderr, resetFormTerminalModes)
	}
}

func runHuhForm(ctx context.Context, form *huh.Form, streams shared.IOStreams, cfg DisplayConfig) error {
	input, output := streams.Stdin, streams.Stderr
	if cfg.Accessible {
		// Accessible mode reads lines and does not watch the context. After an interruption, it
		// would still print every prompt that is left.
		input = interrupt.NewTerminalReader(ctx, streams.Stdin)
		output = interrupt.NewWriter(ctx, streams.Stderr)
	} else {
		// The form handles Ctrl-C itself, and leaves it to the editor while one is open.
		defer interrupt.HoldKeyboardInterrupts(ctx)()
		defer interrupt.OnForcedEnd(ctx, terminalRestorer(streams))()
	}
	form = form.
		WithInput(input).
		WithOutput(output).
		WithTheme(buildHuhTheme(cfg)).
		WithAccessible(cfg.Accessible)
	if err := form.RunWithContext(ctx); err != nil {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Interactive input cancelled", err.Error())
	}
	// A form that was ended by SIGTERM returns no error, but the user has not submitted it.
	// Accessible mode does not record that a form was completed.
	if ctx.Err() != nil || (!cfg.Accessible && form.State != huh.StateCompleted) {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Interactive input cancelled", "the form was not submitted")
	}
	return nil
}

// newLabelOption returns a form option that displays label safely and selects it verbatim.
func newLabelOption(label string) huh.Option[string] {
	return huh.NewOption(sanitizeLine(label), label)
}

// RunTicketCreateForm runs the inline huh form on stderr for ticket create --interactive.
func RunTicketCreateForm(
	ctx context.Context,
	streams shared.IOStreams,
	cfg DisplayConfig,
	req *core.TicketCreateRequest,
	workspaceLabels []string,
) error {
	if err := checkInteractiveTTY(streams); err != nil {
		return err
	}

	title := req.Title
	pri := req.Priority
	if pri == "" {
		pri = crdt.PriorityP2
	}
	st := req.State
	if st == "" {
		st = crdt.StateOpen
	}
	parent := ""
	if req.Parent != nil {
		parent = *req.Parent
	}
	desc := req.Description
	ac := req.AcceptanceCriteria
	confirm := true

	preLabels := make([]string, 0, len(req.Labels))
	preSet := make(map[string]bool, len(req.Labels))
	for _, lp := range req.Labels {
		kv := lp.Key + ":" + lp.Value
		preLabels = append(preLabels, kv)
		preSet[kv] = true
	}
	selectedLabels := append([]string(nil), preLabels...)

	var allLabelOptions []huh.Option[string]
	for _, kv := range preLabels {
		allLabelOptions = append(allLabelOptions, newLabelOption(kv).Selected(true))
	}
	for _, kv := range workspaceLabels {
		if !preSet[kv] {
			allLabelOptions = append(allLabelOptions, newLabelOption(kv))
		}
	}

	g1Fields := []huh.Field{
		huh.NewInput().Title("Title").Value(&title).Validate(func(s string) error {
			return crdt.ValidateTitle(s)
		}),
		huh.NewSelect[crdt.Priority]().
			Title("Priority").
			Description("P0 = highest, P4 = lowest").
			Options(
				huh.NewOption("P0  Critical", crdt.PriorityP0),
				huh.NewOption("P1  High", crdt.PriorityP1),
				huh.NewOption("P2  Normal (default)", crdt.PriorityP2),
				huh.NewOption("P3  Low", crdt.PriorityP3),
				huh.NewOption("P4  Backlog", crdt.PriorityP4),
			).Value(&pri),
		huh.NewSelect[crdt.State]().
			Title("State").
			Inline(true).
			Options(
				huh.NewOption("open", crdt.StateOpen),
				huh.NewOption("deferred", crdt.StateDeferred),
			).Value(&st),
		huh.NewInput().Title("Parent (optional ticket ID)").Value(&parent).Validate(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return nil
			}
			_, _, err := core.ParseTicketID(s)
			return err
		}),
	}
	if len(allLabelOptions) > 0 {
		g1Fields = append(g1Fields, huh.NewMultiSelect[string]().
			Title("Labels").
			Filterable(true).
			Options(allLabelOptions...).
			Value(&selectedLabels))
	}

	form := huh.NewForm(
		huh.NewGroup(g1Fields...),
		huh.NewGroup(
			huh.NewText().Title("Description (ctrl+e for $EDITOR)").ExternalEditor(true).Value(&desc),
			huh.NewText().Title("Acceptance Criteria (ctrl+e for $EDITOR)").ExternalEditor(true).Value(&ac),
			huh.NewConfirm().Title("Create ticket?").Affirmative("Create").Negative("Cancel").Value(&confirm),
		),
	)
	if err := runHuhForm(ctx, form, streams, cfg); err != nil {
		return err
	}
	if !confirm {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Cancelled", "ticket creation cancelled")
	}

	req.Title = title
	req.Priority = pri
	req.State = st
	if strings.TrimSpace(parent) == "" {
		req.Parent = nil
	} else {
		p := parent
		req.Parent = &p
	}
	req.Description = desc
	req.AcceptanceCriteria = ac
	req.Labels = nil
	for _, kv := range selectedLabels {
		k, v, err := core.ParseLabelAssignment(kv)
		if err != nil {
			return err
		}
		req.Labels = append(req.Labels, core.LabelPair{Key: k, Value: v})
	}
	return nil
}

// labelWithNote returns the title and description of a form field that has a note. Accessible
// mode prints only the title, so there the note becomes part of it.
func labelWithNote(cfg DisplayConfig, label, note string) (title, description string) {
	if note != "" && cfg.Accessible {
		return note + "\n" + label, ""
	}
	return label, note
}

// hiddenCharacterNote returns a note that shows the hidden characters in a form value as
// escapes, or "" if it has none. In a multi-line value, line breaks and tabs are ordinary, and
// the note shows only the first line that has other hidden characters.
func hiddenCharacterNote(value string, multiLine bool) string {
	const excerptColumns = 60
	const intro = "Contains hidden control characters: "

	lines := []string{value}
	if multiLine {
		value = lineBreaksToLineFeeds.Replace(value)
		lines = strings.Split(strings.ReplaceAll(value, "\t", " "), "\n")
	}
	firstExcerpt := ""
	firstLineNumber := 0
	affectedLines := 0
	for i, line := range lines {
		escaped, firstEscape := escapeHiddenCharacters(line)
		if firstEscape == "" {
			continue
		}
		affectedLines++
		if affectedLines == 1 {
			firstExcerpt = excerptAroundMatch(escaped, firstEscape, excerptColumns, NewTheme(false))
			firstLineNumber = i + 1
		}
	}
	if affectedLines == 0 {
		return ""
	}
	if !multiLine {
		return intro + firstExcerpt
	}
	note := fmt.Sprintf("%sline %d: %s", intro, firstLineNumber, firstExcerpt)
	switch otherLines := affectedLines - 1; otherLines {
	case 0:
		return note
	case 1:
		return note + " (and in 1 more line)"
	default:
		return fmt.Sprintf("%s (and in %d more lines)", note, otherLines)
	}
}

// ticketUpdateValues holds the values that the ticket update form edits.
type ticketUpdateValues struct {
	title              string
	priority           crdt.Priority
	parent             string
	description        string
	acceptanceCriteria string
	confirm            bool
}

// initialTicketUpdateValues returns the stored values of current, replaced by those that req
// already sets.
func initialTicketUpdateValues(current *core.TicketView, req *core.TicketUpdateRequest) ticketUpdateValues {
	values := ticketUpdateValues{
		title:              current.Title,
		priority:           current.Priority,
		description:        current.Description,
		acceptanceCriteria: current.AcceptanceCriteria,
		confirm:            true,
	}
	if req.Title != nil {
		values.title = *req.Title
	}
	if req.Priority != nil {
		values.priority = *req.Priority
	}
	if current.Parent != nil {
		// A valid ID stays as it is. An invalid one is escaped, because the input field drops
		// control characters and could turn it into the ID of another ticket. Saving parses the
		// parent, so the escapes cannot be stored.
		values.parent = sanitizeIdentifier(*current.Parent)
	}
	if req.ParentSet {
		if req.Parent == nil {
			values.parent = ""
		} else {
			values.parent = *req.Parent
		}
	}
	if req.Description != nil {
		values.description = *req.Description
	}
	if req.AcceptanceCriteria != nil {
		values.acceptanceCriteria = *req.AcceptanceCriteria
	}
	return values
}

// newTicketUpdateForm returns the form that edits values. A field holds its stored value as it
// is, because saving an escaped value would store the escapes. A note beside the field shows
// any hidden characters in the value.
func newTicketUpdateForm(cfg DisplayConfig, ticketID string, values *ticketUpdateValues) *huh.Form {
	titleLabel, titleNote := labelWithNote(cfg, "Title", hiddenCharacterNote(values.title, false))
	descriptionLabel, descriptionNote := labelWithNote(cfg, "Description (ctrl+e for $EDITOR; empty clears)",
		hiddenCharacterNote(values.description, true))
	criteriaLabel, criteriaNote := labelWithNote(cfg, "Acceptance Criteria (ctrl+e for $EDITOR; empty clears)",
		hiddenCharacterNote(values.acceptanceCriteria, true))

	return huh.NewForm(
		huh.NewGroup(
			huh.NewInput().Title(titleLabel).Description(titleNote).Value(&values.title).Validate(func(s string) error {
				return crdt.ValidateTitle(s)
			}),
			huh.NewSelect[crdt.Priority]().
				Title("Priority").
				Options(
					huh.NewOption("P0  Critical", crdt.PriorityP0),
					huh.NewOption("P1  High", crdt.PriorityP1),
					huh.NewOption("P2  Normal", crdt.PriorityP2),
					huh.NewOption("P3  Low", crdt.PriorityP3),
					huh.NewOption("P4  Backlog", crdt.PriorityP4),
				).Value(&values.priority),
			huh.NewInput().Title("Parent (leave blank to clear)").Value(&values.parent).Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return nil
				}
				_, _, err := core.ParseTicketID(s)
				return err
			}),
		),
		huh.NewGroup(
			huh.NewText().Title(descriptionLabel).Description(descriptionNote).ExternalEditor(true).Value(&values.description),
			huh.NewText().Title(criteriaLabel).Description(criteriaNote).ExternalEditor(true).Value(&values.acceptanceCriteria),
			huh.NewConfirm().Title(fmt.Sprintf("Apply update to %s?", sanitizeIdentifier(ticketID))).Affirmative("Save").Negative("Cancel").Value(&values.confirm),
		),
	)
}

// RunTicketUpdateForm runs the inline huh form on stderr for ticket update --interactive.
func RunTicketUpdateForm(
	ctx context.Context,
	streams shared.IOStreams,
	cfg DisplayConfig,
	current *core.TicketView,
	req *core.TicketUpdateRequest,
) error {
	if err := checkInteractiveTTY(streams); err != nil {
		return err
	}

	values := initialTicketUpdateValues(current, req)
	form := newTicketUpdateForm(cfg, current.TicketID, &values)
	if err := runHuhForm(ctx, form, streams, cfg); err != nil {
		return err
	}
	if !values.confirm {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Cancelled", "ticket update cancelled")
	}

	req.Title = &values.title
	req.Priority = &values.priority
	req.Description = &values.description
	req.AcceptanceCriteria = &values.acceptanceCriteria
	req.ParentSet = true
	if strings.TrimSpace(values.parent) == "" {
		req.Parent = nil
	} else {
		p := values.parent
		req.Parent = &p
	}
	return nil
}

// RunCommentAddForm runs the inline huh form on stderr for comment add --interactive.
// The form displays ticketID as given, so it must be a canonical TicketID.
func RunCommentAddForm(ctx context.Context, streams shared.IOStreams, cfg DisplayConfig, ticketID string, body *string) error {
	if err := checkInteractiveTTY(streams); err != nil {
		return err
	}
	val := *body
	confirm := true
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewText().Title(fmt.Sprintf("Comment for %s (ctrl+e for $EDITOR)", ticketID)).
				ExternalEditor(true).
				Value(&val).
				Validate(func(s string) error { return crdt.ValidateCommentBody(s) }),
			huh.NewConfirm().Title("Add comment?").Affirmative("Post").Negative("Cancel").Value(&confirm),
		),
	)
	if err := runHuhForm(ctx, form, streams, cfg); err != nil {
		return err
	}
	if !confirm {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Cancelled", "comment cancelled")
	}
	*body = val
	return nil
}

// RunStateCloseForm runs the inline huh form on stderr for state close --interactive.
// The form displays ticketID as given, so it must be a canonical TicketID.
func RunStateCloseForm(ctx context.Context, streams shared.IOStreams, cfg DisplayConfig, ticketID string, reason *string) error {
	if err := checkInteractiveTTY(streams); err != nil {
		return err
	}
	val := *reason
	confirm := true
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewText().Title(fmt.Sprintf("Closing reason for %s (ctrl+e for $EDITOR)", ticketID)).
				ExternalEditor(true).
				Value(&val).
				Validate(func(s string) error { return crdt.ValidateCommentBody(s) }),
			huh.NewConfirm().Title(fmt.Sprintf("Close %s?", ticketID)).Affirmative("Close").Negative("Cancel").Value(&confirm),
		),
	)
	if err := runHuhForm(ctx, form, streams, cfg); err != nil {
		return err
	}
	if !confirm {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Cancelled", "close cancelled")
	}
	*reason = val
	return nil
}
