package ui

import (
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// view is the interface every screen implements.
type view interface {
	Init() tea.Cmd
	Update(tea.Msg) (view, tea.Cmd)
	View(width, height int) string
	Title() string
	ShortHelp() []key.Binding
	FullHelp() [][]key.Binding
	// Absorbing reports whether the view currently has an active text input
	// or modal that should swallow key presses (so global hotkeys like
	// "q", "j", "/" do not fire while the user types).
	Absorbing() bool
}
