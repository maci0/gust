---
kind: roadmap
topic: build acceleration
audience: users, contributors
---

# Build acceleration roadmap

| Stage | Status | Acceptance check |
| --- | --- | --- |
| Zig compilation cache | Verified locally | Clean the Zig cache, restore binaries, change an embedded file and rebuild only its consumers |
| Sortie workers | Verified on four VMs | Dispatch independent Zig steps across four named workers, validate cross outputs and recover from a missing worker |
| Traditional commands | Planned after distributed Zig | Integrate installed C/C++ and Rust cache tools without changing build files |
| Performance | Planned | Compare cold, warm and partial rebuilds with the same inputs and record transfer costs |

Published changes are in the [changelog](../../CHANGELOG.md).
