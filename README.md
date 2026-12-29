<h1 align="center">trails</h1>

<p align="center">
  <b>Follow every Jira ticket from status to branch to merge, in your terminal and in Claude.</b>
</p>

<p align="center">
  <a href="https://github.com/SpyrosGeo/trails/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/SpyrosGeo/trails?color=7aa2f7"></a>
  <a href="https://github.com/SpyrosGeo/trails/actions/workflows/test.yml"><img alt="Tests" src="https://github.com/SpyrosGeo/trails/actions/workflows/test.yml/badge.svg"></a>
  <img alt="Linux, macOS and Windows" src="https://img.shields.io/badge/runs%20on-Linux%20%7C%20macOS%20%7C%20Windows-9ece6a">
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/badge/license-MIT-bb9af7"></a>
</p>

![trails: tickets grouped by status on the left; the selected ticket's branches, merge columns, description and comments on the right](docs/screenshot.png)

Keyboard-driven terminal UI listing your open (not Done) Jira tickets, grouped by status, with the Bitbucket branches, description and comments of the selected one beside them.

- **Every ticket's trail at a glance.** Each branch shows whether it is merged (`✓` with the date), has a pull request open (`◐`), or neither (`·`) for each target branch, such as `master`, `uat` and `qa`.
- **Catches tickets that got ahead of their code.** A ticket in *Ready for QA* whose branch is not merged into `qa` gets a `⚠`.
- **Acts without leaving the keyboard.** Copy a branch name, open the ticket or a new pull request, move the ticket to another status, or assign it.
- **Gives Claude what the Atlassian MCP cannot.** `trails mcp` lets Claude look at the screenshots attached to a ticket and see its branches and merges.

The screenshot uses made-up tickets. `TRAILS_SCREENSHOT=docs go test -run TestScreenshot` draws it again from the real app; it needs `rsvg-convert` and the Adwaita Mono font.

## Install

On Linux, macOS or WSL:

```sh
curl -fsSL https://raw.githubusercontent.com/SpyrosGeo/trails/master/install.sh | sh
```

On Windows, in PowerShell; it needs no admin:

```powershell
irm https://raw.githubusercontent.com/SpyrosGeo/trails/master/install.ps1 | iex
```

The installer shows the version, platform and destination (`~/.local/bin/trails`, or `%LOCALAPPDATA%\Programs\trails\trails.exe` on Windows) and asks before it changes anything. It checks the download against the release's SHA-256 checksums, then runs `trails setup`. On Windows it also offers to add its folder to your user PATH. Run it again to upgrade; on Windows that works even while Claude Code is running `trails mcp`. If an older Windows PowerShell fails to download the installer with a TLS error, run `[Net.ServicePointManager]::SecurityProtocol = 'Tls12'` first.

`trails setup` asks for your Jira URL, email and [API token](https://id.atlassian.com/manage-profile/security/api-tokens), checks them with Jira, and saves them to `~/.config/trails/config.json` (`%USERPROFILE%\.config\trails\config.json` on Windows). That file is readable only by you, and it holds the token in plain text. On Windows, that rests on your profile folder's default permissions. Setup then offers to register the [MCP server](#mcp-server) with Claude Code. Run `trails setup` again to change any of them; Enter keeps the current value.

### Without the installer

Download the archive for your platform from the latest release, check it against `checksums.txt`, and put the binary in `~/.local/bin`. Set `os` to `linux` or `darwin`. Set `arch` to `amd64` or `arm64`: `uname -m` shows `x86_64` for amd64 and `aarch64` or `arm64` for arm64.

```sh
os=linux arch=amd64
url=https://github.com/SpyrosGeo/trails/releases/latest/download
curl -fsSLO "$url/trails_${os}_${arch}.tar.gz"
curl -fsSLO "$url/checksums.txt"
sha256sum -c --ignore-missing checksums.txt  # macOS: shasum -a 256 -c --ignore-missing checksums.txt
tar -xzf "trails_${os}_${arch}.tar.gz" trails
mkdir -p ~/.local/bin && install -m 755 trails ~/.local/bin/trails
~/.local/bin/trails setup
```

If `~/.local/bin` is not on your `PATH`, add it in your shell's startup file so you can run `trails` by name. On macOS, a binary from an archive downloaded in a browser is blocked until you run `xattr -d com.apple.quarantine ~/.local/bin/trails`; one downloaded with curl is not. To upgrade, run the same commands again without `trails setup`.

On Windows, in PowerShell, set `$arch` to `amd64` or `arm64`: `$env:PROCESSOR_ARCHITECTURE` shows `AMD64` or `ARM64`. The two hashes printed must be the same.

```powershell
$arch = 'amd64'
$url = 'https://github.com/SpyrosGeo/trails/releases/latest/download'
$dir = "$env:LOCALAPPDATA\Programs\trails"
Invoke-WebRequest -UseBasicParsing "$url/trails_windows_$arch.zip" -OutFile "trails_windows_$arch.zip"
Invoke-WebRequest -UseBasicParsing "$url/checksums.txt" -OutFile checksums.txt
(Get-FileHash "trails_windows_$arch.zip").Hash.ToLower()
Select-String "trails_windows_$arch.zip" checksums.txt
Expand-Archive "trails_windows_$arch.zip" -DestinationPath $dir -Force
& "$dir\trails.exe" setup
```

To run `trails` by name, add that folder to your PATH: search the Start menu for "Edit environment variables for your account", which needs no admin, and add `%LOCALAPPDATA%\Programs\trails` to `Path`. To upgrade, run the same commands again without `trails setup`, after closing Claude Code: Windows does not replace a `trails.exe` that is running.

With Go installed, `go install github.com/SpyrosGeo/trails@latest` works too; `trails version` then says `dev`.

## Config

`~/.config/trails/config.json` holds the login from `trails setup` and these optional settings. `JIRA_BASE_URL`, `JIRA_EMAIL` and `JIRA_API_TOKEN` win over the saved values when set. A config at the old `~/.config/branch-tui/config.json` is still read, and `trails setup` moves it.

```json
{
  "baseUrl": "https://your-site.atlassian.net",
  "jql": "assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC",
  "keymap": { "copy-branch": "y", "copy-ticket": "Y", "open-ticket": "o", "open-bitbucket": "b", "transition": "t", "assign": "a", "open-pr": "p", "new-branch": "n" },
  "prTargets": ["master", "uat", "qa"],
  "statusOrder": ["Issue Found", "In Progress"],
  "statusTargets": { "Ready for QA": "qa", "Ready for UAT": "uat" },
  "refreshMinutes": 5
}
```

`keymap` rebinds actions only; navigation keys are fixed. The old ID `copy-url` still works for `copy-ticket`, but not both at once. A binding for `show-detail`, an action that no longer exists, is ignored with a note. The app refuses to start on an unknown action ID, an action bound to a navigation key, or two actions on the same key. `prTargets` replaces the default target branches (`master`, `uat`, `qa`).

Status groups are ordered by Jira's status category (in progress, to do, others, done), alphabetically within one, and colored by it; `Blocked` comes after them. Tickets without a branch leave their status group for `No branch`, which is always last and starts folded; each shows its status there. `statusOrder` lists statuses to show first, in that order.

`statusTargets` maps a status to the target its tickets should be merged into; each value must be a `prTargets` entry. A ticket in such a status gets a `⚠`, explained in the branch pane as `not all in <target>`, while any of its branches is not merged there (an open PR does not count), and `t` puts the transitions into a status whose target every branch is already merged into first.

`refreshMinutes` is how often the list refreshes on its own, in minutes; `5` when not set, and `0` turns it off. The interval restarts after every refresh. A due refresh waits while a picker is open, the filter is being typed or an action such as a transition runs.

## Inside herdr

The plugin in `herdr/` keeps one `trails` running in a [herdr](https://herdr.dev) workspace called `tickets`, and starts it again after a herdr restart. It needs herdr 0.8.2, `jq`, a clone of this repo, `trails` on your shell's `PATH`, and `trails setup` done.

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
command = "trails.tickets.jump"
description = "tickets"
```

`q` quits the app and closes its workspace; `prefix+t` brings it back. If the app cannot start, its workspace stays open and shows the error. The plugin finds its workspace by the name `tickets`, so do not rename it.

## MCP server

`trails mcp` serves read-only Jira tools to Claude over stdio, using the same login and config as the app. It fills gaps in the Atlassian MCP: Claude can look at images attached to a ticket, and see its branches. Search, edits and transitions stay with the Atlassian MCP.

`trails setup` registers it for you. By hand:

```sh
claude mcp add -s user trails -- "$(command -v trails)" mcp
```

| Tool | Returns |
| --- | --- |
| `ticket_detail(key)` | description and comments as markdown, oldest comment first; each attachment in the text shows as `[image: a.png, attachment 10023]`, and all of them are listed at the end |
| `get_attachment(key, id)` | an image, scaled to at most 2000px, for Claude to look at; any other file only by name, type and size |
| `ticket_branches(key)` | the ticket's status, a mismatch line if `statusTargets` flags one, and each branch with its `prTargets` marks (`✓ ◐ ·`) and pull requests |

Ask Claude "is SHOP-133 on qa yet?" and `ticket_branches` answers:

```text
SHOP-133  Ready for QA: Coupon field accepts expired codes
mismatch: status "Ready for QA" expects qa
bugfix/SHOP-133-coupon-expiry  repo shop/web  master ·  uat ✓  qa ·
  MERGED into uat 2026-12-12: https://bitbucket.org/shop/web/pull-requests/88
```

## Releases

Commits on `master` follow [Conventional Commits](https://www.conventionalcommits.org): `feat:` for a feature, `fix:` for a fix. release-please keeps a release PR open with the next version and changelog. Merging it tags the release. GoReleaser then tests the tagged commit and attaches Linux, macOS and Windows builds (amd64 and arm64) with `checksums.txt`, which is what the installers download. Until then the release is a draft, so the installers never find one without files. The release PR's own checks wait for approval in the Actions tab, because a PR opened by Actions does not start workflows by itself; the tagged commit is tested before anything is built.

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

These work in both panes: `ctrl+d`/`ctrl+u` (or `pgdn`/`pgup`) scroll the branch pane, `/` filters, `r` refreshes, `?` shows help, `q` quits. The right end of the filter line shows how old the list is, such as `updated 3m ago`. A failed refresh keeps the old list.

Actions, also from both panes:

- `y` copy the branch name
- `b` view the branch's PR (open, else the latest merge) or branch page in Bitbucket
- `p` open a PR from the branch into a target branch. Each target shows its merge mark; type a name that is not listed and pick `use "<name>"`. An existing open PR into that target opens instead. The last target you used in a repo that is not in `prTargets` comes first, marked `(last used)`; trails keeps it in `state.json` beside the config.
- `Y` copy the ticket key, URL, or key and summary
- `o` open the ticket in the browser
- `t` transition the ticket; transitions that need extra fields open the ticket in the browser instead
- `a` assign to me, unassign or pick an assignable user
- `n` open Bitbucket's create-branch page for the ticket. Bitbucket suggests the name and type; pick the repo there, then `r` to see the branch.

`y`, `b` and `p` on a ticket with several branches move to the branch pane; pick one and press the key again.

The filter matches ticket keys, summaries, repos and branch names. `@qa` keeps branches merged into qa and `!master` those not merged into master, as the merge columns show them, combined with each other and with text. The branch pane shows only the matching branches and says how many are hidden.

The description loads once the cursor rests on a ticket, and again after a refresh; the old text stays until the new one arrives. Images and links are clickable names, which needs a terminal with hyperlink (OSC 8) support, such as WezTerm, Windows Terminal, iTerm2 or kitty; elsewhere press `o`.

In every picker, typing filters the options, `↑/↓` or `ctrl+j/k` move, `enter` chooses, and `esc` clears the search, then cancels. The footer lists only the actions that work on the selected row.

Each `prTargets` entry is a merge column: `✓ 2 Dec` merged (latest merge), `◐` pull request open, `·` nothing. The ticket pane heads them with their first letter and combines a ticket's branches: `✓` when every branch is merged, `◐` when some are or a PR is open. Pull requests into other targets show below the selected branch. When branch names do not fit, the dates go first. A finished branch (merged into every target, no PR open) is dimmed and listed last in its repo.

## Adding a feature

Write an `Action` (`actions.go`) and append it to the list in `main.go`. Set `On` to `OnBranch` when it acts on one branch (`Run` then always gets `ctx.Branch`), and `Safe` when it does not write to Jira, so it may run while another action is busy. The footer, help overlay and keymap pick it up automatically. An action that needs a choice sets `Choose`: one option runs directly, more open a picker, and `Run` gets the index as `ctx.Choice`. For a choice that depends on work done in `Run` (or a second choice), `Run` calls `ctx.Pick`; `other` adds an `Other…` entry whose typed text arrives as `ctx.Text`. `ctx.SetStatus` and `ctx.SetAssignee` update the ticket in the list without a reload; the list otherwise stays as it is until the next refresh. A ticket an action moved to a done status or assigned away from you stays in the list, dimmed, until the next refresh. Actions run in the background; an action that is not `Safe` is refused while another one runs. The cursor stays on its ticket or branch when the list changes.

Branches come from Jira's undocumented dev-status endpoint (`BranchSource` in `jira.go`); swap that function if it breaks. Merge info comes from the same endpoint's pull requests (`PRSource`), so a branch merged without a pull request shows as not merged. Each target shows only its latest merge, dated from the pull request's last update. Jira can keep showing a merged pull request as open; trails hides it once a newer pull request from the same branch is merged into the same target, but until then it still shows as open.

## License

[MIT](LICENSE)
