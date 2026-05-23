package ui

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

type commitsView struct {
	client  *api.Client
	repo    api.Repository
	branch  string
	all     []api.Commit
	tbl     table.Model
	loading bool

	keys struct {
		Open    key.Binding
		Refresh key.Binding
	}
}

func newCommitsView(c *api.Client, repo api.Repository, branch string) *commitsView {
	v := &commitsView{client: c, repo: repo, branch: branch, loading: true}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "diff in $PAGER"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.tbl = newStyledTable(commitCols(), nil, 10)
	return v
}

func (v *commitsView) Title() string { return "Commits · " + v.repo.Name + ":" + v.branch }
func (v *commitsView) Init() tea.Cmd { return v.load() }

func (v *commitsView) load() tea.Cmd {
	repoID := v.repo.ID
	branch := v.branch
	return func() tea.Msg {
		items, err := v.client.ListCommits(bg(), repoID, branch, 50)
		if err != nil {
			return errMsg{err}
		}
		return commitsLoadedMsg{repoID: repoID, branch: branch, items: items}
	}
}

func (v *commitsView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case commitsLoadedMsg:
		if msg.repoID != v.repo.ID || msg.branch != v.branch {
			return v, nil
		}
		v.all = msg.items
		v.loading = false
		rows := make([]table.Row, 0, len(v.all))
		for _, c := range v.all {
			sha := c.CommitID
			if len(sha) > 8 {
				sha = sha[:8]
			}
			rows = append(rows, table.Row{
				sha,
				since(c.Author.Date),
				c.Author.Name,
				firstLine(c.Comment),
			})
		}
		v.tbl.SetRows(rows)
		return v, nil

	case diffReadyForPagerMsg:
		return v, runDiffPager(msg.tmpPath, msg.summary)

	case tea.KeyMsg:
		switch {
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.Open):
			if c := v.selected(); c != nil {
				return v, openCommitDiffInPager(v.client, v.repo.ID, *c)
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

func (v *commitsView) selected() *api.Commit {
	i := v.tbl.Cursor()
	if i < 0 || i >= len(v.all) {
		return nil
	}
	return &v.all[i]
}

func (v *commitsView) View(w, h int) string {
	tableW, colSum := tableLayout(w, 4)
	v.tbl.SetColumns(commitColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 2)
	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("commits", len(v.all), v.tbl.Cursor()))
	if v.loading && len(v.all) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left, header, theme.Faint.Render("loading commits…")), w)
	}
	body := lipgloss.JoinVertical(lipgloss.Left, header, v.tbl.View())
	return padView(body, w)
}

func (v *commitsView) ShortHelp() []key.Binding   { return []key.Binding{v.keys.Open, v.keys.Refresh} }
func (v *commitsView) FullHelp() [][]key.Binding  { return [][]key.Binding{{v.keys.Open, v.keys.Refresh}} }
func (v *commitsView) Absorbing() bool            { return false }

func commitCols() []table.Column { return commitColsForWidth(80) }

// commitColsForWidth distributes width inside the given budget.
//	SHA(10) + AGE(12) + AUTHOR(22) + SUBJECT(rest) == budget
func commitColsForWidth(budget int) []table.Column {
	shaW := 10
	ageW := 12
	authorW := 22
	subjectW := budget - shaW - ageW - authorW
	if subjectW < 16 {
		subjectW = 16
	}
	return []table.Column{
		{Title: "SHA", Width: shaW},
		{Title: "AGE", Width: ageW},
		{Title: "AUTHOR", Width: authorW},
		{Title: "SUBJECT", Width: subjectW},
	}
}

func firstLine(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			return s[:i]
		}
	}
	return s
}
