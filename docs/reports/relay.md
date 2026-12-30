---
kind: report
topic: worker streams over one SSH connection
audience: contributors, operators
date: 2026-12-31
---

# One connection is as fast as sixty-four

**Carrying all worker streams over one SSH connection cost nothing.** Both comparisons were slightly faster than one connection per stream, and no login was refused.

| Build, every program sent to a worker | One connection per stream | One connection |
| --- | ---: | ---: |
| 16 debug programs, about 200 MB returned | 25.5 s | **23.6 s** |
| 64 small release programs on 64 streams | 34.9 s | **30.5 s** |
| SSH processes on the client during the second build | up to 64 | **1** |

Each figure is a single run, so treat differences of a few seconds as noise.

With all four sessions kept open, `gust workers check` took 0.26 and 0.31 seconds, the same as [with separate connections](sessions.md). The first check took 6.5 seconds, which includes uploading Gust to the gateway once.

## Setup

The client was an AMD Ryzen 9 7950X. Four Sortie machines with four CPUs each were behind one gateway. The [route benchmark](../../scripts/routebench/main.go) compared the relay with commit 21727e4, which opened one SSH connection per stream and tried refused logins again. Every source was new, and sessions were closed between runs. The second build used `GUST_WORKER_SLOTS=16`.

## Simulated size

Only four real machines were available. A [test](../../internal/relay/relay_test.go) runs 1,000 processes behind one relay at the same time, and each must return its own answer. Another moves several megabytes of random data through 40 streams at once and compares checksums.

## Limits

One SSH connection has a fixed window, by default about 2 MB in OpenSSH. On a line with a long delay it can limit the total speed, which several connections would share out. This gateway was close by, so the test does not show that effect. The size of a fleet that one gateway carries comfortably is still unknown.
