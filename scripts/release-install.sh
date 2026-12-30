#!/usr/bin/env bash
# Install a verified native Gust release from GitHub or a local package.
# This file also runs from a pipe. Everything is inside main, so an
# interrupted download of the script itself cannot run half of it.
set -euo pipefail

releases=https://github.com/ywy50/gust/releases

# Release files are public. Ignore personal curl settings and allow HTTPS only.
fetch() {
    curl -q --fail --silent --show-error --location --max-redirs 5 --proto '=https' \
        --connect-timeout 15 --max-time 300 --max-filesize 134217728 "$@"
}

latest() {
    local url
    if command -v curl >/dev/null && url=$(fetch --head --output /dev/null --write-out '%{url_effective}' "$releases/latest"); then
        printf '%s\n' "${url##*/}"
    elif command -v gh >/dev/null; then
        gh release view --repo ywy50/gust --json tagName --jq .tagName
    else
        echo 'Cannot reach the Gust releases. Install curl or check the network.' >&2
        return 1
    fi
}

download() {
    if command -v curl >/dev/null &&
        fetch --output "$work/$file" "$releases/download/$tag/$file" &&
        fetch --output "$work/checksums.txt" "$releases/download/$tag/checksums.txt"; then
        return
    fi
    if ! command -v gh >/dev/null; then
        echo "Cannot download Gust $tag. Check the tag and the network." >&2
        return 1
    fi
    rm -f "$work/$file" "$work/checksums.txt"
    gh release download "$tag" --repo ywy50/gust --pattern "$file" --pattern checksums.txt --dir "$work"
}

usage() {
    cat <<'HELP'
USAGE
  scripts/release-install.sh [vMAJOR.MINOR.PATCH]
  scripts/release-install.sh --from DIR vMAJOR.MINOR.PATCH

OPTIONS
  --from DIR    Read only local release files. A tag is required.

ENVIRONMENT
  BINDIR        Install directory (default ~/.local/bin)

EXAMPLES
  scripts/release-install.sh                                Latest release
  scripts/release-install.sh --from dist "v$(cat VERSION)"  Local package
HELP
}

main() {
    from=
    if [[ ${1:-} == --from ]]; then
        if [[ $# != 3 || -z ${2:-} || -z ${3:-} ]]; then
            usage >&2
            exit 2
        fi
        from=$2
        tag=$3
    elif (( $# > 1 )); then
        usage >&2
        exit 2
    elif [[ ${1:-} == --help || ${1:-} == -h ]]; then
        usage
        exit 0
    fi
    case "$(uname -s)-$(uname -m)" in
        Linux-x86_64) target=linux_amd64 ;;
        Linux-aarch64|Linux-arm64) target=linux_arm64 ;;
        Darwin-x86_64) target=darwin_amd64 ;;
        Darwin-arm64) target=darwin_arm64 ;;
        *) echo 'Unsupported system. Build Gust from source instead.' >&2; exit 1 ;;
    esac

    if [[ -z $from ]]; then
        tag=${1:-$(latest)}
    fi
    if [[ ! $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
        echo 'Expected a release tag of the form vMAJOR.MINOR.PATCH.' >&2
        exit 2
    fi
    file="gust_${tag#v}_${target}"
    dest=${BINDIR:-"$HOME/.local/bin"}
    check_destination() {
        if [[ -L "$dest/gust" || ( -e "$dest/gust" && ! -f "$dest/gust" ) ]]; then
            echo "Refusing to replace a symlink or non-regular file at $dest/gust." >&2
            exit 1
        fi
    }
    check_destination
    mkdir -p "$dest"
    work=$(mktemp -d "$dest/.gust-install.XXXXXXXX")
    trap 'rm -rf "$work"' EXIT
    if [[ -n $from ]]; then
        for asset in "$file" checksums.txt; do
            if [[ ! -f "$from/$asset" || -L "$from/$asset" ]]; then
                echo "Expected a regular release file at $from/$asset." >&2
                exit 1
            fi
            cat < "$from/$asset" > "$work/$asset"
        done
    else
        download
    fi
    (
        cd "$work"
        awk -v name="$file" '
            $2 == name {
                if (NF != 2 || length($1) != 64 || $1 !~ /^[0-9a-f]+$/) bad = 1
                print $1 "  " name
                count++
            }
            END {
                if (bad || count != 1) {
                    print "Expected one valid SHA-256 entry for " name > "/dev/stderr"
                    exit 1
                }
            }
        ' checksums.txt > selected.txt
        if command -v sha256sum >/dev/null; then
            sha256sum -c selected.txt
        else
            shasum -a 256 -c selected.txt
        fi
    )
    chmod 755 "$work/$file"
    check_destination
    mv -f "$work/$file" "$dest/gust"
    printf 'Installed Gust %s at %s/gust\n' "$tag" "$dest"
    case ":$PATH:" in
        *":$dest:"*) ;;
        *) printf 'Add %s to your PATH to run gust.\n' "$dest" ;;
    esac
}

main "$@"
