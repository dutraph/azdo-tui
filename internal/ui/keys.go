package ui

import "github.com/charmbracelet/bubbles/key"

// keymap holds every global keybinding. Per-view bindings live in
// the view that uses them so the help overlay can compose them.
type keymap struct {
	Up        key.Binding
	Down      key.Binding
	PageUp    key.Binding
	PageDown  key.Binding
	Home      key.Binding
	End       key.Binding
	Enter     key.Binding
	Back      key.Binding
	Refresh   key.Binding
	Filter    key.Binding
	Command   key.Binding
	Help      key.Binding
	Quit      key.Binding
	Projects  key.Binding
	Pipelines key.Binding
	Repos     key.Binding
	PRs       key.Binding
	Approvals key.Binding
}

func defaultKeys() keymap {
	return keymap{
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+u"), key.WithHelp("PgUp", "page up")),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+d"), key.WithHelp("PgDn", "page down")),
		Home:     key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g", "top")),
		End:      key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G", "bottom")),
		Enter:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "select")),
		Back:     key.NewBinding(key.WithKeys("esc", "backspace"), key.WithHelp("esc", "back")),
		Refresh:  key.NewBinding(key.WithKeys("r", "ctrl+r"), key.WithHelp("r", "refresh")),
		Filter:   key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
		Command:  key.NewBinding(key.WithKeys(":"), key.WithHelp(":", "command")),
		Help:     key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:     key.NewBinding(key.WithKeys("ctrl+c", "q"), key.WithHelp("q", "quit")),
		Projects: key.NewBinding(key.WithKeys("0"), key.WithHelp("0", "projects")),
		Pipelines: key.NewBinding(key.WithKeys("1"), key.WithHelp("1", "pipelines")),
		Repos:    key.NewBinding(key.WithKeys("2"), key.WithHelp("2", "repos")),
		PRs:      key.NewBinding(key.WithKeys("3"), key.WithHelp("3", "pull requests")),
		Approvals: key.NewBinding(key.WithKeys("4"), key.WithHelp("4", "approvals")),
	}
}
