SUMMARY = "Stage the supplied Gust binary for this standalone BitBake build"
do_populate_sysroot[file-checksums] += "${TOPDIR}/gust:True"
do_populate_sysroot() {
    install -Dm755 "${TOPDIR}/gust" "${STAGING_BINDIR_NATIVE}/gust"
}
addtask populate_sysroot before do_build
