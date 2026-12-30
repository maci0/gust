---
kind: report
topic: local, remote and automatic routing
audience: contributors, operators
date: 2026-12-31
---

# When workers make a Zig build faster

**Automatic routing was as fast as using no workers in every debug test, and about 14 times faster than sending every compilation away.** That made it the default.

## Method

The [route benchmark](../../scripts/routebench/main.go) generated independent Zig 0.17.1 programs that use JSON parsing, sorting and formatted output. Every run used new sources, so neither the client nor a worker had a cached result. The order of the routes rotated between rounds. The trace had to show that each program compiled exactly once.

The client was an AMD Ryzen 9 7950X with 32 hardware threads. Four Sortie virtual machines served as workers over the internet.

- `none` uses no workers.
- `remote` sends every compilation to a worker.
- `auto` compiles on the client first and sends the overflow away.
- A number is the limit for compilers on the client. It stands in for a computer with fewer CPUs.

## Debug builds

| Programs | Route | Sessions | Median | Rounds |
| ---: | --- | --- | ---: | ---: |
| 1 | `none` | Closed | 0.88 s | 2 |
| 1 | `auto` | Closed | 0.87 s | 2 |
| 48 | `none` | Closed | 2.25 s | 2 |
| 48 | `auto` | Closed | 2.17 s | 2 |
| 24 | `none-4` | Open | 2.79 s | 2 |
| 24 | `auto-4` | Open | **2.26 s** | 2 |
| 24 | `remote` | Open | 32.56 s | 2 |

Each debug program compiles in about half a second but produces 12.6 MB of output. Downloading that takes longer than compiling it, so the client finished every program itself. Differences of a few tenths of a second are within the noise of two rounds.

## Release builds

With `-Doptimize=ReleaseFast`, one program keeps a client CPU busy for about 10 seconds and produces little output. This is the work that workers are for. The table shows a single round of 16 programs with open sessions.

| Route | Time | On the client | On workers |
| --- | ---: | ---: | ---: |
| `none-4` | 51.5 s | 16 | 0 |
| `auto-4` | **37.5 s** | 12 | 4 |

**Four workers cut 27% from this build.** An earlier test with six programs and two local compilers shows the limit. Before the client could overtake workers, `auto-2` took 31.0 seconds and `none-2` took 29.7 seconds. The workers needed roughly 25 seconds for a program, more than twice as long as the client.

Expect a gain when a build has many slow compilations and small outputs, and little or none for debug builds on a fast computer.

## Compilers on the client

The first design allowed one compiler for every four hardware threads. Three rounds with 32 programs showed that this would slow builds down.

| Compilers at once | Median | Client CPU time |
| ---: | ---: | ---: |
| 2 | 5.37 s | 19.9 s |
| 4 | 3.38 s | 21.2 s |
| 8 | 2.36 s | 23.7 s |
| 16 | 1.82 s | 26.9 s |
| 32 | **1.68 s** | 29.6 s |

Gust now uses one slot per CPU, as Zig does.
