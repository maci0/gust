---
kind: cookbook
topic: verification
audience: contributors
---

# Verify Gust

Run all checks [headlessly](headless.md); keep foreign binaries compile-only. Requires Go 1.27.5+, Git, Make, Bash, `file`, and Zig 0.17.1:

```sh
GUST_TEST_ZIG=zig make check
make smoke
```

`make smoke` verifies clean rebuilds, 3/4 hits after editing one embedded file, local test execution, AArch64 cross-objects, local runs, and compiler errors. Also test Zig 0.16 (`zig16`) if installed:

```sh
scripts/headless.sh env GUST_TEST_ZIG=zig16 go test ./internal/zig
GUST_ZIG=zig16 make smoke
```

Verify C-code caching (header edits/shadowing, library swaps, optional `strace` cross-check; Zig 0.16 requires release mode on newer glibc):

```sh
make ccodecheck
scripts/headless.sh go run ./scripts/ccodecheck --zig zig16 --optimize ReleaseFast
scripts/headless.sh go run ./scripts/ccodecheck --target x86_64-linux-musl
```

Always check traces—correct outputs alone do not prove cache hits or remote placement.

## Compare two Gust revisions

[scripts/compare-builds.py](../../scripts/compare-builds.py) (stdlib-only via `uv`) alternates baseline and candidate builds in isolated homes/caches across the 4-target example and a direct object, failing on unexpected misses/fallbacks (`--zig zig16` for 0.16.0; `--out FILE` for nanosecond timings; use [engines.md](../reports/engines.md) for per-role comparisons):

```sh
make build
scripts/headless.sh uv run --no-project scripts/compare-builds.py "$HOME/.local/bin/gust" bin/gust --samples 80
```

## Compare worker startup

Times `workers check` in alternating pairs against [enrolled sessions](sortie.md) (validates absolute config path, sends no project; headless wrapper disables [session reuse](../designs/sessions.md) so every sample opens fresh sessions):

```sh
scripts/headless.sh uv run --offline --no-project scripts/compare-builds.py "$HOME/.local/bin/gust" bin/gust --live-workers "$HOME/.config/gust/workers.json"
scripts/headless.sh uv run --offline --no-project scripts/compare-builds-test.py
```

## Verify future compiler inputs

Reproduce [C/C++](../reports/cpp-preprocessing.md) and [Rust](../reports/rust-inputs.md) input counterexamples locally on Linux x86-64 (GCC/G++/Clang/Clang++/`rustc`) before changing eligibility or keys:

```sh
make input-check
```

## Adding a check

Encode deterministic checks once in code/tests and share them locally and in CI, asserting explicit inputs, expected outputs, and clear failures ([automation policy](../../AGENTS.md#deterministic-automation-is-the-default)).
