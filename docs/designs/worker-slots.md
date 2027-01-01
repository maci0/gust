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

Failed opens stop new streams to that worker for the build while keeping healthy streams alive; transport failures retry once on another open worker stream before falling back locally. Optimistic uploads and weighted compile slots remain future work. Verified by [pool_test.go](../../internal/fleet/pool_test.go), [slots_test.go](../../internal/worker/slots_test.go), and [fleet.md](../cookbook/fleet.md).
