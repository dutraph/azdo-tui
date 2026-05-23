package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// filesView is the file-browser inside a repo branch. It deliberately
// uses the same single-pane list layout as repos/branches/commits so
// every screen in the TUI feels the same: a styled header, a table,
// no rounded boxes. Pressing Enter on a file opens it in $PAGER
// (less -R) — that's the same pattern as the log + commit-diff views
// and gives the user free vim-style search/scroll for big files
// instead of trying to reimplement viewport scroll inside Bubble Tea
// (the previous split-pane preview broke selection rendering inside
// the ViewBox border and showed everything in the terminal's default
// fg, which is what the user kept reporting as "tudo da cor base").
type filesView struct {
	client *api.Client
	repo   api.Repository
	branch string
	path   string

	items   []api.GitItem
	tbl     table.Model
	loading bool

	// inline commit message prompt after $EDITOR exits with changes.
	commitMsg     textinput.Model
	commitPending *pendingCommit

	keys struct {
		Open    key.Binding
		Edit    key.Binding
		Log     key.Binding
		Up      key.Binding
		Refresh key.Binding
	}
}

// pendingCommit is set right after $EDITOR exits with a changed file;
// the user is then prompted for a message before we push.
type pendingCommit struct {
	path       string
	newContent string
	oldContent string
	baseSHA    string
	changeType string // "edit" or "add"
}

func newFilesView(c *api.Client, repo api.Repository, branch, p string) *filesView {
	if p == "" {
		p = "/"
	}
	mi := textinput.New()
	mi.Prompt = "commit: "
	mi.Placeholder = "what did you change?"
	mi.CharLimit = 200
	// Style trio for the commit prompt:
	//   PromptStyle      → the "commit: " label on the left (pink/bold).
	//   TextStyle        → the typed text — bright white + bold so it
	//                       reads clearly even when the outer box's
	//                       style ends up "composing" badly with the
	//                       terminal's defaults (which is what was
	//                       making the input look blank earlier).
	//   PlaceholderStyle → the muted ghost text shown when empty.
	//   CursorStyle      → the blinking caret. Without an explicit
	//                       Foreground it falls back to terminal
	//                       default, which on some themes is invisible
	//                       against our dark background — so we
	//                       pin it to bright white + reverse, which
	//                       any terminal renders as a solid block.
	mi.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	mi.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true)
	mi.PlaceholderStyle = lipgloss.NewStyle().Foreground(theme.ColorMuted).Italic(true)
	mi.Cursor.Style = lipgloss.NewStyle().Foreground(theme.ColorBright).Reverse(true)
	// Give the textinput a generous explicit width so the typed text
	// doesn't disappear past an invisible right edge. The actual
	// commit message can be 200 chars (CharLimit), but only ~64 are
	// visible at once which is comfortable on every terminal we ship
	// to. The input scrolls horizontally as the user types.
	mi.Width = 64

	v := &filesView{client: c, repo: repo, branch: branch, path: p, loading: true, commitMsg: mi}
	v.keys.Open = key.NewBinding(key.WithKeys("enter"), key.WithHelp("⏎", "open / enter dir"))
	v.keys.Edit = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit in $EDITOR"))
	v.keys.Log = key.NewBinding(key.WithKeys("L"), key.WithHelp("L", "commit history"))
	v.keys.Up = key.NewBinding(key.WithKeys("u", "left"), key.WithHelp("u", "parent dir"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh"))
	v.tbl = newStyledTable(fileCols(), nil, 10)
	return v
}

func (v *filesView) Title() string {
	p := v.path
	if p == "" {
		p = "/"
	}
	return "Files · " + v.repo.Name + ":" + v.branch + " " + p
}

func (v *filesView) Init() tea.Cmd { return v.load() }

func (v *filesView) load() tea.Cmd {
	repoID := v.repo.ID
	branch := v.branch
	p := v.path
	return func() tea.Msg {
		// recursionLevel must be camelCase ("oneLevel"), not PascalCase —
		// Azure DevOps silently falls back to "none" otherwise, returning
		// just the scope item which our filter then drops.
		items, err := v.client.ListItems(bg(), repoID, branch, p, "oneLevel")
		if err != nil {
			return errMsg{err}
		}
		return itemsLoadedMsg{repoID: repoID, branch: branch, path: p, items: items}
	}
}

func (v *filesView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case itemsLoadedMsg:
		if msg.repoID != v.repo.ID || msg.branch != v.branch || msg.path != v.path {
			return v, nil
		}
		v.items = msg.items
		// Filter out the directory entry itself.
		filtered := v.items[:0]
		for _, it := range v.items {
			if it.Path != v.path {
				filtered = append(filtered, it)
			}
		}
		v.items = filtered
		sort.SliceStable(v.items, func(i, j int) bool {
			if v.items[i].IsFolder != v.items[j].IsFolder {
				return v.items[i].IsFolder
			}
			return v.items[i].Path < v.items[j].Path
		})
		rows := make([]table.Row, 0, len(v.items))
		for _, it := range v.items {
			// IMPORTANT: keep cell content plain (no ANSI escapes).
			// bubbles/table v0.18 feeds every cell value through
			// runewidth.Truncate, which is not ANSI-aware. Embedded
			// escapes get sliced mid-sequence and leak fragments like
			// "0m" or "0;0" into the rendered output (the "weird 00
			// characters" the user was seeing). They also break the
			// row-level Selected style because lipgloss can't compose
			// a Background over a string that already contains a
			// reset code. We mark folders with a trailing slash and
			// surface the type via the dedicated TYPE column instead.
			name := path.Base(it.Path)
			t := "file"
			size := humanBytes(it.Size)
			if it.IsFolder {
				name = name + "/"
				t = "dir"
				// Folders don't have a meaningful size in the items API
				// — Azure returns 0, which rendered as "0 B" was
				// distracting; show a plain ASCII dash instead. We
				// avoid the typographic em-dash here on purpose: some
				// terminal+font combos render it as the U+FFFD
				// replacement glyph (the "hexagon with ?" the user
				// was seeing).
				size = "-"
			}
			rows = append(rows, table.Row{name, t, size})
		}
		v.tbl.SetRows(rows)
		v.loading = false
		return v, nil

	case fileReadyForPagerMsg:
		// Fetched a file's contents → hand off to $PAGER.
		return v, runFilePager(msg.tmpPath, msg.name)

	case editStartMsg:
		return v, runEditor(msg)

	case editFinishedMsg:
		// $EDITOR exited. If the file changed, queue a commit prompt.
		if msg.err != nil {
			return v, func() tea.Msg { return errMsg{msg.err} }
		}
		if msg.newContent == msg.oldContent {
			return v, func() tea.Msg { return toast("no changes — not committed") }
		}
		v.commitPending = &pendingCommit{
			path:       msg.path,
			newContent: msg.newContent,
			oldContent: msg.oldContent,
			baseSHA:    msg.baseSHA,
			changeType: "edit",
		}
		// Start the input empty so the user can type their own message
		// from the very first keystroke. The would-be default ("update
		// <path>") is shown as placeholder text — if you press ⏎ on an
		// empty input, the enter-handler below falls back to it.
		v.commitMsg.SetValue("")
		v.commitMsg.Placeholder = "update " + msg.path
		v.commitMsg.Focus()
		return v, textinput.Blink

	case fileCommittedMsg:
		if msg.repoID != v.repo.ID {
			return v, nil
		}
		v.commitPending = nil
		v.commitMsg.Blur()
		v.commitMsg.SetValue("")
		// Refresh the listing — file might be new and the preview the
		// updated content.
		return v, tea.Batch(
			func() tea.Msg { return toast("Committed " + msg.path + " on " + msg.branch) },
			v.load(),
		)

	case tea.KeyMsg:
		// commit-message prompt absorbs keys until enter/esc
		if v.commitPending != nil {
			switch msg.String() {
			case "esc":
				v.commitPending = nil
				v.commitMsg.Blur()
				v.commitMsg.SetValue("")
				return v, func() tea.Msg { return toast("commit canceled — changes discarded") }
			case "enter":
				message := strings.TrimSpace(v.commitMsg.Value())
				if message == "" {
					message = "update " + v.commitPending.path
				}
				pc := v.commitPending
				cl := v.client
				repoID := v.repo.ID
				branch := v.branch
				return v, func() tea.Msg {
					if err := cl.CommitFile(bg(), repoID, branch, pc.path, pc.newContent, pc.baseSHA, message, pc.changeType); err != nil {
						return errMsg{err}
					}
					return fileCommittedMsg{repoID: repoID, branch: branch, path: pc.path}
				}
			}
			var c tea.Cmd
			v.commitMsg, c = v.commitMsg.Update(msg)
			return v, c
		}

		switch {
		case key.Matches(msg, v.keys.Up):
			if v.path != "/" && v.path != "" {
				parent := path.Dir(v.path)
				if parent == "." {
					parent = "/"
				}
				v.path = parent
				v.loading = true
				return v, v.load()
			}
		case key.Matches(msg, v.keys.Refresh):
			v.loading = true
			return v, v.load()
		case key.Matches(msg, v.keys.Log):
			repo := v.repo
			branch := v.branch
			cl := v.client
			return v, func() tea.Msg {
				return pushViewMsg{v: newCommitsView(cl, repo, branch)}
			}
		case key.Matches(msg, v.keys.Edit):
			it := v.selected()
			if it == nil || it.IsFolder {
				return v, nil
			}
			return v, v.beginEdit(*it)
		case key.Matches(msg, v.keys.Open):
			it := v.selected()
			if it == nil {
				return v, nil
			}
			if it.IsFolder {
				v.path = it.Path
				v.loading = true
				return v, v.load()
			}
			// Open the file in $PAGER (less -R by default). Same UX
			// as logs and commit diffs — the user gets /, n/N, g/G,
			// page up/down for free instead of us re-implementing a
			// scroll widget. The file is normalized to LF and written
			// to a tempfile in fetchFileForPager.
			return v, fetchFileForPager(v.client, v.repo.ID, v.branch, it.Path)
		}
	}
	// Fast-scroll keys (J/K, shift+arrows) jump 5 rows at a time.
	// Falls through to the regular table update for everything else.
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

func (v *filesView) selected() *api.GitItem {
	row := v.tbl.SelectedRow()
	if row == nil {
		return nil
	}
	// stripANSI is kept for defensive reasons (the row may still get
	// styled by the selection wrap) but rows are now plain text with
	// a trailing slash on folders — strip the slash to match Path.
	name := strings.TrimSuffix(stripANSI(row[0]), "/")
	for i := range v.items {
		if path.Base(v.items[i].Path) == name {
			return &v.items[i]
		}
	}
	return nil
}

func (v *filesView) View(w, h int) string {
	// Single-pane list, same as repos/branches/commits — keeps the
	// look consistent across screens and avoids the multi-style
	// composition that broke selection+color in the old split layout.
	tableW, colSum := tableLayout(w, 3)
	v.tbl.SetColumns(fileColsForWidth(colSum))
	v.tbl.SetWidth(tableW)
	// Reserve room for the crumb (1) + header summary (1) + table
	// border (1). When the commit prompt is up, also reserve 6 lines
	// for its rounded box (border ×2 + 3 content lines + spacing) so
	// the prompt is always on-screen and the user never loses it.
	tableHeight := h - 3
	if v.commitPending != nil {
		tableHeight -= 6
	}
	if tableHeight < 3 {
		tableHeight = 3
	}
	v.tbl.SetHeight(tableHeight)

	header := lipgloss.NewStyle().Foreground(theme.ColorMuted).
		Render(headerSummary("items", len(v.items), v.tbl.Cursor()))

	// Path breadcrumb above the table so it's always clear where you
	// are inside the repo without having to scan the title bar.
	crumb := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).
		Render(v.repo.Name+":"+v.branch) +
		lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("  "+v.path)

	if v.loading && len(v.items) == 0 {
		return padView(lipgloss.JoinVertical(lipgloss.Left,
			crumb, header, theme.Faint.Render("loading items…")), w)
	}

	body := lipgloss.JoinVertical(lipgloss.Left, crumb, header, v.tbl.View())

	// Inline commit-message prompt after $EDITOR exited with changes.
	// Earlier this was rendered inside a RoundedBorder lipgloss box —
	// but that outer Render() turned out to drop the textinput's own
	// foreground codes when composing, so the typed text appeared in
	// the terminal's default colour against a dark background and was
	// hard or impossible to see. Rendering each line directly,
	// without a wrapping outer style, keeps every inner ANSI sequence
	// intact and the typed text shows up loud and clear.
	if v.commitPending != nil {
		sep := lipgloss.NewStyle().Foreground(theme.ColorPrimary).
			Render(strings.Repeat("─", tableW))
		title := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true).
			Render("● Commit " + v.commitPending.path + " on " + v.branch)
		hint := lipgloss.NewStyle().Foreground(theme.ColorMuted).
			Render("⏎ confirma (vazio usa a sugestão) · esc descarta as mudanças")
		body = lipgloss.JoinVertical(lipgloss.Left,
			body, "",
			sep,
			title,
			v.commitMsg.View(),
			hint,
		)
	}

	return padView(body, w)
}

func (v *filesView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Open, v.keys.Edit, v.keys.Log, v.keys.Up, v.keys.Refresh}
}
func (v *filesView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Open, v.keys.Edit, v.keys.Log, v.keys.Up, v.keys.Refresh}}
}
func (v *filesView) Absorbing() bool { return v.commitPending != nil }

// fileReadyForPagerMsg is delivered after a repo file has been fetched
// and written to a tempfile, ready to be opened in $PAGER.
type fileReadyForPagerMsg struct {
	tmpPath string
	name    string
}

// fetchFileForPager downloads the file from Azure DevOps, normalizes
// line endings (so the pager doesn't show stray ^M), writes it to a
// tempfile and returns a message that triggers the pager exec.
func fetchFileForPager(c *api.Client, repoID, branch, p string) tea.Cmd {
	return func() tea.Msg {
		text, err := c.GetFile(bg(), repoID, branch, p)
		if err != nil {
			return errMsg{fmt.Errorf("read %s: %w", p, err)}
		}
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "")
		tmp, err := os.CreateTemp("", "azdo-file-*"+filepathExt(p))
		if err != nil {
			return errMsg{err}
		}
		if _, err := tmp.WriteString(text); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
			return errMsg{err}
		}
		_ = tmp.Close()
		return fileReadyForPagerMsg{tmpPath: tmp.Name(), name: p}
	}
}

// runFilePager suspends the TUI, opens the tempfile in $PAGER, and
// cleans the file up when the pager exits. Same shape as runPager
// (logs) and runDiffPager (commit diffs).
func runFilePager(tmpPath, name string) tea.Cmd {
	pager, args := resolvePager(tmpPath)
	cmd := exec.Command(pager, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		_ = os.Remove(tmpPath)
		if err != nil {
			return errMsg{fmt.Errorf("pager: %w", err)}
		}
		return toast("closed " + name)
	})
}

// editFinishedMsg is published after the user's $EDITOR exits. We use
// it to detect changes and queue a commit-message prompt.
type editFinishedMsg struct {
	path       string
	oldContent string
	newContent string
	baseSHA    string
	err        error
}

// beginEdit downloads the file, looks up the current branch SHA,
// writes the file to a tempfile, and opens it in $EDITOR (default
// vim). When the editor exits we deliver an editFinishedMsg.
func (v *filesView) beginEdit(it api.GitItem) tea.Cmd {
	repoID := v.repo.ID
	branch := v.branch
	path := it.Path
	cl := v.client

	// Two-step: first fetch content + branch sha; then exec the editor.
	return tea.Sequence(
		func() tea.Msg {
			content, err := cl.GetFile(bg(), repoID, branch, path)
			if err != nil {
				return errMsg{fmt.Errorf("read %s: %w", path, err)}
			}
			ref, err := cl.GetBranch(bg(), repoID, branch)
			if err != nil {
				return errMsg{fmt.Errorf("resolve branch %s: %w", branch, err)}
			}
			tmp, err := os.CreateTemp("", "azdo-edit-*"+filepathExt(path))
			if err != nil {
				return errMsg{err}
			}
			if _, err := tmp.WriteString(content); err != nil {
				_ = tmp.Close()
				_ = os.Remove(tmp.Name())
				return errMsg{err}
			}
			_ = tmp.Close()
			return editStartMsg{
				tmpPath:    tmp.Name(),
				path:       path,
				oldContent: content,
				baseSHA:    ref.ObjectID,
			}
		},
	)
}

// filepathExt returns a path extension (".go", ".md", etc.) so $EDITOR
// gets syntax highlighting. Empty string when none.
func filepathExt(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			break
		}
		if p[i] == '.' {
			return p[i:]
		}
	}
	return ""
}

// editStartMsg is fired by beginEdit once the file has been
// downloaded and is ready to be opened in $EDITOR.
type editStartMsg struct {
	tmpPath    string
	path       string
	oldContent string
	baseSHA    string
}

// runEditor opens tmpPath in $EDITOR via tea.ExecProcess. When the
// editor exits we read the file again and emit editFinishedMsg.
//
// For vim-family editors (vi/vim/nvim/view/gvim) we pre-arm "set
// number" via -c so the buffer opens with line numbers already on —
// equivalent to the user manually typing ":set nu" after entering.
// Anything else (nano, emacs, code, …) is launched unmodified.
func runEditor(m editStartMsg) tea.Cmd {
	editor := strings.TrimSpace(os.Getenv("EDITOR"))
	if editor == "" {
		editor = "vim"
	}
	parts := strings.Fields(editor)
	bin := parts[0]
	args := append([]string{}, parts[1:]...)
	if isVimFamily(bin) {
		// -c runs an ex command after the file is loaded. Quoting isn't
		// needed here because exec.Command passes each arg as a separate
		// argv slot (no shell interpolation).
		args = append(args, "-c", "set number")
	}
	args = append(args, m.tmpPath)
	cmd := exec.Command(bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		defer os.Remove(m.tmpPath)
		if err != nil {
			return editFinishedMsg{path: m.path, err: fmt.Errorf("editor %s: %w", bin, err)}
		}
		raw, readErr := os.ReadFile(m.tmpPath)
		if readErr != nil {
			return editFinishedMsg{path: m.path, err: readErr}
		}
		return editFinishedMsg{
			path:       m.path,
			oldContent: m.oldContent,
			newContent: string(raw),
			baseSHA:    m.baseSHA,
		}
	})
}

// isVimFamily reports whether the given editor binary is a vi
// derivative — we use it to decide whether passing -c "set number" is
// safe. The match is on the basename and is case-insensitive so
// "/usr/bin/Vim" or "C:\\Program Files\\Neovim\\bin\\nvim.exe" still
// register correctly. Anything that isn't a vim recognises -c, but
// running it against nano or emacs would error out, so we keep the
// list explicit.
func isVimFamily(bin string) bool {
	// strip directory + extension (".exe" on windows)
	name := bin
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[:i]
	}
	switch strings.ToLower(name) {
	case "vi", "vim", "nvim", "view", "gvim", "mvim":
		return true
	}
	return false
}

func fileCols() []table.Column { return fileColsForWidth(60) }

// fileColsForWidth distributes width inside the given budget.
//	TYPE(6) + SIZE(12) + NAME(rest) == budget
func fileColsForWidth(budget int) []table.Column {
	tW := 6
	sW := 12
	nW := budget - tW - sW
	if nW < 16 {
		nW = 16
	}
	return []table.Column{
		{Title: "NAME", Width: nW},
		{Title: "TYPE", Width: tW},
		{Title: "SIZE", Width: sW},
	}
}

// stripANSI removes lipgloss color codes — naive: drops any text
// between ESC[ and the next 'm'.
func stripANSI(s string) string {
	var b strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		if !in && s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			in = true
			i++
			continue
		}
		if in {
			if s[i] == 'm' {
				in = false
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
