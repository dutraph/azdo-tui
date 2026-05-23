package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// pipelineRunView is the "run pipeline with options" form pushed when
// the user presses `n` on a pipeline. We:
//
//  1. Fetch the pipeline's configuration to find its YAML path + repo.
//  2. Fetch the YAML file and parse the top-level `parameters:` and
//     `stages:` declarations.
//  3. Show a form: branch (text), one row per parameter (text input
//     with the YAML default as placeholder; for choice-style params
//     the values are cycled via space), one row per stage (checkbox,
//     all checked by default so the run does what it normally would).
//  4. ctrl+s sends the request via QueueRunWithOptions; esc cancels.
//
// If the YAML can't be fetched (perhaps the user lacks code:read on
// that repo) the form still lets you queue a run with just a branch
// override + raw key=value parameters typed in.
type pipelineRunView struct {
	client   *api.Client
	pipeline api.Pipeline

	// resolved during Init via fetchPipelineSpec
	loaded       bool
	spec         *pipelineSpec
	branch       string // pipeline's default branch (placeholder for the branch input)
	branchHint   string
	loadErr      string

	// form fields
	branchInput textinput.Model
	paramInputs []textinput.Model // one per spec.Parameters
	paramValues []string          // last-typed values (used for choice cycling)
	stageOn     []bool            // one per spec.Stages

	// focus model — same idea as the PAT view
	focus int

	busy bool
	err  string

	keys struct {
		Submit key.Binding
		Cancel key.Binding
		Next   key.Binding
		Prev   key.Binding
		Toggle key.Binding
	}
}

// pipelineSpecLoadedMsg carries the result of fetching + parsing the
// pipeline's YAML. Always emitted, even on error — the form just
// becomes more limited.
type pipelineSpecLoadedMsg struct {
	spec    *pipelineSpec
	branch  string
	err     error
	loadErr string // user-visible explanation if YAML wasn't reachable
}

// runQueuedMsg is emitted after a successful QueueRunWithOptions.
type runQueuedMsg struct {
	pipelineName string
	runID        int
}

func newPipelineRunView(c *api.Client, p api.Pipeline) *pipelineRunView {
	style := func(in textinput.Model) textinput.Model {
		in.Prompt = ""
		in.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
		in.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true)
		in.PlaceholderStyle = lipgloss.NewStyle().Foreground(theme.ColorMuted).Italic(true)
		in.Cursor.Style = lipgloss.NewStyle().Foreground(theme.ColorBright).Reverse(true)
		return in
	}

	branchI := style(textinput.New())
	branchI.CharLimit = 100
	branchI.Width = 32
	branchI.Placeholder = "main (or pipeline default)"
	branchI.Focus()

	v := &pipelineRunView{
		client:      c,
		pipeline:    p,
		branchInput: branchI,
	}
	v.keys.Submit = key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "queue run"))
	v.keys.Cancel = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))
	v.keys.Next = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field"))
	v.keys.Prev = key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("⇧tab", "prev"))
	v.keys.Toggle = key.NewBinding(key.WithKeys(" "), key.WithHelp("␣", "toggle / cycle"))
	return v
}

func (v *pipelineRunView) Title() string {
	return "Run pipeline · " + v.pipeline.Name
}

func (v *pipelineRunView) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, v.loadSpec())
}

func (v *pipelineRunView) loadSpec() tea.Cmd {
	cl := v.client
	pipelineID := v.pipeline.ID
	return func() tea.Msg {
		cfg, err := cl.GetPipeline(bg(), pipelineID)
		if err != nil {
			return pipelineSpecLoadedMsg{
				loadErr: "couldn't fetch pipeline config: " + err.Error(),
			}
		}
		if cfg.Configuration.Type != "yaml" && cfg.Configuration.Type != "yamlNoCi" {
			return pipelineSpecLoadedMsg{
				loadErr: "not a YAML pipeline (" + cfg.Configuration.Type + ") — only branch override is available",
			}
		}
		branch := strings.TrimPrefix(cfg.Configuration.Branch, "refs/heads/")
		if branch == "" {
			repos, _ := cl.ListRepositories(bg())
			for _, r := range repos {
				if r.ID == cfg.Configuration.Repository.ID {
					branch = trimRef(r.DefaultBranch)
					break
				}
			}
		}
		if branch == "" {
			branch = "main"
		}
		yamlPath := cfg.Configuration.Path
		raw, err := cl.GetFile(bg(), cfg.Configuration.Repository.ID, branch, yamlPath)
		if err != nil {
			return pipelineSpecLoadedMsg{
				branch:  branch,
				loadErr: "couldn't read " + yamlPath + " on " + branch + " — falling back to free-form mode",
			}
		}
		spec, err := parsePipelineYAML(raw)
		if err != nil {
			return pipelineSpecLoadedMsg{
				branch:  branch,
				loadErr: "YAML parse error — falling back to free-form mode",
			}
		}
		return pipelineSpecLoadedMsg{spec: spec, branch: branch}
	}
}

func (v *pipelineRunView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case pipelineSpecLoadedMsg:
		v.loaded = true
		v.branch = msg.branch
		if msg.branch != "" && v.branchInput.Placeholder == "main (or pipeline default)" {
			v.branchInput.Placeholder = msg.branch
		}
		v.loadErr = msg.loadErr
		if msg.spec != nil {
			v.spec = msg.spec
			v.paramInputs = make([]textinput.Model, len(msg.spec.Parameters))
			v.paramValues = make([]string, len(msg.spec.Parameters))
			for i, p := range msg.spec.Parameters {
				inp := textinput.New()
				inp.Prompt = ""
				inp.CharLimit = 200
				inp.Width = 36
				inp.PromptStyle = v.branchInput.PromptStyle
				inp.TextStyle = v.branchInput.TextStyle
				inp.PlaceholderStyle = v.branchInput.PlaceholderStyle
				inp.Cursor.Style = v.branchInput.Cursor.Style
				ph := defaultParamValue(p.Default)
				inp.Placeholder = ph
				v.paramInputs[i] = inp
				v.paramValues[i] = ph
			}
			v.stageOn = make([]bool, len(msg.spec.Stages))
			for i := range v.stageOn {
				v.stageOn[i] = true
			}
		}
		return v, nil

	case runQueuedMsg:
		v.busy = false
		return v, tea.Batch(
			func() tea.Msg {
				return toast(fmt.Sprintf("Queued %s · run #%d", msg.pipelineName, msg.runID))
			},
			func() tea.Msg { return popViewMsg{} },
		)

	case errMsg:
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

func (v *pipelineRunView) handleKey(msg tea.KeyMsg) (view, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return v, func() tea.Msg { return popViewMsg{} }
	case "ctrl+s":
		return v.submit()
	case "tab":
		v.focus = (v.focus + 1) % v.totalFocusable()
		v.refocus()
		return v, textinput.Blink
	case "shift+tab":
		v.focus = (v.focus - 1 + v.totalFocusable()) % v.totalFocusable()
		v.refocus()
		return v, textinput.Blink
	}

	// Field-specific dispatch.
	switch {
	case v.focus == 0:
		var c tea.Cmd
		v.branchInput, c = v.branchInput.Update(msg)
		return v, c
	case v.isParamFocus():
		i := v.focus - 1
		if i < 0 || i >= len(v.paramInputs) {
			return v, nil
		}
		p := v.spec.Parameters[i]
		// For choice-style params (values: [...] in YAML), space
		// cycles through the allowed values instead of editing
		// freely. That stops the user from typing an invalid value
		// the API would reject.
		if len(p.Values) > 0 && msg.String() == " " {
			cur := strings.TrimSpace(v.paramInputs[i].Value())
			if cur == "" {
				cur = defaultParamValue(p.Default)
			}
			next := cycleNext(p.Values, cur)
			v.paramInputs[i].SetValue(next)
			v.paramInputs[i].CursorEnd()
			v.paramValues[i] = next
			return v, nil
		}
		var c tea.Cmd
		v.paramInputs[i], c = v.paramInputs[i].Update(msg)
		v.paramValues[i] = v.paramInputs[i].Value()
		return v, c
	case v.isStageFocus():
		i := v.focus - 1 - len(v.paramInputs)
		if i < 0 || i >= len(v.stageOn) {
			return v, nil
		}
		if msg.String() == " " {
			v.stageOn[i] = !v.stageOn[i]
		}
		return v, nil
	}
	return v, nil
}

func (v *pipelineRunView) totalFocusable() int {
	return 1 + len(v.paramInputs) + len(v.stageOn)
}

func (v *pipelineRunView) isParamFocus() bool {
	return v.focus >= 1 && v.focus < 1+len(v.paramInputs)
}

func (v *pipelineRunView) isStageFocus() bool {
	start := 1 + len(v.paramInputs)
	return v.focus >= start && v.focus < start+len(v.stageOn)
}

func (v *pipelineRunView) refocus() {
	v.branchInput.Blur()
	for i := range v.paramInputs {
		v.paramInputs[i].Blur()
	}
	switch {
	case v.focus == 0:
		v.branchInput.Focus()
	case v.isParamFocus():
		v.paramInputs[v.focus-1].Focus()
	}
}

func (v *pipelineRunView) submit() (view, tea.Cmd) {
	opts := api.QueueRunOptions{
		Branch:             strings.TrimSpace(v.branchInput.Value()),
		TemplateParameters: map[string]string{},
	}
	if v.spec != nil {
		for i, p := range v.spec.Parameters {
			val := strings.TrimSpace(v.paramInputs[i].Value())
			if val == "" {
				continue // empty = use pipeline default
			}
			opts.TemplateParameters[p.Name] = val
		}
		for i, on := range v.stageOn {
			if !on {
				opts.StagesToSkip = append(opts.StagesToSkip, v.spec.Stages[i].Stage)
			}
		}
	}

	v.busy = true
	v.err = ""
	cl := v.client
	pipelineID := v.pipeline.ID
	pipelineName := v.pipeline.Name
	return v, func() tea.Msg {
		run, err := cl.QueueRunWithOptions(bg(), pipelineID, opts)
		if err != nil {
			return errMsg{err}
		}
		return runQueuedMsg{pipelineName: pipelineName, runID: run.ID}
	}
}

func (v *pipelineRunView) View(w, h int) string {
	primary := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.ColorMuted)
	bright := lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true)

	var lines []string

	header := primary.Render("● Queue a new run") + "  " +
		bright.Render(v.pipeline.Name)
	lines = append(lines, header)
	if !v.loaded {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(theme.ColorPrimary).Italic(true).
				Render("⏳ fetching pipeline configuration…"))
		return padView(strings.Join(lines, "\n"), w)
	}
	if v.loadErr != "" {
		lines = append(lines, muted.Render("  "+v.loadErr))
	}

	marker := func(idx int) string {
		if idx == v.focus {
			return lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render("▸ ")
		}
		return "  "
	}

	// Branch row
	lines = append(lines, "",
		marker(0)+bright.Render(padRightVisible("Branch", 14))+" "+v.branchInput.View())

	// Parameters
	if v.spec != nil && len(v.spec.Parameters) > 0 {
		lines = append(lines, "", primary.Render("Parameters")+muted.Render(" (space cycles choice values · empty = pipeline default)"))
		for i, p := range v.spec.Parameters {
			idx := 1 + i
			label := p.Name
			if p.DisplayName != "" {
				label = p.DisplayName + " (" + p.Name + ")"
			}
			typeHint := p.Type
			if len(p.Values) > 0 {
				typeHint = "choice"
			}
			row := marker(idx) + bright.Render(padRightVisible(label, 24)) +
				" " + v.paramInputs[i].View() + "  " +
				muted.Render("["+typeHint+"]")
			if len(p.Values) > 0 {
				row += "  " + muted.Render("("+strings.Join(p.Values, " · ")+")")
			}
			lines = append(lines, row)
		}
	} else if v.spec != nil {
		lines = append(lines, "", muted.Render("  (this pipeline doesn't declare parameters)"))
	}

	// Stages
	if v.spec != nil && len(v.spec.Stages) > 0 {
		lines = append(lines, "", primary.Render("Stages")+muted.Render(" (space toggles · unchecked = skipped)"))
		for i, s := range v.spec.Stages {
			idx := 1 + len(v.paramInputs) + i
			row := marker(idx) + checkbox(v.stageOn[i], idx == v.focus) + " " +
				bright.Render(s.Stage)
			lines = append(lines, row)
		}
	} else if v.spec != nil {
		lines = append(lines, "", muted.Render("  (single-stage pipeline · nothing to skip)"))
	}

	if v.err != "" {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(theme.ColorError).Render("✗ "+v.err))
	}
	if v.busy {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(theme.ColorPrimary).Italic(true).
				Render("⏳ queueing the run…"))
	}

	lines = append(lines, "",
		muted.Render("ctrl+s queue · tab next · ⇧tab prev · ␣ toggle/cycle · esc cancel"))
	return padView(strings.Join(lines, "\n"), w)
}

func (v *pipelineRunView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Submit, v.keys.Next, v.keys.Prev, v.keys.Toggle, v.keys.Cancel}
}
func (v *pipelineRunView) FullHelp() [][]key.Binding {
	return [][]key.Binding{v.ShortHelp()}
}
func (v *pipelineRunView) Absorbing() bool { return true }

// cycleNext returns the next value in `values` after `current`,
// wrapping to the first if current isn't found (or is the last).
func cycleNext(values []string, current string) string {
	if len(values) == 0 {
		return current
	}
	for i, v := range values {
		if v == current {
			return values[(i+1)%len(values)]
		}
	}
	return values[0]
}
