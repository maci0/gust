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

### Bazel and Buck2 as clients

Checked 2027-01-01. [Bazel](https://bazel.build/remote/rbe) schedules actions over gRPC. A [remote cache](https://bazel.build/remote/caching) can serve action results without executing anything. [Buck2](https://buck2.build/docs/users/remote_execution/) uses the same API, with separate execution, action-cache and content-store addresses in `.buckconfig`. The execution platform can also permit local execution. Its TLS credentials, headers and instance settings belong to the selected client.

The [execution service](https://github.com/bazelbuild/remote-apis/blob/main/build/bazel/remote/execution/v2/remote_execution.proto) consumes an action digest, a command and input tree from the content store, then streams operation state. Gust's [worker protocol](../../internal/worker/wire.go) exchanges a compiler identity and typed compiler requests over standard streams. Neither a Sortie session name nor a provider command implements that service. Service compatibility and authenticated action isolation remain unverified.

Local Linux x86-64 checks used the [Bazel 8.4.2 checksum](https://releases.bazel.build/8.4.2/release/bazel-8.4.2-linux-x86_64.sha256) and the [Buck2 2027-01-01 release](https://github.com/facebook/buck2/releases/tag/2027-01-01) asset digest. The latter executable reports `2026-12-31-54f31e110b1148b4b6494e076cf0fa49b7851db5`. Its help confirms that `--isolation-dir` separates project daemons and affects output paths.

An offline test in a private network namespace built a C object locally with [Bazel 7.6.1](https://releases.bazel.build/7.6.1/release/bazel-7.6.1-linux-x86_64.sha256) using `--noenable_bzlmod` and a genrule. With Bazel 8.4.2 the same isolated test needed external `rules_cc` in WORKSPACE mode or `platforms` from a registry in module mode. Neither was available offline. Buck2 built a custom Starlark action using `--local-only` without fetching a prelude. Buck2's daemon stayed inside its own namespace.

## Worker greetings

Read 2027-01-01. [RFC 9113 §3.4](https://www.rfc-editor.org/rfc/rfc9113.html#section-3.4) describes how HTTP/2 clients can send frames before receiving a peer's preface while still respecting its subsequent settings. Gust has its own framing. The relevant question is when the receiver owns a window and which data can precede verification.

- The [relay server](../../internal/relay/server.go) installs each stream before starting the command. Its [flow control](../../internal/relay/stream.go) permits 1 MiB from the first byte, in chunks of at most 32 KiB. The server ignores data for streams already closed. No new receiver capability is needed to queue one short greeting during launch.
- In 0.10.1 the [client](../../internal/relay/client.go) waited for `opened` both before sending the worker relay greeting and before sending the slot's [toolchain greeting](../../internal/worker/wire.go). These carry only protocol, compiler and toolchain identity. The [bootstrap script](../../internal/fleet/transport.go) consumes exactly one relay greeting on a binary miss and expects another after the verified upload.
- The binary payload and predecessor patches already use Go's once-only initialization. A first live [C fixture](../cookbook/fleet.md#verify-c-objects-in-zig-builds) on 0.10.1 with Zig 0.17.1 took 6.218 s with an empty client store, four remote actions, three worker hits and zero retries. The header edit took 5.061 s with three client hits and one worker hit. These figures include provider startup. The share attributable to each wait is unverified.

## Saving a worker binary for later upgrades

Read 2027-01-01. In 0.10.1 [cacheBootstrapBinary](../../internal/fleet/transport.go) reads the entire executable into memory before writing a predecessor file. Several workers connecting directly can see the same missing file. Compression already hashes an exact-size stream. Go's [LimitReader](https://pkg.go.dev/io#LimitReader) allows one extra byte to detect growth, and [MultiWriter](https://pkg.go.dev/io#MultiWriter) stops on a failed write. [Atomic](../../internal/store/store.go) removes its private temporary file if the copy or final verification fails.

## Not verified

Live REAPI server runs, minimal non-gRPC client size, last 26k chars of `.proto`, stable API version, and per-server isolation/auth details.
