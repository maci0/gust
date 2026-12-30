---
kind: decision
topic: implementation language
audience: users, contributors
status: accepted
date: 2026-12-30
---

# 0002 · Use Zig for the per-action shim and Go for the build service

A build starts Gust once. Zig's build runner can then start a new compiler process for every independently scheduled artifact. A thin shim takes that process's place and relays the request to the coordinator. This is where reducing startup time pays repeatedly. **Zig itself compiles the project in every configuration.**

Use a small Zig shim with safety checks. Keep the launcher, coordinator, input discovery, hashing, cache, compression, Sortie transport and worker in one Go executable. Embed the shim at release time and install it from verified bytes in a private cache. Keep the Go route for source builds without the Zig build dependency. Both use the same socket protocol. The release has no extra service, third-party library or dynamic language runtime to install.

## Evidence and trade-offs

- [Actual Zig builds](../reports/shim.md) show a repeatable saving for many warm actions at sensible parallelism, with a reversal under heavy oversubscription.
- [The component comparison](../reports/engines.md) independently varies the shim, coordinator and worker. A CPU-specific Zig engine won several speed tests. Its portable build was much slower on large cached files. Shipping more CPU variants or maintaining runtime dispatch has a cost.
- [Toolchain verification](../reports/toolchain.md) and [file verification and compression](../reports/codecs.md) favor the existing Go path for full rehashes and large gzip members. Each build pays the toolchain check once. Cache hits can pay file verification repeatedly.
- The mixed build requires two toolchains to publish and compatibility tests across a language boundary. A Go-only build is simpler to produce. It remains usable through the same CLI.

## Revisit criteria

Revisit an individual role when a replacement handles the same failure modes, delivers a repeatable gain on representative projects at normal parallelism, and works on the portable release targets. Rerun the live transport check and the full build graph before making user-visible speed claims. Keep local cache hits independent of the availability of Sortie.
