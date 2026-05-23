package ui

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// treeNode is one node in the Stages → Jobs → Steps tree.
type treeNode struct {
	rec      api.TimelineRecord
	parent   *treeNode
	children []*treeNode
	expanded bool
	depth    int
}

// logsView is the "Run" screen — a full-screen navigable Stages →
// Jobs → Steps tree. Pressing Enter on a step downloads the log and
// opens it in the user's $PAGER (less -R by default), giving full
// vim-style navigation: /, n, N, g, G, page up/down — that turned out
// to be a much better fit for huge build logs than trying to
// reimplement scroll+search inside Bubble Tea.
type logsView struct {
	client   *api.Client
	run      api.Run
	timeline *api.Timeline

	root       *treeNode
	flat       []*treeNode
	selectedID string

	loading bool

	keys struct {
		Up          key.Binding
		Down        key.Binding
		Expand      key.Binding
		Collapse    key.Binding
		Toggle      key.Binding
		Open        key.Binding
		ExpandAll   key.Binding
		CollapseAll key.Binding
		Refresh     key.Binding
		Cancel      key.Binding
	}
}

func newLogsView(c *api.Client, r api.Run) *logsView {
	v := &logsView{client: c, run: r, loading: true}
	v.keys.Up = key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "prev"))
	v.keys.Down = key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "next"))
	v.keys.Expand = key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "expand"))
	v.keys.Collapse = key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "collapse"))
	v.keys.Toggle = key.NewBinding(key.WithKeys(" "), key.WithHelp("␣", "toggle"))
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "open log in pager"))
	v.keys.ExpandAll = key.NewBinding(key.WithKeys("E"), key.WithHelp("E", "expand all"))
	v.keys.CollapseAll = key.NewBinding(key.WithKeys("W"), key.WithHelp("W", "collapse all"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.keys.Cancel = key.NewBinding(key.WithKeys("X"), key.WithHelp("X", "cancel run"))
	return v
}

func (v *logsView) Title() string {
	return "Run · " + v.run.Pipeline.Name + " #" + itoa(v.run.ID)
}

func (v *logsView) Init() tea.Cmd { return v.loadTimeline() }

func (v *logsView) loadTimeline() tea.Cmd {
	id := v.run.ID
	pid := v.run.Pipeline.ID
	return func() tea.Msg {
		tl, err := v.client.GetTimeline(bg(), id)
		if err != nil {
			return errMsg{err}
		}
		run, _ := v.client.GetRun(bg(), pid, id)
		return runDetailsLoadedMsg{run: run, timeline: tl}
	}
}

func (v *logsView) selectedNode() *treeNode {
	if v.selectedID == "" || len(v.flat) == 0 {
		return nil
	}
	for _, n := range v.flat {
		if n.rec.ID == v.selectedID {
			return n
		}
	}
	return nil
}

func (v *logsView) selectedIndex() int {
	for i, n := range v.flat {
		if n.rec.ID == v.selectedID {
			return i
		}
	}
	return 0
}

func (v *logsView) rebuildTree() {
	if v.timeline == nil {
		v.root = nil
		v.flat = nil
		return
	}

	prevExpanded := map[string]bool{}
	var walk func(*treeNode)
	walk = func(n *treeNode) {
		if n == nil {
			return
		}
		if n.rec.ID != "" {
			prevExpanded[n.rec.ID] = n.expanded
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(v.root)

	byID := map[string]*treeNode{}
	for _, r := range v.timeline.Records {
		switch r.Type {
		case "Stage", "Phase", "Job", "Task", "Checkpoint":
		default:
			continue
		}
		exp := r.Type == "Stage" || r.Type == "Job"
		if prev, ok := prevExpanded[r.ID]; ok {
			exp = prev
		}
		byID[r.ID] = &treeNode{rec: r, expanded: exp}
	}

	root := &treeNode{expanded: true}
	for _, n := range byID {
		if parent, ok := byID[n.rec.ParentID]; ok {
			parent.children = append(parent.children, n)
			n.parent = parent
		} else {
			root.children = append(root.children, n)
			n.parent = root
		}
	}
	var sortAll func(nodes []*treeNode)
	sortAll = func(nodes []*treeNode) {
		sort.SliceStable(nodes, func(i, j int) bool {
			if nodes[i].rec.Order != nodes[j].rec.Order {
				return nodes[i].rec.Order < nodes[j].rec.Order
			}
			return nodes[i].rec.StartTime.Before(nodes[j].rec.StartTime)
		})
		for _, n := range nodes {
			sortAll(n.children)
		}
	}
	sortAll(root.children)

	var setDepth func(*treeNode, int)
	setDepth = func(n *treeNode, d int) {
		n.depth = d
		for _, c := range n.children {
			setDepth(c, d+1)
		}
	}
	for _, c := range root.children {
		setDepth(c, 0)
	}

	v.root = root
	v.rebuildFlat()
}

func (v *logsView) rebuildFlat() {
	if v.root == nil {
		v.flat = nil
		return
	}
	var out []*treeNode
	var walk func(*treeNode)
	walk = func(n *treeNode) {
		out = append(out, n)
		if n.expanded {
			for _, c := range n.children {
				walk(c)
			}
		}
	}
	for _, c := range v.root.children {
		walk(c)
	}
	v.flat = out

	if v.selectedID == "" || v.selectedNode() == nil {
		v.selectedID = v.defaultSelection()
	}
}

func (v *logsView) defaultSelection() string {
	var lastLeaf, lastRunning string
	for _, n := range v.flat {
		if len(n.children) == 0 {
			lastLeaf = n.rec.ID
		}
		if n.rec.State == "inProgress" {
			lastRunning = n.rec.ID
		}
	}
	if lastRunning != "" {
		return lastRunning
	}
	return lastLeaf
}

func (v *logsView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case runDetailsLoadedMsg:
		if msg.run != nil {
			v.run = *msg.run
		}
		prevSelected := v.selectedID
		v.timeline = msg.timeline
		v.loading = false
		v.rebuildTree()
		if prevSelected != "" {
			for _, n := range v.flat {
				if n.rec.ID == prevSelected {
					v.selectedID = prevSelected
					break
				}
			}
		}
		return v, nil

	case logReadyForPagerMsg:
		return v, v.runPager(msg.tmpPath, msg.name)

	case tickMsg:
		if v.run.State == "inProgress" {
			return v, v.loadTimeline()
		}
		return v, nil

	case tea.KeyMsg:
		switch {
		case key.Matches(msg, v.keys.Down):
			i := v.selectedIndex()
			if i < len(v.flat)-1 {
				v.selectedID = v.flat[i+1].rec.ID
			}
		case key.Matches(msg, v.keys.Up):
			i := v.selectedIndex()
			if i > 0 {
				v.selectedID = v.flat[i-1].rec.ID
			}
		case key.Matches(msg, v.keys.Expand):
			if n := v.selectedNode(); n != nil && len(n.children) > 0 {
				n.expanded = true
				v.rebuildFlat()
			}
		case key.Matches(msg, v.keys.Collapse):
			if n := v.selectedNode(); n != nil {
				if n.expanded && len(n.children) > 0 {
					n.expanded = false
					v.rebuildFlat()
				} else if n.parent != nil && n.parent.parent != nil {
					v.selectedID = n.parent.rec.ID
				}
			}
		case key.Matches(msg, v.keys.Toggle):
			if n := v.selectedNode(); n != nil && len(n.children) > 0 {
				n.expanded = !n.expanded
				v.rebuildFlat()
			}
		case key.Matches(msg, v.keys.Open):
			if n := v.selectedNode(); n != nil {
				// In-progress steps get the live streaming view —
				// it polls every 1.5s and follows new output. Once
				// a step is finished the existing $PAGER flow gives
				// the better experience (search / navigate), so we
				// keep that for terminal states.
				if n.rec.State == "inProgress" {
					cl := v.client
					run := v.run
					rec := n.rec
					return v, func() tea.Msg {
						return pushViewMsg{v: newLiveLogView(cl, run, rec)}
					}
				}
				return v, v.fetchLogForPager(n)
			}
		case key.Matches(msg, v.keys.ExpandAll):
			v.setExpandedAll(true)
		case key.Matches(msg, v.keys.CollapseAll):
			v.setExpandedAll(false)
			for _, c := range v.root.children {
				c.expanded = false
			}
			v.rebuildFlat()
		case key.Matches(msg, v.keys.Refresh):
			return v, v.loadTimeline()
		case key.Matches(msg, v.keys.Cancel):
			id := v.run.ID
			return v, func() tea.Msg {
				if err := v.client.CancelBuild(bg(), id); err != nil {
					return errMsg{err}
				}
				return toast("Cancel requested")
			}
		}
	}
	return v, nil
}

func (v *logsView) setExpandedAll(expanded bool) {
	var walk func(*treeNode)
	walk = func(n *treeNode) {
		if n == nil {
			return
		}
		if len(n.children) > 0 {
			n.expanded = expanded
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	if v.root != nil {
		for _, c := range v.root.children {
			walk(c)
		}
	}
	v.rebuildFlat()
}

// fetchLogForPager downloads the log of the selected node, writes it
// to a temp file (with semantic colouring preserved as ANSI), and
// returns a message that triggers the pager.
func (v *logsView) fetchLogForPager(n *treeNode) tea.Cmd {
	if n.rec.Log == nil {
		nm := n.rec.Name
		return func() tea.Msg {
			return errMsg{fmt.Errorf("no log on %s — it's a container node (stage/job)", nm)}
		}
	}
	buildID := v.run.ID
	logID := n.rec.Log.ID
	bc := v.breadcrumb(n)
	return func() tea.Msg {
		text, err := v.client.GetLog(bg(), buildID, logID)
		if err != nil {
			return errMsg{err}
		}
		// Add a one-line ANSI header so the user sees the breadcrumb
		// inside less. less -R will preserve the colours.
		colored := colorizeLogText(text)
		header := lipgloss.NewStyle().
			Background(theme.ColorPrimary).
			Foreground(theme.ColorBg).
			Bold(true).
			Render(" "+bc+" ") + "\n\n"

		f, err := os.CreateTemp("", "azdo-log-*.log")
		if err != nil {
			return errMsg{err}
		}
		_, _ = f.WriteString(header + colored)
		_ = f.Close()

		return logReadyForPagerMsg{tmpPath: f.Name(), name: n.rec.Name}
	}
}

// runPager suspends the TUI and opens the temp file in $PAGER (less
// -R by default). Cleans up the temp file when the pager exits.
func (v *logsView) runPager(tmpPath, name string) tea.Cmd {
	pager, args := resolvePager(tmpPath)
	cmd := exec.Command(pager, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		_ = os.Remove(tmpPath)
		if err != nil {
			return errMsg{fmt.Errorf("pager %s: %w", pager, err)}
		}
		return toast("closed log: " + name)
	})
}

// resolvePager picks the user's $PAGER, falling back to "less -R".
// less -R is important so ANSI colour escapes render instead of
// showing up as "ESC[31m" literals.
func resolvePager(file string) (string, []string) {
	if env := strings.TrimSpace(os.Getenv("PAGER")); env != "" {
		// honour PAGER but make sure less still gets -R for ANSI
		fields := strings.Fields(env)
		bin := fields[0]
		args := append([]string{}, fields[1:]...)
		if strings.HasSuffix(bin, "less") && !containsFlag(args, "-R", "-r") {
			args = append([]string{"-R"}, args...)
		}
		args = append(args, file)
		return bin, args
	}
	return "less", []string{"-R", file}
}

func containsFlag(args []string, want ...string) bool {
	for _, a := range args {
		for _, w := range want {
			if a == w {
				return true
			}
		}
	}
	return false
}

// breadcrumb returns "Stage › Job › Step" for the given node.
func (v *logsView) breadcrumb(n *treeNode) string {
	if n == nil {
		return ""
	}
	parts := []string{}
	cur := n
	for cur != nil && cur.parent != nil {
		parts = append([]string{cur.rec.Name}, parts...)
		cur = cur.parent
	}
	return strings.Join(parts, " › ")
}

func (v *logsView) View(w, h int) string {
	if v.loading || v.root == nil {
		return padView(theme.Faint.Render("loading timeline…"), w)
	}

	runBadge := theme.StatusIcon(v.run.State, v.run.Result) + " " +
		theme.StatusText(v.run.State, v.run.Result)
	took := duration(v.run.CreatedDate, v.run.FinishedDate)
	hdrLine := lipgloss.NewStyle().
		Background(theme.ColorPrimary).
		Foreground(theme.ColorBg).
		Bold(true).
		Padding(0, 1).
		Width(w - 2).
		Render("Run #" + itoa(v.run.ID) + " · " + v.run.Pipeline.Name + "    " + runBadge + "  ·  " + took)

	bodyH := h - 3
	if bodyH < 5 {
		bodyH = 5
	}

	tree := v.renderTree(w-2, bodyH)

	footer := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(
		"⏎ abre log no $PAGER (less -R)  ·  → expande · ← colapsa  ·  " + itoa(len(v.flat)) + " nós")

	body := lipgloss.JoinVertical(lipgloss.Left, hdrLine, tree, footer)
	return padView(body, w)
}

func (v *logsView) renderTree(width, height int) string {
	if len(v.flat) == 0 {
		return theme.Faint.Render("(empty timeline)")
	}

	sel := v.selectedIndex()
	start := sel - height/2
	if start < 0 {
		start = 0
	}
	end := start + height
	if end > len(v.flat) {
		end = len(v.flat)
		start = end - height
		if start < 0 {
			start = 0
		}
	}

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		lines = append(lines, v.renderTreeLine(v.flat[i], i == sel, width))
	}
	return strings.Join(lines, "\n")
}

func (v *logsView) renderTreeLine(n *treeNode, selected bool, width int) string {
	indent := strings.Repeat("  ", n.depth)

	var chevron string
	if len(n.children) > 0 {
		if n.expanded {
			chevron = "▾"
		} else {
			chevron = "▸"
		}
	} else {
		chevron = " "
	}
	chevron = lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(chevron)

	icon := theme.StatusIcon(n.rec.State, n.rec.Result)

	var nameStyled string
	switch n.rec.Type {
	case "Stage":
		nameStyled = lipgloss.NewStyle().Foreground(theme.ColorSecondary).Bold(true).Render(n.rec.Name)
	case "Job", "Phase":
		nameStyled = lipgloss.NewStyle().Foreground(theme.ColorText).Bold(true).Render(n.rec.Name)
	default:
		nameStyled = lipgloss.NewStyle().Foreground(theme.ColorText).Render(n.rec.Name)
	}

	left := indent + chevron + " " + icon + " " + nameStyled

	took := duration(n.rec.StartTime, n.rec.FinishTime)
	if took == "—" {
		took = ""
	}
	tookStyled := lipgloss.NewStyle().Foreground(theme.ColorMuted).Render(took)

	leftW := lipgloss.Width(left)
	rightW := lipgloss.Width(tookStyled)
	gap := width - leftW - rightW
	if gap < 1 {
		left = truncateVisible(left, width-rightW-1)
		gap = 1
	}

	line := left + strings.Repeat(" ", gap) + tookStyled

	if selected {
		pad := width - lipgloss.Width(line)
		if pad > 0 {
			line += strings.Repeat(" ", pad)
		}
		line = lipgloss.NewStyle().
			Background(theme.ColorBgSel).
			Foreground(theme.ColorBright).
			Bold(true).
			Render(line)
	}
	return line
}

func truncateVisible(s string, width int) string {
	if width <= 1 {
		return ""
	}
	plain := stripANSI(s)
	if len(plain) <= width {
		return s
	}
	return plain[:width-1] + "…"
}

func (v *logsView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Up, v.keys.Down, v.keys.Open, v.keys.Toggle, v.keys.Refresh, v.keys.Cancel}
}
func (v *logsView) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{v.keys.Up, v.keys.Down, v.keys.Expand, v.keys.Collapse, v.keys.Toggle, v.keys.Open},
		{v.keys.ExpandAll, v.keys.CollapseAll, v.keys.Refresh, v.keys.Cancel},
	}
}
func (v *logsView) Absorbing() bool { return false }

// colorizeLogText annotates Azure Pipelines log markers with ANSI
// escape codes so `less -R` shows them in colour.
//
// Azure DevOps log streams are CRLF-terminated; if we hand them to less
// as-is, the trailing \r before every \n shows up as a literal "^M"
// glyph. Strip every \r before doing anything else so the pager sees a
// clean text file.
func colorizeLogText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "")
	out := make([]string, 0, 256)
	for _, line := range strings.Split(s, "\n") {
		l := strings.ToLower(line)
		switch {
		case strings.Contains(l, "##[error]"), strings.HasPrefix(l, "error:"):
			out = append(out, theme.LogError.Render(line))
		case strings.Contains(l, "##[warning]"), strings.HasPrefix(l, "warn"):
			out = append(out, theme.LogWarn.Render(line))
		case strings.Contains(l, "##[section]"), strings.Contains(l, "##[group]"):
			out = append(out, theme.LogSuccess.Render(line))
		case strings.Contains(l, "##[debug]"), strings.Contains(l, "##[command]"):
			out = append(out, theme.LogMuted.Render(line))
		default:
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
