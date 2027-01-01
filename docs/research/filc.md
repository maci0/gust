---
kind: research
topic: Fil-C driver and runtime identity
audience: contributors
---

# Which compiler is running?

Checked 2027-01-01 against the [Fil-C overview](https://fil-c.org/), [0.687 release](https://github.com/pizlonator/fil-c/releases/tag/v0.687) and its Linux x86-64 musl archive. The [release metadata](https://api.github.com/repos/pizlonator/fil-c/releases/tags/v0.687) gave SHA-256 `aab538401f78a47ab261ee79afed8c6b99e1d4848e263ae159a75b03c1288da1` for `filc-0.687-linux-x86_64.tar.xz`. Verified before extraction. The unpacked `build/bin/clang-20` hashes to `91e8ce73db31829cabf8aeb86259edf747a2ca1c03e09f78ef1eb80ca018392c`.

| Local probe | Finding |
| --- | --- |
| `build/bin`, `--version`, `-dM -E` | `filcc`, `fil++`, `clang` and `clang++` point to that one binary. It reports Clang 20.1.8 with a Fil-C 0.687 marker and defines `__FILC__`. The target triple alone looks like ordinary Clang. |
| `-### -c`, `ldd` | One integrated `-cc1 -emit-obj` job for x86-64-v2. The compiler itself loads the host ELF interpreter, libc and libm. |
| `-v -E`, `-MD` | Fil-C searches `pizfix/stdfil-include`, `os-include`, `include` and Clang's resource headers. Dependency files preserve the driver's spelling including `build/bin/../../`. The archive's `setup.sh` links kernel headers into `os-include`. |
| `-###` on an object and `readelf` | The linker selects `pizfix/lib` startup objects, loader and runtime including `libpizlo`. Native objects referenced `pizlonated_main` and Fil-C checks. Replacing an object with a stock Clang one breaks the ABI. |

After running the archive's unprivileged setup with an isolated checksum-verified patchelf, `filcc` and `clang` produced identical objects from a C program with `-O2 -g -MD`. The locally linked program printed its expected output. The glibc, Peregrine and Arm releases were not tested.
