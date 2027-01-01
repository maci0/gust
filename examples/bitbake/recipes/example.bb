SUMMARY = "Build a C object with an isolated native Gust dependency"
inherit gust

export GUST_WORKERS = "gust-gcc-fixture"
export GUST_SORTIE = "${TOPDIR}/sortie"
export GUST_ROUTE = "remote"
export GUST_WORKER_SLOTS = "1"
export GUST_KEEPALIVE = "off"
export GUST_TRACE = "json"
export FIXTURE_ROOT = "${TOPDIR}"
export SOURCE_DATE_EPOCH = "1600000000"

do_compile[dirs] = "${TOPDIR}"
do_compile[nostamp] = "1"
do_compile[file-checksums] += "${TOPDIR}/Makefile:True ${TOPDIR}/value.c:True ${TOPDIR}/sortie:True"
do_compile() {
    test -z "$LAUNCHER_CANARY" || exit 82
    gust_runmake -j1 CC=gcc CFLAGS="-O2 -DVALUE=42" 2>trace
}
addtask compile before do_build
