package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// cloneStep is the stage of the inline clone wizard.
type cloneStep int

const (
	cloneStepProto cloneStep = iota
	cloneStepPath
)

type reposView struct {
	client  *api.Client
	all     []api.Repository
	tbl     table.Model
	loading bool

	filtering bool
	filter    textinput.Model

	// inline "new repo" prompt
	creating  bool
	createIn  textinput.Model
	createErr string

	// inline clone wizard. Two steps after the user presses `c`:
	//   stepProto: pick ssh/https (ssh is the default)
	//   stepPath:  pick a destination path (default: ./<repo-name>)
	cloning     bool
	cloneStep   cloneStep
	cloneTarget api.Repository
	cloneProto  string
	clonePath   textinput.Model
	cloneErr    string

	keys struct {
		Open    key.Binding
		New     key.Binding
		PRs     key.Binding
		Clone   key.Binding
		Refresh key.Binding
		Filter  key.Binding
	}
}

func newReposView(c *api.Client) *reposView {
	ci := textinput.New()
	ci.Prompt = "name: "
	ci.Placeholder = "my-new-repo"
	ci.CharLimit = 64
	ci.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	ci.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorText)

	cp := textinput.New()
	cp.Prompt = "path: "
	cp.CharLimit = 512
	cp.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	cp.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorText)

	v := &reposView{client: c, loading: true, filter: newFilterInput(), createIn: ci, clonePath: cp}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "branches"))
	v.keys.New = key.NewBinding(key.WithKeys("N"), key.WithHelp("N", "new repo"))
	v.keys.PRs = key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "pull requests"))
	v.keys.Clone = key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "git clone"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.keys.Filter = key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))
	v.tbl = newStyledTable(repoColsForWidth(60), nil, 10)
	return v
}

func (v *reposView) Title() string { return "Repos" }

func (v *reposView) Init() tea.Cmd { return v.load() }

func (v *reposView) load() tea.Cmd {
	return func() tea.Msg {
		items, err := v.client.ListRepositories(bg())
		if err != nil {
			return errMsg{err}
		}
		return reposLoadedMsg{items}
	}
}

func (v *reposView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case reposLoadedMsg:
		v.all = msg.items
		v.loading = false
		names := make([]string, 0, len(v.all))
		for _, r := range v.all {
			names = append(names, r.Name)
		}
		v.filter.SetSuggestions(names)
		v.applyFilter()
		return v, nil

	case repoCreatedMsg:
		// Refresh to pick up the new repo and clear the prompt.
		v.creating = false
		v.createIn.Blur()
		v.createIn.SetValue("")
		v.createErr = ""
		v.loading = true
		return v, tea.Batch(
			func() tea.Msg { return toast("Created repo " + msg.repo.Name) },
			v.load(),
		)

	case tea.KeyMsg:
		if v.cloning {
			return v.updateCloning(msg)
		}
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
					v.createErr = "name is required"
					return v, nil
				}
				v.createErr = ""
				cl := v.client
				return v, func() tea.Msg {
					repo, err := cl.CreateRepository(bg(), name)
					if err != nil {
						return errMsg{err}
					}
					return repoCreatedMsg{repo: *repo}
				}
			}
			var c tea.Cmd
			v.createIn, c = v.createIn.Update(msg)
			return v, c
		}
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
		case key.Matches(msg, v.keys.Filter):
			v.filtering = true
			v.filter.Focus()
			return v, textinput.Blink
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.New):
			v.creating = true
			v.createIn.Focus()
			return v, textinput.Blink
		case key.Matches(msg, v.keys.Open):
			if r := v.selected(); r != nil {
				rr := *r
				return v, func() tea.Msg {
					return pushViewMsg{v: newBranchesView(v.client, rr)}
				}
			}
		case key.Matches(msg, v.keys.PRs):
			if r := v.selected(); r != nil {
				id := r.ID
				return v, func() tea.Msg {
					return pushViewMsg{v: newPullRequestsView(v.client, id)}
				}
			}
		case key.Matches(msg, v.keys.Clone):
			if r := v.selected(); r != nil {
				v.cloning = true
				v.cloneStep = cloneStepProto
				v.cloneTarget = *r
				v.cloneErr = ""
				return v, nil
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

// updateCloning is the small state-machine that drives the two-step
// clone wizard: pick protocol, then pick destination path, then exec.
func (v *reposView) updateCloning(msg tea.KeyMsg) (view, tea.Cmd) {
	switch v.cloneStep {
	case cloneStepProto:
		switch msg.String() {
		case "esc":
			v.cloning = false
			return v, nil
		case "s", "enter":
			v.cloneProto = "ssh"
			v.cloneStep = cloneStepPath
			v.clonePath.SetValue("./" + v.cloneTarget.Name)
			v.clonePath.CursorEnd()
			v.clonePath.Focus()
			return v, textinput.Blink
		case "h":
			v.cloneProto = "https"
			v.cloneStep = cloneStepPath
			v.clonePath.SetValue("./" + v.cloneTarget.Name)
			v.clonePath.CursorEnd()
			v.clonePath.Focus()
			return v, textinput.Blink
		}
		return v, nil

	case cloneStepPath:
		switch msg.String() {
		case "esc":
			v.cloning = false
			v.clonePath.Blur()
			v.clonePath.SetValue("")
			v.cloneErr = ""
			return v, nil
		case "enter":
			dst := strings.TrimSpace(v.clonePath.Value())
			if dst == "" {
				v.cloneErr = "path is required"
				return v, nil
			}
			expanded, err := expandPath(dst)
			if err != nil {
				v.cloneErr = err.Error()
				return v, nil
			}
			v.cloning = false
			v.clonePath.Blur()
			v.cloneErr = ""
			return v, v.cloneCmd(v.cloneTarget, v.cloneProto, expanded)
		}
		var c tea.Cmd
		v.clonePath, c = v.clonePath.Update(msg)
		return v, c
	}
	return v, nil
}

// cloneCmd suspends the TUI and runs `git clone <url> <dst>` in the
// foreground. The user sees git's normal progress output, can answer
// credential prompts, and is returned to the TUI with a toast when
// it's done.
func (v *reposView) cloneCmd(r api.Repository, protocol, dst string) tea.Cmd {
	url := cloneURL(r, protocol)
	if url == "" {
		return func() tea.Msg { return errMsg{fmt.Errorf("no %s clone URL for %s", protocol, r.Name)} }
	}

	cmd := exec.Command("git", "clone", url, dst)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	name := r.Name
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			return errMsg{fmt.Errorf("git clone %s → %s: %w", url, dst, err)}
		}
		return toast("Cloned " + name + " → " + dst)
	})
}

// expandPath resolves "~" / "~/foo" against the user's home directory.
// Other forms are returned as-is so git can normalize them.
func expandPath(p string) (string, error) {
	if p == "" {
		return "", fmt.Errorf("empty path")
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve ~: %w", err)
		}
		if p == "~" {
			return home, nil
		}
		return home + p[1:], nil
	}
	return p, nil
}

// cloneURL picks the right URL from the repo based on the protocol
// the user chose, falling back gracefully.
func cloneURL(r api.Repository, protocol string) string {
	switch protocol {
	case "ssh":
		if r.SSHURL != "" {
			return r.SSHURL
		}
		// SSH not provisioned for this org/repo → fall back.
		return r.RemoteURL
	default:
		if r.RemoteURL != "" {
			return r.RemoteURL
		}
		return r.WebURL
	}
}

func (v *reposView) selected() *api.Repository {
	row := v.tbl.SelectedRow()
	if row == nil {
		return nil
	}
	for i := range v.all {
		if v.all[i].Name == row[0] {
			return &v.all[i]
		}
	}
	return nil
}

func (v *reposView) applyFilter() {
	q := v.filter.Value()
	rows := make([]table.Row, 0, len(v.all))
	for _, r := range v.all {
		if !matchesFilter(r.Name+" "+r.DefaultBranch, q) {
			continue
		}
		rows = append(rows, table.Row{
			r.Name,
			trimRef(r.DefaultBranch),
			humanBytes(r.Size),
		})
	}
	v.tbl.SetRows(rows)
}

func (v *reposView) View(w, h int) string {
	tableW, colSum := tableLayout(w, 3)
	v.tbl.SetColumns(repoColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 2)

	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("repos", len(v.all), v.tbl.Cursor()))

	var filterLine string
	if v.filtering || v.filter.Value() != "" {
		filterLine = theme.CommandBar.Width(tableW).Render(v.filter.View())
	}

	if v.loading && len(v.all) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left, header, theme.Faint.Render("loading repos…")), w)
	}
	body := lipgloss.JoinVertical(lipgloss.Left, header, filterLine, v.tbl.View())

	// Inline clone wizard.
	if v.cloning {
		title := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).
			Render("Clone " + v.cloneTarget.Name)
		var content string
		switch v.cloneStep {
		case cloneStepProto:
			sshURL := v.cloneTarget.SSHURL
			httpsURL := v.cloneTarget.RemoteURL
			if sshURL == "" {
				sshURL = "(not available)"
			}
			if httpsURL == "" {
				httpsURL = "(not available)"
			}
			sshLine := lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("[s]") +
				" ssh    " + lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(sshURL) +
				"  " + lipgloss.NewStyle().Foreground(theme.ColorPrimary).Render("(default · ⏎)")
			httpsLine := lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("[h]") +
				" https  " + lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(httpsURL)
			hint := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("esc cancela")
			content = lipgloss.JoinVertical(lipgloss.Left, title, sshLine, httpsLine, hint)

		case cloneStepPath:
			step := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(
				"step 2/2 · protocol = " + v.cloneProto)
			input := v.clonePath.View()
			var errLine string
			if v.cloneErr != "" {
				errLine = lipgloss.NewStyle().Foreground(theme.ColorError).Render("✗ " + v.cloneErr)
			}
			hint := lipgloss.NewStyle().Foreground(theme.ColorMuted).
				Render("⏎ clona · esc cancela · ~/ expande pro home")
			content = lipgloss.JoinVertical(lipgloss.Left, title, step, input, errLine, hint)
		}

		box := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(theme.ColorPrimary).
			Padding(0, 1).
			Width(tableW).
			Render(content)
		body = lipgloss.JoinVertical(lipgloss.Left, body, "", box)
	}

	// Inline "new repo" overlay anchored to the bottom of the body.
	if v.creating {
		title := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).Render("Create new repository")
		hint := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("⏎ create · esc cancel")
		var errLine string
		if v.createErr != "" {
			errLine = lipgloss.NewStyle().Foreground(theme.ColorError).Render("✗ " + v.createErr)
		}
		box := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(theme.ColorPrimary).
			Padding(0, 1).
			Width(tableW).
			Render(lipgloss.JoinVertical(lipgloss.Left,
				title,
				v.createIn.View(),
				errLine,
				hint,
			))
		body = lipgloss.JoinVertical(lipgloss.Left, body, "", box)
	}

	return padView(body, w)
}

func (v *reposView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.New, v.keys.PRs, v.keys.Clone, v.keys.Filter, v.keys.Refresh}
}
func (v *reposView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Open, v.keys.New, v.keys.PRs, v.keys.Clone, v.keys.Filter, v.keys.Refresh}}
}
func (v *reposView) Absorbing() bool { return v.filtering || v.creating || v.cloning }

// repoColsForWidth lays out repo table columns inside the given column
// budget (which is already net of bubbles/table's per-cell padding).
//
//	DEFAULT(22) + SIZE(14) + NAME(rest) == budget
func repoColsForWidth(budget int) []table.Column {
	branchW := 22
	sizeW := 14
	nameW := budget - branchW - sizeW
	if nameW < 16 {
		nameW = 16
	}
	return []table.Column{
		{Title: "NAME", Width: nameW},
		{Title: "DEFAULT", Width: branchW},
		{Title: "SIZE", Width: sizeW},
	}
}

func humanBytes(b int64) string {
	const k = 1024
	if b < k {
		return fmt.Sprintf("%d B", b)
	}
	v := float64(b) / k
	units := []string{"KB", "MB", "GB", "TB"}
	for _, u := range units {
		if v < k {
			return fmt.Sprintf("%.1f %s", v, u)
		}
		v /= k
	}
	return fmt.Sprintf("%.1f PB", v)
}
