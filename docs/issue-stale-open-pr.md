# Issue: a merged pull request can keep showing as open

Status: open, not fixed. Found 28 December 2026.

## Symptom

For a branch that is merged into the same target many times, such as a long-lived feature branch into `qa`:

- `p` → `qa` opens an old pull request that Bitbucket shows as **merged**, instead of the create-PR page. A new PR into that target cannot be started from trails.
- The merge column shows `◐` (PR open) instead of `✓`.
- The MCP tool `ticket_branches` lists the old PR as `OPEN`.

## Example

Names and numbers are placeholders; the dates are from the real case.

| PR | Source → target | dev-status (what trails sees) | Bitbucket |
|---|---|---|---|
| #100 | `feature/SHOP-1-main` → `qa` | `OPEN`, last update 8 Dec 2026 | `MERGED`, 8 Dec 2026 |
| #200 | `feature/SHOP-1-main` → `qa` | `MERGED`, 28 Dec 2026 | merged, 28 Dec 2026 |

Bitbucket returned no open PRs for this source and target.

## Cause

trails reads PR statuses from Jira's undocumented dev-status endpoint (`PullRequests` in `jira.go`), not from Bitbucket. Jira's copy can be out of date, and here it never changed from `OPEN` to `MERGED`.

Why Jira missed the change is not proven. Bitbucket's last update to #100 came 28 seconds after it was created, so it was probably merged at once and Jira may have lost or misordered the update.

trails then prefers the stale record in every place that looks for an open PR:

| Code | Effect |
|---|---|
| `attachPRs` (`jira.go`) | Keeps every `OPEN` PR and sorts it before the merges |
| `prURL` (`actions.go`) | Returns the first `OPEN` PR into the target, so `p` never reaches the create page |
| `bitbucketURL` (`actions.go`) | Prefers any `OPEN` PR, so `b` opens the stale one |
| `branchMark` (`app.go`) | An open PR wins over a merge, so the column shows `◐` |

`merged` builds on `branchMark`, so the `⚠` mismatch mark, finished branches, the `t` order and the `@`/`!` filters are affected too.

Refreshing with `r` is not expected to help while Jira's own record stays wrong.

## Workaround

Open the create-PR page directly:

```
https://bitbucket.org/<workspace>/<repo>/pull-requests/new?source=<branch>&dest=<target>
```

## Proposed fix

In `attachPRs`, drop an `OPEN` PR when the same branch has a `MERGED` PR into the same target with a later `Updated`. Every caller reads `b.PRs`, so this one change covers the whole table above.

This relies on Bitbucket allowing only one open PR per source and target. If that holds, a newer merge means that the older PR is no longer open. Confirm this before implementing.

Rules to keep:

- Compare only within the same target. A merge into `qa` says nothing about an open PR into `master`.
- Keep an `OPEN` PR that has no date (`Updated` is zero), since its age is unknown. Existing tests use undated open PRs.
- Keep an `OPEN` PR that is newer than the latest merge. That is the normal "more work on its way" case.
- Apply the rule after all PRs are read, because dev-status order is not guaranteed.

## Limits of the fix

- A stale `OPEN` PR with no later merge into that target is still shown as open. Only asking Bitbucket itself would catch it, which needs Bitbucket access that trails does not use today.
- `Updated` is the last update, not the merge date. If an old merged PR's date moves forward later, for example after a comment, it could hide a PR that is really open. `p` would then open the create page instead of that PR.

## Tests to add

In `jira_test.go`, next to `TestAttachPRsDedupsMergesAndOrders`:

1. `OPEN` older than a merge into the same target: dropped, in either arrival order.
2. `OPEN` newer than the latest merge into the same target: kept, and still first.
3. `OPEN` without a date plus a merge into the same target: kept.
4. `OPEN` into one target, newer merge into another target: kept.

In `app_test.go`, or in the same test through `prURL` and `branchMark`: for case 1, `p` gives the `/pull-requests/new` URL and the column shows `✓`.
