# Matched engine comparison

Compares Go and Zig implementations of the coordinator and worker roles under an identical stdlib-only workload on Linux x86-64 with Zig 0.17.1. Path arguments are absolute unless noted.

## Coordinator

CLI: `coordinator SOCKET PROJECT CLIENT_CACHE WORKER_EXE WORKER_CACHE SLOTS JOBS` (`PROJECT` holds single-file Zig inputs; cache dirs are precreated). Spawn `SLOTS` concurrent workers, each running persistent `WORKER_EXE worker WORKER_CACHE SLOT` (decimal `SLOT` from `0`, stdin/stdout pipes, inherited stderr/env; `WORKER_EXE` may be either engine or an external transport). Dispatch at most one job per slot concurrently.

Listen on Unix stream socket `SOCKET`, print `READY` on stdout, and accept `JOBS` requests from real Gust shims (at most `SLOTS` concurrent). Fail on malformed requests. After `JOBS` requests, close workers' stdin, require exit 0 from all workers, leave no background processes, and exit 0.

The [Gust shim protocol](../../internal/shim/protocol.go) sends a little-endian `u32` byte length followed by NUL-separated strings (no trailing NUL). Requests contain exactly four fields: `PROJECT`, `build-obj`, a basename matching `unit[0-9]+.zig`, and `--listen=-`.

Read that regular source file under `PROJECT` and SHA-256 hash its bytes as the raw 32-byte key (command, compiler, and target are fixed; caches are isolated per run). On client cache miss, query a worker. On hit or miss, verify object bytes and store new client entries. Reply to the shim with the length-prefixed Zig compiler reply, read ack byte `1`, and close (only the compiler reply goes to the shim; the driver validates objects from `CLIENT_CACHE`).

## Worker

CLI: `worker WORKER_CACHE SLOT`. Loop until clean EOF. Each request is a little-endian `u32` length, 32-byte key, and source bytes (max 16 MiB); verify the key. On cache miss, create a fresh subdir under `WORKER_CACHE`, write `unit.zig`, inherit `PATH` and `ZIG_GLOBAL_CACHE_DIR`, and run in that subdir:

```sh
printf '\001%015d' 0 | tr '0' '\000' | zig build-obj -Odebug -target x86_64-linux-musl -mcpu baseline -Mroot=unit.zig --name unit --cache-dir cache --build-root . --listen=- >reply.bin
```

Send the 16-byte update+exit input (`0x01` + 15 zero bytes), close stdin, and require exit 0. Parse stdout Zig frames (`u32` LE tag, `u32` LE length): require tag `0` version `0.17.1`, tag `2` 17-byte body (last 16 bytes lowercase hex = `DIGEST`), and final tag `1` with 8 zero bytes. Read `cache/o/DIGEST/unit.o`, preserve stdout as the reply, delete the temp dir, and never execute objects.

Respond with `u32` frame length, hit byte (`0` miss / `1` hit), and one cache record (below). The coordinator verifies checksums before storing; the worker writes nothing else to stdout.

## Cache and verification

Both caches share one format: `32-byte SHA-256(payload) || payload`, where `payload = u32 LE reply_len || reply || object_bytes`. Filename is the lowercase 64-hex key (no extension). Verify checksums and lengths on hits; write via sibling temp file + atomic rename; reject corrupted entries or empty objects; cap records and worker responses at 64 MiB. Inputs never mutate mid-run.

After all jobs and workers finish, the coordinator prints one line of four space-separated decimals: `client_hits worker_hits compiler_launches validated_object_bytes` (each hit counted once).

## Standalone component tests

Both binaries also support:
- `hash FILE COUNT`: reread `FILE` each iteration, SHA-256 hash it, and write the final raw 32-byte digest to stdout.
- `gzip FILE COUNT`: read `FILE` once, compress in memory `COUNT` times at fastest stdlib level into fresh gzip members, and write the final gzip stream to stdout.

The driver verifies both outputs. Matched engine object transfers remain uncompressed so compressor choice does not bias worker comparisons.
