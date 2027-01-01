---
kind: research
topic: Go 1.27 changes that matter to Gust
audience: contributors
date: 2026-12-31
---

# What Go 1.27 offers Gust

On 2026-12-31 the [Go bytes API](https://pkg.go.dev/bytes#Equal) and Gust's [delta encoder](../../internal/delta/delta.go) suggested a shortcut. Equal spans can be compared directly before allocating a match index. The existing worker benchmark times decoding too, including allocation and copying of the complete output.

## Sources

All pages were read in full on 2026-12-31.

- [Go 1.27 release notes](https://go.dev/doc/go1.27)
- [Go 1.26 release notes](https://go.dev/doc/go1.26), for changes Gust inherits
- [Release history](https://go.dev/doc/devel/release#go1.27.0) and the [download feed](https://go.dev/dl/?mode=json)
- Issue titles in the milestones [1.27.1](https://github.com/golang/go/issues?q=milestone%3AGo1.27.1), [1.27.2](https://github.com/golang/go/issues?q=milestone%3AGo1.27.2), [1.27.3](https://github.com/golang/go/issues?q=milestone%3AGo1.27.3), [1.27.4](https://github.com/golang/go/issues?q=milestone%3AGo1.27.4) and [1.27.5](https://github.com/golang/go/issues?q=milestone%3AGo1.27.5)
- The installed Go 1.27.5 source and package documentation

**The newest release is 1.27.5, from 2026-12-08.** The feed lists it and 1.26.12 as the stable versions. No later 1.27 release exists yet. `make go-latest` checks this.

## Use now

| Feature | What it does for Gust | Action |
| --- | --- | --- |
| [`simd/archsimd`](https://pkg.go.dev/simd/archsimd) | Scans Zig source for imports about 42 times faster than the old loop | Adopted. See [decision 0004](../decisions/0004-simd-scanner.md) and the [report](../reports/scanner.md) |
| `goroutineleak` profile | Finds goroutines that can never continue. The session keeper and worker pool start many | Add a leak check to their tests |
| Portable `simd` package | Vectors on every architecture. Its masks have no portable conversion to bits, which the scanner needs to find a position | Not suitable for the scanner. Reconsider when that changes |
| `testing/synctest.Sleep` and the fake clock from Go 1.25 | Tests timeouts without waiting | Use for the [scheduler](../designs/scheduling.md). It cannot control real processes or sockets |
| New `go fix` rewrites | Shorter and faster standard idioms | Review its suggestions with each Go update |

## Gained automatically

These need no code. The effect on Gust has not been measured separately.

| Change | Where Gust benefits |
| --- | --- |
| Faster decoding in `encoding/json` | Action records and worker messages |
| Faster compression in `compress/flate` | Uploads and downloads. Compressed bytes can differ between Go versions, so Gust hashes the original content |
| Cheaper allocations below 80 bytes, up to 30% | Reading library metadata, which makes about 15,000 allocations |
| Green Tea garbage collector, default since 1.26. It uses vector instructions on newer x86 processors | Large builds |
| `io.ReadAll` is about twice as fast with half the memory since 1.26 | Reading action records |
| More slices on the stack since 1.26 | Small buffers |

Go also already uses hardware SHA-256 on x86-64 and ARM64, and vector code for `IndexByte` and similar functions. On Linux, copying between two files uses `copy_file_range`, but only if nothing else reads the data in between.

## Changes that need care

| Change | Consequence |
| --- | --- |
| Reading a closed Unix socket returns `io.EOF` directly | The shim and keeper protocols treat it as a disconnect |
| Timer channels are always unbuffered | Tests must not rely on a buffered tick |
| Tracebacks include goroutine labels | Never put a path or source name in a label |
| `encoding/json` keeps version 1 behavior on top of a new engine | Existing cache keys and messages keep their bytes. Error texts can differ |
| `encoding/json/v2` rejects duplicate names and invalid UTF-8 | Use it for new formats that cross a trust boundary |
| macOS 13 is the oldest supported version | Documented and checked in release files |

## Why the patch release matters

Older 1.27 releases contain bugs that affect a program like Gust. Never build a release with less than 1.27.5.

| Fixed in | Problem |
| --- | --- |
| 1.27.1 | Illegal instruction on some ARM64 processors in the SIMD package ([#81110](https://github.com/golang/go/issues/81110)) |
| 1.27.2 | Wrong code for `&slice[i].Field` after `append` ([#81667](https://github.com/golang/go/issues/81667)), a failure in the network poller ([#81226](https://github.com/golang/go/issues/81226)) and a module checksum bypass ([#81914](https://github.com/golang/go/issues/81914)) |
| 1.27.4 | An optimization could remove a store ([#81866](https://github.com/golang/go/issues/81866)) |
| 1.27.5 | Several miscompilations, including one on amd64 ([#82838](https://github.com/golang/go/issues/82838)), security fixes in `encoding/json`, and slow stack shrinking with many goroutines waiting on one mutex ([#82190](https://github.com/golang/go/issues/82190)) |

## Not relevant

Generic methods, UUIDs, ML-DSA, TLS and HTTP server changes, database drivers and `go/types` additions solve problems Gust does not have.

The `@file` support in Go's own compile and link tools does not affect Gust. It must still pass a project's response files to the real C compiler unchanged.

## Not verified

Milestone titles were read, but not every linked issue. Security issues list only a CVE number in the milestone.
