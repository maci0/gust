---
kind: roadmap
topic: Go 1.27 adoption
audience: contributors, release engineers
---

# Go 1.27 adoption

The [stable download feed](https://go.dev/dl/?mode=json) and [Go release history](https://go.dev/doc/devel/release#go1.27.0) were checked on 2026-12-31. The newest stable toolchain is **Go 1.27.5**, released on December 8. The preceding four patches include compiler, runtime, I/O, networking, flate, SIMD and JSON fixes. The fifth includes additional JSON and HTTP security fixes. Gust v0.5.0 already records this toolchain in all four builds. Use exact pins for a reproducible release. Recheck the official feed before changing those pins.

## Adoption checklist

Apply the [Go 1.27 release notes](https://go.dev/doc/go1.27) to the actual program. Track progress with the [main work queue](plan.md). Avoid reimplementing changes already provided by the compiler or standard library.

The [release checks](../../RELEASES.md#check-the-toolchain) now enforce the toolchain, CPU baselines, macOS deployment target and clean experiment settings. `make go-latest` matched the stable feed on 2026-12-31. Regular tests use local feed fixtures, including malformed, duplicate-key, pre-release and stale cases. The cache and worker protocols keep their existing JSON bytes.

| Area | Decision and evidence required |
| --- | --- |
| Toolchain | Align the module, Make, release tool and CI. Verify the Go version and architecture baseline embedded in each executable. Reject drift, unintended experiments, ambient workspace or flags in release builds. Keep cross-platform formatting and vet checks. |
| Memory | Use the default small allocation optimizations. Compare allocations per action and process memory before changing pooling or buffer sizes. Do not keep large buffers alive for idle connections. |
| JSON | Keep v1-compatible bytes for existing cache keys, traces and wire messages. The default implementation already benefits from the newer decoder. Use strict parsing at new trust boundaries and test duplicate keys, invalid UTF-8, oversized messages and malformed records. |
| Compression | Keep standard gzip framing. Check original content and boundaries between members. Encoded bytes may vary across toolchains. Compare cold and reused writers with the [transfer benchmarks](../reports/codecs.md). |
| SIMD | Evaluate the experimental portable SIMD package separately with `GOEXPERIMENT=simd`. Check vector tails and portable behavior against the scalar scanner. Measure the end-to-end effect. Prefer stable standard-library dispatch when it wins. No dependency on a specific host CPU in a release. |
| Concurrency | Treat direct Unix socket EOF as a disconnect. Test timer expiry, cancellation and broken leases. Exercise the `goroutineleak` profile in isolated tests. Use deterministic synchronization or `testing/synctest` for time-driven logic. Do not expose a profiling port or include project paths in traceback labels. |
| macOS | Go 1.27 requires macOS 13 or newer. Inspect both Mach-O targets, document this floor, and exercise native launches on matching runners where available. |
| Language and tooling | Use the standard-version and printf vet checks, module tidiness and cross-architecture formatting. Evaluate new generic methods, string helpers and `go fix` recommendations only where they simplify existing code. Preserve response file arguments for the real compiler. Never expand a project response file into an upload without input discovery. |

Other changes, including database drivers and HTTP server features, do not introduce a requirement for a database, a web service or new runtime dependencies in Gust. Consult the [release guide](../../RELEASES.md) when selecting the next patch.
