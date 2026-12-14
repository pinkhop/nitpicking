package ui

import (
	"fmt"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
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

func runHuhForm(form *huh.Form, streams shared.IOStreams, cfg DisplayConfig) error {
	form = form.
		WithInput(streams.Stdin).
		WithOutput(streams.Stderr).
		WithTheme(buildHuhTheme(cfg)).
		WithAccessible(cfg.Accessible)
	if err := form.Run(); err != nil {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Interactive input cancelled", err.Error())
	}
	return nil
}

// RunTicketCreateForm runs the inline huh form on stderr for ticket create --interactive.
func RunTicketCreateForm(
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
		allLabelOptions = append(allLabelOptions, huh.NewOption(kv, kv).Selected(true))
	}
	for _, kv := range workspaceLabels {
		if !preSet[kv] {
			allLabelOptions = append(allLabelOptions, huh.NewOption(kv, kv))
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
	if err := runHuhForm(form, streams, cfg); err != nil {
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

// RunTicketUpdateForm runs the inline huh form on stderr for ticket update --interactive.
func RunTicketUpdateForm(
	streams shared.IOStreams,
	cfg DisplayConfig,
	current *core.TicketView,
	req *core.TicketUpdateRequest,
) error {
	if err := checkInteractiveTTY(streams); err != nil {
		return err
	}

	title := current.Title
	if req.Title != nil {
		title = *req.Title
	}
	pri := current.Priority
	if req.Priority != nil {
		pri = *req.Priority
	}
	parent := ""
	if current.Parent != nil {
		parent = *current.Parent
	}
	if req.ParentSet {
		if req.Parent == nil {
			parent = ""
		} else {
			parent = *req.Parent
		}
	}
	desc := current.Description
	if req.Description != nil {
		desc = *req.Description
	}
	ac := current.AcceptanceCriteria
	if req.AcceptanceCriteria != nil {
		ac = *req.AcceptanceCriteria
	}
	confirm := true

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().Title("Title").Value(&title).Validate(func(s string) error {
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
				).Value(&pri),
			huh.NewInput().Title("Parent (leave blank to clear)").Value(&parent).Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return nil
				}
				_, _, err := core.ParseTicketID(s)
				return err
			}),
		),
		huh.NewGroup(
			huh.NewText().Title("Description (ctrl+e for $EDITOR; empty clears)").ExternalEditor(true).Value(&desc),
			huh.NewText().Title("Acceptance Criteria (ctrl+e for $EDITOR; empty clears)").ExternalEditor(true).Value(&ac),
			huh.NewConfirm().Title(fmt.Sprintf("Apply update to %s?", current.TicketID)).Affirmative("Save").Negative("Cancel").Value(&confirm),
		),
	)
	if err := runHuhForm(form, streams, cfg); err != nil {
		return err
	}
	if !confirm {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Cancelled", "ticket update cancelled")
	}

	req.Title = &title
	req.Priority = &pri
	req.Description = &desc
	req.AcceptanceCriteria = &ac
	req.ParentSet = true
	if strings.TrimSpace(parent) == "" {
		req.Parent = nil
	} else {
		p := parent
		req.Parent = &p
	}
	return nil
}

// RunCommentAddForm runs the inline huh form on stderr for comment add --interactive.
func RunCommentAddForm(streams shared.IOStreams, cfg DisplayConfig, ticketID string, body *string) error {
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
	if err := runHuhForm(form, streams, cfg); err != nil {
		return err
	}
	if !confirm {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Cancelled", "comment cancelled")
	}
	*body = val
	return nil
}

// RunStateCloseForm runs the inline huh form on stderr for state close --interactive.
func RunStateCloseForm(streams shared.IOStreams, cfg DisplayConfig, ticketID string, reason *string) error {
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
	if err := runHuhForm(form, streams, cfg); err != nil {
		return err
	}
	if !confirm {
		return core.NewError(core.CategoryValidationError, "interactive_cancelled", "Cancelled", "close cancelled")
	}
	*reason = val
	return nil
}
