#!/usr/bin/env bash
# Re-run the balanced comparisons without replacing archived measurements.
set -euo pipefail
cd "$(dirname "$0")/../.."
if [[ $# != 2 || ( $1 != --fleet && $1 != --network ) ]]; then
    echo "Usage: scripts/enginebench/suite.sh --fleet|--network NEW_DIRECTORY" >&2
    exit 2
fi
if [[ ! -x bin/enginebench ]]; then
    echo "Build the matched engines with make engines first." >&2
    exit 2
fi
mkdir "$2"
output=$(cd "$2" && pwd)
run_case() {
    local name=$1
    shift
    scripts/headless.sh bin/enginebench --slots 4 --cold 4 --out "$output/$name.jsonl" "$@"
}
if [[ $1 == --network ]]; then
    run_case engine-network --network --jobs 4 --samples 8
    run_case engine-network-reverse --network --jobs 4 --samples 8 \
        --variants ZZZ,GZZ,ZGZ,ZZG,GGZ,GZG,ZGG,GGG
    exit 0
fi
if [[ ! -x bin/engine-zig-tuned ]]; then
    echo "This suite requires SHA and AVX2. Use make enginebench for a portable run." >&2
    exit 2
fi
for scope in local fleet; do
    on=()
    rounds=24
    if [[ $scope == fleet ]]; then
        on=(--fleet)
        rounds=16
    fi
    run_case "engine-$scope" "${on[@]}" --jobs 32 --samples "$rounds"
    run_case "engine-$scope-tuned" "${on[@]}" --jobs 32 --samples "$rounds" --tuned
    run_case "engine-large-$scope-baseline" "${on[@]}" --large --jobs 4 --samples "$((rounds / 2))"
    run_case "engine-large-$scope-tuned" "${on[@]}" --large --jobs 4 --samples "$((rounds / 2))" --tuned
done
scripts/headless.sh go run ./scripts/enginesummary -pack "$output" -data "$output/engine-data.csv"
