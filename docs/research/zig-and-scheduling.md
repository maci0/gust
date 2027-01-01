---
kind: research
topic: Zig build internals, scheduling and file copies
audience: contributors
date: 2026-12-31
---

# Zig build internals, scheduling and file copies

Read 2026-12-31. **Tested** = local experiment.

## Zig

| Finding | Source | Implication |
| --- | --- | --- |
| 0.16+ unpacks packages into `zig-pkg/` beside `build.zig` (global cache keeps archive only) | [0.16 notes](https://ziglang.org/download/0.16.0/release-notes.html) | Cached as normal project files (**tested**) |
| Zig allows editing `zig-pkg/` and reuses dirs without content checks | 0.16 notes, 0.17.1 Maker | Hash every file; dir name proves nothing |
| `-j` caps steps, not per-compiler threads; Zig backends parallelize while LLVM serializes analysis/codegen/link | [0.17.1 source](https://codeberg.org/ziglang/zig/src/tag/0.17.1/src) | Raising `-j` multiplies threads; backends differ in slot weight |
| `--maxrss` defaults to total RAM and counts only annotated steps | Maker source | Zig does not prevent client OOM |
| Debug info embeds absolute module paths | Compiler source | Compare debug builds at identical paths |
| 0.17 builds its runner once per Zig install (independent of `build.zig`) | [0.17 notes](https://ziglang.org/download/0.17.0/release-notes.html) | Safe to memoize runner per install |
| `zig build --listen=-` (editor protocol) and `--watch` (incremental) | 0.17 notes | Pass through to Zig |

## How other tools choose between local and remote

- [Bazel](https://bazel.build/remote/dynamic): dynamic racing with local delay (docs warn of overload—avoid racing everything).
- [distcc](https://github.com/distcc/distcc/blob/master/man/distcc.1): prefers client unless <20% total speed; backs off failed hosts 60 s.
- [icecream](https://github.com/icecc/icecream): prefers free client at ≥70% of fastest worker speed.
- [FASTBuild](https://www.fastbuild.org/docs/options.html): schedules largest jobs first; idle local cores race remote jobs.

## Copying files

- [ioctl_ficlonerange](https://man7.org/linux/man-pages/man2/ioctl_ficlonerange.2.html) is atomic vs writers (supported on Btrfs/XFS/some NFS, not ext4): try clone → hash clone → rename; fall back to copy on error.
- Go 1.27.5 uses `copy_file_range` only on direct copies (not while hashing).
- macOS `clonefile` requires a new path and copies attributes (reset permissions after).

## Not verified

Cross-host Zig byte determinism; whether cleaning Zig's cache removes the 0.17 runner; icecream's 70% threshold in source (README only).
