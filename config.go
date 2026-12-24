package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type Config struct {
	BaseURL string
	Email   string
	Token   string
	JQL     string
	// action id -> key, e.g. {"copy-branch": "c"}
	Keymap map[string]string
	// target branches offered when opening a PR, and shown as merge columns
	PRTargets []string
	// status names listed first, in this order; the rest follow by status category
	StatusOrder []string
	// status -> the PR target its tickets should be merged into, e.g. {"Ready for QA": "qa"}
	StatusTargets map[string]string
	// minutes between auto-refreshes; 0 turns them off
	RefreshMinutes int
}

type fileConfig struct {
	BaseURL        string            `json:"baseUrl"`
	Email          string            `json:"email"`
	Token          string            `json:"token"`
	JQL            string            `json:"jql"`
	Keymap         map[string]string `json:"keymap"`
	PRTargets      []string          `json:"prTargets"`
	StatusOrder    []string          `json:"statusOrder"`
	StatusTargets  map[string]string `json:"statusTargets"`
	RefreshMinutes json.RawMessage   `json:"refreshMinutes"` // raw: absent differs from 0, and a bad value gets its own error
}

const DefaultRefreshMinutes = 5

var DefaultPRTargets = []string{"master", "uat", "qa"}

const DefaultJQL = `assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC`

// configPath is trails' config file, or the one from before the rename while only that one exists.
func configPath(getenv func(string) string) string {
	path, old := configPaths(getenv)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(old); err == nil {
			return old // shortcut: drop this fallback once teammates have run setup after the rename
		}
	}
	return path
}

// configPaths is where the config lives, and where it lived when the app was called branch-tui.
func configPaths(getenv func(string) string) (path, old string) {
	dir := getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "trails", "config.json"), filepath.Join(dir, "branch-tui", "config.json")
}

func readFileConfig(path string) (fileConfig, error) {
	var c fileConfig
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("invalid JSON in %s: %w", path, err)
	}
	return c, nil
}

// loadConfig reads the config file; JIRA_BASE_URL, JIRA_EMAIL and JIRA_API_TOKEN win over it when set.
func loadConfig(getenv func(string) string, path string) (Config, error) {
	file, err := readFileConfig(path)
	if err != nil {
		return Config{}, err
	}
	pick := func(env, inFile string) string {
		if v := getenv(env); v != "" {
			return v
		}
		return inFile
	}
	baseURL := strings.TrimRight(pick("JIRA_BASE_URL", file.BaseURL), "/")
	email, token := pick("JIRA_EMAIL", file.Email), pick("JIRA_API_TOKEN", file.Token)
	var missing []string
	for _, m := range []struct{ value, env, key string }{{baseURL, "JIRA_BASE_URL", "baseUrl"}, {email, "JIRA_EMAIL", "email"}, {token, "JIRA_API_TOKEN", "token"}} {
		if m.value == "" {
			missing = append(missing, fmt.Sprintf("%s (or %q in %s)", m.env, m.key, path))
		}
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing configuration: %s; run `trails setup`", strings.Join(missing, ", "))
	}
	c := Config{BaseURL: baseURL, Email: email, Token: token, JQL: file.JQL, Keymap: file.Keymap, PRTargets: file.PRTargets,
		StatusOrder: file.StatusOrder, StatusTargets: file.StatusTargets, RefreshMinutes: DefaultRefreshMinutes}
	if c.JQL == "" {
		c.JQL = DefaultJQL
	}
	if len(c.PRTargets) == 0 {
		c.PRTargets = DefaultPRTargets
	}
	if len(file.RefreshMinutes) > 0 {
		if err := json.Unmarshal(file.RefreshMinutes, &c.RefreshMinutes); err != nil || c.RefreshMinutes < 0 {
			return Config{}, errors.New("refreshMinutes: must be a whole number ≥ 0")
		}
	}
	var bad []string
	for status, target := range c.StatusTargets {
		if !slices.Contains(c.PRTargets, target) {
			bad = append(bad, fmt.Sprintf("%q → %q is not in prTargets (%s)", status, target, strings.Join(c.PRTargets, ", ")))
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return Config{}, errors.New("statusTargets: " + strings.Join(bad, "; "))
	}
	return c, nil
}
