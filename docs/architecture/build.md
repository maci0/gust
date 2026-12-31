---
kind: architecture
topic: Zig build graph
audience: contributors
---

# How a Zig build runs

1. [The launcher](../../internal/app/app.go) resolves the installed Zig and reads its environment. It starts three independent checks in parallel. A [small native Zig program](../../internal/zig/native.zig) asks the same standard library for the host target triple and CPU features. At the same time Gust verifies the toolchain fingerprint and, for a build graph, locates the runner. Every applicable check must succeed before the build starts. The CPU query runs every time.
2. [Runner selection](../../internal/zig/tool.go) asks Zig 0.17 to locate its own Maker. Gust starts that executable with a private compiler shim as its `--zig=` argument. Zig 0.16 instead accepts a private copy of its standard build runner through `--build-runner`. The copy changes one assignment. The installed files stay untouched.
3. [The shim](../../internal/app/shim.go) sends each compile command over a private Unix socket to the process that launched the build. Configuration, package fetching, installation, running tests and running user programs stay with Zig. The shim can still execute the original compiler because it leaves stdin untouched until a complete result arrives.
4. [Planning](../../internal/zig/plan.go) resolves native targets per module and preserves explicit cross targets. [Dependency scanning](../../internal/zig/source.go) starts from declared module roots and recursively follows literal imports and embedded files. Gust hashes the ordered flags, source paths and bytes, compiler version and [toolchain fingerprint](../../internal/zig/fingerprint.go).
5. [The compiler adapter](../../internal/zig/compile.go) sends one update followed by exit over Zig's stdio protocol. It checks the file input report against the planned files. [The decoder](../../internal/zig/protocol.go) requires the matching version, output digest and a final empty error bundle. A zero process status alone is insufficient.
6. [The store](../../internal/store/store.go) keeps a checksummed action record and SHA-256 blobs for the entire digest directory. Restoration verifies the bytes and stages files before publishing. The shim returns the original protocol reply with the cache-hit bit set on a replay. Zig can then install, link against or execute its expected outputs.

Direct compilation uses the same plan. A direct `build-obj` can leave intermediate files in its digest directory. Only the primary object is copied to the requested path.

## Toolchain identity

The pure Zig path hashes the compiler, Zig standard library, compiler runtime and supporting files. Its metadata index skips `libc`, `libcxx`, `libcxxabi`, `libtsan` and `libunwind`. These directories were responsible for most of the cold metadata reads. If the compiler reports a dependency under one of them, Gust discards that result and hands the original invocation back to Zig. A changed compiler, file size, mode, modification time or status change time invalidates the memoized identity.

## Delivering a compiler reply

The [release build](../../scripts/build.sh) embeds a native [Zig shim](../../internal/shim/shim.zig) in Gust. Gust verifies its digest and stages it privately before use. Builds without this payload can use the equivalent Go entry point. Each invocation sends the working directory and argument vector over the private socket, with an explicit byte length and NUL separators. An empty response hands control to the original compiler. A full response carries Zig's binary messages. The shim reads the one-shot compiler request, forwards the complete response to the build runner and acknowledges delivery. The [shim measurements](../reports/shim.md) include both implementations.

A local miss rechecks the declared inputs after the compiler finishes and before saving an action. A remote reply, including a worker hit, gets the same check before installing any output. A concurrent edit forces ordinary Zig to handle the current inputs. Named imports take precedence over same-named files on disk, including for embedded data. A scan that would leave a module root or enter a symlink defers to Zig.

Zig may report a cache or library directory relative to the current project. Gust resolves these paths before starting any helper in a different directory. Maker discovery accepts quoted arguments for paths containing spaces, and checks the compiler, library, cache, digest and seed before launching anything.

## Worker lifecycle

[The pool](../../internal/fleet/pool.go) opens a connection only on a cache miss and prefers an idle worker that previously built the same target without delaying parallel dispatch. One slot represents one Sortie session. [The transport](../../internal/fleet/transport.go) verifies the worker executable by SHA-256 and uploads it on the same stream if absent. The worker verifies its Zig distribution before requesting any project files.

The launcher sends a length-prefixed handshake containing only the protocol version, Zig version and toolchain fingerprint while the remote shell starts. A cached worker reads it immediately. On a miss the shell skips exactly that frame, advertises any patch-capable predecessor executable already cached on the worker, and requests an upload. When the client has a matching local copy of that predecessor, it sends a compact [binary delta](../../internal/delta/delta.go) reconstructed by `gust __patch`; otherwise it compresses the executable once for the pool, verifies it still matches the initial hash and sends the gzipped byte count and payload. The shell verifies the reconstructed or uploaded executable by SHA-256 and passes a second handshake to it. The launcher waits for the matching fingerprint before sending any action.

[The protocol](../../internal/worker/wire.go) (Protocol v2) exchanges size-bounded control frames compressed with a session sliding dictionary, solid `flate` input batches for small missing sources, and client-driven output fetches. Clients skip any output or large compiler-reply blob already verified in their local store and advertise compact 8-byte prefixes of candidate bases from their store. Workers resolve matching bases directly from their sharded blob directories and send the smallest of raw, `flate`, or binary delta. Intermediate LLVM `*_zcu.o` / `*_zcu.obj` scratch files beside linked outputs are omitted during capture. The client validates every requested hash against the job before sending any source, validates the compiler reply before storing any output blob, rechecks the input snapshot and never sends the host's environment. The worker materializes the job in a fresh directory and recompiles if stored output is damaged. Inputs and outputs are verified against the action manifest.

A complete worker rejection leaves its stream usable. A broken connection removes the slot from this build. When the final slot fails, waiting compiles wake and use the local compiler. No cache entry certifies who built an object. Enroll only trusted workers.

## One shim for several compilers

The binary in [shim.zig](../../internal/shim/shim.zig) has two paths. Calls from Zig's build runner use the socket protocol above. The [delegation code](../../internal/shim/delegate.zig) uses the invoked name to recognize these other entry points.

| Entry point | Compiler source | Action |
| --- | --- | --- |
| C or C++ driver name | Resolved by Go before adding temporary aliases | Pass the real executable and arguments to the selected wrapper |
| `gust-cc` | First argument from CMake or the direct compiler CLI | Forward the whole compiler command |
| `gust-rustc` | First argument from Cargo or the direct Rust CLI | Forward rustc and its arguments to sccache |
| A named cache tool or CMake inside a Make or Ninja recipe | Original program on the search path | Remove temporary aliases so explicit commands run normally |

The [Go launcher](../../internal/traditional/run.go) selects a route once and passes it through child-only environment variables. The native shim removes those variables and its directory from the search path before replacing its process image. A missing automatic wrapper allows a direct compiler call. Once a wrapper starts, its status is final. Gust never retries a compiler error as a successful cache hit.

Outside Gust, a CMake launcher recorded in a generated tree executes the original compiler directly. The [wrapper guide](../cookbook/traditional.md) explains when launchers are installed and what is left to the project.
