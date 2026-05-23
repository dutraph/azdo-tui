package ui

import (
	"strconv"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

type runsView struct {
	client   *api.Client
	pipeline api.Pipeline
	tbl      table.Model
	all      []api.Run
	loading  bool

	keys struct {
		Open    key.Binding
		New     key.Binding
		Cancel  key.Binding
		Retry   key.Binding
		Refresh key.Binding
	}
}

func newRunsView(c *api.Client, p api.Pipeline) *runsView {
	v := &runsView{client: c, pipeline: p, loading: true}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "logs"))
	v.keys.New = key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new run"))
	v.keys.Cancel = key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "cancel"))
	v.keys.Retry = key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "retry"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.tbl = newStyledTable(runCols(), nil, 10)
	return v
}

func (v *runsView) Title() string { return "Runs · " + v.pipeline.Name }

func (v *runsView) Init() tea.Cmd { return v.load() }

func (v *runsView) load() tea.Cmd {
	pid := v.pipeline.ID
	return func() tea.Msg {
		runs, err := v.client.ListRuns(bg(), pid)
		if err != nil {
			return errMsg{err}
		}
		return runsLoadedMsg{pipelineID: pid, items: runs}
	}
}

func (v *runsView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case runsLoadedMsg:
		if msg.pipelineID == v.pipeline.ID {
			v.all = msg.items
			v.loading = false
			v.applyRows()
		}
		return v, nil

	case tickMsg:
		// Auto-refresh while in this view (lightweight).
		return v, v.load()

	case tea.KeyMsg:
		switch {
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.Open):
			if r := v.selected(); r != nil {
				return v, func() tea.Msg {
					return pushViewMsg{v: newLogsView(v.client, *r)}
				}
			}
		case key.Matches(msg, v.keys.New):
			pid := v.pipeline.ID
			return v, func() tea.Msg {
				if _, err := v.client.QueueRun(bg(), pid, ""); err != nil {
					return errMsg{err}
				}
				return toast("Queued new run")
			}
		case key.Matches(msg, v.keys.Cancel):
			if r := v.selected(); r != nil {
				id := r.ID
				return v, func() tea.Msg {
					if err := v.client.CancelBuild(bg(), id); err != nil {
						return errMsg{err}
					}
					return toast("Cancel requested")
				}
			}
		case key.Matches(msg, v.keys.Retry):
			if r := v.selected(); r != nil {
				rr := *r
				return v, func() tea.Msg {
					if _, err := v.client.RetryRun(bg(), &rr); err != nil {
						return errMsg{err}
					}
					return toast("Re-queued run")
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

func (v *runsView) selected() *api.Run {
	row := v.tbl.SelectedRow()
	if row == nil {
		return nil
	}
	id, _ := strconv.Atoi(row[0])
	for i := range v.all {
		if v.all[i].ID == id {
			return &v.all[i]
		}
	}
	return nil
}

func (v *runsView) applyRows() {
	rows := make([]table.Row, 0, len(v.all))
	for _, r := range v.all {
		branch := ""
		if self, ok := r.Resources.Repositories["self"]; ok {
			branch = trimRef(self.RefName)
		}
		rows = append(rows, table.Row{
			strconv.Itoa(r.ID),
			theme.StatusIcon(r.State, r.Result) + " " + theme.StatusText(r.State, r.Result),
			r.Name,
			branch,
			since(r.CreatedDate),
			duration(r.CreatedDate, r.FinishedDate),
		})
	}
	v.tbl.SetRows(rows)
}

func (v *runsView) View(w, h int) string {
	tableW, colSum := tableLayout(w, 6)
	v.tbl.SetColumns(runColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 2)
	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("runs", len(v.all), v.tbl.Cursor()))
	if v.loading && len(v.all) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left, header, theme.Faint.Render("loading runs…")), w)
	}
	body := lipgloss.JoinVertical(lipgloss.Left, header, v.tbl.View())
	return padView(body, w)
}

func (v *runsView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.New, v.keys.Cancel, v.keys.Retry, v.keys.Refresh}
}
func (v *runsView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Open, v.keys.New, v.keys.Cancel, v.keys.Retry, v.keys.Refresh}}
}
func (v *runsView) Absorbing() bool { return false }

func runCols() []table.Column { return runColsForWidth(120) }

// runColsForWidth lays out columns inside the given budget (already net
// of bubbles/table per-cell padding).
//
//	ID(8) + STATUS(20) + BRANCH(18) + AGE(12) + TOOK(12) + NAME(rest) == budget
func runColsForWidth(budget int) []table.Column {
	idW := 8
	statusW := 20
	branchW := 18
	ageW := 12
	tookW := 12
	nameW := budget - idW - statusW - branchW - ageW - tookW
	if nameW < 16 {
		nameW = 16
	}
	return []table.Column{
		{Title: "ID", Width: idW},
		{Title: "STATUS", Width: statusW},
		{Title: "NAME", Width: nameW},
		{Title: "BRANCH", Width: branchW},
		{Title: "AGE", Width: ageW},
		{Title: "TOOK", Width: tookW},
	}
}

func trimRef(s string) string {
	const p = "refs/heads/"
	if len(s) > len(p) && s[:len(p)] == p {
		return s[len(p):]
	}
	return s
}
