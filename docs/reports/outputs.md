---
kind: report
topic: keeping correct outputs in place
audience: contributors
date: 2026-12-31
---

# Leaving correct outputs alone

**A warm build of eight debug programs fell from 35.4 to 11.2 ms.** Version 0.6.0 copied and hashed every output again, even if the right file was already in the project's cache.

| One output of 12.6 MB | Time |
| --- | ---: |
| Copy from the cache and hash, as in 0.6.0 | 9.69 ms |
| Hash the existing file | 5.67 ms |
| Compare metadata with the note | **0.008 ms** |

The first build after an output appears hashes it. Once the file is at least two seconds old, Gust writes a note with its hash and metadata. Later builds only compare the metadata.

## Method

The table comes from a benchmark on an AMD Ryzen 9 7950X with Btrfs.

```sh
scripts/headless.sh go test -run '^$' -bench Output -benchmem ./internal/store
```

The complete build had eight independent Zig 0.17.1 programs, about 88 MB in the project cache. Each version ran 20 warm builds in a row, and the figure is their mean. The saving also contains the [faster startup](startup.md), which accounts for about 7 of the 24 ms.

## Limits

An output is only trusted while its device, inode, size, permissions, modification time and change time all stay the same. The [tests](../../internal/store/restore_test.go) edit, replace, delete and redirect outputs, including an edit with the old size and modification time. Restoring into an empty project cache still copies and hashes every file.
