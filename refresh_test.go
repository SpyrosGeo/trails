package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// refresher is an open app with a 5 minute interval, a clock and a changeable load.
type refresher struct {
	t       *testing.T
	m       model
	at      time.Time
	loads   int
	tickets []Ticket
	err     error
}

func newRefresher(t *testing.T, actions ...Action) *refresher {
	r := &refresher{t: t, at: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC), tickets: fixtureTickets()}
	m := newModel(func() ([]Ticket, error) { r.loads++; return r.tickets, r.err }, actions)
	m.cfg.RefreshMinutes = 5
	m.now = func() time.Time { return r.at }
	r.m = open(m).(model)
	return r
}

// tick lets d pass and delivers a tick; the command is not run, since it holds the next timer.
func (r *refresher) tick(d time.Duration) (started bool) {
	r.at = r.at.Add(d)
	before := r.m.loading
	tm, cmd := r.m.Update(tickMsg{})
	r.m = tm.(model)
	if cmd == nil {
		r.t.Error("the timer stopped")
	}
	return r.m.loading && !before
}

func (r *refresher) finish()              { r.m = send(r.m, r.m.fetch()()).(model) }
func (r *refresher) press(keys ...string) { r.m = press(r.m, keys...).(model) }
func (r *refresher) shows(s string, want bool) {
	r.t.Helper()
	if out := r.m.View(); strings.Contains(out, s) != want {
		r.t.Errorf("shows %q should be %v:\n%s", s, want, out)
	}
}

func TestInitLoadsAndStartsTimer(t *testing.T) {
	m := newModel(func() ([]Ticket, error) { return nil, nil }, nil)
	if b, ok := m.Init()().(tea.BatchMsg); !ok || len(b) != 2 {
		t.Errorf("Init should load and start the timer")
	}
	if m.age() != "" {
		t.Errorf("age before the first load: %q", m.age())
	}
}

func TestRefreshAge(t *testing.T) {
	r := newRefresher(t)
	r.m.cfg.RefreshMinutes = 0
	for _, c := range []struct {
		pass time.Duration
		want string
	}{{59 * time.Second, "updated just now"}, {time.Second, "updated 1m ago"}, {58 * time.Minute, "updated 59m ago"}, {66 * time.Minute, "updated 2h 5m ago"}} {
		if r.tick(c.pass) {
			t.Error("0 should turn auto-refresh off")
		}
		r.shows(c.want, true)
	}
}

func TestAutoRefreshInterval(t *testing.T) {
	r := newRefresher(t)
	if r.tick(4 * time.Minute) {
		t.Error("refreshed before the interval")
	}
	r.press("r") // restarts the interval
	if r.tick(4 * time.Minute) {
		t.Error("r should restart the interval")
	}
	if !r.tick(time.Minute) {
		t.Fatal("a due refresh did not start")
	}
	r.shows("refreshing…", true)
	if r.tick(10 * time.Minute) {
		t.Error("a second load started during the first")
	}
	tm, cmd := r.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if cmd != nil {
		t.Error("r started a second load")
	}
	r.m = tm.(model)
	r.finish()
	r.shows("updated just now", true)

	// The tick's own command must carry the load.
	r.at = r.at.Add(5 * time.Minute)
	_, cmd = r.m.Update(tickMsg{})
	if b, ok := cmd().(tea.BatchMsg); !ok || len(b) != 2 {
		t.Fatal("a due tick should load and restart the timer")
	} else if _, ok := b[0]().(loadedMsg); !ok {
		t.Error("a due tick should load")
	}
}

func TestAutoRefreshWaitsForUser(t *testing.T) {
	for name, set := range map[string]func(m *model, on bool){
		"filter": func(m *model, on bool) { m.filtering = on },
		"busy":   func(m *model, on bool) { m.busy = on },
		"picker": func(m *model, on bool) {
			m.pick = nil
			if on {
				m.pick = &picker{}
			}
		},
	} {
		r := newRefresher(t)
		set(&r.m, true)
		if r.tick(6 * time.Minute) {
			t.Errorf("%s: refreshed", name)
		}
		set(&r.m, false)
		if !r.tick(time.Minute) {
			t.Errorf("%s: should refresh on the next tick", name)
		}
	}
}

func TestFailedRefreshKeepsListAndAge(t *testing.T) {
	r := newRefresher(t)
	r.err = errors.New("Jira is down")
	r.tick(5 * time.Minute)
	r.finish()
	for _, s := range []string{"Jira is down", "updated 5m ago", "A-1  Login page"} {
		r.shows(s, true)
	}
	if r.tick(4 * time.Minute) {
		t.Error("no retry before the next interval")
	}
	r.err = nil
	r.press("r")
	r.shows("Jira is down", false)

	r.m.status = statusMsg{"copied x", false}
	r.press("r")
	r.shows("copied x", true)
}

func TestChangeDuringRefreshLoadsAgain(t *testing.T) {
	r := newRefresher(t)
	r.tick(5 * time.Minute)
	stale := r.m.fetch()() // read before the change
	r.m = send(r.m, doneMsg{ticketKey: "A-1", edit: func(t *Ticket) { t.Status = "In Review" }}).(model)
	r.tickets = fixtureTickets()
	r.tickets[0].Status = "In Review"
	r.loads = 0
	tm, cmd := r.m.Update(stale)
	r.m = tm.(model)
	r.shows("In Review", true)
	r.shows("refreshing…", true)
	if cmd == nil {
		t.Fatal("no second load")
	}
	r.m = send(r.m, cmd()).(model)
	r.shows("In Review", true)
	r.shows("updated just now", true)
	if r.loads != 1 {
		t.Errorf("%d more loads, want 1", r.loads)
	}
}

func TestRefreshKeepsDescriptionUntilNewOne(t *testing.T) {
	r := newRefresher(t)
	text, err := "old text", error(nil)
	r.m.loadDetail = func(string) (Detail, error) { return Detail{Description: []Line{{Text: text}}}, err }
	r.press("h", "l")
	r.shows("old text", true)

	refresh := func() (dwelt tea.Cmd) {
		tm, _ := r.m.Update(r.m.fetch()())
		r.shows("old text", true)
		tm, dwelt = tm.Update(dwellMsg{tm.(model).dwellSeq})
		r.m = tm.(model)
		r.shows("old text", true)
		if dwelt == nil {
			t.Fatal("the description should load again")
		}
		return dwelt
	}
	refresh() // its answer never arrives before the next refresh
	text = "new text"
	r.m = send(r.m, refresh()()).(model)
	r.shows("new text", true)
	r.shows("old text", false)

	text, err = "", errors.New("Jira 500")
	r.press("r")
	r.shows("description failed: Jira 500", true)
	r.shows("new text", false)
}

func TestRefreshWithoutSelectedTicketLeavesBranchPane(t *testing.T) {
	r := newRefresher(t)
	r.tickets[1].Branches = []Branch{{Name: "B-2-cart", Repo: "web"}}
	r.press("r", "l")
	if !r.m.inBranch || r.m.shown != "A-1" {
		t.Fatalf("setup: on %q, inBranch %v", r.m.shown, r.m.inBranch)
	}
	r.tickets = r.tickets[1:]
	r.press("r")
	if r.m.inBranch || r.m.shown != "B-2" {
		t.Errorf("on %q, inBranch %v; want B-2 in the ticket pane", r.m.shown, r.m.inBranch)
	}
}
