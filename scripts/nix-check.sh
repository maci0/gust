#!/usr/bin/env bash
set -euo pipefail

# This function runs only inside the private, networkless namespace below.
check_nix() {
    set -euo pipefail
    trap 'echo "Nix comparison failed at line $LINENO" >&2' ERR
    nix-store --load-db </nix/.reginfo
    nix --version
    [[ $(nix config show sandbox) == true && $(nix config show sandbox-fallback) == false ]]
    [[ $(nix config show substitute) == false ]]
    test -f /fixture/undeclared
    nix build --no-substitute --no-link --file probe.nix
    local tool path
    args=(build --no-substitute --no-link --print-out-paths -L --file ./examples/nix)
    for tool in gust zig zigLib; do
        path=$(nix store add-path "./$tool")
        args+=(--arg "$tool" "builtins.storePath \"$path\"")
    done
    # Prepare the shared object comparator before either timed route.
    nix "${args[@]}" publish >/dev/null
    run_build() {
        local phase=$1 value=$2 attr=$3
        shift 3
        local -a command=(nix)
        if [[ $phase == forced || $phase == unchanged || $phase == edit ]]; then
            command=(./gust --trace=json nix)
        fi
        /usr/bin/time -f "$phase wall=%e user=%U system=%S rss_kib=%M" -o "$phase.time" \
            "${command[@]}" "${args[@]}" --arg value "$value" "$attr" "$@" >"$phase.path" 2>"$phase.log" ||
            { cat "$phase.log" >&2; return 1; }
        cat "$phase.time"
        if (( ${#command[@]} > 1 )); then
            jq -Re 'fromjson? | select(.event == "pass" and .command == "nix" and (.reason | length > 0))' "$phase.log" >/dev/null
        fi
        if [[ $attr == wrapped && $phase != unchanged ]]; then
            sed -n 's/^gust-nix-object> //p' "$phase.log" | jq -es '
                map(.event) == ["local","summary","hit","summary"] and
                .[0].command == "build-obj" and .[0].cached == false and .[2].cached == true and
                .[0].key == .[2].key and (.[0].key | length == 64)
            ' >/dev/null || { cat "$phase.log" >&2; return 1; }
            sed -n 's/^gust-nix-object> //p' "$phase.log" | jq -rs '.[0].key' >"$phase.key"
        elif grep -q '^gust-nix-object>' "$phase.log"; then
            echo "Unexpected Gust compiler invocation in $phase" >&2
            return 1
        fi
        local object
        object=$(<"$phase.path")
        test -s "$object"
        nix path-info --json --json-format 1 "$object" |
            jq -ce 'to_entries | select(length == 1) | .[0].value |
                select((.references | length) == 1 and (.references[0] | endswith("-gust-nix-reference"))) |
                [.narHash, .narSize, .references]' >"$phase.info"
    }
    compare() {
        cmp "$1.info" "$2.info"
        cmp "$(<"$1.path")" "$(<"$2.path")"
    }
    run_build plain 42 plain
    run_build reference 42 plain --rebuild
    cmp plain.path reference.path
    compare plain reference
    run_build declared 42 wrapped
    compare plain declared
    run_build forced 42 wrapped --rebuild
    cmp declared.path forced.path
    cmp declared.key forced.key
    compare declared forced
    run_build unchanged 42 wrapped
    cmp declared.path unchanged.path
    compare declared unchanged
    run_build plain-edit 43 plain
    run_build edit 43 wrapped
    compare plain-edit edit
    if cmp -s declared.path edit.path || cmp -s declared.key edit.key || cmp -s "$(<declared.path)" "$(<edit.path)"; then
        echo 'Edit failed to invalidate a path, compiler key or object' >&2
        return 1
    fi
    echo 'PASS sandbox, forced rebuild, action keys, local hits, object bytes, NAR hashes and references'
}

if [[ $(uname -sm) != 'Linux x86_64' || $EUID == 0 || $# != 1 ]]; then
    echo 'Use scripts/headless.sh bash scripts/nix-check.sh bin/gust as an unprivileged Linux x86-64 user' >&2
    exit 2
fi
repo=$(cd "$(dirname "$0")/.." && pwd)
gust=$(realpath "$1")
zig=$(realpath "$(command -v "${ZIG:-zig}")")
lib=$(dirname "$zig")/lib
[[ $("$zig" version) == 0.17.1 && -f $lib/std/std.zig ]] || { echo 'Use the Zig 0.17.1 distribution' >&2; exit 2; }
for exe in "$zig" "$gust"; do
    if readelf -l "$exe" | grep INTERP >/dev/null; then
        echo 'The isolated fixture requires static Linux Zig and Gust executables' >&2
        exit 2
    fi
done
mkdir -p "$repo/.scratch"
root=$(mktemp -d "$repo/.scratch/nix-check.XXXXXXXX")
trap 'chmod -R u+w "$root"; rm -rf "$root"' EXIT
archive=${NIX_ARCHIVE:-$root/nix.tar.xz}
if [[ -z ${NIX_ARCHIVE:-} ]]; then
    curl -qfsSL --max-time 120 --proto '=https' \
        https://releases.nixos.org/nix/nix-2.36.1/nix-2.36.1-x86_64-linux.tar.xz -o "$archive"
fi
expected=f2e2db957cdd61d1553e1080e984044413cf46c714ce06ba2e2cc9b84297e678
[[ $(sha256sum <"$archive") == "$expected  -" ]] || { echo 'Nix archive SHA-256 mismatch' >&2; exit 1; }
mkdir -p "$root/nix/var/nix" "$root/fixture"/{examples/nix,nix,home}
tar -xf "$archive" --strip-components=1 -C "$root/nix"
tools=("$root/nix/store"/*-nix-2.36.1)
fixture=$root/fixture
cp "$repo"/examples/nix/{default.nix,publish.zig} "$fixture/examples/nix/"
cp "$repo/nix/zig-builder.nix" "$fixture/nix/"
printf 'builder:x:%s:%s::/fixture/home:/bin/sh\n' "$(id -u)" "$(id -g)" >"$fixture/passwd"
touch "$fixture/undeclared"
cat >"$fixture/probe.nix" <<'NIX'
derivation {
  name = "gust-sandbox-probe";
  system = builtins.currentSystem;
  builder = "/bin/sh";
  args = [ "-ec" "test ! -e /fixture/undeclared; echo isolated > $out" ];
}
NIX
{ declare -f check_nix; echo check_nix; } >"$fixture/check"
timeout 300 bwrap --unshare-all --die-with-parent --clearenv \
    --ro-bind /usr /usr --symlink usr/bin /bin --ro-bind /lib /lib --ro-bind /lib64 /lib64 \
    --proc /proc --dev /dev --tmpfs /tmp --ro-bind "$fixture/passwd" /etc/passwd \
    --bind "$root/nix" /nix --bind "$fixture" /fixture --chdir /fixture \
    --ro-bind "$gust" /fixture/gust --ro-bind "$zig" /fixture/zig --ro-bind "$lib" /fixture/zigLib \
    --setenv HOME /fixture/home --setenv PATH "/nix/store/${tools[0]##*/}/bin:/usr/bin:/bin" \
    --setenv LC_ALL C --setenv NIX_CONFIG 'experimental-features = nix-command
sandbox = true
sandbox-fallback = false
substitute = false
max-jobs = 1
cores = 2' /bin/bash /fixture/check
