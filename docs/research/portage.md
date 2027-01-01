---
kind: research
topic: compiler selection inside Portage ebuilds
audience: contributors
date: 2027-01-01
---

# Portage owns the sandbox and compiler path

Checked the [Gentoo make.conf manual](https://devmanual.gentoo.org/eclass-reference/make.conf/index.html), [emerge options](https://devmanual.gentoo.org/eclass-reference/emerge/index.html) and Portage 3.0.83-r3 in the [signed amd64 OpenRC stage](https://distfiles.gentoo.org/releases/amd64/autobuilds/20261231T001550Z/). The installed [ebuild launcher](https://github.com/gentoo/portage/blob/portage-3.0.83/lib/portage/package/ebuild/doebuild.py) rebuilds PATH from the profile. Its `ccache` feature inserts the installed compiler aliases. [The phase script](https://github.com/gentoo/portage/blob/portage-3.0.83/bin/ebuild.sh) grants the configured cache directory sandbox access.

An unprivileged source build in a private, network-isolated root ran GCC 16.2.1 with `SANDBOX_ON=1` and `LD_PRELOAD=libsandbox.so`. [Gust's GCC admission check](../../internal/cppcompile/plan.go) keeps preloaded compilers local. Removing that preload would change the build's protections. The [glibc ccache 4.14.4 release](https://github.com/ccache/ccache/releases/tag/v4.14.4) produced one miss and one direct hit through Portage's aliases with the sandbox still enabled.

## Limits

The initial probe used one C object and a local test profile. Complete package contents, flags, diagnostics and edit invalidation need a paired check. Neither system installation nor remote Portage compilation was tested.
