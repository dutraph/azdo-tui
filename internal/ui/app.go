// Package ui hosts the Bubble Tea application. The root Model coordinates
// a stack of views (push/pop), the command bar, the help overlay, and the
// status/header rendering. Views are self-contained models with their own
// state and key handling.
package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/config"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// Model is the root tea.Model for the application.
type Model struct {
	cfg    *config.Config
	client *api.Client
	keys   keymap

	width, height int

	// stack of views; the last one is the active one.
	stack []view

	// currentProject is the name of the project actively selected. Empty
	// until the user picks one in the Projects view. The header reflects
	// this and the global 1-4 hotkeys require it to be set.
	currentProject string

	// command bar (":")
	cmd       textinput.Model
	cmdActive bool

	// help overlay
	showHelp bool

	// transient toast
	toast       string
	toastUntil  time.Time

	// global error (one-liner above status bar). It auto-fades after a
	// few seconds via the tick handler.
	lastErr      string
	lastErrUntil time.Time
}

// New constructs the root model.
func New(cfg *config.Config, client *api.Client) Model {
	ti := textinput.New()
	ti.Prompt = ":"
	ti.Placeholder = "projects, pipelines, repos, prs, approvals, help, quit"
	ti.CharLimit = 64
	ti.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true)
	ti.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorText)

	// Inline autocomplete: bubbles/textinput shows the rest of the
	// matching suggestion as ghost text and accepts it on right-arrow
	// or tab.
	ti.ShowSuggestions = true
	ti.SetSuggestions([]string{
		"projects", "menu",
		"pipelines", "repos", "prs", "approvals",
		"pat", "org", "orgs",
		"back", "help", "quit",
	})

	m := Model{
		cfg:    cfg,
		client: client,
		keys:   defaultKeys(),
		cmd:    ti,
	}
	// Entry point is always the Projects screen. The default project from
	// config (if any) is highlighted but not auto-selected — the user
	// always sees the org's full project list first.
	m.stack = []view{newProjectsView(m.client, cfg.Project)}
	return m
}

// Init is called once when the program starts.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tickEvery(5 * time.Second)}
	if v := m.active(); v != nil {
		cmds = append(cmds, v.Init())
	}
	return tea.Batch(cmds...)
}

// active returns the top view from the stack, or nil.
func (m Model) active() view {
	if len(m.stack) == 0 {
		return nil
	}
	return m.stack[len(m.stack)-1]
}

// Update is the main message dispatcher.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		// Command bar absorbs keys when active.
		if m.cmdActive {
			switch msg.String() {
			case "esc":
				m.cmdActive = false
				m.cmd.Blur()
				m.cmd.SetValue("")
				return m, nil
			case "enter":
				cmd := strings.TrimSpace(m.cmd.Value())
				m.cmdActive = false
				m.cmd.Blur()
				m.cmd.SetValue("")
				return m.runCommand(cmd)
			}
			var c tea.Cmd
			m.cmd, c = m.cmd.Update(msg)
			return m, c
		}

		// Help overlay absorbs ?/esc.
		if m.showHelp {
			switch msg.String() {
			case "?", "esc", "q":
				m.showHelp = false
				return m, nil
			}
			return m, nil
		}

		// Global keys — only fire when the active view is not absorbing
		// input (e.g. a filter is open).
		absorbing := false
		if v := m.active(); v != nil {
			absorbing = v.Absorbing()
		}
		if !absorbing {
			switch {
			case key.Matches(msg, m.keys.Quit):
				return m, tea.Quit
			case key.Matches(msg, m.keys.Help):
				m.showHelp = true
				return m, nil
			case key.Matches(msg, m.keys.Command):
				m.cmdActive = true
				m.cmd.Focus()
				return m, textinput.Blink
			case key.Matches(msg, m.keys.Projects):
				return m, popToProjects()
			case key.Matches(msg, m.keys.Pipelines):
				if !m.requireProject() {
					return m, nil
				}
				return m, switchSection(newPipelinesView(m.client))
			case key.Matches(msg, m.keys.Repos):
				if !m.requireProject() {
					return m, nil
				}
				return m, switchSection(newReposView(m.client))
			case key.Matches(msg, m.keys.PRs):
				if !m.requireProject() {
					return m, nil
				}
				return m, switchSection(newPullRequestsView(m.client, ""))
			case key.Matches(msg, m.keys.Approvals):
				if !m.requireProject() {
					return m, nil
				}
				return m, switchSection(newApprovalsView(m.client))
			case key.Matches(msg, m.keys.Back):
				if len(m.stack) > 1 {
					m.stack = m.stack[:len(m.stack)-1]
					// ClearScreen forces a full alt-screen repaint —
					// belt-and-suspenders against bubbletea's diff
					// renderer skipping rows that have residue from
					// the view we just popped (e.g. PR table header
					// still visible after going back to the menu).
					return m, tea.ClearScreen
				}
			}
		}

	case tickMsg:
		// Re-arm the global ticker for status bar clock, toast cleanup,
		// and fading the lastErr line.
		if !m.toastUntil.IsZero() && time.Now().After(m.toastUntil) {
			m.toast = ""
			m.toastUntil = time.Time{}
		}
		if !m.lastErrUntil.IsZero() && time.Now().After(m.lastErrUntil) {
			m.lastErr = ""
			m.lastErrUntil = time.Time{}
		}
		// Let the active view also receive ticks (e.g. log streaming).
		v := m.active()
		if v != nil {
			next, c := v.Update(msg)
			m.stack[len(m.stack)-1] = next
			return m, tea.Batch(c, tickEvery(5*time.Second))
		}
		return m, tickEvery(5 * time.Second)

	case errMsg:
		m.setErr(msg.err.Error())
		return m, nil

	case toastMsg:
		m.toast = msg.text
		m.toastUntil = msg.until
		return m, clearToastAfter(time.Until(msg.until))

	case clearToastMsg:
		if time.Now().After(m.toastUntil) {
			m.toast = ""
		}
		return m, nil

	case projectSelectedMsg:
		m.currentProject = msg.name
		m.client.SetProject(msg.name)
		// Push the project menu on top of the existing Projects view so
		// Esc pops back to the list (with its filter / scroll position
		// preserved).
		menu := newProjectMenuView(m.client, msg.name)
		m.stack = append(m.stack, menu)
		return m, tea.Batch(tea.ClearScreen, menu.Init())

	case popToProjectsMsg:
		// Truncate down to the bottom projects view if it's there; otherwise
		// replace the stack entirely with a fresh one.
		if len(m.stack) > 0 {
			if _, ok := m.stack[0].(*projectsView); ok {
				m.stack = append([]view{}, m.stack[0])
				return m, tea.ClearScreen
			}
		}
		m.stack = []view{newProjectsView(m.client, m.currentProject)}
		return m, tea.Batch(tea.ClearScreen, m.stack[0].Init())

	case sectionSwitchMsg:
		// Keep the navigation chain up to the project menu (or, failing
		// that, the projects list) and replace whatever's above it with
		// the section the user just asked for. This is what makes Esc
		// from inside a section land back on the menu.
		keep := 1
		for i, sv := range m.stack {
			if _, ok := sv.(*projectMenuView); ok {
				keep = i + 1
				break
			}
		}
		if keep > len(m.stack) {
			keep = len(m.stack)
		}
		m.stack = append(append([]view{}, m.stack[:keep]...), msg.v)
		return m, tea.Batch(tea.ClearScreen, msg.v.Init())

	case pushViewMsg:
		m.stack = append(m.stack, msg.v)
		return m, msg.v.Init()

	case switchViewMsg:
		m.stack = []view{msg.v}
		return m, msg.v.Init()

	case popViewMsg:
		if len(m.stack) > 1 {
			m.stack = m.stack[:len(m.stack)-1]
			return m, tea.ClearScreen
		}
		return m, nil

	case orgSwitchedMsg:
		// User picked a different org in the picker. Update config +
		// the in-memory client (re-build it so the new PAT +
		// organization + project come into effect for every
		// subsequent API call) and reset the navigation stack to
		// a fresh Projects view — the previous projects belong to
		// the old org and would 404 anyway.
		if !m.cfg.SetActive(msg.name) {
			m.setErr("org not configured: " + msg.name)
			return m, nil
		}
		if err := config.Save(m.cfg); err != nil {
			m.setErr("save config: " + err.Error())
			return m, nil
		}
		m.client = api.NewClient(m.cfg.Organization, m.cfg.Project, m.cfg.PAT)
		m.currentProject = ""
		m.stack = []view{newProjectsView(m.client, m.cfg.Project)}
		return m, tea.Batch(
			tea.ClearScreen,
			m.stack[0].Init(),
			func() tea.Msg { return toast("Switched to " + msg.name) },
		)
	}

	// Delegate to the active view.
	if v := m.active(); v != nil {
		next, c := v.Update(msg)
		m.stack[len(m.stack)-1] = next
		return m, c
	}
	return m, nil
}

func (m Model) runCommand(s string) (tea.Model, tea.Cmd) {
	parts := strings.Fields(strings.ToLower(s))
	if len(parts) == 0 {
		return m, nil
	}
	switch parts[0] {
	case "q", "quit", "exit":
		return m, tea.Quit
	case "help", "?":
		m.showHelp = true
		return m, nil
	case "projects", "project", "proj":
		return m, popToProjects()
	case "menu":
		if m.currentProject == "" {
			m.lastErr = "no project selected — press 0 to choose one"
			return m, nil
		}
		return m, switchSection(newProjectMenuView(m.client, m.currentProject))
	case "pipelines", "pipe", "pipe.", "pipelines.":
		if !m.requireProject() {
			return m, nil
		}
		return m, switchSection(newPipelinesView(m.client))
	case "repos", "repo":
		if !m.requireProject() {
			return m, nil
		}
		return m, switchSection(newReposView(m.client))
	case "prs", "pullrequests", "pr":
		if !m.requireProject() {
			return m, nil
		}
		return m, switchSection(newPullRequestsView(m.client, ""))
	case "approvals", "approval":
		if !m.requireProject() {
			return m, nil
		}
		return m, switchSection(newApprovalsView(m.client))
	case "back":
		return m, func() tea.Msg { return popViewMsg{} }
	case "pat":
		// Push the in-TUI PAT wizard. No browser opens — the user
		// pastes a token they already generated, the wizard writes
		// it to config and hot-swaps the client's auth header so
		// the next API call uses it. The wizard itself shows the
		// URL where they'd create one if they don't have one yet.
		return m, func() tea.Msg {
			return pushViewMsg{v: newPATView(m.cfg, m.client)}
		}
	case "org", "orgs", "ctx":
		// In-TUI org picker. Lists everything in $XDG_CONFIG_HOME/
		// azdo/config.yaml under `orgs:` and lets the user pick a
		// new active one with ⏎. The actual swap is handled by the
		// orgSwitchedMsg case below.
		return m, func() tea.Msg {
			return pushViewMsg{v: newOrgView(m.cfg)}
		}
	}
	m.setErr("unknown command: " + s)
	return m, nil
}

// requireProject returns true when a project is selected. When it is
// not, it sets a hint on the error line.
func (m *Model) requireProject() bool {
	if m.currentProject == "" {
		m.setErr("no project selected — press 0 (or :projects) first")
		return false
	}
	return true
}

// setErr publishes a transient one-liner that fades after a few seconds.
func (m *Model) setErr(s string) {
	m.lastErr = s
	m.lastErrUntil = time.Now().Add(6 * time.Second)
}

func pushOrSwitch(v view) tea.Cmd {
	return func() tea.Msg { return switchViewMsg{v: v} }
}

// switchSection navigates to a "section" view of the project (Pipelines,
// Repos, PRs, Approvals). The app keeps Projects + ProjectMenu at the
// base of the stack so Esc still walks back through them.
func switchSection(v view) tea.Cmd {
	return func() tea.Msg { return sectionSwitchMsg{v: v} }
}

// popToProjects truncates the navigation stack down to the bottom
// Projects view. Used by the `0` hotkey and `:projects` command.
func popToProjects() tea.Cmd {
	return func() tea.Msg { return popToProjectsMsg{} }
}

type popToProjectsMsg struct{}

// View renders the entire screen.
func (m Model) View() string {
	if m.width == 0 || m.height == 0 {
		return "loading…"
	}

	header := m.renderHeader()
	footer := m.renderFooter()

	bodyHeight := m.height - lipgloss.Height(header) - lipgloss.Height(footer)
	if bodyHeight < 3 {
		bodyHeight = 3
	}

	var body string
	if m.showHelp {
		body = m.renderHelp(m.width, bodyHeight)
	} else if v := m.active(); v != nil {
		body = v.View(m.width, bodyHeight)
	} else {
		body = "no view"
	}

	body = padBlock(body, m.width, bodyHeight)
	full := lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
	// Pad the whole frame line-by-line so every row in the alt-screen
	// gets explicit spaces. lipgloss.Place looked like the obvious
	// helper for this but it has a footgun: if *any* input line is
	// already as wide as the target, Place skips padding the shorter
	// lines entirely. Our ASCII banner (96 cols) routinely hit that
	// case on wide terminals, so the previous view's content showed
	// through. padBlock pads each line individually.
	return padBlock(full, m.width, m.height)
}

// padBlock returns s padded (or truncated) to exactly `width` columns
// and `height` rows. Every output line is exactly `width` visible
// chars wide and the output has exactly `height` lines — so when
// bubbletea writes it to the alt-screen, every cell in the frame
// gets explicitly overwritten with a space (or content), wiping any
// residue from the previous view.
func padBlock(s string, width, height int) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, height)
	for _, l := range lines {
		w := lipgloss.Width(l)
		switch {
		case w < width:
			out = append(out, l+strings.Repeat(" ", width-w))
		case w > width:
			out = append(out, truncateVisible(l, width))
		default:
			out = append(out, l)
		}
	}
	blank := strings.Repeat(" ", width)
	for len(out) < height {
		out = append(out, blank)
	}
	if len(out) > height {
		out = out[:height]
	}
	return strings.Join(out, "\n")
}

// renderHeader is the top bar: brand, context, breadcrumbs.
func (m Model) renderHeader() string {
	left := theme.Banner()
	proj := m.currentProject
	if proj == "" {
		proj = "—"
	}
	ctx := fmt.Sprintf(" %s ⟫ %s ", m.cfg.Organization, proj)
	ctxStyled := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(ctx)

	// Breadcrumbs: the titles of every view on the stack.
	crumbs := make([]string, 0, len(m.stack))
	for _, v := range m.stack {
		crumbs = append(crumbs, v.Title())
	}
	crumbStyle := lipgloss.NewStyle().Foreground(theme.ColorText).Bold(true)
	sepStyle := lipgloss.NewStyle().Foreground(theme.ColorMuted)
	crumbStr := ""
	for i, c := range crumbs {
		if i > 0 {
			crumbStr += sepStyle.Render(" › ")
		}
		if i == len(crumbs)-1 {
			crumbStr += lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).Render(c)
		} else {
			crumbStr += crumbStyle.Render(c)
		}
	}

	bar := lipgloss.JoinHorizontal(lipgloss.Top, left, ctxStyled, crumbStr)
	// Pad or hard-truncate to exactly m.width visible columns. Without
	// truncation, long breadcrumbs would wrap to a second visual row
	// and silently push the rest of the screen down — which made the
	// banner in the projects view get clipped off the top.
	w := lipgloss.Width(bar)
	switch {
	case w < m.width:
		bar += strings.Repeat(" ", m.width-w)
	case w > m.width:
		bar = truncateVisible(bar, m.width)
	}
	return lipgloss.NewStyle().Background(theme.ColorBgAlt).Render(bar)
}

// renderFooter draws the command bar (when active), error line, and status bar.
func (m Model) renderFooter() string {
	parts := []string{}

	if m.lastErr != "" {
		parts = append(parts, lipgloss.NewStyle().
			Foreground(theme.ColorError).
			Background(theme.ColorBgAlt).
			Padding(0, 1).
			Render("✗ "+m.lastErr))
	}

	if m.toast != "" {
		parts = append(parts, theme.Toast.Render(m.toast))
	}

	if m.cmdActive {
		parts = append(parts, theme.CommandBar.Width(m.width-2).Render(m.cmd.View()))
	}

	// Persistent status bar — always last.
	parts = append(parts, m.renderStatusBar())
	return strings.Join(parts, "\n")
}

func (m Model) renderStatusBar() string {
	keysHelp := []string{}
	if v := m.active(); v != nil {
		for _, b := range v.ShortHelp() {
			keysHelp = append(keysHelp,
				theme.HelpKey.Render(b.Help().Key)+" "+
					theme.HelpDesc.Render(b.Help().Desc))
		}
	}
	// Global tail
	keysHelp = append(keysHelp,
		theme.HelpKey.Render(":")+" "+theme.HelpDesc.Render("cmd"),
		theme.HelpKey.Render("?")+" "+theme.HelpDesc.Render("help"),
		theme.HelpKey.Render("q")+" "+theme.HelpDesc.Render("quit"),
	)

	left := strings.Join(keysHelp, "  ")
	right := time.Now().Format("15:04:05")
	rightStyled := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(right)

	pad := m.width - lipgloss.Width(left) - lipgloss.Width(rightStyled) - 2
	if pad < 1 {
		pad = 1
	}
	bar := " " + left + strings.Repeat(" ", pad) + rightStyled + " "
	return lipgloss.NewStyle().Background(theme.ColorBgAlt).Width(m.width).Render(bar)
}

// renderHelp draws a centered help overlay describing the active view + globals.
func (m Model) renderHelp(width, height int) string {
	sections := [][]key.Binding{}
	if v := m.active(); v != nil {
		sections = append(sections, v.FullHelp()...)
	}
	sections = append(sections, []key.Binding{
		m.keys.Command, m.keys.Help, m.keys.Refresh, m.keys.Filter,
		m.keys.Projects, m.keys.Pipelines, m.keys.Repos, m.keys.PRs, m.keys.Approvals,
		m.keys.Back, m.keys.Quit,
	})

	var rows []string
	rows = append(rows, lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).Render("Keybindings"))
	rows = append(rows, "")
	for _, col := range sections {
		for _, b := range col {
			rows = append(rows,
				theme.HelpKey.Render(padRight(b.Help().Key, 12))+
					theme.HelpDesc.Render(b.Help().Desc))
		}
		rows = append(rows, "")
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(theme.ColorPrimary).
		Padding(1, 2).
		Render(strings.Join(rows, "\n"))

	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

// --- helpers ----------------------------------------------------------------

func padRight(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return s + strings.Repeat(" ", n-len(s))
}

func ifEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func tickEvery(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func clearToastAfter(d time.Duration) tea.Cmd {
	if d <= 0 {
		d = time.Second
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return clearToastMsg{} })
}

// background context used by tea.Cmds.
func bg() context.Context { return context.Background() }
