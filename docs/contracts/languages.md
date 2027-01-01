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
| AArch64 Linux C with GCC | `gust make ARCH=arm64 CROSS_COMPILE=aarch64-linux-gnu-` | With the GCC worker route enabled, the bare `aarch64-linux-gnu-gcc` driver can send eligible compilations to x86-64 Linux workers. Host tools, links and native CPU selections stay local. See [cross verification](../cookbook/traditional.md#workers-for-c-and-c). |
| C and C++ with Clang | The same build commands, or `gust clang` and `gust clang++` | Gust can use installed caches and configured distcc where eligible. See [backend selection](../cookbook/traditional.md#c-and-c-backend-selection) and [distcc over Sortie](../cookbook/distcc.md). |
| C and C++ with Cosmopolitan | `gust cosmocc`, `gust cosmoc++`, or a wrapped Make, Ninja or CMake build | Gust's local cache stores and restores both architecture slices of a fat object together. See [Cosmopolitan](../cookbook/traditional.md#cosmopolitan-cosmocc). |
| Rust | `gust cargo build` | Gust caches eligible Cargo actions and can send supported native Linux x86-64 Rust compilations and links to enrolled workers with Bubblewrap. Build scripts execute on the client. Direct `gust rustc` can use installed sccache. See [Cargo and rustc](../cookbook/traditional.md#cargo-and-rustc). |
| Go 1.27 | `gust go build -trimpath ./...` | On Linux amd64, workers with Bubblewrap can compile and assemble [eligible packages](../cookbook/traditional.md#go-packages). Go retains its own cache, cgo and linker. |
| Hare | `gust hare build` | [Hare 0.26.3](../cookbook/traditional.md#hare) on Linux x86-64 can cache and distribute module and QBE compilation. The assembler, linker and test runner stay local. |
| C3 | `gust c3c build` | [Static Linux x86-64 C3 0.8.7](../cookbook/traditional.md#c3) can reuse freestanding executables and named objects. Portable objects can compile on trusted Bubblewrap workers. |
| C and C++ with legacy MSVC | `gust rebrew verify` or `gust cmake --build build` | Installed Rebrew runs locally by default. The [experimental worker route](../cookbook/traditional.md#rebrew) accepts a pinned stock 6.195.0 client or cooperative producer and requires compatible workers with matching images. |
| JVM projects | `gust gradle build`, `gust mvn package` or `gust sbt compile` | [Delegated](../cookbook/traditional.md#jvm-builds). The build tool manages compilation and its own caches. Gust performs no JVM caching or distribution. |
| Swift and Clang through SwiftPM or Xcode | `gust swift build` or `gust xcodebuild` | [Local delegation](../cookbook/traditional.md#swift-package-manager-and-xcode). The build tool owns generated files and caches. Xcode requires macOS. |

GCC and Cargo can send overflow to workers when the build has more jobs than local slots. Gust adjusts eligible top-level Make and CMake builds automatically. For Cargo, set the job count explicitly if needed. Use [`--trace`](cli.md) before the tool name to see cache hits and placement.

Builds in any language through [Bazel and Buck2](../cookbook/traditional.md#bazel-and-buck2) use the native client's own execution service. These invocations do not qualify for Gust worker placement.

### Zig shared libraries

Linux clients can cache `build-exe` with an explicit project `.so` and `-rpath`, or a dotted numeric version such as `.so.1.98.0`. Gust preserves the loader path exactly. The [consumer link](../designs/project-coverage.md#cache-linux-shared-library-consumers) stays on the client. Zig handles external or symlinked inputs, text scripts and ambiguous runtime paths such as unquoted whitespace in the linker log. Direct `zig run` with these shared library arguments stays with Zig so `$ORIGIN` resolves from its original executable directory.

## Planned coverage

The [roadmap](../roadmaps/plan.md) tracks direct Clang, further C/C++ cross-compiler workers, wider Go support, Fil-C and Rebrew's legacy MSVC toolchains. See the [target project list](../roadmaps/target-projects.md) for whole-build verification goals.
