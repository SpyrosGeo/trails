package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func serveJira(t *testing.T, h http.HandlerFunc) *Jira {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return createJira(Config{BaseURL: srv.URL}, srv.Client())
}

func TestTicketDetailMarksAttachmentsByID(t *testing.T) {
	j := serveJira(t, func(w http.ResponseWriter, r *http.Request) {
		para := func(content string) string { return `{"type":"paragraph","content":[` + content + `]}` }
		doc := func(blocks ...string) string { return `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}` }
		w.Write([]byte(`{"fields":{"description":` + doc(
			para(`{"type":"text","text":"see "},{"type":"text","text":"docs","marks":[{"type":"strong"},{"type":"link","attrs":{"href":"https://d"}}]}`),
			`{"type":"mediaSingle","content":[{"type":"media","attrs":{"alt":"a.png"}}]}`,
			`{"type":"bulletList","content":[{"type":"listItem","content":[`+para(`{"type":"text","text":"one"}`)+`]}]}`,
			`{"type":"mediaGroup","content":[{"type":"media","attrs":{"alt":"gone.png"}},{"type":"media","attrs":{"type":"external","alt":"ext.png","url":"https://x/i.png"}}]}`,
		) + `,"comment":{"comments":[
			{"author":{"displayName":"Ana"},"created":"2026-11-01T09:00:00.000+0000","body":` + doc(para(`{"type":"text","text":"first"}`)) + `},
			{"author":{"displayName":"Bob"},"created":"2026-11-02T09:00:00.000+0000","body":` + doc(para(`{"type":"mediaInline","attrs":{"alt":"log.txt"}}`)) + `}]},
			"attachment":[{"id":"5","filename":"a.png","mimeType":"image/png","size":12,"thumbnail":"https://j/t/5","content":"https://j/5"},
			{"id":"6","filename":"log.txt","mimeType":"text/plain","size":3,"content":"https://j/6"}]}}`))
	})
	got, err := ticketDetail(j, "A-1")
	if err != nil {
		t.Fatal(err)
	}
	want := `DESCRIPTION
see [docs](https://d)

[image: a.png, attachment 5]

• one

[attachment: gone.png, no ID]
[ext.png](https://x/i.png)

COMMENTS (2)

Ana, 2026-11-01T09:00:00.000+0000
first

Bob, 2026-11-02T09:00:00.000+0000
[file: log.txt, attachment 6]

ATTACHMENTS (2)
5  a.png  image/png  12 bytes
6  log.txt  text/plain  3 bytes
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestGetAttachment(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n rest")
	j := serveJira(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/attachment/thumbnail/5" { // Jira redirects to the media service, which scales
			if q := r.URL.Query(); q.Has("redirect") || q.Get("width") != "2000" {
				t.Errorf("thumbnail query %q", r.URL.RawQuery)
			}
			if a := r.Header.Get("Accept"); a != "*/*" {
				t.Errorf("thumbnail Accept %q", a)
			}
			http.Redirect(w, r, "/media/5?width=2000", http.StatusFound)
			return
		}
		if r.URL.Path == "/media/5" {
			w.Write(png)
			return
		}
		w.Write([]byte(`{"fields":{"attachment":[{"id":"5","filename":"a.png","mimeType":"image/png","size":12,"thumbnail":"https://j/t/5"},
			{"id":"6","filename":"log.txt","mimeType":"text/plain","size":3}]}}`))
	})
	res, err := getAttachment(j, "A-1", "5")
	if err != nil {
		t.Fatal(err)
	}
	if img, ok := res.Content[1].(*mcp.ImageContent); !ok || string(img.Data) != string(png) || img.MIMEType != "image/png" {
		t.Errorf("image content %#v", res.Content)
	}
	res, err = getAttachment(j, "A-1", "6")
	if err != nil || len(res.Content) != 1 || !strings.HasPrefix(res.Content[0].(*mcp.TextContent).Text, "log.txt  text/plain  3 bytes\n") {
		t.Errorf("non-image: %v %#v", err, res)
	}
	if _, err := getAttachment(j, "A-1", "9"); err == nil || err.Error() != "A-1 has no attachment 9" {
		t.Errorf("unknown ID: %v", err)
	}
}

func TestTicketBranches(t *testing.T) {
	j := serveJira(t, func(w http.ResponseWriter, r *http.Request) {
		file := "dev-status-10041.json"
		switch {
		case r.URL.Path == "/rest/api/3/issue/A-1":
			w.Write([]byte(`{"id":"10041","key":"A-1","fields":{"summary":"List view","status":{"name":"Ready for QA"}}}`))
			return
		case r.URL.Query().Get("issueId") != "10041":
			t.Errorf("unexpected request %s", r.URL)
		case r.URL.Query().Get("dataType") == "pullrequest":
			file = "dev-status-pr-10041.json"
		}
		data, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Error(err)
		}
		w.Write(data)
	})
	got, err := ticketBranches(j, Config{PRTargets: []string{"develop", "main"}, StatusTargets: map[string]string{"Ready for QA": "develop"}}, "A-1")
	if err != nil {
		t.Fatal(err)
	}
	want := `A-1  Ready for QA: List view
mismatch: status "Ready for QA" expects develop
bugfix/SHOP-41-list-view-–-screen-size-issue  repo shop/web  develop ✓  main ·
  MERGED into develop 2026-11-20: https://bitbucket.org/shop/web/pull-requests/120
SHOP-41-followup  repo shop/admin  develop ·  main ◐
  OPEN into main
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTicketBranchesKeepsBranchesWhenPRLookupFails(t *testing.T) {
	j := serveJira(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/3/issue/A-1":
			w.Write([]byte(`{"id":"10041","key":"A-1","fields":{"summary":"List view","status":{"name":"In Progress"}}}`))
		case r.URL.Query().Get("dataType") == "pullrequest":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			data, _ := os.ReadFile("testdata/dev-status-10041.json")
			w.Write(data)
		}
	})
	// Its status expects develop, but with no pull requests known that cannot be judged, so no mismatch line.
	got, err := ticketBranches(j, Config{PRTargets: []string{"develop"}, StatusTargets: map[string]string{"In Progress": "develop"}}, "A-1")
	if err != nil {
		t.Fatal(err)
	}
	want := `A-1  In Progress: List view
pull request lookup failed: Jira 500 on /rest/dev-status/latest/issue/detail
bugfix/SHOP-41-list-view-–-screen-size-issue  repo shop/web  develop ·
SHOP-41-followup  repo shop/admin  develop ·
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTicketBranchesReportsFailedBranchLookup(t *testing.T) {
	j := serveJira(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/issue/A-1" {
			w.Write([]byte(`{"id":"10041","key":"A-1","fields":{"summary":"List view","status":{"name":"In Progress"}}}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	got, err := ticketBranches(j, Config{}, "A-1")
	want := "A-1  In Progress: List view\nbranch lookup failed: Jira 500 on /rest/dev-status/latest/issue/detail\n"
	if err != nil || got != want {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestGetAttachmentRefusesOversizedThumbnail(t *testing.T) {
	j := serveJira(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/rest/api/3/attachment/thumbnail/") {
			w.Write(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 20<<20)...))
			return
		}
		w.Write([]byte(`{"fields":{"attachment":[{"id":"5","filename":"a.png","mimeType":"image/png","thumbnail":"https://j/t/5"}]}}`))
	})
	if _, err := getAttachment(j, "A-1", "5"); err == nil || !strings.Contains(err.Error(), "more than 20 MiB") {
		t.Errorf("got %v", err)
	}
}

func TestToolErrorNamesTheRequest(t *testing.T) {
	j := serveJira(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
	if _, err := ticketDetail(j, "A-1"); err == nil || err.Error() != "Jira 404 on /rest/api/3/issue/A-1" {
		t.Errorf("got %v", err)
	}
}
