package api

import (
	"context"
	"fmt"
)

// ListProjects returns every Team Project in the organization.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	u := fmt.Sprintf("%s/_apis/projects?api-version=7.1&$top=500&stateFilter=wellFormed", c.Base())
	var resp list[Project]
	if err := c.Get(ctx, u, &resp); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// SetProject points the client at a different project. Used after the
// user selects one from the Projects screen.
func (c *Client) SetProject(name string) {
	c.Project = name
}
