# branch-tui

Keyboard-driven terminal UI listing your open (not Done) Jira tickets, grouped by status, with the Bitbucket branches, description and comments of the selected one beside them.

## Setup

```sh
go mod tidy && go install .   # installs the `branch-tui` command
```

Secrets come from the environment ([create an API token](https://id.atlassian.com/manage-profile/security/api-tokens)):

```sh
export JIRA_EMAIL=you@example.com
export JIRA_API_TOKEN=...
```

Non-secret settings live in `~/.config/branch-tui/config.json` (all optional except `baseUrl`, which can also be `JIRA_BASE_URL`):

```json
{
  "baseUrl": "https://your-site.atlassian.net",
  "jql": "assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC",
  "keymap": { "copy-branch": "y", "copy-ticket": "Y", "open-ticket": "o", "open-bitbucket": "b", "transition": "t", "assign": "a", "open-pr": "p", "new-branch": "n" },
  "prTargets": ["master", "uat", "qa"],
  "statusOrder": ["Issue Found", "In Progress"],
  "statusTargets": { "Ready for QA": "qa", "Ready for UAT": "uat" }
}
```

`keymap` rebinds actions only; navigation keys are fixed. The old ID `copy-url` still works for `copy-ticket`, but not both at once. A binding for `show-detail`, an action that no longer exists, is ignored with a note. The app refuses to start on an unknown action ID, an action bound to a navigation key, or two actions on the same key. `prTargets` replaces the default target branches (`master`, `uat`, `qa`).

Status groups are ordered by Jira's status category (in progress, to do, others, done), alphabetically within one, and colored by it; `Blocked` comes after them. Tickets without a branch leave their status group for `No branch`, which is always last and starts folded; each shows its status there. `statusOrder` lists statuses to show first, in that order.

`statusTargets` maps a status to the target its tickets should be merged into; each value must be a `prTargets` entry. A ticket in such a status gets a `⚠`, explained in the branch pane as `not all in <target>`, while any of its branches is not merged there (an open PR does not count), and `t` puts the transitions into a status whose target every branch is already merged into first.

## Inside herdr

The plugin in `herdr/` keeps one `branch-tui` running in a [herdr](https://herdr.dev) workspace called `tickets`, and starts it again after a herdr restart. It needs herdr 0.8.2, `jq`, `branch-tui` on your shell's `PATH`, and the Jira variables set by your shell's startup file.

```sh
herdr plugin link "$PWD/herdr"
```

Add the keys to `~/.config/herdr/config.toml`, then run `herdr server reload-config`:

```toml
[keys]
last_pane = "prefix+backtick"          # back to where you were

[[keys.command]]
key = "prefix+t"                       # go to the tickets, starting them if needed
type = "plugin_action"
command = "branch-tui.tickets.jump"
description = "tickets"
```

`q` quits the app and closes its workspace; `prefix+t` brings it back. If the app cannot start, its workspace stays open and shows the error. The plugin finds its workspace by the name `tickets`, so do not rename it.

## Tests

```sh
go test ./...
```

## Keys

The ticket pane on the left lists the tickets; the branch pane on the right shows the selected ticket's branches by repo, its description and its comments, newest first. A terminal narrower than 120 columns shows one pane at a time.

| Key | Ticket pane | Branch pane |
| --- | --- | --- |
| `j/k`, arrows, `g/G` | move | pick a branch |
| `l`, `→`, `enter` | go to the branch pane; on a title, unfold or step in | |
| `h`, `←` | go to the group title, then fold it | back to the tickets |
| `esc` | clear the filter | back to the tickets |
| `space` | fold or unfold a group | |

These work in both panes: `ctrl+d`/`ctrl+u` (or `pgdn`/`pgup`) scroll the branch pane, `/` filters, `r` refreshes, `?` shows help, `q` quits.

Actions, also from both panes:

- `y` copy the branch name
- `b` view the branch's PR (open, else the latest merge) or branch page in Bitbucket
- `p` open a PR from the branch into a target branch. Each target shows its merge mark; type a name that is not listed and pick `use "<name>"`. An existing open PR into that target opens instead.
- `Y` copy the ticket key, URL, or key and summary
- `o` open the ticket in the browser
- `t` transition the ticket; transitions that need extra fields open the ticket in the browser instead
- `a` assign to me, unassign or pick an assignable user
- `n` open Bitbucket's create-branch page for the ticket. Bitbucket suggests the name and type; pick the repo there, then `r` to see the branch.

`y`, `b` and `p` on a ticket with several branches move to the branch pane; pick one and press the key again.

The filter matches ticket keys, summaries, repos and branch names. `@qa` keeps branches merged into qa and `!master` those not merged into master, as the merge columns show them, combined with each other and with text. The branch pane shows only the matching branches and says how many are hidden.

The description loads once the cursor rests on a ticket, and is kept until the next refresh. Images and links are clickable names, which needs a terminal with hyperlink (OSC 8) support, such as WezTerm, Windows Terminal, iTerm2 or kitty; elsewhere press `o`.

In every picker, typing filters the options, `↑/↓` or `ctrl+j/k` move, `enter` chooses, and `esc` clears the search, then cancels. The footer lists only the actions that work on the selected row.

Each `prTargets` entry is a merge column: `✓ 2 Dec` merged (latest merge), `◐` pull request open, `·` nothing. The ticket pane heads them with their first letter and combines a ticket's branches: `✓` when every branch is merged, `◐` when some are or a PR is open. Pull requests into other targets show below the selected branch. When branch names do not fit, the dates go first. A finished branch (merged into every target, no PR open) is dimmed and listed last in its repo.

## Adding a feature

Write an `Action` (`actions.go`) and append it to the list in `main.go`. Set `On` to `OnBranch` when it acts on one branch (`Run` then always gets `ctx.Branch`), and `Safe` when it does not write to Jira, so it may run while another action is busy. The footer, help overlay and keymap pick it up automatically. An action that needs a choice sets `Choose`: one option runs directly, more open a picker, and `Run` gets the index as `ctx.Choice`. For a choice that depends on work done in `Run` (or a second choice), `Run` calls `ctx.Pick`; `other` adds an `Other…` entry whose typed text arrives as `ctx.Text`. `ctx.SetStatus` and `ctx.SetAssignee` update the ticket in the list without a reload; the list otherwise stays as it is until `r`. A ticket an action moved to a done status or assigned away from you stays in the list, dimmed, until the next refresh. Actions run in the background; an action that is not `Safe` is refused while another one runs. The cursor stays on its ticket or branch when the list changes.

Branches come from Jira's undocumented dev-status endpoint (`BranchSource` in `jira.go`); swap that function if it breaks. Merge info comes from the same endpoint's pull requests (`PRSource`), so a branch merged without a pull request shows as not merged. Each target shows only its latest merge, dated from the pull request's last update.
