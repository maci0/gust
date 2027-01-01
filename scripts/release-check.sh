#!/usr/bin/env bash
# Exercise the package built from this tag. Every provider call is opt-in.
set -euo pipefail
usage() {
    cat <<'HELP'
USAGE
  scripts/release-check.sh ASSETS [options]

OPTIONS
  --zig PATH      Zig toolchain to check, repeatable (default zig)
  --installed     Check installed ccache, sccache and distcc
  --distcc        Check C and C++ with a temporary distccd
  --libpopt FILE  Include libpopt.so.0 in the distcc fixture
  --live          Use enrolled Sortie workers for the selected checks

EXAMPLES
  scripts/release-check.sh dist                          Offline Zig verification
  scripts/release-check.sh dist --zig zig --zig zig16    Verify both Zig versions
  scripts/release-check.sh dist --installed --distcc     Check installed tools
HELP
}
if [[ ${1:-} == --help || ${1:-} == -h ]]; then usage; exit 0; fi
if [[ $# == 0 || ! -d $1 ]]; then usage >&2; exit 2; fi
assets=$(cd "$1" && pwd)
shift
live=()
zigs=()
lib=()
installed=0
distcc=0
while (( $# )); do
    case "$1" in
        --live) live=(--live) ;;
        --installed) installed=1 ;;
        --distcc) distcc=1 ;;
        --libpopt|--zig)
            if [[ $# -lt 2 || -z $2 || $2 == -* ]]; then usage >&2; exit 2; fi
            if [[ $1 == --zig ]]; then zigs+=("$2"); else lib=(--libpopt "$2"); fi
            shift ;;
        *) usage >&2; exit 2 ;;
    esac
    shift
done
if ((${#lib[@]} > 0 && !distcc)); then
    echo '--libpopt requires --distcc' >&2
    exit 2
fi
if [[ $(uname -sm) != 'Linux x86_64' ]]; then
    echo 'Package execution checks require a Linux x86-64 host.' >&2
    exit 1
fi
if ((${#zigs[@]} == 0)); then zigs=(zig); fi
version=$(<VERSION)
gust="$assets/gust_${version}_linux_amd64"
scripts/headless.sh go run ./scripts/release verify "v$version" "$assets" >/dev/null
(cd "$assets" && sha256sum -c checksums.txt)
unset GUST_ZIG_SHIM GUST_WORKER_BIN
if [[ $(scripts/headless.sh "$gust" --version) != "gust $version ($(git rev-parse --short=12 HEAD))" ]]; then
    echo 'Unexpected Gust version or revision.' >&2
    exit 1
fi
if ((installed)); then
    scripts/traditional-smoke.sh --installed --require-shim "$gust"
fi
for compiler in "${zigs[@]}"; do
    GUST_ZIG="$compiler" scripts/headless.sh go run ./scripts/fleetcheck "${live[@]}" --gust "$gust"
    GUST_ZIG="$compiler" scripts/headless.sh go run ./scripts/projectcheck "${live[@]}" --gust "$gust"
done
if ((distcc)); then
    scripts/headless.sh go run ./scripts/distcccheck "${live[@]}" "${lib[@]}" --gust "$gust"
fi
