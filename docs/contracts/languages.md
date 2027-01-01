---
kind: contract
topic: supported programming languages
audience: users, operators
---

# Supported programming languages

Prefix your usual build command with `gust`. Your build tool still controls the build graph. Gust can reuse successful compiler outputs and send eligible compilations to [trusted workers](../cookbook/sortie.md). The compiler and flags determine which actions qualify.

| Language and toolchain | Start with | Reuse and distribution |
| --- | --- | --- |
| Zig | `gust zig build` | Gust caches eligible program, library and test compilations. Direct workers use a matching Linux x86-64 Zig distribution. The build runner and test execution stay on the client. See [Zig worker setup](../cookbook/sortie.md). |
| C and C++ with GCC | `gust make`, `gust ninja`, `gust cmake` or `gust makepkg` | Gust caches eligible compilations and can run them on enrolled workers. The direct route needs Linux x86-64 on both sides and Bubblewrap on the workers. Linking stays on the client. See [GCC workers and supported flags](../cookbook/traditional.md#workers-for-c-and-c). |
| C and C++ with Clang | The same build commands, or `gust clang` and `gust clang++` | Gust can use installed caches and configured distcc where eligible. See [backend selection](../cookbook/traditional.md#c-and-c-backend-selection) and [distcc over Sortie](../cookbook/distcc.md). |
| C and C++ with Cosmopolitan | `gust cosmocc`, `gust cosmoc++`, or a wrapped Make, Ninja or CMake build | Gust's local cache stores and restores both architecture slices of a fat object together. See [Cosmopolitan](../cookbook/traditional.md#cosmopolitan-cosmocc). |
| Rust | `gust cargo build` | Gust caches eligible Cargo actions and can send supported native Linux x86-64 Rust compilations and links to enrolled workers with Bubblewrap. Build scripts execute on the client. Direct `gust rustc` can use installed sccache. See [Cargo and rustc](../cookbook/traditional.md#cargo-and-rustc). |

For a build with workers enrolled, increase the build tool's job count above the client's local slots so GCC and Cargo can send overflow to workers. Add `--trace` before the tool name to see which eligible actions ran remotely, hit a cache or ran on the client. See [the trace reference](cli.md) for event details.

## Planned coverage

The [roadmap](../roadmaps/plan.md) tracks direct Clang and C/C++ cross-compiler workers, Go, C3, Fil-C, Hare and Rebrew's legacy MSVC toolchains. See the [target project list](../roadmaps/target-projects.md) for whole-build verification goals.
