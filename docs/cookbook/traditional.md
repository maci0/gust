---
kind: cookbook
topic: C, C++ and Rust compiler wrappers
audience: users, operators, contributors
---

# Use existing compiler wrappers

Gust runs Make, Ninja, CMake, and Cargo locally: Go selects the backend once, and the embedded Zig shim handles compiler calls, restores `PATH`, and `exec`s the chosen tool (requires native C/C++/Rust compilers, no Zig install for release binaries). Installed tools keep their caches and settings. See [fleet.md](fleet.md) for Zig, [workers below](#workers-for-c-and-c), [distcc.md](distcc.md), and [delegation.md](../reports/delegation.md) for measurements.

## Rebrew

Prefix an installed Rebrew command with Gust.

```sh
gust rebrew --version
```

Rebrew retains control of its graph, CMake toolchain, warm sessions and selected Wine, Wibo or Zine runner. The default route delegates the whole invocation. Use `gust --trace rebrew …` to see the route.

The experimental worker route requires the cooperative Rebrew hook and matching Wine and MSVC images on each enrolled machine. Enable it for a single build with `GUST_REBREW=sortie`, or set `"rebrew": true` in the trusted [worker configuration](../contracts/configuration.md#worker-file) to keep using ordinary `gust rebrew` commands. Rebrew can still compile locally when a request or worker result cannot be verified. The worker needs Python 3.15, a C compiler, `pkg-config`, json-c development files and working user namespaces. The [worker setup and benchmark tools](../reports/rebrew.md#sortie-comparison-procedure) verify the artifacts and the selected worker route.

Gust passes the socket to CMake and its children. The [upstream loopback check](../reports/rebrew.md#upstream-action-loopback) covers staged Verify compiles and native CMake actions with matching draft Rebrew builds. Stock Rebrew 6.195.0 lacks this interface. Keep Wine checks on workers or CI, off developer desktops.

The experimental Verify benchmark used the [Rebrew guest-root opt-in](https://github.com/maci0/rebrew/pull/151) in the project's existing `[compiler]` table to match sandbox path spellings without moving the checkout.

```toml
[compiler]
execution_backend = "unshare"
gust_guest_root = true
```

Once the worker and project options are set, run the usual command.

```sh
gust rebrew verify --all-targets -j80
```

See the [Guild full-verify preflight and pinned CLI checks](../reports/rebrew.md) for scope, runner requirements and ancillary object measurements.

## Make and Ninja

```sh
gust --trace make -j4
gust --trace ninja -C build
```

Gust prepends temporary aliases for installed `cc`, `c++`, `gcc`, `g++`, `clang`, and `clang++` while preserving Make args, variables and recursive jobservers. GCC workers also alias the [supported cross drivers](#workers-for-c-and-c). Absolute compiler paths and other unaliased names bypass aliases. Plain `cmake` inside Make receives the original `PATH` so generated trees do not capture temporary aliases.

All six driver names also work directly after `gust`:

```sh
printf 'int answer(void) { return 42; }\n' | gust --trace cc -x c -c -o /dev/null -
```

## Shells

Wrap interactive or scripted shells (`sh`, `bash`, `zsh`, `dash`, `fish`, or any shell in `/etc/shells`):

```sh
gust bash
gust --trace zsh -c 'make -j4'
```

Prepends a temporary shim dir for only installed supported tools (or `GUST_ZIG` for `zig`), leaves other commands untouched, forwards args/streams/signals/exit codes, and cleans up on exit. Wrapped build tools strip that dir from child envs so nested builds and CMake do not depend on it. Use `--no-cache` to disable shims.

## CMake

Configure and build through Gust (CMake 3.17+; existing trees without a launcher need one reconfiguration):

```sh
gust cmake -S . -B build -G Ninja
gust --trace cmake --build build
```

Configuration supplies C/C++ compiler-launcher defaults persisting a cache-backed launcher beside Gust's shim (outside Gust, it invokes the original compiler directly; if the cache is deleted, reconfigure in a fresh build dir). Explicit launcher env vars/CLI args (even empty) and plain `set(CMAKE_C_COMPILER_LAUNCHER ...)` win. Gust scans top-level and literal local `.cmake` includes (capped at 64 files / 1 MiB; beyond that, sets launcher only if workers are enrolled) and respects cached launcher settings.

## Gust inside Gust

Nested calls (`gust make CC='gust cc'`, `MAKE='gust make'`, recipes, `CC='gust cc' cmake`) inherit the outer build's workers, local slots, and sessions; inner `--local`/`--no-cache` apply only to that inner call. If an earlier `cc` (or other tool) on `PATH` points to Gust, Gust skips to the next executable; undetectable wrapper loops abort after 40 levels.

## Workers for C and C++

To verify one to four trusted, enrolled Sortie workers on Linux x86-64, install GCC, G++, Make and jq. Run this check in the background. It uses the saved worker file and overrides the route and slot counts for the fixture.

```sh
make build
scripts/headless.sh bash scripts/cppcheck/live.sh --live bin/gust
```

The check compares 24 objects and 24 dependency files with plain Make on each build. Default Make and a shell build after a header edit must use every worker. A clean replay must hit the client cache for every source. Output columns give the worker, action count, bytes sent and bytes received for the actions. The offline nested suite reports `SKIP` for three cases if ccache is missing.

On Linux x86-64, automatic cross aliases cover `gcc` and `g++` prefixed by `aarch64-linux-gnu-` or `mipsel-linux-gnu-`. The compiler must report the matching target. The tested layout uses drivers in `/usr/bin`, frontends in `/usr/lib/gcc`, and binutils in the corresponding target's `bin` directory under `/usr` or with the same prefix in `/usr/bin`. Unverified layouts such as `/usr/lib/gcc-cross`, bare assembler lookups and native CPU settings stay with the original compiler. Only AArch64 accepts `-Wa,-march=armv8.5-a`.

To compare 12 C and 12 C++ objects and their depfiles using an isolated local worker, install the matching cross drivers, binutils, Bubblewrap, GNU readelf, Make and jq. The fixture checks ELF class, byte order, machine, replay and header invalidation without running target code. Substitute `aarch64-linux-gnu` for a matching installation with target C headers. Use `--live-cross` in place of `--offline-cross` for enrolled workers.

```sh
make build
scripts/headless.sh bash scripts/cppcheck/live.sh --offline-cross bin/gust mipsel-linux-gnu
```

Check the installed compiler and header invalidation locally. The test-only setting `GUST_TEST_CROSS_GCC=1` makes a missing or unsupported compiler fail the check.

```sh
scripts/headless.sh env GUST_TEST_CROSS_GCC=1 go test -count=1 ./internal/cppcompile -run '^TestInstalledAArch64GCC$'
```

With enrolled workers, the cross variant compares 12 AArch64 objects and their depfiles with plain Make and applies the same worker and cache checks. See the [Linux Kbuild comparison](../reports/wire.md#aarch64-kernel-cross-build).

```sh
scripts/headless.sh bash scripts/cppcheck/live.sh --live-cross bin/gust
```

With [enrolled workers](sortie.md), `gust make`, `gust ninja`, `gust cmake`, and `gust makepkg` can compile GCC and Clang C/C++ jobs on Linux x86-64 workers with [Bubblewrap](https://github.com/containers/bubblewrap). Gust ships the client's compiler by content.

```sh
gust cmake -S . -B build -G Ninja
gust cmake --build build --parallel 48
```

Your machine compiles first and workers take the overflow. Ordinary top-level Make and supported CMake builds use the configured worker capacity when parallelism is left at its default. For other invocation styles, choose enough jobs for both the client and workers. `GUST_ROUTE=remote` offers every eligible job to workers first.

Kept local (with trace reason):
- links, archives, generated code, configure probes
- PCH creation and Clang PCH consumers (GCC consumers compile from header text on workers)
- profiling, coverage, plugins, `-save-temps`, and extra-file flags
- `__DATE__`/`__TIME__` without `SOURCE_DATE_EPOCH`, or `__TIMESTAMP__`
- unenumerable inputs (`.incbin`/`.include`, complex `__has_include`)
- non-default GCC `PATH` assemblers and external Clang assemblers
- unverified targets, localized diagnostics and CMake assembler files

Worker failures fall back locally. Project-invoked `ccache` keeps its cache while Gust compiles misses. Configured `distcc` hosts or `CCACHE_PREFIX` disable this route. If a worker CPU lacks instructions used by the client's GCC binary, Gust warns once and compiles locally.

### Clang workers

Keep a project's existing Clang selection. With Linux x86-64 clients and workers, system `clang` and `clang++` can distribute single-source C, C++ and preprocessed assembly compiles. A standalone `gust clang` or `gust clang++` invocation normally fits one local slot and uses [wrapper selection](#c-and-c-backend-selection). With enrolled workers, `GUST_ROUTE=remote` also offers direct eligible compiles to workers.

Gust checks the driver's dry run in the worker sandbox, including its target, resource directory and system include paths. Native x86-64 and explicit x86-64 or AArch64 Linux GNU targets accept `--target=` or `-target` and project `--sysroot` settings. Clang configs, modules, native CPU flags and uncertain options stay local. Check `command` equal to `clang` in JSON traces for both drivers.

Linux Kbuild can repeat the same target. Its `-m16` assembly route requires `--target=x86_64-linux-gnu` and matching i386 code16 stages. The offline check compares a real-mode object with plain Clang and inspects its ELF machine.

Without `SOURCE_DATE_EPOCH`, Clang's private dependency scan treats clock expansion as an error, including token-pasted names. Suppressed diagnostics and `-Wp,-D` definitions cannot hide the tested clock uses. The original compile keeps all warning settings. Invalid epochs stay local.

Compare [the fixture](../reports/cpp-workers.md#clang-objects-and-dependency-files) against plain Make. It needs Clang, C++ system headers, Make, GNU time, readelf, jq and Bubblewrap. Run the offline variant first. It also needs CMake and Ninja, and checks split debug outputs, warnings, compiler errors, missing headers, unsupported options and worker loss.

```sh
make build
scripts/headless.sh bash scripts/cppcheck/clang.sh --offline bin/gust
```

The live variant requires one to four trusted, enrolled Sortie workers. It sends synthetic inputs and the verified compiler. Both variants compare 19 objects and depfiles before and after a header edit, require all workers to compile and check 19 client hits on replay. Columns show total actions, counts per worker, action wire bytes in both directions and outgoing toolchain bytes.

```sh
scripts/headless.sh bash scripts/cppcheck/clang.sh --live bin/gust
```

To exercise the sandbox in a Go coverage run, include the installed Clang++ fixture. It stages the compiler and its runtime in a temporary store.

```sh
GUST_TEST_CLANG=1 make coverage
```

## Arch Linux packages

```sh
gust makepkg -s
```

Preserves `makepkg` output, prompts, exit status, and settings, intercepting named compilers and CMake while deferring to `BUILDENV` `ccache`/`distcc`. Fakeroot steps (e.g., `package()`) and Rust crates stay local. (None of the [tested packages](../reports/cpp-workers.md) embed the temporary compiler path.)

## C and C++ backend selection

Without workers (or below local CPU count), first matching row wins:

| Installed tools & settings | Automatic route |
| --- | --- |
| `ccache` + `distcc` (hosts or Sortie enabled) | `ccache` with `CCACHE_PREFIX=distcc` on misses |
| `ccache` | `ccache` (preserving existing `CCACHE_PREFIX`) |
| `distcc` (hosts or Sortie enabled) | `distcc` |
| `sccache` | `sccache` |
| None | Original compiler |

Explicit `CCACHE_PREFIX` (even empty) overrides automatic prefixing; explicit `CCACHE_DISABLE` skips auto-caching. Gust sets `CCACHE_PATH` from the original `PATH` when unset. Enroll only trusted `distcc` hosts with matching compilers; Gust never opens a `distccd` listener.

## Fil-C

After running the [Fil-C distribution's setup](https://fil-c.org/) in its own directory, add its drivers to this shell.

```sh
export PATH="$PWD/build/bin:$PATH"
```

In your project, use the original compiler command with a Gust prefix. The package's `clang` and `clang++` spellings also work.

```sh
gust --trace filcc -O2 -MD -c main.c -o main.o
```

For a Make project using Fil-C, keep its normal driver selection.

```sh
gust --trace=json make CC=filcc CXX=fil++ -j2
```

Gust recognizes the [0.687 Linux x86-64 musl archive](../research/filc.md). Use the unpacked `build/bin` directly. Eligible native C and C++ object compilations use the verified local store even without workers. With enrolled workers, Gust can transfer the compiler, runtime and selected headers by hash. A direct compile on a quiet client normally stays local. Look for `command` equal to `filc` and a `remote` event with the expected worker, or `hit` for replay.

Custom targets, sysroots, LTO, split DWARF, assembly, unrecognized packages and links run locally with the original driver. `--local` disables distribution. `--no-cache` bypasses reuse. Fil-C 0.687 can produce different machine code on repeated plain compilations of the same source. A cache hit restores the earlier bytes. See [reproducibility limits](reproducible-builds.md#known-upstream-compiler-limitations).

### Verify Fil-C

On Linux x86-64, obtain the official [Fil-C](https://github.com/pizlonator/fil-c/releases/tag/v0.687) and [zlib](https://zlib.net/) archives from the Gust checkout.

```sh
mkdir -p .scratch
curl -qfsSL --max-time 120 https://github.com/pizlonator/fil-c/releases/download/v0.687/filc-0.687-linux-x86_64.tar.xz -o .scratch/filc-0.687-linux-x86_64.tar.xz
curl -qfsSL --max-time 60 https://zlib.net/zlib-1.4.tar.gz -o .scratch/zlib-1.4.tar.gz
```

The check requires patchelf, Bubblewrap, jq, GNU time and binutils. It verifies SHA-256 before extracting into a temporary directory. Use `FILC_ARCHIVE` and `ZLIB_ARCHIVE` for existing copies. It sets up a local stand-in worker, checks the C and C++ aliases, compares diagnostics and bytes across header and runtime edits, simulates worker failure, and runs the [stock zlib static build and tests](../reports/filc.md#zlib-14-on-an-offline-worker).

```sh
make filccheck
```

To check placement on up to four explicitly allocated, enrolled `gust-*` workers, run the opt-in live check with the same archive. It prepares a temporary compiler and generated inputs in a neutral directory. The worker's tool cache stays intact. All 16 compilations must run across the enrolled list before and after a header edit, with byte-identical objects and dependency files. The intervening rebuild must hit the client 16 times.

```sh
scripts/headless.sh bash scripts/cppcheck/filc-live.sh --live bin/gust .scratch/filc-0.687-linux-x86_64.tar.xz
```

## Cosmopolitan (`cosmocc`)

[Cosmopolitan](https://github.com/jart/cosmopolitan) fat `cosmocc -c` outputs both `foo.o` (x86_64) and `.aarch64/foo.o` (aarch64), and `cosmocc -M` undefines arch macros, so `ccache` breaks linking on hits. Gust caches all eight drivers (`cosmocc`, `cosmoc++`, `unknown-unknown-cosmo-cc/c++`, `x86_64-unknown-cosmo-cc/c++`, `aarch64-unknown-cosmo-cc/c++`) directly in its local cache (never routing through `ccache`), on CLI and inside Make/Ninja/CMake:

```sh
gust --trace cosmocc -O2 -c -o main.o main.c
gust --trace make -j4
```

Fat compiles probe x86_64 and aarch64 headers in parallel, fingerprint toolchain binaries, key on `MODE`, `COSMOS`, flags, and inputs, and restore both arch objects and `-MD`/`-MMD` depfiles together. Linking, non-compile modes, clock macros, and errors pass through. Try [examples/cosmopolitan](../../examples/cosmopolitan) or run `make cosmocheck`.

## Cargo and rustc

```sh
gust --trace cargo build
gust --trace cargo build -j 32
```

Uses installed `sccache` locally (and for direct `gust rustc`), or overflows to Linux x86-64 Bubblewrap workers when `-j` exceeds local CPUs (`GUST_ROUTE=remote` forces remote; see [rust-routing.md](../reports/rust-routing.md)). Gust sets `RUSTC_WRAPPER` to the shim's Rust entry point.

Gust fingerprints `rustc`, its runtime, and sysroot, uploading the runtime by hash once per worker. Dependency scans gather declared package/workspace/`OUT_DIR` files, externs, and sysroot files. Incremental dirs from profiles are stripped on distributed jobs (`CARGO_INCREMENTAL=1` keeps jobs local/incremental). Tune `GUST_RUST_SCAN_JOBS`, `GUST_RUST_LOCAL_JOBS`, and `GUST_RUST_LOCAL_PACKAGES` (for macros needing extra files or inherited env); build scripts run locally under Cargo.

Workers link supported executables, build scripts, and proc macros using the client's GNU driver, startup files, libraries, and linker (including hashed `rust-lld`/`gcc-ld` when bundled LLD is selected); Clang and unsupported links stay local while libraries still distribute. Local library compiles also cache ([rust-workers.md](../designs/rust-workers.md#results-from-the-client)), cutting 32-crate clean rebuilds to [0.8 s vs 32 s](../reports/rust-rebuilds.md).

Up to four on-demand Sortie connections per worker transfer files concurrently (sharing cache and compile slots; see [configuration.md](../contracts/configuration.md#environment-variables)). JSON `rustc` events log scan, queue, staging, compile, transfer, uncompressed (`sent_bytes`/`received_bytes`) and stream (`wire_sent_bytes`/`wire_received_bytes`) bytes, plus `connect_ms`, `tool_setup_ms`, `tool_sent_bytes` (`0` on worker runtime hit), and `tool_wire_sent_bytes`. Illegal-instruction failures warn once and fall back locally ([troubleshooting](troubleshooting.md#a-rust-worker-cpu-lacks-an-instruction)).

Gust sets `CARGO_INCREMENTAL=0` only when unset (`CARGO_INCREMENTAL=1` disables `sccache` since `sccache` 0.19.0 fails version probes). Existing `RUSTC_WRAPPER` (even empty), `--config`, `-C`, config includes, unreadable configs, and config-level `CARGO_INCREMENTAL` overrides leave Cargo in control. Select `sccache` explicitly with `RUSTC_WRAPPER=sccache gust cargo build`.

### Try the Rust example

Build [examples/rust](../../examples/rust) twice with isolated `sccache` (tested on 0.19.0) and check `Cache hits (Rust)` > 0 on the second run:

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

`--local` skips automatic `distcc`/`sccache` (allowing local-only `ccache`); `--no-cache` skips automatic wrapping. Both preserve explicit user/project wrappers:

```sh
gust --local make
gust --no-cache cargo build
```

## Verify the integration

Offline recording-wrapper smoke tests (requires Make, Ninja, CMake, C/C++, Cargo, `rustc`; fails if any project invokes external `zig`):

```sh
make traditional-smoke
```

Build and test embedded Zig shim (Zig 0.17.1):

```sh
GUST_BUILD_SHIM=on make build
make shimcheck
scripts/traditional-smoke.sh --require-shim
```

Verify real `ccache`/`distcc`/`sccache` hits [headlessly](headless.md) (omit `--require-shim` to test shell/Go fallback paths):

```sh
scripts/traditional-smoke.sh --installed --require-shim
```
