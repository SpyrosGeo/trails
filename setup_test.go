package main

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// fakeSetup runs configure with typed input, a Jira that accepts token "good", and records claude commands,
// marking the quiet ones; addErr is what claude mcp add returns.
func fakeSetup(t *testing.T, dir, input string, claude bool, addErr ...error) (out string, runs []string, err error) {
	t.Helper()
	var b strings.Builder
	in := bufio.NewReader(strings.NewReader(input))
	err = configure(setupEnv{
		in: in, out: &b,
		secret: func() (string, error) { return readLine(in) },
		getenv: envOf(map[string]string{"XDG_CONFIG_HOME": dir}),
		myself: func(c Config) error {
			if c.Token != "good" {
				return errors.New("Jira rejected credentials (401)")
			}
			return nil
		},
		lookPath: func(string) (string, error) {
			if !claude {
				return "", errors.New("not found")
			}
			return "/bin/claude", nil
		},
		run: func(quiet bool, name string, args ...string) error {
			cmd := name + " " + strings.Join(args, " ")
			if quiet {
				cmd = "(quiet) " + cmd
			}
			runs = append(runs, cmd)
			if args[1] == "add" && len(addErr) > 0 {
				return addErr[0]
			}
			return nil
		},
		exe: "/home/u/.local/bin/trails",
	})
	return b.String(), runs, err
}

func TestSetupSavesLoginAndRegisters(t *testing.T) {
	dir := t.TempDir()
	_, runs, err := fakeSetup(t, dir, "https://x.atlassian.net/\nme@x\ngood\n\n", true)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "trails", "config.json")
	// Windows has no Unix modes (Go reports 0666); the profile folder's ACL keeps the file private there
	if fi, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("config %v %v", fi, err)
	}
	c, err := loadConfig(envOf(nil), path)
	if err != nil || c.BaseURL != "https://x.atlassian.net" || c.Email != "me@x" || c.Token != "good" {
		t.Errorf("saved %+v %v", c, err)
	}
	want := []string{"(quiet) claude mcp remove -s user trails", "claude mcp add -s user trails -- /home/u/.local/bin/trails mcp"}
	if !reflect.DeepEqual(runs, want) {
		t.Errorf("ran %q", runs)
	}
}

func TestSetupRerunKeepsValuesAndOtherFields(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "branch-tui", "config.json")
	os.MkdirAll(filepath.Dir(old), 0o700)
	os.WriteFile(old, []byte(`{"baseUrl":"https://x","email":"me@x","token":"good","jql":"project = A"}`), 0o644)
	out, runs, err := fakeSetup(t, dir, "\n\n\nn\n", true) // Enter keeps all three, then no to registering
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Jira URL [https://x]") || !strings.Contains(out, "saved; Enter keeps it") || strings.Contains(out, "good") {
		t.Errorf("prompts %q", out)
	}
	c, err := loadConfig(envOf(nil), filepath.Join(dir, "trails", "config.json"))
	if err != nil || c.Token != "good" || c.JQL != "project = A" {
		t.Errorf("kept %+v %v", c, err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old config left behind: %v", err)
	}
	if len(runs) != 0 {
		t.Errorf("registered after no: %q", runs)
	}
}

func TestSetupRejectedLoginSavesNothing(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := fakeSetup(t, dir, "https://x\nme@x\nbad\n", true); err == nil || !strings.Contains(err.Error(), "nothing was saved") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "trails")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("wrote something: %v", err)
	}
}

func TestSetupWithoutClaudeSaysHow(t *testing.T) {
	out, runs, err := fakeSetup(t, t.TempDir(), "https://x\nme@x\ngood\n", false)
	if err != nil || len(runs) != 0 || !strings.Contains(out, "claude mcp add -s user trails -- /home/u/.local/bin/trails mcp") {
		t.Errorf("got %v %q %q", err, runs, out)
	}
}

func TestConfigPathFallsBackToOldName(t *testing.T) {
	dir := t.TempDir()
	env := envOf(map[string]string{"XDG_CONFIG_HOME": dir})
	if got := configPath(env); got != filepath.Join(dir, "trails", "config.json") {
		t.Errorf("no file: %s", got)
	}
	old := filepath.Join(dir, "branch-tui", "config.json")
	os.MkdirAll(filepath.Dir(old), 0o700)
	os.WriteFile(old, []byte(`{}`), 0o600)
	if got := configPath(env); got != old {
		t.Errorf("old only: %s", got)
	}
}

func TestEnvWinsOverSavedLogin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{"baseUrl":"https://file","email":"file@x","token":"file"}`), 0o600)
	c, err := loadConfig(envOf(map[string]string{"JIRA_API_TOKEN": "env"}), path)
	if err != nil || c.Token != "env" || c.Email != "file@x" || c.BaseURL != "https://file" {
		t.Errorf("got %+v %v", c, err)
	}
}

func TestSetupFailedAddSaysHowToRetry(t *testing.T) {
	_, _, err := fakeSetup(t, t.TempDir(), "https://x\nme@x\ngood\n\n", true, errors.New("exit status 1"))
	want := "claude mcp add: exit status 1; any earlier registration was removed, if there was one, so to add it run: claude mcp add -s user trails -- '/home/u/.local/bin/trails' mcp"
	if err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
}
