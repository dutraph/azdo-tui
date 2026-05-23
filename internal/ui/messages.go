package ui

import (
	"time"

	"github.com/dutraph/azdo-tui/internal/api"
)

// Generic messages shared by views.

// errMsg surfaces an error to the root model so it can show it in a toast.
type errMsg struct{ err error }

func (e errMsg) Error() string { return e.err.Error() }

// toastMsg shows a transient confirmation at the bottom (e.g. "Run queued").
type toastMsg struct {
	text   string
	until  time.Time
}

// clearToastMsg is delivered after a delay to clear an existing toast.
type clearToastMsg struct{}

// pushViewMsg asks the root model to push a new view onto the stack.
type pushViewMsg struct{ v view }

// popViewMsg asks the root model to pop back to the previous view.
type popViewMsg struct{}

// switchViewMsg replaces the current view stack with a single new view.
type switchViewMsg struct{ v view }

// sectionSwitchMsg navigates to a top-level "section" view (Pipelines,
// Repos, PRs, Approvals) while preserving the Projects + ProjectMenu
// base of the stack so Esc still works.
type sectionSwitchMsg struct{ v view }

// tickMsg is a periodic refresh signal.
type tickMsg time.Time

// projectSelectedMsg is published by the Projects view when the user
// picks a project. The root model updates its state, the client's
// Project field, and pushes the project menu.
type projectSelectedMsg struct{ name string }

// data-load messages used by individual views.

type projectsLoadedMsg struct{ items []api.Project }
type pipelinesLoadedMsg struct{ items []api.Pipeline }
type runsLoadedMsg struct {
	pipelineID int
	items      []api.Run
}
type runDetailsLoadedMsg struct {
	run      *api.Run
	timeline *api.Timeline
}
type logLoadedMsg struct {
	recordID string
	text     string
}
type approvalsLoadedMsg struct{ items []api.Approval }

// logReadyForPagerMsg is delivered after the log of a timeline node has
// been fetched and written to a temp file, ready to be opened in the
// user's pager (less -R / $PAGER).
type logReadyForPagerMsg struct {
	tmpPath string
	name    string
}

type reposLoadedMsg struct{ items []api.Repository }
type repoCreatedMsg struct{ repo api.Repository }
type branchesLoadedMsg struct {
	repoID string
	items  []api.GitRef
}
type branchCreatedMsg struct{ name string }
type fileCommittedMsg struct {
	repoID, branch, path string
}
type itemsLoadedMsg struct {
	repoID string
	branch string
	path   string
	items  []api.GitItem
}
type fileLoadedMsg struct {
	repoID, branch, path, content string
}
type commitsLoadedMsg struct {
	repoID, branch string
	items          []api.Commit
}
type pullRequestsLoadedMsg struct {
	repoID string
	items  []api.PullRequest
}
type threadsLoadedMsg struct {
	repoID  string
	prID    int
	threads []api.Thread
}
