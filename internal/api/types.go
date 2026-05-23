package api

import "time"

// Project represents an Azure DevOps Team Project.
type Project struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	URL            string    `json:"url"`
	State          string    `json:"state"`
	Visibility     string    `json:"visibility"`
	LastUpdateTime time.Time `json:"lastUpdateTime"`
}

// Pipeline is a pipeline definition (YAML or classic).
type Pipeline struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Revision int  `json:"revision"`
	URL    string `json:"url"`
}

// PipelineConfig is the full /pipelines/{id} payload. We mostly care
// about the Configuration sub-object: for YAML pipelines it tells us
// the file path inside a repo, which is what makes "edit this
// pipeline's YAML in vim" actually possible.
type PipelineConfig struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Folder        string `json:"folder"`
	Revision      int    `json:"revision"`
	URL           string `json:"url"`
	Configuration struct {
		Type       string `json:"type"` // "yaml" | "designerJson" | "yamlNoCi" | …
		Path       string `json:"path"` // YAML path inside the repo
		Repository struct {
			ID   string `json:"id"`
			Type string `json:"type"` // "azureReposGit" | "gitHub" | …
			Name string `json:"name"`
		} `json:"repository"`
		// Branch the pipeline definition lives on (only set for YAML
		// pipelines that don't track a specific branch via repo.refName).
		// We treat empty as "default branch of the repo".
		Branch string `json:"branch,omitempty"`
	} `json:"configuration"`
}

// QueueRunOptions bundles the optional knobs the /pipelines/{id}/runs
// endpoint accepts when triggering a new run. Zero value is fine —
// the API will use pipeline defaults for anything we leave empty.
type QueueRunOptions struct {
	// Branch is the short branch name (e.g. "main"). Empty = use the
	// pipeline's default branch.
	Branch string
	// TemplateParameters maps each pipeline-declared parameter name
	// to a string value. Booleans / numbers / objects must all be
	// stringified by the caller (Azure DevOps coerces them).
	TemplateParameters map[string]string
	// StagesToSkip lists stage names the user explicitly does NOT
	// want to run. Empty = run every stage.
	StagesToSkip []string
	// Variables maps build variable name → value, with allowOverride
	// semantics handled server-side.
	Variables map[string]string
}

// Run is a single pipeline run.
type Run struct {
	ID           int       `json:"id"`
	Name         string    `json:"name"`
	State        string    `json:"state"`  // inProgress | completed | unknown
	Result       string    `json:"result"` // succeeded | failed | canceled | partiallySucceeded | (empty when in-flight)
	CreatedDate  time.Time `json:"createdDate"`
	FinishedDate time.Time `json:"finishedDate"`
	URL          string    `json:"url"`
	Pipeline     Pipeline  `json:"pipeline"`
	// Resources holds repository / branch info (when available).
	Resources struct {
		Repositories map[string]struct {
			RefName string `json:"refName"`
			Version string `json:"version"`
		} `json:"repositories"`
	} `json:"resources"`
}

// TimelineRecord is one node in a build timeline (stage/phase/job/task).
type TimelineRecord struct {
	ID         string    `json:"id"`
	ParentID   string    `json:"parentId"`
	Type       string    `json:"type"` // Stage | Phase | Job | Task
	Name       string    `json:"name"`
	State      string    `json:"state"`
	Result     string    `json:"result"`
	StartTime  time.Time `json:"startTime"`
	FinishTime time.Time `json:"finishTime"`
	Order      int       `json:"order"`
	Log        *struct {
		ID  int    `json:"id"`
		URL string `json:"url"`
	} `json:"log"`
}

// Timeline holds all records for a build.
type Timeline struct {
	Records []TimelineRecord `json:"records"`
}

// Approval represents a pipeline manual approval gate, with enough
// context (pipeline name, instructions, approvers, age) for the user
// to decide what they're being asked to approve.
type Approval struct {
	ID                   string    `json:"id"`
	Status               string    `json:"status"` // pending | approved | rejected | canceled | timedOut
	MinRequiredApprovers int       `json:"minRequiredApprovers"`
	ExecutionOrder       string    `json:"executionOrder"` // anyOrder | inSequence
	Instructions         string    `json:"instructions"`
	CreatedOn            time.Time `json:"createdOn"`
	LastModifiedOn       time.Time `json:"lastModifiedOn"`

	// Pipeline.Owner is sometimes the pipeline DEFINITION (with name
	// like "MyApp-CI"), sometimes the RUN/BUILD that owns the approval
	// (with name like "20260506.1"). Azure DevOps doesn't make this
	// explicit, so we capture the URL to disambiguate.
	Pipeline struct {
		ID    string `json:"id"`
		Owner struct {
			ID    int    `json:"id"`
			Name  string `json:"name"`
			URL   string `json:"url"`
			Links struct {
				Self struct {
					Href string `json:"href"`
				} `json:"self"`
				Web struct {
					Href string `json:"href"`
				} `json:"web"`
			} `json:"_links"`
		} `json:"owner"`
	} `json:"pipeline"`

	Steps []ApprovalStep `json:"steps"`

	// Enriched after the initial fetch (see ListApprovals). When
	// Owner is a build, ListApprovals calls GET /build/builds/{id}
	// once per approval to pull the pipeline definition name and
	// build number. These fields are not in the JSON response.
	PipelineName string `json:"-"`
	BuildNumber  string `json:"-"`
	BuildID      int    `json:"-"`
}

// PipelineLabel is what the approvals UI shows in the PIPELINE
// column. It prefers the enriched fields and falls back to whatever
// the API gave us in Owner.Name.
func (a Approval) PipelineLabel() string {
	switch {
	case a.PipelineName != "" && a.BuildNumber != "":
		return a.PipelineName + " #" + a.BuildNumber
	case a.PipelineName != "":
		return a.PipelineName
	case a.BuildNumber != "":
		return "#" + a.BuildNumber
	default:
		return a.Pipeline.Owner.Name
	}
}

// ApprovalIdentity is the shared shape for the actor on an approval
// step (user or group). Azure DevOps returns this format for both
// `assignedApprover` and `actualApprover` (the second is populated
// after a delegated or in-sequence vote — sometimes the assigned one
// comes back empty, hence the fallback dance in approvals_view).
type ApprovalIdentity struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	UniqueName  string `json:"uniqueName"`
	Descriptor  string `json:"descriptor"`
}

// Name returns the best human-readable label, falling back through
// DisplayName → UniqueName → ID → "(unknown)".
func (i ApprovalIdentity) Name() string {
	if i.DisplayName != "" {
		return i.DisplayName
	}
	if i.UniqueName != "" {
		return i.UniqueName
	}
	if i.ID != "" {
		return i.ID
	}
	return "(unknown)"
}

// Empty reports whether the identity has any usable info.
func (i ApprovalIdentity) Empty() bool {
	return i.DisplayName == "" && i.UniqueName == "" && i.ID == ""
}

// ApprovalStep is one of the assigned approvers and their current
// individual vote.
type ApprovalStep struct {
	AssignedApprover ApprovalIdentity `json:"assignedApprover"`
	ActualApprover   ApprovalIdentity `json:"actualApprover"`
	Status           string           `json:"status"`
	Comment          string           `json:"comment"`
}

// Approver returns the best identity for this step: the actual voter
// when present (delegated approvals), else the assigned one.
func (s ApprovalStep) Approver() ApprovalIdentity {
	if !s.ActualApprover.Empty() {
		return s.ActualApprover
	}
	return s.AssignedApprover
}

// Build is a single pipeline run as returned by /_apis/build/builds/{id}.
// We only model the fields we need: definition name (the pipeline's
// display name) and build number (the run name).
type Build struct {
	ID          int    `json:"id"`
	BuildNumber string `json:"buildNumber"`
	Status      string `json:"status"`
	Result      string `json:"result"`
	Definition  struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"definition"`
}

// Repository is a Git repo in the project.
type Repository struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	URL           string `json:"url"`
	WebURL        string `json:"webUrl"`
	RemoteURL     string `json:"remoteUrl"`
	SSHURL        string `json:"sshUrl"`
	DefaultBranch string `json:"defaultBranch"`
	Size          int64  `json:"size"`
}

// GitRef is a branch or tag reference.
type GitRef struct {
	Name     string `json:"name"`     // refs/heads/main
	ObjectID string `json:"objectId"` // commit sha
	Creator  struct {
		DisplayName string `json:"displayName"`
	} `json:"creator"`
}

// GitItem is a file or folder in a repository tree.
type GitItem struct {
	Path     string `json:"path"`
	IsFolder bool   `json:"isFolder"`
	ObjectID string `json:"objectId"`
	GitObjectType string `json:"gitObjectType"` // blob | tree
	Size     int64  `json:"size"`
}

// Commit summary.
type Commit struct {
	CommitID string `json:"commitId"`
	Comment  string `json:"comment"`
	Author   struct {
		Name  string    `json:"name"`
		Email string    `json:"email"`
		Date  time.Time `json:"date"`
	} `json:"author"`
	Parents []string `json:"parents"`
}

// CommitChange describes one file change inside a commit.
type CommitChange struct {
	ChangeType string `json:"changeType"` // add | edit | delete | rename
	Item       struct {
		Path             string `json:"path"`
		ObjectID         string `json:"objectId"`         // new blob sha (or empty on delete)
		OriginalObjectID string `json:"originalObjectId"` // old blob sha (or empty on add)
		IsFolder         bool   `json:"isFolder"`
		GitObjectType    string `json:"gitObjectType"`
	} `json:"item"`
}

// PullRequest is an Azure DevOps pull request.
type PullRequest struct {
	PullRequestID int    `json:"pullRequestId"`
	Title         string `json:"title"`
	Status        string `json:"status"` // active | abandoned | completed
	SourceRefName string `json:"sourceRefName"`
	TargetRefName string `json:"targetRefName"`
	IsDraft       bool   `json:"isDraft"`
	MergeStatus   string `json:"mergeStatus"`
	CreationDate  time.Time `json:"creationDate"`
	CreatedBy struct {
		DisplayName string `json:"displayName"`
		ID          string `json:"id"`
		UniqueName  string `json:"uniqueName"`
	} `json:"createdBy"`
	Repository Repository `json:"repository"`
	Reviewers []Reviewer `json:"reviewers"`
}

// PullRequestIteration is one snapshot in a PR's history — each push
// to the source branch creates a new iteration. The latest iteration
// has the full set of changes proposed by the PR (target → source).
type PullRequestIteration struct {
	ID              int       `json:"id"`
	Description     string    `json:"description"`
	CreatedDate     time.Time `json:"createdDate"`
	UpdatedDate     time.Time `json:"updatedDate"`
	SourceRefCommit struct {
		CommitID string `json:"commitId"`
	} `json:"sourceRefCommit"`
	TargetRefCommit struct {
		CommitID string `json:"commitId"`
	} `json:"targetRefCommit"`
	// CommonRefCommit is the merge base — what diff'ing against gives
	// us "what this PR proposes to change", ignoring unrelated work
	// that happened on target since the PR was opened.
	CommonRefCommit struct {
		CommitID string `json:"commitId"`
	} `json:"commonRefCommit"`
}

// PRChange describes one file change inside a PR iteration. Shape is
// identical to CommitChange but the Azure DevOps endpoint adds a few
// extra fields (changeId, originalPath for renames) that we keep
// here even if not always rendered.
type PRChange struct {
	ChangeID   int    `json:"changeId"`
	ChangeType string `json:"changeType"` // add | edit | delete | rename | edit, rename | …
	Item       struct {
		Path             string `json:"path"`
		ObjectID         string `json:"objectId"`
		OriginalObjectID string `json:"originalObjectId"`
		IsFolder         bool   `json:"isFolder"`
		GitObjectType    string `json:"gitObjectType"`
	} `json:"item"`
	// OriginalPath is set when a file was renamed. Empty otherwise.
	OriginalPath string `json:"originalPath"`
}

// Reviewer represents a PR reviewer with their vote.
type Reviewer struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Vote        int    `json:"vote"` // 10 approved, 5 approved w/ suggestions, 0 no vote, -5 waiting, -10 rejected
	IsRequired  bool   `json:"isRequired"`
}

// Thread is a PR discussion thread.
type Thread struct {
	ID       int       `json:"id"`
	Status   string    `json:"status"`
	Comments []Comment `json:"comments"`
}

// Comment is one entry in a PR thread.
type Comment struct {
	ID            int       `json:"id"`
	Content       string    `json:"content"`
	PublishedDate time.Time `json:"publishedDate"`
	Author        struct {
		DisplayName string `json:"displayName"`
	} `json:"author"`
}

// list response envelope used by most Azure DevOps endpoints.
type list[T any] struct {
	Count int `json:"count"`
	Value []T `json:"value"`
}
