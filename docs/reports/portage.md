---
kind: report
topic: Gentoo compiler caching inside sandboxed source builds
audience: users, contributors
date: 2027-01-01
---

# Portage retained the sandbox and restored two objects

[Run the comparison](../cookbook/traditional.md#gentoo-portage) with Gust `0b12f0d` or later. The [fixture](../../scripts/portage/check.sh) pins [Gentoo amd64 OpenRC stage3 from 2026-12-31](https://distfiles.gentoo.org/releases/amd64/autobuilds/20261231T001550Z/stage3-amd64-openrc-20261231T001550Z.tar.xz) by SHA-512 from its signed DIGESTS and [ccache 4.14.4 for x86-64 glibc](https://github.com/ccache/ccache/releases/download/v4.14.4/ccache-4.14.4-linux-x86_64-glibc.tar.xz) by SHA-256. Keep local copies for when the upstream autobuild rotates.

The [test ebuild](../../scripts/portage/gust-check-1.ebuild) compiles C and 24 C++ map instantiations with GCC 16.2.1. Portage 3.0.83-r3 used a fixed local repository and minimal amd64 23.0 test profile inside a network-isolated Bubblewrap root as the unprivileged Portage user. All builds used one package job, `--buildpkgonly --usepkg=n --getbinpkg=n`, active libsandbox and the same flags. Only the prefixed source builds requested Portage's native ccache feature.

One sample per phase on Linux x86-64. GNU time ran inside the stage around each complete command. CPU combines user and system seconds. Peak RSS is the reported process peak. Hit and miss counts are per phase.

| Build | Wall s | CPU s | Peak KiB | Hits | Misses |
| --- | ---: | ---: | ---: | ---: | ---: |
| Plain, extra enabled | 4.55 | 3.54 | 159,964 | 0 | 0 |
| Gust, empty compiler cache | 3.98 | 3.25 | 162,216 | 0 | 2 |
| Gust, retained compiler cache | 2.57 | 2.00 | 44,468 | 2 | 0 |
| Plain, extra disabled | 3.82 | 3.29 | 160,232 | 0 | 0 |
| Gust, extra disabled | 2.61 | 1.98 | 46,568 | 1 | 1 |

Warm replay was 1.77× faster than the first plain source build, with 44% less CPU and 72% lower peak RSS. The changed USE flag invalidated the C object. Cold peak memory increased. New compilations still run the real compiler and hits still check inputs and restore outputs. The 10,000× speed and 99% resource targets remain open.

Extracted GPKG image contents, paths, modes, USE, compiler flags, target and package identity matched plain builds. The outer package archives carry distinct build IDs, times and saved environments. Both broken builds returned the same nonzero status and diagnostic marker. No package was merged, no live workers were used and this fixture does not establish full-distribution compatibility.
