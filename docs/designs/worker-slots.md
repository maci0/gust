---
kind: design
topic: concurrent Sortie worker streams
audience: contributors
status: implemented
---

# Run several jobs per worker

**One worker process per machine carries all of its jobs.** `sortie exec` takes about 3.5 seconds, so Gust pays it once per machine. Jobs are numbered [streams](../../internal/relay/stream.go) on that session, and another one starts within a network round trip.

The worker reports its effective CPU count when a job slot starts. The client uses one slot on each machine first. When there is more work, it adds slots on demand, up to twice the reported CPU count by default. The worker limits compiles independently so uploads and result downloads can overlap compilation. A failed stream retires its slot for the build and leaves the other jobs on that machine alone. A lost session ends all of its slots.

The client ranks workers by active jobs first and known input bytes second. It remembers verified inputs from new compilations and outputs from both new and cached results. The worker still checks every requested input. Jobs sharing a store, also those of different clients, reserve missing blobs in digest order. On Linux, each transfer uses a single file descriptor with [open-file-description byte-range locks](https://man7.org/linux/man-pages/man2/F_OFD_SETLK.2const.html). On macOS, the worker uses a separate lock file per digest. If a stream dies mid-upload, its locks are released and a waiting stream asks for what is still missing.

Behind a gateway, all machines share [one SSH connection](large-fleets.md#one-connection-many-streams). The rest of this paragraph applies if the relay cannot run there and each machine needs its own. There is no limit on simultaneous logins. OpenSSH refuses some at random once ten are in progress, because of its `MaxStartups` default. Gust tries exactly those again after a short random pause that grows each time, so 64 machines can connect at once. Without this, a live test with 32 jobs on four machines behind one gateway sent seven jobs back to the client. A gateway for a large fleet connects faster with a higher `MaxStartups`.

After a failed open, the client stops opening streams to that worker for the rest of the build. Existing healthy streams remain available. A transport failure can retry once on an already open free stream at a different worker before returning to the local compiler.

Each stream still uses the existing action exchange. An optimistic upload path and weighted compile slots need separate measurements and protocol work.

For ordinary `gust zig build`, use configured local slots plus the sum of explicitly configured worker slots as the automatic Zig job budget, with Zig's normal CPU count as the minimum. With automatic worker limits, use one slot per enrolled worker before the first connection, as today. Keep explicit Zig `-j` and local-only modes authoritative. The job budget controls available graph work. Worker health, compiler admission, client memory and compile slots still control where work runs.

Use the same capacity estimate for `gust cmake --build PATH` when native C/C++ worker routing starts. Supply a CMake child environment default for supported Ninja and Unix Makefiles graphs. Keep Ninja's normal estimated width as the floor. Respect explicit job flags, build presets, native options, the environment's CMake parallelism setting and an inherited GNU Make jobserver. A plain configuration run and a local-only build get no new job setting.

For a top-level `gust make` with an active native C/C++ worker route, offer the same budget with Make's normal `-j` flag. Apply it only to ordinary build invocations with no existing choice. Respect explicit jobs, inherited flags and jobservers, and keep diagnostic and dry runs as requested. Make still decides which targets can run concurrently.

Verify placement and stream failures with the [local protocol peer](../../internal/fleet/pool_test.go), shared transfers and compilation limits with the [worker tests](../../internal/worker/slots_test.go), and the end-to-end route with the [fleet checker](../cookbook/fleet.md).
