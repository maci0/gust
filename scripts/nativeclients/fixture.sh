#!/usr/bin/env bash
set -euo pipefail
[[ $PWD == /work && -x /tools/gust ]] || { echo 'Use make nativeclientscheck' >&2; exit 2; }
export GUST_WORKERS=gust-unused GUST_ROUTE=remote GUST_CONFIG=/dev/null GUST_CACHE_DIR=/work/unused
bazel --version
buck2 --version

cat >main.c <<'C'
#include "value.h"
int value(void) { return VALUE; }
C
cat >BUILD <<'BAZEL'
genrule(
    name = "compile",
    srcs = ["main.c", "value.h"],
    outs = ["unit.o"],
    cmd = "/usr/bin/cc -c $(location main.c) -o $@",
)
BAZEL
cat >buckconfig <<'CONFIG'
[cells]
  root = .
[buildfile]
  name = BUCK
CONFIG
cat >BUCK <<'BUCK'
load(":compile.bzl", "compile")
compile(name = "compile", src = "main.c", header = "value.h")
BUCK
cat >compile.bzl <<'RULE'
def _compile_impl(ctx):
    out = ctx.actions.declare_output("unit.o")
    args = cmd_args("/usr/bin/cc", "-c", ctx.attrs.src, "-o", out.as_output(), hidden=[ctx.attrs.header])
    ctx.actions.run(args, category="compile")
    return [DefaultInfo(default_output=out)]

compile = rule(impl=_compile_impl, attrs={"src": attrs.source(), "header": attrs.source()})
RULE

for n in 42 43; do
    printf '#define VALUE %s\n' "$n" >value.h
    /usr/bin/cc -c main.c -o "reference-$n"
done
if cmp -s reference-42 reference-43; then echo 'Header edit had no effect' >&2; exit 1; fi

printf '%-7s %-8s %-8s %6s %8s %8s %8s %10s\n' CLIENT ROUTE PHASE STATUS WALL_S USER_S SYS_S RSS_KiB
check() (
    tool=$1 route=$2
    mkdir "$tool-$route"
    cd "$tool-$route"
    cp ../main.c .
    if [[ $tool == bazel ]]; then
        cp ../BUILD .
        echo 'workspace(name = "gust")' >WORKSPACE
        cmd=(bazel --batch --ignore_all_rc_files --output_user_root="/work/bazel-$route-state"
             --host_jvm_args=-XX:ActiveProcessorCount=2 build --noenable_bzlmod
             --repository_disable_download --jobs=2 --spawn_strategy=local //:compile)
    else
        cp ../buckconfig .buckconfig
        cp ../{BUCK,compile.bzl} .
        cmd=(buck2 --isolation-dir=gust build -j 2 --local-only --show-simple-output //:compile)
        trap 'buck2 --isolation-dir=gust kill >&2' EXIT
    fi
    if [[ $route == gust ]]; then cmd=(gust --trace=json "${cmd[@]}"); fi
    stamp=
    n=42
    for phase in cold warm edit error; do
        case $phase in
            cold) echo '#define VALUE 42' >value.h ;;
            edit) n=43; echo '#define VALUE 43' >value.h ;;
            error) echo '#error required_diagnostic' >value.h ;;
        esac
        status=0
        /usr/bin/time -o timing -f '%e %U %S %M' timeout 75s "${cmd[@]}" >out 2>diag || status=$?
        read -r wall user sys rss < <(tail -n 1 timing)
        printf '%-7s %-8s %-8s %6d %8s %8s %8s %10s\n' "$tool" "$route" "$phase" "$status" "$wall" "$user" "$sys" "$rss"
        if [[ $route == gust ]]; then
            grep '^{' diag | jq -se --arg tool "$tool" '
                length == 1 and .[0].event == "pass" and .[0].command == $tool and
                (.[0].reason | contains("Remote Execution API")) and (.[0] | has("worker") | not)
            ' >/dev/null || { cat diag >&2; exit 1; }
        fi
        if [[ $phase == error ]]; then
            if (( status == 0 || status >= 124 )) || ! grep -q required_diagnostic diag; then cat diag >&2; exit 1; fi
            echo "$status" >failure
            continue
        fi
        if (( status != 0 )); then cat diag >&2; exit 1; fi
        ran=no
        if grep -Eq '([1-9][0-9]* local\.|local: [1-9][0-9]*\))' diag; then ran=yes; fi
        if [[ ($phase == warm && $ran == yes) || ($phase != warm && $ran == no) ]]; then
            echo "Unexpected $tool action count during $phase" >&2
            cat diag >&2
            exit 1
        fi
        output=bazel-bin/unit.o
        if [[ $tool == buck2 ]]; then output=$(cat out); fi
        cmp "../reference-$n" "$output"
        actual=$(stat -Lc '%d:%i:%y' "$output")
        if [[ $phase == warm && $actual != "$stamp" ]]; then echo "Unchanged $tool output was rewritten" >&2; exit 1; fi
        stamp=$actual
    done
)
for tool in bazel buck2; do
    check "$tool" plain
    check "$tool" gust
    cmp "$tool-plain/failure" "$tool-gust/failure"
done
[[ ! -e $GUST_CACHE_DIR ]] || { echo 'Unexpected Gust cache access' >&2; exit 1; }
echo 'PASS  Native output bytes, reuse, edits, diagnostics, status and delegation verified'
