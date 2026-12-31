---
kind: research
topic: Rebrew execution and caching
audience: contributors
---

# Rebrew CLI and sandbox research

Inspected on 2026-12-31. The source checkout was at `40dfa7f7be9b12db8c4df9cc43b5881134c4e3a2`. The installed CLI reported 6.169.0, so source-level findings about newer fast paths require verification against the selected installation.

- [The console entry point](https://github.com/maci0/rebrew/blob/40dfa7f7be9b12db8c4df9cc43b5881134c4e3a2/pyproject.toml) dispatches to the Python CLI. [The build driver](https://github.com/maci0/rebrew/blob/40dfa7f7be9b12db8c4df9cc43b5881134c4e3a2/src/rebrew/buildsys/cmake_tc.py) is also a compiler command in generated CMake toolchains. It resolves an absolute Rebrew executable, rewrites paths, chooses the profile and backend and invokes the tool. The [CLI fast path](https://github.com/maci0/rebrew/blob/40dfa7f7be9b12db8c4df9cc43b5881134c4e3a2/src/rebrew/app/main.py) can also dispatch directly to unshare.
- [Unshare](https://github.com/maci0/rebrew/blob/40dfa7f7be9b12db8c4df9cc43b5881134c4e3a2/docs/TOOLCHAIN.md#experimental-unshare-backend) owns image admission, mounts, private overlays and session lifetime. Its executable and runner can live inside the image. The host invocation does not expose a complete compiler input or output manifest.
- [Rebrew's own CMake cache](https://github.com/maci0/rebrew/blob/40dfa7f7be9b12db8c4df9cc43b5881134c4e3a2/src/rebrew/buildsys/cmake_cache.py) admits a narrow fixed-clock Wine single-object path in the inspected source and defers other invocations. Its presence and eligibility depend on the installed version.
- Guild's ordinary CMake configuration reads reference binaries and some targets need private SDK inputs. The launcher build has separate compile, resource and link stages. The resource and link stages are outside the compile-only benchmark.
