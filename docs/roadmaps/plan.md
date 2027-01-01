---
kind: roadmap
topic: build acceleration
audience: users, contributors
---

# Gust implementation plan

Gust (**Give Us Spare Threads**) turns [the brief](../brief.md) into ordered tasks with acceptance checks. Prefix builds with `gust` while preserving build graph, compiler, linker, targets, flags, exit status, diagnostics, and tests; cache locally, distribute independent misses to trusted Sortie workers with local fallback, and remain useful with zero workers. **Zig first.**

## Milestones

Target releases in priority order (push tested work immediately; intermediate releases allowed):

| Release | Scope | Tasks | Design | Done when |
| --- | --- | --- | --- | --- |
| **0.6.0** Everyday use | Update, doctor, cache care, completion, kept sessions, auto routing | **Self-describing command line**, **Operational path**, **Install and update**, **Human and agent experience**, **Release checks**, **Local and remote scheduling** | [CLI](../designs/cli.md) · [Scheduling](../designs/scheduling.md) · [Sessions](../designs/sessions.md) · [Install](../designs/install.md) | Fresh user installs, builds, connects workers, and updates using README alone |
| **0.7.0** Less overhead | Faster warm startup, smaller transfers, multi-job workers | **Efficient transfers and routing**, **Parallel worker streams**, **Zig startup**, **Hot cache**, **Coordinator overhead** | [Zig workers](../designs/zig-workers.md) · [Worker slots](../designs/worker-slots.md) · [Hot path](../designs/hot-path.md) | Warm builds use less time and CPU than 0.6.0 |
| **0.8.0** C code in Zig | Cache Zig projects with C code and system libs | **Zig with C sources**, **Zig with system libraries** | [C code](../designs/zig-c-code.md) | Public C-using Zig packages restore byte-for-byte; `ccodecheck` matches compiler reads |
| **0.9.0** C/C++ workers | GCC workers, Cosmopolitan cache, delta transfers, reproducible builds | **Direct C and C++ workers**, **Arch Linux packages**, **Efficient transfers and routing**, **Reproducible builds** | [C/C++ workers](../designs/cpp-workers.md) · [Cosmopolitan](../designs/cosmopolitan.md) | Worker objects match local builds; edits invalidate; `reprocheck` passes |
| **0.10.0** Larger Zig | Coverage harness, remaining fallbacks, scale, resource evidence | **Project coverage**, **Go 1.27**, **SIMD**, **Resource evidence**, **Worker cache care**, **Reproducible releases**, **Reproducible builds**, **Large fleets**, **Providers** | [Zig workers](../designs/zig-workers.md) · [Large fleets](../designs/large-fleets.md) · [Providers](../designs/providers.md) · [Project coverage](../designs/project-coverage.md) | Generated project passes on both Zig versions with fixed coverage and published resource numbers |
| **0.11.0** Faster links | Opt-in fast native linking for C/C++/Rust | **Faster C and C++ linking** | [Linking](../designs/linking.md) | Linked programs pass behavior and symbol checks for all supported linkers |
| **0.12.0** More C/C++ | Clang, cross compilers, kernel builds on workers | **Direct C and C++ workers**, **Linux kernel builds**, **Cross-compiling C and C++** | [C/C++ workers](../designs/cpp-workers.md) | Remote objects match local across header/flag/target matrix; kernel builds with GCC and LLVM |
| **0.13.0** Rust workers | Full Cargo worker distribution | **Direct Rust workers**, **Procedural macros and Rust links**, **Large Cargo workspaces**, **Parallel Rust transfers** | [Rust workers](../designs/rust-workers.md) | Multi-crate workspace matches plain Cargo across edits, errors, and worker loss |
| **0.14.0** More compilers | Go, C3, Fil-C, Hare on workers | **Go builds**, **C3 builds**, **Fil-C builds**, **Hare builds** | [C/C++ workers](../designs/cpp-workers.md) | Public project per language matches plain build and distributes |
| **0.15.0** Build tools | Broad `gust TOOL` support | **Build tool support** | [Wrapper guide](../cookbook/traditional.md) | Each tool builds a representative project matching plain outputs and exit codes |
| **1.0.0** Stable | Settled CLI, cache, and wire protocol | **Target projects**, **Linux From Scratch**, **BLFS workstation**, and all above | — | Zero open tasks; full release rehearsal passes on all targets |

### Next steps

- **0.6.0 (done):** unauthenticated `curl` installer & `gust update` (`gh` fallback), `gust schema`/JSON errors/suggestions/`--dry-run`/`version --json`, 4-VM `workers disconnect`, `GUST_ROUTE=auto` + live [routing measurements](../reports/routing.md), per-build shared source hashing, 0.6.0 release + upgrade/rollback check over 0.5.0.
- **0.7.0 (done except resource report → 0.10.0):** Linux startup memoization ([startup.md](../reports/startup.md)), skip unchanged outputs ([outputs.md](../reports/outputs.md)), Linux reflinks, Zig 0.17 `build.zig` cache, auto-routed Rust workers, [warm build report](../reports/warm-builds.md), worker silence timeout ([large-fleets.md](../designs/large-fleets.md)).
- **0.8.0 (done):** Linux client Zig C-source & system-lib caching ([zig-c-code.md](../reports/zig-c-code.md)), local Rust library caching, kept Cargo sessions, Ubuntu/Debian GCC Rust links ([rust-rebuilds.md](../reports/rust-rebuilds.md)).
- **0.9.0 (done):** GCC C/C++ workers ([cpp-workers.md](../reports/cpp-workers.md)), Cosmopolitan caching, delta wire transfers ([wire.md](../reports/wire.md)), CI reproducibility checks, stale-cache audit fixes + tests.
- **0.10.0 (next, Zig first):**
  1. Build generated Zig project + coverage table.
  2. Survey more public Zig projects to rank fallback time (first four [found three gaps](../reports/zig-c-code.md#what-the-public-packages-revealed)).
  3. Distribute explicit-target Zig C-code builds.
  4. Cache Zig 0.17 `translate-c` steps.
  5. Add worker cache limits.

### Risks

| Risk | Mitigation |
| --- | --- |
| Stale cache hit | Complete keys + invalidation tests before shipping |
| Workers slow builds | Local-first scheduling + `--local` escape hatch |
| Runaway test OOM | [Headless resource limits](../cookbook/headless.md#resource-limits) |
| Ephemeral test VMs | Offline protocol suites; nothing durable on workers |
| Breaking Zig protocol | Unknown versions stay uncached until verified |
| Unavailable hosted CI | [Local release process](../../RELEASES.md) runs identical verification |

## Work queue

Run `make plan` at session start, after every checkpoint, and on context resume. Finish code, tests, and docs per task, commit and push, and mark `[x]` only with linked evidence.

### 1. Compiler boundary and correctness

- [x] **Language split**. Universal Zig shim + Go coordinator/worker in one binary (with Go fallback); see [ADR 0001](../decisions/0001-compiler-boundary.md), [ADR 0002](../decisions/0002-implementation.md), and [engines.md](../reports/engines.md).
- [x] **Zig first**. Intercept `gust zig build`, direct compile, test, and run on Zig 0.17.1 and 0.16.0 with local build runner and [verification checks](../cookbook/verification.md).
- [x] **Verified input and output cache**. Key compiler, target, flags, imports, and embeds; verify outputs, reject concurrent edits, pass through unsupported work ([build.md](../architecture/build.md), [fleet.md](../cookbook/fleet.md)).
- [ ] **Project coverage**. [Design](../designs/project-coverage.md): multi-module Zig project with codegen, tests, libs, edits, diagnostics, spaces, concurrency, and foreign object checks comparing plain vs Gust with fixed coverage counts.
- [ ] **Zig with C sources**. [Design](../designs/zig-c-code.md). **Done on Linux clients** ([zig-c-code.md](../reports/zig-c-code.md), [ccodecheck](../../scripts/ccodecheck/main.go)). **Next:** explicit-target [workers](../designs/zig-workers.md#2-c-sources-and-cimport), `translate-c`, and macOS clients.
- [x] **Zig with system libraries**. [Design](../designs/zig-c-code.md): client-only system-lib caching verified by [ccodecheck](../../scripts/ccodecheck/main.go) and [foreign_test.go](../../internal/zig/foreign_test.go) (search paths, linker scripts, negative paths).

### 2. Sortie distribution

- [x] **Enrollment and placement**. Local/SSH [Sortie sessions](../cookbook/sortie.md), persisted enrollment, and 4-VM verification in [fleet.md](../cookbook/fleet.md).
- [x] **Bootstrap**. Pipelined handshake, on-demand compression, and integrity/replacement tests in [transport_test.go](../../internal/fleet/transport_test.go).
- [x] **Cross-build connections**. [Keeper](../designs/sessions.md) cut repeated 4-worker checks from 4.4 to 0.26 s ([sessions.md](../reports/sessions.md), [keep_test.go](../../internal/fleet/keep_test.go)).
- [x] **Local and remote scheduling**. `GUST_ROUTE=auto` local-first overflow + idle overtaking ([scheduling.md](../designs/scheduling.md), [route_test.go](../../internal/fleet/route_test.go), [routing.md](../reports/routing.md), [fleet.md](../cookbook/fleet.md)).
- [ ] **Efficient transfers and routing**. [Design](../designs/hot-path.md#transfers). Eliminate redundant upload/download/compression/verification work with bounded memory, queue cancellation, and fault recovery; measure cold setup, reuse, placement, wire bytes, and misses separately across assigned workers.
- [ ] **Large fleets**. [Design](../designs/large-fleets.md). **Done:** SSH `MaxStartups` retry ([transport.go](../../internal/fleet/transport.go)), O(1) ~6 µs/job scheduler at 1M workers ([schedule.go](../../internal/fleet/schedule.go), [scale_test.go](../../internal/fleet/scale_test.go)), single-SSH gateway [relay](../decisions/0005-relay.md) ([relay.md](../reports/relay.md)), and multi-job [worker sessions](../designs/worker-slots.md). **Next:** relay blob dedup and name ranges.
- [ ] **Providers**. [Design](../designs/providers.md). **Done:** `GUST_PROVIDER` verified with [custom provider](../cookbook/fleet.md#check-other-providers) and Docker containers. **Next:** mixed-provider groups and REAPI prototype.
- [x] **Parallel worker streams**. [worker-slots.md](../designs/worker-slots.md) verified by race tests and [live slot comparison](../cookbook/fleet.md#check-enrolled-sortie-workers).
- [ ] **Operational path**. `gust workers list`/`check`/`disconnect` and `gust doctor` with JSON. **Remaining:** end-to-end fresh install check and clearer post-failure worker state (never manage VM lifecycle during builds).

### 3. Performance and resource use

Stretch targets: **10,000× faster** and **99% fewer resources**. Always specify workload, baseline, and resource; publish regressions too; never weaken verification.

- [ ] **Go 1.27**. [go-1.27.md](../research/go-1.27.md) reviewed; pin, SIMD, and leak checks done. **Remaining:** open items in [go.md](go.md).
- [ ] **Zig startup**. [Design](../designs/hot-path.md). **Done:** parallel CPU query (11.4→8.6 ms warm obj, [native.md](../reports/native.md)), Linux startup memoization + parallel toolchain walk (3.9 ms obj / 8.9 ms graph, [startup.md](../reports/startup.md), [startup_test.go](../../internal/zig/startup_test.go)). **Next:** macOS key.
- [ ] **Hot cache**. [Design](../designs/hot-path.md). **Done:** skip unchanged outputs ([restore.go](../../internal/store/restore.go), [restore_test.go](../../internal/store/restore_test.go)) and Linux reflinks (no hard links into cache). **Next:** re-profile with resource report.
- [x] **SIMD**. ~42× faster AVX2 Zig source scanner with table fallback ([ADR 0004](../decisions/0004-simd-scanner.md), [scanner.md](../reports/scanner.md), [scan_test.go](../../internal/zig/scan_test.go)).
- [ ] **Coordinator overhead**. [Design](../designs/hot-path.md). **Done:** per-build [shared source table](../../internal/zig/shared.go) + [shared_test.go](../../internal/zig/shared_test.go). **Next:** count remaining processes and syscalls.
- [ ] **Resource evidence**. Paired baseline/plain/candidate runs across cold, warm, edit, and distributed builds measuring wall/CPU time, peak RSS, disk I/O, allocs, and wire bytes (sanitized with hardware, versions, sample counts, limits).

### 4. Make, CMake, Ninja, C and C++

- [x] **Transparent delegation**. Auto `ccache`/`sccache`/`distcc` for Make, CMake, Ninja, and direct compilers preserving explicit wrappers ([traditional.md](../cookbook/traditional.md#verify-the-integration), [delegation.md](../reports/delegation.md)).
- [x] **Cosmopolitan caching**. [Design](../designs/cosmopolitan.md): verified local store for all 8 `cosmocc`/`cosmoc++` drivers preserving `.aarch64` companions and depfiles ([cosmopolitan.md](../research/cosmopolitan.md), [cosmocheck](../../scripts/cosmocheck/main.go)).
- [x] **distcc on Sortie**. One-shot stdio `distccd` verified offline and live ([distcc.md](../cookbook/distcc.md)).
- [ ] **Direct C and C++ workers**. [Design](../designs/cpp-workers.md). Avoids [preprocessing bugs](../reports/cpp-preprocessing.md). **Done:** GCC Linux x86-64 for Make/Ninja/CMake ([development.md](../cookbook/development.md), [cpp-workers.md](../reports/cpp-workers.md)). **Remaining:** Clang, C++ modules, PCH creation, CMake assembler launchers.
- [ ] **Arch Linux packages**. `gust makepkg` distributes C/C++ matching plain packages. **Remaining:** Rust crates (including `target-cpu=native`).
- [ ] **Linux kernel builds**. Distribute mainline C/asm compiles (`gust make` / `LLVM=1`, in-tree and `O=`) preserving Kbuild codegen, `objtool`, links, module signing, `-Wp,-MMD`, response files, and local GCC plugins; verify byte parity with fixed `KBUILD_BUILD_*` and zero-work no-op rebuilds.
- [ ] **Cross-compiling C and C++**. Distribute prefixed GCC (`CROSS_COMPILE`, Autotools `--host`, CMake toolchains) and Clang `--target`/`--sysroot` (currently skipped by [Make/Ninja aliases](../cookbook/traditional.md#make-and-ninja)), shipping compiler/assembler/sysroot by hash; verify AArch64 Linux (incl. kernel), MinGW-w64, and bare-metal Arm compile-only.
- [ ] **Faster C and C++ linking**. [Design](../designs/linking.md): opt-in verified fast linkers preserving defaults, symbols, and fallback behavior.

### 5. More compilers

- [ ] **Go builds**. Distribute `compile`/`asm` via `-toolexec` (and `GOCACHEPROG`) using importcfg sources/embeds/exports while keeping Go cache, `cgo`, and link local; compare archives/binaries.
- [ ] **C3 builds**. Whole-program caching by sources/libs/project/compiler, then evaluate `compile-only --emit-only` distribution.
- [ ] **Fil-C builds**. After Clang workers, ship Fil-C compiler/headers/runtime by hash (strictly isolated from Clang objects).
- [ ] **Hare builds**. Investigate tool variables for wrapping `harec`/`qbe`/`as` with module sources and typedefs.
- [ ] **Build tool support**. Support or document non-applicability in [traditional.md](../cookbook/traditional.md) with public fixtures, plain comparisons, and traced local reasons:

  | Tools | Route |
  | --- | --- |
  | Zig, Cargo, Make, CMake, Ninja | Shipped ([traditional.md](../cookbook/traditional.md)) |
  | Autotools, Meson, SCons | `PATH`/`CC`/`CXX` (SCons strips env; needs explicit config) |
  | Go | `-toolexec` (**Go builds**) |
  | Bazel, Buck2 | Expose Gust workers via REAPI instead of compiler wrapping |
  | BitBake | Package compiler wrapper for isolated recipe env |
  | [Nix (`nix build`)](https://nix.dev/manual/nix/stable/command-ref/new-cli/nix3-build) | Declared build input preserving sandbox, store paths, refs, and substituters (test with `--no-substitute`) |
  | [Gentoo Portage (`emerge`)](https://devmanual.gentoo.org/eclass-reference/make.conf/index.html) | Wrap ebuild compiles preserving sandbox, USE/compiler flags, and merge phases (no binpkg reuse) |
  | Rebrew | Preserve CMake graph, `unshare` containers, and legacy MSVC runner (Wine/Wibo/Zine) in cache key; compare COFF objects via headless fixture on CI/worker only ([never Wine on desktop](../cookbook/headless.md)); Windows binaries compile-only |
  | SwiftPM, Xcode | Requires Swift/Clang (and macOS workers for Xcode) |
  | MSBuild | Requires .NET compilers / Windows MSVC workers |
  | Gradle, Maven, sbt | Daemonized compilers; measure delta over built-in remote caches |
  | Turborepo | Task-level cache; measure native add-on compile steps only |

### 6. Cargo and Rust

- [x] **Compiler wrapper**. Auto `sccache` for `gust cargo`/`rustc` preserving explicit wrappers and incremental builds ([traditional.md](../cookbook/traditional.md)).
- [ ] **Direct Rust workers**. [Design](../designs/rust-workers.md). **Done:** local-first overflow ([rust-routing.md](../reports/rust-routing.md)), local library caching, kept Cargo sessions ([rust-rebuilds.md](../reports/rust-rebuilds.md)), saved portable `--rustc`, Debian/Ubuntu GCC links. **Next:** local cache without workers/high `-j` and bundled sysroot upload.
- [ ] **Procedural macros and Rust links**. Verified GNU driver/linker/startup/lib links checked by [offline fixture](../cookbook/development.md) (including client/worker macro loading). **Remaining:** full workspace comparisons.
- [ ] **Large Cargo workspaces**. Verify 8-worker concurrency, LTO memory/concurrency caps, independent scan/compile limits, coordinated uploads, and cold vs runtime-warm full telemetry.
- [ ] **Parallel Rust transfers**. Up to 4 on-demand Sortie connections/worker sharing locks/cache; verify offline fault handling and 1- vs 8-worker scaling.

## Release readiness

- [x] **Documentation coverage**. Complete handbook ([brief](../brief.md), [PRD](../prds/0001-gust.md), [INDEX](../INDEX.md), [config](../contracts/configuration.md), [trust](../architecture/trust.md), [glossary](../glossary.md), [troubleshooting](../cookbook/troubleshooting.md), [development](../cookbook/development.md), [SKILL](../../skills/gust/SKILL.md)) enforced by [docs_test.go](../docs_test.go).
- [ ] **Install and update**. [Design](../designs/install.md), [update.md](../cookbook/update.md). **Remaining:** live release update test, automated README install script per release, `gust uninstall`.
- [x] **Diagnostics**. Offline [`gust doctor`](../contracts/cli.md#installation-check) with JSON and fixes ([commands_test.go](../../internal/app/commands_test.go)).
- [x] **Cache care**. [`gust cache`](../contracts/cli.md#cache-maintenance) stats/verify/prune/clear ([maintain_test.go](../../internal/store/maintain_test.go)).
- [ ] **Worker cache care**. Inspect and prune worker caches (automatic client cap only if zero build delay).
- [x] **Shell completion**. Unified Bash/Zsh/Fish [completion](../contracts/cli.md#shell-completion) ([commands_test.go](../../internal/app/commands_test.go)).
- [ ] **Self-describing command line**. [Design](../designs/cli.md), [commands_test.go](../../internal/app/commands_test.go). **Remaining:** trim agent skill and test against CLI Spec checker.
- [ ] **Reproducible releases**. [Design](../designs/cli.md#implementation-steps): clean cross-directory byte-parity builds and release component list.
- [ ] **Human and agent experience**. README, [troubleshooting](../cookbook/troubleshooting.md), and [SKILL](../../skills/gust/SKILL.md) in place. **Remaining:** automated clean-`$HOME` walkthrough following README/skill verbatim.
- [ ] **Release checks**. Clean tagged checkout testing native behavior, foreign binary inspection, checksums, provenance, staging, live checks, upload verification, and install/update; document hosted CI blockers.

### 6. Real projects and reproducible builds

- [ ] **Reproducible builds**. [reproducible-builds.org](https://reproducible-builds.org/) compliance. **Done:** Zig `SOURCE_DATE_EPOCH` keying + [`make reprocheck`](../cookbook/reproducible-builds.md).
- [ ] **Target projects**. Verify and accelerate [50 target projects](target-projects.md) (none verified yet).
- [ ] **Linux From Scratch**. Run [unmodified LFS](target-projects.md#prerequisite-unmodified-linux-from-scratch) through Gust passing all LFS checks.
- [ ] **BLFS workstation**. Build and boot [BLFS workstation](target-projects.md#final-challenge-a-bootable-blfs-workstation) headlessly and rebuild a package inside the guest.

## Rules for every task

- Start with [the brief](../brief.md) and [AGENTS.md](../../AGENTS.md); apply [reusable tooling](../../AGENTS.md#reusable-tools-first) and [deterministic automation](../../AGENTS.md#deterministic-automation-is-the-default) everywhere (timings are evidence, never correctness gates).
- Run [headlessly](../cookbook/headless.md) (no desktop windows/Wine; foreign binaries compile-only; headless Gamescope only if essential).
- Use only allocated `gust-*` sessions serially within limits; keep durable results locally; never send credentials, private data, wholesale checkouts, or launcher env.
- Update owning docs, [docs/INDEX.md](../INDEX.md), [CHANGELOG.md](../../CHANGELOG.md), and this plan with every change; assert traces and artifacts; commit/push frequently and cut verified releases ([RELEASES.md](../../RELEASES.md)).
