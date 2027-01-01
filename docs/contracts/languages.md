---
kind: contract
topic: supported programming languages
audience: users, operators
---

# Supported programming languages

Prefix your usual build command with `gust`. Your build tool still controls the build graph. Gust can reuse successful compiler outputs and send eligible compilations to [trusted workers](../cookbook/sortie.md). The compiler and flags determine which actions qualify.

| Language and toolchain | Start with | Reuse and distribution |
| --- | --- | --- |
| Zig | `gust zig build` | Gust caches eligible program, library and test compilations. Direct workers use a matching Linux x86-64 Zig distribution. The build runner, test execution and [Zig 0.17.1 header translation](../designs/zig-c-code.md#translate-c-headers) stay on the client. See [Zig worker setup](../cookbook/sortie.md). |
| C and C++ with GCC | `gust make`, `gust ninja`, `gust cmake` or `gust makepkg` | Gust caches eligible compilations and can run them on enrolled workers. The direct route needs Linux x86-64 on both sides and Bubblewrap on the workers. Linking stays on the client. See [GCC workers and supported flags](../cookbook/traditional.md#workers-for-c-and-c). |
| AArch64 and little-endian MIPS Linux C and C++ | `gust make ARCH=arm64 CROSS_COMPILE=aarch64-linux-gnu-` or `gust make CC=mipsel-linux-gnu-gcc CXX=mipsel-linux-gnu-g++` | The GCC worker route recognizes bare `gcc` and `g++` drivers with either prefix. Cross links and native CPU selections stay local. See [cross verification](../cookbook/traditional.md#workers-for-c-and-c). |
| C and C++ with Clang | The same build commands, or `gust clang` and `gust clang++` | Linux x86-64 builds can cache or distribute native and AArch64 Linux GNU compiles on [Clang workers](../cookbook/traditional.md#clang-workers). Direct compiler commands normally use [installed wrappers](../cookbook/traditional.md#c-and-c-backend-selection), including [configured distcc](../cookbook/distcc.md). Enrolled workers can also handle direct compiles with `GUST_ROUTE=remote`. |
| C and C++ with Cosmopolitan | `gust cosmocc`, `gust cosmoc++`, or a wrapped Make, Ninja or CMake build | Gust's local cache stores and restores both architecture slices of a fat object together. See [Cosmopolitan](../cookbook/traditional.md#cosmopolitan-cosmocc). |
| C and C++ with Fil-C | `gust filcc`, `gust fil++` or a wrapped build | Local caching and Linux x86-64 workers for the [Fil-C 0.687 musl distribution](../cookbook/traditional.md#fil-c). The package's Clang aliases use the same Fil-C checks. Links stay local. |
| Rust | `gust cargo build` | Gust caches eligible Cargo actions and can send supported native Linux x86-64 Rust compilations and links to enrolled workers with Bubblewrap. Build scripts execute on the client. Direct `gust rustc` can use installed sccache. See [Cargo and rustc](../cookbook/traditional.md#cargo-and-rustc). |
| C and C++ with legacy MSVC | `gust rebrew verify` or `gust cmake --build build` | Installed Rebrew runs locally by default. The [experimental worker route](../cookbook/traditional.md#rebrew) requires a compatible Rebrew producer and matching worker images. |

GCC, Clang, Fil-C and Cargo can send overflow to workers when the build has more jobs than local slots. Gust adjusts eligible top-level Make and CMake builds automatically. For Cargo, set the job count explicitly if needed. Use [`--trace`](cli.md) before the tool name to see cache hits and placement.

## Planned coverage

The [roadmap](../roadmaps/plan.md) tracks direct Clang, further C/C++ cross-compiler workers, Go, C3, Hare and Rebrew's legacy MSVC toolchains. See the [target project list](../roadmaps/target-projects.md) for whole-build verification goals.
