#!/usr/bin/env bash
set -euo pipefail

objects() {
    (cd "$tree" && find . -type f \( -name '*.o' -o -name '*.ko' \) -print0 | LC_ALL=C sort -z | xargs -0 sha256sum)
}

configure() {
    if [[ -z $compiler ]]; then
        plain defconfig
        return
    fi
    plain tinyconfig
    "$src/scripts/config" --file "$tree/.config" -e MODULES -e RUNTIME_TESTING_MENU -m TEST_BITMAP
    plain olddefconfig
    grep -qx 'CONFIG_TEST_BITMAP=m' "$tree/.config"
}

artifacts() {
    objects | diff -u "$ref/objects.sha256" -
    for name in vmlinux vmlinux.o System.map .config modules.order; do
        cmp "$ref/$name" "$tree/$name"
    done
}

wrapped() {
    local phase=$1
    { time "${build_env[@]}" GUST_ROUTE=remote GUST_WORKERS=gust-kernel-fixture GUST_KEEPALIVE=off \
        GUST_CONFIG="$cold/workers.json" GUST_CACHE_DIR="$cold/cache" GUST_SORTIE="$cold/sortie" \
        KERNELWIRE_FIXTURE="$cold" timeout 60m "$gust" --trace=json make "${make_args[@]}" "${goals[@]}" \
        >"$cold/$phase.log" 2>"$cold/$phase.trace"; } 2>"$root/$phase.time"
    artifacts
    (cd "$tree" && find . -type f \( -name '*.o' -o -name '*.ko' \) -printf '%p %T@ %i\n' | LC_ALL=C sort) >"$cold/$phase.times"
}

audit_kbuild() {
    local prefix=
    if [[ $target == arm64 ]]; then prefix=aarch64-linux-gnu-; fi
    if [[ -n ${KERNEL_ARCH:-} && $KERNEL_ARCH != "$target" ]] ||
       [[ -n ${KERNEL_CROSS_COMPILE:-} && $KERNEL_CROSS_COMPILE != "$prefix" ]]; then
        echo "Kernel settings do not match the $target reference" >&2
        exit 1
    fi
    diff -u "$cold/build.times" "$cold/noop.times"
    go run ./scripts/kernelwire -kbuild "$compiler" -tree "$tree" -out "$cold" -arch "$target"
}

if [[ ${1:-} == --verify-kbuild && $# == 3 ]]; then
    compiler=$2
    root=$(realpath "$3")
    tree=$root/tree
    ref=$root/ref
    cold=$root/cold
    target=$(<"$ref/target")
    artifacts
    audit_kbuild
    exit 0
fi

if [[ ${1:-} == --verify ]]; then
    tree=$2
    ref=$3
    cold=$4
else
    prepare=false
    compiler=
    layout=in
    jobs=8
    if [[ ${1:-} == --kbuild ]]; then
        if [[ $# != 5 || ( $2 != gcc && $2 != clang ) || ( $3 != in && $3 != out ) ]]; then
            echo 'Usage: scripts/headless.sh bash scripts/kernelwire/check.sh --kbuild gcc|clang in|out GUST ARCHIVE' >&2
            exit 2
        fi
        compiler=$2
        layout=$3
        gust=$(realpath "$4")
        jobs=${KERNEL_JOBS:-3}
        [[ $jobs =~ ^[1-9][0-9]*$ && -x $gust ]] || { echo 'Expected positive jobs and executable Gust' >&2; exit 2; }
        shift 4
    elif [[ ${1:-} == --prepare ]]; then
        prepare=true
        shift
    fi
    kernel_args=()
    target=x86_64
    if [[ -n ${KERNEL_CROSS_COMPILE:-} || -n ${KERNEL_ARCH:-} ]]; then
        if [[ $prepare == false && $compiler != gcc ]] ||
           [[ ${KERNEL_ARCH:-} != arm64 || ${KERNEL_CROSS_COMPILE:-} != aarch64-linux-gnu- ]]; then
            echo 'Cross checks require --prepare or --kbuild gcc, KERNEL_ARCH=arm64 and KERNEL_CROSS_COMPILE=aarch64-linux-gnu-' >&2
            exit 2
        fi
        target=arm64
        kernel_args=("ARCH=$KERNEL_ARCH" "CROSS_COMPILE=$KERNEL_CROSS_COMPILE" HOSTCC=/usr/bin/gcc)
    fi
    [[ -f ${1:-} ]] || { echo "Set KERNEL_ARCHIVE to a trusted Linux source tarball" >&2; exit 2; }
    mkdir -p .scratch
    root=$(mktemp -d "$PWD/.scratch/kernel-wire.XXXXXX")
    echo "Build logs and artifacts in $root" >&2
    tree=$root/tree
    ref=$root/ref
    cold=$root/cold
    mkdir "$tree" "$ref" "$root/home"
    src=$tree
    if [[ $layout == out ]]; then
        src=$root/source
        mkdir "$src"
        kernel_args+=("O=$tree")
    fi
    goals=(vmlinux)
    tools=/usr/bin:/bin
    if [[ -n $compiler ]]; then
        if [[ $target == x86_64 ]]; then kernel_args+=(ARCH=x86_64 "HOSTCC=/usr/bin/$compiler"); fi
        if [[ $compiler == clang ]]; then kernel_args+=(LLVM=1); fi
        if [[ -n ${KERNEL_TOOLS:-} ]]; then tools+=":$(realpath "$KERNEL_TOOLS")"; fi
        goals+=(modules)
    fi
    tar -xf "$1" -C "$src" --strip-components=1
    build_env=(env -i HOME="$root/home" PATH="$tools" LC_ALL=C.UTF-8 CCACHE_DISABLE=1
        KBUILD_BUILD_USER=gust KBUILD_BUILD_HOST=worker KBUILD_BUILD_VERSION=1
        KBUILD_BUILD_TIMESTAMP='Thu Jan 1 00:00:00 UTC 1970' SOURCE_DATE_EPOCH=0)
    make_args=(-C "$src" "-j$jobs" "${kernel_args[@]}")
    plain() {
        "${build_env[@]}" timeout 60m make "${make_args[@]}" "$@" >>"$root/plain.log" 2>&1
    }
    configure
    { time plain "${goals[@]}"; } 2>"$root/plain.time"
    cp "$tree"/{vmlinux,vmlinux.o,System.map,.config} "$ref/"
    if [[ -n $compiler ]]; then
        printf '%s\n' "$target" >"$ref/target"
        cp "$tree/modules.order" "$ref/"
        test -s "$tree/lib/test_bitmap.ko"
    fi
    objects >"$ref/objects.sha256"
    plain clean
    # Linux clean removes the Kconfig host objects left by defconfig.
    # Give both vmlinux builds the same starting inventory.
    configure
    if [[ -n $compiler ]]; then
        mkdir -p "$cold"/{worker,streams}
        go build -o "$cold/sortie" ./scripts/kernelwire
        wrapped build
        wrapped noop
        audit_kbuild
        exit 0
    fi
    if $prepare; then
        printf '%s\n' "$target" >"$ref/target"
        printf '%s\n' "$root"
        exit 0
    fi
    go run ./scripts/kernelwire -tree "$tree" -reference "$ref" -out "$cold" >"$root/cold.json"
fi

objects | diff -u "$ref/objects.sha256" -
go run ./scripts/kernelwire -audit -tree "$tree" -reference "$ref" -out "$cold" vmlinux vmlinux.o System.map .config
