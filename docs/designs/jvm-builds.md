---
kind: design
topic: JVM build delegation and native cache measurements
audience: contributors
status: planned
---

# Preserve JVM build tool decisions

## Goal

Accept normal Gradle, Maven and sbt commands. Explain the [native cache boundary](../research/jvm-builds.md) in the trace. Measure whether shared cache hits leave Java compilation for Gust to accelerate.

## Design

Resolve `gradle`, `mvn` or `sbt` on the caller's PATH. Run an explicit `./gradlew`, `./mvnw` or `./sbt` from the project only when named. Bound recursion as for Make. Remove enclosing Gust compiler routes, preserve tool options and user settings and emit one `pass` with the reason. Open no Gust worker or cache. The build tool retains control of plugins, compiler processes, caching, tests and network access. No new production settings.

## Failure handling

Preserve the driver's streams and exit status. Report 127 for missing commands and 126 for non-executable commands or recursion. Never retry an entire build.

## Checks and measurement

Test argument boundaries, wrapper selection, local and forced routes, failure propagation and trace isolation offline. Add an opt-in real-tool fixture with synthetic Java inputs and an isolated home. Use separate empty output caches for plain and prefixed routes. Serve Gradle and Maven over loopback and sbt via a private file repository. Verify initial compilation, clean restoration, invalidation and diagnostics. Compare class bytes and report wall time, CPU, peak RSS and cache transfers. No timing thresholds. A VM fleet, a production cache server and a JVM plugin are outside this test.
