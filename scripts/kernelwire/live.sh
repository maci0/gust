#!/usr/bin/env bash
set -euo pipefail
if [[ $# != 4 || ( $1 != --live && $1 != --verify ) ]]; then
    echo 'Usage: scripts/headless.sh bash scripts/kernelwire/live.sh --live bin/gust ARCHIVE REFERENCE_DIR' >&2
    echo '       scripts/headless.sh bash scripts/kernelwire/live.sh --verify LIVE_DIR WORKERS_JSON REFERENCE_DIR' >&2
    exit 2
fi
ref=$(realpath "$4")
if [[ $1 == --live ]]; then
    gust=$(realpath "$2")
    archive=$(realpath "$3")
    config=$(realpath "${GUST_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/gust/workers.json}")
else
    root=$(realpath "$2")
    config=$(realpath "$3")
fi
workers=$(jq -ce '.workers | select(length > 0 and length <= 4 and (unique | length) == length and all(.[]; test("^gust-[a-zA-Z0-9_.-]+$")))' "$config")
test -s "$ref/objects.sha256"
build() {
    env -i HOME="$root/home" PATH="$PATH" LC_ALL=C.UTF-8 CCACHE_DISABLE=1 \
        SSH_AUTH_SOCK="${SSH_AUTH_SOCK:-}" GUST_CONFIG="$config" GUST_CACHE_DIR="$root/cache" \
        GUST_ROUTE=remote GUST_KEEPALIVE=off GUST_WORKER_SLOTS=2 GUST_LOCAL_JOBS=2 \
        KBUILD_BUILD_USER=gust KBUILD_BUILD_HOST=worker KBUILD_BUILD_VERSION=1 \
        KBUILD_BUILD_TIMESTAMP='Thu Jan 1 00:00:00 UTC 1970' SOURCE_DATE_EPOCH=0 \
        timeout 60m "$@" >>"$root/build.log" 2>>"$root/trace.log"
}
if [[ $1 == --live ]]; then
    mkdir -p .scratch
    root=$(mktemp -d "$PWD/.scratch/kernel-live.XXXXXX")
    echo "Build logs and artifacts in $root" >&2
    mkdir "$root"/{tree,home}
    tar -xf "$archive" -C "$root/tree" --strip-components=1
    cd "$root/tree"
    build make defconfig
    build "$gust" --trace=json make vmlinux
else
    cd "$root/tree"
fi
for artifact in vmlinux vmlinux.o System.map .config; do
    cmp "$ref/$artifact" "$artifact"
done
find . -type f -name '*.o' -print0 | LC_ALL=C sort -z | xargs -0 sha256sum | diff -u "$ref/objects.sha256" -
jq -Rs --argjson workers "$workers" -e '
    split("\n") | map(select(startswith("{")) | fromjson) |
    if any(.[]; .event == "unavailable" or .event == "retry" or .event == "hit" or
        .event == "warning" or (.event == "local" and
        (((.name // "") | endswith(".c")) or ((.reason // "") | test("^worker |native C worker unavailable")))))
    then error("unexpected local C action, fallback or client hit") else . end |
    map(select(.event == "remote")) |
    if length < 1000 or (map(.worker) | unique) != ($workers | sort) or
       any(.[]; .command != "gcc" or .input_bytes <= 0 or .output_bytes <= 0)
    then error("incomplete remote placement") else . end |
    group_by(.worker) | map({worker: .[0].worker, actions:length, hits:map(select(.cached))|length})
' "$root/trace.log"
