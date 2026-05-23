package ui

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// pipelineEditView opens a pipeline's underlying YAML file in $EDITOR
// (vim by default — with `:set nu` pre-armed by isVimFamily) so the
// user can edit it inline. On save, a commit prompt overlay collects
// a message and we push the change back via CommitFile, same as the
// regular file editor in files_view.
//
// We resolve the repo + path + branch from the pipeline's
// configuration. For yamlNoCi / classic (designerJson) pipelines we
// surface a clear error since there's no editable YAML.
type pipelineEditView struct {
	client   *api.Client
	pipeline api.Pipeline

	// resolved at Init() before the editor opens
	repoID string
	repo   string // repo display name (for breadcrumb / messages)
	branch string
	path   string

	loading string // last status message, shown while fetching

	commitMsg     textinput.Model
	commitPending *pendingCommit
	committed     bool

	keys struct {
		Cancel key.Binding
	}
}

func newPipelineEditView(c *api.Client, p api.Pipeline) *pipelineEditView {
	mi := textinput.New()
	mi.Prompt = "commit: "
	mi.CharLimit = 200
	mi.Width = 64
	mi.PromptStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	mi.TextStyle = lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true)
	mi.PlaceholderStyle = lipgloss.NewStyle().Foreground(theme.ColorMuted).Italic(true)
	mi.Cursor.Style = lipgloss.NewStyle().Foreground(theme.ColorBright).Reverse(true)

	v := &pipelineEditView{
		client:    c,
		pipeline:  p,
		commitMsg: mi,
		loading:   "fetching pipeline configuration…",
	}
	v.keys.Cancel = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))
	return v
}

func (v *pipelineEditView) Title() string {
	return "Edit pipeline · " + v.pipeline.Name
}

func (v *pipelineEditView) Init() tea.Cmd { return v.beginEdit() }

// pipelineEditResolved carries the result of "look up everything we
// need before we can open vim". On success, includes the tempfile
// ready to be opened; on error the user sees a clean message and the
// view pops back.
type pipelineEditResolved struct {
	tmpPath    string
	path       string
	branch     string
	repoID     string
	repo       string
	oldContent string
	baseSHA    string
	err        error
}

func (v *pipelineEditView) beginEdit() tea.Cmd {
	cl := v.client
	pipelineID := v.pipeline.ID
	pipelineName := v.pipeline.Name
	return func() tea.Msg {
		cfg, err := cl.GetPipeline(bg(), pipelineID)
		if err != nil {
			return pipelineEditResolved{err: fmt.Errorf("get pipeline: %w", err)}
		}
		if cfg.Configuration.Type != "yaml" && cfg.Configuration.Type != "yamlNoCi" {
			return pipelineEditResolved{err: fmt.Errorf(
				"pipeline %q is %s, not YAML — only YAML pipelines can be edited inline",
				pipelineName, cfg.Configuration.Type)}
		}
		repoID := cfg.Configuration.Repository.ID
		repoName := cfg.Configuration.Repository.Name
		yamlPath := cfg.Configuration.Path
		if yamlPath == "" {
			return pipelineEditResolved{err: fmt.Errorf("pipeline %q has no YAML path in its configuration", pipelineName)}
		}

		// Pick the branch the pipeline lives on. configuration.branch
		// is sometimes empty; if so, fall back to the repo's default
		// branch.
		branch := strings.TrimPrefix(cfg.Configuration.Branch, "refs/heads/")
		if branch == "" {
			// Resolve from repo metadata.
			repos, err := cl.ListRepositories(bg())
			if err != nil {
				return pipelineEditResolved{err: fmt.Errorf("list repos: %w", err)}
			}
			for _, r := range repos {
				if r.ID == repoID {
					branch = trimRef(r.DefaultBranch)
					break
				}
			}
		}
		if branch == "" {
			branch = "main" // last-ditch sensible default
		}

		content, err := cl.GetFile(bg(), repoID, branch, yamlPath)
		if err != nil {
			return pipelineEditResolved{err: fmt.Errorf("read %s@%s: %w", yamlPath, branch, err)}
		}
		ref, err := cl.GetBranch(bg(), repoID, branch)
		if err != nil {
			return pipelineEditResolved{err: fmt.Errorf("resolve branch %s: %w", branch, err)}
		}
		tmp, err := os.CreateTemp("", "azdo-pipeline-*"+filepathExt(yamlPath))
		if err != nil {
			return pipelineEditResolved{err: err}
		}
		if _, err := tmp.WriteString(content); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
			return pipelineEditResolved{err: err}
		}
		_ = tmp.Close()

		return pipelineEditResolved{
			tmpPath:    tmp.Name(),
			path:       yamlPath,
			branch:     branch,
			repoID:     repoID,
			repo:       repoName,
			oldContent: content,
			baseSHA:    ref.ObjectID,
		}
	}
}

func (v *pipelineEditView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case pipelineEditResolved:
		if msg.err != nil {
			// Surface the error and bail back to the pipelines view.
			err := msg.err
			return v, tea.Batch(
				func() tea.Msg { return errMsg{err} },
				func() tea.Msg { return popViewMsg{} },
			)
		}
		v.path = msg.path
		v.branch = msg.branch
		v.repoID = msg.repoID
		v.repo = msg.repo
		v.loading = ""
		// Hand off to the shared editStartMsg → runEditor pipeline so
		// vim/nvim get the same `set number` treatment as a regular
		// repo file edit.
		return v, func() tea.Msg {
			return editStartMsg{
				tmpPath:    msg.tmpPath,
				path:       msg.path,
				oldContent: msg.oldContent,
				baseSHA:    msg.baseSHA,
			}
		}

	case editStartMsg:
		return v, runEditor(msg)

	case editFinishedMsg:
		if msg.err != nil {
			err := msg.err
			return v, tea.Batch(
				func() tea.Msg { return errMsg{err} },
				func() tea.Msg { return popViewMsg{} },
			)
		}
		if msg.newContent == msg.oldContent {
			return v, tea.Batch(
				func() tea.Msg { return toast("no changes — pipeline not updated") },
				func() tea.Msg { return popViewMsg{} },
			)
		}
		v.commitPending = &pendingCommit{
			path:       msg.path,
			newContent: msg.newContent,
			oldContent: msg.oldContent,
			baseSHA:    msg.baseSHA,
			changeType: "edit",
		}
		v.commitMsg.SetValue("")
		v.commitMsg.Placeholder = "update pipeline " + v.pipeline.Name
		v.commitMsg.Focus()
		return v, textinput.Blink

	case fileCommittedMsg:
		// Our own commit landed — toast + pop back.
		v.commitPending = nil
		v.committed = true
		return v, tea.Batch(
			func() tea.Msg {
				return toast(fmt.Sprintf("Pipeline %s committed to %s",
					v.pipeline.Name, v.branch))
			},
			func() tea.Msg { return popViewMsg{} },
		)

	case tea.KeyMsg:
		if v.commitPending != nil {
			switch msg.String() {
			case "esc":
				v.commitPending = nil
				v.commitMsg.Blur()
				return v, tea.Batch(
					func() tea.Msg { return toast("commit canceled — changes discarded") },
					func() tea.Msg { return popViewMsg{} },
				)
			case "enter":
				message := strings.TrimSpace(v.commitMsg.Value())
				if message == "" {
					message = "update pipeline " + v.pipeline.Name
				}
				pc := v.commitPending
				cl := v.client
				repoID := v.repoID
				branch := v.branch
				return v, func() tea.Msg {
					if err := cl.CommitFile(bg(), repoID, branch, pc.path,
						pc.newContent, pc.baseSHA, message, pc.changeType); err != nil {
						return errMsg{err}
					}
					return fileCommittedMsg{repoID: repoID, branch: branch, path: pc.path}
				}
			}
			var c tea.Cmd
			v.commitMsg, c = v.commitMsg.Update(msg)
			return v, c
		}

		// Outside the commit prompt, esc cancels and goes back.
		if msg.String() == "esc" {
			return v, func() tea.Msg { return popViewMsg{} }
		}
	}
	return v, nil
}

func (v *pipelineEditView) View(w, h int) string {
	primary := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.ColorMuted)

	header := primary.Render("● Edit pipeline: ") +
		lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true).Render(v.pipeline.Name)

	var lines []string
	lines = append(lines, header)
	if v.repo != "" {
		lines = append(lines, muted.Render(
			fmt.Sprintf("  %s  ·  %s  ·  %s", v.repo, v.branch, v.path)))
	}
	if v.loading != "" {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(theme.ColorPrimary).Italic(true).
				Render("⏳ "+v.loading))
	}
	if v.commitPending != nil {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(theme.ColorPrimary).
				Render(strings.Repeat("─", min(80, w-2))),
			primary.Render("● Commit "+v.commitPending.path+" on "+v.branch),
			v.commitMsg.View(),
			muted.Render("⏎ confirma (vazio usa a sugestão) · esc descarta as mudanças"),
		)
	} else if v.loading == "" && !v.committed {
		lines = append(lines, "", muted.Render("Editor will open shortly…"))
	}
	return padView(strings.Join(lines, "\n"), w)
}

func (v *pipelineEditView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Cancel}
}
func (v *pipelineEditView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Cancel}}
}
func (v *pipelineEditView) Absorbing() bool { return v.commitPending != nil }
