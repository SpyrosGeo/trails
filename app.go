package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var ticketHelp = [][2]string{
	{"j/k ↑/↓", "move"},
	{"g/G", "top/bottom"},
	{"l/→/enter", "go to the branches; on a title, unfold"},
	{"h/←", "go to the group title, then fold it"},
	{"space", "fold/unfold group"},
	{"/", "filter (Esc clears)"},
	{"r", "refresh"},
	{"q", "quit"},
}

var branchHelp = [][2]string{
	{"j/k g/G", "pick a branch"},
	{"h/←/esc", "back to the tickets"},
	{"ctrl+d/u", "scroll, from either pane"},
	{"pgdn/pgup", "same"},
}

var pickerHelp = [][2]string{
	{"↑/↓ ctrl+j/k", "move"},
	{"enter", "choose"},
	{"esc", "clear search, then cancel"},
}

var (
	cyan     = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	keyStyle = cyan.Bold(true)
	magenta  = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))
	yellow   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	green    = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	red      = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	blue     = lipgloss.NewStyle().Foreground(lipgloss.Color("4"))
	grey     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	dim      = lipgloss.NewStyle().Faint(true)
	inverse  = lipgloss.NewStyle().Reverse(true)
	box      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
)

// statusStyle colors a status by its Jira category.
func statusStyle(category string) lipgloss.Style {
	switch category {
	case "indeterminate":
		return yellow
	case "new":
		return blue
	case "done":
		return green
	}
	return grey
}

type loadedMsg struct {
	tickets []Ticket
	err     error
}

type statusMsg struct {
	text string
	err  bool
}

// doneMsg ends an action; an empty status leaves the status line as it was, except a stale busy refusal.
type doneMsg struct {
	safe   bool // a safe action ended; the busy lock belongs to another one
	status statusMsg
	// edit changes ticketKey's ticket in the list, without a reload; nil for no change.
	ticketKey string
	edit      func(*Ticket)
}

var busyStatus = statusMsg{"busy: wait for the current action", true}

type pickMsg struct {
	action  Action
	row     Row
	title   string
	options []string
	other   bool // typed text that is no option can be chosen
}

type picker struct {
	pickMsg
	cursor int    // index into entries()
	query  string // typed search
}

// dwellTime is how long the cursor rests on a ticket before its description loads.
const dwellTime = 300 * time.Millisecond

// dwellMsg: the cursor has rested; seq tells whether it moved since.
type dwellMsg struct{ seq int }

// detailMsg brings a ticket's detail; gen is the refresh it belongs to.
type detailMsg struct {
	key string
	gen int
	detailState
}

// tickMsg comes every tickEvery, to redraw the list's age and start a due auto-refresh.
type tickMsg struct{}

// tickEvery is how late a due refresh can be; a whole minute would stretch every interval by one.
const tickEvery = 10 * time.Second

type detailState struct {
	loading bool
	stale   bool // from before the last refresh: shown until the new one arrives
	detail  Detail
	err     error
}

type model struct {
	load    func() ([]Ticket, error)
	actions []Action
	tickets []Ticket
	folded  map[string]bool // by status; kept across refreshes
	loading bool
	status  statusMsg
	cfg     Config // PR targets for the merge columns, and the auto-refresh interval

	now         func() time.Time
	refreshedAt time.Time // last successful load; zero before the first
	loadEndedAt time.Time // last load, failed or not; the auto-refresh interval counts from here
	loadStatus  statusMsg // the status the last load set, cleared by the next successful one
	outdated    bool      // an action changed a ticket during the running load, which may miss the change

	cursor    int   // index of the selected row when it was last resolved; the fallback when at is gone
	at        rowID // the selected row, so the cursor stays on it when rows change
	filter    string
	filtering bool
	help      bool
	busy      bool     // an action is running; a second one is refused
	pick      *picker  // open picker overlay, or nil
	inBranch  bool     // the branch pane has the keys
	branchAt  branchID // the selected branch of the selected ticket; the first one when not found
	scroll    int      // first line shown in the branch pane
	shown     string   // key of the ticket the branch pane was last set up for

	loadDetail func(key string) (Detail, error) // nil: no descriptions
	details    map[string]detailState           // by ticket key; stale after a refresh
	gen        int                              // counts refreshes, to drop details asked for before one
	dwellSeq   int

	width  int
	height int
}

func newModel(load func() ([]Ticket, error), actions []Action) model {
	return model{load: load, actions: actions, folded: map[string]bool{noBranchGroup: true}, details: map[string]detailState{}, loading: true, height: 24,
		now: func() time.Time { return time.Now().Round(0) }} // wall clock: the monotonic one can stop while the machine sleeps
}

func (m model) Init() tea.Cmd { return tea.Batch(m.fetch(), tick()) }

func tick() tea.Cmd {
	return tea.Tick(tickEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

// refreshDue: the interval has passed and nothing the user is in the middle of would be disturbed.
func (m model) refreshDue() bool {
	return m.cfg.RefreshMinutes > 0 && !m.loading && !m.busy && !m.filtering && m.pick == nil &&
		int(m.now().Sub(m.loadEndedAt)/time.Minute) >= m.cfg.RefreshMinutes
}

// age says how old the list is, or that it is being refreshed; "" before the first successful load.
func (m model) age() string {
	if m.refreshedAt.IsZero() {
		return ""
	}
	if m.loading {
		return "refreshing…"
	}
	switch min := int(m.now().Sub(m.refreshedAt) / time.Minute); {
	case min < 1:
		return "updated just now"
	case min < 60:
		return fmt.Sprintf("updated %dm ago", min)
	default:
		return fmt.Sprintf("updated %dh %dm ago", min/60, min%60)
	}
}

func (m model) fetch() tea.Cmd {
	return func() tea.Msg {
		t, err := m.load()
		return loadedMsg{t, err}
	}
}

func (m model) rows() []Row { return buildRows(m.tickets, m.filter, m.folded, m.cfg) }

// rowID names a row independently of its position: a ticket by key, a title by group.
type rowID struct{ group, key string }

func idOf(r Row) rowID {
	if r.Ticket != nil {
		return rowID{r.Group, r.Ticket.Key}
	}
	return rowID{group: r.Group}
}

type branchID struct{ repo, name string }

// sel finds the selected row; when it is gone, its group title, then the old position.
func (m model) sel(rows []Row) int {
	title := -1
	for i, r := range rows {
		switch {
		case r.Ticket != nil && r.Ticket.Key == m.at.key:
			return i
		case r.Ticket == nil && r.Group == m.at.group:
			title = i
		}
	}
	if title >= 0 {
		return title
	}
	return max(0, min(m.cursor, len(rows)-1))
}

// selected is the row under the cursor, with Branch set while the branch pane has the keys.
func (m model) selected() Row {
	rows := m.rows()
	if len(rows) == 0 {
		return Row{}
	}
	row := rows[m.sel(rows)]
	if m.inBranch && len(row.Branches) > 0 {
		row.Branch = row.Branches[m.selBranch(row)]
	}
	return row
}

func (m model) selBranch(row Row) int {
	return max(0, slices.IndexFunc(row.Branches, func(b *Branch) bool { return branchID{b.Repo, b.Name} == m.branchAt }))
}

// moveTo selects row i.
func (m model) moveTo(rows []Row, i int) model {
	if i >= 0 && i < len(rows) {
		m.cursor, m.at = i, idOf(rows[i])
	}
	return m
}

// lookupFailures names the tickets whose branch or pull request lookups failed.
func lookupFailures(tickets []Ticket) string {
	var msgs []string
	for _, kind := range []struct {
		what string
		err  func(Ticket) string
	}{
		{"branch", func(t Ticket) string { return t.BranchError }},
		{"pull request", func(t Ticket) string { return t.PRError }},
	} {
		var keys []string
		first := ""
		for _, t := range tickets {
			if e := kind.err(t); e != "" {
				keys = append(keys, t.Key)
				if first == "" {
					first = e
				}
			}
		}
		if len(keys) > 0 {
			msgs = append(msgs, fmt.Sprintf("%s lookup failed for %s: %s", kind.what, strings.Join(keys, ", "), first))
		}
	}
	return strings.Join(msgs, "; ")
}

// Update handles msg, then sets up the branch pane when another ticket got selected or the tickets were reloaded.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m, cmd := m.update(msg)
	key := ""
	if t := m.selected().Ticket; t != nil {
		key = t.Key
	} else {
		m.inBranch = false
	}
	_, loaded := msg.(loadedMsg)
	if key == m.shown && !loaded {
		return m, cmd
	}
	if key != m.shown {
		if loaded {
			m.inBranch = false // the ticket is gone; the keys must not act on another one's branches
		}
		m.shown, m.scroll, m.branchAt = key, 0, branchID{}
	}
	m.dwellSeq++
	if d, ok := m.details[key]; key == "" || m.loadDetail == nil || ok && d.err == nil && (!d.stale || d.loading) {
		return m, cmd
	}
	seq := m.dwellSeq
	return m, tea.Batch(cmd, tea.Tick(dwellTime, func(time.Time) tea.Msg { return dwellMsg{seq} }))
}

func (m model) update(msg tea.Msg) (model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		if m.refreshDue() {
			m.loading = true
			return m, tea.Batch(m.fetch(), tick())
		}
		return m, tick()
	case loadedMsg:
		outdated := m.outdated
		m.outdated = false
		if outdated && msg.err == nil {
			return m, m.fetch()
		}
		m.loading, m.loadEndedAt = false, m.now()
		if msg.err != nil {
			m.status = statusMsg{msg.err.Error(), true}
			m.loadStatus = m.status
			break
		}
		if m.status == m.loadStatus {
			m.status = statusMsg{}
		}
		m.loadStatus = statusMsg{}
		m.tickets, m.refreshedAt = msg.tickets, m.loadEndedAt
		old := m.details
		m.details = map[string]detailState{}
		for key, d := range old {
			if d.err == nil && (!d.loading || d.stale) { // has text to show meanwhile
				m.details[key] = detailState{detail: d.detail, stale: true}
			}
		}
		m.gen++
		if rows := m.rows(); m.at == (rowID{}) { // first load: start on a ticket, not on a title
			m = m.moveTo(rows, slices.IndexFunc(rows, func(r Row) bool { return r.Ticket != nil }))
		}
		if f := lookupFailures(msg.tickets); f != "" {
			m.status = statusMsg{f, true}
			m.loadStatus = m.status
		}
	case dwellMsg:
		if msg.seq != m.dwellSeq || m.shown == "" {
			break
		}
		key, gen, load := m.shown, m.gen, m.loadDetail
		old := m.details[key]
		m.details[key] = detailState{loading: true, stale: old.stale, detail: old.detail}
		return m, func() tea.Msg {
			d, err := load(key)
			return detailMsg{key, gen, detailState{detail: d, err: err}}
		}
	case detailMsg:
		if msg.gen == m.gen {
			m.details[msg.key] = msg.detailState
		}
	case doneMsg:
		if !msg.safe {
			m.busy = false
		}
		if msg.status.text != "" || m.status == busyStatus {
			m.status = msg.status
		}
		if msg.edit != nil {
			m.outdated = m.loading
			// Copy: rows from the previous slice may still be read by an action in flight.
			m.tickets = append([]Ticket(nil), m.tickets...)
			for i := range m.tickets {
				if m.tickets[i].Key == msg.ticketKey {
					msg.edit(&m.tickets[i])
				}
			}
		}
	case pickMsg:
		if !msg.action.Safe {
			m.busy = false
		}
		if m.pick != nil { // a picker is already open; keep the one the user is in
			m.status = statusMsg{msg.action.Label + ": another picker was open; run it again", true}
			break
		}
		m.pick = &picker{pickMsg: msg}
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

// setFold folds or unfolds group g; a cursor inside a folded group falls back to its title (sel).
func (m model) setFold(g string, fold bool) model {
	m.folded[g] = fold
	return m
}

func (m model) key(k tea.KeyMsg) (model, tea.Cmd) {
	if k.Type == tea.KeyCtrlC {
		return m, tea.Quit
	}
	if m.pick != nil {
		return m.pickKey(k)
	}
	if m.filtering {
		switch k.Type {
		case tea.KeyEsc:
			m.filter, m.filtering = "", false
		case tea.KeyEnter:
			m.filtering = false
		default:
			m.filter = editText(m.filter, k)
		}
		return m, nil
	}
	if m.help {
		m.help = false
		return m, nil
	}
	row := m.selected()
	switch s := k.String(); s {
	case "q":
		return m, tea.Quit
	case "/":
		m.filtering, m.inBranch = true, false
	case "?":
		m.help = true
	case "r":
		if !m.loading {
			m.loading = true
			return m, m.fetch()
		}
	case "ctrl+d", "pgdown":
		m = m.scrollBy(row, 1)
	case "ctrl+u", "pgup":
		m = m.scrollBy(row, -1)
	default:
		if m.inBranch {
			return m.branchKey(s, row)
		}
		return m.ticketKey(s, row)
	}
	return m, nil
}

func (m model) ticketKey(s string, row Row) (model, tea.Cmd) {
	rows := m.rows()
	sel := m.sel(rows)
	switch s {
	case "j", "down":
		m = m.moveTo(rows, min(sel+1, len(rows)-1))
	case "k", "up":
		m = m.moveTo(rows, max(sel-1, 0))
	case "g":
		m = m.moveTo(rows, 0)
	case "G":
		m = m.moveTo(rows, len(rows)-1)
	case "esc":
		m.filter = ""
	case " ":
		if row.Group != "" && row.Ticket == nil {
			m = m.setFold(row.Group, !m.folded[row.Group])
		}
	case "h", "left":
		switch {
		case row.Ticket != nil:
			for sel > 0 && rows[sel].Ticket != nil {
				sel--
			}
			m = m.moveTo(rows, sel)
		case row.Group != "":
			m = m.setFold(row.Group, true)
		}
	case "l", "right", "enter":
		switch {
		case row.Ticket != nil:
			m.inBranch = true
		case row.Folded:
			m = m.setFold(row.Group, false)
		case row.Group != "":
			m = m.moveTo(rows, sel+1)
		}
	default:
		return m.act(row, s)
	}
	return m, nil
}

func (m model) branchKey(s string, row Row) (model, tea.Cmd) {
	i := m.selBranch(row)
	switch s {
	case "j", "down":
		i++
	case "k", "up":
		i--
	case "g":
		i = 0
	case "G":
		i = len(row.Branches) - 1
	case "h", "left", "esc":
		m.inBranch = false
		if !m.status.err {
			m.status = statusMsg{} // "pick one" is stale now
		}
		return m, nil
	case "l", "right", "enter", " ":
		return m, nil
	default:
		return m.act(row, s)
	}
	if len(row.Branches) == 0 {
		return m, nil
	}
	b := row.Branches[max(0, min(i, len(row.Branches)-1))]
	m.branchAt = branchID{b.Repo, b.Name}
	// Keep the branch in view; the first one brings the header back too.
	_, width, height := m.panes()
	lines, at := m.branchPane(row, width)
	if b == row.Branches[0] {
		m.scroll = 0
	}
	m.scroll = min(max(clampScroll(m.scroll, len(lines), height), at+2-height), at)
	return m, nil
}

// scrollBy moves the branch pane's text half a pane down (1) or up (-1).
func (m model) scrollBy(row Row, dir int) model {
	if row.Ticket == nil {
		return m
	}
	_, width, height := m.panes()
	lines, _ := m.branchPane(row, width)
	m.scroll = clampScroll(clampScroll(m.scroll, len(lines), height)+dir*max(1, height/2), len(lines), height)
	return m
}

func clampScroll(scroll, lines, height int) int { return max(0, min(scroll, lines-height)) }

// act runs the action bound to key on row, or says why it cannot.
func (m model) act(row Row, key string) (model, tea.Cmd) {
	i := slices.IndexFunc(m.actions, func(a Action) bool { return a.Key == key })
	if i < 0 {
		return m, nil
	}
	a, t := m.actions[i], row.Ticket
	if t == nil {
		m.status = statusMsg{"select a ticket first", true}
		return m, nil
	}
	if a.On == OnBranch && row.Branch == nil {
		switch len(row.Branches) {
		case 0:
			why := " has no branch"
			if t.BranchError != "" {
				why = ": branch lookup failed, r to retry"
			}
			m.status = statusMsg{t.Key + why, true}
			return m, nil
		case 1:
			row.Branch = row.Branches[0]
		default:
			m.inBranch = true
			m.status = statusMsg{fmt.Sprintf("%d branches: pick one, then %s again", len(row.Branches), key), false}
			return m, nil
		}
	}
	return m.start(a, row)
}

// start runs a, refusing an unsafe action while another one is busy.
func (m model) start(a Action, row Row) (model, tea.Cmd) {
	if a.Safe {
		return m, startAction(a, row)
	}
	if m.busy {
		m.status = busyStatus
		return m, nil
	}
	m.busy, m.status = true, statusMsg{}
	return m, startAction(a, row)
}

// choose runs a picker's action with the chosen option or typed text; the busy lock is as in start.
func (m model) choose(a Action, row Row, choice int, text string) (model, tea.Cmd) {
	m.pick = nil
	if !a.Safe {
		m.busy, m.status = true, statusMsg{}
	}
	return m, runAction(a, row, choice, text)
}

// editText applies a typing key to s: runes and space append, backspace deletes.
func editText(s string, k tea.KeyMsg) string {
	switch k.Type {
	case tea.KeyBackspace, tea.KeyDelete:
		if r := []rune(s); len(r) > 0 {
			return string(r[:len(r)-1])
		}
	case tea.KeySpace:
		return s + " "
	case tea.KeyRunes:
		if !k.Alt {
			return s + string(k.Runes)
		}
	}
	return s
}

// pickEntry is a picker line: an option (choice is its index) or typed text (choice -1).
type pickEntry struct {
	label  string
	choice int
	text   string
}

// entries are the options containing the query, plus a use "<query>" entry when free text is allowed and no option is the query.
func (p picker) entries() []pickEntry {
	q := strings.TrimSpace(p.query)
	var out []pickEntry
	exact := false
	for i, o := range p.options {
		if strings.Contains(strings.ToLower(o), strings.ToLower(q)) {
			out = append(out, pickEntry{label: o, choice: i})
		}
		// "qa  ✓ 2 Dec" is exactly "qa": a label's text before two spaces is its name.
		exact = exact || strings.EqualFold(strings.SplitN(o, "  ", 2)[0], q)
	}
	if p.other && q != "" && !exact {
		out = append(out, pickEntry{label: fmt.Sprintf("use %q", q), choice: -1, text: q})
	}
	return out
}

// pickKey: typing filters, arrows or ctrl+j/k move, esc clears the search, then closes.
func (m model) pickKey(k tea.KeyMsg) (model, tea.Cmd) {
	p := *m.pick
	es := p.entries()
	switch k.String() {
	case "down", "ctrl+j":
		p.cursor = min(p.cursor+1, len(es)-1)
	case "up", "ctrl+k":
		p.cursor = max(p.cursor-1, 0)
	case "enter":
		if len(es) == 0 {
			break
		}
		e := es[min(p.cursor, len(es)-1)]
		return m.choose(p.action, p.row, e.choice, e.text)
	case "esc":
		if p.query == "" {
			m.pick = nil
			return m, nil
		}
		p.query, p.cursor = "", 0
	default:
		if q := editText(p.query, k); q != p.query {
			p.query, p.cursor = q, 0
		}
	}
	m.pick = &p
	return m, nil
}

// actionKey is the key bound to action id, or "" when there is no such action.
func (m model) actionKey(id string) string {
	for _, a := range m.actions {
		if a.ID == id {
			return a.Key
		}
	}
	return ""
}

func failed(a Action, err error) doneMsg {
	return doneMsg{safe: a.Safe, status: statusMsg{fmt.Sprintf("%s failed: %v", a.Label, err), true}}
}

// startAction runs Choose off the UI thread, then either runs the only option or opens the picker.
func startAction(a Action, row Row) tea.Cmd {
	if a.Choose == nil {
		return runAction(a, row, -1, "")
	}
	return func() tea.Msg {
		title, opts, err := a.Choose(row.Ticket, row.Branch)
		switch {
		case err != nil:
			return failed(a, err)
		case len(opts) == 0:
			return failed(a, errors.New("nothing to choose"))
		case len(opts) == 1:
			return runAction(a, row, 0, "")()
		}
		return pickMsg{a, row, title, opts, false}
	}
}

func runAction(a Action, row Row, choice int, text string) tea.Cmd {
	return func() tea.Msg {
		var last string
		var edits []func(*Ticket)
		var next *pickMsg
		err := a.Run(ActionContext{Ticket: row.Ticket, Branch: row.Branch, Choice: choice, Text: text,
			Notify: func(s string) { last = s },
			SetStatus: func(s, cat string) {
				edits = append(edits, func(t *Ticket) { t.Status, t.StatusCategory, t.Closed = s, cat, cat == "done" })
			},
			SetAssignee: func(u *User, mine bool) {
				edits = append(edits, func(t *Ticket) { t.Assignee, t.Mine, t.Away = u, mine, !mine })
			},
			Pick: func(title string, options []string, other bool, then func(ActionContext) error) {
				a.Choose, a.Run = nil, then
				next = &pickMsg{a, row, title, options, other}
			}})
		switch {
		case err != nil:
			return failed(a, err)
		case next != nil && len(next.options) == 0 && !next.other:
			return failed(a, errors.New("nothing to choose"))
		case next != nil:
			return *next
		}
		d := doneMsg{safe: a.Safe, status: statusMsg{last, false}}
		if len(edits) > 0 {
			d.ticketKey, d.edit = row.Ticket.Key, func(t *Ticket) {
				for _, e := range edits {
					e(t)
				}
			}
		}
		return d
	}
}

func (m model) View() string {
	if m.help {
		bold := lipgloss.NewStyle().Bold(true)
		section := func(title string, entries [][2]string, extra ...string) string {
			lines := []string{bold.Render(title)}
			for _, e := range entries {
				lines = append(lines, cyan.Render(fmt.Sprintf("%-13s", e[0]))+e[1])
			}
			return strings.Join(append(lines, extra...), "\n")
		}
		var actions [][2]string
		for _, a := range m.actions {
			on := "[ticket]"
			if a.On == OnBranch {
				on = "[branch]"
			}
			actions = append(actions, [2]string{a.Key, a.Label + " " + dim.Render(on)})
		}
		left := section("Tickets", ticketHelp) + "\n\n" + section("Branches", branchHelp)
		right := section("Actions", actions, "from either pane") + "\n\n" + section("Picker", pickerHelp, "type to filter")
		body := lipgloss.JoinHorizontal(lipgloss.Top, left, "    ", right)
		return box.Render(body + "\n" + dim.Render("any key to close"))
	}
	if p := m.pick; p != nil {
		lines := []string{lipgloss.NewStyle().Bold(true).Render(p.title), green.Render("/" + p.query + "▏")}
		opts := p.entries()
		if len(opts) == 0 {
			lines = append(lines, dim.Render("  no match"))
		}
		// Window of options around the cursor; 6 lines go to the border, title, search, hint and status line.
		h := max(1, m.height-6)
		start := max(0, min(p.cursor-h/2, len(opts)-h))
		for i := start; i < min(start+h, len(opts)); i++ {
			o := opts[i].label
			if i == p.cursor {
				lines = append(lines, inverse.Render("> "+o))
			} else {
				lines = append(lines, "  "+o)
			}
		}
		lines = append(lines, dim.Render("type to filter · ↑/↓ move · enter choose · esc cancel"))
		return box.Render(strings.Join(lines, "\n")) + "\n" + m.statusLine()
	}

	rows := m.rows()
	row := m.selected()
	left, right, height := m.panes()
	var lines []string
	scrolled := "" // how far down the branch pane is, when it does not fit
	switch {
	case m.loading && len(m.tickets) == 0:
		lines = append(lines, yellow.Render("Loading tickets…"))
	case len(rows) == 0 && m.filter != "":
		lines = append(lines, dim.Render("no matches"))
	case len(rows) == 0:
		lines = append(lines, dim.Render("no open tickets"))
	default:
		tickets := m.ticketPane(rows, left, height)
		branches, _ := m.branchPane(row, right)
		if n := len(branches); n > height {
			at := clampScroll(m.scroll, n, height)
			scrolled = fmt.Sprintf("%d%%", 100*at/(n-height))
			branches = branches[at : at+height]
		}
		switch {
		case m.split():
			for i := range height {
				l, r := "", ""
				if i < len(tickets) {
					l = tickets[i]
				}
				if i < len(branches) {
					r = branches[i]
				}
				lines = append(lines, padTo(l, left)+dim.Render(" │ ")+r)
			}
		case m.inBranch:
			lines = branches
		default:
			lines, scrolled = tickets, ""
		}
		for len(lines) < height { // keeps the footer at the bottom
			lines = append(lines, "")
		}
		for i := range lines {
			lines[i] = ansi.Truncate(lines[i], m.screenWidth(), "")
		}
	}

	filterLine := " "
	if m.filtering || m.filter != "" {
		cur := ""
		if m.filtering {
			cur = "▏"
		}
		filterLine = green.Render("/" + m.filter + cur)
	}
	if age := m.age(); lipgloss.Width(filterLine)+lipgloss.Width(age) < m.screenWidth() { // else the filter needs the room
		filterLine = padTo(filterLine, m.screenWidth()-lipgloss.Width(age)) + dim.Render(age)
	}
	lines = append(lines, filterLine, m.statusLine(), dim.Render(m.footer(row, scrolled)))
	return strings.Join(lines, "\n")
}

// footer lists the pane's own key, then the actions valid on row, cut from the right to fit; "? help" always stays.
func (m model) footer(row Row, scrolled string) string {
	parts := []string{"space fold"}
	switch {
	case m.inBranch:
		parts[0] = "h back"
	case row.Ticket != nil:
		parts[0] = "l branches"
	}
	for _, a := range m.actions {
		if row.Ticket != nil && (a.On != OnBranch || len(row.Branches) > 0) {
			parts = append(parts, a.Key+" "+a.Short)
		}
	}
	if scrolled != "" {
		parts = append(parts, "ctrl+d/u scroll "+scrolled)
	}
	parts = append(parts, "/ filter")
	for {
		line := strings.Join(append(parts, "? help"), " · ")
		if lipgloss.Width(line) <= m.screenWidth() || len(parts) == 0 {
			return line
		}
		parts = parts[:len(parts)-1]
	}
}

// statusLine is the last action's result, a running action, or a blank line.
func (m model) statusLine() string {
	style, text := green, m.status.text
	if m.status.err {
		style = red
	}
	if m.busy && text == "" {
		style, text = yellow, "working…"
	}
	if text == "" {
		text = " "
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(style.Render(text))
}

func prLabel(p PR) (string, lipgloss.Style) {
	if p.Status == "MERGED" {
		label := "merged → " + p.Target
		if !p.Updated.IsZero() {
			d := p.Updated.Local()
			layout := "2 Jan"
			if d.Year() != time.Now().Year() {
				layout = "2 Jan 2006"
			}
			label += " (" + d.Format(layout) + ")"
		}
		return label, green
	}
	return "PR open → " + p.Target, cyan
}

// mergeMark is what a merge column shows: ✓ merged (with the latest merge date), ◐ PR open, · nothing.
type mergeMark struct {
	sym  string
	when time.Time
}

// merged: ✓ in target's merge column; the one rule for mismatch, finished branches, the t order and @/! filters.
func merged(b *Branch, target string) bool { return branchMark(b, target).sym == "✓" }

// branchMark: an open PR wins over a merge, since it means more work is on its way to the target.
func branchMark(b *Branch, target string) mergeMark {
	mk := mergeMark{sym: "·"}
	for _, p := range b.PRs { // newest first (attachPRs)
		switch {
		case p.Target != target:
		case p.Status == "OPEN":
			return mergeMark{sym: "◐"}
		case p.Status == "MERGED" && mk.sym == "·":
			mk = mergeMark{"✓", p.Updated}
		}
	}
	return mk
}

// ticketMark combines a ticket's branches: ✓ when every branch is merged, ◐ when some are or a PR is open.
func ticketMark(t *Ticket, target string) mergeMark {
	all, some := len(t.Branches) > 0, false
	var when time.Time
	for i := range t.Branches {
		switch mk := branchMark(&t.Branches[i], target); mk.sym {
		case "✓":
			some = true
			if mk.when.After(when) {
				when = mk.when
			}
		case "◐":
			some, all = true, false
		default:
			all = false
		}
	}
	switch {
	case all:
		return mergeMark{"✓", when}
	case some:
		return mergeMark{sym: "◐"}
	}
	return mergeMark{sym: "·"}
}

func (mk mergeMark) text(dates bool) string {
	if dates && !mk.when.IsZero() {
		return mk.sym + " " + shortDate(mk.when)
	}
	return mk.sym
}

func (mk mergeMark) style() lipgloss.Style {
	switch mk.sym {
	case "✓":
		return green
	case "◐":
		return cyan
	}
	return dim
}

// shortDate fits a merge column: "2 Jan" this year, "Jan 06" before.
func shortDate(t time.Time) string {
	d := t.Local()
	if d.Year() == time.Now().Year() {
		return d.Format("2 Jan")
	}
	return d.Format("Jan 06")
}

// screenWidth is 80 until the terminal reports its size.
func (m model) screenWidth() int {
	if m.width == 0 {
		return 80
	}
	return m.width
}

// split: both panes side by side; a narrower terminal shows the one with the keys.
func (m model) split() bool { return m.screenWidth() >= 120 }

// panes are the widths of the ticket and branch pane and their height; 3 lines go to filter, status and footer.
func (m model) panes() (left, right, height int) {
	w, height := m.screenWidth(), max(1, m.height-3)
	if !m.split() {
		return w, w, height
	}
	left = w * 3 / 8
	return left, w - left - 3, height
}

func padTo(s string, w int) string { return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s))) }

// cell is one piece of a row: plain text for the inverse active row, styled text otherwise.
type cell struct{ plain, styled string }

func styledCell(s string, style lipgloss.Style) cell { return cell{s, style.Render(s)} }

// lay fits text into width and appends the columns, each col wide and gap after the last.
// The active row is plain inverse text since nested colors would reset the inverse.
func lay(text cell, cells []cell, width, col, gap int, active bool) string {
	left := max(1, width-len(cells)*(col+gap))
	line := padTo(ansi.Truncate(text.plain, left, "…"), left)
	styled := padTo(ansi.Truncate(text.styled, left, "…"), left)
	for _, c := range cells {
		space := strings.Repeat(" ", gap)
		line += space + padTo(c.plain, col)
		styled += space + padTo(c.styled, col)
	}
	if active {
		return inverse.Render(line)
	}
	return styled
}

// ticketPane is the window of rows around the cursor. Merge columns are one letter wide here; the branch pane names them.
func (m model) ticketPane(rows []Row, width, height int) []string {
	keyWidth := 0
	for _, r := range rows {
		if r.Ticket != nil {
			keyWidth = max(keyWidth, lipgloss.Width(r.Ticket.Key))
		}
	}
	sel := m.sel(rows)
	start := max(0, min(sel-height/2, len(rows)-height))
	var lines []string
	for i := start; i < min(start+height, len(rows)); i++ {
		lines = append(lines, m.ticketLine(rows[i], keyWidth, width, i == sel))
	}
	return lines
}

func (m model) ticketLine(r Row, keyWidth, width int, selected bool) string {
	active := selected && !m.inBranch
	var cells []cell
	if r.Ticket == nil {
		arrow := "▾"
		if r.Folded {
			arrow = "▸"
		}
		style := statusStyle(r.Category).Bold(true)
		if r.Group != noBranchGroup {
			for _, t := range m.cfg.PRTargets {
				cells = append(cells, styledCell(ansi.Truncate(t, 1, ""), style))
			}
		}
		return lay(styledCell(fmt.Sprintf("%s %s (%d)", arrow, r.Group, r.Count), style), cells, width, 1, 1, active)
	}
	t := r.Ticket
	mark := "  "
	if selected {
		mark = "> "
	}
	key, rest := padTo(t.Key, keyWidth), t.Summary
	if _, behind := mismatch(t, m.cfg); behind || t.BranchError != "" {
		rest = "⚠ " + rest
	}
	text := cell{mark + key + "  " + rest, mark + keyStyle.Render(key) + "  " + rest}
	if r.Group == noBranchGroup {
		status := "[" + t.Status + "] "
		text = cell{mark + key + "  " + status + rest, mark + keyStyle.Render(key) + "  " + statusStyle(t.StatusCategory).Render(status) + rest}
	}
	if t.Away || t.Closed {
		text.styled = dim.Render(text.plain)
	}
	if len(t.Branches) > 0 {
		for _, target := range m.cfg.PRTargets {
			mk := ticketMark(t, target)
			cells = append(cells, styledCell(mk.sym, mk.style()))
		}
	}
	return lay(text, cells, width, 1, 1, active)
}

// branchPane is everything known about the row's ticket, and the line of the selected branch.
func (m model) branchPane(row Row, width int) (lines []string, at int) {
	t := row.Ticket
	if t == nil {
		return []string{dim.Render("no ticket selected")}, 0
	}
	bold := lipgloss.NewStyle().Bold(true)
	add := func(s ...string) { lines = append(lines, s...) }
	wrap := func(s string) { add(strings.Split(lipgloss.NewStyle().Width(width).Render(s), "\n")...) }

	wrap(keyStyle.Render(t.Key) + "  " + bold.Render(t.Summary))
	var facts []string
	if t.Type != "" {
		facts = append(facts, dim.Render(t.Type))
	}
	who := "unassigned"
	if t.Assignee != nil {
		who = t.Assignee.Name
	}
	facts = append(facts, statusStyle(t.StatusCategory).Render(t.Status), dim.Render(who))
	if t.Away || t.Closed {
		facts = append(facts, yellow.Render("gone on refresh"))
	}
	wrap(strings.Join(facts, dim.Render(" · ")))
	if target, ok := mismatch(t, m.cfg); ok {
		wrap(yellow.Render("⚠ not all in " + target))
	}
	add("")

	switch {
	case t.BranchError != "":
		wrap(red.Render("branch lookup failed: " + t.BranchError))
	case len(t.Branches) == 0:
		hint := "no branch"
		if k := m.actionKey("new-branch"); k != "" {
			hint += " · " + k + " creates one"
		}
		add(dim.Render(hint))
	default:
		at = m.branchLines(row, width, &lines)
	}
	if t.PRError != "" {
		wrap(red.Render("pull request lookup failed: " + t.PRError))
	}

	if m.loadDetail == nil {
		return lines, at
	}
	add("", bold.Render("DESCRIPTION"))
	d, ok := m.details[t.Key]
	switch {
	case !ok || d.loading && !d.stale:
		add(dim.Render("loading…"))
		return lines, at
	case d.err != nil:
		wrap(red.Render("description failed: " + d.err.Error()))
		return lines, at
	case len(d.detail.Description) == 0:
		add(dim.Render("none"))
	}
	add(wrapLines(d.detail.Description, width)...)
	add("", bold.Render(fmt.Sprintf("COMMENTS (%d)", len(d.detail.Comments))))
	comments := slices.Clone(d.detail.Comments)
	slices.Reverse(comments) // newest first
	for i, c := range comments {
		if i > 0 {
			add("")
		}
		created := c.Created
		if len(created) >= 16 {
			created = strings.Replace(created[:16], "T", " ", 1)
		}
		add(cyan.Render(c.Author) + " " + dim.Render(created))
		add(wrapLines(c.Body, width)...)
	}
	return lines, at
}

// branchLines appends the branches under their repo, with the merge columns, and returns the selected one's line.
func (m model) branchLines(row Row, width int, lines *[]string) (at int) {
	bold := lipgloss.NewStyle().Bold(true)
	targets := m.cfg.PRTargets
	col, need := 1, 0
	for _, t := range targets {
		col = max(col, lipgloss.Width(t))
	}
	for _, b := range row.Branches {
		need = max(need, 2+lipgloss.Width(b.Name))
	}
	// Merge dates show when the branch names still fit next to them.
	dated := max(col, lipgloss.Width("✓ 20 Dec"))
	dates := width-len(targets)*(dated+2) >= min(need, 60)
	if dates {
		col = dated
	}

	title := styledCell("BRANCHES", bold)
	if n := len(row.Ticket.Branches); len(row.Branches) < n {
		note := fmt.Sprintf("  %d of %d branches", len(row.Branches), n)
		title = cell{title.plain + note, title.styled + dim.Render(note)}
	}
	var heads []cell
	for _, t := range targets {
		heads = append(heads, styledCell(t, bold))
	}
	*lines = append(*lines, lay(title, heads, width, col, 2, false))

	sel, repo := m.selBranch(row), ""
	for i, b := range row.Branches {
		if i == 0 || b.Repo != repo {
			repo = b.Repo
			*lines = append(*lines, magenta.Render(repo[strings.LastIndex(repo, "/")+1:]))
		}
		active := m.inBranch && i == sel
		mark := "  "
		if active {
			mark = "> "
		}
		text := cell{mark + b.Name, mark + b.Name}
		if row.Ticket.Away || row.Ticket.Closed || finished(b, targets) {
			text.styled = dim.Render(text.plain)
		}
		var cells []cell
		for _, target := range targets {
			mk := branchMark(b, target)
			cells = append(cells, styledCell(mk.text(dates), mk.style()))
		}
		if i == sel {
			at = len(*lines)
		}
		*lines = append(*lines, lay(text, cells, width, col, 2, active))
		if !active && len(row.Branches) > 1 {
			continue
		}
		var others []string // pull requests into branches without a column
		for _, p := range b.PRs {
			if !slices.Contains(targets, p.Target) {
				label, style := prLabel(p)
				others = append(others, style.Render(label))
			}
		}
		if len(others) > 0 {
			*lines = append(*lines, ansi.Truncate("    "+strings.Join(others, ", "), width, "…"))
		}
	}
	return at
}

// prefix starts the line's first wrapped line: its indent, with the list marker in place of the indent's end.
func (l Line) prefix() string {
	return strings.TrimSuffix(l.Indent, strings.Repeat(" ", lipgloss.Width(l.Mark))) + l.Mark
}

// wrapLines wraps ticket text to width, keeping each line's indent on the lines it wraps to.
func wrapLines(ls []Line, width int) []string {
	var out []string
	for _, l := range ls {
		prefix := l.prefix()
		style := lipgloss.NewStyle().Width(max(10, width-lipgloss.Width(l.Indent)))
		for _, s := range strings.Split(style.Render(l.Text), "\n") {
			out = append(out, dim.Render(prefix)+s)
			prefix = l.Indent
		}
	}
	return out
}
