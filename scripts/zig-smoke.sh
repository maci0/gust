#!/usr/bin/env bash
set -euo pipefail
repo=$(cd "$(dirname "$0")/.." && pwd)
if [[ "${GUST_SMOKE_HEADLESS:-}" != 1 ]]; then
    exec "$repo/scripts/headless.sh" env GUST_SMOKE_HEADLESS=1 bash "$0" "$@"
fi
gust=${1:-"$repo/bin/gust"}
gust=$(cd "$(dirname "$gust")" && pwd)/$(basename "$gust")
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
export GUST_CACHE_DIR="$stage/gust"
export GUST_TRACE=1
unset GUST_WORKERS GUST_VIA
mkdir -p "$stage/project with spaces"
cp -R "$repo"/examples/zig/{build.zig,src} "$stage/project with spaces/"
cd "$stage/project with spaces"
verify() {
    if ! grep -Eq "$1" "$2"; then
        cat "$2" >&2
        printf 'Expected %s in %s\n' "$1" "$2" >&2
        exit 1
    fi
}
"$gust" --local zig build 2>cold.log || { cat cold.log >&2; exit 1; }
verify '4 local' cold.log
test "$(zig-out/bin/north 2>&1)" = north
rm -rf .zig-cache zig-out
"$gust" --local zig build 2>warm.log || { cat warm.log >&2; exit 1; }
verify '4 hits' warm.log
test "$(zig-out/bin/east 2>&1)" = east
printf 'sunrise\n' > src/east.txt
"$gust" --local zig build 2>edit.log || { cat edit.log >&2; exit 1; }
verify '3 hits +1 local' edit.log
test "$(zig-out/bin/east 2>&1)" = sunrise
"$gust" --local zig build test --summary all 2>tests.log || { cat tests.log >&2; exit 1; }
verify '4/4 tests passed' tests.log
"$gust" --local zig build-obj src/north.zig -target aarch64-linux-musl -femit-bin=north.o
file north.o | grep -Ei 'aarch64|arm64'
"$gust" --local zig run src/east.zig 2>run.log
verify '^sunrise$' run.log
printf 'this is invalid\n' >> src/east.zig
if "$gust" --local zig build 2>bad.log; then
    echo 'compiler error incorrectly reported as success' >&2
    exit 1
fi
verify 'east.zig.*error:' bad.log
echo "Zig smoke passed with $("$gust" zig version)"
