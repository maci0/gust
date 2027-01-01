---
kind: design
topic: Go package workers
audience: contributors
status: planned
---

# Distribute Go packages

Prefix a normal `go build` with `gust`. Go still owns its graph, cache, configured `GOCACHEPROG`, parallelism, archive packing, cgo and link. [Tool execution research](../research/go-builds.md) identifies the boundary between the driver and each package action.

## Design

1. For Linux amd64 builds with enrolled workers, check the effective Go flags and target. Respect an existing `-toolexec`, dry runs and local routes. Use a private build socket and Gust's compiler launcher on eligible builds. Leave version probes and other tools on the client.
2. Admit only known `compile` and `asm` forms with a package path mapping supplied by Go. Keep unmapped sources, generated cgo inputs, ambiguous includes, unsupported options and targets local. Never inject `-trimpath`.
3. Name files relative to a fixed sandbox. Replace paths in flags, import configurations and embed manifests together. Transfer the exact static compiler or assembler, selected sources, package exports, embedded files and assembly dependencies by verified digest. Send only supported compiler settings.
4. Schedule through the existing pool. Workers validate the request and run in Bubblewrap. Key successful silent actions by protocol version, tool bytes, arguments, target, configurations and ordered file manifests. Reject incomplete output sets. Recheck client inputs before installing verified outputs in Go's work directory.
5. Trace placement, worker hits and local reasons. Retry the original command locally on diagnostics, worker loss, invalid output or a concurrent input edit. Go reports the original status and diagnostics.

## Checks

Compare archives and linked binaries from a real module using package imports, embedded data and assembly. Check placement on a simulated worker, warm Go cache reuse, source and data invalidation, failure diagnostics and worker loss. Use the same checker on explicitly assigned workers. Measure plain and wrapped builds separately, including cache state, wire traffic and the gap to the [performance targets](../brief.md#performance).

## Scope

The first route targets Go 1.27 on Linux amd64. A Gust-provided `GOCACHEPROG`, untrimmed project paths and additional platforms require separate validation.
