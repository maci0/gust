---
kind: report
topic: Sortie session reuse
audience: contributors, operators
date: 2026-12-31
---

# Session reuse on live workers

`gust workers check` connects to all four enrolled workers and verifies their Zig toolchains.

| Check | One session per command | Kept session |
| --- | ---: | ---: |
| First command | 9.36 s and 4.43 s | 3.89 s |
| Following commands | | 0.262 s, 0.261 s and 0.300 s |

**A reused check was about 17 times faster** than the quicker of the two one-shot runs.

The second test compiled a changed debug object each time, with an empty client cache. The worker returned about 9.9 MB.

| Session | Gust time |
| --- | ---: |
| New for each command | 13.4 s, 13.1 s |
| Kept, opened by this command | 9.0 s |
| Kept, reused | 5.5 s, 6.2 s |

Reuse roughly halved this case. The download now dominates it, and compiling the object locally would have been faster still. That finding led to the [scheduling design](../designs/scheduling.md).

## Limits

These are single runs on shared virtual machines over the internet, reached through an SSH gateway. The first one-shot check may include machine wake-up time. Treat the ratios as an indication for this fleet. The client was still recovering from a heavy load during the test.

## Stage costs

| Stage | Time |
| --- | ---: |
| SSH to the gateway and back | 0.21–0.26 s |
| `sortie exec` with an empty command, including the gateway | 3.5–3.7 s |
| One round trip on an open session | 0.24 s |

## Reproduce

Use [enrolled workers](../cookbook/sortie.md). Close any kept sessions, then compare both modes.

```sh
gust workers disconnect
time GUST_KEEPALIVE=off gust workers check
time gust workers check
time gust workers check
```

The [fleet checker](../cookbook/fleet.md) tests the behavior without timing. It counts opened sessions across separate commands.
