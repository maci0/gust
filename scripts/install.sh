#!/usr/bin/env bash
# Install a prepared build or link the agent skill from this checkout.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd -P)
keep() { printf 'Keeping %s. Choose another directory with %s.\n' "$1" "$2" >&2; exit 1; }
absolute() { case "$1" in /*) printf '%s' "$1" ;; *) printf '%s/%s' "$PWD" "$1" ;; esac; }
case "${1:-}" in
    binary)
        src=${GUST_BIN:-$root/bin/gust}
        dir=$(absolute "${BINDIR:?Set BINDIR to an installation directory}")
        dest=$dir/gust
        test -x "$src" || { echo "Missing $src. Run make build first." >&2; exit 1; }
        if [[ -L $dest || ( -e $dest && ! -f $dest ) ]]; then keep "$dest" BINDIR; fi
        mkdir -p "$dir"
        tmp=$(mktemp "$dir/.gust.XXXXXXXX")
        trap 'rm -f "$tmp"' EXIT
        cp "$src" "$tmp"
        chmod 755 "$tmp"
        "$tmp" version >/dev/null
        mv -f "$tmp" "$dest"
        printf 'Installed %s at %s\n' "$("$dest" version)" "$dest"
        case ":$PATH:" in *":$dir:"*) ;; *) printf 'Add %s to your PATH to run gust.\n' "$dir" ;; esac
        ;;
    skill)
        src=$root/skills/gust
        dir=$(absolute "${SKILLDIR:-${HOME:?Set HOME}/.agents/skills}")
        dest=$dir/gust
        if [[ -L $dest && $(readlink "$dest") == "$src" ]]; then
            printf 'Already linked %s\n' "$dest"
            exit 0
        fi
        if [[ -L $dest || -e $dest ]]; then keep "$dest" SKILLDIR; fi
        mkdir -p "$dir"
        ln -s "$src" "$dest"
        printf 'Linked %s to %s\n' "$dest" "$src"
        ;;
    *) echo 'Usage: scripts/install.sh binary|skill' >&2; exit 2 ;;
esac
