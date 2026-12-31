---
kind: cookbook
topic: releases
audience: users, maintainers
---

# Gust releases

## Install a verified binary

The installer finds the latest published version, selects the native binary and
verifies its SHA-256 before replacing the executable in `$HOME/.local/bin`. It
needs Bash and curl, and no GitHub login.

```sh
curl -fsSL https://raw.githubusercontent.com/ywy50/gust/main/scripts/release-install.sh | bash
export PATH="$HOME/.local/bin:$PATH"
gust --version
```

If curl is missing or refused, the script tries a signed-in GitHub CLI.

To read the script first, or to try a specific release alongside the current
one, run it from a checkout. Set `BINDIR` to a new directory and pass the tag.
This example uses the first release.

```sh
trial=$(mktemp -d)
BINDIR="$trial" scripts/release-install.sh v0.1.0
"$trial/gust" --version
```

The installer refuses a missing, duplicate or incorrect checksum, a destination
symlink or a directory named `gust`. A checksum detects a damaged download.
The binary and checksum share the same GitHub release, so both depend on the
publishing account and workflow. A [source build](docs/cookbook/development.md)
is also available.

If the current version's release files are already in `dist`, install from
that directory offline. The installer requires an explicit tag, checks
the matching native file and never falls back to a download.

```sh
scripts/headless.sh scripts/release-install.sh --from dist "v$(cat VERSION)"
```

## Release files

Each release contains four executables, `checksums.txt` and `build-info.json`.
The manifest records each executable's Go build information, including its
target, compiler and full Git revision. The checksum file covers the four
executables and the manifest. The Linux executables are statically linked.
All four executables and embedded shims build bit-for-bit identically across
checkout paths, `TZ`, `LC_ALL` and `umask`; verify with
`scripts/headless.sh go run ./scripts/reprocheck --self --all-targets` (see
[Reproducible builds](docs/cookbook/reproducible-builds.md#reproducing-gust-releases)).

Starting with the distributed Zig release, the [build helper](scripts/build.sh)
embeds one native Zig compiler shim in each Gust executable. Releases require
Zig 0.17.1 to build the shim and the `gustshim` Go build tag to include it.
The verifier checks that tag in every target's build record. Users still
install one executable and select the Zig toolchain for their project.

| Host | Processor | Filename ending |
| --- | --- | --- |
| Linux | Intel or AMD x86-64 | `linux_amd64` |
| Linux | Arm64 | `linux_arm64` |
| macOS 13 or later | Intel | `darwin_amd64` |
| macOS 13 or later | Apple silicon | `darwin_arm64` |

## Check the toolchain

Run the online check before packaging. It compares the release pin to the newest stable version in Go's official download feed. A mismatch calls for reviewing the [Go adoption checklist](docs/roadmaps/go.md), updating the module and release tool together, then rerunning the tests.

```sh
make go-latest
```

The offline tests check for drift between the module, CI and package tool. Release builds reset workspace, Go flags, experiments and CPU defaults and require the portable amd64 v1 or arm64 v8.0 setting. The only experiment allowed is `simd`, and only for x86-64, as [decision 0004](docs/decisions/0004-simd-scanner.md) explains. Verification reads the minimum macOS version from both Mach-O executables.

## Rehearse locally

Use a Linux x86-64 host with Go, Git, Make, Bash, `file`, `gzip`, `sha256sum`,
Zig 0.17.1, C and C++ compilers, CMake 3.17 or newer, Ninja, Cargo and rustc. Go selects the pinned
1.27.5 toolchain for the release build.
The [release command](scripts/release/main.go) runs formatting, vet, race
and real Zig checks, builds all targets and checks the embedded build records.
It tests the native shim's socket protocol and compiler aliases and runs the packaged Linux x86-64
executable through the [Zig smoke tests](scripts/zig-smoke.sh),
[Make, Ninja, CMake and Cargo checks](scripts/traditional-smoke.sh) and the
[offline fleet check](docs/cookbook/fleet.md#check-offline-first). These
checks use local processes and never need live Sortie sessions.
All other binaries are inspected as files on this host.

Use a fresh output directory. A rehearsal includes local changes and records
the Git working tree state in the manifest. It leaves Git references and
published releases untouched.

```sh
stage=$(mktemp -d)
scripts/headless.sh go run ./scripts/release rehearse "$stage/assets"
(cd "$stage/assets" && sha256sum -c checksums.txt)
```

The [Zig checks](docs/cookbook/verification.md) exercise compiler behavior.
For just the release safeguards, run the independent suite. Its GitHub CLI
is a local test double.

```sh
scripts/headless.sh go test -race ./scripts/release
```

## Publish a version

A tag push triggers publication. Review [VERSION](VERSION) and the
[changelog](CHANGELOG.md) together. Set `VERSION` to a new
`MAJOR.MINOR.PATCH` number. Keep `## Unreleased` empty and put the
release notes under a matching `## MAJOR.MINOR.PATCH - YYYY-MM-DD`
heading immediately below it. Include at least one bullet. Commit and push
the reviewed changes to `main` before tagging.

After a successful rehearsal, run this from the clean release commit.
The checks require the commit to be on the remote main branch and Git
refuses an existing tag.

```sh
(
  set -eu
  git fetch --tags origin
  test -z "$(git status --porcelain)"
  git merge-base --is-ancestor HEAD origin/main
  tag="v$(cat VERSION)"
  git tag "$tag" HEAD
  git push origin "refs/tags/$tag"
)
```

The [workflow](.github/workflows/release.yml) tests pushes to main and
rehearses pull requests. On tags it verifies the source and changelog,
rejects a stale version, builds with the pinned toolchain and checks the
native executables on all four hosts. Only the final publication job has
write access. That job reconstructs both manifests, checks the original
remote tag object and publishes the files with the dated changelog entry.

After the run succeeds, confirm the uploaded assets and release URL.

```sh
gh release view "v$(cat VERSION)" --json tagName,url,assets
```

A transient runner failure can be retried against the original tag. If the
source needs a fix, release a new version. Keep published tags and files
immutable.

## Publish a verified tag locally

If Actions cannot start, a maintainer with an authenticated GitHub CLI can
publish an existing tag through the same [release verifier](scripts/release/main.go).
The [local publisher](scripts/localpublish/main.go) uses the numeric repository
ID on both GitHub API hosts and refuses redirects. Set `GITHUB_REPOSITORY_ID`
to the numeric ID of the destination repository. No account name or token
belongs in the command line.

Build the publisher once. This also lets it operate from a clean checkout of
a tag that predates the publisher.

```sh
stage=$(mktemp -d)
scripts/headless.sh go build -o "$stage/localpublish" ./scripts/localpublish
```

From the clean tagged checkout on Linux x86-64, [stage the release](scripts/release-stage.sh)
in a fresh detached worktree and preview it. The staging command removes
the worktree and keeps the assets and verified notes in the new directory.
Use an existing verified package directory instead of rebuilding if you
already have one. The preview reads GitHub state without writing.
It compares the full remote tag and main object IDs with the local tag and
`origin/main`.

```sh
tag="v$(cat VERSION)"
scripts/headless.sh scripts/release-stage.sh "$tag" "$stage/package"
scripts/headless.sh "$stage/localpublish" --dry-run "$GITHUB_REPOSITORY_ID" "$tag" "$stage/package/assets"
```

### Verify a package against real tools

From the clean tagged checkout, the [package checker](scripts/release-check.sh)
revalidates the tag, manifests, checksums and reported version before
running the packaged executable. Its default fleet is local. This example
selects two installed Zig versions and the installed cache tools.

```sh
scripts/release-check.sh "$stage/package/assets" --zig zig --zig zig16 --installed --distcc
```

For an authorized fleet, `--live` uses the [enrolled workers](docs/cookbook/fleet.md).
Combining it with `--distcc` also transfers the [temporary server fixture](docs/cookbook/distcc.md#verify-on-enrolled-workers).
The distcc test uses Zig 0.17.1 on PATH. The optional `--libpopt` argument
selects a compatible local copy of that library.

```sh
scripts/release-check.sh "$stage/package/assets" --live --zig zig --zig zig16 --installed --distcc
```

### Publish and recheck

Publish after checking the preview. The command fills a matching draft with
missing files only. It verifies each asset's name, uploaded state, size and
GitHub SHA-256, then rechecks both remote refs before publishing. Rerun this
same command after an interrupted upload. A conflicting draft stops the run.
Published releases are read-only.

```sh
scripts/headless.sh "$stage/localpublish" --publish "$GITHUB_REPOSITORY_ID" "$tag" "$stage/package/assets"
```

A read-only verification requires a complete, published release that matches
the local package and changelog.

```sh
scripts/headless.sh "$stage/localpublish" --verify "$GITHUB_REPOSITORY_ID" "$tag" "$stage/package/assets"
```

Run the offline protocol tests to exercise publication, retries, changed
refs and malformed assets without any GitHub traffic.

```sh
scripts/headless.sh go test -race ./scripts/localpublish
```
