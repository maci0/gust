---
kind: roadmap
topic: target projects
audience: users, contributors
---

# Target projects to support and accelerate

Tracks **50 large, slow-to-compile targets** (10 flagship + 40 additional) culminating in an unmodified Linux From Scratch build and [bootable BLFS workstation](#final-challenge-a-bootable-blfs-workstation). **Status:** planned—none verified end-to-end yet (see [plan.md](plan.md#work-queue) and [CHANGELOG.md](../../CHANGELOG.md)). Zig remains first priority ([plan.md](plan.md)).

## Acceptance criteria for every target

Record a reproducible, [headless](../cookbook/headless.md) run with:
1. **Exact inputs:** pinned commit, flags, compiler versions, target triple, worker count.
2. **Output parity:** matching artifacts or passing tests vs unwrapped baseline (foreign targets compile-only; no GUI windows).
3. **Trace proof:** cache hits, remote placement, and zero unexpected local fallback via `--trace`/`--trace=json` ([cli.md](../contracts/cli.md)).
4. **Invalidation:** single header/source/generated/flag edit rebuilds affected units only.
5. **Metrics:** paired cold/warm/edit timings plus CPU, RAM, and disk counters (separate from correctness gates).

## Flagship targets (10)

These ten projects are required headline targets for Gust's compatibility and speedup goals.

Use each project's ordinary build command with a Gust prefix and the existing trusted worker pool. Gust exposes independent compile actions to its workers and keeps each build driver in charge of dependency ordering. Acceptance requires proof of actual worker execution for representative eligible work. Start with the Zig compiler with LLVM, then prioritize compiler and build-driver gaps shared by the remaining projects.

Partial evidence is available for three flagships.

- **Zig.** The [bootstrap probe](../reports/cpp-workers.md#zig-compiler-bootstrap-probe) matched two worker objects against direct GCC compiles with both loopback and live Sortie transport. The LLVM header scanner, generated C and the direct stage-three compiler invocation still limit coverage.
- **LLVM, Clang and LLD.** The [CMake report](../reports/cpp-workers.md#cmake-projects) records worker execution and 200 matching sampled objects. The flagship configuration also requires MLIR and full artifact checks.
- **Linux.** The [x86-64 `defconfig`](../reports/wire.md#live-kernel-placement) run verified four-worker placement and full artifact parity. The [AArch64 GCC `defconfig`](../reports/wire.md#aarch64-kernel-cross-build) run verified remote compilation and full artifact parity with relay fallback. A clean AArch64 placement run and `allyesconfig` remain open.

| # | Project | Languages | Build system | Compilation bottleneck / Gust stress test |
| --- | --- | --- | --- | --- |
| 1 | LibreOffice | C++, C | Autotools, GNU Make (`gbuild`) | Heavy templates, PCH, generated headers, huge links |
| 2 | X11 (full X.Org stack) | C | Meson/Ninja, Autotools | Server/libs/protocols/drivers, codegen, headless |
| 3 | Linux kernel (`allyesconfig` / full) | C, Asm (opt. Rust) | Kbuild / GNU Make | Thousands of TUs, `autoconf.h`/`fixdep`, `O=`, cross |
| 4 | WebRTC | C++, C | GN / Ninja | Huge header fan-in, protobuf/IDL codegen, SIMD |
| 5 | Chromium | C++, C, Rust, Asm | GN / Ninja | Extreme TU fan-out, Clang plugins, PCH, jumbo, ThinLTO |
| 6 | Firefox (Gecko / `mozilla-central`) | C++, C, Rust | `mach`/Mozbuild/Make/Ninja/Cargo | Mixed C++/Rust, unified builds, XPIDL/`bindgen`, PGO/LTO |
| 7 | LLVM / Clang / LLD (with MLIR) | C++ | CMake / Ninja | Templates, TableGen codegen, high link RAM/time |
| 8 | GCC | C++, C | Autotools / GNU Make | Multi-stage bootstrap (`stage1`–`stage3`), `insn-*` codegen |
| 9 | `rustc` (`rust-lang/rust`) | Rust, C++ | `x.py` / Cargo / CMake | Multi-stage bootstrap, huge crates, LLVM, proc macros |
| 10 | Zig compiler (`ziglang/zig` + LLVM) | Zig, C++ | `zig build` / CMake | First-priority Zig target; LLVM + self-hosted stages |

## Additional targets (40)

### Compilers and runtimes (3)

| # | Project | Languages | Build system | Stress test |
| --- | --- | --- | --- | --- |
| 11 | Swift (`swiftlang/swift`) | C++, Swift | CMake / Ninja | Large C++ frontend + custom LLVM/Clang |
| 12 | V8 | C++, Asm | GN / Ninja | Heavy templates, Torque, `mksnapshot` codegen |
| 13 | OpenJDK (HotSpot + JDK) | C++, Asm, Java | Autotools / GNU Make | Massive native JVM build, PCH, codegen |

### Browsers, engines, CAD, and simulation (10)

| # | Project | Languages | Build system | Stress test |
| --- | --- | --- | --- | --- |
| 14 | WebKit (WebKitGTK / WPE) | C++, C | CMake / Ninja | Unified C++ builds, IDL/protocol codegen |
| 15 | Servo | Rust, C++ | Cargo / `mach` | Large Rust graph, proc macros, `bindgen`, SpiderMonkey |
| 16 | Qt (incl. `qtwebengine`) | C++ | CMake / Ninja | `moc`/`uic`/`rcc` codegen, Chromium embed |
| 17 | Blender | C++, C | CMake / Ninja | Cycles kernels, USD/OpenVDB/Embree, templates |
| 18 | Godot Engine (editor + modules) | C++, C | SCons | Large monolithic C++ build on SCons |
| 19 | Open 3D Engine (O3DE) | C++ | CMake / Ninja | Reflection codegen, templates, unity/non-unity |
| 20 | Mesa 3D (full drivers) | C, C++, Rust | Meson / Ninja | LLVMpipe/RADV/ANV/Zink/Rusticl, Python codegen |
| 21 | MAME | C++ | GNU Make / GENie | Tens of thousands of drivers, huge link |
| 22 | FreeCAD | C++ | CMake / Ninja | OpenCASCADE, Qt, Coin3D, heavy templates |
| 23 | QGIS | C++ | CMake / Ninja | Qt, GDAL, templates, binding codegen |

### Databases and distributed storage (7)

| # | Project | Languages | Build system | Stress test |
| --- | --- | --- | --- | --- |
| 24 | MySQL / MariaDB | C++, C | CMake / Ninja | InnoDB/Boost templates, generated SQL/error headers |
| 25 | ClickHouse | C++ | CMake / Ninja | Extreme C++ templates, huge objects/RAM/link |
| 26 | MongoDB | C++, C | Bazel / SCons | Boost/Abseil templates, huge link/disk footprint |
| 27 | ScyllaDB | C++ | CMake / Ninja | C++20 coroutines/Seastar templates, high per-TU RAM |
| 28 | Ceph | C++ | CMake / Ninja | Deep Boost/template graphs, high RAM |
| 29 | Redpanda | C++ | CMake / Ninja | Seastar, C++20 coroutines, heavy templates |
| 30 | Apache Doris | C++ | CMake / Ninja | Vectorized execution templates, large deps |

### ML, HPC, and scientific computing (8)

| # | Project | Languages | Build system | Stress test |
| --- | --- | --- | --- | --- |
| 31 | PyTorch (`libtorch` CPU) | C++ | CMake / Ninja | Operator template matrix, ATen codegen |
| 32 | TensorFlow | C++, C | Bazel | Deep Bazel graph, protobuf/header codegen |
| 33 | OpenXLA (XLA) | C++ | Bazel | LLVM/MLIR, Eigen, protobuf |
| 34 | ONNX Runtime | C++ | CMake / Ninja | Wide kernel matrix, protobuf codegen |
| 35 | Eigen (full test suite) | C++ | CMake / Ninja | Header-only template instantiation stress |
| 36 | OpenCV (+ `opencv_contrib`) | C++, C | CMake / Ninja | Hundreds of modules, SIMD dispatch, PCH |
| 37 | Trilinos | C++ | CMake / Ninja | Multi-package HPC template instantiation |
| 38 | deal.II | C++ | CMake / Ninja | Extreme per-TU finite-element template cost |

### Operating systems, networking, and infrastructure (8)

| # | Project | Languages | Build system | Stress test |
| --- | --- | --- | --- | --- |
| 39 | AOSP | C, C++, Rust, Java | Soong / Ninja / Bazel | Extreme TU count, mixed languages, cross toolchains |
| 40 | QEMU (full targets) | C | Meson / Ninja | Dozens of target arches, generated headers |
| 41 | FreeBSD (`buildworld`/`buildkernel`) | C, C++, Asm | BSD `make` | Full OS toolchain/kernel/userland on BSD `make` |
| 42 | Envoy | C++ | Bazel | Protobuf/Abseil/BoringSSL graph |
| 43 | gRPC (C++) | C++ | CMake / Ninja, Bazel | Abseil, protobuf, re2, OpenSSL/BoringSSL, codegen |
| 44 | Boost (full libs + tests) | C++ | B2 (Boost.Build) | Heavy templates on non-standard driver |
| 45 | Node.js | C++, C | `configure`/GYP/Make | V8, OpenSSL, ICU, libuv, snapshot codegen |
| 46 | Electron | C++, C, Rust | GN / Ninja | Chromium + Node.js at full scale |

### Large Rust workspaces (4)

| # | Project | Languages | Build system | Stress test |
| --- | --- | --- | --- | --- |
| 47 | Bevy | Rust | Cargo | Deep crate graph, generics, proc macros |
| 48 | Polars | Rust | Cargo | Heavy dtype/feature monomorphization |
| 49 | Polkadot SDK (Substrate) | Rust, C++ | Cargo | Proc macros, Wasm, native C++ deps |
| 50 | RisingWave | Rust | Cargo | Slow clean builds, high RAM |

## Prerequisite: unmodified Linux From Scratch

Run stock **Linux From Scratch (LFS)** (cross-toolchain, temp tools, chroot bootstrap, final system, kernel) through Gust with zero recipe/Makefile edits:
- Transparent interception across changing `PATH`, sysroot, cross-target, and chroot boundaries preserving args, env, stdio, exit codes, and step order.
- Strict cache-key isolation across host, pass-1 cross, pass-2 temporary, and final native toolchains.
- Headless verification against pinned LFS version + tarball checksums, passing LFS sanity checks and matching unwrapped outputs (tests/chroot stay local), with traces proving worker placement/hits and separate paired timings.

## Final challenge: a bootable BLFS workstation

Extend verified LFS with [BLFS](https://www.linuxfromscratch.org/blfs/read.html) (graphics stack, KDE Plasma, Firefox, LibreOffice, and deps) from pinned matching systemd editions and stock book patches, then rebuild a package inside the guest:
1. Boot plain and Gust images in a headless native VM; verify KDE Plasma on headless compositor, local fixture in Firefox, LibreOffice headless doc conversion, and in-guest package rebuild.
2. Require byte parity on reproducible outputs (documenting upstream nondeterminism), trace-proven worker/cache use, generated-input invalidation, and separate cold/warm timings.

## Build driver and compiler gaps surfaced by this list

- **Additional drivers:** Kbuild, Meson/GN (via Ninja), Soong, GENie, SCons, Bazel, B2, BSD `make`, `mach`/Mozbuild, `x.py`, GYP.
- **Codegen/header amplification:** TableGen, `moc`/`uic`/`rcc`, protobuf, XPIDL/`bindgen`, ATen, Torque, `insn-*`, SIP, `autoconf.h`/`fixdep`.
- **Modes:** PCH, unity/jumbo builds, multi-stage bootstraps, Clang plugins, Rust proc macros/build scripts, Wasm cross-builds.
- **Resource envelope:** Extreme single-TU RAM (ClickHouse, ScyllaDB, Ceph, Redpanda, Trilinos, deal.II, Eigen) and huge local links alongside horizontally scaled compiles.
