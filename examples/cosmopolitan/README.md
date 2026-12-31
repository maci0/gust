# Cosmopolitan compass example

Four small C programs share a `compass` object and build into fat Actually Portable Executables (x86_64 and aarch64) with `cosmocc`.

With `cosmocc` and `gust` on `PATH`, build once to warm Gust's cache, clean, and rebuild to see verified multi-architecture cache hits:

```sh
gust --trace make -j4
make clean
gust --trace make -j4
```
