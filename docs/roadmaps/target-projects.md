---
kind: roadmap
topic: target projects
audience: users, contributors
---

# Target projects to support and accelerate

This roadmap tracks **50 notoriously large and slow-to-compile projects** (10 flagship + 40 additional). The [final challenge](#final-challenge-a-bootable-blfs-workstation) starts with an unmodified Linux From Scratch build and continues to a complete workstation built from source. Gust must preserve correct outputs and demonstrate acceleration through verified caching and trusted distributed compilation.

Every entry below is chosen for extreme build size, translation-unit count, template/codegen pressure, or multi-stage bootstrap cost.

**Status:** Planned verification targets. None of these 50 projects are verified end-to-end with Gust yet. Check the [implementation plan](plan.md#work-queue) for currently verified workloads and the [changelog](../../CHANGELOG.md) for shipped behavior.

Zig remains the first priority (see [implementation plan](plan.md)), so a full Zig compiler build (including LLVM and self-hosted stages) appears alongside the major C, C++, and Rust builds that exercise Gust's compiler wrappers, cache contracts, and future native worker transports.

## Acceptance criteria for every target

Before marking a project verified, record a reproducible, [headless](../cookbook/headless.md) run with:

1. **Exact inputs:** pinned repository commit, build flags, compiler versions, target triple, and worker fleet size.
2. **Correct outputs:** identical binaries/libraries/objects or passing unit tests compared against the unwrapped baseline build (run foreign targets compile-only; never run desktop UI windows).
3. **Trace proof:** verify cache hit rates, remote worker placement, and zero unexpected local fallback using `--trace` / `--trace=json` (see [CLI contract](../contracts/cli.md)).
4. **Invalidation:** edit a representative header, source file, generated input, or compiler flag and prove affected actions rebuild while unrelated actions stay cached.
5. **Measured speedup:** report paired cold, warm, and incremental edit timings against the baseline build separately from correctness gates, along with CPU, memory, and disk counters.

## Flagship targets (10)

These ten projects are required headline targets for Gust's compatibility and speedup goals.

Use each project's ordinary build command with a Gust prefix and the existing trusted worker pool. Gust exposes independent compile actions to its workers and keeps each build driver in charge of dependency ordering. Acceptance requires proof of actual worker execution for representative eligible work. Start with the Zig compiler with LLVM, then prioritize compiler and build-driver gaps shared by the remaining projects.

Partial evidence is available for three flagships.

- **Zig.** The [bootstrap probe](../reports/cpp-workers.md#zig-compiler-bootstrap-probe) matched two worker objects against direct GCC compiles with both loopback and live Sortie transport. The LLVM header scanner, generated C and the direct stage-three compiler invocation still limit coverage.
- **LLVM, Clang and LLD.** The [CMake report](../reports/cpp-workers.md#cmake-projects) records worker execution and 200 matching sampled objects. The flagship configuration also requires MLIR and full artifact checks.
- **Linux.** The [kernel transfer check](https://github.com/ywy50/gust/pull/14) records 2,974 accepted simulated worker actions and a matching full object inventory for a stock x86-64 `defconfig` kernel. The `allyesconfig` and live worker checks are still open.

| # | Project | Languages | Build system | Compilation bottleneck / Gust stress test |
| --- | --- | --- | --- | --- |
| 1 | LibreOffice | C++, C | Autotools, GNU Make (`gbuild`) | Massive template-heavy C++ codebase, precompiled headers, generated headers, huge link step |
| 2 | X11 (full X.Org stack) | C | Meson / Ninja, Autotools | X.Org Server, libraries, protocols, and drivers; heavy codegen, strictly headless builds |
| 3 | Linux kernel (`allyesconfig` / full config) | C, Assembly (optional Rust) | Kbuild / GNU Make | Thousands of TUs, generated `autoconf.h`/`fixdep` inputs, strict flags, `O=` out-of-tree and cross builds |
| 4 | WebRTC | C++, C | GN / Ninja | Huge header fan-in, generated protobuf/IDL sources, SIMD/architecture-specific units |
| 5 | Chromium | C++, C, Rust, Assembly | GN / Ninja | Extreme TU fan-out, Clang plugins/flags, PCH, generated code, jumbo/unity interactions, ThinLTO links |
| 6 | Firefox (Gecko / `mozilla-central`) | C++, C, Rust | `mach` / Mozbuild / Make / Ninja / Cargo | Mixed C++/Rust build graph, unified builds, XPIDL/`bindgen` codegen, PGO/LTO |
| 7 | LLVM / Clang / LLD (with MLIR) | C++ | CMake / Ninja | Massive template instantiation, TableGen generated sources, extreme link memory and time |
| 8 | GCC | C++, C | Autotools / GNU Make | Multi-stage bootstrap (`stage1`–`stage3`), generated `insn-*` files, self-hosting compiler flags |
| 9 | `rustc` (`rust-lang/rust`) | Rust, C++ | `x.py` / Cargo / CMake | Multi-stage bootstrap, massive crates, LLVM backend, procedural macros |
| 10 | Zig compiler (`ziglang/zig` with LLVM) | Zig, C++ | `zig build` / CMake | First-priority Zig target; full source build including LLVM and self-hosted stages |

## Additional targets (40)

### Compilers and runtimes (3)

| # | Project | Languages | Build system | Compilation bottleneck / Gust stress test |
| --- | --- | --- | --- | --- |
| 11 | Swift compiler (`swiftlang/swift`) | C++, Swift | CMake / Ninja | Large C++ frontend combined with a custom LLVM/Clang fork |
| 12 | V8 | C++, Assembly | GN / Ninja | Notoriously slow standalone JS engine, heavy templates, Torque and `mksnapshot` generation |
| 13 | OpenJDK (HotSpot + full JDK) | C++, Assembly, Java | Autotools / GNU Make | Massive JVM runtime and JDK native build with precompiled headers and generated sources |

### Browsers, engines, CAD, and simulation (10)

| # | Project | Languages | Build system | Compilation bottleneck / Gust stress test |
| --- | --- | --- | --- | --- |
| 14 | WebKit (WebKitGTK / WPE) | C++, C | CMake / Ninja | Massive C++ browser engine, unified source builds, IDL/protocol codegen |
| 15 | Servo | Rust, C++ | Cargo / `mach` | Large multi-crate Rust browser engine with proc macros, `bindgen`, and C++ deps (SpiderMonkey) |
| 16 | Qt (full build including `qtwebengine`) | C++ | CMake / Ninja | `moc`/`uic`/`rcc` code generation, huge header graphs; `qtwebengine` embeds Chromium |
| 17 | Blender | C++, C | CMake / Ninja | Massive 3D suite, Cycles kernels, USD/OpenVDB/Embree dependencies, heavy templates |
| 18 | Godot Engine (editor + all modules) | C++, C | SCons | Non-Make/Ninja driver running a large monolithic C++ build |
| 19 | Open 3D Engine (O3DE) | C++ | CMake / Ninja | Huge game engine, reflection codegen, heavy templates, unity vs non-unity modes |
| 20 | Mesa 3D (full driver matrix) | C, C++, Rust | Meson / Ninja | Many GPU drivers (LLVMpipe, RADV, ANV, Zink, Rusticl), Python codegen, cross/headless builds |
| 21 | MAME | C++ | GNU Make / GENie | Infamously slow C++ build with tens of thousands of drivers and huge link step |
| 22 | FreeCAD | C++ | CMake / Ninja | Huge CAD suite combining OpenCASCADE, Qt, Coin3D, and heavy templates |
| 23 | QGIS | C++ | CMake / Ninja | Massive GIS suite with Qt, GDAL, heavy templates, and extensive binding generation |

### Databases and distributed storage (7)

| # | Project | Languages | Build system | Compilation bottleneck / Gust stress test |
| --- | --- | --- | --- | --- |
| 24 | MySQL / MariaDB | C++, C | CMake / Ninja | Huge C++ server, InnoDB/Boost templates, generated SQL and error headers |
| 25 | ClickHouse | C++ | CMake / Ninja | Infamously extreme C++ template expansion, huge objects, massive RAM and link cost |
| 26 | MongoDB | C++, C | Bazel / SCons | Massive server codebase, heavy Boost/Abseil templates, huge link times and disk footprint |
| 27 | ScyllaDB | C++ | CMake / Ninja | C++20 coroutines/templates over Seastar, brutal per-TU memory and compile time |
| 28 | Ceph | C++ | CMake / Ninja | Legendary slow/RAM-heavy distributed storage build with deep Boost and template graphs |
| 29 | Redpanda | C++ | CMake / Ninja | Seastar-based streaming engine with heavy C++20 coroutines and template expansion |
| 30 | Apache Doris | C++ | CMake / Ninja | Massive C++ OLAP engine with heavy vectorized execution templates and large dependencies |

### ML, HPC, and scientific computing (8)

| # | Project | Languages | Build system | Compilation bottleneck / Gust stress test |
| --- | --- | --- | --- | --- |
| 31 | PyTorch (`libtorch` CPU) | C++ | CMake / Ninja | Huge template-heavy operator matrix and ATen code generation |
| 32 | TensorFlow | C++, C | Bazel | Infamously slow Bazel dependency graph with generated protobufs and headers |
| 33 | OpenXLA (XLA) | C++ | Bazel | Massive ML compiler graph pulling in LLVM/MLIR, Eigen, and protobuf |
| 34 | ONNX Runtime | C++ | CMake / Ninja | Broad kernel matrix, protobuf codegen, dense configuration flags |
| 35 | Eigen (full test suite) | C++ | CMake / Ninja | Header-only template torture test with massive compile times across test instantiations |
| 36 | OpenCV (with `opencv_contrib`) | C++, C | CMake / Ninja | Hundreds of modules, SIMD dispatch, precompiled headers, wide contrib tree |
| 37 | Trilinos | C++ | CMake / Ninja | Legendary HPC C++ framework with extreme multi-package template instantiation |
| 38 | deal.II | C++ | CMake / Ninja | Infamous C++ finite-element template library with extreme per-TU compile cost |

### Operating systems, networking, and infrastructure (8)

| # | Project | Languages | Build system | Compilation bottleneck / Gust stress test |
| --- | --- | --- | --- | --- |
| 39 | AOSP (Android Open Source Project) | C, C++, Rust, Java | Soong / Ninja / Bazel | Largest open-source build tree; extreme TU count, mixed languages, cross toolchains |
| 40 | QEMU (full target matrix) | C | Meson / Ninja | Massive emulator build spanning dozens of target architectures and generated headers |
| 41 | FreeBSD (`buildworld` / `buildkernel`) | C, C++, Assembly | BSD `make` | Full OS build combining toolchain, kernel, and userland under BSD `make` |
| 42 | Envoy | C++ | Bazel | Infamously slow C++ proxy with deep protobuf/Abseil/BoringSSL dependency graph |
| 43 | gRPC (C++) | C++ | CMake / Ninja, Bazel | Wide dependency graph (Abseil, protobuf, re2, OpenSSL/BoringSSL) and heavy codegen |
| 44 | Boost (full libraries and tests) | C++ | B2 (Boost.Build) | Classic massive C++ template build on a non-standard build driver |
| 45 | Node.js | C++, C | `configure` / GYP / GNU Make | Huge mixed build embedding V8, OpenSSL, ICU, libuv, and snapshot generation |
| 46 | Electron | C++, C, Rust | GN / Ninja | Chromium plus Node.js integration at extreme scale |

### Large Rust workspaces (4)

| # | Project | Languages | Build system | Compilation bottleneck / Gust stress test |
| --- | --- | --- | --- | --- |
| 47 | Bevy | Rust | Cargo | Famously slow Rust game engine with deep crate graph, generics, and proc macros |
| 48 | Polars | Rust | Cargo | Extreme monomorphization across dtypes and features in a huge Cargo workspace |
| 49 | Polkadot SDK (Substrate) | Rust, C++ | Cargo | Massive blockchain workspace with proc macros, Wasm builds, and native C++ deps |
| 50 | RisingWave | Rust | Cargo | Huge streaming database workspace notorious for slow clean builds and high RAM usage |

## Prerequisite: unmodified Linux From Scratch

Run a complete **Linux From Scratch (LFS)** build through Gust:

- **No project or recipe edits:** run the stock LFS book build sequence (cross-toolchain, temporary tools, chroot bootstrap, final system packages, and kernel) with no patched Makefiles, injected wrapper scripts, or compiler-flag rewrites in package sources.
- **Transparent interception:** Gust intercepts compiler invocations across the changing `PATH`, sysroot, cross-target, and chroot boundaries while preserving exact arguments, environment isolation, stdout/stderr, exit codes, and build-step ordering.
- **Toolchain and cache safety:** isolate cache keys across every bootstrap pass (host compiler, pass-1 cross compiler, pass-2 temporary compiler, and final native compiler) so outputs from an earlier toolchain or sysroot can never contaminate a later stage.
- **Verification:** run headlessly against a pinned LFS book version and package tarball checksums; pass the LFS toolchain sanity checks and compare resulting outputs against an unwrapped baseline build while keeping package test suites and chroot execution local.
- **Trace and timing proof:** confirm cache hits and remote worker placement across packages (detecting silent local fallback or stage-boundary pass-through regressions) and report paired cold, warm, and rebuild timings separately from correctness gates.

## Final challenge: a bootable BLFS workstation

Extend the verified LFS system with [Beyond Linux From Scratch (BLFS)](https://www.linuxfromscratch.org/blfs/read.html). Build the graphics stack, KDE Plasma, Firefox, LibreOffice and their dependencies from source, then use the booted workstation to rebuild a package with its own toolchain.

1. Pin matching systemd editions of the LFS and BLFS books, package checksums, the dependency set and build options. Use the same upstream recipes in the plain and Gust runs, including patches prescribed by the books.
2. Boot both resulting images in a headless native-architecture VM. Check KDE Plasma with the headless compositor, load a local fixture in Firefox, and compare LibreOffice's headless conversion of a fixed document. Rebuild a representative package inside each guest and compare its outputs.
3. Compare installed files and rebuilt artifacts against the plain baseline. Require byte parity for reproducible outputs and record upstream sources of nondeterminism. Use traces to prove worker placement and cache reuse across the graphics stack and applications, and verify that a changed generated input invalidates affected actions. Report end-to-end cold and warm timings separately.

## Build driver and compiler gaps surfaced by this list

- **Drivers beyond Make, Ninja, CMake, and Cargo:** Kbuild, Meson (via Ninja), GN (via Ninja), Soong, GENie, SCons, Bazel, B2, BSD `make`, `mach`/Mozbuild, `x.py`, and GYP.
- **Code generation and header amplification:** TableGen, `moc`/`uic`/`rcc`, protobuf, XPIDL/`bindgen`, ATen, Torque, `insn-*`, SIP bindings, and `autoconf.h`/`fixdep`.
- **Compilation modes:** precompiled headers (PCH), unified/unity/jumbo builds, multi-stage compiler bootstraps, Clang plugins, Rust proc macros/build scripts, and Wasm cross-builds.
- **Resource envelope:** extreme single-TU memory footprints (ClickHouse, ScyllaDB, Ceph, Redpanda, Trilinos, deal.II, Eigen) and massive link steps that must stay local while compile units scale horizontally across workers.
