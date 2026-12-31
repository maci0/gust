---
kind: report
topic: routing for Cargo builds
audience: users, contributors, operators
date: 2026-12-31
---

# When workers make a Cargo build faster

**By default, a Cargo build with workers takes as long as without them. With a higher job count, a client with 4 CPUs finished 32 crates in 24 to 27 instead of 32 seconds, once the workers had the compiler.** The first such build was slower, because every worker had to receive the Rust compiler and its libraries.

## Results

32 independent crates and one program, release profile, on a client limited to 4 CPUs:

| Command | Workers | Time | Compiled by workers |
| --- | --- | ---: | ---: |
| `cargo build` | None | 32.0 s and 32.0 s | |
| `gust cargo build` | Enrolled | 32.6 s | 0 |
| `cargo build -j 32` | None | 38.9 s | |
| `gust cargo build -j 32` | Two of four without the Rust libraries | 42.6 s | 18 |
| `gust cargo build -j 32` | Ready | **24.2 s and 27.0 s** | 22 |

Sending every crate away was the worst choice. With 16 crates and 16 jobs, `GUST_ROUTE=remote` did not finish within a minute, while plain Cargo took 16.1 s. That run also hit a worker that was [blocked by a killed client](../designs/large-fleets.md), so its time says little about the route alone.

## What follows from this

- **The client compiles first.** Sending every crate to a worker was the default during development. It left the client's CPUs idle.
- **Without a higher job count, workers get nothing.** Cargo starts one compiler per CPU. Gust then uses the ordinary route with sccache.
- **A worker gets its first job only when it has the compiler.** Until then, the client keeps compiling. A worker still receives about 24 MB of Rust libraries with its first job, which took 18 seconds here.
- **An idle client leaves a job at its worker for a minute** before it takes over. In an earlier version it took over at once and threw away jobs that were seconds from finishing. A build with 16 jobs then used no worker result at all.

## Setup

The client was an AMD Ryzen 9 7950X, limited to 4 hardware threads with `taskset`. Four Sortie virtual machines with 4 CPUs each served as workers over the internet. Every build had new sources, an empty target directory and an empty client cache, so nothing was cached anywhere. The compiler was rustc 1.100.1. Each program was run and printed the same result.

## Limits

The crates are small and independent, which suits distribution. A project with one long chain of crates gains less. Opening the connections takes 4 to 11 seconds in every build, because Cargo builds do not reuse [kept sessions](sessions.md) yet. Builds shorter than that gain nothing. There were only one or two runs of each kind. Runs that overlapped with another one were discarded.

A larger test by the author of the Rust workers took 1,394 seconds on eight workers and 727 seconds with plain Cargo on one 4-CPU machine. It sent every crate away, which is no longer the default.
