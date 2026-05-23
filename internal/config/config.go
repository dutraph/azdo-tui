// Package config is responsible for loading and persisting the user's
// Azure DevOps credentials and preferences. The PAT lives on disk in
// $XDG_CONFIG_HOME/azdo/config.yaml with 0600 permissions.
//
// Multi-org layout (current):
//
//	orgs:
//	  - name: Contoso
//	    pat: <token>
//	    project: Web
//	    clone_protocol: https
//	  - name: ContosoDev
//	    pat: <token>
//	    project: Mobile
//	active: Contoso
//
// We also still read the legacy single-org file:
//
//	organization: foo
//	pat: <token>
//	project: bar
//	clone_protocol: https
//
// and migrate it on first Load() into a single-entry orgs list.
//
// Callers don't have to know about all this — Config keeps the legacy
// top-level fields (Organization, PAT, Project, CloneProtocol)
// synchronized with the active org, so existing code reading them
// just works. The new entry points are ActiveOrg(), Orgs, SetActive,
// UpsertOrg, RemoveOrg.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Org is a single Azure DevOps organization's credentials + defaults.
type Org struct {
	Name          string `yaml:"name"`
	PAT           string `yaml:"pat"`
	Project       string `yaml:"project,omitempty"`
	CloneProtocol string `yaml:"clone_protocol,omitempty"`
}

// Config is the on-disk representation. The Organization/PAT/Project/
// CloneProtocol fields are kept as a synchronized mirror of the
// currently-active org so legacy callers don't break.
type Config struct {
	// Multi-org fields (canonical).
	Orgs   []Org  `yaml:"orgs,omitempty"`
	Active string `yaml:"active,omitempty"`

	// Legacy single-org fields. Still read on load (auto-migrated)
	// and still kept in sync with the active org so existing code
	// that reads cfg.PAT or cfg.Organization keeps working without
	// every call site having to change.
	Organization  string `yaml:"organization,omitempty"`
	Project       string `yaml:"project,omitempty"`
	PAT           string `yaml:"pat,omitempty"`
	CloneProtocol string `yaml:"clone_protocol,omitempty"`
}

// Path returns the absolute path of the config file.
func Path() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "azdo", "config.yaml"), nil
}

// Load reads the config from disk and applies any required migration.
func Load() (*Config, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no config at %s (run `azdo login`)", p)
		}
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	// Migration: if `orgs:` is empty but the legacy single-org
	// fields are populated, hoist them into a one-entry orgs list.
	if len(cfg.Orgs) == 0 {
		if cfg.Organization == "" || cfg.PAT == "" {
			return nil, errors.New("config missing organization or PAT (run `azdo login`)")
		}
		cfg.Orgs = []Org{{
			Name:          cfg.Organization,
			PAT:           cfg.PAT,
			Project:       cfg.Project,
			CloneProtocol: cfg.CloneProtocol,
		}}
		cfg.Active = cfg.Organization
	}

	// Make sure Active points at an actual org. If it doesn't, fall
	// back to the first org in the list.
	if !cfg.hasOrg(cfg.Active) {
		cfg.Active = cfg.Orgs[0].Name
	}

	// Sync the legacy top-level fields from the active org so old
	// call sites keep working.
	cfg.syncFromActive()

	if cfg.CloneProtocol == "" {
		cfg.CloneProtocol = "https"
	}
	return &cfg, nil
}

// Save writes the config back to disk with restrictive permissions.
// We persist BOTH the multi-org list AND the legacy mirror fields
// (the latter help downgrade-compat — if you replace a newer azdo
// with an older one, it can still read the file).
func Save(cfg *Config) error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	// Make sure the legacy mirror is current right before write.
	cfg.syncFromActive()
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

// ActiveOrg returns a pointer to the currently selected org, or nil
// when the config is empty. Mutating the returned pointer is fine
// (and intentional — see SetActivePAT below).
func (c *Config) ActiveOrg() *Org {
	for i := range c.Orgs {
		if c.Orgs[i].Name == c.Active {
			return &c.Orgs[i]
		}
	}
	if len(c.Orgs) > 0 {
		c.Active = c.Orgs[0].Name
		return &c.Orgs[0]
	}
	return nil
}

// SetActive switches the active org by name. Returns false if no org
// with that name is configured. On success, it syncs the legacy
// mirror fields so callers reading cfg.PAT/Organization see the new
// values immediately — no need to reload from disk.
func (c *Config) SetActive(name string) bool {
	if !c.hasOrg(name) {
		return false
	}
	c.Active = name
	c.syncFromActive()
	return true
}

// UpsertOrg adds the given org by name, or updates an existing entry
// in place. Active is left unchanged unless the org list was
// previously empty.
func (c *Config) UpsertOrg(o Org) {
	o.Name = strings.TrimSpace(o.Name)
	if o.Name == "" {
		return
	}
	for i := range c.Orgs {
		if c.Orgs[i].Name == o.Name {
			// Preserve any field the caller deliberately left empty
			// (typical when only the PAT is being rotated).
			if o.PAT == "" {
				o.PAT = c.Orgs[i].PAT
			}
			if o.Project == "" {
				o.Project = c.Orgs[i].Project
			}
			if o.CloneProtocol == "" {
				o.CloneProtocol = c.Orgs[i].CloneProtocol
			}
			c.Orgs[i] = o
			if c.Active == o.Name {
				c.syncFromActive()
			}
			return
		}
	}
	c.Orgs = append(c.Orgs, o)
	if c.Active == "" {
		c.Active = o.Name
		c.syncFromActive()
	}
}

// RemoveOrg deletes an org from the list. If it was active, we fall
// back to the first remaining one.
func (c *Config) RemoveOrg(name string) {
	out := c.Orgs[:0]
	for _, o := range c.Orgs {
		if o.Name != name {
			out = append(out, o)
		}
	}
	c.Orgs = out
	if c.Active == name {
		c.Active = ""
		if len(c.Orgs) > 0 {
			c.Active = c.Orgs[0].Name
		}
		c.syncFromActive()
	}
}

// SetActivePAT updates the PAT on the active org and syncs the
// legacy mirror. Called by the in-TUI PAT rotation flow.
func (c *Config) SetActivePAT(token string) {
	if a := c.ActiveOrg(); a != nil {
		a.PAT = token
		c.syncFromActive()
	}
}

func (c *Config) hasOrg(name string) bool {
	if name == "" {
		return false
	}
	for _, o := range c.Orgs {
		if o.Name == name {
			return true
		}
	}
	return false
}

// syncFromActive copies the active org's fields into the legacy
// top-level fields. Idempotent.
func (c *Config) syncFromActive() {
	a := c.ActiveOrg()
	if a == nil {
		return
	}
	c.Organization = a.Name
	c.PAT = a.PAT
	c.Project = a.Project
	c.CloneProtocol = a.CloneProtocol
	if c.CloneProtocol == "" {
		c.CloneProtocol = "https"
	}
}

// RunLoginWizard prompts the user for credentials on stdin. Adds a
// new org (or updates an existing one with the same name). The PAT
// is only re-prompted when the org is new or the user wants to
// rotate it — running `azdo login` repeatedly for the same org no
// longer wipes the existing token.
func RunLoginWizard() error {
	reader := bufio.NewReader(os.Stdin)

	existing, _ := Load()
	cfg := Config{}
	if existing != nil {
		cfg = *existing
	}

	fmt.Println("Azure DevOps login")
	fmt.Println("──────────────────")

	if len(cfg.Orgs) > 0 {
		fmt.Println("Configured orgs:")
		for _, o := range cfg.Orgs {
			mark := "  "
			if o.Name == cfg.Active {
				mark = "★ "
			}
			fmt.Printf("  %s%s\n", mark, o.Name)
		}
		fmt.Println()
	}

	defaultOrg := ""
	if a := cfg.ActiveOrg(); a != nil {
		defaultOrg = a.Name
	}
	orgName := prompt(reader, "Organization (new or existing)", defaultOrg)
	if orgName == "" {
		if defaultOrg == "" {
			return errors.New("organization is required")
		}
		orgName = defaultOrg
	}

	// Find or create the org in the list. We don't mutate cfg.Orgs
	// directly — that happens at the end via UpsertOrg.
	var working Org
	if existing := findOrg(cfg.Orgs, orgName); existing != nil {
		working = *existing
	} else {
		working.Name = orgName
	}

	proj := prompt(reader, "Default project (optional)", working.Project)
	if proj != "" {
		working.Project = proj
	}

	// Show where to create a PAT and what scopes to tick — only if
	// this is a new org or the user has explicitly cleared the PAT.
	// Existing orgs keep their token unless the user types a new one.
	if working.PAT == "" {
		fmt.Println()
		fmt.Println("You'll need a Personal Access Token. Create one at:")
		fmt.Println("  " + PATCreateURL(orgName))
		fmt.Println()
		fmt.Println("Tick at least these scopes:")
		fmt.Println("  · vso.build_execute    (pipelines, runs, retry/cancel)")
		fmt.Println("  · vso.code_write       (repos, files, commits, PR votes)")
		fmt.Println("  · vso.code_status      (PR status / policy)")
		fmt.Println("  · vso.release_execute  (approvals)")
		fmt.Println("  · vso.project          (project & team metadata)")
		fmt.Println("  · vso.tokens           (optional · lets the TUI create future PATs)")
		fmt.Println()
	}

	pat := prompt(reader, "Personal Access Token", maskedHint(working.PAT))
	if pat != "" {
		working.PAT = pat
	}
	if working.PAT == "" {
		return errors.New("PAT is required")
	}

	proto := prompt(reader, "Clone protocol [https/ssh]", firstNonEmpty(working.CloneProtocol, "https"))
	if proto != "ssh" {
		proto = "https"
	}
	working.CloneProtocol = proto

	cfg.UpsertOrg(working)

	// If this is the first org or the user is logging into a new
	// one without an active selection, make it active.
	if cfg.Active == "" || !cfg.hasOrg(cfg.Active) {
		cfg.Active = working.Name
	}

	// Offer to switch active to this org if it's not already
	// active — saves the user the second step.
	if cfg.Active != working.Name {
		ans := prompt(reader,
			fmt.Sprintf("Make %q the active org? [Y/n]", working.Name), "Y")
		if ans == "" || strings.EqualFold(ans, "y") || strings.EqualFold(ans, "yes") {
			cfg.Active = working.Name
		}
	}

	cfg.syncFromActive()

	if err := Save(&cfg); err != nil {
		return err
	}
	p, _ := Path()
	fmt.Printf("\nSaved to %s (active: %s)\n", p, cfg.Active)
	return nil
}

// ListOrgs is the public entry for the `azdo orgs` subcommand. Prints
// every configured org and stars the active one. Returns an error if
// no config exists yet.
func ListOrgs() error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	for _, o := range cfg.Orgs {
		mark := "  "
		if o.Name == cfg.Active {
			mark = "★ "
		}
		project := o.Project
		if project == "" {
			project = "(no default project)"
		}
		fmt.Printf("%s%-30s  %s\n", mark, o.Name, project)
	}
	return nil
}

// SwitchOrg is the entry for `azdo switch <name>`. Returns an error
// when the requested org isn't configured — listing the available
// ones so the user can correct themselves.
func SwitchOrg(name string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	if !cfg.SetActive(name) {
		names := make([]string, 0, len(cfg.Orgs))
		for _, o := range cfg.Orgs {
			names = append(names, o.Name)
		}
		return fmt.Errorf("org %q is not configured. Available: %s",
			name, strings.Join(names, ", "))
	}
	if err := Save(cfg); err != nil {
		return err
	}
	fmt.Printf("Active org is now %s\n", name)
	return nil
}

func findOrg(orgs []Org, name string) *Org {
	for i := range orgs {
		if orgs[i].Name == name {
			return &orgs[i]
		}
	}
	return nil
}

func prompt(r *bufio.Reader, label, def string) string {
	if def != "" {
		fmt.Printf("%s [%s]: ", label, def)
	} else {
		fmt.Printf("%s: ", label)
	}
	line, _ := r.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		// def may be a masked hint, in which case we want to keep the
		// original; the caller is responsible for that.
		return ""
	}
	return line
}

func maskedHint(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(s)-4) + s[len(s)-4:]
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
