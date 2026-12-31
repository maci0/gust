---
kind: report
topic: Rust compiler inputs and failed outputs
audience: contributors
date: 2026-12-30
---

# What Rust dependency files can tell Gust

**A cache keyed by compiler arguments and the files listed in Rust dep-info can return a stale library.** Replacing an external crate at the same path left the entire dep-info file unchanged while both consumer outputs changed. A separate failed compilation still wrote and announced dep-info.

This experiment describes ordinary rustc dep-info. The direct Rust worker uses a separate scan with binary dependency reporting to discover reachable external crates. See [Traditional compiler tools](../cookbook/traditional.md) for current eligibility.

## Reproduce offline

Run the [probe](../../scripts/rustcheck/main.go) from the Gust root with Go and a locally installed Rust compiler. It creates a private temporary directory, compiles synthetic libraries and removes the directory on exit. It uses no Cargo project and never executes the libraries.

```sh
GOTOOLCHAIN=local GOPROXY=off scripts/headless.sh go run ./scripts/rustcheck
```

Use `-rustc` to select a compiler executable and `-tmp` to choose the parent directory. The compiler receives a fresh home and a minimal environment. If your usual command is a proxy that relies on your home directory, select the installed compiler binary directly.

To test the JSON checks, environment isolation and fixture cleanup with the installed compiler, run the package tests.

```sh
GUST_TEST_RUSTC=rustc GOTOOLCHAIN=local GOPROXY=off scripts/headless.sh go test -race -count=1 ./scripts/rustcheck
```

## Results

Linux x86-64, Go 1.27.5, rustc 1.100.1 (`20ddd0171`). The probe builds a crate exporting a constant, removes its source and passes the compiled library to a consumer with `--extern dep=libdep.rlib`. A repeat with unchanged inputs reproduced all three consumer files. Changing the constant from 1 to 2 replaced the external library. The consumer source, arguments, environment and paths stayed fixed. Every consumer build started with an empty output directory.

The table shows SHA-256 prefixes from that run. The check compares all 256 bits and remaps the temporary directory to a stable path in compiler metadata. Other compiler builds can produce different hashes.

| File | Original | Replacement | Result |
| --- | --- | --- | --- |
| External library `libdep.rlib` | `b7fdb8fe00cd` | `732ed474dbbe` | Changed |
| Dependency file `consumer.d` | `81ac0ba1515e` | `81ac0ba1515e` | Same |
| Metadata `libconsumer.rmeta` | `6fd38706e037` | `75b88e5c4502` | Changed |
| Library `libconsumer.rlib` | `f2b8b7cf53b6` | `ac6b6a6099dc` | Changed |

The dependency file listed `consumer.rs` and the generated file `generated/generated.rs` loaded by `include!`. Its `env-dep` entries recorded `OUT_DIR=generated` and `GUST_CHECK_VALUE=alpha`. It omitted the external library and its source.

Removing `GUST_CHECK_VALUE` made `env!` fail. Rust reported an error naming the variable and exited 1. The fresh output directory still contained `consumer.d`, and the compiler's JSON stream included an artifact event for that same file.

## Implications for a future worker

- Include the contents of each external crate in the cache key, alongside generated inputs and relevant compile-time environment values. A stable `--extern` path can point to different bytes.
- Treat dep-info as potentially sensitive because it can contain actual environment values. This probe uses synthetic values only.
- Stage files privately and check the compiler exit status and expected output set before publishing a cache entry. A file or JSON artifact event alone cannot establish success.

The probe covers direct library compilation. Cargo scheduling, build scripts, procedural macros and cross-target compilation need separate checks.
