package ui

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// prFilesView lists the files affected by a pull request, with the
// same look as repos / branches / commits — a single-pane table.
// Pressing Enter on a file fetches the source/target versions, runs
// our LCS-based line diff, and opens the result in $PAGER with
// green-bold/red-bold/yellow-bold colouring. Reuses renderUnifiedDiff
// from commit_diff.go so the styling stays identical to the commit
// log diff.
type prFilesView struct {
	client *api.Client
	pr     api.PullRequest

	// Resolved on Init via ListPullRequestIterations. We diff against
	// the latest iteration's source commit vs the merge base (the
	// "common ref") — that's the right answer for "what does this PR
	// propose", matching what Azure DevOps web shows in its Files tab.
	sourceSHA string
	baseSHA   string
	changes   []api.PRChange

	tbl     table.Model
	loading bool

	keys struct {
		Open    key.Binding
		Refresh key.Binding
	}
}

func newPRFilesView(c *api.Client, pr api.PullRequest) *prFilesView {
	v := &prFilesView{client: c, pr: pr, loading: true}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "diff in $PAGER"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.tbl = newStyledTable(prFileCols(), nil, 10)
	return v
}

func (v *prFilesView) Title() string {
	return fmt.Sprintf("PR #%d files · %s", v.pr.PullRequestID, v.pr.Repository.Name)
}

func (v *prFilesView) Init() tea.Cmd { return v.load() }

func (v *prFilesView) load() tea.Cmd {
	cl := v.client
	repoID := v.pr.Repository.ID
	prID := v.pr.PullRequestID
	return func() tea.Msg {
		iters, err := cl.ListPullRequestIterations(bg(), repoID, prID)
		if err != nil {
			return errMsg{fmt.Errorf("iterations: %w", err)}
		}
		if len(iters) == 0 {
			return errMsg{fmt.Errorf("PR has no iterations yet — push some commits first")}
		}
		latest := iters[len(iters)-1]
		changes, err := cl.GetPullRequestIterationChanges(bg(), repoID, prID, latest.ID)
		if err != nil {
			return errMsg{fmt.Errorf("changes: %w", err)}
		}
		// Filter out folders — only files get an interesting diff.
		filtered := changes[:0]
		for _, ch := range changes {
			if ch.Item.IsFolder {
				continue
			}
			filtered = append(filtered, ch)
		}
		sort.SliceStable(filtered, func(i, j int) bool {
			return filtered[i].Item.Path < filtered[j].Item.Path
		})
		return prChangesLoadedMsg{
			prID:      prID,
			sourceSHA: latest.SourceRefCommit.CommitID,
			// Diff against the merge base (CommonRefCommit) so unrelated
			// commits that landed on the target after the PR was opened
			// don't pollute the view.
			baseSHA: latest.CommonRefCommit.CommitID,
			changes: filtered,
		}
	}
}

func (v *prFilesView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case prChangesLoadedMsg:
		if msg.prID != v.pr.PullRequestID {
			return v, nil
		}
		v.sourceSHA = msg.sourceSHA
		v.baseSHA = msg.baseSHA
		v.changes = msg.changes
		v.loading = false
		rows := make([]table.Row, 0, len(v.changes))
		for _, ch := range v.changes {
			rows = append(rows, table.Row{
				ch.Item.Path,
				prettyChangeType(ch.ChangeType),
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
			ch := v.selected()
			if ch == nil {
				return v, nil
			}
			return v, openPRFileDiff(v.client, v.pr.Repository.ID, *ch, v.baseSHA, v.sourceSHA)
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

func (v *prFilesView) selected() *api.PRChange {
	row := v.tbl.SelectedRow()
	if row == nil {
		return nil
	}
	for i := range v.changes {
		if v.changes[i].Item.Path == row[0] {
			return &v.changes[i]
		}
	}
	return nil
}

func (v *prFilesView) View(w, h int) string {
	tableW, colSum := tableLayout(w, 2)
	v.tbl.SetColumns(prFileColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 3)

	crumb := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).
		Render(fmt.Sprintf("PR #%d · %s", v.pr.PullRequestID, v.pr.Title)) +
		lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(
			fmt.Sprintf("   %s → %s", trimRef(v.pr.SourceRefName), trimRef(v.pr.TargetRefName)))

	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("files", len(v.changes), v.tbl.Cursor()))

	if v.loading && len(v.changes) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left,
			crumb, header, theme.Faint.Render("loading PR changes…")), w)
	}
	body := lipgloss.JoinVertical(lipgloss.Left, crumb, header, v.tbl.View())
	return padView(body, w)
}

func (v *prFilesView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.Refresh}
}
func (v *prFilesView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Open, v.keys.Refresh}}
}
func (v *prFilesView) Absorbing() bool { return false }

// prChangesLoadedMsg carries the result of an iteration-changes fetch.
type prChangesLoadedMsg struct {
	prID      int
	sourceSHA string
	baseSHA   string
	changes   []api.PRChange
}

func prFileCols() []table.Column { return prFileColsForWidth(80) }

// prFileColsForWidth splits the given budget across PATH (rest) +
// CHANGE (16). Same shape as other 2-col layouts.
func prFileColsForWidth(budget int) []table.Column {
	changeW := 16
	pathW := budget - changeW
	if pathW < 16 {
		pathW = 16
	}
	return []table.Column{
		{Title: "PATH", Width: pathW},
		{Title: "CHANGE", Width: changeW},
	}
}

// prettyChangeType maps Azure DevOps change-type strings to a short
// human-readable label. The API returns single tokens ("add") or
// comma-joined combos ("edit, rename") — we keep them readable.
func prettyChangeType(t string) string {
	switch strings.TrimSpace(t) {
	case "add":
		return "added"
	case "delete":
		return "deleted"
	case "edit":
		return "modified"
	case "rename":
		return "renamed"
	case "edit, rename", "rename, edit":
		return "renamed+edit"
	}
	return t
}

// openPRFileDiff fetches the source/base file contents and writes a
// coloured unified diff to a tempfile, then hands it off to $PAGER —
// same UX as the commit-history diff. We reuse runDiffPager and
// diffReadyForPagerMsg from commit_diff.go.
func openPRFileDiff(c *api.Client, repoID string, ch api.PRChange, baseSHA, sourceSHA string) tea.Cmd {
	return func() tea.Msg {
		newPath := ch.Item.Path
		oldPath := newPath
		if ch.OriginalPath != "" {
			oldPath = ch.OriginalPath
		}

		var oldText, newText string
		if ch.ChangeType != "add" && baseSHA != "" {
			if t, err := c.GetFileAtCommit(bg(), repoID, baseSHA, oldPath); err == nil {
				oldText = normalizeNewlines(t)
			}
		}
		if !strings.Contains(ch.ChangeType, "delete") && sourceSHA != "" {
			if t, err := c.GetFileAtCommit(bg(), repoID, sourceSHA, newPath); err == nil {
				newText = normalizeNewlines(t)
			}
		}

		body := renderUnifiedDiff(oldPath, newPath, ch.ChangeType, oldText, newText)

		f, err := os.CreateTemp("", "azdo-pr-diff-*.diff")
		if err != nil {
			return errMsg{err}
		}
		_, _ = f.WriteString(body)
		_ = f.Close()

		summary := newPath + " (" + prettyChangeType(ch.ChangeType) + ")"
		return diffReadyForPagerMsg{tmpPath: f.Name(), summary: summary}
	}
}
