---
kind: design
topic: larger Zig projects
audience: contributors
status: planned
---

# Prove Gust on real Zig projects

## Problem

The checks use a small example with four independent programs. Real projects have shared modules, generated sources, libraries, C code and hundreds of steps. Anything Gust cannot verify goes back to Zig, so it stays correct but gains nothing.

## Fixture

Add one generated project with a fixed seed and adjustable size. It has:

- a shared module used by many artifacts
- a tool that generates source during the build
- a static and a shared library with consumers
- unit tests, including one that fails on request
- embedded files, build options and nested packages
- one C source file and one system library
- paths with spaces and non-ASCII names

## Checks

1. Build with plain Zig and with Gust. Compare installed files, test results, exit status and errors.
2. Record how many actions were cached, compiled or passed through, with each reason. The expected counts are part of the test, so lost coverage fails it.
3. Repeat after editing a shared file, a generated input, a build option and `build.zig` itself, and after deleting outputs.
4. Repeat with 1 and 16 jobs, both supported Zig versions, and ELF, Mach-O, PE and WebAssembly targets. Foreign programs are inspected, never run.

## What follows

Rank the pass-through reasons by lost time on this fixture and on public Zig projects. Support the most expensive ones first. Likely candidates are C sources, packages in Zig's global package directory and system libraries.
