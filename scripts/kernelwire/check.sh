#!/usr/bin/env bash
set -euo pipefail

objects() {
    (cd "$tree" && find . -type f -name '*.o' -print0 | LC_ALL=C sort -z | xargs -0 sha256sum)
}

if [[ ${1:-} == --verify ]]; then
    tree=$2
    ref=$3
    cold=$4
else
    prepare=false
    if [[ ${1:-} == --prepare ]]; then
        prepare=true
        shift
    fi
    [[ -f ${1:-} ]] || { echo "Set KERNEL_ARCHIVE to a trusted Linux source tarball" >&2; exit 2; }
    mkdir -p .scratch
    root=$(mktemp -d "$PWD/.scratch/kernel-wire.XXXXXX")
    echo "Build logs and artifacts in $root" >&2
    tree=$root/tree
    ref=$root/ref
    cold=$root/cold
    mkdir "$tree" "$ref" "$root/home"
    tar -xf "$1" -C "$tree" --strip-components=1
    plain() {
        env -i HOME="$root/home" PATH=/usr/bin:/bin LC_ALL=C.UTF-8 CCACHE_DISABLE=1 \
            KBUILD_BUILD_USER=gust KBUILD_BUILD_HOST=worker KBUILD_BUILD_VERSION=1 \
            KBUILD_BUILD_TIMESTAMP='Thu Jan 1 00:00:00 UTC 1970' SOURCE_DATE_EPOCH=0 \
            timeout 60m make -C "$tree" -j8 "${kernel_args[@]}" "$@" >>"$root/plain.log" 2>&1
    }
    kernel_args=()
    if [[ -n ${KERNEL_CROSS_COMPILE:-} ]]; then
        if ! $prepare || [[ -z ${KERNEL_ARCH:-} ]]; then
            echo 'Cross builds require --prepare and KERNEL_ARCH' >&2
            exit 2
        fi
        kernel_args=("ARCH=$KERNEL_ARCH" "CROSS_COMPILE=$KERNEL_CROSS_COMPILE" HOSTCC=/usr/bin/gcc)
    fi
    plain defconfig
    plain vmlinux
    cp "$tree"/{vmlinux,vmlinux.o,System.map,.config} "$ref/"
    objects >"$ref/objects.sha256"
    plain clean
    # Linux clean removes the Kconfig host objects left by defconfig.
    # Give both vmlinux builds the same starting inventory.
    plain defconfig
    if $prepare; then
        printf '%s\n' "$root"
        exit 0
    fi
    go run ./scripts/kernelwire -tree "$tree" -reference "$ref" -out "$cold" >"$root/cold.json"
fi

objects | diff -u "$ref/objects.sha256" -
go run ./scripts/kernelwire -audit -tree "$tree" -reference "$ref" -out "$cold" vmlinux vmlinux.o System.map .config
