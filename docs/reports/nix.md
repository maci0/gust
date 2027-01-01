---
kind: report
topic: Nix build inputs and forced recompilation
audience: users, contributors
date: 2027-01-01
---

# Nix source builds with Zig

The [isolated check](../cookbook/traditional.md#nix) passed on Linux x86-64 with Nix 2.36.1, static Zig 0.17.1 and Gust built with Go 1.27.5 and the native shim. An ordinary user ran Nix in a private networkless namespace with sandboxing required, fallback forbidden and substitution disabled. A derivation could not see a file present only outside its sandbox.

The [example](../../examples/nix/default.nix) compiles the same Zig source twice to different filenames. Each fresh wrapped build logged one local compile and one verified hit. The [publisher](../../examples/nix/publish.zig) checked both objects byte for byte. Direct and wrapped results had identical bytes, NAR hashes, sizes and one retained dependency reference. Declaring Gust changed the derivation. Launching the same wrapped derivation through `gust nix build --rebuild` kept its output path and action key. An unchanged request ran no compiler. An edit changed the store path, key and bytes while maintaining parity.

One run with two Zig jobs and one Nix job on a shared host. The comparator and toolchain inputs were already in the test store. Each derivation started with empty compiler and Gust caches. CPU is user plus system time across the command and its children.

| Phase | Plain wall (s) | Wrapped wall (s) | Plain CPU (s) | Wrapped CPU (s) | Plain / wrapped wall |
| --- | ---: | ---: | ---: | ---: | ---: |
| First source build | 0.56 | 3.74 | 0.63 | 4.59 | 0.15× |
| Forced rebuild | 0.45 | 3.61 | 0.54 | 4.48 | 0.12× |
| Edited source | 0.59 | 4.54 | 0.61 | 4.37 | 0.13× |

The unchanged Nix request took 0.02 s. The forced build's peak RSS rose from 170,500 to 349,200 KiB. The small fixture did more work through Gust and missed both the 10,000× speed and 99% resource goals. A new compilation still runs the real compiler. A hit still checks inputs and restores verified outputs. The check exercises local reuse inside a single derivation. Nix owns reuse between derivations and selection of builders and substituters.
