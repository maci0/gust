---
kind: research
topic: how distributed compilers reach their machines
audience: contributors
date: 2026-12-31
---

# How distributed compilers reach their machines

The owner named distcc, ccache and sccache as the tools to learn from. The [C and C++ note](cpp-and-linkers.md) covers how they find inputs, and the [scheduling note](zig-and-scheduling.md#how-other-tools-choose-between-local-and-remote) how they choose a machine. This note asks how they connect to one, and which limits that sets.

## Sources

Read on 2026-12-31 through a summarizing reader: the [distcc manual](https://github.com/distcc/distcc/blob/master/man/distcc.1), the [sccache distributed guide](https://github.com/mozilla/sccache/blob/main/docs/Distributed.md), the [icecream README](https://github.com/icecc/icecream), the [Remote Execution API project](https://github.com/bazelbuild/remote-apis) and the first 100,000 of about 126,000 characters of its [protocol file](https://github.com/bazelbuild/remote-apis/blob/main/build/bazel/remote/execution/v2/remote_execution.proto).

## Findings

| Tool | How it reaches a machine | What follows for Gust |
| --- | --- | --- |
| distcc over SSH | Runs an SSH command for a host written as `user@host/limit:command`. `DISTCC_SSH` replaces the SSH program with any compatible one | A provider can be just a command. This idea has worked for years |
| distcc over TCP | Its own server on an open port. Faster than SSH, but without authentication or protection of the code | Never open a port. Our [relay](../decisions/0005-relay.md) avoids most of SSH's cost in another way |
| distcc `+zeroconf` | Finds servers on the local network | Gust uses only machines the user named. Discovery would need a separate, explicit command |
| icecream | A daemon on every machine and one scheduler, found by broadcast. The manual warns never to use it in untrusted environments | No permanent daemon and no broadcast |
| sccache-dist | A central scheduler and build servers over HTTP, with tokens. Servers run on 64-bit Linux or FreeBSD, and the client's compiler is packaged and sent | A central service suits a company, not one person with some machines. Packaging the compiler is right for C and Rust |
| Remote Execution API | A standard gRPC service. Clients include Bazel, Buck2, Pants, recc and reclient. Servers include Buildbarn, BuildBuddy, Buildfarm, EngFlow and NativeLink | The way to use a large cluster that already exists. See below |

## The Remote Execution API

A client uploads the inputs it finds missing, identified by hash, then asks the service to run a command in that directory tree. The service chooses the machine and returns the hashes of the outputs, which the client downloads as needed.

**It fits Gust's model closely.** Gust also describes a job as arguments plus hashed files, asks which files are missing and checks the output hashes. The differences:

- The service does the scheduling. Gust would treat it as one machine with very many slots.
- Results stay in the service until someone fetches them. That is the missing piece for [builds larger than the client's connection](../designs/large-fleets.md#what-more-machines-cannot-do).
- The compiler has to be among the inputs, or be installed on the service's machines.
- A client in Go normally uses gRPC and generated code. That is a large dependency for a project that wants few.

## Not verified

- No Remote Execution server was run. The size of a minimal client without the gRPC library is unknown.
- The remaining part of the protocol file, and the current stable version of the API, which the project page does not state.
- How each server isolates jobs and authenticates clients.
