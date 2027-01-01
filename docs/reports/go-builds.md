---
kind: report
topic: Go package workers on Sortie
audience: contributors, operators
date: 2027-01-01
---

# A small Go module matched locally and on one Sortie worker

The Go fixture at `6084290` produced byte-identical archives and binaries. The standalone archive took **18.17 s** over Sortie and **20.4 ms** with plain Go. With a warm Go cache neither route compiled a package. The worker route lost time on every case involving a transfer. The [current example](../../examples/go) uses the repository module path and exposes the assembly routine through a Go function.

## Results

One paired run per row, plain first. Linux amd64 client, Ryzen 9 7950X, Go 1.27.5 with `nodwarf5`, two Go threads of parallelism, 3 GiB headless scope, no cgo. Gust used one enrolled Linux amd64 worker, one stream, `GUST_ROUTE=remote` and `GUST_KEEPALIVE=off`. Each invocation started a new connection when needed. The independent Go caches and Gust client store started empty. The first archive required both tool uploads. We did not clear worker caches.

| Step | Wall ms, plain / Gust | Client CPU ms, plain / Gust | Peak KiB, plain / Gust | Traced bytes |
| --- | ---: | ---: | ---: | ---: |
| Assembly-backed archive | 20 / 18,167 | 21 / 529 | 22,348 / 39,304 | 11,341,453 |
| Same archive with `-a` | 16 / 5,569 | 15 / 70 | 20,220 / 18,564 | 1,797 |
| First binary, archive warm | 2,579 / 15,899 | 4,239 / 4,876 | 256,096 / 265,580 | 3,402,151 |
| Go cache warm, output removed | 86 / 85 | 99 / 106 | 52,096 / 53,504 | 0 |
| Change embedded text | 74 / 5,620 | 94 / 169 | 52,964 / 54,868 | 1,223 |
| Change exported constant | 97 / 7,105 | 123 / 209 | 52,824 / 53,192 | 4,975 |

Peak RSS comes from child process usage. CPU and memory exclude the worker. Traced bytes sum action traffic in both directions and outgoing tool setup, excluding SSH, bootstrap and incoming setup. Replaying the archive reduced this count by 99.98% against the first upload, with all three actions cached. The 10,000× speed and 99% overall resource goals remain open. A fresh action still runs the real compiler. A cache hit still verifies inputs and restores checked outputs.

## Reproduction

Use the [offline and live commands](../cookbook/development.md#go-package-workers). The checker requires two remote assembler phases around a remote package compile, remote compilation of the importing package and local links. It compares outputs after both edits, checks explicit tool selection and diagnostic parity, and simulates worker loss locally. The simulated worker also passed. This small sequential graph measures setup and correctness. It cannot establish a throughput benefit for large parallel builds.

## Building Gust itself

Run the [offline Go check](../cookbook/development.md#go-package-workers). Its [Self subtest](../../scripts/gocheck/go_test.go) compares the final bytes, every project package and worker assignment, and the warm local link. It uses stand-ins even when a real fleet is configured. Live mode only runs the single-module comparison.

On 2027-01-01, plain Go and three prefixed builds of Gust at `0a1055b` produced identical binaries. Two isolated Linux amd64 worker processes compiled all 22 non-standard packages listed by `go list -deps`, split 12 and 10. The standard library and link stayed on the client. With Go's cache intact only the link ran. With another empty Go cache, all 22 packages ran through the workers again. Five hit the worker cache. The other 17 compiled on a different worker than on the first pass.

| Build | Wall s | User s | System s |
| --- | ---: | ---: | ---: |
| Plain, empty Go cache | 5.70 | 17.15 | 2.41 |
| Gust, empty Go and worker caches | 10.76 | 20.99 | 3.69 |
| Gust, warm Go cache | 0.45 | 0.32 | 0.19 |
| Gust, empty Go cache and retained workers' stores | 9.15 | 18.52 | 4.09 |

One run per row in order, Go 1.27.5 with `nodwarf5`, `GOMAXPROCS=3`, `CGO_ENABLED=0`, `go build -trimpath -p 3 -buildvcs=false ./cmd/gust`, one slot per worker, forced placement and no keepalive. GNU time includes both local stand-ins under a shared 4 GiB limit. The first prefixed build took 1.89× as long as plain. These measurements establish local parity and placement only. Scheduling can vary the split and cache hit count. A live multi-worker throughput comparison remains open.
