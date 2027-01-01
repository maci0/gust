#!/usr/bin/env bash
set -euo pipefail

# Run in a bounded headless background job on an authorized host.
# STATE is a private directory with project/, cache/ and local output space.
if (( $# != 5 && $# != 6 )); then
    echo 'Usage: rebrew-verify-pair.sh STATE GUST PINNED_REBREW RUNNER LOCAL_JOBS [SORTIE_JOBS]' >&2
    exit 2
fi
state=$(realpath "$1")
gust=$(realpath "$2")
rebrew=$(realpath "$3")
runner=$4
jobs=$5
remote_jobs=${6:-}
baseline=${GUST_REBREW_VERIFY_BASELINE:-}
case $runner in wine|wibo|zine) ;; *) exit 2 ;; esac
if ! [[ $jobs =~ ^[1-9][0-9]*$ ]]; then
    echo 'JOBS must be a positive integer' >&2
    exit 2
fi
if [[ -n $remote_jobs ]] && { ! [[ $remote_jobs =~ ^[1-9][0-9]*$ ]] || ! [[ ${GUST_WORKERS:-} =~ ^gust-[a-zA-Z0-9_.-]+(,gust-[a-zA-Z0-9_.-]+)*$ ]]; }; then
    echo 'Sortie comparison requires a positive job count and explicit GUST_WORKERS' >&2
    exit 2
fi
scripts=$(cd "$(dirname "$0")" && pwd -P)
project=$state/project
if [[ -n $remote_jobs ]]; then
    project=${GUST_REBREW_VERIFY_PROJECT:-/var/tmp/gust-rebrew-project}
    if [[ ! -O $project || $(stat -c '%a' "$project") != 700 ]]; then
        echo 'Expected an owner-only project snapshot at the reserved Rebrew guest path' >&2
        exit 2
    fi
fi
if [[ -e $project/.git || -L $project || -e $project/.rebrew || -L $project/.rebrew ]] ||
    [[ ! -f $project/rebrew-project.toml || ! -d $state/cache/rebrew/experimental-unshare/images-v2 ]]; then
    echo 'Expected an isolated project copy with empty project caches and prepared unshare images' >&2
    exit 2
fi
if [[ -e $state/plain.exit || -e $state/gust.exit || -e $state/bin ]]; then
    echo 'Choose an unused benchmark state directory' >&2
    exit 2
fi
if [[ -e $state/cache/rebrew/pe-layout ]]; then
    echo 'Expected an empty PE-layout cache for the first run' >&2
    exit 2
fi
umask 077
mkdir "$state/bin"
ln -s "$rebrew" "$state/bin/rebrew"
cd "$project"

for setting in ${!REBREW_@}; do unset "$setting"; done
export PATH="$state/bin:$PATH" XDG_CACHE_HOME="$state/cache"
export REBREW_RUNNER="$runner" REBREW_CONTAINER_RUNTIME=/bin/false REBREW_RECOMPILE_URL=
export GUST_TRACE=0 GUST_CACHE_DIR="$state/gust-cache" PYTHONDONTWRITEBYTECODE=1
export LC_ALL=C TZ=UTC0
unset GUST_REBREW_SOCKET GUST_REBREW
printf '%s:%s\n' "${SOURCE_DATE_EPOCH+x}" "${SOURCE_DATE_EPOCH-}" >"$state/build-clock"

sha256sum rebrew-*.toml >"$state/metadata-before"
flags=(--no-input verify --no-promote --dry-run --no-cache --json)
scope=()
if [[ -n ${GUST_REBREW_VERIFY_TARGET:-} ]]; then
    scope=(--target "$GUST_REBREW_VERIFY_TARGET")
    flags+=("${scope[@]}")
else
    flags+=(--all-targets)
fi
if [[ ${GUST_REBREW_VERIFY_DEBUG:-} == 1 ]]; then flags=(-vv "${flags[@]}"); fi
run_one() {
    local route=$1 jobs=$2 status=0
    shift 2
    "$scripts/headless.sh" /usr/bin/time -f 'elapsed_seconds %e\nuser_seconds %U\nsystem_seconds %S\npeak_rss_kib %M' \
        -o "$state/$route.resources" -- "$@" "${flags[@]}" --jobs "$jobs" \
        >"$state/$route.json" 2>"$state/$route.stderr" || status=$?
    awk '$1 == "elapsed_seconds" { print $2 }' "$state/$route.resources" >"$state/$route.seconds"
    printf '%s\n' "$status" >"$state/$route.exit"
    sha256sum -c "$state/metadata-before"
    if [[ -e .rebrew ]]; then mv .rebrew "$state/$route.project-state"; fi
    if [[ -d $state/cache/rebrew/pe-layout ]]; then
        mv "$state/cache/rebrew/pe-layout" "$state/$route.pe-layout"
    fi
    [[ $status == 0 || $status == 1 ]]
}

if [[ -n $baseline ]]; then
    if [[ -z $remote_jobs || ! -s $baseline/plain.exit || ! -s $baseline/plain.json || ! -s $baseline/plain.seconds ]]; then
        echo 'A saved baseline requires Sortie jobs and complete plain reports' >&2
        exit 2
    fi
    # Older reports always ran with SOURCE_DATE_EPOCH unset.
    if [[ -e $baseline/build-clock ]]; then
        cmp -s "$state/build-clock" "$baseline/build-clock" || {
            echo 'Saved baseline and current build clocks differ' >&2
            exit 2
        }
    elif [[ -v SOURCE_DATE_EPOCH ]]; then
        echo 'Saved baseline predates fixed-clock comparisons' >&2
        exit 2
    fi
    # The project TOML may have the guest-root opt-in. Source selection and
    # the remaining tracked metadata must be the same as the saved run.
    cmp <(awk '$2 != "rebrew-project.toml"' "$baseline/metadata-before") \
        <(awk '$2 != "rebrew-project.toml"' "$state/metadata-before")
    cp --reflink=auto "$baseline"/plain.{json,exit,seconds} "$state/"
else
    run_one plain "$jobs" env GUST_WORKERS=off rebrew
fi
if [[ -n $remote_jobs ]]; then
    run_one gust "$remote_jobs" env GUST_REBREW=sortie GUST_ROUTE=remote "$gust" --trace=json rebrew
    jq -Rr 'fromjson? | objects | select(.event == "rebrew_remote") | .worker' "$state/gust.stderr" | LC_ALL=C sort >"$state/remote-actions"
    diff -u <(printf '%s\n' "$GUST_WORKERS" | tr ',' '\n' | LC_ALL=C sort) <(uniq "$state/remote-actions")
    uniq -c "$state/remote-actions"
    jq -Ren '
        [inputs | fromjson? | objects | select(.event == "rebrew_start" or .event == "rebrew_remote" or .event == "rebrew_fallback")] as $events |
        [$events[] | select(.event == "rebrew_start")] as $starts |
        if any($events[]; .event == "rebrew_fallback") or
           ($starts | map(.worker) | sort) != ([$events[] | select(.event == "rebrew_remote") | .worker] | sort)
        then error("worker fallback or incomplete Rebrew placement")
        else {peak_worker_requests: ($starts | map(.inflight) | max)}
        end' "$state/gust.stderr"
else
    run_one gust "$jobs" env GUST_WORKERS=off "$gust" --trace=json rebrew
    grep -q '^{"event":"rebrew_delegate",' "$state/gust.stderr"
fi
test ! -e "$GUST_CACHE_DIR"
"$scripts/headless.sh" uv run --offline --no-project "$scripts/rebrew-verify-compare.py" \
    --config rebrew-project.toml "${scope[@]}" --plain-exit "$(cat "$state/plain.exit")" \
    --gust-exit "$(cat "$state/gust.exit")" "$state/plain.json" "$state/gust.json"
