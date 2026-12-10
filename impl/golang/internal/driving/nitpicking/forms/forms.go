// Package forms isolates charm.land/huh/v2 interactive terminal forms on stderr
// behind nitpicking.AuthoringPrompter.
package forms

import (
	"context"
	"errors"
	"io"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	cliadapter "github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// Options configures interactive form I/O, accessibility, and color styling.
type Options struct {
	Stdin      io.Reader
	Stderr     io.Writer
	NoColor    string
	Term       string
	Accessible string
}

// Prompter implements cliadapter.AuthoringPrompter using inline huh forms on stderr.
type Prompter struct {
	opts Options
}

// New constructs a Prompter bound to opts.
func New(opts Options) *Prompter {
	return &Prompter{opts: opts}
}

// IsAccessible reports whether forms should run in line-by-line accessible mode.
func (p *Prompter) IsAccessible() bool {
	return p.opts.Term == "dumb" || p.opts.Accessible == "1"
}

// BlueFocusTheme builds the custom blue-rail focus theme for huh v2 forms,
// degrading to unstyled borders when NO_COLOR or TERM=dumb is active.
func (p *Prompter) BlueFocusTheme(isDark bool) *huh.Styles {
	styles := huh.ThemeCharm(isDark)
	if p.opts.NoColor != "" || p.opts.Term == "dumb" {
		styles.Focused.Base = lipgloss.NewStyle()
		styles.Focused.Title = lipgloss.NewStyle()
		styles.Focused.SelectedOption = lipgloss.NewStyle()
		styles.Focused.SelectSelector = lipgloss.NewStyle()
		return styles
	}
	blue := lipgloss.Color("75")
	styles.Focused.Base = styles.Focused.Base.BorderForeground(blue)
	styles.Focused.Title = styles.Focused.Title.Foreground(blue).Bold(true)
	styles.Focused.SelectSelector = styles.Focused.SelectSelector.Foreground(blue)
	styles.Focused.SelectedOption = styles.Focused.SelectedOption.Foreground(blue).Bold(true)
	return styles
}

func (p *Prompter) runForm(ctx context.Context, groups ...*huh.Group) error {
	form := huh.NewForm(groups...).
		WithInput(p.opts.Stdin).
		WithOutput(p.opts.Stderr).
		WithAccessible(p.IsAccessible()).
		WithTheme(huh.ThemeFunc(p.BlueFocusTheme))

	err := form.RunWithContext(ctx)
	if errors.Is(err, huh.ErrUserAborted) {
		return domain.NewValidationError("", "interactive form cancelled by user")
	}
	return err
}

// PromptCreate collects ticket creation fields interactively on stderr.
func (p *Prompter) PromptCreate(ctx context.Context, in cliadapter.PromptCreateInput) (domain.CreateTicketInput, error) {
	title := in.Title
	priority := in.Priority
	if priority == "" {
		priority = domain.PriorityP2
	}
	state := in.State
	if state == "" {
		state = domain.StateOpen
	}
	parent := in.Parent
	selectedLabels := make([]string, 0, len(in.Labels))
	selectedSet := make(map[string]struct{}, len(in.Labels))
	for _, lbl := range in.Labels {
		kv := lbl.Key + ":" + lbl.Value
		selectedLabels = append(selectedLabels, kv)
		selectedSet[kv] = struct{}{}
	}
	var labelOpts []huh.Option[string]
	seenAvail := make(map[string]struct{}, len(in.AvailableLabels)+len(selectedLabels))
	for _, kv := range selectedLabels {
		labelOpts = append(labelOpts, huh.NewOption(kv, kv).Selected(true))
		seenAvail[kv] = struct{}{}
	}
	for _, kv := range in.AvailableLabels {
		if _, ok := seenAvail[kv]; ok {
			continue
		}
		labelOpts = append(labelOpts, huh.NewOption(kv, kv))
	}

	desc := in.Description
	ac := in.AcceptanceCriteria
	confirm := true

	g1Fields := []huh.Field{
		huh.NewInput().
			Title("Title").
			Value(&title).
			Validate(func(s string) error {
				return domain.ValidateTitle(s)
			}),
		huh.NewSelect[domain.Priority]().
			Title("Priority").
			Description("P0 = highest, P4 = lowest").
			Options(
				huh.NewOption("P0  Critical", domain.PriorityP0),
				huh.NewOption("P1  High", domain.PriorityP1),
				huh.NewOption("P2  Normal (default)", domain.PriorityP2),
				huh.NewOption("P3  Low", domain.PriorityP3),
				huh.NewOption("P4  Backlog", domain.PriorityP4),
			).
			Value(&priority),
		huh.NewSelect[domain.State]().
			Title("State").
			Inline(true).
			Options(
				huh.NewOption("open", domain.StateOpen),
				huh.NewOption("deferred", domain.StateDeferred),
			).
			Value(&state),
		huh.NewInput().
			Title("Parent (optional ticket ID)").
			Value(&parent).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return nil
				}
				_, err := domain.ParseTicketID(strings.TrimSpace(s), "", "parent")
				return err
			}),
	}
	if len(labelOpts) > 0 {
		g1Fields = append(g1Fields, huh.NewMultiSelect[string]().
			Title("Labels").
			Filterable(true).
			Options(labelOpts...).
			Value(&selectedLabels))
	}

	g2 := huh.NewGroup(
		huh.NewText().
			Title("Description (ctrl+e for $EDITOR)").
			ExternalEditor(true).
			Value(&desc),
		huh.NewText().
			Title("Acceptance Criteria (ctrl+e for $EDITOR)").
			ExternalEditor(true).
			Value(&ac),
		huh.NewConfirm().
			Title("Create ticket?").
			Affirmative("Create").
			Negative("Cancel").
			Value(&confirm),
	)

	if err := p.runForm(ctx, huh.NewGroup(g1Fields...), g2); err != nil {
		return domain.CreateTicketInput{}, err
	}
	if !confirm {
		return domain.CreateTicketInput{}, domain.NewValidationError("", "ticket creation cancelled")
	}

	var parentPtr *string
	if trimmed := strings.TrimSpace(parent); trimmed != "" {
		parentPtr = &trimmed
	}
	labels := make([]domain.Label, 0, len(selectedLabels))
	for _, raw := range selectedLabels {
		lbl, err := domain.ParseLabelPair(raw, "labels")
		if err != nil {
			return domain.CreateTicketInput{}, err
		}
		labels = append(labels, lbl)
	}

	return domain.CreateTicketInput{
		Title:              title,
		Description:        desc,
		AcceptanceCriteria: ac,
		Priority:           priority,
		InitialState:       state,
		Parent:             parentPtr,
		Labels:             labels,
	}, nil
}

// PromptUpdate collects partial ticket updates with tri-state keep/replace/clear semantics.
func (p *Prompter) PromptUpdate(ctx context.Context, in cliadapter.PromptUpdateInput) (domain.UpdateTicketPatch, error) {
	title := in.Current.Title
	if in.Title != nil {
		title = *in.Title
	}
	priority := in.Current.Priority
	if in.Priority != nil {
		priority = *in.Priority
	}
	parent := ""
	if in.Current.Parent != nil {
		parent = *in.Current.Parent
	}
	if in.Parent.Set {
		if in.Parent.Null {
			parent = ""
		} else {
			parent = in.Parent.Value
		}
	}
	desc := in.Current.Description
	if in.Description.Set {
		if in.Description.Null {
			desc = ""
		} else {
			desc = in.Description.Value
		}
	}
	ac := in.Current.AcceptanceCriteria
	if in.AcceptanceCriteria.Set {
		if in.AcceptanceCriteria.Null {
			ac = ""
		} else {
			ac = in.AcceptanceCriteria.Value
		}
	}
	confirm := true

	g1 := huh.NewGroup(
		huh.NewInput().
			Title("Title").
			Value(&title).
			Validate(func(s string) error {
				return domain.ValidateTitle(s)
			}),
		huh.NewSelect[domain.Priority]().
			Title("Priority").
			Options(
				huh.NewOption("P0  Critical", domain.PriorityP0),
				huh.NewOption("P1  High", domain.PriorityP1),
				huh.NewOption("P2  Normal", domain.PriorityP2),
				huh.NewOption("P3  Low", domain.PriorityP3),
				huh.NewOption("P4  Backlog", domain.PriorityP4),
			).
			Value(&priority),
		huh.NewInput().
			Title("Parent (leave blank to clear)").
			Value(&parent).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return nil
				}
				_, err := domain.ParseTicketID(strings.TrimSpace(s), "", "parent")
				return err
			}),
	)
	g2 := huh.NewGroup(
		huh.NewText().
			Title("Description (ctrl+e for $EDITOR; empty clears)").
			ExternalEditor(true).
			Value(&desc),
		huh.NewText().
			Title("Acceptance Criteria (ctrl+e for $EDITOR; empty clears)").
			ExternalEditor(true).
			Value(&ac),
		huh.NewConfirm().
			Title("Apply update to "+in.Current.ID+"?").
			Affirmative("Save").
			Negative("Cancel").
			Value(&confirm),
	)

	if err := p.runForm(ctx, g1, g2); err != nil {
		return domain.UpdateTicketPatch{}, err
	}
	if !confirm {
		return domain.UpdateTicketPatch{}, domain.NewValidationError("", "ticket update cancelled")
	}

	var patch domain.UpdateTicketPatch
	if title != in.Current.Title {
		patch.Title = domain.SetField(title)
	}
	if priority != in.Current.Priority {
		patch.Priority = domain.SetField(priority)
	}
	trimmedParent := strings.TrimSpace(parent)
	switch {
	case trimmedParent == "" && in.Current.Parent != nil:
		patch.Parent = domain.ClearField[string]()
	case trimmedParent != "" && (in.Current.Parent == nil || *in.Current.Parent != trimmedParent):
		patch.Parent = domain.SetField(trimmedParent)
	}
	switch {
	case desc == "" && in.Current.Description != "":
		patch.Description = domain.ClearField[string]()
	case desc != in.Current.Description:
		patch.Description = domain.SetField(desc)
	}
	switch {
	case ac == "" && in.Current.AcceptanceCriteria != "":
		patch.AcceptanceCriteria = domain.ClearField[string]()
	case ac != in.Current.AcceptanceCriteria:
		patch.AcceptanceCriteria = domain.SetField(ac)
	}
	return patch, nil
}

// PromptCommentAdd collects a multiline comment body interactively on stderr.
func (p *Prompter) PromptCommentAdd(ctx context.Context, ticketID, initialBody string) (string, error) {
	body := initialBody
	confirm := true

	g := huh.NewGroup(
		huh.NewText().
			Title("Comment for "+ticketID+" (ctrl+e for $EDITOR)").
			ExternalEditor(true).
			Value(&body).
			Validate(func(s string) error {
				return domain.ValidateNonWhitespaceText(s, "body")
			}),
		huh.NewConfirm().
			Title("Add comment?").
			Affirmative("Post").
			Negative("Cancel").
			Value(&confirm),
	)
	if err := p.runForm(ctx, g); err != nil {
		return "", err
	}
	if !confirm {
		return "", domain.NewValidationError("", "comment creation cancelled")
	}
	return body, nil
}

// PromptStateClose collects a multiline closing reason interactively on stderr.
func (p *Prompter) PromptStateClose(ctx context.Context, ticketID, initialReason string) (string, error) {
	reason := initialReason
	confirm := true

	g := huh.NewGroup(
		huh.NewText().
			Title("Closing reason for "+ticketID+" (ctrl+e for $EDITOR)").
			ExternalEditor(true).
			Value(&reason).
			Validate(func(s string) error {
				return domain.ValidateNonWhitespaceText(s, "closing_reason")
			}),
		huh.NewConfirm().
			Title("Close "+ticketID+"?").
			Affirmative("Close").
			Negative("Cancel").
			Value(&confirm),
	)
	if err := p.runForm(ctx, g); err != nil {
		return "", err
	}
	if !confirm {
		return "", domain.NewValidationError("", "state close cancelled")
	}
	return reason, nil
}
