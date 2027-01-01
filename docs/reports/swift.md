---
kind: report
topic: Swift Package Manager and Clang comparison
audience: users, contributors
date: 2027-01-01
---

# Mixed Swift and Clang builds on Linux

On Linux x86-64, [the fixture](../cookbook/traditional.md#swift-package-manager-and-xcode) at `cce5eeb` matched 18 selected Swift Build files and 13 native SwiftPM files byte for byte. Both native executables printed `142`. An invalid public header produced the expected diagnostic and exit 1 on both routes. Each Gust invocation logged a local `pass` event.

Swift 6.4.4 built the [same package](../../examples/swift/Package.swift) in directories containing spaces, with two jobs, an explicit scratch path and separate `-Xcc`, `-Xcxx` and `-Xswiftc` definitions. Swift Build used bundled Clang 21. The deprecated native engine used system Clang 23.1.7 with explicit `CC`, `CXX`, `SWIFT_EXEC` and `SWIFT_EXEC_MANIFEST`. The check confirms Clang selection in verbose output for each C and C++ compile. SHA-256 covers the executable, Swift module, objects, module maps, depfiles and any generated response and diagnostic files selected by the [test](../../internal/app/swiftpm_test.go).

## Reproducibility and timing

With default debug information, the Swift main object and executable differed on each backend. A separate plain vs plain Swift Build repeat also produced different main objects. Diffoscope showed a changed `DW_AT_GNU_dwo_id` for the imported Scale module. The fixture sets `-debug-info-format none` for both commands. Production Gust leaves the requested debug mode intact.

| Engine | Plain wall / CPU | Gust wall / CPU | Files matched |
| --- | --- | --- | ---: |
| Swift Build | 5.353 / 3.632 s | 3.841 / 2.980 s | 18 |
| Native | 3.621 / 2.411 s | 3.436 / 2.194 s | 13 |

One plain build preceded one Gust build in the same isolated home per engine. Each started with an empty scratch directory. The second could reuse SwiftPM's own caches. Observed wall ratios of 1.39× and 1.05× cannot establish a Gust speedup. Neither the 10,000× speed nor 99% resource goal was met. New compiles run the real compiler. Gust cache hits normally verify inputs and restore outputs, but this local delegation has no Gust hits.

No Apple SDK, Xcode, signing or Darwin worker ran. [Command tests](../../internal/app/swift_test.go) use stand-ins for Xcode, including missing-tool handling. Distributed Swift, Clang side outputs such as `.dia` and SDK verification remain open.
