---
kind: report
topic: worker streams over one SSH connection
audience: contributors, operators
date: 2026-12-31
---

# One connection is as fast as sixty-four

**Multiplexing all worker streams over one SSH relay added zero overhead** and eliminated SSH login refusals (single runs; few-second deltas are noise):

| All-remote build | Per-stream SSH (`21727e4`) | Single SSH relay |
| --- | ---: | ---: |
| 16 debug programs (~200 MB returned) | 25.5 s | **23.6 s** |
| 64 small release programs (`GUST_WORKER_SLOTS=16`) | 34.9 s | **30.5 s** |
| Client SSH processes (2nd build) | up to 64 | **1** |

Warm `gust workers check` across 4 open sessions took 0.26–0.31 s (matching [sessions.md](sessions.md)); first check took 6.5 s (including one-time relay upload).

## Setup, scale & limits

Ryzen 9 7950X client + four 4-CPU Sortie VMs behind a nearby gateway via [routebench](../../scripts/routebench/main.go) (fresh sources, closed sessions). Offline [relay_test.go](../../internal/relay/relay_test.go) exercises 1,000 concurrent processes and 40 simultaneous multi-MB checksummed streams. OpenSSH's ~2 MB default channel window may bottleneck high-RTT links (untested here); single-gateway max fleet size remains unmeasured.
