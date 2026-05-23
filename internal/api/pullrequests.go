package api

import (
	"context"
	"fmt"
	"net/url"
)

// ListPullRequests lists PRs for a repository.
//
// status: "active", "completed", "abandoned", or "all". Empty defaults
// to "active". Results come back sorted by creation date descending,
// so freshly created PRs are at the top — earlier we were silently
// dropping new PRs once a repo had >100 of them, so we bump $top here.
func (c *Client) ListPullRequests(ctx context.Context, repoID, status string) ([]PullRequest, error) {
	q := url.Values{}
	q.Set("api-version", gitAPI)
	if status == "" {
		status = "active"
	}
	q.Set("searchCriteria.status", status)
	q.Set("$top", "200")
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/pullrequests?%s", c.ProjectBase(), url.PathEscape(repoID), q.Encode())
	var resp list[PullRequest]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// GetPullRequest loads a single PR by ID.
func (c *Client) GetPullRequest(ctx context.Context, repoID string, prID int) (*PullRequest, error) {
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/pullrequests/%d?api-version=%s",
		c.ProjectBase(), url.PathEscape(repoID), prID, gitAPI)
	var pr PullRequest
	if err := c.Get(ctx, u, &pr); err != nil {
		return nil, err
	}
	return &pr, nil
}

// ListPullRequestIterations returns the iterations (snapshots) of a PR.
// Each iteration corresponds to a push to the source branch. The
// returned slice is in chronological order; the last one is the most
// recent — that's what we usually want to diff against the merge base.
func (c *Client) ListPullRequestIterations(ctx context.Context, repoID string, prID int) ([]PullRequestIteration, error) {
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/pullrequests/%d/iterations?api-version=%s",
		c.ProjectBase(), url.PathEscape(repoID), prID, gitAPI)
	var resp list[PullRequestIteration]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// GetPullRequestIterationChanges returns the file-level changes
// introduced by one iteration of a PR. Passing the latest iteration's
// ID gives you the cumulative set of changes proposed by the PR.
func (c *Client) GetPullRequestIterationChanges(ctx context.Context, repoID string, prID, iterationID int) ([]PRChange, error) {
	u := fmt.Sprintf(
		"%s/_apis/git/repositories/%s/pullrequests/%d/iterations/%d/changes?api-version=%s&$top=2000",
		c.ProjectBase(), url.PathEscape(repoID), prID, iterationID, gitAPI)
	// The endpoint returns { "changeEntries": [...] } rather than the
	// usual { "value": [...] } envelope — old quirk of the iteration
	// API, kept for backwards compat — so we unmarshal directly.
	var resp struct {
		ChangeEntries []PRChange `json:"changeEntries"`
	}
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.ChangeEntries, nil
}

// ListThreads returns the discussion threads of a PR.
func (c *Client) ListThreads(ctx context.Context, repoID string, prID int) ([]Thread, error) {
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/pullrequests/%d/threads?api-version=%s",
		c.ProjectBase(), url.PathEscape(repoID), prID, gitAPI)
	var resp list[Thread]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// Vote casts the current user's vote on a PR.
// vote: 10 approve, 5 approve with suggestions, 0 reset, -5 waiting, -10 reject.
// reviewerID can be obtained from the PR's Reviewers list or "me" via the connection data endpoint.
func (c *Client) Vote(ctx context.Context, repoID string, prID int, reviewerID string, vote int) error {
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/pullrequests/%d/reviewers/%s?api-version=%s",
		c.ProjectBase(), url.PathEscape(repoID), prID, url.PathEscape(reviewerID), gitAPI)
	body := map[string]any{
		"vote": vote,
		"id":   reviewerID,
	}
	// PUT is the right verb here, but our helper covers it through PATCH-shaped
	// JSON-body calls. Use a small inline wrapper instead.
	return c.put(ctx, u, body)
}

// Me returns the current authenticated user's ID and display name.
func (c *Client) Me(ctx context.Context) (id, name string, err error) {
	u := fmt.Sprintf("%s/_apis/connectionData?api-version=%s", c.Base(), gitAPI)
	var resp struct {
		AuthenticatedUser struct {
			ID         string `json:"id"`
			ProviderDisplayName string `json:"providerDisplayName"`
		} `json:"authenticatedUser"`
	}
	if err := c.Get(ctx, u, &resp); err != nil {
		return "", "", err
	}
	return resp.AuthenticatedUser.ID, resp.AuthenticatedUser.ProviderDisplayName, nil
}

// put is a small variant of do() for PUT verbs used by the vote endpoint.
func (c *Client) put(ctx context.Context, rawurl string, in any) error {
	// We inline this because the public helpers only expose GET/POST/PATCH;
	// keeping the surface area minimal but still supporting PUT here.
	return c.doMethod(ctx, "PUT", rawurl, in)
}

func (c *Client) doMethod(ctx context.Context, method, rawurl string, in any) error {
	return c.do(ctx, method, rawurl, in, nil)
}
