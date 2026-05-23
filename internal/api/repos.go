package api

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

const gitAPI = "7.1-preview.1"

// ListRepositories lists every Git repo in the project.
func (c *Client) ListRepositories(ctx context.Context) ([]Repository, error) {
	u := fmt.Sprintf("%s/_apis/git/repositories?api-version=%s", c.ProjectBase(), gitAPI)
	var resp list[Repository]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// ListBranches returns all branch refs of a repository.
func (c *Client) ListBranches(ctx context.Context, repoID string) ([]GitRef, error) {
	q := url.Values{}
	q.Set("filter", "heads/")
	q.Set("api-version", gitAPI)
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/refs?%s", c.ProjectBase(), url.PathEscape(repoID), q.Encode())
	var resp list[GitRef]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// ListItems returns the items (files + folders) under scopePath at the
// given branch. recursion is one of "none", "oneLevel",
// "oneLevelPlusNestedEmptyFolders", or "full" — Azure DevOps expects
// camelCase strings here and silently falls back to "none" when given
// anything else, so we normalize on the way in.
func (c *Client) ListItems(ctx context.Context, repoID, branch, scopePath, recursion string) ([]GitItem, error) {
	q := url.Values{}
	q.Set("api-version", gitAPI)
	if scopePath != "" {
		q.Set("scopePath", scopePath)
	}
	q.Set("recursionLevel", normalizeRecursion(recursion))
	q.Set("versionDescriptor.version", branch)
	q.Set("versionDescriptor.versionType", "branch")
	q.Set("includeContentMetadata", "true")
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/items?%s", c.ProjectBase(), url.PathEscape(repoID), q.Encode())
	var resp list[GitItem]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// normalizeRecursion maps any casing of recursion level strings to the
// camelCase form Azure DevOps requires.
func normalizeRecursion(s string) string {
	switch strings.ToLower(s) {
	case "full":
		return "full"
	case "onelevel":
		return "oneLevel"
	case "onelevelplusnestedemptyfolders":
		return "oneLevelPlusNestedEmptyFolders"
	case "none", "":
		return "none"
	}
	return s
}

// CreateBranch creates a new branch off the given base commit SHA.
// Azure DevOps does this through the /refs endpoint: a "create" is a
// ref update where oldObjectId is all-zero and newObjectId is the
// base commit. The new branch will start pointing at the same commit
// as the base branch.
func (c *Client) CreateBranch(ctx context.Context, repoID, name, baseCommitSHA string) error {
	if name == "" {
		return fmt.Errorf("branch name is required")
	}
	if baseCommitSHA == "" {
		return fmt.Errorf("base commit SHA is required")
	}
	ref := name
	if !strings.HasPrefix(ref, "refs/heads/") {
		ref = "refs/heads/" + ref
	}
	body := []map[string]any{{
		"name":        ref,
		"oldObjectId": "0000000000000000000000000000000000000000",
		"newObjectId": baseCommitSHA,
	}}
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/refs?api-version=%s",
		c.ProjectBase(), url.PathEscape(repoID), gitAPI)
	return c.Post(ctx, u, body, nil)
}

// CommitFile pushes a single-file edit as a new commit on the target
// branch. oldCommitSHA must be the current tip of the branch (Azure
// DevOps uses it as the fast-forward parent; if the branch has moved
// in the meantime the push is rejected).
//
// changeType is "edit" (existing file) or "add" (new file).
//
// Important: the pushes endpoint is only exposed at api-version=7.1
// (GA) — sending the "7.1-preview.1" we use for the other git calls
// here returns 405 (Method Not Allowed), because the URL routes but
// the resource isn't published at preview. Hardcoded GA below.
func (c *Client) CommitFile(ctx context.Context, repoID, branch, path, content, oldCommitSHA, message, changeType string) error {
	if changeType == "" {
		changeType = "edit"
	}
	ref := branch
	if !strings.HasPrefix(ref, "refs/heads/") {
		ref = "refs/heads/" + ref
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	body := map[string]any{
		"refUpdates": []map[string]any{{
			"name":        ref,
			"oldObjectId": oldCommitSHA,
		}},
		"commits": []map[string]any{{
			"comment": message,
			"changes": []map[string]any{{
				"changeType": changeType,
				"item":       map[string]any{"path": path},
				"newContent": map[string]any{
					"content":     content,
					"contentType": "rawtext",
				},
			}},
		}},
	}
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/pushes?api-version=7.1",
		c.ProjectBase(), url.PathEscape(repoID))
	if err := c.Post(ctx, u, body, nil); err != nil {
		return wrapPushErr(err, branch)
	}
	return nil
}

// wrapPushErr turns the raw HTTP error from /pushes into a message the
// user can act on. The vast majority of 403s on this endpoint come
// from one of three causes — let the user see which — and 409s usually
// mean their oldObjectId is stale (someone pushed in the meantime).
func wrapPushErr(err error, branch string) error {
	s := err.Error()
	switch {
	case strings.Contains(s, " 403"):
		return fmt.Errorf(
			"push rejected (403) — usually means one of: (a) your PAT lacks the Code (read & write) scope (vso.code_write), "+
				"(b) the branch %q is protected by a branch policy (require PR, require reviewers, etc.) and you have to commit "+
				"on a side branch + open a PR instead, or (c) your user has read-only access on this repo. "+
				"Underlying error: %v",
			branch, err)
	case strings.Contains(s, " 409"):
		return fmt.Errorf(
			"push rejected (409) — the branch %q moved on the server since we read its tip. "+
				"Press `r` to refresh and try again. Underlying error: %v",
			branch, err)
	}
	return err
}

// GetBranch returns a single branch ref by name (without the
// refs/heads/ prefix). We use it to fetch the current tip SHA before
// a commit push, so the user doesn't have to track it themselves.
func (c *Client) GetBranch(ctx context.Context, repoID, branch string) (*GitRef, error) {
	refs, err := c.ListBranches(ctx, repoID)
	if err != nil {
		return nil, err
	}
	want := branch
	if !strings.HasPrefix(want, "refs/heads/") {
		want = "refs/heads/" + want
	}
	for i := range refs {
		if refs[i].Name == want {
			return &refs[i], nil
		}
	}
	return nil, fmt.Errorf("branch not found: %s", branch)
}

// CreateRepository creates a new Git repository in the current
// project AND initializes it with an empty README.md on a fresh
// `main` branch. Azure DevOps's "create repo" call leaves the repo
// empty (zero refs), which makes it unusable from the TUI (no
// default branch → file browser, edits, PRs all fail), so the
// initial commit + branch creation is part of the create flow.
//
// The project ID (not just its name) is required in the create body,
// so we resolve it via ListProjects on the fly.
func (c *Client) CreateRepository(ctx context.Context, name string) (*Repository, error) {
	if c.Project == "" {
		return nil, fmt.Errorf("no project selected")
	}
	projID, err := c.resolveProjectID(ctx, c.Project)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"name": name,
		"project": map[string]any{
			"id": projID,
		},
	}
	u := fmt.Sprintf("%s/_apis/git/repositories?api-version=%s", c.ProjectBase(), gitAPI)
	var out Repository
	if err := c.Post(ctx, u, body, &out); err != nil {
		return nil, err
	}
	// Seed the empty repo with a README on main. We swallow seed
	// errors because the repo itself was created successfully — the
	// caller still gets a working Repository; we surface the seed
	// error via a wrapped warning so the UI can show a follow-up
	// hint rather than failing the create.
	if seedErr := c.initRepoMain(ctx, out.ID, name); seedErr != nil {
		return &out, fmt.Errorf("repo created, but initial README push failed: %w", seedErr)
	}
	// Re-fetch the repo so DefaultBranch, Size, etc. reflect the new
	// initial commit. Azure populates these fields after the seed
	// commit lands.
	if fresh := c.refetchRepo(ctx, out.ID); fresh != nil {
		out = *fresh
	}
	return &out, nil
}

// initRepoMain pushes an initial commit creating refs/heads/main with
// a README.md. The "create from null" branch creation uses the
// oldObjectId "0000000000000000000000000000000000000000" (40 zeros),
// which is Azure DevOps's signal for "this is a brand-new ref".
func (c *Client) initRepoMain(ctx context.Context, repoID, name string) error {
	const nullSHA = "0000000000000000000000000000000000000000"
	content := "# " + name + "\n\nInitialized with [azdo-tui](https://github.com/dutraph/azdo-tui).\n"
	body := map[string]any{
		"refUpdates": []map[string]any{{
			"name":        "refs/heads/main",
			"oldObjectId": nullSHA,
		}},
		"commits": []map[string]any{{
			"comment": "Initial commit",
			"changes": []map[string]any{{
				"changeType": "add",
				"item":       map[string]any{"path": "/README.md"},
				"newContent": map[string]any{
					"content":     content,
					"contentType": "rawtext",
				},
			}},
		}},
	}
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/pushes?api-version=7.1",
		c.ProjectBase(), url.PathEscape(repoID))
	if err := c.Post(ctx, u, body, nil); err != nil {
		return wrapPushErr(err, "main")
	}
	return nil
}

// refetchRepo re-reads one repository by ID. Returns nil on failure
// — the caller decides whether to keep the previous payload.
func (c *Client) refetchRepo(ctx context.Context, repoID string) *Repository {
	u := fmt.Sprintf("%s/_apis/git/repositories/%s?api-version=%s",
		c.ProjectBase(), url.PathEscape(repoID), gitAPI)
	var r Repository
	if err := c.Get(ctx, u, &r); err != nil {
		return nil
	}
	return &r
}

// resolveProjectID looks up a project by name and returns its id.
func (c *Client) resolveProjectID(ctx context.Context, name string) (string, error) {
	projects, err := c.ListProjects(ctx)
	if err != nil {
		return "", fmt.Errorf("list projects: %w", err)
	}
	for _, p := range projects {
		if strings.EqualFold(p.Name, name) {
			return p.ID, nil
		}
	}
	return "", fmt.Errorf("project not found: %s", name)
}

// GetFile downloads a single file from a repo at branch as text.
func (c *Client) GetFile(ctx context.Context, repoID, branch, path string) (string, error) {
	q := url.Values{}
	q.Set("api-version", gitAPI)
	q.Set("path", path)
	q.Set("download", "true")
	q.Set("includeContent", "true")
	q.Set("versionDescriptor.version", branch)
	q.Set("versionDescriptor.versionType", "branch")
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/items?%s", c.ProjectBase(), url.PathEscape(repoID), q.Encode())
	return c.GetRaw(ctx, u)
}

// GetFileAtCommit fetches a file's content at a specific commit SHA.
// Same as GetFile but uses versionType=commit so we can read older
// versions for diffs.
func (c *Client) GetFileAtCommit(ctx context.Context, repoID, commitSHA, path string) (string, error) {
	q := url.Values{}
	q.Set("api-version", gitAPI)
	q.Set("path", path)
	q.Set("download", "true")
	q.Set("includeContent", "true")
	q.Set("versionDescriptor.version", commitSHA)
	q.Set("versionDescriptor.versionType", "commit")
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/items?%s",
		c.ProjectBase(), url.PathEscape(repoID), q.Encode())
	return c.GetRaw(ctx, u)
}

// GetCommit returns details about a single commit, including the
// parent SHAs needed to compute a diff.
func (c *Client) GetCommit(ctx context.Context, repoID, commitID string) (*Commit, error) {
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/commits/%s?api-version=%s",
		c.ProjectBase(), url.PathEscape(repoID), url.PathEscape(commitID), gitAPI)
	var commit Commit
	if err := c.Get(ctx, u, &commit); err != nil {
		return nil, err
	}
	return &commit, nil
}

// GetCommitChanges returns the file changes that happened in a commit.
func (c *Client) GetCommitChanges(ctx context.Context, repoID, commitID string) ([]CommitChange, error) {
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/commits/%s/changes?api-version=%s",
		c.ProjectBase(), url.PathEscape(repoID), url.PathEscape(commitID), gitAPI)
	var resp struct {
		Changes []CommitChange `json:"changes"`
	}
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Changes, nil
}

// ListCommits returns recent commits on a branch.
func (c *Client) ListCommits(ctx context.Context, repoID, branch string, top int) ([]Commit, error) {
	if top <= 0 {
		top = 30
	}
	q := url.Values{}
	q.Set("api-version", gitAPI)
	q.Set("searchCriteria.itemVersion.version", branch)
	q.Set("searchCriteria.itemVersion.versionType", "branch")
	q.Set("searchCriteria.$top", itoa(top))
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/commits?%s", c.ProjectBase(), url.PathEscape(repoID), q.Encode())
	var resp list[Commit]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}
