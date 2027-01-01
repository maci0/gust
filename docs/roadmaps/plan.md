---
kind: roadmap
topic: build acceleration
audience: users, contributors
---

# Gust implementation plan

Gust means **Give Us Spare Threads**. Prefix a normal command with `gust`. The [brief](../brief.md) records the owner's requirements. This page turns them into tasks with acceptance checks. Preserve the project's build graph, compiler, linker, targets, flags, exit status, diagnostics and tests. Reuse successful compilations locally. Schedule independent misses on trusted Sortie workers and recover locally if a machine disappears. Keep the tool useful with zero workers. Zig comes first.

## Milestones

Work through these in order. Each one ends in a verified release. The version numbers are targets, and a smaller release can ship in between. Do not wait for a milestone to push tested work.

| Release | What users get | Tasks | Design | Done when |
| --- | --- | --- | --- | --- |
| **0.6.0** Everyday use | Update, doctor, cache care, completion, fast repeat connections and automatic routing | **Self-describing command line**, **Operational path**, **Install and update**, **Human and agent experience**, **Release checks**, **Local and remote scheduling** | [Command line](../designs/cli.md) · [Scheduling](../designs/scheduling.md) · [Sessions](../designs/sessions.md) · [Install](../designs/install.md) | A new user can install, build, connect workers and update by following the README alone |
| **0.7.0** Less overhead | Warm builds start faster, transfers shrink and workers run multiple jobs | **Efficient transfers and routing**, **Parallel worker streams**, **Zig startup**, **Hot cache**, **Coordinator overhead** | [Zig workers](../designs/zig-workers.md) · [Worker slots](../designs/worker-slots.md) · [Hot path](../designs/hot-path.md) | Warm builds use less time and CPU than 0.6.0 |
| **0.8.0** C code in Zig projects | Zig projects with C code and system libraries are cached too | **Zig with C sources**, **Zig with system libraries** | [C code](../designs/zig-c-code.md) | Public packages with C code are restored byte for byte, and the checker finds every file the compiler reads |
| **0.9.0** C and C++ workers | Enrolled machines compile C and C++ with GCC, Cosmopolitan builds are cached, repeated transfers shrink and builds are reproducible | **Direct C and C++ workers**, **Arch Linux packages**, **Efficient transfers and routing**, **Reproducible builds** | [C and C++ workers](../designs/cpp-workers.md) · [Cosmopolitan](../designs/cosmopolitan.md) | Objects from workers match local ones, no known edit returns an old object, and the reproducibility check passes |
| **0.10.0** Larger Zig projects | Evidence for large projects, and the cases that still fall back to Zig | **Project coverage**, **Go 1.27**, **SIMD**, **Resource evidence**, **Worker cache care**, **Reproducible releases**, **Reproducible builds**, **Large fleets**, **Providers** | [Zig workers](../designs/zig-workers.md) · [Large fleets](../designs/large-fleets.md) · [Providers](../designs/providers.md) · [Project coverage](../designs/project-coverage.md) | The generated project passes on both Zig versions with fixed coverage counts and published resource figures |
| **0.11.0** Faster links | Opt-in fast linking for native C, C++ and Rust | **Faster C and C++ linking** | [Linking](../designs/linking.md) | Linked programs pass the behavior and symbol checks for every supported linker |
| **0.12.0** More C and C++ | Clang, cross compilers and kernel builds on workers | **Direct C and C++ workers**, **Linux kernel builds**, **Cross-compiling C and C++** | [C and C++ workers](../designs/cpp-workers.md) | Remote objects match local ones across the listed header, option and target cases, and a kernel builds with GCC and LLVM |
| **0.13.0** Rust workers | Enrolled machines compile Rust crates | **Direct Rust workers**, **Procedural macros and Rust links**, **Large Cargo workspaces**, **Parallel Rust transfers** | [Rust workers](../designs/rust-workers.md) | A multi-crate workspace matches plain Cargo through edits, failures and lost workers |
| **0.14.0** More compilers | Go, C3, Fil-C and Hare projects use the same workers | **Go builds**, **C3 builds**, **Fil-C builds**, **Hare builds** | [C and C++ workers](../designs/cpp-workers.md) | A public project in each language matches its plain build and compiles on workers |
| **0.15.0** Build tool coverage | `gust TOOL` works for the tools in the support list | **Build tool support**, **Stock Rebrew workers** | [Wrapper guide](../cookbook/traditional.md) · [Rebrew boundary](../designs/rebrew.md) | Each supported tool builds a representative project with the same outputs and exit status as without Gust |
| **1.0.0** Stable | A settled command line, cache and worker protocol | **Target projects**, **Linux From Scratch**, **BLFS workstation** and everything above | | No open task here, and a full release rehearsal passes on all platforms |

### Next steps

For 0.6.0, in this order:

1. ~~Install public releases with `curl`, without a checkout or GitHub login.~~ Done.
2. ~~Give `gust update` the same public route, with the GitHub CLI as the fallback.~~ Done.
3. ~~Add `gust schema`, JSON errors, suggestions, `--dry-run` and `version --json`.~~ Done.
4. ~~Repeat the worker steps on the four allocated VMs, including `gust workers disconnect`.~~ Done.
5. ~~Add local slots, overflow to workers, and let an idle client overtake busy workers.~~ Done as `GUST_ROUTE=auto`.
6. ~~Compare the routes with paired builds on the VMs, then make `auto` the default.~~ Done. See the [measurements](../reports/routing.md).
7. ~~Hash each shared source once per build.~~ Done.
8. ~~Tag, publish and check the released files.~~ Done.
9. ~~Install 0.6.0 over an existing 0.5.0, and test `gust update` with the published files.~~ Done, including a rollback to 0.5.0.

For 0.7.0, in this order:

1. ~~Remember `zig env`, the CPU query and the build runner under complete keys.~~ Done on Linux. See the [measurements](../reports/startup.md).
2. ~~Skip restoring outputs that are already correct.~~ Done. See the [measurements](../reports/outputs.md).
3. ~~Measure copy-on-write clones for a first restore.~~ Done on Linux, with a normal copy wherever the file system cannot clone.
4. ~~Cache the compiled `build.zig`.~~ Done for Zig 0.17 on Linux. It was the largest remaining cost of a build with an empty project cache.
5. ~~Bring the Rust workers forward, with a default that never makes Cargo slower.~~ Done.
6. ~~Compare cached builds with Zig alone again.~~ Done. See the [measurements](../reports/warm-builds.md).
7. ~~Free workers whose client was killed.~~ Done with a [heartbeat](../designs/large-fleets.md).
8. Record CPU, memory and I/O against 0.6.0 and publish the report. This moves to 0.10.0 as **Resource evidence**.

For 0.8.0, in this order:

1. ~~Cache Zig compilations with C files on the client.~~ Done on Linux. See the [measurements](../reports/zig-c-code.md).
2. ~~Cache compilations with system libraries on the client.~~ Done.
3. ~~Store local Rust results, keep sessions between Cargo builds and send links from Ubuntu.~~ Done. See the [measurements](../reports/rust-rebuilds.md).

For 0.9.0, in this order:

1. ~~Compile C and C++ with GCC on workers.~~ Done. See the [measurements](../reports/cpp-workers.md).
2. ~~Cache Cosmopolitan builds.~~ Done.
3. ~~Send only what changed.~~ Done. See the [measurements](../reports/wire.md).
4. ~~Check that builds are reproducible, and run that check for every push.~~ Done.
5. ~~Review the contributed changes for stale results, and fix what the review finds.~~ Done, with a test for each case.

For 0.10.0, in this order:

1. Write the generated Zig project and its coverage table.
2. Survey more public Zig projects, and rank what still falls back to Zig by lost time. The first four [found three gaps](../reports/zig-c-code.md#what-the-public-packages-revealed).
3. Send Zig compilations with C files for an explicit target to workers.
4. Cache `translate-c` steps, which replace `@cImport` in Zig 0.17.
5. Add cache limits for workers.

More work on C, C++ and Rust follows after that. **Zig stays first.**

### Risks

| Risk | Response |
| --- | --- |
| A shortcut returns a stale result | Each remembered value gets a complete key and an invalidation test before it ships |
| Workers make a build slower | Scheduling compares routes. `--local` always works |
| A test overloads the development machine | [Enforced resource limits](../cookbook/headless.md#resource-limits) |
| The allocated machines disappear | Every protocol check also runs offline. Nothing important lives on a worker |
| A new Zig version changes its protocol | Unknown versions run uncached. Add support behind the same compatibility checks |
| Hosted release checks are unavailable | The [local release process](../../RELEASES.md) performs the same verification |

## Work queue

Use `make plan` at the start of work, after each checkpoint and after restoring context. Pick the next open item, update its code, tests and documentation together, then commit and push that unit. Keep going through the queue after releasing. The checkboxes below are the durable state of this implementation, including work in the current session. Mark an item complete only with linked evidence. Record a blocked dependency alongside the affected item and continue independent work.

### 1. Compiler boundary and correctness

- [x] **Language split**. Use one small universal Zig shim for every frequent invocation and a Go coordinator and worker in one release binary. Retain a Go fallback. The [boundary decision](../decisions/0001-compiler-boundary.md), [language decision](../decisions/0002-implementation.md) and [eight measured combinations](../reports/engines.md) explain the split.
- [x] **Zig first**. Intercept `gust zig build`, direct compile, test and run commands on 0.17.1 and 0.16.0. Keep the build runner local. Verify graph dependencies, cache invalidation, native execution, error status and cross-target artifacts in [real compiler checks](../cookbook/verification.md).
- [x] **Verified input and output cache**. Key compiler identity, target, options, imports and embedded files. Stage complete outputs, validate hashes, discard overlapping edits and pass unsupported work to Zig. See [architecture](../architecture/build.md) and [the fleet fixture](../cookbook/fleet.md).
- [ ] **Project coverage**. [Design](../designs/project-coverage.md). Exercise a larger multi-module Zig project with generated sources, tests, a library and consumer, and independent artifacts. Compare with a direct build. Track exact accelerated and deferred actions, edits, deleted outputs, diagnostics, paths with spaces, concurrency and foreign object formats.

- [ ] **Zig with C sources**. [Design](../designs/zig-c-code.md). Cache Zig compilations that include C files on the client, then [run them on workers](../designs/zig-workers.md#2-c-sources-and-cimport). Key every header, flag and bundled C library source. Test changed, added, removed and shadowed headers. **Done on Linux clients**, with [measurements](../reports/zig-c-code.md) and a [checker](../../scripts/ccodecheck/main.go). **Next:** workers for explicit targets, `translate-c` steps and macOS clients.
- [x] **Zig with system libraries**. [Design](../designs/zig-c-code.md). Cache compilations that link system libraries on the client only. The [checker](../../scripts/ccodecheck/main.go) replaces a library and compares every file the compiler opens with the notes. [Tests](../../internal/zig/foreign_test.go) cover search paths, linker scripts and missing files.

### 2. Sortie distribution

- [x] **Sibling output encoding**. [Zig executable measurements](../reports/wire.md#zig-executable-edits) cover first-use and repeated bases, complete sender costs and verified output reuse. Full sends improved by 82.08% for debug and 97.98% for small in these trials.

- [x] **Incremental output framing**. [Paired measurements](../reports/wire.md#incremental-output-processing) show 99.65% less framing time for a localized edit. The full sender saved 83.41%. The 99% target remains open for broader transfers.

- [x] **Enrollment and placement**. Use [Sortie shell sessions](../cookbook/sortie.md) locally or over SSH. Persist explicit enrollment. Test four VMs, matching toolchains, client hits without connections, worker hits, lost workers, errors and AArch64 in [the fleet suite](../cookbook/fleet.md).
- [x] **Bootstrap**. Queue the toolchain handshake. Hash the worker and compress only on request. Check binary integrity, frame boundaries and replacement during upload in [transport tests](../../internal/fleet/transport_test.go).
- [x] **Cross-build connections**. A [private keeper](../designs/sessions.md) passes verified streams to later commands. On the live fleet a repeated check fell from 4.4 to 0.26 seconds. See the [report](../reports/sessions.md). [Tests](../../internal/fleet/keep_test.go) cover interruption, competing builds, expiry, changed workers, cancellation, unsafe directories and disconnecting during a build.
- [x] **Local and remote scheduling**. `GUST_ROUTE=auto` compiles on the client while it has room, uses workers for the overflow and overtakes slow workers at the end of a build. The [scheduler tests](../../internal/fleet/route_test.go) and the [fleet checker](../cookbook/fleet.md) cover it on both Zig versions. [Live measurements](../reports/routing.md) made it the default. See the [design](../designs/scheduling.md).
- [ ] **Efficient transfers and routing**. [Design](../designs/hot-path.md#transfers). Avoid redundant upload, download, compression and verification work. Check distinct input and output digests, corrupted caches, bounded memory, queue cancellation and recovery under concurrent jobs. Measure cold setup, hot connection reuse, placement, wire bytes and misses separately on all assigned workers.
  [Full sender and receiver measurements](../reports/wire.md#bounded-buffer-reuse) on real Zig outputs show 85.81% and 95.57% reductions. The 99% target remains open. The two sequential output SHA-256 checks exceed both budgets on the test machine. Preserve verification in any alternative transfer design.
- [ ] **Large fleets**. [Design](../designs/large-fleets.md). Work with 100,000 machines and more. Carry all streams over one connection, choose a machine without scanning the fleet, send each shared file once and enroll ranges. **Done:** any number of logins can start at once, because [refused ones are tried again](../../internal/fleet/transport.go). [The scheduler](../../internal/fleet/schedule.go) takes about 6 µs per job with a million simulated machines, and [tests](../../internal/fleet/scale_test.go) cover random failures. A [relay on the gateway](../decisions/0005-relay.md) carries all streams over one SSH connection, as fast as [separate ones](../reports/relay.md). One session per machine [carries all of its jobs](../designs/worker-slots.md), so `sortie exec` is paid once per machine. **Next:** shared files at the relay and ranges of names.
- [ ] **Providers**. [Design](../designs/providers.md). Build on Sortie sessions, SSH hosts, containers and pods, each reached by a command from the user's configuration. Sortie stays the default. **Done:** `GUST_PROVIDER`, verified with a [custom command](../cookbook/fleet.md#check-other-providers) and real Docker containers. **Next:** several providers in one build, and a trial of the Remote Execution API.
- [x] **Parallel worker streams**. Implement the [worker slots design](../designs/worker-slots.md). The race checks cover lazy streams, upload recovery, capacity and placement. The [live checker](../cookbook/fleet.md#check-enrolled-sortie-workers) compares one stream with several and verifies the outputs.
- [ ] **Operational path**. `gust workers list`, `check`, `disconnect` and `gust doctor` report the pool, with JSON for agents. **Remaining:** verify a new installation end to end with the same commands users run, and explain a worker's state after a failed build. Never provision or release infrastructure as a side effect of a build.

### 3. Performance and resource use

The stretch targets are **10,000× lower wall time** and **99% lower resource use**. Always name the comparison, workload and resource. A faster microbenchmark cannot establish a faster build. A cache hit that sends zero bytes says nothing about peak memory. Publish the actual ratios, including regressions and misses. Never trade away source checks, diagnostics or tests to meet a number.

- [ ] **Go 1.27**. The complete changelog has been [reviewed](../research/go-1.27.md). The version pin, SIMD and leak checks are done. **Remaining:** the open items on the [Go adoption page](go.md).
- [ ] **Zig startup**. [Design](../designs/hot-path.md). Measure compiler discovery, native CPU probing, fingerprint scans, Maker, shim dispatch and parallelism separately. Check exact target and CPU feature parity on both supported lines. Preserve cold builds and cache invalidation after changing the compiler or its library. **Done:** the CPU query runs alongside `zig env`, which cut a warm object build from 11.4 to 8.6 ms. On Linux, later builds then reuse all startup answers, and the toolchain check uses several threads. That cut the object to 3.9 ms and a warm graph to 8.9 ms. See the [first](../reports/native.md) and [second measurements](../reports/startup.md) and the [invalidation tests](../../internal/zig/startup_test.go). **Next:** give macOS its own key.
- [ ] **Hot cache**. [Design](../designs/hot-path.md). Profile hashing, source scanning, manifest handling, staging and restoration. Reduce repeated reads, allocations and writes. Verify digest corruption, concurrent edits, symlinks, hard links, mismatched modes, deleted files and output isolation. Never use a writable hard link into the cache. **Done:** correct outputs [stay in place](../../internal/store/restore.go), with [tests for edits, replacements and symlinks](../../internal/store/restore_test.go). A first restore clones large files where the file system can. **Next:** profile again with the resource report.
- [x] **SIMD**. The Zig source scanner uses Go 1.27's vector instructions and is about 42 times faster, with a table as the portable fallback. See the [decision](../decisions/0004-simd-scanner.md), the [report](../reports/scanner.md) and the [equivalence tests](../../internal/zig/scan_test.go). Go already accelerates hashing and byte search. Look for further candidates in profiles as part of **Hot cache**.
- [ ] **Coordinator overhead**. [Design](../designs/hot-path.md). Count processes, file reads and system calls per warm action. Remove work repeated between actions of the same build. Preserve the final input check. **Done:** a [shared table](../../internal/zig/shared.go) reads each source once per build, with [invalidation tests](../../internal/zig/shared_test.go). **Next:** count the remaining processes and system calls.
- [ ] **Resource evidence**. Run alternating paired comparisons with a released baseline, ordinary compilers and candidate. Cover cold, warm, edited and distributed builds. Measure elapsed and CPU time, peak resident memory, disk I/O, allocation counts and transfers where available. Save sanitized results with hardware, versions, sample counts and limits.

### 4. Make, CMake, Ninja, C and C++

- [x] **Transparent delegation**. Reuse available ccache, sccache and distcc through `gust make`, `gust cmake`, `gust ninja` and direct compilers. Preserve explicit launchers, nested builds and cache settings. See [traditional verification](../cookbook/traditional.md#verify-the-integration) and [timings](../reports/delegation.md).
- [x] **Cosmopolitan caching**. [Design](../designs/cosmopolitan.md). Cache `cosmocc`, `cosmoc++` and `*-unknown-cosmo-{cc,c++}` directly and through `gust make`, `gust ninja` and `gust cmake` in Gust's verified local store, preserving `.aarch64` companions, dependency files and per-architecture header invalidation. See [Cosmopolitan research](../research/cosmopolitan.md) and [`make cosmocheck`](../../scripts/cosmocheck/main.go).
- [x] **distcc on Sortie**. Keep distccd on one-shot standard streams. Verify matching C and C++ compilers, actual remote execution, header edits and replay in [the distcc suite](../cookbook/distcc.md).
- [ ] **Direct C and C++ workers**. [Design](../designs/cpp-workers.md). Handle eligible compile-only commands with original sources, local headers, exact compiler and target, options and dependency outputs. [Preprocessed bytes alone can change code or diagnostics](../reports/cpp-preprocessing.md). Compare native and cross-target results, edited and missing headers, output paths, warnings, compiler errors and local retry. Keep unsupported invocations local. **Done:** GCC on Linux x86-64 for Make, Ninja and CMake, checked with an [offline fixture](../cookbook/development.md) and [gRPC, OpenCV and LLVM](../reports/cpp-workers.md). **Remaining:** Clang, C++ modules, precompiled header creation and assembler launchers in CMake.
- [ ] **Arch Linux packages**. `gust makepkg` behaves like `makepkg` and sends eligible C and C++ compiles to workers. Compare package contents with plain builds. **Remaining:** Rust crates of a package, including `target-cpu=native`.
- [ ] **Linux kernel builds**. `gust make` and `gust make LLVM=1` distribute the C and assembly compile steps of a mainline kernel, in the source tree and with `O=`. Kbuild keeps control of generated headers, host tools, `objtool`, archives, links, module signing and dependency files. Handle its `-Wp,-MMD` options, response files and per-file flags. Keep steps that use GCC plugins or write other outputs local with a traced reason, and measure how much work Clang LTO moves into the local link. Compare every object, `vmlinux` and the modules with a plain build of the same configuration, with fixed `KBUILD_BUILD_*` values, for both GCC and LLVM. A no-op rebuild must compile nothing.
  - Verified [Linux 6.19 in-tree GCC defconfig](../reports/wire.md#kernel-build) through `vmlinux` with a local worker fixture. Assembly distribution, LLVM, separate output trees, modules and no-op checks remain open.
- [ ] **Cross-compiling C and C++**. Distribute prefixed GCC compilers such as `aarch64-linux-gnu-gcc`, and Clang with `--target` and `--sysroot`. Select them through `CROSS_COMPILE`, compiler variables, Autotools `--host` and CMake toolchain files. Send the cross compiler, its assembler and the sysroot headers by hash, and include the target and sysroot in the action key. The [current aliases](../cookbook/traditional.md#make-and-ninja) skip prefixed names. Compare objects with local cross builds for AArch64 Linux with both compilers, MinGW-w64 and a bare-metal Arm target. Include an AArch64 kernel. Foreign outputs stay compile-only.
- [ ] **Faster C and C++ linking**. [Design](../designs/linking.md). Measure installed linker options end to end. Preserve the project default and explicit selections. Offer verified opt-in acceleration where compatible, trace the choice, check native outputs, symbols, libraries and failure handling, and leave unsupported cross links untouched.

### 5. More compilers
- [ ] **Stock Rebrew workers**. Preserve the existing Rebrew project and runner settings through `gust cmake` and `gust rebrew verify`. The [stock OCI check](../reports/rebrew.md#stock-runtime-boundary) covers both commands with a synthetic frontend and proves that Wine's shared prefix lock serializes CMake dispatch. Find an execution boundary that preserves native fallback and allows concurrent dispatch, then qualify real worker placement before a full Guild comparison.

- [ ] **Go builds**. `go build` accepts a tool wrapper with `-toolexec` and an external cache with `GOCACHEPROG`. Send `compile` and `asm` steps with the sources, embedded files and export data named by their import configuration. Go's own cache, `cgo` steps and the final link stay on the client. Compare archives and executables with a plain build.
- [ ] **C3 builds**. `c3c` compiles all modules of a program in one process, so there is no command per source file to send. First cache a whole program by its sources, libraries, project file and compiler. Then test whether `compile-only` with `--emit-only` can split large programs across workers without changing the objects.
- [ ] **Fil-C builds**. Its compiler is based on Clang and brings its own C library and runtime. Support it after Clang workers, with the compiler, its headers and runtime sent by hash. Never mix its objects with those of another compiler.
- [ ] **Hare builds**. `hare build` runs `harec`, `qbe`, the assembler and the linker as separate commands and has its own cache. Find out whether its tool variables can select a wrapper, then send the compile steps with the module's sources and type definitions.
- [ ] **Build tool support**. Support these tools, or explain in the [wrapper guide](../cookbook/traditional.md) why one cannot gain from Gust. Each tool needs a public example or redistributable fixture, a comparison with its plain build and a traced reason for every step that stays local.

  | Tools | Route to workers |
  | --- | --- |
  | Zig, Cargo, Make, CMake, Ninja | In use for the languages listed in the [wrapper guide](../cookbook/traditional.md) |
  | Autotools, Meson, SCons | Compiler names on `PATH` or in `CC` and `CXX`, as for Make. SCons starts with a clean environment and needs its own setting |
  | Go | A tool wrapper, see **Go builds** |
  | Bazel, Buck2 | Both have their own remote execution protocol. Offer Gust workers as a service for it instead of wrapping compilers |
  | BitBake | Provide the compiler wrapper as a package it can use in its isolated build environment |
  | [Nix (`nix build`)](https://nix.dev/manual/nix/stable/command-ref/new-cli/nix3-build) | Provide the wrapper as a declared build input. Keep the sandbox enabled and preserve store paths, dependency references and substituter behavior. Verify a forced source build with substitutions disabled for the tested output |
  | [Gentoo Portage (`emerge`)](https://devmanual.gentoo.org/eclass-reference/make.conf/index.html) | Wrap eligible source compilation within the ebuild environment. Preserve Portage's sandbox, USE flags, compiler flags and merge phases. Compare packages from the same pinned repository and profile with binary package reuse disabled for the tested build |
  | Rebrew | [Design](../designs/rebrew.md). [Full Guild Wine verification](../reports/rebrew.md) matched 19,840 verdicts across all six targets on the earlier draft. [Upstream loopback checks](../reports/rebrew.md#upstream-action-loopback) matched both Verify bindings and all three CMake Release objects against native MSVC. Live Sortie and full Guild acceptance on the upstream transport remain open |
  | Swift Package Manager, Xcode | Needs Swift and Clang support. Xcode also needs macOS workers |
  | MSBuild | Needs a route for the .NET compilers, and for MSVC with Windows workers |
  | Gradle, Maven, sbt | They keep compilers in a running process. Measure whether their own remote caches leave anything to gain |
  | Turborepo | It caches whole tasks. Measure compile steps such as native add-ons only |

### 6. Cargo and Rust

- [x] **Compiler wrapper**. Select sccache for `gust cargo` and `gust rustc` where appropriate. Preserve explicit wrappers and incremental builds. Verify with [installed tools](../cookbook/traditional.md).
- [ ] **Direct Rust workers**. [Design](../designs/rust-workers.md). Keep Cargo in charge and run build scripts locally. The first change covers reachable externs, generated files, native archives, automatic handling of incremental profiles, the client's compiler and consumers of locally linked proc macros. Support saving an explicit compiler with the worker enrollment for clients whose system compiler requires CPU instructions the workers lack. Use metadata files wherever rustc already reads metadata, and reuse the compiler files by digest across connections. Preserve Cargo-provided compile-time values and defer reads of private client environment values. Verify artifact parity, replay, dependency and environment edits, failed compiles, worker loss and interruption. **Done:** the client compiles first and workers get the overflow, so a build with workers is [no slower than plain Cargo](../reports/rust-routing.md) by default. Libraries compiled on the client are stored too, and sessions stay open between Cargo builds. See the [measurements](../reports/rust-rebuilds.md). Links from Debian and Ubuntu clients with GCC match direct ones byte for byte. **Next:** use this cache without workers and without a higher job count, and send the sysroot libraries together with the compiler.
- [ ] **Procedural macros and Rust links**. Supported executables, build scripts and proc macros link with the client's verified GNU driver, linker, startup files and native libraries. The [offline fixture](../cookbook/development.md) compares their bytes with direct Cargo links and checks macro loading on the client and worker. **Remaining:** compare complete workspace builds.
- [ ] **Large Cargo workspaces**. Verify concurrent builds on eight enrolled workers. Bound per-worker compiler concurrency and memory use during LTO. Limit dependency scans and fallback compiles separately so either can proceed while the other is busy. Coordinate per-worker blob uploads and place jobs near existing inputs. Measure clean builds with cold caches and with only worker runtimes warm. Report scan and queue time, compiler and transfer time, compressed bytes, connection and toolchain setup, job counts, local reasons and wall time.
- [ ] **Parallel Rust transfers**. Open up to four Sortie connections per worker as Rust jobs need them. Reuse idle streams and keep one scheduler and one set of worker cache and compiler locks per machine. Verify connection reuse, worker-wide limits, shared uploads and connection failure offline. Compare the transport on one worker and in an eight-worker workspace build.

## Release readiness

- [x] **Documentation coverage**. Keep the [brief](../brief.md), [PRD](../prds/0001-gust.md), [designs, research and templates](../INDEX.md), [configuration](../contracts/configuration.md), [trust model](../architecture/trust.md), [glossary](../glossary.md), [troubleshooting](../cookbook/troubleshooting.md), [development guide](../cookbook/development.md) and [agent skill](../../skills/gust/SKILL.md) complete. [Tests](../docs_test.go) reject undocumented commands, settings, trace events, Make targets and packages.
- [ ] **Install and update**. [Design](../designs/install.md). One command installs a public release without a checkout or login. `gust update` supports checks, pinned versions, local packages, rollback and JSON. Tests cover custom directories, damaged packages and keeping a working installation. See [the guide](../cookbook/update.md). **Remaining:** update a real installation to a published release, script the README's installation for every release, and add `gust uninstall`.
- [x] **Diagnostics**. [`gust doctor`](../contracts/cli.md#installation-check) shows tools, versions, shim, cache and worker configuration without a network request. It has JSON output and a next step for each problem. [Tests](../../internal/app/commands_test.go) cover missing and broken tools, invalid settings and the absence of worker contact.
- [x] **Cache care**. [`gust cache`](../contracts/cli.md#cache-maintenance) shows usage, verifies content and bounds disk use. [Tests](../../internal/store/maintain_test.go) cover corrupt records and contents, shared outputs, running builds, abandoned writes and unrelated files.
- [ ] **Worker cache care**. Show and bound the cache on enrolled workers. Consider an automatic client limit only if it cannot delay a build.
- [x] **Shell completion**. [Bash, Zsh and Fish scripts](../contracts/cli.md#shell-completion) come from one command table. [Tests](../../internal/app/commands_test.go) compare it with the help and dispatcher and run the Bash and Fish completions.
- [ ] **Self-describing command line**. [Design](../designs/cli.md). `gust schema`, JSON errors with kinds and hints, suggestions, `--dry-run` and `version --json` come from one command table, with [tests](../../internal/app/commands_test.go). **Remaining:** shorten the agent skill and try the public checker for the CLI Spec.
- [ ] **Reproducible releases**. [Design](../designs/cli.md#implementation-steps). Build twice from separate clean directories and compare the bytes. Publish a list of the components in each release.
- [ ] **Human and agent experience**. The README, [troubleshooting](../cookbook/troubleshooting.md) and [agent skill](../../skills/gust/SKILL.md) are in place. **Remaining:** a fresh installation test that follows the README and skill exactly as written. Put quick start first in a polished README. Provide a command reference, useful aligned help and examples. Document local and gateway Sortie flows, prerequisites, privacy, direct and delegated routes, cache limits and how to verify actual execution.
- [ ] **Release checks**. Test from a clean tagged checkout. Check native behavior and inspect foreign artifacts, checksums and provenance for all four Linux and macOS targets. Reproduce local, staging and live checks. Publish and verify the exact downloaded assets, then check the installation and update path. Record any hosted checks blocked by infrastructure.

### 6. Real projects and reproducible builds

- [ ] **Reproducible builds**. Follow the [reproducible-builds.org](https://reproducible-builds.org/) specifications. **Done:** `SOURCE_DATE_EPOCH` is part of each Zig action, and [`make reprocheck`](../cookbook/reproducible-builds.md) compares outputs across directories, time zones and workers.
- [ ] **Target projects**. Make the [ten flagship projects](target-projects.md#flagship-targets-10) work with a Gust prefix and enrolled workers, then verify the remaining targets. Use normal project builds, no source or build-file edits, and the project's own compiler. Record artifact parity, verified worker placement, invalidation and cold, warm and edited timings. Start with the Zig compiler bootstrap with LLVM, then cover the other build graphs in dependency order. None is verified end to end yet.
- [ ] **Linux From Scratch**. Run the [unmodified build](target-projects.md#prerequisite-unmodified-linux-from-scratch) through Gust and pass its own checks.
- [ ] **BLFS workstation**. Build and boot the [Beyond Linux From Scratch workstation](target-projects.md#final-challenge-a-bootable-blfs-workstation), verify its desktop and applications headlessly, and rebuild a package with the installed toolchain.

## Rules for every task

- Start with [the brief](../brief.md) and [AGENTS.md](../../AGENTS.md). Record new instructions there before acting on them. Apply [reusable tooling](../../AGENTS.md#reusable-tools-first) and [deterministic automation](../../AGENTS.md#deterministic-automation-is-the-default) to every task, subtask, release and benchmark. Reuse maintained tools. Add deterministic checks wherever possible. Timings are evidence, never correctness gates.
- Run [headlessly](../cookbook/headless.md) from the first command, including delegated work. No desktop windows or Wine. Inspect foreign binaries without executing them. Only use headless Gamescope if a compositor is essential.
- Only use explicitly allocated `gust-` sessions. Respect active fleet, time and delegation limits. Launch serially when authorized. Keep durable results locally. Never transfer credentials, personal details, an entire checkout or the launcher environment.
- Every change updates its authoritative docs and tests. Check the trace and artifacts. Work through the outstanding items even after a successful milestone. Commit and push tested changes frequently and cut verified releases. Keep [the documentation index](../INDEX.md), [changelog](../../CHANGELOG.md) and this list current.
