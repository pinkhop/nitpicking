package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestHiddenCharacterNote_ShowsWhereTheCharactersAre(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		value     string
		multiLine bool
		want      string
	}{
		{"plain title", "Fix the login page", false, ""},
		{"non-ASCII title", "漢字 \U0001F468\u200d\U0001F469", false, ""},
		{"override in title", "safe \u202Egnp.exe", false, `Contains hidden control characters: safe \u202egnp.exe`},
		{"line feed in title", "one\ntwo", false, `Contains hidden control characters: one\ntwo`},
		{"escape sequence in title", "a\x1b[2Jb", false, `Contains hidden control characters: a\x1b[2Jb`},
		{"invalid UTF-8 in title", "a\xffb", false, `Contains hidden control characters: a\xffb`},
		{"plain prose", "one\r\n\ttwo\n", true, ""},
		{"override in prose", "one\r\ntwo\n\tthree \u202Efour\nfive", true, `Contains hidden control characters: line 3: three \u202efour`},
		{"overrides in several lines of prose", "a\u202Eb\nplain\nc\u202Ed\ne\u202Ef", true, `Contains hidden control characters: line 1: a\u202eb (and in 2 more lines)`},
		{"overrides in two lines of prose", "a\u202Eb\nc\u202Ed", true, `Contains hidden control characters: line 1: a\u202eb (and in 1 more line)`},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := hiddenCharacterNote(tc.value, tc.multiLine)

			// Then
			if got != tc.want {
				t.Errorf("want %q, got %q", tc.want, got)
			}
		})
	}
}

func TestHiddenCharacterNote_LongLine_ShowsExcerptAroundCharacter(t *testing.T) {
	t.Parallel()

	// Given
	value := strings.Repeat("before ", 100) + "\u202Ehidden" + strings.Repeat(" after", 100)

	// When
	got := hiddenCharacterNote(value, true)

	// Then
	if !strings.Contains(got, `\u202ehidden`) {
		t.Errorf("expected the escaped character in the note, got %q", got)
	}
	if width := displayWidth(got); width > 120 {
		t.Errorf("expected a short note, got %d columns: %q", width, got)
	}
}

// updateFormPages returns the text of both pages of the ticket update form as it is drawn.
func updateFormPages(values *ticketUpdateValues) (first, second string) {
	form := newTicketUpdateForm(DisplayConfig{}, "APP-aaaaaa", values).WithWidth(100)
	form.Init()
	first = ansi.Strip(form.View())
	form.Update(form.NextGroup()())
	second = ansi.Strip(form.View())
	return first, second
}

func TestNewTicketUpdateForm_HiddenCharacters_ShowsNoteAndKeepsValue(t *testing.T) {
	t.Parallel()

	// Given
	values := ticketUpdateValues{
		title:              "title \u202Eone",
		priority:           crdt.PriorityP1,
		description:        "description \u202Etwo",
		acceptanceCriteria: "criteria \u202Ethree",
	}
	stored := values

	// When
	first, second := updateFormPages(&values)

	// Then
	if want := `Contains hidden control characters: title \u202eone`; !strings.Contains(first, want) {
		t.Errorf("expected %q on the first page:\n%s", want, first)
	}
	for _, want := range []string{`line 1: description \u202etwo`, `line 1: criteria \u202ethree`} {
		if !strings.Contains(second, want) {
			t.Errorf("expected %q on the second page:\n%s", want, second)
		}
	}
	if values != stored {
		t.Errorf("expected stored values unchanged, got %+v", values)
	}
}

func TestNewTicketUpdateForm_OrdinaryValues_ShowsNoNote(t *testing.T) {
	t.Parallel()

	// Given
	values := ticketUpdateValues{title: "title", priority: crdt.PriorityP1, description: "a\n\tb", acceptanceCriteria: "c"}

	// When
	first, second := updateFormPages(&values)

	// Then
	if strings.Contains(first+second, "hidden control characters") {
		t.Errorf("expected no note:\n%s\n%s", first, second)
	}
}

func TestInitialTicketUpdateValues_StoredParent_IsEscapedUnlessValid(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name   string
		parent *string
		want   string
	}{
		{"no parent", nil, ""},
		{"valid parent", new("APP-bbbbbb"), "APP-bbbbbb"},
		// The input field drops control characters, which would turn this into a valid ID.
		{"control character inside an ID", new("APP-bbb\x1bbbb"), `APP-bbb\x1bbbb`},
		{"override", new("APP-\u202Ebbbbbb"), `APP-\u202ebbbbbb`},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			current := &core.TicketView{TicketID: "APP-aaaaaa", Title: "t", Parent: tc.parent}

			// When
			values := initialTicketUpdateValues(current, &core.TicketUpdateRequest{})

			// Then
			if values.parent != tc.want {
				t.Errorf("want %q, got %q", tc.want, values.parent)
			}
		})
	}
}
