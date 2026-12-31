---
kind: cookbook
topic: verification
audience: contributors
---

# Verify Gust

All checks must run [headlessly](headless.md). Keep foreign binaries compile-only.

Use Go 1.27.5 or newer, Git, Make, Bash, the `file` utility and Zig 0.17.1. Run from the repository root. This checks formatting, vet, race detection and the real compiler adapter.

```sh
GUST_TEST_ZIG=zig make check
```

Run the CLI against a temporary copy of the four-target example. The script checks a clean rebuild, three hits after one embedded file changes, actual test execution, an AArch64 object, local execution and an intentional compiler error.

```sh
make smoke
```

If Zig 0.16 is installed as `zig16`, exercise the earlier runner and protocol as well.

```sh
scripts/headless.sh env GUST_TEST_ZIG=zig16 go test ./internal/zig
GUST_ZIG=zig16 make smoke
```

Check programs with C code in both versions. The checker edits, adds and shadows headers, replaces a library, and compares every file the compiler opens with Gust's notes if `strace` is installed. Zig 0.16 cannot link the C library of very new distributions in Debug mode, so use a release mode there.

```sh
make ccodecheck
scripts/headless.sh go run ./scripts/ccodecheck --zig zig16 --optimize ReleaseFast
scripts/headless.sh go run ./scripts/ccodecheck --target x86_64-linux-musl
```

Use traces when reviewing performance. A correct executable alone cannot establish whether the cache was used or the compiler ran locally.

## Compare two Gust revisions

Use the [paired build comparison](../../scripts/compare-builds.py) when changing work that runs once per build. Build the baseline and candidate from separate checkouts. This example compares the latest installed release to the current working tree. It requires uv and no third-party Python packages.

```sh
make build
scripts/headless.sh uv run --no-project scripts/compare-builds.py "$HOME/.local/bin/gust" bin/gust --samples 80
```

The comparison uses a new home and private Zig and Gust caches. It warms the four-executable example and a direct object build, alternates the order of the two programs and checks all action keys and output digests after each sample. An unexpected fallback or cache miss fails the run. Use `--zig zig16` for 0.16.0 or `--out` with a new file for paired timings in nanoseconds. Use [the component comparison](../reports/engines.md) when changing one role at a time.

## Compare worker startup

The same driver can time `workers check` for two executables. It validates an explicit absolute configuration file, freezes the selection and alternates the binaries. This uses the [enrolled sessions](sortie.md) on the live provider. A check can install the worker and its Zig toolchain. It sends no project. The headless wrapper turns [session reuse](../designs/sessions.md) off, so every sample opens new sessions.

For a Linux user with the default worker configuration and an installed baseline, run eight pairs.

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py "$HOME/.local/bin/gust" bin/gust --live-workers "$HOME/.config/gust/workers.json"
```

Run the measurement driver's regression tests without contacting a worker.

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds-test.py
```

## Verify future compiler inputs

On Linux x86-64 with GCC, G++, Clang, Clang++ and rustc, reproduce the [C and C++](../reports/cpp-preprocessing.md) and [Rust](../reports/rust-inputs.md) counterexamples before changing eligibility or cache keys. Both probes inspect synthetic outputs locally.

```sh
make input-check
```

## Adding a check

When an outcome has a deterministic test, make it a repeatable assertion. Use the same entry point locally and in CI. Reserve manual inspection for properties the program cannot check. A measurable failure belongs in the test suite with its inputs, expected output and an informative failure message. See [the automation policy](../../AGENTS.md#deterministic-automation-is-the-default).
