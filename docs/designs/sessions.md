---
kind: design
topic: reusing Sortie sessions between builds
audience: contributors
status: implemented
---

# Reuse Sortie sessions

## Problem

Opening a session takes far longer than using one. On the test fleet, reaching the SSH gateway took about 0.24 seconds, `sortie exec` took about 3.5 seconds, and a round trip on an open session took 0.24 seconds. Every command paid the full price. Sharing the SSH connection alone would save only the first part.

## Design

A small **keeper** process holds idle worker streams between builds.

1. The first build opens a session itself, exactly as before. The keeper adds nothing to its startup.
2. When the build ends, it hands each healthy stream to the keeper and starts one if needed.
3. The next build asks the keeper for a stream that matches its [session key](#session-key). The keeper passes the pipe descriptors over a private Unix socket. Build traffic then flows directly between the build and the session.
4. The build asks the worker to check its Zig installation again before sending any work.
5. When it finishes, the build returns the stream.

```text
build 1 ── opens session ──→ worker
   └─ hands over the pipes ─→ keeper (idle, 10 minutes)
build 2 ←─ borrows the pipes ┘
   └─ talks directly ───────→ worker
```

### Session key

A session is reused only for the same Sortie command, gateway, session name and Gust executable. An upgrade of Gust opens a new session, and the old one expires. Different Zig versions share a session, because the worker checks its toolchain at the start of every job slot.

### Failure rules

| Event | Result |
| --- | --- |
| A build is killed or interrupted | It never returns the stream, so the keeper closes it. A half-sent message cannot reach another build. If the close does not reach the machine, the worker ends [after a minute of silence](large-fleets.md) |
| The worker disappeared while idle | The check fails within five seconds and the build opens a new session |
| The worker's Zig changed | The worker reports a different toolchain. The build continues without that machine |
| Two builds want the same worker | The second opens its own session. Streams are never shared |
| The keeper is missing or fails | The build works as it did before |
| `gust workers disconnect` during a build | That build finishes, then closes its session |

### Boundaries

The socket lives in a directory only the user can enter. Gust refuses a directory with looser permissions. The keeper opens no network port, reads no build data and exits with its last session. Only the real Gust executable can start one. A build with nothing to compile never contacts it.

## Alternatives

- **OpenSSH connection sharing.** It leaves the 3.5 seconds of session setup in place, and does nothing without a gateway.
- **A daemon that relays traffic.** It would copy every byte twice and have to understand message boundaries.
- **A daemon that owns all builds.** Much larger, and one failure would affect every project.

## Evidence

[Measurements](../reports/sessions.md), [unit tests](../../internal/fleet/keep_test.go) and the [fleet checker](../cookbook/fleet.md).
