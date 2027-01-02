#!/usr/bin/env bash
# Feed the hook the same JSON Claude Code sends and check each decision.
set -euo pipefail
hook=$(cd "$(dirname "$0")" && pwd -P)/require-background.sh
settings=$(dirname "$hook")/../../.claude/settings.json
failed=0
expect() {
    local want=$1 call=$2 got=0
    printf '%s' "$call" | "$hook" >/dev/null 2>&1 || got=$?
    if [[ $got != "$want" ]]; then
        printf 'expected %s, got %s for %s\n' "$want" "$got" "$call" >&2
        failed=1
    fi
}
bash_call() { expect "$1" "{\"tool_name\":\"Bash\",\"tool_input\":{\"command\":\"$2\"${3-}}}"; }
agent() { expect "$1" "{\"tool_name\":\"Agent\",\"tool_input\":{\"prompt\":\"Look around\"${2-}}}"; }

# The decision depends on the limit alone, never on what the command is.
for command in 'git status' 'make check' './never-seen-before.sh' 'for i in 1 2; do new-tool $i; done'; do
    bash_call 0 "$command"
    bash_call 0 "$command" ',"timeout":5000'
    bash_call 2 "$command" ',"timeout":5001'
    bash_call 2 "$command" ',"timeout": 600000,"run_in_background":false'
    bash_call 0 "$command" ',"timeout":600000,"run_in_background": true'
done
# The words inside a command cannot switch the rule off or trigger it.
bash_call 2 'echo \"run_in_background\":true' ',"timeout":60000'
bash_call 0 'echo \"timeout\":60000'
agent 2
agent 2 ',"run_in_background":false'
agent 0 ',"run_in_background":true'

# Without these settings nothing would move to the background.
limit=$(sed -n 's/^limit=//p' "$hook")
grep -q "\"BASH_DEFAULT_TIMEOUT_MS\": \"$limit\"" "$settings" || { echo 'the foreground limit differs between the hook and .claude/settings.json' >&2; failed=1; }
grep -q '"matcher": "Bash|Agent|Task"' "$settings" || { echo 'the hook does not cover commands and subagents' >&2; failed=1; }
grep -q 'scripts/hooks/require-background.sh' "$settings" || { echo 'the hook is not installed in .claude/settings.json' >&2; failed=1; }
[[ $failed == 0 ]] && echo 'Background rule checks passed'
exit "$failed"
