#!/bin/sh
# Claude Code PreToolUse hook keeping the foreground free for the owner.
# Claude Code moves every command still running after BASH_DEFAULT_TIMEOUT_MS
# (.claude/settings.json) to the background, whatever it is. This hook only stops
# a call from raising that limit or waiting for a subagent. Never add a list of
# slow commands here.
# Reads JSON on stdin; quotes inside commands are escaped, so unescaped keys are top-level fields.
set -eu
limit=5000
call=$(cat)
has() { printf '%s' "$call" | grep -Eq "$1"; }

refuse() {
    echo "$1 See AGENTS.md, Background work." >&2
    exit 2
}

if has '"run_in_background"[[:space:]]*:[[:space:]]*true'; then
    exit 0
fi
if has '"tool_name"[[:space:]]*:[[:space:]]*"(Agent|Task)"'; then
    refuse "Start subagents with run_in_background set to true."
fi
timeout=$(printf '%s' "$call" | grep -Eo '"timeout"[[:space:]]*:[[:space:]]*[0-9]+' | grep -Eo '[0-9]+$' | head -n 1 || true)
if [ -n "$timeout" ] && [ "$timeout" -gt "$limit" ]; then
    refuse "The foreground limit is $limit ms. Set run_in_background to true to allow more time."
fi
