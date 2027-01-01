---
kind: report
topic: keeping correct outputs in place
audience: contributors
date: 2026-12-31
---

# Leaving correct outputs alone

**Warm 8-binary debug builds fell from 60.8 to 10.3 ms (CPU 124→32 ms)** by leaving verified project-cache outputs untouched instead of recopying and rehashing them. Once an existing file is ≥2 s old and hashes cleanly, Gust records its metadata note and skips rewriting while metadata matches.

## One 12.6 MB output

| Step | Btrfs (client) | tmpfs (client) | ext4 (worker VM) |
| --- | ---: | ---: | ---: |
| Copy + hash | 8.3 ms | 9.7 ms | 26.4 ms |
| Reflink clone + hash | 6.7 ms | Unsupported | Unsupported |
| Hash existing file | — | 5.7 ms | 9.6 ms |
| Stat vs note | — | **0.008 ms** | 0.37 ms avg (incl. initial hash) |

In-place verification works on every filesystem; cloning is a bonus on Btrfs/XFS that falls back cleanly to copy on error (verified on ext4 VMs).

## Method & limits

Ryzen 9 7950X, Zig 0.17.1 on Btrfs (two alternating rounds × 20 builds of 8 programs via [routebench](../../scripts/routebench/main.go): 0.6.0 medians 60.6/61.0 ms vs 10.2/10.4 ms, including ~7 ms from [faster startup](startup.md); an earlier draft citing 35.4→11.2 ms accidentally ran on `/tmp` tmpfs):

```sh
mkdir -p .scratch/bench
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go test -run '^$' -bench Output -benchmem ./internal/store
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go run ./scripts/routebench --routes none --parts 8 --rounds 2 --repeat 20
```

Trust requires unchanged `(dev, ino, size, mode, mtime, ctime)` ([restore_test.go](../../internal/store/restore_test.go) tests edits, same-size/same-mtime swaps, symlinks, and deletion). Clean restores into an empty cache still read and hash every file.
