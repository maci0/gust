---
kind: research
topic: Nix build inputs and sandbox verification
audience: contributors
date: 2027-01-01
---

# Nix build inputs and sandbox verification

Checked Nix 2.36.1 on Linux x86-64 on 2027-01-01.

- [Derivations](https://nix.dev/manual/nix/2.36/language/derivations.html) name a builder and its arguments. Paths become store inputs. Adding a compiler wrapper changes the derivation, so a launcher must preserve the selected expression. A project can declare Gust as its builder and the original Zig executable as an input.
- [Sandbox and substitution settings](https://nix.dev/manual/nix/2.36/command-ref/conf-file.html) belong to Nix. Sandbox fallback defaults to enabled. Require `sandbox = true` and `sandbox-fallback = false` in isolated tests. Set `substitute = false` there to force local builds.
- [`nix build --rebuild`](https://nix.dev/manual/nix/2.36/command-ref/new-cli/nix3-build) recompiles and compares an existing output. [`nix path-info --json`](https://nix.dev/manual/nix/2.36/command-ref/new-cli/nix3-path-info) inspects store objects without fetching missing outputs. Pin JSON format 1 for full store paths and string hashes.
- No system Nix was available. Verified the [Linux binary archive](https://releases.nixos.org/nix/nix-2.36.1/nix-2.36.1-x86_64-linux.tar.xz) against the [release installer's digest](https://releases.nixos.org/nix/nix-2.36.1/install). Inside an unprivileged, networkless Bubblewrap namespace, mounted the extracted store at `/nix`, created its private state directory and registered the archive's `.reginfo`. A shell derivation built with sandbox fallback disabled and could not see a file present outside the Nix sandbox. No installer, daemon or host store change was needed.
