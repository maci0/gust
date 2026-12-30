---
kind: decision
topic: unit of distribution
audience: contributors
status: accepted
date: 2026-12-30
---

# 0001 · Distribute whole compiler invocations

Zig analyzes a root module and its imported modules together. A file import does not introduce an independent object build. Treating every Zig file like a C translation unit would change compilation semantics.

The build runner already orders separate libraries, executables, tools and tests according to their dependencies. Intercept its calls to the compiler. This preserves ordering and permits parallel work across independent artifacts. A single executable with a thousand imports is still one job unless its project defines additional compilation steps.

A wrapper placed first on `PATH` alone misses the absolute compiler path passed by the runner. Starting the installed runner with a private shim preserves the project and avoids system-wide installation changes. See [the implementation map](../architecture/build.md).
