package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

type branchesView struct {
	client  *api.Client
	repo    api.Repository
	all     []api.GitRef
	tbl     table.Model
	loading bool

	// inline "new branch" prompt — base = currently-selected branch.
	creating  bool
	createIn  textinput.Model
	createErr string

	keys struct {
		Open    key.Binding
		New     key.Binding
		Commits key.Binding
		Refresh key.Binding
	}
}

func newBranchesView(c *api.Client, repo api.Repository) *branchesView {
	ci := textinput.New()
	ci.Prompt = "name: "
	ci.Placeholder = "feature/my-branch"
	ci.CharLimit = 200
	ci.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	ci.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorText)

	v := &branchesView{client: c, repo: repo, loading: true, createIn: ci}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "browse"))
	v.keys.New = key.NewBinding(key.WithKeys("N"), key.WithHelp("N", "new branch"))
	v.keys.Commits = key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "commits"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.tbl = newStyledTable(branchCols(), nil, 10)
	return v
}

func (v *branchesView) Title() string { return "Branches · " + v.repo.Name }

func (v *branchesView) Init() tea.Cmd { return v.load() }

func (v *branchesView) load() tea.Cmd {
	id := v.repo.ID
	return func() tea.Msg {
		items, err := v.client.ListBranches(bg(), id)
		if err != nil {
			return errMsg{err}
		}
		return branchesLoadedMsg{repoID: id, items: items}
	}
}

func (v *branchesView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case branchesLoadedMsg:
		if msg.repoID != v.repo.ID {
			return v, nil
		}
		v.all = msg.items
		v.loading = false
		rows := make([]table.Row, 0, len(v.all))
		defaultBranch := trimRef(v.repo.DefaultBranch)
		for _, b := range v.all {
			name := trimRef(b.Name)
			label := name
			if name == defaultBranch {
				// Plain " ★" — no ANSI styling. Embedded escapes
				// break the row-level Selected highlight and also
				// get truncated mid-sequence by bubbles/table's
				// runewidth.Truncate, leaking fragments like "0m"
				// into the cell.
				label = name + " ★"
			}
			short := b.ObjectID
			if len(short) > 8 {
				short = short[:8]
			}
			rows = append(rows, table.Row{label, short, b.Creator.DisplayName})
		}
		v.tbl.SetRows(rows)
		return v, nil

	case branchCreatedMsg:
		v.creating = false
		v.createIn.Blur()
		v.createIn.SetValue("")
		v.createErr = ""
		v.loading = true
		return v, tea.Batch(
			func() tea.Msg { return toast("Created branch " + msg.name) },
			v.load(),
		)

	case tea.KeyMsg:
		if v.creating {
			switch msg.String() {
			case "esc":
				v.creating = false
				v.createIn.Blur()
				v.createIn.SetValue("")
				v.createErr = ""
				return v, nil
			case "enter":
				name := strings.TrimSpace(v.createIn.Value())
				if name == "" {
					v.createErr = "branch name is required"
					return v, nil
				}
				base := v.selected()
				if base == nil {
					v.createErr = "select a base branch first"
					return v, nil
				}
				v.createErr = ""
				cl := v.client
				repoID := v.repo.ID
				baseSHA := base.ObjectID
				return v, func() tea.Msg {
					if err := cl.CreateBranch(bg(), repoID, name, baseSHA); err != nil {
						return errMsg{err}
					}
					return branchCreatedMsg{name: name}
				}
			}
			var c tea.Cmd
			v.createIn, c = v.createIn.Update(msg)
			return v, c
		}

		switch {
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.New):
			if v.selected() == nil {
				return v, nil
			}
			v.creating = true
			v.createIn.Focus()
			return v, textinput.Blink
		case key.Matches(msg, v.keys.Open):
			if r := v.selected(); r != nil {
				name := trimRef(r.Name)
				repo := v.repo
				return v, func() tea.Msg {
					return pushViewMsg{v: newFilesView(v.client, repo, name, "/")}
				}
			}
		case key.Matches(msg, v.keys.Commits):
			if r := v.selected(); r != nil {
				name := trimRef(r.Name)
				repo := v.repo
				return v, func() tea.Msg {
					return pushViewMsg{v: newCommitsView(v.client, repo, name)}
				}
			}
		}
	}
	if k, ok := msg.(tea.KeyMsg); ok {
		if next, handled := applyFastTableScroll(v.tbl, k); handled {
			v.tbl = next
			return v, nil
		}
	}
	var c tea.Cmd
	v.tbl, c = v.tbl.Update(msg)
	return v, c
}

func (v *branchesView) selected() *api.GitRef {
	row := v.tbl.SelectedRow()
	if row == nil {
		return nil
	}
	// row[0] is styled with ANSI codes for the default branch (bold cyan
	// "main ★"). We must strip those before comparing — earlier this
	// matched the raw escape-sequence string and the lookup silently
	// failed for the default branch, which is exactly the one users
	// pick first. So: strip ANSI, drop the " ★" suffix, then compare.
	label := strings.TrimSuffix(strings.TrimSpace(stripANSI(row[0])), " ★")
	label = strings.TrimSpace(label)
	for i := range v.all {
		if trimRef(v.all[i].Name) == label {
			return &v.all[i]
		}
	}
	return nil
}

func (v *branchesView) View(w, h int) string {
	tableW, colSum := tableLayout(w, 3)
	v.tbl.SetColumns(branchColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 4)
	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("branches", len(v.all), v.tbl.Cursor()))
	if v.loading && len(v.all) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left, header, theme.Faint.Render("loading branches…")), w)
	}
	body := lipgloss.JoinVertical(lipgloss.Left, header, v.tbl.View())

	if v.creating {
		base := v.selected()
		baseName := "(none)"
		if base != nil {
			baseName = trimRef(base.Name)
		}
		title := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).
			Render("Create branch off " + baseName)
		var errLine string
		if v.createErr != "" {
			errLine = lipgloss.NewStyle().Foreground(theme.ColorError).Render("✗ " + v.createErr)
		}
		hint := lipgloss.NewStyle().Foreground(theme.ColorMuted).
			Render("⏎ cria · esc cancela")
		box := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(theme.ColorPrimary).
			Padding(0, 1).
			Width(tableW).
			Render(lipgloss.JoinVertical(lipgloss.Left, title, v.createIn.View(), errLine, hint))
		body = lipgloss.JoinVertical(lipgloss.Left, body, "", box)
	}

	return padView(body, w)
}

func (v *branchesView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.New, v.keys.Commits, v.keys.Refresh}
}
func (v *branchesView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Open, v.keys.New, v.keys.Commits, v.keys.Refresh}}
}
func (v *branchesView) Absorbing() bool { return v.creating }

func branchCols() []table.Column { return branchColsForWidth(80) }

// branchColsForWidth distributes width inside the given budget.
//	SHA(12) + CREATOR(28) + BRANCH(rest) == budget
func branchColsForWidth(budget int) []table.Column {
	shaW := 12
	authorW := 28
	nameW := budget - shaW - authorW
	if nameW < 16 {
		nameW = 16
	}
	return []table.Column{
		{Title: "BRANCH", Width: nameW},
		{Title: "SHA", Width: shaW},
		{Title: "CREATOR", Width: authorW},
	}
}
