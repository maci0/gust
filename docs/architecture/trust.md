---
kind: architecture
topic: trust and privacy
audience: users, operators, contributors
---

# What Gust trusts and what leaves your machine

Gust protects against accidents, damaged files and stale results. **It does not protect you from a malicious worker.** A worker returns object code and executables that your build then links and runs. Enroll only machines you would allow to run code on your computer.

## What leaves the machine

| Route | Sent | Destination |
| --- | --- | --- |
| Local build, client cache hit | Nothing | |
| Zig on enrolled workers | Compiler arguments, plus the source and embedded files the compilation needs | The worker you enrolled |
| First use of a worker | The Gust executable, Zig version and toolchain fingerprint | The worker you enrolled |
| First use of a gateway | The Gust executable. It runs there as a [relay](../decisions/0005-relay.md), opens no port, stores no project files and ends with the connection | The SSH host you set with `--via` |
| C and C++ on workers | Sources, every header read or tested for, GCC and its libraries, arguments and a fixed list of compiler variables | Selected sessions |
| C and C++ through distcc | Preprocessed source, paths and arguments, as defined by distcc | Configured distcc hosts or selected sessions |
| Rust on enrolled workers | The compiler and its runtime, declared source and library files, arguments and paths, and Cargo-provided compile-time values | The worker you enrolled |
| Rust through sccache | Whatever your sccache settings allow | sccache's configured storage |
| `gust update` | An anonymous request for release files. Your GitHub CLI login is used only if that fails | GitHub |

Gust has no telemetry. A build never checks for updates. A new worker may download a pinned Zig archive from ziglang.org and verify its SHA-256.

Gust sends only declared files and supported compile-time values. A worker can request a file only by a hash that the job already declared.

For direct Rust builds, a compile-time value inherited unchanged from Gust's startup environment keeps that job local. Gust can send values added by Cargo or emitted by a build script. A procedural macro consumer also sends its package files, workspace manifest and compatible macro libraries. Only enroll workers you trust with your build inputs.

An embedded file is an input. If your program embeds a secret with `@embedFile`, a remote compilation needs that file and receives it. Use `--local` for that build.

## Checks on every result

- The worker must report the matching compiler version and toolchain fingerprint before it receives any source.
- Inputs and outputs are checked against SHA-256 manifests with size limits.
- The client checks its sources again before accepting a result. An edit made during the build discards the reply.
- Cache entries are verified when they are read. A damaged entry becomes a miss.
- Outputs are copied. Your build tree never receives a writable link into the cache.

These checks detect corruption and mismatched toolchains. They do not prove that a worker ran the compiler honestly.

## Local boundaries

The shim talks to Gust over a Unix socket in a private directory. Gust opens no network port. Kept worker sessions use another private socket that only your user can reach. Worker traffic uses the standard streams of `sortie exec`, through SSH when a gateway is set.

Worker selection comes from your user configuration, environment or command line, never from the project. Gust does not start, stop or release Sortie machines.
