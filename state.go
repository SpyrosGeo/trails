package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// statePath is the file for what trails remembers between runs, beside the config file.
func statePath(getenv func(string) string) string {
	path, _ := configPaths(getenv)
	return filepath.Join(filepath.Dir(path), "state.json")
}

// lastTargets maps each repo to the target branch last used there that prTargets does not list. A missing or
// unreadable file counts as nothing remembered.
func lastTargets(path string) map[string]string {
	var s struct {
		LastTargets map[string]string `json:"lastTargets"`
	}
	if data, err := os.ReadFile(path); err == nil {
		json.Unmarshal(data, &s)
	}
	if s.LastTargets == nil {
		return map[string]string{}
	}
	return s.LastTargets
}

func saveLastTarget(path, repo, target string) error {
	last := lastTargets(path)
	last[repo] = target
	data, err := json.Marshal(last)
	if err != nil {
		return err
	}
	return writeConfig(path, map[string]json.RawMessage{"lastTargets": data})
}
