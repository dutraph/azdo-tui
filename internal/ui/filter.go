package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/theme"
)

// newFilterInput returns a small textinput configured for inline
// filtering. Suggestions are on by default; the view is expected to
// call SetSuggestions(names) after loading its data so the user gets
// ghost-text completion (right-arrow / tab to accept).
func newFilterInput() textinput.Model {
	ti := textinput.New()
	ti.Prompt = "/"
	ti.Placeholder = "filter…"
	ti.CharLimit = 64
	ti.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	ti.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorText)
	ti.ShowSuggestions = true
	return ti
}

// matchesFilter returns true when every space-delimited word in q is
// contained (case-insensitive) somewhere in s.
func matchesFilter(s, q string) bool {
	if q == "" {
		return true
	}
	s = strings.ToLower(s)
	for _, term := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(s, term) {
			return false
		}
	}
	return true
}
