---
kind: design
topic: choosing between local and remote compilation
audience: contributors
status: planned
---

# Compile where it finishes first

## Problem

With workers enrolled, Gust sends every cache miss to them. That is wrong for a small number of misses. In a live check, one debug object took about 5.3 to 6.0 seconds remotely on a reused session, mostly spent downloading 9.9 MB of output. The same kind of object took about 1.5 seconds on the client. The spare machines should add capacity. They should never make a build slower than using none.

## Design

Treat the client as a worker with its own slots.

1. **Local first.** Start a miss locally while a local slot is free. Slots default to the job limit Zig already applies, capped by the CPU count.
2. **Overflow.** Send a miss to a worker only when all local slots are busy.
3. **Learn.** Record how long each action took on each route, along with its output size. Keep this next to the action records. An unknown action uses the average of the current build.
4. **Compare.** When both routes have capacity, estimate the finish time. The remote estimate includes session setup, transfer and compilation. Choose the lower one.
5. **Do not waste a finished result.** Both routes produce the same action key and pass the same checks, so the choice never affects correctness.

An explicit setting keeps today's behavior for a client that should stay idle, such as a laptop on battery. The proposed values are `auto`, `prefer-remote` and `local`.

Racing the same action on both routes is a later option for the last few actions of a build. It costs extra CPU, so it needs its own measurement.

## Risks

- Starting too many local compilers can slow the whole build. The slot limit has to hold across every action.
- Old timings mislead. Use them only as estimates and let new results replace them.
- The [fleet checker](../cookbook/fleet.md) expects remote work. It needs to select `prefer-remote` explicitly.

## Checks

- One miss with a free local slot opens no session.
- More misses than local slots use the workers.
- A failed worker returns its action to the local queue without exceeding the limit.
- Cancellation leaves no compiler running.
- Paired live builds with 1, 4, 16 and 64 misses. `auto` must be no slower than the better fixed route, within the measured noise.
