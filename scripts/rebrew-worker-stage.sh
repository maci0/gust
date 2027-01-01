#!/usr/bin/env bash
set -euo pipefail

if (( $# != 5 )); then
    echo 'Usage: rebrew-worker-stage.sh SORTIE GUST_WORKER ARTIFACT_DIR REBREW_TAG PYTHON_VERSION' >&2
    exit 2
fi

sortie=$(realpath "$1")
worker=$2
artifacts=$(realpath "$3")
tag=$4
python=$5
if [[ ! $worker =~ ^gust-[a-zA-Z0-9][a-zA-Z0-9_.-]{0,57}$ || ! $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ || ! $python =~ ^3\.15\.[0-9]+$ ]]; then
    echo 'Expected a named Gust worker and pinned Rebrew and Python versions' >&2
    exit 2
fi

scripts=$(cd "$(dirname "$0")" && pwd -P)
cd "$artifacts"
bundle=$(sha256sum < SHA256SUMS | cut -d ' ' -f 1)
remote=/tmp/gust-rebrew-bootstrap-$bundle
"$sortie" exec "$worker" -- "mkdir -p -m 700 $remote && test ! -L $remote && test -O $remote && test \"\$(stat -c '%a' $remote)\" = 700"
for file in SHA256SUMS uv rebrew-helper.tar wine-images.tar.zst; do
    if ! "$sortie" exec "$worker" -- "test -f $remote/$file && test ! -L $remote/$file"; then
        "$sortie" cp --resume "$file" "$worker:$remote/$file"
    fi
done
"$sortie" exec "$worker" -- "bash -s -- $remote $tag $python" < "$scripts/rebrew-worker-setup.sh"
