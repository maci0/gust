---
kind: design
topic: Nix delegation and declared Zig build inputs
audience: users, contributors
status: implemented
---

# Nix delegation and declared Zig build inputs

[Nix computes a store path from the derivation](../research/nix.md). Prefixing `nix build` must leave that identity intact. Automatically injecting Gust into an existing sandbox would change its declared inputs.

## Command and builder

`gust nix ARGS` resolves the installed Nix command and replaces the launcher process. Keep arguments, environment, working directory, file descriptors, signals and exit status. Emit an optional `pass` trace with command `nix` and the reason. Nix keeps its builders, store, sandbox, build policy and substituters. Avoid implicit wrapper paths, mounted client caches and worker connections.

For projects that explicitly choose Gust, provide a Nix function returning the declared compiler command and its environment. Pass Gust and the original Zig executable as store inputs. Use local mode and a build-private cache. The builder stages source and compiles objects in its working directory before copying the final object to the output path. This keeps Gust's local path checks intact. Adding the wrapper intentionally creates a different derivation. Calling the same expression through either launcher must produce the same store path.

## Acceptance

Test CLI parity and error handling offline. In a disposable unprivileged Linux namespace run the pinned Nix distribution with sandboxing required, sandbox fallback forbidden, no network and substitutions disabled. Prove filesystem isolation with an undeclared input. Build a real Zig object with a retained store reference both directly and with the declared wrapper. Compare bytes, NAR hash and exact references. Force `gust nix build --rebuild` on the same wrapped derivation and require the in-sandbox Gust compile trace. Check a no-op and repeat after a source edit. Measure elapsed time separately from correctness.
