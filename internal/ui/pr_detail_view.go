package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

type prDetailView struct {
	client  *api.Client
	pr      api.PullRequest
	threads []api.Thread
	loading bool
	vp      viewport.Model

	keys struct {
		Approve key.Binding
		Reject  key.Binding
		Wait    key.Binding
		Files   key.Binding
		Refresh key.Binding
	}
}

func newPRDetailView(c *api.Client, pr api.PullRequest) *prDetailView {
	v := &prDetailView{client: c, pr: pr, loading: true}
	v.keys.Approve = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "approve"))
	v.keys.Reject = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "reject"))
	v.keys.Wait = key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "wait for author"))
	v.keys.Files = key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "files / diff"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.vp = viewport.New(0, 0)
	return v
}

func (v *prDetailView) Title() string {
	return fmt.Sprintf("PR #%d · %s", v.pr.PullRequestID, v.pr.Repository.Name)
}

func (v *prDetailView) Init() tea.Cmd { return v.load() }

func (v *prDetailView) load() tea.Cmd {
	repoID := v.pr.Repository.ID
	prID := v.pr.PullRequestID
	return func() tea.Msg {
		threads, err := v.client.ListThreads(bg(), repoID, prID)
		if err != nil {
			return errMsg{err}
		}
		return threadsLoadedMsg{repoID: repoID, prID: prID, threads: threads}
	}
}

func (v *prDetailView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case threadsLoadedMsg:
		if msg.prID != v.pr.PullRequestID {
			return v, nil
		}
		v.threads = msg.threads
		v.loading = false
		v.vp.SetContent(v.renderThreads())
		return v, nil

	case tea.KeyMsg:
		switch {
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.Approve):
			return v, v.vote(10, "approved")
		case key.Matches(msg, v.keys.Reject):
			return v, v.vote(-10, "rejected")
		case key.Matches(msg, v.keys.Wait):
			return v, v.vote(-5, "waiting for author")
		case key.Matches(msg, v.keys.Files):
			// Push the PR Files view — table of affected files with
			// Enter → coloured diff in $PAGER. Esc pops back here.
			pr := v.pr
			cl := v.client
			return v, func() tea.Msg {
				return pushViewMsg{v: newPRFilesView(cl, pr)}
			}
		}
	}
	var c tea.Cmd
	v.vp, c = v.vp.Update(msg)
	return v, c
}

func (v *prDetailView) vote(val int, label string) tea.Cmd {
	pr := v.pr
	cl := v.client
	return func() tea.Msg {
		uid, _, err := cl.Me(bg())
		if err != nil {
			return errMsg{err}
		}
		if err := cl.Vote(bg(), pr.Repository.ID, pr.PullRequestID, uid, val); err != nil {
			return errMsg{err}
		}
		return toast(label)
	}
}

func (v *prDetailView) renderHeader(w int) string {
	pr := v.pr
	title := lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true).Render(pr.Title)

	meta := fmt.Sprintf("#%d · %s → %s · by %s · %s",
		pr.PullRequestID,
		trimRef(pr.SourceRefName), trimRef(pr.TargetRefName),
		pr.CreatedBy.DisplayName, since(pr.CreationDate))
	metaS := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(meta)

	status := theme.PRStatus(pr.Status)
	if pr.IsDraft {
		status = lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("draft · ") + status
	}

	revs := []string{}
	for _, r := range pr.Reviewers {
		revs = append(revs, fmt.Sprintf("%s [%s]", r.DisplayName, theme.VoteText(r.Vote)))
	}
	revLine := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("reviewers: ") +
		strings.Join(revs, ", ")
	if len(revs) == 0 {
		revLine = lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("no reviewers")
	}

	return lipgloss.JoinVertical(lipgloss.Left, title, metaS, status, revLine)
}

func (v *prDetailView) renderThreads() string {
	if len(v.threads) == 0 {
		return theme.Faint.Render("no discussion threads")
	}
	var out []string
	for _, th := range v.threads {
		if len(th.Comments) == 0 {
			continue
		}
		status := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("[" + th.Status + "]")
		out = append(out, lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).
			Render(fmt.Sprintf("Thread %d %s", th.ID, status)))
		for _, c := range th.Comments {
			author := lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render(c.Author.DisplayName)
			when := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(since(c.PublishedDate))
			out = append(out, fmt.Sprintf("  %s %s", author, when))
			for _, line := range strings.Split(c.Content, "\n") {
				out = append(out, "    "+line)
			}
		}
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

func (v *prDetailView) View(w, h int) string {
	header := v.renderHeader(w - 4)
	v.vp.Width = w - 4
	v.vp.Height = h - lipgloss.Height(header) - 4
	if v.vp.Height < 3 {
		v.vp.Height = 3
	}
	if v.loading && len(v.threads) == 0 {
		body := lipgloss.JoinVertical(lipgloss.Left, header, "", theme.Faint.Render("loading discussion…"))
		return theme.ViewBoxFocused.Width(w - 2).Render(body)
	}
	body := lipgloss.JoinVertical(lipgloss.Left, header, "", v.vp.View())
	return theme.ViewBoxFocused.Width(w - 2).Render(body)
}

func (v *prDetailView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Files, v.keys.Approve, v.keys.Wait, v.keys.Reject, v.keys.Refresh}
}
func (v *prDetailView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Files, v.keys.Approve, v.keys.Wait, v.keys.Reject, v.keys.Refresh}}
}
func (v *prDetailView) Absorbing() bool { return false }
