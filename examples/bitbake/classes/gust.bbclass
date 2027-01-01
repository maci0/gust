GUST_NATIVE ?= "${STAGING_BINDIR_NATIVE}/gust"
do_compile[depends] += "gust-native:do_populate_sysroot"

gust_runmake() {
    "${GUST_NATIVE}" make "$@"
}
