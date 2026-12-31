---
kind: design
topic: fleets of 100,000 machines and more
audience: contributors, operators
status: in progress
---

# One connection for any number of machines

## Goal

Four machines, 100,000 or a billion work the same way, with the same commands. Gust sets no limit on the size of a fleet. **A build pays only for the machines it uses, never for those that exist.** Every part of this design follows from that rule.

## Current behavior

Nothing in the code limits the number of machines. Several costs grow with it:

| Cost | Measured on 2026-12-31 | What it means for large fleets |
| --- | --- | --- |
| One SSH process and login per stream | 19 of 64 simultaneous logins were refused | [Solved](#one-connection-many-streams). One process and one login for all streams |
| `sortie exec` | About 3.5 s, against 0.2 s for the SSH login | Paid [once per machine](#one-process-per-machine) |
| Choosing a machine | About 6 µs per job with 100,000 and with 1,000,000 machines | [Solved](#choose-without-looking-at-everyone) |
| Sending a shared source | Once per machine, from the client | The client's upload becomes the bottleneck |
| Enrolling | Every name is listed | Unusable for thousands of machines |

## Design

### One connection, many streams

**Implemented** in the [relay package](../../internal/relay/server.go) and [gateway.go](../../internal/fleet/gateway.go), after [decision 0005](../decisions/0005-relay.md). The client opens **one SSH connection** to the gateway and starts a small relay there, `gust __relay`. The relay runs `sortie exec` on the gateway for each machine the client asks for, and carries all streams over the one connection.

- The relay is the same Gust executable, installed with the same [verified upload](../architecture/build.md#worker-lifecycle) that workers already use. It opens no network port and ends with the connection.
- Each message carries a stream number and a length. Every stream has its own receive window, so a large download cannot block the others.
- Workers do not change. A stream through the relay carries exactly the bytes that a direct one does.
- The session keeper holds this one connection instead of one per machine. The relay keeps the idle workers. Both sides exchange a last frame before the handover, so the next build starts at a clean boundary.
- A client in use sends a small frame every 15 seconds. A relay or worker that receives nothing for a minute ends and frees its locks, because a killed client does not always close the connection at the far end. A parked connection ends a minute after its idle time. [Tests](../../internal/relay/silence_test.go) cover both with simulated time.
- If SSH itself refuses the login for good, Gust gives up on that gateway at once instead of trying every machine behind it.

There are no simultaneous logins left to refuse, and the client runs one SSH process for any fleet.

### One process per machine

**Implemented.** A machine starts one worker process, which runs all of its jobs over the same kind of numbered streams. `sortie exec` is paid once per machine instead of once per job slot. The number of jobs follows the machine's CPUs, without a fixed maximum. The [worker slots design](worker-slots.md) has the details.

### Send each file once

The client sends a missing file to the relay once. The relay keeps it in its own content-addressed store and passes it to every machine that needs it. Workers check the hash as before, so the relay cannot change a file unnoticed.

### Open only what the build needs

Machines are opened one waiting job at a time, as today. A fleet of 100,000 with 50 waiting jobs opens at most 50.

### Choose without looking at everyone

**Implemented** in [schedule.go](../../internal/fleet/schedule.go). An unused machine has no entry at all. Machines in use are grouped by their number of jobs, and waiting jobs stand in one queue. Taking or returning a stream touches a few entries and wakes only the job that receives it. Among equally loaded machines, Gust compares up to 16 for the one that already holds the most inputs. If a machine cannot be opened, the waiting job tries the next one.

The [benchmark](../../internal/fleet/scale_test.go) placed 20,000 simulated jobs on an AMD Ryzen 9 7950X. With a million machines each job took 5.8 µs, no more than with 1,000. Before, it took 60 µs with only 10,000 machines.

### Several gateways

One relay should serve about 1,000 machines, limited by processes, open files and bandwidth on its host. Larger fleets are divided into **groups**, each with its own gateway. The client keeps one connection per group and picks a group before a machine. When even that is too many, a relay can connect to further relays with the same protocol. With 1,000 connections per host, two levels reach a million machines and three levels a billion.

### Enroll by range

`gust workers set gust-[1-100000]` names a whole range. Gust stores the range itself and works out a name only when it uses that machine, so a billion names take no space. The rule that [only named sessions are used](../architecture/trust.md) stays. Gust never discovers machines by itself.

## What more machines cannot do

**A build uses at most as many machines as it has compilations ready to run.** Zig compiles a whole program in one piece, so a project with 40 programs and tests can use 40 machines, however many are enrolled. Fleets of thousands pay off for very large C, C++ and Rust code, for many targets at once and for many builds sharing one fleet.

Outputs also have to return to the client. 100,000 debug programs of 12.6 MB are more than a terabyte. Leaving outputs on the workers until something needs them requires support from each build tool and is a separate project.

## Settings

| Setting | Change |
| --- | --- |
| Worker names | Accept ranges |
| Worker file | Accept a list of groups, each with `workers`, `via` and `sortie`. The current format stays valid |
| `GUST_WORKER_SLOTS` | No fixed maximum |

## Failure handling

| Event | Result |
| --- | --- |
| One machine fails | Its jobs run elsewhere. With thousands of machines this is normal, so it is counted in the summary instead of reported one by one |
| The relay or its connection fails | All its jobs return to the queue. Gust reconnects once, then continues with the other groups and the client |
| The gateway cannot run the relay | Gust uses one SSH connection per stream, as today |
| A slow machine | The [idle client](scheduling.md#overtaking-slow-workers) or an idle machine overtakes it |
| A stream stops reading | Only that stream waits, because each has its own window |

## Implementation steps

1. ~~Replace the scan with ordered free streams and a queue of waiting jobs.~~ Done.
2. ~~Add the numbered streams as a package with its own tests.~~ Done.
3. ~~Add the relay and use it when a gateway is set. Keep one connection between builds.~~ Done.
4. ~~Run several jobs in one worker process.~~ Done.
5. Keep shared files at the relay.
6. Accept ranges and groups.
7. Connect relays to relays.

Steps 4 and 5 touch the worker protocol, which the Rust workers in progress also change. Coordinate them.

## Checks

- The scheduler benchmark runs with 100,000 machines. The time per job must not grow with the fleet by more than a logarithm.
- An offline test drives 10,000 simulated machines through one relay, with random failures and a fixed seed. Every job completes exactly once.
- A stream that never reads does not delay the others.
- The client starts one SSH process for any number of machines.
- Cancelling a build leaves no process on the client, the gateway or a worker.
- A relay that alters a byte is detected.
- The live check runs the same build directly and through the relay, and compares results.

## Measurement

Compare direct connections and the relay with 4 machines and 4, 16 and 64 streams: time until the first and last job starts, uploaded bytes, client processes, memory and CPU. Simulate 1,000, 10,000 and 100,000 machines for the scheduler and relay. State clearly which results are simulated, because only four machines are available.

## Out of scope

Starting or stopping machines, a permanent server with an open port, and leaving outputs on workers.

## Open questions

- Why does `sortie exec` take 3.5 seconds, and can Sortie keep that part open?
- How many `sortie exec` processes does one gateway carry comfortably? This sets the size of a group.
