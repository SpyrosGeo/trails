package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// TestScreenshot renders the app with made-up tickets to docs/screenshot.png for the README.
// It needs rsvg-convert and the Adwaita Mono font: a PNG looks the same in every browser, where an SVG takes the viewer's font.
// TRAILS_SCREENSHOT=docs go test -run TestScreenshot
func TestScreenshot(t *testing.T) {
	dir := os.Getenv("TRAILS_SCREENSHOT")
	if dir == "" {
		t.Skip("set TRAILS_SCREENSHOT=<dir> to write the README screenshot")
	}
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI) // 16 colors: the only SGR colors cellStyle reads
	defer lipgloss.SetColorProfile(prev)

	cfg := Config{BaseURL: "https://example.atlassian.net", PRTargets: []string{"master", "uat", "qa"}, StatusTargets: map[string]string{"Ready for QA": "qa"}}
	none := func(string) error { return nil }
	actions, err := withKeymap(appActions(cfg, "", createJira(cfg, nil), none, none), nil) // no action runs, so Jira is never called
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(func() ([]Ticket, error) { return demoTickets(), nil }, actions)
	m.cfg = cfg
	m.loadDetail = func(string) (Detail, error) { return demoDetail(), nil }
	tm := send(send(m, tea.WindowSizeMsg{Width: 150, Height: 28}), m.fetch()()) // not Init, which also starts the timer
	tm = send(tm, dwellMsg{tm.(model).dwellSeq})                                // the description loads once the cursor rests

	png := exec.Command("rsvg-convert", "--zoom", "2", "--output", filepath.Join(dir, "screenshot.png"))
	png.Stdin, png.Stderr = strings.NewReader(ansiSVG(tm.View(), "trails")), os.Stderr
	if err := png.Run(); err != nil {
		t.Fatalf("rsvg-convert: %v", err)
	}
}

func demoTickets() []Ticket {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 10, 0, 0, 0, time.UTC) } // fixed, like the comment dates, so a rerun draws the same picture
	me := &User{AccountID: "me", Name: "You"}
	return []Ticket{
		{ID: "1", Key: "SHOP-142", Summary: "Checkout total rounds VAT twice", Status: "In Progress", StatusCategory: "indeterminate", Type: "Bug", Assignee: me, Mine: true,
			Branches: []Branch{
				{Name: "bugfix/SHOP-142-vat-rounding", Repo: "shop/web", PRs: []PR{{Status: "OPEN", Target: "uat"}, {Status: "MERGED", Target: "qa", Updated: day(16)}}},
				{Name: "SHOP-142-vat-api", Repo: "shop/api", PRs: []PR{{Status: "MERGED", Target: "uat", Updated: day(17)}, {Status: "MERGED", Target: "qa", Updated: day(15)}}},
			}},
		{ID: "2", Key: "SHOP-151", Summary: "Saved carts expire after login", Status: "In Progress", StatusCategory: "indeterminate", Type: "Story", Assignee: me, Mine: true,
			Branches: []Branch{{Name: "feature/SHOP-151-saved-carts", Repo: "shop/web", PRs: []PR{{Status: "OPEN", Target: "qa"}}}}},
		{ID: "3", Key: "SHOP-133", Summary: "Coupon field accepts expired codes", Status: "Ready for QA", StatusCategory: "indeterminate", Type: "Bug", Assignee: me, Mine: true,
			Branches: []Branch{{Name: "bugfix/SHOP-133-coupon-expiry", Repo: "shop/web", PRs: []PR{{Status: "MERGED", Target: "uat", Updated: day(12)}}}}},
		{ID: "4", Key: "SHOP-120", Summary: "Product grid jumps while images load", Status: "Ready for UAT", StatusCategory: "indeterminate", Type: "Bug", Assignee: me, Mine: true,
			Branches: []Branch{{Name: "bugfix/SHOP-120-grid-jump", Repo: "shop/web", PRs: []PR{
				{Status: "MERGED", Target: "master", Updated: day(9)}, {Status: "MERGED", Target: "uat", Updated: day(8)}, {Status: "MERGED", Target: "qa", Updated: day(5)}}}}},
		{ID: "5", Key: "SHOP-160", Summary: "Add Apple Pay to checkout", Status: "To Do", StatusCategory: "new", Type: "Story", Assignee: me, Mine: true},
		{ID: "6", Key: "SHOP-162", Summary: "Search suggestions ignore accents", Status: "To Do", StatusCategory: "new", Type: "Bug", Assignee: me, Mine: true},
	}
}

func demoDetail() Detail {
	text := func(s string) []Line { return []Line{{Text: s}} }
	return Detail{
		Description: []Line{
			{Text: "With two items at 9.99, the summary shows 24.59 but the payment page charges 24.60."},
			{},
			{Text: "Steps:"},
			{Indent: "   ", Mark: "1. ", Text: "Add two items at 9.99 to the cart"},
			{Indent: "   ", Mark: "2. ", Text: "Go to checkout and compare the totals"},
			{},
			{Text: "[totals.png]"},
		},
		Comments: []Comment{
			{Author: "Maria K.", Created: "2026-12-15T09:12:00.000+0000", Body: text("Only for carts with more than one VAT rate.")},
			{Author: "Nikos P.", Created: "2026-12-16T14:40:00.000+0000", Body: text("API fix is on qa, the web part is in review.")},
		},
	}
}

// ansiSVG draws terminal output as an SVG terminal window: SGR colors and styles are kept, other escapes dropped.
func ansiSVG(screen, title string) string {
	const cw, lh, pad, top = 8.4, 19.0, 16.0, 40.0
	palette := []string{"#414868", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
		"#565f89", "#ff7a93", "#b9f27c", "#ff9e64", "#7da6ff", "#c0a8ff", "#a4daff", "#c0caf5"}
	const fgDefault, bgDefault = "#c0caf5", "#1a1b26"

	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	cols := 0
	for _, l := range lines {
		cols = max(cols, ansi.StringWidth(l))
	}
	w, h := pad*2+float64(cols)*cw, top+pad+float64(len(lines))*lh

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`+"\n", w, h, w, h)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" rx="10" fill="%s"/>`+"\n", bgDefault)
	for i, c := range []string{"#ff5f57", "#febc2e", "#28c840"} {
		fmt.Fprintf(&b, `<circle cx="%d" cy="20" r="6" fill="%s"/>`, 22+i*20, c)
	}
	fmt.Fprintf(&b, `<text x="%.0f" y="24" fill="#565f89" font-family="sans-serif" font-size="13" text-anchor="middle">%s</text>`+"\n", w/2, xmlEscape(title))
	b.WriteString(`<g font-family="'Adwaita Mono',monospace" font-size="14" xml:space="preserve">` + "\n")

	for row, line := range lines {
		st, col := cellStyle{fg: -1, bg: -1}, 0
		var run strings.Builder
		runStart, runStyle := 0, st
		y := top + float64(row)*lh
		flush := func() {
			text := run.String()
			run.Reset()
			if text == "" {
				return
			}
			fg, bg := runStyle.fg, runStyle.bg
			fgc, bgc := fgDefault, ""
			if fg >= 0 {
				fgc = palette[fg]
			}
			if bg >= 0 {
				bgc = palette[bg]
			}
			if runStyle.reverse {
				fgc, bgc = bgDefault, fgc
				if bg >= 0 {
					fgc = palette[bg]
				}
			}
			x, width := pad+float64(runStart)*cw, float64(col-runStart)*cw
			if bgc != "" {
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.0f" fill="%s"/>`, x, y, width, lh, bgc)
			}
			if strings.TrimSpace(text) == "" {
				return
			}
			attrs := fmt.Sprintf(`fill="%s"`, fgc)
			if runStyle.bold {
				attrs += ` font-weight="bold"`
			}
			if runStyle.faint {
				attrs += ` opacity="0.55"`
			}
			if runStyle.underline {
				attrs += ` text-decoration="underline"`
			}
			// textLength pins the run to its cells, so a font of another width cannot misalign the panes.
			fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" textLength="%.1f" lengthAdjust="spacing" %s>%s</text>`+"\n",
				x, y+lh*0.75, width, attrs, xmlEscape(text))
		}
		for i := 0; i < len(line); {
			if line[i] == '\x1b' && i+1 < len(line) {
				switch line[i+1] {
				case '[': // CSI: only SGR (ending in m) matters
					j := i + 2
					for j < len(line) && (line[j] < 0x40 || line[j] > 0x7e) {
						j++
					}
					if j < len(line) && line[j] == 'm' {
						flush()
						st = st.apply(line[i+2 : j])
						runStart, runStyle = col, st
					}
					i = j + 1
					continue
				case ']': // OSC, such as a hyperlink: ends at BEL or ESC \
					j := i + 2
					for j < len(line) && line[j] != '\x07' && !(line[j] == '\x1b' && j+1 < len(line) && line[j+1] == '\\') {
						j++
					}
					if j < len(line) && line[j] == '\x1b' {
						j++
					}
					i = j + 1
					continue
				}
			}
			r, size := utf8.DecodeRuneInString(line[i:])
			run.WriteRune(r)
			col += ansi.StringWidth(string(r))
			i += size
		}
		flush()
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

// cellStyle is the SGR state of a terminal cell.
type cellStyle struct {
	fg, bg                          int // palette index, -1 for the default
	bold, faint, underline, reverse bool
}

// apply reads SGR parameters such as "1;36" or "38;5;8".
func (st cellStyle) apply(params string) cellStyle {
	ps := strings.Split(params, ";")
	for i := 0; i < len(ps); i++ {
		n, _ := strconv.Atoi(ps[i]) // "" is 0, a reset
		switch {
		case n == 0:
			st = cellStyle{fg: -1, bg: -1}
		case n == 1:
			st.bold = true
		case n == 2:
			st.faint = true
		case n == 22:
			st.bold, st.faint = false, false
		case n == 4:
			st.underline = true
		case n == 24:
			st.underline = false
		case n == 7:
			st.reverse = true
		case n == 27:
			st.reverse = false
		case n >= 30 && n <= 37:
			st.fg = n - 30
		case n >= 90 && n <= 97:
			st.fg = n - 90 + 8
		case n == 39:
			st.fg = -1
		case n >= 40 && n <= 47:
			st.bg = n - 40
		case n >= 100 && n <= 107:
			st.bg = n - 100 + 8
		case n == 49:
			st.bg = -1
		} // 256-color and truecolor codes (38;5, 38;2, …) are not read: the test pins lipgloss to the 16-color profile
	}
	return st
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
