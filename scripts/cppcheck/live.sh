#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 || $1 != --live ]]; then
    echo 'Usage: scripts/headless.sh bash scripts/cppcheck/live.sh --live bin/gust' >&2
    exit 2
fi
gust=$(realpath "$2")
GUST_CONFIG=$(realpath "${GUST_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/gust/workers.json}")
export GUST_CONFIG
workers=$(jq -ce '.workers | select(length > 0 and length <= 4 and (unique | length) == length and all(.[]; test("^gust-[a-zA-Z0-9_.-]+$")))' "$GUST_CONFIG")
unset GUST_WORKERS GUST_PROVIDER GUST_VIA GUST_SORTIE MAKEFLAGS MFLAGS GNUMAKEFLAGS MAKELEVEL
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
cd "$root"
export GUST_CACHE_DIR="$root/cache" GUST_ROUTE=remote GUST_KEEPALIVE=off
export GUST_LOCAL_JOBS=1 GUST_WORKER_SLOTS=1 CCACHE_DISABLE=1 LC_ALL=C
mkdir src
for i in {1..12}; do
    printf '#include "scale.h"\nint c%d(int n) { return SCALE*n+%d; }\n' "$i" "$i" >"src/c$i.c"
    printf '#include "scale.h"\n#include <vector>\nint cpp%d(std::vector<int> v) { return SCALE*v.at(0)+%d; }\n' "$i" "$i" >"src/cpp$i.cc"
done
cat >Makefile <<'EOF'
all: $(patsubst src/%.c,out/%.o,$(wildcard src/*.c)) $(patsubst src/%.cc,out/%.o,$(wildcard src/*.cc))
out/%.o: src/%.c
	@gcc -g -O2 -MMD -c $< -o $@
out/%.o: src/%.cc
	@g++ -g -O2 -MMD -c $< -o $@
EOF
printf '%s\n' src/*.{c,cc} | sed 's,^src/,,' | sort >sources
plain() {
    printf '#define SCALE %s\n' "$1" >src/scale.h
    rm -rf out
    mkdir out
    make -j4
    [[ $(find out -type f | wc -l) == 48 ]]
    sha256sum out/* >expected
}
check() {
    local phase=$1 event=$2
    shift 2
    rm -rf out
    mkdir out
    timeout 180 "$gust" --trace=json "$@" 2>"$phase.log" || { tail "$phase.log" >&2; return 1; }
    sha256sum out/* | diff -u expected -
    jq -Rc 'fromjson? | select(.command == "gcc")' "$phase.log" >events
    jq -r .name events | sort | diff -u sources -
    jq -es --arg event "$event" --argjson workers "$workers" '
        all(.[]; .event == $event) and
        ($event != "remote" or ((map(.worker) | unique) == ($workers | sort) and
          all(.[]; .input_bytes > 0 and .output_bytes > 0)))' events >/dev/null ||
        { cat events >&2; return 1; }
    echo "$phase"
    jq -rs 'group_by(.worker)[] | [(.[0].worker // "client"), length, (map(.wire_sent_bytes // 0) | add), (map(.wire_received_bytes // 0) | add)] | @tsv' events
}
plain 3
check initial remote make
check replay hit make
cp expected original
plain 4
if cmp -s original expected; then exit 1; fi
check edited remote bash -c 'make -j4'
