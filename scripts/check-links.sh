#!/usr/bin/env bash
# Request every external link in the tracked documentation. This needs the
# network, so it is separate from make check, which covers local links.
set -euo pipefail
cd "$(dirname "$0")/.."
links=$(git ls-files '*.md' | xargs grep -ohE 'https?://[^) >"`]+' | sed 's/#.*//; s/[.,]$//' | sort -u)
bad=$(printf '%s\n' "$links" | xargs -P 16 -I{} sh -c '
    code=$(curl -q -sSL -o /dev/null --max-time 15 --retry 1 -A "Mozilla/5.0" -w "%{http_code}" "$1" 2>/dev/null) || true
    case "$code" in 200) ;; *) printf "%s %s\n" "$code" "$1" ;; esac' check {})
if [[ -n $bad ]]; then
    printf 'Links that did not answer with 200:\n%s\n' "$bad" >&2
    exit 1
fi
printf 'Checked %s external links\n' "$(printf '%s\n' "$links" | wc -l)"
