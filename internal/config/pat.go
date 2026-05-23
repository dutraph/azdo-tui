package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// RunPATWizard walks the user through creating a Personal Access Token
// for the configured (or prompted) Azure DevOps organization and
// persisting it to the on-disk config.
//
// Azure DevOps does not expose a way to create PATs from PAT-only
// credentials (the tokens API requires Entra/AAD auth), so we can't
// just generate one programmatically. Instead, we print the URL where
// the user can create one in their browser, list the scopes they
// should tick, then read the resulting token back from stdin and save
// it. The whole flow stays inside the terminal — no auto-launching
// the browser, no GUI surprises.
func RunPATWizard() error {
	reader := bufio.NewReader(os.Stdin)

	existing, _ := Load()
	cfg := Config{}
	if existing != nil {
		cfg = *existing
	}

	if cfg.Organization == "" {
		org := prompt(reader, "Organization", "")
		if org == "" {
			return errors.New("organization is required")
		}
		cfg.Organization = org
	}

	patURL := PATCreateURL(cfg.Organization)

	fmt.Println("Create a Personal Access Token")
	fmt.Println("──────────────────────────────")
	fmt.Println("Create one in your browser at this URL (or use :pat inside the TUI):")
	fmt.Println("  " + patURL)
	fmt.Println()
	fmt.Println("Click \"+ New Token\" and tick at least these scopes")
	fmt.Println("(everything azdo can drive needs them):")
	fmt.Println("  · Build (read & execute)             vso.build_execute")
	fmt.Println("  · Code (read, write & manage)        vso.code_write + vso.code_status")
	fmt.Println("  · Release (read, write & execute)    vso.release_execute")
	fmt.Println("  · Project & Team (read)              vso.project")
	fmt.Println()
	fmt.Println("Once it's created, copy the token value and paste it below.")
	fmt.Println("Tip: the value is shown ONLY once — Azure DevOps will not let")
	fmt.Println("     you read it again, so keep this window open until you've")
	fmt.Println("     pasted it.")
	fmt.Println()

	token := prompt(reader, "Paste the new PAT here", "")
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("no PAT entered — aborting")
	}
	cfg.PAT = token

	if cfg.CloneProtocol == "" {
		cfg.CloneProtocol = "https"
	}

	if err := Save(&cfg); err != nil {
		return err
	}

	p, _ := Path()
	fmt.Printf("\nSaved new PAT to %s\n", p)
	fmt.Println("Run `azdo` to start the TUI.")
	return nil
}
