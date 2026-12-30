#!/usr/bin/env bash
# Download a verified native Gust release from this checkout's GitHub remote.
set -euo pipefail

if (( $# > 1 )); then
    echo 'Usage: scripts/release-install.sh [vMAJOR.MINOR.PATCH]' >&2
    exit 2
fi
case "$(uname -s)-$(uname -m)" in
    Linux-x86_64) target=linux_amd64 ;;
    Linux-aarch64|Linux-arm64) target=linux_arm64 ;;
    Darwin-x86_64) target=darwin_amd64 ;;
    Darwin-arm64) target=darwin_arm64 ;;
    *) echo 'Unsupported system. Build Gust from source instead.' >&2; exit 1 ;;
esac

tag=${1:-$(gh release view --json tagName --jq .tagName)}
if [[ ! $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
    echo 'Expected a release tag of the form vMAJOR.MINOR.PATCH.' >&2
    exit 2
fi
file="gust_${tag#v}_${target}"
dest=${BINDIR:-"$HOME/.local/bin"}
if [[ -L "$dest/gust" || -d "$dest/gust" ]]; then
    echo "Refusing to replace a directory or symlink at $dest/gust." >&2
    exit 1
fi
mkdir -p "$dest"
work=$(mktemp -d "$dest/.gust-install.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
gh release download "$tag" --pattern "$file" --pattern checksums.txt --dir "$work"
(
    cd "$work"
    awk -v name="$file" '
        $2 == name {
            if (NF != 2 || length($1) != 64 || $1 !~ /^[0-9a-f]+$/) bad = 1
            print $1 "  " name
            count++
        }
        END { exit bad || count != 1 }
    ' checksums.txt > selected.txt
    if command -v sha256sum >/dev/null; then
        sha256sum -c selected.txt
    else
        shasum -a 256 -c selected.txt
    fi
)
chmod 755 "$work/$file"
mv -f "$work/$file" "$dest/gust"
printf 'Installed Gust %s at %s/gust\n' "$tag" "$dest"
