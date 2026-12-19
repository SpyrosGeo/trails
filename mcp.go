package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type keyInput struct {
	Key string `json:"key" jsonschema:"the ticket key, such as PROJ-123"`
}

type attachmentInput struct {
	Key string `json:"key" jsonschema:"the ticket key, such as PROJ-123"`
	ID  string `json:"id" jsonschema:"the attachment ID, as ticket_detail lists it"`
}

// runMCP serves read-only Jira tools over stdin and stdout until the client disconnects.
func runMCP(j *Jira, cfg Config) error {
	s := mcp.NewServer(&mcp.Implementation{Name: "trails", Version: version}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "ticket_detail", Description: "A Jira ticket's description and comments as markdown, oldest comment first, then its attachments. " +
		"Images in the text show as [image: name, attachment ID]; fetch one with get_attachment."},
		func(_ context.Context, _ *mcp.CallToolRequest, in keyInput) (*mcp.CallToolResult, any, error) {
			text, err := ticketDetail(j, in.Key)
			return textResult(text), nil, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "get_attachment", Description: "One attachment of a Jira ticket: an image is returned for viewing, scaled to at most 2000px; any other file only by name, type and size."},
		func(_ context.Context, _ *mcp.CallToolRequest, in attachmentInput) (*mcp.CallToolResult, any, error) {
			res, err := getAttachment(j, in.Key, in.ID)
			return res, nil, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "ticket_branches", Description: "A Jira ticket's status and its Bitbucket branches, each with its merge state per target branch " +
		"(✓ merged, ◐ pull request open, · neither) and its pull requests."},
		func(_ context.Context, _ *mcp.CallToolRequest, in keyInput) (*mcp.CallToolResult, any, error) {
			text, err := ticketBranches(j, cfg, in.Key)
			return textResult(text), nil, err
		})
	return s.Run(context.Background(), &mcp.StdioTransport{})
}

func textResult(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func ticketDetail(j *Jira, key string) (string, error) {
	d, err := j.issueDetail(key, true)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("DESCRIPTION\n")
	if len(d.Description) == 0 {
		b.WriteString("none\n")
	}
	b.WriteString(markdown(d.Description))
	fmt.Fprintf(&b, "\nCOMMENTS (%d)\n", len(d.Comments))
	for _, c := range d.Comments {
		fmt.Fprintf(&b, "\n%s, %s\n%s", c.Author, c.Created, markdown(c.Body))
	}
	fmt.Fprintf(&b, "\nATTACHMENTS (%d)\n", len(d.Attachments))
	for _, a := range d.Attachments {
		fmt.Fprintf(&b, "%s  %s  %s  %d bytes\n", a.ID, stripControl(a.Filename), a.MimeType, a.Size)
	}
	return b.String(), nil
}

func getAttachment(j *Jira, key, id string) (*mcp.CallToolResult, error) {
	a, data, mime, err := j.Attachment(key, id)
	if err != nil {
		return nil, err
	}
	about := fmt.Sprintf("%s  %s  %d bytes", stripControl(a.Filename), a.MimeType, a.Size)
	if data == nil {
		return textResult(about + "\nnot an image Jira can show, so only its details are returned"), nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: about}, &mcp.ImageContent{Data: data, MIMEType: mime}}}, nil
}

func ticketBranches(j *Jira, cfg Config, key string) (string, error) {
	t, err := j.Ticket(key)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s: %s\n", t.Key, t.Status, t.Summary)
	if target, ok := mismatch(&t, cfg); ok {
		fmt.Fprintf(&b, "mismatch: status %q expects %s\n", t.Status, target)
	}
	switch {
	case t.BranchError != "":
		fmt.Fprintf(&b, "branch lookup failed: %s\n", t.BranchError)
	case len(t.Branches) == 0:
		b.WriteString("no branches\n")
	}
	if t.PRError != "" {
		fmt.Fprintf(&b, "pull request lookup failed: %s\n", t.PRError)
	}
	for i := range t.Branches {
		br := &t.Branches[i]
		fmt.Fprintf(&b, "%s  repo %s", br.Name, br.Repo)
		for _, target := range cfg.PRTargets {
			fmt.Fprintf(&b, "  %s %s", target, branchMark(br, target).sym)
		}
		b.WriteString("\n")
		for _, p := range br.PRs {
			fmt.Fprintf(&b, "  %s into %s", p.Status, p.Target)
			if !p.Updated.IsZero() {
				fmt.Fprintf(&b, " %s", p.Updated.Format("2006-01-02"))
			}
			if p.URL != "" {
				fmt.Fprintf(&b, ": %s", p.URL)
			}
			b.WriteString("\n")
		}
	}
	return b.String(), nil
}

var osc8 = regexp.MustCompile("\x1b]8;;([^\x07]*)\x07(.*?)\x1b]8;;\x07")

// markdown turns ticket text into plain lines: terminal hyperlinks become [text](url), styles are dropped.
func markdown(ls []Line) string {
	var b strings.Builder
	for _, l := range ls {
		prefix := strings.TrimSuffix(l.Indent, strings.Repeat(" ", lipgloss.Width(l.Mark))) + l.Mark // as wrapLines does
		b.WriteString(strings.TrimRight(prefix+ansi.Strip(osc8.ReplaceAllString(l.Text, "[$2]($1)")), " ") + "\n")
	}
	return b.String()
}
