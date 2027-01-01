#!/usr/bin/env bash
set -euo pipefail
if [[ $# != 3 || ( $1 != --live && $1 != --compare && $1 != --verify ) ]]; then
    echo 'Usage: scripts/headless.sh bash scripts/kernelwire/live.sh --live bin/gust ARCHIVE' >&2
    echo '       scripts/headless.sh bash scripts/kernelwire/live.sh --compare bin/gust PREPARED_DIR' >&2
    echo '       scripts/headless.sh bash scripts/kernelwire/live.sh --verify LIVE_DIR WORKERS_JSON' >&2
    exit 2
fi
if [[ $1 != --verify ]]; then
    gust=$(realpath "$2")
    config=$(realpath "${GUST_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/gust/workers.json}")
else
    root=$(realpath "$2")
    config=$(realpath "$3")
fi
workers=$(jq -ce '.workers | select(length > 0 and length <= 4 and (unique | length) == length and all(.[]; test("^gust-[a-zA-Z0-9_.-]+$")))' "$config")
build() {
    env -i HOME="$root/home" PATH="$PATH" LC_ALL=C.UTF-8 CCACHE_DISABLE=1 \
        XDG_STATE_HOME="${XDG_STATE_HOME:-$HOME/.local/state}" \
        SORTIE_SSH_KEY="${SORTIE_SSH_KEY:-$HOME/.ssh/id_ed25519}" \
        SSH_AUTH_SOCK="${SSH_AUTH_SOCK:-}" GUST_CONFIG="$config" GUST_CACHE_DIR="$root/cache" \
        GUST_ROUTE=remote GUST_KEEPALIVE=off GUST_WORKER_SLOTS="${GUST_WORKER_SLOTS:-2}" GUST_LOCAL_JOBS=2 \
        KBUILD_BUILD_USER=gust KBUILD_BUILD_HOST=worker KBUILD_BUILD_VERSION=1 \
        KBUILD_BUILD_TIMESTAMP='Thu Jan 1 00:00:00 UTC 1970' SOURCE_DATE_EPOCH=0 \
        timeout 60m "$@" >>"$root/build.log" 2>>"$root/trace.log"
}
if [[ $1 == --live ]]; then
    # Kconfig, real-mode and objtool objects may embed the build path.
    root=$(bash "$(dirname "$0")/check.sh" --prepare "$(realpath "$3")")
elif [[ $1 == --compare ]]; then
    root=$(realpath "$3")
fi
cd "$root/tree"
ref=$root/ref
test -s "$ref/objects.sha256"
# Older saved runs have no target file. Always identify their architecture
# from the actual reference, including when KERNEL_* is no longer exported.
header=$(LC_ALL=C readelf -h "$ref/vmlinux")
machine=$(awk -F: '/^[[:space:]]*Machine:/ {sub(/^[[:space:]]+/, "", $2); print $2}' <<<"$header")
kernel_args=()
case "$machine" in
    AArch64)
        target=arm64
        prefix=aarch64-linux-gnu-
        kernel_args=("ARCH=$target" "CROSS_COMPILE=$prefix" HOSTCC=/usr/bin/gcc)
        ;;
    'Advanced Micro Devices X86-64')
        target=x86_64
        prefix=
        ;;
    *) echo "Unsupported reference kernel machine: $machine" >&2; exit 1 ;;
esac
if [[ -e $ref/target && $(<"$ref/target") != "$target" ]] ||
   [[ -n ${KERNEL_ARCH:-} && $KERNEL_ARCH != "$target" ]] ||
   [[ -n ${KERNEL_CROSS_COMPILE:-} && $KERNEL_CROSS_COMPILE != "$prefix" ]]; then
    echo "Kernel settings do not match the $target reference" >&2
    exit 1
fi
if [[ $1 != --verify ]]; then
    if [[ -e $root/trace.log ]]; then
        echo 'A wrapped build has already written a trace in this directory' >&2
        exit 2
    fi
    build "$gust" --trace=json make "${kernel_args[@]}" vmlinux
fi
for artifact in vmlinux vmlinux.o System.map .config; do
    cmp "$ref/$artifact" "$artifact"
done
find . -type f -name '*.o' -print0 | LC_ALL=C sort -z | xargs -0 sha256sum | diff -u "$ref/objects.sha256" -
printf 'Artifact parity verified for %s objects and four build outputs\n' "$(wc -l < "$ref/objects.sha256")" >&2
cross_c_objects=null
if [[ $target == arm64 ]]; then
    cross_c_objects=$(awk '$1 == "CC" && $2 ~ /\.o$/ { count++ } END { print count+0 }' "$root/build.log")
    if (( cross_c_objects == 0 )); then
        echo 'No Kbuild CC objects in the cross build log' >&2
        exit 1
    fi
fi
jq -Rs --argjson workers "$workers" --argjson cross_c_objects "$cross_c_objects" -e '
    def c_source: (.name // "") | endswith(".c");
    def config_embed: $cross_c_objects != null and .event == "local" and .command == "gcc" and
        .name == "configs.c" and .reason == "configs.c reads files that GCC does not report";
    split("\n") | map(select(startswith("{")) | fromjson) |
    if any(.[]; .event == "unavailable" or .event == "retry" or .event == "hit" or
        .event == "warning" or (.event == "local" and
        ((c_source and (config_embed | not)) or ((.reason // "") | test("^worker |native C worker unavailable")))))
    then error("unexpected local C action, fallback or client hit") else . end |
    if $cross_c_objects != null and
       ((map(select(.event == "remote" and c_source)) | length) == 0 or
        (map(select(config_embed)) | length) > 1 or
        (map(select((.event == "remote" and c_source) or config_embed)) | length) != $cross_c_objects)
    then error("Kbuild CC object count differs from the trace") else . end |
    map(select(.event == "remote")) |
    if length < 1000 or (map(.worker) | unique) != ($workers | sort) or
       any(.[]; .command != "gcc" or .input_bytes <= 0 or .output_bytes <= 0)
    then error("incomplete remote placement: \(length) remote actions") else . end |
    group_by(.worker) | map({worker: .[0].worker, actions:length, hits:map(select(.cached))|length})
' "$root/trace.log"
