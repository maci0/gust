#!/usr/bin/env bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
if [[ ${GUST_TRADITIONAL_HEADLESS:-} != 1 ]]; then
    exec env -i PATH="$PATH" HOME="$HOME" TMPDIR="${TMPDIR:-/tmp}" \
        LD_LIBRARY_PATH="${LD_LIBRARY_PATH:-}" RUSTUP_HOME="${RUSTUP_HOME:-$HOME/.rustup}" \
        GUST_TRADITIONAL_HEADLESS=1 "$repo/scripts/headless.sh" bash "$0" "$@"
fi

installed=0
if [[ ${1:-} == --installed ]]; then
    installed=1
    shift
fi
if (( $# > 1 )); then
    echo 'usage: scripts/traditional-smoke.sh [--installed] [gust-binary]' >&2
    exit 2
fi
gust=${1:-"$repo/bin/gust"}
gust=$(cd "$(dirname "$gust")" && pwd)/$(basename "$gust")
if [[ ! -x $gust ]]; then echo "missing executable $gust" >&2; exit 1; fi
required=(make cc c++ cargo rustc)
if ((installed)); then required+=(ccache distcc sccache); fi
for name in "${required[@]}"; do
    if ! command -v "$name" >/dev/null; then echo "missing test tool $name" >&2; exit 1; fi
done

stage=$(mktemp -d)
cleanup(){
    if ((installed)) && [[ -S ${SCCACHE_SERVER_UDS:-} ]]; then
        sccache --stop-server >/dev/null || true
    fi
    rm -rf "$stage"
}
trap cleanup EXIT
export HOME="$stage/home" GUST="$gust" GUST_TRACE=1
export CARGO_HOME="$HOME/.cargo" CARGO_NET_OFFLINE=true
export CCACHE_DIR="$stage/ccache" CCACHE_CONFIGPATH="$stage/ccache.conf"
export DISTCC_DIR="$stage/distcc" DISTCC_HOSTS=localhost DISTCC_VERBOSE=1 DISTCC_LOG="$stage/distcc.log"
export SCCACHE_SERVER_UDS="$XDG_RUNTIME_DIR/gust-sccache.sock" SCCACHE_DIR="$stage/sccache"
export SCCACHE_IDLE_TIMEOUT=90
mkdir -p "$HOME" "$DISTCC_DIR" "$stage/project with spaces/src"
: > "$CCACHE_CONFIGPATH"
if ((installed)); then
    for tool in ccache distcc sccache;do "$tool" --version | sed -n '1p'; done
else
    mkdir "$stage/tools"
    export PATH="$stage/tools:$PATH" RECORD="$stage/launchers.log"
    for name in ccache distcc sccache;do
        cat >"$stage/tools/$name" <<'TOOL'
#!/bin/sh
set -eu
name=${0##*/}
printf '%s %s\n' "$name" "${1##*/}" >> "$RECORD"
if [ "$name" = ccache ] && [ -n "${CCACHE_PREFIX:-}" ]; then
    exec "$CCACHE_PREFIX" "$@"
fi
exec "$@"
TOOL
        chmod +x "$stage/tools/$name"
    done
fi

cd "$stage/project with spaces"
verify(){
    if ! grep -Eq -- "$1" "$2"; then
        cat "$2" >&2
        printf 'missing %s in %s\n' "$1" "$2" >&2
        exit 1
    fi
}
cat > Makefile <<'MAKE'
all:
	+@"$$GUST" make -B -f child.mk all
MAKE
cat > child.mk <<'MAKE'
all: c.o cxx.o
	@printf '%s\n' "$$MAKEFLAGS" > flags.log
c.o: fixture.c
	@$(CC) -c fixture.c -o c.o
cxx.o: fixture.cpp
	@$(CXX) -c fixture.cpp -o cxx.o
MAKE
printf 'int answer(void) { return 42; }\n' >fixture.c
printf 'extern "C" int answer() { return 42; }\n' >fixture.cpp
cc -c fixture.c -o control.o
make --help >make-help.log 2>&1 || true
jobs=(-j2)
if grep -q -- '--jobserver-style' make-help.log; then jobs+=(--jobserver-style=pipe); fi
for run in first second;do
    "$gust" make "${jobs[@]}" >"$run.log" 2>&1 || { cat "$run.log" >&2; exit 1; }
    verify 'ccache \+ distcc' "$run.log"
    if grep -q 'jobserver unavailable' "$run.log"; then cat "$run.log" >&2; exit 1; fi
    if grep -q -- '--jobserver-style' make-help.log; then verify '--jobserver-auth=[0-9]+,[0-9]+' flags.log; fi
    cmp c.o control.o
    test -s cxx.o
done
"$gust" cc -c fixture.c -o direct.o
cmp direct.o control.o

cat >Cargo.toml <<'TOML'
[package]
name = "gust_fixture"
version = "0.1.0"
edition = "2021"
TOML
printf 'pub fn answer() -> u32 { 42 }\n' > src/lib.rs
for run in first second; do
    cargo clean --offline --quiet
    "$gust" cargo build --offline --lib >"cargo-$run.log" 2>&1 || { cat "cargo-$run.log" >&2; exit 1; }
    verify 'RUSTC_WRAPPER=sccache CARGO_INCREMENTAL=0' "cargo-$run.log"
    test -s target/debug/libgust_fixture.rlib
done

if ((installed)); then
    ccache --print-stats > cc.stats
    awk '/^direct_cache_hit|^preprocessed_cache_hit/ {n+=$2} END {exit !(n>=2)}' cc.stats || { cat cc.stats >&2; exit 1; }
    verify 'localhost' "$DISTCC_LOG"
    sccache --show-stats > rust.stats
    verify '^Cache hits \(Rust\) +[1-9]' rust.stats
    echo 'C and C++ cache hits, local distcc and Rust cache hits verified'
else
    verify '^ccache cc$' "$RECORD"
    verify '^distcc cc$' "$RECORD"
    verify '^sccache rustc$' "$RECORD"
    echo 'Make, direct C compilation and Cargo verified with recording wrappers'
fi
