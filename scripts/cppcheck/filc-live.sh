#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 3 || $1 != --live || $(uname -sm) != "Linux x86_64" ]]; then
    echo "Usage: scripts/headless.sh bash scripts/cppcheck/filc-live.sh --live bin/gust FILC_ARCHIVE" >&2
    exit 2
fi
gust=$(realpath -e "$2")
archive=$(realpath -e "$3")
GUST_CONFIG=$(realpath -e "${GUST_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/gust/workers.json}")
export GUST_CONFIG
workers=$(jq -ce '.workers | select(length > 0 and length <= 4 and (unique|length)==length and all(.[]; test("^gust-[a-zA-Z0-9_.-]+$")))' "$GUST_CONFIG")
unset GUST_WORKERS GUST_PROVIDER GUST_VIA GUST_SORTIE GUST_WORKER_BIN MAKEFLAGS MFLAGS GNUMAKEFLAGS MAKELEVEL
unset GUST_DISTCC CCACHE_PREFIX CCACHE_PREFIX_CPP DISTCC_HOSTS CPATH C_INCLUDE_PATH CPLUS_INCLUDE_PATH
root=$(mktemp -d /tmp/gust-filc.XXXXXXXX)
trap 'rm -rf "$root"' EXIT
cd "$root"
printf '%s  %s\n' aab538401f78a47ab261ee79afed8c6b99e1d4848e263ae159a75b03c1288da1 "$archive" | sha256sum --quiet -c -
tar xf "$archive"
toolchain=$root/filc-0.687-linux-x86_64
(cd "$toolchain" && ./setup.sh) >setup.log 2>&1 || { cat setup.log >&2; exit 1; }
export PATH="$toolchain/build/bin:$PATH" GUST_CACHE_DIR="$root/cache" GUST_ROUTE=remote GUST_KEEPALIVE=off
export GUST_LOCAL_JOBS=1 GUST_WORKER_SLOTS=1 LC_ALL=C SOURCE_DATE_EPOCH=1600000000
for i in {1..16}; do
    printf '#include <stdfil.h>\n#include "scale.h"\nint f%d(int *p) { return *p*SCALE+%d; }\n' "$i" "$i" >"f$i.c"
done
cat >Makefile <<'EOF'
all: $(patsubst %.c,out/%.o,$(wildcard *.c))
out/%.o: %.c
	@filcc -g -MD -c $< -o $@
EOF
printf '%s\n' *.c | sort >sources
check() {
    local label=$1 route=$2
    rm -rf out
    mkdir out
    timeout 240 "$gust" --trace=json make -j4 2>trace || { tail -20 trace >&2; exit 1; }
    sha256sum out/* | diff -u expected -
    jq -Rc 'fromjson? | select(.command=="filc")' trace >events
    jq -r .name events | sort | diff -u sources -
    jq -es --arg route "$route" --argjson workers "$workers" '
        all(.[]; .event==$route) and
        (if $route=="remote" then (map(.worker)|unique)==($workers|sort) and
            all(.[]; (.cached|not) and .input_bytes>0 and .output_bytes>0)
         else all(.[]; .cached) end)' events >/dev/null || { cat events >&2; exit 1; }
    echo "$label"
    jq -rs 'group_by(.worker)[] | [(.[0].worker // "client"),length,
        (map(.tool_wire_sent_bytes // 0)|add),(map(.wire_sent_bytes // 0)|add),
        (map(.wire_received_bytes // 0)|add)] | @tsv' events
}
for value in 3 4; do
    echo "#define SCALE $value" >scale.h
    rm -rf out
    mkdir out
    make -j2
    [[ $(find out -type f | wc -l) == 32 ]]
    sha256sum out/* >expected
    if [[ $value == 3 ]]; then
        cp expected initial
        check cold remote
        check replay hit
    else
        if cmp -s initial expected; then exit 1; fi
        check edited remote
    fi
done
