package ui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/config"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// orgView is the in-TUI org-switch picker (`:org` / `:orgs`). It lists
// every configured organization, stars the active one, and lets the
// user pick a new one with ⏎. On select we publish an orgSwitchedMsg
// that the root model picks up to rebuild the API client and reset
// the navigation stack.
//
// To add a new org from here we just exit and remind the user to run
// `azdo login` — building a full add-org form inside the TUI would
// duplicate the pat-view's form work for limited additional value.
type orgView struct {
	cfg *config.Config

	tbl table.Model

	keys struct {
		Select key.Binding
		Cancel key.Binding
	}
}

// orgSwitchedMsg is published when the user picks a different org.
// app.go handles it by hot-swapping the client + popping the stack
// back to a fresh Projects view.
type orgSwitchedMsg struct {
	name string
}

func newOrgView(cfg *config.Config) *orgView {
	v := &orgView{cfg: cfg}
	v.keys.Select = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "switch"))
	v.keys.Cancel = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))

	cols := []table.Column{
		{Title: "ORG", Width: 36},
		{Title: "DEFAULT PROJECT", Width: 28},
		{Title: "CLONE", Width: 8},
	}
	rows := make([]table.Row, 0, len(cfg.Orgs))
	for _, o := range cfg.Orgs {
		name := o.Name
		if o.Name == cfg.Active {
			// Plain " ★" — no embedded ANSI in cell content, same
			// rule the rest of the views follow to avoid breaking
			// the table's Selected highlight.
			name = o.Name + " ★"
		}
		proj := o.Project
		if proj == "" {
			proj = "(none)"
		}
		proto := o.CloneProtocol
		if proto == "" {
			proto = "https"
		}
		rows = append(rows, table.Row{name, proj, proto})
	}
	v.tbl = newStyledTable(cols, rows, 10)
	return v
}

func (v *orgView) Title() string { return "Organizations" }
func (v *orgView) Init() tea.Cmd { return nil }

func (v *orgView) Update(msg tea.Msg) (view, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch {
		case key.Matches(k, v.keys.Cancel):
			return v, func() tea.Msg { return popViewMsg{} }
		case key.Matches(k, v.keys.Select):
			row := v.tbl.SelectedRow()
			if row == nil {
				return v, nil
			}
			// Strip the " ★" decoration when comparing.
			name := row[0]
			const star = " ★"
			if len(name) > len(star) && name[len(name)-len(star):] == star {
				name = name[:len(name)-len(star)]
			}
			if name == v.cfg.Active {
				return v, func() tea.Msg { return toast("Already on " + name) }
			}
			n := name
			return v, func() tea.Msg { return orgSwitchedMsg{name: n} }
		}
		if next, handled := applyFastTableScroll(v.tbl, k); handled {
			v.tbl = next
			return v, nil
		}
	}
	var c tea.Cmd
	v.tbl, c = v.tbl.Update(msg)
	return v, c
}

func (v *orgView) View(w, h int) string {
	tableW, _ := tableLayout(w, 3)
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 4)

	primary := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.ColorMuted)

	header := primary.Render("Switch organization") + "  " +
		muted.Render(fmt.Sprintf("active: %s · %d configured", v.cfg.Active, len(v.cfg.Orgs)))
	hint := muted.Render("⏎ switch · esc cancel · run `azdo login` from the shell to add another")

	body := lipgloss.JoinVertical(lipgloss.Left, header, "", v.tbl.View(), "", hint)
	return padView(body, w)
}

func (v *orgView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Select, v.keys.Cancel}
}
func (v *orgView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Select, v.keys.Cancel}}
}
func (v *orgView) Absorbing() bool { return false }
