// URL helpers for the Azure DevOps PAT flow. The browser is deliberately
// NOT opened from here — both the CLI and TUI flows just *print* the
// URL so the user can copy it themselves. The whole "create / rotate a
// PAT" UX stays terminal-only.
package config

import (
	"net/url"
	"strings"
)

// PATCreateURL builds the URL that lands directly on Azure DevOps's
// "Create a new personal access token" dialog for the given org. The
// `_usersSettings/tokens` page is the canonical landing spot — once
// open, the user clicks "+ New Token", fills in name/scopes/expiry, and
// copies the value back.
//
// The org argument can be either a bare org name ("contoso") or a full
// URL ("https://dev.azure.com/contoso"); both are normalized.
func PATCreateURL(org string) string {
	org = strings.TrimSpace(org)
	if org == "" {
		return "https://dev.azure.com/"
	}
	// Already a full URL: trust it but strip a trailing slash.
	if strings.HasPrefix(org, "http://") || strings.HasPrefix(org, "https://") {
		u, err := url.Parse(org)
		if err == nil && u.Host != "" {
			base := strings.TrimRight(u.String(), "/")
			return base + "/_usersSettings/tokens"
		}
	}
	return "https://dev.azure.com/" + url.PathEscape(org) + "/_usersSettings/tokens"
}
