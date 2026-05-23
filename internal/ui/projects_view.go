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
	"github.com/dutraph/azdo-tui/internal/version"
)

// projectsView is the entry screen — the user picks a project before
// anything else. It also doubles as a "switch project" landing.
type projectsView struct {
	client *api.Client
	all    []api.Project
	tbl    table.Model

	loading bool

	filtering bool
	filter    textinput.Model

	defaultProject string // highlight this one if present

	keys struct {
		Open    key.Binding
		Refresh key.Binding
		Filter  key.Binding
	}
}

func newProjectsView(c *api.Client, defaultProject string) *projectsView {
	v := &projectsView{
		client:         c,
		loading:        true,
		filter:         newFilterInput(),
		defaultProject: defaultProject,
	}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "open"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.keys.Filter = key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))
	v.tbl = newStyledTable(projectCols(80), nil, 10)
	return v
}

func (v *projectsView) Title() string { return "Projects" }

func (v *projectsView) Init() tea.Cmd { return v.load() }

func (v *projectsView) load() tea.Cmd {
	return func() tea.Msg {
		items, err := v.client.ListProjects(bg())
		if err != nil {
			return errMsg{err}
		}
		return projectsLoadedMsg{items}
	}
}

func (v *projectsView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case projectsLoadedMsg:
		v.all = msg.items
		v.loading = false
		// Feed project names into the filter input so it can offer
		// autocomplete suggestions (ghost text + right-arrow accepts).
		names := make([]string, 0, len(v.all))
		for _, p := range v.all {
			names = append(names, p.Name)
		}
		v.filter.SetSuggestions(names)
		v.applyFilter()
		// Try to position cursor on the default project if any.
		if v.defaultProject != "" {
			for i, p := range v.all {
				if strings.EqualFold(p.Name, v.defaultProject) {
					v.tbl.SetCursor(i)
					break
				}
			}
		}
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
		case key.Matches(msg, v.keys.Filter):
			v.filtering = true
			v.filter.Focus()
			return v, textinput.Blink
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.Open):
			if p := v.selected(); p != nil {
				name := p.Name
				return v, func() tea.Msg { return projectSelectedMsg{name: name} }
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

func (v *projectsView) selected() *api.Project {
	row := v.tbl.SelectedRow()
	if row == nil {
		return nil
	}
	target := stripANSI(row[0])
	target = strings.TrimSuffix(target, " ★")
	target = strings.TrimSpace(target)
	for i := range v.all {
		if v.all[i].Name == target {
			return &v.all[i]
		}
	}
	return nil
}

func (v *projectsView) applyFilter() {
	q := v.filter.Value()
	rows := make([]table.Row, 0, len(v.all))
	for _, p := range v.all {
		if !matchesFilter(p.Name+" "+p.Description, q) {
			continue
		}
		name := p.Name
		if strings.EqualFold(p.Name, v.defaultProject) {
			// Plain " ★" — no ANSI styling. Embedded escapes break
			// the row-level Selected highlight and confuse the
			// table's runewidth.Truncate (it'd leak "0m" fragments
			// into the rendered cell). The star alone is enough to
			// signal the default project.
			name = p.Name + " ★"
		}
		desc := p.Description
		if len(desc) > 80 {
			desc = desc[:79] + "…"
		}
		rows = append(rows, table.Row{
			name,
			p.Visibility,
			since(p.LastUpdateTime),
			desc,
		})
	}
	v.tbl.SetRows(rows)
}

// asciiBannerLines holds the rendered "AZURE DEVOPS" banner. Block
// letters in ANSI Shadow style. Width is constant at 96 visible cols
// — we render a compact one-liner fallback for narrower terminals.
var asciiBannerLines = []string{
	" █████╗ ███████╗██╗   ██╗██████╗ ███████╗     ██████╗ ███████╗██╗   ██╗ ██████╗ ██████╗ ███████╗",
	"██╔══██╗╚══███╔╝██║   ██║██╔══██╗██╔════╝     ██╔══██╗██╔════╝██║   ██║██╔═══██╗██╔══██╗██╔════╝",
	"███████║  ███╔╝ ██║   ██║██████╔╝█████╗       ██║  ██║█████╗  ██║   ██║██║   ██║██████╔╝███████╗",
	"██╔══██║ ███╔╝  ██║   ██║██╔══██╗██╔══╝       ██║  ██║██╔══╝  ╚██╗ ██╔╝██║   ██║██╔═══╝ ╚════██║",
	"██║  ██║███████╗╚██████╔╝██║  ██║███████╗     ██████╔╝███████╗ ╚████╔╝ ╚██████╔╝██║     ███████║",
	"╚═╝  ╚═╝╚══════╝ ╚═════╝ ╚═╝  ╚═╝╚══════╝     ╚═════╝ ╚══════╝  ╚═══╝   ╚═════╝ ╚═╝     ╚══════╝",
}

// bannerLineCount returns how many visible rows the banner takes for
// a given terminal width. View() uses this to budget the rest of
// the screen — getting it wrong made the banner overflow the body
// area and the alt-screen terminal would clip the top of it.
//
// The wide banner is len(asciiBannerLines) glyph rows + 1 version
// row underneath it; the compact (narrow-terminal) banner is a
// single line that already includes the version inline.
func bannerLineCount(w int) int {
	if w < 96+2 {
		return 1 // compact one-liner with version inline
	}
	return len(asciiBannerLines) + 1 // glyphs + version row
}

func renderBanner(w int) string {
	if w < 96+2 {
		return lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).
			Render("▲ AZURE DEVOPS · TUI ▲ ") +
			lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(version.String())
	}
	style := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true)
	lines := make([]string, 0, len(asciiBannerLines)+1)
	for _, l := range asciiBannerLines {
		lines = append(lines, style.Render(l))
	}
	// Version line sits flush-right under the ASCII art so it's
	// visible without competing with the wordmark. The width budget
	// matches the banner (96 cols) so the alignment is consistent
	// even on terminals wider than that.
	v := version.String()
	const bannerWidth = 96
	padN := bannerWidth - lipgloss.Width(v)
	if padN < 0 {
		padN = 0
	}
	versionLine := strings.Repeat(" ", padN) +
		lipgloss.NewStyle().Foreground(theme.ColorMuted).Italic(true).Render(v)
	lines = append(lines, versionLine)
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (v *projectsView) View(w, h int) string {
	// Account for every line we're about to emit so the total height
	// is exactly h — otherwise bubbletea's alt-screen rendering can
	// scroll content off the top.
	//
	//   banner            bannerH lines (0 when hidden)
	//   blank separator   1 (when banner is on)
	//   header            1
	//   filter            0 or 1
	//   table             rest
	// Layout budget (lines, summed = exactly h so nothing overflows):
	//   topSpace          1 line of breathing room above the banner
	//   banner            bannerH (0 when hidden)
	//   separator         1 line between banner and the header (when banner)
	//   header            1
	//   filter            0 or 1
	//   table             rest
	topSpaceH := 0
	bannerH := 0
	separatorH := 0
	if h >= bannerLineCount(w-2)+7 {
		bannerH = bannerLineCount(w - 2)
		topSpaceH = 1
		separatorH = 1
	}

	filterH := 0
	if v.filtering || v.filter.Value() != "" {
		filterH = 1
	}

	tableH := h - topSpaceH - bannerH - separatorH - 1 /*header*/ - filterH
	if tableH < 3 {
		tableH = 3
	}

	tableW, colSum := tableLayout(w, 4)
	v.tbl.SetColumns(projectCols(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(tableH)

	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("projects", len(v.all), v.tbl.Cursor()))

	var filterLine string
	if filterH > 0 {
		filterLine = theme.CommandBar.Width(tableW).Render(v.filter.View())
	}

	parts := make([]string, 0, 6)
	if topSpaceH > 0 {
		parts = append(parts, "")
	}
	if bannerH > 0 {
		parts = append(parts, renderBanner(w-2), "")
	}
	parts = append(parts, header)
	if filterH > 0 {
		parts = append(parts, filterLine)
	}
	if v.loading && len(v.all) == 0 {
		parts = append(parts, theme.Faint.Render("loading projects…"))
	} else {
		parts = append(parts, v.tbl.View())
	}

	return padView(lipgloss.JoinVertical(lipgloss.Left, parts...), w)
}

func (v *projectsView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.Filter, v.keys.Refresh}
}
func (v *projectsView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Open, v.keys.Filter, v.keys.Refresh}}
}
func (v *projectsView) Absorbing() bool { return v.filtering }

// projectCols distributes width inside the given budget.
//	NAME(28) + VISIBILITY(10) + UPDATED(12) + DESCRIPTION(rest) == budget
func projectCols(budget int) []table.Column {
	visW := 10
	ageW := 12
	nameW := 28
	descW := budget - nameW - visW - ageW
	if descW < 16 {
		descW = 16
	}
	return []table.Column{
		{Title: "NAME", Width: nameW},
		{Title: "VISIBILITY", Width: visW},
		{Title: "UPDATED", Width: ageW},
		{Title: "DESCRIPTION", Width: descW},
	}
}
