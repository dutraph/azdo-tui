package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// liveLogView streams a build step's log while the step is still
// running. Polls Azure DevOps every livePollInterval, appending any
// new bytes to a bubbles/viewport. Stops polling once the step
// timeline reports a terminal state (succeeded/failed/canceled/etc.)
// and shows a "stream ended — press q" footer.
//
// We deliberately keep this separate from the existing $PAGER flow
// (runPager / fetchLogForPager): less -R is great for browsing a
// finished log, but it can't follow a still-growing remote stream.
// logsView decides which one to open: in-progress steps come here,
// completed steps still go to less.
const livePollInterval = 1500 * time.Millisecond

type liveLogView struct {
	client *api.Client
	run    api.Run
	rec    api.TimelineRecord

	vp viewport.Model

	content    string // raw text accumulated so far (ANSI-colored)
	lastLen    int    // last seen size — used as a hint, not authoritative
	follow     bool   // tail -f behavior (auto-scroll on new content)
	streamDone bool   // true once timeline reports a terminal state
	status     string // last known state/result line shown in the header
	pollErr    string // last poll error (so the user knows we're not stuck)

	width, height int

	keys struct {
		Follow  key.Binding
		Refresh key.Binding
		Quit    key.Binding
	}
}

// liveTickMsg is the periodic poll trigger.
type liveTickMsg struct{}

// liveLogChunkMsg carries the result of one log poll.
type liveLogChunkMsg struct {
	logID  int
	text   string
	state  string // step state from timeline reload
	result string
	err    error
}

func newLiveLogView(c *api.Client, run api.Run, rec api.TimelineRecord) *liveLogView {
	v := &liveLogView{
		client: c,
		run:    run,
		rec:    rec,
		follow: true,
	}
	v.vp = viewport.New(0, 0)
	v.keys.Follow = key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "toggle follow"))
	v.keys.Refresh = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "poll now"))
	v.keys.Quit = key.NewBinding(key.WithKeys("q", "esc"), key.WithHelp("q/esc", "close"))
	return v
}

func (v *liveLogView) Title() string {
	return "Live · " + v.run.Pipeline.Name + " · " + v.rec.Name
}

func (v *liveLogView) Init() tea.Cmd {
	return tea.Batch(v.pollNow(), scheduleLiveTick())
}

func scheduleLiveTick() tea.Cmd {
	return tea.Tick(livePollInterval, func(time.Time) tea.Msg { return liveTickMsg{} })
}

// pollNow does one immediate fetch — used both on Init and when the
// user hits `r`. After it returns, the periodic tick takes over.
func (v *liveLogView) pollNow() tea.Cmd {
	cl := v.client
	buildID := v.run.ID
	recID := v.rec.ID
	pipelineID := v.run.Pipeline.ID
	var logID int
	if v.rec.Log != nil {
		logID = v.rec.Log.ID
	}
	return func() tea.Msg {
		out := liveLogChunkMsg{logID: logID}
		// Refresh the step state by reloading the timeline. This is
		// what tells us when to stop polling — the log endpoint will
		// happily return the same content forever after the step
		// finishes, so we'd never notice on log content alone.
		if tl, err := cl.GetTimeline(bg(), buildID); err == nil {
			for _, r := range tl.Records {
				if r.ID == recID {
					out.state = r.State
					out.result = r.Result
					// If we didn't have a log ID at the start (the
					// timeline record was still warming up), pick it up
					// when it appears.
					if logID == 0 && r.Log != nil {
						logID = r.Log.ID
						out.logID = logID
					}
					break
				}
			}
		}
		_ = pipelineID // reserved for any future per-run reload
		if logID == 0 {
			out.text = ""
			return out
		}
		text, err := cl.GetLog(bg(), buildID, logID)
		if err != nil {
			out.err = err
			return out
		}
		// Strip CR so the viewport doesn't show ^M, then ANSI-colour
		// any Azure DevOps log markers — same treatment as the pager
		// path applies before writing to its tempfile.
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "")
		out.text = colorizeLogText(text)
		return out
	}
}

func (v *liveLogView) Update(msg tea.Msg) (view, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		// Root sends this on resize; we don't get our own copy unless
		// it propagates. Recompute viewport size on next View() instead.
		_ = msg
		return v, nil

	case liveTickMsg:
		if v.streamDone {
			return v, nil
		}
		return v, tea.Batch(v.pollNow(), scheduleLiveTick())

	case liveLogChunkMsg:
		if msg.err != nil {
			v.pollErr = msg.err.Error()
		} else {
			v.pollErr = ""
		}
		if msg.text != "" && msg.text != v.content {
			v.content = msg.text
			v.lastLen = len(msg.text)
			v.vp.SetContent(v.content)
			if v.follow {
				v.vp.GotoBottom()
			}
		}
		if msg.state != "" && msg.state != "inProgress" && msg.state != "" {
			// Anything other than in-progress or empty is terminal.
			if msg.state != "queued" && msg.state != "pending" {
				v.streamDone = true
			}
		}
		v.status = liveStatusLabel(msg.state, msg.result)
		return v, nil

	case tea.KeyMsg:
		switch {
		case key.Matches(msg, v.keys.Quit):
			return v, func() tea.Msg { return popViewMsg{} }
		case key.Matches(msg, v.keys.Follow):
			v.follow = !v.follow
			if v.follow {
				v.vp.GotoBottom()
			}
			return v, nil
		case key.Matches(msg, v.keys.Refresh):
			return v, v.pollNow()
		}
		// User scrolled by hand → drop out of follow mode so they
		// don't fight the auto-tail.
		switch msg.String() {
		case "up", "k", "pgup", "K", "shift+up", "home", "g":
			v.follow = false
		}
	}
	var c tea.Cmd
	v.vp, c = v.vp.Update(msg)
	return v, c
}

// liveStatusLabel renders the step status (e.g. "inProgress" / "completed
// · succeeded") for the header. Empty string when we have no info yet.
func liveStatusLabel(state, result string) string {
	if state == "" {
		return ""
	}
	if state == "completed" && result != "" {
		return state + " · " + result
	}
	return state
}

func (v *liveLogView) View(w, h int) string {
	v.width = w
	v.height = h

	primary := lipgloss.NewStyle().Foreground(theme.ColorPrimary).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.ColorMuted)
	bright := lipgloss.NewStyle().Foreground(theme.ColorBright).Bold(true)

	// Header lines: pipeline / breadcrumb / live status.
	crumb := primary.Render("● Live: ") + bright.Render(v.rec.Name) +
		muted.Render("   "+v.run.Pipeline.Name+" #"+itoa(v.run.ID))
	stateLine := ""
	if v.status != "" {
		stateLine = muted.Render("status: ") + theme.StatusText("", v.status) +
			"   " + muted.Render(time.Now().Format("15:04:05"))
	}
	follow := "[follow ON]"
	if !v.follow {
		follow = "[follow OFF · scroll up = paused]"
	}
	mode := lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true).Render(follow)

	footer := muted.Render("f follow · r poll now · q/esc close")
	if v.streamDone {
		footer = lipgloss.NewStyle().Foreground(theme.ColorSuccess).Bold(true).
			Render("✓ stream ended  ") + footer
	}
	if v.pollErr != "" {
		footer = lipgloss.NewStyle().Foreground(theme.ColorError).
			Render("✗ "+v.pollErr) + "\n" + footer
	}

	headerH := lipgloss.Height(crumb) + 1 // crumb + statusline
	if stateLine == "" {
		headerH = lipgloss.Height(crumb)
	}
	footerH := lipgloss.Height(footer)
	vpHeight := h - headerH - footerH - 3
	if vpHeight < 3 {
		vpHeight = 3
	}
	v.vp.Width = w - 2
	v.vp.Height = vpHeight
	if v.content == "" {
		v.vp.SetContent(theme.Faint.Render("waiting for log output… (refreshes every " +
			fmt.Sprintf("%.1fs", livePollInterval.Seconds()) + ")"))
	}

	var top string
	if stateLine == "" {
		top = lipgloss.JoinVertical(lipgloss.Left, crumb, "  "+mode)
	} else {
		top = lipgloss.JoinVertical(lipgloss.Left,
			crumb,
			"  "+stateLine+"   "+mode)
	}

	body := lipgloss.JoinVertical(lipgloss.Left, top, "", v.vp.View(), "", footer)
	return padView(body, w)
}

func (v *liveLogView) ShortHelp() []key.Binding {
	return []key.Binding{v.keys.Follow, v.keys.Refresh, v.keys.Quit}
}
func (v *liveLogView) FullHelp() [][]key.Binding {
	return [][]key.Binding{{v.keys.Follow, v.keys.Refresh, v.keys.Quit}}
}
func (v *liveLogView) Absorbing() bool { return true }
