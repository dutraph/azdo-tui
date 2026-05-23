package api

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const pipelinesAPI = "7.1-preview.1"
const buildsAPI = "7.1-preview.7"
const approvalsAPI = "7.2-preview.1"

// ListPipelines returns every pipeline definition in the project.
func (c *Client) ListPipelines(ctx context.Context) ([]Pipeline, error) {
	u := fmt.Sprintf("%s/_apis/pipelines?api-version=%s", c.ProjectBase(), pipelinesAPI)
	var resp list[Pipeline]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// ListRuns returns the most recent runs of a pipeline.
func (c *Client) ListRuns(ctx context.Context, pipelineID int) ([]Run, error) {
	u := fmt.Sprintf("%s/_apis/pipelines/%d/runs?api-version=%s", c.ProjectBase(), pipelineID, pipelinesAPI)
	var resp list[Run]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// GetRun returns details on one run.
func (c *Client) GetRun(ctx context.Context, pipelineID, runID int) (*Run, error) {
	u := fmt.Sprintf("%s/_apis/pipelines/%d/runs/%d?api-version=%s", c.ProjectBase(), pipelineID, runID, pipelinesAPI)
	var r Run
	if err := c.Get(ctx, u, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// QueueRun triggers a new run for a pipeline. branch can be empty
// (default), otherwise pass the short branch name (e.g. "main"). Kept
// for backwards compatibility; prefer QueueRunWithOptions for new
// callers that need parameters / stagesToSkip.
func (c *Client) QueueRun(ctx context.Context, pipelineID int, branch string) (*Run, error) {
	return c.QueueRunWithOptions(ctx, pipelineID, QueueRunOptions{Branch: branch})
}

// QueueRunWithOptions triggers a new run with full control over
// branch, template parameters, stages-to-skip and pipeline variables.
// The request body shape matches what the Azure DevOps "Run pipeline"
// dialog in the web UI sends.
func (c *Client) QueueRunWithOptions(ctx context.Context, pipelineID int, opts QueueRunOptions) (*Run, error) {
	u := fmt.Sprintf("%s/_apis/pipelines/%d/runs?api-version=%s", c.ProjectBase(), pipelineID, pipelinesAPI)

	body := map[string]any{}
	if opts.Branch != "" {
		body["resources"] = map[string]any{
			"repositories": map[string]any{
				"self": map[string]any{
					"refName": "refs/heads/" + opts.Branch,
				},
			},
		}
	}
	if len(opts.TemplateParameters) > 0 {
		body["templateParameters"] = opts.TemplateParameters
	}
	if len(opts.StagesToSkip) > 0 {
		body["stagesToSkip"] = opts.StagesToSkip
	}
	if len(opts.Variables) > 0 {
		// Variables in the Pipelines REST API are an object of objects:
		//   { "myVar": { "value": "abc", "isSecret": false } }
		vars := make(map[string]any, len(opts.Variables))
		for k, v := range opts.Variables {
			vars[k] = map[string]any{"value": v}
		}
		body["variables"] = vars
	}

	var r Run
	if err := c.Post(ctx, u, body, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetPipeline fetches the full pipeline definition including the YAML
// path + the repository it lives in. Used by the "edit this
// pipeline's YAML" and "run with parameters" flows so they know where
// to download the source file from.
func (c *Client) GetPipeline(ctx context.Context, pipelineID int) (*PipelineConfig, error) {
	u := fmt.Sprintf("%s/_apis/pipelines/%d?api-version=%s", c.ProjectBase(), pipelineID, pipelinesAPI)
	var p PipelineConfig
	if err := c.Get(ctx, u, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// CancelBuild marks a build as cancelling. Run IDs in the Pipelines
// REST API are also valid Build IDs, so we reuse them here.
func (c *Client) CancelBuild(ctx context.Context, buildID int) error {
	u := fmt.Sprintf("%s/_apis/build/builds/%d?api-version=%s", c.ProjectBase(), buildID, buildsAPI)
	body := map[string]any{"status": "cancelling"}
	return c.Patch(ctx, u, body, nil)
}

// RetryRun re-runs a pipeline run from scratch (queue a fresh run with
// the same branch reference). Azure DevOps "Retry" in the portal also
// supports re-running failed jobs only — that requires the build API
// with a list of stagesToRetry. We expose the simple variant here.
func (c *Client) RetryRun(ctx context.Context, run *Run) (*Run, error) {
	branch := ""
	if self, ok := run.Resources.Repositories["self"]; ok {
		branch = shortBranch(self.RefName)
	}
	return c.QueueRun(ctx, run.Pipeline.ID, branch)
}

// GetTimeline returns the timeline records of a build.
func (c *Client) GetTimeline(ctx context.Context, buildID int) (*Timeline, error) {
	u := fmt.Sprintf("%s/_apis/build/builds/%d/timeline?api-version=7.1", c.ProjectBase(), buildID)
	var t Timeline
	if err := c.Get(ctx, u, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// GetLog fetches the textual contents of one log within a build.
func (c *Client) GetLog(ctx context.Context, buildID, logID int) (string, error) {
	u := fmt.Sprintf("%s/_apis/build/builds/%d/logs/%d?api-version=7.1", c.ProjectBase(), buildID, logID)
	return c.GetRaw(ctx, u)
}

// GetBuild fetches a single build/run. We use this to resolve the
// pipeline definition name and build number for approvals (the
// approval API itself only returns owner.id + owner.name, which can
// be the run name like "20260506.1" instead of the pipeline name).
func (c *Client) GetBuild(ctx context.Context, buildID int) (*Build, error) {
	u := fmt.Sprintf("%s/_apis/build/builds/%d?api-version=7.1", c.ProjectBase(), buildID)
	var b Build
	if err := c.Get(ctx, u, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// ListApprovals returns pipeline approval gates the current user can
// act on.
//
// state may be "pending", "approved", "rejected", or empty for all.
// We:
//   - ask for $expand=steps,pipeline,permissions so the response
//     includes assigned approver details and the pipeline owner name
//     — without `pipeline` in expand the Owner subobject comes back
//     empty (which made the PIPELINE column blank);
//   - send $filter=status eq <state> with NO quotes around the value
//     because Azure DevOps's $filter on this endpoint is non-OData
//     and rejects quoted strings;
//   - do a final defensive filter client-side in case the server
//     ignores the filter for whatever reason (e.g. preview API
//     versions sometimes return everything).
func (c *Client) ListApprovals(ctx context.Context, state string) ([]Approval, error) {
	q := url.Values{}
	q.Set("api-version", approvalsAPI)
	if state != "" {
		q.Set("$filter", "status eq "+state)
	}
	q.Set("$top", "100")
	q.Set("$expand", "steps,pipeline,permissions")
	u := fmt.Sprintf("%s/_apis/pipelines/approvals?%s", c.ProjectBase(), q.Encode())
	var resp list[Approval]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	out := resp.Value
	if state != "" {
		filtered := resp.Value[:0]
		for _, a := range resp.Value {
			if a.Status == state {
				filtered = append(filtered, a)
			}
		}
		out = filtered
	}

	// Enrich each approval with the pipeline definition name and the
	// run number — the approvals endpoint itself returns only an
	// "owner" reference which in many tenants is the build, not the
	// pipeline definition. One extra call per approval; cached by id
	// so repeated runs of the same build aren't re-fetched.
	seen := map[int]*Build{}
	for i := range out {
		ownerID := out[i].Pipeline.Owner.ID
		if ownerID == 0 {
			continue
		}
		if b, ok := seen[ownerID]; ok {
			if b != nil {
				out[i].PipelineName = b.Definition.Name
				out[i].BuildNumber = b.BuildNumber
				out[i].BuildID = b.ID
			}
			continue
		}
		// owner.url tells us whether to treat the id as a build or a
		// pipeline definition. If it's a build URL we hit the build
		// endpoint; otherwise we leave the original name alone.
		if isBuildURL(out[i].Pipeline.Owner.URL) || isBuildURL(out[i].Pipeline.Owner.Links.Self.Href) {
			b, err := c.GetBuild(ctx, ownerID)
			if err == nil {
				out[i].PipelineName = b.Definition.Name
				out[i].BuildNumber = b.BuildNumber
				out[i].BuildID = b.ID
				seen[ownerID] = b
				continue
			}
			seen[ownerID] = nil
		}
		// Last resort: assume owner.name is the pipeline definition
		// name as documented (this is what Azure's reference docs show).
		out[i].PipelineName = out[i].Pipeline.Owner.Name
		seen[ownerID] = nil
	}
	return out, nil
}

// isBuildURL reports whether url looks like an Azure DevOps build API
// endpoint (".../build/Builds/{id}" or ".../build/builds/{id}").
func isBuildURL(url string) bool {
	if url == "" {
		return false
	}
	lo := strings.ToLower(url)
	return strings.Contains(lo, "/build/builds/")
}

// UpdateApproval approves or rejects a single approval.
// status must be "approved" or "rejected".
func (c *Client) UpdateApproval(ctx context.Context, approvalID, status, comment string) error {
	u := fmt.Sprintf("%s/_apis/pipelines/approvals?api-version=%s", c.ProjectBase(), approvalsAPI)
	body := []map[string]any{{
		"approvalId": approvalID,
		"status":     status,
		"comment":    comment,
	}}
	return c.Patch(ctx, u, body, nil)
}

func shortBranch(ref string) string {
	const p = "refs/heads/"
	if len(ref) > len(p) && ref[:len(p)] == p {
		return ref[len(p):]
	}
	return ref
}

// itoa is a tiny helper to keep import lists tight.
func itoa(i int) string { return strconv.Itoa(i) }
