package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// send feeds msg to the model and runs resulting commands synchronously.
func send(m tea.Model, msg tea.Msg) tea.Model {
	for msg != nil {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		if cmd == nil {
			break
		}
		msg = cmd()
	}
	return m
}

// open loads the tickets in a terminal wide enough for both panes.
func open(m model) tea.Model {
	return send(send(m, tea.WindowSizeMsg{Width: 160, Height: 24}), m.fetch()())
}

func press(m tea.Model, keys ...string) tea.Model {
	special := map[string]tea.KeyType{"esc": tea.KeyEsc, "enter": tea.KeyEnter, "space": tea.KeySpace, "left": tea.KeyLeft,
		"up": tea.KeyUp, "down": tea.KeyDown, "backspace": tea.KeyBackspace}
	for _, k := range keys {
		if t, ok := special[k]; ok {
			m = send(m, tea.KeyMsg{Type: t})
		} else {
			m = send(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		}
	}
	return m
}

func setup(t *testing.T) (tea.Model, *[]string) {
	copied := &[]string{}
	copy := func(s string) error { *copied = append(*copied, s); return nil }
	m := newModel(func() ([]Ticket, error) { return fixtureTickets(), nil }, []Action{copyBranch(copy)})
	return open(m), copied
}

func TestAppRendersPanes(t *testing.T) {
	m, _ := setup(t)
	out := m.View()
	for _, s := range []string{"▾ In Progress (1)", "▸ No branch (1)", "> A-1  Login page", "BRANCHES", "web", "feature/A-1-login", "A-1-api", "In Progress · unassigned"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q in\n%s", s, out)
		}
	}
	if out := press(m, "G", "l", "l").View(); !strings.Contains(out, "> B-2  [Blocked] Cart") || !strings.Contains(out, "no branch") {
		t.Errorf("no branch group should show each status:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if w := lipgloss.Width(line); w > 160 {
			t.Errorf("line is %d wide: %q", w, line)
		}
	}
}

func TestAppNarrowShowsOnePane(t *testing.T) {
	m, _ := setup(t)
	m = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if out := m.View(); !strings.Contains(out, "▾ In Progress") || strings.Contains(out, "BRANCHES") {
		t.Errorf("tickets only:\n%s", out)
	}
	m = press(m, "l")
	if out := m.View(); strings.Contains(out, "▾ In Progress") || !strings.Contains(out, "> feature/A-1-login") {
		t.Errorf("branches only:\n%s", out)
	}
	if out := press(m, "esc").View(); !strings.Contains(out, "▾ In Progress") {
		t.Errorf("esc should go back:\n%s", out)
	}
}

func TestAppCopiesBranchUnderCursor(t *testing.T) {
	m, copied := setup(t)
	m = press(m, "l", "j", "y")
	if strings.Join(*copied, "|") != "A-1-api" || !strings.Contains(m.View(), "copied A-1-api") {
		t.Errorf("copied %v\n%s", *copied, m.View())
	}
	press(m, "r", "y") // a refresh keeps the selected branch
	press(m, "g", "y")
	if strings.Join(*copied, "|") != "A-1-api|A-1-api|feature/A-1-login" {
		t.Errorf("copied %v", *copied)
	}
}

func TestAppCopyBranchFromTicket(t *testing.T) {
	ts := append(fixtureTickets(), Ticket{Key: "C-3", Status: "Blocked", Branches: []Branch{{Name: "C-3-only", Repo: "web"}}})
	m := newModel(func() ([]Ticket, error) { return ts, nil }, nil)
	copied := &[]string{}
	m.actions = []Action{copyBranch(func(s string) error { *copied = append(*copied, s); return nil })}
	tm := open(m)
	press(tm, "y", "y")
	press(tm, "j", "j", "y")
	press(tm, "/", "a", "p", "i", "enter", "y") // the filter leaves one branch
	if strings.Join(*copied, "|") != "feature/A-1-login|C-3-only|A-1-api" {
		t.Errorf("copied %v", *copied)
	}
	if out := press(tm, "G", "l", "l", "y").View(); !strings.Contains(out, "B-2 has no branch") || len(*copied) != 3 {
		t.Errorf("no-branch error missing:\n%s", out)
	}
}

func TestAppActionOnGroupTitle(t *testing.T) {
	m, copied := setup(t)
	m = press(m, "g")
	if out := press(m, "y").View(); len(*copied) != 0 || !strings.Contains(out, "select a ticket first") {
		t.Errorf("copied %v\n%s", *copied, out)
	}
	if out := press(m, "x").View(); strings.Contains(out, "select a ticket first") {
		t.Errorf("unbound key should stay silent:\n%s", out)
	}
}

func TestAppCursorFollowsTicket(t *testing.T) {
	loads := 0
	load := func() ([]Ticket, error) {
		loads++
		ts := fixtureTickets()
		if loads > 1 { // B-2 gets a branch, and with it a place above A-1
			ts[1].Status, ts[1].Branches = "In Progress", []Branch{{Name: "B-2-x", Repo: "web"}}
			ts[0], ts[1] = ts[1], ts[0]
		}
		return ts, nil
	}
	copied := &[]string{}
	rec := func(s string) error { *copied = append(*copied, s); return nil }
	tm := open(newModel(load, []Action{copyTicket("https://x", rec), copyBranch(rec)}))
	tm = press(tm, "G", "l", "l", "r", "Y", "enter", "y")
	press(tm, "k", "j", "/", "a", "p", "i", "enter", "j", "Y", "enter")
	if strings.Join(*copied, "|") != "B-2|B-2-x|A-1" {
		t.Errorf("copied %v", *copied)
	}
}

func TestAppFilterAndClear(t *testing.T) {
	m, _ := setup(t)
	if out := press(m, "/", "c", "a", "r", "t").View(); strings.Contains(out, "A-1") || !strings.Contains(out, "B-2") {
		t.Errorf("filter should keep B-2 only and unfold its group:\n%s", out)
	}
	m = press(m, "/", "a", "p", "i", "enter")
	if out := m.View(); strings.Contains(out, "feature/A-1-login") || !strings.Contains(out, "1 of 2 branches") {
		t.Errorf("only matching branches should show:\n%s", out)
	}
	if out := press(m, "esc").View(); !strings.Contains(out, "feature/A-1-login") || strings.Contains(out, "of 2") {
		t.Errorf("esc should clear:\n%s", out)
	}
}

func TestAppShowsLoadError(t *testing.T) {
	m := newModel(func() ([]Ticket, error) { return nil, errors.New("Jira rejected credentials (401)") }, nil)
	out := open(m).View()
	if !strings.Contains(out, "Jira rejected credentials (401)") {
		t.Errorf("error missing:\n%s", out)
	}
}

func TestAppFoldsGroups(t *testing.T) {
	m, copied := setup(t)
	// h goes to the title, then folds it; l mirrors that
	m = press(m, "h", "h")
	if out := m.View(); strings.Contains(out, "A-1") || !strings.Contains(out, "▸ In Progress (1)") {
		t.Errorf("h on title should fold:\n%s", out)
	}
	m = press(m, "l", "l", "l", "y")
	if strings.Join(*copied, "|") != "feature/A-1-login" {
		t.Errorf("l should end on the first branch: %v", *copied)
	}
	m = press(m, "h", "h", "space", "space")
	if !strings.Contains(m.View(), "A-1") {
		t.Errorf("space should unfold:\n%s", m.View())
	}
	if out := press(m, "space").View(); strings.Contains(out, "A-1  Login") {
		t.Errorf("space should fold:\n%s", out)
	}
}

func TestAppFoldSurvivesRefreshAndFilter(t *testing.T) {
	m, _ := setup(t)
	m = press(m, "h", "space", "r")
	if strings.Contains(m.View(), "A-1") {
		t.Errorf("fold lost on refresh:\n%s", m.View())
	}
	m = press(m, "/", "a", "p", "i", "enter")
	if !strings.Contains(m.View(), "A-1  Login") {
		t.Errorf("filter should unfold:\n%s", m.View())
	}
	m = press(m, "esc")
	if strings.Contains(m.View(), "A-1") {
		t.Errorf("esc should restore fold:\n%s", m.View())
	}
}

func TestAppShowsMergeInfo(t *testing.T) {
	ts := fixtureTickets()
	ts[0].Branches[0].PRs = []PR{{Status: "MERGED", Target: "develop"}, {Status: "OPEN", Target: "main"}}
	ts[0].PRError = "pr boom"
	m := open(newModel(func() ([]Ticket, error) { return ts, nil }, nil))
	if out := m.View(); strings.Contains(out, "develop") || !strings.Contains(out, "pull request lookup failed for A-1: pr boom") {
		t.Errorf("other targets should wait for the selected branch:\n%s", out)
	}
	if out := press(m, "l").View(); !strings.Contains(out, "    merged → develop, PR open → main") {
		t.Errorf("selected branch should show its other targets:\n%s", out)
	}
}

func TestAppMergeColumns(t *testing.T) {
	day := time.Date(time.Now().Year(), 12, 2, 12, 0, 0, 0, time.Local)
	ts := fixtureTickets()
	ts[0].Branches[0].PRs = []PR{{Status: "MERGED", Target: "qa", Updated: day}, {Status: "OPEN", Target: "uat"}}
	ts[0].Branches[1].PRs = []PR{{Status: "MERGED", Target: "qa", Updated: day.AddDate(0, 0, -1)}}
	m := newModel(func() ([]Ticket, error) { return ts, nil }, nil)
	m.cfg.PRTargets = []string{"master", "uat", "qa"}
	loaded := open(m)
	out := loaded.View()
	find := func(s string) string {
		for _, l := range strings.Split(out, "\n") {
			if _, right, ok := strings.Cut(l, "│"); ok && strings.Contains(right, s) {
				return right
			}
		}
		t.Fatalf("no %q in\n%s", s, out)
		return ""
	}
	col := func(line, s string) int { return lipgloss.Width(line[:max(0, strings.Index(line, s))]) }
	title, branch := find("BRANCHES"), find("feature/A-1-login")
	if col(branch, "✓ 2 Dec") != col(title, "qa") || col(branch, "◐") != col(title, "uat") || col(branch, "·") != col(title, "master") {
		t.Errorf("branch marks should sit under their targets:\n%s", out)
	}
	if !strings.Contains(out, "· ◐ ✓ │") || !strings.Contains(out, "m u q │") {
		t.Errorf("ticket row should combine its branches:\n%s", out)
	}
	narrow := press(send(loaded, tea.WindowSizeMsg{Width: 45, Height: 24}), "l").View()
	if strings.Contains(narrow, "2 Dec") || !strings.Contains(narrow, "✓") {
		t.Errorf("narrow terminal should drop dates first:\n%s", narrow)
	}
}

func TestAppMismatchMark(t *testing.T) {
	ts := fixtureTickets()
	ts[0].Branches[0].PRs = []PR{{Status: "MERGED", Target: "qa"}}
	ts[0].Branches[1].PRs = []PR{{Status: "OPEN", Target: "qa"}}
	view := func() string {
		m := newModel(func() ([]Ticket, error) { return ts, nil }, nil)
		m.cfg = Config{PRTargets: []string{"master", "qa"}, StatusTargets: map[string]string{"In Progress": "qa"}}
		return open(m).View()
	}
	if out := view(); !strings.Contains(out, "A-1  ⚠ Login page") || !strings.Contains(out, "⚠ not all in qa") {
		t.Errorf("A-1 should be marked in both panes:\n%s", out)
	}
	ts[0].Branches[1].PRs = []PR{{Status: "MERGED", Target: "qa"}}
	if out := view(); strings.Contains(out, "⚠") {
		t.Errorf("all merged: no mark:\n%s", out)
	}
}

func setupActions(t *testing.T, ts []Ticket) (tea.Model, *[]string) {
	got := &[]string{}
	rec := func(s string) error { *got = append(*got, s); return nil }
	actions := []Action{
		openBitbucket(rec),
		copyTicket("https://x.atlassian.net", rec),
		copyBranch(rec),
	}
	m := newModel(func() ([]Ticket, error) { return ts, nil }, actions)
	return open(m), got
}

func TestAppBranchActionOpensPaneToPick(t *testing.T) {
	m, opened := setupActions(t, fixtureTickets())
	m = press(m, "b")
	if out := m.View(); len(*opened) != 0 || !strings.Contains(out, "2 branches: pick one, then b again") || !strings.Contains(out, "> feature/A-1-login") {
		t.Fatalf("the branch pane should take the keys: %v\n%s", *opened, out)
	}
	m = press(m, "j", "b")
	if strings.Join(*opened, "|") != "https://bitbucket.org/api/branch/A-1-api" || !strings.Contains(m.View(), "opened https://bitbucket.org/api/branch/A-1-api") {
		t.Errorf("opened %v\n%s", *opened, m.View())
	}
}

func TestAppPickerCancels(t *testing.T) {
	m, copied := setupActions(t, fixtureTickets())
	m = press(m, "Y", "esc")
	if out := m.View(); len(*copied) != 0 || strings.Contains(out, "Copy A-1") || !strings.Contains(out, "A-1") {
		t.Errorf("esc should cancel and keep the app running: %v\n%s", *copied, out)
	}
}

func TestAppPickerTypeToSearch(t *testing.T) {
	m, copied := setupActions(t, fixtureTickets())
	m = press(m, "Y", "L", "O", "G")
	if out := m.View(); !strings.Contains(out, "> A-1 Login page") || strings.Contains(out, "browse") || !strings.Contains(out, "/LOG▏") {
		t.Fatalf("typing should filter:\n%s", out)
	}
	m = press(m, "esc")
	if out := m.View(); !strings.Contains(out, "browse/A-1") || !strings.Contains(out, "Copy A-1") {
		t.Fatalf("first esc should clear the search only:\n%s", out)
	}
	press(m, "q", "backspace", "l", "o", "g", "enter")
	if strings.Join(*copied, "|") != "A-1 Login page" {
		t.Errorf("q should type, and the filtered choice should map to its option: %v", *copied)
	}
}

func TestAppPickerMovesUp(t *testing.T) {
	m, copied := setupActions(t, fixtureTickets())
	press(m, "Y", "down", "up", "enter")
	if strings.Join(*copied, "|") != "A-1" {
		t.Errorf("copied %v", *copied)
	}
}

func TestAppHelpSections(t *testing.T) {
	m, _ := setupActions(t, fixtureTickets())
	mm := m.(model)
	mm.actions, _ = withKeymap(mm.actions, map[string]string{"copy-branch": "c"})
	out := press(mm, "?").View()
	for _, s := range []string{"Tickets", "Branches", "Actions", "Picker", "c            copy branch [branch]", "Y            copy ticket key, URL or key and summary [ticket]", "type to filter"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q in\n%s", s, out)
		}
	}
}

func TestAppFooterFollowsRow(t *testing.T) {
	m, _ := setupActions(t, fixtureTickets())
	m = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	footer := func(m tea.Model) string { lines := strings.Split(m.View(), "\n"); return lines[len(lines)-1] }
	for keys, want := range map[string]string{
		"g":     "space fold · / filter · ? help",
		"":      "l branches · b view · Y copy · y branch · / filter · ? help",
		"l":     "h back · b view · Y copy · y branch · / filter · ? help",
		"G l l": "l branches · Y copy · / filter · ? help",
	} {
		if got := footer(press(m, strings.Fields(keys)...)); got != want {
			t.Errorf("%q: footer %q, want %q", keys, got, want)
		}
	}
	if got := footer(press(send(m, tea.WindowSizeMsg{Width: 30, Height: 24}))); got != "l branches · b view · ? help" {
		t.Errorf("narrow footer %q", got)
	}
}

func TestAppClearsStaleBusyRefusal(t *testing.T) {
	m, _ := setupActions(t, fixtureTickets())
	mm := m.(model)
	mm.busy, mm.status = true, busyStatus
	if out := send(mm, doneMsg{}).View(); strings.Contains(out, "busy:") {
		t.Errorf("busy refusal should clear:\n%s", out)
	}
	mm.status = statusMsg{"keep me", true}
	if out := send(mm, doneMsg{}).View(); !strings.Contains(out, "keep me") {
		t.Errorf("other status should stay:\n%s", out)
	}
}

func TestAppOpenBranchPrefersPR(t *testing.T) {
	ts := fixtureTickets()
	ts[0].Branches[0].PRs = []PR{{Status: "OPEN", URL: "https://bb/pr/1"}}
	m, opened := setupActions(t, ts)
	press(m, "l", "b")
	if len(*opened) != 1 || (*opened)[0] != "https://bb/pr/1" {
		t.Errorf("opened %v", *opened)
	}
}

func TestAppOpenNoBranch(t *testing.T) {
	m, _ := setupActions(t, fixtureTickets())
	m = press(m, "G", "l", "l", "b")
	if !strings.Contains(m.View(), "B-2 has no branch") {
		t.Errorf("status missing:\n%s", m.View())
	}
}

func TestAppCopyTicketMenu(t *testing.T) {
	m, copied := setupActions(t, fixtureTickets())
	m = press(m, "l", "Y")
	if out := m.View(); !strings.Contains(out, "Copy A-1") || !strings.Contains(out, "> A-1") || !strings.Contains(out, "A-1 Login page") {
		t.Fatalf("copy menu missing:\n%s", out)
	}
	press(m, "enter")
	press(m, "down", "enter")
	press(m, "down", "down", "enter")
	if strings.Join(*copied, "|") != "A-1|https://x.atlassian.net/browse/A-1|A-1 Login page" {
		t.Errorf("copied %v", *copied)
	}
}

func TestAppRefusesUnsafeActionWhileBusy(t *testing.T) {
	m, got := setupTicketActions(t, fixtureTickets())
	mm := m.(model)
	mm.busy = true
	out := press(mm, "t").View()
	if len(*got) != 0 || strings.Contains(out, "Transition A-1") || !strings.Contains(out, "busy: wait for the current action") {
		t.Errorf("got %v\n%s", *got, out)
	}
}

func TestAppSafeActionRunsWhileBusy(t *testing.T) {
	m, copied := setupActions(t, fixtureTickets())
	mm := m.(model)
	mm.busy = true
	if !strings.Contains(mm.View(), "working…") {
		t.Errorf("working status missing:\n%s", mm.View())
	}
	m = press(mm, "Y", "enter")
	if strings.Join(*copied, "|") != "A-1" || !m.(model).busy {
		t.Errorf("safe action should run and keep the lock: %v busy=%v", *copied, m.(model).busy)
	}
}

func TestAppPickerScrollsWithCursor(t *testing.T) {
	var opts []string
	for i := range 22 {
		opts = append(opts, fmt.Sprintf("option-%02d", i))
	}
	m, _ := setupActions(t, fixtureTickets())
	m = send(m, tea.WindowSizeMsg{Width: 80, Height: 10})
	m = send(m, pickMsg{action: Action{Safe: true}, title: "Pick", options: opts})
	if out := m.View(); strings.Contains(out, "option-21") || !strings.Contains(out, "esc cancel") {
		t.Errorf("picker should fit the screen:\n%s", out)
	}
	for range 21 {
		m = press(m, "down")
	}
	if out := m.View(); !strings.Contains(out, "> option-21") || strings.Contains(out, "option-00") {
		t.Errorf("picker should scroll to the cursor:\n%s", out)
	}
}

func TestBitbucketURLOrder(t *testing.T) {
	b := &Branch{Name: "x", Repo: "r", URL: "https://b/branch", PRs: []PR{{Status: "MERGED", URL: "https://b/merged"}, {Status: "OPEN", URL: "https://b/open"}}}
	for _, want := range []string{"https://b/open", "https://b/merged", "https://b/branch", "https://bitbucket.org/r/branch/x"} {
		if got, _ := bitbucketURL(b); got != want {
			t.Errorf("got %q want %q", got, want)
		}
		switch want {
		case "https://b/open":
			b.PRs = b.PRs[:1]
		case "https://b/merged":
			b.PRs = nil
		case "https://b/branch":
			b.URL = ""
		}
	}
	if _, err := bitbucketURL(&Branch{Name: "x", Repo: "?"}); err == nil {
		t.Error("unknown repo should fail")
	}
	if got, _ := bitbucketURL(&Branch{Name: "x", Repo: "r", URL: "http://bb.local/x"}); got != "http://bb.local/x" {
		t.Errorf("http link should be kept: %q", got)
	}
	b = &Branch{Name: "bugfix/fix#12?x", Repo: "r", URL: "file:///etc/passwd", PRs: []PR{{Status: "OPEN", URL: `C:\x.exe`}}}
	if got, _ := bitbucketURL(b); got != "https://bitbucket.org/r/branch/bugfix/fix%2312%3Fx" {
		t.Errorf("non-https links should be skipped and the name escaped: %q", got)
	}
}

func TestAppLoadsDetailOncePerTicket(t *testing.T) {
	var asked []string
	fail := true
	m := newModel(func() ([]Ticket, error) { return fixtureTickets(), nil }, nil)
	m.loadDetail = func(key string) (Detail, error) {
		asked = append(asked, key)
		if fail {
			return Detail{}, errors.New("Jira 404")
		}
		return Detail{Description: []Line{{Text: "the description"}},
			Comments: []Comment{{Author: "Bob", Created: "2026-11-20T10:05:00.000+0000", Body: []Line{{Text: "looks good"}}}}}, nil
	}
	tm := open(m)
	if out := tm.View(); !strings.Contains(out, "description failed: Jira 404") {
		t.Fatalf("error missing:\n%s", out)
	}
	fail = false
	tm = press(tm, "h", "l") // a failed load is tried again
	for _, s := range []string{"the description", "COMMENTS (1)", "Bob 2026-11-20 10:05", "looks good"} {
		if !strings.Contains(tm.View(), s) {
			t.Errorf("missing %q in\n%s", s, tm.View())
		}
	}
	tm = press(tm, "h", "l")
	if strings.Join(asked, " ") != "A-1 A-1" {
		t.Errorf("a loaded detail should be kept: %v", asked)
	}
	tm = press(tm, "r")
	if strings.Join(asked, " ") != "A-1 A-1 A-1" {
		t.Errorf("a refresh should load it again: %v", asked)
	}

	mm := tm.(model)
	if _, cmd := mm.Update(dwellMsg{mm.dwellSeq - 1}); cmd != nil {
		t.Error("a ticket the cursor has left should not load")
	}
	late, _ := mm.Update(detailMsg{"A-1", mm.gen - 1, detailState{err: errors.New("stale")}})
	if strings.Contains(late.View(), "stale") {
		t.Error("a detail from before the refresh should be dropped")
	}
}

func TestAppBranchPaneScrolls(t *testing.T) {
	ts := fixtureTickets()
	for i := range 20 {
		ts[0].Branches = append(ts[0].Branches, Branch{Name: fmt.Sprintf("extra-%02d", i), Repo: "web"})
	}
	m := newModel(func() ([]Ticket, error) { return ts, nil }, nil)
	m.loadDetail = func(string) (Detail, error) {
		return Detail{Description: []Line{{Text: strings.Repeat("lorem ipsum dolor ", 60) + "THE-END"}}}, nil
	}
	tm := send(open(m), tea.WindowSizeMsg{Width: 130, Height: 12})
	down := tea.KeyMsg{Type: tea.KeyCtrlD}
	if out := tm.View(); !strings.Contains(out, "ctrl+d/u scroll 0%") {
		t.Errorf("scroll hint missing:\n%s", out)
	}
	end := tm
	for range 20 {
		end = send(end, down)
	}
	if out := end.View(); !strings.Contains(out, "THE-END") && !strings.Contains(out, "COMMENTS (0)") || !strings.Contains(out, "scroll 100%") {
		t.Errorf("ctrl+d should reach the end from the ticket pane:\n%s", out)
	}
	if out := send(end, tea.WindowSizeMsg{Width: 200, Height: 12}).View(); !strings.Contains(out, "COMMENTS (0)") {
		t.Errorf("after resize:\n%s", out)
	}
	tm = press(tm, "l")
	for range 22 {
		tm = press(tm, "j")
		if out := tm.View(); strings.Count(out, "> ") != 2 { // the ticket and the branch
			t.Fatalf("selected branch out of view:\n%s", out)
		}
	}
	if out := press(tm, "g").View(); !strings.Contains(out, "BRANCHES") {
		t.Errorf("g should bring the header back:\n%s", out)
	}
}

func setupTicketActions(t *testing.T, ts []Ticket) (tea.Model, *[]string) {
	got := &[]string{}
	rec := func(s string) error { *got = append(*got, s); return nil }
	list := func(key string) ([]Transition, error) {
		return []Transition{{ID: "11", Name: "Review", To: "In Review"}, {ID: "21", Name: "Reopen", To: "To Do"},
			{ID: "22", Name: "Back", To: "To Do"}, {ID: "31", Name: "Close", To: "Done", NeedsFields: true},
			{ID: "41", Name: "Finish", To: "Done", ToCategory: "done"}}, nil
	}
	apply := func(key, id string) error { *got = append(*got, "transition "+key+" "+id); return nil }
	users := func(key string) ([]User, error) { return []User{{AccountID: "u1", Name: "Ann"}}, nil }
	me := func() (string, error) { return "me-id", nil }
	assign := func(key, id string) error { *got = append(*got, "assign "+key+" "+id); return nil }
	actions := []Action{
		transitionTicket("https://x.atlassian.net", map[string]string{"Done": "qa"}, list, apply, rec),
		assignTicket(users, me, assign),
		openPR([]string{"master", "uat", "qa"}, filepath.Join(t.TempDir(), "state.json"), rec),
	}
	m := newModel(func() ([]Ticket, error) { return ts, nil }, actions)
	return open(m), got
}

func TestAppTransitionUpdatesRow(t *testing.T) {
	m, got := setupTicketActions(t, fixtureTickets())
	m = press(m, "t")
	out := m.View()
	for _, s := range []string{"Transition A-1 [In Progress]", "> In Review", "Reopen → To Do", "Back → To Do", "Close → Done", "Finish → Done"} {
		if !strings.Contains(out, s) {
			t.Fatalf("missing %q in\n%s", s, out)
		}
	}
	out = press(m, "enter").View()
	if strings.Join(*got, "|") != "transition A-1 11" || !strings.Contains(out, "A-1 → In Review") || !strings.Contains(out, "▾ In Review (1)") {
		t.Errorf("got %v\n%s", *got, out)
	}
}

func TestAppTransitionMatchingMergesFirst(t *testing.T) {
	ts := fixtureTickets()
	ts[0].Branches[0].PRs = []PR{{Status: "MERGED", Target: "qa"}}
	m, _ := setupTicketActions(t, ts)
	if out := press(m, "t").View(); !strings.Contains(out, "> In Review") {
		t.Errorf("one branch unmerged: order unchanged:\n%s", out)
	}
	ts[0].Branches[1].PRs = []PR{{Status: "MERGED", Target: "qa"}}
	m, got := setupTicketActions(t, ts)
	if out := press(m, "t").View(); !strings.Contains(out, "> Close → Done\n") && !strings.Contains(out, "> Close → Done ") || strings.Index(out, "Finish → Done") > strings.Index(out, "In Review") {
		t.Errorf("transitions into Done should lead:\n%s", out)
	}
	press(m, "t", "down", "enter")
	if strings.Join(*got, "|") != "transition A-1 41" {
		t.Errorf("the chosen label should run its own transition: %v", *got)
	}
}

func TestAppTransitionNeedingFieldsOpensBrowser(t *testing.T) {
	m, got := setupTicketActions(t, fixtureTickets())
	out := press(m, "t", "down", "down", "down", "enter").View()
	if strings.Join(*got, "|") != "https://x.atlassian.net/browse/A-1" || !strings.Contains(out, `A-1: "Close" needs fields, opened in browser`) || !strings.Contains(out, "▾ In Progress (1)") {
		t.Errorf("got %v\n%s", *got, out)
	}
}

func TestAppTicketLeavingListStaysDimmed(t *testing.T) {
	m, _ := setupTicketActions(t, fixtureTickets())
	out := press(m, "t", "fin", "enter").View()
	if !strings.Contains(out, "▾ Done (1)") || !strings.Contains(out, "Done · unassigned · gone on refresh") {
		t.Errorf("done ticket should move and dim:\n%s", out)
	}
	for _, c := range []struct {
		keys []string
		note string
	}{
		{[]string{"down", "enter"}, "unassigned · gone on refresh"},
		{[]string{"ann", "enter"}, "Ann · gone on refresh"},
		{[]string{"enter"}, ""},
	} {
		m, _ := setupTicketActions(t, fixtureTickets())
		out := press(m, append([]string{"a"}, c.keys...)...).View()
		if c.note == "" && strings.Contains(out, "gone on refresh") || c.note != "" && !strings.Contains(out, c.note) {
			t.Errorf("want %q:\n%s", c.note, out)
		}
		if out := press(m, append(append([]string{"a"}, c.keys...), "r")...).View(); strings.Contains(out, "gone on refresh") {
			t.Errorf("refresh should clear the note:\n%s", out)
		}
	}
}

func TestAppAssignPickerShowsCurrentAssignee(t *testing.T) {
	for _, c := range []struct {
		assignee *User
		mine     bool
		title    string
		toMe     bool
	}{
		{nil, false, "Assign A-1 (now: unassigned)", true},
		{&User{"u1", "Ann"}, false, "Assign A-1 (now: Ann)", true},
		{&User{"me-id", "Me Myself"}, true, "Assign A-1 (now: Me Myself)", false},
	} {
		ts := fixtureTickets()
		ts[0].Assignee, ts[0].Mine = c.assignee, c.mine
		m, got := setupTicketActions(t, ts)
		m = press(m, "a")
		out := m.View()
		if !strings.Contains(out, c.title) || strings.Contains(out, "Assign to me") != c.toMe {
			t.Errorf("want %q, assign to me %v:\n%s", c.title, c.toMe, out)
		}
		if !c.toMe {
			press(m, "enter")
			if strings.Join(*got, "|") != "assign A-1 " {
				t.Errorf("first option should unassign: %v", *got)
			}
		}
	}
}

func TestAppAssign(t *testing.T) {
	for _, c := range []struct {
		keys       []string
		want, note string
	}{
		{nil, "assign A-1 me-id", "A-1 → me"},
		{[]string{"down"}, "assign A-1 ", "A-1 unassigned"},
		{[]string{"down", "down"}, "assign A-1 u1", "A-1 → Ann"},
	} {
		m, got := setupTicketActions(t, fixtureTickets())
		m = press(m, "a")
		if out := m.View(); !strings.Contains(out, "Assign A-1") || !strings.Contains(out, "Ann") {
			t.Fatalf("picker missing:\n%s", out)
		}
		out := press(m, append(c.keys, "enter")...).View()
		if strings.Join(*got, "|") != c.want || !strings.Contains(out, c.note) {
			t.Errorf("got %v\n%s", *got, out)
		}
	}
}

func TestAppOpenPRAsksBranchThenTarget(t *testing.T) {
	m, got := setupTicketActions(t, fixtureTickets())
	m = press(m, "p")
	if !strings.Contains(m.View(), "2 branches: pick one, then p again") {
		t.Fatalf("branch pane should take the keys:\n%s", m.View())
	}
	m = press(m, "p")
	if out := m.View(); !strings.Contains(out, "Target branch for feature/A-1-login") || !strings.Contains(out, "master") {
		t.Fatalf("target picker missing:\n%s", out)
	}
	out := press(m, "down", "enter").View()
	want := "https://bitbucket.org/web/pull-requests/new?dest=uat&source=feature%2FA-1-login"
	if strings.Join(*got, "|") != want || !strings.Contains(out, "opened "+want) {
		t.Errorf("got %v\n%s", *got, out)
	}
}

func TestAppOpenPRTypedTarget(t *testing.T) {
	m, got := setupTicketActions(t, fixtureTickets())
	m = press(m, "l", "p", "q", "a")
	if out := m.View(); !strings.Contains(out, "> qa") || strings.Contains(out, "use \"qa\"") {
		t.Fatalf("an exact match needs no typed entry:\n%s", out)
	}
	m = press(m, "space", "r", "e", "l", "x", "backspace")
	if out := m.View(); !strings.Contains(out, "> use \"qa rel\"") || strings.Contains(out, "uat") {
		t.Fatalf("typed entry missing:\n%s", out)
	}
	m = press(m, "backspace", "backspace", "backspace", "backspace", "backspace", "backspace")
	press(m, "r", "e", "l", "/", "1", "enter")
	if strings.Join(*got, "|") != "https://bitbucket.org/web/pull-requests/new?dest=rel%2F1&source=feature%2FA-1-login" {
		t.Errorf("got %v", *got)
	}
}

func TestAppOpenPRPickerShowsMarks(t *testing.T) {
	ts := fixtureTickets()
	ts[0].Branches[0].PRs = []PR{{Status: "MERGED", Target: "qa", Updated: time.Date(time.Now().Year(), 12, 2, 12, 0, 0, 0, time.Local)}, {Status: "OPEN", Target: "uat"}}
	m, got := setupTicketActions(t, ts)
	m = press(m, "l", "p")
	if out := m.View(); !strings.Contains(out, "qa      ✓ 2 Dec") || !strings.Contains(out, "uat     ◐") || !strings.Contains(out, "> master\n") && !strings.Contains(out, "> master ") {
		t.Fatalf("marks missing:\n%s", out)
	}
	if out := press(m, "q", "a").View(); strings.Contains(out, "use \"qa\"") {
		t.Errorf("a marked option still matches its target exactly:\n%s", out)
	}
	press(m, "q", "a", "enter")
	if !strings.Contains(strings.Join(*got, "|"), "dest=qa") {
		t.Errorf("got %v", *got)
	}
}

func TestAppOpenPRPrefersOpenPR(t *testing.T) {
	ts := fixtureTickets()
	ts[0].Branches[0].PRs = []PR{{Status: "OPEN", Target: "qa", URL: "https://bb/pr/9"}, {Status: "MERGED", Target: "master", URL: "https://bb/pr/1"}}
	m, got := setupTicketActions(t, ts)
	press(m, "l", "p", "down", "down", "enter")
	if strings.Join(*got, "|") != "https://bb/pr/9" {
		t.Errorf("got %v", *got)
	}
	m, got = setupTicketActions(t, ts)
	press(m, "l", "p", "enter")
	if !strings.Contains(strings.Join(*got, "|"), "/pull-requests/new?dest=master") {
		t.Errorf("merged PR should not be reused: %v", *got)
	}
}

func TestAppOpenPRRemembersTypedTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trails", "state.json")
	var openErr error
	start := func(repo string) tea.Model {
		ts := []Ticket{{ID: "1", Key: "A-1", Status: "To Do", Branches: []Branch{{Name: "f", Repo: repo, PRs: []PR{{Status: "OPEN", Target: "rel/1"}}}}}}
		a := openPR([]string{"master", "qa"}, path, func(string) error { return openErr })
		return open(newModel(func() ([]Ticket, error) { return ts, nil }, []Action{a}))
	}
	openErr = errors.New("no browser")
	press(start("web"), "p", "rel/1", "enter")
	if got := lastTargets(path); len(got) != 0 {
		t.Fatalf("a page that did not open should not count: %v", got)
	}
	openErr = nil
	press(start("web"), "p", "rel/1", "enter")
	press(start("web"), "p", "qa", "enter") // configured: must not replace rel/1
	if out := press(start("web"), "p").View(); !strings.Contains(out, "> rel/1   ◐  (last used)") || !strings.Contains(out, "master") {
		t.Errorf("the typed target should lead, with its mark:\n%s", out)
	}
	if out := press(start("api"), "p").View(); strings.Contains(out, "last used") {
		t.Errorf("another repo should not get it:\n%s", out)
	}
	if out := press(start("web"), "p", "enter").View(); !strings.Contains(out, "dest=rel%2F1") {
		t.Errorf("p then enter should reuse it:\n%s", out)
	}
	if out := press(start("web"), "p", "down", "enter").View(); !strings.Contains(out, "dest=master") {
		t.Errorf("configured targets should keep their own choice:\n%s", out)
	}
	press(start("api"), "p", "rel/2", "enter")
	if got := lastTargets(path); got["web"] != "rel/1" || got["api"] != "rel/2" {
		t.Errorf("each repo keeps its own: %v", got)
	}
}

func TestAppOpenPRWithoutUsableState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	for _, bad := range []string{"{", "null", `{"lastTargets":null}`} {
		os.WriteFile(path, []byte(bad), 0o600)
		if err := saveLastTarget(path, "web", "rel/1"); err != nil || lastTargets(path)["web"] != "rel/1" {
			t.Errorf("%s: should start over: %v", bad, err)
		}
	}
	var opened string
	a := openPR([]string{"master"}, filepath.Join(path, "state.json"), func(u string) error { opened = u; return nil }) // its folder is a file
	m := open(newModel(func() ([]Ticket, error) { return fixtureTickets(), nil }, []Action{a}))
	if out := press(m, "l", "p", "rel/1", "enter").View(); !strings.Contains(opened, "dest=rel%2F1") || !strings.Contains(out, "rel/1 is not remembered") {
		t.Errorf("the page should open with a warning; opened %q:\n%s", opened, out)
	}
}

func TestWithKeymapRejectsBadBindings(t *testing.T) {
	as := []Action{copyBranch(nil), copyTicket("", nil)}
	for keymap, want := range map[string]string{
		`{"copy-brnach":"c"}`:                 `unknown action "copy-brnach" (known: copy-branch, copy-ticket)`,
		`{"copy-branch":"j"}`:                 `copy-branch: "j" is a navigation key`,
		`{"copy-branch":"Y"}`:                 `copy-branch and copy-ticket are both bound to "Y"`,
		`{"copy-branch":"",  "copy-url":"y"}`: `copy-branch and copy-ticket are both bound to "y"`,
	} {
		var km map[string]string
		json.Unmarshal([]byte(keymap), &km)
		if _, err := withKeymap(as, km); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", keymap, err)
		}
	}
}

func TestWithKeymapKeepsOldCopyURLName(t *testing.T) {
	as, err := withKeymap([]Action{copyTicket("", nil)}, map[string]string{"copy-url": "c"})
	if err != nil || as[0].Key != "c" {
		t.Errorf("copy-url should rebind copy-ticket: %v %v", as, err)
	}
	_, err = withKeymap([]Action{copyTicket("", nil)}, map[string]string{"copy-url": "c", "copy-ticket": "x"})
	if err == nil || !strings.Contains(err.Error(), `"copy-url" is the old name of "copy-ticket"; keep one`) {
		t.Errorf("both names should be refused: %v", err)
	}
}

func TestWithKeymapIgnoresRemovedAction(t *testing.T) {
	as, err := withKeymap([]Action{copyTicket("", nil)}, map[string]string{"show-detail": "s"})
	if err != nil || len(as) != 1 || as[0].Key != "Y" {
		t.Errorf("an old show-detail binding should not stop the app: %v %v", as, err)
	}
}

func TestAppLatePickerKeepsOpenOne(t *testing.T) {
	m, got := setupTicketActions(t, fixtureTickets())
	m = press(m, "l", "p") // safe: target picker opens
	mm := m.(model)
	mm.busy = true // the unsafe action whose picker arrives late
	late := pickMsg{action: Action{Label: "transition ticket", Run: func(ActionContext) error { return nil }}, title: "Transition A-1", options: []string{"Done"}}
	m = send(mm, late)
	if m.(model).busy {
		t.Fatal("a dropped picker must release the busy lock")
	}
	if out := m.View(); !strings.Contains(out, "Target branch for") || strings.Contains(out, "Transition A-1") || !strings.Contains(out, "transition ticket: another picker was open; run it again") {
		t.Fatalf("open picker should stay, with a warning under it:\n%s", out)
	}
	if press(m, "enter"); !strings.Contains(strings.Join(*got, "|"), "dest=master") {
		t.Errorf("got %v", *got)
	}
}

func TestPRLabelDate(t *testing.T) {
	now := time.Now()
	thisYear := time.Date(now.Year(), 3, 20, 12, 0, 0, 0, time.Local)
	lastYear := thisYear.AddDate(-1, 0, 0)
	for _, c := range []struct {
		pr   PR
		want string
	}{
		{PR{Status: "MERGED", Target: "develop", Updated: thisYear}, "merged → develop (20 Mar)"},
		{PR{Status: "MERGED", Target: "develop", Updated: lastYear}, fmt.Sprintf("merged → develop (20 Mar %d)", lastYear.Year())},
		{PR{Status: "MERGED", Target: "develop"}, "merged → develop"},
		{PR{Status: "OPEN", Target: "main", Updated: thisYear}, "PR open → main"},
	} {
		if got, _ := prLabel(c.pr); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestCreateBranchURL(t *testing.T) {
	got := createBranchURL(&Ticket{Key: "A-1", Type: "Bug", Summary: "Login & signup fail"})
	if want := "https://bitbucket.org/branch/create?issueKey=A-1&issueSummary=Login+%26+signup+fail&issueType=Bug"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if got := createBranchURL(&Ticket{Key: "B-2", Summary: "Cart"}); got != "https://bitbucket.org/branch/create?issueKey=B-2&issueSummary=Cart" {
		t.Errorf("empty type should be left out: %q", got)
	}
}

func TestAppNewBranch(t *testing.T) {
	opened := &[]string{}
	m := open(newModel(func() ([]Ticket, error) { return fixtureTickets(), nil }, []Action{
		newBranch(func(u string) error { *opened = append(*opened, u); return nil }),
	}))
	out := press(m, "l", "n").View()
	if len(*opened) != 1 || !strings.Contains((*opened)[0], "issueKey=A-1&") || !strings.Contains(out, "opened create-branch for A-1 · r to refresh once created") {
		t.Errorf("n in the branch pane should act on the ticket: %v\n%s", *opened, out)
	}
	m = press(m, "G", "l", "l")
	if out := m.View(); !strings.Contains(out, "n new branch") || !strings.Contains(out, "no branch · n creates one") {
		t.Errorf("a ticket with no branch should offer n:\n%s", out)
	}
	press(m, "n")
	if len(*opened) != 2 || !strings.Contains((*opened)[1], "issueKey=B-2&") {
		t.Errorf("opened %v", *opened)
	}
}
