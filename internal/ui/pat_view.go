package ui

import (
	"fmt"
	"strconv"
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

// patView is the in-TUI PAT management screen reached via `:pat`. It
// has two modes:
//
//   - "create" (default) — full form: display name, validity (days,
//     default 60), all-orgs toggle, scope checklist. ⏎ on the submit
//     line calls POST /_apis/tokens/pats on the current PAT's behalf
//     (requires the current PAT to carry the vso.tokens scope) and
//     persists + hot-swaps the new token.
//
//   - "paste" — for when you don't have vso.tokens on the current
//     token yet: just an input field where the user pastes a PAT
//     they created in the browser.
//
// Tab/Shift+Tab moves between fields; space toggles bools and scope
// checkboxes; ⏎ on the [Create PAT] / [Save] line submits. `p`
// flips between create + paste modes (key isn't grabbed while a
// text-field has focus, so typing letters in the name field works
// normally).
type patView struct {
	cfg    *config.Config
	client *api.Client

	mode string // "create" | "paste"

	// create-mode form fields
	nameInput textinput.Model
	daysInput textinput.Model
	allOrgs   bool
	scopes    []scopeChoice
	focus     int // index into focusable() — see fieldKind enum below

	// paste-mode field
	pasteInput textinput.Model

	// async state
	busy    bool
	err     string
	success string // shows the new token's authorization id + valid-to on success

	keys struct {
		Submit    key.Binding
		Cancel    key.Binding
		Next      key.Binding
		Prev      key.Binding
		Toggle    key.Binding
		SwapMode  key.Binding
	}
}

// scopeChoice mirrors api.ScopeChoice but adds the picked state.
type scopeChoice struct {
	Key         string
	Label       string
	Description string
	Picked      bool
}

// focus indices for create mode. Order = navigation order with Tab.
const (
	focusName = iota
	focusDays
	focusAllOrgs
	focusScopesStart // scopes occupy focusScopesStart .. focusScopesStart+len(scopes)-1
)

func newPATView(cfg *config.Config, client *api.Client) *patView {
	v := &patView{
		cfg:    cfg,
		client: client,
		mode:   "create",
	}

	// Display name input — default = "azdo-tui-YYYY-MM-DD" so each
	// fresh run produces a sensible distinct label without the user
	// having to think about naming.
	name := textinput.New()
	name.Prompt = ""
	name.CharLimit = 64
	name.Width = 32
	name.SetValue("azdo-tui-" + time.Now().Format("2006-01-02"))
	name.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	name.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true)
	name.PlaceholderStyle = lipgloss.NewStyle().Foreground(theme.ColorMuted).Italic(true)
	name.Cursor.Style = lipgloss.NewStyle().Foreground(theme.ColorBright).Reverse(true)
	name.Focus()
	v.nameInput = name

	// Validity input — default 60 days.
	days := textinput.New()
	days.Prompt = ""
	days.CharLimit = 4
	days.Width = 6
	days.SetValue("60")
	days.PromptStyle = name.PromptStyle
	days.TextStyle = name.TextStyle
	days.PlaceholderStyle = name.PlaceholderStyle
	days.Cursor.Style = name.Cursor.Style
	v.daysInput = days

	// Paste input — masked.
	paste := textinput.New()
	paste.Prompt = "PAT: "
	paste.Placeholder = "paste an existing token…"
	paste.CharLimit = 200
	paste.Width = 60
	paste.EchoMode = textinput.EchoPassword
	paste.EchoCharacter = '•'
	paste.PromptStyle = name.PromptStyle
	paste.TextStyle = name.TextStyle
	paste.PlaceholderStyle = name.PlaceholderStyle
	paste.Cursor.Style = name.Cursor.Style
	v.pasteInput = paste

	// Seed scope checklist from the curated list in the API package.
	for _, s := range api.CuratedScopes() {
		v.scopes = append(v.scopes, scopeChoice{
			Key:         s.Key,
			Label:       s.Label,
			Description: s.Description,
			Picked:      s.Recommended,
		})
	}

	v.focus = focusName

	v.keys.Submit = key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "create PAT"))
	v.keys.Cancel = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))
	v.keys.Next = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field"))
	v.keys.Prev = key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("⇧tab", "prev"))
	v.keys.Toggle = key.NewBinding(key.WithKeys(" "), key.WithHelp("␣", "toggle"))
	v.keys.SwapMode = key.NewBinding(key.WithKeys("ctrl+p"), key.WithHelp("ctrl+p", "paste mode"))

	return v
}

func (v *patView) Title() string {
	if v.mode == "paste" {
		return "PAT · paste existing"
	}
	return "PAT · create new"
}

func (v *patView) Init() tea.Cmd { return textinput.Blink }

// patCreatedMsg carries the API result of a successful POST /_apis/tokens/pats.
type patCreatedMsg struct {
	token *api.PATToken
}

// patCreateErrMsg carries a failed creation so we can show a clear
// in-form error instead of bubbling up to the global error line.
type patCreateErrMsg struct {
	err error
}

func (v *patView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case patCreatedMsg:
		v.busy = false
		// Persist + swap. SetActivePAT updates the *active org's* PAT
		// in cfg.Orgs and syncs the legacy mirror; just setting
		// v.cfg.PAT directly would be reverted by Save()'s
		// syncFromActive call.
		v.cfg.SetActivePAT(msg.token.Token)
		if err := config.Save(v.cfg); err != nil {
			v.err = "saved the token but couldn't write config: " + err.Error()
			return v, nil
		}
		v.client.SetPAT(msg.token.Token)
		v.success = fmt.Sprintf("✓ %q created · valid until %s",
			msg.token.DisplayName, msg.token.ValidTo.Format("2006-01-02"))
		// Brief delay before popping, so the user sees the confirmation.
		return v, tea.Batch(
			func() tea.Msg { return toast("New PAT saved · client reloaded") },
			tea.Tick(900*time.Millisecond, func(time.Time) tea.Msg { return popViewMsg{} }),
		)

	case patCreateErrMsg:
		v.busy = false
		v.err = msg.err.Error()
		return v, nil

	case tea.KeyMsg:
		if v.busy {
			return v, nil
		}
		return v.handleKey(msg)
	}
	return v, nil
}

// handleKey dispatches keyboard input to the right field. Sticky
// behaviour: text fields get keystrokes routed to them via textinput,
// while structural keys (tab/shift+tab/esc/ctrl+s/ctrl+p) are always
// caught at the view level regardless of focus.
func (v *patView) handleKey(msg tea.KeyMsg) (view, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return v, func() tea.Msg { return popViewMsg{} }

	case "ctrl+p":
		// Flip mode. We don't reset state — if the user creates a
		// form then switches to paste, they can switch back and
		// pick up where they left off.
		if v.mode == "create" {
			v.mode = "paste"
			v.pasteInput.Focus()
			v.nameInput.Blur()
			v.daysInput.Blur()
		} else {
			v.mode = "create"
			v.pasteInput.Blur()
			v.refocus()
		}
		v.err = ""
		v.success = ""
		return v, textinput.Blink
	}

	if v.mode == "paste" {
		return v.handlePasteKey(msg)
	}
	return v.handleCreateKey(msg)
}

func (v *patView) handlePasteKey(msg tea.KeyMsg) (view, tea.Cmd) {
	if msg.String() == "enter" {
		val := strings.TrimSpace(v.pasteInput.Value())
		if val == "" {
			v.err = "paste a token first"
			return v, nil
		}
		// Update the *active org's* PAT (and the legacy mirror) via
		// the multi-org helper — otherwise Save's syncFromActive
		// would overwrite the legacy field with the stale org PAT.
		v.cfg.SetActivePAT(val)
		if err := config.Save(v.cfg); err != nil {
			v.err = "save: " + err.Error()
			return v, nil
		}
		v.client.SetPAT(val)
		v.err = ""
		return v, tea.Batch(
			func() tea.Msg { return toast("PAT saved · client reloaded") },
			func() tea.Msg { return popViewMsg{} },
		)
	}
	var c tea.Cmd
	v.pasteInput, c = v.pasteInput.Update(msg)
	return v, c
}

func (v *patView) handleCreateKey(msg tea.KeyMsg) (view, tea.Cmd) {
	switch msg.String() {
	case "tab":
		v.focus = (v.focus + 1) % v.totalFocusable()
		v.refocus()
		return v, textinput.Blink

	case "shift+tab":
		v.focus = (v.focus - 1 + v.totalFocusable()) % v.totalFocusable()
		v.refocus()
		return v, textinput.Blink

	case "ctrl+s":
		return v.submitCreate()
	}

	// Field-specific input handling.
	switch v.focus {
	case focusName:
		var c tea.Cmd
		v.nameInput, c = v.nameInput.Update(msg)
		return v, c

	case focusDays:
		// Only allow digits in the validity field so the API call
		// can parse the value as an int without surprises.
		if msg.Type == tea.KeyRunes && len(msg.Runes) == 1 {
			r := msg.Runes[0]
			if r < '0' || r > '9' {
				return v, nil
			}
		}
		var c tea.Cmd
		v.daysInput, c = v.daysInput.Update(msg)
		return v, c

	case focusAllOrgs:
		if msg.String() == " " {
			v.allOrgs = !v.allOrgs
		}
		return v, nil
	}

	// Scopes: focus is focusScopesStart..+len(scopes)-1.
	if v.focus >= focusScopesStart && v.focus < focusScopesStart+len(v.scopes) {
		if msg.String() == " " {
			i := v.focus - focusScopesStart
			v.scopes[i].Picked = !v.scopes[i].Picked
		}
		return v, nil
	}

	return v, nil
}

// totalFocusable is the number of focusable items in the form
// (everything before scopes + each scope checkbox).
func (v *patView) totalFocusable() int {
	return focusScopesStart + len(v.scopes)
}

// refocus syncs the textinput Focus state with v.focus. Called after
// any change to v.focus.
func (v *patView) refocus() {
	v.nameInput.Blur()
	v.daysInput.Blur()
	switch v.focus {
	case focusName:
		v.nameInput.Focus()
	case focusDays:
		v.daysInput.Focus()
	}
}

func (v *patView) submitCreate() (view, tea.Cmd) {
	name := strings.TrimSpace(v.nameInput.Value())
	if name == "" {
		v.err = "display name is required"
		v.focus = focusName
		v.refocus()
		return v, nil
	}
	days, err := strconv.Atoi(strings.TrimSpace(v.daysInput.Value()))
	if err != nil || days <= 0 {
		v.err = "validity must be a positive integer (days)"
		v.focus = focusDays
		v.refocus()
		return v, nil
	}
	var scopes []string
	for _, s := range v.scopes {
		if s.Picked {
			scopes = append(scopes, s.Key)
		}
	}
	if len(scopes) == 0 {
		v.err = "pick at least one scope (space toggles the checkboxes)"
		v.focus = focusScopesStart
		return v, nil
	}

	v.err = ""
	v.busy = true

	in := api.CreatePATInput{
		DisplayName: name,
		Scopes:      scopes,
		ValidDays:   days,
		AllOrgs:     v.allOrgs,
	}
	cl := v.client
	return v, func() tea.Msg {
		tok, err := cl.CreatePAT(bg(), in)
		if err != nil {
			return patCreateErrMsg{err: err}
		}
		return patCreatedMsg{token: tok}
	}
}

func (v *patView) View(w, h int) string {
	primary := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.ColorMuted)
	bright := lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true)

	var lines []string

	switch v.mode {
	case "paste":
		lines = v.viewPaste(primary, muted, bright)
	default:
		lines = v.viewCreate(primary, muted, bright)
	}

	if v.err != "" {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(theme.ColorError).Render("✗ "+v.err))
	}
	if v.success != "" {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(theme.ColorSuccess).Bold(true).Render(v.success))
	}
	if v.busy {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(theme.ColorPrimary).Italic(true).
				Render("⏳ talking to Azure DevOps…"))
	}

	hint := muted.Render(v.hintLine())
	lines = append(lines, "", hint)

	return padView(strings.Join(lines, "\n"), w)
}

func (v *patView) hintLine() string {
	if v.mode == "paste" {
		return "⏎ save · esc cancel · ctrl+p switch to create-mode"
	}
	return "ctrl+s create · tab next · ⇧tab prev · ␣ toggle · ctrl+p paste mode · esc cancel"
}

func (v *patView) viewCreate(primary, muted, bright lipgloss.Style) []string {
	// focusMark prepends a pink "▸ " cursor when this row is focused.
	// We intentionally only style the marker, never the label itself —
	// wrapping the whole row in a coloured style would compose over
	// the textinput's own colours and dim the typed text. The marker
	// alone is enough to tell the user where they are.
	focusMark := func(idx int, label string) string {
		if idx == v.focus {
			return lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("▸ ") + label
		}
		return "  " + label
	}

	lines := []string{
		primary.Render("Create a new Personal Access Token"),
		muted.Render(fmt.Sprintf("  org: %s · saves to %s",
			v.cfg.Organization, configPathOr("$XDG_CONFIG_HOME/azdo/config.yaml"))),
		"",
		focusMark(focusName, bright.Render("Display name")+"  "+v.nameInput.View()),
		focusMark(focusDays, bright.Render("Validity    ")+"  "+v.daysInput.View()+
			muted.Render("  days (default 60 · max ~tenant policy)")),
		focusMark(focusAllOrgs, bright.Render("All orgs    ")+"  "+
			checkbox(v.allOrgs, v.focus == focusAllOrgs)+
			muted.Render("  off = only ")+v.cfg.Organization),
		"",
		bright.Render("Scopes ")+muted.Render("(space toggles · ▸ = focused row):"),
	}

	// One row per scope: marker + checkbox + friendly label + the
	// scope key + a one-line description. Keeping each scope on a
	// single line makes Tab navigation predictable (focus moves by
	// one row at a time) and means the form fits on most terminals
	// without scrolling.
	for i, s := range v.scopes {
		idx := focusScopesStart + i
		marker := "  "
		if idx == v.focus {
			marker = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("▸ ")
		}
		row := marker + checkbox(s.Picked, idx == v.focus) + " " +
			primary.Render(padRightVisible(s.Label, 22)) + " " +
			muted.Render(s.Key+" · "+s.Description)
		lines = append(lines, row)
	}

	return lines
}

func (v *patView) viewPaste(primary, muted, bright lipgloss.Style) []string {
	return []string{
		primary.Render("Paste an existing Personal Access Token"),
		"",
		bright.Render("Create one in the browser at:"),
		"  " + lipgloss.NewStyle().Foreground(theme.ColorAccent).Render(
			config.PATCreateURL(v.cfg.Organization)),
		"",
		bright.Render("Tick at least these scopes:"),
		"  · " + muted.Render("Build (read & execute)         ") + "vso.build_execute",
		"  · " + muted.Render("Code (read, write, status)     ") + "vso.code_write + vso.code_status",
		"  · " + muted.Render("Release (read, write, execute) ") + "vso.release_execute",
		"  · " + muted.Render("Project & team (read)          ") + "vso.project",
		"  · " + muted.Render("Tokens (read & manage)         ") + "vso.tokens  " +
			lipgloss.NewStyle().Foreground(theme.ColorWarning).Italic(true).Render(
				"(also tick this to use create-mode later)"),
		"",
		v.pasteInput.View(),
	}
}

// checkbox returns the styled "[x]" or "[ ]" glyph, with the bracket
// painted differently when the row is focused so the cursor position
// is unmistakable.
func checkbox(on, focused bool) string {
	mark := " "
	if on {
		mark = "x"
	}
	if focused {
		return lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("[" + mark + "]")
	}
	if on {
		return lipgloss.NewStyle().Foreground(theme.ColorSuccess).Render("[" + mark + "]")
	}
	return lipgloss.NewStyle().Foreground(theme.ColorMuted).Render("[" + mark + "]")
}

// padRightVisible pads s with spaces on the right to reach `n`
// printable columns. We can't use fmt's %-*s because lipgloss-styled
// strings contain ANSI escapes that fmt counts as visible width.
func padRightVisible(s string, n int) string {
	w := lipgloss.Width(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

func (v *patView) ShortHelp() []key.Binding {
	if v.mode == "paste" {
		return []key.Binding{v.keys.Submit, v.keys.SwapMode, v.keys.Cancel}
	}
	return []key.Binding{v.keys.Submit, v.keys.Next, v.keys.Prev, v.keys.Toggle, v.keys.SwapMode, v.keys.Cancel}
}

func (v *patView) FullHelp() [][]key.Binding {
	return [][]key.Binding{v.ShortHelp()}
}

// Absorbing keeps the global hotkeys from firing while the user is
// inside the PAT form — / digits / "q" are all valid inputs in the
// name field or inside a pasted token.
func (v *patView) Absorbing() bool { return true }

// configPathOr returns the resolved config path, or a fallback if it
// can't be determined (e.g. in tests with no HOME).
func configPathOr(fallback string) string {
	if p, err := config.Path(); err == nil {
		return p
	}
	return fallback
}
