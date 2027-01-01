---
kind: design
topic: concurrent Sortie worker streams
audience: contributors
status: implemented
---

# Run several jobs per worker

**One worker process per machine handles all its jobs** as numbered [streams](../../internal/relay/stream.go), paying ~3.5 s `sortie exec` once per host and opening extra slots in one RTT.

Workers report effective CPU count at slot start. The client assigns one slot per worker first, scaling on demand up to 2× worker CPUs by default (`GUST_WORKER_SLOTS`). Workers cap active compiles independently so transfers overlap compilation. A failed stream retires only its slot; a lost session ends all slots on that host.

Client ranks workers by active jobs first, then known input bytes (tracking verified inputs and outputs while workers still verify all inputs). Shared stores reserve missing blobs in digest order via [Linux OFD byte-range locks](https://man7.org/linux/man-pages/man2/F_OFD_SETLK.2const.html) on one FD (per-digest lock files on macOS); dying uploads release locks so waiters retry.

Gateways normally share [one SSH relay](large-fleets.md#one-connection-many-streams). If the relay cannot run and direct SSH hits OpenSSH's default `MaxStartups` (10), Gust retries rejected logins with randomized exponential backoff (fixing 7/32 local fallbacks in a 4-worker live test; higher `MaxStartups` speeds large fleets).

After a failed open, the client stops opening streams to that worker for the rest of the build. Existing healthy streams remain available. A transport failure can retry once on an already open free stream at a different worker before returning to the local compiler.

Each stream still uses the existing action exchange. An optimistic upload path and weighted compile slots need separate measurements and protocol work.

For ordinary `gust zig build`, use configured local slots plus the sum of explicitly configured worker slots as the automatic Zig job budget, with Zig's normal CPU count as the minimum. With automatic worker limits, use one slot per enrolled worker before the first connection, as today. Keep explicit Zig `-j` and local-only modes authoritative. The job budget controls available graph work. Worker health, compiler admission, client memory and compile slots still control where work runs.

Use the same capacity estimate for `gust cmake --build PATH` when native C/C++ worker routing starts. Supply a CMake child environment default for supported Ninja and Unix Makefiles graphs. Keep Ninja's normal estimated width as the floor. Respect explicit job flags, build presets, native options, the environment's CMake parallelism setting and an inherited GNU Make jobserver. A plain configuration run and a local-only build get no new job setting.

For a top-level `gust make` with an active native C/C++ worker route, offer the same budget with Make's normal `-j` flag. Apply it only to ordinary build invocations with no existing choice. Respect explicit jobs, inherited flags and jobservers, and keep diagnostic and dry runs as requested. Make still decides which targets can run concurrently.

Verify placement and stream failures with the [local protocol peer](../../internal/fleet/pool_test.go), shared transfers and compilation limits with the [worker tests](../../internal/worker/slots_test.go), and the end-to-end route with the [fleet checker](../cookbook/fleet.md).
