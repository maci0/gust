---
kind: research
topic: Hare driver dependencies and output identity
audience: contributors
date: 2027-01-01
---

# How Hare compiles a module

Read on 2027-01-01. Tested on Linux x86-64 with Arch's Hare and harec 0.26.3-1 and QBE 1.3-1, unpacked privately after checking the repository SHA-256 digests. A two-module `hare build -j2 -R -vv` plus file and process traces confirmed the following.

| Evidence | Consequence |
| --- | --- |
| [hare-build(1)](https://man.archlinux.org/man/hare-build.1.en) and [build.ha](https://git.sr.ht/~sircmpwn/hare/tree/0.26.3/item/cmd/hare/build.ha) | Hare resolves `HAREC`, `QBE`, `AS`, `LD` or `CC` itself. It stats the resolved executables. |
| [Driver flags and hashes](https://git.sr.ht/~sircmpwn/hare/tree/0.26.3/item/cmd/hare/build/util.ha) and [queue](https://git.sr.ht/~sircmpwn/hare/tree/0.26.3/item/cmd/hare/build/queue.ha) | Tool modification times enter Hare's cache keys. The driver precreates a temporary output, captures messages, hashes the separate typedef output and renames files under a lock. |
| [Import parser](https://git.sr.ht/~sircmpwn/harec/tree/0.26.3/item/src/parse.c), [module resolution](https://git.sr.ht/~sircmpwn/harec/tree/0.26.3/item/src/mod.c) and [typedef emission](https://git.sr.ht/~sircmpwn/harec/tree/0.26.3/item/src/typedef.c) | Initial `use` declarations select `HARE_TD_<namespace>` files which can import further typedefs. The driver also exports completed, unrelated modules. A shell can discard names containing `::`. |
| [Compiler paths](https://git.sr.ht/~sircmpwn/harec/tree/0.26.3/item/src/main.c), [generator](https://git.sr.ht/~sircmpwn/harec/tree/0.26.3/item/src/gen.c), [emitter](https://git.sr.ht/~sircmpwn/harec/tree/0.26.3/item/src/emit.c) and [QBE](https://c9x.me/compile/) | `-M` strips the module root from runtime location strings. Full source names survive in SSA `dbgfile` and then assembly `.file`. Even release builds contain both forms. |
| GNU as [include](https://sourceware.org/binutils/docs/as/Include.html) and [incbin](https://sourceware.org/binutils/docs/as/Incbin.html) | Assembly can read other files. Hare passes extra hand-written assembly for `rt` and `sys`. Binutils 2.47 also recorded the current working directory in the test object's DWARF. |

Other versions, other architectures and live workers remain unverified. See the [design](../designs/hare.md).
