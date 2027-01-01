---
kind: report
topic: native Rust linker selection and runtime compatibility
audience: users, contributors
date: 2027-01-01
---

# Native Rust links

**Keep the default for this workload.** Stock Rust already used LLD. Explicit selection added overhead, mold needed a retry and Wild could not preserve external symbol bindings.

## Correctness

On Arch Linux x86-64, Rust and Cargo 1.100.1 selected GCC 16.2.1 and LLD 23.1.7. A [local offline Cargo fixture](../../scripts/rustlink/check.sh) links Rust with a C archive, a constructor and thread-local storage. Each route checked the result after an edit, defined C and program symbols, interpreter, library dependencies and versions, hardening flags, stack permissions and RELRO.

| Request | Observed result |
| --- | --- |
| Default | No Gust linker selection |
| LLD | Selected, ELF marker confirmed, no fallback |
| mold 3.0.0 | Candidate rejected for an unused library version. Original driver succeeded |
| Wild 0.11.0 | Original driver retained before linking against external libraries |

The [underlying probes](../research/rust.md#runtime-version-requirements) found that mold raised the required glibc version from 2.34 to 2.39 on a minimal program. Wild changed symbol bindings. The guarded direct Rust builds for all three settings and `auto` matched the original LLD sample byte for byte. This does not establish general binary identity between linkers.

An offline worker fixture requested remote placement. The coordinator reported `opt-in Rust link on client`, the program returned the expected result and the fixture recorded zero attempts to contact a worker.

The [mixed Cargo workspace check](../cookbook/verification.md#cargo-workspace) used one simulated worker, two libraries, a procedural macro and a program. With default settings all four compiled remotely, then all four hit the cache. With LLD requested after a library edit, the edited library compiled remotely, two artifacts hit the cache and the final link ran locally without retry. Outputs matched plain Cargo byte for byte. Macro edits, compiler diagnostics and simulated worker loss also passed.

Changing the preference on a fresh Cargo target performed no link. A custom Cargo driver ran and a direct `-Clinker` survived. Both a Cargo build script and a direct `-Clink-args` wrote the requested symbol maps. AArch64 metadata diagnostics and status matched plain rustc. A missing symbol produced the original linker error and rustc status 1 after the retry. The diagnostic comparison normalizes only rustc's random temporary directory and removes Gust trace events. No foreign binaries or workers ran.

## Edited build measurements

Median of nine single-input edits per route in rotating order. Local Go-only Gust with JSON tracing, Cargo incremental builds, two jobs, warm toolchains, probes and project caches. Linux x86-64, Ryzen 9 7950X, shared host under concurrent load. GNU time rounds to 10 ms. CPU sums user and system for each run before taking the median.

| Route | Wall ms | CPU ms | Peak RSS KiB | Read blocks | Written blocks |
| --- | ---: | ---: | ---: | ---: | ---: |
| Plain Cargo | 130 | 130 | 145,884 | 0 | 1,240 |
| Gust default | 100 | 90 | 146,112 | 0 | 1,224 |
| Gust LLD | 150 | 160 | 145,808 | 0 | 1,280 |
| Gust mold with retry | 230 | 150 | 145,700 | 0 | 1,280 |
| Gust Wild bypass | 150 | 150 | 144,644 | 0 | 1,280 |

LLD took 1.50× the default Gust time and 1.15× plain Cargo time. Peak RSS fell 0.21% against default Gust. The other preferences also lost time. Neither the 10,000× speed target nor the 99% resource reduction was met. A new compilation still runs the real compiler. A cache hit still checks inputs and restores verified outputs. No Gust cache hit or network transfer was involved here.

## Reproduce

Use a Linux x86-64 native GNU Rust installation, Cargo, GCC with C and C++, binutils and GNU time. Install the candidate linkers on `PATH`. The fixture skips absent LLD or mold drivers and tests Wild's library guard independently of installation.

```sh
scripts/headless.sh go build -o .scratch/gust ./cmd/gust
scripts/headless.sh bash scripts/rustlink/check.sh .scratch/gust 9
```

Omit the round count to check only correctness. The same check runs under `make traditional-smoke`. Other Rust distributions, bundled LLD, large workspaces and larger debug builds still need qualification.
