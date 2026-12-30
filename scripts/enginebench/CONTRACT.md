# Matched engine comparison

This fixture compares the paths that handle frequent compiler actions. The same external driver launches either implementation of each role. Both engines implement the following identical workload and use only their standard libraries. Linux x86-64 with Zig 0.17.1. All paths passed as arguments are absolute unless noted.

## Coordinator

Arguments after the executable are `coordinator SOCKET PROJECT CLIENT_CACHE WORKER_EXE WORKER_CACHE SLOTS JOBS`. PROJECT is the working directory containing single-file Zig inputs, and the cache paths are precreated directories. Start SLOTS threads or concurrent tasks. Each owns one persistent subprocess launched as `WORKER_EXE worker WORKER_CACHE SLOT` with stdin and stdout pipes, inherited stderr and environment. SLOT is a decimal index starting at 0. WORKER_EXE may be a compatible engine from either language or an external transport command. Send jobs to available slots, never more than one per slot at a time.

Listen on the Unix stream socket SOCKET and write the single line `READY` on stdout when ready. Accept JOBS requests from actual Gust shims. The driver submits at most SLOTS concurrent requests. The script must fail on any malformed request. After handling JOBS requests, close the workers' stdin, wait for zero exit and exit successfully. No background processes survive the run.

The [Gust shim protocol](../../internal/shim/protocol.go) uses a little-endian u32 byte length followed by NUL-separated strings. This benchmark's request has exactly four fields in this order. The first is PROJECT, then the literal `build-obj`, a basename matching `unit[0-9]+.zig`, and finally `--listen=-`. There is no trailing NUL.

Read that regular source file under PROJECT and hash its bytes with SHA-256. The compile command, compiler and target are constant for this test, with an isolated cache per experiment. The key is the raw 32-byte digest. On a client cache miss send one request to the worker. On either path verify the object bytes and store the client result if new. Reply to the shim with the standard length-prefixed Zig compiler reply, read one acknowledgment byte 1 and close. Only the compiler reply travels to the shim. The driver reads the object from CLIENT_CACHE for validation.

## Worker

Arguments are `worker WORKER_CACHE SLOT`. Read zero or more frames until clean EOF. A request is a little-endian u32 length followed by a 32-byte key and then the complete source bytes. Verify the key. Maximum source size 16 MiB. On a worker cache miss create a fresh working directory under WORKER_CACHE, write `unit.zig`, and run this exact child command with that directory as cwd. Inherit PATH and ZIG_GLOBAL_CACHE_DIR.

```sh
printf '\001%015d' 0 | tr '0' '\000' | zig build-obj -Odebug -target x86_64-linux-musl -mcpu baseline -Mroot=unit.zig --name unit --cache-dir cache --build-root . --listen=- >reply.bin
```

Write the ordinary 16-byte update+exit input, i.e. one byte 1 followed by 15 zeroes, then close stdin. Require exit 0. Parse stdout as Zig messages with little-endian u32 tag and u32 body length. Require the same version `0.17.1` (tag 0), a tag 2 with 17-byte body (skip the first byte then use the last 16 as lowercase hex digest) and a final tag 1 with exactly eight zero bytes. Read `cache/o/DIGEST/unit.o`. Preserve stdout as the compiler reply. Remove the temporary work directory. Never execute an object.

Worker response is a u32 frame length followed by one cache-hit byte (0 miss, 1 hit), then one cache record, detailed below. The coordinator verifies the checksum before storing a result. The worker emits no other text on stdout.

## Cache and verification

Both stores use the exact same format. A record is the 32-byte SHA-256 of the following payload, then the payload itself. Payload is a u32 little-endian reply length, raw compiler reply, then raw object bytes to the end. File name is the lowercase 64-hex key with no suffix. Validate checksum and lengths on hits. Use a unique temporary file alongside the destination and rename on publication. Never silently use a corrupted entry or an empty object. Cap cache records and worker responses at 64 MiB. The fixture never mutates the set of inputs during a run.

After all jobs and workers finish, the coordinator prints exactly one additional line with four decimal counters separated by single spaces. In order these are client hits, worker hits, real compiler launches and total object bytes validated. A hit is counted in just one category.

## Standalone component tests

Both binaries also accept `hash FILE COUNT` and `gzip FILE COUNT`. In hash mode read the whole file afresh on each iteration and verify it with SHA-256. Write the last raw 32-byte hash to stdout. In gzip mode read the file once, then compress the bytes in memory into a fresh gzip member COUNT times using the fastest standard library compression level, writing only the last complete gzip stream to stdout. The driver verifies both results. These are separate component checks. Object transfer in the matched engine test always sends uncompressed bytes, so compressor choice does not bias worker comparisons.
