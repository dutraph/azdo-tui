// Package theme centralizes lipgloss styles and the palette used by
// the TUI. The look is inspired by k9s and argonaut — bold, dark
// background, cyan/magenta accents, semantic colors for status badges.
package theme

import "github.com/charmbracelet/lipgloss"

// Palette (256-color safe, adapts on truecolor terminals).
var (
	ColorBg        = lipgloss.Color("#0e1116")
	ColorBgAlt     = lipgloss.Color("#161b22")
	ColorBgSel     = lipgloss.Color("#1f2937")
	ColorBorder    = lipgloss.Color("#30363d")
	ColorMuted     = lipgloss.Color("#7d8590")
	ColorText      = lipgloss.Color("#e6edf3")
	ColorBright    = lipgloss.Color("#ffffff")

	ColorPrimary   = lipgloss.Color("#22d3ee") // cyan
	ColorSecondary = lipgloss.Color("#c084fc") // purple
	ColorAccent    = lipgloss.Color("#f472b6") // pink

	ColorSuccess   = lipgloss.Color("#3fb950")
	ColorWarning   = lipgloss.Color("#d29922")
	ColorError     = lipgloss.Color("#f85149")
	ColorRunning   = lipgloss.Color("#58a6ff")
	ColorPending   = lipgloss.Color("#bb8009")
	ColorCanceled  = lipgloss.Color("#8b949e")
)

// Core styles.
var (
	Base = lipgloss.NewStyle().
		Foreground(ColorText)

	Faint = lipgloss.NewStyle().
		Foreground(ColorMuted)

	Title = lipgloss.NewStyle().
		Foreground(ColorBright).
		Background(ColorPrimary).
		Bold(true).
		Padding(0, 1)

	Logo = lipgloss.NewStyle().
		Foreground(ColorPrimary).
		Bold(true)

	HeaderBar = lipgloss.NewStyle().
		Foreground(ColorText).
		Background(ColorBgAlt).
		Padding(0, 1)

	StatusBar = lipgloss.NewStyle().
		Foreground(ColorMuted).
		Background(ColorBgAlt).
		Padding(0, 1)

	StatusBarSegment = lipgloss.NewStyle().
		Foreground(ColorText).
		Bold(true)

	CommandBar = lipgloss.NewStyle().
		Foreground(ColorBright).
		Background(ColorBgSel).
		Padding(0, 1).
		Border(lipgloss.NormalBorder(), false, false, false, true).
		BorderForeground(ColorPrimary)

	ViewBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorder).
		Padding(0, 1)

	ViewBoxFocused = ViewBox.Copy().
			BorderForeground(ColorPrimary)

	TableHeader = lipgloss.NewStyle().
		Foreground(ColorPrimary).
		Bold(true).
		BorderStyle(lipgloss.NormalBorder()).
		BorderBottom(true).
		BorderForeground(ColorBorder)

	TableRow = lipgloss.NewStyle().
		Foreground(ColorText)

	TableRowSel = lipgloss.NewStyle().
		Foreground(ColorBright).
		Background(ColorBgSel).
		Bold(true)

	HelpKey = lipgloss.NewStyle().Foreground(ColorAccent).Bold(true)
	HelpDesc = lipgloss.NewStyle().Foreground(ColorMuted)

	ErrorBox = lipgloss.NewStyle().
		Foreground(ColorError).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorError).
		Padding(0, 1)

	Toast = lipgloss.NewStyle().
		Foreground(ColorBg).
		Background(ColorPrimary).
		Padding(0, 2).
		Bold(true)

	LogLine    = lipgloss.NewStyle().Foreground(ColorText)
	LogWarn    = lipgloss.NewStyle().Foreground(ColorWarning)
	LogError   = lipgloss.NewStyle().Foreground(ColorError)
	LogSuccess = lipgloss.NewStyle().Foreground(ColorSuccess)
	LogMuted   = lipgloss.NewStyle().Foreground(ColorMuted)
)

// StatusIcon returns a colored glyph for a build/run status.
// Combinations roughly follow Azure DevOps semantics:
//
//	state=completed result=succeeded               -> ✓
//	state=completed result=failed                  -> ✗
//	state=completed result=canceled                -> ⊘
//	state=completed result=partiallySucceeded      -> !
//	state=inProgress                               -> ●
//	state=queued / notStarted                      -> ◌
func StatusIcon(state, result string) string {
	switch state {
	case "inProgress":
		return lipgloss.NewStyle().Foreground(ColorRunning).Bold(true).Render("●")
	case "queued", "notStarted", "":
		return lipgloss.NewStyle().Foreground(ColorPending).Bold(true).Render("◌")
	}
	switch result {
	case "succeeded":
		return lipgloss.NewStyle().Foreground(ColorSuccess).Bold(true).Render("✓")
	case "failed":
		return lipgloss.NewStyle().Foreground(ColorError).Bold(true).Render("✗")
	case "canceled":
		return lipgloss.NewStyle().Foreground(ColorCanceled).Bold(true).Render("⊘")
	case "partiallySucceeded":
		return lipgloss.NewStyle().Foreground(ColorWarning).Bold(true).Render("!")
	}
	return lipgloss.NewStyle().Foreground(ColorMuted).Render("·")
}

// StatusText returns the same info as StatusIcon but as a colored
// short label (useful for tables that prefer text over glyphs).
func StatusText(state, result string) string {
	s := state
	if result != "" {
		s = result
	}
	if s == "" {
		s = "unknown"
	}
	style := lipgloss.NewStyle().Bold(true)
	switch {
	case state == "inProgress":
		style = style.Foreground(ColorRunning)
	case state == "queued", state == "notStarted":
		style = style.Foreground(ColorPending)
	case result == "succeeded":
		style = style.Foreground(ColorSuccess)
	case result == "failed":
		style = style.Foreground(ColorError)
	case result == "canceled":
		style = style.Foreground(ColorCanceled)
	case result == "partiallySucceeded":
		style = style.Foreground(ColorWarning)
	default:
		style = style.Foreground(ColorMuted)
	}
	return style.Render(s)
}

// VoteText turns a reviewer vote number into a colored label.
func VoteText(v int) string {
	switch {
	case v >= 10:
		return lipgloss.NewStyle().Foreground(ColorSuccess).Bold(true).Render("approved")
	case v >= 5:
		return lipgloss.NewStyle().Foreground(ColorPrimary).Render("approved+suggestions")
	case v == 0:
		return lipgloss.NewStyle().Foreground(ColorMuted).Render("no vote")
	case v == -5:
		return lipgloss.NewStyle().Foreground(ColorWarning).Render("waiting")
	case v <= -10:
		return lipgloss.NewStyle().Foreground(ColorError).Bold(true).Render("rejected")
	}
	return ""
}

// PRStatus colors the PR status.
func PRStatus(s string) string {
	style := lipgloss.NewStyle().Bold(true)
	switch s {
	case "active":
		style = style.Foreground(ColorRunning)
	case "completed":
		style = style.Foreground(ColorSuccess)
	case "abandoned":
		style = style.Foreground(ColorMuted)
	default:
		style = style.Foreground(ColorText)
	}
	return style.Render(s)
}

// Banner is the big "AZ DO" wordmark shown at the very top.
func Banner() string {
	return Logo.Render(" ▲ AZDO ")
}
