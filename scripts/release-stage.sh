#!/usr/bin/env bash
# Package an existing tag in a detached worktree. No remote writes.
set -euo pipefail
if [[ $# != 2 || ! $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo 'Usage: scripts/release-stage.sh TAG NEW_DIRECTORY' >&2
    exit 2
fi
tag=$1
commit=$(git rev-parse --verify "refs/tags/$tag^{commit}")
git merge-base --is-ancestor "$commit" origin/main
mkdir "$2"
stage=$(cd "$2" && pwd)
git worktree add --quiet --detach "$stage/source" "$commit"
cleanup() {
    git worktree remove "$stage/source"
}
trap cleanup EXIT
(
    cd "$stage/source"
    scripts/headless.sh go run ./scripts/release package "$tag" "$stage/assets"
    scripts/headless.sh go run ./scripts/release verify "$tag" "$stage/assets" > "$stage/notes.md"
    cd "$stage/assets"
    sha256sum -c checksums.txt
)
