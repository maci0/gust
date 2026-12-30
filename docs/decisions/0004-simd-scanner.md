---
kind: decision
topic: SIMD source scanning
audience: contributors, release engineers
status: accepted
date: 2026-12-31
---

# 0004 · Use Go's SIMD package for the source scanner

## Context

Before Gust can cache a Zig compilation, it reads every source file to find imports and embedded files. The original scanner looked at one byte at a time with several comparisons each. On Zig's standard library it was about 21 times slower than hashing the same files, so it dominated input checking in larger projects.

Go 1.27 has two vector packages. Both need `GOEXPERIMENT=simd` at build time, and [their API may still change](../research/go-1.27.md).

## Decision

1. Skip ordinary text up to the next `/`, `\`, `"`, `'` or `@`. Only those bytes can begin a comment, a literal or a builtin call.
2. On x86-64, compare 32 bytes at once with `simd/archsimd`. Check for AVX2 when the program starts. The executable still supports every x86-64 processor.
3. Use a lookup table on other processors, on older x86-64 processors and in builds without the experiment.
4. Build releases with `GOEXPERIMENT=simd`. Allow only that experiment, and only with the pinned Go version.

## Consequences

- The scan is no longer a noticeable cost next to hashing. The [report](../reports/scanner.md) has the figures.
- An update of Go can break the vector file. The build then fails visibly, and removing the experiment returns to the table without changing results.
- The experiment applies to the whole program, including the standard library. Tests therefore run with and without it.
- The portable `simd` package would also cover ARM64. It offers no portable way to find the position of a match, so ARM64 uses the table for now.

## Safety

The original scanner remains in the tests as the reference. The faster one must report the same files and the same errors for every boundary position, 50,000 generated inputs, fuzzed input and the whole Zig standard library.
