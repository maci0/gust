---
kind: design
topic: Hare compilation on Gust workers
audience: contributors
status: implemented
---

# Keep Hare in charge of the build

Use [Hare's own graph and cache](../research/hare.md) for `gust hare build`. On Linux x86-64, intercept default `harec` and `qbe` lookups with private launchers named and timestamped like the original tools. Use Gust directly as interpreter so namespace variables survive. Strip the temporary search path before executing the original compiler. Preserve driver arguments, concurrency, locks, messages, cache publication and linking. Pass explicit tool selections, unsupported flags, other subcommands and `--no-cache` through unchanged.

## Compiler contract

- Admit only known invocations with named files, explicit target and verified native binaries. Key each stage by format, tool and runtime digests, target, namespace, validated `SOURCE_DATE_EPOCH` and ordered input names and hashes. Recheck inputs and tool identity before accepting results.
- For `harec`, follow the initial imports in every source and recursively in imported typedefs. Supply only those files and reconstruct the relevant `HARE_TD_*` settings. Preserve the relative source names under `-M`. Return SSA and typedefs as a pair, including empty typedef files.
- For QBE, require a verified producer in this build. Match the SSA bytes read for dispatch to the digest captured from local compilation or exact restored bytes before normalizing debug paths. Map client paths in debug directives to private names and restore the exact local spelling on return. Keep unsupported path forms and replaced SSA local.
- Run the assembler locally. Its DWARF includes the working directory and handwritten assembly can include extra files. Keep linking and program or test execution local.
- Use the native compiler socket, verified store, fleet scheduler, hash-request protocol and Bubblewrap. Stage only the selected tools and runtime libraries. Never transmit launcher environment, cache roots or checkout prefixes. Accept only silent successes with the expected manifest. On unsupported input, diagnostics, worker failure or failed validation, run the real compiler with its original arguments.

## Acceptance

Compare public upstream `cmd/parsechk` and a small multi-module build against plain Hare. Force worker placement on misses. Verify output bytes, clean replay, native no-op, typedef and source edits, errors, explicit overrides and worker outage. Separate the original Hare cache from Gust's cache in measurements. Live placement needs an assigned fleet.
