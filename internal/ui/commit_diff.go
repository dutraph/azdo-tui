package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/charmbracelet/lipgloss"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/theme"
)

// openCommitDiffInPager downloads the commit's changes, computes a
// unified diff per file (LCS-based, with ANSI colours like a real
// git diff), writes everything to a tempfile, and opens it in
// $PAGER. The pager handles search (/), navigation (g/G, n/N),
// scrolling — all the vim-style controls users already know from
// less / git log.
func openCommitDiffInPager(c *api.Client, repoID string, commit api.Commit) tea.Cmd {
	return func() tea.Msg {
		// Need the parent SHA to diff against. We grab it from the
		// commit detail call, since list responses don't include it.
		full := commit
		if len(full.Parents) == 0 {
			detail, err := c.GetCommit(bg(), repoID, commit.CommitID)
			if err != nil {
				return errMsg{fmt.Errorf("get commit: %w", err)}
			}
			full = *detail
		}
		var parentSHA string
		if len(full.Parents) > 0 {
			parentSHA = full.Parents[0]
		}

		changes, err := c.GetCommitChanges(bg(), repoID, full.CommitID)
		if err != nil {
			return errMsg{fmt.Errorf("get changes: %w", err)}
		}

		// Build the diff text.
		var buf strings.Builder
		buf.WriteString(renderCommitHeader(full, parentSHA, len(changes)))
		buf.WriteString("\n\n")

		for _, ch := range changes {
			if ch.Item.IsFolder {
				continue
			}
			buf.WriteString(renderFileDiff(c, repoID, ch, parentSHA, full.CommitID))
			buf.WriteString("\n")
		}

		// Write to a temp file and hand off to the pager.
		f, err := os.CreateTemp("", "azdo-diff-*.diff")
		if err != nil {
			return errMsg{err}
		}
		_, _ = f.WriteString(buf.String())
		_ = f.Close()

		return diffReadyForPagerMsg{tmpPath: f.Name(), summary: shortenCommit(full.CommitID) + " · " + firstLine(full.Comment)}
	}
}

// diffReadyForPagerMsg is the same shape as logReadyForPagerMsg but
// for commit diffs — kept separate so the handler can distinguish.
type diffReadyForPagerMsg struct {
	tmpPath string
	summary string
}

// runDiffPager mirrors runPager from logs_view but for diff files.
func runDiffPager(tmpPath, summary string) tea.Cmd {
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
		return toast("closed diff: " + truncateOneLine(summary, 60))
	})
}

// renderCommitHeader emits the per-commit metadata block at the top
// of the diff output (looks like the `commit ...` blob `git log -p`
// prints, with ANSI bold + colour).
func renderCommitHeader(c api.Commit, parent string, nChanges int) string {
	yellow := lipgloss.NewStyle().Foreground(theme.ColorWarning).Bold(true)
	muted := lipgloss.NewStyle().Foreground(theme.ColorMuted)
	cyan := lipgloss.NewStyle().Foreground(theme.ColorPrimary)

	parentLabel := parent
	if parentLabel == "" {
		parentLabel = "(root commit)"
	}
	var b strings.Builder
	b.WriteString(yellow.Render("commit " + c.CommitID))
	b.WriteString("\n")
	b.WriteString(muted.Render("parent ") + parentLabel + "\n")
	b.WriteString(muted.Render("author ") + c.Author.Name + " <" + c.Author.Email + ">  " +
		muted.Render(c.Author.Date.Format("2006-01-02 15:04:05")) + "\n")
	b.WriteString(cyan.Render(itoa(nChanges)) + " file(s) changed\n\n")
	b.WriteString("    " + strings.ReplaceAll(strings.TrimSpace(c.Comment), "\n", "\n    "))
	return b.String()
}

// renderFileDiff returns a unified-diff-style block for one changed
// file in a commit. It fetches old/new content from the relevant
// commits and calls renderUnifiedDiff for the actual styling.
func renderFileDiff(c *api.Client, repoID string, ch api.CommitChange, parentSHA, commitSHA string) string {
	path := ch.Item.Path

	var oldText, newText string
	if ch.ChangeType != "add" && parentSHA != "" {
		if t, err := c.GetFileAtCommit(bg(), repoID, parentSHA, path); err == nil {
			oldText = normalizeNewlines(t)
		}
	}
	if ch.ChangeType != "delete" {
		if t, err := c.GetFileAtCommit(bg(), repoID, commitSHA, path); err == nil {
			newText = normalizeNewlines(t)
		}
	}
	return renderUnifiedDiff(path, path, ch.ChangeType, oldText, newText)
}

// renderUnifiedDiff produces the actual coloured unified-diff text
// for a single file given the already-fetched old/new content. It's
// the shared core used by both the commit diff view and the PR file
// diff view — both feed it ANSI-coloured output destined for $PAGER
// (less -R).
//
// oldPath / newPath: usually identical, but a rename in a PR will
// pass different values so the "diff --git a/old b/new" header
// reads correctly.
// changeType: "add" / "delete" / "edit" / "rename" / "edit, rename" /
// anything else — anything non-add/non-delete falls through to the
// regular "--- a/path / +++ b/path" header.
//
// Colours:
//   * cyan/bold        — file header lines (diff --git, ---, +++)
//   * magenta          — @@ hunk marker
//   * bold green       — added lines (+)
//   * bold red         — removed lines (-)
//   * bold yellow      — merge-conflict markers (<<<<<<<, =======,
//                         >>>>>>>, |||||||) — wins over +/- so the
//                         eye still locks onto them inside a hunk.
func renderUnifiedDiff(oldPath, newPath, changeType, oldText, newText string) string {
	bold := lipgloss.NewStyle().Bold(true).Foreground(theme.ColorBright)
	hunk := lipgloss.NewStyle().Foreground(theme.ColorSecondary)
	addS := diffAddStyle()
	delS := diffDelStyle()
	conflictS := diffConflictStyle()
	muted := lipgloss.NewStyle().Foreground(theme.ColorMuted)

	var header string
	switch changeType {
	case "add":
		header = bold.Render("diff --git a"+newPath+" b"+newPath) + "\n" +
			muted.Render("new file") + "\n" +
			muted.Render("--- /dev/null") + "\n" +
			bold.Render("+++ b"+newPath) + "\n"
	case "delete":
		header = bold.Render("diff --git a"+oldPath+" b"+oldPath) + "\n" +
			muted.Render("deleted file") + "\n" +
			bold.Render("--- a"+oldPath) + "\n" +
			muted.Render("+++ /dev/null") + "\n"
	default:
		rename := ""
		if oldPath != newPath && oldPath != "" {
			rename = muted.Render("renamed from "+oldPath+" to "+newPath) + "\n"
		}
		header = bold.Render("diff --git a"+oldPath+" b"+newPath) + "\n" +
			rename +
			bold.Render("--- a"+oldPath) + "\n" +
			bold.Render("+++ b"+newPath) + "\n"
	}

	// Bail out gracefully for binary-ish content (NUL bytes).
	if strings.ContainsRune(oldText, 0) || strings.ContainsRune(newText, 0) {
		return header + muted.Render("(binary file, skipped)") + "\n"
	}

	oldLines := splitKeepEmpty(oldText)
	newLines := splitKeepEmpty(newText)
	ops := lineDiff(oldLines, newLines)

	var b strings.Builder
	b.WriteString(header)
	b.WriteString(hunk.Render("@@ -1," + itoa(len(oldLines)) + " +1," + itoa(len(newLines)) + " @@"))
	b.WriteString("\n")
	for _, op := range ops {
		if isConflictMarker(op.line) {
			prefix := " "
			switch op.op {
			case '+':
				prefix = "+"
			case '-':
				prefix = "-"
			}
			b.WriteString(conflictS.Render(prefix + op.line))
			b.WriteString("\n")
			continue
		}
		switch op.op {
		case '+':
			b.WriteString(addS.Render("+" + op.line))
		case '-':
			b.WriteString(delS.Render("-" + op.line))
		default:
			b.WriteString(" " + op.line)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// diffAddStyle / diffDelStyle / diffConflictStyle are exposed as helpers
// so other diff-rendering code (e.g. a future PR diff view) can reach
// for the exact same look — green/red/yellow + bold, used consistently
// anywhere we show a diff.
func diffAddStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(theme.ColorSuccess).Bold(true)
}

func diffDelStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(theme.ColorError).Bold(true)
}

func diffConflictStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(theme.ColorWarning).Bold(true)
}

// isConflictMarker reports whether a line is one of the standard git
// 3-way merge markers. We match on prefix so anything trailing (the
// branch name on >>>>>>>/<<<<<<<, or whitespace) is tolerated.
func isConflictMarker(line string) bool {
	switch {
	case strings.HasPrefix(line, "<<<<<<<"),
		strings.HasPrefix(line, "======="),
		strings.HasPrefix(line, ">>>>>>>"),
		strings.HasPrefix(line, "|||||||"):
		return true
	}
	return false
}

// splitKeepEmpty is strings.Split(s, "\n") but drops the trailing
// empty token caused by a final "\n" so the diff doesn't show a
// phantom blank line at the end.
func splitKeepEmpty(s string) []string {
	if s == "" {
		return nil
	}
	out := strings.Split(s, "\n")
	if len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// diffOp is one line in a diff output.
type diffOp struct {
	op   byte // '+', '-', or ' '
	line string
}

// lineDiff returns a list of diff operations comparing a → b, using
// an LCS table backtrack. It's O(n*m) memory which is fine for the
// typical commit size we care about; for huge files (>50k lines)
// we'd want Myers, but Azure DevOps commits rarely get that big.
func lineDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	if n == 0 {
		out := make([]diffOp, m)
		for i, l := range b {
			out[i] = diffOp{op: '+', line: l}
		}
		return out
	}
	if m == 0 {
		out := make([]diffOp, n)
		for i, l := range a {
			out[i] = diffOp{op: '-', line: l}
		}
		return out
	}

	// LCS length table.
	t := make([][]int, n+1)
	for i := range t {
		t[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i][j] = t[i+1][j+1] + 1
			} else if t[i+1][j] >= t[i][j+1] {
				t[i][j] = t[i+1][j]
			} else {
				t[i][j] = t[i][j+1]
			}
		}
	}

	out := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, diffOp{op: ' ', line: a[i]})
			i++
			j++
		case t[i+1][j] >= t[i][j+1]:
			out = append(out, diffOp{op: '-', line: a[i]})
			i++
		default:
			out = append(out, diffOp{op: '+', line: b[j]})
			j++
		}
	}
	for i < n {
		out = append(out, diffOp{op: '-', line: a[i]})
		i++
	}
	for j < m {
		out = append(out, diffOp{op: '+', line: b[j]})
		j++
	}
	return out
}

// normalizeNewlines turns CRLF and lone CR line endings into plain LF.
// We use it on anything destined for the pager so the user never sees a
// trailing ^M glyph on the right edge of each line.
func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}

func shortenCommit(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}
