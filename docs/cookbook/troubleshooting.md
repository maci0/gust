---
kind: cookbook
topic: troubleshooting
audience: users, operators, agents
---

# Troubleshooting

Check the installation first. This needs no network and suggests a fix for each problem.

```sh
gust doctor
```

Then ask Gust what it did. The trace names every decision and goes to stderr.

```sh
gust --trace zig build
```

Check whether the problem also happens without Gust.

```sh
gust --no-cache zig build
```

If the second command fails too, the problem is in the project or toolchain.

## Everything compiles again

| Trace shows | Reason | What to do |
| --- | --- | --- |
| `pass` with a reason | Gust could not verify the inputs, so Zig handled the call | Look up the reason below |
| `local` on each run with a different key | An input changes on every build, such as a generated timestamp | Make the generated file stable |
| `local` once, then `hit` | Normal first build | Nothing |
| No Gust lines at all | The command does not compile, or the build called a compiler by an absolute path | See [compiler wrappers](traditional.md) |

Common reasons on a `pass` line:

| Reason | Meaning |
| --- | --- |
| `computed import or embedded file` | The file name is not a plain string, so Gust cannot find the input in advance |
| `C import requires the local include environment` | The source uses `@cImport` |
| `external or private source dependency` | A source file is outside the project or in a private location |
| `symlink input` | An input is reached through a symbolic link |
| `unsupported argument` | Gust does not know how this option affects the result |
| `input changed during compilation` | A file was edited while it was compiling |

A program with C code can also show `local` with a reason that begins with `not cached`. Its result was used but not stored:

| Reason | What to do |
| --- | --- |
| `Zig took this result from its own cache` | Nothing. The next real compilation is stored |
| `… changed around the time of the build` | Nothing, unless a tool rewrites the file before every build |
| `the result contains the time of the build` | Remove `__DATE__`, `__TIME__` or `__TIMESTAMP__` from the source |
| `… includes files through the assembler` or `… uses a macro in __has_include` | Gust cannot know which files these read |

A `pass` is safe. You get Zig's ordinary result at ordinary speed. The [eligibility rules](../contracts/cli.md#eligibility) list what can be cached.

## Nothing runs on the workers

List the current selection.

```sh
gust workers list
```

Check the connections and toolchains.

```sh
gust workers check
```

| Message | Cause and fix |
| --- | --- |
| `No workers configured` | [Enroll your sessions](sortie.md#enroll-sessions-once) |
| `invalid worker` | Names of Sortie sessions must begin with `gust-`. For other machines, [set a provider](providers.md) |
| `different compiler or standard library` | The worker's Zig differs from yours. Use an official Linux x86-64 release on the client |
| `Zig version has no pinned archive` | Gust cannot install this version on a worker. Install the same Zig there yourself |
| `download Zig` | The worker could not reach ziglang.org, or lacks curl, tar or xz |
| `set GUST_WORKER_BIN` | The client is not Linux x86-64, or its binary was built without `-trimpath`. Use a release binary |
| The first remote build is slow | Opening sessions takes seconds. Later builds [reuse them](sortie.md#keep-sessions-open) |
| An SSH error | Run `ssh` to the gateway by hand. Gust uses batch mode and never asks for a password |
| `retrying … locally` | A worker failed during the build. The result is still correct. Check whether the session is running |
| `continuing without …` | A worker could not be opened. The build goes on without it. `gust workers check` shows the reason |

A hit in the client cache never contacts a worker. Neither does a build your machine can handle alone, because workers only receive the overflow. To see remote work, set `GUST_ROUTE=remote` and change a source file or use an empty `GUST_CACHE_DIR`.

### A Rust worker CPU lacks an instruction

A compiler or linker package optimized for the client's CPU can use instructions absent on the worker, even when both machines are x86-64. Gust detects an illegal-instruction failure, warns once per Cargo build, and runs the affected job on the client. To distribute these jobs, use a generic build of the same Rust toolchain and compatible native linker tools. Save the compiler with `gust workers set --rustc=/absolute/path/to/rustc NAME...`, using your enrolled session names, or set `GUST_RUSTC` for one invocation.

## A small build got slower

Gust adds a few milliseconds of startup work, so a tiny project can finish faster with plain Zig. With `GUST_ROUTE=remote`, a small object can also take longer to travel than to compile. Compare `--local`, `--no-cache` and the normal route on your project. The [measurements](../reports/shim.md) show where Gust helps.

## ccache, distcc or sccache is not used

Run the build with `--trace` and read the selected route. Gust uses only installed tools and never replaces a wrapper you configured. An explicit `CARGO_INCREMENTAL=1` disables automatic sccache. For CMake, [configure through Gust](traditional.md#cmake) so the generated build stores the launcher.

## The cache is too large or looks damaged

Keep the most recent results and remove the rest.

```sh
gust cache prune --max-size 10G
```

Check every stored file. Damaged entries are removed and compiled again when needed.

```sh
gust cache verify
```

## Start with an empty cache

Point one build at a new directory. Your normal cache stays as it is.

```sh
GUST_CACHE_DIR=$(mktemp -d) gust --trace zig build
```

## Report a problem

Include the output of `gust doctor`, the command, and the trace. Remove private paths and names first.
