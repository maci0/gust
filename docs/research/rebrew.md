---
kind: research
topic: Rebrew execution and caching
audience: contributors
---

# Rebrew CLI and sandbox research

Source references use Rebrew 6.195.0. The earlier compile-only subset used an installed 6.169.0 CLI, so the measurements in that subset cover the older installation.

- [The console entry point](https://github.com/maci0/rebrew/blob/v6.195.0/pyproject.toml) dispatches to the Python CLI. [The build driver](https://github.com/maci0/rebrew/blob/v6.195.0/src/rebrew/buildsys/cmake_tc.py) is also a compiler command in generated CMake toolchains. It resolves an absolute Rebrew executable, rewrites paths, chooses the profile and backend and invokes the tool. The [CLI fast path](https://github.com/maci0/rebrew/blob/v6.195.0/src/rebrew/app/main.py) can also dispatch directly to unshare.
- [Unshare](https://github.com/maci0/rebrew/blob/v6.195.0/docs/TOOLCHAIN.md#experimental-unshare-backend) owns image admission, mounts, private overlays and session lifetime. Its executable and runner can live inside the image. The host invocation does not expose a complete compiler input or output manifest.
- [Rebrew's own CMake cache](https://github.com/maci0/rebrew/blob/v6.195.0/src/rebrew/buildsys/cmake_cache.py) admits a narrow fixed-clock Wine single-object path in the inspected source and defers other invocations. Its presence and eligibility depend on the installed version.
- Guild's ordinary CMake configuration reads reference binaries and some targets need private SDK inputs. The launcher build has separate compile, resource and link stages. The resource and link stages are outside the compile-only benchmark.

## Stock Wine OCI concurrency

On 2026-12-31, the pinned [CMake driver](https://github.com/maci0/rebrew/blob/v6.195.0/src/rebrew/buildsys/cmake_tc.py#L768) showed that the Wine OCI route holds the shared prefix's initialization and run locks across the entire container call. Every CMake job using the same prefix waits before its OCI request can reach Gust. The driver derives that prefix from the toolchain and cache directory or the explicitly configured path. This can serialize an otherwise parallel CMake target even when remote workers are idle. The native `unshare` driver uses its own [sandbox and session policy](https://github.com/maci0/rebrew/blob/v6.195.0/src/rebrew/compiler/unshare.py#L1056).

Extend the stock fixture with a synthetic Wine frontend and detect the held lock from the container subprocess using a nonblocking lock attempt. Confirm Verify still offers a batch. This tests the front-end concurrency limit without running Wine or taking a timing dependency. Real Wine object parity remains unverified for the OCI route.
