---
kind: design
topic: JVM build delegation and native cache measurements
audience: contributors
status: in progress
---

# Preserve JVM build tool decisions

## Goal

Accept normal Gradle, Maven and sbt commands. Explain the [native cache boundary](../research/jvm-builds.md) in the trace. Measure whether shared cache hits leave Java compilation for Gust to accelerate.

## Current behavior

The launcher now accepts installed drivers and explicit project wrappers. A compiler can run inside the JVM, so a PATH alias cannot reliably observe compilation.

## Design

Resolve `gradle`, `mvn` or `sbt` on the caller's PATH. Run an explicit `./gradlew`, `./mvnw` or `./sbt` from the project only when named. Bound recursion as for Make. Remove enclosing Gust compiler routes, preserve tool options and user settings and emit one `pass` with the reason. Open no Gust worker or cache. The build tool retains control of plugins, compiler processes, caching, tests and network access. No new production settings.

## Settings

The ordinary trace flags report delegation. Existing driver settings decide whether to read or publish shared artifacts.

## Failure handling

Preserve the driver's streams and exit status. Report 127 for missing commands and 126 for non-executable commands or recursion. Never retry an entire build.

## Implementation steps

1. Add launcher routing and trace tests.
2. Add an opt-in real-tool fixture with synthetic Java inputs and an isolated home.

## Checks

Test argument boundaries, wrapper selection, local and forced routes, failure propagation and trace isolation offline. Verify initial compilation, clean restoration, invalidation and diagnostics.

## Measurement

Use separate empty output caches for plain and prefixed routes. Serve Gradle and Maven over loopback and sbt via a private file repository. Compare class bytes and report wall time, CPU, peak RSS and cache transfers without timing thresholds.

## Out of scope

A VM fleet, production cache server and JVM plugin.
