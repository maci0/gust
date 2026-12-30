---
kind: cookbook
topic: updating Gust
audience: users, maintainers
---

# Update Gust in place

The updater replaces the Gust executable you invoked. It preserves the
executable's permissions and leaves existing builds, worker settings and
caches alone. A running process keeps its current version until it exits.
Only `gust update` checks for new releases.

## Check for an update

Online updates read public GitHub releases with curl. You need no account. If
curl is missing or GitHub refuses the request, Gust tries a signed-in GitHub
CLI. GitHub limits anonymous requests per hour, which can matter on a shared
network.

Check the latest stable release from any directory. This reads release
metadata, including the matching asset names, sizes and digests. It skips
the downloads and leaves the executable untouched.

```sh
gust update --check
```

## Install a release

To advance an installed release to a newer stable version, run the updater
and check the version from a fresh process.

```sh
gust update
gust version
```

A normal update keeps a newer local version. A development build or a build
with uncommitted changes requires an explicit tag. Selecting a tag also
allows a deliberate downgrade. This example selects v0.5.0.

```sh
gust update --version v0.5.0
```

Older releases may lack the updater. Use the
[release installer](../../RELEASES.md#install-a-verified-binary) to return
to a version with this command.

## Use a local package

Place the native release binary and its original `checksums.txt` in one
trusted directory. Both must be regular files. The tag identifies the
expected filename and embedded version. Local mode never uses the
network, including when an input is missing or damaged.

For example, verify a staged v0.5.0 release in `dist` before installing it.
Unlike an online preview, this checks the complete local binary.

```sh
gust update --check --from dist --version v0.5.0
```

Install those same files only after the preview succeeds.

```sh
gust update --from dist --version v0.5.0
```

## Read the result in a script

Request one JSON object on standard output.

```sh
gust update --check --json
```

| Field | Meaning |
| --- | --- |
| `current`, `revision` | Version and revision of the process reporting this result |
| `target`, `asset` | Selected release tag and native asset filename, once resolved |
| `source` | `github` or `local` |
| `status` | `available`, `current`, `ahead`, `development` or `updated` |
| `changed` | True only after a successful replacement |

Exit status 0 means the check or update completed, including when the
installed version was kept. A failure prints an
[error object](../contracts/cli.md#for-scripts-and-agents) on standard error
instead. Status 2 signals wrong arguments, or a development build that needs
an explicit tag. Status 1 signals any other failure.

## Verification and recovery

The [updater](../../internal/upgrade/command.go) selects the native asset
by operating system and architecture. It requires a single SHA-256 entry
for that file. Online, it downloads assets by numeric ID, checks the size
and SHA-256 of both files against GitHub's metadata and compares the
binary's Git revision with the commit behind the tag. Both routes inspect
the embedded Go build record for Gust, the selected version, platform and
release settings. The candidate is never executed during verification.

Trust the release source. A matching checksum detects damaged files.
The checksums and executable come from the same publisher, so this check
provides no independent signature.

The installer resolves a symlink to its executable, locks the old file,
writes and verifies a private copy beside it, rechecks both file identities
and renames the copy into place. The symlink remains intact. A failure
before the rename preserves the installed file. If another updater holds
the lock, wait for it to finish and check `gust version`. If the install
directory is managed by another tool, use that tool to update it.
