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

// approvalsView lists pending approval gates with enough context for
// the user to decide: which pipeline, who else is being asked, the
// author's instructions, and how long it's been waiting.
//
// Pressing Enter on a row opens an inline detail panel with the full
// instructions and the per-approver vote status. From there `a`
// approves and `x` rejects — both prompt for an optional comment via
// the input at the bottom.
type approvalsView struct {
	client *api.Client
	all    []api.Approval
	tbl    table.Model

	loading bool

	// detail panel state
	showDetail bool

	// inline comment prompt when approving/rejecting
	commenting bool
	action     string // "approved" or "rejected"
	comment    textinput.Model

	keys struct {
		Open    key.Binding
		Approve key.Binding
		Reject  key.Binding
		Refresh key.Binding
	}
}

func newApprovalsView(c *api.Client) *approvalsView {
	ci := textinput.New()
	ci.Prompt = "comment: "
	ci.Placeholder = "optional — press ⏎ to confirm, esc to cancel"
	ci.CharLimit = 200
	ci.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	ci.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorText)

	v := &approvalsView{
		client:  c,
		loading: true,
		comment: ci,
	}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "details"))
	v.keys.Approve = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "approve"))
	v.keys.Reject = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "reject"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.tbl = newStyledTable(approvalColsForWidth(80), nil, 10)
	return v
}

func (v *approvalsView) Title() string { return "Approvals" }
func (v *approvalsView) Init() tea.Cmd { return v.load() }

func (v *approvalsView) load() tea.Cmd {
	return func() tea.Msg {
		items, err := v.client.ListApprovals(bg(), "pending")
		if err != nil {
			return errMsg{err}
		}
		return approvalsLoadedMsg{items}
	}
}

func (v *approvalsView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case approvalsLoadedMsg:
		v.all = msg.items
		v.loading = false
		v.rebuildRows()
		return v, nil

	case tea.KeyMsg:
		// Comment prompt absorbs all keys until enter/esc.
		if v.commenting {
			switch msg.String() {
			case "esc":
				v.commenting = false
				v.comment.Blur()
				v.comment.SetValue("")
				return v, nil
			case "enter":
				comment := strings.TrimSpace(v.comment.Value())
				if comment == "" {
					comment = v.action + " via azdo TUI"
				}
				action := v.action
				a := v.selected()
				v.commenting = false
				v.comment.Blur()
				v.comment.SetValue("")
				if a == nil {
					return v, nil
				}
				id := a.ID
				cl := v.client
				return v, func() tea.Msg {
					if err := cl.UpdateApproval(bg(), id, action, comment); err != nil {
						return errMsg{err}
					}
					return toast(capitalize(action) + " · " + truncateOneLine(comment, 40))
				}
			}
			var c tea.Cmd
			v.comment, c = v.comment.Update(msg)
			return v, c
		}

		// When the detail panel is up, Esc and Enter close it (instead
		// of popping the whole approvals view) and other keys still
		// trigger their actions (a/x for vote, r for refresh).
		if v.showDetail {
			switch msg.String() {
			case "esc", "enter":
				v.showDetail = false
				return v, nil
			}
		}

		switch {
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			v.showDetail = false
			return v, v.load()
		case key.Matches(msg, v.keys.Open):
			if a := v.selected(); a != nil {
				v.showDetail = !v.showDetail
				return v, nil
			}
		case key.Matches(msg, v.keys.Approve):
			if a := v.selected(); a != nil {
				v.action = "approved"
				v.commenting = true
				v.comment.Focus()
				return v, textinput.Blink
			}
		case key.Matches(msg, v.keys.Reject):
			if a := v.selected(); a != nil {
				v.action = "rejected"
				v.commenting = true
				v.comment.Focus()
				return v, textinput.Blink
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

func (v *approvalsView) rebuildRows() {
	rows := make([]table.Row, 0, len(v.all))
	for _, a := range v.all {
		approvers := approversCell(a.Steps, 40)
		if approvers == "—" {
			approvers = lipgloss.NewStyle().Foreground(theme.ColorMuted).
				Italic(true).Render("(open · awaiting assignment)")
		}
		rows = append(rows, table.Row{
			a.PipelineLabel(),
			approvers,
			truncateOneLine(strings.ReplaceAll(a.Instructions, "\n", " "), 60),
			since(a.CreatedOn),
		})
	}
	v.tbl.SetRows(rows)
}

// approversCell formats the list of assigned approvers with their
// individual vote, e.g. "Alice ⏳, Bob ✓, dev-leads (group)".
func approversCell(steps []api.ApprovalStep, max int) string {
	if len(steps) == 0 {
		return "—"
	}
	parts := make([]string, 0, len(steps))
	for _, s := range steps {
		name := s.Approver().Name()
		icon := approverStatusIcon(s.Status)
		parts = append(parts, icon+" "+name)
	}
	joined := strings.Join(parts, " · ")
	return truncateOneLine(joined, max)
}

func approverStatusIcon(s string) string {
	switch s {
	case "approved":
		return lipgloss.NewStyle().Foreground(theme.ColorSuccess).Bold(true).Render("✓")
	case "rejected":
		return lipgloss.NewStyle().Foreground(theme.ColorError).Bold(true).Render("✗")
	case "skipped", "canceled":
		return lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("⊘")
	case "reassigned":
		return lipgloss.NewStyle().Foreground(theme.ColorWarning).Render("↪")
	default: // pending
		return lipgloss.NewStyle().Foreground(theme.ColorPending).Render("⏳")
	}
}

func (v *approvalsView) selected() *api.Approval {
	row := v.tbl.SelectedRow()
	if row == nil {
		return nil
	}
	i := v.tbl.Cursor()
	if i < 0 || i >= len(v.all) {
		return nil
	}
	return &v.all[i]
}

// renderDetail formats the long-form view of an approval.
func (v *approvalsView) renderDetail(a *api.Approval) string {
	lines := []string{}
	add := func(label, val string) {
		l := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(label + ": ")
		lines = append(lines, l+val)
	}

	header := lipgloss.NewStyle().
		Foreground(theme.ColorPrimary).
		Bold(true).
		Render("▲ Approval gate · " + a.Pipeline.Owner.Name)
	lines = append(lines, header, "")

	add("created", since(a.CreatedOn)+"  ("+a.CreatedOn.Format("2006-01-02 15:04")+")")
	if a.ExecutionOrder != "" {
		add("execution", a.ExecutionOrder)
	}
	add("required", itoa(a.MinRequiredApprovers)+" approver(s)")
	lines = append(lines, "")

	// Instructions block
	instr := strings.TrimSpace(a.Instructions)
	if instr == "" {
		instr = "(no instructions provided)"
	}
	lines = append(lines,
		lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("Instructions"))
	lines = append(lines, instr, "")

	// Approvers block
	lines = append(lines,
		lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("Approvers"))
	if len(a.Steps) == 0 {
		lines = append(lines, "(none assigned)")
	}
	for _, s := range a.Steps {
		id := s.Approver()
		name := id.Name()
		if id.UniqueName != "" && id.UniqueName != id.DisplayName && id.DisplayName != "" {
			name += " <" + id.UniqueName + ">"
		}
		icon := approverStatusIcon(s.Status)
		line := "  " + icon + " " + name + "  " +
			lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("["+s.Status+"]")
		if s.Comment != "" {
			line += "\n      " + lipgloss.NewStyle().Foreground(theme.ColorMuted).Italic(true).Render("“"+s.Comment+"”")
		}
		// When ActualApprover took over (delegated/sequence) show who
		// was originally assigned for context.
		if !s.ActualApprover.Empty() && !s.AssignedApprover.Empty() &&
			s.AssignedApprover.ID != s.ActualApprover.ID {
			line += "\n      " + lipgloss.NewStyle().Foreground(theme.ColorMuted).
				Render("(originally assigned to "+s.AssignedApprover.Name()+")")
		}
		lines = append(lines, line)
	}

	return strings.Join(lines, "\n")
}

func (v *approvalsView) View(w, h int) string {
	if v.showDetail {
		return v.viewDetail(w, h)
	}

	tableW, colSum := tableLayout(w, 4)
	v.tbl.SetColumns(approvalColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	v.tbl.SetHeight(h - 4)

	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("approvals (pending)", len(v.all), v.tbl.Cursor()))

	if v.loading && len(v.all) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left, header, theme.Faint.Render("loading approvals…")), w)
	}
	if len(v.all) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left, header,
			theme.Faint.Render("no approvals waiting for you · refresh with r")), w)
	}

	body := lipgloss.JoinVertical(lipgloss.Left, header, v.tbl.View())
	if v.commenting {
		body = lipgloss.JoinVertical(lipgloss.Left, body, "",
			lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(capitalize(v.action)+":"),
			theme.CommandBar.Width(tableW).Render(v.comment.View()))
	}
	return padView(body, w)
}

func (v *approvalsView) viewDetail(w, h int) string {
	a := v.selected()
	if a == nil {
		v.showDetail = false
		return v.View(w, h)
	}

	// Render the detail straight into a bordered box (no viewport —
	// that complicated the math and caused the panel to appear blank
	// on some terminal sizes).
	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(theme.ColorPrimary).
		Padding(0, 1).
		Width(w - 2)

	box := boxStyle.Render(v.renderDetail(a))

	footer := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render("a aprovar · x rejeitar · ⏎/esc volta pra lista")
	body := lipgloss.JoinVertical(lipgloss.Left, box, footer)

	if v.commenting {
		body = lipgloss.JoinVertical(lipgloss.Left, body,
			lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(capitalize(v.action)+":"),
			theme.CommandBar.Width(w-4).Render(v.comment.View()))
	}
	return padView(body, w)
}

func (v *approvalsView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.Approve, v.keys.Reject, v.keys.Refresh}
}
func (v *approvalsView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Open, v.keys.Approve, v.keys.Reject, v.keys.Refresh}}
}
func (v *approvalsView) Absorbing() bool { return v.commenting || v.showDetail }

// approvalColsForWidth distributes width inside the given budget.
// PIPELINE gets a generous chunk because now it carries
// "<pipeline> #<run number>" which can run long; we also leave more
// trailing whitespace before APPROVERS so the visual gap is clear.
//
//	PIPELINE + APPROVERS + WAITING + INSTRUCTIONS(rest) == budget
func approvalColsForWidth(budget int) []table.Column {
	ageW := 12
	approversW := 26
	pipelineW := 36
	if budget > 140 {
		approversW = 32
		pipelineW = 46
	} else if budget > 100 {
		approversW = 28
		pipelineW = 40
	} else if budget < 80 {
		approversW = 20
		pipelineW = 28
	}
	instrW := budget - ageW - approversW - pipelineW
	if instrW < 20 {
		instrW = 20
	}
	return []table.Column{
		{Title: "PIPELINE", Width: pipelineW},
		{Title: "APPROVERS", Width: approversW},
		{Title: "INSTRUCTIONS", Width: instrW},
		{Title: "WAITING", Width: ageW},
	}
}

// capitalize is the small replacement for strings.Title (deprecated)
// — we only ever call it on "approved" / "rejected", so a 1-rune
// upper-case is enough.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// truncateOneLine cuts s at width visible chars and appends "…" if it
// overflowed. It strips ANSI to count visible width.
func truncateOneLine(s string, width int) string {
	if width <= 1 {
		return ""
	}
	plain := stripANSI(s)
	if len(plain) <= width {
		return s
	}
	return plain[:width-1] + "…"
}
