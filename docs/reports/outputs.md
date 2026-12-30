---
kind: report
topic: keeping correct outputs in place
audience: contributors
date: 2026-12-31
---

# Leaving correct outputs alone

**A warm build of eight debug programs fell from 60.8 to 10.3 ms, and its CPU time from 124 to 32 ms.** Version 0.6.0 copied and hashed every output again, even if the right file was already in the project's cache.

The first build after an output appears hashes it. Once the file is at least two seconds old, Gust writes a note with its hash and metadata. Later builds only compare the metadata.

## One output of 12.6 MB

| Step | Btrfs, client | Memory, client | ext4, worker VM |
| --- | ---: | ---: | ---: |
| Copy from the cache and hash | 8.3 ms | 9.7 ms | 26.4 ms |
| Clone from the cache and hash | 6.7 ms | Not supported | Not supported |
| Hash the existing file | Not measured | 5.7 ms | 9.6 ms |
| Compare metadata with the note | Not measured | **0.008 ms** | See below |

**Leaving a file in place works on every file system and saves the most.** Cloning is an extra for a first restore on file systems such as Btrfs and XFS. It also avoids a second copy on disk. Everywhere else, the clone request fails at once and Gust copies as before. The worker VMs use ext4 and passed the same tests that way. Their short benchmark averaged 0.37 ms for the last step, which includes the one hash that writes the note.

## Method

The client was an AMD Ryzen 9 7950X. Set `TMPDIR` to a directory on the file system to test.

```sh
mkdir -p .scratch/bench
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go test -run '^$' -bench Output -benchmem ./internal/store
```

The complete build had eight independent Zig 0.17.1 programs on Btrfs. The [route benchmark](../../scripts/routebench/main.go) ran twice per version, in alternating order, with two projects and 20 timed builds each. The medians were 60.6 and 61.0 ms for 0.6.0 and 10.2 and 10.4 ms for the new version. The saving also contains the [faster startup](startup.md), which accounts for about 7 ms.

```sh
scripts/headless.sh env TMPDIR="$PWD/.scratch/bench" go run ./scripts/routebench --routes none --parts 8 --rounds 2 --repeat 20
```

An earlier version of this report gave 35.4 and 11.2 ms and named Btrfs. That run had used `/tmp`, which is in memory on this computer.

## Limits

An output is only trusted while its device, inode, size, permissions, modification time and change time all stay the same. The [tests](../../internal/store/restore_test.go) edit, replace, delete and redirect outputs, including an edit with the old size and modification time. Restoring into an empty project cache still reads and hashes every file.
