package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/dutraph/azdo-tui/internal/api"
	"github.com/dutraph/azdo-tui/internal/config"
	"github.com/dutraph/azdo-tui/internal/ui"
	"github.com/dutraph/azdo-tui/internal/version"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "login":
			if err := config.RunLoginWizard(); err != nil {
				fmt.Fprintf(os.Stderr, "login failed: %v\n", err)
				os.Exit(1)
			}
			return
		case "pat":
			// `azdo pat` opens the browser to the Azure DevOps PAT
			// creation page for the configured org, lists the scopes
			// you need, then reads the new token from stdin and saves
			// it. Useful when your existing token has expired and
			// you don't want to redo the whole `azdo login` flow.
			if err := config.RunPATWizard(); err != nil {
				fmt.Fprintf(os.Stderr, "pat: %v\n", err)
				os.Exit(1)
			}
			return
		case "orgs":
			// `azdo orgs` lists every configured org, starring the
			// active one. Used for sanity-checking what you've
			// `azdo login`-ed into.
			if err := config.ListOrgs(); err != nil {
				fmt.Fprintf(os.Stderr, "orgs: %v\n", err)
				os.Exit(1)
			}
			return
		case "switch":
			// `azdo switch <name>` makes <name> the active org. The
			// TUI also exposes :org for the same thing but with a
			// picker — handy from the shell when you know the name.
			if len(os.Args) < 3 {
				fmt.Fprintln(os.Stderr, "switch: missing org name (run `azdo orgs` to see available)")
				os.Exit(1)
			}
			if err := config.SwitchOrg(os.Args[2]); err != nil {
				fmt.Fprintf(os.Stderr, "switch: %v\n", err)
				os.Exit(1)
			}
			return
		case "version", "-v", "--version":
			fmt.Printf("azdo %s — TUI for Azure DevOps\n", version.String())
			return
		case "help", "-h", "--help":
			printHelp()
			return
		}
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "could not load config: %v\n", err)
		fmt.Fprintln(os.Stderr, "run `azdo login` to set up your Azure DevOps credentials.")
		os.Exit(1)
	}

	client := api.NewClient(cfg.Organization, cfg.Project, cfg.PAT)

	model := ui.New(cfg, client)
	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println(`azdo — TUI for Azure DevOps

Usage:
  azdo                  launch the TUI
  azdo login            add a new org (or update an existing one)
                        and set it active
  azdo orgs             list configured orgs (star = active)
  azdo switch <name>    switch the active org
  azdo pat              terminal-only PAT rotation for the active org
  azdo version          show version
  azdo help             this help

Inside the TUI, press ? for keybindings. Useful commands in :
  :pat    rotate / create PAT for the active org
  :org    switch active org (picker)
  :orgs   alias of :org`)
}
