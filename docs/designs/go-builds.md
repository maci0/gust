---
kind: design
topic: Go package workers
audience: contributors
status: implemented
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

The [Go module check](../../scripts/gocheck/go_test.go) compares archives and linked binaries from a real module using package imports, embedded data and assembly. It tests placement, warm Go cache reuse, source and data invalidation, failure diagnostics and worker loss. Use the [same checker](../cookbook/development.md#go-package-workers) on explicitly assigned workers.

## Go cache programs

The [read-only cache fixture](../../scripts/gocheck/go_test.go) records a real `get` request. Returning a miss lets Gust dispatch the same assembly-backed package through `-toolexec`. Go itself can satisfy a hit before any compiler process starts. Cache requests identify content and actions by digest and carry no source list or compiler arguments. A new cache program could store archives and report local paths but would replace the user's selected cache and still require the compiler hook for new actions. Keep existing programs active.

## Scope

The first route targets Go 1.27 on Linux amd64. A Gust-provided `GOCACHEPROG`, untrimmed project paths and additional platforms require separate validation.
