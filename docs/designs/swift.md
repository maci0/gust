---
kind: design
topic: Swift Package Manager and Xcode delegation
audience: contributors
status: implemented
---

# Keep Swift and Xcode in charge of their graphs

For the [0.15.0 tool checks](../roadmaps/plan.md#milestones), `gust swift` and `gust xcodebuild` run the selected installed command locally. [SwiftPM resolves absolute compiler paths](../research/swift.md) and generates additional compiler outputs. Forcing a new `CC`, `SWIFT_EXEC` or SDK would change the project. A future distributed route needs to verify the SDK, generated headers, module maps, response files, serialized diagnostics, indexes and Swift module dependencies.

Use the existing executable lookup and child runner. Restore the original search path when nested under a Gust build. Preserve argument boundaries, compiler and SDK overrides, working directory, streams and status. Report one `pass` event with the command and local reason. Keep the normal missing-tool error on systems without Xcode. Never select a worker or replay a program or test.

Check tool overrides, traces, missing programs and failure status with local stand-ins. On Linux compare a mixed Swift and Clang package using Swift Build and the native SwiftPM backend with identical paths and flags. Compare generated files and native behavior. Xcode and Apple SDK verification require a separate macOS check.
