package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func serveFixture(t *testing.T, h func(w http.ResponseWriter, r *http.Request) string) *Jira {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := os.ReadFile("testdata/" + h(w, r))
		if err != nil {
			t.Error(err)
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return createJira(Config{BaseURL: srv.URL, Email: "me@x", Token: "t"}, srv.Client())
}

func TestSearchTicketsPaginatesWithAuth(t *testing.T) {
	var auth string
	j := serveFixture(t, func(w http.ResponseWriter, r *http.Request) string {
		auth = r.Header.Get("Authorization")
		if f := r.URL.Query().Get("fields"); !strings.Contains(f, "issuetype") {
			t.Errorf("fields %q", f)
		}
		if r.URL.Query().Get("nextPageToken") == "page2" {
			return "search-page2.json"
		}
		return "search-page1.json"
	})
	tickets, err := j.SearchTickets("status = x")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, tk := range tickets {
		keys = append(keys, tk.Key)
	}
	if !reflect.DeepEqual(keys, []string{"SHOP-43", "SHOP-41", "GIFT-1431"}) {
		t.Errorf("keys %v", keys)
	}
	if tk := tickets[1]; tk.Status != "Ready For QA" || tk.StatusCategory != "indeterminate" || tk.Assignee == nil || *tk.Assignee != (User{"u9", "Ann"}) {
		t.Errorf("ticket %+v", tk)
	}
	if tickets[1].Type != "Bug" || tickets[0].Type != "" {
		t.Errorf("types %q %q", tickets[0].Type, tickets[1].Type)
	}
	if tickets[0].Assignee != nil {
		t.Errorf("unassigned ticket got %+v", tickets[0].Assignee)
	}
	if want := "Basic " + base64.StdEncoding.EncodeToString([]byte("me@x:t")); auth != want {
		t.Errorf("auth %q", auth)
	}
}

func TestBranchesFromDevStatus(t *testing.T) {
	j := serveFixture(t, func(w http.ResponseWriter, r *http.Request) string {
		if r.URL.Path != "/rest/dev-status/latest/issue/detail" || r.URL.Query().Get("applicationType") != "bitbucket" {
			t.Errorf("unexpected request %s", r.URL)
		}
		return "dev-status-10041.json"
	})
	got, err := j.Branches("10041")
	if err != nil {
		t.Fatal(err)
	}
	want := []Branch{
		{Name: "bugfix/SHOP-41-list-view-–-screen-size-issue", Repo: "shop/web", URL: "https://bitbucket.org/x"},
		{Name: "SHOP-41-followup", Repo: "shop/admin"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestUnauthorizedPointsToSetup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	_, err := createJira(Config{BaseURL: srv.URL}, srv.Client()).SearchTickets("x")
	if err == nil || !strings.Contains(err.Error(), "run trails setup, or check JIRA_EMAIL and JIRA_API_TOKEN") {
		t.Errorf("err %v", err)
	}
}

func TestRateLimitRetriesOnceWithBody(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if len(bodies) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
		}
	}))
	defer srv.Close()
	if err := createJira(Config{BaseURL: srv.URL}, srv.Client()).Assign("A-1", "u"); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 || bodies[1] != bodies[0] || bodies[1] == "" {
		t.Errorf("bodies %q", bodies)
	}
}

func TestRateLimitGivesUpAfterOneRetry(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	err := createJira(Config{BaseURL: srv.URL}, srv.Client()).Assign("A-1", "u")
	if calls != 2 || err == nil || !strings.Contains(err.Error(), "429") {
		t.Errorf("calls %d err %v", calls, err)
	}
}

func TestRetryAfter(t *testing.T) {
	for h, want := range map[string]time.Duration{"": time.Second, "x": time.Second, "-1": time.Second, "3": 3 * time.Second, "999": 10 * time.Second} {
		if got := retryAfter(h); got != want {
			t.Errorf("%q: %v want %v", h, got, want)
		}
	}
}

func TestLoadTicketsKeepsFailuresAndCapsConcurrency(t *testing.T) {
	var found []Ticket
	for i := range 12 {
		found = append(found, Ticket{ID: string(rune('a' + i)), Key: "K-" + string(rune('a'+i))})
	}
	var mu sync.Mutex
	inFlight, peak := 0, 0
	branches := func(id string) ([]Branch, error) {
		mu.Lock()
		inFlight++
		peak = max(peak, inFlight)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		inFlight--
		mu.Unlock()
		if id == "d" {
			return nil, errors.New("boom")
		}
		return []Branch{{Name: "b-" + id, Repo: "r"}}, nil
	}
	prs := func(id string) ([]PullRequest, error) {
		if id == "e" {
			return nil, errors.New("pr boom")
		}
		return []PullRequest{{Repo: "r", Branch: "b-" + id, Status: "MERGED", Target: "develop"}}, nil
	}
	tickets, err := loadTickets(func(string) ([]Ticket, error) { return found, nil }, branches, prs, "jql")
	if err != nil {
		t.Fatal(err)
	}
	if peak != 5 {
		t.Errorf("peak %d", peak)
	}
	for i, tk := range tickets {
		if tk.Key != found[i].Key {
			t.Errorf("order changed at %d: %s", i, tk.Key)
		}
	}
	if tickets[3].BranchError != "boom" || len(tickets[3].Branches) != 0 {
		t.Errorf("failed ticket %+v", tickets[3])
	}
	if !reflect.DeepEqual(tickets[4].Branches, []Branch{{Name: "b-e", Repo: "r"}}) || tickets[4].PRError != "pr boom" {
		t.Errorf("PR failure should keep branches: %+v", tickets[4])
	}
	if !reflect.DeepEqual(tickets[5].Branches[0].PRs, []PR{{Status: "MERGED", Target: "develop"}}) {
		t.Errorf("ticket 5 %+v", tickets[5])
	}
}

func TestPullRequestsAttachToBranches(t *testing.T) {
	j := serveFixture(t, func(w http.ResponseWriter, r *http.Request) string {
		if r.URL.Query().Get("dataType") == "pullrequest" {
			return "dev-status-pr-10041.json"
		}
		return "dev-status-10041.json"
	})
	branches, err := j.Branches("10041")
	if err != nil {
		t.Fatal(err)
	}
	prs, err := j.PullRequests("10041")
	if err != nil {
		t.Fatal(err)
	}
	attachPRs(branches, prs)
	// Two merges into develop collapse to the later one, #120.
	merged := parseUpdated("2026-11-20T10:00:00.000+0000") // its zone depends on the machine's, so parse it the same way
	if got := branches[0].PRs; !reflect.DeepEqual(got, []PR{{Status: "MERGED", Target: "develop", URL: "https://bitbucket.org/shop/web/pull-requests/120", Updated: merged}}) {
		t.Errorf("merged branch %v", got)
	}
	// The declined PR into develop is dropped; the open one into main stays.
	if got := branches[1].PRs; !reflect.DeepEqual(got, []PR{{Status: "OPEN", Target: "main"}}) {
		t.Errorf("followup branch %v", got)
	}
}

func TestAttachPRsDedupsMergesAndOrders(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	b := []Branch{{Name: "x", Repo: "r"}, {Name: "y", Repo: "r"}, {Name: "z", Repo: "r"}}
	attachPRs(b, []PullRequest{
		{Branch: "x", Status: "MERGED", Target: "develop", URL: "https://bb/d1", Updated: day(1)},
		{Branch: "x", Status: "MERGED", Target: "main", URL: "https://bb/m1", Updated: day(5)},
		{Branch: "x", Status: "MERGED", Target: "develop", URL: "https://bb/d3", Updated: day(3)},
		{Branch: "x", Status: "OPEN", Target: "develop", URL: "https://bb/o"},
		{Branch: "x", Status: "OPEN", Target: "develop", URL: "https://bb/o2"},
		{Branch: "x", Status: "MERGED", Target: "develop", URL: "https://bb/d2", Updated: day(2)},
		// Merge-only branch: b opens the newest merge.
		{Branch: "y", Status: "MERGED", Target: "develop", URL: "https://bb/y1", Updated: day(1)},
		{Branch: "y", Status: "MERGED", Target: "qa", URL: "https://bb/y4", Updated: day(4)},
		// Newest merge without a URL borrows the older one's, in either arrival order.
		{Branch: "z", Status: "MERGED", Target: "develop", URL: "https://bb/z1", Updated: day(1)},
		{Branch: "z", Status: "MERGED", Target: "develop", Updated: day(6)},
		{Branch: "z", Status: "MERGED", Target: "main", Updated: day(5)},
		{Branch: "z", Status: "MERGED", Target: "main", URL: "https://bb/z2", Updated: day(2)},
	})
	urls := func(br Branch) []string {
		var out []string
		for _, p := range br.PRs {
			out = append(out, p.URL)
		}
		return out
	}
	if got, want := urls(b[0]), []string{"https://bb/o", "https://bb/o2", "https://bb/m1", "https://bb/d3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("x got %v, want %v", got, want)
	}
	if got, want := urls(b[2]), []string{"https://bb/z1", "https://bb/z2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("z got %v, want %v", got, want)
	}
	if got := b[2].PRs[0].Updated; !got.Equal(day(6)) {
		t.Errorf("z kept merge dated %v, want the newest", got)
	}
	for i, want := range []string{"https://bb/o", "https://bb/y4", "https://bb/z1"} {
		if got, _ := bitbucketURL(&b[i]); got != want {
			t.Errorf("bitbucketURL(%s) = %q, want %q", b[i].Name, got, want)
		}
	}
}

func TestAttachPRsDropsStaleOpen(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	pr := func(status, target, url string, updated time.Time) PullRequest {
		return PullRequest{Branch: "x", Status: status, Target: target, URL: url, Updated: updated}
	}
	const web, api = "https://bitbucket.org/shop/web/pull-requests/", "https://bitbucket.org/shop/api/pull-requests/"
	for _, c := range []struct {
		name         string
		open, merged PullRequest
		stale        bool
	}{
		{"older than the merge", pr("OPEN", "qa", web+"100", day(8)), pr("MERGED", "qa", web+"200", day(28)), true},
		{"newer, merge updated later", pr("OPEN", "qa", web+"300", day(8)), pr("MERGED", "qa", web+"200", day(28)), false},
		{"no number", pr("OPEN", "qa", "https://bb/o", day(8)), pr("MERGED", "qa", web+"200", day(28)), false},
		{"merge into another target", pr("OPEN", "master", web+"100", day(8)), pr("MERGED", "qa", web+"200", day(28)), false},
		{"merge in another repo", pr("OPEN", "qa", web+"100", day(8)), pr("MERGED", "qa", api+"200", day(28)), false},
	} {
		for _, prs := range [][]PullRequest{{c.open, c.merged}, {c.merged, c.open}} {
			b := []Branch{{Name: "x", Repo: "shop/web"}}
			attachPRs(b, prs)
			wantPRs, wantURL, wantMark := 2, c.open.URL, "◐"
			if c.stale {
				wantPRs, wantURL, wantMark = 1, "https://bitbucket.org/shop/web/pull-requests/new?dest=qa&source=x", "✓"
			}
			if got := b[0].PRs; len(got) != wantPRs || (got[0].Status == "OPEN") == c.stale {
				t.Errorf("%s: got %v", c.name, got)
			}
			if got, _ := prURL(&b[0], c.open.Target); got != wantURL {
				t.Errorf("%s: prURL = %q, want %q", c.name, got, wantURL)
			}
			if got := branchMark(&b[0], c.open.Target).sym; got != wantMark {
				t.Errorf("%s: mark %s, want %s", c.name, got, wantMark)
			}
		}
	}
}

func TestParseUpdated(t *testing.T) {
	want := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	for _, s := range []string{"2026-11-20T10:00:00.000+0000", "2026-11-20T10:00:00Z", "2026-11-20T10:00:00+00:00"} {
		if got := parseUpdated(s); !got.Equal(want) {
			t.Errorf("parseUpdated(%q) = %v", s, got)
		}
	}
	for _, s := range []string{"", "yesterday"} {
		if got := parseUpdated(s); !got.IsZero() {
			t.Errorf("parseUpdated(%q) = %v, want zero", s, got)
		}
	}
}

func TestAttachPRsMatchesRepo(t *testing.T) {
	b := []Branch{{Name: "develop-x", Repo: "a"}}
	attachPRs(b, []PullRequest{{Repo: "b", Branch: "develop-x", Status: "MERGED", Target: "main"}})
	if len(b[0].PRs) != 0 {
		t.Errorf("PR from another repo attached: %v", b[0].PRs)
	}
}

func TestIssueDetailFlattensADF(t *testing.T) {
	j := serveFixture(t, func(w http.ResponseWriter, r *http.Request) string {
		if r.URL.Path != "/rest/api/3/issue/A-1" || r.URL.Query().Get("fields") != "description,comment,attachment" {
			t.Errorf("unexpected request %s", r.URL)
		}
		return "issue-detail.json"
	})
	d, err := j.IssueDetail("A-1")
	if err != nil {
		t.Fatal(err)
	}
	want := Detail{Description: []Line{{Text: "Hello @Ana"}, {Text: "second line]0;pwned"}, {},
		{Indent: "   ", Mark: "1. ", Text: "first"}, {Indent: "   ", Mark: "2. ", Text: "second"}, {},
		{Indent: "  ", Mark: "• ", Text: "one"}, {Indent: "  ", Mark: "• ", Text: "two"}},
		Comments: []Comment{{Author: "Bob", Created: "2026-11-20T10:05:00.000+0000", Body: []Line{{Text: "looks good"}}}}}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("got %#v", d)
	}
}

var hyperlink = regexp.MustCompile("\x1b]8;;([^\x07]+)\x07(.*?)\x1b]8;;\x07")

// plain joins lines, with hyperlinks as <text|url>.
func plain(ls []Line) string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Mark+hyperlink.ReplaceAllString(l.Text, "<$2|$1>"))
	}
	return strings.Join(out, "\n")
}

func TestTextStructureAndWrapping(t *testing.T) {
	var n adf
	err := json.Unmarshal([]byte(`{"type":"doc","content":[
		{"type":"paragraph"},
		{"type":"orderedList","attrs":{"order":9},"content":[{"type":"listItem","content":[
			{"type":"paragraph","content":[{"type":"text","text":"alpha beta gamma"}]},
			{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"nested"}]}]},{"type":"listItem"}]}]}]},
		{"type":"paragraph"},
		{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"quoted words wrap"}]}]},
		{"type":"codeBlock","content":[{"type":"text","text":"a\n\n  b"}]},
		{"type":"paragraph","content":[{"type":"text","text":"a linked text","marks":[{"type":"link","attrs":{"href":"https://d"}}]}]}
	]}`), &n)
	if err != nil {
		t.Fatal(err)
	}
	lines := wrapLines(adfLines(n, nil, false), 14)
	var got []string
	for _, l := range lines {
		got = append(got, strings.TrimRight(ansi.Strip(l), " "))
	}
	want := []string{"9. alpha beta", "   gamma", "   • nested", "   •", "", "│ quoted words", "│ wrap", "", "a", "", "  b", "", "a linked text"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	// Every wrapped line must open and close its own link, or the other pane becomes part of it.
	for _, l := range wrapLines(adfLines(n, nil, false)[len(adfLines(n, nil, false))-1:], 10) {
		if strings.Count(l, "\x1b]8;;https://d") != 1 || strings.Count(l, "\x1b]8;;\x07") != 1 {
			t.Errorf("link not closed on its line: %q", l)
		}
	}
}

func TestIssueDetailLinksImagesAndURLs(t *testing.T) {
	link := func(text, href string) string {
		return `{"type":"text","text":"` + text + `","marks":[{"type":"strong"},{"type":"link","attrs":{"href":"` + href + `"}}]}`
	}
	media := func(attrs string) string { return `{"type":"media","attrs":{` + attrs + `}}` }
	for _, tc := range []struct{ name, block, content, want string }{
		{"image", "mediaSingle", media(`"alt":"a.png"`), "<[a.png]|https://j/1>"},
		{"image then caption", "mediaSingle", media(`"alt":"a.png"`) + `,{"type":"caption","content":[{"type":"text","text":"cap"}]}`, "<[a.png]|https://j/1>\ncap"},
		{"viewable image", "mediaSingle", media(`"alt":"view.png"`), "<[view.png]|https://j/t/5?width=2000&height=2000>"},
		{"video", "mediaSingle", media(`"alt":"v.webm"`), "<[v.webm]|https://j/6>"},
		{"group", "mediaGroup", media(`"alt":"a.png"`) + "," + media(`"alt":"gone.png"`), "<[a.png]|https://j/1>\n[gone.png]"},
		{"duplicate filename", "mediaSingle", media(`"alt":"dup.png"`), "[dup.png]"},
		{"duplicate filename, by media ID", "mediaSingle", media(`"alt":"dup.png","id":"m-3"`), "<[dup.png]|https://j/3>"},
		{"no name, by media ID", "mediaSingle", media(`"id":"m-1"`), "<[a.png]|https://j/1>"},
		{"edited name, by media ID", "mediaSingle", media(`"alt":"login","id":"m-1"`), "<[login]|https://j/1>"},
		{"unknown media ID", "mediaSingle", media(`"id":"m-9"`), "[attachment]"},
		{"external, no name", "mediaSingle", media(`"type":"external","url":"https://x/i.png"`), "<[attachment]|https://x/i.png>"},
		{"inline", "paragraph", `{"type":"text","text":"see "},{"type":"mediaInline","attrs":{"alt":"a.png"}},{"type":"text","text":" ok"}`, "see <[a.png]|https://j/1> ok"},
		{"hidden link", "paragraph", link("docs", "https://d") + `,{"type":"text","text":" ok"}`, "<docs|https://d> ok"},
		{"visible link", "paragraph", link("https://d", "https://d/"), "<d|https://d/>"},
		{"visible email", "paragraph", link("a@b.c", "mailto:a@b.c"), "<a@b.c|mailto:a@b.c>"},
		{"visible domain", "paragraph", link("www.x.com", "https://www.x.com/"), "<www.x.com|https://www.x.com/>"},
		{"block card then text", "expand", `{"type":"blockCard","attrs":{"url":"https://c"}},{"type":"paragraph","content":[{"type":"text","text":"next"}]}`, "<c|https://c>\nnext"},
		{"embed card then text", "expand", `{"type":"embedCard","attrs":{"url":"https://c"}},{"type":"paragraph","content":[{"type":"text","text":"next"}]}`, "<c|https://c>\nnext"},
		{"link over two nodes", "paragraph", link("do", "https://d") + "," + link("cs", "https://d"), "<do|https://d><cs|https://d>"},
		{"adjacent links", "paragraph", link("a", "https://x") + "," + link("b", "https://y"), "<a|https://x><b|https://y>"},
		{"unsafe link", "paragraph", link("x", "file:///etc/passwd"), "x (file:///etc/passwd)"},
		{"greek link", "paragraph", link("x", "https://d/Μ α"), "<x|https://d/%CE%9C%20%CE%B1>"},
		{"control characters", "paragraph", link("x", `https://d\u001b]0;`), "<x|https://d]0;>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := `{"type":"doc","content":[{"type":"` + tc.block + `","content":[` + tc.content + `]}]}`
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if id, ok := strings.CutPrefix(r.URL.Path, "/rest/api/3/attachment/content/"); ok {
					if !strings.Contains(tc.content, `"media`) || tc.name == "image" {
						t.Errorf("needless media ID lookup: %s", r.URL)
					}
					w.Header().Set("Location", "https://media.invalid/file/m-"+id+"/binary?token=x")
					w.WriteHeader(http.StatusSeeOther)
					return
				}
				if !strings.Contains(r.URL.Query().Get("fields"), "attachment") {
					t.Errorf("attachment not requested: %s", r.URL)
				}
				w.Write([]byte(`{"fields":{"description":` + doc + `,"comment":{"comments":[{"body":` + doc + `}]},"attachment":[
					{"id":"1","filename":"a.png","content":"https://j/1"},
					{"id":"5","filename":"view.png","content":"https://j/5","thumbnail":"https://j/t/5","mimeType":"image/png"},
					{"id":"6","filename":"v.webm","content":"https://j/6","thumbnail":"https://j/t/6","mimeType":"video/webm"},
					{"id":"2","filename":"dup.png","content":"https://j/2"},{"id":"3","filename":"dup.png","content":"https://j/3"},{"id":"4","filename":"dup.png","content":"https://j/4"}]}}`))
			}))
			defer srv.Close()
			d, err := createJira(Config{BaseURL: srv.URL}, srv.Client()).IssueDetail("A-1")
			if err != nil {
				t.Fatal(err)
			}
			if desc, body := plain(d.Description), plain(d.Comments[0].Body); desc != tc.want || body != tc.want {
				t.Errorf("description %q, comment %q, want %q", desc, body, tc.want)
			}
		})
	}
}

func TestTicketWrites(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		switch r.URL.Path {
		case "/rest/api/3/issue/A-1/transitions":
			if r.Method == "GET" {
				w.Write([]byte(`{"transitions":[{"id":"11","name":"Review","to":{"name":"In Review"},"fields":{"x":{"required":true,"hasDefaultValue":true}}},
					{"id":"31","name":"Close","to":{"name":"Done","statusCategory":{"key":"done"}},"fields":{"resolution":{"required":true,"hasDefaultValue":false}}}]}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "/rest/api/3/issue/A-1/assignee":
			w.WriteHeader(http.StatusNoContent)
		case "/rest/api/3/user/assignable/search":
			w.Write([]byte(`[{"accountId":"z","displayName":"zed","accountType":"atlassian","active":true},
				{"accountId":"b","displayName":"Bot","accountType":"app","active":true},
				{"accountId":"o","displayName":"Old","accountType":"atlassian","active":false},
				{"accountId":"a","displayName":"Ann","accountType":"atlassian","active":true}]`))
		case "/rest/api/3/myself":
			w.Write([]byte(`{"accountId":"me-id"}`))
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}))
	defer srv.Close()
	j := createJira(Config{BaseURL: srv.URL}, srv.Client())

	ts, err := j.Transitions("A-1")
	want := []Transition{{ID: "11", Name: "Review", To: "In Review"}, {ID: "31", Name: "Close", To: "Done", ToCategory: "done", NeedsFields: true}}
	if err != nil || !reflect.DeepEqual(ts, want) {
		t.Errorf("transitions %+v %v", ts, err)
	}
	us, err := j.AssignableUsers("A-1")
	if err != nil || !reflect.DeepEqual(us, []User{{"a", "Ann"}, {"z", "zed"}}) {
		t.Errorf("users %+v %v", us, err)
	}
	for range 2 {
		if id, err := j.Myself(); id != "me-id" || err != nil {
			t.Errorf("myself %q %v", id, err)
		}
	}
	calls = nil
	if err := j.Transition("A-1", "11"); err != nil {
		t.Error(err)
	}
	if err := j.Assign("A-1", "a"); err != nil {
		t.Error(err)
	}
	if err := j.Assign("A-1", ""); err != nil {
		t.Error(err)
	}
	wantCalls := []string{
		`POST /rest/api/3/issue/A-1/transitions {"transition":{"id":"11"}}`,
		`PUT /rest/api/3/issue/A-1/assignee {"accountId":"a"}`,
		`PUT /rest/api/3/issue/A-1/assignee {"accountId":null}`,
	}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("calls %q", calls)
	}
}

func TestMyselfAskedOnce(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Write([]byte(`{"accountId":"me-id"}`))
	}))
	defer srv.Close()
	j := createJira(Config{BaseURL: srv.URL}, srv.Client())
	j.Myself()
	j.Myself()
	if n != 1 {
		t.Errorf("asked %d times", n)
	}
}
