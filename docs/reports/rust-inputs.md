---
kind: report
topic: Rust compiler inputs and failed outputs
audience: contributors
date: 2026-12-30
---

# What Rust dependency files can tell Gust

**A cache keyed solely on compiler flags and ordinary `rustc` dep-info can return stale libraries.** Replacing an `--extern` `.rlib` at the same path left `consumer.d` byte-identical while changing both `.rmeta` and `.rlib`; a failed compile still wrote and emitted a JSON artifact event for `consumer.d`. (The direct Rust worker avoids this using binary dependency reporting; see [traditional.md](../cookbook/traditional.md).)

## Reproduce offline

Runs [scripts/rustcheck/main.go](../../scripts/rustcheck/main.go) in an isolated temp dir without Cargo or executing outputs (`-rustc` selects direct binary if `PATH` uses a proxy; `-tmp` sets temp parent):

```sh
GOTOOLCHAIN=local GOPROXY=off scripts/headless.sh go run ./scripts/rustcheck
GUST_TEST_RUSTC=rustc GOTOOLCHAIN=local GOPROXY=off scripts/headless.sh go test -race -count=1 ./scripts/rustcheck
```

## Results

Linux x86-64, Go 1.27.5, `rustc` 1.100.1 (`20ddd0171`), empty output dir per run, remapped temp path (SHA-256 prefixes; full 256-bit comparison):

| File | Original | Replacement (`const 1→2`) | Result |
| --- | --- | --- | --- |
| `libdep.rlib` | `b7fdb8fe00cd` | `732ed474dbbe` | Changed |
| `consumer.d` | `81ac0ba1515e` | `81ac0ba1515e` | Same |
| `libconsumer.rmeta` | `6fd38706e037` | `75b88e5c4502` | Changed |
| `libconsumer.rlib` | `f2b8b7cf53b6` | `ac6b6a6099dc` | Changed |

`consumer.d` listed `consumer.rs`, `generated/generated.rs` (`include!`), and `env-dep` entries (`OUT_DIR=generated`, `GUST_CHECK_VALUE=alpha`), omitting `libdep.rlib` and its source. Unsetting `GUST_CHECK_VALUE` caused `env!` to exit 1 while still writing `consumer.d` and emitting its JSON artifact event.

## Implications

- Hash external crate contents alongside generated inputs and compile-time env vars (stable `--extern` paths can change bytes).
- Treat dep-info as sensitive (contains env values).
- Stage privately and require exit 0 plus expected outputs before caching (file/artifact events alone do not prove success). Cargo scheduling, build scripts, proc macros, and cross-targets require separate checks.
