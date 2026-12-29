package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// version is set by the release build.
var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(version)
			return
		case "setup":
			if err := runSetup(); err != nil {
				fmt.Fprintf(os.Stderr, "trails: %v\n", err)
				os.Exit(1)
			}
			return
		case "mcp":
		default:
			fmt.Fprintf(os.Stderr, "trails: unknown command %q; use setup, mcp or version, or none for the app\n", os.Args[1])
			os.Exit(2)
		}
	}
	cfg, err := loadConfig(os.Getenv, configPath(os.Getenv))
	if err != nil {
		fmt.Fprintf(os.Stderr, "trails: %v\n", err)
		os.Exit(1)
	}
	jira := createJira(cfg, &http.Client{Timeout: 20 * time.Second}) // no timeout would leave a hung request holding the busy lock
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := runMCP(jira, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "trails: %v\n", err)
			os.Exit(1)
		}
		return
	}
	load := func() ([]Ticket, error) {
		ts, err := loadTickets(jira.SearchTickets, jira.Branches, jira.PullRequests, cfg.JQL)
		if me, merr := jira.Myself(); merr == nil { // unknown: every assignee's name shows
			for i := range ts {
				ts[i].Mine = ts[i].Assignee != nil && ts[i].Assignee.AccountID == me
			}
		}
		return ts, err
	}
	actions, err := withKeymap(appActions(cfg, statePath(os.Getenv), jira, writeClipboard, openBrowser), cfg.Keymap)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trails: %v\n", err)
		os.Exit(1)
	}
	m := newModel(load, actions)
	m.cfg = cfg
	m.loadDetail = jira.IssueDetail
	for id := range cfg.Keymap {
		if why, gone := removedActions[id]; gone {
			m.status = statusMsg{fmt.Sprintf("keymap: %q no longer exists, %s; remove it from the config", id, why), true}
		}
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "trails: %v\n", err)
		os.Exit(1)
	}
}

// appActions is every action in the order the footer and help list them; the README screenshot draws the same list.
func appActions(cfg Config, statePath string, jira *Jira, copy, open func(string) error) []Action {
	return []Action{
		copyBranch(copy),
		copyTicket(cfg.BaseURL, copy),
		openTicket(cfg.BaseURL, open),
		openBitbucket(open),
		transitionTicket(cfg.BaseURL, cfg.StatusTargets, jira.Transitions, jira.Transition, open),
		assignTicket(jira.AssignableUsers, jira.Myself, jira.Assign),
		openPR(cfg.PRTargets, statePath, open),
		newBranch(open),
	}
}
