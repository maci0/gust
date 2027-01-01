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

Gust prepends temporary aliases for installed `cc`, `c++`, `gcc`, `g++`, `clang`, and `clang++` while preserving Make args, variables, and recursive jobservers. Native GCC workers also alias `aarch64-linux-gnu-gcc`. Absolute compiler paths and other unaliased names bypass aliases. Plain `cmake` inside Make receives the original `PATH` so generated trees do not capture temporary aliases.

All six driver names also work directly after `gust`:

```sh
printf 'int answer(void) { return 42; }\n' | gust --trace cc -x c -c -o /dev/null -
```

## Native links

Gust preserves the project linker by default. On Linux x86-64 or AArch64, opt into a local linker for eligible GCC and Clang executable or shared-library links. The linker must be installed on an absolute `PATH` entry. No worker needs it.

Try the first verified candidate in the order mold, LLD, Wild. Check the [linker trace](../contracts/cli.md) for the choice and any retry.

```sh
GUST_LINKER=auto gust --trace make -j4
```

For CMake 3.21+ with Ninja or Makefiles, opt in at initial configuration and at build time. CMake caches separate C and C++ linker launchers. Existing project or user settings take precedence.

```sh
GUST_LINKER=lld gust cmake -S . -B build-fast
GUST_LINKER=lld gust --trace cmake --build build-fast
```

CMake 3.27+ can request [linker-generated dependency files](https://cmake.org/cmake/help/latest/variable/CMAKE_LINK_DEPENDS_USE_LINKER.html). Gust keeps the original linker for `--dependency-file` because LLD and mold rewrote system paths and Wild converted relative input names to absolute paths in a GCC test. The trace reports `preserve linker dependency file`. Projects that use CMake's own dependency tracking can take the accelerated path.

Direct compiler commands and bare Make or Ninja driver calls use the same policy. `GUST_LINKER=default` or `--no-cache` preserves the original route. Setting `mold`, `lld` or `wild` requests that linker only. On eligible links, a missing candidate or failed C or C++ smoke probe gives a diagnostic and status 2. `auto` tries the next candidate and eventually keeps the project linker. Changing this setting does not force a build system to relink up-to-date outputs.

Explicit linker selections, driver wrappers, cross targets, LTO, linker scripts, stdin, unsupported options and non-link steps keep the project route. Gust checks direct ELF inputs and ordinary archives, including named libraries under `-L` or `LIBRARY_PATH`, for foreign objects and GCC or LLVM LTO sections. Thin archives stay with the project driver. Wild skips explicit libraries and repeated object paths. Mold skips `--gc-sections`. See [compatibility findings](../research/cpp-and-linkers.md#native-link-selection).

If an attempted link fails, Gust retries the original driver once unless interrupted. A successful retry warns. If both fail, the original diagnostics and status win.

After the LTO checks in `ddc5648`, four rotating rounds on Linux x86-64 gave these median times for a native C++ link with 512 extra debug objects. The baseline ran the driver directly with GNU ld 2.47. Accelerated runs included Gust. The fixture verified ELF metadata, symbols, execution and the constructor count.

| Driver | Plain | LLD 23.1.7 | mold 3.0.0 | Wild 0.11.0 |
| --- | ---: | ---: | ---: | ---: |
| G++ 16.2.1 | 204.0 ms | 68.4 ms | 58.8 ms | 37.3 ms |
| Clang++ 23.1.7 | 206.6 ms | 86.8 ms | 81.8 ms | 56.8 ms |

The best ratio was 5.47×. G++ peak RSS fell from 79,688 to 15,778 KiB with Wild, about 80%. Neither reaches the 10,000× or 99% target. These are links of precompiled objects. A fresh compile still runs the compiler, and cache hits still validate inputs and restore verified outputs.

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

The verified Linux x86-64 layout uses `/usr/bin/aarch64-linux-gnu-gcc`, its frontend under `/usr/lib/gcc`, and cross binutils under `/usr/aarch64-linux-gnu/bin`. Unverified layouts such as `/usr/lib/gcc-cross`, bare assembler lookups and native CPU settings stay with the original compiler. Gust accepts `-Wa,-march=armv8.5-a` only for the cross target. Other prefixed drivers, including `aarch64-linux-gnu-g++`, have no automatic alias.

Check the installed compiler and header invalidation locally. The test-only setting `GUST_TEST_CROSS_GCC=1` makes a missing or unsupported compiler fail the check.

```sh
scripts/headless.sh env GUST_TEST_CROSS_GCC=1 go test -count=1 ./internal/cppcompile -run '^TestInstalledAArch64GCC$'
```

With enrolled workers, the cross variant compares 12 AArch64 objects and their depfiles with plain Make and applies the same worker and cache checks. See the [Linux Kbuild comparison](../reports/wire.md#aarch64-kernel-cross-build).

```sh
scripts/headless.sh bash scripts/cppcheck/live.sh --live-cross bin/gust
```

With [enrolled workers](sortie.md), `gust make`, `gust ninja`, `gust cmake`, and `gust makepkg` compile GCC C/C++ jobs remotely on Linux x86-64 workers with [Bubblewrap](https://github.com/containers/bubblewrap) (no remote compiler needed; Gust ships client GCC once):

```sh
gust cmake -S . -B build -G Ninja
gust cmake --build build --parallel 48
```

Your machine compiles first and workers take the overflow. Ordinary top-level Make and supported CMake builds use the configured worker capacity when parallelism is left at its default. For other invocation styles, choose enough jobs for both the client and workers. `GUST_ROUTE=remote` offers every eligible job to workers first.

Kept local (with trace reason):
- links, archives, generated code, configure probes
- PCH creation (consumers compile from PCH text on workers)
- profiling, coverage, plugins, `-save-temps`, and extra-file flags
- `__DATE__`/`__TIME__` without `SOURCE_DATE_EPOCH`, or `__TIMESTAMP__`
- unenumerable inputs (`.incbin`/`.include`, complex `__has_include`)
- non-default `PATH` assemblers
- Clang, cross compilers other than `aarch64-linux-gnu-gcc`, localized diagnostics, and CMake assembler files

Worker failures fall back locally. Project-invoked `ccache` keeps its cache while Gust compiles misses; configured `distcc` hosts or `CCACHE_PREFIX` disable this route. If a worker CPU lacks instructions used by the client's GCC binary, Gust warns once and compiles locally.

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

Cargo uses installed `sccache` locally, as does direct `gust rustc`. Without sccache, Linux x86-64 Cargo builds use Gust's verified cache for nonincremental libraries even without workers. Local links and macro consumers stay with rustc. To check reuse, run `gust --trace=json cargo build --release` twice with a clean target directory and look for `rustc` hits.

Gust sets `RUSTC_WRAPPER` to the shim's Rust entry point. Jobs overflow to Linux x86-64 Bubblewrap workers when `-j` exceeds client slots. `GUST_ROUTE=remote` forces remote attempts. See [routing measurements](../reports/rust-routing.md).

Gust fingerprints `rustc`, its runtime, and sysroot, uploading the runtime by hash once per worker. Dependency scans gather declared package/workspace/`OUT_DIR` files, externs, and sysroot files. Incremental dirs from profiles are stripped on distributed jobs (`CARGO_INCREMENTAL=1` keeps jobs local/incremental). Tune `GUST_RUST_SCAN_JOBS`, `GUST_RUST_LOCAL_JOBS`, and `GUST_RUST_LOCAL_PACKAGES` (for macros needing extra files or inherited env); build scripts run locally under Cargo.

Workers link supported executables, build scripts, and proc macros using the client's GNU driver, startup files, libraries, and linker (including hashed `rust-lld`/`gcc-ld` when bundled LLD is selected); Clang and unsupported links stay local while libraries still distribute. Local library compiles also cache ([rust-workers.md](../designs/rust-workers.md#results-from-the-client)), cutting 32-crate clean rebuilds to [0.8 s vs 32 s](../reports/rust-rebuilds.md).

Up to four on-demand Sortie connections per worker transfer files concurrently, sharing cache and [compile slots](../contracts/configuration.md#environment-variables). JSON `rustc` events log scan, queue, staging, compile, transfer, uncompressed (`sent_bytes`/`received_bytes`) and stream (`wire_sent_bytes`/`wire_received_bytes`) bytes, plus `connect_ms`, `tool_setup_ms`, `tool_sent_bytes` and `tool_wire_sent_bytes`. Setup includes the runtime and selected sysroot files. A warm runtime can still need new standard libraries. Illegal-instruction failures warn once and fall back locally ([troubleshooting](troubleshooting.md#a-rust-worker-cpu-lacks-an-instruction)).

Only the automatic sccache route sets `CARGO_INCREMENTAL=0`, and only when unset. `CARGO_INCREMENTAL=1` disables automatic sccache since 0.19.0 fails version probes. Existing `RUSTC_WRAPPER` (even empty), `--config`, `-C`, config includes, unreadable configs, and config-level `CARGO_INCREMENTAL` overrides leave Cargo in control. Select `sccache` explicitly with `RUSTC_WRAPPER=sccache gust cargo build`.

### Local Rust linker selection

On Linux x86-64 with native GNU Rust, request a verified local linker for an ordinary Cargo program or direct rustc binary build.

```sh
GUST_LINKER=auto gust --trace=json cargo build
```

`auto` tries LLD, mold and Wild in order. Rust 1.90 and later normally use LLD already. The [measured sample](../reports/rust-links.md) was fastest with Gust's default settings. Unset `GUST_LINKER` or use `default` to preserve the existing route.

Changing the preference takes effect on the next actual link. Cargo resolves its configuration first. Explicit wrappers, `-Clinker`, link arguments, foreign targets, LTO, libraries and unsupported driver options bypass selection. Eligible binaries stay local even with workers enrolled. Only rustc sees the temporary driver directory in `PATH`. Keep the default if a program embeds that variable.

Look for a `linker` event with reason `selected` and check for a later retry. Gust reports these traces after the command, outside rustc diagnostics. Wild with external libraries stays on the project linker. A staged output with unverifiable runtime requirements retries the original driver, as does an unsuccessful candidate unless interrupted. A missing explicitly requested linker fails an eligible link through rustc.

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
