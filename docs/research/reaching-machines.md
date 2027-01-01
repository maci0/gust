---
kind: research
topic: how distributed compilers reach their machines
audience: contributors
date: 2026-12-31
---

# How distributed compilers reach their machines

Complements [cpp-and-linkers.md](cpp-and-linkers.md) (inputs) and [zig-and-scheduling.md](zig-and-scheduling.md#how-other-tools-choose-between-local-and-remote) (scheduling).

## Sources

Read 2026-12-31 (summarized): [distcc manual](https://github.com/distcc/distcc/blob/master/man/distcc.1), [sccache distributed guide](https://github.com/mozilla/sccache/blob/main/docs/Distributed.md), [icecream README](https://github.com/icecc/icecream), [Remote Execution API](https://github.com/bazelbuild/remote-apis), and first 100k/126k chars of [remote_execution.proto](https://github.com/bazelbuild/remote-apis/blob/main/build/bazel/remote/execution/v2/remote_execution.proto).

## Findings

| Tool | Transport | Takeaway |
| --- | --- | --- |
| `distcc` SSH (`DISTCC_SSH`) | Swappable command template | Provider-as-command works cleanly |
| `distcc` TCP / `+zeroconf` | Unauthenticated open port / LAN discovery | Never open ports or auto-discover unenrolled workers; use [relay](../decisions/0005-relay.md) |
| `icecream` | Persistent daemon + broadcast scheduler | No daemons or broadcast |
| `sccache-dist` | Central HTTP scheduler + token auth + shipped compiler | Too heavy for small fleets; compiler shipping fits C/Rust |
| Remote Execution API | Standard gRPC (Bazel/Buck2/Pants/`recc`/`reclient` ↔ Buildbarn/BuildBuddy/Buildfarm/EngFlow/NativeLink) | Best path to existing large clusters |

## The Remote Execution API

Matches Gust's content-addressed model (missing-blob upload → execute → output hashes), differing in that: the cluster schedules internally (one Gust endpoint with many slots), outputs can stay remote (enabling [builds larger than client bandwidth](../designs/large-fleets.md#what-more-machines-cannot-do)), compilers must be inputs or preinstalled, and standard gRPC adds heavy dependencies.

## Not verified

Live REAPI server runs, minimal non-gRPC client size, last 26k chars of `.proto`, stable API version, and per-server isolation/auth details.
