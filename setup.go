package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
)

// setupEnv is what setup touches outside its config file, swappable in tests.
type setupEnv struct {
	in       *bufio.Reader
	out      io.Writer
	secret   func() (string, error) // reads the token without echo
	getenv   func(string) string
	myself   func(Config) error // checks credentials against Jira
	lookPath func(string) (string, error)
	run      func(quiet bool, name string, args ...string) error // quiet discards the command's output
	exe      string                                              // absolute path of this binary, for the MCP registration
}

func runSetup() error {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return fmt.Errorf("finding this binary: %w", err)
	}
	in := bufio.NewReader(os.Stdin)
	return configure(setupEnv{
		in:  in,
		out: os.Stdout,
		secret: func() (string, error) {
			if !term.IsTerminal(os.Stdin.Fd()) {
				return readLine(in)
			}
			b, err := term.ReadPassword(os.Stdin.Fd())
			fmt.Println()
			return string(b), err
		},
		getenv: os.Getenv,
		myself: func(c Config) error {
			_, err := createJira(c, &http.Client{Timeout: 20 * time.Second}).Myself()
			return err
		},
		lookPath: exec.LookPath,
		run: func(quiet bool, name string, args ...string) error {
			cmd := exec.Command(name, args...)
			if !quiet {
				cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			}
			return cmd.Run()
		},
		exe: exe,
	})
}

// configure asks for the Jira login, checks it, saves it, and offers to register the MCP server with Claude Code.
func configure(e setupEnv) error {
	path, old := configPaths(e.getenv)
	from := configPath(e.getenv)
	raw, err := readRawConfig(from)
	if err != nil {
		return err
	}
	current := func(k string) string { var s string; json.Unmarshal(raw[k], &s); return s }

	fmt.Fprintf(e.out, "trails setup: your Jira login is saved to %s, readable only by you.\n", path)
	if from == old {
		fmt.Fprintf(e.out, "Settings from %s are moved there.\n", old)
	}
	baseURL, err := ask(e, "Jira URL", current("baseUrl"), "e.g. https://your-site.atlassian.net")
	if err != nil {
		return err
	}
	email, err := ask(e, "Email", current("email"), "")
	if err != nil {
		return err
	}
	token := current("token")
	hint := "create one at https://id.atlassian.com/manage-profile/security/api-tokens"
	if token != "" {
		hint = "saved; Enter keeps it"
	}
	fmt.Fprintf(e.out, "API token (%s, not shown as you type): ", hint)
	typed, err := e.secret()
	if err != nil {
		return err
	}
	if typed = strings.TrimSpace(typed); typed != "" {
		token = typed
	}
	if token == "" {
		return errors.New("an API token is needed")
	}
	baseURL = strings.TrimRight(baseURL, "/")

	fmt.Fprintln(e.out, "Checking the login with Jira…")
	if err := e.myself(Config{BaseURL: baseURL, Email: email, Token: token}); err != nil {
		return fmt.Errorf("%w; nothing was saved", err)
	}
	for k, v := range map[string]string{"baseUrl": baseURL, "email": email, "token": token} {
		raw[k], _ = json.Marshal(v)
	}
	if err := writeConfig(path, raw); err != nil {
		return err
	}
	if from == old {
		os.Remove(old)
	}
	fmt.Fprintf(e.out, "Saved %s.\n", path)
	for _, k := range []string{"JIRA_BASE_URL", "JIRA_EMAIL", "JIRA_API_TOKEN"} {
		if e.getenv(k) != "" {
			fmt.Fprintf(e.out, "Note: %s is set in your environment and wins over the saved value.\n", k)
		}
	}
	return register(e)
}

// register adds the MCP server to Claude Code at user scope, after asking.
func register(e setupEnv) error {
	if _, err := e.lookPath("claude"); err != nil {
		fmt.Fprintf(e.out, "Claude Code (claude) is not on PATH; to add the MCP server later, run: claude mcp add -s user trails -- %s mcp\n", e.exe)
		return nil
	}
	args := []string{"mcp", "add", "-s", "user", "trails", "--", e.exe, "mcp"}
	fmt.Fprintf(e.out, "Register the MCP server with Claude Code (user scope, all projects)?\n  runs: claude mcp remove -s user trails, then claude %s\n", strings.Join(args, " "))
	yes, err := confirm(e, true)
	if err != nil || !yes {
		return err
	}
	e.run(true, "claude", "mcp", "remove", "-s", "user", "trails") // fails when not registered yet, which is fine
	if err := e.run(false, "claude", args...); err != nil {
		retry := strings.Join(args[:len(args)-2], " ") + " '" + strings.ReplaceAll(e.exe, "'", `'\''`) + "' mcp" // shell-quoted for pasting
		return fmt.Errorf("claude mcp add: %w; any earlier registration was removed, if there was one, so to add it run: claude %s", err, retry)
	}
	fmt.Fprintln(e.out, "Registered. Restart Claude Code, or run /mcp, to load it.")
	return nil
}

func ask(e setupEnv, label, current, hint string) (string, error) {
	switch {
	case current != "":
		fmt.Fprintf(e.out, "%s [%s]: ", label, current)
	case hint != "":
		fmt.Fprintf(e.out, "%s (%s): ", label, hint)
	default:
		fmt.Fprintf(e.out, "%s: ", label)
	}
	s, err := readLine(e.in)
	if err != nil {
		return "", err
	}
	if s == "" {
		s = current
	}
	if s == "" {
		return "", fmt.Errorf("%s is needed", strings.ToLower(label))
	}
	return s, nil
}

// confirm asks [Y/n] or [y/N]; Enter takes the default.
func confirm(e setupEnv, def bool) (bool, error) {
	if def {
		fmt.Fprint(e.out, "[Y/n] ")
	} else {
		fmt.Fprint(e.out, "[y/N] ")
	}
	s, err := readLine(e.in)
	if err != nil {
		return false, err
	}
	switch strings.ToLower(s) {
	case "":
		return def, nil
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

func readLine(r *bufio.Reader) (string, error) {
	s, err := r.ReadString('\n')
	if err == io.EOF && s != "" {
		err = nil
	}
	if err == io.EOF {
		return "", errors.New("input ended before setup finished")
	}
	return strings.TrimSpace(s), err
}

// readRawConfig keeps every field of the file, so setup leaves the ones it does not ask about as they were.
func readRawConfig(path string) (map[string]json.RawMessage, error) {
	raw := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return raw, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("invalid JSON in %s: %w", path, err)
	}
	return raw, nil
}

// writeConfig replaces the file in one step, readable only by its owner since it holds the token.
func writeConfig(path string, raw map[string]json.RawMessage) error {
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json") // CreateTemp makes it 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
