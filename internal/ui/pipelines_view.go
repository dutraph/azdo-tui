package ui

import (
	"strconv"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

type pipelinesView struct {
	client  *api.Client
	tbl     table.Model
	all     []api.Pipeline
	loading bool

	filtering bool
	filter    textinput.Model

	keys struct {
		Open    key.Binding
		Run     key.Binding
		Edit    key.Binding
		Refresh key.Binding
		Filter  key.Binding
	}
}

func newPipelinesView(c *api.Client) *pipelinesView {
	v := &pipelinesView{
		client:  c,
		loading: true,
		filter:  newFilterInput(),
	}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "runs"))
	v.keys.Run = key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new run (params)"))
	v.keys.Edit = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit YAML"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.keys.Filter = key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))
	v.tbl = newStyledTable(pipelineCols(), nil, 10)
	return v
}

func (v *pipelinesView) Title() string { return "Pipelines" }

func (v *pipelinesView) Init() tea.Cmd { return v.load() }

func (v *pipelinesView) load() tea.Cmd {
	return func() tea.Msg {
		items, err := v.client.ListPipelines(bg())
		if err != nil {
			return errMsg{err}
		}
		return pipelinesLoadedMsg{items}
	}
}

func (v *pipelinesView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case pipelinesLoadedMsg:
		v.all = msg.items
		v.loading = false
		names := make([]string, 0, len(v.all))
		for _, p := range v.all {
			names = append(names, p.Name)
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
		case key.Matches(msg, v.keys.Filter):
			v.filtering = true
			v.filter.Focus()
			return v, textinput.Blink
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.Open):
			if p := v.selected(); p != nil {
				return v, func() tea.Msg {
					return pushViewMsg{v: newRunsView(v.client, *p)}
				}
			}
		case key.Matches(msg, v.keys.Run):
			if p := v.selected(); p != nil {
				pp := *p
				return v, func() tea.Msg {
					return pushViewMsg{v: newPipelineRunView(v.client, pp)}
				}
			}
		case key.Matches(msg, v.keys.Edit):
			if p := v.selected(); p != nil {
				pp := *p
				return v, func() tea.Msg {
					return pushViewMsg{v: newPipelineEditView(v.client, pp)}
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

func (v *pipelinesView) selected() *api.Pipeline {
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

func (v *pipelinesView) applyFilter() {
	q := v.filter.Value()
	rows := make([]table.Row, 0, len(v.all))
	for _, p := range v.all {
		if !matchesFilter(p.Name+" "+p.Folder, q) {
			continue
		}
		rows = append(rows, table.Row{
			strconv.Itoa(p.ID),
			p.Name,
			ifEmpty(p.Folder, "\\"),
		})
	}
	v.tbl.SetRows(rows)
}

func (v *pipelinesView) View(w, h int) string {
	tableW, colSum := tableLayout(w, 3)
	v.tbl.SetColumns(pipelineColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 2)

	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("pipelines", len(v.all), v.tbl.Cursor()))

	var filterLine string
	if v.filtering || v.filter.Value() != "" {
		filterLine = theme.CommandBar.Width(tableW).Render(v.filter.View())
	}

	if v.loading && len(v.all) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left, header, theme.Faint.Render("loading pipelines…")), w)
	}
	body := lipgloss.JoinVertical(lipgloss.Left, header, filterLine, v.tbl.View())
	return padView(body, w)
}

func (v *pipelinesView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.Run, v.keys.Edit, v.keys.Refresh, v.keys.Filter}
}
func (v *pipelinesView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Open, v.keys.Run, v.keys.Edit, v.keys.Refresh, v.keys.Filter}}
}
func (v *pipelinesView) Absorbing() bool { return v.filtering }

func pipelineCols() []table.Column {
	return pipelineColsForWidth(80)
}

// pipelineColsForWidth returns columns whose Width values sum to exactly
// the given total width so the bubbles/table renderer doesn't overflow
// (which was making the previous layout look broken).
//
//	ID(8) + FOLDER(28) + NAME(rest) == w
func pipelineColsForWidth(w int) []table.Column {
	idW := 8
	folderW := 28
	nameW := w - idW - folderW
	if nameW < 16 {
		nameW = 16
	}
	return []table.Column{
		{Title: "ID", Width: idW},
		{Title: "NAME", Width: nameW},
		{Title: "FOLDER", Width: folderW},
	}
}

func headerSummary(label string, total, cursor int) string {
	if total == 0 {
		return label + ": empty"
	}
	return label + ": " + strconv.Itoa(cursor+1) + "/" + strconv.Itoa(total)
}

// toast helper used by views.
func toast(text string) toastMsg {
	return toastMsg{text: text, until: nowPlus(4)}
}
