#!/bin/sh
# factory-statusline: tells a Factory server how much of your Claude
# subscription's 5-hour and weekly windows you have used, from Claude
# Code's status line, and shows your own status line as before.
#
# In ~/.claude/settings.json:
#
#   "statusLine": {
#     "type": "command",
#     "command": "~/.claude/factory-statusline.sh ~/.claude/statusline.sh"
#   }
#
# Whatever follows the script is your own status line command. It gets the
# same input, and what it prints is shown unchanged. Without one, the
# status line stays empty.
#
# The server and the report token go in ~/.config/factory/report (or the
# file $FACTORY_REPORT_CONFIG names), readable only by you:
#
#   url=https://factory.example.com
#   token=fxr_...
#   device=my-laptop        (optional; the host name by default)
#
# What it does: it reads rate_limits.five_hour and rate_limits.seven_day
# from the JSON Claude Code gives the status line, and when one of them
# changed since the last report, and the last report is at least a minute
# old, posts them to the Factory server, in the background. It never
# retries and never waits for the server. It sends nothing to Anthropic:
# the figures are the ones Claude Code already has. It needs jq and curl;
# without them, or without the settings file, it only runs your status
# line.

input=$(cat)

report() {
	command -v jq >/dev/null 2>&1 && command -v curl >/dev/null 2>&1 || return 0
	conf=${FACTORY_REPORT_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/factory/report}
	[ -r "$conf" ] || return 0
	url=$(sed -n 's/^url=//p' "$conf" | head -n 1)
	token=$(sed -n 's/^token=//p' "$conf" | head -n 1)
	device=$(sed -n 's/^device=//p' "$conf" | head -n 1)
	[ -n "$url" ] && [ -n "$token" ] || return 0
	[ -n "$device" ] || device=$(hostname 2>/dev/null || uname -n)

	# The two windows, as Claude Code shows them. There are none with an
	# API key, or before the session's first answer.
	windows=$(printf '%s' "$input" | jq -c '
		(.rate_limits // {}) as $r
		| [["five_hour", $r.five_hour], ["seven_day", $r.seven_day]]
		| map(select(.[1].used_percentage != null)
			| {(.[0]): {used_percentage: .[1].used_percentage, resets_at: .[1].resets_at}})
		| add // empty' 2>/dev/null) || return 0
	[ -n "$windows" ] || return 0

	# Only what changed, and at most once a minute. The state is written
	# before sending, so a report that fails is not sent again.
	state_dir=${XDG_STATE_HOME:-$HOME/.local/state}/factory
	state=$state_dir/statusline-report
	now=$(date +%s)
	if [ -r "$state" ]; then
		last_at=$(sed -n 1p "$state")
		last=$(sed -n 2p "$state")
		[ "$windows" = "$last" ] && return 0
		case $last_at in
		'' | *[!0-9]*) ;;
		*) [ $((now - last_at)) -lt 60 ] && return 0 ;;
		esac
	fi
	mkdir -p "$state_dir" || return 0
	printf '%s\n%s\n' "$now" "$windows" >"$state"

	body=$(printf '%s' "$windows" | jq -c --arg device "$device" --argjson at "$now" '. + {observed_at: $at, device: $device}') || return 0
	# The token goes to curl on its standard input, so it does not show in
	# the list of processes.
	printf 'header = "Authorization: Bearer %s"\n' "$token" |
		curl --silent --max-time 5 --config - \
			-H 'Content-Type: application/json' --data-binary "$body" \
			"${url%/}/api/usage/report"
}

# In the background, with nothing of the status line's open, so Claude
# Code does not wait for it.
report </dev/null >/dev/null 2>&1 &

status=0
if [ "$#" -gt 0 ]; then
	printf '%s' "$input" | "$@"
	status=$?
fi
exit "$status"
