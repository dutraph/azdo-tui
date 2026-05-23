package ui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// prStatusTabs is the ordered list of statuses we cycle through with
// Tab. Azure DevOps only has these four — there's no separate
// "rejected" PR status; rejections are a vote on an Active PR.
var prStatusTabs = []string{"active", "completed", "abandoned", "all"}

// pullRequestsView lists PRs for a single repo OR across all repos
// in the project when repoID is empty.
type pullRequestsView struct {
	client *api.Client
	repoID string // optional — empty means "all repos"

	status string // one of prStatusTabs

	all []api.PullRequest
	tbl table.Model

	loading bool

	filtering bool
	filter    textinput.Model

	keys struct {
		Open    key.Binding
		Approve key.Binding
		Reject  key.Binding
		Wait    key.Binding
		Refresh key.Binding
		Filter  key.Binding
		NextTab key.Binding
		PrevTab key.Binding
	}
}

func newPullRequestsView(c *api.Client, repoID string) *pullRequestsView {
	v := &pullRequestsView{
		client:  c,
		repoID:  repoID,
		status:  "active",
		loading: true,
		filter:  newFilterInput(),
	}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "details"))
	v.keys.Approve = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "approve"))
	v.keys.Reject = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "reject"))
	v.keys.Wait = key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "wait for author"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.keys.Filter = key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))
	v.keys.NextTab = key.NewBinding(key.WithKeys("tab"), key.WithHelp("⇥", "next status"))
	v.keys.PrevTab = key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("⇧⇥", "prev status"))
	v.tbl = newStyledTable(prCols(), nil, 10)
	return v
}

func (v *pullRequestsView) Title() string {
	if v.repoID == "" {
		return "Pull Requests"
	}
	return "Pull Requests · repo"
}

func (v *pullRequestsView) Init() tea.Cmd { return v.load() }

func (v *pullRequestsView) load() tea.Cmd {
	repoID := v.repoID
	status := v.status
	return func() tea.Msg {
		if repoID != "" {
			prs, err := v.client.ListPullRequests(bg(), repoID, status)
			if err != nil {
				return errMsg{err}
			}
			return pullRequestsLoadedMsg{repoID: repoID, items: prs}
		}
		// Aggregate across repos.
		repos, err := v.client.ListRepositories(bg())
		if err != nil {
			return errMsg{err}
		}
		var all []api.PullRequest
		for _, r := range repos {
			items, err := v.client.ListPullRequests(bg(), r.ID, status)
			if err != nil {
				continue
			}
			all = append(all, items...)
		}
		return pullRequestsLoadedMsg{repoID: "", items: all}
	}
}

// cycleStatus rotates v.status through prStatusTabs and triggers a
// reload. direction is +1 (Tab) or -1 (Shift+Tab).
func (v *pullRequestsView) cycleStatus(direction int) tea.Cmd {
	cur := 0
	for i, s := range prStatusTabs {
		if s == v.status {
			cur = i
			break
		}
	}
	cur = (cur + direction + len(prStatusTabs)) % len(prStatusTabs)
	v.status = prStatusTabs[cur]
	v.loading = true
	v.all = nil
	return v.load()
}

func (v *pullRequestsView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case pullRequestsLoadedMsg:
		if msg.repoID != v.repoID {
			return v, nil
		}
		v.all = msg.items
		v.loading = false
		// Suggest PR titles + author names + repo names for autocomplete.
		seen := make(map[string]struct{}, len(v.all)*3)
		names := make([]string, 0, len(v.all)*3)
		add := func(s string) {
			if s == "" {
				return
			}
			if _, ok := seen[s]; ok {
				return
			}
			seen[s] = struct{}{}
			names = append(names, s)
		}
		for _, pr := range v.all {
			add(pr.Title)
			add(pr.CreatedBy.DisplayName)
			add(pr.Repository.Name)
		}
		v.filter.SetSuggestions(names)
		v.applyFilter()
		return v, nil

	case tea.KeyMsg:
		if v.filtering {
			switch msg.String() {
			case "esc":
				v.filtering = false
				v.filter.Blur()
				v.filter.SetValue("")
				v.applyFilter()
				return v, nil
			case "enter":
				v.filtering = false
				v.filter.Blur()
				v.applyFilter()
				return v, nil
			}
			var c tea.Cmd
			v.filter, c = v.filter.Update(msg)
			v.applyFilter()
			return v, c
		}

		switch {
		case key.Matches(msg, v.keys.NextTab):
			return v, v.cycleStatus(+1)
		case key.Matches(msg, v.keys.PrevTab):
			return v, v.cycleStatus(-1)
		case key.Matches(msg, v.keys.Filter):
			v.filtering = true
			v.filter.Focus()
			return v, textinput.Blink
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.Open):
			if pr := v.selected(); pr != nil {
				prCopy := *pr
				return v, func() tea.Msg {
					return pushViewMsg{v: newPRDetailView(v.client, prCopy)}
				}
			}
		case key.Matches(msg, v.keys.Approve):
			return v, v.vote(10, "approved")
		case key.Matches(msg, v.keys.Reject):
			return v, v.vote(-10, "rejected")
		case key.Matches(msg, v.keys.Wait):
			return v, v.vote(-5, "waiting for author")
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

func (v *pullRequestsView) vote(value int, label string) tea.Cmd {
	pr := v.selected()
	if pr == nil {
		return nil
	}
	prCopy := *pr
	cl := v.client
	return func() tea.Msg {
		uid, _, err := cl.Me(bg())
		if err != nil {
			return errMsg{err}
		}
		if err := cl.Vote(bg(), prCopy.Repository.ID, prCopy.PullRequestID, uid, value); err != nil {
			return errMsg{err}
		}
		return toast(label)
	}
}

func (v *pullRequestsView) selected() *api.PullRequest {
	row := v.tbl.SelectedRow()
	if row == nil {
		return nil
	}
	id, _ := strconv.Atoi(row[0])
	for i := range v.all {
		if v.all[i].PullRequestID == id {
			return &v.all[i]
		}
	}
	return nil
}

func (v *pullRequestsView) applyFilter() {
	q := v.filter.Value()
	rows := make([]table.Row, 0, len(v.all))
	for _, pr := range v.all {
		hay := pr.Title + " " + pr.CreatedBy.DisplayName + " " + pr.Repository.Name + " " + trimRef(pr.SourceRefName)
		if !matchesFilter(hay, q) {
			continue
		}
		title := pr.Title
		if pr.IsDraft {
			title = lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("draft · ") + title
		}
		rows = append(rows, table.Row{
			strconv.Itoa(pr.PullRequestID),
			theme.PRStatus(pr.Status),
			pr.Repository.Name,
			trimRef(pr.SourceRefName) + " → " + trimRef(pr.TargetRefName),
			pr.CreatedBy.DisplayName,
			since(pr.CreationDate),
			title,
		})
	}
	v.tbl.SetRows(rows)
}

func (v *pullRequestsView) View(w, h int) string {
	tableW, colSum := tableLayout(w, 7)
	v.tbl.SetColumns(prColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 4)

	tabs := v.renderTabs(tableW)
	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("pull requests", len(v.all), v.tbl.Cursor()))

	var filterLine string
	if v.filtering || v.filter.Value() != "" {
		filterLine = theme.CommandBar.Width(tableW).Render(v.filter.View())
	}

	if v.loading && len(v.all) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left, tabs, header, theme.Faint.Render("loading PRs…")), w)
	}
	body := lipgloss.JoinVertical(lipgloss.Left, tabs, header, filterLine, v.tbl.View())
	return padView(body, w)
}

// renderTabs draws the status filter tabs at the top of the PR list.
// The active tab is highlighted with the primary color background.
func (v *pullRequestsView) renderTabs(width int) string {
	chips := make([]string, 0, len(prStatusTabs))
	for _, s := range prStatusTabs {
		style := lipgloss.NewStyle().Padding(0, 2)
		if s == v.status {
			style = style.
				Background(theme.ColorPrimary).
				Foreground(theme.ColorBg).
				Bold(true)
		} else {
			style = style.
				Background(theme.ColorBgAlt).
				Foreground(theme.ColorMuted)
		}
		chips = append(chips, style.Render(strings.ToUpper(s)))
	}
	hint := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("  ⇥/⇧⇥ cycle")
	row := strings.Join(chips, " ") + hint
	return row
}

func (v *pullRequestsView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.NextTab, v.keys.Approve, v.keys.Wait, v.keys.Reject, v.keys.Filter, v.keys.Refresh}
}
func (v *pullRequestsView) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{v.keys.Open, v.keys.NextTab, v.keys.PrevTab, v.keys.Filter, v.keys.Refresh},
		{v.keys.Approve, v.keys.Wait, v.keys.Reject},
	}
}
func (v *pullRequestsView) Absorbing() bool { return v.filtering }

func prCols() []table.Column { return prColsForWidth(120) }

// prColsForWidth distributes width inside the given budget.
//	ID(6) + STATUS(10) + REPO(22) + BRANCHES(28) + AUTHOR(18) + AGE(12) + TITLE(rest) == budget
func prColsForWidth(budget int) []table.Column {
	idW := 6
	stW := 10
	rW := 22
	bW := 28
	aW := 18
	gW := 12
	titleW := budget - idW - stW - rW - bW - aW - gW
	if titleW < 16 {
		titleW = 16
	}
	return []table.Column{
		{Title: "ID", Width: idW},
		{Title: "STATUS", Width: stW},
		{Title: "REPO", Width: rW},
		{Title: "BRANCHES", Width: bW},
		{Title: "AUTHOR", Width: aW},
		{Title: "AGE", Width: gW},
		{Title: "TITLE", Width: titleW},
	}
}
