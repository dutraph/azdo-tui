package ui

import (
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// menuEntry is a row on the project menu.
type menuEntry struct {
	hotkey      string
	label       string
	description string
	icon        string
	open        func(*api.Client) view
}

// projectMenuView is the second screen — once a project is selected,
// it lists the resources available inside it (Pipelines, Repos, PRs,
// Approvals). The user picks one with ⏎ or its hotkey.
type projectMenuView struct {
	client  *api.Client
	project string

	entries []menuEntry
	cursor  int

	keys struct {
		Up      key.Binding
		Down    key.Binding
		Open    key.Binding
		Pipes   key.Binding
		Repos   key.Binding
		PRs     key.Binding
		Approv  key.Binding
	}
}

func newProjectMenuView(c *api.Client, project string) *projectMenuView {
	v := &projectMenuView{client: c, project: project}
	v.entries = []menuEntry{
		{
			hotkey:      "p",
			label:       "Pipelines",
			description: "build & release pipelines, runs, live logs, approvals",
			icon:        "⚙",
			open:        func(c *api.Client) view { return newPipelinesView(c) },
		},
		{
			hotkey:      "r",
			label:       "Repos",
			description: "git repositories, branches, files, commits",
			icon:        "❮❯",
			open:        func(c *api.Client) view { return newReposView(c) },
		},
		{
			hotkey:      "w",
			label:       "Pull Requests",
			description: "all active PRs across the project's repositories",
			icon:        "↟",
			open:        func(c *api.Client) view { return newPullRequestsView(c, "") },
		},
		{
			hotkey:      "a",
			label:       "Approvals",
			description: "pipeline gates waiting for your decision",
			icon:        "✓",
			open:        func(c *api.Client) view { return newApprovalsView(c) },
		},
	}
	v.keys.Up = key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up"))
	v.keys.Down = key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down"))
	v.keys.Open = key.NewBinding(key.WithKeys("enter", "l", "right"), key.WithHelp("⏎", "open"))
	v.keys.Pipes = key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "pipelines"))
	v.keys.Repos = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "repos"))
	v.keys.PRs = key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "pull requests"))
	v.keys.Approv = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "approvals"))
	return v
}

func (v *projectMenuView) Title() string  { return v.project }
func (v *projectMenuView) Init() tea.Cmd  { return nil }
func (v *projectMenuView) Absorbing() bool { return false }

func (v *projectMenuView) Update(msg tea.Msg) (view, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch {
		case key.Matches(km, v.keys.Up):
			if v.cursor > 0 {
				v.cursor--
			}
		case key.Matches(km, v.keys.Down):
			if v.cursor < len(v.entries)-1 {
				v.cursor++
			}
		case key.Matches(km, v.keys.Open):
			return v, v.open(v.entries[v.cursor])
		case key.Matches(km, v.keys.Pipes):
			return v, v.open(v.entries[0])
		case key.Matches(km, v.keys.Repos):
			return v, v.open(v.entries[1])
		case key.Matches(km, v.keys.PRs):
			return v, v.open(v.entries[2])
		case key.Matches(km, v.keys.Approv):
			return v, v.open(v.entries[3])
		}
	}
	return v, nil
}

func (v *projectMenuView) open(e menuEntry) tea.Cmd {
	cl := v.client
	return func() tea.Msg { return pushViewMsg{v: e.open(cl)} }
}

func (v *projectMenuView) View(w, h int) string {
	// Card-style menu rendered centered.
	title := lipgloss.NewStyle().
		Foreground(theme.ColorPrimary).
		Bold(true).
		Render("▲ " + v.project)
	sub := lipgloss.NewStyle().
		Foreground(theme.ColorMuted).
		Render("what do you want to look at?")

	itemW := 56
	rows := []string{title, sub, ""}
	for i, e := range v.entries {
		hk := lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("[" + e.hotkey + "]")
		icon := lipgloss.NewStyle().Foreground(theme.ColorSecondary).Render(e.icon)
		label := lipgloss.NewStyle().Foreground(theme.ColorText).Bold(true).Render(e.label)
		desc := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(e.description)

		line := hk + "  " + icon + "  " + label + "  " + desc
		boxStyle := lipgloss.NewStyle().
			Width(itemW).
			Padding(0, 1).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(theme.ColorBorder)
		if i == v.cursor {
			boxStyle = boxStyle.
				BorderForeground(theme.ColorPrimary).
				Background(theme.ColorBgSel)
		}
		rows = append(rows, boxStyle.Render(line))
	}

	card := lipgloss.JoinVertical(lipgloss.Left, rows...)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, card)
}

func (v *projectMenuView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.Pipes, v.keys.Repos, v.keys.PRs, v.keys.Approv}
}
func (v *projectMenuView) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{v.keys.Up, v.keys.Down, v.keys.Open},
		{v.keys.Pipes, v.keys.Repos, v.keys.PRs, v.keys.Approv},
	}
}
