#!/bin/sh
# Claude Code runs this before every Bash call. It refuses a slow command in
# the foreground, so the owner never has to wait for one to reply.
#
# The call arrives as JSON on standard input. Quotes inside the command are
# escaped there, so an unescaped key can only be a real field.
set -eu
limit=30000
call=$(cat)

if printf '%s' "$call" | grep -Eq '"run_in_background"[[:space:]]*:[[:space:]]*true'; then
    exit 0
fi

refuse() {
    echo "$1 Run it again with run_in_background set to true, then continue with other work. See AGENTS.md, Background work." >&2
    exit 2
}

timeout=$(printf '%s' "$call" | grep -Eo '"timeout"[[:space:]]*:[[:space:]]*[0-9]+' | grep -Eo '[0-9]+$' | head -n 1 || true)
if [ -n "$timeout" ] && [ "$timeout" -gt "$limit" ]; then
    refuse "A foreground command may take at most 30 seconds."
fi

# Known slow commands, wherever a shell command can begin. Text inside a
# commit message or document does not match.
start='("command"[[:space:]]*:[[:space:]]*"|\\n|[;&|(])[[:space:]]*'
prefix='((time|env|exec|timeout [0-9]+[smh]?|[A-Za-z_]+=[^[:space:]"]*|(\./)?scripts/headless\.sh)[[:space:]]+)*'
slow='(make[[:space:]]+([^;&|"]*[[:space:]])?(test|check|smoke|fleetcheck|containercheck|ccodecheck|cosmocheck|distcccheck|traditional-smoke|shimcheck|shimbench|engines|enginecheck|enginebench|input-check|projectcheck|rebrew-stock-check)'
slow="$slow"'|(\./)?scripts/([a-z]+-smoke|release-check|release-stage|container-check|rebrew-verify-pair|rebrew-image-pack|rebrew-worker-setup|rebrew-worker-stage)\.sh'
slow="$slow"'|go[[:space:]]+run[[:space:]]+\./scripts/[a-z]+'
slow="$slow"'|go[[:space:]]+test[[:space:]][^;&|"]*(\./\.\.\.|-bench|-fuzz|-race)'
slow="$slow"'|(uv[[:space:]]+run[^;&|"]*|\./)scripts/(compare-builds|rebrew-bench|rebrew-cli-check|rebrew-stock-check|rebrew-action-check)\.py)'
if printf '%s' "$call" | grep -Eq "$start$prefix$slow([[:space:]\"\\\\;&|)]|\$)"; then
    refuse "This check or benchmark can be slow."
fi
