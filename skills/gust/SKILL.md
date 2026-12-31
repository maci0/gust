---
name: gust
description: Use Gust to speed up Zig, C, C++ and Rust builds with a verified cache and other machines as workers. Covers prefixing build commands, reading traces, enrolling workers, checking where work ran and recovering from failures. Use when a project is built with gust, or when asked to cache or distribute a build.
---

# Build with Gust

Put `gust` in front of the project's normal build command. Keep every argument as it is.

```sh
gust zig build test
```

The exit status, compiler errors and test results are those of the original tool. Judge the build by its exit status.

## Pick a command

| Project | Command |
| --- | --- |
| Zig | `gust zig build` |
| Make | `gust make -j8` |
| CMake | `gust cmake -S . -B build`, then `gust cmake --build build` |
| Ninja | `gust ninja` |
| Cosmopolitan | `gust cosmocc …` or `gust make -j8` (verified local cache for fat and cross objects) |
| Cargo | `gust cargo build` |
| Rebrew | `gust rebrew …` (Rebrew owns the compiler and sandbox) |

For Rebrew, `--trace=json` emits `rebrew_delegate` with the reason for passing the invocation through.

For Gust's own commands, `gust schema` lists every option, result field and error as JSON. With `--json`, a failure prints an error object with a `hint` as the last line of stderr.

## See what happened

For Zig, request JSON events on stderr.

```sh
gust --trace=json zig build 2> gust-trace.jsonl
```

Compiler messages also use stderr, so parse only lines that begin with `{`.

| `event` | Meaning |
| --- | --- |
| `hit` | Restored from the local cache |
| `local` | Compiled on this machine |
| `remote` | Handled by `worker`. `cached` is true if the worker already had the result |
| `retry` | A worker failed and the action is compiling locally |
| `script` | `build.zig` was compiled, or restored if `cached` is true. Not in the totals |
| `unavailable` | `worker` could not be opened. The build continues without it |
| `pass` | Returned to the original compiler. `reason` says why |
| `cache` | A cache maintenance message in `reason` |
| `summary` | Totals for the build |

Check for `remote` events to verify distribution. Your machine compiles first, so a small build has none. Cargo uses workers only with more jobs than CPUs, for example `gust cargo build -j 32`. Direct Rust events use `command: "rustc"`; read each `local` reason for Cargo fallback. Use `GUST_ROUTE=remote` to test fixed remote placement and `--trace` to see wrapper selection.

For Rust link measurements, use `--trace=json`. Compare `compile_ms` with `send_ms`, `receive_ms`, `queue_ms` and `tool_setup_ms`. Use `wire_sent_bytes` and `wire_received_bytes` for compressed stream traffic and `tool_sent_bytes` to check whether a worker already had the compiler runtime.

## Use Sortie workers

Check the existing selection first.

```sh
gust workers list
gust workers check
```

If the user has given you sessions, enroll exactly those names.

```sh
gust workers set gust-1 gust-2
```

- `gust workers check` also opens the sessions. Later commands reuse them for ten idle minutes. Run `gust workers disconnect` to close them.
- Use `gust workers list --json` or `check --json` from a script. Both include the saved Rust compiler.
- Save a generic Rust compiler for Cargo with `gust workers set --rustc=/absolute/path/to/rustc NAME...` when the system compiler requires CPU instructions the workers lack. `GUST_RUSTC` overrides the saved path for one build. Explicit Cargo compiler choices take precedence.
- Cargo opens up to four Sortie connections per worker as needed. They share the worker cache and compile capacity, and close at build end.
- Use only sessions the user allocated, with names beginning with `gust-`.
- Never start, stop or release a machine as part of a build.
- Source files are sent to workers, and their output runs locally. Enroll trusted machines only.
- Use `gust --local` when source must stay on this machine.

## When something goes wrong

1. Run `gust doctor --json`. Follow the `fix` of any check whose `status` is `problem`.
2. Run the build again with `--trace` and read the reason.
3. Run with `--no-cache`. If that also fails, fix the project or toolchain.
4. Run `gust workers check` if remote work is missing.

A `pass` or `retry` line is not a build failure. Do not edit `build.zig`, a Makefile or compiler settings to make Gust work.

Full documentation starts at the [index](../../docs/INDEX.md). See [troubleshooting](../../docs/cookbook/troubleshooting.md) and the [command reference](../../docs/contracts/cli.md).
