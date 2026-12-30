---
kind: design
topic: installation and updates
audience: contributors
status: in progress
---

# Install and update without a checkout

## Goal

Anyone can install, update, roll back and remove Gust with one command each. No step needs an account, a compiler or a source checkout.

## Current behavior

| Route | Needs | State |
| --- | --- | --- |
| [Release installer](../../scripts/release-install.sh) from a pipe | Bash and curl | Implemented |
| `gust update` | curl | Implemented |
| `make install` | A checkout and Go | Implemented |
| Local files with `--from` | The release files | Implemented |
| `gust uninstall` | | Planned |

Version 0.5.0 and earlier have no `gust update`. Those users run the installer once.

## Design

### Installer

1. Detect Linux or macOS and the processor. Stop with a clear message on anything else.
2. Find the newest version by following GitHub's `releases/latest` redirect, unless a tag was given. This needs no API and has no rate limit.
3. Download the program and `checksums.txt` over HTTPS into a private directory beside the destination.
4. Require exactly one valid checksum line for the file, and verify it.
5. Replace the old file with one rename. Refuse to replace a symlink or a directory.
6. Say where it was installed, and whether that directory is on `PATH`.

The script comes from the repository's `main` branch. All of its work is inside one function that is called on the last line, so an interrupted download cannot run half a script.

### Updater

`gust update` requests one public API document with curl, then downloads by numeric ID. It checks size and SHA-256 against GitHub's data and `checksums.txt`. The build record inside the program must name the right version, commit and platform. The new program is never run during these checks. See the [update guide](../cookbook/update.md#verification-and-recovery).

### Privacy

Requests identify themselves only as `gust` or curl. They contain no account, project, path or machine details. Personal curl settings are ignored. Proxy variables still work.

### Fallback

If curl is missing or the request is refused, a signed-in GitHub CLI is tried. This also covers a private fork and GitHub's hourly limit for anonymous API requests.

### Removing Gust

`gust uninstall` will first list what it would remove: the program, client cache, worker settings and kept sessions. With `--yes` it closes the sessions and removes them. Files on workers stay unless `--workers` is given. A program installed by a package manager is left alone.

## Settings

| Setting | Effect |
| --- | --- |
| `BINDIR` | Installation directory, by default `~/.local/bin` |
| A version tag as the first argument | Install that release |

## Failure handling

| Event | Result |
| --- | --- |
| No network or an unknown tag | Nothing changes. The message says what to check |
| Damaged or shortened download | The checksum fails and the old version stays |
| Full disk or no permission | The old version stays, and the private directory is removed |
| Two updates at once | One waits for no one and reports that the other holds the lock |
| The program was replaced meanwhile | The update stops without touching the new file |
| Redirect to plain HTTP | curl refuses it |

## Implementation steps

1. Installer without a login. **Done**
2. Updater without a login, with the CLI as fallback. **Done**
3. Follow the README in an empty home directory, from installation to a cached build. Turn this into a script that every release runs.
4. Publish 0.6.0, then update a copy of it to test the public route with real files.
5. Add `gust uninstall`.
6. Consider packages for Homebrew, the AUR and Nix once the command line is stable.

## Checks

Offline stand-ins for curl and the GitHub CLI cover:

- newest and pinned versions, a piped script and the fallback
- damaged, missing and duplicate checksums
- oversized responses, a refused request and no available tool
- destination symlinks, directories, missing permissions and leftover files
- absence of tokens and Gust settings in requests

The release process repeats the installation with the published files in an empty home directory.

## Measurement

None. Correctness matters here, not speed.

## Out of scope

Automatic background updates and update checks during builds. Windows is not supported.

## Open questions

- Should releases carry a signature that does not depend on GitHub? A checksum from the same place cannot detect a compromised account. GitHub's artifact attestations need hosted builds, which are currently unavailable for this repository.
