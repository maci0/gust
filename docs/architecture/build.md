---
kind: architecture
topic: Zig build graph
audience: contributors
---

# How a Zig build runs

1. [The launcher](../../internal/app/app.go) resolves the installed Zig and reads its environment with `zig env`. A [small native Zig program](../../internal/zig/native.zig) asks the same standard library for the host target triple and CPU features. For a directly invoked compiler, that query [starts alongside `zig env`](../../internal/zig/native.go), and Gust uses the answer only if both ran the same executable. Scripts and relative path overrides run the query afterwards. Once `zig env` finishes, Gust verifies the toolchain fingerprint and, for a build graph, locates the runner in parallel. Every applicable check must succeed before the build starts. On Linux, later builds [reuse the environment, the CPU and the runner path](../../internal/zig/startup.go) until the compiler, a Zig setting, the C library, the kernel, the boot or the processor's features change. The toolchain fingerprint is checked in every build.
2. [Runner selection](../../internal/zig/tool.go) asks Zig 0.17 to locate its own Maker. Gust starts that executable with a private compiler shim as its `--zig=` argument. Zig 0.16 instead accepts a private copy of its standard build runner through `--build-runner`. The copy changes one assignment. The installed files stay untouched.
3. [The shim](../../internal/app/shim.go) sends each compile command over a private Unix socket to the process that launched the build. Configuration, package fetching, installation, running tests and running user programs stay with Zig. The shim can still execute the original compiler because it leaves stdin untouched until a complete result arrives.
4. [Planning](../../internal/zig/plan.go) resolves native targets per module and preserves explicit cross targets. [Dependency scanning](../../internal/zig/source.go) starts from declared module roots and recursively follows literal imports and embedded files. The [scanner](../../internal/zig/scan.go) skips plain text with [vector instructions](../decisions/0004-simd-scanner.md) where the processor has them. Gust hashes the ordered flags, source paths and bytes, compiler version and [toolchain fingerprint](../../internal/zig/fingerprint.go).
5. [The compiler adapter](../../internal/zig/compile.go) sends one update followed by exit over Zig's stdio protocol. It checks the file input report against the planned files. [The decoder](../../internal/zig/protocol.go) requires the matching version, output digest and a final empty error bundle. A zero process status alone is insufficient.
6. [The store](../../internal/store/store.go) keeps a checksummed action record and SHA-256 blobs for the entire digest directory. Restoration verifies the bytes and stages files before publishing. Outputs that are [already correct](../../internal/store/restore.go) stay in place. The shim returns the original protocol reply with the cache-hit bit set on a replay. Zig can then install, link against or execute its expected outputs.

Direct compilation uses the same plan. A direct `build-obj` can leave intermediate files in its digest directory. Only the primary object is copied to the requested path.

## Toolchain identity

The pure Zig path hashes the compiler, Zig standard library, compiler runtime and supporting files. Its metadata index skips `libc`, `libcxx`, `libcxxabi`, `libtsan` and `libunwind`. These directories were responsible for most of the cold metadata reads. If the compiler reports a dependency under one of them, Gust discards that result and hands the original invocation back to Zig. A changed compiler, file size, mode, modification time or status change time invalidates the memoized identity.

## Delivering a compiler reply

The [release build](../../scripts/build.sh) embeds a native [Zig shim](../../internal/shim/shim.zig) in Gust. Gust verifies its digest and stages it privately before use. Builds without this payload can use the equivalent Go entry point. Each invocation sends the working directory and argument vector over the private socket, with an explicit byte length and NUL separators. An empty response hands control to the original compiler. A full response carries Zig's binary messages. The shim reads the one-shot compiler request, forwards the complete response to the build runner and acknowledges delivery. The [shim measurements](../reports/shim.md) include both implementations.

A local miss rechecks the declared inputs after the compiler finishes and before saving an action. A remote reply, including a worker hit, gets the same check before installing any output. A concurrent edit forces ordinary Zig to handle the current inputs. Named imports take precedence over same-named files on disk, including for embedded data. A scan that would leave a module root or enter a symlink defers to Zig.

Zig may report a cache or library directory relative to the current project. Gust resolves these paths before starting any helper in a different directory. Maker discovery accepts quoted arguments for paths containing spaces, and checks the compiler, library, cache, digest and seed before launching anything.

## The build script

Zig 0.17 compiles `build.zig` into a program called `configurer`, together with a root file from its own library, the scripts of all packages and a generated list of dependencies. It uses the ordinary compiler, so the call reaches Gust like any other. On Linux, Gust [plans it](../../internal/zig/plan.go) as a normal action with two differences:

- **It never goes to a worker**, because the program only ever runs on the client.
- **Its root file is outside the project.** The toolchain fingerprint already covers it, so the action names it relative to the library instead of by its path.

Running the script is still up to Zig, and its result is never cached by Gust. Zig reopens a file it generated in its global cache. If that file is gone, Gust compiles the script again. The [smoke test](../../scripts/zig-smoke.sh) edits the script, an import and a package's script, and breaks the script. A [unit test](../../internal/zig/plan_test.go) covers the missing file.

Zig 0.16 compiles the script inside its own process, where Gust cannot see it. On macOS, the script links files that the toolchain fingerprint leaves out, so Zig handles it.

## C code and system libraries

Gust cannot list the headers and libraries of a C program before compiling it. It learns them from the compiler's report and the linker's output, and [stores them as notes](../../internal/zig/foreign.go) beside the result. The notes also name every place where a header or library was searched and not found. A later build uses the result only if every noted file has the same content and every empty place is still empty. The key of the notes covers the arguments, the project's location, the native system and the C compiler that Zig asks for the C library.

These programs compile on the client only. The [design](../designs/zig-c-code.md) explains what is not cached, and the [checker](../../scripts/ccodecheck/main.go) compares the notes with a system call trace of the compiler.

## Worker lifecycle

[The pool](../../internal/fleet/pool.go) opens a connection only on a cache miss. One session per machine carries [all jobs there](../designs/worker-slots.md) as numbered streams. When a build ends, the [keeper](../../internal/fleet/keep.go) can [hold the session for the next one](../designs/sessions.md). [The transport](../../internal/fleet/transport.go) verifies the worker executable by SHA-256 and uploads it on the same stream if absent. The worker verifies its Zig distribution before requesting any project files.

With a gateway, all streams share **one SSH connection**. The client starts a [relay](../../internal/relay/server.go) there with the same verified upload. For each machine, the relay runs `sortie exec` and copies bytes in both directions. Every stream has a window of 1 MiB per direction, so one that nobody reads stops alone. After a build, the relay keeps the idle workers, and the keeper holds the single connection. A lost relay is opened once more. If it cannot run at all, each machine gets its own SSH connection. If the login itself fails, Gust tries no other route to machines behind that gateway.

The launcher sends a greeting with only the stream version while the remote shell starts. A cached worker reads it immediately. On a miss the shell skips exactly that frame, advertises any patch-capable predecessor executable already cached on the worker, and requests an upload. When the client has a matching local copy of that predecessor, it sends a compact [binary delta](../../internal/delta/delta.go) reconstructed by `gust __patch`; otherwise Gust compresses the executable once for the pool, verifies it still matches the initial hash and sends the gzipped byte count and payload. The shell verifies the reconstructed or uploaded executable by SHA-256 and passes a second greeting to it.

Each job slot then begins with its own handshake: the protocol version, Zig version and toolchain fingerprint. The launcher waits for the matching fingerprint before sending any action. A session therefore serves any Zig version, and a changed toolchain is noticed in every build.

A session taken over from an earlier build skips the bootstrap. If it does not answer the greeting within five seconds, Gust opens a new one.

[The protocol](../../internal/worker/wire.go) (Protocol v9) exchanges size-bounded control frames compressed with a session sliding dictionary, solid `flate` input batches for small missing sources, and client-driven output fetches. Clients skip any output or large compiler-reply blob already verified in their local store and advertise compact 8-byte prefixes of candidate bases from their store. Workers resolve matching bases directly from their sharded blob directories and send the smallest of raw, `flate`, or binary delta. Intermediate LLVM `*_zcu.o` / `*_zcu.obj` scratch files beside linked Zig outputs are omitted during capture. The client validates every requested hash against the job before sending any source, validates the compiler reply before storing any output blob, rechecks the input snapshot and never sends the host's environment. The worker materializes the job in a fresh directory and recompiles if stored output is damaged. Inputs and outputs are verified against the action manifest.

A complete worker rejection leaves its stream usable. A broken connection removes the slot from this build. When the final slot fails, waiting compiles wake and use the local compiler. No cache entry certifies who built an object. Enroll only trusted workers.

## One shim for several compilers

The binary in [shim.zig](../../internal/shim/shim.zig) has two paths. Calls from Zig's build runner use the socket protocol above. The [delegation code](../../internal/shim/delegate.zig) uses the invoked name to recognize these other entry points.

| Entry point | Compiler source | Action |
| --- | --- | --- |
| C or C++ driver name | Resolved by Go before adding temporary aliases | Pass the real executable and arguments to the selected wrapper |
| `gust-cc` | First argument from CMake or the direct compiler CLI | Forward the whole compiler command |
| `gust-rustc` | First argument from Cargo or the direct Rust CLI | Forward rustc and its arguments to sccache or the Rust coordinator |
| A named cache tool or CMake inside a Make or Ninja recipe | Original program on the search path | Remove temporary aliases so explicit commands run normally |

The [Go launcher](../../internal/traditional/run.go) selects a route once and passes it through child-only environment variables. The native shim removes those variables and its directory from the search path before replacing its process image. A missing automatic wrapper allows a direct compiler call. Once a wrapper starts, its status is final. Gust never retries a compiler error as a successful cache hit.

Outside Gust, a CMake launcher recorded in a generated tree executes the original compiler directly. The [wrapper guide](../cookbook/traditional.md) explains when launchers are installed and what is left to the project.

## Direct Rust actions

Cargo starts the wrapper with the original rustc command. The wrapper asks the local coordinator over a private socket. The coordinator accepts libraries and supported links, uses rustc to discover source and environment dependencies, and checks the resulting paths before hashing files. The action key also covers the compiler, standard library, arguments and compiler runtime libraries. The Rust worker uses the same verified blob transport as Zig.

The worker mounts its verified Rust toolchain and the staged inputs at the original paths inside a private namespace. A successful result must report the same Rust dependencies and the expected library, metadata and dep-info. The coordinator rechecks its inputs and restores the files before the wrapper writes rustc's artifact messages. An unsupported invocation or unusable result leaves the original local rustc invocation in charge of diagnostics and exit status.
