---
kind: design
topic: installation and updates
audience: contributors
status: in progress
---

# Install and update without a checkout

## Goal

One-command install, update, rollback, and uninstall without an account, compiler, or checkout.

## Current behavior

| Route | Requirements | State |
| --- | --- | --- |
| [release-install.sh](../../scripts/release-install.sh) | Bash, `curl` | Implemented |
| `gust update` | `curl` | Implemented |
| `make install` | Checkout, Go | Implemented |
| `--from` local install | Release files | Implemented |
| `gust uninstall` | — | Planned |

Versions ≤0.5.0 lack `gust update` and upgrade once via the installer.

## Design

- **Installer:** Detects Linux/macOS + arch; resolves latest tag via GitHub `releases/latest` redirect (no API/rate limit) unless tag specified; downloads binary + `checksums.txt` over HTTPS into a private sibling dir; requires a unique valid SHA-256 match; atomically renames (refusing symlinks/dirs); reports install path and `PATH` status. Wrapped in a single function invoked on the last line to prevent partial piped execution.
- **Updater:** Fetches one public GitHub API doc via `curl`, downloads assets by numeric ID, verifies sizes, SHA-256, and embedded Go build info (version, commit, platform) without executing the candidate ([update.md](../cookbook/update.md#verification-and-recovery)).
- **Command names:** Keep `gust update` as the canonical spelling, as in Gauntlet. Accept `gust upgrade` with the same options, help, schema and updater, matching Microagent. Verify both names on an isolated binary.
- **Privacy & fallback:** Sends only `gust`/`curl` identity (ignores personal `.curlrc`, honors proxies); falls back to authenticated `gh` CLI if `curl` is missing or refused (covers private forks and anonymous rate limits).
- **Uninstall (`gust uninstall`):** Previews binary, cache, worker config, and kept sessions; `--yes` closes sessions and deletes them (leaves worker files unless `--workers`, skips package-manager installs).

## Settings

`BINDIR` (default `~/.local/bin`); positional tag argument installs a specific release.

## Failure handling

Offline/unknown tag, corrupt download, full disk/permissions, lock contention, concurrent replacement, or HTTP downgrade leaves the existing binary intact and cleans up private temp dirs.

## Implementation steps

1. Unauthenticated installer. **Done**
2. Unauthenticated updater with `gh` fallback. **Done**
3. Automate clean-`$HOME` README walkthrough in every release.
4. Verify the public updater against [published release assets](../cookbook/update.md#verification-and-recovery). **Done**
5. Implement `gust uninstall`.
6. Consider Homebrew/AUR/Nix packages after CLI stabilizes.

## Checks

Offline `curl`/`gh` stand-ins test latest/pinned tags, piped script, fallback, bad/missing/duplicate checksums, oversized/refused responses, missing tools, destination symlinks/dirs/perms/leftovers, and absence of leaked tokens/settings. Releases repeat empty-`$HOME` installs with published files.

## Measurement

None (correctness only).

## Out of scope

Auto background updates, build-time update checks, Windows.

## Open questions

- Add independent release signatures? (GitHub artifact attestations require hosted builds, currently unavailable here.)
