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
