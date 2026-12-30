---
kind: roadmap
topic: Go 1.27 adoption
audience: contributors, release engineers
---

# Go 1.27 adoption

Gust builds with **Go 1.27.5**, released on 2026-12-08 and the newest version when the official feed was checked on 2026-12-31. The [research note](../research/go-1.27.md) covers the complete release notes and every 1.27 patch. This page tracks what Gust does with them. The [main plan](plan.md) decides when.

## Done

| Item | Result | Evidence |
| --- | --- | --- |
| Newest patch everywhere | The module, Make, CI and the release tool use 1.27.5. A mismatch fails | [Release checks](../../RELEASES.md#check-the-toolchain) |
| Check for newer versions | `make go-latest` compares the pin with the official feed | [Release tests](../../scripts/release/main_test.go) |
| SIMD | The Zig source scanner is about 42 times faster | [Decision 0004](../decisions/0004-simd-scanner.md), [report](../reports/scanner.md) |
| Goroutine leak profile | Session tests fail if a goroutine can never continue | [Leak test](../../internal/fleet/leak_test.go) |
| Processor and macOS requirements | Release files are checked for x86-64 v1, ARM64 v8.0 and macOS 13 | Release checks |
| New vet checks | `go test` and `make check` run them | [Makefile](../../Makefile) |

## To do

- [ ] Review each `go fix` suggestion. Apply those that make the code simpler, then let `make check` fail on new ones.
- [ ] Use `testing/synctest` for the clock in the [scheduler](../designs/scheduling.md) tests.
- [ ] Use `encoding/json/v2` for the next new file format, such as stored timings. It rejects duplicate names and invalid text.
- [ ] Measure allocations and memory of a warm build. The faster allocator and garbage collector are already active, so look for avoidable allocations. Checking the toolchain alone makes about 15,000.
- [ ] Repeat the [transfer benchmark](../reports/codecs.md). Compression became faster in 1.27, which can change the best level.
- [ ] Look at SIMD for ARM64 again when the portable package can report the position of a match.
- [ ] Run the macOS builds on real machines when a matching runner is available.

## Rules

- **Existing cache keys and messages keep their JSON format.** Go preserves the bytes of version 1.
- **Compressed bytes may differ between Go versions.** Gust always compares the original content.
- **Allow one experiment.** Releases use `simd` on x86-64 and nothing else.
- **No path or file name in a goroutine label.** Error traces now print labels.
- **No profiling port.** Tests read profiles inside the process.

## When a new Go version appears

1. Read its release notes and patch history. Update the [research note](../research/go-1.27.md), or start one for a new minor version.
2. Change the version in `go.mod` and the release tool together.
3. Build with and without the SIMD experiment, and run the full checks.
4. Compare [performance](../cookbook/performance.md) with the previous version.
5. Record the change in the [changelog](../../CHANGELOG.md).
