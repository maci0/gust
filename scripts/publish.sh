#!/usr/bin/env bash
set -euo pipefail

tag=$GITHUB_REF_NAME
[[ $GITHUB_EVENT_NAME == push && $GITHUB_REF == "refs/tags/$tag" ]]
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && $tag == "v$(<VERSION)" ]]
head=$(git rev-parse HEAD)
[[ $head == "$GITHUB_SHA" && $head == "$(git rev-parse "refs/tags/$tag^{commit}")" ]]
local_tag=$(git rev-parse "refs/tags/$tag")
remote_tag=$(gh api "repos/$GITHUB_REPOSITORY/git/ref/tags/$tag" --jq .object.sha)
if [[ $remote_tag != "$local_tag" ]]; then
    echo 'The remote tag changed while the release was building.' >&2
    exit 1
fi
gh release create "$tag" --repo "$GITHUB_REPOSITORY" --verify-tag \
    --title "Gust $tag" --notes-file "$RUNNER_TEMP/notes.md" "$RUNNER_TEMP/assets/"*
