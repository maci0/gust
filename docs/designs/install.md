---
kind: design
topic: installation and updates
audience: contributors
status: in progress
---

# Install and update without a checkout

## Today

| Route | Needs |
| --- | --- |
| `scripts/release-install.sh` | A checkout and a signed-in GitHub CLI |
| `make install` | A checkout and Go |
| `gust update` | An installed Gust with the updater and a signed-in GitHub CLI |

Releases are public now, so the login is unnecessary.

## Design

1. **One command.** A short install script, attached to each release, detects the platform, downloads the binary and `checksums.txt` over HTTPS, verifies the checksum and installs atomically. It needs `curl` or `wget` and nothing else.
2. **Updates without `gh`.** `gust update` requests public release data directly. It sends no account, project or machine details. It uses the GitHub CLI only if the public request is refused.
3. **The same checks everywhere.** One release, one checksum list, and the build record inside the binary has to match the tag. The [updater](../cookbook/update.md#verification-and-recovery) already does this.
4. **Never surprise the user.** No update checks during builds. A package manager's installation is not overwritten.
5. **Rollback** stays `gust update --version TAG`.

## Checks

Test against a local server: a fresh install, an update, a rollback, a wrong checksum, a truncated file, a redirect to another host, a full disk, no write permission and an interrupted download. Each failure must leave the working installation in place. Follow the README exactly in a clean home directory for every release.
