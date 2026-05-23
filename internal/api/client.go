// Package api is a thin wrapper around Azure DevOps REST endpoints
// used by the TUI. It uses Personal Access Token (PAT) basic auth.
//
// Note: the public Azure DevOps SDK is heavy and pulls in a lot of
// generated code. Since we only touch a small surface (pipelines,
// builds, repos, PRs) we hand-roll the client here.
package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const userAgent = "azdo-tui/0.1"

// Client talks to one Azure DevOps organization.
type Client struct {
	Organization string
	Project      string
	HTTP         *http.Client
	authHeader   string
}

// NewClient constructs a client bound to one org/project.
// project may be empty — endpoints that need it will fail at call time.
func NewClient(org, project, pat string) *Client {
	token := base64.StdEncoding.EncodeToString([]byte(":" + pat))
	return &Client{
		Organization: org,
		Project:      project,
		authHeader:   "Basic " + token,
		HTTP: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// SetPAT swaps the credential the client uses for all subsequent
// requests. Used by the in-TUI "paste a new PAT" flow when the user's
// previous token expired — we update the in-memory header so the very
// next API call uses the new value, without having to re-launch.
func (c *Client) SetPAT(pat string) {
	token := base64.StdEncoding.EncodeToString([]byte(":" + pat))
	c.authHeader = "Basic " + token
}

// Base returns "https://dev.azure.com/{org}".
func (c *Client) Base() string {
	return "https://dev.azure.com/" + url.PathEscape(c.Organization)
}

// PlatformBase returns "https://vssps.dev.azure.com/{org}". This is
// a separate hostname used by Azure DevOps identity / token services
// (e.g. the PAT lifecycle API at /_apis/tokens/pats), not the same
// host that serves dev.azure.com/{org}/{project}/_apis/git/...
func (c *Client) PlatformBase() string {
	return "https://vssps.dev.azure.com/" + url.PathEscape(c.Organization)
}

// ProjectBase returns "https://dev.azure.com/{org}/{project}".
func (c *Client) ProjectBase() string {
	return c.Base() + "/" + url.PathEscape(c.Project)
}

// Get does a GET and decodes into out.
func (c *Client) Get(ctx context.Context, rawurl string, out any) error {
	return c.do(ctx, http.MethodGet, rawurl, nil, out)
}

// Post does a POST with a JSON body and decodes into out.
func (c *Client) Post(ctx context.Context, rawurl string, body, out any) error {
	return c.do(ctx, http.MethodPost, rawurl, body, out)
}

// Patch does a PATCH with a JSON body.
func (c *Client) Patch(ctx context.Context, rawurl string, body, out any) error {
	return c.do(ctx, http.MethodPatch, rawurl, body, out)
}

// GetRaw retrieves a raw text resource (used for build logs).
func (c *Client) GetRaw(ctx context.Context, rawurl string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawurl, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", c.authHeader)
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/plain")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("azdo %s: %d — %s", rawurl, resp.StatusCode, truncate(string(body), 200))
	}
	return string(body), nil
}

func (c *Client) do(ctx context.Context, method, rawurl string, in, out any) error {
	var rdr io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawurl, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.authHeader)
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		// Azure DevOps sometimes returns HTML on auth failure — give a
		// useful hint instead of dumping the page.
		if strings.HasPrefix(strings.TrimSpace(string(body)), "<") {
			if resp.StatusCode == http.StatusNonAuthoritativeInfo || resp.StatusCode == http.StatusUnauthorized {
				return fmt.Errorf("azdo %s: authentication failed (check your PAT scopes)", rawurl)
			}
			return fmt.Errorf("azdo %s: %d (non-JSON response)", rawurl, resp.StatusCode)
		}
		return fmt.Errorf("azdo %s: %d — %s", rawurl, resp.StatusCode, truncate(string(body), 240))
	}
	if out == nil || len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode %s: %w", rawurl, err)
	}
	return nil
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
