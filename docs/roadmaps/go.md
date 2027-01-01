---
kind: roadmap
topic: Go 1.27 adoption
audience: contributors, release engineers
---

# Go 1.27 adoption

Gust builds with **Go 1.27.5** (released 2026-12-08; latest as of 2026-12-31; see [go-1.27.md](../research/go-1.27.md) and [plan.md](plan.md)).

## Done

| Item | Result | Evidence |
| --- | --- | --- |
| Pin 1.27.5 everywhere | `go.mod`, Make, CI, release tool fail on drift | [RELEASES.md](../../RELEASES.md#check-the-toolchain) |
| Feed check | `make go-latest` compares pin vs official feed | [release/main_test.go](../../scripts/release/main_test.go) |
| SIMD | ~42× faster Zig source scanner | [ADR 0004](../decisions/0004-simd-scanner.md), [scanner.md](../reports/scanner.md) |
| Goroutine leak profile | Session tests fail on blocked leaks | [leak_test.go](../../internal/fleet/leak_test.go) |
| Baseline/macOS checks | Verifies amd64 v1, arm64 v8.0, macOS 13 | Release checks |
| New vet checks | Run by `go test` / `make check` | [Makefile](../../Makefile) |

## To do

- [ ] Review `go fix` suggestions; apply simplifications and gate new ones in `make check`.
- [ ] Adopt `testing/synctest` for [scheduler](../designs/scheduling.md) clock tests.
- [ ] Use `encoding/json/v2` for the next new file format (rejects duplicate keys/invalid text).
- [ ] Profile warm-build allocations (~15,000 in toolchain check alone).
- [ ] Rerun [codecs.md](../reports/codecs.md) benchmark under Go 1.27's faster compression.
- [ ] Revisit ARM64 SIMD once portable `simd` supports match-index lookup.
- [ ] Run macOS tests on real hardware when available.

## Rules

- Preserve JSON v1 bytes for existing cache keys/messages; compare uncompressed content across Go versions (compressed bytes may vary).
- Allow only `GOEXPERIMENT=simd` on x86-64 in releases.
- Never put paths/filenames in goroutine labels (printed in traces); read profiles in-process (no HTTP pprof port).

## When a new Go version appears

1. Read release notes/patches; update [go-1.27.md](../research/go-1.27.md) (or start new minor page).
2. Update `go.mod` and release tooling together.
3. Run full checks with and without `GOEXPERIMENT=simd`, benchmark per [performance.md](../cookbook/performance.md), and update [CHANGELOG.md](../../CHANGELOG.md).
