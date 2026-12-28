package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type JiraError struct {
	Msg    string
	Status int
}

func (e *JiraError) Error() string { return e.Msg }

// BranchSource is a swappable source of branches for an issue; dev-status is undocumented and may change.
type BranchSource func(issueID string) ([]Branch, error)

// PullRequest is one pull request as returned by dev-status, before it is attached to a Branch.
type PullRequest struct {
	Repo    string
	Branch  string // source branch
	Status  string // OPEN, MERGED or DECLINED
	Target  string // destination branch
	URL     string
	Updated time.Time
}

// PRSource is a swappable source of pull requests for an issue.
type PRSource func(issueID string) ([]PullRequest, error)

type Jira struct {
	baseURL string
	auth    string
	client  *http.Client
	mu      sync.Mutex
	me      string // current user's accountId, fetched on first use
}

type searchResponse struct {
	Issues []struct {
		ID     string `json:"id"`
		Key    string `json:"key"`
		Fields struct {
			Summary   string     `json:"summary"`
			Status    jiraStatus `json:"status"`
			IssueType struct {
				Name string `json:"name"`
			} `json:"issuetype"`
			Assignee *struct {
				AccountID   string `json:"accountId"`
				DisplayName string `json:"displayName"`
			} `json:"assignee"`
		} `json:"fields"`
	} `json:"issues"`
	NextPageToken string `json:"nextPageToken"`
	IsLast        bool   `json:"isLast"`
}

type jiraStatus struct {
	Name     string `json:"name"`
	Category struct {
		Key string `json:"key"`
	} `json:"statusCategory"`
}

type devStatusResponse struct {
	Detail []struct {
		Branches []struct {
			Name       string `json:"name"`
			URL        string `json:"url"`
			Repository struct {
				Name string `json:"name"`
			} `json:"repository"`
		} `json:"branches"`
	} `json:"detail"`
}

type devStatusPRResponse struct {
	Detail []struct {
		PullRequests []struct {
			Status         string `json:"status"`
			RepositoryName string `json:"repositoryName"`
			URL            string `json:"url"`
			LastUpdate     string `json:"lastUpdate"`
			Source         struct {
				Branch string `json:"branch"`
			} `json:"source"`
			Destination struct {
				Branch string `json:"branch"`
			} `json:"destination"`
		} `json:"pullRequests"`
	} `json:"detail"`
}

// adf is an Atlassian Document Format node, the rich text Jira API v3 returns.
type adf struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Content []adf          `json:"content"`
	Marks   []struct {
		Type  string         `json:"type"`
		Attrs map[string]any `json:"attrs"`
	} `json:"marks"`
}

// href is the target of the node's link mark, or "" when it is not a link.
func (n adf) href() string {
	for _, m := range n.Marks {
		if s, ok := m.Attrs["href"].(string); ok && m.Type == "link" {
			return stripControl(s)
		}
	}
	return ""
}

type issueResponse struct {
	Fields struct {
		Description adf `json:"description"`
		Comment     struct {
			Comments []struct {
				Author struct {
					DisplayName string `json:"displayName"`
				} `json:"author"`
				Created string `json:"created"`
				Body    adf    `json:"body"`
			} `json:"comments"`
		} `json:"comment"`
		Attachment []attachment `json:"attachment"`
	} `json:"fields"`
}

type attachment struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	Content   string `json:"content"`   // download URL
	Thumbnail string `json:"thumbnail"` // also set on videos, as a still frame
	MimeType  string `json:"mimeType"`
	Size      int64  `json:"size"`
}

func (a attachment) url() string {
	if a.Thumbnail != "" && strings.HasPrefix(a.MimeType, "image/") {
		// The content URL forces a download; a thumbnail opens in the browser.
		// shortcut: images over 2000px are scaled down to fit; raise the size if detail gets lost.
		return a.Thumbnail + "?width=2000&height=2000"
	}
	return a.Content
}

func createJira(c Config, client *http.Client) *Jira {
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(c.Email+":"+c.Token))
	return &Jira{baseURL: c.BaseURL, auth: auth, client: client}
}

func (j *Jira) get(path string, out any) error { return j.do("GET", path, nil, out) }

// do sends body as JSON when set and decodes the response into out when set.
func (j *Jira) do(method, path string, body, out any) error {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return &JiraError{Msg: err.Error()}
		}
	}
	res, err := j.fetch(method, path, "application/json", data)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// fetch sends the request, retrying once when rate limited, and turns failures into a JiraError.
// accept is the Accept header. On success the caller closes the body.
func (j *Jira) fetch(method, path, accept string, data []byte) (*http.Response, error) {
	res, err := j.send(method, path, accept, data)
	if err == nil && res.StatusCode == http.StatusTooManyRequests { // rate limited: wait as told, then retry once
		res.Body.Close()
		time.Sleep(retryAfter(res.Header.Get("Retry-After")))
		res, err = j.send(method, path, accept, data)
	}
	if err != nil {
		return nil, &JiraError{Msg: fmt.Sprintf("Network error reaching %s: %v", j.baseURL, err)}
	}
	if res.StatusCode >= 200 && res.StatusCode <= 299 {
		return res, nil
	}
	res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return nil, &JiraError{Msg: "Jira rejected the login (401): run trails setup, or check JIRA_EMAIL and JIRA_API_TOKEN if you set them", Status: 401}
	}
	return nil, &JiraError{Msg: fmt.Sprintf("Jira %d on %s", res.StatusCode, strings.SplitN(path, "?", 2)[0]), Status: res.StatusCode}
}

func (j *Jira) send(method, path, accept string, data []byte) (*http.Response, error) {
	var r io.Reader
	if data != nil {
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, j.baseURL+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", j.auth)
	req.Header.Set("Accept", accept)
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return j.client.Do(req)
}

// retryAfter reads a Retry-After header in seconds: 1s when missing or unparsable, at most 10s so the UI never stalls long.
func retryAfter(h string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(h))
	if err != nil || n < 0 {
		return time.Second
	}
	return min(time.Duration(n)*time.Second, 10*time.Second)
}

// SearchTickets returns tickets without branches, following nextPageToken.
func (j *Jira) SearchTickets(jql string) ([]Ticket, error) {
	var out []Ticket
	pageToken := ""
	for {
		q := url.Values{"jql": {jql}, "fields": {"summary,status,assignee,issuetype"}, "maxResults": {"100"}}
		if pageToken != "" {
			q.Set("nextPageToken", pageToken)
		}
		var data searchResponse
		if err := j.get("/rest/api/3/search/jql?"+q.Encode(), &data); err != nil {
			return nil, err
		}
		for _, i := range data.Issues {
			t := Ticket{ID: i.ID, Key: i.Key, Summary: stripControl(i.Fields.Summary), Status: i.Fields.Status.Name, Type: stripControl(i.Fields.IssueType.Name), StatusCategory: i.Fields.Status.Category.Key}
			if a := i.Fields.Assignee; a != nil {
				t.Assignee = &User{AccountID: a.AccountID, Name: stripControl(a.DisplayName)}
			}
			out = append(out, t)
		}
		if data.IsLast || data.NextPageToken == "" {
			return out, nil
		}
		pageToken = data.NextPageToken
	}
}

func (j *Jira) Branches(issueID string) ([]Branch, error) {
	q := url.Values{"issueId": {issueID}, "applicationType": {"bitbucket"}, "dataType": {"branch"}}
	var data devStatusResponse
	if err := j.get("/rest/dev-status/latest/issue/detail?"+q.Encode(), &data); err != nil {
		return nil, err
	}
	var out []Branch
	for _, d := range data.Detail {
		for _, b := range d.Branches {
			repo := b.Repository.Name
			if repo == "" {
				repo = "?"
			}
			out = append(out, Branch{Name: b.Name, Repo: repo, URL: b.URL})
		}
	}
	return out, nil
}

func (j *Jira) PullRequests(issueID string) ([]PullRequest, error) {
	q := url.Values{"issueId": {issueID}, "applicationType": {"bitbucket"}, "dataType": {"pullrequest"}}
	var data devStatusPRResponse
	if err := j.get("/rest/dev-status/latest/issue/detail?"+q.Encode(), &data); err != nil {
		return nil, err
	}
	var out []PullRequest
	for _, d := range data.Detail {
		for _, p := range d.PullRequests {
			out = append(out, PullRequest{Repo: p.RepositoryName, Branch: p.Source.Branch, Status: p.Status, Target: p.Destination.Branch, URL: p.URL, Updated: parseUpdated(p.LastUpdate)})
		}
	}
	return out, nil
}

// parseUpdated reads dev-status lastUpdate; a missing or unknown format gives zero, so the label shows no date.
func parseUpdated(s string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// IssueDetail fetches a ticket's description, comments and attachments.
// shortcut: uses the comments embedded in the issue (Jira caps that list); page /comment if long threads get cut.
func (j *Jira) IssueDetail(key string) (Detail, error) { return j.issueDetail(key, false) }

// issueDetail with ids set marks each attachment in the text by its ID instead of linking it.
func (j *Jira) issueDetail(key string, ids bool) (Detail, error) {
	var data issueResponse
	if err := j.get(issuePath(key)+"?fields=description,comment,attachment", &data); err != nil {
		return Detail{}, err
	}
	// Media nodes carry no URL and not the attachment's ID. Their alt is usually its filename, which costs no request.
	files := map[string]attachment{}
	for _, a := range data.Fields.Attachment {
		if _, dup := files[a.Filename]; dup {
			files[a.Filename] = attachment{} // ambiguous: needs the media ID
			continue
		}
		files[a.Filename] = a
	}
	unmatched := hasUnmatchedMedia(data.Fields.Description, files)
	for _, c := range data.Fields.Comment.Comments {
		unmatched = unmatched || hasUnmatchedMedia(c.Body, files)
	}
	if unmatched {
		for i, id := range j.mediaIDs(data.Fields.Attachment) {
			if id != "" {
				files[id] = data.Fields.Attachment[i]
			}
		}
	}
	d := Detail{Description: adfLines(data.Fields.Description, files, ids), Attachments: data.Fields.Attachment}
	for _, c := range data.Fields.Comment.Comments {
		d.Comments = append(d.Comments, Comment{Author: stripControl(c.Author.DisplayName), Created: c.Created, Body: adfLines(c.Body, files, ids)})
	}
	return d, nil
}

// hasUnmatchedMedia reports whether n holds a file whose alt does not name exactly one attachment.
func hasUnmatchedMedia(n adf, files map[string]attachment) bool {
	if n.Type == "media" || n.Type == "mediaInline" {
		alt, _ := n.Attrs["alt"].(string)
		link, _ := n.Attrs["url"].(string)
		return link == "" && files[alt].Content == ""
	}
	return slices.ContainsFunc(n.Content, func(c adf) bool { return hasUnmatchedMedia(c, files) })
}

// mediaIDs finds the media ID of each attachment, "" where Jira does not tell.
// Jira only reveals it in the address its content URL redirects to: .../file/<media ID>/binary.
func (j *Jira) mediaIDs(as []attachment) []string {
	client := *j.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	noFollow := &Jira{baseURL: j.baseURL, auth: j.auth, client: &client}
	ids := make([]string, len(as))
	slots := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, a := range as {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			res, err := noFollow.send("GET", "/rest/api/3/attachment/content/"+url.PathEscape(a.ID), "application/json", nil)
			if err != nil {
				return // the text still shows, this file just has no link
			}
			res.Body.Close()
			if _, rest, ok := strings.Cut(res.Header.Get("Location"), "/file/"); ok {
				ids[i], _, _ = strings.Cut(rest, "/")
			}
		}()
	}
	wg.Wait()
	return ids
}

func issuePath(key string) string { return "/rest/api/3/issue/" + url.PathEscape(key) }

// Attachment finds the file id on ticket key and, when it is an image with a thumbnail, fetches it at most 2000px wide.
// Data is nil for any other file.
func (j *Jira) Attachment(key, id string) (a attachment, data []byte, mime string, err error) {
	var issue issueResponse
	if err := j.get(issuePath(key)+"?fields=attachment", &issue); err != nil {
		return a, nil, "", err
	}
	i := slices.IndexFunc(issue.Fields.Attachment, func(a attachment) bool { return a.ID == id })
	if i < 0 {
		return a, nil, "", &JiraError{Msg: fmt.Sprintf("%s has no attachment %s", key, id)}
	}
	a = issue.Fields.Attachment[i]
	if a.Thumbnail == "" || !strings.HasPrefix(a.MimeType, "image/") {
		return a, nil, "", nil
	}
	path := "/rest/api/3/attachment/thumbnail/" + url.PathEscape(id) + "?width=2000&height=2000"
	// Follow the redirect to the media service: with redirect=false Jira ignores the size and sends its 200px thumbnail.
	res, err := j.fetch("GET", path, "*/*", nil) // image bytes, not JSON
	if err != nil {
		return a, nil, "", err
	}
	defer res.Body.Close()
	const maxImage = 20 << 20
	if data, err = io.ReadAll(io.LimitReader(res.Body, maxImage+1)); err != nil {
		return a, nil, "", &JiraError{Msg: fmt.Sprintf("reading attachment %s: %v", id, err)}
	}
	if len(data) > maxImage {
		return a, nil, "", &JiraError{Msg: fmt.Sprintf("attachment %s: Jira sent more than 20 MiB for its thumbnail", id)}
	}
	mime = http.DetectContentType(data) // the bytes, not the upload's mimeType: the thumbnail may be re-encoded
	if !strings.HasPrefix(mime, "image/") {
		return a, nil, "", &JiraError{Msg: fmt.Sprintf("attachment %s: Jira sent %s, not an image", id, mime)}
	}
	return a, data, mime, nil
}

// Ticket fetches one ticket with its branches and pull requests; BranchError or PRError says when a lookup failed.
func (j *Jira) Ticket(key string) (Ticket, error) {
	var issue struct {
		ID     string `json:"id"`
		Key    string `json:"key"`
		Fields struct {
			Summary string     `json:"summary"`
			Status  jiraStatus `json:"status"`
		} `json:"fields"`
	}
	if err := j.get(issuePath(key)+"?fields=summary,status", &issue); err != nil {
		return Ticket{}, err
	}
	t := Ticket{ID: issue.ID, Key: issue.Key, Summary: stripControl(issue.Fields.Summary), Status: issue.Fields.Status.Name, StatusCategory: issue.Fields.Status.Category.Key}
	loadBranches(&t, j.Branches, j.PullRequests)
	return t, nil
}

// Transitions lists the transitions Jira offers for a ticket in its current status.
func (j *Jira) Transitions(key string) ([]Transition, error) {
	var data struct {
		Transitions []struct {
			ID     string     `json:"id"`
			Name   string     `json:"name"`
			To     jiraStatus `json:"to"`
			Fields map[string]struct {
				Required        bool `json:"required"`
				HasDefaultValue bool `json:"hasDefaultValue"`
			} `json:"fields"`
		} `json:"transitions"`
	}
	if err := j.get(issuePath(key)+"/transitions?expand=transitions.fields", &data); err != nil {
		return nil, err
	}
	var out []Transition
	for _, t := range data.Transitions {
		needs := false
		for _, f := range t.Fields {
			needs = needs || (f.Required && !f.HasDefaultValue)
		}
		out = append(out, Transition{ID: t.ID, Name: stripControl(t.Name), To: stripControl(t.To.Name), ToCategory: t.To.Category.Key, NeedsFields: needs})
	}
	return out, nil
}

func (j *Jira) Transition(key, id string) error {
	return j.do("POST", issuePath(key)+"/transitions", map[string]any{"transition": map[string]string{"id": id}}, nil)
}

// AssignableUsers lists the people Jira allows as assignee of a ticket, sorted by name.
// shortcut: one page of up to 1000; page the endpoint if a project has more assignable users.
func (j *Jira) AssignableUsers(key string) ([]User, error) {
	var data []struct {
		AccountID   string `json:"accountId"`
		DisplayName string `json:"displayName"`
		AccountType string `json:"accountType"`
		Active      bool   `json:"active"`
	}
	q := url.Values{"issueKey": {key}, "maxResults": {"1000"}}
	if err := j.get("/rest/api/3/user/assignable/search?"+q.Encode(), &data); err != nil {
		return nil, err
	}
	var out []User
	for _, u := range data {
		if u.Active && u.AccountType == "atlassian" { // skip deactivated users and app/bot accounts
			out = append(out, User{AccountID: u.AccountID, Name: stripControl(u.DisplayName)})
		}
	}
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name) })
	return out, nil
}

// Assign sets a ticket's assignee; an empty accountID unassigns it.
func (j *Jira) Assign(key, accountID string) error {
	var id any // null unassigns
	if accountID != "" {
		id = accountID
	}
	return j.do("PUT", issuePath(key)+"/assignee", map[string]any{"accountId": id}, nil)
}

// Myself returns the current user's accountId, asking Jira only once.
func (j *Jira) Myself() (string, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.me != "" {
		return j.me, nil
	}
	var data struct {
		AccountID string `json:"accountId"`
	}
	if err := j.get("/rest/api/3/myself", &data); err != nil {
		return "", err
	}
	j.me = data.AccountID
	return j.me, nil
}

// stripControl drops control characters except newline and tab, so Jira users cannot send escape sequences to the terminal.
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

// adfWriter turns ADF into lines: one per block, a blank one between top-level blocks.
type adfWriter struct {
	files  map[string]attachment // by filename and, where looked up, by media ID
	ids    bool                  // mark attachments by ID instead of linking them
	lines  []Line
	open   bool   // the last line still takes text
	indent string // of the enclosing lists and quotes
	mark   string // list marker waiting for its item's first line
	style  lipgloss.Style
}

func adfLines(n adf, files map[string]attachment, ids bool) []Line {
	w := adfWriter{files: files, ids: ids, style: lipgloss.NewStyle()}
	w.node(n)
	blank := func(l Line) bool { return l.Mark == "" && strings.TrimSpace(l.Text) == "" }
	for len(w.lines) > 0 && blank(w.lines[0]) {
		w.lines = w.lines[1:]
	}
	for len(w.lines) > 0 && blank(w.lines[len(w.lines)-1]) {
		w.lines = w.lines[:len(w.lines)-1]
	}
	return w.lines
}

func (w *adfWriter) startLine() {
	if !w.open {
		w.lines = append(w.lines, Line{Indent: w.indent, Mark: w.mark})
		w.open, w.mark = true, ""
	}
}

// newline ends the line; with none open it leaves a blank one.
func (w *adfWriter) newline() {
	w.startLine()
	w.open = false
}

// write appends s, as a clickable link when href is set.
func (w *adfWriter) write(s, href string) {
	for i, part := range strings.Split(stripControl(s), "\n") {
		if i > 0 {
			w.newline()
		}
		if part == "" {
			continue
		}
		w.startLine()
		text := &w.lines[len(w.lines)-1].Text
		switch {
		case href == "":
			*text += w.style.Render(part)
		case !isWebURL(href) && !strings.HasPrefix(href, "mailto:"):
			*text += w.style.Render(part + " (" + stripControl(href) + ")") // nothing safe to click, so show it
		default:
			if isWebURL(part) {
				part = ansi.Truncate(bareURL(part), 60, "…")
			}
			*text += ansi.SetHyperlink(linkTarget(href)) + w.style.Underline(true).Render(part) + ansi.ResetHyperlink()
		}
	}
}

// linkTarget escapes what a terminal hyperlink may not hold: it takes printable ASCII only.
func linkTarget(href string) string {
	var b strings.Builder
	for _, c := range []byte(stripControl(href)) {
		if c <= ' ' || c >= 0x7f {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// nested writes n's children with a deeper indent, the first line carrying mark.
func (w *adfWriter) nested(n adf, indent, mark string) {
	if w.mark != "" { // a list right inside a list item: give the outer marker its own line
		w.newline()
	}
	outer := w.indent
	w.indent, w.mark = outer+indent, mark
	w.children(n)
	if w.mark != "" { // empty item
		w.newline()
	}
	w.indent = outer
}

func (w *adfWriter) children(n adf) {
	for _, c := range n.Content {
		w.node(c)
	}
	w.open = false
}

func (w *adfWriter) node(n adf) {
	attr := func(k string) string { s, _ := n.Attrs[k].(string); return s }
	outer := w.style
	switch n.Type {
	case "text":
		w.write(n.Text, n.href())
	case "hardBreak":
		w.newline()
	case "mention", "emoji", "status":
		text := attr("text")
		if text == "" {
			text = attr("shortName")
		}
		w.write(text, "")
	case "inlineCard":
		w.write(attr("url"), attr("url"))
	case "blockCard", "embedCard":
		w.write(attr("url"), attr("url"))
		w.open = false
	case "media", "mediaInline":
		name, link := attr("alt"), attr("url") // url is set on external images only
		file, ok := w.files[attr("id")]
		if !ok {
			file = w.files[name]
		}
		if link == "" {
			link = file.url()
		}
		if name == "" {
			name = file.Filename
		}
		if name == "" {
			name = "attachment"
		}
		switch {
		case w.ids && file.ID != "":
			kind := "file"
			if strings.HasPrefix(file.MimeType, "image/") {
				kind = "image"
			}
			w.write("["+kind+": "+name+", attachment "+file.ID+"]", "")
		case w.ids && link != "": // an external image, which Claude may be able to open
			w.write(name, link)
		case w.ids:
			w.write("[attachment: "+name+", no ID]", "")
		default:
			w.write("["+name+"]", link)
		}
		if n.Type == "media" {
			w.open = false
		}
	case "rule":
		w.write("────", "")
		w.open = false
	case "bulletList":
		for _, item := range n.Content {
			w.nested(item, "  ", "• ")
		}
	case "orderedList":
		first := 1
		if o, ok := n.Attrs["order"].(float64); ok {
			first = int(o)
		}
		for i, item := range n.Content {
			mark := fmt.Sprintf("%d. ", first+i)
			w.nested(item, strings.Repeat(" ", len(mark)), mark)
		}
	case "blockquote":
		w.nested(n, "│ ", "")
	case "heading":
		w.style = w.style.Bold(true)
		w.children(n)
	case "codeBlock":
		w.style = w.style.Faint(true)
		w.children(n)
	case "doc":
		for _, c := range n.Content {
			before := len(w.lines)
			w.node(c)
			w.open = false
			if len(w.lines) > before { // an empty paragraph adds no second blank line
				w.newline()
			}
		}
	default:
		w.children(n)
	}
	w.style = outer
}

// bareURL drops the parts of an address that people leave out when they write it.
func bareURL(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), "/")
	for _, scheme := range []string{"https://", "http://"} {
		s = strings.TrimPrefix(s, scheme)
	}
	return s
}

// prNumber splits a pull request URL into its repo's URL and its number, 0 when it has none.
func prNumber(u string) (repo string, n int) {
	repo, rest, _ := strings.Cut(u, "/pull-requests/")
	num, _, _ := strings.Cut(rest, "/")
	n, _ = strconv.Atoi(num)
	return repo, n
}

// attachPRs adds open and merged pull requests to their source branch; declined ones are dropped.
// Merges into the same target keep only the latest. Open PRs come first, then merges newest-first.
// Jira can keep a merged PR as OPEN. Bitbucket allows one open PR per source and target, so a merged PR
// with a higher number proves an OPEN one stale, and it is dropped too.
func attachPRs(branches []Branch, prs []PullRequest) {
	type route struct{ repo, source, target string }
	lastMerged := map[route]int{} // highest merged PR number
	for _, p := range prs {
		if repo, n := prNumber(p.URL); p.Status == "MERGED" {
			r := route{repo, p.Branch, p.Target}
			lastMerged[r] = max(lastMerged[r], n)
		}
	}
	for i := range branches {
		b := &branches[i]
		latest := map[string]int{} // target -> index in b.PRs of its kept merge
		for _, p := range prs {
			// shortcut: matches on branch name, plus repo when dev-status sends one; upgrade if repos share branch names without repositoryName.
			if p.Branch != b.Name || (p.Repo != "" && p.Repo != b.Repo) || (p.Status != "OPEN" && p.Status != "MERGED") {
				continue
			}
			if repo, n := prNumber(p.URL); p.Status == "OPEN" && n > 0 && n < lastMerged[route{repo, p.Branch, p.Target}] {
				continue
			}
			pr := PR{Status: p.Status, Target: p.Target, URL: p.URL, Updated: p.Updated}
			if p.Status == "MERGED" {
				if k, ok := latest[p.Target]; ok {
					kept := &b.PRs[k]
					if p.Updated.After(kept.Updated) {
						pr, *kept = *kept, pr
					}
					// The winner borrows the loser's URL when it has none, so b still opens a PR into this target.
					if !isWebURL(kept.URL) {
						kept.URL = pr.URL
					}
					continue
				}
				latest[p.Target] = len(b.PRs)
			}
			b.PRs = append(b.PRs, pr)
		}
		sort.SliceStable(b.PRs, func(x, y int) bool {
			px, py := b.PRs[x], b.PRs[y]
			if px.Status != py.Status {
				return px.Status == "OPEN"
			}
			return px.Status == "MERGED" && px.Updated.After(py.Updated)
		})
	}
}

// loadTickets fetches branches and pull requests with at most 5 tickets in flight, preserving order.
// A failed lookup keeps the ticket and records BranchError or PRError.
func loadTickets(search func(jql string) ([]Ticket, error), branches BranchSource, prs PRSource, jql string) ([]Ticket, error) {
	found, err := search(jql)
	if err != nil {
		return nil, err
	}
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i := range found {
		t := &found[i]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			loadBranches(t, branches, prs)
		}()
	}
	wg.Wait()
	return found, nil
}

// loadBranches adds t's branches and their pull requests; a failed lookup is recorded as BranchError or PRError.
func loadBranches(t *Ticket, branches BranchSource, prs PRSource) {
	b, err := branches(t.ID)
	if err != nil {
		t.BranchError = err.Error()
		return
	}
	t.Branches = b
	if len(b) == 0 {
		return
	}
	p, err := prs(t.ID)
	if err != nil {
		t.PRError = err.Error()
		return
	}
	attachPRs(t.Branches, p)
}
