#!/usr/bin/env bash
set -euo pipefail

if (( $# != 3 )); then
    echo 'Usage: rebrew-worker-setup.sh PRIVATE_ARTIFACT_DIR REBREW_TAG PYTHON_VERSION' >&2
    exit 2
fi

stage=$(realpath "$1")
tag=$2
python=$3
if [[ ! -O $stage || $(stat -c '%a' "$stage") != 700 || ! $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ || ! $python =~ ^3\.15\.[0-9]+$ ]]; then
    echo 'Expected an owner-only artifact directory and exact Rebrew and Python versions' >&2
    exit 2
fi

umask 077
cd "$stage"
diff -u <(printf '%s\n' rebrew-helper.tar uv wine-images.tar.zst) <(awk '{print $2}' SHA256SUMS | LC_ALL=C sort)
sha256sum --check --strict SHA256SUMS
if ! pkg-config --exists json-c || ! command -v zstd >/dev/null; then
    sudo -n apt-get -qq update
    sudo -n apt-get -qq install -y --no-install-recommends pkg-config libjson-c-dev zstd
fi

runtime=$HOME/.cache/gust/rebrew-runtime
install -d -m 700 "$runtime" "$HOME/.local/bin"
export UV_PYTHON_INSTALL_DIR="$runtime/python" UV_NO_PROGRESS=1
chmod u+x ./uv
./uv python install "$python"
./uv venv --allow-existing --python "$python" "$runtime/venv"
./uv pip install --python "$runtime/venv/bin/python" \
    "rebrew @ https://github.com/maci0/rebrew/archive/refs/tags/$tag.tar.gz"
tar -C "$runtime/venv/lib/python3.15/site-packages" --strip-components=1 -xf rebrew-helper.tar

parent=$runtime/cache/rebrew
cache=$parent/experimental-unshare
install -d -m 700 "$parent"
if [[ ! -d $cache ]]; then
    prepared=$(mktemp -d "$parent/prepare.XXXXXX")
    trap 'rm -rf -- "$prepared"' EXIT
    zstd -q -dc --long=27 wine-images.tar.zst | tar --no-same-owner -C "$prepared" -xf -
    cp SHA256SUMS "$prepared/worker-artifacts.sha256"
    mv -T --no-clobber "$prepared" "$cache"
fi
cmp -s SHA256SUMS "$cache/worker-artifacts.sha256"
cat >"$runtime/rebrew-gust-worker" <<'EOF'
#!/bin/sh
runtime=$HOME/.cache/gust/rebrew-runtime
exec env -i "HOME=$HOME" PATH=/usr/bin:/bin LC_ALL=C TZ=UTC0 \
    "XDG_CACHE_HOME=$runtime/cache" "$runtime/venv/bin/python" -m rebrew.compiler.gust_worker
EOF
install -m 700 "$runtime/rebrew-gust-worker" "$HOME/.local/bin/rebrew-gust-worker"
"$runtime/venv/bin/rebrew" --version
printf '{}\n' | "$HOME/.local/bin/rebrew-gust-worker"
