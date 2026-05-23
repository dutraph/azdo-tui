// PAT lifecycle — Azure DevOps lets a Personal Access Token create
// other PATs on its owner's behalf, provided the token doing the call
// carries the `vso.tokens` scope. We use that to drive the in-TUI
// "create a new PAT" flow: no browser, no copy/paste, the user just
// picks scopes + an expiry from the terminal and we both save the
// new token to config and hot-swap the client's auth header.
package api

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// tokensAPI is the api-version for the PAT lifecycle endpoint. It
// lives at vssps.dev.azure.com, not the regular dev.azure.com host —
// see Client.PlatformBase().
const tokensAPI = "7.1-preview.1"

// PATToken mirrors the patToken sub-object Azure DevOps returns from
// the /_apis/tokens/pats endpoint. The Token field is populated *only*
// on a fresh create — subsequent GETs return everything except Token,
// because Azure shows the value exactly once.
type PATToken struct {
	DisplayName     string    `json:"displayName"`
	ValidTo         time.Time `json:"validTo"`
	ValidFrom       time.Time `json:"validFrom"`
	Scope           string    `json:"scope"`
	TargetAccounts  []string  `json:"targetAccounts"`
	Token           string    `json:"token"`           // only set on create
	AuthorizationID string    `json:"authorizationId"` // GUID for later revoke/update
}

// patCreateResp is the envelope returned by POST /_apis/tokens/pats.
// On a validation failure Azure DevOps still returns HTTP 200 with
// patTokenError set to a non-"none" string ("displayNameRequired",
// "invalidScope", "userNotInOrganization", …), so the caller has to
// check both the network error AND that string.
type patCreateResp struct {
	PATToken      PATToken `json:"patToken"`
	PATTokenError string   `json:"patTokenError"`
}

// CreatePATInput is the user-supplied bundle of options for a new PAT.
type CreatePATInput struct {
	DisplayName string
	Scopes      []string // e.g. "vso.code_write"
	ValidDays   int      // converted to ValidTo = now + N days, UTC
	AllOrgs     bool
}

// CreatePAT calls POST /_apis/tokens/pats with the user's options and
// returns the new PATToken. The caller is responsible for persisting
// the returned token.Token (only available on this single response)
// and calling Client.SetPAT to make subsequent API calls use it.
//
// Requires the *current* PAT to carry the "Tokens (read & manage) →
// vso.tokens" scope. Without it the platform service returns 401/403
// and we surface a clear hint pointing the user to that scope.
func (c *Client) CreatePAT(ctx context.Context, in CreatePATInput) (*PATToken, error) {
	if strings.TrimSpace(in.DisplayName) == "" {
		return nil, fmt.Errorf("display name is required")
	}
	if len(in.Scopes) == 0 {
		return nil, fmt.Errorf("pick at least one scope")
	}
	if in.ValidDays <= 0 {
		in.ValidDays = 60
	}
	// Azure DevOps enforces a max validity that varies per tenant
	// policy (often 90, 180 or 365). We clamp to 365 here as a
	// "never higher than this" guardrail — the server will still
	// reject anything above the tenant policy with a clear error.
	if in.ValidDays > 365 {
		in.ValidDays = 365
	}

	body := map[string]any{
		"displayName": in.DisplayName,
		"scope":       strings.Join(in.Scopes, " "),
		"validTo":     time.Now().UTC().Add(time.Duration(in.ValidDays) * 24 * time.Hour).Format(time.RFC3339),
		"allOrgs":     in.AllOrgs,
	}

	u := fmt.Sprintf("%s/_apis/tokens/pats?api-version=%s",
		c.PlatformBase(), tokensAPI)

	var resp patCreateResp
	if err := c.Post(ctx, u, body, &resp); err != nil {
		// 401/403 almost always means the current PAT lacks the
		// vso.tokens scope; give a clear hint.
		if isAuthFailure(err) {
			return nil, fmt.Errorf("can't create PATs with the current token — it doesn't have the 'Tokens (read & manage)' scope. Generate one manually at %s/_usersSettings/tokens with vso.tokens ticked, paste it via the Paste tab, then come back here", c.Base())
		}
		return nil, err
	}
	if resp.PATTokenError != "" && resp.PATTokenError != "none" {
		return nil, fmt.Errorf("Azure DevOps rejected the request: %s", resp.PATTokenError)
	}
	if resp.PATToken.Token == "" {
		return nil, fmt.Errorf("Azure DevOps returned an empty token (response missing patToken.token)")
	}
	return &resp.PATToken, nil
}

// isAuthFailure inspects a transport error from c.do() / c.Post() and
// reports whether the failure was caused by the current PAT lacking
// permission. We pattern-match on the error text because we don't
// thread the HTTP status all the way out of do().
func isAuthFailure(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "401") ||
		strings.Contains(s, "403") ||
		strings.Contains(s, "authentication failed")
}

// AllScopes is the curated list of scopes the create-PAT form exposes.
// Order matters — items appear in this order in the UI. The
// "Recommended" column flags the set we tick by default so the user
// who just hits ⏎ ends up with a working PAT.
type ScopeChoice struct {
	Key         string
	Label       string
	Description string
	Recommended bool
}

// CuratedScopes is what the TUI form lists. We deliberately don't
// surface the entire ~50-scope catalog Azure DevOps supports — most
// users only ever need this handful, and a long list would make the
// form unusable. If someone needs an exotic scope they can still go
// through the web UI and paste the resulting token via Paste mode.
func CuratedScopes() []ScopeChoice {
	return []ScopeChoice{
		{
			Key: "vso.build_execute", Label: "Pipelines",
			Description: "list pipelines · runs · queue / retry / cancel",
			Recommended: true,
		},
		{
			Key: "vso.code_write", Label: "Code (write)",
			Description: "repos · branches · files · commits · PR vote",
			Recommended: true,
		},
		{
			Key: "vso.code_status", Label: "Code (status)",
			Description: "PR status / policy reads",
			Recommended: true,
		},
		{
			Key: "vso.release_execute", Label: "Release / Approvals",
			Description: "list & act on approval gates",
			Recommended: true,
		},
		{
			Key: "vso.project", Label: "Project & team (read)",
			Description: "project list + metadata",
			Recommended: true,
		},
		{
			Key: "vso.tokens", Label: "Tokens (manage)",
			Description: "needed if you want to create more PATs from azdo-tui",
			Recommended: false,
		},
		{
			Key: "vso.work_write", Label: "Work items (write)",
			Description: "Boards / work items (future use)",
			Recommended: false,
		},
		{
			Key: "vso.packaging_write", Label: "Packaging (write)",
			Description: "Artifacts feeds (future use)",
			Recommended: false,
		},
	}
}

