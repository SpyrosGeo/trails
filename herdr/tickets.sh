#!/usr/bin/env bash
# Keeps one copy of trails running in the herdr workspace "tickets".
# start: run it there unless it already runs. jump: the same, then focus it.
set -euo pipefail

herdr=${HERDR_BIN_PATH:-herdr}
label=tickets

# One at a time, so a quick second key press cannot start a second copy.
exec 9<"${BASH_SOURCE[0]}"
flock 9 2>/dev/null || true # macOS has no flock

workspace=$("$herdr" workspace list | jq -r --arg l "$label" 'first(.result.workspaces[] | select(.label == $l) | .workspace_id) // empty')

# find_pane prints the tab and pane that runs trails ("running") or waits at a prompt ("idle").
find_pane() {
	"$herdr" pane list --workspace "$workspace" | jq -r '.result.panes[] | "\(.tab_id) \(.pane_id)"' |
		while read -r tab pane; do
			info=$("$herdr" pane process-info --pane "$pane" </dev/null) || continue
			state=$(jq -r '.result.process_info | if any(.foreground_processes[]; .name == "trails") then "running"
				elif .foreground_process_group_id == .shell_pid then "idle" else "other" end' <<<"$info")
			if [ "$state" = "$1" ]; then
				echo "$tab $pane"
				break
			fi
		done
}

found=
if [ -n "$workspace" ]; then
	found=$(find_pane running)
fi
if [ -z "$found" ]; then
	if [ -z "$workspace" ]; then
		created=$("$herdr" workspace create --cwd "$HOME" --label "$label" --no-focus)
		workspace=$(jq -r .result.workspace.workspace_id <<<"$created")
	else
		for _ in 1 2 3 4 5 6; do # a restored shell may still be reading its startup files
			found=$(find_pane idle)
			[ -n "$found" ] && break
			sleep 0.5
		done
		[ -n "$found" ] || created=$("$herdr" tab create --workspace "$workspace" --cwd "$HOME" --no-focus)
	fi
	[ -n "$found" ] || found=$(jq -r '.result | "\(.tab.tab_id) \(.root_pane.pane_id)"' <<<"$created")
	# Quitting closes the pane; a failed start leaves the shell open with the error.
	"$herdr" pane run "${found#* }" "trails && exit" >/dev/null
fi

if [ "${1:-start}" = jump ]; then
	"$herdr" workspace focus "$workspace" >/dev/null
	"$herdr" tab focus "${found% *}" >/dev/null
fi
