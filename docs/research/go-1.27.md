---
kind: research
topic: Go 1.27 changes that matter to Gust
audience: contributors
date: 2026-12-31
---

# What Go 1.27 offers Gust

## Repeating the Gust build

Checked 2027-01-01 at `a6a7600`. Two warm `make build` runs took 2.34 s each. Zig 0.17.1 [shim compilation](../../scripts/build.sh) alone took 2.26–2.29 s. Adding an explicit `--cache-dir` still took 2.30 s on the second build. Gust's [existing direct build path](../../internal/app/app.go) instead returned a verified hit. Its output matched the direct shim byte for byte. The [workflow](../../.github/workflows/release.yml) ran separate Make invocations with a phony build prerequisite on main pushes.

The [Go cache](https://pkg.go.dev/cmd/go#hdr-Build_and_test_caching) separates test results from compiled packages. `go clean -testcache` expires only the former. [setup-go](https://github.com/actions/setup-go#caching-dependency-files-and-build-outputs) supports reusing compiled objects with a `go.mod` key. [GitHub's cache scope](https://docs.github.com/en/actions/reference/workflows-and-actions/dependency-caching#restrictions-for-accessing-a-cache) limits a PR's own cache to its merge ref. The build requires no external Go modules. A cache miss must work. Release packaging and publishing must remain independent of restored caches.

## Measuring changed code

Checked 2027-01-01 against Go 1.27.5. The [Go coverage guide](https://go.dev/doc/build-cover) shows the profile's file, positions, statement weight and execution count. [Go's instrumentation notes](https://go.dev/blog/cover#basic-blocks) explain why this cannot measure every branch. Use [Git zero-context hunks](https://git-scm.com/docs/git-diff#Documentation/git-diff.txt---unifiedltngt) to identify affected blocks.

Reproduced 14 failing traditional wrapper tests with `go test -covermode=atomic -coverprofile=… ./...`. Their isolated environment dropped `GOCOVERDIR`, so instrumented subprocesses wrote warnings to stderr. The [Go test driver](https://go.dev/src/cmd/go/internal/test/test.go) passes a per-test directory for exactly this purpose. Forward only that variable in the fixture when instrumented and retain exact diagnostic comparisons.

On 2026-12-31 the [Go bytes API](https://pkg.go.dev/bytes#Equal) and Gust's [delta encoder](../../internal/delta/delta.go) suggested a shortcut. Equal spans can be compared directly before allocating a match index. The existing worker benchmark times decoding too, including allocation and copying of the complete output.

## Sources

Read 2026-12-31: [Go 1.27](https://go.dev/doc/go1.27) & [Go 1.26](https://go.dev/doc/go1.26) release notes, [release history](https://go.dev/doc/devel/release#go1.27.0), [download feed](https://go.dev/dl/?mode=json), milestone issue titles [1.27.1](https://github.com/golang/go/issues?q=milestone%3AGo1.27.1)–[1.27.2](https://github.com/golang/go/issues?q=milestone%3AGo1.27.2)–[1.27.3](https://github.com/golang/go/issues?q=milestone%3AGo1.27.3)–[1.27.4](https://github.com/golang/go/issues?q=milestone%3AGo1.27.4)–[1.27.5](https://github.com/golang/go/issues?q=milestone%3AGo1.27.5), and installed Go 1.27.5 stdlib. Latest stable: **1.27.5** (2026-12-08; checked by `make go-latest`).

## Use now

| Feature | Impact | Status |
| --- | --- | --- |
| [`simd/archsimd`](https://pkg.go.dev/simd/archsimd) | ~42× faster Zig source scan | Adopted ([ADR 0004](../decisions/0004-simd-scanner.md), [scanner.md](../reports/scanner.md)) |
| `goroutineleak` profile | Detects blocked leaks in keeper/pool | Added to tests |
| Portable `simd` | Lacks mask→bitmask index extraction | Revisit later for ARM64 |
| `testing/synctest` | Deterministic fake clock (no real procs/sockets) | Candidate for [scheduler](../designs/scheduling.md) tests |
| New `go fix` rewrites | Cleaner stdlib idioms | Review per Go upgrade |

## Automatic gains & caveats

- **Automatic:** faster `encoding/json`, faster `compress/flate` (compressed bytes may vary across Go versions—Gust hashes uncompressed data), up to 30% cheaper <80 B allocs (~15k in toolchain walk), Green Tea GC (1.26+), 2× faster / 0.5× RAM `io.ReadAll`, more stack slices, hardware SHA-256 & vectorized `IndexByte` (`copy_file_range` unused when hashing during copy).
- **Caveats:** closed Unix sockets return `io.EOF` directly; timer channels are unbuffered; tracebacks print goroutine labels (never put paths/filenames in labels); `encoding/json` preserves v1 bytes (use `encoding/json/v2` for new trust-boundary formats); macOS 13 minimum.

## Why 1.27.5 minimum is mandatory

- `1.27.1`: ARM64 SIMD `SIGILL` ([#81110](https://github.com/golang/go/issues/81110))
- `1.27.2`: `&slice[i].Field` miscompile ([#81667](https://github.com/golang/go/issues/81667)), netpoller bug ([#81226](https://github.com/golang/go/issues/81226)), mod checksum bypass ([#81914](https://github.com/golang/go/issues/81914))
- `1.27.4`: dropped store miscompile ([#81866](https://github.com/golang/go/issues/81866))
- `1.27.5`: amd64 miscompile ([#82838](https://github.com/golang/go/issues/82838)), `encoding/json` security fixes, mutex stack-shrink slowdown ([#82190](https://github.com/golang/go/issues/82190))

Not relevant: generic methods, UUIDs, ML-DSA, TLS/HTTP/DB/`go/types` changes, Go toolchain `@file` (still pass C `@file` verbatim).

## Not verified

Individual linked issue bodies and CVE details beyond milestone titles.
