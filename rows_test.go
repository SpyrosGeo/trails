package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fixtureTickets() []Ticket {
	return []Ticket{
		{ID: "1", Key: "A-1", Summary: "Login page", Status: "In Progress", StatusCategory: "indeterminate", Branches: []Branch{{Name: "feature/A-1-login", Repo: "web"}, {Name: "A-1-api", Repo: "api"}}},
		{ID: "2", Key: "B-2", Summary: "Cart", Status: "Blocked", StatusCategory: "new"},
	}
}

func labels(rows []Row) []string {
	var out []string
	for _, r := range rows {
		switch {
		case r.Ticket == nil:
			out = append(out, fmt.Sprintf("#%s(%d)", r.Group, r.Count))
		default:
			out = append(out, r.Ticket.Key)
			for _, b := range r.Branches {
				out = append(out, b.Name)
			}
		}
	}
	return out
}

func TestBuildRows(t *testing.T) {
	ts := fixtureTickets()
	none := map[string]bool{}
	if got := labels(buildRows(ts, "", none, Config{})); !reflect.DeepEqual(got, []string{"#In Progress(1)", "A-1", "feature/A-1-login", "A-1-api", "#No branch(1)", "B-2"}) {
		t.Errorf("nesting: %v", got)
	}
	if got := labels(buildRows(ts, "API", none, Config{})); !reflect.DeepEqual(got, []string{"#In Progress(1)", "A-1", "A-1-api"}) {
		t.Errorf("branch filter: %v", got)
	}
	if got := buildRows(ts, "login page", none, Config{}); len(got) != 2 {
		t.Errorf("ticket match should keep all branches: %v", labels(got))
	}
	if got := buildRows(ts, "zzz", none, Config{}); len(got) != 0 {
		t.Errorf("no match: %v", labels(got))
	}
}

func TestBuildRowsGroupOrder(t *testing.T) {
	var ts []Ticket
	for i, s := range []string{"To Do/new", "Blocked/indeterminate", "Done/done", "Issue Found/indeterminate", "Odd/", "In Progress/indeterminate", "To Do/new", "Code Review/indeterminate"} {
		name, cat, _ := strings.Cut(s, "/")
		ts = append(ts, Ticket{Key: fmt.Sprintf("K-%d", i), Status: name, StatusCategory: cat, Branches: []Branch{{Name: "b"}}})
	}
	groups := func(cfg Config) []string {
		var out []string
		for _, r := range buildRows(ts, "", map[string]bool{}, cfg) {
			if r.Ticket == nil {
				out = append(out, fmt.Sprintf("%s(%d)", r.Group, r.Count))
			}
		}
		return out
	}
	if got, want := groups(Config{}), []string{"Code Review(1)", "In Progress(1)", "Issue Found(1)", "To Do(2)", "Odd(1)", "Done(1)", "Blocked(1)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("by category: %v", got)
	}
	if got, want := groups(Config{StatusOrder: []string{"Issue Found", "In Progress"}}), []string{"Issue Found(1)", "In Progress(1)", "Code Review(1)", "To Do(2)", "Odd(1)", "Done(1)", "Blocked(1)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("statusOrder first: %v", got)
	}
}

func TestBuildRowsFinishedBranchesLast(t *testing.T) {
	ts := fixtureTickets()
	merged := func(targets ...string) (ps []PR) {
		for _, x := range targets {
			ps = append(ps, PR{Status: "MERGED", Target: x})
		}
		return ps
	}
	ts[0].Branches[0].PRs = merged("master", "qa")
	cfg := Config{PRTargets: []string{"master", "qa"}}
	if got := labels(buildRows(ts, "", nil, cfg)); !reflect.DeepEqual(got[1:4], []string{"A-1", "A-1-api", "feature/A-1-login"}) {
		t.Errorf("finished branch should go last: %v", got)
	}
	ts[0].Branches[0].PRs = append(merged("master"), PR{Status: "OPEN", Target: "qa"}, PR{Status: "MERGED", Target: "qa"})
	if got := labels(buildRows(ts, "", nil, cfg)); got[2] != "feature/A-1-login" {
		t.Errorf("an open PR means unfinished: %v", got)
	}
}

func TestBuildRowsMergeFilterTerms(t *testing.T) {
	ts := fixtureTickets()
	ts[0].Branches[0].PRs = []PR{{Status: "MERGED", Target: "qa"}, {Status: "OPEN", Target: "uat"}, {Status: "MERGED", Target: "uat"}}
	for filter, want := range map[string][]string{
		"@qa":         {"#In Progress(1)", "A-1", "feature/A-1-login"},
		"!qa":         {"#In Progress(1)", "A-1", "A-1-api"},
		"@qa !master": {"#In Progress(1)", "A-1", "feature/A-1-login"},
		"@qa login":   {"#In Progress(1)", "A-1", "feature/A-1-login"},
		"api !qa":     {"#In Progress(1)", "A-1", "A-1-api"},
		"@qa api":     nil,
		"@qa !qa":     nil,
		"@uat":        nil, // merged into uat, but a newer PR into uat is open: not merged, as in the uat column
		"!uat":        {"#In Progress(1)", "A-1", "feature/A-1-login", "A-1-api"},
		"!":           nil, // a bare ! is text, and nothing contains it
		"login page":  {"#In Progress(1)", "A-1", "feature/A-1-login", "A-1-api"},
	} {
		if got := labels(buildRows(ts, filter, nil, Config{})); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v, want %v", filter, got, want)
		}
	}
}

func TestBuildRowsFolding(t *testing.T) {
	ts := fixtureTickets()
	folded := map[string]bool{"In Progress": true}
	if got := labels(buildRows(ts, "", folded, Config{})); !reflect.DeepEqual(got, []string{"#In Progress(1)", "#No branch(1)", "B-2"}) {
		t.Errorf("folded: %v", got)
	}
	if !buildRows(ts, "", folded, Config{})[0].Folded {
		t.Error("title should report folded")
	}
	// A filter match unfolds the group without forgetting the fold.
	if got := labels(buildRows(ts, "api", folded, Config{})); !reflect.DeepEqual(got, []string{"#In Progress(1)", "A-1", "A-1-api"}) {
		t.Errorf("filter should unfold: %v", got)
	}
	if !folded["In Progress"] {
		t.Error("fold state lost")
	}
}

func TestCopyBranch(t *testing.T) {
	ts := fixtureTickets()
	var copied []string
	var last string
	a := copyBranch(func(s string) error { copied = append(copied, s); return nil })
	notify := func(s string) { last = s }
	for _, c := range []ActionContext{
		{Ticket: &ts[0], Branch: &ts[0].Branches[1], Notify: notify},
		{Ticket: &ts[0], Branch: &ts[0].Branches[0], Notify: notify},
	} {
		if err := a.Run(c); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(copied, []string{"A-1-api", "feature/A-1-login"}) {
		t.Errorf("copied %v", copied)
	}
	if last != "copied feature/A-1-login" {
		t.Errorf("last notify %q", last)
	}
	if as, err := withKeymap([]Action{a}, map[string]string{"copy-branch": "c"}); err != nil || as[0].Key != "c" {
		t.Errorf("keymap: %v %v", as, err)
	}
	failing := copyBranch(func(string) error { return errors.New("x") })
	if err := failing.Run(ActionContext{Ticket: &ts[0], Branch: &ts[0].Branches[0], Notify: notify}); err == nil {
		t.Error("copy error should propagate")
	}
}

func TestOpenTicket(t *testing.T) {
	ts := fixtureTickets()
	var opened, note string
	a := openTicket("https://x.atlassian.net", func(u string) error { opened = u; return nil })
	if err := a.Run(ActionContext{Ticket: &ts[0], Branch: &ts[0].Branches[1], Notify: func(s string) { note = s }}); err != nil {
		t.Fatal(err)
	}
	if opened != "https://x.atlassian.net/browse/A-1" || note != "opened A-1" {
		t.Errorf("opened %q, note %q", opened, note)
	}
}

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	_, err := loadConfig(envOf(nil), filepath.Join(dir, "absent.json"))
	if err == nil || !strings.Contains(err.Error(), "JIRA_BASE_URL") || !strings.Contains(err.Error(), "JIRA_EMAIL") || !strings.Contains(err.Error(), "JIRA_API_TOKEN") {
		t.Errorf("missing settings: %v", err)
	}

	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, []byte(`{"baseUrl":"https://x.atlassian.net/","keymap":{"copy-branch":"c"}}`), 0o600)
	c, err := loadConfig(envOf(map[string]string{"JIRA_EMAIL": "e", "JIRA_API_TOKEN": "t"}), path)
	if err != nil {
		t.Fatal(err)
	}
	want := Config{BaseURL: "https://x.atlassian.net", Email: "e", Token: "t", JQL: DefaultJQL, Keymap: map[string]string{"copy-branch": "c"}, PRTargets: DefaultPRTargets, RefreshMinutes: 5}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("got %+v", c)
	}

	env := envOf(map[string]string{"JIRA_BASE_URL": "https://x", "JIRA_EMAIL": "e", "JIRA_API_TOKEN": "t"})
	os.WriteFile(path, []byte(`{"statusOrder":["Issue Found"],"statusTargets":{"Ready for QA":"qa"}}`), 0o600)
	if c, err := loadConfig(env, path); err != nil || !reflect.DeepEqual(c.StatusOrder, []string{"Issue Found"}) || c.StatusTargets["Ready for QA"] != "qa" {
		t.Errorf("status settings: %+v %v", c, err)
	}
	os.WriteFile(path, []byte(`{"prTargets":["main"],"statusTargets":{"Ready for QA":"qa"}}`), 0o600)
	if _, err := loadConfig(env, path); err == nil || !strings.Contains(err.Error(), `statusTargets: "Ready for QA" → "qa" is not in prTargets (main)`) {
		t.Errorf("unknown target: %v", err)
	}

	os.WriteFile(path, []byte(`{nope`), 0o600)
	if _, err := loadConfig(envOf(nil), path); err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Errorf("bad JSON: %v", err)
	}
}

func TestLoadConfigRefreshMinutes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for value, want := range map[string]int{"": 5, "0": 0, "20": 20, "-1": -1, "2.5": -1, `"5"`: -1} { // -1: refused
		field := ""
		if value != "" {
			field = `,"refreshMinutes":` + value
		}
		os.WriteFile(path, []byte(`{"baseUrl":"https://x","email":"e","token":"t"`+field+`}`), 0o600)
		c, err := loadConfig(envOf(nil), path)
		if want < 0 {
			if err == nil || err.Error() != "refreshMinutes: must be a whole number ≥ 0" {
				t.Errorf("%s: got %v", value, err)
			}
		} else if err != nil || c.RefreshMinutes != want {
			t.Errorf("%q: got %d %v, want %d", value, c.RefreshMinutes, err, want)
		}
	}
}

func TestBuildRowsNoBranchGroup(t *testing.T) {
	ts := []Ticket{{Key: "A-1", Status: "Blocked"}, {Key: "B-2", Status: "Blocked", BranchError: "boom"}, {Key: "C-3", Status: "To Do"},
		{Key: "D-4", Status: "Blocked", Branches: []Branch{{Name: "x", Repo: "r1"}, {Name: "y", Repo: "r2"}, {Name: "z", Repo: "r1"}}}}
	if got := labels(buildRows(ts, "", nil, Config{})); !reflect.DeepEqual(got, []string{"#Blocked(2)", "B-2", "D-4", "x", "z", "y", "#No branch(2)", "A-1", "C-3"}) {
		t.Errorf("a failed lookup keeps its status group, and branches go by repo: %v", got)
	}
}
