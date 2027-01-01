---
kind: design
topic: reusing Sortie sessions between builds
audience: contributors
status: implemented
---

# Reuse Sortie sessions

## Problem

On the test fleet, SSH gateway connect takes ~0.24 s and `sortie exec` ~3.5 s, whereas an open-session RTT is ~0.24 s; OpenSSH multiplexing alone skips only the first 0.24 s.

## Design

A local **keeper** process holds idle worker pipe descriptors between builds:

```mermaid
sequenceDiagram
    accTitle: Reuse a healthy worker session across builds
    participant A as First build
    participant K as Local keeper
    participant B as Next build
    participant W as Worker
    A->>W: Open session and compile
    W-->>A: Return results
    A->>K: Hand over healthy stream descriptors
    Note over K: Holds idle streams for 10 minutes by default
    B->>K: Request matching session key
    K-->>B: Pass descriptors over the private Unix socket
    B->>W: Recheck toolchain and compile directly
    W-->>B: Return results
    B->>K: Return healthy streams
```

1. First build opens sessions normally (zero keeper startup cost) and hands healthy streams to a keeper on exit.
2. Next build requests matching streams by [session key](#session-key); keeper passes pipe FDs over a user-private Unix socket so traffic flows directly without relaying.
3. Build re-verifies the worker's Zig toolchain, runs, and returns healthy streams.

### Session key

`(Sortie command, gateway, session name, Gust executable)`: Gust upgrades open fresh sessions while old ones expire; different Zig versions share a session (re-checked per slot).

### Offline worker status

The [offline status check](../research/cli-standards.md#offline-status-at-0a1055b) exposed a missing provider comparison. Bind kept connections to a digest of the configured provider command, including the Sortie executable. Normalize default spellings and command whitespace. Include the digest when leasing a relay because one gateway can serve several providers and its idle inventory contains names alone.

For `workers list`, ask the private keeper for matching sessions only. Match the gateway and provider before comparing worker names. Prefer an active lease over an idle duplicate. A missing keeper or a keeper without provider identity reports no matching sessions. Never launch a provider to inspect status or expose command arguments in the result.

### Failure rules

- If cancellation or a timeout wins while the reply to a greeting is already buffered, the dial must discard the client together with its transport. Only a successful exchange may publish a reusable client.
- Killed/interrupted build: never returns stream → keeper closes it (worker exits after [1 min silence](large-fleets.md)).
- Dead idle worker: 5 s check fails → opens fresh session.
- Changed worker Zig: build continues without that worker.
- Concurrent builds wanting same worker: second opens its own session (never shared).
- Missing/failed keeper: transparent fallback to per-build sessions.
- `gust workers disconnect` during build: closes session after build finishes.

### Boundaries

User-only socket dir (looser perms refused); no network port; reads no build data; exits when its last session ends; only real `gust` binaries may launch it; pure-hit builds never contact it.

## Alternatives rejected

- OpenSSH `ControlMaster` (keeps 3.5 s `sortie exec`; useless without gateway).
- Relaying daemon (double copies + framing complexity).
- Monolithic build daemon (large blast radius).

## Evidence

[reports/sessions.md](../reports/sessions.md), [keep_test.go](../../internal/fleet/keep_test.go), [fleet.md](../cookbook/fleet.md).
