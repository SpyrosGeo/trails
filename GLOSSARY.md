# Trails

A terminal view of the user's Jira tickets with their Bitbucket branches and pull requests, plus quick actions on them.

## Language

### Tickets

**Ticket**:
A Jira issue shown in the list.
_Avoid_: Issue, task, story

**Ticket key**:
The Jira identifier of a ticket, such as `PROJ-123`.
_Avoid_: Key (alone), ID

**Status**:
The workflow state a ticket is currently in, such as "In Progress".
_Avoid_: State, column

**Transition**:
A move that takes a ticket from its current status to another one; only the transitions Jira offers for that ticket are possible.
_Avoid_: Status change, status update

**Attachment**:
A file uploaded to a ticket, such as a screenshot; images in a description or comment are attachments shown inline.
_Avoid_: File (alone), media, image (when any file is meant)

**Assignee**:
The single user responsible for a ticket; a ticket may have none.
_Avoid_: Owner, user

### Interaction

**Ticket pane**:
The left side of the screen, listing tickets grouped by status.
_Avoid_: List (alone), sidebar

**Branch pane**:
The right side of the screen, showing the selected ticket and its branches.
_Avoid_: Popup, detail view

**No branch group**:
The group at the bottom of the ticket pane that holds every ticket without a branch, whatever its status.
_Avoid_: Backlog, empty tickets

**Action**:
A named operation the user runs on the selected ticket or branch, such as copying a branch name or transitioning a ticket.
_Avoid_: Command, shortcut

**Binding**:
The keyboard key that runs an action; users can override it in config.
_Avoid_: Key (alone), hotkey, shortcut

**Reserved key**:
A navigation key that no action may be bound to.
_Avoid_: System key

**Refresh**:
Loading the ticket list again from Jira, started by the user or, as an auto-refresh, on its own.
_Avoid_: Sync, re-sync, reload

### Branches and pull requests

**Source branch**:
The ticket's own branch, which a pull request merges from.
_Avoid_: Feature branch, head

**Target branch**:
The branch a pull request merges into, such as `master`, `uat` or `qa`.
_Avoid_: Destination, base, dest

**Last used target**:
The target branch the user last opened a pull request page for in a repo, when it is not a configured one; the target picker offers it first.
_Avoid_: Recent branch, latest branch

**Merge column**:
One configured target branch shown as a column, marking each branch and ticket as merged (`✓`), with a pull request open (`◐`), or neither (`·`).
_Avoid_: Merge status, deploy column

**Finished branch**:
A source branch merged into every configured target branch, with no pull request open into one.
_Avoid_: Done branch, merged branch

**Mismatch**:
A ticket whose status expects a target branch (per `statusTargets`) that not all of its branches are merged into.
_Avoid_: Conflict, inconsistency
