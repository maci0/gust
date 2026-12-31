---
kind: cookbook
topic: C, C++ and Rust compiler wrappers
audience: users, operators, contributors
---

# Use existing compiler wrappers

Gust runs Make, Ninja, CMake and Cargo locally. Go selects the backend when the build starts. One embedded Zig executable handles the frequent compiler calls, restores the original search path and replaces itself with the chosen tool. C, C++ and Rust builds need their own compilers. Using a Gust release for them requires no Zig installation.

The installed tools keep their own caches and worker settings. Gust handles [distributed Zig builds](fleet.md) directly. For C and C++, [opt in to distcc over Sortie](distcc.md) to reuse enrolled sessions. Setting up Zig workers alone does not create a distcc pool or an sccache server.

The [Make and Cargo measurements](../reports/delegation.md) compare these routes with using a cache directly.

## Make and Ninja

From a Make project, keep the usual targets and job count. The trace on stderr shows each automatic wrapper call.

```sh
gust --trace make -j4
```

For a standalone Ninja project, use the build directory containing `build.ninja`.

```sh
gust --trace ninja -C build
```

Gust puts temporary aliases first on the build's `PATH` for installed commands named `cc`, `c++`, `gcc`, `g++`, `clang` and `clang++`. It covers recipes using compiler variables or these names directly. It preserves Make's arguments, compiler variables and recursive jobserver. An absolute compiler path or a different name such as a prefixed cross compiler bypasses these aliases. A plain CMake command launched from Make receives the original compiler search path so a generated project will not depend on a temporary compiler alias.

Each of the six compiler names also works directly after `gust`. From the Gust checkout, this checks a standalone C invocation without a build system.

```sh
printf 'int answer(void) { return 42; }\n' | gust --trace cc -x c -c -o /dev/null -
```

## CMake

CMake usually stores absolute compiler paths. For Ninja or Makefile generators, use Gust for configuration and build. This example starts in a CMake project with CMake 3.17 or newer.

```sh
gust cmake -S . -B build -G Ninja
gust --trace cmake --build build
```

During configuration, Gust supplies C and C++ compiler launcher defaults through CMake's environment. An existing build tree with absolute compiler commands and no launcher needs one explicit reconfiguration with Gust. A build-only command consumes the generated graph as it stands.

CMake persists a launcher in its build tree. The launcher lives alongside Gust's verified shim in the user's cache. Outside Gust, it runs the original compiler directly. Keep that path while using the generated tree. If the cache is removed, regenerate the tree with Gust in a fresh build directory. The source tree and presets are unchanged.

Explicit launcher environment values and command-line definitions take precedence, including empty values. Gust also checks the top-level project and literal local `.cmake` includes for launcher settings. The scan stops at 64 files or 1 MiB. Dynamic expressions, external includes and module lookup can define additional defaults beyond this check. Use the project's own launcher settings or `--no-cache` when configuring such projects.

## C and C++ backend selection

| Installed tools and settings | Automatic selection |
| --- | --- |
| ccache and distcc with configured hosts or an enabled Sortie route | ccache first, distcc on misses through `CCACHE_PREFIX` |
| ccache | ccache alone, respecting an existing `CCACHE_PREFIX` |
| distcc with configured hosts or an enabled Sortie route | distcc |
| sccache | sccache |
| No eligible tool | Original compiler |

The first eligible row wins. An existing `CCACHE_PREFIX`, even an empty one, takes precedence over the automatic prefix. An explicit `CCACHE_DISABLE` skips automatic C and C++ cache selection. Gust supplies the original search path to ccache when `CCACHE_PATH` is unset, so an absolute ccache command can find the real compiler. Configure only trusted distcc hosts with matching compilers. Gust starts no distccd listener.

## Cosmopolitan (`cosmocc`)

[Cosmopolitan](https://github.com/jart/cosmopolitan) compiles C and C++ into multi-architecture Actually Portable Executables (APE). Because a fat `cosmocc -c` call writes both `foo.o` (x86_64) and `.aarch64/foo.o` (aarch64) — and `cosmocc -M` undefines `__x86_64__` and `__aarch64__` — wrapping `cosmocc` with `ccache` drops the companion aarch64 object and breaks linking on cache hits.

Gust caches all eight Cosmopolitan drivers (`cosmocc`, `cosmoc++`, `unknown-unknown-cosmo-cc`, `unknown-unknown-cosmo-c++`, `x86_64-unknown-cosmo-cc`, `x86_64-unknown-cosmo-c++`, `aarch64-unknown-cosmo-cc` and `aarch64-unknown-cosmo-c++`) directly in its own verified local cache, both on the command line and inside `gust make`, `gust ninja` and `gust cmake`:

```sh
gust --trace cosmocc -O2 -c -o main.o main.c
gust --trace make -j4
```

No `ccache`, `distcc` or `sccache` installation is needed. Even when `ccache` is installed, Gust never routes Cosmopolitan drivers through it automatically. For fat compiles, Gust probes headers on both the x86_64 and aarch64 legs in parallel, fingerprints the toolchain binaries, keys on `MODE`, `COSMOS`, compiler flags and every input file, and stores and restores both architecture objects (and any `-MD`/`-MMD` dependency files) together. Linking, non-compile modes, clock-dependent macros and compiler errors pass through unchanged.

Try [the Cosmopolitan compass example](../../examples/cosmopolitan) with `cosmocc` on `PATH`, or run the end-to-end verification suite:

```sh
make cosmocheck
```

## Cargo and rustc

From a Rust project, use the usual Cargo command. Gust selects installed sccache when eligible. This also applies with workers enrolled, unless Cargo may start more jobs than your machine compiles at once.

```sh
gust --trace cargo build
```

Your machine compiles first, and workers receive what it has no free CPU for. Cargo starts only one compiler per CPU by default, so ask for more jobs to use the workers.

```sh
gust --trace cargo build -j 32
```

This helps a small client with many crates to build. Gust still runs at most one local compiler per CPU. Set `GUST_ROUTE=remote` to send every eligible crate to a worker, which is slower unless your machine is much weaker than the workers. See the [measurements](../reports/rust-routing.md).

Gust points `RUSTC_WRAPPER` at the Rust entry point of the same shim. Cargo passes the real rustc command as the first argument. The shim forwards that command and the original arguments to the selected backend. Direct `gust rustc` delegates to sccache when eligible.

Direct workers accept supported native compilations on Linux x86-64. Install Bubblewrap on each worker. Gust fingerprints the selected compiler, its runtime and native sysroot on the client. The worker receives the compiler runtime by hash and reuses its verified installation across connections. The compiler's dependency scan selects the declared files within the package, the Cargo workspace root or `OUT_DIR`, along with needed externs and sysroot files.

Gust removes the incremental directory option for eligible distributed jobs when Cargo enabled it through a profile. Set `CARGO_INCREMENTAL=1` to keep those jobs local and incremental. A local fallback uses the original invocation. Adjust `GUST_RUST_SCAN_JOBS` and `GUST_RUST_LOCAL_JOBS` independently. Build scripts execute under Cargo on the client.

Use `--trace` to see the worker for each remote job and the reason a job runs locally. Crates can use compatible proc macros linked on either the client or a worker. The worker receives the macro libraries, the package files and the workspace manifest. Use `GUST_RUST_LOCAL_PACKAGES` for packages whose macros rely on extra files or inherited environment variables.

Supported executables, build scripts and proc-macro libraries link on a worker using the client's GNU driver, startup files, libraries and selected linker. When the Rust toolchain selects its bundled LLD, Gust includes `rust-lld` and its `gcc-ld` wrapper by content hash. Other self-contained link components and links with unverified inputs run locally. So do links through clang, because its own libraries would be a large upload. Libraries still compile on workers in that case.

Gust stores the results of workers and those of [libraries your machine compiled](../designs/rust-workers.md#results-from-the-client). A clean build of the same sources then takes [a second instead of half a minute](../reports/rust-rebuilds.md) for 32 crates.

Rust jobs can transfer files over as many as four simultaneous Sortie connections to the same worker. Gust reuses idle connections, and all connections share the same cache and compiler slots. A failed Sortie connection affects its own jobs. See [the worker settings](../contracts/configuration.md#environment-variables).

Direct Rust events identify the command as `rustc`. JSON events record planning and probe time, the client scheduling delay, worker queue, staging and compiler time, and send and receive time. `sent_bytes` and `received_bytes` count uncompressed action files. `wire_sent_bytes` and `wire_received_bytes` count stream bytes including control messages and compressed files, before SSH overhead. `connect_ms`, `tool_setup_ms`, `tool_sent_bytes` and `tool_wire_sent_bytes` describe the separate connection and runtime setup. A verified runtime already on a worker yields zero `tool_sent_bytes`.

A Rust compiler or linker that encounters an unsupported CPU instruction on a worker triggers a `warning` once per build. The failed action runs locally. See [CPU compatibility troubleshooting](troubleshooting.md#a-rust-worker-cpu-lacks-an-instruction).

Incremental Rust compilations cannot use the sccache result cache. Gust sets `CARGO_INCREMENTAL=0` only when it detects no explicit incremental setting. An explicit `CARGO_INCREMENTAL=1` disables automatic sccache selection because sccache 0.19.0 rejects even the compiler version probe in that environment.

Gust leaves Cargo in control if it finds an existing compiler or workspace wrapper, including an empty `RUSTC_WRAPPER`. It defers to Cargo for `--config`, `-C`, configuration includes, unreadable config files and config-level overrides of `CARGO_INCREMENTAL`. A trace confirms wrapper selection. Use the wrapper's statistics to confirm a cache hit.

If sccache is already your preferred wrapper, select it explicitly to use it directly.

```sh
RUSTC_WRAPPER=sccache gust cargo build
```

### Try the Rust example

From the Gust checkout on Linux, with Gust, Cargo, rustc and sccache (tested with 0.19.0) on your PATH, build [the compass example](../../examples/rust). The four binaries share a library and have no external dependencies. sccache can reuse the library compilation. Cargo still links the binaries on each clean build.

The subshell gives sccache a fresh local cache and its own Unix socket. Run both builds in the same directory and clean Cargo's outputs before each build so Cargo invokes rustc again. Look for a Rust cache miss after the first build and a `Cache hits (Rust)` count above zero after the second.

```sh
(
    set -e
    cd examples/rust
    cache=$(mktemp -d)
    export SCCACHE_DIR="$cache/cache"
    export SCCACHE_SERVER_UDS="$cache/socket"
    sccache --start-server
    trap 'sccache --stop-server >/dev/null; rm -rf "$cache"' EXIT
    cargo clean --offline
    gust --trace cargo build --locked --offline
    sccache --show-stats
    cargo clean --offline
    gust --trace cargo build --locked --offline
    sccache --show-stats
    ./target/debug/north
)
```

## Keep builds local

Use `--local` to skip automatic distcc and sccache selection. Gust allows local ccache with its prefixes and remote storage disabled.

```sh
gust --local make
```

Use `--no-cache` to skip automatic wrapping. Both options preserve wrappers the project or user already configured.

```sh
gust --no-cache cargo build
```

## Verify the integration

From the Gust checkout, run the offline smoke tests with recording wrappers. They need Make, Ninja, CMake, C and C++ compilers, Cargo and rustc. They check real objects, recursive Make, a plain CMake rebuild, explicit launchers, Cargo with and without incremental compilation and direct compiler invocations. A recording stub fails the check if these projects invoke an external Zig compiler, even when a build ignores its failure.

```sh
make traditional-smoke
```

Use Zig 0.17.1 to build the embedded shim. Verify the native entry points, argument boundaries, environment, status, fallback and identity of the selected route.

```sh
GUST_BUILD_SHIM=on make build
make shimcheck
scripts/traditional-smoke.sh --require-shim
```

With ccache, distcc and sccache installed, verify actual cache hits using temporary cache directories, localhost-only distcc and a private sccache Unix socket. The Rust check builds the compass example twice and verifies the programs and the Rust hit count. All modes run [headlessly](headless.md).

```sh
scripts/traditional-smoke.sh --installed --require-shim
```

Source builds without a native payload retain shell wrappers for Make, Ninja and CMake and use the Go paths for Cargo. Omit `--require-shim` to verify those routes.
