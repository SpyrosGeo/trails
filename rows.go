package main

import (
	"slices"
	"sort"
	"strings"
)

// noBranchGroup holds the tickets without a branch, whatever their status; it comes last and starts folded.
const noBranchGroup = "No branch"

// Row is a line of the ticket pane: a group title when Ticket is nil, else a ticket.
// Group is set on every row so actions like folding can find the row's group.
type Row struct {
	Group    string
	Category string // group title only: the status category of the group's first ticket
	Count    int    // group title only: tickets shown in the group
	Folded   bool   // group title only: tickets hidden
	Ticket   *Ticket
	Branches []*Branch // the ticket's branches that match the filter, together by repo, finished ones last in each
	Branch   *Branch   // the branch an action runs on; buildRows leaves it nil
}

// statusRank puts the configured statusOrder first, then in-progress, to-do, unknown and done categories,
// then Blocked: work nobody can move on goes to the bottom.
func statusRank(status, category string, order []string) int {
	if i := slices.Index(order, status); i >= 0 {
		return i - len(order)
	}
	if status == "Blocked" {
		return 4
	}
	switch category {
	case "indeterminate":
		return 0
	case "new":
		return 1
	case "done":
		return 3
	}
	return 2
}

// finished: merged into every PR target, with no PR open into one.
func finished(b *Branch, targets []string) bool {
	for _, t := range targets {
		if !merged(b, t) {
			return false
		}
	}
	return len(targets) > 0
}

// mismatch is the target t's status expects (statusTargets) when some branch is not merged into it yet.
// Without pull requests, from a failed lookup, nothing shows as merged, so it reports none.
func mismatch(t *Ticket, cfg Config) (string, bool) {
	target, ok := cfg.StatusTargets[t.Status]
	if !ok || t.PRError != "" {
		return "", false
	}
	for i := range t.Branches {
		if !merged(&t.Branches[i], target) {
			return target, true
		}
	}
	return "", false
}

// filterTerms splits merge terms off the filter: @x keeps branches merged into x, !x those not merged into x,
// as merged() decides.
// The rest is plain text, matched as one phrase.
func filterTerms(filter string) (string, []func(*Branch) bool) {
	var text []string
	var terms []func(*Branch) bool
	for _, w := range strings.Fields(filter) {
		if len(w) < 2 || (w[0] != '@' && w[0] != '!') {
			text = append(text, w)
			continue
		}
		want, target := w[0] == '@', w[1:]
		terms = append(terms, func(b *Branch) bool {
			return merged(b, target) == want
		})
	}
	if len(terms) == 0 {
		return filter, nil
	}
	return strings.Join(text, " "), terms
}

// buildRows groups tickets by status. A group with a filter match is unfolded while the filter is set.
func buildRows(tickets []Ticket, filter string, folded map[string]bool, cfg Config) []Row {
	text, terms := filterTerms(filter)
	f := strings.ToLower(text)
	hit := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(strings.ToLower(x), f) {
				return true
			}
		}
		return false
	}

	groups := map[string][]Row{}
	category := map[string]string{}
	var order []string
	for i := range tickets {
		t := &tickets[i]
		ticketHit := hit(t.Key, t.Summary)
		var branches []*Branch
		for j := range t.Branches {
			b := &t.Branches[j]
			if !slices.ContainsFunc(terms, func(term func(*Branch) bool) bool { return !term(b) }) && (ticketHit || hit(b.Repo, b.Name)) {
				branches = append(branches, b)
			}
		}
		sort.SliceStable(branches, func(a, b int) bool {
			return !finished(branches[a], cfg.PRTargets) && finished(branches[b], cfg.PRTargets)
		})
		repos := map[string]int{} // repo -> order of appearance
		for _, b := range branches {
			if _, ok := repos[b.Repo]; !ok {
				repos[b.Repo] = len(repos)
			}
		}
		sort.SliceStable(branches, func(a, b int) bool { return repos[branches[a].Repo] < repos[branches[b].Repo] })
		if (!ticketHit || len(terms) > 0) && len(branches) == 0 {
			continue
		}
		group := t.Status
		if len(t.Branches) == 0 && t.BranchError == "" {
			group = noBranchGroup
		}
		if _, ok := groups[group]; !ok {
			order = append(order, group)
			if group != noBranchGroup {
				category[group] = t.StatusCategory
			}
		}
		groups[group] = append(groups[group], Row{Group: group, Ticket: t, Branches: branches})
	}
	sort.SliceStable(order, func(a, b int) bool {
		if (order[a] == noBranchGroup) != (order[b] == noBranchGroup) {
			return order[b] == noBranchGroup
		}
		ra, rb := statusRank(order[a], category[order[a]], cfg.StatusOrder), statusRank(order[b], category[order[b]], cfg.StatusOrder)
		if ra != rb {
			return ra < rb
		}
		return order[a] < order[b]
	})

	var rows []Row
	for _, g := range order {
		isFolded := folded[g] && filter == ""
		rows = append(rows, Row{Group: g, Category: category[g], Count: len(groups[g]), Folded: isFolded})
		if !isFolded {
			rows = append(rows, groups[g]...)
		}
	}
	return rows
}
